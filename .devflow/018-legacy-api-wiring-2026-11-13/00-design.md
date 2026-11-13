# 018 · 历史欠账端点接线：详细设计（2026-11-13）

> 基线：`HEAD=a4894e8`（017 已提交）/ `origin/dev=dbdf8e7`
> 范围：017 对齐矩阵 §7 第 1、2 项 —— 25 项端点级真缺口 + 2 项部分覆盖 + 16 个业务型假 stub，共 **43 个符号**。
> 本文件先于代码。设计未确认的项一律不落地。

---

## 0. 复核结论（先纠正两条旧结论）

| 旧结论 | 实测 | 处置 |
|---|---|---|
| 017 audit-B：「25 项真缺口中 TDX 6 / 行业 4 / 知识库 4 需补后端能力」 | **错**。按同名 `func <Symbol>(` grep 漏判了**方法名不同的等价实现**。逐个对照上游 `app.go` / `app_common.go` 的方法体，再在本地 `backend/data|agent` 查被调用函数：**25/25 底层能力全部在库**，含 Binance（`binance_futures_api.go`）、Agent 反馈（`agent_feedback_api.go`）、回测统计（`template_backtest.go`）、知识图谱（`knowledge_graph.go`）、TDX 分页（`tdx_kline_api.go`） | 25 项**全部是纯三层接线**，不需要新写业务逻辑；但不能直接照搬桌面 app.go，见 §2 隔离分析 |
| 017 audit-B §6：「最便宜的 6 项假 stub，端点全在，仅改 bridge Web 分支」 | **过于乐观**。逐个核对上游语义后：`InitializeGroupSort()` 无参、现有端点是 `PUT /groups/:id/sort`（需要 id）；`GetAllStockInfoById(id)` 对应的是分页列表端点而非单条；`GetLatestTradingDay/IsTradingDay` 逻辑在桌面根包 `app_common.go`，Web 无对应端点 | 只有 6 项可改 bridge 现有分支（且其中 3 项必须新增端点）；其余按 §3 分类处置 |

**当前 HEAD 集合差复跑**：上游 `App.js` 414 exports → 本地 bridge 392 exports → `A−B = 42`；6 个 MASS 已闭环；25 项 P1 **25/25 仍缺**、2 项部分覆盖 **2/2 仍缺**、16 个假 stub **16/16 仍是假值**。无漂移。

---

## 1. 43 个符号的三分类

### 1.1 本批落地（26 项）

**A 类 · 公共行情数据，不按 userID 过滤（15 项）** —— 项目铁律「公共数据不按 userID 过滤」，零隔离风险。

| bridge 符号 | 新端点 | 底层调用 |
|---|---|---|
| `GetAllIndustryPlates` | `GET /market/industry-plates` | `data.NewMarketNewsApi().GetAllIndustryPlates()` |
| `IndustryDetail` | `GET /market/industry-detail?code=` | `...IndustryDetail(industryCode)` |
| `IndustryKLine` | `GET /market/industry-kline?code=` | `...IndustryKLine(plateCode)` |
| `IndustryRealHead` | `GET /market/industry-real-head?code=` | `...IndustryRealHead(plateCode)` |
| `GetLhbSeatDetail` | `GET /market/lhb-seat-detail?stockCode=&date=` | `data.NewLhbSeatApi().GetLhbSeatDetail(stockCode, date)` |
| `GetFuturesMemberRank` | `GET /market/futures-member-rank?variety=&tradeDate=` | `data.NewFuturesPositionApi().GetFuturesMemberRank(variety, tradeDate)` |
| `GetKeyDeptPolicyNews` | `GET /news/policy/key-dept?limit=` | `data.NewPolicyNewsApi().GetKeyDeptPolicyNews(limit)` |
| `GetBinanceLongShortRatio` | `GET /contracts/binance/long-short-ratio` | 按 `ratioType` 分派 `GetLongShortAccountRatio` / `GetTopLongShortPositionRatio` / `GetTakerLongShortRatio` |
| `GetBinanceOpenInterestHist` | `GET /contracts/binance/open-interest-hist` | `...GetOpenInterestHist(symbol, period, limit)` |
| `GetHistoryTdxMinuteTimeData` | `GET /tdx/history-minute` | `data.NewTdxKLineApi().GetHistoryMinuteTimeDataAuto(stockCode, tradeDate)` |
| `GetHistoryTdxTransactionData` | `GET /tdx/history-transactions` | `...GetHistoryTransactionDataAuto(stockCode, tradeDate, false)` |
| `GetTdxSymbolBelongBoard` | `GET /tdx/symbol-boards` | `...GetMACSymbolBelongBoard(stockCode)` |
| `GetTdxTransactionData` | `GET /tdx/transactions-page` | `...GetTransactionDataAuto(stockCode, start, count)` |
| `RefreshAllTdxTransactionData` | `POST /tdx/refresh-all-transactions` | `...GetAllTransactionDataAuto(stockCode, true)` |
| `RefreshHistoryTdxTransactionData` | `POST /tdx/refresh-history-transactions` | `...GetHistoryTransactionDataAuto(stockCode, tradeDate, true)` |

