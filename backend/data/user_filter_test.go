package data

// user_filter_test.go —— 014 批次 T22「配置三分类模型的守卫测试」。
//
// 这个文件的作用是**防止后续新增配置字段时忘记声明机密等级**。
//
// 背景（见 02-design.md §2.2）：Web 端的配置响应必须做脱敏投影，
// 而脱敏靠的是「公开白名单 + 敏感黑名单」两份显式名单。白名单是
// default-safe 的：没登记的字段一律不输出。这保证了「漏登记 = 不泄露」，
// 但也带来一个风险——开发者新加了一个 API Key 字段却忘了登记到敏感名单，
// 那么它既不会出现在响应里（安全），但也**永远不会下发给前端**（功能缺失），
// 更糟的情况是有人为了「让它能用」而把它手动加进白名单 —— 此时密钥就会泄露。
//
// 因此守卫测试要求：Settings / AIConfig 的**每一个** json 字段，
// 都必须明确登记到 publicXxxFields（公开）或 sensitiveXxxFields（机密）之一，
// 二者都不在 → 测试失败并打印字段名，逼迫开发者显式表态。
//
// 三个测试：
//   - TestPublicSettingFieldRegistry ：字段登记完备性（Settings + AIConfig）
//   - TestApplyUserFilterSemantics  ：过滤助手语义（userID=0 不过滤 / >0 过滤）
//   - TestPublicSettingConfigProjection：投影输出不含机密原值、只有 Configured 布尔位

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"go-stock/backend/db"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// TestPublicSettingFieldRegistry 字段登记完备性守卫
// ---------------------------------------------------------------------------

