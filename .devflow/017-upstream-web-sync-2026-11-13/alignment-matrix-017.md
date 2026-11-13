# 017 批次 · 逐功能 / 逐页面全量对齐矩阵（上游 `dbdf8e7` ↔ Web `dev-web`）

> 日期：2026-11-13 ｜ 基线：`HEAD=32bbfa0` / `origin/dev=dbdf8e7` / 上次同步前沿 `4dcfd76` / merge-base `c26304f`
> 本文件是**最终答案**：逐一列出每一个功能、每一个页面「有没有同步到」。四态定义：
> **✅ 已同步**（本批落地或此前已闭环）｜**◐ 部分同步**（能力在但缺增量）｜**❌ 未同步**（登记批次）｜**⊘ 刻意不适用**（桌面专用 / Web 独享 / 不需要）
> 逐项明细与证据行号见同目录 `audit-A-frontend.md` / `audit-B-api-wiring.md` / `audit-C-scheduler-data.md` / `audit-D-new-commits.md`。

---

## 0. 结论摘要（结论先行）

| 维度 | 审计时（改动前） | 实施后（本批） | 说明 |
|---|---|---|---|
| 本轮上游 5 提交 / 35 文件 / +4517−196 | 零同步 | **主体已同步** | 93 个符号：已同步 1 → **约 70**，部分 28 → **约 10**，未同步 56 → **约 5**，刻意不适用 8 |
| 新增路由 / 新增菜单项 | 0 / 0 | 0 / 0 | 上游本轮**没加任何页面**，新功能全塞进已有组件内部页签 |
| 前端页面 / 路由 | 上游 19 条全部有映射，Web 29 条（含 10 条 Web 独享），21 个一级 Tab 全对齐 | **零页面缺口** | 真正的缺口不在「页面」而在「页面内部功能」 |
| MASS 区间扫描 / 策略回测 | **四层全缺**（全仓 0 命中） | ✅ **四层齐全**（6 端点 × data/handler/route/bridge 各 1:1） | 新增 2 个 Go 扫描器 + 2 个 Panel + 1 个 composable + 挂载 |
| 上游 App API 414 → bridge 导出 | 385（差集 48：33 真缺口 + 15 不适用/等价） | **391**（+6 MASS，差集 42：27 真缺口 + 15 不适用/等价） | 27 真缺口 = 25 项 013 P1 历史欠账 + 2 项部分覆盖 |
| 业务型假 stub | 16 项，0/16 解桩 | **16 项仍未解桩**（登记 013） | 逐项清单见 §3.4 |
| 悬空 404 死调用 | 7 条，静默吞错 | ✅ **7/7 处置**（明确 no-op + `console.warn`） | 底层 data/handler 均无实现，补真实能力归 013 |
| K 线分页边界（3 数据源） | 3/3 未同步 | ✅ **3/3 已同步** | 另修复 Web 既有 `formatYmd*` ReferenceError |
| Agent 流式路由 / 信号历史轮次 | 未同步 / 未同步 | ✅ 均已同步 | Agent 12/12 单测通过；缓存键改 `scopedKey()` |
| 定时任务 | 上游 21 类 vs Web 10 项；本轮新增 0 | 本轮新增 0，历史差集不变 | 白名单↔执行器 12↔12 双向差集 0 |
| DB schema | 上游 0 新表 / 0 新列 | Web 无需补 Migrate | — |
| `go.mod` 12 项依赖升级 | 未同步 | ⊘ **刻意不升级** | MASS 实测不依赖新版；`modernc.org/sqlite` 跨版本需全量 DB 回归 |

**一句话**：本轮「上游有更新」的 5 个提交，功能主体已全部同步到 Web 端；**逐页面比对结果是零页面缺口**；仍「没有同步到」的是 **25 项 013 端点级历史欠账 + 16 个业务型假 stub + 014 组件级大改 + 8 类监控定时任务 + go.mod 依赖升级**，这些不是本轮上游新增，是历史欠账，已逐项登记去向（§7）。

---

