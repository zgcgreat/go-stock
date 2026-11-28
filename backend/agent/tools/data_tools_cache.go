package tools

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/coocood/freecache"
)

// toolResultCache 工具结果内存缓存。
//
// 用于缓存低频变化的工具返回（F10 基础资料、季度财务、机构预测等），
// 减少对东方财富 F10 接口的重复请求，降低 Agent 多步推理时的网络时延。
// 行情类、新闻类等高频变化数据走短 TTL（10s）或不缓存。
//
// 缓存 key = 工具名 + "|" + 规范化参数 JSON，按工具名分别设置 TTL。
var toolResultCache = freecache.NewCache(8 * 1024 * 1024) // 8MB

// cacheTTLByTool 各工具的精确缓存 TTL（秒），覆盖组级默认。
// 0 表示不缓存（写操作、AI 生成、实时时间等）。
// 未在此 map 中的工具，按其所属工具组的默认 TTL 处理（见 groupDefaultTTL）。
var cacheTTLByTool = map[string]int{
	// ==== 写操作——不缓存 ====
	"SaveCustomStrategy":   0,
	"DeleteCustomStrategy": 0,
	"ExportTableToXLSX":    0,
	// 033 批次：这 4 个推送工具归 GroupBase（组默认 60s），
	// 精确表原先漏配 → 同一 message 60s 内第二次调用直接命中缓存、
	// handler 不执行 → 消息静默不发送。显式补 0（另有 writeSideEffectTools 兜底）。
	"SendDingDingMessage": 0,
	"SendToDingDing":      0,
	"SendFeishuMessage":   0,
	"SendToFeishu":        0,

	// ==== 低频变化（F10 公司资料/季度财务/机构预测/户均持股/财务信息）——1 小时 ====
	"GetStockOrgBasicInfo":      3600,
	"GetStockQtrMainFinance":    3600,
	"GetStockOrgPredict":        3600,
	"GetStockPredictSummary":    3600,
	"GetStockHolderTrend":       3600,
	"GetHKStockLatestFinance":   3600, // 港股财报季度更新
	"GetStockFinancialInfo":     3600, // 财务信息
	"GetStockHolderNum":         3600, // 股东户数
	"GetStockConceptInfo":       3600, // 概念信息
	"StockEarningsReview":       3600, // 业绩点评
	"ComparableCompanyAnalysis": 3600, // 可比公司分析
	"IndustryResearch":          3600, // 行业研究
	"TrackingReport":            3600, // 跟踪报告
	"FinanceDataQuery":          3600, // 财务数据查询

	// ==== 每日变化（最新财务/估值百分位/融资融券/大宗交易/龙虎榜/营业部）——10 秒 ====
	"GetStockLatestFinance":       10,
	"GetStockValuationPercentile": 10,
	"GetStockMarginTrading":       10,
	"GetStockBlockTrade":          10,
	"GetStockBillboard":           10,
	"GetStockOperationDeptTrade":  10,
	"GetLhbSeatDetail":            10,
	"GetBkFundFlowRank":           10, // 板块/概念资金榜（库内 60s 定时快照）
	"GetBkConstituentStocks":      10, // 成分股实时行情

	// ==== 节假日/交易日——24 小时（年度更新）====
	"GetHolidayInfo":    86400,
	"GetHolidayYear":    86400,
	"GetHolidayBatch":   86400,
	"IsTradingDay":      86400,
	"GetNextTradingDay": 86400,

	// ==== 研报/日历——5 分钟 ~ 1 小时 ====
	"GetStockResearchReport":      300,
	"GetSecuritiesCompanyOpinion": 300,
	"InteractiveAnswer":           300,
	"GetInvestCalendar":           3600,
	"GetClsCalendar":              3600,

	// 041 上游同步：以下 5 个工具已移入 alwaysVisibleTools 常驻白名单
	// （不再挂 GroupScreening 组下），组级默认 TTL 查不到，这里显式保留原 5min 缓存。
	"SearchStockByIndicators": 300,
	"FilterStocks":            300,
	"SearchBk":                300,
	"SearchETF":               300,
	"HotStrategyTable":        300,

	// ==== GroupOperations 中的查询类工具（组级默认 0 不缓存，这里覆盖为可缓存）====
	// 034 批次：6 个「读用户私有数据」的工具已移出本表，改由
	// cacheTTLForTool 第 0 级的 isPrivateCacheScopedTool 硬闸统一判定为 0。
	// 原因见 privateCacheScopeTools 注释：私有数据的写入口不止 InvokableRun，
	// 进程内 epoch 永远收不全，保留缓存必然读到陈旧值。
	"SearchFund":      300,
	"GetFundInfo":     300,
	"GetEconomicData": 300,

	// ==== 不缓存（写操作/AI 生成/实时时间/分时数据等）====
	"GetCurrentTime":               0,
	"CleanupStockCodes":            0,
	"CreateAiRecommendStocks":      0,
	"BatchCreateAiRecommendStocks": 0,
	"SavePromptTemplate":           0,
	"DeletePromptTemplate":         0,
	"GetStockMinuteData":           0, // 分时数据实时性要求高
	"AiRecommendStocks":            0, // AI 每次可能不同
	"FinancialQA":                  0, // AI 问答每次可能不同
}