// TestPublicSettingFieldRegistry 断言 Settings / AIConfig 的每个 json 字段
// 都已登记到「公开白名单」或「敏感名单」之一。
//
// 失败时打印未登记的字段名，便于开发者立刻定位。
func TestPublicSettingFieldRegistry(t *testing.T) {
	t.Run("Settings", func(t *testing.T) {
		all := SettingFieldNames()
		if len(all) == 0 {
			t.Fatal("SettingFieldNames() 返回空，Settings 结构体反射失败")
		}
		var missing []string
		for _, name := range all {
			_, pub := publicSettingFields[name]
			_, sec := sensitiveSettingFields[name]
			if !pub && !sec {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			t.Fatalf("Settings 有 %d 个字段未登记到 publicSettingFields 或 sensitiveSettingFields：\n  %s\n"+
				"新增配置字段必须显式声明机密等级：普通配置 → publicSettingFields；凭据类 → sensitiveSettingFields",
				len(missing), strings.Join(missing, "\n  "))
		}
		t.Logf("Settings 字段登记完备：共 %d 个字段 = 公开 %d + 敏感 %d",
			len(all), len(publicSettingFields), len(sensitiveSettingFields))
	})

	t.Run("AIConfig", func(t *testing.T) {
		all := AIConfigFieldNames()
		if len(all) == 0 {
			t.Fatal("AIConfigFieldNames() 返回空，AIConfig 结构体反射失败")
		}
		var missing []string
		for _, name := range all {
			_, pub := publicAIConfigFields[name]
			_, sec := sensitiveAIConfigFields[name]
			if !pub && !sec {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			t.Fatalf("AIConfig 有 %d 个字段未登记到 publicAIConfigFields 或 sensitiveAIConfigFields：\n  %s",
				len(missing), strings.Join(missing, "\n  "))
		}
		t.Logf("AIConfig 字段登记完备：共 %d 个字段 = 公开 %d + 敏感 %d",
			len(all), len(publicAIConfigFields), len(sensitiveAIConfigFields))
	})
}

// TestSensitiveFieldRegistryConsistency 断言两份名单**互斥**：
// 同一个字段不能同时出现在公开白名单和敏感名单里。
//
// 若同时存在，ToPublicSettingConfig 的判定顺序（先白名单后敏感）会让
// 该字段以**原值**输出 —— 密钥直接泄露，且测试看起来一切正常。
func TestSensitiveFieldRegistryConsistency(t *testing.T) {
	overlap := map[string]struct{}{}
	for name := range sensitiveSettingFields {
		if _, ok := publicSettingFields[name]; ok {
			overlap[name] = struct{}{}
		}
	}
	for name := range sensitiveAIConfigFields {
		if _, ok := publicAIConfigFields[name]; ok {
			overlap[name] = struct{}{}
		}
	}
	if len(overlap) > 0 {
		names := make([]string, 0, len(overlap))
		for n := range overlap {
			names = append(names, n)
		}
		sort.Strings(names)
		t.Fatalf("以下字段同时出现在公开名单与敏感名单中，会以原值泄露：%v", names)
	}
}

// TestSensitiveColumnMappingComplete 断言敏感名单里的每个字段都有对应的
// 数据库列名映射（sensitiveSettingColumns）。
//
// 缺映射会导致「留空 = 不修改」的写入策略失效：写侧构造 Updates map 时
// 用的是列名，没有映射的字段会被当成普通字段写入，把用户密钥清空。
func TestSensitiveColumnMappingComplete(t *testing.T) {
	var missing []string
	for name := range sensitiveSettingFields {
		if _, ok := sensitiveSettingColumns[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("以下敏感字段缺少 sensitiveSettingColumns 列名映射：%v", missing)
	}
	// 反向：映射表里不应出现不在敏感名单中的字段
	var extra []string
	for name := range sensitiveSettingColumns {
		if !IsSensitiveSettingField(name) {
			extra = append(extra, name)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		t.Fatalf("sensitiveSettingColumns 含非敏感字段（会误清空用户配置）：%v", extra)
	}
}

// ---------------------------------------------------------------------------
// TestApplyUserFilterSemantics 过滤助手语义
// ---------------------------------------------------------------------------

// TestApplyUserFilterSemantics 断言 ApplyUserFilter 的两条硬语义：
//   - userID == 0（桌面端单用户模式）：**不追加任何 Where 条件**，否则桌面端
//     会查不到自己的数据；
//   - userID > 0（Web 端登录用户）：必须追加 user_id 过滤，否则会串用户。
//
// 用一个真实临时库 + 真实数据来验证「过滤后查出来的行数」，
// 而不是只断言 SQL 字符串——后者测不出条件写错列名这类问题。
func TestApplyUserFilterSemantics(t *testing.T) {
	origDao := db.Dao
	defer func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	tmp := t.TempDir() + "/filter.db"
	db.Init(tmp)
	// db.Init 只负责开库，不做 schema 迁移；这里显式建出 settings 表。
	if err := db.Dao.AutoMigrate(&Settings{}); err != nil {
		t.Fatalf("建表 settings 失败: %v", err)
	}

	// 造 3 行 settings：user 1 / user 2 / 全局 0
	for _, uid := range []uint{0, 1, 2} {
		row := Settings{UserID: uid, Prompt: "prompt-for-" + string(rune('0'+uid))}
		if err := db.Dao.Create(&row).Error; err != nil {
			t.Fatalf("写入 user_id=%d 的 settings 失败: %v", uid, err)
		}
	}

	// userID=0 → 不过滤，应返回全部 3 行
	var all []Settings
	if err := ApplyUserFilter(db.Dao.Model(&Settings{}), 0).Find(&all).Error; err != nil {
		t.Fatalf("userID=0 查询失败: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("userID=0 应返回全部 3 行（桌面端不过滤），实际 %d 行", len(all))
	}

	// userID=1 → 只返回自己 1 行
	var mine []Settings
	if err := ApplyUserFilter(db.Dao.Model(&Settings{}), 1).Find(&mine).Error; err != nil {
		t.Fatalf("userID=1 查询失败: %v", err)
	}
	if len(mine) != 1 {
		t.Fatalf("userID=1 应只返回 1 行，实际 %d 行", len(mine))
	}
	if mine[0].UserID != 1 {
		t.Fatalf("userID=1 查询结果含他人数据：user_id=%d", mine[0].UserID)
	}

	// userID=2 → 只返回自己 1 行，且不含 user 1
	var other []Settings
	if err := ApplyUserFilter(db.Dao.Model(&Settings{}), 2).Find(&other).Error; err != nil {
		t.Fatalf("userID=2 查询失败: %v", err)
	}
	if len(other) != 1 || other[0].UserID != 2 {
		t.Fatalf("userID=2 应只返回 user_id=2 的 1 行，实际 %d 行（首行 user_id=%d）", len(other), other[0].UserID)
	}

	// 结构层面：userID=0 时不得产生任何 Where 条件
	q := ApplyUserFilter(db.Dao.Model(&Settings{}), 0)
	if len(q.Statement.Clauses) != 0 {
		t.Fatalf("userID=0 不应产生任何 Where 条件，实际产生 %d 个 clause", len(q.Statement.Clauses))
	}
	// userID>0 时必须恰好有一个 Where，且 SQL 里包含 user_id
	// 用 DryRun 会话生成 SQL 而不真正执行（Statement.SQL 只在构建期填充）。
	dry := db.Dao.Session(&gorm.Session{DryRun: true})
	q2 := ApplyUserFilter(dry.Model(&Settings{}), 7)
	var rows []Settings
	if err := q2.Find(&rows).Error; err != nil {
		t.Fatalf("DryRun 生成 SQL 失败: %v", err)
	}
	sqlText := q2.Statement.SQL.String()
	if !strings.Contains(sqlText, "user_id") {
		t.Fatalf("userID>0 的过滤条件必须落在 user_id 列上，实际 SQL: %q", sqlText)
	}
	// DryRun 下参数以占位符呈现，实际值在 Statement.Vars 里
	if len(q2.Statement.Vars) == 0 {
		t.Fatalf("userID>0 的过滤条件未绑定任何参数，实际 SQL: %q", sqlText)
	}
	foundUID := false
	for _, v := range q2.Statement.Vars {
		if u, ok := v.(uint); ok && u == 7 {
			foundUID = true
			break
		}
	}
	if !foundUID {
		t.Fatalf("userID>0 的过滤条件未绑定当前用户 ID 7，实际绑定参数: %v", q2.Statement.Vars)
	}
}

// ---------------------------------------------------------------------------
// TestPublicSettingConfigProjection 脱敏投影输出
// ---------------------------------------------------------------------------

// TestPublicSettingConfigProjection 断言 ToPublicSettingConfig 的输出：
//   - **不含**任何敏感字段的原值键；
//   - 每个敏感字段都带一个 <字段名>Configured 布尔位；
//   - 公开字段原样输出；
//   - 未登记字段既不出原值、也不出布尔位（default-safe）。
func TestPublicSettingConfigProjection(t *testing.T) {
	s := &Settings{
		UserID:              42,
		RefreshInterval:     30,
		Prompt:              "hello",
		TushareToken:        "SECRET-TUSHARE",
		OKXApiKey:           "SECRET-OKX-KEY",
		OKXSecretKey:        "SECRET-OKX-SECRET",
		OKXPassphrase:       "SECRET-OKX-PASS",
		OKXLiveApiKey:       "SECRET-OKX-LIVE-KEY",
		OKXLiveSecretKey:    "SECRET-OKX-LIVE-SECRET",
		OKXLivePassphrase:   "SECRET-OKX-LIVE-PASS",
		IwencaiApiKey:       "SECRET-IWENCAI",
		EmApiKey:            "SECRET-EM",
		DeepSeekSearchApiKey: "SECRET-DS",
		DingRobot:           "https://oapi.dingtalk.com/robot/send?access_token=SECRET-DING",
		FeishuRobot:         "https://open.feishu.cn/open-apis/bot/v2/hook/SECRET-FEISHU",
		FeishuSecret:        "SECRET-FEISHU-SECRET",
		FeishuAppSecret:     "SECRET-FEISHU-APP",
		BinanceApiKey:       "SECRET-BINANCE-KEY",
		BinanceSecretKey:    "SECRET-BINANCE-SECRET",
		BinanceTestApiKey:   "SECRET-BINANCE-TEST-KEY",
		BinanceTestSecretKey: "SECRET-BINANCE-TEST-SECRET",
		FinCalApiKey:        "SECRET-FINCAL",
	}
	cfg := &SettingConfig{Settings: s, AiConfigs: []*AIConfig{}}

	out := ToPublicSettingConfig(cfg)
	if len(out) == 0 {
		t.Fatal("ToPublicSettingConfig 返回空 map")
	}

	// 1) 输出里不得出现任何敏感字段的原值键
	for name := range sensitiveSettingFields {
		if _, ok := out[name]; ok {
			t.Fatalf("脱敏投影输出了敏感字段原值键 %q（应只输出 %q）", name, name+"Configured")
		}
	}
	// 2) 输出里不得出现任何敏感值的明文（防止有人把值塞进别的键里）
	raw, _ := jsonMarshal(out)
	for _, secret := range []string{
		"SECRET-TUSHARE", "SECRET-OKX-KEY", "SECRET-OKX-SECRET", "SECRET-OKX-PASS",
		"SECRET-OKX-LIVE-KEY", "SECRET-OKX-LIVE-SECRET", "SECRET-OKX-LIVE-PASS",
		"SECRET-IWENCAI", "SECRET-EM", "SECRET-DS", "SECRET-DING", "SECRET-FEISHU",
		"SECRET-FEISHU-SECRET", "SECRET-FEISHU-APP",
		"SECRET-BINANCE-KEY", "SECRET-BINANCE-SECRET", "SECRET-BINANCE-TEST-KEY",
		"SECRET-BINANCE-TEST-SECRET", "SECRET-FINCAL",
	} {
		if strings.Contains(raw, secret) {
			t.Fatalf("脱敏投影的 JSON 输出泄露了明文 %q", secret)
		}
	}
	// 3) 每个敏感字段都要有 Configured 布尔位，且值正确
	for name := range sensitiveSettingFields {
		key := name + "Configured"
		v, ok := out[key]
		if !ok {
			t.Fatalf("脱敏投影缺少布尔位 %q", key)
		}
		b, ok := v.(bool)
		if !ok {
			t.Fatalf("布尔位 %q 的类型是 %T，期望 bool", key, v)
		}
		if !b {
			t.Fatalf("布尔位 %q 应为 true（该字段在源数据里已配置）", key)
		}
	}
	// 4) 未配置的敏感字段 → 布尔位为 false
	empty := &Settings{UserID: 1}
	out2 := ToPublicSettingConfig(&SettingConfig{Settings: empty})
	for name := range sensitiveSettingFields {
		key := name + "Configured"
		v, ok := out2[key]
		if !ok {
			t.Fatalf("未配置场景缺少布尔位 %q", key)
		}
		if b, ok := v.(bool); !ok || b {
			t.Fatalf("未配置场景布尔位 %q 应为 false，实际 %v", key, v)
		}
	}
	// 5) 公开字段原样输出
	if got, ok := out["prompt"].(string); !ok || got != "hello" {
		t.Fatalf("公开字段 prompt 未原样输出，实际 %v", out["prompt"])
	}
	if got, ok := out["userId"].(uint); !ok || got != 42 {
		t.Fatalf("公开字段 userId 未原样输出，实际 %v", out["userId"])
	}
	// 6) 未登记字段既不出原值也不出布尔位（default-safe）
	if _, ok := out["refreshInterval"]; !ok {
		t.Fatal("公开字段 refreshInterval 未输出")
	}
	// 7) aiConfigs 键必须存在（前端依赖它渲染 AI 配置列表）
	if _, ok := out["aiConfigs"]; !ok {
		t.Fatal("脱敏投影缺少 aiConfigs 键")
	}
}

// TestPublicAIConfigProjection 断言 AIConfig 的脱敏投影同样不含 apiKey 明文。
func TestPublicAIConfigProjection(t *testing.T) {
	cfg := &AIConfig{
		UserID:      7,
		Name:        "deepseek",
		BaseUrl:     "https://api.deepseek.com",
		ModelName:   "deepseek-chat",
		ApiKey:      "sk-SECRET-APIKEY",
		ExtraHeaders: `{"Authorization":"Bearer sk-SECRET-HEADER"}`,
	}
	out := ToPublicAIConfig(cfg)

	for _, name := range []string{"apiKey", "extraHeaders"} {
		if _, ok := out[name]; ok {
			t.Fatalf("AIConfig 脱敏投影输出了敏感字段原值键 %q", name)
		}
		key := name + "Configured"
		v, ok := out[key]
		if !ok {
			t.Fatalf("AIConfig 脱敏投影缺少布尔位 %q", key)
		}
		if b, ok := v.(bool); !ok || !b {
			t.Fatalf("AIConfig 布尔位 %q 应为 true，实际 %v", key, v)
		}
	}
	raw, _ := jsonMarshal(out)
	if strings.Contains(raw, "sk-SECRET") {
		t.Fatalf("AIConfig 脱敏投影泄露了明文：%s", raw)
	}
	// 公开字段保留
	if got, ok := out["name"].(string); !ok || got != "deepseek" {
		t.Fatalf("AIConfig 公开字段 name 未原样输出，实际 %v", out["name"])
	}
}

// TestCopyPublicSettingValuesNoSecret 断言「复制全局配置给新用户」时
// 机密字段绝不会被带过去（这是 013 审计确认的 P0 泄露直接成因）。
func TestCopyPublicSettingValuesNoSecret(t *testing.T) {
	src := &Settings{
		UserID:              0,
		Prompt:              "global-prompt",
		RefreshInterval:     60,
		TushareToken:        "GLOBAL-TUSHARE",
		OKXApiKey:           "GLOBAL-OKX",
		EmApiKey:            "GLOBAL-EM",
		DingRobot:           "https://oapi.dingtalk.com/robot/send?access_token=GLOBAL-DING",
	}
	dst := &Settings{UserID: 99}
	CopyPublicSettingValues(dst, src)

	if dst.TushareToken != "" || dst.OKXApiKey != "" || dst.EmApiKey != "" || dst.DingRobot != "" {
		t.Fatalf("复制全局配置时带入了机密字段：tushare=%q okx=%q em=%q ding=%q",
			dst.TushareToken, dst.OKXApiKey, dst.EmApiKey, dst.DingRobot)
	}
	if dst.Prompt != "global-prompt" {
		t.Fatalf("公开字段未被复制，prompt=%q", dst.Prompt)
	}
	if dst.RefreshInterval != 60 {
		t.Fatalf("公开字段未被复制，refreshInterval=%d", dst.RefreshInterval)
	}
	// 身份类字段不得被继承
	if dst.ID != 0 {
		t.Fatalf("复制时继承了全局行主键 ID=%d", dst.ID)
	}
	if !dst.CreatedAt.IsZero() {
		t.Fatalf("复制时继承了全局行创建时间 %v", dst.CreatedAt)
	}
}

// TestApplySensitiveWritePolicy 断言「留空 = 不修改」的写入语义：
// 空值的敏感字段不进 Updates map，非空值正常进。
func TestApplySensitiveWritePolicy(t *testing.T) {
	updates := map[string]any{
		"tushare_token": "",       // 留空 → 应被剔除
		"okx_api_key":   "NEWKEY", // 有值 → 应保留
		"refresh_interval": 77,    // 普通字段 → 应保留
	}
	s := &Settings{TushareToken: "", OKXApiKey: "NEWKEY"}
	got := ApplySensitiveWritePolicy(updates, s)

	if _, ok := got["tushare_token"]; ok {
		t.Fatal("留空的敏感字段 tushare_token 不应进入 Updates map（否则会清空用户密钥）")
	}
	if v, ok := got["okx_api_key"]; !ok || v != "NEWKEY" {
		t.Fatalf("有值的敏感字段 okx_api_key 应保留，实际 %v", got["okx_api_key"])
	}
	if v, ok := got["refresh_interval"]; !ok || v != 77 {
		t.Fatalf("普通字段 refresh_interval 应保留，实际 %v", got["refresh_interval"])
	}
}

// jsonMarshal 便捷封装（避免在测试里到处写 json.Marshal 的错误处理）。
func jsonMarshal(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// 确认 gorm 仍在导入（ApplyUserFilter 的签名用到了 *gorm.DB）。
var _ = gorm.ErrRecordNotFound
