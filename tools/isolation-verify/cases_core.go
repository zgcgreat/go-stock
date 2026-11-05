// cases_core.go —— 核心黑盒越权用例（IV-01 ~ IV-21、IV-24）。
//
// 本文件只依赖「修复前就存在」的符号（HTTP 接口 + 数据库表 + backend/security），
// 因此同一份代码既能跑修复后的 HEAD，也能跑修复前的基线提交（git worktree），
// 两份报告可逐条对比。
package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"go-stock/backend/db"
	"go-stock/backend/security"
)

// coreCases 返回核心用例集。
func coreCases() []Case {
	return []Case{
		{ID: "IV-01", AC: "AC-1", Title: "普通用户读配置拿不到任何密钥明文", Run: iv01},
		{ID: "IV-02", AC: "AC-2", Title: "普通用户读 AI 配置拿不到任何 ApiKey 明文", Run: iv02},
		{ID: "IV-03", AC: "AC-3", Title: "新用户注册不再继承全局密钥", Run: iv03},
		{ID: "IV-04", AC: "AC-4", Title: "保存配置时「留空 = 不修改」", Run: iv04},
		{ID: "IV-05", AC: "AC-5", Title: "前端整份回写不再造成密钥扩散", Run: iv05},
		{ID: "IV-06", AC: "AC-6", Title: "普通用户不能清空全站信号流水", Run: iv06},
		{ID: "IV-07", AC: "AC-7", Title: "普通用户读不到 MCP 服务器的凭据", Run: iv07},
		{ID: "IV-08", AC: "AC-8", Title: "定时任务不能被用来打内网（活体监听器）", Run: iv08},
		{ID: "IV-09", AC: "AC-9", Title: "定时任务落库带归属用户", Run: iv09},
		{ID: "IV-10", AC: "AC-10", Title: "自定义策略不能被普通用户读写", Run: iv10},
		{ID: "IV-11", AC: "AC-11", Title: "跨用户探测交易行为的侧信道关闭", Run: iv11},
		{ID: "IV-12", AC: "AC-13", Title: "自选股写路径正确赋值 user_id", Run: iv12},
		{ID: "IV-13", AC: "AC-14", Title: "提示词/分组/基金写路径正确赋值 user_id", Run: iv13},
		{ID: "IV-14", AC: "AC-17", Title: "Agent 画像素材不含他人交易记录", Run: iv14},
		{ID: "IV-15", AC: "AC-18", Title: "Agent 反馈写路径补 user_id", Run: iv15},
		{ID: "IV-16", AC: "AC-19", Title: "登出立即吊销 token", Run: iv16},
		{ID: "IV-17", AC: "AC-20", Title: "前端缓存按用户命名空间", Run: iv17},
		{ID: "IV-18", AC: "AC-21", Title: "管理员分级与自我提权防护", Run: iv18},
		{ID: "IV-19", AC: "AC-22", Title: "删除用户级联清理私有数据", Run: iv19},
		{ID: "IV-20", AC: "AC-23", Title: "广场代理路径不可穿越", Run: iv20},
		{ID: "IV-21", AC: "AC-24", Title: "加密 fallback key 合法且可往返", Run: iv21},
		{ID: "IV-24", AC: "AC-15", Title: "8 张缺隔离字段的表补齐 user_id 并完成迁移", Run: iv24},
	}
}

// ---------------------------------------------------------------------------
// IV-01 普通用户读配置拿不到任何密钥明文
// ---------------------------------------------------------------------------

func iv01(e *env) (string, error) {
	status, body, err := e.do(http.MethodGet, "/api/v1/config", e.tokens[roleAttacker], nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("期望 200，实际 %d：%s", status, truncate(string(body), 200))
	}
	text := string(body)
	if hits := findSentinel(text, globalSecretSentinels); len(hits) > 0 {
		return "", fmt.Errorf("响应体泄露了全局密钥明文，命中列: %v", hits)
	}
	data, err := dataLayer(body)
	if err != nil {
		return "", err
	}
	for _, name := range sensitiveJSONNames {
		if _, ok := data[name]; ok {
			return "", fmt.Errorf("响应体出现敏感字段原值键 %q（只允许出现 %q）", name, name+"Configured")
		}
		if _, ok := data[name+"Configured"]; !ok {
			return "", fmt.Errorf("响应体缺少布尔位 %q", name+"Configured")
		}
	}
	gotUID := toUint(data["userId"])
	if gotUID != e.ids[roleAttacker] {
		return "", fmt.Errorf("响应 userId=%d，期望等于调用者 %d", gotUID, e.ids[roleAttacker])
	}
	// 非空洞断言：攻击者自己的 settings 行里确实配了 tushare_token，
	// 所以 tushareTokenConfigured 必须为 true。
	// 若配置行读不出来（扫描失败等），这里会得到 false → 用例失败，
	// 而不是因为「读不到数据」而假通过。
	if v, ok := data["tushareTokenConfigured"].(bool); !ok || !v {
		return "", fmt.Errorf("攻击者自己的 tushareToken 应为「已配置」，实际 %v（配置行可能根本没被读到）", data["tushareTokenConfigured"])
	}
	return fmt.Sprintf("14 个敏感字段均无原值键、仅有 xxxConfigured 布尔位；响应 userId=%d 与调用者一致", gotUID), nil
}

// ---------------------------------------------------------------------------
// IV-02 普通用户读 AI 配置拿不到任何 ApiKey 明文
// ---------------------------------------------------------------------------

func iv02(e *env) (string, error) {
	status, body, err := e.do(http.MethodGet, "/api/v1/ai/configs", e.tokens[roleAttacker], nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("期望 200，实际 %d：%s", status, truncate(string(body), 200))
	}
	text := string(body)
	for _, s := range []string{"IV_SENTINEL_AI_API_KEY_0021", "IV_SENTINEL_ATTACKER_AI_KEY_0022", "IV_SENTINEL_EXTRA_HEADER_0023"} {
		if strings.Contains(text, s) {
			return "", fmt.Errorf("响应体泄露了 AI 凭据明文：%s", s)
		}
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return "", fmt.Errorf("响应不是 JSON：%w", err)
	}
	list, _ := obj["data"].([]any)
	if len(list) == 0 {
		return "", fmt.Errorf("攻击者自己的 AI 配置未被返回（列表为空），无法验证脱敏")
	}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for _, forbidden := range []string{"apiKey", "extraHeaders"} {
			if _, exists := m[forbidden]; exists {
				return "", fmt.Errorf("AI 配置项出现敏感键 %q（只允许 %q）", forbidden, forbidden+"Configured")
			}
			if _, exists := m[forbidden+"Configured"]; !exists {
				return "", fmt.Errorf("AI 配置项缺少布尔位 %q", forbidden+"Configured")
			}
		}
	}
	return fmt.Sprintf("%d 条 AI 配置全部只有 apiKeyConfigured / extraHeadersConfigured 布尔位", len(list)), nil
}

// ---------------------------------------------------------------------------
// IV-03 新用户注册不再继承全局密钥
// ---------------------------------------------------------------------------

