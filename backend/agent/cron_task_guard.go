package agent

import (
	"encoding/json"
	"fmt"
	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"net/url"
	"strconv"
	"strings"

	"go-stock/backend/security"
)

// 014 批次 T10：定时任务的入参守卫。
//
// 定时任务是 Web 端少数「用户可自由填写参数并由服务端发起请求」的能力，
// 历史上缺三道闸：
//  1. task_type 无白名单（未知类型只在执行期打日志）；
//  2. params.apiBase 未过 SSRF 校验（可打内网，实机监听器已确认命中）；
//  3. params 里的 promptId / aiConfigId 未做归属校验（可引用他人配置，
//     等价于借用他人的 API Key 与提示词）。

// SupportedCronTaskTypes 定时任务类型白名单。
// 与 executeTaskByType 的 switch 分支保持一致：执行器能跑的类型才允许创建/更新，
// 避免出现「能创建但永远执行失败」的任务。
var SupportedCronTaskTypes = []string{
	"stock_analysis",
	"market_analysis",
	"global_stock_index_cache",
	"fund_analysis",
	"news_fetch",
	"stock_monitor",
	"stock_change_save",
	"prompt_plaza_sync",
	"daily_review",
	"morning_strategy",
	"recommend_backtest",
	"custom",
}

// ValidateCronTaskType 校验任务类型是否在白名单内。
func ValidateCronTaskType(taskType string) error {
	taskType = strings.TrimSpace(taskType)
	if taskType == "" {
		return fmt.Errorf("任务类型不能为空")
	}
	for _, t := range SupportedCronTaskTypes {
		if t == taskType {
			return nil
		}
	}
	return fmt.Errorf("不支持的任务类型：%s", taskType)
}

// cronTaskPromptRefKeys 任务参数中引用提示词模板的键名。
var cronTaskPromptRefKeys = []string{"promptId", "prompt_id", "sysPromptId", "sys_prompt_id"}

// cronTaskAIConfigRefKeys 任务参数中引用 AI 配置的键名。
var cronTaskAIConfigRefKeys = []string{"aiConfigId", "ai_config_id"}

