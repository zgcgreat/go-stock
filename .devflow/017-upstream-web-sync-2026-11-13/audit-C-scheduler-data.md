# 017 批次 · 审计 C：定时任务 / 后台任务 / 数据层 / DB schema 上游未同步项

> 只读审计，**未修改任何源码**，仅生成本文件。所有 `git show` / `git diff` / `grep` 均为只读。

## 0. 审计基线与口径

| 项 | 值 | 证据 |
|---|---|---|
| 本地分支 / HEAD | `dev-web` / `32bbfa0` | `git branch --show-current`、`git rev-parse HEAD` |
| 上游 `origin/dev` | `dbdf8e7` | `git rev-parse origin/dev` |
| merge-base | `c26304f` | `git merge-base HEAD origin/dev` |
| 本轮基线（012 批次同步前沿） | `4dcfd76` | `.devflow/012-upstream-web-full-audit-2026-11-05/alignment-matrix.md:5`、`f402dec sync(upstream): 012 批次 B1 — 同步 4dcfd76` |
| 本轮上游新增提交（5 个） | `3aa0c20` `3bcf7bb` `fdef448` `fd4db49` `dbdf8e7` | `git log --oneline 4dcfd76..dbdf8e7` |
| 本轮上游改动规模 | 35 文件 / +4517 −196 | `git diff --stat 4dcfd76..dbdf8e7` |
| 本地工作区未提交改动 | 大量 `M`（`backend/agent/tools/*`、`backend/data/tool_*.go`、3 个 `.vue`） | `git status --short` |

**本审计涉及的关键文件均未提交改动**（`git diff HEAD --stat` 为空）：`backend/data/{eastmoney,sina,tdx}_kline_api.go`、`backend/data/market_signal_scanner.go`、`internal/webserver/scheduler.go`、`internal/webserver/server.go`、`go.mod`。用户提示「`backend/data/` 可能有未提交改动」——经核查 `M` 文件全部是 `tool_*.go` / `tool_agent_parity.go`，与本次 6 组核查对象无关。

**行号口径**：`origin/dev:app.go:NNN` = 上游当前版本行号（`git show origin/dev:app.go`）；无前缀 `path:NNN` = 本地 HEAD（= 工作区，因无未提交改动）。

---

## 结论摘要（关键数字）

| 维度 | 结论 | 数字 |
|---|---|---|
| ① 定时任务 | **本轮上游 cron 注册段零变更**；双向差集为历史存量：上游 21 类注册 + 1 启动补偿 vs Web 10 项常驻/一次性 + 1 个 SSE 节拍 | 已同步/等价 **6**、部分 **5**、未同步 **8**、刻意不适用 **3**；本轮新增未同步 **0** |
| ② 白名单 ↔ 执行器 | 本地 Web 侧 **双向差集 = 0**（12 ↔ 12），014 `d0fee3d` 已补齐 3 类全失效；上游无白名单概念 | 白名单有但无 case **0**；有 case 但不在白名单 **0** |
| ③ 3aa0c20 MASS | 上游 2 个新 Go 文件 + 6 个 App 方法 + 4 个 TS class + 2 处扫描器改动；**本地对应实现 0，Web 三层接线 0 引用** | 新增文件 **491+632** 行；本地缺失 **100%** |
| ④ dbdf8e7 K线分页 | 东财/新浪/通达信 3 个修复本地**全部未同步** | 未同步 **3/3**；本地未提交改动 **0** |
| ⑤ DB schema | 本轮上游**零新增表 / 零新增列**，Web 侧**无需补 Migrate** | 新增 GORM model **0** |
| ⑥ go.mod / go.sum | 12 个依赖版本升级；本地锁更旧版本；当前 Web 构建不受直接影响，但移植 tdx 分页修复前必须先升 `gotdx` | go.mod 变更 **12** 项，go.sum **≈25 对** |

**最高优先级未同步项**：③ MASS 全套能力（含 `SafeEventsEmit` 接线约束）、④ K线 3 个分页边界修复、① 历史数据清理（P0 存量）与 `catchUpRecommendBacktest` 启动补偿。

---

## 1. 定时任务清单对照（双向差集）

### 1.1 上游桌面注册清单（`origin/dev:app.go`）

