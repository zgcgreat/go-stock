# 018 归档报告 · 历史欠账端点接线（Strict 全量）

> 上游：无新增提交（沿用 `origin/dev@dbdf8e7`）。本轮不移植上游，只收敛 017 对齐矩阵 §7 第 1、2 项欠账。
> 设计优先：`00-design.md` 先于代码；设计未确认的项一律不落地。

## 0. 一句话结论

017 矩阵 §7 登记「25 项端点级真缺口 + 2 项部分覆盖 + 16 个业务型假 stub = 43 个符号」。本轮**复核纠偏后发现 25/25 底层能力其实都在库**（旧审计按同名函数 grep 漏判了方法名不同的等价实现），于是本质变成**纯三层接线**。最终**落地 26 项、刻意不落地 17 项**，守卫 26/26 三层齐全、负向验证 5/5 检出、构建与实机抽样通过。

## 1. 复核纠偏（两条旧结论被推翻）

| 旧结论（017 audit-B） | 实测 | 处置 |
|---|---|---|
| 「25 项真缺口中 TDX 6 / 行业 4 / 知识库 4 需补后端能力」 | **错**。逐符号对照上游 `app.go`/`app_common.go` 方法体，再在本地 `backend/data\|agent` 查被调函数：**25/25 底层能力全在库**（含 Binance `binance_futures_api.go`、Agent 反馈 `agent_feedback_api.go`、回测统计 `template_backtest.go`、知识图谱 `knowledge_graph.go`、TDX 分页 `tdx_kline_api.go`、行业/龙虎榜/期货席位/政策新闻均有对应 API） | 25 项全为纯三层接线，无需新写业务逻辑 |
| 「最便宜的 6 项假 stub 仅改 bridge Web 分支」 | **过于乐观**。逐个核对上游语义：`InitializeGroupSort()` 无参但现有端点是 `PUT /groups/:id/sort`（需 id）；`GetAllStockInfoById(id)` 对应分页列表而非单条；`GetLatestTradingDay/IsTradingDay` 逻辑在桌面根包 `app_common.go`，Web 无对应端点 | 仅 6 项可改 bridge 现有分支（其中 3 项仍需新增端点）；其余分类处置 |

## 2. 三分类结果

### 2.1 本批落地（26 项）

- **A 类 · 公共行情数据（15 项）**：不按 userID 过滤（项目铁律），零隔离风险。行业板块/详情/K线/实时头、龙虎榜席位、期货会员持仓、政策要闻、Binance 多空比/持仓历史、TDX 历史分时/逐笔/所属板块/分页/刷新。
- **B 类 · 用户私有数据（6 项，必须 `getUserID(c)`）**：`GetLatestDailyReview` / `GetLatestMorningStrategy` / `GetUserProfileSnapshot`（必须用 `GetUserProfileSnapshotByUserID`，禁传 0）/ `SetTradingPrice` / `AddPrompt` / `DelPrompt`。body 中的 `userId` 一律不采信。
- **C 类 · 现有端点复用 / 确定性移植（5 项）**：概念资金流序列（2 个新端点，语义不同于现有 `...ByDate`）、`GetStockCommonKLine`、`GetLatestTradingDay`（移植 `app_common.go` 逻辑，复用 `data.IsTradingDay`）、`IsTradingDay`。

### 2.2 三层接线落点

```
backend/data | backend/agent  (既有能力，零新增业务)
        │
internal/handlers/legacy_api_wiring_handler.go  (新增单文件，26 handler)
        │
internal/webserver/server.go  protected 组新增 26 条路由
        │
frontend/src/services/wails-bridge.js  新增 20 个同名导出 + 改写 6 个 stub 的 Web 分支
```

- 全部挂 `protected`（登录即可）；不挂 `public`（含外部行情 API，避免未认证打外网）；不挂 `admin`（均为个人/公共读，写操作仅 3 项且已按 userID 归属）。
- 响应 `gin.H{"code":0,"message":"success","data":...}`；参数错误 `code:-1`+400。bridge 统一 `.then(extractApiData)` 或 `.then(res=>res.data?.message||...)`。

### 2.3 刻意不落地（17 项，逐项给理由 → 设计 §1.2）

