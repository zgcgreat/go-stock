# 017 · 上游 5 提交 × 符号级 Web 同步审计（audit-D-new-commits）

> **日期**：2026-11-13　**模式**：只读审计（0 源码改动，仅生成本文件）
> **范围**：上游 `4dcfd76..origin/dev`（终点 `dbdf8e7`）5 个提交、`git diff --name-status` 复核出的 35 个改动文件
> **Web 基线**：分支 `dev-web`，`HEAD=32bbfa0`；工作区存在大量未提交改动（014/016 批次的用户隔离与扫描结果进程内回放改造），**本文「Web 现状」以工作区当前实际代码为准**（`Grep/Read` 读到的是工作区文件），并在必要处标注 HEAD 提交态
> **拓扑事实**：`git merge-base HEAD origin/dev = c26304f`；`4dcfd76` **不是** HEAD 的祖先（`--is-ancestor` = NO）；`HEAD...origin/dev = 333 / 72`。即 Web 不是 merge 上游，而是**逐轮挑拣移植**，故"文件同名"普遍存在但内容多为旧版
> **判定口径**：
> - **已同步**：上游本轮新增/修改的符号在 Web 存在且行为等价
> - **部分同步**：Web 存在同名旧版 / 等价载体 / 调用点，但缺本轮增量逻辑（含"有调用无定义"的半成品）
> - **未同步**：Web 完全不存在该符号或等价实现
> - **刻意不适用**：桌面 / Wails 专属载体，Web 架构上不采用（但"功能等价的 REST/SSE 实现"另计，不因载体不适用而免责）
> **证据图例**：`<sha>:<path>:<line>` = 上游该提交的文件内容或 diff 位置；`工作区 <path>:<line>` = 本地当前文件；`016/...md:行` = 前序批次审计结论

---

## ① 结论摘要

### 1.1 统计（5 提交 × 93 符号）

| 提交 | 主题 | 符号数 | 已同步 | 部分同步 | 未同步 | 刻意不适用 |
|---|---|---:|---:|---:|---:|---:|
| `3aa0c20` | MASS 扫描/回测/边缘拖拽 | 34 | 0 | 8 | 23 | 3 |
| `3bcf7bb` | 2026.11 文档 + README | 2 | 0 | 0 | 0 | 2 |
| `fdef448` | Agent 流式路由 + DeepAgents 升级 | 14 | 0 | 6 | 7 | 1 |
| `fd4db49` | 买卖点信号面板 + 历史轮次回看 | 16 | 0 | 3 | 11 | 2 |
| `dbdf8e7` | K 线分页边界 + 加载更早历史 | 27 | 1 | 11 | 15 | 0 |
| **合计** | | **93** | **1** | **28** | **56** | **8** |

- **唯一「已同步」项**：`dbdf8e7` 的 `klineCutoffKey()`（上游本轮未改它，Web 早已存在，见 D12）。
- **56 项未同步（60%）**：主体是 3aa0c20 的 MASS 全链路（6 API + 4 类型 + 2 个新 Go 文件 + 2 个新 Panel + 拖拽 composable）与 fdef448 的 `reactTurnRouter`。
- **28 项部分同步（30%）**：几乎都是"Web 有旧版载体、缺本轮增量"。这是本仓库的典型风险——**同名文件 ≠ 已同步**。
- **8 项刻意不适用**：Wails 桌面生成物（`App.d.ts/App.js/models.ts`）、文档、以及 2 处"描述纠偏"占位。

### 1.2 五条关键结论

1. **3aa0c20 全链路未落地**：6 个新 API、4 个核心类型、2 个 Go 扫描器文件、2 个 Vue Panel、`useEdgeTriggerDrag.ts` 在 Web **文件级全部缺失**；全仓 `*.go` Grep `MassZone|MassBacktest|Boards|isAShareStock|boardOf` **0 命中**，前端 Grep `massScan|massBacktest|useEdgeTriggerDrag` **0 命中**。Web 只有 010/016 批次的旧版 `market-scan` 三层接线可作移植模板。
2. **fdef448 实际不含任何前端改动**：`--name-status` 证实该提交只动 `backend/agent/*` + 测试 + `godtx/main.go` + `go.mod/go.sum`。需求中"`FloatingAgentAssistant.vue` 的流式输出路由"**不在本提交**；`FloatingAgentAssistant.vue` 在 `3aa0c20` 里的改动只是**边缘触发条拖拽**，与流式路由无关。Web 侧流式路由的"消费端"（`agent-chat.vue:671` 的 `reasoning_content`）早已存在，缺的是后端"生产端" `reactTurnRouter`。
3. **fd4db49 文件归属需纠偏**：该提交**只改** `StockLightweightKlineChart.vue`(6 行) + `aiRecommendStocksList.vue`(195 行)；需求中提到的 `SignalMonitorPanel.vue` 在 `3aa0c20`、`kline-analysis.vue` 在 `dbdf8e7`。"历史轮次回看"的真实落点是 `aiRecommendStocksList.vue` 的「买卖点信号」页签（`localStorage` 缓存 8 轮），**无新增后端取数接口**。
4. **dbdf8e7 是"半同步 + 一处悬空引用"**：Web 已有 `GetMACKLineDataBefore` / `klineCutoffKey` / `GetStockKLinePageWithFallback` / `loadOlderHistory` 旧版链路，缺 `GetKLineDataBefore` / `macSymbolBarsPaged` / `klineKeyLE` / `filterKLineDataBefore` 与 OKX history-candles。**特别地**：Web `StockLightweightKlineChart.vue:3524/3529` 已调用 `formatYmdCompactShanghai/formatYmdHmsCompactShanghai`，但 `kline/time.ts` 无定义、组件 import 也无 → **运行时 `ReferenceError`，Web 当前"加载更早历史"链路实际是坏的**（移植上游 D17/D18/D19 恰好可修复）。
5. **3bcf7bb 低风险**：README 更新日志 + 新增说明文档，均为桌面发版文案，Web 不发版，**刻意不适用**（如需对外说明可选择性摘录）。

### 1.3 35 文件复核与 2 处描述纠偏

`git diff --name-status 4dcfd76 origin/dev` = 35 文件，逐提交归并（`git log --name-status --reverse`）后与需求描述核对：

| 提交 | 实际改动文件数 | 与需求描述差异 |
|---|---:|---|
| `3aa0c20` | 14 | 一致（含 `tdx_kline_api.go` 的 `isAShareStock/boardOf`，需求归到"配置化改造"，实为独立新增函数） |
| `3bcf7bb` | 2 | 一致 |
| `fdef448` | 8 | ❌ **需求误挂 `FloatingAgentAssistant.vue`**：本提交 0 前端文件；另含 `go.mod/go.sum` 依赖升级、`godtx/main.go`，需求未提 |
| `fd4db49` | 2 | ❌ **需求误挂 `SignalMonitorPanel.vue` / `kline-analysis.vue`**：二者分别在 `3aa0c20` / `dbdf8e7`；本提交另含 `StockLightweightKlineChart.vue` 的 `titleQuote` 改动 |
| `dbdf8e7` | 11 | 需求漏提 `okx_trade_api.go`、4 个 live/unit 测试文件、`kline-analysis.vue`；`StockLightweightKlineChart.vue` 的改动主体是"快捷指数切换 + effectiveCode 重构"，远不止"加载更早历史交互" |

> 去重后文件集合 = 35，与 `name-status` 完全对齐。

---

## ② 按提交分节（符号级）

### 2.1 `3aa0c20` feat: MASS 预警扫描周期与趋势过滤可配置，新增 MASS 区间扫描与策略回测；边缘触发条支持拖拽吸附（34 项）

