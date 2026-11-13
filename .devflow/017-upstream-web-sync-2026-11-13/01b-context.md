# CONTEXT: 017-upstream-web-sync-2026-11-13 — 决策捕获

- **Req ID**: 017-upstream-web-sync-2026-11-13
- **template-version**: `v1.0.0`
- **创建日期**: 2026-11-13
- **关联**: `@.devflow/017-upstream-web-sync-2026-11-13/01-analysis.md`、`@.devflow/017-upstream-web-sync-2026-11-13/02-design.md`

---

<!-- 必填段落清单
1. API Design — Style / Versioning / Auth / Error Format
2. Data Storage — Client + Server (DB / Cache / File Storage)
3. Error Handling — User-Facing / Network / Background retry
4. UI Layout — Login / Dashboard / Grid
5. Authentication — Method / Storage / Rotation
6. Performance Targets — LCP / FCP / CLS / TTI
7. Security Constraints — CORS / Rate Limiting / XSS
8. Open Questions (NEEDS CLARIFICATION)
9. Decision Rationale
-->

## API Design — Style / Versioning / Auth / Error Format

- **Style**: 沿用 Web 既有 REST + SSE 混合；**不引入 GraphQL / RPC**。上游 Wails `App.Xxx()` 方法在 Web 侧一律映射为「`internal/handlers/signals_handler.go` 薄转发 → `internal/webserver/server.go` 路由 → `frontend/src/services/wails-bridge.js` 同名导出」三层接线（016 铁律）。
- **Versioning**: 沿用 `/api/v1/`；本批新增 MASS 端点挂在 `/api/v1/signals/mass/...`（与 016 的 `/signals/market-scan/hits` 同域），不新建版本。
- **Auth**: `/api/v1/public` 免认证；`/api/v1/` protected；`/api/v1/admin` AdminRequired。新增 6 端点分级：`start/stop/backtest` → `globalAdmin`，`status` → `protected`（对齐现有 `market-scan/start|stop` 与 `status`）。
- **Error Format**: `gin.H{"code":0,"message":"success","data":...}`，错误 `code:-1` + `message`。bridge 失败降级返回 `null` / `[]`，但**必须保留 `console.warn`**，禁止 `.catch(()=>[])` 静默吞错。

## Data Storage — Client + Server (DB / Cache / File Storage)

- **Server DB**: SQLite 单文件（GORM）。本轮上游 **0 新表 / 0 新列**（已由 audit-C 确认），Web **无需补 Migrate**；不得因移植引入 schema 变更。
- **Server Cache**: MASS 扫描/回测结果沿用上游**进程内内存**（单例 + ring/进度结构），不落库、不做跨重启持久化（与 016 方案 C 边界一致，明确登记为已知限制）。
- **Client**: 新增 `useEdgeTriggerDrag` 位置持久化、`aiRecommendStocksList` 8 轮信号缓存 —— **一律使用 `frontend/src/utils/auth.js` 的 `scopedKey()`**（前缀 `u:<userId>:`）；桌面无 `user_info` 时原样返回。禁止照搬上游裸 localStorage 键。
- **File Storage**: 无新增。

## Error Handling — User-Facing / Network / Background retry

- **User-Facing**: NaiveUI `message.error` 显示可理解错误；进度/停止状态由 status 端点 + SSE 双通道呈现。
- **Network**: bridge 的 `.catch()` 必须 `console.warn` + 降级值；AC-9 明确移除 7 处静默吞错。参照 016b，MASS 运行中 SSE 断流时用**只读 status 轮询**正交兜底（不动 SSE 心跳/重连）。
- **Background retry**: 后台任务统一走 `data.SafeEventsEmit(ctx,event,payload)`，**禁止照搬上游 `runtime.EventsEmit`**（Wails v2 在 ctx 非法时 `log.Fatalf` → `os.Exit(1)`，recover 拦不住）。MASS 扫描异常须可停止、可重入，不得并发多实例。

## UI Layout — Login / Dashboard / Grid

- **Login**: 沿用 `/login` + `/register`，本批零改动。
- **Dashboard / Grid**: 本批 **零新增路由 / 零新增一级 Tab**（上游 5 提交亦如此）。MASS 面板挂在既有「信号监控」页内部页签（`SignalMonitorPanel.vue`），沿用上游 `massScan` 页签；`massBacktest` 页签上游自身注释隐藏，Web 保持一致但保留可通过状态端点访问的能力。
- 边缘触发条为 `FloatingAgentAssistant.vue` 内的浮层，不改布局骨架。

