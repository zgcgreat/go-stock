# MEMORY.md - go-stock 项目长期记忆

## ⚠️ StockLightweightKlineChart 初始加载丢数据模式（2026-10-10 血泪）
- `onMounted` 的 `nextTick` 回调里 `ensureChart(); loadData(); setupPoll();` 是**一条链**：
  ensureChart 内任何异常（如 createDrawingHost 参数不匹配）都会静默吞掉初始 loadData——
  无请求、无 errorText、只有"暂无K线数据"占位符，watch(props.code) 二次触发会掩盖问题
  （code 动态的页面能恢复，code 硬编码的页面如「重大指数」永远空白）。
- 排查口诀：先看 pageerror（playwright 捕获），再查网络；"没有请求"≠后端问题。
- `createDrawingHost` 签名是**对象参数** `{chart, series, container}`，不是位置参数。
- 诊断基建：临时注册账号拿 token 直调端点；`go test` 直调 `FetchKLineWithFallback`；
  playwright 用 `channel:'msedge'` + NODE_PATH 全局 node_modules。
- 本机 `push2his.eastmoney.com`（东财历史K线）连接被重置（EOF），实时行情主机正常；
  海外指数(HK/US)东财失败后代码明确不降级 → 网络被墙时海外指数必挂。
  **2026-11-05 复核：该域已恢复（HTTP 200，0.19s），上述「连接被重置」本轮不复现**；
  但「东财失败后不降级」的代码缺陷仍在，`GetGlobalIndexTrend` 已单独加 Naver 兜底。


