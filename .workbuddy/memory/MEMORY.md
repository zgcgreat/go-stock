# MEMORY.md - go-stock 项目长期记忆

> 详细审计报告与批次产物在 `.devflow/<req-id>/`；本文件只留**跨批次仍生效**的结论。

## 项目 / 构建 / 仓库
- go-stock：AI 股票分析工具，桌面 Wails + Web 二次开发。Go + Wails + Vue 3.5.33 + NaiveUI + Vite｜GORM/SQLite｜OpenAI 兼容接口。
- 目录：`backend/data/`(数据/行情/AI) `backend/agent/`(Agent/CronTask) `backend/models/` `internal/handlers/`(Gin) `internal/webserver/server.go`(路由+Migrate) `frontend/src/services/wails-bridge.js`(Web API 桥)。
- 上游 `github.com/ArvinLovegood/go-stock` (origin/dev)；分支 `dev-web` 走**功能块移植**（不 merge）。同步前沿 **`dbdf8e7`(017, 2026-11-13)**；012=`4dcfd76`；011=d18a0eb；010=5ac36f5；009=022c1e3。017 的 5 提交：`3aa0c20`/`3bcf7bb`/`fdef448`/`fd4db49`/`dbdf8e7`。
- **Web 编译**：`go build -o go-stock-web.exe ./web/`（入口 `web/main.go`，**不是** ./cmd/web/）；根包需 Wails toolchain。
- **DB = SQLite 单文件，无 MySQL**：`web/main.go`(`GO_STOCK_DB_PATH`) → `db.Init` → `backend/apppath.resolve()`：`GO_STOCK_ROOT_DIR` > cwd `data/stock.db` > exe 同级 `data/stock.db`。本机：桌面 `D:\Softwares\go-stock\data\stock.db`｜Web `E:\LLM\go-stock\data\stock.db`｜容器 `/app/data/stock.db`。
- 历史改造：Web 化(04-05)｜用户隔离(04-26，11 表加 user_id)｜MdPreview 统一(06-04)｜Agent Chat 配置隔离(06-06)｜上游 9 提交(06-20)｜Web AI 菜单对齐(06-21)。

## 核心铁律
- **桌面端不改动**；**用户隔离**：`userID=0` 桌面不过滤，`userID>0` Web 过滤，公共数据不按 userID 过滤。
- 路由：`/api/v1/public` 免认证｜`/api/v1/` protected｜`/api/v1/admin` AdminRequired。响应 `gin.H{"code":0,"message":"success","data":...}`（错 `code:-1`）。
- ⚠️ **禁改 `frontend/wailsjs/`**（Wails 生成物）；Web 端只改 `wails-bridge.js`。Vite alias 把 `wailsjs/*` 指向 `src/utils/wails-bridge.js`（仅 `export * from '../services/wails-bridge.js'`）。
- ⚠️ **禁 git stash**（本环境两次损坏仓库）：临时还原用 python `copy2` 备份 + `git checkout -- <精确清单>`；提交隔离用 `git restore --staged`。
- ⚠️ **提交必须精确清单** `git add -- <file>`，禁止 `git add -A`。`.gitignore` 的 `data/` 屏蔽 `backend/data/`：已跟踪 `git add -u backend/data/`，新文件需 `-f`。

## ⚠️ 四条不可违背的检查纪律
1. **「文件同步到位」≠「能力可达」**(012)：底层函数+handler+路由都在，但 bridge 缺同名导出 → Web 整块功能不可达。**每批必做集合差**：`internal/handlers` → `server.go` 路由 → `wails-bridge.js` 导出（→ 组件调用）。
2. **双分支分叉不能用提交数判覆盖**（origin/dev 独有 67 / dev-web 独有 297）。用符号级集合差 + merge-base 三方比对；`git diff --name-status HEAD origin/dev` 的 `D` = **本地独有**。
3. **「签名带 userID」≠「调用方真传了 userID」**(014 W3)：构造点漏填 `UserID` → `agentUserID(ctx)` 恒 0 → 静默落全局桶。值经 context/中间层传递必须端到端实机验证；`grep "UserID" <构造点>` 看**赋值点**。
4. **审查守卫自己也要被审查**(014 二轮)：文本定位守卫可能假 PASS（命中描述字符串而非目标）。必须做**负向验证**（人为破坏必须 FAIL）。