// groupDefaultTTL 按工具组的默认缓存 TTL（秒）。
// 未在 cacheTTLByTool 中显式配置的工具，按其所属组返回默认 TTL。
// 这样无需逐个工具配置，即可覆盖全部 110+ 工具。
var groupDefaultTTL = map[ToolGroup]int{
	GroupBase:          60,  // 基础工具（时间/假日/关注列表等）——60s
	GroupStockAnalysis: 30,  // 股票分析（行情/K线/财务等）——30s
	GroupMarket:        10,  // 市场行情（指数/涨跌/统计等）——10s
	GroupScreening:     300, // 选股筛选（选股/搜索/热门表格等）——5min
	GroupMoneyFlow:     10,  // 资金流（个股/行业/主力资金等）——10s
	GroupNewsResearch:  60,  // 新闻研报（新闻/公告/研报/日历等）——60s
	GroupAIAnalysis:    0,   // AI 分析（每次可能不同）——不缓存
	GroupOperations:    0,   // 操作类（写操作/消息发送/分组管理等）——不缓存
}

// writeSideEffectTools 是「执行后会产生副作用」的工具全集（033 批次）。
//
// 为什么需要这份名单：缓存命中时 InvokableRun 直接 return，handler 完全不执行。
// 若写工具被缓存，副作用会**静默丢失**（返回上次的「成功」但什么都没做）。
// 更麻烦的是 TTL 有三级查找（精确表 → 组默认 → 0），逐个手工配 0 极易漏：
// 032 实测 4 个推送工具落在 GroupBase:60 就漏了。
//
// 因此 cacheTTLForTool 把本名单作为**第 0 级判定**，优先于精确表与组默认 ——
// 即使将来有人调组默认、或往 GroupBase 加新写工具，写操作也不会进缓存。
//
// 名单来源：data_tools_wrapper.go 中已注册且名称带写操作前缀的 31 个工具。
// 守卫会做「源文件写前缀候选 → 本名单」的集合差，新增写工具漏配会立即变红。
// ⚠️ MCP 动态工具（EnableMCPServer 等）不在 toolGroupMap 中、天然 TTL=0，
//
//	也不走本缓存，故不列入。
var writeSideEffectTools = map[string]bool{
	// 消息推送（032 顺带发现的漏配项，归 GroupBase 组默认 60s）
	"SendDingDingMessage": true,
	"SendToDingDing":      true,
	"SendFeishuMessage":   true,
	"SendToFeishu":        true,

	// AI 推荐入库
	"CreateAiRecommendStocks":      true,
	"BatchCreateAiRecommendStocks": true,

	// 自选 / 价位
	"SetTradingPrice":   true,
	"FollowStock":       true,
	"CleanupStockCodes": true,

	// 每日操作计划
	"AddDailyOperationPlan":          true,
	"UpdateDailyOperationPlan":       true,
	"UpdateDailyOperationPlanStatus": true,

	// 分组管理
	"CreateStockGroup":       true,
	"UpdateStockGroup":       true,
	"DeleteStockGroup":       true,
	"AddStockToGroup":        true,
	"RemoveStockFromGroup":   true,
	"BatchMoveStocksToGroup": true,
	"ReorganizeStockGroups":  true,

	// 概念标签管理
	"CreateStockConcept":      true,
	"UpdateStockConcept":      true,
	"DeleteStockConcept":      true,
	"AddStockToConcept":       true,
	"RemoveStockFromConcept":  true,
	"BatchAddStocksToConcept": true,
	"MergeStockConcepts":      true,

	// 提示词模板 / 自定义策略
	"SavePromptTemplate":   true,
	"DeletePromptTemplate": true,
	"SaveCustomStrategy":   true,
	"DeleteCustomStrategy": true,

	// 导出
	"ExportTableToXLSX": true,
}

