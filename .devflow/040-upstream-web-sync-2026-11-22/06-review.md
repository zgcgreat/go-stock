# REVIEW: 040 上游同步

- **Req ID**: `040-upstream-web-sync-2026-11-22`

## 三层对抗审查

### Blind（无预期复现）
- 用户取关股票 → 只关本人该股预警（handler 带 userID），B 用户预警保持 → 隔离测试锁死。
- v2 赞助码验签：篡改 payload/错误公钥均 fail-closed → 专项测试锁死。
- 输入框清空可保存为 0：安全转换 + 无条件 SetTradingPrice → 代码审查确认。

### Edge（边界）
- stockCodeVariants 的 us 分支死代码（normalizeStockCode 统一 gb_）→ 照搬上游，测试按真实行为，不扩展。
- settings.vue label-placement 未改（避免 dev-web 964 行偏离下全页标签错位）→ 决策正确。
- web_handler.go 既有 gofmt 差异未触碰 → 避免大 diff。

### Acceptance（验收）
- 6 AC 全绿；用户三项决策均按推荐项执行；无产品语义变化（Web 仍不走赞助码）。
- 安全欠账显式登记（v1 默认 key 伪造面）。

## 遗留 / 去向
- v1 伪造面：用户决策本批不修 → MEMORY.md 待办欠账。
- docs 提交：跳过 → sync-analysis §2.3 理由充分。