## 014 Web 用户隔离基础设施
- `backend/data/user_filter.go`：`ApplyUserFilter(q,userID)`（全仓唯一过滤助手）+ `ToPublicSettingConfig/ToPublicAIConfigs` 脱敏投影 + `CopyPublicSettingValues` + `ApplySensitiveWritePolicy`（留空=不修改）。
- `backend/data/user_isolation_migration.go`：`MigrateUserIsolationSchema()` 补 `user_id` 列 + 重建复合唯一索引（daily_reviews / morning_strategies / prompt_backtest_* / skills / custom_strategies / mcp_servers / signal_trade_record / chat_memory / agent_feedback / ai_recommend_backtest）。
- `internal/handlers/mcp_redact.go` MCP 读侧脱敏；`backend/agent/cron_task_guard.go` 任务类型/引用/ApiBase(SSRF) 校验；`internal/handlers/admin_guard.go` 管理员操作校验 + `cascadeDeleteUserPrivateData`；`backend/agent/agent.go` `UserRootDir(userID)`（>0 → `RootDir()/users/<id>`）。
- `frontend/src/utils/auth.js`：`currentUserId()` / `forUser` / `scopedKey` / `clearUserNamespace`，前缀 `u:<userId>:`；桌面无 user_info 原样返回。
- ⚠️ **无主键模型更新**：`data.FollowedStock` 无 ID，`Model(&x).Updates()` 被 GORM 拒 → 必须显式 `Where(...)` 且**不要丢弃 error**（否则 200 但没落库）。

## 组件级「两代分叉」处理范式（2026-11-05 市场快讯，已验证）
- 症状：Web 与上游同名组件两代实现且双向分叉。整取上游=丢 Web 功能；手写重建=回归面大。
- **解法 A**：上游组件整块移植为**新文件**（`MarketOverview.vue`，仅改 import 到 `wails-bridge.js`），在 Web 原组件顶部叠加 `<NewComp/>`，原组件一行不改。
- 移植前置 3 查：① 无 `window.go./window.runtime/EventsOn/isCustomBuild` ② `defineProps` 响应式解构需 Vue ≥3.5（本仓 ✅）③ 组件内每个 API 在 bridge 有同名导出 + Web 分支真实 HTTP。
- **三层接线模板**：`handler.go`(`gin.H{code,message,data}`) → `server.go protected.GET` → `wails-bridge.js` 同名导出（失败降级 `null`/`[]`）。跨组件调位置用 `<slot name>` + `<template #xxx>`。
- ⚠️ **整文件取上游版会丢 Web 改造**（002 批次 `8478430` 覆盖用户隔离）：取前必 `git diff <base> HEAD -- <file>`。