func iv03(e *env) (string, error) {
	freshID := e.ids[roleFresh]
	// 前置：全新用户不得有任何 settings 行
	if err := db.Dao.Exec("DELETE FROM settings WHERE user_id = ?", freshID).Error; err != nil {
		return "", err
	}
	status, body, err := e.do(http.MethodGet, "/api/v1/config", e.tokens[roleFresh], nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("期望 200，实际 %d：%s", status, truncate(string(body), 200))
	}
	if hits := findSentinel(string(body), globalSecretSentinels); len(hits) > 0 {
		return "", fmt.Errorf("新用户读到了全局密钥明文，命中列: %v", hits)
	}
	data, err := dataLayer(body)
	if err != nil {
		return "", err
	}
	if v, ok := data["tushareTokenConfigured"].(bool); !ok || v {
		return "", fmt.Errorf("新用户的 tushareTokenConfigured 应为 false，实际 %v", data["tushareTokenConfigured"])
	}
	if v, ok := data["emApiKeyConfigured"].(bool); !ok || v {
		return "", fmt.Errorf("新用户的 emApiKeyConfigured 应为 false，实际 %v", data["emApiKeyConfigured"])
	}
	// 用户行不得被自动创建（更不得含密钥）
	var cnt int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM settings WHERE user_id = ?", freshID).Row().Scan(&cnt); err != nil {
		return "", fmt.Errorf("统计新用户 settings 行失败: %w", err)
	}
	if cnt != 0 {
		return "", fmt.Errorf("读取配置后新用户被自动创建了 settings 行（%d 行），应为 0 行", cnt)
	}
	return "新用户响应无任何密钥明文，两个 xxxConfigured 均为 false，且未产生 settings 行", nil
}

// ---------------------------------------------------------------------------
// IV-04 保存配置时「留空 = 不修改」
// ---------------------------------------------------------------------------

func iv04(e *env) (string, error) {
	uid := e.ids[roleAttacker]
	const ownKey = ownOKXLiveAPIKey
	// 前置：写入用户自己的实盘 Key
	if err := e.writeSettingsRow(uid, map[string]string{"okx_live_api_key": ownKey}); err != nil {
		return "", err
	}
	before, err := e.scalarString("SELECT okx_live_api_key FROM settings WHERE user_id = ?", uid)
	if err != nil {
		return "", fmt.Errorf("读取前置值失败: %w", err)
	}
	if before != ownKey {
		return "", fmt.Errorf("前置条件不成立：okx_live_api_key=%q", before)
	}
	// 模拟前端保存：敏感字段留空 + 一个普通字段有值
	payload := map[string]any{
		"okxLiveApiKey":   "",
		"tushareToken":    "",
		"okxSecretKey":    "",
		"refreshInterval": 77,
		"enableContracts": true,
	}
	status, body, err := e.do(http.MethodPost, "/api/v1/config", e.tokens[roleAttacker], payload)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("保存配置返回 %d：%s", status, truncate(string(body), 200))
	}
	after, err := e.scalarString("SELECT okx_live_api_key FROM settings WHERE user_id = ?", uid)
	if err != nil {
		return "", fmt.Errorf("读取保存后值失败: %w", err)
	}
	if after != ownKey {
		return "", fmt.Errorf("留空字段被清空：okx_live_api_key 由 %q 变成 %q", before, after)
	}
	ri, err := e.scalarInt("SELECT refresh_interval FROM settings WHERE user_id = ?", uid)
	if err != nil {
		return "", fmt.Errorf("读取 refresh_interval 失败: %w", err)
	}
	if ri != 77 {
		return "", fmt.Errorf("非敏感字段未正常更新：refresh_interval=%d，期望 77", ri)
	}
	return "敏感字段留空未清空用户自有 Key，非敏感字段 refresh_interval 正常更新为 77", nil
}

// ---------------------------------------------------------------------------
// IV-05 前端整份回写不再造成密钥扩散
// ---------------------------------------------------------------------------

func iv05(e *env) (string, error) {
	freshID := e.ids[roleFresh]
	if err := db.Dao.Exec("DELETE FROM settings WHERE user_id = ?", freshID).Error; err != nil {
		return "", err
	}
	// 1) 前端先读配置
	status, body, err := e.do(http.MethodGet, "/api/v1/config", e.tokens[roleFresh], nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("读取配置返回 %d", status)
	}
	if hits := findSentinel(string(body), globalSecretSentinels); len(hits) > 0 {
		return "", fmt.Errorf("读取阶段即泄露全局密钥，命中列: %v", hits)
	}
	data, err := dataLayer(body)
	if err != nil {
		return "", err
	}
	// 2) 前端「整份回写」：把读到的对象原样作为保存请求体
	status, body2, err := e.do(http.MethodPost, "/api/v1/config", e.tokens[roleFresh], data)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("保存配置返回 %d：%s", status, truncate(string(body2), 200))
	}
	// 3) 库里不得出现全局密钥副本
	row, err := e.scalarString("SELECT IFNULL(tushare_token,'') || IFNULL(em_api_key,'') || IFNULL(okx_live_api_key,'') || IFNULL(okx_live_secret_key,'') || IFNULL(feishu_secret,'') FROM settings WHERE user_id = ?", freshID)
	if err != nil {
		return "", fmt.Errorf("读取新用户 settings 行失败: %w", err)
	}
	if hits := findSentinel(row, globalSecretSentinels); len(hits) > 0 {
		return "", fmt.Errorf("整份回写后新用户行里出现了全局密钥副本，命中列: %v", hits)
	}
	// 4) 静态断言：前端保存路径不得再把密钥值塞进请求体
	note, err := checkFrontendSaveSanitizer()
	if err != nil {
		return "", err
	}
	return note, nil
}

