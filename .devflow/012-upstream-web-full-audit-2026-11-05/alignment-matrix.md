# 012 批次 · dev-web ↔ origin/dev 全量功能/页面对齐矩阵

- **审计日期**: 2026-11-05
- **基线**: 本地 `dev-web` @ `719dbe7`（审计时点 HEAD 为 `5afa23c`，随后隔离提交本地自研改动）；上游 `origin/dev` @ `4dcfd76`；共同祖先 `c26304f`
- **方法**: 四路并行只读审计（前端页面/路由/菜单、后端 API/bridge、数据层/定时任务、历史欠账）；`git show` / `git diff` / `git ls-tree` / `grep` 集合差 + merge-base 三方比对
- **四态定义**: 已对齐｜等价实现｜刻意不适用｜❌未同步

---

## 0. 结论摘要

| 维度 | 上游 | Web | 未同步 |
|---|---|---|---|
| 本轮上游提交（`d18a0eb..4dcfd76`） | 1 个 / README +2 行 | — | 1 项（纯文档，已同步） |
| 前端路由 | 19 | 28（含 10 个 Web 独享） | 0 |
| 前端菜单功能项 | 56（一级 11 + 子项 42 + 桌面系统项 3） | 20 个一级 Tab + 内嵌页签 | 1（关于入口） |
| 前端组件 | 80 个 `.vue` | 93 个（79 同名 + 13 Web 独享） | 1（`BitgetFuturesList` 零引用） |
| 前端关键功能点 | 30 组 | — | 7 组 |
| 后端 App 方法 | 430（406 可调用导出 + 24 内部/生命周期） | bridge 369 导出，精确同名覆盖 349 | 31 端点级 + 9 断链 + 2 部分覆盖 |
| Web 接线健康 | — | 2 悬空路由 + 16 业务型假 stub | 18 处 |
| 定时任务 | 21 类（含启动补跑） | 11 项常驻/一次性 | 3 个 P0 + 6 个 P1 |
| AI 工具注册表 | `Tools()` 165 名 / `toolGroupMap` 206 key | 185 名 / 227 key（多出为本地自研） | 0 |
| 数据库迁移 | 共享 AutoMigrate + 桌面补列 | `db.Init` + `MigrateAllTables` + `web_migrations.go` | 0（1 处清单不一致，无功能影响） |
| 历史欠账 | — | K线 5 原语 0/5 已修 | 2 组 |

**一句话结论**：上游本轮功能零变更，Web 端在「文件级同步」上几乎无缺口（`kline/` 21 文件零差异、三面板字节级一致、80 组件 79 同名），但**「能力可达性」层面存在 60+ 处历史累计接线断点**——底层 `backend/data|agent` 函数 28/28 已在库，缺的是 Web 三层接线（handler → 路由 → bridge）与调度器注册；另有 3 个大文件被 Web 主动精简（`stock.vue` -1140 行、K线图 -11 指标/-5 原语、`settings.vue` 删飞书机器人整块）。

---

## 1. 本轮上游变更（`d18a0eb..4dcfd76`）

| 提交 | 内容 | 规模 | Web 处置 |
|---|---|---|---|
| `4dcfd76` | docs: README 前排新增 TRAE AI 编程工具邀请推广位 | `README.md` +2 行 | **已同步**：插入点在本地第 6 行 badge 区，本地该段零偏离；Web 专属 Docker 部署段落（第 379 行起）保留 |

`git log --oneline d18a0eb..origin/dev` 仅此 1 个提交；`git diff --stat` = 1 文件 +2 行。**无新增 App 方法、无新增端点、无新增组件、无 schema 变更**。因此第 2~6 节发现的全部差异均为历史累计欠账，不是本轮引入。

---

## 2. 前端：逐页面 / 逐路由 / 逐菜单

### 2.1 路由（19 条上游路由全部有映射）

