package data

// 本文件是 014 批次「用户隔离修复」的基础设施层，提供三件事：
//
//  1. ApplyUserFilter —— 全仓唯一的用户隔离过滤助手，禁止再各写一份 where；
//  2. 配置三分类模型的白名单/敏感名单 —— 公开字段白名单 + 机密字段名单，
//     新增配置字段时必须登记到其中之一，否则 settings_public_test.go 会失败；
//  3. ToPublicSettingConfig / ToPublicAIConfigs —— Web 响应的脱敏投影，
//     机密凭据永不进入普通用户响应体。
//
// 重要：本文件**不修改** Settings / AIConfig 的结构体定义与 json tag，
// 桌面端（Wails 绑定）消费的是同一结构体，改 tag 会导致桌面端保存设置时清空密钥。
// 脱敏只在 Web handler 层通过投影函数生效（见 internal/handlers/setting_handler.go）。
//
// 参考：.devflow/014-user-isolation-fix-2026-11-05/02-design.md §2.2 配置三分类模型
import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"go-stock/backend/db"

	"gorm.io/gorm"
)

// ApplyUserFilter 统一用户隔离过滤器。
//
//   - userID > 0：Web 端登录用户，查询结果只包含该用户自己的数据；
//   - userID == 0：桌面端单用户模式，不附加任何条件。
//
// 全仓新增「按用户隔离」的查询都必须走这个函数（见 D5），
// 禁止再出现散落的 applyXxxUserFilter 副本，避免过滤语义漂移。
//
// 024 批次 F5：signal_record_api.go 里同语义的 applySignalUserFilter 已删除，
// 3 处调用点统一改到这里 —— 本函数是**全仓唯一**的私有数据过滤助手。
//
// 注意：共享型数据（所有用户可见、只存一份，如 ai_config 的 user_id=0 行、
// custom_strategies）**不走**本函数 —— 那类数据要按「私有优先 → 共享回落」解析，
// 见 data.ResolveAIConfigForUser / data.ResolvePromptTemplateForUser。
func ApplyUserFilter(dbQuery *gorm.DB, userID uint) *gorm.DB {
	if userID > 0 {
		return dbQuery.Where("user_id = ?", userID)
	}
	return dbQuery
}

// FirstUserID 取「变参 userID」中的第一个值，供 services 层复用同一套语义：
// 变参为空或首个为 0 时返回 0（桌面端语义：不过滤）。
//
// 014 批次 F13：services 层此前无法复用 data 包的私有 firstUserID，
// 导致自选股列表的过滤逻辑无法下沉到统一助手。
func FirstUserID(userID []uint) uint {
	if len(userID) == 0 {
		return 0
	}
	return userID[0]
}

// identitySettingFields 是「身份类」字段：不属于配置语义，复制配置时必须跳过，
// 否则新用户的配置行会继承全局行的主键与时间戳。
var identitySettingFields = map[string]struct{}{
	"ID": {}, "CreatedAt": {}, "UpdatedAt": {},
}

