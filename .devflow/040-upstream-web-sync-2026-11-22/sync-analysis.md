# 040 上游同步分析（4350076..b20b5af，2026-11-22）

> merge-base = `4350076`（037 已同步至该点）；上游 dev 新增 **3 提交 / 14 文件 / +688 −112**（含 docs 5 文件）。
> 模式 Strict（用户 2026-11-22 确认；命中鉴权/支付、用户可见数据、跨模块三项升级条件）。
> 当前 dev-web HEAD = `9208020`；三提交经 `git merge-base --is-ancestor` 实测**均未合入**。
> 本批按用户指令「先分析清楚方案和影响再同步」停在方案门，不含代码改动。

## 0. 结论（结论先行）

1. **三提交都是全新能力点，均非 037/038/039 的延续**。037 的三大欠账（TDX 推送调度器 / 快捷指数触发端 / 折叠统计区）已由 039（`142706e`）全部收口，本批无历史欠账要补。
2. **真正需要动手的只有 2 项**，且都不能直接 checkout：
   - **赞助码 v2**（`4873ca3`）：Web 设计上「不走赞助码」（`settings.vue:24`），但后端**保留了 v1 端点且密钥硬编码可伪造**。v2 是否引入 Web、是否修 v1 伪造洞 = **产品决策**（见 §4 决策 1）。
   - **软删除取关联动**（`e0cacce`）：Web 的 `UnfollowStock` 走独立 handler，上游 data 层新函数**无 userID**，照搬 = 跨用户篡改 `enable_alert`。必须带 userID 改造（见 §4 决策 2）。
3. **低风险可直接摘取**：7 个输入框 `clearable`、设置页参数绑定修复（`4873ca3` 的 `settings.vue` 部分）—— 纯 UI，但 dev-web 的 `settings.vue` 有 964 行本地偏离，需按锚点手工挑，禁整文件覆盖。
4. **`b20b5af`（docs）跳过**：沿用 037 §2 D 层先例；且文档描述的是桌面语义，无 Web 部署内容。
5. **最大风险一句话**：上游三处新增逻辑（软删除读、取关联动写、赞助码验签）全部绕开 `ApplyUserFilter` / userID 语义；任何「整文件 checkout」都会引入跨用户数据污染或放大 v1 伪造面。

## 1. 提交链与合入状态

| 提交 | 标题 | 父 | 合入 dev-web | 分层 |
|---|---|---|---|---|
| `4873ca3` | Ed25519 赞助码 v2 + 设置页参数绑定 | `4350076` | ❌ 未合入 | A(data) + B(handler/组件) |
| `e0cacce` | 股票管理软删除过滤 + 输入框优化 | `4873ca3` | ❌ 未合入 | A(data) + B(handler/组件) |
| `b20b5af` | 文档更新至 2026.11.22 | `e0cacce` | ❌ 未合入 | D(跳过) |

> 顺序说明：`git log --reverse` 实测为 `4873ca3 → e0cacce → b20b5af`（非 fetch 输出的展示顺序）。

## 2. 逐提交深度分析

### 2.1 `4873ca3` — 赞助码 v2 + 设置页参数绑定

**data 层（backend/data/sponsor_vip.go，+81/−3）**
- 新增 `DefaultSponsorEd25519PubKeyHex`（32B 公钥硬编码，**非对称设计下公开私钥无关安全**）、`SponsorCodeV2Prefix = "v2."`、可测试覆盖变量 `SponsorVerifyPubKeyHex`。
- 新增 `SignSponsorCodeV2` / `VerifySponsorCodeV2` / `DecodeSponsorCode`（统一入口：`v2.` 前缀走验签，否则回落 v1 AES）。
- 私钥**不在仓库**，`tools/gen-sponsor-code` 仍只产 v1 码。载荷格式不变（`vipLevel` / `vipEndTime`），下游 `EvaluateSponsorVipInfo` 无需改。
- Web 本地偏离：`resolveSponsorVipStatus`（`sponsor_vip.go:187`）从 `EffectiveSponsorVipStatus` 抽出，供 `EffectiveSponsorVipStatusForUser` / `EffectiveSponsorVipLevelForUser`（`:219-242`）按 user_id 隔离解析。**同步点必须改这里**，不能照抄上游改内联处，否则 Web 隔离链路拿不到 v2。