| 上游路由 | Web 落地 | 状态 |
|---|---|---|
| `/` redirect `/home` | `router.js:36` 直接渲染 stockView | 刻意不适用 |
| `/home` `/stock` `/fund` `/settings` `/about` `/market` `/agent` `/research` `/cron-tasks` `/mcp-servers` `/kline-analysis` `/contracts` `/user-profile` `/daily-review` `/morning-strategy` `/prompt-backtest` | `router.js:36-60` 同名 | 已对齐 |
| `/ai-configs` | `router.js:50` → `/ai-config-manager`，同组件 | 等价实现 |
| `/recommend-backtest-stats` | `router.js:61` → `/backtest-stats`，同组件 | 等价实现 |
| Web 独享 10 项：`/login` `/register` `/user-management` `/daily-operation-plans` `/skills-plaza` `/futures-position` `/knowledge-base` `/policy-news` `/lhb-hot-money` `/hot-money-seats` | `router.js:34-57` | 刻意不适用（Web 认证 + 页签拆页） |
| JWT 路由守卫 + `isTokenExpired` | `router.js:76-149` | Web 独享，上游无 |

### 2.2 菜单 / 页面挂载（上游 `App.vue` vs Web `WebLayout.vue:243-264`）

> 关键前提：Web 端 `App.vue` 仅在 `isWebMode=false` 渲染桌面菜单；Web 模式渲染 `WebAppShell → WebLayout.vue`。故以 WebLayout 的 20 个一级 Tab 为 Web 入口基准。

| 上游菜单组 | 子项数 | Web 落地 | 状态 |
|---|---|---|---|
| 首页 | 1 | `WebLayout.vue:244` | 已对齐 |
| 股票自选 + 动态分组 | 1+ | `:245` + `stock.vue` | 已对齐 |
| 市场行情 | 17 | `market.vue:549-963`（68 个 `n-tab-pane`，含嵌套）+ `:255-257` 政策/龙虎/游资独立 Tab | 已对齐（页签级差异见 2.4） |
| K线分析（VIP2 入口） | 1 | `:247` | 已对齐 |
| 合约行情 | 1 | `:248`（`contractsOnly` 门控） | 已对齐 |
| 基金自选 | 2 | `:250` + `fund.vue` | 已对齐 |
| 复盘策略 | 4 | `:258-261` 4 个独立 Tab | 等价实现 |
| AI 智能体 | 1 | `:251` | 已对齐 |
| 研究中心 | 15 | `researchIndex.vue:48-87` 13 个有效页签 + `:249` `:253` 两个升级为一级 Tab | 等价实现 |
| 设置 | 3 | `:262` 基础设置、`:254` 我的画像、`settings.vue:162-293` 内联 AI 配置 | 等价实现（AI 模型服务入口弱） |
| **关于** | 1 | **无**（`/about` 仅可手输 URL） | **❌未同步** |
| 桌面系统项：全屏 / 隐藏托盘 / 退出 | 3 | 无 | 刻意不适用（Web 无窗口概念） |
| 全局悬浮组件（FloatingAiAssistant / SignalMonitorPanel） | 3 | `App.vue:1236-1237`、`WebLayout.vue:69,110` | 已对齐 |

### 2.3 组件挂载（80 个上游组件逐一核对）

| 组件 | 状态 | 说明 |
|---|---|---|
| 79 个同名组件 | 已对齐 | 多数仅 import 路径偏离（直引 `services/wails-bridge.js`） |
| `agent-chat_bk.vue`（上游唯一 A 状态，本地无） | 刻意不适用 | 上游自身亦无 import 的备份文件 |
| **`BitgetFuturesList.vue`** | **❌未同步** | 文件在本地，但 `frontend/src` 全仓零引用，用户不可达 |
| `plazaAuthModal.vue` / `plazaBindEmailModal.vue` | 刻意不适用 | 本地零引用，Web 用 JWT 服务端会话替代 |
| 13 个 Web 独享（`layout/*`、`Login`、`Register`、`UserManager`、`MarketStatistic`、`MessageMetadata`、`SkillManagerPage`、`HotMoneySeatsPage`、`skill-fs-manager`） | 刻意不适用 | `git diff --name-status` 的 D 行 = 本地独有 |
| `frontend/src/components/kline/` 21 个文件 | 已对齐 | `git diff HEAD origin/dev --` 该目录**零差异** |
| `SignalMonitorPanel.vue`（4 页签/11 按钮）、`OKXTradingPanel.vue`（3/18）、`MarketSignalScanPanel.vue`（0/3） | 已对齐 | 三文件 `git hash-object` 与上游**字节级一致** |

### 2.4 关键组件功能点差异（逐项）