// publicSettingFields 公开字段白名单：可以原样出现在 Web 响应里。
//
// 白名单默认安全（default-safe）：新增 Settings 字段若未登记到白名单或敏感名单，
// 守卫测试 settings_public_test.go 会直接失败，逼迫开发者显式声明该字段属于哪一类。
//
// 当前统计：87 个公开字段 + 14 个敏感字段 = Settings 全部 101 个 json 字段
// （97 个显式 json tag 字段 + gorm.Model 摊平出的 ID / CreatedAt / UpdatedAt / DeletedAt）。
var publicSettingFields = map[string]struct{}{
	// gorm.Model 摊平字段：主键与时间戳不是机密，保留以维持响应结构与桌面端一致
	"ID":                        {},
	"CreatedAt":                 {},
	"UpdatedAt":                 {},
	"DeletedAt":                 {},
	"userId":                    {},
	"localPushEnable":           {},
	"dingPushEnable":            {},
	"feishuPushEnable":          {},
	"feishuBotEnable":           {},
	"feishuAppId":               {},
	"feishuBotAiConfigId":       {},
	"feishuBotSysPromptId":      {},
	"feishuBotEnableTools":      {},
	"feishuBotThinking":         {},
	"feishuBotAgentMode":        {},
	"feishuBotMemoryEnable":     {},
	"longTermMemoryAiConfigId":  {},
	"profileLearnAiConfigId":    {},
	"updateBasicInfoOnStart":    {},
	"refreshInterval":           {},
	"openAiEnable":              {},
	"prompt":                    {},
	"checkUpdate":               {},
	"updateChannel":             {},
	"questionTemplate":          {},
	"crawlTimeOut":              {},
	"kDays":                     {},
	"enableDanmu":               {},
	"browserPath":               {},
	"enableNews":                {},
	"darkTheme":                 {},
	"browserPoolSize":           {},
	"enableFund":                {},
	"enablePushNews":            {},
	"enableOnlyPushRedNews":     {},
	"sponsorCode":               {},
	"httpProxy":                 {},
	"httpProxyEnabled":          {},
	"httpProxyMode":             {},
	"binanceProxy":              {},
	"bitgetProxy":               {},
	"enableContracts":           {},
	"enableAgent":               {},
	"okxEnableTrade":            {},
	"okxSimulated":              {},
	"okxSignalTradeEnable":      {},
	"okxSignalTradeUSDT":        {},
	"okxSignalTradeLive":        {},
	"okxSignalTradeLiveUSDT":    {},
	"okxAutoPoolEnable":         {},
	"okxAutoPoolLive":           {},
	"okxSignalTradeAmountMode":  {},
	"okxSignalTradeAmountRatio": {},
	"okxSignalTradeMinScore":    {},
	"okxSignalReverseMinScore":  {},
	"okxSignalTradeCooldownMin": {},
	"okxSignalMinTpPct":         {},
	"okxSignalMaxTpPct":         {},
	"okxRiskMaxPositions":       {},
	"okxRiskMaxMarginRatio":     {},
	"okxRiskReservedSlots":      {},
	"okxRiskHighScore":          {},
	"okxRiskSwapGap":            {},
	"okxRiskSwapLossPct":        {},
	"okxRiskSwapMaxPerDay":      {},
	"okxSignalTradeInstType":    {},
	"okxSignalTradeLever":       {},
	"okxSignalTradeKlts":        {},
	"okxSignalTradeDirMode":     {},
	"okxSignalTradeRegime":      {},
	"okxSignalTradeMassGate":    {},
	"okxSignalTradeMaxPerDay":   {},
	"okxSignalStockEnable":      {},
	"okxSignalStockUSDT":        {},
	"okxTpSlEnable":             {},
	"okxTakeProfitPct":          {},
	"okxStopLossPct":            {},
	"okxTpSlMode":               {},
	"okxTpSlVolKlt":             {},
	"okxTpSlVolBars":            {},
	"okxTpSlTpMult":             {},
	"okxTpSlSlMult":             {},
	"signalScanIntervalSec":     {},
	"qgqpBId":                   {},
	"windowWidth":               {},
	"windowHeight":              {},
	"promptPlazaApiBase":        {},
	// 币安合约/信号交易配置（凭据类字段见 sensitiveSettingFields）
	"binanceEnableTrade":            {},
	"binanceRiskHighScore":          {},
	"binanceRiskMaxMarginRatio":     {},
	"binanceRiskMaxPositions":       {},
	"binanceRiskReservedSlots":      {},
	"binanceSignalMaxTpPct":         {},
	"binanceSignalMinTpPct":         {},
	"binanceSignalReverseMinScore":  {},
	"binanceSignalTradeAmountMode":  {},
	"binanceSignalTradeAmountRatio": {},
	"binanceSignalTradeCooldownMin": {},
	"binanceSignalTradeDirMode":     {},
	"binanceSignalTradeEnable":      {},
	"binanceSignalTradeKlts":        {},
	"binanceSignalTradeLever":       {},
	"binanceSignalTradeLive":        {},
	"binanceSignalTradeLiveUSDT":    {},
	"binanceSignalTradeMaxPerDay":   {},
	"binanceSignalTradeMinScore":    {},
	"binanceSignalTradeRegime":      {},
	"binanceSignalTradeUSDT":        {},
	"binanceStopLossPct":            {},
	"binanceTakeProfitPct":          {},
	"binanceTpSlEnable":             {},
	"binanceTpSlMode":               {},
	"binanceTpSlSlMult":             {},
	"binanceTpSlTpMult":             {},
	"binanceTpSlVolBars":            {},
	"binanceTpSlVolKlt":             {},
	// 飞书机器人行为配置（凭据类字段见 sensitiveSettingFields）
	"feishuAtMode":              {},
	"feishuAtUsers":             {},
	"feishuBotAllowMentionAll":  {},
	"feishuBotAsrConfigId":      {},
	"feishuBotReplyMode":        {},
	// 长期记忆与通达信异动通知
	"longTermMemoryMaxCount":      {},
	"longTermMemoryRetentionDays": {},
	"tdxUnusualNotify":            {},
}