## 前端 dist / 实机验证 / 定时任务
- Web serve 的是 **`frontend/dist` 磁盘目录**（`GO_STOCK_STATIC_DIR` 可覆盖）：**改完源码必须重建 dist**。绕开批量删除保护：`node node_modules/vite/bin/vite.js build --outDir <临时> --emptyOutDir false`，交换 `mv dist dist-old-X && cp -r 临时 dist`，旧目录写进 `.gitignore`(`dist-old-*/`)。验证首页 `assets/index-[hash].js`。重启后 JWT 密钥随机变（未设 `GO_STOCK_JWT_SECRET`）→ 需重新登录。
- 实机：`go build -o go-stock-web-xxx.exe ./web/` → **必须 `run_in_background:true` 启动**；重启前 `taskkill //PID <pid> //F`。token：`POST /api/v1/auth/register|login` → **响应体顶层 `token`**（不是 data.token）。playwright：`NODE_PATH="D:/Softwares/nvm4w/nodejs/node_modules" node x.js`，`chromium.launch({channel:'chrome'})`；**`networkidle` 会超时** → 用 `domcontentloaded`；localStorage 注入用 `addInitScript`。
- **路径坑**：Write 工具写 `/tmp/x` 落 `C:\tmp\x`，bash 的 `/tmp` 是 `%TEMP%` → 统一 `C:/tmp/`。韩股 code 必须 `100.KS11` / `177.000660` / `177.005930`。
- **定时任务两套独立注册**：桌面 `app.go` cron 与 Web `internal/webserver/scheduler.go` 各自注册。**执行器 switch case 与 `SupportedCronTaskTypes` 白名单必须双向一致**（已发生 3 类任务全失效）。补上游默认任务用「表空才 seed」+ `ExistsByName` 幂等。
- ⚠️ **wails runtime 致命约束**：v2 `runtime.*` 在 ctx 非法时 `log.Fatalf` → `os.Exit(1)`（**不是 panic**，recover 拦不住）。后台任务统一走 `data.SafeEventsEmit(ctx,event,payload)`。

## 其它已踩坑 / 本机环境
- `StockLightweightKlineChart` 初始加载丢数据：`onMounted` 里 `ensureChart(); loadData(); setupPoll();` 是链，前者异常会静默吞掉后者 → 先看 pageerror。
- Go 模块缓存批量损坏 → `go mod verify` → `chmod -R u+w` 删损坏目录 → `go mod download` → **必须再 `go clean -cache`**。
- `gofmt -l` 误报 CRLF 文件（core.autocrlf=true）：用 `sed 's/\r$//' f > C:/tmp/x.go && gofmt -d C:/tmp/x.go`。**不要对 `internal/handlers/web_handler.go` 跑 `gofmt -w`**。
- npm/npx 损坏：用 `node "D:/Softwares/nvm4w/nodejs/node_modules/npm/bin/npm-cli.js" install`。远程 git 操作须 `GIT_CONFIG_GLOBAL=/dev/null` + `-c user.name="Joy.com" -c user.email="1107630485@qq.com"`；SSH 推送不经过 helper。全量 `go test ./backend/data` 会挂 9 分钟 → 用 `-run 'TestXxx'`。
- 提示词广场：外部 API 优先，Web 失败降级本地表 `plaza_prompts`/`plaza_questions`；定时 `prompt_plaza_sync`；路由 `/api/v1/plaza/*`；VIP 本地化 `isLocalVip`；凭据走 `scopedKey()`。

## 015：功能块移植欠账的「反向型」
- 症状：上游组件调「宿主 tab / 事件目标」，Web 早已拆成独立路由 → 调用点只有一半生效。实例：晨报「查看当日个股操作计划」两拍式，Web 已是独立路由 `/daily-operation-plans` → 只剩 `router.push` 生效。
- 判据：`git grep <目标名> origin/dev -- <宿主>` + `git log -S <目标名> -- <宿主>` 双查，区分「上游新增未同步 / Web 主动精简 / 上游原始 bug」。
- 修法：调用点直接改独立路由；宿主加 tab 白名单 + `watch(route.query.name)`（消解 setTimeout 竞态）；**`EventsOn` cleanup 必调**（Web `EventsOff` 是 no-op）。
- 实机技巧：token 用 `addInitScript` 在文档脚本前注入；监听泄漏用 hook `addEventListener/removeEventListener` 统计做负向验证。

