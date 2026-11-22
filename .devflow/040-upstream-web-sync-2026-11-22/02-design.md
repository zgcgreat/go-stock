# DESIGN: 040 上游同步 — 方案设计

- **Req ID**: `040-upstream-web-sync-2026-11-22`
- **template-version**: `v1.0.0`
- **创建日期**: `2026-11-22`
- **关联**: `01-analysis.md` / `01b-context.md` / `sync-analysis.md`

---

## 0. 技术栈选定
- Go 1.x + Gin（Web HTTP 层）+ GORM/SQLite；Vue3 + NaiveUI + Vite 前端。
- 门控 CLI：DevFlow v3.6.3（L1，node 3.6.3 探测成功）。

## 0.5 既有架构对齐（brownfield 必填）
- **隔离助手**：`backend/data/user_filter.go:28-47` 是 `ApplyUserFilter` 唯一来源，新查询禁止散落副本（铁律）。
- **三层接线**：handlers → `internal/webserver/server.go` → `services/wails-bridge.js` → 组件；本批路由/bridge 齐全，缺口 0。
- **桌面端不改动**：`app.go` / `app_monitor_plan.go` / `frontend/wailsjs/*` 一律不碰。
- **Web 重写偏离**：`settings.vue` 964 行本地偏离、`stock.vue` +55/−1146 行偏离 → 按锚点合并，禁整文件 checkout。
- **同类先例**：037（ac9bcfa..4350076 同步）、039（欠账收口）；本批沿用其 A/B/C/D 分层与精确提交口径。

## 1. 决策清单
1. 赞助码 v2：data+handler 对齐验签算法，设置页入口不放开（决策 1）。
2. 取关联动：带 userID 同步用户可见行为，跳过桌面监控过滤与上游测试（决策 2）。
3. v1 伪造面：登记安全欠账，本批不加固（决策 3）。
4. docs 提交跳过（037 先例）。
5. v2 测试文件：因 `resolveSponsorVipStatus` 保留 Web 本地结构，移植 v2 测试需适配，评估后引入。

## 宪法检查 (Constitution Gate)
- 项目宪法未设置实质条款；遵循 `.workbuddy/memory/MEMORY.md` 铁律：桌面端不改动、隔离只施加用户私有数据、用户可见数据只存一份 `user_id=0`、禁 `git add -A`。
- 本批符合：所有改动在 Web 二开层，隔离语义加强不削弱。

## 复杂性追踪
- 改动文件预估 6-8 个（data 2 + handler 2 + 前端 2 + 测试 1-2），Strict 模式合理。
- 复杂度集中在：v2 验签函数与 Web 本地 `resolveSponsorVipStatus` 的挂接点、取关联动的 userID 传递链。

## 2. 数据流 / 架构图
```
赞助码校验（新）：
  /sponsor/check (JWT) → CheckSponsorCode → data.DecodeSponsorCode
    ├─ v2. 前缀 → VerifySponsorCodeV2（Ed25519 公钥验签）→ payload
    └─ 其他 → SafeDecryptSponsorCode（v1 AES，保持兼容）
  → UserID → settings by user_id（隔离不变）

取关联动（新）：
  /stocks/unfollow (JWT) → UnfollowStock → UserID
    ├─ DELETE followed_stock WHERE stock_code AND user_id（既有）
    ├─ UPDATE ai_recommend_stocks SET enable_alert=false WHERE code variants AND user_id（新）
    └─ UPDATE daily_operation_plan SET enable_alert=false WHERE code variants AND user_id（新）
```

## 3. 关键状态机（如有）
- 赞助码：v1/v2 分流由 `v2.` 前缀决定，验签失败 fail-closed（返回原错误）。

## 4. ADR 索引
- **ADR-1**：Web 对齐 v2 验签算法但不开放入口 —— VIP 门控仍走 `/user/profile`，避免双链路分叉扩大。
- **ADR-2**：取关联动在 handler 层实现而非 data 层 —— Web 取关走独立 handler（`stock_follow_handler.go:106`），不经过 data.UnFollow；在 handler 内带 userID 最直接且不污染 data 层签名。
- **ADR-3**：v1 伪造面登记不修 —— 影响面受限于 `/sponsor/info` 组件且 Web 不走赞助码，收紧会波及存量。

## 5. 风险
- **R1**：`stockCodeVariants` 在 handler 层不可用（data 包私有）→ 需在 data 层导出或 handler 内复用 `normalizeStockCode`；实施时选定。
- **R2**：`settings.vue` 按锚点合并可能遗漏/误伤 Web 专属设置 → 用 `isWebMode` / TDX 设置作为锚点边界。
- **R3**：上游 v2 测试依赖 Web 本地函数签名差异 → 移植前先跑通编译。
- **R4**（L-72）：新增验签路径触及共享 `sponsor_vip.go`，必须重跑历史隔离负向脚本。

## 6. 不在范围
- docs 5 文件、桌面根包、wailsjs 生成物、037 已收口欠账、v1 伪造面加固、设置页赞助码入口开放。

## 7. 测试策略
- `go build ./backend/... ./internal/... ./web/`；`go test ./backend/data -run 'Sponsor|StockFollow'` 定向。
- v2 验签：移植上游测试 + 本地 `DecodeSponsorCode` v1/v2 分流断言。
- 取关联动：新增/复用隔离测试，断言 A 取关不影响 B 的 enable_alert（负向）。
- 前端：`vite build`（临时 outDir，不覆盖 dist）；esbuild 断言 clearable 数量。
- 三层集合差 + 032-034 隔离负向脚本重跑。

## 8. 部署与运维
- dist 重建：`node vite build --outDir 临时` → `mv dist dist-old-040 && cp -r 临时 dist`（禁 mv 到 dist）。
- 提交：精确清单 `git add -- <file>`，排除 dist-check* / 既有噪声。

## 9. 架构沉淀建议
- 赞助码 v1/v2 分流与 Web 门控双链路的分歧，建议后续统一（登记到待办欠账）。