// sensitiveSettingFields 机密凭据名单：永不返回原值，只返回 <字段名>Configured 布尔位。
//
// 判定标准：该字段的值等价于「持有它就能调用外部服务 / 访问第三方账户」。
// 机器人 Webhook URL（dingRobot / feishuRobot）虽然不是传统意义上的 key，
// 但 URL 尾部本身就是凭据，泄露等同于泄露密钥，因此一并归入机密类。
var sensitiveSettingFields = map[string]struct{}{
	"deepSeekSearchApiKey": {},
	"dingRobot":            {},
	"emApiKey":             {},
	"feishuAppSecret":      {},
	"feishuRobot":          {},
	"feishuSecret":         {},
	"iwencaiApiKey":        {},
	"okxApiKey":            {},
	"okxLiveApiKey":        {},
	"okxLivePassphrase":    {},
	"okxLiveSecretKey":     {},
	"okxPassphrase":        {},
	"okxSecretKey":         {},
	"tushareToken":         {},
	// 币安 API 凭据（实盘/测试网）与 FinCal API Key
	"binanceApiKey":        {},
	"binanceSecretKey":     {},
	"binanceTestApiKey":    {},
	"binanceTestSecretKey": {},
	"finCalApiKey":         {},
}

// publicAIConfigFields AIConfig 的公开字段白名单。
var publicAIConfigFields = map[string]struct{}{
	"ID":               {},
	"CreatedAt":        {},
	"UpdatedAt":        {},
	"userId":           {},
	"name":             {},
	"baseUrl":          {},
	"modelName":        {},
	"modelType":        {},
	"maxTokens":        {},
	"contextWindow":    {},
	"temperature":      {},
	"timeOut":          {},
	"httpProxy":        {},
	"httpProxyEnabled": {},
	"sessionId":        {},
	"thinking":         {},
	"supportVision":    {},
	"embeddingModel":   {},
}

// sensitiveAIConfigFields AIConfig 的机密字段名单。
//   - apiKey：模型服务凭据，泄露即可冒用额度；
//   - extraHeaders：自定义请求头，常见内容形如 {"Authorization":"Bearer sk-xxx"}，
//     同样等价于凭据，且 Web 前端并未提供其编辑入口，隐藏无副作用。
var sensitiveAIConfigFields = map[string]struct{}{
	"apiKey":       {},
	"extraHeaders": {},
}