## 1. 本轮 5 个提交 · 逐提交三态

| 提交 | 内容 | 符号数 | 审计时 | 实施后 | 落地位置 |
|---|---|---|---|---|---|
| `3aa0c20` | MASS 预警扫描周期/趋势过滤可配置 + MASS 区间扫描与策略回测 + 边缘触发条拖拽吸附 | 34 | ❌ 全缺 | ✅ **已同步**（除 2 项刻意不适用） | `backend/data/mass_*.go`(新)、`signals_mass_handler.go`(新)、`server.go` 6 路由、`wails-bridge.js` 6 导出、`Mass*Panel.vue`(新)、`useEdgeTriggerDrag.ts`(新)、`SignalMonitorPanel.vue`/`FloatingAgentAssistant.vue` 拖拽、`MarketSignalScanPanel.vue` 板块细分+导出、`market_signal_scanner.go` Boards/个股过滤 |
| `3bcf7bb` | README 更新日志 + 2026.11 新功能说明文档 | 2 | ⊘ 刻意不适用 | ⊘ 刻意不适用 | 桌面发版文案；Web 若整段合入会宣传尚未实现的功能 |
| `fdef448` | Agent 流式输出路由 + DeepAgents 自动升级规则 | 14 | ❌ 未同步 | ✅ **已同步** | `backend/agent/agent.go`(+36)、`agent_api.go`(+244/-23)、`agent_api_router_test.go`(新，12/12 PASS)；保留 014 隔离改造 |
| `fd4db49` | 买卖点信号面板交互 + 历史轮次回看 | 16 | ❌ 未同步 | ✅ **已同步**（1 项 v2） | `aiRecommendStocksList.vue` 7 个 hunk（8 轮缓存 / 轮次 UI / 高度自适应），缓存键 `scopedKey()`；`StockLightweightKlineChart.vue` 的 6 行「标题跟随十字线价格」登记 v2 |
| `dbdf8e7` | 各数据源历史分页边界 + 加载更早历史交互 | 27 | ❌ 3/3 未同步 + Web 既有 bug | ✅ **已同步** | 3 个 `*_kline_api.go`、`kline/time.ts`(+26)、`StockLightweightKlineChart.vue`(effectiveCode/竞态 + import)、`kline-analysis.vue`(默认标的还原，scopedKey 适配) |

> **纠偏记录**（二次实测）：`fdef448` **无任何前端改动**；`fd4db49` 只改 2 个 vue，`SignalMonitorPanel.vue` / `kline-analysis.vue` 分属 `3aa0c20` / `dbdf8e7`。需求描述里把它们误挂了，已按 `git show --stat` 逐提交更正。

---

## 2. 逐页面 / 逐路由 / 逐菜单 / 逐组件挂载

### 2.1 逐路由（上游 19 条 + Web 独享 10 条）

| # | 上游路由 | Web 路由 | 判定 | 证据 |
|---|---|---|---|---|
| 1 | `/` → redirect `/home` | `/` → `stockRoot` + 守卫强制 `home` | ⊘ 等价实现 | `router.js:36,109-111` |
| 2 | `/home` | `/home` | ✅ | `router.js:38` |
| 3 | `/stock` | `/stock` | ✅ | `router.js:37` |
| 4 | `/fund` | `/fund` | ✅ | `router.js:39` |
| 5 | `/settings` | `/settings` | ✅ | `router.js:40` |
| 6 | `/about` | `/about` + 顶部 Tab | ✅（012 欠账闭环） | `router.js:41`；`WebLayout.vue:303` |
| 7 | `/market` | `/market` | ✅ | `router.js:42` |
| 8 | `/agent` | `/agent` | ✅ | `router.js:44` |
| 9 | `/research` | `/research` | ✅ | `router.js:45` |
| 10 | `/cron-tasks` | `/cron-tasks` | ✅ | `router.js:46` |
| 11 | `/mcp-servers` | `/mcp-servers` | ✅ | `router.js:47` |
| 12 | `/kline-analysis` | `/kline-analysis` | ✅（本批补默认标的还原） | `router.js:48`；`kline-analysis.vue` |
| 13 | `/contracts` | `/contracts` | ✅（012 补 Bitget/Polymarket/enableContracts） | `router.js:43` |
| 14 | `/ai-configs` | `/ai-config-manager` | ⊘ 等价实现 | `router.js:18,51` |
| 15 | `/user-profile` | `/user-profile` | ✅ | `router.js:55` |
| 16 | `/daily-review` | `/daily-review` | ✅ | `router.js:59` |
| 17 | `/morning-strategy` | `/morning-strategy` | ✅（015 闭环） | `router.js:60` |
| 18 | `/prompt-backtest` | `/prompt-backtest` | ✅ | `router.js:61` |
| 19 | `/recommend-backtest-stats` | `/backtest-stats` | ⊘ 等价实现 | `router.js:30,62` |
| — | 上游无 | Web 独享 10 条：`/login` `/register` `/user-management` `/daily-operation-plans` `/skills-plaza` `/futures-position` `/knowledge-base` `/policy-news` `/lhb-hot-money` `/hot-money-seats` | ⊘ Web JWT 认证 + 页签拆页 | `router.js:34-58` |