## 016 方案 C：全市场扫描结果进程内回放（2026-11-06 已落地）
- **根因**：扫描结果**从未落库**，只在 `MarketSignalScanPanel.vue` 的 `rows=ref([])`；`MarketSignalHit` 是纯 DTO；SSE `BroadcastEvent` 无缓存无回放；`signal_record` 是**监控池**流水，与扫描器零调用。`SignalMonitorPanel.vue:663` 的 `v-if` 无 KeepAlive → 切页签销毁即丢；F5/重启必丢。上游设计问题（012 确认组件与 origin/dev 字节级一致）。
- **方案 C**：`market_signal_scanner.go` 加 5000 条 ring buffer + `batchId`（`beginBatch()` 清空 / `appendHit()` 双写 / `GetMarketSignalScanHits()` 深拷贝 / 溢出 `truncated,total`）；三层接线 `GET /signals/market-scan/hits`（**protected**，start/stop 仍 globalAdmin）→ bridge `GetMarketSignalScanHits` → 组件 `hydrateHits()`（status 先拿 batchId、`seenKeys` 按 `code|kind|time` 幂等、`newBatchStarted` 防闪回）。
- ⚠️ **Web 的 `EventsOff` 是 no-op**（bridge:1089）——卸载必须调 `EventsOn` 返回的 cleanup。016 只修了本组件，其它组件仍有同类欠账。
- **边界**：进程内内存，重启/多实例仍丢（跨重启须方案 B 落库）；扫描器全局单例、结果未按用户归属；桌面 Wails 分支因 010 跳过根包仍降级。
- **验证范式**：负向验证 3 次人为破坏（Truncated / 回放起点 / 新批次清空）必须 FAIL；实机用 `page.route` 拦 `/user/profile` 模拟 admin 过 VIP2 门槛；`.edge-trigger` 多个且遮挡 → 用 `getByText('信号监控',{exact:true}).click({force:true})`。

## 016b：进度卡「扫描中 0/0」诊断与根治（2026-11-06，已落地）
- **结论**：后端与 SSE 都正常，卡的是**标签页的显示状态**。实测 8080 实例 `status` 为 `running:true, total:16960, scanned:6027, hits:30`；SSE 直连 8 秒收到 20 条 `marketSignalScanProgress`；新开页面 T0 即显示真实进度。
- **根因**：`MarketSignalScanPanel.vue` 的 progress **只在 onMounted 拉一次 status**，之后 100% 依赖 SSE；`startScan()` 写入本地占位值 `{running:true, scanned:0, hits:0}`（`total` 不重置、不从服务端取）。该标签页 SSE 未送达时界面永久停在 0/0。负向验证：`page.route` 断 SSE + 固定 status 为 0/0 → 12 秒后仍 0/0，`statusCalls=1`（无轮询）。
- **恢复**：刷新页面 / 切走页签再切回（重新挂载 → 拉 status + hits）。
- **✅ 根治已落地**（1 前端文件）：`MarketSignalScanPanel.vue` 加 2.5s `status` 轮询（仅 running 时发、卸载清 timer），命中数对不上且较上次补漏有增长才补拉 `hits`（增量判断 + 5s 限流 + `batchId` 一致性）；轮询快照同批次 `scanned` 倒退则丢弃；bridge 降级对象 `{running:false}`（无 batchId 字段）不覆盖运行态；`startScan()` 成功后立即取真实 total；启动阶段显示「正在获取股票列表」而非 0/0。**不动 SSE 心跳/重连**，用只读轮询做正交兜底。实机负向验证：掐断 SSE 且轮询请求全失败 → 界面仍卡住；只掐断 SSE → 9 秒自愈。dist 主 chunk `index-CEuw2K2j.js`。
- 关联：`BroadcastEvent` 缓冲 8、满即丢、断线不回放、无 `Last-Event-ID`；016 的 hits 回放只在挂载时触发，不覆盖「运行中 SSE 断流」。非 016 回归，是 010 上游既有设计。

## 待办欠账
- ~~**009/014 — Web K线图 5 原语未接线**~~ → **020 已清零**（见下文 020 节）。
- **019 剩 11 项 → 021 已收敛**：2 项接线（ExportConfig / SetStockAICron），9 项**有据不接**（上游无 UI 消费方，见 021 节）。
- **021 新发现的 2 个真实遗留（需独立批次）**：① Web 用户**私有** AI 配置在定时任务路径不可解析
  （`NewDeepSeekOpenAi` 只查全局池 `GetSettingConfig()`，014 F09 既有边界）；
  ② 存量库 `ai_config.user_id` 为 **NULL** → SQLite 下 `user_id = 0` 不匹配 → `GetSettingConfig()` 整批查不到
  → 所有走 `NewDeepSeekOpenAi` 的定时任务都拿不到配置。需决策：数据迁移(NULL→0) 还是改查询口径。
