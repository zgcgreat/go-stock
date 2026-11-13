# TASKS: 017-upstream-web-sync-2026-11-13 — Wave 计划

- **Req ID**: 017-upstream-web-sync-2026-11-13
- **template-version**: `v1.0.0`
- **创建日期**: 2026-11-13
- **关联**: `@.devflow/017-upstream-web-sync-2026-11-13/02-design.md`、`02a-variants.md`

---

<!-- 必填段落清单
1. 执行顺序
2. 任务清单
3. 状态字段说明
4. 阻塞日志
5. Fix 任务（来自 REVIEW / INTEGRATION）
-->

## 执行顺序

```
W1 (MASS 后端整取 + 编译验证)
 ├──► W2 (6 端点三层接线) ──► W3 (MASS 前端组件 + 挂载)
 │
W4 (K线分页 + formatYmd 悬空引用)   ┐
W5 (Agent 流式路由 + 信号历史轮次)  ├──► W7 (矩阵汇总 + 构建 + dist + 实机 + 负向验证)
W6 (7 条 404 去静默吞错)           ┘        │
                                            └──► W8 (三层对抗审查 + 归档 + 精确清单提交)
```

- **Wave 1（并行）**：W1、W4、W5、W6 互不依赖，可同批推进。
- **Wave 2**：W2 依赖 W1 的类型定义；W3 依赖 W2 的 bridge 导出。
- **Wave 3**：W7 汇总并验证；W8 审查归档。
- **拓扑排序（Kahn）**：W1 → W2 → W3 → W7 → W8；W4/W5/W6 → W7。

## 任务清单

| # | Wave | 任务 | 涉及文件（精确清单） | AC | 依赖 | 状态 |
|---|---|---|---|---|---|---|
| T01 | 1 | 整取上游 MASS 后端 2 个新增文件 | `backend/data/mass_zone_scanner.go`(新)、`backend/data/mass_backtest.go`(新) | AC-1 | — | pending |
| T02 | 1 | 验证依赖符号 + `go build -o go-stock-web-017.exe ./web/` 编译 | 无源码改动 | AC-1/5 | T01 | pending |
| T03 | 1 | `kline/time.ts` 补 `formatYmdCompactShanghai` / `formatYmdHmsCompactShanghai`；chart 补 import | `frontend/src/components/kline/time.ts`、`StockLightweightKlineChart.vue` | AC-6 | — | pending |
| T04 | 1 | K 线三数据源分页边界修复（`IsNumberStr` / sina `end` / tdx `GetKLineDataBefore` 等） | `backend/data/eastmoney_kline_api.go`、`sina_kline_api.go`、`tdx_kline_api.go` | AC-5 | T02 | pending |
| T05 | 1 | 图表「加载更早历史」交互定点 hunk（effectiveCode / 竞态守卫） | `frontend/src/components/StockLightweightKlineChart.vue` | AC-6 | T03/T04 | pending |
| T06 | 1 | Agent 流式输出路由 + DeepAgents 自动升级（按 hunk，保留 014 隔离） | `backend/agent/agent.go`、`agent_api.go` | AC-7 | — | pending |
| T07 | 1 | 买卖点信号面板历史轮次回看（8 轮缓存改 `scopedKey()`） | `frontend/src/components/aiRecommendStocksList.vue` | AC-8 | — | pending |
| T08 | 1 | 7 条 404 死调用改明确 no-op + `console.warn`，移除静默吞错 | `frontend/src/services/wails-bridge.js` | AC-9 | — | pending |
| T09 | 2 | 新建 MASS handler（回调注入 → `broadcastScanEvent`） | `internal/handlers/signals_mass_handler.go`(新) | AC-1/2 | T01 | pending |
| T10 | 2 | server.go 注册 6 条路由（写 admin / 读 protected） | `internal/webserver/server.go` | AC-1/2 | T09 | pending |
| T11 | 2 | bridge 补 6 个同名导出（Wails 分支 + Web REST 分支） | `frontend/src/services/wails-bridge.js` | AC-1 | T10 | pending |
| T12 | 2 | 整块移植 2 个 MASS Panel + `useEdgeTriggerDrag.ts`（localStorage 改 `scopedKey()`） | `frontend/src/components/MassZoneScanPanel.vue`(新)、`MassBacktestPanel.vue`(新)、`useEdgeTriggerDrag.ts`(新) | AC-3/4 | T11 | pending |
| T13 | 2 | `SignalMonitorPanel.vue` 定点挂 `massScan` 页签；`FloatingAgentAssistant.vue` 接拖拽 | `frontend/src/components/SignalMonitorPanel.vue`、`FloatingAgentAssistant.vue` | AC-3/4 | T12 | pending |
| T14 | 2 | `MarketSignalScanPanel.vue` 板块细分 / 导出 Excel 定点 hunk（保留 016b 轮询） | `frontend/src/components/MarketSignalScanPanel.vue` | AC-12 | T12 | pending |
| T15 | 3 | 汇总 `alignment-matrix-017.md`（逐功能/逐页面三态 + 历史欠账复核） | `.devflow/017-.../alignment-matrix-017.md`(新) | AC-10 | T01-T14 | pending |
| T16 | 3 | 重建 `frontend/dist`（临时目录交换法）+ 校验主 chunk hash | `frontend/dist/*` | AC-13 | T03-T14 | pending |
| T17 | 3 | 实机：启动 Web、playwright 登录、MASS 页签 / K线加载历史 / 0 pageerror | 无源码改动 | AC-3/6/13 | T16 | pending |
| T18 | 3 | 负向验证 4 组 + 回归核对（016 hits / 016b 轮询 / 014 隔离 / 012b 快讯） | 无源码改动 | AC-2/6/9/12 | T17 | pending |
| T19 | 4 | 三层对抗审查（Blind / Edge / Acceptance）+ 06-review.md | `.devflow/017-.../06-review.md` | AC-10~13 | T18 | pending |
| T20 | 4 | 归档 + LESSONS + 工作记忆 + 精确清单提交 | `08-archive.md`、`.workbuddy/memory/` | AC-11 | T19 | pending |