**结论：19/19 上游路由全部有映射；Web 29 条路由无悬空；本轮 0 新增路由。**

### 2.2 逐菜单 / 页面入口

- Web `WebLayout.vue` 的 `mainTabs` 共 **21 个一级 Tab**，`key` 与 `route.name` 全部唯一、`ROUTE_TAB_MAP` 无悬空映射（`.devflow/menu-audit-2026-11-05.md` §1.1）。
- 本轮上游 **未改** `App.vue` / `WebLayout.vue` / `router.js`，**零新增菜单项**。
- 已知 P2 覆盖缺口（非 bug）：`定时任务 / MCP服务 / 技能广场 / 提示词广场 / 问答广场 / 形态选股 / 指标选股 / 涨停梯队 / 异动监控 / 推荐记录 / 交易日志` 只能通过 `research` 页内部 Tab 到达，顶部无独立入口；`skillsPlaza` 路由无对应 Tab，点击后高亮 `research`。

### 2.3 逐组件挂载（80+ 组件）

- 全量 `git diff --name-status HEAD origin/dev -- frontend/src` = **A=4 / D=25 / M=71**（`D` = Web 独享，不是上游删除）。
- 本轮前端源码改动 10 文件（新增 3 / 修改 7）+ `wailsjs` 生成物 3（⊘ 禁改）。
- **7 个重点文件中 5 个两代分叉 / 2 个简单缺失**；16 个功能点审计时为「9 未同步 / 3 部分或等价 / 1 已等价 / 1 刻意不适用 / 2 前端零改动」，实施后 MASS 与 K 线相关已闭环。
- 新增 `massScan` 页签（上游自身隐藏 `massBacktest` 页签，Web 保持一致）已按 hunk 挂到 `SignalMonitorPanel.vue`。

### 2.4 页面级「没同步到」的功能点（这是逐页比对真正发现的缺口）

| 页面 / 组件 | 未同步功能 | 状态 | 去向 |
|---|---|---|---|
| 信号监控 `SignalMonitorPanel.vue` | MASS 预警扫描 / 策略回测整块、边缘拖拽 | ✅ 本批闭环 | — |
| 全市场扫描 `MarketSignalScanPanel.vue` | 板块细分过滤、导出 Excel、只扫 A 股个股 | ✅ 本批闭环 | — |
| K 线 `StockLightweightKlineChart.vue` | 加载更早历史分页边界、`formatYmd*` 悬空引用、标题跟随十字线价格(6 行) | ◐ 前两项本批闭环；标题 6 行 | v2 |
| K 线图表 | 5 原语（Measure/TDSequential/Divergence/BuySell/TemaTurn）、11 指标开关（52 vs 63）、侧边栏重排 | ❌ | 014 批次 |
| `stock.vue` | ~1100 行（成交明细 / TDX 分时 / 概念管理 / 自动刷新） | ❌ | 014 批次 |
| `settings.vue` | 飞书应用机器人整块 | ❌ | 014 批次 |
| `ai-config-manager.vue` | 自定义 Header / CodeBuddy 预置 / 模型类型 | ❌ | 014 批次 |
| `researchIndex.vue` | 监控类定时 4 项入口 | ❌ | 014 批次 |