| 符号 | 上游行为 | Web 现状 | 判定 | 证据(路径:行号) | 建议动作 |
|---|---|---|---|---|---|
| A01 `App.StartMassZoneScan(req)` | Wails App 方法，注入 `MassZoneScanCallbacks`，经 `runtime.EventsEmit` 推 `massZoneScanProgress`/`massZoneScanHit` | 全仓 Grep 无 `StartMassZoneScan`；Web 走 Vite alias → `services/wails-bridge.js` REST/SSE，无对应端点 | 未同步 | `3aa0c20:app.go:2289`；工作区 `internal/webserver/server.go:193-209`（仅 market-scan 4 路由）；工作区 `frontend/vite.config.js:24-32` | 按 016「三层集合差」补 `handler → server.go 路由 → wails-bridge.js 导出`；`app.go` 载体本身**刻意不适用** |
| A02 `App.StopMassZoneScan()` | 停止扫描（异步生效） | 无同名/等价 | 未同步 | `3aa0c20:app.go:2312` | 同 A01，补 stop 端点 |
| A03 `App.GetMassZoneScanStatus()` | 返回 `MassZoneScanProgress` 快照 | 无；Web 有 `GetMarketSignalScanStatus` 旧版可作模板 | 未同步 | `3aa0c20:app.go:2317`；工作区 `wails-bridge.js:3690-3693` | 补 status 端点（模板现成） |
| A04 `App.StartMassBacktest(req)` | 启动 9 策略并行回测，推 `massBacktestProgress/Event/Result` 三事件 | 无 | 未同步 | `3aa0c20:app.go:2323` | 同 A01；注意三事件需 SSE 广播映射 |
| A05 `App.StopMassBacktest()` | 停止回测 | 无 | 未同步 | `3aa0c20:app.go:2346` | 补 stop 端点 |
| A06 `App.GetMassBacktestStatus()` | 返回 `MassBacktestProgress` | 无 | 未同步 | `3aa0c20:app.go:2351` | 补 status 端点 |
| A07 5 个 SSE 事件名 | `massZoneScanProgress`/`massZoneScanHit`/`massBacktestProgress`/`massBacktestEvent`/`massBacktestResult`，Go 侧 300ms 节流 | 无；Web SSE 广播只覆盖 `marketSignalScanProgress/Hit` | 未同步 | `3aa0c20:app.go:2290-2345`；工作区 `internal/handlers/signal_handler.go:161-168` | 在 `broadcastScanEvent` 侧新增 5 个事件名映射；300ms 节流需服务端实现 |
| A08 `MassZoneScanRequest` | 7 字段：`Markets/Boards/Klt/MinTrendScore/TrendChecks/MinZoneBars/MaxZoneBars` | 全仓 `*.go` Grep `MassZoneScan` 0 命中 | 未同步 | `3aa0c20:mass_zone_scanner.go:56-65`；`3aa0c20:models.ts:3145-3178` | 补 Go struct + Web TS 类型（`models.ts` 生成物不适用，见 A30） |
| A09 `MassZoneScanProgress` | `Running/Total/Scanned/Hits/Current/StartedAt/FinishedAt/Error` | 无 | 未同步 | `3aa0c20:mass_zone_scanner.go:91-101` | 同 A08 |
| A10 `MassBacktestRequest` | `Markets/Boards/LookbackBars/SampleLimit` | 无 | 未同步 | `3aa0c20:mass_backtest.go:50-56` | 同 A08 |
| A11 `MassBacktestProgress` | 含 `Events` 计数的进度快照 | 无 | 未同步 | `3aa0c20:mass_backtest.go:102-112` | 同 A08 |
| A12 附属 DTO 组 | `MassZoneHit`(19 字段) / `MassBacktestEvent`(含 `Rets`/`Holds` map) / `MassBacktestStat`(11 字段) / `MassBacktestResult` / 两组 `Callbacks` | 无 | 未同步 | `3aa0c20:mass_zone_scanner.go:67-88,103-106`；`3aa0c20:mass_backtest.go:58-100,114-119` | 随 A08-A11 一并补；`Rets/Holds` map 需 SSE 序列化验证 |
| A13 `mass_zone_scanner.go` 扫描器内核 | 常量 `massScanKltDefault="101"`/`massScanLimit=300`/`massScanMinBars=150`；`massKlt()`、`massValidCount()`、`massBulgeStart()`、`massUptrendScore()`/`massUptrendAt()`、`massTrendSel()`、`massTrendRescore()`、`run()`/`scanOne()`/`finish()`、单例 `massZoneScannerInst` + `Start/Stop/GetStatus` | **文件不存在**（`ls` MISSING） | 未同步 | `3aa0c20:mass_zone_scanner.go:37-491`（声明行 37/40/50/53/118/139/149/156/259/352/365/407/418/459/477） | 整文件移植；复用 Web 已有 `massAdaptiveThresholds` / `massIndexValues`（`StockLightweightKlineChart.vue:21,28`）保持口径一致 |
| A14 `mass_backtest.go` 回测内核 | 常量 `massBtMinBars=250`/`massBtMaxHold=40`/`massBtKlt="101"`；`massBtStrategies`(9 种卖出) / `massBtBuckets`(5 桶) / `massBtBucketsOf()` / `massBtStats.add()/snapshot()` / `massBtThresholdsUntil()` / `massBtSimulate()` / `run()/btScanOne()/btRecordEvent()/finish()` | **文件不存在**（`ls` MISSING） | 未同步 | `3aa0c20:mass_backtest.go:41-632`（声明行 41/44/47/121/137/140/159/169/173/187/261/282/292/299/395/419/484/538/561） | 整文件移植；入口按上游保持隐藏（A24） |
| A15 `MarketSignalScanRequest.Boards` | 新增 `Boards []string`（`main/gem/star/bj`）字段 | Web 有同名 struct 但**无该字段**（Grep `Boards` 0 命中） | 部分同步 | `3aa0c20:market_signal_scanner.go:70`；`3aa0c20:models.ts:3077`；工作区 `backend/data/market_signal_scanner.go:74` | 补字段 + 前端 TS 类型 + REST 请求体；与 A16/A17/A18 成组 |
| A16 `marketSignalScanner.run()` 板块过滤 | `boards` map 白名单 + `isAShareStock()` 剔非个股 + `boardOf()` 过滤，空=全部 | Web 有 `run()` 旧版，无 boards/剔非个股逻辑 | 部分同步 | `3aa0c20:market_signal_scanner.go:198-220`；工作区 `backend/data/market_signal_scanner.go:47,74` | 补 3 行过滤；注意 Web 的 `market-scan` 结果是**进程内环形缓冲**（016 方案 C），过滤会改变命中集 |
| A17 `isAShareStock(st)` | 代码前缀白名单（SH 600/601/603/605/688/689；SZ 000/001/002/003/300/301/302；BJ 43/83/87/92）剔 ETF/债券/B 股 | 全仓 Grep 0 命中 | 未同步 | `3aa0c20:tdx_kline_api.go:1416-1442` | 移植到 Web `tdx_kline_api.go`；供 A13/A14/A16 共用 |
| A18 `boardOf(st)` | 返回 `main/gem/star/bj` | 全仓 Grep 0 命中 | 未同步 | `3aa0c20:tdx_kline_api.go:1444-1472` | 同 A17 |
| A19 `MassZoneScanPanel.vue` | 新组件：`markets/boards/klt/trendChecks/minTrendScore/zoneDayIdx/progress/rows` 状态；`StartMassZoneScan` 调用；`EventsOn('massZoneScanProgress'/'massZoneScanHit')` + `onMounted` 接 `GetMassZoneScanStatus`；`exportExcel()`；K 线复核弹窗 | **文件不存在** | 未同步 | `3aa0c20:MassZoneScanPanel.vue:14-262`（声明行 14/19/27/34/42/54/63/79/92/94/118/138/143-159/232） | 整组件移植；`EventsOn` 改 Web SSE 订阅，`ExportTableToXLSX` Web bridge 已存在（A27） |
| A20 `MassBacktestPanel.vue` | 新组件：`lookbackBars/sampleLimit/progress/stats/resultInfo/events`；3 事件订阅；`bestAvgRetByBucket()`；`exportExcel()` | **文件不存在** | 未同步 | `3aa0c20:MassBacktestPanel.vue:15-290`（声明行 19/20/28/35/43/50/58/74/76/79/110/127/129/147/153/156/163/169/177/257） | 整组件移植；入口按上游保持隐藏 |
| A21 `useEdgeTriggerDrag.ts` | 常量 `FLOAT_SIZE=48`/`SNAP=28`/`MOVE_THRESHOLD=5`；`EdgeTriggerDragOptions`；`useEdgeTriggerDrag()` 返回 `floating/dragging/moved/side/style/onPointerDown`；pointer capture + localStorage 持久化 + resize 收拢 | **文件不存在**；前端 Grep `useEdgeTriggerDrag` 0 命中 | 未同步 | `3aa0c20:useEdgeTriggerDrag.ts:1-179` | 整文件移植（纯前端、无后端依赖，最低风险可移植项） |
| A22 `FloatingAgentAssistant.vue` 拖拽接线 | `onTriggerClick()` 抑制拖动后误开面板；`triggerStyle`；4 个 CSS 类 `edge-trigger-floating/dragging/dock-left`；`@pointerdown`；`storageKey:'go-stock.trigger.ai'`；`user-select/touch-action:none` | Web 有旧版触发条（`@click="togglePanel"`），Grep 拖拽符号 0 命中 | 部分同步 | `3aa0c20:FloatingAgentAssistant.vue:5-15,1617-1638,2229-2272`；工作区 `FloatingAgentAssistant.vue:673`（thinkingMode 等旧态） | 增量合入；注意 Web 该文件有 014 用户隔离改造（`sk()` 命名空间），拖拽 storageKey 需套用 `scopedKey` 或明确全局共享（见 ④） |
| A23 `SignalMonitorPanel.isScanTab` | `computed(() => activeTab==='marketScan'||'massScan'||'massBacktest')`，替换 4 处硬编码 `marketScan` 判断（watch/visible/按钮 v-if） | Web 有等价旧版：4 处 `activeTab.value === 'marketScan'` 硬编码 | 部分同步 | `3aa0c20:SignalMonitorPanel.vue:38,249,371,420,673`；工作区 `SignalMonitorPanel.vue:344-346,393,640` | 用 `isScanTab` 收口（避免每加一个扫描页签漏改一处） |
| A24 两个 MASS 页签 | `NTabPane name="massScan"` + 注释隐藏的 `massBacktest`；`v-else-if` 挂载 A19/A20 | Web 只有 4 个页签（stock/okx/okxLive/marketScan） | 未同步 | `3aa0c20:SignalMonitorPanel.vue:693-700`；工作区 `SignalMonitorPanel.vue:652-663` | 补页签；回测入口按上游保持注释隐藏 |
| A25 `SignalMonitorPanel.vue` 拖拽接线 | `storageKey:'go-stock.trigger.signal'`、`defaultTopOffset:130`、同款 4 CSS 类 | Web 有旧版触发条，无拖拽 | 部分同步 | `3aa0c20:SignalMonitorPanel.vue:19,249-268,643-650,1157-1200` | 同 A22；`defaultTopOffset` 还原原 CSS `calc(50% + 130px)` |
| A26 `MarketSignalScanPanel.boards` | `boards = ref([])` + `boardOptions`(主板/创业板/科创板/北交所) + 板块细分下拉 + `startScan()` 传 `boards` | Web 有该组件旧版（`StartMarketSignalScan` 在 `:128`），无 boards/下拉 | 部分同步 | `3aa0c20:MarketSignalScanPanel.vue:31-38,95,251-256`；工作区 `MarketSignalScanPanel.vue:16,128` | 增量合入；依赖 A15 |
| A27 `exportExcel()` + 导出Excel 按钮 | 调 `ExportTableToXLSX(fname, {sheetName,columns,rows})`，12 列，文件名带时间戳 | Web **底层能力已存在**（`wails-bridge.js:2362`、`allStockList.vue:343`），但本组件无导出按钮/函数 | 部分同步 | `3aa0c20:MarketSignalScanPanel.vue:16,201-238,300-303`；工作区 `frontend/src/services/wails-bridge.js:2359-2363` | 直接移植 UI 层；无后端改动，低风险 |
| A28 `App.d.ts` 6 个声明 | `GetMassBacktestStatus`/`GetMassZoneScanStatus`/`StartMassBacktest`/`StartMassZoneScan`/`StopMassBacktest`/`StopMassZoneScan` | Web 存在该文件但 Vite alias 将 `wailsjs/go/main/App` 重定向到 `utils/wails-bridge.js`，生成物不参与构建 | 刻意不适用 | `3aa0c20:App.d.ts:394,764,776`；工作区 `vite.config.js:24-32`；016/01-analysis.md:71 | 不移植；需在 `wails-bridge.js` 补同名导出（016 铁律） |
| A29 `App.js` 6 个导出 | 同上 6 个 `window.go.main.App.*` 包装 | 同 A28 | 刻意不适用 | `3aa0c20:App.js:773,1513,1537` | 不移植 |
| A30 `models.ts` 4 个 class + `Boards` 字段 | `MassBacktestProgress/Request`、`MassZoneScanProgress/Request` + `MarketSignalScanRequest.boards` | Web 存在 `models.ts`，但属桌面生成物；Web 组件 TS 类型若引用该命名空间需人工确认 | 刻意不适用 | `3aa0c20:models.ts:3077,3089-3180`；工作区 `frontend/wailsjs/go/models.ts`（存在） | 不整文件移植；若 Web 侧需类型，手工补到 Web 自有类型文件 |
| A31 MASS 扫描周期「配置字段」 | `klt`/`kltOptions`(日K/60/30/15/5/1分/周K)、`zoneDayIdx`/`zoneDayPresets`、`zoneUnit` computed（天/周/根）、`zoneColLabel` | Web 无（组件不存在） | 未同步 | `3aa0c20:MassZoneScanPanel.vue:42-52,79-89`；`3aa0c20:mass_zone_scanner.go:37,40` | 随 A19 移植；后端 `massKlt()` 白名单校验需一并 |
| A32 趋势过滤「开关」 | `trendChecks`(ma_align/ma20_up/supertrend/adx/donchian 多选)、`trendCheckOptions`、`minTrendScore`(≥1~5)、`trendScoreOptions`；后端 `massTrendSel()`/`massTrendRescore()` 钳制 | Web 无 | 未同步 | `3aa0c20:MassZoneScanPanel.vue:54-77,295-299`；`3aa0c20:mass_zone_scanner.go:459,477` | 随 A19/A13 移植 |
| A33 Web 三层接线基线（移植模板核对） | 上游本轮**未新增 settings 配置表 / `GetConfig` 字段**；MassZoneScanPanel 里 `GetConfig()` 仅取 `darkTheme`。所谓"配置字段"全部落在 Request DTO + Panel ref | Web 已有 `market-scan` 的 `handler(4) → server.go(4 路由) → wails-bridge.js(4 导出)` 三层，且 016 批次额外加了 `/hits` 端点与进程内回放 | 部分同步 | `3aa0c20:MassZoneScanPanel.vue:157`；工作区 `internal/handlers/signal_handler.go:152-192`、`internal/webserver/server.go:193-209`、`wails-bridge.js:3673-3707`；016/01-analysis.md:83-88 | **以 Web 三层为移植模板**，不要照抄 `app.go`；MASS 6 端点按此形状补齐 |
| A34 板块细分选项常量 | `main/gem/star/bj` 四值，前后端共用 | Web 无 | 未同步 | `3aa0c20:MarketSignalScanPanel.vue:31-38`；`3aa0c20:market_signal_scanner.go:200-207` | 与 A15/A17/A18 成组，建议抽常量避免前后端漂移 |