// jsonFieldValues 把结构体摊平成「json 字段名 -> 字段值」的映射，
// 语义与 encoding/json 对齐：
//   - 有 json tag 时用 tag 名（忽略 omitempty 等选项）；json:"-" 的字段直接跳过；
//   - 无 json tag 时用 Go 字段名本身（与 encoding/json 默认行为一致）；
//   - 匿名嵌入的结构体（如 gorm.Model）递归摊平，而不是输出成一个嵌套对象。
//
// 之所以用反射而不是手写 80 个取值语句：手写清单必然与结构体漂移，
// 而守卫测试（settings_public_test.go）依赖同一份摊平结果，
// 两边共用这个函数才能保证「登记的名单」与「真实字段」永远一致。
func jsonFieldValues(v reflect.Value) map[string]reflect.Value {
	out := make(map[string]reflect.Value)
	if !v.IsValid() {
		return out
	}
	collectJSONFields(v, out)
	return out
}

func collectJSONFields(v reflect.Value, out map[string]reflect.Value) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		fv := v.Field(i)
		tag := field.Tag.Get("json")
		name, opt := parseJSONTag(tag)
		if name == "-" && opt == "" {
			continue
		}
		if field.Anonymous && name == "" {
			// 匿名嵌入结构体：递归摊平（如 gorm.Model）
			if fv.Kind() == reflect.Struct {
				collectJSONFields(fv, out)
			}
			continue
		}
		if name == "" {
			name = field.Name
		}
		out[name] = fv
	}
}

// parseJSONTag 解析 json tag，返回字段名与是否带 omitempty。
// 形如 `json:"name,omitempty"` -> ("name", true)；`json:"-"` -> ("-", false)。
func parseJSONTag(tag string) (string, string) {
	if tag == "" {
		return "", ""
	}
	if idx := strings.Index(tag, ","); idx >= 0 {
		return tag[:idx], tag[idx+1:]
	}
	return tag, ""
}

// isEmptyValue 判断字段是否「未配置」。
// 字符串按去空白后是否为空判断；其余类型按零值判断。
func isEmptyValue(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.String:
		return strings.TrimSpace(v.String()) == ""
	case reflect.Slice, reflect.Map, reflect.Array:
		return v.Len() == 0
	case reflect.Ptr, reflect.Interface:
		return v.IsNil()
	default:
		return v.IsZero()
	}
}

// ToPublicSettingConfig 把 SettingConfig 投影成「可安全返回给 Web 用户」的 map。
//
// 输出规则：
//   - 公开白名单字段：原值输出；
//   - 敏感字段：不输出原值，改为输出 <字段名>Configured 布尔位；
//   - 未登记的新字段：默认不输出（白名单默认安全）。
//
// 返回 map 而不是结构体，是为了让「敏感字段根本不在响应里」成为结构性事实，
// 而不是依赖调用方记得不要读某个字段。
func ToPublicSettingConfig(cfg *SettingConfig) map[string]any {
	out := make(map[string]any)
	if cfg == nil {
		return out
	}
	if cfg.Settings != nil {
		for name, v := range jsonFieldValues(reflect.ValueOf(cfg.Settings).Elem()) {
			if _, ok := publicSettingFields[name]; ok {
				out[name] = v.Interface()
				continue
			}
			if _, ok := sensitiveSettingFields[name]; ok {
				out[name+"Configured"] = !isEmptyValue(v)
			}
		}
	}
	out["aiConfigs"] = ToPublicAIConfigs(cfg.AiConfigs)
	return out
}

// ToPublicAIConfigs 把 AIConfig 列表投影成脱敏后的 map 列表。
// apiKey / extraHeaders 只保留 <字段名>Configured 布尔位。
func ToPublicAIConfigs(cfgs []*AIConfig) []map[string]any {
	out := make([]map[string]any, 0, len(cfgs))
	for _, cfg := range cfgs {
		if cfg == nil {
			continue
		}
		out = append(out, ToPublicAIConfig(cfg))
	}
	return out
}