**Web 现状（关键）**
- 路由**已存在**：`server.go:527-528` `protected.GET /sponsor/info` + `protected.POST /sponsor/check`；bridge `wails-bridge.js:1685/2347` 已接线。
- handler `web_handler.go:465` 仍用 `data.SafeDecryptSponsorCode`（v1 专用）→ 即使 data 层同步 v2，v2 码仍被 `/sponsor/check` 拒绝。
- 组件层 `settings.vue:24` 注释「Web 不走赞助码」，`:1054` 入口 `v-if="!isWebMode"` 隐藏，`:678` 保存时跳过校验。
- **门控双链路**：`GetEffectiveSponsorVip()`（Web 走 `/user/profile` 的 `vipLevel/vipEndAt`，admin 自动 VIP2）与 `GetSponsorInfo()`（走 `/sponsor/info`，会解析赞助码）并存 → 赞助码即使兑换成功，也只能影响部分组件，无法统一解锁 K线/基金/AI 助手门控。

**安全评估**
- 用户隔离**有效**：`userID` 来自 JWT，`settings` 按 user_id 读写，无「一人兑换全站受益」。
- **v1 兼容分支实质 fail-open**：`DefaultSponsorAESKeyHex = cc1e0d68...` 硬编码且 `tools/gen-sponsor-code` 可用默认 key 伪造任意 vipLevel 码；`web/main.go:31-34` BuildKey 为空即回落默认 key。未注入正式 key 的 Web 部署 = 任何登录用户可自助提权（但仅影响走 `/sponsor/info` 的组件）。
- v2 验签本身 fail-closed；风险来自兼容分支，且 Web 尚未切到 v2。

**设置页参数绑定修复（同提交，与赞助码无关）**
- 删除重复 `httpProxyMode` 键、`okxSimulated` 默认 `false→true`、7 处 `|| 默认值` → `?? ""`、`n-form` 补 `:model` + `label-placement top`、`min/step/max` 字符串 → 绑定、分支 `n-form-item-gi` 补 `key`。
- dev-web 已有部分等价（`okxSimulated:true`、`httpProxyMode` 无重复），但 `:915` n-form 仍缺 `:model`、`:1167/1171/1546` 仍是字符串 min/step → 可挑取。

### 2.2 `e0cacce` — 软删除过滤 + 输入框优化

**data 层**
- `stockCodeVariants(code)`：跨表代码归一化变体（sh600519 / 600519.SH / gb_aapl 等），复用 `normalizeStockCode`。**纯工具，可搬**。
- `IsSoftDeletedFollowedStock(stockCode) bool`：先 `Count`（GORM 自动带 `is_del=0`），再 `Unscoped().Count(is_del!=0)`；「从未加自选」返回 false。**签名无 userID、不走 ApplyUserFilter → 跨用户误判**（A 删过的股，B 从未关注却被判为已删）。
- `UnFollow` 联动：软删 `followed_stock` 后，按 code 批量把 `ai_recommend_stocks` / `daily_operation_plan` 的 `enable_alert` 置 false。**两条 UPDATE 无 userID → 跨用户篡改**（A 取关导致所有用户该股预警被关）。
- 桌面 `app.go:1427` / `app_monitor_plan.go:27` 用该函数过滤监控循环 —— **Web 无此监控调度入口，跳过**（桌面根包亦铁律不改动）。

**Web 现状**
- Web 的 `UnfollowStock`（`stock_follow_handler.go:63-119`，`:106` 直接 DELETE）**绕过 data 层 UnFollow** → 上游联动逻辑当前不生效，需在 handler 内补带 userID 的两段 UPDATE（复用 `ai_recommend_stocks_api.go:314` / `daily_operation_plan_api.go:169` 的隔离写法）。
- 路由 `server.go:313` 与 bridge `wails-bridge.js:325` 已存在，**无接线缺口**。
- 新增测试 `stock_unfollow_alert_test.go` 签名不兼容（上游 `UnFollow(code)` 单参 vs dev-web 双参），**不能直接 checkout**，须重写并补 userID 隔离用例。