> **本节层次标注**：A01-A07 = route/bridge 层（桌面 app.go 为 Wails 载体，Web 需 REST/SSE 等价物）；A08-A14 = data 层（Go）；A15-A18 = data 层配置化；A19-A27、A31-A34 = component/配置表（前端 ref）；A28-A30 = bridge 生成物（刻意不适用）。

---

### 2.2 `3bcf7bb` docs: 新增 2026.11 新功能介绍与使用说明，更新 README 更新日志（2 项）

| 符号 | 上游行为 | Web 现状 | 判定 | 证据(路径:行号) | 建议动作 |
|---|---|---|---|---|---|
| E01 `README.md` 更新日志 | 新增「2026.11.08 新增 MASS 预警扫描与边缘触发条拖拽吸附」8 行，含 MASS 扫描/回测/板块过滤/拖拽 4 条 + 文档链接 | Web 有 `README.md`（未含该段） | 刻意不适用 | `3bcf7bb:README.md:161-168` | 桌面发版文案，Web 不发版；如做 Web 功能上线说明，可摘录改写，勿整段照抄（会宣传 Web 尚未实现的 MASS 功能） |
| E02 `docs/2026.11新功能介绍与使用说明.md` | 110 行新文档：功能总览表、MASS 扫描参数表（市场/板块/周期/趋势自选/过滤档/预警根数）、使用步骤、事件名 `massZoneScanProgress/Hit` | **文件不存在**（`ls` MISSING） | 刻意不适用 | `3bcf7bb:docs/2026.11新功能介绍与使用说明.md:1-110` | 低风险；MASS 功能落地 Web 后可据此改写 Web 版帮助，现阶段不合入（避免文档与实现不一致） |

