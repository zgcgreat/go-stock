# 019 · 收敛 017 §7 剩余「刻意不接线」17 项：先做用户隔离变体再接线（2026-11-13）

> 基线：`HEAD=d915caf`（018 已提交）/ `origin/dev=dbdf8e7`
> 范围：018 §1.2 刻意不接线的 17 项。本批只接**安全子集**（用户私有读/写带隔离变体 + 全局只读主数据），其余 11 项继续刻意不接线并细化理由。
> 本文件先于代码。设计未确认的项一律不落地。

---

## 0. 铁律复述

- **用户隔离**：`userID=0` 桌面不过滤；`userID>0` Web 过滤。B 类私有数据一律 `getUserID(c)`，不采信 body。
- **宁可少接**：跨用户全表读写 / 删除型破坏性操作，不 silent 接上（铁律 3、014 二轮）。
- 不移植桌面根包；不改 `frontend/wailsjs/`；无 DB/表/列变更；无 `go.mod` 变更。

---

## 1. 本批落地（6 项，全部带隔离变体）

| bridge 符号 | 端点 | 隔离变体（新增于 data/agent 层） | 隔离要点 |
|---|---|---|---|
| `GetAllStockInfoById`(stub) | `GET /stocks/all-info/:id` | 复用现有 `StockDataApi.GetAllStockInfoById(id)` | `AllStockInfo` **无 user_id**（全局主数据），属公共只读；挂 `protected` 不挂 public |
| `GetTradingRecordById`(stub) | `GET /stocks/trading-record/:id` | 新增 `StockDataApi.GetTradingRecordByIdForUser(id, userID)` | `TradingRecord` 有 `user_id`；`ApplyUserFilter` 限本用户 |
| `InitializeGroupSort`(stub) | `POST /groups/initialize-sort` | 新增 `StockGroupApi.InitializeGroupSortForUser(userID)` | `Group` 有 `user_id`；只重排本用户分组 |
| `ClearAgentFeedback`(新导出) | `POST /user-profile/feedback/clear` | 新增 `AgentFeedbackApi.ClearFeedbackForUser(userID)` | 只清空本用户反馈，替代跨用户全表 `ClearFeedback()` |
| `DeleteAgentFeedback`(新导出) | `DELETE /user-profile/feedback/:id` | 新增 `AgentFeedbackApi.DeleteFeedbackForUser(id, userID)` | `Where("user_id = ? AND id = ?")` 防越权 |
| `GetPromptTemplateBacktestStats`(新导出) | `GET /agent/prompt-backtest/stats?periodDays=` | 新增 `RecommendBacktestApi.TemplateBacktestStatsForUser(periodDays, userID)` | `AiRecommendBacktest` 有 `user_id`；限本用户，替代无过滤 `TemplateBacktestStats` |

> `userID==0` 时变体退化为桌面语义（与原始方法等价），保证桌面端行为不变。

---

## 2. 本批仍刻意不接线（11 项，细化去向）

| # | 符号 | 不接理由 | 去向 |
|---|---|---|---|
| 1-4 | `BuildKBGraph`/`GetKBGraph`/`GetKBGraphBuildStatus`/`DeleteKBGraph` | 异步长任务 + 进程内全局 `kbGraphBuildStatuses` map，跨用户串状态；图谱落盘路径未按用户隔离 | 需 `UserRootDir` 归属化 + 任务按 user 键，独立批次 |
| 5-9 | `AddAllStockInfo`/`BatchDeleteAllStockInfo`/`DeleteAllStockInfo`/`DeleteStockChangeHistory`/`CheckStockBaseInfo` | 删除型 / 全量基础信息写入，部分含外部 HTTP + 全表 `Delete("1=1")` 重建；需管理员 + 审计 | 删除型操作独立评审批次 |
| 10 | `SetStockAICron` | 桌面用 `a.cron`；Web 是 `scheduler.go` 另一套注册，需调度器适配 | 014 定时任务批次 |
| 11 | `ExportConfig` | 全局配置导出含敏感字段，桌面用 `runtime.SaveFileDialog`；需 `ToPublicSettingConfig` 脱敏 + Blob | 脱敏导出批次 |

---

## 3. 三层接线

- **data/agent 层**：4 个新隔离变体（见 §1）。
- **handler**：新增 `internal/handlers/isolation_api_wiring_handler.go`（6 handler，复用 018 的 `wiringOK/wiringBad` 与 `getUserID`）。
- **route**：`server.go` `protected` 组 6 条。
- **bridge**：3 个 stub 改真实 REST（Web 分支）；3 个新导出（Clear/Delete AgentFeedback、PromptTemplateBacktestStats）。
- 全部 `protected`，不挂 `public`/`admin`。

## 4. 验证

1. 静态守卫：6 端点四层齐全 + 4 个隔离变体存在 + 6 处 `getUserID(c)` 赋值点 + 11 项未漏接。
2. 负向：① 任一处 `getUserID(c)` 改 0 → FAIL；② 删一条路由 → FAIL；③ 删一个 bridge 导出 → FAIL；④ 某 Web 分支改回 `Promise.resolve(...)` → FAIL；⑤ 某端点误挂 `public` → FAIL。
3. `go build ./web/` 0；`gofmt` 干净；`vite build` 重建 dist。
4. 实机：登录取 token → curl 6 端点（含 3 个写操作）→ 200 + `code:0`；无 token → 401。
5. 回归：018 的 26 端点、016/017 功能不被破坏。