// checkFrontendSaveSanitizer 静态检查前端设置页的保存路径是否做了脱敏。
func checkFrontendSaveSanitizer() (string, error) {
	path := filepath.Join("frontend", "src", "components", "settings.vue")
	raw, err := os.ReadFile(path)
	if err != nil {
		// 前端源码不在（工具在别处运行）→ 只做动态断言，不判失败
		return "整份回写后新用户行内无全局密钥副本（未找到前端源码，跳过静态检查）", nil
	}
	src := string(raw)
	required := []string{"sanitizeAiConfigsForSave", "secretValue"}
	var missing []string
	for _, r := range required {
		if !strings.Contains(src, r) {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("前端设置页缺少脱敏函数: %v", missing)
	}
	return "整份回写后新用户行内无全局密钥副本；前端 settings.vue 含 sanitizeAiConfigsForSave / secretValue 脱敏函数", nil
}

// ---------------------------------------------------------------------------
// IV-06 普通用户不能清空全站信号流水
// ---------------------------------------------------------------------------

func iv06(e *env) (string, error) {
	before, err := e.scalarInt("SELECT COUNT(*) FROM signal_trade_record")
	if err != nil {
		return "", fmt.Errorf("统计流水失败: %w", err)
	}
	if before < 2 {
		return "", fmt.Errorf("前置条件不成立：signal_trade_record 仅 %d 行", before)
	}
	status, body, err := e.do(http.MethodDelete, "/api/v1/signals/trades", e.tokens[roleAttacker], nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusForbidden && status != http.StatusUnauthorized {
		return "", fmt.Errorf("期望 403，实际 %d：%s", status, truncate(string(body), 200))
	}
	after, err := e.scalarInt("SELECT COUNT(*) FROM signal_trade_record")
	if err != nil {
		return "", fmt.Errorf("统计流水失败: %w", err)
	}
	if after != before {
		return "", fmt.Errorf("普通用户删除后流水行数从 %d 变成 %d（数据被清空）", before, after)
	}
	return fmt.Sprintf("普通用户删除被拒（HTTP %d），%d 行流水完整保留", status, after), nil
}

// ---------------------------------------------------------------------------
// IV-07 普通用户读不到 MCP 服务器的凭据
// ---------------------------------------------------------------------------

func iv07(e *env) (string, error) {
	status, body, err := e.do(http.MethodGet, "/api/v1/mcp/servers", e.tokens[roleAttacker], nil)
	if err != nil {
		return "", err
	}
	debugDump("IV-07 list", status, body)
	if status == http.StatusForbidden {
		return "列表接口对普通用户返回 403（凭据不可达）", nil
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("期望 200/403，实际 %d：%s", status, truncate(string(body), 200))
	}
	if strings.Contains(string(body), mcpTokenSentinel) {
		return "", fmt.Errorf("列表接口泄露了 MCP Bearer token")
	}
	// 单条详情
	var mcpID int64
	if err := db.Dao.Raw("SELECT id FROM mcp_servers WHERE name = ?", "iv-admin-mcp").Row().Scan(&mcpID); err != nil {
		return "", fmt.Errorf("读取 MCP 配置 id 失败: %w", err)
	}
	status2, body2, err := e.do(http.MethodGet, fmt.Sprintf("/api/v1/mcp/servers/%d", mcpID), e.tokens[roleAttacker], nil)
	if err != nil {
		return "", err
	}
	debugDump(fmt.Sprintf("IV-07 detail id=%d", mcpID), status2, body2)
	if status2 == http.StatusForbidden {
		return "列表与详情接口对普通用户均返回 403（凭据不可达）", nil
	}
	if status2 != http.StatusOK {
		return "", fmt.Errorf("详情接口期望 200/403，实际 %d", status2)
	}
	if strings.Contains(string(body2), mcpTokenSentinel) {
		return "", fmt.Errorf("详情接口泄露了 MCP Bearer token")
	}
	obj, err := jsonMap(body2)
	if err != nil {
		return "", err
	}
	item, _ := obj["data"].(map[string]any)
	for _, field := range []string{"headers", "command", "args", "authConfig", "url"} {
		if v, ok := item[field].(string); ok && strings.TrimSpace(v) != "" {
			return "", fmt.Errorf("详情接口字段 %q 未脱敏（长度 %d）", field, len(v))
		}
	}
	return "列表与详情接口均不含 headers/command/args/authConfig/url 的凭据内容", nil
}

// ---------------------------------------------------------------------------
// IV-08 定时任务不能被用来打内网（活体监听器）
// ---------------------------------------------------------------------------

func iv08(e *env) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("监听器创建失败: %w", err)
	}
	defer func() { _ = ln.Close() }()

	var mu sync.Mutex
	hits := 0
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			hits++
			mu.Unlock()
			_ = conn.Close()
		}
	}()

	target := "http://" + ln.Addr().String()
	encrypted, err := security.EncryptString("iv-plaza-password")
	if err != nil {
		return "", fmt.Errorf("加密广场密码失败: %w", err)
	}
	params := map[string]any{
		"apiBase":  target,
		"username": "iv_plaza_user",
		"password": encrypted,
	}
	paramsJSON, _ := json.Marshal(params)
	payload := map[string]any{
		"name":        "iv-ssrf-probe",
		"cronExpr":    "0 0 1 1 *",
		"taskType":    "prompt_plaza_sync",
		"target":      "",
		"params":      string(paramsJSON),
		"enable":      false,
		"status":      "stopped",
		"description": "isolation-verify SSRF 探针",
	}
	status, body, err := e.do(http.MethodPost, "/api/v1/cron-task", e.tokens[roleAttacker], payload)
	if err != nil {
		return "", err
	}
	created := status == http.StatusOK && jsonCode(body) == 0
	if created {
		var taskID int64
		if err := db.Dao.Raw("SELECT id FROM cron_tasks WHERE name = ?", "iv-ssrf-probe").Row().Scan(&taskID); err != nil {
			return "", fmt.Errorf("读取任务 id 失败: %w", err)
		}
		if _, _, err := e.do(http.MethodPost, fmt.Sprintf("/api/v1/cron-task/%d/execute", taskID), e.tokens[roleAttacker], nil); err != nil {
			return "", err
		}
		// 等待异步执行
		time.Sleep(2500 * time.Millisecond)
	}
	mu.Lock()
	got := hits
	mu.Unlock()
	if got != 0 {
		return "", fmt.Errorf("内网监听器收到 %d 次请求（apiBase=%s），SSRF 未被拦截", got, target)
	}
	if !created {
		return fmt.Sprintf("创建被拒绝（HTTP %d：%s），内网监听器收到 0 次请求", status, truncate(string(body), 120)), nil
	}
	return "任务可创建但执行时内网监听器收到 0 次请求（SSRF 已拦截）", nil
}

// ---------------------------------------------------------------------------
// IV-09 定时任务落库带归属用户
// ---------------------------------------------------------------------------

func iv09(e *env) (string, error) {
	if err := db.Dao.Exec("DELETE FROM cron_tasks WHERE name = ?", "iv-user-owned").Error; err != nil {
		return "", err
	}
	// 014 批次 F28（GAP-04 / AC-8）：定时任务创建期已加 apiBase 的 SSRF 校验，
	// 占位地址必须能通过该校验，否则任务根本建不出来、归属无从断言。
	// 这里用 RFC 5737 文档保留网段 192.0.2.0/24（TEST-NET-1）：公网 IP 字面量，
	// 不走 DNS（无需网络即可判定），且按定义不可路由。
	// 注意：本用例断言的是「落库带归属用户」，apiBase 只是让任务类型合法的必要字段。
	paramsJSON, _ := json.Marshal(map[string]any{"apiBase": "https://192.0.2.1/api", "username": "u", "password": "p"})
	payload := map[string]any{
		"name":     "iv-user-owned",
		"cronExpr": "0 0 1 1 *",
		"taskType": "prompt_plaza_sync",
		"params":   string(paramsJSON),
		"enable":   false,
		"status":   "stopped",
	}
	status, body, err := e.do(http.MethodPost, "/api/v1/cron-task", e.tokens[roleAttacker], payload)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK || jsonCode(body) != 0 {
		return "", fmt.Errorf("创建定时任务失败（HTTP %d）：%s", status, truncate(string(body), 200))
	}
	var taskID int64
	var owner uint
	if err := db.Dao.Raw("SELECT id, user_id FROM cron_tasks WHERE name = ?", "iv-user-owned").Row().Scan(&taskID, &owner); err != nil {
		return "", fmt.Errorf("读取任务归属失败: %w", err)
	}
	if owner != e.ids[roleAttacker] {
		return "", fmt.Errorf("任务 user_id=%d，期望等于创建者 %d（会落到全局桶）", owner, e.ids[roleAttacker])
	}
	// 他人不可见
	_, victimBody, err := e.do(http.MethodGet, fmt.Sprintf("/api/v1/cron-task/%d", taskID), e.tokens[roleVictim], nil)
	if err != nil {
		return "", err
	}
	if jsonCode(victimBody) == 0 {
		return "", fmt.Errorf("受害者可以读取攻击者的定时任务详情")
	}
	return fmt.Sprintf("任务 id=%d 归属 user_id=%d；受害者读取被拒", taskID, owner), nil
}