| 功能点 | 上游 | Web | 状态 |
|---|---|---|---|
| `market.vue` 17 个行情页签 | 有 | `:549-963` 全保留 | 已对齐 |
| `market.vue` 永续合约 / 美股永续页签 | 新增 | `AllContracts.vue:30-35` tab `us`/`crypto` | 等价实现 |
| **`market.vue` 美股合约页签 → BitgetFuturesList** | 新增 | **无** | **❌未同步** |
| **Polymarket 决议 5 档数据** | 5 个对象 | `:75` 仍是旧的 1 条「2026年9月加息25bp」 | **❌未同步** |
| `market.vue` `isCustomBuild` + `GetVersionInfo` 门控 | 有 | 无 | 刻意不适用（007 决策，Web 恒 false） |
| `settings.vue` 基础/通知/AI/OKX 表单主体 | 有 | `:840-1200+` | 已对齐 |
| **「合约行情」`enableContracts` 开关** | 上游 `:972` 有 | **设置页无入口**，但 `WebLayout.vue:189,202,236,283` 与 `settings_api.go:96,396,580,775` 全链路都在 | **❌未同步（断链）** |
| `settings.vue` 广场账号区块（登录/注册/绑定邮箱/刷新/退出） | 有 | 无（Web JWT 会话自动派生登录） | 刻意不适用（可选同步，需后端配合） |
| **飞书应用机器人（AI 对话）整块**：App ID/Secret/接口地址/签名 Secret/`feishuBot.enable`/Agent 模式/工具调用/深度思考/多轮记忆/系统提示词 + 启动·停止·查询状态 | 上游 `:1187-1271` | 无（本地仅 3 个 card） | **❌未同步（需另批评估）** |
| 赞助码 VIP / 提示词广场地址 | 有 | `:971,1004` | 刻意不适用（`v-if="!isWebMode"`） |
| **K线图 11 个指标开关**：showBBI / showBuySell / showDivergence / showLimitLines / showMeasure / showTDSequential / showTEMASlope / showTRIXSlope / showTemaTurn / showWave / showWeisWave | 63 个 `showXXX` | 52 个 | **❌未同步** |
| **K线图 5 个绘图原语**：Measure / TDSequential / Divergence / BuySell / TemaTurn | 8 个 primitive | 3 个（VolumeProfile / Wave / MassZone） | **❌未同步（009 欠账）** |
| K线图 MassZone + Web 独增 `DRAWING_TOOLS` 绘图工具栏 | 仅 MassZone | 本地 `:28-29,358,3891,4648` | 刻意不适用（Web 独立演进） |
| `researchIndex.vue` 每日操作计划 / 知识库管理 / 技能管理页签 | 内嵌 | 升级为一级 Tab + 独立路由 + `SkillManagerPage.vue` | 等价实现 |
| **`stock.vue` 成交明细 / TDX 分时·多日分时·净流入图 / 概念管理 / 自动刷新 / 交易日历函数（约 1100 行）** | 有 | 无（`c26304f..HEAD` = +49/-1140） | **❌未同步（需另批，先确认 Web 后端 TDX 接口）** |
| `kline-analysis.vue` 拼音首字母搜索 / 繁简转换 / 最近搜索 | 有 | `:7,21,36,51,310,464` Web 独立实现 | 等价实现 |
| **`ai-config-manager.vue` 自定义 Header 键值对 / CodeBuddy 预置 / 模型类型** | 有 | 本地内联 AI 配置区缺 Header 部分 | **❌未同步** |
| `about.vue` 检查更新 / 用户手册 / 管理员重启 | 有 | `:5,97,223,253-255`（经 bridge） | 已对齐 |
| `fund.vue` / `Home.vue` / `user-profile.vue` 等 | 有 | 同名，差异为 import 与 Web 适配 | 已对齐 |

**前端小结**：核对 185 项（路由 19 + 菜单 56 + 组件 80 + 关键功能点 30），176 项已对齐/等价/刻意不适用，**9 项未同步**；其中 5 项小改动可修，4 项需另开批次。

---

## 3. 后端：逐 API / 逐 bridge 映射

### 3.1 集合差总览

| 指标 | 数值 |
|---|---|
| 上游 `app.go` 方法 | 288 |
| 上游 `app_*.go` 方法（9 个文件） | 142 |
| 去重后上游方法总数 | 430（406 导出可调用 + 24 内部/生命周期） |
| Web `wails-bridge.js` 导出 | 369 |
| 精确同名覆盖 | 349 |
| 计入等价/部分/断链/弱等价后 | 367 / 406 = **90.4%** |
| `server.go` 路由字符串 | 298（约 250+ HTTP 端点） |
| `internal/handlers` `*Handler` 后缀函数 | 106（另有大量无后缀） |
| bridge 调用的 REST 路径 | 217 |

