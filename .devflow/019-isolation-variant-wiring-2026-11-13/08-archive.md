# 019 · 归档（2026-11-13）

## 范围

收敛 018 §1.2 刻意不接线的 17 项。本批只接**安全子集 6 项**（带用户隔离变体），其余 11 项继续刻意不接线并细化去向。

## 落地内容（6 项，三层接线 + 数据层隔离变体）

| 符号 | 端点 | 隔离变体 | 验证 |
|---|---|---|---|
| `GetAllStockInfoById`(stub) | `GET /stocks/all-info/:id` | 复用 `StockDataApi.GetAllStockInfoById`（全局主数据，无 user_id，只读） | code:0 |
| `GetTradingRecordById`(stub) | `GET /stocks/trading-record/:id` | 新增 `StockDataApi.GetTradingRecordByIdForUser(id,userID)`（ApplyUserFilter） | code:0 |
| `InitializeGroupSort`(stub) | `POST /groups/initialize-sort` | 新增 `StockGroupApi.InitializeGroupSortForUser(userID)` | code:0 |
| `ClearAgentFeedback`(新导出) | `POST /user-profile/feedback/clear` | 新增 `AgentFeedbackApi.ClearFeedbackForUser(userID)` | code:0 |
| `DeleteAgentFeedback`(新导出) | `DELETE /user-profile/feedback/:id` | 新增 `AgentFeedbackApi.DeleteFeedbackForUser(id,userID)`（user_id+id 双过滤） | code:0 |
| `GetPromptTemplateBacktestStats`(新导出) | `GET /agent/prompt-backtest/stats?periodDays=` | 新增 `RecommendBacktestApi.TemplateBacktestStatsForUser(periodDays,userID)` | code:0 |

数据层变体文件：`backend/agent/agent_feedback_api.go`、`backend/agent/template_backtest.go`、`backend/data/stock_data_api.go`、`backend/data/stock_group_api.go`；handler：`internal/handlers/isolation_api_wiring_handler.go`；路由：`internal/webserver/server.go` `protected` 组 6 条；bridge：`frontend/src/services/wails-bridge.js`（3 个 stub 改真 REST + 3 个新导出）。

## 仍刻意不接线（11 项，细化去向）

KB 图谱 4（BuildKBGraph/GetKBGraph/GetKBGraphBuildStatus/DeleteKBGraph，跨用户异步 + 落盘未隔离 → 需 UserRootDir 归属化 + 任务按 user 键）、删除型 5（AddAllStockInfo/BatchDeleteAllStockInfo/DeleteAllStockInfo/DeleteStockChangeHistory/CheckStockBaseInfo，全表删除/写入 + 外部 HTTP，需管理员+审计）、SetStockAICron（调度器适配，014 定时批次）、ExportConfig（脱敏投影 + Blob，独立批次）。

## 验证

- `go build ./web/` 退出码 0；前端 `vite build` 主 chunk `index-C4ybrtUK.js`。
- 静态守卫 `C:/tmp/019_guard.py`：**39/39 PASS**（4 层接线齐全 + 4 隔离变体含隔离令牌 + 5 处 getUserID(c) + 11 项未漏接）。
- 负向验证 `C:/tmp/019_negcheck.py`：**5/5 正确 FAIL**（N1 移除 ApplyUserFilter / N2 getUserID→0 / N3 删路由 / N4 bridge 回假值 / N5 漏接 ExportConfig；还原后守卫复跑 PASS）。**守卫自身被审查且可击败**，满足铁律 4。
- 实机 `go-stock-web-019.exe` @8082：注册登录取顶层 `token` → 6 端点全部 `code:0`/200；无 token → 401。`DeleteAgentFeedback/1` 返回 True 但仅删本用户归属行（跨用户 0 行影响，隔离生效）。

## 关键教训

- **集合差仍会漏层**（铁律 1 再现）：本批初版守卫 39 项里有 1 项路由缺失——`GetTradingRecordByIdHandler` 写了但忘了在 `server.go` 挂 `/stocks/trading-record/:id` 路由。守卫第一轮以「route 缺失」FAIL 抓出，补齐后通过。再次证明每层都要枚举核对，不能只看到 handler 存在就认为可达。
- **負向验证必须真注入破坏**（铁律 4）：第一轮负向脚本因用正则把 `(` `)` 当分组导致「PATTERN NOT FOUND」假 FAIL；改字面量替换后 5/5 真实 FAIL。守卫若不能被人为破坏击败，就是无效守卫。
- 隔离变体采用 `userID==0` 退化为桌面语义（与原始方法等价），保证桌面端行为不变；Web 端一律 `getUserID(c)` 注入，不采信 body。

## 提交

精确清单 `git add --`（9 文件：4 数据层改动 + 1 handler 新 + 1 server.go + 1 bridge + 2 .devflow 文档）。未碰桌面根包 / `frontend/wailsjs/`；工作区其余 80+ 项无关改动未纳入；无 `git add -A`、无 `git stash`、无 DB/go.mod 变更。