| # | 任务名 | 周期 / 触发 | 证据 |
|---|---|---|---|
| 1 | `MonitorStockPrices` | `@every {RefreshInterval}s` | `app.go:950-957` |
| 2 | `GetNewTelegraph`（TelegraphList+NewsPush+`EventsEmit("newTelegraph")`） | `@every {interval+10}s` | `app.go:958-970` |
| 3 | `newSinaNews`（GetSinaNews+NewsPush+`EventsEmit`） | `@every {interval+10}s` | `app.go:972-983` |
| 4 | `tradingViewNews`（TradingViewNews+NewsPush+`EventsEmit`） | `@every {interval+10}s` | `app.go:985-996` |
| 5 | `PolicyNews`（GetAllDeptPolicyNews 入库） | `@every 5m` + 启动 1 分钟补跑 | `app.go:999-1017` |
| 6 | `MonitorFundPrices`（`EnableFund` 门控） | `@every 60s` | `app.go:1026-1035` |
| 7 | `MonitorAiRecommendStockPrices` | `@every 60s` | `app.go:1038-1045` |
| 8 | `MonitorDailyOperationPlan` | `@every 60s` | `app.go:1048-1055` |
| 9 | `MonitorFollowedStockCostPrices` | `@every 60s` | `app.go:1058-1065` |
| 10 | `SignalMonitorTick` | `@every {GetSignalScanIntervalSec()}s`（默认 60s） | `app.go:1068-1075` |
| 11 | `refreshTelegraphList` + `EventsEmit("telegraph")`（`EnableNews` 门控） | `@every 60s` | `app.go:1092-1102` |
| 12 | `FetchAndSaveMarketStatistic` | `0 */5 9-15 * * 1-5` | `app.go:1118-1125` |
| 13 | `BKFundFlowFetchAndSave`（交易时段） | `@every 60s` | `app.go:1130-1139` |
| 14 | `ConceptFundFlowFetchAndSave`（交易时段） | `@every 60s` | `app.go:1144-1153` |
| 15 | `HistoricalDataCleanup` | `0 30 2 * * *` + 启动补跑（延迟 1 分钟） | `app.go:1157-1171` |
| 16 | `StockTransactionCacheClean` | `0 0 3 * * *` | `app.go:1175-1187` |
| 17 | `CheckStockBaseInfo` | `0 0 2 * * *` | `app.go:1194-1197` |
| 18 | `CheckUpdate` | `30 05 8,12,20 * * *` | `app.go:1198-1201` |
| 19 | `syncAllStockInfo` | `30 05 8,12,20 * * *` | `app.go:1202-1204` |
| 20 | 自选股自动分析（`*follow.Cron` → `AddCronTask(follow)`） | 动态 | `app.go:1224-1230` |
| 21 | `InitCronTasks` 默认种子：`stock_change_save` / `daily_review` / `morning_strategy` / `recommend_backtest`×5 | startup 建种子 + 逐条 `cron.AddFunc` | `app.go:4052-4160` |
| 22 | `catchUpRecommendBacktest`（启动补偿，20h 阈值） | startup 一次性后台补跑 | `app.go:4159`、`4162-4193` |

> 注：用户表述「app.go 的 InitCronTasks / cron 注册段」——上游 `InitCronTasks` 确实在 `app.go:4052`；上游 `app.go` 内**无** `AutoMigrate`（见组 5）。
> 上游种子用 `ExistsByTaskType`（`app.go:4054,4070,4088,4105`）+ 推荐回测 `ExistsByName`（`app.go:4119`）；Web 侧按铁律用「表空才 seed」+ `ExistsByName`。

### 1.2 Web 常驻清单（`HEAD:internal/webserver/scheduler.go`）

| # | 任务 | 触发 | 证据 |
|---|---|---|---|
| 1 | `initStockDataIfEmpty` | 启动一次性（表空时） | `scheduler.go:56`、`401-427` |
| 2 | `runMarketStatisticTask` | 立即 + 5min ticker（`isTradingTime()`） | `scheduler.go:58`、`159-191` |
| 3 | `runBKFundFlowTask` | 立即 + 1min ticker | `scheduler.go:59`、`193-225` |
| 4 | `runConceptFundFlowTask` | 立即 + 1min ticker | `scheduler.go:60`、`227-259` |
| 5 | `runHotWordsTask`（电报 + 新浪，仅入库） | 立即 + 30min ticker | `scheduler.go:61`、`261-291` |
| 6 | `runPolicyNewsTask` | 立即 + 5min ticker | `scheduler.go:62`、`295-324`（`[012]` 注释） |
| 7 | `data.StartOKXTPSLMonitor()` | 常驻守护 | `scheduler.go:65` |
| 8 | `seedDefaultCronTasks()` | 表空才 seed + `ExistsByName` | `scheduler.go:68`、`326-398`（`[012]` 注释） |
| 9 | `initCronTasks()` | 从 DB 加载 `enable=true` → `cron.AddFunc` | `scheduler.go:71`、`96-114` |
| 10 | `s.cron.Start()` | 启动 | `scheduler.go:72` |
| + | `AddCronTask` / `RemoveCronTask` | 动态 hooks | `scheduler.go:117`、`148` |
| + | `signalTickLoop`（SSE 广播 `signalMonitorTick`，间隔热更新） | 进程级单例 ticker | `internal/handlers/event_handler.go:74-98`（016 批次） |

> 6 / 8 由 `ff9f296 feat(web): 012 批次 B4 — 政策新闻 5min 定时入库 + 新库默认 CronTask 幂等种子` 引入（`git log --oneline -- internal/webserver/scheduler.go`）。

### 1.3 双向差集逐项判定