---

### 2.3 `fdef448` feat(agent): 优化 Agent 流式输出路由与 DeepAgents 自动升级规则（14 项）

> **纠偏**：本提交 `--name-status` 仅 8 文件，全为后端 Go / 测试 / 依赖，**无前端文件**。`FloatingAgentAssistant.vue` 的流式路由不在本提交（见 B13）。

| 符号 | 上游行为 | Web 现状 | 判定 | 证据(路径:行号) | 建议动作 |
|---|---|---|---|---|---|
| B01 `classifyComplexity()` | 在 `switch intent` 前插入 `if shouldAutoSelectDeepAgents(...) return DeepAgents`（仅 `agentMode` 为空时生效） | Web 有 `classifyComplexity` 旧版，无前置分支 | 部分同步 | `fdef448:agent.go:62-73`；工作区 `backend/agent/agent.go:63,136` | 增量合入 3 行；确认 Web `Mode` 枚举含 `DeepAgents`（Web `agent_run.go:47` 注释引用同一套判定） |
| B02 `shouldAutoSelectDeepAgents()` | 新函数：命中 `deepResearchMarkers` 即升级；或 `IntentComprehensiveReport && (>120 字 \|\| containsMultiSubject)` | 全仓 Grep 0 命中 | 未同步 | `fdef448:agent.go:116-145` | 移植；`>120` 阈值与 `containsMultiSubject` 需与 Web 旧版一致（避免两套标准） |
| B03 `deepResearchMarkers` | 10 个关键词：深度研究/深度调研/深度报告/调研报告/多步/分步/一步步/写一份报告/生成报告/输出报告/产出报告 | 无 | 未同步 | `fdef448:agent.go:119-128` | 随 B02 移植；关键词收紧，勿泛化 |
| B04 `optimisticFlushThreshold = 300` | React 流式缓冲超 300 runes 且未见工具信号 → 乐观刷回答并转直通 | 无 | 未同步 | `fdef448:agent_api.go:518-522` | 随 B05 移植；新增 `unicode/utf8` import（`fdef448:agent_api.go:19`） |
| B05 `reactTurnRouter` 类型 | 10 字段：`send/fullResp/buf/bufRunes/inToolTurn/direct/sawToolMsg/inThink/sentAnswer` 状态机 | 无（`backend/agent` Grep `reactTurnRouter` 0 命中） | 未同步 | `fdef448:agent_api.go:524-556` | 整类型移植 |
| B06 router 12 方法组 | `newReactTurnRouter/emitThinking/emitAnswer/handleContentChunk/routeOutsideThink/onToolCalls/onToolResult/onFinishReason/flushEOF/flushAnswer/flushBufferAsThinking/stripThink`；`<think>` 跨分片剥离状态机 | 无 | 未同步 | `fdef448:agent_api.go:558-700` | 整组移植；**这是本提交核心**，与 B09 测试成对 |
| B07 `runReact()` 接线 | Content 不再直发 `ch`，改 `router.handleContentChunk()`；`ToolCalls`/`Tool` 角色/`FinishReason`/EOF 分别触发路由回调；`fullResponse` 只累积正式回答；日志 `srSentContentMsgs` → `router.sentAnswer` | Web 有 `runReact` 旧版（直接 `fullResponse.WriteString` + `safeSend(Content)`） | 部分同步 | `fdef448:agent_api.go:812-875`；工作区 `backend/agent/agent_api.go`（旧版循环） | 按 diff 替换循环；注意 Web 该文件在 014 批次有用户隔离改动，逐 hunk 合入勿整文件覆盖 |
| B08 `runReactWithAgent()` 接线 | 与 B07 同一套 router，保持两条 React 路径行为一致 | Web 有旧版 | 部分同步 | `fdef448:agent_api.go:1452-1495` | 同 B07 |
| B09 `agent_api_router_test.go`（新增 273 行） | **固化 12 个行为**：工具轮评论→思考区、多轮工具、Content+ToolCalls 同分片、`<think>` 跨分片/同分片/未闭合、>300 runes 乐观直通、短回答 stop 才刷、无 finish_reason 的 EOF 兜底、**超长评论前缀泄漏（记录在案）**、工具结果后截断 | **文件不存在**（`ls` MISSING）；Web 有 `agent_api_test.go` 但无 router 用例 | 未同步 | `fdef448:agent_api_router_test.go:1-273`（用例行 78/104/127/143/162/179/193/215/230/244/262；`routerHarness:19`） | 整文件移植（纯单测、不触网）；它把"乐观直通泄漏"明确记为已知取舍，Web 移植时不可擅自改行为 |
| B10 `agent_intent_test.go` / `agent_test.go` 各 +4 用例 | 固化 DeepAgents 自动升级：显式深度研究、分步执行、综合报告 >120 字、多主体交叉 | Web 两文件均存在（`agent_intent_test.go:20`、`agent_test.go:171`），但无这 4 条 | 部分同步 | `fdef448:agent_intent_test.go:18-24`；`fdef448:agent_test.go:168-174`；工作区同名文件 | 补 4 条用例（与 B01/B02 成对验收） |
| B11 `godtx/main.go` | `gotdx.New(gotdx.WithAutoSelectFastest(true))` → `gotdx.New()`（新版 gotdx 移除该 option，改为连接池按分钟测速） | Web 仍是旧写法 | 未同步 | `fdef448:godtx/main.go:8`；工作区 `backend/cmd/godtx/main.go:8` | **与 B12 依赖升级耦合**：不升级 gotdx 就改会编译失败；二者必须同批 |
| B12 `go.mod` / `go.sum` 依赖升级 | `bensema/gotdx` `20260829`→`20261104`、`eino 0.9.21→0.9.22`、`gemini 0.1.36→0.1.37`、`x/sys 0.48→0.49`、`x/text 0.42→0.43`、`modernc.org/sqlite 1.59→1.61`、`libc 1.75.7→1.79.0`、`go-humanize/strftime/x/sync` 等 | Web 版本**整体更旧**：gotdx `20260829`、eino `0.9.18`、gemini `0.1.34`、x/sys `0.48.0`、x/text `0.42.0`、sqlite `1.54.0` | 部分同步 | `fdef448:go.mod:14-66`；工作区 `go.mod:14,19,23,58,59,66` | **需设计决策**：Web 落后不止一轮，逐项升级需跑全量 `go test`；`modernc.org/sqlite` 大版本跨越需回归 DB 层 |
| B13 `FloatingAgentAssistant.vue`（纠偏占位） | 本提交**未改**该文件；需求所述"流式输出路由"的前端不在本提交。`3aa0c20` 对该文件的改动仅是边缘拖拽（A22） | Web 有该文件（含 014 隔离改造），流式消费端在 `agent-chat.vue` | 刻意不适用 | `git log --name-status fdef448`（0 前端）；工作区 `FloatingAgentAssistant.vue:673,1689` | 无需按本提交动作；勿误把 A22 拖拽当成流式路由同步 |
| B14 前端 `reasoning_content` 消费端一致性 | 上游 router 产出 `ReasoningContent`（思考区）与 `Content`（回答区）分离；前端收到首个 content 才收起思考区 | Web **消费端已存在**：`agent-chat.vue:671-675` 处理 `data['reasoning_content']`、`t-chat-reasoning` 折叠区、`typewriterEffect.js` 思考样式、`MessageGroup.vue` 折叠交互 | 部分同步 | `fdef448:agent_api.go:524-556`（生产端）；工作区 `frontend/src/components/agent-chat.vue:65-68,671`；工作区 `utils/typewriterEffect.js:299,364` | 生产端（B05-B08）补上后**前端无需改动**即可受益；但需实机验证"思考区收起时机"与新路由语义匹配 |

---

### 2.4 `fd4db49` feat(ui): 优化买卖点信号面板交互与历史轮次回看（16 项）

