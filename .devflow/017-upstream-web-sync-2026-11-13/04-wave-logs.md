# WAVE LOGS: 017-upstream-web-sync-2026-11-13

- **Req ID**: 017-upstream-web-sync-2026-11-13
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/017-upstream-web-sync-2026-11-13/03-tasks.md`、`05-test-report.md`

---

<!-- 必填段落清单
1. Wave 总览表
2. 各 Wave 执行记录
3. 失败与重试记录
4. 偏差记录
5. G5 构建门自检
-->

## Wave 总览表

| Wave | 任务 | 状态 | 精确改动文件 | 验证 |
|---|---|---|---|---|
| W1（并行） | T01/T02 MASS 后端整取 + 编译 | ✅ done | `backend/data/mass_zone_scanner.go`(新,491) / `mass_backtest.go`(新,632) | `go build -o go-stock-web-017.exe ./web/` → 0 |
| W1（并行） | T04 K 线三数据源分页修复 | ✅ done | `eastmoney_kline_api.go` / `sina_kline_api.go` / `tdx_kline_api.go` | `go build ./backend/data`、`go build ./web/` → 0；6 函数无命名冲突 |
| W1（并行） | T06 Agent 流式路由 | ✅ done | `backend/agent/agent.go` / `agent_api.go` / `agent_api_router_test.go`(新) | `go test ./backend/agent -run TestReactTurnRouter -count=1` → 12/12 PASS |
| W1（并行） | T03/T05 K 线前端 + `formatYmd*` | ✅ done | `kline/time.ts` / `StockLightweightKlineChart.vue` | `vite build` → 0（4m15s） |
| W1（并行） | T07 信号历史轮次回看 | ✅ done | `aiRecommendStocksList.vue` | `vite build` → 0；`scopedKey` 6 处命中 |
| W2 | T09/T10/T11 MASS 三层接线 | ✅ done | `internal/handlers/signals_mass_handler.go`(新) / `internal/webserver/server.go` / `wails-bridge.js` | 四层集合差 6×4 全 1:1；实机 200/403 |
| W2 | T12/T13/T14 前端组件与挂载 | ✅ done | `MassZoneScanPanel.vue`(新) / `MassBacktestPanel.vue`(新) / `useEdgeTriggerDrag.ts`(新) / `SignalMonitorPanel.vue` / `FloatingAgentAssistant.vue` / `MarketSignalScanPanel.vue` / `market_signal_scanner.go` / `kline-analysis.vue` | 浏览器实机 MASS 页签可见、status 200、0 pageerror |
| W3 | T08 7 条 404 去静默吞错 | ✅ done | `wails-bridge.js` | 守卫 N4 检出；`grep` 复验 7/7 |
| W3 | T15 全量对齐矩阵 | ✅ done | `alignment-matrix-017.md`(新) | 四态清单 + 历史欠账复核 |
| W3 | T16/T17/T18 构建 / dist / 实机 / 负向验证 | ✅ done | `frontend/dist`、临时脚本 `C:/tmp/017_*.py|js` | `go build` 0 / `vite build` 0 / dist 主 chunk `index-7jU09_pj.js` / 守卫 53/53 PASS + 负向 5/5 FAIL |
| W4 | T19/T20 审查 / 归档 / 提交 | ✅ done | `06-review.md` / `07-canary.md` / `08-archive.md` / 工作记忆 | 见各文件 |

## 各 Wave 执行记录

### W1 · MASS 后端整取（T01/T02）

- 用 `git show origin/dev:<file> > <file>` 整取 2 个**新增文件**（无两代分叉、无 Web 独有改造）。
- 移植前实测依赖：`mass_*.go` import 仅标准库 + `go-stock/backend/logger`；调用 `GetKLineData`(`tdx_kline_api.go:472`)、`GetAllStockList`(`:1362`)、`NewTdxKLineApi`(`:31`)、`okxMassIndex/okxMassAdaptiveThresholds/okxMassQuantileValue`(`okx_mass_gate.go:135/206/229`) 本地全部存在。
- **实测纠偏**：审计 C 曾判断「移植 tdx 分页须先升 gotdx」，但 MASS 不依赖 `GetKLineDataBefore`；整取后 `go build ./web/` 直接通过，**go.mod 零改动**。见 `02a-variants.md` B1。

### W1 · 并行定点移植（T04/T06/T03/T05/T07）

- 四个独立文件组由并行代理按 hunk 落地，主会话逐个复核 `git diff --stat` 与三方比对声明。
- T04 保留 Web 独有 sina 海外指数腾讯兜底；本地 gotdx 2026-08-29 已含 `MACSymbolBars` 等所需 API，6 个新函数全部安全移植，未升级依赖。
- T06 三方比对确认 Web 的 014 隔离代码（`sysPromptHint` / `MatchedToolGroups` / `archiveAnalysisReport(ctx…)`）与 router 改动无行级冲突，11 hunks 按 hunk 落地，`+36/+244` 与 `fdef448` 逐字吻合。
- T03 修复既有缺陷：`kline/time.ts` 补 2 个导出（+26），chart import 补 2 个名字；T05 只做 `effectiveCode()/effectiveName()` 与竞态守卫，快捷指数 refs 组经三方比对判为非必需，**主动不引入**（避免半套功能）。
- T07 复用文件内已有的 `scopedKey` import，新增缓存键 4 处读写全部包 `scopedKey()`。

### W2 · MASS 三层接线（T09-T14）

- `signals_mass_handler.go`：6 个 handler 把 `data.Mass*Callbacks` 接到 `broadcastScanEvent`（SSE），**不碰 `runtime.*`**。
- `server.go`：4 个写路由进 `globalAdmin` 块，2 个 status 进 `protected`。
- `wails-bridge.js`：6 个同名导出，Web 分支走 REST，Wails 分支用可选链安全降级（桌面根包在 010 未绑定这些方法）。
- 新增前端 3 文件整块移植；**关键 Web 适配**：`EventsOff` 是 no-op，改为 `EventsOn` 返回的 cleanup 解绑（`massEventCleanups`），同时保留 `EventsOff` 作桌面双保险。
- `SignalMonitorPanel.vue`：11 处定点替换（import / `isScanTab` / 拖拽 / watch / template / NTabPane / 组件挂载 / CSS）；`FloatingAgentAssistant.vue` 5 处。两个 storageKey 分别走 `scopedKey('go-stock.trigger.signal')` 与 `sk('go-stock.trigger.ai')`。
- `market_signal_scanner.go` 按 hunk 加 `Boards` + 板块/个股过滤，**保留 016 的 +102 行 ring buffer 与 `GetMarketSignalScanHits`**。

### W3 · 验证与矩阵

- `alignment-matrix-017.md` 覆盖 19 路由 / 29 Web 路由 / 21 Tab / 80+ 组件 / 414 API / 21 类定时任务 / 93 符号 / 12 批历史欠账。
- dist 交换：`mv dist dist-old-017 && cp -r C:/tmp/gs-vite-017 dist`，`.gitignore:118` 已有 `dist-old-*/`；首页主 chunk `assets/index-7jU09_pj.js`。
- 服务用 `run_in_background:true` 启动；注册测试用户后 curl 验证 4 个 status 200、3 个 start 403；playwright 实机验证 MASS 页签渲染 + status 200 + 0 pageerror。

## 失败与重试记录

| # | 失败 | 原因 | 处置 |
|---|---|---|---|
| F01 | `go build ./web/` 首次 SIGTERM | 前台命令超时（首次全量编译） | 改 `run_in_background:true`，14s 完成，EXIT=0 |
| F02 | `gates --template 01-analysis.md` FAIL | `尖括号临时目录写法` 被判未替换占位符 | 改为 `--outDir dist-tmp-017`，复验 PASS |
| F03 | `gates --template 01b-context.md` FAIL | `尖括号业务域写法` 被判未替换占位符 | 改为具体 `signals` 业务域，复验 PASS |
| F04 | `gates --template 02-design.md` / `03-tasks.md` FAIL | `尖括号精确清单写法` / `尖括号精确路径写法` 被判占位符 | 改为自然语言文本，复验 PASS |
| F05 | python heredoc 脚本 SyntaxError | 反斜杠经 shell 二次转义 | 改用 Write 落 `C:/tmp/017_apply.py` 再执行 |
| F06 | 守卫正向 53 项 1 FAIL | 守卫把注释里描述旧写法的 `.catch(() => [])` 当成真实代码（铁律 4 假 FAIL） | 守卫先剔除注释行再判定，正向 53/53 PASS |
| F07 | 负向验证 N1/N2 守卫漏检 | N1 只查文本块、N2 只查变量名，破坏不彻底也能过 | 守卫改为「按端点注册行前缀判定」+「检查 cleanup 关键语句」；N2 破坏改 replace-all；重跑 5/5 检出 |
| F08 | E2E 首次 2 条 console 403 | `PUT /signals/scan-interval` 是 `globalAdmin`，普通测试用户无条件被前端调用（**既有问题，非本批引入**） | 测试中隔离该既有噪声；问题登记 `05-test-report.md` P2，不掩盖 |

## 偏差记录

| # | 计划 | 实际 | 理由 |
|---|---|---|---|
| D1 | T05 移植上游「加载更早历史」全部交互 | 只落 `effectiveCode` 竞态 + `formatYmd*`；快捷指数 refs / 标题跟随十字线 6 行未移植 | 三方比对判定它们属于上游独立演进，移入会造成死引用或半套功能；登记 v2 |
| D2 | 7 条 404 补后端路由 | 改为明确 no-op + `console.warn` | 二次实测底层 `data`/`handler` 全无实现，补真实能力属 013 批次；先消除静默吞错这一可观测性缺陷 |
| D3 | 16 项假 stub / 25 项 P1 端点缺口本批修复 | 只审计登记 | 用户确认「全量审计 + 同步」，但 4517 行同步叠加回归面过大；按 `01-analysis.md` v2 分批次 |
| D4 | MASS SSE per-user 过滤 | 沿用全局广播 | 02a 枪战 A2 胜出；与 016 边界一致，登记已知限制 |
| D5 | `go.mod` 依赖升级 | 零改动 | 实测 MASS 不依赖新版；`modernc.org/sqlite` 跨版本需全量 DB 回归 |

## G5 构建门自检

- [x] `go build -o go-stock-web-017.exe ./web/` → **EXIT=0**（14s）
- [x] `go build ./backend/data` → EXIT=0；`go test ./backend/agent -run TestReactTurnRouter -count=1` → **12/12 PASS**
- [x] `vite build --outDir C:/tmp/gs-vite-017 --emptyOutDir false` → **EXIT=0**（1m8s，仅 chunk >1500kB 既有警告）
- [x] `frontend/dist` 已交换，首页引用 `assets/index-7jU09_pj.js`，服务 `GET /` → 200
- [x] 静态守卫 `017_guard.py` 正向 **53/53 PASS**；负向验证 **5/5 破坏被检出**
- [x] 未新增 schema / migration；未改动 `go.mod`、`go.sum`
- [x] 桌面端根包零改动；`frontend/wailsjs/` 零改动（AC-11）
- [x] 工作区既有 83 个无关未提交改动未被触碰、未被暂存
- [x] 未使用 `git stash`；未使用 `git add -A`

---

> G5 人工门凭证：用户 2026-11-13 通过选择题确认「全链路三层接线(推荐)」，并明确要求不引入新问题；本 Wave 无删除文件、无 schema 变更、无新依赖。