| 上游 # | 任务 | Web 对应 | 判定 | 说明 / 证据 |
|---|---|---|---|---|
| 1 | MonitorStockPrices | 无 Go 侧常驻 | **刻意不适用** | Web 行情由前端 HTTP 轮询；桌面 `MonitorStockPrices(a)` 依赖 Wails 前端事件 |
| 2 | GetNewTelegraph | `runHotWordsTask` | **部分（未同步）** | Web 30min 仅入库 vs 上游 `{interval+10}s`；无 `NewsPush` / `EventsEmit`。`scheduler.go:261-291` |
| 3 | newSinaNews | `runHotWordsTask` | **部分（未同步）** | 同上 |
| 4 | tradingViewNews | 无 | **❌ 未同步** | Web 无 TradingView 后台采集（012 审计 P1 存量，`alignment-matrix.md:244`） |
| 5 | PolicyNews | `runPolicyNewsTask` | **✅ 已同步（等价）** | 5min ticker，等价 `@every 5m`；`scheduler.go:295-324` |
| 6 | MonitorFundPrices | 无 | **❌ 未同步** | P1 存量，`alignment-matrix.md:244` |
| 7 | MonitorAiRecommendStockPrices | 无 | **❌ 未同步** | P1 存量 |
| 8 | MonitorDailyOperationPlan | 无 | **❌ 未同步** | P1 存量 |
| 9 | MonitorFollowedStockCostPrices | 无 | **❌ 未同步** | P1 存量 |
| 10 | SignalMonitorTick | `signalTickLoop` | **✅ 等价实现** | SSE 广播 `signalMonitorTick`，间隔同源 `data.GetSignalScanIntervalSec()`；`event_handler.go:83,87-98` |
| 11 | refreshTelegraphList + NewsPush | 无 | **刻意不适用** | `NewsPush` / `runtime.EventsEmit` 桌面专用；Web 有 `BroadcastEvent`（SSE）等价通道，`alignment-matrix.md:245` |
| 12 | FetchAndSaveMarketStatistic | `runMarketStatisticTask` | **✅ 已同步** | 5min ticker + `isTradingTime()`，等价 `0 */5 9-15 * * 1-5`；`scheduler.go:159-191` |
| 13 | BKFundFlowFetchAndSave | `runBKFundFlowTask` | **✅ 已同步** | `scheduler.go:193-225` |
| 14 | ConceptFundFlowFetchAndSave | `runConceptFundFlowTask` | **✅ 已同步** | `scheduler.go:227-259` |
| 15 | HistoricalDataCleanup | 无 | **❌ 未同步（P0 存量）** | Web 4 个采集任务持续写库无清理；`alignment-matrix.md:243` 登记「上游实测 180 万行/3 个月」 |
| 16 | StockTransactionCacheClean | `db.Init()` 启动一次性 | **部分（未同步）** | 无每日 3:00 定时；`alignment-matrix.md:234,242` |
| 17 | CheckStockBaseInfo | `initStockDataIfEmpty` | **部分 / 刻意不适用** | Web 仅表空时一次性（`scheduler.go:401-427`），无每日 2:00 刷新 |
| 18 | CheckUpdate | 无 | **刻意不适用** | Web 无应用内更新 / 桌面安装包；`alignment-matrix.md:245` |
| 19 | syncAllStockInfo | `initStockDataIfEmpty` | **部分（未同步）** | 仅表空一次性，无 `8,12,20` 三次定时刷新 |
| 20 | 自选股 `follow.Cron` 动态 | 无 | **❌ 未同步** | Web 用户任务走 `CronTask` 表，未接 `AddCronTask(follow)` |
| 21 | InitCronTasks 默认种子 | `seedDefaultCronTasks` | **✅ 已同步（口径符合铁律）** | 8 个种子（1 异动 + 1 复盘 + 1 盘前 + 5 回测），`count>0` 整体跳过 + `ExistsByName`；`scheduler.go:329-398`。上游用 `ExistsByTaskType`，Web 按铁律改用 `ExistsByName` |
| 22 | catchUpRecommendBacktest | 无 | **❌ 未同步** | 上游 `app.go:4159,4169-4193`；4dcfd76 基线已存在（`git show 4dcfd76:app.go | grep catchUp`），非本轮新增，但 012 审计未单列，属存量缺口 |

**本轮增量判定**：`git log --oneline 4dcfd76..dbdf8e7 -- app.go` 仅 `3aa0c20`（+64 行，全是 6 个 MASS 方法，位于 `app.go:2286+`）；`git diff 4dcfd76..dbdf8e7 -- app.go | grep -E "AddFunc|InitCronTasks|cron.New"` 为空 → **本轮上游定时任务注册零变更**，上表全部差异均为 012 之前的历史存量（其中 2 个 P0 已由 012 B4 关闭）。

---

## 2. 白名单 ↔ 执行器双向一致（本地 Web 侧）

| 项 | 位置 | 内容 |
|---|---|---|
| 白名单 `SupportedCronTaskTypes` | `backend/agent/cron_task_guard.go:28-41` | 12 项：`stock_analysis`, `market_analysis`, `global_stock_index_cache`, `fund_analysis`, `news_fetch`, `stock_monitor`, `stock_change_save`, `prompt_plaza_sync`, `daily_review`, `morning_strategy`, `recommend_backtest`, `custom` |
| 执行器 `switch task.TaskType` | `backend/agent/cron_task_api.go:278-308` | 12 case：同上 12 项（`default` 打 `未知任务类型` 并返回 error，`:304-306`） |
| 守卫测试 | `backend/agent/cron_task_guard_test.go:188-201` | `TestCronTaskTypeDispatchMatchesWhitelist` AST 解析 switch 与白名单双向比对 |
| 历史缺陷复盘 | `backend/agent/cron_task_guard_test.go:179-187` | `daily_review` / `morning_strategy` / `recommend_backtest` 3 类「能创建、能触发、但执行期报未知类型」全失效；修复提交 `d0fee3d fix(cron): 补齐 每日复盘/盘前策略/推荐回测 三类定时任务执行器` |

### 双向集合差

| 方向 | 差集 | 结论 |
|---|---|---|
| 白名单有、但执行器无 case | **∅（0 项）** | ✅ |
| 执行器有 case、但不在白名单 | **∅（0 项）** | ✅ |

### 与上游对照（补充）

- 上游 `backend/agent/` 只有 `cron_task_api.go`（`git ls-tree --name-only origin/dev:backend/agent/ | grep -i cron`）；`git cat-file -e origin/dev:backend/agent/cron_task_guard.go` → **NOT EXISTS**。白名单是本地 014 批次 Web 侧自引入的加固，上游无等价物。
- 上游执行器 `origin/dev:backend/agent/cron_task_api.go:211-233` 共 **11** 个 case，比本地少 `prompt_plaza_sync`（本地 Web 自有的提示词广场同步任务，非上游缺项）。
- 本轮上游对 `cron_task_api.go` 零变更（`git diff --stat 4dcfd76..dbdf8e7 -- backend/agent/cron_task_api.go` 为空）。