> **纠偏**：本提交只改 `StockLightweightKlineChart.vue`(6 行) + `aiRecommendStocksList.vue`(195 行)。`SignalMonitorPanel.vue`（3aa0c20）/`kline-analysis.vue`（dbdf8e7）不在本提交。

| 符号 | 上游行为 | Web 现状 | 判定 | 证据(路径:行号) | 建议动作 |
|---|---|---|---|---|---|
| C01 `titleQuote` computed | `defaultLatestRawRow.value` → `hoverRawRow.value ?? defaultLatestRawRow.value`；标题价格/涨跌幅跟随十字线 | Web `titleQuote` **仍是旧版**（`defaultLatestRawRow.value`）；但 Web 另一个 computed 已用 `hoverRawRow.value ?? defaultLatestRawRow.value` 等价逻辑 | 部分同步 | `fd4db49:StockLightweightKlineChart.vue:2622-2631`；工作区 `StockLightweightKlineChart.vue:2471-2472`（旧）、`:2486`（等价 hover 优先）、`:2493,4097`（其他 hover 用法） | 1 行改动；先确认 Web `:2486` 那个 computed 是否已覆盖标题展示，避免重复 |
| C02 `SIGNAL_CACHE_KEY` / `SIGNAL_CACHE_MAX_SCANS` | `'ai-recommend-signal-scan-cache'` / `8` | Web Grep `SIGNAL_CACHE` 0 命中 | 未同步 | `fd4db49:aiRecommendStocksList.vue:851-852` | 移植；**键名必须套 Web `scopedKey()`**（见 ④ 用户隔离） |
| C03 `signalSnapshotsRef` / `signalViewIndexRef` / `signalSnapshotOptions` | 快照数组、当前查看轮次、下拉 options（`MM-dd HH:mm · 股池 · N信号`） | 无 | 未同步 | `fd4db49:aiRecommendStocksList.vue:853-862` | 随 C02 移植 |
| C04 `signalPaneRef` / `signalPaneHeight` / `updateSignalPaneHeight()` | 实测页签顶部 + `getBoundingClientRect`，`Math.max(240, innerHeight - top - 76)`，补偿 `.n-scrollbar-container` 滚动 | 无 | 未同步 | `fd4db49:aiRecommendStocksList.vue:1110-1122` | 移植；Web 外层布局若不同需复测 76px 补偿值 |
| C05 `viewSignalSnapshot(idx)` | 切换轮次：还原 `rows/insufficient/scanned/lastScanAt` 并 `refreshSignalQuotes()`，**不动定时通知基线** | 无 | 未同步 | `fd4db49:aiRecommendStocksList.vue:864-874` | 随 C03 移植 |
| C06 `persistSignalCache()` | 截 8 轮写 localStorage；`QuotaExceeded` 时丢掉较老一半重试 | 无 | 未同步 | `fd4db49:aiRecommendStocksList.vue:876-889` | 移植；Web 有多用户共享 localStorage 风险（见 ④） |
| C07 `loadSignalCache()` | 启动恢复最近一轮 + 重建 `lastSignalParams`/`lastSignalKeys` 基线，避免重启后把存量信号当新增误报 | 无 | 未同步 | `fd4db49:aiRecommendStocksList.vue:891-903`；工作区 `aiRecommendStocksList.vue:773-797`（旧版基线持久化） | 移植；与 Web 已有的定时基线 `loadSignalAutoSettings()` 合并，避免两套基线 |
| C08 `clearSignalCache()` | 清空快照/视图/表格并 `removeItem` | 无 | 未同步 | `fd4db49:aiRecommendStocksList.vue:905-914` | 随 C02 移植 |
| C09 `scanSignals()` 快照入缓存 | 每轮（手动/定时）`unshift({at,klt,score,days,poolDate,poolDays,rows,insufficient})` + `persistSignalCache()`；`silent && viewIndex>0` 时不打断历史回看 | Web 有 `scanSignals()` 旧版（`:854`），无快照逻辑 | 部分同步 | `fd4db49:aiRecommendStocksList.vue:982-1002`；工作区 `aiRecommendStocksList.vue:854,917` | 增量合入；注意 Web 该函数可能含 014 隔离改动 |
| C10 `onMounted` resize / `watch(activeTabRef)` / `onBeforeUnmount` | 挂载时 `updateSignalPaneHeight()` + `resize` 监听；切到 `signal` 页签 `nextTick` 重算；卸载移除监听 | Web 有 `onMounted/onBeforeUnmount` 旧版（无 resize/无 nextTick watch） | 部分同步 | `fd4db49:aiRecommendStocksList.vue:72-76,1122-1127` | 增量合入；`import nextTick` 见 C14 |
| C11 UI「轮次」下拉 + 清除按钮 | `n-select :options="signalSnapshotOptions" @update:value="viewSignalSnapshot"`（禁用态"无缓存"）+ `清除` 按钮 | Web 有「买卖点信号」页签旧版（`:1116-1145`），无轮次控件 | 未同步 | `fd4db49:aiRecommendStocksList.vue:1222-1232`；工作区 `aiRecommendStocksList.vue:1116-1145` | 移植 UI；替换旧 `n-data-table` 外层结构（C12） |
| C12 `.signal-pane` 纵向 flex + `flex-height` 表格 | `signal-pane` flex-column、`signal-table-wrap flex:1`、`n-data-table flex-height`，表格内部滚动不被窗口底边截断 | Web 是旧版 `n-data-table :style="{height:'max(240px, calc(100vh - 330px))'}"` | 未同步 | `fd4db49:aiRecommendStocksList.vue:1213-1258,1323-1336` | 移植布局；与 C04 配套 |
| C13 说明文字补充 | 追加"每轮扫描结果自动缓存（最多 8 轮），重启后自动恢复最近一轮；通过「轮次」可回看历史扫描，正在回看时定时扫描不会打断" | Web 无该段 | 未同步 | `fd4db49:aiRecommendStocksList.vue:1236-1243` | 随 C11 移植 |
| C14 `import nextTick` | `vue` import 增加 `nextTick` | Web Grep `nextTick` 在该文件 0 命中 | 未同步 | `fd4db49:aiRecommendStocksList.vue:1-3` | 随 C10 移植 |
| C15 描述纠偏占位 | `SignalMonitorPanel.vue`/`kline-analysis.vue` 不在本提交 | — | 刻意不适用 | `git log --name-status fd4db49`（仅 2 文件） | 无需动作；按 2.1 / 2.5 节处理那两个文件 |
| C16 后端取数接口 | **无新增后端接口**：缓存纯前端 localStorage，复用 `GetAiRecommendStocksList` / `GetStockKLineWithFallback` 等旧接口 | Web 已具备这些接口（旧版） | 刻意不适用 | `fd4db49:aiRecommendStocksList.vue`（全 diff 无 handler/route 改动） | 无需后端动作；这正是"全链路可移植"的低成本项 |

---

### 2.5 `dbdf8e7` fix(kline): 修复各数据源历史分页边界并优化前端加载更早历史交互（27 项）