**B 类 · 用户私有数据，底层已有显式 userID 变体（3 项 + 3 个 stub = 6 项）**

| bridge 符号 | 新端点 | 隔离要点 |
|---|---|---|
| `GetLatestDailyReview` | `GET /agent/latest-daily-review` | `agent.NewDailyReviewApi().GetLatestDailyReview(getUserID(c))`，**禁止传 0**（铁律 3） |
| `GetLatestMorningStrategy` | `GET /agent/latest-morning-strategy` | `...GetLatestMorningStrategy(getUserID(c))` |
| `GetUserProfileSnapshot` | `GET /agent/user-profile-snapshot` | 必须用 `GetUserProfileSnapshotByUserID(getUserID(c))`；无参版 `GetUserProfileSnapshot()` 内部固定传 0 |
| `SetTradingPrice`（stub） | `POST /stocks/trading-price` | `StockDataApi.SetTradingPrice(..., userID)` 末位传 `getUserID(c)` |
| `AddPrompt`（stub） | `POST /prompts/legacy-add` | `PromptTemplateApi.AddPrompt(template, userID)`；不从 body 取 userId |
| `DelPrompt`（stub） | `POST /prompts/legacy-del` | `PromptTemplateApi.DelPrompt(id, userID)` |

> 桌面 `app.go` 这几个方法不带 userID（桌面恒 0）。Web handler **一律不照抄桌面调用**，必须走 `getUserID(c)`。
> 负向验证点：人为把 `getUserID(c)` 改成字面量 `0`，守卫必须 FAIL。

**C 类 · 现有端点可复用 / 可确定性移植（5 项）**

| bridge 符号 | 新端点 | 说明 |
|---|---|---|
| `GetConceptFundFlowList` | `GET /market/concept-fund-flow/series?code=&limit=` | 上游语义是 `GetConceptFundFlowList(code, limit)`（时间序列），**不是**现有 `...ByDate(code,date)`。新增端点，不改现有 2 条 |
| `GetConceptFundFlowTopList` | `GET /market/concept-fund-flow/top-series?topN=` | 上游语义 `GetConceptFundFlowTopList(topN)`，同上 |
| `GetStockCommonKLine`（stub） | `GET /stocks/common-kline?stockCode=&days=` | `StockDataApi.GetCommonKLineData(code,"day",days)`；`stockName` 上游未使用，忽略 |
| `GetLatestTradingDay`（stub） | `GET /market/latest-trading-day` | 移植 `app_common.go` 逻辑，用 `data.IsTradingDay(time.Time)` + `Asia/Shanghai`；不引入桌面根包依赖 |
| `IsTradingDay`（stub） | `GET /market/is-trading-day?date=` | 同上，`time.ParseInLocation("2006-01-02", date, loc)` |

### 1.2 本批刻意不落地（17 项，逐项给理由）