**结论**：铁律「白名单 ⟺ 执行器双向一致」在当前本地 Web 侧**成立**，无需补 case 或补白名单。

---

## 3. 3aa0c20 新增后台任务落地核查

### 3.1 上游新增清单（3aa0c20，`git show --stat`）

| 文件 | 变更 | 性质 |
|---|---|---|
| `backend/data/mass_zone_scanner.go` | 新增 491 行 | MASS 区间预警扫描器 |
| `backend/data/mass_backtest.go` | 新增 632 行 | MASS 策略回测 |
| `app.go` | +64 行 | 6 个 MASS 绑定方法（`app.go:2286+`） |
| `backend/data/market_signal_scanner.go` | +16 行 | `Boards` 字段 + 个股/板块过滤 |
| `backend/data/tdx_kline_api.go` | +57 行 | `isAShareStock` / `boardOf` |
| `frontend/wailsjs/go/models.ts` | +96 行 | 4 个 TS class + `MarketSignalScanRequest.boards` |
| `frontend/wailsjs/go/main/App.js` / `App.d.ts` | +24 / +12 | 6 个方法绑定 |
| 前端（新增） | `MassZoneScanPanel.vue`(499) `MassBacktestPanel.vue`(619) `useEdgeTriggerDrag.ts`(179) | UI |
| 前端（改） | `SignalMonitorPanel.vue` `MarketSignalScanPanel.vue` `FloatingAgentAssistant.vue` | 「扫描周期与趋势过滤可配置」落在 UI |

### 3.2 上游新增结构体 / 常量 / 函数签名清单

**`backend/data/mass_zone_scanner.go`**

| 类别 | 名称 | 位置 / 签名 |
|---|---|---|
| 常量 | `massScanKltDefault = "101"` | `:37` |
| 常量 | `massScanLimit = 300` | `:50` |
| 常量 | `massScanMinBars = 150` | `:53` |
| 导出结构体 | `type MassZoneScanRequest struct` | `:56-64`，7 字段：`Markets/Boards/Klt/MinTrendScore/TrendChecks/MinZoneBars/MaxZoneBars` |
| 导出结构体 | `type MassZoneHit struct` | `:67-88`，22 字段（`StockCode/Code/Name/Market/Klt/MI/Enter/Exit/Adaptive/ZoneStart/ZoneBars/TrendScore/TrendTotal/TrendInfo/Close/Pct/MA20/MA60/Day/Bars`） |
| 导出结构体 | `type MassZoneScanProgress struct` | `:91-100`，9 字段 |
| 导出结构体 | `type MassZoneScanCallbacks struct` | `:103-106`，`OnProgress func(MassZoneScanProgress)` / `OnHit func(MassZoneHit)` |
| 内部结构体 | `massZoneScanner` / `massTrendCheck` / `massUptrend` | `:108-113` / `:391` / `:398` |
| 全局实例 | `var massZoneScannerInst = &massZoneScanner{}` | `:115` |
| **导出函数** | `StartMassZoneScan(req MassZoneScanRequest, cbs MassZoneScanCallbacks) error` | `:118` |
| **导出函数** | `StopMassZoneScan()` | `:139` |
| **导出函数** | `GetMassZoneScanStatus() MassZoneScanProgress` | `:149` |
| 内部函数/方法 | `massKlt` `:40`、`(s *massZoneScanner) run` `:156`、`finish` `:237`、`scanOne` `:259`、`massValidCount` `:352`、`massBulgeStart` `:365`、`massUptrendScore` `:407`、`massUptrendAt` `:418`、`massTrendSel` `:459`、`massTrendRescore` `:477` | — |

**`backend/data/mass_backtest.go`**

| 类别 | 名称 | 位置 / 签名 |
|---|---|---|
| 常量 | `massBtMinBars = 250` | `:41` |
| 常量 | `massBtMaxHold = 40` | `:44` |
| 常量 | `massBtKlt = "101"` | `:47` |
| 导出结构体 | `type MassBacktestRequest struct` | `:50-55`，4 字段：`Markets/Boards/LookbackBars/SampleLimit` |
| 导出结构体 | `type MassBacktestEvent struct` | `:58-73`，15 字段（含 `Rets map[string]float64` / `Holds map[string]int`） |
| 导出结构体 | `type MassBacktestStat struct` | `:76-90`，13 字段 |
| 导出结构体 | `type MassBacktestResult struct` | `:93-99`，5 字段 |
| 导出结构体 | `type MassBacktestProgress struct` | `:102-111`，9 字段 |
| 导出结构体 | `type MassBacktestCallbacks struct` | `:114-118`，`OnProgress` / `OnEvent` / `OnResult` |
| 内部结构体/变量 | `massBtStrategies`（9 种卖出策略）`:121-134`、`massBtBuckets`（5 桶）`:137`、`massBtAgg` `:159`、`massBtStats` `:164`、`massBtScanner` `:251`、`massBtScannerInst` `:258`、`massBtFill` `:527` | — |
| 内部函数 | `massBtBucketsOf` `:140`、`newMassBtStats` `:169`、`massBtThresholdsUntil` `:538`、`massBtSimulate` `:561`、`(a *massBtStats) add` `:173`、`snapshot` `:187` | — |
| **导出函数** | `StartMassBacktest(req MassBacktestRequest, cbs MassBacktestCallbacks) error` | `:261` |
| **导出函数** | `StopMassBacktest()` | `:282` |
| **导出函数** | `GetMassBacktestStatus() MassBacktestProgress` | `:292` |
| 内部方法 | `(s *massBtScanner) run` `:299`、`finish` `:395`、`btScanOne` `:419`、`btRecordEvent` `:484` | — |