| 符号 | 上游行为 | Web 现状 | 判定 | 证据(路径:行号) | 建议动作 |
|---|---|---|---|---|---|
| D01 `EastMoneyKLineApi.convertStockCode()` | `validator.IsNumber(stockCode)` → `validator.IsNumberStr(stockCode)`（lancet `IsNumber` 对 string 恒 false，导致裸数字代码不加市场前缀、东财 rc=102） | Web **仍是 `IsNumber`**（bug 未修） | 未同步 | `dbdf8e7:eastmoney_kline_api.go:447-452`；工作区 `backend/data/eastmoney_kline_api.go:452` | **1 行高价值 bugfix**，建议优先移植；`IsNumberStr` 需确认 Web 依赖的 lancet 版本导出该函数 |
| D02 `FetchKLineWithFallback()` 分页口径注释 | 明确分页链路 `MAC→东财→通达信`，新浪/腾讯不参与 | Web 注释为旧版（"分页请求到东财为止"） | 未同步 | `dbdf8e7:sina_kline_api.go:579-590`；工作区 `sina_kline_api.go:645-648` | 随 D03-D06 一并更新 |
| D03 paged 分支：港美股/指数兜底 | `IsHKStockCode/IsUSStockCode/IsCSIIndexCode/IsGlobalIndexCode` → 走 `tdx-mac-ex` 或空兜底，**不走 tdx 主站** | Web paged 分支直接返回空；且港美股/海外指数的降级逻辑在**非 paged 分支**，结构不同（Web 独有腾讯海外指数兜底） | 未同步 | `dbdf8e7:sina_kline_api.go:624-634`；工作区 `sina_kline_api.go:645-660` | **需设计决策**：不能整段套 diff，否则覆盖 Web 独有的腾讯海外指数兜底；逐分支合入 |
| D04 paged 分支：tdx 主站兜底 | `fetchFromTdx(stockCode, klt, limit, end, flag)` + `fillVolumeRatio()` + `Source="tdx"` | Web 无 | 未同步 | `dbdf8e7:sina_kline_api.go:635-641` | 随 D05 移植 |
| D05 `fetchFromTdx()` 签名 | `fetchFromTdx(stockCode, klt string, limit int, end string, adjustFlag string)`；`end` 空走 `GetKLineData`，非空走 `GetKLineDataBefore` | Web 是旧签名 **4 参数**（无 end），且内部固定 `GetKLineData` | 部分同步 | `dbdf8e7:sina_kline_api.go:743-752`；工作区 `sina_kline_api.go:758-762` | 改签名 + 分流；同步改所有调用点（D06） |
| D06 非分页调用点 | `fetchFromTdx(stockCode, klt, limit, "", flag)` | Web 是 `fetchFromTdx(stockCode, klt, limit, flag)` | 部分同步 | `dbdf8e7:sina_kline_api.go:672`；工作区 `sina_kline_api.go:687` | 随 D05 |
| D07 `TdxKLineApi.macSymbolBarsPaged()` | 绕过 gotdx 库内分页缺陷：每页 `page=700`、按实际返回数推进 `start` 偏移、`DateTime` 去重、整页重复即停、`sort.Slice` 升序、截最近 `deep` 根 | 无（Web 用单次 `MACSymbolBars(..., 0, fetchCount, ...)`） | 未同步 | `dbdf8e7:tdx_kline_api.go:610-655`；工作区 `tdx_kline_api.go:640-641` | 移植；**根因是 MAC 单请求上限 699 根**，Web 深取历史同样会提前截断 |
| D08 `getMACMainKLineDataEx()` | 改用 `macSymbolBarsPaged()`；错误处理从 `err != nil` 改为 `len(bars)==0`；重连后同样 paged | Web 旧版（单次调用 + err 判空） | 部分同步 | `dbdf8e7:tdx_kline_api.go:686-710`；工作区 `tdx_kline_api.go:640-670` | 与 D07 成对替换 |
| D09 `TdxKLineApi.GetKLineDataBefore()` | 主站协议分页：`page=800`/`deep=8000`、`fetchPage(start)` 重连、`acc = append(batch, acc...)`、`klineKeyLE(oldest, cut, dateOnly)` 提前终止、聚合后 `filterKLineDataBefore` | Web **无此方法**；只有 `GetMACKLineDataBefore`（MAC 版，`:669-700`）与 `EastMoneyKLineApi.GetKLineDataBefore`（`:279`，不同 receiver） | 未同步 | `dbdf8e7:tdx_kline_api.go:750-850`；工作区 `tdx_kline_api.go:669-700`；工作区 `eastmoney_kline_api.go:279` | 整方法移植；注意与 Web 已有同名"东财方法"区分，避免命名混淆 |
| D10 `klineKeyLE(key, cut, dateOnly)` | 归一键 ≤ cut 判定；`dateOnly`（8 位 end）只比日期前 10 位（避免日线 15:00 被 00:00 误排除） | 无 | 未同步 | `dbdf8e7:tdx_kline_api.go:881-893` | 移植；与 D15 测试成对 |
| D11 `filterKLineDataBefore()` | 正序序列保留 ≤ cut 的根，取最后 `limit` 根（`limit<=0` 返回全部） | 无（Web `GetMACKLineDataBefore` 内联了 `klineCutoffKey(r.Day) <= cut` 旧逻辑） | 未同步 | `dbdf8e7:tdx_kline_api.go:895-910`；工作区 `tdx_kline_api.go:692` | 移植并让 `GetMACKLineDataBefore` 复用，消除两套过滤口径 |
| D12 `klineCutoffKey()` | 把 day/end 归一为 `"YYYY-MM-DD HH:MM"`（本轮**未修改**，仅被 D10/D11 复用） | **Web 已有同名同义实现** | 已同步 | `dbdf8e7:tdx_kline_api.go:705`（hunk 上下文）；工作区 `tdx_kline_api.go:705-709` | 无需动作（本轮唯一已同步项）；确认行为一致即可 |
| D13 `GetOKXCandles()` afterMs 分支 | `afterMs>0` 改走 `/api/v5/market/history-candles`（可回溯数年），否则 `/market/candles`（仅最近 1440 根） | Web 有 `GetOKXCandles` 旧版，无 history 分支（Grep `history-candles` 0 命中） | 部分同步 | `dbdf8e7:okx_trade_api.go:391-420` | 增量合入；1m 周期拖过 24h 会空数据，属实际缺陷 |
| D14 `getOKXHistoryCandles()` / `parseOKXCandleRows()` / `historyBatchMax` | history-candles 单次 100 根，按 `after` 游标循环翻页补足 limit；OKX 倒序 → 转正序 | 无 | 未同步 | `dbdf8e7:okx_trade_api.go:411-470` | 整组移植 |
| D15 `tdx_kline_api_test.go` +137 行 | 新增 `TestKlineCutoffKey` / `TestKlineKeyLE` / `TestFilterKLineDataBefore`（含跨分片、dateOnly、有序性断言） | Web 有该测试文件，无这 3 组 | 未同步 | `dbdf8e7:tdx_kline_api_test.go:421-558` | 移植；纯函数不触网，`TEST_DB_SKIP_INIT=1` 可单跑 |
| D16 其余测试侧 | `eastmoney_kline_api_test.go` +1 断言；`binance/bitget_futures_live_test.go` 新增 `ProxyOnly` 用例（强制代理通道）；`okx_trade_api.go` 同提交 | Web 有这些测试文件（旧版），无新增用例 | 部分同步 | `dbdf8e7:eastmoney_kline_api_test.go:176`；`dbdf8e7:binance_futures_live_test.go:131-189`；`dbdf8e7:bitget_futures_live_test.go:132-187` | 选择性移植（live 测试依赖外网，Web CI 可 skip） |
| D17 `kline/time.ts: formatYmdCompactShanghai(ms)` | UTC ms → 上海时区 8 位 `YYYYMMDD`（固定 +8h 偏移，避免 `Intl` 区域差异） | Web `kline/time.ts` **无此函数**（文件止于 `barSecondsForMinuteKlt`:152）；但 Web `StockLightweightKlineChart.vue:3524` **已调用它** | 部分同步 | `dbdf8e7:kline/time.ts:153-164`；工作区 `kline/time.ts:148-152`；工作区 `StockLightweightKlineChart.vue:3524` | **优先移植**：当前是悬空引用（未定义、未 import），`loadOlderHistory()` 会抛 `ReferenceError` |
| D18 `kline/time.ts: formatYmdHmsCompactShanghai(ms)` | UTC ms → 上海时区 14 位 `YYYYMMDDHHmmss`（分钟线分页 end） | 同 D17（调用点 `:3529`） | 部分同步 | `dbdf8e7:kline/time.ts:166-178`；工作区 `StockLightweightKlineChart.vue:3529` | 同 D17 |
| D19 `StockLightweightKlineChart.vue` import | `./kline/time` import 增加上述两函数 | Web import 块**只到** `extractYmdDatePart, barSecondsForMinuteKlt` | 未同步 | `dbdf8e7:StockLightweightKlineChart.vue:44-50`；工作区 `StockLightweightKlineChart.vue:30-34` | 与 D17/D18 三处一起补，**这是修复 Web 悬空引用的最小闭环** |
| D20 标的代码状态 refs | `internalCode/internalName/resolvingDefault/quickIndexKey/quickIndexCode/quickIndexName`，声明顺序要求避免 TDZ | Web 无（组件直接用 `props.code`） | 未同步 | `dbdf8e7:StockLightweightKlineChart.vue:83-100` | 整组移植；注释明确 TDZ 风险，勿调整声明顺序 |
| D21 `toEastMoneyCode()` | 内部代码 → 东财格式（`sh600519`→`600519.SH`、`gb_aapl`→`AAPL.US`、合约原样） | Web `kline-analysis.vue` 有同名函数（`:208,338,422`），但本组件内无 | 未同步 | `dbdf8e7:StockLightweightKlineChart.vue:173-183`；工作区 `kline-analysis.vue:208` | 移植；注意与 Web `kline-analysis.vue` 版本口径对齐 |
| D22 `QUICK_INDEXES` / `onQuickIndexSelect()` | 5 个快捷指数（上证/创业板指/科创综指/科创50/北证50）；再点一次回原标的；重载数据 + 重启轮询 | 无 | 未同步 | `dbdf8e7:StockLightweightKlineChart.vue:185-215` | 移植；与 D26 模板按钮配套 |
| D23 `effectiveCode()/effectiveName()/displayCode/displayName` | 业务层代码统一取数（快捷指数 > props.code > 自选 fallback）；替换组件内 **10+ 处** `props.code` | Web 全是 `props.code` 直用 | 部分同步 | `dbdf8e7:StockLightweightKlineChart.vue:112-116,103-129,348-356,3874,3883,4096,4182,4923` | 逐处替换；Web 有 014 隔离改造的缓存 key，需确认 `effectiveCode` 参与 scopedKey 计算 |
| D24 `resolveFirstFollowedStock()` / `loadDataWithCode()` | `props.code` 为空时 `GetFollowList(0)` 取自选第一条；`loadData()` 拆出 `loadDataWithCode(code,name)` | Web 有 `loadData()` 旧版（空 code 直接报错），无拆分 | 未同步 | `dbdf8e7:StockLightweightKlineChart.vue:117-140,5340-5380` | 移植；`GetFollowList(0)` 在 Web 需确认是否走用户隔离（见 ④） |
| D25 `loadOlderHistory()/refreshLatestPoll()/setupPoll()` | 守卫与竞态判断从 `props.code` 改 `effectiveCode()`/`effectiveName()`；`codeSnap !== effectiveCode()` 防串数据 | Web 有这三个函数旧版（`:3760` 等），全用 `props.code` | 部分同步 | `dbdf8e7:StockLightweightKlineChart.vue:5137-5225`；工作区 `StockLightweightKlineChart.vue:3760,3784` | 逐处替换；**与 D17-D19 同属"加载更早历史"链路**，建议同批 |
| D26 `watch(props.code)` 清覆盖 + 模板按钮 | 外部切标的时清 `quickIndex*`；模板 `displayCode/displayName` + 5 个 `NButton` 指数快捷入口 | Web 有 `watch(props.code)` 旧版（`:5583` 附近）与标题模板 | 部分同步 | `dbdf8e7:StockLightweightKlineChart.vue:5685-5695,6200-6250`；工作区 `StockLightweightKlineChart.vue:5685` 附近 | 增量合入 |
| D27 `kline-analysis.vue: defaultSelection` | 默认标的从硬编码 `000001.SH/上证指数` 改为读 `localStorage 'kline-recent-stocks'` 第一条（`toEastMoneyCode` 转换），异常回退 | Web 仍是**硬编码** `selectedCode='000001.SH'`/`selectedName='上证指数'`，但**已有等价的"最近访问"能力且带用户隔离**：`scopedKey('kline-recent-stocks')`（`:236,242`） | 部分同步 | `dbdf8e7:kline-analysis.vue:17-34`；工作区 `kline-analysis.vue:3,84-85,236,242` | **不可照抄**：上游用裸键，Web 必须用 `scopedKey(...)`；否则跨用户串数据且读不到 Web 自己写的记录（见 ④） |