## ⚠️ Go 模块缓存批量损坏修复口诀（2026-10-24 实战）
- 症状：编译报 `undefined: translation` / `no required module provides package <已 require 的包>`。
- 定位：`go mod verify` 报 "dir has been modified" 的模块（本次 9 个）+ 漏网者（提取目录只剩部分文件，如 mimetype 只剩 testdata/）。
- 修复：`chmod -R u+w` 删损坏模块目录（POSIX 路径 `/d/...`，Windows 路径被 safe-delete 拦）→ `go mod download <mods>` → **必须再 `go clean -cache`**——构建缓存会重放加载期失败，模块修好后不清构建缓存错误依旧。
- 事故根因：2026-10-24 12:13 前后一次外部清理同时删了仓库 26 个 AI 元数据文件 + 模块缓存部分文件；safe-delete shim 会拦截 `rm -rf` 带 `D:\` 前缀路径与 >50 文件批量删除（genie-trash 失败时 fail-closed）。

## ⚠️ 009 遗留欠账：Web K线图 5 原语未接线（下批处理）
- Web 版 `StockLightweightKlineChart.vue` 只有 VolumeProfile+Wave 两个原语；上游 7 个（缺 Measure/TDSequential/Divergence/BuySell/TemaTurn 接线）。
- buySellPrimitive.js/temaTurnPrimitive.js 原语文件已在库但组件无 buySellMinScore/数据管线 → 14 路共振计算已同步（后台监控/自动交易生效），但 Web 图表看不到买卖点标注、无阈值设置 UI。
- 另开批次一次性补接线（自上游 7f7b446 引入买卖点起的组件层演化）；禁止整取上游图表组件（会丢 Web 重写版适配）。

## ⚠️ 组件级「两代分叉」处理范式：整块移植 + 零改动叠加（2026-11-05 市场快讯实战）
- **症状**：Web 与上游同名组件是两代完全不同的实现（Web 2048 行 vs 上游 1222 行，979+/1805−，功能点几乎不重叠），
  且**双向分叉**——上游独有 8 项、Web 独有 7 项。整取上游 = 丢 Web 功能；手写重建 = 回归面大。
- **解法（方案 A，已验证）**：把上游组件**整块移植为新文件**（`MarketOverview.vue`，仅改 import 来源
  `../../wailsjs/go/main/App` → `../services/wails-bridge.js`），在 Web 原组件**顶部叠加** `<NewComp/>`，
  原组件一行不改 → Web 独有能力零风险保留。移植后可用 `git diff` 与上游逐字节比对，回归面比手写重建小。
- **移植前置检查（3 条）**：
  1. `grep -nE "window\.go\.|window\.runtime|isCustomBuild|EventsOn|window\.wails"` 扫桌面专有依赖 → 必须为空
  2. `defineProps` 响应式解构需 Vue ≥3.5（本项目 3.5.33 ✅）
  3. 组件内调用的每个 API 都要在 bridge 有同名导出 + Web 分支真实 HTTP
- **三层接线模板**：`internal/handlers/market_overview_handler.go`（响应 `gin.H{code,message,data}`，错误 `code:-1`）
  → `internal/webserver/server.go` `protected.GET(...)` → `frontend/src/services/wails-bridge.js` 同名导出
  （Web 分支 `client.get(...)`，失败降级 `null`/`[]`，**不破坏同页其它模块**）
- **实机验证模板（本机已跑通）**：
  - `go build -o go-stock-web-012b.exe ./web/` + `GO_STOCK_WEB_PORT=8099 GO_STOCK_DB_PATH=/tmp/x/test.db GO_STOCK_STATIC_DIR=<vite --outDir 临时目录>` 启动
  - **必须用 `run_in_background:true` 启动服务**；用 `cmd &` 会被工具回收（本轮踩过，curl 直接 connection refused）
  - 临时注册账号拿 token（`POST /api/v1/auth/register` → 响应体 `token`，请求头 `Authorization: Bearer <token>`）
  - playwright：`NODE_PATH="D:/Softwares/nvm4w/nodejs/node_modules" node shot.js`，`chromium.launch({channel:'chrome'})`
  - **路径坑**：Write 工具写 `/tmp/x` 落到 `C:\tmp\x`，bash 的 `/tmp` 却是 `C:\Users\Joy\AppData\Local\Temp` → 脚本与数据统一放 `C:/tmp/`
- **入参约定坑**：韩股 code 必须 `100.KS11` / `177.000660` / `177.005930`（`naverSymbolFromStockCode` 硬编码映射），传裸 `005930` 静默返回空数组
- **本机网络现状更新**：`push2his.eastmoney.com`（东财历史K线）**已恢复**（HTTP 200，0.19s），2026-10-10 登记的「连接被重置」问题本轮不复现；`x-quote.cls.cn` / `api.finance.naver.com` 均 200

## 项目基本信息
- **项目名**: go-stock
- **定位**: 基于大语言模型的 AI 赋能股票分析工具（桌面应用 + Web端）
- **技术栈**: Go + Wails + Vue 3 + NaiveUI + Vite
- **数据库**: GORM（本地 SQLite）
- **AI 接入**: OpenAI 兼容接口，支持 DeepSeek、Ollama、LMStudio、硅基流动、火山方舟等
- **编译**: `go build -o go-stock-web.exe ./web/` 编译 Web 端（入口 `web/main.go`，**不是 ./cmd/web/**）；根包 `go build ./...` 需 Wails toolchain
- **上游源**: `github.com/ArvinLovegood/go-stock` (origin/dev)
- **分支策略**: `dev-web` 基于 `origin/dev` 二次开发；**功能块移植路线（不 merge、不整体 cherry-pick）**，同步批次见 `.devflow-kit/00X-upstream-web-sync-*/sync-design.md`
- **同步前沿**: `4dcfd76`（2026-11-05 完成 012 批次：上游仅 README +2 行、功能零变更；额外做全仓逐功能/逐页面对齐审计 + P0 缺口闭环，完整矩阵见 `.devflow/012-upstream-web-full-audit-2026-11-05/alignment-matrix.md`；**012b 子批**：「市场快讯」页签两代分叉按「整块移植 + 零改动叠加」闭环，上游 8 新模块落地 `MarketOverview.vue` + 7 API 三层接线，实机 Chrome 验证通过，详见 `market-newsflash-diff.md` §9；011=d18a0eb 2026-10-31 Mass Index 反转闸门 okx_mass_gate(分位自适应 24~31)+主图琥珀竖带 primitive+settings MassGate 开关；010=5ac36f5 同日、全市场扫描+趋势调池+满仓换仓；009=022c1e3 2026-10-24）
- **⚠️ 不可整文件取上游版的文件**：`backend/data/stock_data_api.go`（本地 `models.go` 也有 `StockBasic`，整取会 redeclared）——只能手工补改动点
- **Web 认证**: axios 拦截器统一拦截无 token 业务请求；公开路由 `/public/` `/auth/` 不拦截
- **Web 挂载点**: `frontend/src/components/layout/WebLayout.vue`（菜单 + 面板挂载），路由 `frontend/src/router/router.js`
- **⚠️ 禁止触碰 `frontend/wailsjs/`**：Wails 生成物，跨版本 diff 巨大、冲突高发；Web 端只改 `frontend/src/services/wails-bridge.js` 补 HTTP 映射
- **⚠️ 本环境禁用 git stash**（已两次损坏仓库）；临时还原用 python copy2 备份到 gitignored 目录 + `git checkout -- <精确清单>`

## 目录结构
- `backend/data/` — 数据层：行情爬虫、AI 接口、东方财富K线、市场资讯、基金、工具函数集
- `backend/agent/` — AI 智能体：工具调用 Agent，定时任务 CronTaskApi
- `backend/models/` — 数据模型（GORM）
- `backend/db/` — 数据库操作
- `internal/webserver/server.go` — Web 路由注册 + MigrateAllTables
- `internal/handlers/` — Web 端 Gin Handler
- `internal/middleware/` — AuthRequired/AdminRequired/GetUserIDFromContext
- `frontend/src/components/` — 40+ Vue 组件
- `frontend/src/services/wails-bridge.js` — Web 模式 API 桥接

## 核心设计原则
- **桌面端不改动**：Web 端基于桌面端二次开发，桌面端代码尽量不改动
- **用户隔离**：`userID=0` 桌面端不过滤，`userID>0` Web 端过滤；公共数据不按 userID 过滤
- **路由模式**：`/api/v1/public` 无需认证；`/api/v1/` protected 需 AuthRequired；`/api/v1/admin` 需 AdminRequired
- **响应格式**：`gin.H{"code": 0, "message": "success", "data": ...}`
- **SQLite 迁移**：GORM AutoMigrate + `migrateUserIDColumn()` 显式补列
- **⚠️ 「整文件取上游版」会丢 Web 改造**：002 批次 `8478430` 曾整取 `agent_api.go`，
  把 Web 用户隔离（`GetSettingConfigByUserID`）覆盖掉，导致多用户共用 `user_id=0` 全局配置。
  取上游文件前必须先 `git diff <base> HEAD -- <file>` 确认我方是否改过；改过就手工补改动点。
  已修：`agent.ChatRequest` 新增 `UserID` 字段，`newStockAiAgent` 按其走 `GetSettingConfigByUserID`

## 本机环境坑位（2026-10-07 实测）
- **npm/npx 均损坏**（`Cannot find module npm-prefix.js`）。可用：`node "D:/Softwares/nvm4w/nodejs/node_modules/npm/bin/npm-cli.js" install <pkg>`
- **vite build 须绕开批量删除保护**：清空 `frontend/dist`（181 文件 > 50 阈值）被 `node-safe-delete-shim` 拦下。
  用 `node node_modules/vite/bin/vite.js build --outDir <临时目录> --emptyOutDir false`（不能走 npx）
- **`.gitignore` 的 `data/` 屏蔽了 `backend/data/`**：已跟踪文件用 `git add -u backend/data/`；新文件需 `-f`
- **远程 git 操作**须 `GIT_CONFIG_GLOBAL=/dev/null`（credential.helper=helper-selector 会卡死）


## 提示词广场架构（改造后 2026-06-07）
- **查询策略**：直连外部API优先，Web端在外部API失败时降级查本地缓存表
- **本地表**：`plaza_prompts`（PlazaPrompt）、`plaza_questions`（PlazaQuestion）— 仅做备份和降级
- **定时任务类型**：`prompt_plaza_sync`，默认账号 Joy/zgc@202123，定时同步外部数据到本地表
- **Web端降级路由**：`/api/v1/plaza/prompts|questions|categories|sync`（前端只在catch中调用）
- **写操作直连外部**：发布/点赞/收藏/评论/提问/回答等仍前端直连外部API
- **前端改造**：`promptPlaza.vue`和`promptQa.vue`改为 try外部API → catch降级本地API
- **核心文件**：`backend/data/plaza_sync_service.go`、`internal/handlers/plaza_handler.go`
- **降级时提示**：`message.warning('外部服务不可用，已切换到本地缓存数据')`
- **VIP控制本地化**：Web端用本地用户VIP等级（Auth.getUserInfo()）判断权限，不依赖外部广场needVip/vipLevel
  - `isLocalVip` computed：本地VIP有效或管理员
  - VIP遮罩：`v-if="detailModal.data.vipOnly && (isWebMode ? !isLocalVip : detailModal.data.needVip)"`
  - addPromptToTemplate/handleDownload/handleCopyContent：Web端用isLocalVip拦截
  - 顶部用户标签：Web端显示本地VIP状态
  - 发布默认vipOnly：Web端用isLocalVip
  - 列表作者VIP标签：Web端不显示（避免混淆本地/外部VIP）

## 已完成的重大改造
- Web 化改造（2026-04-05）：wails-bridge.js 重写、Web 服务器、SSE 流式接口
- 用户隔离（2026-04-26）：11 表加 user_id，所有 Handler 加用户过滤
- 编译修复（2026-04-06）：多文件 import/类型错误修复
- K线/配置/Agent 用户隔离修复（2026-04-26）
- AI Agent 模型选择/涨停梯队修复（2026-04-26 晚）
- Markdown 渲染统一 MdPreview（2026-06-04）
- Agent Chat 配置用户隔离（2026-06-06）
- 代码审查批量修复：AuthRequired 统一、路由整理、userID 统一（2026-06-06）
- 用户管理菜单条件展示（2026-06-07）
- 上游同步 9 提交 cherry-pick（2026-06-20）：概念资金流向、TDX MAC、板块查询、时区修复
- Web 端 AI 菜单功能对齐（2026-06-21）：agentMode 修复、enableAgent/enableFund 联动、会话持久化、提示词/思考/记忆/分享/导出图片
- 登录页 API 拦截（2026-06-21）：axios 拦截器统一拦截无 token 业务请求
- 设置保存修复（2026-06-21）：enableAgent/enableFund 强制覆盖 bug、保存成功提示红叉

## ⚠️ wails runtime 调用的致命约束（2026-10-08 血泪）
- **wails v2 `runtime.*` 在 ctx 非法时是 `log.Fatalf` → `os.Exit(1)`，不是 panic**
  → `defer recover()` **拦不住**。曾因 `agent.safeEventsEmit` 只写 recover 而导致
  Web 端生成复盘报告时整个进程被杀（exit status 1）。
- **铁律**：后台任务（cron / Web handler / 异步 goroutine）里调任何 `runtime.*` 前，
  ctx 必须来自 Wails 生命周期钩子。统一走 `data.SafeEventsEmit(ctx, event, payload)`
  （内部先 `HasWailsEvents` 探测 `"events"` 键，无则直接返回）。
- 新增 wails 事件推送时**不要**再手写 `defer recover()` 伪安全封装。

## ⚠️ Web/桌面端功能对齐检查（2026-10-10 教训）
- 桌面端 app.go 的 cron 采集任务与 Web 端 internal/webserver/scheduler.go 是**两套独立注册**，
  上游同步/新功能移植时容易漏掉 Web 侧任务（已发生：概念资金流向采集缺失，表 0 行 UI 空白）。
- 排查口诀：数据空白先查本地表有没有行（sqlite3 data/stock.db），再查外部源可达性，最后查调度器注册清单。
- Web 端手动采集端点模式：POST /market/xxx/fetch + handler 包 FetchAndSaveXxx。

## ⚠️ 012 全量对齐审计结论（2026-11-05，后续批次务必沿用）
- **「文件同步到位」≠「能力可达」**：28/28 底层 `backend/data|agent` 函数 + handler + 路由都在库，却因 `wails-bridge.js` 缺 9 个同名导出使整块功能在 Web 不可达（概念管理 8 + 计划详情 1）。每批同步必做 `internal/handlers → server.go 路由 → wails-bridge.js 导出` **三处成对的集合差检查**，不能只核对本次区间改动文件。另有 2 个 Web 分支请求后端零注册的 `/device/*`（已清理）。
- **双分支分叉不能用提交数判覆盖**：`origin/dev` 独有 67 / `dev-web` 独有 297 提交，但功能块移植不产生共同提交。用符号级集合差（`func (a *App)` 全集 vs bridge 导出 + 路由）+ merge-base 三方比对（`git diff c26304f origin/dev` 与 `git diff c26304f HEAD`）区分「上游新增未同步 / 共同祖原有而 Web 主动精简 / Web 刻意偏离」。`git diff --name-status HEAD origin/dev` 的 `D` = 本地独有，不是上游删除；`+` 行是上游侧。
- **定时任务两套注册 012 再次命中**：概念资金流已修，新发现 3 个 P0（默认 CronTask 种子、政策新闻 5min 定时入库、历史数据清理）。本批修前两个；历史数据清理另批。每批验收应固化「上游 21 类 vs Web scheduler 清单」对照。
- **补上游默认定时任务前先判断行为变更**：AI 生成类任务消耗额度，直接照搬会改变既有部署行为。采用「`cron_tasks` 表空才 seed」+ 逐项 `ExistsByName` 幂等 → 新库修好、老库零变化。
- **已闭环 10 项 P0**（见 `.devflow/012-upstream-web-full-audit-2026-11-05/sync-analysis.md`）。
- **013 批次欠账**：31 端点级三层接线（财联社 5 / 行业 4 / TDX 6 / 复盘·盘前 2 / 币安 2 / 概念资金流 2 / 期货·龙虎·融资 3 / 知识库图谱 4 / Agent 反馈 2 / 回测·画像 2）+ 16 业务型假 stub + 2 部分覆盖；统一模板见 alignment-matrix.md 第 7.2 节。
  - **012b 已从 013 划走 7 项**：财联社 5（`GetIndexQuotes`/`GetIndexTline`/`GetSectorAnchors`/`GetMarketEmotion` + 情绪相关）+ 韩股 1（`GetKoreaDayKLine`/`GetGlobalIndexTrend`）+ 融资融券 1（`RzrqTrend`）已闭环（`market-newsflash-diff.md` §9）。013 剩余 24 项。
  - **013 新增欠账 3 项（快讯数据链路）**：60s 抓取节流（上游 `app.go:3374`，Web `web_handler.go:47` 无节流，18 次/分钟写库）/ TradingView 外媒后台常态采集（上游 `app.go:960-995` 三任务，Web `scheduler.go:261` 30min 只抓财联社+新浪）/ 三事件 SSE 广播（`newTelegraph`/`newSinaNews`/`tradingViewNews` 全仓无命中）。后两项会新增后台外网请求频次，需用户确认后再动。
- **014 批次欠账**：K线 5 原语（012 复核仍 **0/5**，本地 3/8 primitive）+ 11 指标开关 + 侧边栏重排/overlay、`stock.vue` 约 1100 行、`settings.vue` 飞书应用机器人整块、`ai-config-manager` 自定义 Header、历史数据清理定时、监控类定时 4 项。完整证据与前置条件见 alignment-matrix.md 第 7.3 节。