**`app.go` 6 个 MASS 方法**（`git show 3aa0c20 -- app.go`）

| 签名 | 事件 |
|---|---|
| `func (a *App) StartMassZoneScan(req data.MassZoneScanRequest) error` | `massZoneScanProgress` / `massZoneScanHit` |
| `func (a *App) StopMassZoneScan()` | — |
| `func (a *App) GetMassZoneScanStatus() data.MassZoneScanProgress` | — |
| `func (a *App) StartMassBacktest(req data.MassBacktestRequest) error` | `massBacktestProgress` / `massBacktestEvent` / `massBacktestResult` |
| `func (a *App) StopMassBacktest()` | — |
| `func (a *App) GetMassBacktestStatus() data.MassBacktestProgress` | — |

**`market_signal_scanner.go` / `tdx_kline_api.go` 新增**（`git show 3aa0c20 -- ...`）

| 文件 | 新增 | 行为 |
|---|---|---|
| `market_signal_scanner.go:70` | `MarketSignalScanRequest.Boards []string` | 板块细分 `main/gem/star/bj`，空=全部 |
| `market_signal_scanner.go:198-220` | `boards` map + `if !isAShareStock(it) {continue}` + `if len(boards)>0 && !boards[boardOf(it)] {continue}` | 剔除 ETF/LOF/债券/B 股，只扫 A 股个股；按板块过滤 |
| `tdx_kline_api.go:1413+` | `func isAShareStock(st TdxStockBasic) bool` | 代码前缀白名单（SH 600/601/603/605/688/689；SZ 000/001/002/003/300/301/302；BJ 43/83/87/92） |
| `tdx_kline_api.go:1413+` | `func boardOf(st TdxStockBasic) string` | 返回 `main/gem/star/bj` |

**`frontend/wailsjs/go/models.ts` 新增 4 个 class**（`git show 3aa0c20 -- frontend/wailsjs/go/models.ts:3089-3190`）：`MassBacktestProgress`(8 字段)、`MassBacktestRequest`(4 字段)、`MassZoneScanProgress`(8 字段)、`MassZoneScanRequest`(7 字段)；另 `MarketSignalScanRequest` 增 `boards: string[]`（`:3077`）。均为 wailsjs TS 绑定，**非 GORM model**（见组 5）。

> 用户描述「MASS 扫描周期与趋势过滤可配置」——后端 `market_signal_scanner.go` 的本轮实际 diff 为 **Boards 板块过滤 + isAShareStock 个股过滤**（16 行）；周期/趋势过滤参数在 `MassZoneScanRequest.Klt/MinTrendScore/TrendChecks` 与前端 `SignalMonitorPanel.vue` / `MarketSignalScanPanel.vue` 中，后端扫描器本身未新增周期/趋势参数。

### 3.3 本地落地逐项核查

| 上游项 | 本地 HEAD / 工作区 | Web 调度器 / 端点 | 判定 |
|---|---|---|---|
| `backend/data/mass_zone_scanner.go` | **ABSENT**（`ls backend/data/` 仅 `okx_mass_gate.go`；`git ls-tree HEAD:backend/data/` 亦无） | 无 | **❌ 未同步** |
| `backend/data/mass_backtest.go` | **ABSENT** | 无 | **❌ 未同步** |
| `app.go` 6 个 MASS 方法 | `grep -nE "func \(a \*App\) (Start\|Stop\|Get)(MassZoneScan\|MassBacktest)" app.go` → 0 匹配 | 无 | **❌ 未同步** |
| `market_signal_scanner.go` `Boards` / `isAShareStock` / `boardOf` | `grep -nE "Boards\|isAShareStock\|boardOf" backend/data/market_signal_scanner.go` → 0 匹配 | 无 | **❌ 未同步**；且本地该文件由 016 `7be0d21` 独立改了 **+102 行**（进程内回放/轮询兜底），与上游 3aa0c20 形成**分叉演进**，后续同步需三方合并，不能整文件覆盖 |
| `tdx_kline_api.go` `isAShareStock` / `boardOf` | `grep -nE "func isAShareStock\|func boardOf" backend/data/tdx_kline_api.go` → 0 匹配 | 无 | **❌ 未同步** |
| `models.ts` 4 class + `boards` | `frontend/src/services/wails-bridge.js` `grep -niE "masszone\|massbacktest\|boards"` → 0 匹配 | 无 | **❌ 未同步** |
| Web 三层接线（`internal/handlers/` + `internal/webserver/server.go` + `wails-bridge.js`） | `grep -rniE "masszone\|massbacktest\|mass_zone\|mass_backtest\|StartMass\|MassZoneScan\|MassBacktest" internal/ frontend/src/services/wails-bridge.js` → **0 匹配** | 无 | **❌ 全缺**（既无 handler、也无路由、也无 bridge 导出） |
| 对照：Web 已有的全市场扫描端点 | `internal/handlers/signal_handler.go:152-192`（Start/Stop/Status/Hits）、`internal/webserver/server.go:193`、016 回放 | 存在 | 属**旧 `MarketSignalScan`**，非 MASS；且未透传 `Boards` |