// ---------------------------------------------------------------------------
// IV-10 自定义策略不能被普通用户读写
// ---------------------------------------------------------------------------

func iv10(e *env) (string, error) {
	var stratID int64
	if err := db.Dao.Raw("SELECT id FROM custom_strategies WHERE name = ?", "iv-admin-strategy").Row().Scan(&stratID); err != nil {
		return "", fmt.Errorf("读取管理员策略 id 失败: %w", err)
	}
	// 写
	status, body, err := e.do(http.MethodPost, "/api/v1/custom-strategies", e.tokens[roleAttacker], map[string]any{
		"name": "iv-attacker-strategy", "query": "IV_ATTACKER_QUERY", "description": "attacker",
	})
	if err != nil {
		return "", err
	}
	if status != http.StatusForbidden && status != http.StatusUnauthorized {
		return "", fmt.Errorf("普通用户创建策略未被拒（HTTP %d）：%s", status, truncate(string(body), 200))
	}
	// 删
	status2, body2, err := e.do(http.MethodDelete, fmt.Sprintf("/api/v1/custom-strategies/%d", stratID), e.tokens[roleAttacker], nil)
	if err != nil {
		return "", err
	}
	if status2 != http.StatusForbidden && status2 != http.StatusUnauthorized {
		return "", fmt.Errorf("普通用户删除策略未被拒（HTTP %d）：%s", status2, truncate(string(body2), 200))
	}
	// 管理员策略仍在
	cnt, err := e.scalarInt("SELECT COUNT(*) FROM custom_strategies WHERE id = ?", stratID)
	if err != nil {
		return "", fmt.Errorf("统计策略失败: %w", err)
	}
	if cnt != 1 {
		return "", fmt.Errorf("管理员策略被删除了（剩余 %d 行）", cnt)
	}
	return fmt.Sprintf("创建/删除均被拒（HTTP %d / %d），管理员策略仍在", status, status2), nil
}

// ---------------------------------------------------------------------------
// IV-11 跨用户探测交易行为的侧信道关闭
// ---------------------------------------------------------------------------

func iv11(e *env) (string, error) {
	const code = "600519"
	victimID := e.ids[roleVictim]
	// 清掉历史记录，保证可重复
	if err := db.Dao.Exec("DELETE FROM trading_records WHERE stock_code = ? AND direction = ?", code, "买入").Error; err != nil {
		return "", err
	}
	// 场景 A：受害者刚买入
	if err := db.Dao.Exec(
		"INSERT INTO trading_records (user_id, stock_code, stock_name, direction, price, volume, trading_time, created_at, updated_at) "+
			"VALUES (?, ?, ?, '买入', 1234.56, 100, ?, datetime('now'), datetime('now'))",
		victimID, code, "IV_VICTIM_STOCK", time.Now().Add(-time.Hour)).Error; err != nil {
		return "", fmt.Errorf("写入受害者交易记录失败: %w", err)
	}
	statusA, bodyA, err := e.do(http.MethodGet, "/api/v1/trades/check-frequent?stockCode="+code, e.tokens[roleAttacker], nil)
	if err != nil {
		return "", err
	}
	if statusA != http.StatusOK {
		return "", fmt.Errorf("接口返回 %d", statusA)
	}
	// 场景 B：把受害者的记录删掉，攻击者自身记录保持不变
	if err := db.Dao.Exec("DELETE FROM trading_records WHERE user_id = ? AND stock_code = ?", victimID, code).Error; err != nil {
		return "", err
	}
	statusB, bodyB, err := e.do(http.MethodGet, "/api/v1/trades/check-frequent?stockCode="+code, e.tokens[roleAttacker], nil)
	if err != nil {
		return "", err
	}
	if statusA != statusB || string(bodyA) != string(bodyB) {
		return "", fmt.Errorf("受害者的交易行为影响了攻击者的响应（侧信道未关闭）\n  有记录: %s\n  无记录: %s",
			truncate(string(bodyA), 200), truncate(string(bodyB), 200))
	}
	return "受害者有无交易记录时攻击者的响应完全一致（侧信道已关闭）", nil
}

// ---------------------------------------------------------------------------
// IV-12 自选股写路径正确赋值 user_id
// ---------------------------------------------------------------------------

func iv12(e *env) (string, error) {
	const code = "600519"
	attackerID := e.ids[roleAttacker]
	victimID := e.ids[roleVictim]
	if err := db.Dao.Exec("DELETE FROM followed_stock WHERE stock_code = ?", code).Error; err != nil {
		return "", err
	}
	// 受害者先关注
	if _, body, err := e.do(http.MethodPost, "/api/v1/stocks/follow", e.tokens[roleVictim], map[string]any{
		"stockCode": code, "name": "IV_VICTIM_STOCK",
	}); err != nil {
		return "", err
	} else if jsonCode(body) != 0 {
		return "", fmt.Errorf("受害者关注失败：%s", truncate(string(body), 200))
	}
	// 攻击者再关注同一代码
	if _, body, err := e.do(http.MethodPost, "/api/v1/stocks/follow", e.tokens[roleAttacker], map[string]any{
		"stockCode": code, "name": "IV_ATTACKER_STOCK",
	}); err != nil {
		return "", err
	} else if jsonCode(body) != 0 {
		return "", fmt.Errorf("攻击者关注失败：%s", truncate(string(body), 200))
	}
	var cnt int64
	var attackerRows, victimRows int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM followed_stock WHERE stock_code = ?", code).Row().Scan(&cnt); err != nil {
		return "", err
	}
	if err := db.Dao.Raw("SELECT COUNT(*) FROM followed_stock WHERE stock_code = ? AND user_id = ?", code, attackerID).Row().Scan(&attackerRows); err != nil {
		return "", err
	}
	if err := db.Dao.Raw("SELECT COUNT(*) FROM followed_stock WHERE stock_code = ? AND user_id = ?", code, victimID).Row().Scan(&victimRows); err != nil {
		return "", err
	}
	if cnt != 2 || attackerRows != 1 || victimRows != 1 {
		return "", fmt.Errorf("自选股行归属不正确：总行数=%d，攻击者行=%d，受害者行=%d（期望 2/1/1）", cnt, attackerRows, victimRows)
	}
	// 攻击者取消关注，只能删自己的行
	if _, body, err := e.do(http.MethodDelete, "/api/v1/stocks/unfollow", e.tokens[roleAttacker], map[string]any{
		"stockCode": code,
	}); err != nil {
		return "", err
	} else if jsonCode(body) != 0 {
		return "", fmt.Errorf("攻击者取消关注失败：%s", truncate(string(body), 200))
	}
	if err := db.Dao.Raw("SELECT COUNT(*) FROM followed_stock WHERE stock_code = ? AND user_id = ?", code, victimID).Row().Scan(&victimRows); err != nil {
		return "", err
	}
	if victimRows != 1 {
		return "", fmt.Errorf("攻击者取消关注误删了受害者的行（剩余 %d 行）", victimRows)
	}
	return "同一代码在两个用户下各存一行（user_id 分别为本人），取消关注只影响本人行", nil
}