### 3.2 P0-A：端点+handler 已就绪，仅缺 bridge 同名导出（9 项，本批修）

| 上游能力 | 已注册端点 | 对应 handler |
|---|---|---|
| `GetConceptList` | `GET /api/v1/concepts` | `stock_concept_handler.go:14` |
| `AddConcept` | `POST /api/v1/concepts` | `:24` |
| `UpdateConcept` | `PUT /api/v1/concepts/:id` | `:53` |
| `RemoveConcept` | `DELETE /api/v1/concepts/:id` | `:82` |
| `AddStockConcept` | `POST /api/v1/concepts/stocks` | `:100` |
| `RemoveStockConcept` | `DELETE /api/v1/concepts/stocks` | `:129` |
| `GetAllStockConcepts` | `GET /api/v1/concepts/stocks/all` | `:159` |
| `GetStockConceptsByStockCode` | `GET /api/v1/concepts/stocks/by-code` | `:169` |
| `GetDailyOperationPlanByID` | `GET /api/v1/daily-operation-plans/:id` | `daily_operation_plan_handler.go:43` |

> 这 9 项最「冤」：后端两层完整移植，前端组件也调不到 REST 路径，导致整块概念管理与操作计划详情在 Web 端不可达。

### 3.3 P0-B：悬空路由（2 项，本批修）

| bridge 函数 | 请求路径 | 后端 |
|---|---|---|
| `GetMachineId` | `GET /api/v1/device/machine-id`（`wails-bridge.js:3015`） | 全仓零注册 |
| `CheckDeviceBinding` | `POST /api/v1/device/check-binding`（`:3022`） | 全仓零注册，且参数语义与上游 `(token, apiBase)` 不匹配 |

运行时落到 `NoRoute` → SPA 回退 `index.html` → 返回 HTML 而非 JSON，静默降级为 `{bound:false}` / 空串。本质桌面授权能力，改桌面专用语义。

### 3.4 P1：端点级真实缺口（31 项，底层 data/agent 函数 28/28 已在库，缺三层薄接线）

| 组 | 能力名 | 已有底层函数位置 |
|---|---|---|
| 知识库图谱 4 | `BuildKBGraph` / `GetKBGraph` / `GetKBGraphBuildStatus` / `DeleteKBGraph` | `backend/agent/knowledge_base_api.go` |
| Agent 反馈 2 | `ClearAgentFeedback` / `DeleteAgentFeedback` | `backend/agent/agent_feedback_api.go` |
| 回测/画像 2 | `GetPromptTemplateBacktestStats` / `GetUserProfileSnapshot`（弱等价） | `backend/agent/template_backtest.go`、`user_profile_api.go` |
| 币安合约 2 | `GetBinanceLongShortRatio` / `GetBinanceOpenInterestHist` | `backend/data/binance_futures_api.go` |
| 期货/龙虎 2 | `GetFuturesMemberRank` / `GetLhbSeatDetail` | `futures_position_api.go`、`lhb_seat_api.go` |
| 财联社 5 | `GetIndexQuotes` / `GetIndexTline` / `GetMarketEmotion` / `GetSectorAnchors` / `GetGlobalIndexTrend` | `cls_market_api.go`、`eastmoney_kline_api.go` |
| 行业板块 4 | `GetAllIndustryPlates` / `IndustryDetail` / `IndustryKLine` / `IndustryRealHead` | `concept_detail_api.go` |
| 复盘/新闻/韩股 4 | `GetLatestDailyReview` / `GetLatestMorningStrategy` / `GetKeyDeptPolicyNews` / `GetKoreaDayKLine` | `daily_review_api.go`、`morning_strategy_api.go`、`policy_news_api.go`、`korea_stock_api.go` |
| 融资融券 1 | `RzrqTrend` | `market_news_api.go` |
| TDX 6 | `GetTdxTransactionData` / `GetHistoryTdxMinuteTimeData` / `GetHistoryTdxTransactionData` / `GetTdxSymbolBelongBoard` / `RefreshAllTdxTransactionData` / `RefreshHistoryTdxTransactionData` | `tdx_kline_api.go`（现仅 `/tdx/minute`、`/tdx/transactions` 两条） |

