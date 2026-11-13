# ANALYSIS: 017-upstream-web-sync-2026-11-13

- **Req ID**: 017-upstream-web-sync-2026-11-13
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/017-upstream-web-sync-2026-11-13/00-strategy.md`、`@.devflow/memory/CONTEXT.md`

---

<!-- 必填段落清单
1. 用户故事
2. 验收准则（AC）
3. 范围切分
4. 非功能性需求
5. 依赖与假设
6. 需求完整性检查（SDD 强制 · 融合 spec-kit）
-->

## 用户故事

- **US-1**：作为 Web 端用户，我想在「信号监控」里使用上游新增的 MASS 区间扫描与策略回测，以便不必切回桌面端就能做全市场预警扫描和参数回测。
- **US-2**：作为 Web 端用户，我想在 K 线图上正常「加载更早历史」，以便查看长周期走势而不触发 ReferenceError。
- **US-3**：作为 Web 端管理员，我想新暴露的高消耗端点只对管理员开放，以便任意登录用户不能触发全市场扫描拖垮服务。
- **US-4**：作为项目维护者，我想拿到一份覆盖每个功能 / 每个页面的三态对齐矩阵，以便清楚知道「还有哪些没同步到」，而不是靠文件名猜。
- **US-5**：作为项目维护者，我想本次同步不破坏 Web 独有改造（014 用户隔离 / 016 扫描结果回放 / 012b 市场快讯叠加 / sina 海外指数兜底），以便不产生回归。
- **US-6**：作为 Web 端用户，我想买卖点信号面板支持历史轮次回看，以便对比不同轮次的推荐结果。

## 验收准则（AC）

### AC-1 · MASS 六端点三层接线完整

- **Given** 上游 `3aa0c20` 新增 `StartMassZoneScan` / `StopMassZoneScan` / `GetMassZoneScanStatus` / `StartMassBacktest` / `StopMassBacktest` / `GetMassBacktestStatus`
- **When** 检查 `backend/data` → `internal/handlers` → `internal/webserver/server.go` → `frontend/src/services/wails-bridge.js`
- **Then** 四层均存在同名能力，且 `grep -rn "MassZoneScan\|MassBacktest" --exclude-dir=node_modules --exclude-dir=wailsjs` 命中数 > 0（当前基线为 **0**）
- **验证方式**: `grep` 集合差脚本 + `go build -o go-stock-web-017.exe ./web/`

### AC-2 · MASS 端点权限分级与用户隔离

- **Given** Web 现有 `market-scan/start|stop` 挂 `globalAdmin`，`status` / `hits` 挂 `protected`
- **When** 新增 6 个 MASS 端点注册
- **Then** `start` / `stop` / 回测类挂 `globalAdmin`，只读 `status` 挂 `protected`；前端 localStorage 键一律走 `scopedKey()`（`u:<userId>:` 前缀），不得使用上游裸键
- **验证方式**: `grep -n "mass" internal/webserver/server.go` + `grep -n "localStorage" frontend/src/components/Mass*Panel.vue` + 负向验证（人为去掉分级断言必须 FAIL）

### AC-3 · MASS 两个 Panel 可挂载且进度可见

- **Given** 上游 `SignalMonitorPanel.vue` 通过 `massScan` 页签挂载 `MassZoneScanPanel.vue`，`massBacktest` 页签上游自身注释隐藏
- **When** Web 端打开信号监控页
- **Then** MASS 扫描面板可见并可启动/停止，进度经 SSE（或 016b 的正交轮询兜底）可见；不得出现白屏或 `pageerror`
- **验证方式**: playwright 实机（登录后进入信号监控）+ 浏览器 console 错误计数 = 0

### AC-4 · 边缘触发条拖拽吸附

- **Given** 上游新增 `useEdgeTriggerDrag.ts`（179 行，`FLOAT_SIZE=48` / `SNAP=28` / `MOVE_THRESHOLD=5`）
- **When** 移植到 Web `FloatingAgentAssistant.vue`
- **Then** 文件存在且被引用；pointer capture、resize 收拢、位置持久化生效，持久化键走 `scopedKey()`
- **验证方式**: 文件存在性 + `grep -n "useEdgeTriggerDrag" frontend/src/components/FloatingAgentAssistant.vue` + 实机拖拽

### AC-5 · K 线三数据源分页边界修复

- **Given** `dbdf8e7` 修复 `eastmoney_kline_api.go`（`IsNumber`→`IsNumberStr`）、`sina_kline_api.go`（`fetchFromTdx` 增 `end`）、`tdx_kline_api.go`（`GetKLineDataBefore` 等 4 函数）
- **When** 对比本地三个文件
- **Then** 三处修复在 Web 侧落地；东财裸数字代码能正确加市场前缀（不再 rc=102）；**不覆盖 Web 独有 sina 海外指数兜底**
- **验证方式**: `git diff HEAD -- backend/data/{eastmoney,sina,tdx}_kline_api.go` + `go test ./backend/data -run 'TestXxx'`（按项目约定禁用全量）

### AC-6 · 加载更早历史与 formatYmd 悬空引用修复

- **Given** 本地 `StockLightweightKlineChart.vue:3524/3529` 调用 `formatYmdCompactShanghai` / `formatYmdHmsCompactShanghai`，但 `kline/time.ts` 无导出、import 列表也无这两项（已二次实测）
- **When** 移植上游 `kline/time.ts` +26 行并补齐 import
- **Then** 两个函数有定义且有 import；`loadOlderHistory()` 不再抛 ReferenceError；分页与竞态守卫按 `effectiveCode()` 判断
- **验证方式**: `grep -n "formatYmdCompactShanghai\|formatYmdHmsCompactShanghai" frontend/src/components/kline/time.ts frontend/src/components/StockLightweightKlineChart.vue` + 实机点击「加载更早历史」

### AC-7 · Agent 流式输出路由

- **Given** `fdef448` 修改 `backend/agent/agent.go`(+36) / `agent_api.go`(+244) / 新增 `agent_api_router_test.go`(273)，**无前端改动**
- **When** 核对 Web `backend/agent/` 对应实现
- **Then** 流式输出路由与 DeepAgents 自动升级规则等价落地，且 Web 的 014 Agent Chat 配置隔离不被覆盖
- **验证方式**: `git diff HEAD -- backend/agent/` + `go test ./backend/agent -run 'TestAgentAPIRouter'`

### AC-8 · 买卖点信号面板历史轮次回看

- **Given** `fd4db49` 只改 `aiRecommendStocksList.vue`(+195) 与 `StockLightweightKlineChart.vue`(+6)，缓存为纯前端 localStorage 8 轮
- **When** 移植交互逻辑
- **Then** 历史轮次可切换回看，`QuotaExceeded` 降级生效，缓存键走 `scopedKey()`（避免多用户串数据）
- **验证方式**: 实机切换轮次 + localStorage 命名空间检查

### AC-9 · 7 条 404 死调用去静默吞错

- **Given** `wails-bridge.js:3006,3015,3022,3029,3036,3043,3050` 请求 `/stocks/:code/chip-distribution` 与 6 个 `/stocks/:code/tdx/*`，`server.go` 仅有 `/tdx/minute`、`/tdx/transactions`（已二次实测 `NO MATCH`）
- **When** 处置
- **Then** 要么补齐后端路由 + handler，要么按 012 P0-B 范式改为明确 no-op + `console.warn`；**必须移除 `.catch(()=>[])` 静默吞错**
- **验证方式**: `grep -n "chip-distribution\|tdx/call-auction" frontend/src/services/wails-bridge.js` + 负向验证

### AC-10 · 全量逐功能/逐页面三态对齐矩阵

- **Given** 上游 `origin/dev@dbdf8e7` 与本地 `HEAD@32bbfa0`
- **When** 产出 `alignment-matrix-017.md`
- **Then** 覆盖：19 条上游路由 ↔ Web 30 条路由 / 21 个一级 Tab / 80+ 组件挂载 / 414 个上游 App API ↔ 385 个 bridge 导出 / 21 类定时任务 / 数据层与 schema / 5 提交 93 个符号；每项标注「已同步 / 部分 / 未同步 / 刻意不适用」+ 证据路径行号；并复核 013/014/015/016 欠账闭环状态
- **验证方式**: 矩阵存在 + 抽样 10 项二次 grep 复核一致

### AC-11 · 项目铁律零违反

- **Given** 桌面端不改动；`frontend/wailsjs/` 禁改；禁 `git stash`；禁 `git add -A`；不整文件覆盖两代分叉组件
- **When** 本批提交与工作区检查
- **Then** `git diff --name-only` 中不含任何桌面根包文件与 `frontend/wailsjs/` 文件；提交使用精确清单 `git add -- <file>`
- **验证方式**: `git status --short` + `git diff --name-only HEAD` 清单核对

### AC-12 · Web 独有改造不回退

- **Given** 016 `/signals/market-scan/hits` 回放 + 016b 2.5s 状态轮询、014 用户隔离、012b `MarketOverview.vue` 叠加、sina 海外指数兜底
- **When** 移植上游同名文件
- **Then** 上述改造全部保留；`git diff <base> HEAD -- <file>` 与 `git diff <base> origin/dev -- <file>` 并列核对后再动手
- **验证方式**: `grep -n "GetMarketSignalScanHits\|hydrateHits\|statusPoll" ...` + 实机回归

### AC-13 · 构建、dist 与实机验证

- **Given** Web 编译入口是 `./web/`（不是 `./cmd/web/`），serve 的是磁盘 `frontend/dist`
- **When** 改完源码
- **Then** `go build -o go-stock-web-017.exe ./web/` 成功；按项目约定重建 dist（`vite build --outDir dist-tmp-017 --emptyOutDir false` 后交换）；playwright 实机登录后核心页面 0 `pageerror`
- **验证方式**: 构建日志 + dist 主 chunk hash + 实机测试报告

---

## 范围切分

### v1（本次必做）

- MASS 全链路（AC-1~AC-4）
- K 线分页与「加载更早历史」（AC-5、AC-6）
- Agent 流式路由、信号面板历史轮次（AC-7、AC-8）
- 7 条 404 去静默吞错（AC-9）
- 全量对齐矩阵 + 铁律与回归保护（AC-10~AC-13）

### v2（下一轮考虑，不本次）

- **25 项 P1 端点级真缺口**（TDX 6 / 行业板块 4 / 知识库图谱 4 / 复盘新闻 3 / Agent 反馈 2 / 回测画像 2 / 币安 2 / 期货龙虎 2）—— 013 批次，需逐项设计 handler 语义
- **16 项业务型假 stub**（0/16 解桩）—— 需逐项判定真实后端能力，其中 6 项端点现成可优先
- **014 组件级大改**：K线 5 原语（Measure/TDSequential/Divergence/BuySell/TemaTurn）、11 指标开关（52 vs 63）、`stock.vue` ~1100 行、`settings.vue` 飞书机器人、`ai-config-manager` 自定义 Header、监控类定时 4 项
- **`go.mod` 跨版本依赖升级**：eino 0.9.18→0.9.22、`modernc.org/sqlite` 1.54→1.61、gotdx 20260829→20261104；`sqlite` 跨版本需全量 DB 回归，独立批次验收
- **监控类定时任务 8 项未同步**（含历史数据清理 `cleanHistoricalData()` 下沉、`catchUpRecommendBacktest` 补偿）
- 上游 2026.11 发版文档 / README 更新日志（桌面文案，Web 不发版）

### out（永远不做）

- 桌面端根包 `app.go` / `app_*.go` 的任何改动
- `frontend/wailsjs/` 生成物改动（Vite alias 已指向 `src/utils/wails-bridge.js`）
- 把 `origin/dev` merge 进 `dev-web`
- 整文件覆盖两代分叉组件（会丢 Web 独有改造）
- 桌面专用能力：设备绑定、RestartApp、托盘、isCustomBuild 门控、赞助码 VIP

---

## 非功能性需求

- **性能**: MASS 全市场扫描/回测为高 CPU + 高网络消耗，必须可停止、有进度、不得并发多实例；沿用上游单例 + 互斥，Web 侧端点限 `globalAdmin`。SSE 事件沿用 `BroadcastEvent`（缓冲 8、满即丢），需按 016b 范式提供只读轮询兜底。
- **可访问性**: 无新增要求（沿用 NaiveUI 组件）。
- **安全**:
  - 6 个 MASS 端点权限分级：`start/stop/backtest` → `globalAdmin`；`status` → `protected`（AC-2）。
  - **SSE 串扰**：上游 MASS 扫描器为全局单例 + 全局事件广播，多用户 Web 环境下 A 用户启动的扫描进度会推给 B。设计阶段必须给出缓解（按请求者过滤 / 仅管理员可见 / 状态端点带归属），见 02-design.md VD-1。
  - **localStorage 隔离**：上游 `useEdgeTriggerDrag.ts` 与 `aiRecommendStocksList.vue` 使用裸键，Web 必须替换为 `scopedKey()`（`u:<userId>:`）。
  - 保留 014 的 `ApplySensitiveWritePolicy` / MCP 读侧脱敏，不因移植回退。
- **兼容性**: 后端 Go 版本与现有 `go.mod` 兼容（不本轮升级依赖）；前端 Vue 3.5.33 + NaiveUI + Vite；Web 与桌面共用组件时 `isWailsMode()` 双分支都要保留。
- **可观测性**: 移除 `.catch(()=>[])` 静默吞错（AC-9）；进度/失败需可观测；负向验证记录进 05-test-report.md。

## 依赖与假设

- **依赖**: `git fetch origin dev` 已执行（2026-11-13），`origin/dev = dbdf8e7`；四路审计产物 `audit-A/B/C/D-*.md`；基线 `.devflow/012-.../alignment-matrix.md` 与 `.devflow/menu-audit-2026-11-05.md`；`.workbuddy/memory/MEMORY.md` 的四条检查纪律。
- **假设 1**: 上游 `backend/data/mass_*.go` 不依赖本轮 `go.mod` 升级的新 API（若依赖，则该项降级为 v2，并在 02-design.md 记录）。需在实施 W1 前用 `go build` 实机确认。
- **假设 2**: `data.IsNumberStr` 在 Web 当前 lancet 版本中已导出（若不导出，用等价本地判定替代）。
- **假设 3**: 工作区已有 83 个与本批无关的**既存未提交改动**（`backend/agent/tools/*`、`backend/data/tool_*.go` 等，016 批次即已存在）。本批**不触碰、不提交**这些文件；`git add` 一律精确清单。
- **假设 4**: 移植 `agent_api.go` 时，Web 侧 `backend/agent/` 可能已有 014 之后的本地改造，取上游版前必须先 `git diff <base> HEAD -- <file>`。

## 需求完整性检查（SDD 强制 · 融合 spec-kit）

### 5 Whys 根因追问

| # | 问 | 答 |
|---|---|---|
| W1 | 为什么上游功能在 Web 看不到？ | `origin/dev` 前进到 `dbdf8e7`，`dev-web` 未做功能块移植 |
| W2 | 为什么以前能对齐、现在对不齐？ | 双分支深度分叉（上游独有 67 / Web 独有 333 提交），不能按提交数判覆盖 |
| W3 | 为什么容易漏？ | 「文件同步到位」≠「能力可达」：handler/route 都在但 bridge 缺同名导出即整块不可达 |
| W4 | 为什么本次还要逐页对比？ | 5 个新提交**零新增路由/零新增菜单**，新功能全塞进已有组件内部页签，文件级 diff 看不出「页面缺了什么」 |
| W5 | 根因结论？ | 需要**符号级四类集合差 + 逐组件挂载判定**，而不是文件名比对；且守卫自身状态也会假 PASS，需负向验证 |

### 二次实测复核（子代理结论不照抄）

| # | 子代理结论 | 主会话复核命令 | 实测结果 |
|---|---|---|---|
| V1 | `StockLightweightKlineChart.vue:3524/3529` 调用 `formatYmd*`，`kline/time.ts` 无定义且无 import | `sed -n 28,42p` + `grep '^export function' kline/time.ts` + `git show origin/dev:.../time.ts` | ✅ **确认**：import 块 10 个函数不含这两项；本地 time.ts 10 个导出不含这两项；上游 time.ts 12 个导出，新增 `formatYmdCompactShanghai:158`、`formatYmdHmsCompactShanghai:168` |
| V2 | MASS 6 API / 2 Go 文件 / 2 Panel / 拖拽 composable 全仓零命中 | `grep -rn "MassZoneScan\|MassBacktest\|useEdgeTriggerDrag" --exclude-dir=node_modules --exclude-dir=wailsjs` | ✅ **确认命中数 0** |
| V3 | 7 条 404 悬空路由 | `grep -n "chip-distribution\|tdx/call-auction\|..." internal/webserver/server.go` | ✅ **确认 NO MATCH**；server.go 仅 `/tdx/minute:385`、`/tdx/transactions:386` |
| V4 | `fdef448` 无前端改动、`fd4db49` 只改 2 vue | `git show --stat` 逐提交 | ✅ **确认**；审计 D 的纠偏成立（需求描述里把 `SignalMonitorPanel.vue` 误挂到 `fd4db49`） |
| V5 | 上游 App.js 414 导出 / bridge 386 导出 | `grep -c "^export function"` | ✅ 上游 **414**；本地 **385**（差 1，以本次实测 385 为准） |
| V6 | `devflow init` 后门控已通过 12 个 | `phase --status` + `cat state.json` | ⚠️ **发现假 PASS**：残留 014 批次的 gates/outputs；已备份 `state.014-backup.json` 并清零，复核显示 0 通过 / 合规 ⛔ |

### 完整性核对

- [x] 每个用户故事都有对应 AC（US-1→AC-1~4、US-2→AC-5/6、US-3→AC-2、US-4→AC-10、US-5→AC-11/12、US-6→AC-8）
- [x] 每条 AC 都有 Given/When/Then 与可执行的验证方式
- [x] v2 / out 各有明确条目
- [x] 非功能性需求覆盖性能、安全（权限/SSE/localStorage）、兼容性、可观测性
- [x] 依赖与假设列明既有未提交改动的处理方式
- [x] 关键结论均经主会话二次实测（6 项），其中 1 项发现工具自身缺陷并已修复
- [x] NEEDS CLARIFICATION：**0 项**（用户已通过选择题确认范围、落地深度、流程模式）

---

> AC 覆盖率基线：`01-analysis.md` 共 **13 条 AC**，`05-test-report.md` 需映射 ≥12 条（≥90%）且无 ❌ 用例方可通过 G6。