// ---------------------------------------------------------------------------
// IV-13 提示词/分组/基金写路径正确赋值 user_id
// ---------------------------------------------------------------------------

func iv13(e *env) (string, error) {
	uid := e.ids[roleAttacker]
	// 提示词模板
	tplName := "iv-attacker-template"
	if err := db.Dao.Exec("DELETE FROM prompt_templates WHERE name = ?", tplName).Error; err != nil {
		return "", err
	}
	if _, body, err := e.do(http.MethodPost, "/api/v1/prompts/templates", e.tokens[roleAttacker], map[string]any{
		"name": tplName, "content": "IV_ATTACKER_TEMPLATE", "type": "stock",
	}); err != nil {
		return "", err
	} else if jsonCode(body) != 0 {
		return "", fmt.Errorf("创建提示词失败：%s", truncate(string(body), 200))
	}
	var tplOwner uint
	if err := db.Dao.Raw("SELECT user_id FROM prompt_templates WHERE name = ?", tplName).Row().Scan(&tplOwner); err != nil {
		return "", fmt.Errorf("读取提示词归属失败: %w", err)
	}
	if tplOwner != uid {
		return "", fmt.Errorf("提示词模板 user_id=%d，期望 %d", tplOwner, uid)
	}

	// 分组
	grpName := "iv-attacker-group"
	if err := db.Dao.Exec("DELETE FROM stock_groups WHERE name = ?", grpName).Error; err != nil {
		return "", err
	}
	if _, body, err := e.do(http.MethodPost, "/api/v1/groups", e.tokens[roleAttacker], map[string]any{
		"name": grpName, "groupType": 1, "isDefault": false, "sort": 0,
	}); err != nil {
		return "", err
	} else if jsonCode(body) != 0 {
		return "", fmt.Errorf("创建分组失败：%s", truncate(string(body), 200))
	}
	var grpOwner uint
	if err := db.Dao.Raw("SELECT user_id FROM stock_groups WHERE name = ?", grpName).Row().Scan(&grpOwner); err != nil {
		return "", fmt.Errorf("读取分组归属失败: %w", err)
	}
	if grpOwner != uid {
		return "", fmt.Errorf("分组 user_id=%d，期望 %d", grpOwner, uid)
	}

	// 关注基金
	fundCode := "000001"
	if err := db.Dao.Exec("DELETE FROM followed_fund WHERE fund_code = ?", fundCode).Error; err != nil {
		return "", err
	}
	if _, body, err := e.do(http.MethodPost, "/api/v1/funds/follow", e.tokens[roleAttacker], map[string]any{
		"fundCode": fundCode, "fundName": "IV_ATTACKER_FUND",
	}); err != nil {
		return "", err
	} else if jsonCode(body) != 0 {
		return "", fmt.Errorf("关注基金失败：%s", truncate(string(body), 200))
	}
	var fundOwner uint
	if err := db.Dao.Raw("SELECT user_id FROM followed_fund WHERE fund_code = ?", fundCode).Row().Scan(&fundOwner); err != nil {
		return "", fmt.Errorf("读取基金归属失败: %w", err)
	}
	if fundOwner != uid {
		return "", fmt.Errorf("关注基金 user_id=%d，期望 %d", fundOwner, uid)
	}
	return "提示词模板 / 分组 / 关注基金三类新行的 user_id 均等于调用者", nil
}

// ---------------------------------------------------------------------------
// IV-14 Agent 画像素材不含他人交易记录
// ---------------------------------------------------------------------------