跨用户全表删除 / 无 user_id 过滤 / 异步任务跨用户状态 / 删除型破坏性操作 → 共 17 项。`ClearAgentFeedback`、`DeleteAgentFeedback`、`BuildKBGraph`/`GetKBGraph`/`GetKBGraphBuildStatus`/`DeleteKBGraph`、`GetPromptTemplateBacktestStats`、`SetStockAICron`、`InitializeGroupSort`、`ExportConfig`、`CheckStockBaseInfo`、`AddAllStockInfo`/`BatchDeleteAllStockInfo`/`DeleteAllStockInfo`/`DeleteStockChangeHistory`、`GetAllStockInfoById`、`GetTradingRecordById`。**原则：宁可少接，不可把跨用户读写 silent 接上**（铁律 3、014 二轮教训）。

## 3. 验证

| 项目 | 结果 |
|---|---|
| `go build ./web/` 退出码 | 0 |
| `gofmt -l legacy_api_wiring_handler.go` | 无输出（格式合格） |
| 静态守卫 `C:/tmp/018_guard.py`（26 落地 + 17 不接线 + 6 项 getUserID(c) + 6 项 stub 真接线） | ✅ 全部通过 |
| 负向验证 `C:/tmp/018_negcheck.py`（5 组人为破坏：①getUserID→0 ②删路由 ③删导出 ④stub 改回假值 ⑤refresh 误挂 public） | ✅ 5/5 正确 FAIL + 恢复后 PASS |
| `vite build`（frontend）→ dist 交换 | ✅ 主 chunk `index-CvACu69c.js`（017 为 `7jU09_pj.js`） |
| 017 回归（6 MASS 端点 / 016 hits 回放 / 016b 轮询 / 014 隔离） | git diff 复核未触动相关文件 |
| 实机抽样（8081 临时实例，注册用户登录取 token） | ✅ 6/6 端点带 token 返回 `code:0`；无 token → 401 |
| 异常码/异常输入鲁棒性 | ✅ `common-kline?stockCode=abc` 不再 panic，服务存活（health 200） |

> 守卫自身也经历审查：初版 3 处误报（子串命中既有 `/stocks/all-info/list`、`/agent/backtest/stats`，以及注释里的 `app.go`）已收敛为精确检查（只查「17 符号是否被真接线」「26 路由是否挂 protected」）。详见 `00-design.md §3`。

## 4. 对 017 矩阵 §7 的消解

| 017 §7 项 | 018 处置 |
|---|---|
| 25 项 P1 端点缺口 | **25/25 已闭环**（纯三层接线；旧「需补后端」结论为假） |
| 2 项部分覆盖 | **2/2 已闭环**（`GetConceptFundFlowList`/`GetConceptFundFlowTopList` 新增时间序列端点） |
| 16 个业务型假 stub | **6 个解桩真接线**（`SetTradingPrice`/`AddPrompt`/`DelPrompt`/`GetStockCommonKLine`/`GetLatestTradingDay`/`IsTradingDay`）；其余 10 个仍按 §2.3 刻意不接 |
| 014 组件级大改 / 监控定时 8 项 / go.mod 12 升级 / MASS 边界 / research 子页 | **未触及**，仍属后续批次欠账 |

## 5. 提交范围（精确清单，无 `git add -A`、无 `git stash`）

- 代码：`internal/handlers/legacy_api_wiring_handler.go`（新）、`internal/webserver/server.go`、`frontend/src/services/wails-bridge.js`
- 稳定性修复（实机抽样发现）：`backend/data/stock_data_api.go` 的 `GetCommonKLineData` 已是既有函数，但存在不安全类型断言 —— 传入裸代码（如 `600000`）时腾讯接口返回 `data` 为 list，导致 `res["data"].(map)` panic（HTTP 500）。本次改为：① 入参归一化为腾讯 `sh/sz/bj+6位` 格式；② 全部类型断言改逗号-ok 防 panic。桌面端同样受益（此前因恒传前缀码未触发）。
- 流程产物：`.devflow/018-legacy-api-wiring-2026-11-13/00-design.md`、本归档
- 不改动：桌面根包 `app.go`/`app_common.go`、`frontend/wailsjs/` 生成物；无 DB 表/列变更、无 `go.mod` 变更
- 未纳入：工作区其余 80+ 项与本批无关的既有未提交改动

## 6. 下一步建议

1. §2.3 的 17 项需先做「用户隔离变体」再接（如 `ClearFeedbackForUser`、`TemplateBacktestStatsForUser`、`GetTradingRecordById(userID)`），不可直接照搬桌面无 userID 调用。
2. 016 §7 剩余欠账（014 组件级大改、监控定时 8 项、MASS SSE 用户归属与跨重启持久化、go.mod 升级）仍是独立大块，建议单独排期。