---

## ③ 汇总

### 3.1 全链路可移植项（低风险，按 Web 三层模板补齐即可）

| 组 | 符号 | 说明 |
|---|---|---|
| G1 拖拽吸附（纯前端） | A21 `useEdgeTriggerDrag.ts` + A22/A25 两处接线 + A23 `isScanTab` | 无后端依赖、无用户数据；`MassZoneScanPanel`/`MassBacktestPanel` 未落地也可先上拖拽。**唯一约束**：storageKey 是否套 `scopedKey`（见 ④） |
| G2 历史轮次回看（纯前端） | C02-C14 | 无新增后端接口（C16），复用 Web 已有取数；补齐 Web 当前不存在的"买卖点信号"增强版。**唯一约束**：`SIGNAL_CACHE_KEY` 改 `scopedKey`、与 Web 已有定时基线合并 |
| G3 K 线分页 bugfix 最小闭环 | D17+D18+D19（**修 Web 悬空引用**）、D01（`IsNumberStr`）、D10/D11/D15 | 纯函数 + 1 行修复 + 单测，不触用户数据；建议**优先于其他组**落地，因为 Web 当前 `loadOlderHistory()` 是坏的 |
| G4 Agent 路由生产端 | B04-B06 + B09 测试 | 纯 Go 状态机 + 不触网单测；Web 消费端（B14）已就绪，补上即生效。**约束**：`agent_api.go` 有 014 隔离改动，逐 hunk 合入勿覆盖 |
| G5 导出 Excel | A27 | 底层 `ExportTableToXLSX` Web 已有，只缺 UI 层 |
| G6 板块细分配置化 | A15/A16/A17/A18/A26/A34 | data 层 + 前端下拉，成组移植；改变 `market-scan` 命中集需回归 016 的 `/hits` 回放 |

### 3.2 需设计决策项

| 决策点 | 涉及符号 | 需要拍板的问题 |
|---|---|---|
| **VD-1 MASS 扫描/回测是否整体落地 Web** | A01-A14、A19/A20、A31/A32 | 上游 MASS 是**进程级全局单例 + 广播给所有在线连接**，Web 是多用户共享进程。需决定：结果归属（发起者可见 / 全局公开）、是否落库、是否复用 016 方案 C 的环形缓冲、回测 9 策略 × 500 样本的资源配额。这是本轮最大决策 |
| **VD-2 Web 三层接线形状** | A01-A07、A33 | 6 个端点按 `handler → server.go → wails-bridge.js` 补齐；权限分级（start/stop 挂 `globalAdmin`？status 挂 `protected`？5 个 SSE 事件是否需鉴权）需与 016 附注对齐 |
| **VD-3 依赖升级策略** | B11+B12 | Web go.mod 落后上游**不止一轮**（eino 0.9.18 vs 0.9.22、sqlite 1.54 vs 1.61、gotdx 旧版）。`gotdx.New()` 与 gotdx 升级强耦合；`modernc.org/sqlite` 跨版本需全量 DB 回归。建议独立批次、单独验收 |
| **VD-4 DeepAgents 自动升级是否对 Web 开放** | B01-B03、B10 | 自动升级会启用文件系统/Shell + 子 Agent 委派，token/权限面扩大；Web 多用户下是否允许、是否需按用户/角色限流，需产品与安全决策 |
| **VD-5 tdx/OKX 分页链路与 Web 独有分支的合并** | D03/D04/D05/D06/D09/D13/D14 | 上游重写了 `FetchKLineWithFallback` 的 paged 分支；Web 在同一函数有**独有的港美股/海外指数腾讯兜底**结构。必须逐分支合入，禁止整段覆盖 |
| **VD-6 `kline-analysis.vue` 默认标的的用户隔离口径** | D27 | 上游裸 `localStorage` 键 vs Web `scopedKey()`；决定"最近访问"是按用户隔离还是全局共享，写死在设计文档 |
| **VD-7 `titleQuote` 与 Web 等价 hover 逻辑去重** | C01 对照工作区 `:2486` | 先确认 Web 已有 computed 是否已覆盖标题展示，避免两处重复实现 |

### 3.3 刻意不适用项

| 符号 | 理由 |
|---|---|
| （A28/A29/A30）`App.d.ts`/`App.js`/`models.ts` | Wails 桌面生成物；Web 由 `vite.config.js:24-32` alias 重定向到 `src/utils/wails-bridge.js` → `services/wails-bridge.js` REST/SSE。**但 6 个 API 的功能等价物仍必须补**（见 VD-2），载体不适用 ≠ 功能免责 |
| （E01/E02）`README.md` 更新日志、`docs/2026.11...md` | 桌面发版文案，Web 不发版；且文档宣传的功能在 Web 尚未实现，现阶段合入会造成文档/实现不一致 |
| （B13）`FloatingAgentAssistant.vue` 流式路由（纠偏占位） | 本提交未改该文件；需求描述与实际不符，无需动作 |
| （C15）`SignalMonitorPanel.vue`/`kline-analysis.vue`（纠偏占位） | 不在 `fd4db49`，分别归 2.1 / 2.5 |
| （C16）`fd4db49` 后端取数接口 | 该提交本就没有新增后端接口，纯前端 localStorage |
| （A01-A06）的 `runtime.EventsEmit` / `app.go` 载体本身 | 桌面 Wails 运行时；Web 等价物是 SSE `broadcastScanEvent`（`signal_handler.go:161-168`） |