### 3.5 部分覆盖（2 项）

- `GetConceptFundFlowList(code, limit)` → Web 仅 `GetConceptFundFlowListByDate`（`/market/concept-fund-flow/list`）
- `GetConceptFundFlowTopList(topN)` → Web 仅 `GetConceptFundFlowTopListByDate`（`/market/concept-fund-flow/top`）

### 3.6 业务型假 stub（16 项，名字在交集中但 Web 分支返回假值）

`SetStockAICron` / `SetTradingPrice` / `AddPrompt` / `DelPrompt` / `ExportConfig` / `AddAllStockInfo` / `BatchDeleteAllStockInfo` / `CheckStockBaseInfo` / `DeleteAllStockInfo` / `DeleteStockChangeHistory` / `GetTradingRecordById` —— 以及**已有端点可复用却仍 stub** 的 5 项：`GetAllStockInfoById`（`/stocks/all-info/list`）、`InitializeGroupSort`（`/groups/:id/sort`）、`GetLatestTradingDay` + `IsTradingDay`（`/market/trading-time`）、`GetStockCommonKLine`（`/stocks/:code/kline`）。

另有 53 个导出无 HTTP 实现，其中 10 项为前端等价（Blob 下载 / abortSSE / 复用其他函数）、约 18 项为桌面运行时适配（`Events*` / `Window*` / `Environment` / `Quit` 等），均属刻意。

### 3.7 等价实现 / 刻意不适用

- 等价 6 项：`SendFeishuMessage`、`TestDingDingNotice`、`TestFeishuNotice`（→ `Send*MessageByType`）、`ImportSkillPackage`（→ multipart `ImportSkills`）、`PickKBFilePath` / `UploadKBFile`（→ `/knowledge-base/add-doc`）。
- 桌面专用 8 项：`GetFeishuBotStatus` / `StartFeishuBot` / `StopFeishuBot` / `ListSkillFiles` / `ReadSkillFile` / `WriteSkillFile` / `DeleteSkillFile` / `VacuumDatabase`。
- 24 个小写内部/生命周期方法（Wails 不生成绑定）：`domReady` / `startup` / `shutdown` / `beforeClose` / `startFeishuBot` / `signalMonitorTick` 等，全部刻意不适用。
- bridge 独有 20 项（`ExportAllSkills` / `PlazaSession` / `Get|SetContractProxy` / `Events*` / `Window*` 等）为 Web 自研或运行时适配，非缺口。

### 3.8 历史批次接线复核

010 C 类 8 项（`/signals/market-scan/start|stop|status`、`/stocks/realtime-quotes`、4 个 bridge 函数、`afterMs` 游标透传）**8/8 全部健在**；011 C 类明确「无新端点」，复核一致。无回归、无丢失。

---

## 4. 定时任务：上游 21 类 vs Web 11 项（最关键交付）

### 4.1 上游桌面注册清单（`app.go:940-1235` `InitCronTasks:3988-4095`）

| # | 任务 | 表达式 |
|---|---|---|
| 1 | MonitorStockPrices | `@every {RefreshInterval}s` |
| 2 | GetNewTelegraph | `@every {interval+10}s` |
| 3 | newSinaNews | `@every {interval+10}s` |
| 4 | tradingViewNews | `@every {interval+10}s` |
| 5 | **PolicyNews 政策新闻自动入库** | `@every 5m` |
| 6 | MonitorFundPrices | `@every 60s` |
| 7 | MonitorAiRecommendStockPrices | `@every 60s` |
| 8 | MonitorDailyOperationPlan | `@every 60s` |
| 9 | MonitorFollowedStockCostPrices | `@every 60s` |
| 10 | SignalMonitorTick | `@every {SignalScanIntervalSec}s` |
| 11 | refreshTelegraphList + NewsPush | `@every 60s` |
| 12 | FetchAndSaveMarketStatistic | `0 */5 9-15 * * 1-5` |
| 13 | BKFundFlowFetchAndSave | `@every 60s` |
| 14 | ConceptFundFlowFetchAndSave | `@every 60s` |
| 15 | **HistoricalDataCleanup 历史数据清理** | `0 30 2 * * *` + 启动补跑 |
| 16 | StockTransactionCacheClean | `0 0 3 * * *` |
| 17 | CheckStockBaseInfo | `0 0 2 * * *` |
| 18 | CheckUpdate | `30 05 8,12,20 * * *` |
| 19 | syncAllStockInfo | `30 05 8,12,20 * * *` |
| 20 | 自选股自动分析 (`follow.Cron`) | 动态 |
| 21 | **InitCronTasks 默认种子** `stock_change_save` / `daily_review` / `morning_strategy` / `recommend_backtest` | 平台 startup |

