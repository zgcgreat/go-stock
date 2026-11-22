# CONTEXT: 040 上游同步 — 决策捕获

- **Req ID**: `040-upstream-web-sync-2026-11-22`
- **template-version**: `v1.0.0`
- **创建日期**: `2026-11-22`

---

## API Design — Style / Versioning / Auth / Error Format
- 沿用现有 `gin.H{"code":0,"message":"success","data":...}` 包装（错 code=-1）；`/user/profile` 扁平例外。
- 本批不新增路由（`/sponsor/*`、`/stocks/unfollow` 已存在），仅改 handler 内部实现。
- Auth：`protected` 组 JWT；userID 从 `middleware.GetUserIDFromContext(c)` 取，禁止从请求体信任。

## Data Storage — Client + Server (DB / Cache / File Storage)
- SQLite 单文件；`followed_stock` / `ai_recommend_stocks` / `daily_operation_plan` 三表均含 `user_id`。
- 前端浮标位置 `u:<uid>:` 前缀隔离；本批不涉及缓存。

## Error Handling — User-Facing / Network / Background retry
- 赞助码校验失败沿用现有文案 `code:-1` / `msg`；取关联动为 best-effort，UPDATE 失败记日志不阻断主流程。

## UI Layout — Login / Dashboard / Grid
- `stock.vue` 7 个 `n-input-number` 加 `clearable`（按 label 锚点，非行号）。
- `settings.vue` 仅挑参数绑定修复（`:model` / `?? ""` / 绑定型 min/step/max），不改 Web 专属设置与 `isWebMode` 门控。

## Authentication — Method / Storage / Rotation
- 赞助码 v2：Ed25519 非对称验签，公钥硬编码（`DefaultSponsorEd25519PubKeyHex`），私钥离线不入库。
- **决策 1（用户确认）**：Web 端对齐 v2 验签算法，但**不放开**设置页赞助码入口，维持「Web 不走赞助码」产品口径。

## Performance Targets — LCP / FCP / CLS / TTI
- 无页面级性能改动；`stockCodeVariants` 为 O(1) 字符串变换，批量 UPDATE 走索引 `stock_code`。

## Security Constraints — CORS / Rate Limiting / XSS
- **决策 3（用户确认）**：v1 默认 AES key 伪造面**登记为安全欠账**，本批不加固，不影响已有 v1 兑换用户。
- **决策 2（用户确认）**：取关联动必须带 userID，禁止跨用户 UPDATE；新增查询/更新走 `ApplyUserFilter` 或显式 userID。

## Open Questions (NEEDS CLARIFICATION)
- 已全部由用户 2026-11-22 决策闭合：赞助码定位 / 取关联动范围 / v1 伪造面。无遗留 NEEDS CLARIFICATION。

## Decision Rationale
- 决策 1：对齐算法不开放 —— 既保持与上游 ADR 一致、堵未来 merge 缺口，又不改变 Web VIP 由管理员发放的产品语义。
- 决策 2：带 userID 同步 —— 拿回用户可见行为（取关后不再骚扰预警），同时用隔离助手杜绝 A 取关关掉 B 预警的 P1 缺陷。
- 决策 3：登记不加固 —— v1 伪造面影响面仅 `/sponsor/info` 组件且 Web 不走赞助码，本批收紧会波及存量用户，收益/风险不划算。