- **013 — 24 项端点级三层接线欠账**（012b 划走 7 项后剩余）+ 16 业务型假 stub；模板 `.devflow/012-.../alignment-matrix.md` §7.2。013 新增 3 项需确认：60s 抓取节流 / TradingView 外媒后台采集 / 三事件 SSE 广播。
- **014 — 组件级大改**（K线 5 原语已由 020 完成）：11 指标开关 + 侧边栏重排、`stock.vue` ~1100 行、`settings.vue` 飞书机器人、`ai-config-manager` 自定义 Header、历史数据清理定时、监控类定时 4 项。
- **014 二轮移交(P2)**：GAP-03 迁移跨引擎可移植性｜GAP-06 文件型存储迁移脚本｜`tool_daily_operation_plan.go` 写路径归属(`:91/:248/:472/:518`)。
- **016 / 016b 已提交** `7be0d21`（11 文件，精确清单）；工作区另有上百个与本批无关的既有改动（`backend/agent/tools/*`、`backend/data/tool_*.go` 等），**仍未提交、勿 `git add -A`**。

## 017：上游 5 提交同步 + 全量对齐（2026-11-13 已落地）
- 产物：`.devflow/017-upstream-web-sync-2026-11-13/alignment-matrix-017.md`（逐功能/逐页面四态矩阵）+ `audit-A/B/C/D-*.md` + 11 份 DevFlow 产物。**逐页面结论：上游 19 路由 / Web 29 路由 / 21 Tab 全部对齐，本轮 0 新增路由 0 新增菜单**；新功能全在已有组件内部页签。
- MASS 全链路：`backend/data/mass_{zone_scanner,backtest}.go`（整取 1123 行）→ `internal/handlers/signals_mass_handler.go`（callbacks 接 `broadcastScanEvent` SSE，**不用 runtime.EventsEmit**）→ `server.go` 6 路由（4 写 `globalAdmin` / 2 读 `protected`）→ `wails-bridge.js` 6 同名导出 → `Mass*Panel.vue` + `useEdgeTriggerDrag.ts` + `SignalMonitorPanel`/`FloatingAgentAssistant` 拖拽。另补 `market_signal_scanner.go` Boards/个股过滤（保留 016 ring buffer）、板块细分 UI + 导出 Excel。
- K线：3 个 `*_kline_api.go` 分页修复（保留 sina 海外兜底）；**修复既有 `formatYmd*` 悬空引用**（`kline/time.ts` 补 2 导出 + chart import）。Agent `agent.go`/`agent_api.go` 11 hunks + 12/12 单测；`aiRecommendStocksList.vue` 8 轮历史缓存（`scopedKey`）。7 条 404 改 `unsupportedWebApi()` no-op + warn。
- ⚠️ **实测纠偏**：MASS **不依赖**新版 gotdx，整取后 `go build ./web/` 直接通过 → **go.mod 零改动**。审计说「须先升 gotdx」不成立。`fdef448` 无前端改动、`fd4db49` 只改 2 vue。
- ⚠️ **新增文件可整取**（L-13）：判据 = Web 侧不存在（无两代分叉）+ 无 Wails runtime 依赖 + 调用符号本地齐全。012b「禁止整取」只适用于**同名已存在文件**。
- ⚠️ **DevFlow 工具坑**（L-15）：`devflow init --mode strict` **不清空**历史 `gates/outputs/approvals` → 新批次会命中旧批次同名产物**假 PASS**。每批入场必须备份 `state.json` 后清零，`phase --status` 复核「0 通过 / 合规 ⛔」。
- ⚠️ **文本守卫两轮审查**（L-16）：① 注释里描述旧写法（如 `.catch(() => [])`）会造成假 FAIL → 剔除注释行再判定；② 只查「字符串落在哪个文本块」/「变量名是否出现」会被「改前缀但位置不变」「只破坏第一处」绕过 → 按语义结构判定（端点注册行前缀、cleanup 关键语句）+ 负向破坏用 replace-all。本批守卫修 2 轮才达 53/53 PASS + 负向 5/5。
- ⚠️ **上游新增功能不一定新增页面**（L-17）：只按路由数/文件级 diff 会误判「全部对齐」，必须查组件内部页签与交互。
- 验证：go build 0 / vite build 0 / Agent 单测 12/12 / dist 主 chunk `index-7jU09_pj.js` / 守卫 53/53 / 负向 5/5 / AC 13/13 / playwright 0 pageerror（MASS 页签 status 200）/ 回归 9 项全绿。既有 403 噪声 `PUT /signals/scan-interval`（globalAdmin，signalMonitor 无条件调用）非本批引入，登记 013。
- **017 未同步项**（矩阵 §7）→ **018 已收敛大部分**：18 批（018，`d915caf`）落地 26 项三层接线（25 端点缺口 + 2 部分覆盖 + 6 假 stub 解桩），覆盖 §7 第 1、2 项主体；**剩余未同步**：019 已解桩/新接 6 项（`InitializeGroupSort`/`GetAllStockInfoById`/`GetTradingRecordById` 解桩 + `ClearAgentFeedback`/`DeleteAgentFeedback`/`GetPromptTemplateBacktestStats` 新导出，均带用户隔离变体）；**仍刻意不接线 11 项**（`SetStockAICron`/`ExportConfig`/`AddAllStockInfo`/`BatchDeleteAllStockInfo`/`DeleteAllStockInfo`/`DeleteStockChangeHistory`/`CheckStockBaseInfo` + KB 图谱 4，跨用户/删除型/需隔离变体）、014 组件级大改、监控定时 8 项、快讯链路 3 项、go.mod 12 项升级、MASS SSE 全局广播边界与跨重启持久化（方案 B）、11 个 research 子页入口。
- **018 关键教训**：① 端点缺口不能按同名 `func <Sym>(` grep 判定「缺后端能力」——方法名不同的等价实现会被漏判（25 项实为全在库）；必须对照上游 `app.go`/`app_common.go` 方法体查被调函数。② 复用既有 `data` 函数做新端点时必须先实机打一遍外部接口确认返回形态，否则隐藏 panic（如 `GetCommonKLineData` 裸码→data 为 list→类型断言 panic；已修归一化 + 逗号-ok）。
- ⚠️ **L-20｜`gates --ac` 不带目录参数会统计到旧批次**：缺省扫 `.devflow` 根目录 → `100% (8/8)` 是**分母造假式假 PASS**；必须显式传 `.devflow/017-upstream-web-sync-2026-11-13` 才是 `13/13`。凡带路径参数的 DevFlow 度量命令都要传本批 req-id 目录并核对分母（L-15 同族）。
- ⚠️ **归档自身也要被审查**：08-archive 初稿声称「LESSONS 已晋升」「已提交」，实测 `.devflow/memory/LESSONS.md` 仍停在 L-12、`git log` 无 017 提交。已补写 L-13~L-17 / L-20（L-18/L-19 去重并入）、修正 G8 自检措辞，并在归档后完成提交。
- **017 已提交** `3bd8028`（42 文件，精确清单：22 个源码 + 16 份 017 流程/审计文档 + LESSONS/state/MEMORY）；提交前复跑 `go build ./web/` 退出码 0、Agent 单测通过、守卫 53/53、模板 11/11 PASS、AC 13/13。工作区仍有 84 项与本批无关的既有改动/未跟踪文件，**未纳入、勿 `git add -A`**。
- **018 已提交** `d915caf`（6 文件 / +820−30）：`legacy_api_wiring_handler.go`(新) / `server.go`(26 protected 路由) / `wails-bridge.js`(20 新导出+6 stub 真接线) / `stock_data_api.go`(`GetCommonKLineData` panic 修复) / `00-design.md` / `08-archive.md`。验证：go build 0、守卫 26/26 三层齐全、负向 5/5、vite 主 chunk `index-CvACu69c.js`、8081 实机 6/6 code:0。工作区其余无关改动未纳入。
- **019 已提交**（9 文件）：收敛 017 §7 剩 17 项刻意不接线。安全子集 6 项带用户隔离变体接线——数据层 4 变体（`GetTradingRecordByIdForUser`/`InitializeGroupSortForUser`/`ClearFeedbackForUser`/`DeleteFeedbackForUser`/`TemplateBacktestStatsForUser`，注：`userID==0` 退化为桌面语义）/ handler `isolation_api_wiring_handler.go`(新) / `server.go` 6 protected 路由 / `wails-bridge.js` 3 解桩+3 新导出。仍刻意不接线 11 项（KB 图谱×4 / 删除型×5 / `SetStockAICron` / `ExportConfig`）。验证：go build 0、守卫 39/39、负向 5/5、vite 主 chunk `index-C4ybrtUK.js`、8082 实机 6/6 code:0、无 token 401。工作区其余无关改动未纳入。