### 3.4 接线铁律提示（重要）

上游 6 个 MASS 方法用 `runtime.EventsEmit(a.ctx, ...)`，且仅以 `if a.ctx != nil` 保护（`git show 3aa0c20 -- app.go`）。按项目铁律：**wails runtime v2 的 `runtime.*` 在 ctx 非法（无 events 句柄）时会 `log.Fatalf → os.Exit(1)`，`a.ctx != nil` 不足以避免**。Web 侧接线时不可照搬，须走：
- `data.SafeEventsEmit(ctx, event, payload)`（本地 `backend/data/wails_events.go:40`，测试 `wails_events_test.go:40-47` 断言不 Fatalf），或
- SSE 广播（现有范例：`internal/handlers/signal_handler.go:163,166` 的 `broadcastScanEvent` + 016 的进度轮询兜底）。

---

## 4. dbdf8e7 K线「历史分页边界」修复

### 4.1 逐文件行为变化（`git show dbdf8e7 -- <file>`）

**（a）`backend/data/eastmoney_kline_api.go`（+2 −1）** — `convertStockCode`，`app.go` 上游 `:447-455`

```
- if len(stockCode) >= 1 && validator.IsNumber(stockCode) {
+ // 注意：lancet 的 validator.IsNumber 是「类型」检查（int/float），对 string 恒为 false，
+ // 会导致所有裸数字代码（如 "000001"）不加分市场前缀，东财返回 rc=102；必须用 IsNumberStr 做内容检查。
+ if len(stockCode) >= 1 && validator.IsNumberStr(stockCode) {
```
行为变化：裸 6 位数字代码由「不分市场前缀 → 东财 `rc=102` 失败」变为「按首位判断沪/深/京并加前缀 → 正常返回」。属_stockCode 转换边界，非分页本身，但同属「历史数据取不到」根因链。

**（b）`backend/data/sina_kline_api.go`（+31 −5，主体在 `:583-760`）**

| 边界 | 变化 | 上游位置 |
|---|---|---|
| `FetchKLineWithFallback` 注释 | 明确「分页请求（end 非空）：MAC→东财→**通达信**，新浪/腾讯不支持 end 不参与」 | `:578-588` |
| `paged` 分支（旧：MAC/东财后**直接返回空**） | 新增三层：① 港美股/中证指数/海外指数 → 保持空兜底（`macResult.Source="tdx-mac-ex"`）；② A 股 → `fetchFromTdx(stockCode,klt,limit,end,flag)` 深取，命中则 `fillVolumeRatio` + `Source="tdx"` 返回；③ 全失败 → 空 | `:621-646` |
| 警告文案 | `（MAC/东方财富均无更早数据）` → `（MAC/东方财富/通达信均无更早数据）` | `:646` |
| 非分页路径调用 | `fetchFromTdx(stockCode,klt,limit,flag)` → `fetchFromTdx(stockCode,klt,limit,"",flag)` | `:669` |
| `fetchFromTdx` 签名 | `func fetchFromTdx(stockCode, klt string, limit int, adjustFlag string)` → **新增 `end string` 参数** `func fetchFromTdx(stockCode, klt string, limit int, end string, adjustFlag string)` | `:740` |
| `fetchFromTdx` 内部 | 由固定 `api.GetKLineData(...)` 变为：`end==""` → `GetKLineData`；`end!=""` → **`api.GetKLineDataBefore(stockCode,klt,limit,end,adjustFlag)`** | `:740-756` |

**（c）`backend/data/tdx_kline_api.go`（+180 −6，主体 `:609-912`）**

| 新增/改动 | 行为 | 位置 |
|---|---|---|
| import `sort` | 分页拼接乱序需排序 | `:5` |
| `macSymbolBarsPaged(market uint8, code string, klineType uint16, deep int, adjust uint16) []proto.MACSymbolBar` | **绕过 gotdx 库内自动分页缺陷**：MAC 单请求上限 699 根（请求 700 只回 699），库内以「本页返回数 < 请求数」判定历史到底 → 深取在第 1 页提前终止；改为每页 `page=700`、按实际返回数推进 `start` 偏移、`DateTime` 去重、整页全重复/返回 0 根时停、`sort.Slice` 时间升序、超 `deep` 截最近 N 根 | `:609-655` |
| `getMACMainKLineDataEx` | `bars, err := MACSymbolBars(...1,0,fetchCount,adjust)` → `bars := macSymbolBarsPaged(...)`；错误判定 `err != nil` → `len(bars)==0`（含重连重试路径） | `:685-705` |
| `GetKLineDataBefore(stockCode, klt string, limit int, end string, adjustFlag ...string) *[]KLineData` | 普通通达信主站协议分页：参考 gotdx `StockFullKLine`，`StockKLine` 的 `start` 是偏移量（0=最新，越大越旧），单页 `page=800`、累计上限 `deep=8000`；翻到本批最旧一根覆盖 `end`（`klineKeyLE`）或本页不足为止；`convertTdxKLine` + `AggregateKLineEveryN` 后按 `end` 过滤取最后 `limit` 根 | `:749-849` |
| `klineKeyLE(key, cut string, dateOnly bool) bool` | 8 位 `YYYYMMDD` 的 `end`（`cut` 归一为 `00:00`）只比日期部分 —— 规避 `convertTdxKLine` 日线 `Day` 含 `15:00` 导致 end 当日根被误排除 | `:880-892` |
| `filterKLineDataBefore(converted []KLineData, cut string, dateOnly bool, limit int) []KLineData` | 保留 `<= cut` 的根，取最后 `limit` 根 | `:898-912` |