---

## 3. 逐 API · 四层集合差（核心铁律 1）

### 3.1 集合差总览（实施后复跑）

| 层 | 审计时 | 实施后 | 命令 |
|---|---|---|---|
| 上游 `App.js` 导出 | 414 | 414 | `git show origin/dev:frontend/wailsjs/go/main/App.js \| grep -c '^export function'` |
| Web `wails-bridge.js` 导出 | 385 | **391** | `grep -c '^export function' frontend/src/services/wails-bridge.js` |
| A−B 差集 | 48（33 真缺口 + 15 不适用/等价） | **42（27 真缺口 + 15 不适用/等价）** | 符号级集合差 |
| handlers → 路由 | 悬空 0 / 断链 0 | **悬空 0 / 断链 0** | `internal/handlers/*.go` ↔ `server.go` |
| 路由 → bridge HTTP 调用 | 10 项前端零引用 | 10 项（P2） | 甄别后 |
| bridge → 路由（反向） | 7 条真悬空 404 | ✅ **0 条静默 404** | 7 处改明确 no-op + warn |
| 业务型假 stub | 16 项 0/16 解桩 | 16 项（登记 013） | `wails-bridge.js` 逐段 |

### 3.2 本批 6 个 MASS 端点 · 四层逐项（实测）

| 端点 | `backend/data` | `internal/handlers` | `server.go` | `wails-bridge.js` | 权限 | 组件 |
|---|---|---|---|---|---|---|
| `StartMassZoneScan` | ✅ | ✅ | ✅ | ✅ | `globalAdmin` | `MassZoneScanPanel` |
| `StopMassZoneScan` | ✅ | ✅ | ✅ | ✅ | `globalAdmin` | `MassZoneScanPanel` |
| `GetMassZoneScanStatus` | ✅ | ✅ | ✅ | ✅ | `protected` | `MassZoneScanPanel` |
| `StartMassBacktest` | ✅ | ✅ | ✅ | ✅ | `globalAdmin` | `MassBacktestPanel` |
| `StopMassBacktest` | ✅ | ✅ | ✅ | ✅ | `globalAdmin` | `MassBacktestPanel` |
| `GetMassBacktestStatus` | ✅ | ✅ | ✅ | ✅ | `protected` | `MassBacktestPanel` |

SSE 事件 5 类：`massZoneScanProgress` / `massZoneScanHit` / `massBacktestProgress` / `massBacktestEvent` / `massBacktestResult`，经 `broadcastScanEvent` → `BroadcastEvent` → `/events/stream` → bridge `EventsOn` → CustomEvent，与 010 扫描同款通路。

### 3.3 仍缺的 25 项端点级真缺口（013 批次，逐项）

| 组 | 数量 | 端点名 | 状态 |
|---|---|---|---|
| TDX | 6 | `GetHistoryTdxMinuteTimeData` / `GetHistoryTdxTransactionData` / `GetTdxSymbolBelongBoard` / `GetTdxTransactionData` / `RefreshAllTdxTransactionData` / `RefreshHistoryTdxTransactionData` | ❌ 013 |
| 行业板块 | 4 | `GetAllIndustryPlates` / `IndustryDetail` / `IndustryKLine` / `IndustryRealHead` | ❌ 013 |
| 知识库图谱 | 4 | `BuildKBGraph` / `DeleteKBGraph` / `GetKBGraph` / `GetKBGraphBuildStatus` | ❌ 013（需异步任务模型评估，可降 P2） |
| 复盘 / 新闻 | 3 | `GetKeyDeptPolicyNews` / `GetLatestDailyReview` / `GetLatestMorningStrategy` | ❌ 013 |
| Agent 反馈 | 2 | `ClearAgentFeedback` / `DeleteAgentFeedback` | ❌ 013 |
| 回测画像 | 2 | `GetPromptTemplateBacktestStats` / `GetUserProfileSnapshot` | ❌ 013 |
| 币安合约 | 2 | `GetBinanceLongShortRatio` / `GetBinanceOpenInterestHist` | ❌ 013 |
| 期货 / 龙虎 | 2 | `GetFuturesMemberRank` / `GetLhbSeatDetail` | ❌ 013 |
| 部分覆盖 | 2 | 见 `audit-B §2.1.1` | ◐ 013 |