// ToPublicAIConfig 把单个 AIConfig 投影成脱敏后的 map。
func ToPublicAIConfig(cfg *AIConfig) map[string]any {
	out := make(map[string]any)
	if cfg == nil {
		return out
	}
	for name, v := range jsonFieldValues(reflect.ValueOf(cfg).Elem()) {
		if _, ok := publicAIConfigFields[name]; ok {
			out[name] = v.Interface()
			continue
		}
		if _, ok := sensitiveAIConfigFields[name]; ok {
			out[name+"Configured"] = !isEmptyValue(v)
		}
	}
	return out
}

// CopyPublicSettingValues 把 src 的**公开**字段逐个拷贝到 dst，敏感字段一律留空。
//
// 用途：新用户首次访问时以全局配置（user_id=0）为模板生成自己的配置行。
// 原实现是 `*settings = *defaultSettings` 整行浅拷贝，会把全局行的密钥
// 原样复制给新用户——这是 013 审计确认的 P0 泄露直接成因（见 D3）。
//
// 身份类字段（ID / CreatedAt / UpdatedAt）不拷贝，避免继承全局行主键与时间戳。
func CopyPublicSettingValues(dst *Settings, src *Settings) {
	if dst == nil || src == nil {
		return
	}
	dstFields := jsonFieldValues(reflect.ValueOf(dst).Elem())
	for name, sv := range jsonFieldValues(reflect.ValueOf(src).Elem()) {
		if _, ok := publicSettingFields[name]; !ok {
			continue
		}
		if _, ok := identitySettingFields[name]; ok {
			continue
		}
		dv, ok := dstFields[name]
		if !ok || !dv.CanSet() || dv.Type() != sv.Type() {
			continue
		}
		dv.Set(sv)
	}
}

// CopyPublicAIConfigValues 把 src 的公开字段拷贝到 dst，敏感字段（apiKey / extraHeaders）留空。
// 用途同 CopyPublicSettingValues：新用户继承全局 AI 配置时只继承非机密部分。
func CopyPublicAIConfigValues(dst *AIConfig, src *AIConfig) {
	if dst == nil || src == nil {
		return
	}
	dstFields := jsonFieldValues(reflect.ValueOf(dst).Elem())
	for name, sv := range jsonFieldValues(reflect.ValueOf(src).Elem()) {
		if _, ok := publicAIConfigFields[name]; !ok {
			continue
		}
		if name == "ID" || name == "CreatedAt" || name == "UpdatedAt" {
			continue
		}
		dv, ok := dstFields[name]
		if !ok || !dv.CanSet() || dv.Type() != sv.Type() {
			continue
		}
		dv.Set(sv)
	}
}

// IsSensitiveSettingField 判断某个 Settings 的 json 字段名是否属于机密凭据。
// 写入端（UpdateConfigByUserID）用它实现「留空 = 不修改」。
func IsSensitiveSettingField(name string) bool {
	_, ok := sensitiveSettingFields[name]
	return ok
}

// sensitiveSettingColumns 敏感字段的「json 名 → 数据库列名」映射。
// 写入端构造 Updates map 时用的是列名，读写两侧的键名不同，必须显式映射。
var sensitiveSettingColumns = map[string]string{
	"tushareToken":         "tushare_token",
	"dingRobot":            "ding_robot",
	"feishuRobot":          "feishu_robot",
	"feishuSecret":         "feishu_secret",
	"feishuAppSecret":      "feishu_app_secret",
	"okxApiKey":            "okx_api_key",
	"okxSecretKey":         "okx_secret_key",
	"okxPassphrase":        "okx_passphrase",
	"okxLiveApiKey":        "okx_live_api_key",
	"okxLiveSecretKey":     "okx_live_secret_key",
	"okxLivePassphrase":    "okx_live_passphrase",
	"iwencaiApiKey":        "iwencai_api_key",
	"emApiKey":             "em_api_key",
	"deepSeekSearchApiKey": "deepseek_search_api_key",
	"binanceApiKey":        "binance_api_key",
	"binanceSecretKey":     "binance_secret_key",
	"binanceTestApiKey":    "binance_test_api_key",
	"binanceTestSecretKey": "binance_test_secret_key",
	"finCalApiKey":         "fin_cal_api_key",
}