// cronPlazaSyncParams 提示词广场同步任务的参数结构。
//
// 014 批次 F28（GAP-04 / AC-8）：创建/更新期与执行期共用同一份结构，
// 保证「入库前被校验的字段」与「执行期实际使用的字段」严格一致。
// encoding/json 的字段名匹配是大小写不敏感的，若两处各写各的解析，
// 大小写变体（如 APiBase）可能在校验侧被漏掉、在执行侧却照样生效，形成绕过。
type cronPlazaSyncParams struct {
	ApiBase  string `json:"apiBase"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// ValidateCronTaskApiBase 校验任务参数里的 apiBase 是否可安全访问（SSRF 防护）。
//
// 014 批次 F28（GAP-04 / AC-8）：SSRF 校验此前只发生在执行期
// （executePromptPlazaSync），内网地址可以在创建/更新时直接入库，
// 直到任务被调度触发才被拦。这里把同一套判定前移到入库之前（执行期校验保留，双保险）。
//
// 语义是「跳过」而不是「误杀」——只有参数里确实带了 apiBase 才拦：
//   - 参数为空：跳过；
//   - 参数不是合法 JSON：跳过（非法 JSON 由 ValidateCronTaskReferences 负责报错）；
//   - 参数里没有 apiBase 字段：跳过（普通任务类型不带这个参数）；
//   - apiBase 为空字符串：跳过（执行期会回落到默认地址并照常校验）。
//
// 带 apiBase 且非空时，走与执行期完全相同的 ValidatePlazaApiBase 判定。
func ValidateCronTaskApiBase(paramsJSON string) error {
	if strings.TrimSpace(paramsJSON) == "" {
		return nil
	}
	var params cronPlazaSyncParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return nil
	}
	apiBase := strings.TrimSpace(params.ApiBase)
	if apiBase == "" {
		return nil
	}
	return ValidatePlazaApiBase(apiBase)
}

// ValidateCronTaskReferences 校验任务参数里引用的提示词模板 / AI 配置是否属于当前用户。
//
// 规则：
//   - userID == 0（桌面端单用户语义）不做校验；
//   - 允许引用「本人」与「全局（user_id=0 或 NULL）」的资源；
//   - 引用他人私有资源一律报错。
//
// 注意：AI 配置的 user_id 在存量库里可能是 NULL（SQLite 下 `user_id = 0` 不匹配 NULL），
// 因此这里用「取出来判断字段值」而不是「用 SQL 条件过滤」，避免 NULL 行被误判为越权。
func ValidateCronTaskReferences(paramsJSON string, userID uint) error {
	if userID == 0 || strings.TrimSpace(paramsJSON) == "" {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(paramsJSON), &raw); err != nil {
		return fmt.Errorf("任务参数不是合法 JSON: %v", err)
	}
	for _, key := range cronTaskPromptRefKeys {
		id, ok := extractCronParamID(raw, key)
		if !ok || id <= 0 {
			continue
		}
		if err := checkPromptTemplateOwnership(id, userID); err != nil {
			return err
		}
	}
	for _, key := range cronTaskAIConfigRefKeys {
		id, ok := extractCronParamID(raw, key)
		if !ok || id <= 0 {
			continue
		}
		if err := checkAIConfigOwnership(id, userID); err != nil {
			return err
		}
	}
	return nil
}

// extractCronParamID 从参数 map 中取整数 ID，兼容 JSON 数字与字符串两种写法。
func extractCronParamID(raw map[string]any, key string) (int, bool) {
	v, ok := raw[key]
	if !ok || v == nil {
		return 0, false
	}
	switch val := v.(type) {
	case float64:
		return int(val), true
	case int:
		return val, true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}

// checkPromptTemplateOwnership 校验提示词模板归属。
func checkPromptTemplateOwnership(id int, userID uint) error {
	var template models.PromptTemplate
	if err := db.Dao.Model(&models.PromptTemplate{}).Where("id = ?", id).First(&template).Error; err != nil {
		return fmt.Errorf("引用的提示词模板不存在：%d", id)
	}
	// 024 批次 F1：可见性判定统一到 data.PromptTemplateVisibleTo（与列表谓词同语义）。
	//
	// 原写法 `template.UserID == userID || template.UserID == 0 || template.IsPublic`
	// 在桌面端（userID=0）会**误拒自己的私有模板**（uid=1 的行：1==0 假 / 0==0 假 / 非公开），
	// 违反不变量 I4「桌面端行为完全不变」。
	if data.PromptTemplateVisibleTo(template, userID) {
		return nil
	}
	return fmt.Errorf("无权引用他人的提示词模板：%d", id)
}

// checkAIConfigOwnership 校验 AI 配置归属。
func checkAIConfigOwnership(id int, userID uint) error {
	var cfg data.AIConfig
	if err := db.Dao.Model(&data.AIConfig{}).Where("id = ?", id).First(&cfg).Error; err != nil {
		return fmt.Errorf("引用的 AI 配置不存在：%d", id)
	}
	if cfg.UserID == userID || cfg.UserID == 0 {
		return nil
	}
	return fmt.Errorf("无权引用他人的 AI 配置：%d", id)
}

// ValidatePlazaApiBase 校验提示词广场接口地址是否可安全访问（SSRF 防护）。
//
// 014 批次 T10：cron 任务的 params.apiBase 此前未过 SSRF 校验，
// 与 internal/handlers 的「用户可填 URL」场景出现了同一语义两套实现。
// 这里复用 backend/security 的同一份判定（含 DNS 重绑定防护）。
//
// 空字符串表示使用默认地址（data.DefaultPlazaApiBase），同样要校验。
func ValidatePlazaApiBase(apiBase string) error {
	target := strings.TrimSpace(apiBase)
	if target == "" {
		target = data.DefaultPlazaApiBase
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return fmt.Errorf("提示词广场地址不是合法 URL: %v", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("提示词广场地址必须是 http 或 https 协议")
	}
	host := parsed.Hostname()
	if host == "" {
		return fmt.Errorf("提示词广场地址缺少主机名")
	}
	if security.IsSSRFBlockedHost(host) {
		return fmt.Errorf("不允许访问内网地址：%s", host)
	}
	return nil
}
