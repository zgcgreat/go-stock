# WAVE LOGS: 041 全量同步

- **Req ID**: `041-upstream-web-sync-2026-11-28`

## W1 data 基础 ✅
- models.go +TdxUnusualEvent（共享型）；db/chat_memory + server.go 两处迁移。
- data/tdx_unusual_stats.go checkout（598 行）+ SaveTdxUnusualEvents（落库去重）。
- 两个 TDX AI 工具 checkout（706 行）+ 注册/分组/关键词。
- 北交所识别 3 行；f54f94d 工具描述/常驻/TTL；2993f63 builtin_models.go。

## W2 AI 核心 ✅（隔离改造）
- 提示词两段式：sysprompt_cache +assembleStaticSysPromptPrefix；agent_api 保留 loadUserProfileFor(req.UserID)。
- agent_context 分钟级时间；chat_memory 头400+尾200截断；agent_trace CachedTokens。
- **eino 不升级**：v0.9.18 已有 CachedTokens，剥离 CacheWriteTokens（避免跨5版本升级）。
- **recall 缓存丢弃**：上游无 user 键会跨用户串味（L-70），直连 loadLastSessionRecall。
- ltm_retention.go 新建：prune 按 Metadata[user] 分组（本地单库结构）。
- Settings +2 字段（10000/90）+4 Get/Set 函数。

## W3 三层接线 ✅
- handler: upstream041_handler.go（TDX×4 + 股东 + LTM 保留策略×2）。
- 采集落库: tdx_unusual_monitor.go 加 BJ 市场 + 落库与推送解耦。
- route: server.go +7 路由；bridge: wails-bridge.js +7 export +2 别名。

## W4 前端 ✅
- TdxUnusualStatsPanel.vue checkout（804 行）+ researchIndex tab/白名单。
- K线 VPVR 两 JS checkout（零偏离）+ computeMeasureStats 注入 profile。
- 资金流向图：bk/conceptFundFlowChart 上游版 + reapplay Web 偏离（import/TopList 500）。
- Home.vue 资金流向图区块（文本折叠按钮，避免新图标依赖）。
- stock.vue 股东数据块（import/变量/8 函数/卡片/表格列/onMounted 触发）。
- knowledge-base-manager 保留策略 UI；ai-config-manager 预设更新；about 版本标签。
- b9d356a 页签滚动：Web 类名不存在，跳过（问题不复现）。

## W5 验证交付 ✅
- go build 全量绿；Vite build 5m22s 绿；bundle 关键字/API 路径全命中。
- 隔离负向 4 项 + TDX 落库去重 + data 定向全绿。
- 三层集合差齐全；gofmt 三处对齐后复查绿。
- dist 换盘（备份 dist-old-041）。