> 注意：`3aa0c20` 对同文件也 +57 行（`isAShareStock`/`boardOf`，`:1413+`），与 dbdf8e7 的 +180 行是**不同提交、不同功能**（`git show 3aa0c20 -- backend/data/tdx_kline_api.go`），合并时需分别处理。

**伴随文件（本轮 dbdf8e7，非用户点名但同批）**：`backend/data/tdx_kline_api_test.go`（新增 137 行）、`eastmoney_kline_api_test.go`(+5)、`binance_futures_live_test.go`(+63)、`bitget_futures_live_test.go`(+56)、`okx_trade_api.go`(+58)、前端 `StockLightweightKlineChart.vue`(+222)、`kline/time.ts`(新增 26)、`kline-analysis.vue`(+17)。本地这些测试文件**均 EXISTS**（历史已有同名文件，内容不同）。

### 4.2 本地对应文件是否已有该修复

| 文件 | 本地证据 | 判定 |
|---|---|---|
| `eastmoney_kline_api.go` | `backend/data/eastmoney_kline_api.go:455` 仍为 `if len(stockCode) >= 1 && validator.IsNumber(stockCode) {` | **❌ 未同步** |
| `sina_kline_api.go` | `:646` 仍是 `分页取更早K线失败（MAC/东方财富均无更早数据）`；`:687` 仍 4 参 `fetchFromTdx(stockCode, klt, limit, flag)`；`:758` 仍 4 参定义 `func fetchFromTdx(stockCode, klt string, limit int, adjustFlag string)`；无 `tdxPagedResult` 分支 | **❌ 未同步** |
| `tdx_kline_api.go` | `grep -nE "GetKLineDataBefore\|macSymbolBarsPaged\|filterKLineDataBefore\|klineKeyLE"` → 0 匹配；`:641,:651` 仍是单次 `bars, err := t.macClient.MACSymbolBars(market, code, uint16(klineType), 1, 0, fetchCount, adjust)`（含重连重试） | **❌ 未同步** |

**本地未提交改动**：`git diff HEAD --stat -- backend/data/eastmoney_kline_api.go backend/data/sina_kline_api.go backend/data/tdx_kline_api.go` → **空**，三文件相对 HEAD 无未提交改动；用户提示的「backend/data 可能有未提交改动」经核查 `M` 文件均为 `tool_*.go` / `tool_agent_parity.go`，与本组无关。

**联动风险**：`sina_kline_api.go` 的修复依赖 `GetKLineDataBefore`，而该函数在 dbdf8e7 才新增于 `tdx_kline_api.go`，且 `tdx_kline_api.go` 的分页依赖 `bensema/gotdx` 新版（见组 6）→ 三个文件必须**同批移植**，单独搬任一文件会编译失败。

---

## 5. DB schema / Migrate 对照

| 项 | 上游 `origin/dev` | 本地 Web（HEAD） |
|---|---|---|
| Migrate 入口 | **`main.go:312 func AutoMigrate()`**（`main.go:104 db.Init("")`、`:106 go AutoMigrate()`）；另 `backend/db/db.go:130` 调 `AutoMigrate()`。`git show origin/dev:app.go \| grep -n AutoMigrate` → **空**（app.go 内无 Migrate） | `internal/webserver/server.go:669 func MigrateAllTables() error` |
| AutoMigrate 清单 | `main.go:313-345` 逐条 `db.Dao.AutoMigrate(&X{})`（33+ 项，含 `StockInfo/StockBasic/FollowedStock/IndexBasic/Settings/AIResponseResult/.../Skill`） | `internal/webserver/server.go:670-716` 一次 `db.Dao.AutoMigrate(...)` 共 **46** 个 model（含 Web 独享 `handlers.UserSetting` `:711`、`models.User` `:712`、`SignalRecord/MorningStrategy/DailyReview` `:713-715`） |
| 隔离列补丁 | — | `internal/webserver/server.go:719` `migrations.ApplyWebCompatibilityMigrations()`（含 `user_id` 列补齐；对应铁律 `backend/data/user_isolation_migration.go`） |

### 本轮是否有新增表 / 列需要 Web 补 Migrate

| 检查 | 证据 | 结论 |
|---|---|---|
| 本轮 `backend/models/` / `backend/db/` / `main.go` 变更 | `git diff --name-status 4dcfd76..dbdf8e7 -- backend/models/ backend/data/ backend/db/` 仅 `A backend/data/mass_backtest.go`、`A backend/data/mass_zone_scanner.go`；`git diff --stat 4dcfd76..dbdf8e7` 中 `main.go`、`backend/db/*`、`backend/models/*` **零变更** | 上游 Migrate 清单本轮未动 |
| 新增 Go 文件是否含 GORM model / 建表 | `git show origin/dev:backend/data/mass_{zone_scanner,backtest}.go \| grep -nE "db.Dao\|AutoMigrate\|gorm\|TableName\|Create\("` → **0 匹配**；全部为请求/进度/命中/统计结构 + 纯计算 + 回调 | 无新表 |
| `frontend/wailsjs/go/models.ts` +96 行性质 | 4 个 `export class`（`MassBacktestProgress/Request`、`MassZoneScanProgress/Request`）+ `MarketSignalScanRequest.boards`，是 **wailsjs TS 绑定**（`models.ts:3089-3190`），非 GORM model | 无需 Migrate |
| `backend/data/market_signal_scanner.go` +16 行 | `Boards []string` 是**请求入参**字段（内存），非 DB 列 | 无需 Migrate |