## Authentication — Method / Storage / Rotation

- **Method**: JWT Bearer（`Auth.getToken()`），路由守卫 `router.beforeEach` + 5 分钟远程校验窗口。
- **Storage**: `localStorage`，用户命名空间由 `scopedKey()` 统一；`clearUserNamespace()` 在登出时清理。
- **Rotation**: 未设 `GO_STOCK_JWT_SECRET` 时重启后密钥随机变 → 实机验证前需重新登录（项目已知行为，非本批缺陷）。

## Performance Targets — LCP / FCP / CLS / TTI

- 本批为功能同步，不设新的首屏指标；沿用现有基线。
- **关键约束**: MASS 扫描/回测为高消耗后台任务，必须单例互斥、可停止、有进度；`globalAdmin` 限流，避免任意登录用户拖垮服务。SSE `BroadcastEvent` 缓冲 8、满即丢，故 status 轮询兜底间隔沿用 016b 的 2.5s（仅 running 时发、卸载清 timer）。

## Security Constraints — CORS / Rate Limiting / XSS

- **CORS / 混合内容**: 沿用后端 `PlazaProxy` 转发外部请求的既有范式，不新增前端直连外部 HTTPS。
- **Rate Limiting**: 新增 6 端点仅 `globalAdmin` 可触发写操作；扫描器单例本身就是并发上限。
- **XSS / 注入**: 上游组件移植时保留 Web 既有 `MdPreview` 统一渲染与 `mcp_redact.go` 脱敏；不引入 `v-html` 直出。
- **SSE 串扰（本批最高风险）**: MASS 全局单例广播会把 A 用户的进度推给 B。缓解方案在 02-design.md VD-1 与 02a-variants.md 枪战确定。

## Open Questions (NEEDS CLARIFICATION)

| # | 问题 | 处置 |
|---|---|---|
| Q1 | 上游 `mass_*.go` 是否依赖本轮 `go.mod` 升级的新 API？ | 实施 W1 前用 `go build` 实机确认；若依赖则降级 v2 并登记（假设 1） |
| Q2 | `validator.IsNumberStr` 在当前 lancet 版本是否导出？ | 未导出则用等价本地判定（`IsNumberStr` 语义 = 纯数字字符串），不影响行为 |
| Q3 | MASS SSE 事件的用户归属如何判定？ | 由 VD-1 决策，枪战后锁定 |
| Q4 | 25 项 P1 端点缺口 / 16 项假 stub 是否本批一并修？ | 用户已通过选择题锁定「全量审计 + 同步」；本批只做**审计登记 + 可安全修复项**（7 条 404），其余按 v2 分批次，避免 4517 行改动叠加回归 |

## Decision Rationale

| 决策 | 理由 |
|---|---|
| D1 功能块移植，不 merge、不 cherry-pick 整分支 | 双分支深度分叉（上游独有 67 / Web 独有 333 提交）；项目宪法级禁令：桌面端不改动、`frontend/wailsjs/` 禁改 |
| D2 三层接线模板（handler → route → bridge 同名导出） | 铁律 1：底层+handler+route 都在但 bridge 缺同名导出，Web 整块功能不可达 |
| D3 两类 localStorage 键统一 `scopedKey()` | 014 用户隔离铁律；上游裸键会造成多用户串数据 |
| D4 MASS 写端点 `globalAdmin`、读端点 `protected` | 高消耗后台任务权限收敛；对齐现有 `market-scan` 分级 |
| D5 组件采取「增量叠加 / 定点替换」，不整文件取上游版 | 012b 教训：整取会丢 Web 独有改造；本批 7 个重点文件中 5 个是两代分叉 |
| D6 不本轮升级 `go.mod` | `modernc.org/sqlite` 跨版本需全量 DB 回归，独立批次验收 |
| D7 守卫状态清零后再过门 | `devflow init` 残留 014 的 12 个已通过门控会造成 017 假 PASS（铁律 4） |

---

> 决策覆盖率：9/9 段落已填，NEEDS CLARIFICATION 4 项均有明确处置（G2.5 通过条件 ≥70%）。