## 020：K线 5 原语接线（2026-11-13→14 已落地）
- **性质**：017 §7 #3「Web K线图 5 原语未接线」清零。**唯一源码改动文件** `frontend/src/components/StockLightweightKlineChart.vue`（+539/−3），纯前端，不碰后端/DB/路由/bridge/桌面根包/`wailsjs/`。
- ⚠️ **「禁止整取上游图表组件」的正解 = 选择性接线**：深度研究后发现 5 个 primitive 模块（`components/kline/{measure,tdSequential,divergence,buySell,temaTurn}Primitive.js`）**已存在**，`calc.ts` 4 个 values 函数与 `alertSound.ts` 与上游**逐行一致**，`BUY_SELL_SCORE_OPTIONS` 已在 `constants.ts:30` 导出，Web 图表已有 `syncIndicators()` primitive 同步骨架 → 只差图表内接线，**无需搬运任何上游文件**。
- **落地**：imports + 5 组 refs/实例/缓存 + `syncIndicators()` 增 4 调用 + 5 组 sync 函数体 + 本地 `extractOHLCV` 补 `days`（买卖点需 `dayKeys`）+ 工具栏开关（测量/九转/背离+R/M/K 源/买卖点+阈值+音/TEMA转折+音）+ Measure 点击注入 `chartClickHandler`/`crosshairMoveHandler`。
- **Web↔上游适配**：① Web **无 wave 工具** → 删 Measure 的 wave 互斥分支；② 上游 `PERSISTED_INDICATOR_*` 持久化**刻意不引入**（沿用 Web 现状，缩小回归面）。
- ⚠️ **L-23｜按钮同名碰撞 = 能力不可达**：图表已有「TEMA」指标按钮，新增原语按钮同名 → `getByText('TEMA', exact)` 命中错目标，TEMA 转折**从未被切换**（开关在、数据也在，就是不触发）。改名「TEMA转折」后修复。**新增工具栏按钮必须先查重名**（铁律 1 的 UI 侧变体）。
- ⚠️ **L-24｜移植 calc 函数要连带核对 import 清单**：图表原 import 只含 `macdBundle/kdjBundle/rsiBundle`，4 个 `*Values` 未导入 → e2e 首轮抓到 `ReferenceError: buySellPointsValues is not defined`。**移植函数体 ≠ 函数可用**，import 清单要单独核对。
- **实机验证（浦发银行 600000 日K / 8083 / playwright Chrome）**：vite exit 0（主 chunk `index-CdqIAHb4.js`）、e2e 7/7 步、pageerror 0、**5/5 原语均实拍到绘制**（九转 1-9 数字 / 顶底背离标签+虚线 / 红 B 标注 / 绿「预」红「确」箭头 / 测量框+统计框「-5.25% K线 64 根」）、按钮状态断言 on→primary true、off→false。
- **边界**：本地计算（基于已加载 `mergedRawRows`），切换不发网络请求；开关状态**不持久化**（刷新复位）；预警音受浏览器自动播放策略限制。
- 产物：`.devflow/020-kline-5-primitives-2026-11-13/00-design.md` + `08-archive.md`。