### 4.2 Web 常驻清单（`internal/webserver/scheduler.go`，全仓仅此一处常驻调度）

| # | 任务 | 触发 | 位置 |
|---|---|---|---|
| 1 | initStockDataIfEmpty | 启动一次性（表空时） | `:55,289` |
| 2 | runMarketStatisticTask | 立即 + 5min ticker | `:57,154` |
| 3 | runBKFundFlowTask | 立即 + 1min ticker | `:58,188` |
| 4 | runConceptFundFlowTask | 立即 + 1min ticker | `:59,222` |
| 5 | runHotWordsTask（电报 + 新浪） | 立即 + 30min ticker | `:60,256` |
| 6 | StartOKXTPSLMonitor | 常驻守护 | `:63` |
| 7 | initCronTasks（从 DB 加载 enable=true） | 启动 | `:66,91` |
| 8 | cron.Start | 启动 | `:67` |
| 9 | AddCronTask / RemoveCronTask | 动态 hooks | `:112,143` |
| 10 | ClearExpiredStockTransactionCache | `db.Init()` 启动一次性 | `backend/db/db.go` |
| 11 | SSE 心跳 ticker | 事件流保活 | `event_handler.go:88` |

### 4.3 对照结论

| 状态 | 项 |
|---|---|
| ✅ 已对齐 | 概念资金流（历史事故已修）、板块资金流、市场统计、CronTask 执行、OKX TPSL、全市场信号扫描（按需 start/stop） |
| ⚠️ 部分 | 电报/新浪（Web 30min vs 上游 10s，无 NewsPush）、股票基础数据（仅表空时一次性，无每日定时）、分笔缓存（仅启动一次性）、信号扫描（事件驱动无常驻节拍，架构差异） |
| **❌ P0 缺口** | **默认 4 类 CronTask 种子**（新库 `cron_tasks` 空 → 异动保存/每日复盘/盘前策略/推荐回测默认全不执行）、**政策新闻定时入库**（`policy_news` 无常态写入源 → 表 0 行 / UI 空白，与概念资金流向事故同型）、**历史数据清理**（Web 4 个采集任务持续写库，长期必然膨胀；上游实测 180 万行/3 个月） |
| ❌ P1 缺口 | 基金/AI推荐股/自选股成本价监控（3）、每日操作计划盘中预警、TradingView 新闻 + 电报刷新 + NewsPush、股票基础数据定时刷新 |
| ➖ 不适用 | CheckUpdate / NewsPush(Wails EventsEmit) / 版本检查（Web 有 SSE 等价通道） |

---

## 5. 数据层 / AI 工具 / 迁移

| 检查项 | 结论 | 证据 |
|---|---|---|
| `backend/` `internal/` `web/` `ai-assistant-web/` 的 A 类（上游有本地无） | **0** | `git diff --name-status HEAD origin/dev --` 限定目录 |
| 全仓 A 类仅 8 个 | 均为桌面/文档/前端（`app_okx.go`、`app_okx_custom.go`、3 张截图、`docs/合约行情功能说明.md`、`agent-chat_bk.vue`、`CODE_OF_CONDUCT.md`），OKX 能力已由 `okx_handler.go` 等价承接 | — |
| `Tools()` 工具 Schema | 上游 165 名，本地 185 名，`comm -23` = 空 → **上游工具全部落地** | `backend/data/tools.go` |
| `toolGroupMap` | 上游 206 key，本地 227 key，`comm -23` = 空 | `backend/agent/tools/tool_groups.go` |
| 上游新增 Eino 工具实现 | 逐个 `git cat-file -e` 全部存在 | `backend/agent/tools/*`、`backend/data/tool_*` |
| Handler ↔ 路由成对 | server.go 331 个 `handlers.XXX` 引用 vs 335 个导出函数，`comm -23` 仅 2 个非函数符号（`UserSetting` 类型、`CronSchedulerHooks` 变量）→ **无悬空路由引用** | — |
| 共享 `AutoMigrate()` | 两侧完全一致，含 `SignalTradeRecord` / `PolicyNews` / `AiRecommendBacktest` / `AgentFeedback` 等 | `backend/db/chat_memory.go` |
| `MigrateAllTables` 清单 | 未显式列 `&models.SignalTradeRecord{}`，但 `db.Init()` 共享 AutoMigrate 已建表 → **无功能影响**，P2 清理项 | `server.go:633` |
| `MigrateSignalRecordSchema` | 已调用 | `internal/migrations/web_migrations.go:34` |
| 本地自研 12 个 tool 文件 + `daily_review_tool.go` | **非上游文件、非缺口**，已由 `719dbe7` 独立提交 | 上游 `git cat-file -e` 全部不存在 |