// isWriteSideEffectTool 判断工具是否会产生副作用（写操作）。
func isWriteSideEffectTool(name string) bool {
	return writeSideEffectTools[name]
}

// privateCacheScopeTools 是「返回值含用户私有数据」的工具集（032 建立，034 沿用）。
//
// 032 批次：工具缓存键原本只有「工具名|参数」，不含 userID。这些工具的数据层查询
// 虽已正确按 userID 隔离（ApplyUserFilter），但缓存层把隔离击穿了 ——
// 用户 B 会命中用户 A 的缓存条目，直接拿到对方的交易记录 / 自选股 / 提示词全文。
//
// 034 批次：**这 6 个工具一律不缓存**（cacheTTLForTool 第 0 级硬闸）。
// 原因是私有数据的写入口集合不可封闭，033 的进程内 epoch 无法根治陈旧读：
//  1. Web HTTP handler → backend/services → backend/data（9+ handler、30 个写函数）
//  2. backend/data/tool_*.go 的 OpenAI 直连工具链（openai_tools.go:870 调用）
//  3. 定时任务 / 后台 goroutine / 跨进程实例 / 运维直改 DB
//
// 这些入口都不经过 InvokableRun，永远不会 bump epoch；而缓存命中时 handler
// 不执行 → 60s（提示词 300s）内 Agent 拿到旧数据。实测复现见
// tool_cache_external_write_integration_test.go（修复前 6/6 全红）。
//
// ⚠️ 名单**刻意保留**并继续被 buildCacheKey 使用，作为纵深防御：
// 034 起运行时不会为这些工具构造缓存 key，但若将来有人误把 TTL 调回 >0，
// 用户隔离段（032）与写后 epoch（033）仍在位，且 034 守卫会立即拦下。
// 不删除它，也避免 032/033 的静态守卫与负向脚本大面积失效（L-72）。
//
// 判定依据：返回值来自带 user_id 维度的表
// （trading_records / followed_stock + group_stock_info / prompt_templates /
// daily_operation_plan）。034 入场实测做过函数体级集合差复核，6 个无遗漏。
//
// ⚠️ 与 mustPassUserIDTools（tool_isolation_guard_test.go）的关系：
// 那份清单是「必须按 userID 隔离」的**全集**（含写类工具），
// 本表是其中「读用户私有数据」的**子集**（GetStockGroups 等 TTL 本就为 0 的不在内）。
var privateCacheScopeTools = map[string]bool{
	"GetFollowedStocks":          true, // TTL 原来自组默认 GroupBase:60 —— 只改精确表会漏
	"GetDailyOperationPlanList":  true,
	"GetTradingRecordList":       true,
	"GetTradingRecordStatistics": true,
	"ListPromptTemplates":        true,
	"GetPromptTemplate":          true,
}