---

## ④ 风险点

### 4.1 用户隔离（最高优先级）

- **MASS 扫描器是进程级全局单例**（`massZoneScannerInst` / `massBtScannerInst`，A13/A14），上游 `runtime.EventsEmit` 广播给**所有**窗口。Web 是**多用户共享单进程 + SSE 广播给所有在线连接**（016/01-analysis.md:69 已就 `market-scan` 记录同类隐患）。移植 MASS 必然放大为跨用户串扰：A 用户发起全市场扫描，B 用户收到命中。
- **决策必须先于编码**：结果归属（`created_by` / `user_id`）、status 快照是否按用户隔离、SSE 事件是否带 user 维度过滤。016 附注给出的口径是"`userID=0` 桌面不过滤、`userID>0` Web 过滤"，MASS 需沿用或明确设为"全局公开数据"并在设计文档写死，二者择一。
- **localStorage 键冲突**：上游 C02 `SIGNAL_CACHE_KEY='ai-recommend-signal-scan-cache'`、D27 `'kline-recent-stocks'`、A22/A25 `'go-stock.trigger.*'` 全是**裸键**；Web 014 批次统一用 `scopedKey()`（工作区 `kline-analysis.vue:3,236,242`、`FloatingAgentAssistant.vue` 的 `sk()`）。照抄会导致①跨用户读到他人扫描快照/最近访问股票（隐私与数据错乱）②读不到 Web 自己用 scopedKey 写入的记录（功能表现为"永远空"）。**所有 localStorage 读写必须改 `scopedKey()`**，或明确声明为"全局 UI 偏好"并评审。
- **Web 悬空引用 D17-D19**：`formatYmdCompactShanghai/HmsCompactShanghai` 在 `StockLightweightKlineChart.vue:3524/3529` 被调用但未定义、未 import，`kline/time.ts` 止于 `:152`。当前 `loadOlderHistory()` 触发即 `ReferenceError`，"加载更早历史"功能处于**损坏态**；移植上游 time.ts 两函数 + import 可一并修复，但需实机验证分页 end 参数格式（8 位/14 位、上海时区固定 +8h）与 Web `GetStockKLinePageWithFallback` 期望一致。

### 4.2 权限

- Web 现有 `market-scan/start|stop` 挂在 `globalAdmin`（`server.go:193-194`），`status` 是普通 `protected`（`:207`），`/hits` 也是 `protected`（`:209`）。**新增 6 个 MASS 端点必须显式分级**：回测（A04/A05/A06）资源消耗最大，建议仅 `globalAdmin`；扫描 start/stop 同；status 可 `protected`。遗漏会把全市场扫描/回测暴露给任意登录用户。
- DeepAgents 自动升级（B01-B03）会把问题路由到带**文件系统/Shell + 子 Agent 委派**的模式；上游注释明确"token 与延迟开销最大，宁缺勿滥"。Web 多用户下需确认工具权限边界是否已有用户级收口（014 批次 Agent 侧隔离），否则自动升级可能放大越权面。
- `resolveFirstFollowedStock()`（D24）调 `GetFollowList(0)` 取自选第一条作为默认标的；需确认 Web 版该接口是否按当前用户过滤（0 是否为"桌面态不过滤"语义），避免把他人自选股作为默认展示。

### 4.3 资源消耗

- **MASS 全市场扫描**：`massScanLimit=300` 根 × 全 A 股（~5000 只，A17 过滤后）+ MI/ADX/MA60 计算，单轮数分钟；Go 侧 300ms 节流推进度 + 逐条推命中，SSE 慢消费者会丢包（016/01-analysis.md:67）。
- **MASS 回测**：`lookbackBars` 默认 500、`sampleLimit` 默认 500、9 种卖出策略 × 5 趋势分桶，`massBtMaxHold=40`，CPU/内存与行情请求量显著；上游自己把入口**注释隐藏**（A24），Web 落地时应保持隐藏或加配额。
- **K 线深取**：D07 `macSymbolBarsPaged` 每页 700 根、D09 `GetKLineDataBefore` `page=800`/`deep=8000`、D14 OKX history-candles 循环翻页（单次 100 根）；多用户同时左拖历史会并发打满行情主站连接池，需限流/缓存。
- **DeepAgents**（B01-B03）自动升级使单次会话 token 与延迟成倍上升，`>120 字 || 多主体` 阈值在低端 Web 部署上可能过宽。

### 4.4 Web 独有改造可能被覆盖

| 独有改造 | 证据 | 被覆盖风险 |
|---|---|---|
| 016 方案 C 扫描结果进程内回放 + `/hits` 端点 + `GetMarketSignalScanHits` bridge | 工作区 `server.go:209`、`signal_handler.go:187-192`、`wails-bridge.js:3698-3707` | 3aa0c20 若整文件覆盖 `market_signal_scanner.go`（A15/A16）会抹掉 Web 的命中缓冲；016 文档明确该端点为 Web 独有 |
| 014 用户隔离（`scopedKey`/`sk()`/Agent 侧隔离） | 工作区 `kline-analysis.vue:3,236,242`；`FloatingAgentAssistant.vue` `sk()`；`backend/agent/` 大量 M 状态文件 | 上游 `kline-analysis.vue` D27、`aiRecommendStocksList.vue` C02、`FloatingAgentAssistant.vue` A22 的 diff 基于**无隔离**旧版，整段套用会回退隔离 |
| `sina_kline_api.go` 港美股/海外指数腾讯兜底（Web 独有结构） | 工作区 `sina_kline_api.go:651-660` | dbdf8e7 的 paged 分支重写（D03/D04）与该结构交错，必须逐分支合入 |
| Web `EventsOff` 为 no-op、由 `EventsOn` cleanup 负责 | 016/01-analysis.md:66 | 新增 MASS 面板（A19/A20）的 `onBeforeUnmount` 若照抄上游 `EventsOff(...)`，在 Web 会**监听泄漏 + 重复消费 SSE**；必须改用 `EventsOn` 返回的 cleanup |
| Web `titleQuote` 外的等价 hover computed | 工作区 `StockLightweightKlineChart.vue:2486` | C01 直接改 `titleQuote` 可能出现两套 hover 逻辑，需先去重 |
| Web 前端构建约束 | 016/01-analysis.md:87 | 前端改完必须重建 `frontend/dist`（Web serve 磁盘目录）；否则改动不生效 |

---

## 附：验证记录与只读声明

| 项 | 结果 |
|---|---|
| `git diff --name-status 4dcfd76 origin/dev` 复核 35 文件 | ✅ |
| `git log --name-status --reverse 4dcfd76..origin/dev` 逐提交归并 | ✅ 发现 2 处描述与实际需求不符（已在 1.3 / 2.3 / 2.4 纠偏） |
| 逐提交 `git show <sha>:<file>` / `git diff <sha>^ <sha> -- <file>` 提取符号 | ✅ 5/5 提交，含 2 个新增 Go 文件、3 个新增前端文件、2 个新增测试/文档文件的顶层声明清单 |
| Web 侧 Grep/Read 核验同名与等价实现 | ✅ 全仓 `*.go`、`frontend/src`、`internal/`、`go.mod`、`vite.config.js` 均已覆盖 |
| 前序口径引用 | ✅ `.devflow/016-.../01-analysis.md`（三层集合差、用户隔离、EventsOff no-op、SSE 无回放） |
| **源码改动** | **0**（本批次为只读审计，仅新建本文件 `audit-D-new-commits.md`） |
| 未执行项 | 未跑 `go test` / 前端构建 / 实机（本批为静态符号级审计；G3 的悬空引用结论由"调用点存在 + 全仓无定义 + import 无"三处静态证据闭合，建议下批实机复现确认） |