## 状态字段说明

| 值 | 含义 |
|---|---|
| `pending` | 未开始 |
| `in_progress` | 正在执行，记录开始时间与当前文件 |
| `done` | 完成且自检通过（含验证命令与结果） |
| `blocked` | 被前置任务或外部条件阻塞，须在「阻塞日志」登记 |
| `skipped` | 经评估不本批执行，必须写明理由与去向（v2 批次号） |

> 状态更新规则：每个任务完成后立即更新本表与 `04-wave-logs.md`，**禁止批量补记**。

## 阻塞日志

| # | 任务 | 阻塞原因 | 发现时间 | 处置 | 状态 |
|---|---|---|---|---|---|
| B01 | — | 工作区存在 83 个与本批无关的既有未提交改动（`backend/agent/tools/*`、`backend/data/tool_*.go` 等），禁止 `git add -A` | 2026-11-13 入场 | 全程 `git add -- 精确文件清单`；提交前后各核对 `git status --short` | 已规避 |
| B02 | — | `devflow init` 后 `state.json` 残留 014 批次 12 个已通过门控，会造成 017 假 PASS | 2026-11-13 入场 | 备份 `state.014-backup.json` 后清零，`phase --status` 复核 0 通过 | 已解决 |
| B03 | T04 | 上游 tdx 分页依赖 gotdx 20261104，本地为 20260829；升级牵连 `modernc.org/sqlite` | 设计阶段 | 评估后：MASS 后端不依赖该路径（B1 胜出）；tdx 分页修复若需新库 API，则降级 v2 并在 04-wave-logs 登记，不强行升依赖 | 待实施确认 |
| B04 | — | 模板校验把 `dist-tmp-017` / `业务域` 判为未替换占位符 | Phase 1/1b | 已改为具体路径文本，`gates --template` 复验 PASS | 已解决 |

## Fix 任务（来自 REVIEW / INTEGRATION）

| # | 来源 | 发现 | 修复任务 | 状态 |
|---|---|---|---|---|
| F01 | 入场自检 | 守卫状态假 PASS | 已修（B02） | done |
| F02 | 模板校验 | 2 处尖括号占位符 | 已修（B04） | done |
| F03 | 二次实测 | `StockLightweightKlineChart.vue:3524/3529` 悬空引用 `formatYmd*`（既有缺陷） | 并入 T03 | pending |
| F04 | audit-C 纠偏 | «MASS 须先升 gotdx» 不成立 | 已在 02a-variants B1 记录实测证据，无需修复 | done |
| F05 | REVIEW | 待 Phase 6 三层对抗审查后补入 | — | 待补 |

---

> G4 门控：任务 DAG 无环（已 Kahn 排序）、每个 AC 至少被 1 个任务覆盖（AC-1~AC-13 全覆盖）、阻塞项均有处置。