**前端（stock.vue）**
- `updateCostPriceAndVolumeNew`（`:2111-2151`）：上游改 async + `Number()||0` 安全转换 + `Promise.allSettled` + **无条件** `SetTradingPrice`（允许清零）。dev-web 已有等价的 `saveTradingPriceToBackend`（`:1320-1359`，同步 followList），价位线语义不同 —— 借鉴安全转换与无条件保存，**不要照搬 currentStockTradingPrice 同步**。
- 7 个 `<n-input-number>` 加 `clearable`（`:3033/3042/3051/3060/3069/3084/3093`），dev-web 现有 3 处 clearable 与本次无关 → 纯 UI 可摘。
- dev-web `stock.vue` 相对上游重写 +55/−1146 行 → **禁整文件覆盖，按 label 锚点定位**。

### 2.3 `b20b5af` — 文档

- 变更：`README.md` + `docs/2026.11新功能介绍与使用说明.md`(+159) / `go-stock使用手册.md`(+23) / `后台买卖点信号监控.md`(+16) / `OKX自动交易设置参数详解.md`(+11)。
- 文档宣称的 15 路 / SMI / 信号面板增强 / 新数据源 / 4 反转 —— **037 已同步，三大欠账 039 已收口**，无代码能力增量。
- 新增「软删除过滤 / 赞助码 v2 / 输入框清空」三条说法分别来自 `e0cacce` / `4873ca3`，属代码提交范畴。
- **建议跳过**，与 037 §2 D 层一致（桌面语义文档，非 Web 部署文档）。

## 3. A/B/C/D 分层清单

| 层 | 内容 | 处理 |
|---|---|---|
| **A 直接同步** | `stockCodeVariants` 纯工具函数；`SignSponsorCodeV2` / `VerifySponsorCodeV2` / `DecodeSponsorCode` + 常量（data 层） | 手工摘取到既有文件（非整文件覆盖），保持 Web 本地函数 |
| **B 手工合并** | `resolveSponsorVipStatus:187` 改 `DecodeSponsorCode`；`web_handler.go:465` 改统一入口；`stock_follow_handler.go` 补带 userID 联动；`stock.vue` clearable ×7 + 安全转换；`settings.vue` 参数绑定挑取 | 按锚点合并，保留 Web 隔离/重写语义 |
| **C 三层接线** | 无缺口（`/sponsor/*`、`/stocks/unfollow`、`/stocks/trading-price` 路由与 bridge 均已存在） | 不需要新增 |
| **D 跳过** | `app.go` / `app_monitor_plan.go`（桌面根包 + Web 无监控入口）、`frontend/wailsjs/*`、`README.md` / `docs/*`、上游测试（签名不兼容） | 不改 |

## 4. 核心决策点（需用户拍板）

### 决策 1：赞助码 v2 在 Web 端的定位
- **选项 A（推荐）**：Web 维持「不走赞助码」产品口径，**不引入 v2 兑换入口**；但 data+handler 同步 v2 验签能力（`DecodeSponsorCode`），保持与上游算法对齐、堵住将来开放的缺口；**同时**评估是否收紧 v1 伪造面。
- **选项 B**：完整开放 Web 赞助码 —— 放开 `settings.vue` 入口 + 统一门控双链路（让 `GetEffectiveSponsorVip` 也读 `/sponsor/info` 或后端合并口径）+ 引入 v2。改动大，改变产品语义。
- **选项 C**：完全跳过整个赞助码提交（含 data 层），仅同步设置页参数绑定修复。代价：与上游算法继续分叉，未来 merge 成本上升。