## 021：ExportConfig 脱敏 + SetStockAICron 个股 AI 定时（2026-11-14 已落地）
- **范围**：019 §1.2「刻意不接线 11 项」的再评估 → **接 2 项 + 有据不接 9 项**。
- ⚠️ **L-25｜端点「缺失」≠ 功能「缺失」**：上游那 9 项（KB 图谱×4 + 删除型×5）**只存在于 Wails 自动绑定**
  `frontend/wailsjs/go/main/App.{d.ts,js}`，**无任何手写 UI 消费**（上游也无「知识图谱」UI）→ 接线零价值且白增攻击面。
  有 UI 入口的只有 2 项，且 Web 端都是**假实现**（ExportConfig 返空串 / SetStockAICron 返硬编码「设置成功」）。
  **判定顺序必须是「先查消费方 → 再查能力」**；**假成功比缺失更危险**。
- **ExportConfig** → `GET /api/v1/config/export`：`GetSettingConfigByUserID(userID)` → `ToPublicSettingConfig`（014 已建的脱敏投影）
  → JSON 文本。**绝不照搬桌面端**（桌面 Marshal 整个 SettingConfig 含明文密钥）。
- **SetStockAICron** → `POST /api/v1/stocks/ai-cron`：复用 Web 已有的 `stock_analysis` 任务类型
  （白名单已含、执行器 `executeStockAnalysis` 已带 `task.UserID` 隔离），
  把「关注股 cron」落成一条 CronTask（唯一键 user_id+task_type+target），经
  `handlers.CronSchedulerHooks`（函数指针，server.go 注入，**无循环依赖**）同步调度器；重启后 `initCronTasks` 自动恢复。
  新增 `data.GetStockBasicNameByCode`（股票名兜底）。