// isPrivateCacheScopedTool 判断工具是否需要按用户隔离缓存。
func isPrivateCacheScopedTool(name string) bool {
	return privateCacheScopeTools[name]
}

// cacheTTLForTool 返回工具的缓存 TTL。
// 查找顺序：**0. 写操作 / 用户私有读操作直接返回 0** →
// 1. cacheTTLByTool 精确配置 → 2. groupDefaultTTL 组级默认 → 3. 返回 0（不缓存）。
//
// 033 批次：第 0 级写工具硬闸 —— 写工具绝不进缓存（缓存命中会让 handler 完全不执行，
// 副作用静默丢失），与它在哪个组、精确表有没有配无关。
// 034 批次：同一级再加私有读工具硬闸 —— 私有数据的写入口不止 InvokableRun，
// 进程内 epoch 收不全（见 privateCacheScopeTools 注释），保留缓存必然读到陈旧值。
// 两者都**优先于精确表与组默认**，防新增工具 / 改组默认时漏配。
func cacheTTLForTool(name string) int {
	// 0. 写操作一律不缓存（优先于精确表与组默认，防新增工具漏配）
	if isWriteSideEffectTool(name) {
		return 0
	}
	// 0.5 用户私有读工具一律不缓存（034）：外部写入口不可枚举，见名单注释。
	// 复用 032 名单而非另建一份，避免两份名单漂移。
	if isPrivateCacheScopedTool(name) {
		return 0
	}
	// 1. 精确配置优先（覆盖组级默认）
	if ttl, ok := cacheTTLByTool[name]; ok {
		return ttl
	}
	// 2. 查工具组默认 TTL
	if group, ok := toolGroupMap[name]; ok {
		if ttl, ok := groupDefaultTTL[group]; ok {
			return ttl
		}
	}
	// 3. 未知工具不缓存
	return 0
}

// privateCacheEpoch 记录每个用户的「私有数据版本号」（033 批次，034 保留为纵深防御）。
//
// 写工具成功后 bump 一次，私有工具的缓存 key 会跟着变 → 旧条目自然不可达，
// 由 freecache 的 TTL/LRU 回收。这样无需枚举/删除 key（freecache 不支持前缀删除），
// 也不必 Clear() 整个缓存（那会连带清掉全局共享工具的 3600s 缓存）。
//
// 按**用户**分代而不是全局分代：用户 A 写操作不应让用户 B 的私有缓存失效 ——
// 032 刚建立的隔离边界不能被 033 反向打破。
// userID=0 是合法键，覆盖桌面 / 飞书机器人 / Agent 恢复链路的单用户域。
var (
	privateCacheEpochMu sync.RWMutex
	privateCacheEpoch   = make(map[uint]uint64)
)

// bumpPrivateCacheEpoch 写工具成功执行后，让用户私有缓存整体失效。
func bumpPrivateCacheEpoch(userID uint) {
	privateCacheEpochMu.Lock()
	privateCacheEpoch[userID]++
	privateCacheEpochMu.Unlock()
}

// privateCacheEpochFor 读取用户当前的私有缓存版本号。
func privateCacheEpochFor(userID uint) uint64 {
	privateCacheEpochMu.RLock()
	v := privateCacheEpoch[userID]
	privateCacheEpochMu.RUnlock()
	return v
}

// userScopeSegment 构造缓存键的用户隔离段。
//
// 桌面端 / 飞书机器人 / Agent 恢复链路的 userID 恒为 0（单用户语义，共享同一份缓存）；
// Web 端 userID 恒 >0（users 表自增主键从 1 起，且 AuthRequired 无 token 直接 401，
// 不存在降级成 0 的匿名路径）。两者不会撞号。
//
// 用显式前缀而非裸数字，是为了让语义自解释，并让「0」明确表示桌面/机器人域 ——
// 万一将来引入匿名 Web 访问，0 段会天然退化成「匿名用户」域，不会污染桌面数据。
func userScopeSegment(userID uint) string {
	if userID == 0 {
		return "u:shared"
	}
	return "u:" + strconv.FormatUint(uint64(userID), 10)
}