### 决策 2：软删除取关联动的改造范围
- **选项 A（推荐）**：同步「取关 → 关闭该用户 AI 推荐 / 操作计划预警」的用户可见行为，但**必须带 userID 改造**（handler 内两段带隔离的 UPDATE）；跳过桌面监控过滤与上游测试，重写隔离用例。
- **选项 B**：只同步 `clearable` ×7 UI，软删除联动整体跳过并登记欠账（用户取关后仍可能收到该股预警）。
- **选项 C**：连 `IsSoftDeletedFollowedStock` 一并同步并接 Web —— 不推荐（无监控入口，且跨用户误判需大改）。

### 决策 3：v1 赞助码伪造面是否在本批加固
- **选项 A**：本批只做 v2 对齐，v1 伪造面单独登记为安全欠账（不扩大本批范围）。
- **选项 B**：本批顺手收紧 —— `/sponsor/check` 强制 `v2.` 前缀或禁用默认 key 回落（需评估是否影响已有 v1 兑换用户）。
- **选项 C**：不在本批处理，且不做登记。

## 5. 建议方案与波次（待决策确认后执行）

- **W1 data**：摘取 `stockCodeVariants`（带 userID 改造条件分支）+ v2 验签三函数与常量；`resolveSponsorVipStatus` 切 `DecodeSponsorCode`。
- **W2 handler**：`web_handler.go:465` 切统一入口；`stock_follow_handler.go` 补两段带 userID 的 `enable_alert=false`。
- **W3 前端**：`stock.vue` clearable ×7 + `Number()||0` 安全转换 + 无条件保存；`settings.vue` 按锚点挑参数绑定修复。
- **W4 验证**：`go build ./backend/... ./internal/... ./web/`；定向 `go test`（sponsor_vip / stock_follow / 隔离历史负向脚本 L-72）；`vite build`；三层集合差（handlers→server.go→bridge→组件）；重跑 032-034 隔离负向。
- **W5 交付**：dist 重建部署（沿用 `mv dist-old && cp -r` 口径）；精确清单提交（禁 `git add -A`）。

## 6. 隔离红线（贯穿全批）

- 上游三处无 userID 逻辑（软删除读、取关联动写、赞助码验签）**一律不原样合入**；新增查询/更新必须走 `ApplyUserFilter` 或带 userID 参数。
- `/sponsor/check` 用户隔离链（JWT → userID → settings by user_id）保持不动。
- `frontend/wailsjs/*` 禁改；Web bridge 只改 `services/wails-bridge.js`；桌面根包 `app.go` / `app_monitor_plan.go` 不改动。
- 每批必跑：032-034 历史隔离负向脚本（L-72：改共享实现须重跑历史负向）+ 三层集合差（L-68）。

## 7. 证据索引

- 提交链与合入：`git log --reverse 4350076..origin/dev`、`git merge-base --is-ancestor`（3 提交全否）；HEAD `9208020`。
- v2 零命中：全仓 `grep -rl DecodeSponsorCode|VerifySponsorCodeV2|IsSoftDeletedFollowedStock|stockCodeVariants` = 空。
- handler v1 现状：`internal/handlers/web_handler.go:450-480`（`:465` SafeDecrypt）。
- sponsor 路由：`internal/webserver/server.go:527-528`；bridge `wails-bridge.js:1685-1691/2347-2351`。
- 隔离助手：`backend/data/user_filter.go:28-47`；Web 按用户更新预警：`ai_recommend_stocks_api.go:314`、`daily_operation_plan_api.go:169`。
- Web 独立取关：`internal/handlers/stock_follow_handler.go:63-119`（`:106` DELETE）。
- 前端锚点：`stock.vue:2111-2151`（旧函数）、`:1320-1359`（等价实现）、`:3033/3042/3051/3060/3069/3084/3093`（待加 clearable）；`settings.vue:24/678/915/1054/1167/1171/1546`。
- 037 欠账收口：`.devflow/037-.../sync-analysis.md:110-114`（欠账登记）vs commit `142706e`（039 收口）。
- 分析方法：3 路 Explore agent 符号级比对（后端增量 / 赞助码安全 / 文档覆盖）+ 主会话关键事实复核。