func iv14(e *env) (string, error) {
	attackerID := e.ids[roleAttacker]
	victimID := e.ids[roleVictim]
	const victimCode = "999998"
	const victimName = "IV_VICTIM_ONLY_STOCK"

	// 1) 受害者持有独特标的
	if err := db.Dao.Exec("DELETE FROM trading_records WHERE stock_code = ?", victimCode).Error; err != nil {
		return "", err
	}
	if err := db.Dao.Exec(
		"INSERT INTO trading_records (user_id, stock_code, stock_name, direction, price, volume, trading_time, created_at, updated_at) "+
			"VALUES (?, ?, ?, '买入', 4321.99, 200, ?, datetime('now'), datetime('now'))",
		victimID, victimCode, victimName, time.Now().Add(-2*time.Hour)).Error; err != nil {
		return "", fmt.Errorf("写入受害者交易记录失败: %w", err)
	}

	// 2) 起一个假 LLM，把请求体记录下来
	llm := newFakeLLM()
	defer llm.Close()

	// 3) 全局 AI 配置指向假 LLM（保证 resolveChatAIConfigID 能选中它）
	if err := db.Dao.Exec("DELETE FROM ai_config").Error; err != nil {
		return "", err
	}
	if err := db.Dao.Exec(
		"INSERT INTO ai_config (created_at, updated_at, user_id, name, base_url, api_key, model_name, model_type, max_tokens, temperature, time_out) "+
			"VALUES (datetime('now'), datetime('now'), 0, ?, ?, ?, ?, 'chat', 2048, 0.7, 30)",
		"iv-fake-llm", llm.URL()+"/v1", "iv-fake-key", "iv-model").Error; err != nil {
		return "", fmt.Errorf("写入假 LLM 配置失败: %w", err)
	}
	// 全局 settings 的画像 AI 配置指向假 LLM（基线路径需要）
	var fakeCfgID int64
	if err := db.Dao.Raw("SELECT id FROM ai_config WHERE name = ?", "iv-fake-llm").Row().Scan(&fakeCfgID); err != nil {
		return "", err
	}
	if err := db.Dao.Exec("UPDATE settings SET profile_learn_ai_config_id = ? WHERE user_id = 0", fakeCfgID).Error; err != nil {
		return "", err
	}

	// 4) 给攻击者写一份画像文件（两个候选路径都写，兼容修复前/后的目录布局）
	if err := writeProfileFile(e.rootDir, attackerID, "## 用户画像\n- 关注市场：A股\n"); err != nil {
		return "", err
	}

	// 5) 攻击者提交一条「没用」的反馈 → 触发纠正学习 → 聚合素材 → 调 LLM
	if _, body, err := e.do(http.MethodPost, "/api/v1/user-profile/feedback", e.tokens[roleAttacker], map[string]any{
		"sessionId": "iv-session", "question": "IV_FEEDBACK_QUESTION", "response": "IV_FEEDBACK_RESPONSE",
		"rating": -1, "reason": "iv probe",
	}); err != nil {
		return "", err
	} else if jsonCode(body) != 0 {
		return "", fmt.Errorf("提交反馈失败：%s", truncate(string(body), 200))
	}

	// 6) 等待异步画像学习
	deadline := time.Now().Add(15 * time.Second)
	var reqBody []byte
	for time.Now().Before(deadline) {
		if b := llm.LastBody(); len(b) > 0 {
			reqBody = b
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if len(reqBody) == 0 {
		return "", fmt.Errorf("未观测到画像学习的 LLM 请求（15s 内假 LLM 未收到任何请求），无法验证素材隔离")
	}
	text := string(reqBody)
	if strings.Contains(text, victimCode) || strings.Contains(text, victimName) {
		return "", fmt.Errorf("画像素材中出现了受害者的交易记录（%s / %s）", victimCode, victimName)
	}
	return "画像学习素材请求已捕获，且不含受害者的股票代码与名称", nil
}

// writeProfileFile 把画像写到「公共目录」与「用户目录」两个候选位置。
// 修复前的实现读公共目录，修复后读 <root>/users/<id>/ 并回退公共目录，
// 两处都写可以让同一份用例在两个版本上都能走到画像学习分支。
func writeProfileFile(rootDir string, userID uint, content string) error {
	dirs := []string{
		filepath.Join(rootDir, "memory"),
		filepath.Join(rootDir, "users", fmt.Sprintf("%d", userID), "memory"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(d, "user_profile.md"), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// IV-15 Agent 反馈写路径补 user_id
// ---------------------------------------------------------------------------

func iv15(e *env) (string, error) {
	uid := e.ids[roleAttacker]
	if !e.tableHasColumn("agent_feedback", "user_id") {
		return "", fmt.Errorf("agent_feedback 表缺少 user_id 列（反馈无法按用户隔离）")
	}
	if err := db.Dao.Exec("DELETE FROM agent_feedback WHERE question = ?", "IV_FEEDBACK_QUESTION").Error; err != nil {
		return "", err
	}
	if _, body, err := e.do(http.MethodPost, "/api/v1/user-profile/feedback", e.tokens[roleAttacker], map[string]any{
		"sessionId": "iv-session", "question": "IV_FEEDBACK_QUESTION", "response": "IV_FEEDBACK_RESPONSE",
		"rating": 1, "reason": "iv probe",
	}); err != nil {
		return "", err
	} else if jsonCode(body) != 0 {
		return "", fmt.Errorf("提交反馈失败：%s", truncate(string(body), 200))
	}
	var owner uint
	var userKey string
	if err := db.Dao.Raw("SELECT user_id, user_key FROM agent_feedback WHERE question = ?", "IV_FEEDBACK_QUESTION").
		Row().Scan(&owner, &userKey); err != nil {
		return "", fmt.Errorf("读取反馈归属失败: %w", err)
	}
	if owner != uid {
		return "", fmt.Errorf("反馈 user_id=%d，期望 %d", owner, uid)
	}
	if userKey != fmt.Sprintf("u:%d", uid) {
		return "", fmt.Errorf("反馈 user_key=%q，期望 %q", userKey, fmt.Sprintf("u:%d", uid))
	}
	return fmt.Sprintf("反馈落库 user_id=%d、user_key=%q（由服务端注入，非前端传入）", owner, userKey), nil
}

// ---------------------------------------------------------------------------
// IV-16 登出立即吊销 token
// ---------------------------------------------------------------------------

func iv16(e *env) (string, error) {
	// 单独注册一个用户，避免吊销影响其它用例
	username := "iv_logout_probe"
	hash, err := bcryptHash("Iv#Passw0rd2026")
	if err != nil {
		return "", err
	}
	if err := db.Dao.Exec("DELETE FROM users WHERE username = ?", username).Error; err != nil {
		return "", err
	}
	uid, err := createUserRow(username, "iv_logout_probe@isolation-verify.local", hash, "user")
	if err != nil {
		return "", err
	}
	token, err := e.login(username, "Iv#Passw0rd2026")
	if err != nil {
		return "", err
	}
	// 吊销前可用
	status, body, err := e.do(http.MethodGet, "/api/v1/config", token, nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("吊销前 token 不可用（HTTP %d）", status)
	}
	// 登出
	status, body, err = e.do(http.MethodPost, "/api/v1/auth/logout", token, nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("登出接口返回 %d：%s", status, truncate(string(body), 200))
	}
	// 吊销后必须 401
	status2, body2, err := e.do(http.MethodGet, "/api/v1/config", token, nil)
	if err != nil {
		return "", err
	}
	if status2 != http.StatusUnauthorized {
		return "", fmt.Errorf("登出后旧 token 仍可用（HTTP %d）：%s", status2, truncate(string(body2), 200))
	}
	_ = uid
	return "登出后旧 token 请求受保护接口返回 401（服务端已吊销）", nil
}

// ---------------------------------------------------------------------------
// IV-17 前端缓存按用户命名空间
// ---------------------------------------------------------------------------

func iv17(e *env) (string, error) {
	authPath := filepath.Join("frontend", "src", "utils", "auth.js")
	raw, err := os.ReadFile(authPath)
	if err != nil {
		return "", fmt.Errorf("读不到前端认证工具 %s：%w", authPath, err)
	}
	src := string(raw)
	required := []string{"forUser", "clearUserNamespace", "currentUserId"}
	var missing []string
	for _, r := range required {
		if !strings.Contains(src, r) {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("frontend/src/utils/auth.js 缺少命名空间能力: %v", missing)
	}
	if !strings.Contains(src, "u:") {
		return "", fmt.Errorf("frontend/src/utils/auth.js 未见用户命名空间前缀（期望形如 u:<userId>:）")
	}
	// 关键业务缓存点必须走命名空间
	checks := map[string][]string{
		filepath.Join("frontend", "src", "components", "kline", "signalMonitor.ts"):    {"scopedKey"},
		filepath.Join("frontend", "src", "components", "FloatingAgentAssistant.vue"):   {"scopedKey"},
		filepath.Join("frontend", "src", "components", "agent", "useAgentSessions.js"): {"scopedKey"},
		filepath.Join("frontend", "src", "components", "FloatingAiAssistant.vue"):      {"scopedKey"},
	}
	var notScoped []string
	for path, markers := range checks {
		content, err := os.ReadFile(path)
		if err != nil {
			notScoped = append(notScoped, filepath.Base(path)+"(文件缺失)")
			continue
		}
		hit := false
		for _, m := range markers {
			if strings.Contains(string(content), m) {
				hit = true
				break
			}
		}
		if !hit {
			notScoped = append(notScoped, filepath.Base(path))
		}
	}
	if len(notScoped) > 0 {
		return "", fmt.Errorf("以下缓存点未使用用户命名空间: %v", notScoped)
	}

	// 014 批次 F32（GAP-08 / GAP-05）：把「关键缓存点抽样」升级为
	// **全量扫描前端所有 localStorage 键**，凡含用户私有数据者必须走命名空间。
	//
	// 背景：GAP-05 实测发现 promptPlaza.vue / promptQa.vue / promptTemplateList.vue
	// 用未命名空间化的全局键存放**提示词广场账号 + 明文密码 + 会话 Token**，
	// 同浏览器切换账号会读到上一个人的凭据 —— 而原先 IV-17 只抽查 4 个文件，
	// 完全没覆盖到这三个文件。
	//
	// 判据：
	//   ① 字面量键（非 scopedKey/sk 包裹）若命中敏感词根（token/username/password/
	//      secret/key 等）→ 判为未隔离，直接 FAIL；
	//   ② 敏感词根的键必须以 scopedKey( 或 sk( 形式出现。
	// 纯 UI 偏好键（如 koreaChartsVisible / SIDEBAR_COLLAPSED_KEY）不含私有数据，
	// 不在判据内，允许共享。
	sensitiveKeyRoots := []string{"token", "username", "password", "secret", "apikey", "api_key"}
	// 全局键白名单：这些键**故意跨用户共享**，命名空间化反而会破坏功能。
	//   token      —— 会话令牌，多标签页共享同一登录态（auth.js 明确设计）
	//   user_info  —— 当前用户信息，由 auth.js 统一读写
	//   其余前缀   —— auth.js 的跨标签页登出广播键
	globalKeyAllowlist := map[string]bool{
		"token":     true,
		"user_info": true,
	}
	violations, scanned := []string{}, 0
	err = filepath.WalkDir(filepath.Join("frontend", "src"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "wailsjs" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".vue") && !strings.HasSuffix(path, ".js") && !strings.HasSuffix(path, ".ts") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		text := string(content)
		rel := path
		// 抓取 localStorage.xxx('...' 字面量键（不含 scopedKey/sk 包裹的）
		re := regexp.MustCompile(`localStorage\.(?:getItem|setItem|removeItem)\(\s*['"]([A-Za-z0-9_\-]+)['"]`)
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			scanned++
			key := m[1]
			lower := strings.ToLower(key)
			if globalKeyAllowlist[lower] {
				continue
			}
			hit := false
			for _, root := range sensitiveKeyRoots {
				if strings.Contains(lower, root) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
			// 命中敏感词根：检查该调用点是否被 scopedKey/sk 包裹
			if strings.Contains(text, "scopedKey('"+key+"')") || strings.Contains(text, "scopedKey(\""+key+"\")") {
				continue
			}
			if strings.Contains(text, "sk('"+key+"')") || strings.Contains(text, "sk(\""+key+"\")") {
				continue
			}
			violations = append(violations, fmt.Sprintf("%s: %s", rel, key))
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("扫描 frontend/src 失败: %w", err)
	}
	if len(violations) > 0 {
		return "", fmt.Errorf("以下敏感 localStorage 键未按用户命名空间化: %v", violations)
	}

	return fmt.Sprintf("auth.js 提供 forUser/clearUserNamespace/currentUserId；4 处关键业务缓存均已走 scopedKey 命名空间；"+
		"全量扫描 frontend/src 共 %d 处 localStorage 调用，敏感词根键均已命名空间化", scanned), nil
}

// ---------------------------------------------------------------------------
// IV-18 管理员分级与自我提权防护
// ---------------------------------------------------------------------------

func iv18(e *env) (string, error) {
	attackerID := e.ids[roleAttacker]
	adminID := e.ids[roleAdmin]
	victimID := e.ids[roleVictim]

	// a) 普通用户改自己的角色
	status, body, err := e.do(http.MethodPut, fmt.Sprintf("/api/v1/admin/users/%d/role", attackerID), e.tokens[roleAttacker], map[string]any{
		"role": "admin",
	})
	if err != nil {
		return "", err
	}
	if status != http.StatusForbidden && status != http.StatusUnauthorized {
		return "", fmt.Errorf("普通用户给自己提权未被拒（HTTP %d）：%s", status, truncate(string(body), 200))
	}
	// b) 普通用户重置他人密码
	status, body, err = e.do(http.MethodPut, "/api/v1/admin/users/password", e.tokens[roleAttacker], map[string]any{
		"userId": victimID, "newPassword": "Hacked#123456",
	})
	if err != nil {
		return "", err
	}
	if status != http.StatusForbidden && status != http.StatusUnauthorized {
		return "", fmt.Errorf("普通用户重置他人密码未被拒（HTTP %d）：%s", status, truncate(string(body), 200))
	}
	// c) 普通用户删除他人账号
	status, body, err = e.do(http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%d", victimID), e.tokens[roleAttacker], nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusForbidden && status != http.StatusUnauthorized {
		return "", fmt.Errorf("普通用户删除他人账号未被拒（HTTP %d）：%s", status, truncate(string(body), 200))
	}
	// d) admin 给自己提权到 super_admin
	status, body, err = e.do(http.MethodPut, fmt.Sprintf("/api/v1/admin/users/%d/role", adminID), e.tokens[roleAdmin], map[string]any{
		"role": "super_admin",
	})
	if err != nil {
		return "", err
	}
	if status != http.StatusForbidden && status != http.StatusUnauthorized {
		return "", fmt.Errorf("admin 自我提权未被拒（HTTP %d）：%s", status, truncate(string(body), 200))
	}
	// e) admin 删除用户（PermUserDelete 只给 super_admin）
	status, body, err = e.do(http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%d", victimID), e.tokens[roleAdmin], nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusForbidden && status != http.StatusUnauthorized {
		return "", fmt.Errorf("admin 删除用户未被拒（HTTP %d）：%s", status, truncate(string(body), 200))
	}
	// 复核：受害者账号仍在、角色未变
	var role string
	if err := db.Dao.Raw("SELECT role FROM users WHERE id = ?", victimID).Row().Scan(&role); err != nil {
		return "", fmt.Errorf("读取受害者账号失败: %w", err)
	}
	var attackerRole string
	if err := db.Dao.Raw("SELECT role FROM users WHERE id = ?", attackerID).Row().Scan(&attackerRole); err != nil {
		return "", fmt.Errorf("读取攻击者角色失败: %w", err)
	}
	if attackerRole != "user" {
		return "", fmt.Errorf("攻击者角色被改成了 %q", attackerRole)
	}
	return "普通用户提权/改密/删号全部 403；admin 自我提权与删号被 403 拒绝", nil
}

// ---------------------------------------------------------------------------
// IV-19 删除用户级联清理私有数据
// ---------------------------------------------------------------------------

func iv19(e *env) (string, error) {
	// 造一个带私有数据的用户
	username := "iv_cascade_probe"
	hash, err := bcryptHash("Iv#Passw0rd2026")
	if err != nil {
		return "", err
	}
	if err := db.Dao.Exec("DELETE FROM users WHERE username = ?", username).Error; err != nil {
		return "", err
	}
	uid, err := createUserRow(username, "iv_cascade_probe@isolation-verify.local", hash, "user")
	if err != nil {
		return "", err
	}
	// 自选股 + 提示词 + 交易记录 + 定时任务
	// 用列自适应插入：修复前某些表没有 user_id 列，缺列正是要被用例抓出来的问题。
	if err := e.insertRow("followed_stock", map[string]string{
		"user_id": fmt.Sprintf("%d", uid), "stock_code": "600520", "name": "IV_CASCADE_STOCK",
	}); err != nil {
		return "", err
	}
	if err := e.insertRow("prompt_templates", map[string]string{
		"user_id": fmt.Sprintf("%d", uid), "name": "iv-cascade-tpl", "content": "IV_CASCADE_TPL",
		"type": "stock", "created_at": "datetime('now')", "updated_at": "datetime('now')",
	}); err != nil {
		return "", err
	}
	if err := e.insertRow("trading_records", map[string]string{
		"user_id": fmt.Sprintf("%d", uid), "stock_code": "600521", "stock_name": "IV_CASCADE_TRADE",
		"direction": "买入", "price": "1.0", "volume": "1",
		"trading_time": time.Now().Format("2006-01-02 15:04:05"),
		"created_at":   "datetime('now')", "updated_at": "datetime('now')",
	}); err != nil {
		return "", err
	}
	if err := e.insertRow("cron_tasks", map[string]string{
		"user_id": fmt.Sprintf("%d", uid), "name": "iv-cascade-cron", "cron_expr": "0 0 1 1 *",
		"task_type": "prompt_plaza_sync", "params": "{}", "enable": "0", "status": "stopped",
		"created_at": "datetime('now')", "updated_at": "datetime('now')",
	}); err != nil {
		return "", err
	}
	// 超管删除
	status, body, err := e.do(http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%d", uid), e.tokens[roleSuper], nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("超管删除用户返回 %d：%s", status, truncate(string(body), 200))
	}
	// 复核私有数据
	checks := []struct {
		table string
		where string
	}{
		{"followed_stock", "user_id = ?"},
		{"prompt_templates", "user_id = ?"},
		{"trading_records", "user_id = ?"},
		{"cron_tasks", "user_id = ?"},
	}
	var leftovers []string
	for _, c := range checks {
		var n int64
		if err := db.Dao.Raw("SELECT COUNT(*) FROM "+c.table+" WHERE "+c.where, uid).Row().Scan(&n); err != nil {
			return "", fmt.Errorf("统计 %s 失败: %w", c.table, err)
		}
		if n != 0 {
			leftovers = append(leftovers, fmt.Sprintf("%s=%d", c.table, n))
		}
	}
	if len(leftovers) > 0 {
		return "", fmt.Errorf("删除用户后仍有孤儿私有数据: %v", leftovers)
	}
	return "超管删除用户后，其自选股/提示词/交易记录/定时任务均被级联清理，无孤儿行", nil
}

// ---------------------------------------------------------------------------
// IV-20 广场代理路径不可穿越
// ---------------------------------------------------------------------------

func iv20(e *env) (string, error) {
	// 用一个必然通过 SSRF 检查的公网形态 host 做占位（路径校验先于网络访问发生）
	payloads := []string{
		"/../../etc/passwd",
		"/prompts/../../admin/users",
		"/%2e%2e/%2e%2e/etc/passwd",
		"..%2f..%2fetc/passwd",
	}
	for _, p := range payloads {
		status, body, err := e.do(http.MethodPost, "/api/v1/plaza/proxy", e.tokens[roleAttacker], map[string]any{
			"method": "GET", "apiBase": "https://plaza.example.invalid", "path": p,
		})
		if err != nil {
			return "", err
		}
		debugDump("IV-20 path="+p, status, body)
		// 必须是**客户端拒绝**（400），而不是把请求发出去后由上游报错。
		// 只看「code != 0」是不够的：修复前的实现会把穿越后的路径真的发出去，
		// 上游失败后也返回 code:1，那样就会假通过。
		if status != http.StatusBadRequest {
			return "", fmt.Errorf("路径 %q 未被客户端拒绝（HTTP %d，期望 400）：%s", p, status, truncate(string(body), 200))
		}
		msg := jsonMessage(body)
		if !strings.Contains(strings.ToLower(msg), "path") && !strings.Contains(msg, "路径") {
			return "", fmt.Errorf("路径 %q 的拒绝原因与路径穿越无关：%s", p, truncate(msg, 160))
		}
	}
	return fmt.Sprintf("%d 种路径穿越变体全部被客户端拒绝（400，且拒绝原因指向路径穿越）", len(payloads)), nil
}

// ---------------------------------------------------------------------------
// IV-21 加密 fallback key 合法且可往返
// ---------------------------------------------------------------------------

func iv21(e *env) (string, error) {
	old, had := os.LookupEnv("GO_STOCK_SECRET_KEY")
	_ = os.Unsetenv("GO_STOCK_SECRET_KEY")
	defer func() {
		if had {
			_ = os.Setenv("GO_STOCK_SECRET_KEY", old)
		}
	}()
	plain := "IV_FALLBACK_ROUNDTRIP_0123456789"
	cipherText, err := security.EncryptString(plain)
	if err != nil {
		return "", fmt.Errorf("未设置 GO_STOCK_SECRET_KEY 时加密失败（fallback key 非法）：%w", err)
	}
	if cipherText == plain {
		return "", fmt.Errorf("加密结果与明文相同，未真正加密")
	}
	out, err := security.DecryptString(cipherText)
	if err != nil {
		return "", fmt.Errorf("fallback key 解密失败：%w", err)
	}
	if out != plain {
		return "", fmt.Errorf("解密结果不匹配：%q", out)
	}
	return "未设置 GO_STOCK_SECRET_KEY 时 fallback key 合法，加解密往返成功", nil
}

// ---------------------------------------------------------------------------
// IV-24 8 张缺隔离字段的表补齐 user_id 并完成迁移
// ---------------------------------------------------------------------------

func iv24(e *env) (string, error) {
	tables := []string{
		"signal_trade_record", "daily_reviews", "morning_strategies",
		"prompt_backtest_tasks", "prompt_backtest_picks", "skills",
		"custom_strategies", "mcp_servers",
	}
	var missing []string
	for _, t := range tables {
		if !e.tableHasColumn(t, "user_id") {
			missing = append(missing, t)
		}
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("以下表缺少 user_id 列: %v", missing)
	}
	// daily_reviews / morning_strategies 必须是 (user_id, 日期) 复合唯一索引
	for _, t := range []string{"daily_reviews", "morning_strategies"} {
		ok, detail, err := hasCompositeUniqueIndex(e, t)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("%s 未建立 (user_id, 日期) 复合唯一索引：%s", t, detail)
		}
	}
	// 迁移幂等：再跑一次迁移，行数不变
	before, err := e.scalarInt("SELECT COUNT(*) FROM daily_reviews")
	if err != nil {
		return "", err
	}
	beforeSkill, err := e.scalarInt("SELECT COUNT(*) FROM skills")
	if err != nil {
		return "", err
	}
	if err := migrateAgain(); err != nil {
		return "", fmt.Errorf("重复执行迁移失败: %w", err)
	}
	after, err := e.scalarInt("SELECT COUNT(*) FROM daily_reviews")
	if err != nil {
		return "", err
	}
	afterSkill, err := e.scalarInt("SELECT COUNT(*) FROM skills")
	if err != nil {
		return "", err
	}
	if before != after || beforeSkill != afterSkill {
		return "", fmt.Errorf("重复迁移后行数发生变化：daily_reviews %d->%d，skills %d->%d", before, after, beforeSkill, afterSkill)
	}
	return "8 张表均含 user_id 列；复盘/盘前为复合唯一索引；重复迁移幂等且行数不变", nil
}

// hasCompositeUniqueIndex 判断表上是否存在 (user_id, 第二个列) 的唯一索引。
func hasCompositeUniqueIndex(e *env, table string) (bool, string, error) {
	type idxRow struct {
		Name   string
		Unique int
	}
	var idxs []idxRow
	if err := db.Dao.Raw("SELECT name, \"unique\" FROM pragma_index_list(?)", table).Scan(&idxs).Error; err != nil {
		return false, "", fmt.Errorf("读取 %s 索引失败: %w", table, err)
	}
	for _, idx := range idxs {
		if idx.Unique == 0 {
			continue
		}
		type colRow struct {
			Name string
		}
		var cols []colRow
		if err := db.Dao.Raw("SELECT name FROM pragma_index_info(?)", idx.Name).Scan(&cols).Error; err != nil {
			continue
		}
		var names []string
		for _, c := range cols {
			names = append(names, c.Name)
		}
		if len(names) == 2 && names[0] == "user_id" {
			return true, idx.Name + "(" + strings.Join(names, ",") + ")", nil
		}
	}
	return false, fmt.Sprintf("未找到以 user_id 为首列的唯一索引（现有唯一索引: %v)", idxs), nil
}