**结论**：本轮上游 **零新增 DB 表 / 零新增列**，`internal/webserver/server.go` 的 `MigrateAllTables` **无需补任何条目**。⚠️ 后续若把 MASS 扫描/回测结果持久化，需同时补：① 新 model 进 `server.go:670-716` 清单；② `user_id` 隔离列（铁律）。

---

## 6. go.mod / go.sum 依赖变化

### 6.1 版本变化表（`git diff 4dcfd76..dbdf8e7 -- go.mod`）

| 依赖 | 4dcfd76（基线） | dbdf8e7（上游） | 本地 go.mod（`go.mod:NN`） | 类型 |
|---|---|---|---|---|
| `github.com/bensema/gotdx` | `v0.0.0-20260829054546-d2b25b98e97e` | `v0.0.0-20261104115407-efb26be10d62` | `:14` `20260829054546-d2b25b98e97e`（=基线，未升级） | 直接 |
| `github.com/cloudwego/eino` | `v0.9.21` | `v0.9.22` | `:19` `v0.9.18`（更旧） | 直接 |
| `.../model/gemini` | `v0.1.36` | `v0.1.37` | `:23` `v0.1.34`（更旧） | 直接 |
| `golang.org/x/sys` | `v0.48.0` | `v0.49.0` | `:58` `v0.48.0` | 直接 |
| `golang.org/x/text` | `v0.42.0` | `v0.43.0` | `:59` `v0.42.0` | 直接 |
| `modernc.org/sqlite` | `v1.59.0` | `v1.61.0` | `:66` `v1.54.0`（更旧） | 直接 |
| `github.com/dustin/go-humanize` | `v1.0.1` | `v1.1.0` | `:105` `v1.0.1` | indirect |
| `github.com/ncruces/go-strftime` | `v1.0.0` | `v1.1.0` | `:163` `v1.0.0` | indirect |
| `golang.org/x/sync` | `v0.23.0` | `v0.24.0` | `:217` `v0.23.0` | indirect |
| `modernc.org/libc` | `v1.75.7` | `v1.79.0` | `:225` `v1.74.1`（更旧） | indirect |
| `github.com/bytedance/mockey` | `v1.3.0` | `v1.4.6` | — | go.sum 传递 |
| `github.com/google/pprof` | `20260802141513-ef3492d7dac3` | `20261016150608-1facf8f91b50` | — | go.sum 传递 |
| `golang.org/x/mod` / `x/tools` | `v0.41.0` / `v0.50.0` | `v0.42.0` / `v0.52.0` | — | go.sum 传递 |
| `modernc.org/cc/v4` / `ccgo/v4` / `gc/v3` | `4.29.2` / `4.35.0` / `3.1.5` | `4.30.3` / `4.37.0` / `3.2.0` | — | go.sum 传递 |

`go.sum` 本轮 `+/-` 去重后约 **25 对**版本行（`git diff 4dcfd76..dbdf8e7 -- go.sum`）。

### 6.2 Web 构建影响判断

- Web 与桌面**共用仓库根 `go.mod`**（`go.mod` 无未提交改动），本地锁的版本比上游基线 `4dcfd76` 还旧（`eino 0.9.18` vs `0.9.21`、`sqlite 1.54.0` vs `1.59.0`）——属历史分叉，非本轮差异。
- **当前 Web 构建不受本轮依赖升级的直接影响**：现有代码在本地锁版本下可编译（仓库已有 `go-stock-web-016.exe` 等产物）。
- **⚠️ 移植前置条件**：组 4 的 `tdx_kline_api.go` 分页修复依赖 `bensema/gotdx` 新版的 `StockKLine` / `proto` 分页行为（`macSymbolBarsPaged` 注释明确「绕过 gotdx 库内自动分页缺陷」、`GetKLineDataBefore` 参考「gotdx 最新源码 `client_unified.go` 的 `StockFullKLine`」）。若只搬代码不升 `gotdx`，`GetKLineDataBefore` / `macSymbolBarsPaged` 可能编译失败或行为不符。
- `modernc.org/sqlite 1.54.0 → 1.61.0` 跨度较大，升级前必须回归 Web 侧 `db.Init()` / `MigrateAllTables()`（组 5）与 `user_id` 兼容迁移，避免 SQLite 驱动行为变化导致建表/隔离列异常。
- **建议**：依赖升级与组 3/组 4 代码移植同批进行；或先独立做一次依赖升级 + `go build` + Web 启动回归，再合入代码。

---

## 附：审计命令索引（可复现）

```
git merge-base HEAD origin/dev
git log --oneline 4dcfd76..dbdf8e7
git diff --stat 4dcfd76..dbdf8e7
git show origin/dev:app.go                     # cron 注册段 935-1230 / InitCronTasks 4045-4215
git show origin/dev:backend/agent/cron_task_api.go
git show 3aa0c20 -- app.go backend/data/market_signal_scanner.go backend/data/tdx_kline_api.go
git show dbdf8e7 -- backend/data/{eastmoney,sina,tdx}_kline_api.go
git show origin/dev:main.go                      # AutoMigrate 312-345
git diff 4dcfd76..dbdf8e7 -- go.mod go.sum
git diff HEAD --stat -- backend/data/{eastmoney,sina,tdx}_kline_api.go
git ls-tree --name-only HEAD:backend/data/ | grep -i mass
grep -rniE "masszone|massbacktest|StartMass" internal/ frontend/src/services/wails-bridge.js
```