| # | 符号 | 不落地原因 | 去向 |
|---|---|---|---|
| 1 | `ClearAgentFeedback` | `AgentFeedbackApi.ClearFeedback()` 是 `Where("1 = 1").Delete()`，**跨用户全表删除**；Web 暴露 = 任意登录用户可清空所有人的反馈 | 需先加 `ClearFeedbackForUser(userID)`，独立评审 |
| 2 | `DeleteAgentFeedback` | `DeleteFeedback(id)` 仅按 id 删、**不校验 user_id** → 越权删除 | 同上 |
| 3 | `BuildKBGraph` | 异步长任务 + 进程内全局 `kbGraphBuildStatuses` map，Web 多用户会串状态；且图谱落盘路径未按用户隔离 | 需 `UserRootDir` 归属化 + 任务按用户键 |
| 4-6 | `GetKBGraph` / `GetKBGraphBuildStatus` / `DeleteKBGraph` | 同 3，读/删同样跨用户 | 同上 |
| 7 | `GetPromptTemplateBacktestStats` | `TemplateBacktestStats(periodDays)` 查 `AiRecommendBacktest` **无 user_id 过滤**（014 迁移已给该表加列）→ 跨用户统计泄漏 | 需 `TemplateBacktestStatsForUser(periodDays, userID)` |
| 8 | `SetStockAICron` | 桌面用 `a.cron` 实例；Web 是 `internal/webserver/scheduler.go` 另一套注册，且本地 `StockDataApi.SetStockAICron` 已带 userID，需要专门的调度器适配 | 014 定时任务批次 |
| 9 | `InitializeGroupSort` | `StockGroupApi.InitializeGroupSort()` 无 userID，分组表 014 已加 user_id → 会重置所有用户的排序 | 需先做用户过滤变体 |
| 10 | `ExportConfig` | `SettingsApi.Export()` 是全局配置导出（含敏感字段），Web 应按用户 + 脱敏投影，且桌面用 `runtime.SaveFileDialog` | 需走 `ToPublicSettingConfig` 脱敏 + Blob |
| 11 | `CheckStockBaseInfo` | 上游会**外部 HTTP 拉取** + `Where("1=1").Delete(&StockBasic{})` 全表删除再重建，破坏性 + 外网频次 | 删除型操作独立评审 |
| 12-15 | `AddAllStockInfo` / `BatchDeleteAllStockInfo` / `DeleteAllStockInfo` / `DeleteStockChangeHistory` | 删除型 / 全量基础信息写入，需管理员 + 审计；`DeleteOldData(days)` 亦无用户作用域 | 删除型操作独立评审 |
| 16 | `GetAllStockInfoById` | 单条查询，但需先确认 `AllStockInfo` 是否用户私有；现有列表端点走分页 | 低优先，随 #12 一起 |
| 17 | `GetTradingRecordById` | 交易记录属用户私有，`GetTradingRecordById(id)` 不带 userID | 需按 `getUserID(c)` 过滤的变体 |

> **原则**：宁可少接，不可把「跨用户读写」 silently 接上（铁律 3、014 二轮教训）。

---

## 2. 架构与约束

- **三层接线模板**（沿用 017）：`internal/handlers/legacy_api_wiring_handler.go`（新增单文件）→ `internal/webserver/server.go` `protected` 组新增 26 条路由 → `frontend/src/services/wails-bridge.js` 新增 20 个同名导出 + 改写 6 个 stub 的 Web 分支。
- **权限**：全部挂 `protected`（登录即可）。**不挂 `public`**（含外部行情 API 调用，避免未认证打外网）；**不挂 `admin`**（都是个人/公共读，写操作仅 `SetTradingPrice`/`AddPrompt`/`DelPrompt` 且已按 userID 归属）。
- **响应格式**：`gin.H{"code":0,"message":"success","data":...}`；参数错误 `code:-1` + 400。bridge 统一 `.then(extractApiData)` 或 `.then(res => res.data?.message || ...)`，按上游返回类型对齐。
- **用户隔离**：B 类 6 项**必须** `getUserID(c)`；A/C 类公共数据不按 userID 过滤（铁律）。body 里出现 `userId` 一律忽略，不采信客户端。
- **禁改**：桌面根包 `app.go`/`app_common.go`、`frontend/wailsjs/` 生成物。
- **无 DB / 无依赖变更**：不新增表、不新增列、不改 `go.mod`。
- **外部请求**：Binance / TDX / 东财等调用沿用现有 `data` 层实现，不新增请求频次；`refresh*` 两项是上游既有「跳过缓存重拉」语义，挂 `protected` 但由前端显式触发。

## 3. 验证策略

1. **静态守卫**（`C:/tmp/018_guard.py`）：43 符号状态表 + 四层集合差（handler 函数 / server.go 路由 / bridge 导出 / Web 分支真实 HTTP）+ 6 项 `getUserID(c)` 赋值点 + 无桌面根包/生成物改动。
2. **负向验证**（`C:/tmp/018_negcheck.py`）：至少 5 组人为破坏必须 FAIL —— ① B 类 `getUserID(c)` 改 0；② 删一条路由；③ 删一个 bridge 导出；④ 把某个 Web 分支改回 `Promise.resolve(...)`；⑤ 把 6 个 `refresh*` 端点挂到 `public`。
3. `go build ./web/` 退出码 0；`go vet` 关键包；`vite build` 重建 `frontend/dist`（Web serve 磁盘目录，必须重建）。
4. 实机：`POST /api/v1/auth/login` 取顶层 `token` → curl 抽样 6 个新端点（含 1 个 B 类写操作）→ 200 且 `code:0`；未带 token → 401。
5. 回归：017 的 6 个 MASS 端点、016 的 hits 回放 / 016b 轮询、014 隔离不被破坏（`git diff` 逐文件复核）。

## 4. 交付与欠账

- 落地后 `A−B` 应从 **42 → 22**（20 个新导出）；16 个假 stub 从 **16 → 10**。
- 剩余 17 项在 §1.2 逐项登记，写入 `.workbuddy/memory/MEMORY.md` 待办欠账。
- 提交按精确清单 `git add --`，不用 `git add -A`、不用 `git stash`。