> 另 2 项「部分覆盖」与 6 项「Web 独有等价实现」、9 项「桌面专用刻意不适用」见 `audit-B-api-wiring.md` §2.1.2/§2.1.3；bridge 独有 20 项为 Web 自研/运行时适配，**不是缺口**。

### 3.4 16 项业务型假 stub（Web 分支返回固定值，逐项见 audit-B §2.4.1）

`GetGroupList` 类失败降级属合理；真正「名字在交集中但 Web 分支返回假值」的 16 项 **0/16 解桩**，其中 6 项后端端点已现成可优先修复。登记 013 批次。

### 3.5 刻意不适用（不计缺口）

1. `frontend/wailsjs/` 3 个生成物（Vite alias 已指向 `src/utils/wails-bridge.js`）。
2. 桌面根包 `app.go` 6 个 MASS Wails 载体方法（Web 用 REST/SSE 等价物，已落地）。
3. 设备绑定 `GetMachineId` / `CheckDeviceBinding`（012 P0-B 已改明确 no-op）。
4. 9 项桌面专用 App 方法（托盘 / RestartApp / VacuumDatabase / Skill 文件级 CRUD 等）。
5. 广场账号区块（Web JWT 已覆盖）、VIP 赞助码、桌面菜单 `isCustomBuild` 门控。
6. 3 个 `auth_handler.go` 遗留 net/http 死代码（P2 清理，非功能缺口）。
7. plaza 9 项直连端点（Web 走 `POST /plaza/proxy` 统一代理，属架构差异）。
8. 上游 2026.11 发版文档 / README 更新日志。

---

## 4. 逐定时任务 / 后台任务

| 维度 | 上游 `origin/dev` | Web `dev-web` | 判定 |
|---|---|---|---|
| 注册清单 | 21 类 + 1 启动补偿（`app.go:950-1235`） | 10 项常驻/一次性 + 1 SSE 节拍（`scheduler.go`） | 已同步/等价 **6**、部分 **5**、未同步 **8**、刻意不适用 **3** |
| 本轮新增 | **0**（`app.go` 仅 +64 行 MASS 方法，未动 cron） | **0** | ✅ 本轮零缺口 |
| 白名单 ↔ 执行器 | 上游无白名单、执行器 11 case | 12 ↔ 12 **双向差集 0**（014 `d0fee3d` 已修） | ✅ |
| 历史未同步 8 项 | 含历史数据清理 `cleanHistoricalData()` 下沉、`catchUpRecommendBacktest` 启动补偿、监控类 4 项 | — | ❌ 014 / v2 |
| MASS 扫描 / 回测 | 进程内单例，非 cron（由用户点击触发） | ✅ 本批落地 6 端点 + 5 类 SSE 事件 | ✅ |

> 约束：后台回调统一走 `broadcastScanEvent`（内部 `BroadcastEvent`），**未使用** `runtime.EventsEmit`（Wails v2 在 ctx 非法时 `os.Exit(1)`）。

---

## 5. 数据层 / DB schema / 依赖