// buildCacheKey 构造工具结果缓存 key：工具名 + 规范化参数。
// 规范化：去除参数 JSON 中首尾空白与多余空格，避免相同语义参数产生不同 key。
//
// 032 批次：**用户私有**工具的键额外插入 userID 隔离段 ——
// 否则用户 B 会命中用户 A 的缓存条目，data 层的 userID 隔离在缓存层被击穿。
// 033 批次：私有工具的键再带上**用户级 epoch** —— 写工具成功后 epoch+1，
// 旧条目自然不可达，实现「写后失效」。
// 034 批次：私有工具已由 cacheTTLForTool 硬闸判定为不缓存，本分支在正常运行时
// **不会被调用**；刻意保留作为纵深防御 —— 若将来有人给私有工具误配 TTL>0，
// 隔离段与写后失效仍在位，且 034 守卫会立即拦下。这不是遗留死代码。
//
// ⚠️ 全局共享工具（行情/财报/榜单等无 user_id 维度）**既不加用户段也不加 epoch**，
// key 格式自 032 起保持不变：否则同一份公共数据会按用户各存一份（内存 ×N），
// 且用户的一次写操作会把全站公共缓存一起打掉。
func buildCacheKey(toolName string, userID uint, argsJSON string) string {
	args := strings.TrimSpace(argsJSON)
	scope := ""
	if isPrivateCacheScopedTool(toolName) {
		epoch := strconv.FormatUint(privateCacheEpochFor(userID), 10)
		scope = userScopeSegment(userID) + "@" + epoch + "|"
	}
	if args == "" {
		return toolName + "|" + scope
	}
	return fmt.Sprintf("%s|%s%s", toolName, scope, args)
}

// getCachedToolResult 查询缓存，命中返回 (结果, true)，否则返回 ("", false)。
func getCachedToolResult(toolName string, userID uint, argsJSON string) (string, bool) {
	ttl := cacheTTLForTool(toolName)
	if ttl <= 0 {
		return "", false
	}
	key := buildCacheKey(toolName, userID, argsJSON)
	data, err := toolResultCache.Get([]byte(key))
	if err != nil || len(data) == 0 {
		return "", false
	}
	return string(data), true
}

// setCachedToolResult 写入缓存（按工具 TTL）。
// result 为空或为错误消息时不缓存，避免缓存失败结果。
func setCachedToolResult(toolName string, userID uint, argsJSON, result string) {
	ttl := cacheTTLForTool(toolName)
	if ttl <= 0 || strings.TrimSpace(result) == "" {
		return
	}
	// 错误/空结果不缓存
	if strings.Contains(result, "工具调用出错") || strings.Contains(result, "工具调用异常") {
		return
	}
	key := buildCacheKey(toolName, userID, argsJSON)
	// freecache 入参超过 1/1024 总容量会失败，这里 result 不会超过 8MB/1024=8KB
	// 单条 F10 返回最大约 30KB，为避免 entry 过大失败，超过 64KB 不缓存
	if len(result) > 64*1024 {
		return
	}
	_ = toolResultCache.Set([]byte(key), []byte(result), ttl)
}

// resetToolResultCache 清空工具结果缓存（仅用于测试或显式重置）。
// 033 批次：epoch map 必须一起清，否则测试间 key 会随残留 epoch 漂移。
func resetToolResultCache() {
	toolResultCache.Clear()
	privateCacheEpochMu.Lock()
	privateCacheEpoch = make(map[uint]uint64)
	privateCacheEpochMu.Unlock()
}