---

## 6. 历史欠账复核

| 欠账 | 登记来源 | 现状 | 判定 |
|---|---|---|---|
| Web K线图 5 原语未接线（Measure / TDSequential / Divergence / BuySell / TemaTurn） | 009 文档 `:60-68`、MEMORY `:22-25` | 本地 3/8 primitive（VolumeProfile/Wave/MassZone），上游 8/8；`showBuySell` `buySellMinScore` `syncBuySellPrimitive` `getBuySellBars` 等 8 个关键 key 本地命中全 **0**；侧边栏 NButton 本地 62 / 上游 78 | **0/5 已修，仍成立** |
| 011 跳过的指标侧边栏按钮重排 / overlay 体系接线 | 011 文档 `:32-33` | 本地 `overlay` 关键词 0，上游 `:3762` 有 `overlay: true` | **仍成立**，与 5 原语同根因，合并专项 |
| 009/010 D 类跳过（桌面根包、`wailsjs` 生成物、App.vue 桌面菜单 / RestartApp / isCustomBuild） | 009 `:56`、010 `:66-72` | 上游根包 15 个 go 文件，Web 构建范围不含；`wailsjs/go/main/App.js` 首行仍为 `DO NOT EDIT` | **仍适用**，本轮上游零变动 |
| Web/桌面 cron 双注册易漏（概念资金流向事故） | MEMORY `:114-118` | `scheduler.go:58-59,188,222` 已注册 BK/Concept 资金流 | **已修**，但每批需复核（本批发现 3 个新 P0） |
| MEMORY 未登记的轻量缺口 | — | `settings.vue` 缺 `enableContracts` 开关（后端字段 + 菜单读取链路全具备） | 本批修 |

---

## 7. 缺口分拣总表

### 7.1 本批（012）修复 —— P0 闭环

| # | 缺口 | 类型 | 落地 |
|---|---|---|---|
| 1 | 上游 `4dcfd76` README +2 行 | 上游同步 | B1 |
| 2 | 9 个 bridge 断链（概念管理 8 + 计划详情 1） | Web 接线 | B2 |
| 3 | 2 个设备绑定悬空路由 | Web 接线清理 | B2 |
| 4 | 5 个已有端点的假 stub（若验证通过一并修） | Web 接线 | B2 |
| 5 | 美股合约页签 + BitgetFuturesList 挂载 | 前端 | B3 |
| 6 | Polymarket 5 档数据 | 前端 | B3 |
| 7 | `enableContracts` 设置开关 + 4 处映射 | 前端 | B3 |
| 8 | `/about` 一级菜单入口 | 前端 | B3 |
| 9 | 政策新闻 5min 定时入库 | 调度器 | B4 |
| 10 | 默认 CronTask 幂等 seed | 调度器 | B4 |

### 7.2 登记 013 批次（端点级接线，附三层接线模板）

31 项端点级缺口 + 2 项部分覆盖 + 16 项假 stub 余项。统一模板：

```
internal/handlers/<域>_handler.go  →  func XxxHandler(c *gin.Context) 薄转发
internal/webserver/server.go      →  <对应路由组>.GET/POST("<path>", handlers.XxxHandler)
frontend/src/services/wails-bridge.js → export function Xxx(...) { Web 分支 apiService... 桌面分支 App.Xxx }
```

优先级：P1 财联社 5 / 行业板块 4 / 最新复盘·盘前 2 / 币安 2 / 概念资金流 2 / TDX 6 / 期货·龙虎·融资 3；P2 Agent 反馈 2 / 知识库图谱 4（需异步任务模型评估）。

### 7.3 登记 014 批次（大文件功能回迁）