// IsSensitiveSettingEmpty 判断某个敏感字段在给定 Settings 里是否「未填写」。
func IsSensitiveSettingEmpty(s *Settings, jsonName string) bool {
	if s == nil {
		return true
	}
	fields := jsonFieldValues(reflect.ValueOf(s).Elem())
	v, ok := fields[jsonName]
	if !ok {
		return true
	}
	return isEmptyValue(v)
}

// ApplySensitiveWritePolicy 落实「留空 = 不修改」的写入语义（D4）。
//
// 背景：Web 前端保存设置时会整份回写配置，而响应里的密钥已被脱敏（只有
// `<field>Configured` 布尔位）。若服务端照单全收，每次保存都会把用户自己的密钥清空。
// 因此：敏感字段在请求里为空 → 该列不进 Updates map（保持库中原值）。
//
// 注意：这只在 Web 路径（UpdateConfigByUserID）生效；桌面端走 UpdateConfig，
// 拿得到真实值，行为与改造前完全一致。
func ApplySensitiveWritePolicy(updates map[string]any, s *Settings) map[string]any {
	if updates == nil {
		return updates
	}
	for jsonName, column := range sensitiveSettingColumns {
		if !IsSensitiveSettingEmpty(s, jsonName) {
			continue
		}
		delete(updates, column)
	}
	return updates
}

// ClearSensitiveSetting 清空单个机密字段（显式清除用）。
//
// 「留空 = 不修改」意味着常规保存无法删除密钥，因此提供显式清除入口：
// Web 的 POST /config 可携带 clearSensitiveFields 数组，由 handler 调用本函数。
//
// 014 批次 F25（EDGE-11）：用户**没有配置行**时改为幂等成功（返回 nil）。
//
// 原实现返回「用户 %d 尚无配置」错误，而 handler 收到错误就**中断整个响应**并返回 code:1 ——
// 此时用户的其它设置其实已经保存成功，用户却收到「清除字段失败」的提示，
// 前端会误判为整体保存失败。语义上「本来就没有密钥，清除也算成功」是更自然的。
func ClearSensitiveSetting(userID uint, jsonName string) error {
	column, ok := sensitiveSettingColumns[jsonName]
	if !ok {
		return fmt.Errorf("未知的敏感字段：%s", jsonName)
	}
	if db.Dao == nil {
		return errors.New("数据库未初始化")
	}
	var existing Settings
	result := db.Dao.Model(&Settings{}).Where("user_id = ?", userID).First(&existing)
	if result.Error != nil && !errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return fmt.Errorf("查询现有配置失败: %w", result.Error)
	}
	if result.RowsAffected == 0 || existing.ID == 0 {
		// 幂等：用户尚无配置行 → 没有可清除的机密字段，视为成功。
		return nil
	}
	return db.Dao.Model(&Settings{}).Where("id = ?", existing.ID).Update(column, "").Error
}

// IsSensitiveAIConfigField 判断某个 AIConfig 的 json 字段名是否属于机密凭据。
func IsSensitiveAIConfigField(name string) bool {
	_, ok := sensitiveAIConfigFields[name]
	return ok
}

// SettingFieldNames 返回 Settings 的全部 json 字段名（摊平后，按字典序）。
// 供守卫测试断言「每个字段都已登记到公开白名单或敏感名单」。
func SettingFieldNames() []string {
	names := make([]string, 0, 128)
	for name := range jsonFieldValues(reflect.ValueOf(&Settings{}).Elem()) {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// AIConfigFieldNames 返回 AIConfig 的全部 json 字段名（摊平后，按字典序）。
func AIConfigFieldNames() []string {
	names := make([]string, 0, 32)
	for name := range jsonFieldValues(reflect.ValueOf(&AIConfig{}).Elem()) {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