| 项 | 上游本轮 | Web 实施后 | 判定 |
|---|---|---|---|
| 新增 Go 文件 | `mass_zone_scanner.go`(491) / `mass_backtest.go`(632) | ✅ 整取，编译通过 | ✅ |
| 依赖符号 | `GetKLineData` / `GetAllStockList` / `NewTdxKLineApi` / `okxMassIndex` / `okxMassAdaptiveThresholds` / `okxMassQuantileValue` | 本地全部已存在（实测） | ✅ 无需升级 go.mod |
| K 线 3 数据源分页 | `IsNumberStr` / sina `end` / tdx `GetKLineDataBefore` 等 6 函数 | ✅ 3/3 已同步（保留 sina 海外指数兜底） | ✅ |
| `market_signal_scanner.go` | `Boards` 字段 + 板块过滤 + 只扫 A 股个股 | ✅ 已按 hunk 合并（保留 016 +102 行 ring buffer） | ✅ |
| 新表 / 新列 | **0 / 0** | Web 无需补 Migrate | ✅ |
| `go.mod` / `go.sum` | 12 项依赖升级（eino / sqlite / gotdx 等） | ⊘ 刻意不升级 | v2（`modernc.org/sqlite` 跨版本需全量 DB 回归） |

---

## 6. 历史欠账逐批复核（有没有真的闭环）

| 批次 | 欠账 | 复核结果 | 证据 |
|---|---|---|---|
| 012 | P0-A 9 项 bridge 断链 | ✅ **9/9 闭环** | `wails-bridge.js:3096-3159` 同名导出齐全 |
| 012 | P0-B 2 项悬空路由 | ✅ **2/2 闭环** | `GetMachineId:3073` / `CheckDeviceBinding:3078` 明确 no-op |
| 012 | 6 项 P0（about / Bitget / Polymarket / enableContracts / 政策新闻 / CronTask seed） | ✅ **6/6 闭环** | `router.js:41`、`WebLayout.vue:303` 等 |
| 012b | 市场快讯两代分叉（方案 A 增量叠加）+ 7 个 API | ✅ **闭环**，本批回归保留 | `MarketOverview.vue` + 7 个 bridge 导出仍在 |
| 012b | 快讯数据链路 3 项（60s 节流 / TradingView 外媒采集 / 三事件 SSE） | ❌ **仍未闭环** | 013 |
| 013 | P1 32 项端点级缺口 | ⚠️ **7/32 闭环，25 仍缺** | §3.3 逐项 |
| 013 | 16 项业务型假 stub | ⚠️ **0/16 解桩** | §3.4 |
| 013 | 7 条 404 死调用 | ✅ **本批 7/7 处置**（去静默吞错） | `wails-bridge.js:3008-3046` |
| 014 | K 线 5 原语 / 11 指标 / `stock.vue` / `settings.vue` 飞书 / 监控定时 4 项 | ❌ **未闭环** | §2.4 |
| 014 二轮 | GAP-03 迁移跨引擎 / GAP-06 文件型存储 / `tool_daily_operation_plan.go` 写路径归属 | ❌ 未闭环 | P2 移交 |
| 015 | 晨报「查看当日个股操作计划」两拍式 → 独立路由 | ✅ 闭环 | — |
| 016 / 016b | 扫描结果回放 + 2.5s 状态轮询兜底 | ✅ **闭环且本批回归保留** | `GetMarketSignalScanHits` / `pollStatus` 未动 |

---

## 7. 「还没有同步到」的完整清单（用户最关心的部分）