| 缺口 | 规模 | 前置条件 |
|---|---|---|
| K线 5 原语 + 11 指标开关 + 侧边栏重排 / overlay 体系 | 上游差异 2030+/508- 行 | 禁止整取上游组件；需变体比对保留 Web `DRAWING_TOOLS` |
| `stock.vue` 约 1100 行（成交明细 / TDX 分时 / 概念管理 / 自动刷新） | +1140 行 | 先确认 Web 后端 TDX 接口是否齐备（否则需与 013 TDX 组联动） |
| `settings.vue` 飞书应用机器人整块 | 10 表单项 + 3 按钮 | 需确认 Web 后端是否保留 `feishuBot*` 接口；判定是上游演进还是 Web 多配置刻意偏离 |
| `ai-config-manager` 自定义 Header / CodeBuddy 预置 / 模型类型 | 1 组表单 | 与 Web `openAI.aiConfigs` 数组结构适配 |
| 历史数据清理定时 + 监控类 4 项 + 股票基础数据定时刷新 | 中 | 把 `cleanHistoricalData()` 从桌面根包下沉到 `backend/data` 共享函数；删除型操作需独立评审 |
| **「市场快讯」顶部 `AnalyzeMartket.vue` 两代分叉（012 漏登记，2026-11-05 复核补入）** | ✅ **012b 已闭环（方案 A 增量叠加）** | 上游独有 8 项（股指跑马灯 / 市场情绪条 / A股四大指数 / 日期历史回看 / 指数分时+板块锚点 / 融资融券趋势 / 三图全屏 / 韩国市场三卡）已全部落地为 `MarketOverview.vue` 并叠加在 Web 原组件顶部；Web 独有 7 项异动模块零改动保留；上游新增 9 个 API 中 7 个（`GetIndexQuotes`/`GetIndexTline`/`GetSectorAnchors`/`GetMarketEmotion`/`GetGlobalIndexTrend`/`GetKoreaDayKLine`/`RzrqTrend`）已补齐 handler→路由→bridge 三层并实机验证返回真实数据。**禁止回退为整取上游**（会丢 Web 7 项）。逐项证据与实机截图见 `market-newsflash-diff.md` §9 |
| 快讯数据链路 3 项（60s 抓取节流 / TradingView 外媒后台采集 / 三事件 SSE 广播） | 小 | ⏳ **仍未闭环（方案 A 不含）**，转 013 批次：上游 `app.go:3374` 节流与 `app.go:960-995` 三任务在 Web `web_handler.go:47` / `scheduler.go:261` 未同步；后两项会新增后台外网请求频次（与桌面端一致），需用户确认后再动 |

### 7.4 刻意不适用（不计缺口）

桌面根包 15 个 go 文件、`frontend/wailsjs/` 生成物、`App.vue` 桌面菜单 / RestartApp / isCustomBuild 门控、24 个 Go 未导出方法、8 个桌面专用方法（飞书机器人启停、Skill 文件级 CRUD、VacuumDatabase）、广场账号区块（Web JWT 会话已覆盖）、赞助码 VIP（`!isWebMode`）、Web 独享 13 组件与 10 路由、上游 `agent-chat_bk.vue` 备份文件。

---

## 8. 审计方法与误报排除

- **三方比对**：`git diff c26304f origin/dev` 与 `git diff c26304f HEAD` 并列，区分「上游新增未同步」与「共同祖原有、Web 主动精简」。
- **方向陷阱**：`git diff --name-status HEAD origin/dev` 中 `D` = 本地独有（不是上游删除），`A` = 上游有本地无；`+` 行是上游侧内容、`-` 行是本地侧内容。
- **已排除误报**：`researchIndex.vue` 每日操作计划/知识库管理（升为一级 Tab）、`kline-analysis.vue` 拼音搜索（Web 独立实现）、`market.vue` 永续/美股永续（`AllContracts.vue` 等价）、`*Panel.vue` import 差异（直引 bridge）、所有 `D` 行文件。
- **交叉校验**：9 个断链、2 个悬空、`enableContracts` 缺入口、`BitgetFuturesList` 零引用、WebLayout 无 about、Polymarket 旧数据 —— 均由主会话二次 `grep` 实测确认，非仅凭子代理结论。
- **只读声明**：四路审计全程未创建/修改/删除任何文件；上游内容均通过 `git show` / `git diff` / `git ls-tree` 获取。