- ⚠️ **L-26｜参数里的外部 ID 必须与「运行时可解析范围」一致**：`NewDeepSeekOpenAi` 用 `GetSettingConfig()`
  **只加载 `user_id=0` 的全局 AI 配置**；`GetSettingConfigByUserID` 给无配置用户复制的是 **ID=0 的空壳**（无真实主键）。
  → 全局优先 + 跳过 ID=0；都取不到则**明确报错拒绝建任务**（不创建注定失败的任务）。
- ⚠️ **L-27｜失败路径不留半成品**：必须**先校验后落库**（AI 配置校验失败时**不写** `FollowedStock.cron`），
  否则出现「界面显示已设、实际无任务」。守卫要锁**顺序**（比较两调用点先后），不是只断言「都调用了」。
- **验证**：守卫 63/63（首轮 5 处 FAIL 是**守卫自身定义错误**——那 5 个符号本来就有既有假 stub，
  真不变量是「不得发真实请求」，已改断言；gofmt 重排后又失效一次（字面匹配失效 + **假 PASS**：
  `UserID:` 第二处在 CronTaskQuery 而非任务创建 → 改为「任务字面量内绑定 userID」+「全文件禁止 UserID: 0」两条更强不变量）、
  负向 5/5 真实 FAIL、实机两阶段 37/37
  （Phase A dev 库无可用 AI 配置 → 业务报错且**不落任何库**；Phase B 独立临时库 `GO_STOCK_DB_PATH` +
  种入全局 AI 配置 → 完整链路/幂等/非法 cron 拒绝/关闭停用/跨用户隔离/401）、
  **调度器真实注册**由服务端日志证实（添加 entryID=9 → 更新 entryID=10 → 移除 → 另一用户 entryID=11）。
- 产物：`.devflow/021-ai-cron-export-config-2026-11-14/00-design.md` + `08-archive.md`。