| # | 未同步项 | 数量 | 严重度 | 去向 | 为什么本批不做 |
|---|---|---|---|---|---|
| 1 | 端点级真缺口（TDX 6 / 行业 4 / 知识库 4 / 复盘 3 / Agent 反馈 2 / 回测画像 2 / 币安 2 / 期货龙虎 2） | 25 | P1 | **013 批次** | 属历史欠账、非本轮上游新增；逐项需设计 handler 语义，与 4517 行同步叠加回归面过大 |
| 2 | 业务型假 stub（Web 分支返回假值） | 16 | P1 | **013 批次** | 需逐项判定真实后端能力；其中 6 项端点现成可优先 |
| 3 | K 线 5 原语 + 11 指标开关 + 侧边栏重排 | 1 组 | P1 | **014 批次** | 两代分叉大改，禁止整取上游图表组件 |
| 4 | `stock.vue` ~1100 行、`settings.vue` 飞书机器人、`ai-config-manager` 自定义 Header | 3 组 | P1 | **014 批次** | 需先确认 Web 后端对应接口齐备 |
| 5 | 监控类定时任务 8 项（含历史数据清理、启动补偿） | 8 | P1 | **014 / v2** | 删除型操作需独立评审；`cleanHistoricalData()` 需下沉到 `backend/data` |
| 6 | 快讯数据链路 3 项（60s 节流 / 外媒后台采集 / 三事件 SSE） | 3 | P2 | **013 批次** | 会新增后台外网请求频次，需用户确认 |
| 7 | `go.mod` 12 项依赖升级 | 12 | P2 | **v2 独立批次** | `modernc.org/sqlite` 跨版本需全量 DB 回归；MASS 实测不依赖新版 |
| 8 | `StockLightweightKlineChart.vue` 6 行「标题跟随十字线价格」 | 1 | P3 | v2 | 与分页链路无关，单独 hunk 成本高于收益 |
| 9 | 顶部 Tab 未覆盖的 11 个 research 子页入口 + `skillsPlaza` 无 Tab | 覆盖缺口（非 bug） | P2 | 前端优化批次 | 已有内部 Tab 可达，不影响能力 |
| 10 | 10 项前端零引用端点 / 3 个死代码 handler | 13 | P2 | 清理批次 | 非功能缺口 |
| 11 | MASS 进度 SSE 全局广播不按用户归属 | 1 | 已知边界 | 落库方案 B | 与 016 同源；进度属公共行情数据，端点已 `globalAdmin` 限流；per-user 改造会动 004/010/016 事件总线 |
| 12 | MASS 结果跨重启持久化 | 1 | 已知边界 | 方案 B 落库 | 与 016 方案 C 边界一致（进程内内存） |

---

## 8. 刻意不适用清单（不计缺口）

桌面根包 15 个 go 文件、`frontend/wailsjs/` 生成物、`App.vue` 桌面菜单 / RestartApp / `isCustomBuild` 门控、24 个 Go 未导出方法、8 个桌面专用方法、广场账号区块（Web JWT 已覆盖）、赞助码 VIP、Web 独享 13 组件与 10 路由、上游 `agent-chat_bk.vue` 备份、上游 2026.11 发版文档。

---

## 9. 审计方法与误报排除

- **三方比对**：`git diff c26304f origin/dev` 与 `git diff c26304f HEAD` 并列，区分「上游新增未同步」与「共同祖原有、Web 主动精简」；双分支分叉不能用提交数判覆盖（上游独有 67 / Web 独有 333）。
- **方向陷阱**：`git diff --name-status HEAD origin/dev` 中 `D` = **Web 独享**（不是上游删除），`A` = 上游有本地无。
- **四层集合差**：`internal/handlers` → `server.go` 路由 → `wails-bridge.js` 导出 → 组件调用，任一层缺失即能力不可达。本批实施后对 6 个 MASS 端点逐项复跑，四层各 1:1。
- **子代理结论二次实测**：6 项复核（V1~V6），其中 V6 发现 `devflow init` 残留 014 门控造成 017 假 PASS，已备份清零；V1 发现 `formatYmd*` 悬空引用这一既有缺陷并纳入本批修复。
- **已排除误报**：`researchIndex.vue` 每日操作计划/知识库管理（升为一级 Tab）、`kline-analysis.vue` 拼音搜索（Web 独立实现）、`market.vue` 永续（等价 `AllContracts.vue`）、`*Panel.vue` import 差异（Vite alias）、所有 `D` 行文件。
- **负向验证**：见 `05-test-report.md`（人为破坏权限分级 / 断 SSE / 不补 `formatYmd*` 必须 FAIL）。

---

> 明细文件：`audit-A-frontend.md`(278 行) / `audit-B-api-wiring.md`(363 行) / `audit-C-scheduler-data.md`(370 行) / `audit-D-new-commits.md`。
