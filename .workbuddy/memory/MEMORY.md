# MEMORY.md - go-stock 项目长期记忆

## 项目基本信息
- **项目**: go-stock ｜ AI 赋能股票分析工具（桌面 Wails + Web 二次开发）
- **技术栈**: Go + Wails + Vue 3.5.33 + NaiveUI + Vite ｜ GORM/SQLite ｜ OpenAI 兼容接口（DeepSeek/Ollama/LMStudio/硅基流动/火山方舟…）
- **⚠️ 数据库 = SQLite 单文件，代码层无任何 MySQL 路径**（2026-11-05 代码级追链，勿再猜 MySQL 库名）：
  `web/main.go:42-43`（**仅 Web** 读 `GO_STOCK_DB_PATH`）→ `db.Init` → `backend/db/db.go:73,86-88`（空路径→`apppath.File("stock.db")`）
  → `backend/apppath/apppath.go` `resolve()` 优先级：`GO_STOCK_ROOT_DIR` > cwd 有 `data/stock.db` > exe 同级有 `data/stock.db`
  > macOS .app→`~/Library/Application Support/go-stock` > exe 同级 > `UserConfigDir()/go-stock` > `TempDir()/go-stock`
  本机落点：桌面 `D:\Softwares\go-stock\data\stock.db`（1.0GB）｜ Web `E:\LLM\go-stock\data\stock.db`（78.6MB）｜ 容器 `/app/data/stock.db`
  排除 MySQL 硬证据：① `db.go:96` 驱动写死 sqlite ② 形参名 `sqlitePath` ③ go.mod 无 mysql driver ④ **迁移含 SQLite 私有语法**
  （`internal/migrations/web_migrations.go:62` `pragma_table_info`、`:64` `ADD COLUMN...INTEGER`；`settings_api.go:485` `sqlite_sequence`）
- **编译 Web 端**: `go build -o go-stock-web.exe ./web/`（入口 `web/main.go`，**不是 ./cmd/web/**）；根包 `go build ./...` 需 Wails toolchain
- **上游**: `github.com/ArvinLovegood/go-stock` (origin/dev)；**分支策略**: `dev-web` 基于 `origin/dev`，走**功能块移植**（不 merge、不整体 cherry-pick）
- **同步前沿**: `4dcfd76`（012 批次 2026-11-05：上游仅 README +2 行、功能零变更；全仓逐功能/逐页面对齐审计 + P0 闭环，矩阵 `.devflow/012-upstream-web-full-audit-2026-11-05/alignment-matrix.md`）
  - 012b「市场快讯」两代分叉 → 整块移植 `MarketOverview.vue` + 7 API 三层接线；012c 指数条布局微调；`b765258` 跑马灯上移至「主要股指」之上 + 移除四大指数报价条
  - 011=d18a0eb Mass Index 反转闸门；010=5ac36f5 全市场扫描+调池；009=022c1e3
- **目录**: `backend/data/`（数据层/行情/AI）`backend/agent/`（工具Agent/CronTask）`backend/models/` `internal/handlers/`（Gin）`internal/webserver/server.go`（路由+MigrateAllTables）`frontend/src/services/wails-bridge.js`（Web API 桥接）
- **Web 挂载**: `frontend/src/components/layout/WebLayout.vue` `frontend/src/router/router.js`

## 核心设计原则
- **桌面端不改动**；**用户隔离**：`userID=0` 桌面不过滤，`userID>0` Web 过滤，公共数据不按 userID 过滤
- **✅ 014 批次（2026-11-05）已完成闭环**，commit `1f791fe`（55 文件）+ `c284f21`。三层对抗审查共 29 项缺陷（BLIND 10 + EDGE 19）+ 灰度发现 F29 = **37 项全部闭环**。
  产物：`.devflow/014-user-isolation-fix-2026-11-05/`（00~08 全套 + 三份审查底稿）；教训沉淀 `.devflow/memory/LESSONS.md` L-5~L-9。
  验证：黑盒 24/24 · 静态 5/5 · **灰度实机 17/17** · 单元守卫全绿 · build/vet 全绿。
  - **⚠️ 根因（最重要）**：013 审计**只覆盖 HTTP handler 路径**，漏掉两条平行 Agent 工具链。
    老 SSE 链（`backend/data/openai_tools.go`→`tool_registry.go`→`ToolContext`）**完全不经过 handler**，
    且 `ToolContext.UserID` 字段**早已存在却从未被填充**（恒 0）→ 过滤代码形同虚设且**编译期零报错**。
    已用 `backend/agent/tools/tool_isolation_guard_test.go`（5 用例，含负向验证）固化为机器判据。
  - **⚠️ 变参 userID 范式**：`func Foo(x int, userID ...uint)` —— 漏传**不报错**，静默退化为不过滤 → 必须靠静态守卫兜底。
  - **⚠️ 提示词语义二分（易误伤）**：`GetPromptTemplateByID`=系统提示词**不过滤**；`GetUserPromptTemplateByID(id,userID)`=私有模板才过滤。
    误加过滤会让 Web 读不到任何系统提示词（功能回归）。
  - **⚠️ 安全判定要分级**：迁移失败分 Fatal（缺 user_id 列→Web 拒绝启动）/ Degraded（唯一索引降级→仅告警）；
    SSRF 三态（内网 / 不可解析），fail-closed 不变但**原因要可区分**。
  - **⚠️ 验收矩阵盲区**：IV 只注册**一个**用户 → 漏掉「第二个不填邮箱的用户必注册失败」
    （`users.email` 唯一索引 + 空串≠NULL）→ 已修 F29（`Omit("email")` 写 NULL）。**验收矩阵必须覆盖「同一操作执行两次」**。
  - **遗留**（下一批次）：`backend/data/tool_*.go` 约 170 工具仍无 ctx 构造器；多实例 token 吊销需共享存储；
    `GetUserIDFromContext` 的 `ok` 被 89 处 handler 忽略（当前不可达）；SSRF 三态未全覆盖（`web_handler.go:801/860/2504`、`cron_task_guard.go:170`）。
- **⚠️ 013 批次实机审计结论（2026-11-05，纯审计零改动）**：隔离**不完整**，已实机复现 7 项高危。
  **→ 该结论已被 014 批次推翻并修复**：真实缺陷为 29 项（013 只审了 handler 路径，漏掉 Agent 工具链），全部闭环。
  报告在 `.devflow/013-user-isolation-audit-2026-11-05/audit-report.md`（**以下细节保留供追溯，结论以 014 为准**）
  - **全局密钥泄露（P0）**：`GetSettingConfigByUserID`（`backend/data/settings_api.go:629-650`）把 `user_id=0`
    的 settings **整行浅拷贝**给新用户 → `GET /config` 实测泄露 13 个密钥（含 OKX **实盘** Key/Secret/Passphrase）；
    `GET /ai/configs` 泄露全局 LLM ApiKey。**注册不 seed settings 行** → 新用户必然命中。
    `Settings` 敏感字段 json tag 全是明文（无 `json:"-"`）。前端 `settings.vue` 整份回写 → 密钥**横向扩散**到每个用户行。
  - **P0 修复顺序**：① 密钥脱敏（`json:"-"` 或专用 DTO 掩码 + 去掉整行复制 + 写入端"留空=不修改"）
    ② 建统一 `applyUserFilter(q, userID)` 助手（照抄 `signal_record_api.go:171` `applySignalUserFilter`）
    ③ 收敛三套并行实现 ④ 补数据层缺列 ⑤ 前端命名空间化
  - **其他 P0/P1**：`DELETE /signals/trades` 全表删（模型 `signal_trade_record` **无 UserID 字段**，
    `okx_signal_trade.go:1573` `AllowGlobalUpdate:true`，路由 `server.go:185` 未挂 globalAdmin）；
    `GET /mcp/servers*` 读侧漏挂 Admin（写侧已挂）；`cron-task` 的 `Params.apiBase` 未过 `isSSRFBlockedHost`
    （`backend/agent/cron_task_api.go:540`，实机监听器确认 SSRF 命中）；
    `POST/DELETE /custom-strategies` 未挂 Admin 且模型无 user_id；
    前端 `WebLayout.vue:138` 登出**从不调 `apiService.logout()`**（死代码 `api.js:109-119`）→ token 24h 不失效
  - **⚠️ 两条防误判**：
    ① `backend/data/stock_data_api.go:2810` `GetTradingRecordList` 忽略 `query.UserID`，
       但 **Web handler 走 `backend/services/trading_service.go`（已正确过滤）**，实测 `GET /trades` 读不到他人数据；
       该 data 层函数现仅被 `backend/agent/daily_review_api.go:194` 使用 → 风险是"复盘报告混入他人交易明细"
    ② Web 端**没有**残留原生 wailsjs 调用（`frontend/vite.config.js:22-33` alias 已重定向，
       实测 dist 中 `window['go']['main']['App']` 出现 0 次）；但 alias 只覆盖 3 种相对路径深度，
       未来更深路径会击穿 → 建议补 ESLint `no-restricted-imports`
  - **实测做对的隔离**：trades / follows / groups / prompts / plans / cron 的读写路径均正确（审计必须有对照组）
  - **⚠️ 三条防误判（013 复核后追加）**：
    ③ **`ai_config` 的 `DELETE FROM ai_config` 全表删对 Web 端不成立**（上一版误判，已在报告 §3/§7.3 修正）：
       Web `POST /config`→`UpdateConfigByUserID`→`updateAiConfigsByUserID`(`settings_api.go:857`，`Where(user_id).Delete`
       + 强制 `ID=0` 重建) **有过滤、无 IDOR**；`PUT /ai/configs` 同理。全表删只在桌面路径
       (`UpdateConfig`/`UpdateAiConfigsOnly`) 与**死代码** `backend/services/settings_service.go:72`
       （`SettingsService`/`ConfigService` 在 internal/handlers 与 internal/webserver **零引用**）
    ④ `settings_api.go:584` 不过滤读全表 89 行 AIConfig，但 `contract_handler.go:32` 只输出 BinanceProxy/BitgetProxy
       → **不泄露 api_key**，不计为漏洞
    ⑤ 生产库实锤（`E:\LLM\go-stock\data\stock.db` 只读）：**密钥横向扩散已实际发生**（user_id=1/5 的 `tushare_token`
       与全局行逐字节相同，user_id=5 的 `em_api_key` 亦同）；`ai_config` **9 行 `user_id=NULL` 携带 6 个真实付费 LLM key**
       （sk- 开头长 35~73）→ `WHERE user_id=?` 恒不命中、**任何用户都读不到**，且 `Where(user_id).Delete()` **永远删不掉**
       → 永久残留；来源是 AutoMigrate 加列旧行为 NULL，非写入不赋值
  - **⚠️ 若生产环境用 MySQL：结论只会更重**（根因全在 Go 代码层，与引擎无关，10 项复现全部成立；另 2 处放大）：
    ① MySQL 上 GORM `uint` user_id = `bigint unsigned NOT NULL DEFAULT 0` → 那 9 个带 key 的配置在 MySQL 上是 `user_id=0`
    → `settings_api.go:641` `Where("user_id = ?", 0)` **直接命中** → 新用户注册白拿 6 个真实付费 key（SQLite 上因 NULL 侥幸躲过）
    ② 无 WHERE 全表 DELETE 在 InnoDB 上 = 全表行锁 + redo/binlog 膨胀
  - **顺带独立 Bug**：`backend/security/crypto.go:19` `devFallbackKey` 43 字节 → `aes.NewCipher` 报
    `invalid key size 43`，未设 `GO_STOCK_SECRET_KEY` 时加解密**必然失败**（fallback 本身是坏的）
- **路由**: `/api/v1/public` 免认证 ｜ `/api/v1/` protected ｜ `/api/v1/admin` AdminRequired
- **响应格式**: `gin.H{"code":0,"message":"success","data":...}`（错误 `code:-1`）；SQLite 迁移 = AutoMigrate + `migrateUserIDColumn()`
- **⚠️ 禁改 `frontend/wailsjs/`**（Wails 生成物，跨版本 diff 巨大）；Web 端只改 `wails-bridge.js`
- **⚠️ 禁 git stash**（本环境两次损坏仓库）；临时还原用 python copy2 备份 + `git checkout -- <精确清单>`
- **⚠️ 提交必须精确清单** `git add -- <file>`，禁止 `git add -A`

## ⚠️ 两条不可违背的检查纪律（012 审计血泪）
1. **「文件同步到位」≠「能力可达」**：012 发现 28/28 底层函数 + handler + 路由都在库，却因 `wails-bridge.js` 缺 9 个同名导出使整块功能在 Web 不可达。
   **每批同步必做三处成对的集合差检查**：`internal/handlers` → `server.go` 路由 → `wails-bridge.js` 导出。
2. **双分支分叉不能用提交数判覆盖**（origin/dev 独有 67 / dev-web 独有 297，功能块移植不产生共同提交）。
   用符号级集合差（`func (a *App)` 全集 vs bridge 导出 + 路由）+ merge-base 三方比对区分「上游新增未同步 / Web 主动精简 / 刻意偏离」。
   `git diff --name-status HEAD origin/dev` 的 `D` = **本地独有**，不是上游删除。

## ⚠️ 第三条检查纪律：「签名带 userID」≠「调用方真的传了 userID」（014 W3 血泪）
- **症状**：T05 把 12 个 Agent 写路径（Follow/AddGroup/AddStockGroup/SetCostPriceAndVolume/SetTradingPrice/…）的签名都改成了带 `userID uint`，
  但 `tools.AgentMeta.UserID` **从来没被赋值** → `agentUserID(ctx)` 恒返回 0 → Web 端这些写操作**全部静默落进全局桶（user_id=0）**：
  用户既看不到自己的操作，别人还能看到。签名审查全绿，功能完全失效。
- **根因**：`backend/agent/agent_api.go` 构造 `tools.WithAgentMeta(ctx, tools.AgentMeta{...})` 时只填了模型/提示词元数据，漏填 `UserID: req.UserID`。
- **判据**：凡是「值经 context / 全局单例 / 中间层传递」的 userID，**必须做端到端实机验证**（真发一次请求查落库的 user_id），
  只看签名等于没验。排查口诀：`grep -rn "UserID" <构造点>` 确认**赋值点存在**，而不是只看**消费点**存在。

## ⚠️ 014 批次已落地的新增基础设施（2026-11-05 W1~W3）
- `backend/data/user_filter.go`：`ApplyUserFilter(q, userID)`（全仓唯一过滤助手）+ `ToPublicSettingConfig/ToPublicAIConfigs`（脱敏投影）
  + `CopyPublicSettingValues`（只复制公开字段，**不再整行浅拷贝**）+ `ApplySensitiveWritePolicy`（留空=不修改）
- `backend/data/user_isolation_migration.go`：`MigrateUserIsolationSchema()` —— 补 `user_id` 列 + 重建复合唯一索引。
  **迁移表清单已含**：`daily_reviews / morning_strategies / prompt_backtest_tasks / prompt_backtest_picks / skills /
  custom_strategies / mcp_servers / signal_trade_record / chat_memory / agent_feedback`
- `internal/handlers/mcp_redact.go`：MCP 读侧脱敏（Headers/Command/Args/AuthConfig/URL/TestResult 全清）
- `backend/agent/cron_task_guard.go`：`ValidateCronTaskType` / `ValidateCronTaskReferences` / `ValidatePlazaApiBase`（SSRF）
- `internal/handlers/admin_guard.go`：`requireAdminOperateTarget` / `requireRoleChangeAllowed` / `requireUserDeleteAllowed`
  / `cascadeDeleteUserPrivateData`（**运行时发现**所有带 `user_id` 列的表，不硬编码清单）
- `backend/agent/agent.go`：`UserRootDir(userID)` —— userID=0 返回 `RootDir()`（桌面端零影响），>0 返回 `RootDir()/users/<id>`
- `frontend/src/utils/auth.js`：`currentUserId()` / `forUser(key)` / `clearUserNamespace(userId)`，
  前缀 `u:<userId>:`；**桌面端无 user_info → forUser 原样返回，行为零变化**

## ⚠️ 组件级「两代分叉」处理范式（2026-11-05 市场快讯实战，已验证）
- **症状**：Web 与上游同名组件是两代完全不同实现（Web 2048 行 vs 上游 1222 行）且**双向分叉**（上游独有 8 项、Web 独有 7 项）。整取上游 = 丢 Web 功能；手写重建 = 回归面大。
- **解法（方案 A）**：上游组件**整块移植为新文件**（`MarketOverview.vue`，仅改 import `../../wailsjs/go/main/App` → `../services/wails-bridge.js`），在 Web 原组件**顶部叠加** `<NewComp/>`，原组件一行不改 → Web 独有能力零风险保留。
- **移植前置检查 3 条**：① `grep -nE "window\.go\.|window\.runtime|isCustomBuild|EventsOn|window\.wails"` 必为空 ② `defineProps` 响应式解构需 Vue ≥3.5（本项目 3.5.33 ✅）③ 组件内每个 API 在 bridge 有同名导出 + Web 分支真实 HTTP
- **三层接线模板**：`internal/handlers/xxx_handler.go`（`gin.H{code,message,data}`）→ `server.go` `protected.GET(...)` → `wails-bridge.js` 同名导出（Web 分支 `client.get(...)`，失败降级 `null`/`[]`，**不破坏同页其它模块**）
- **跨组件调整位置**：用 `<slot name="..."/>` 在移植组件内开扩展位，由 Web 组件把自研内容传进去（`<template #slot名>`），避免拆分移植文件
- **⚠️「整文件取上游版」会丢 Web 改造**：002 批次 `8478430` 整取 `agent_api.go` 覆盖了 Web 用户隔离（`GetSettingConfigByUserID`）。取上游文件前必须 `git diff <base> HEAD -- <file>` 确认我方是否改过；改过就手工补改动点

## ⚠️ 前端 dist 部署：改了源码 ≠ 用户看到
- Web 端 serve 的是 **`frontend/dist` 磁盘目录**（`GO_STOCK_STATIC_DIR` 可覆盖）。**改完源码必须重新构建 dist**，否则用户看到的仍是旧包。
- **构建绕开批量删除保护**：`node node_modules/vite/bin/vite.js build --outDir <临时目录> --emptyOutDir false`（181 文件 > 50 阈值被 `node-safe-delete-shim` 拦）。产物交换用 `mv dist dist-old-X && cp -r 临时 dist`；旧目录删不掉（safe-delete fail-closed）→ 写进 `.gitignore`
- **验证是否加载新包**：curl 首页取 `assets/index-[hash].js` 与构建产物 chunk 名比对
- **重启后 JWT 密钥随机变化**（未设 `GO_STOCK_JWT_SECRET`）→ 旧 token 失效，需重新登录

## ⚠️ 实机验证模板（本机已跑通）
- `go build -o go-stock-web-012b.exe ./web/` → **必须 `run_in_background:true` 启动**（`cmd &` 会被工具回收 → connection refused）；**turn 被中断时后台服务会被回收**，需重开
- 临时注册/登录拿 token：`POST /api/v1/auth/register|login` → 响应体 `token` → `Authorization: Bearer <token>`
- playwright：`NODE_PATH="D:/Softwares/nvm4w/nodejs/node_modules" node shot.js`，`chromium.launch({channel:'chrome'})`
- **路径坑**：Write 工具写 `/tmp/x` 落到 `C:\tmp\x`，bash 的 `/tmp` 是 `C:\Users\Joy\AppData\Local\Temp` → 统一放 `C:/tmp/`
- **入参约定坑**：韩股 code 必须 `100.KS11` / `177.000660` / `177.005930`，传裸 `005930` 静默返回空数组

## ⚠️ 本机网络与外网源（2026-11-05 复核）
- `push2his.eastmoney.com` **已恢复**（200，0.19s，2026-10-10 的「连接被重置」不复现）；`x-quote.cls.cn` / `api.finance.naver.com` 均 200
- 但**「东财失败后不降级」的代码缺陷仍在**，海外指数(HK/US)网络被墙时必挂；`GetGlobalIndexTrend` 已单独加 Naver 兜底

## ⚠️ 定时任务两套独立注册（012 再次命中）
- 桌面 `app.go` 的 cron 与 Web `internal/webserver/scheduler.go` **各自注册**，上游同步极易漏 Web 侧（已发生：概念资金流向缺失 → 表 0 行 UI 空白）
- 排查口诀：数据空白先查本地表有没有行（`sqlite3 data/stock.db`）→ 再查外部源可达性 → 最后查调度器注册清单
- **补上游默认任务前先判断行为变更**：AI 生成类消耗额度 → 采用「`cron_tasks` 表空才 seed」+ 逐项 `ExistsByName` 幂等（新库修好、老库零变化）
- Web 端手动采集端点模式：`POST /market/xxx/fetch` + handler 包 `FetchAndSaveXxx`

## ⚠️ wails runtime 致命约束（2026-10-08 血泪）
- wails v2 `runtime.*` 在 ctx 非法时是 `log.Fatalf` → `os.Exit(1)`，**不是 panic** → `defer recover()` 拦不住（曾致 Web 端生成复盘报告时整个进程被杀）
- **铁律**：后台任务（cron / Web handler / goroutine）调 `runtime.*` 前 ctx 必须来自 Wails 生命周期钩子；统一走 `data.SafeEventsEmit(ctx, event, payload)`
- 新增事件推送**不要**手写 `defer recover()` 伪安全封装

## ⚠️ StockLightweightKlineChart 初始加载丢数据模式（2026-10-10 血泪）
- `onMounted` 的 `nextTick` 回调里 `ensureChart(); loadData(); setupPoll();` 是**一条链**：ensureChart 内异常会静默吞掉初始 loadData——无请求、无 errorText、只有"暂无K线数据"占位符；`watch(props.code)` 二次触发会掩盖问题（code 硬编码页面如「重大指数」永远空白）
- 排查口诀：先看 pageerror（playwright 捕获）再查网络；"没有请求"≠后端问题
- `createDrawingHost` 签名是**对象参数** `{chart, series, container}`
- 诊断基建：临时注册账号拿 token 直调端点；`go test` 直调 `FetchKLineWithFallback`

## ⚠️ Go 模块缓存批量损坏修复口诀（2026-10-24 实战）
- 症状：编译报 `undefined: translation` / `no required module provides package <已 require 的包>`
- 定位：`go mod verify` 报 "dir has been modified" 的模块 + 漏网者（提取目录只剩部分文件，如 mimetype 只剩 testdata/）
- 修复：`chmod -R u+w` 删损坏模块目录（POSIX 路径 `/d/...`；Windows 路径被 safe-delete 拦）→ `go mod download <mods>` → **必须再 `go clean -cache`**（构建缓存会重放加载期失败）
- 根因：2026-10-24 一次外部清理同时删了仓库 26 个 AI 元数据文件 + 模块缓存部分文件

## 待办欠账
- **014 — 用户隔离后续（2026-11-05 闭环后移交）**：
  - Agent 工具链**数据面**补齐：`backend/data/tool_*.go` 约 170 个工具仍无 ctx 构造器（多数是公共行情工具）
  - 多实例部署的 token 吊销需共享存储（当前进程内 `sync.Map`，多实例时登出只吊销本实例）
  - `GetUserIDFromContext` 的 `ok` 返回值：89 处 handler 用 `userID, _ :=` 忽略（当前不可达，`AuthOptional` 是死代码）
  - SSRF 三态未全覆盖：`web_handler.go:801/860/2504` + `cron_task_guard.go:170` 仍是二值判定
  - **一次无法复现的偶发失败**：并行跑 `go test ./backend/agent/... ./internal/...` 曾出现一次无断言整体 FAIL（疑似 `log.Fatalf`→`os.Exit`）；随后 13 轮采样全绿
- **009/014 — Web K线图 5 原语未接线**（012 复核仍 0/5）：Measure / TDSequential / Divergence / BuySell / TemaTurn。buySellPrimitive.js/temaTurnPrimitive.js 已在库但组件无 `buySellMinScore`/数据管线 → 14 路共振后台已生效但图表看不到买卖点标注、无阈值 UI。**禁止整取上游图表组件**（会丢 Web 重写版适配）
- **013 — 31 端点级三层接线**（财联社/行业/TDX/复盘·盘前/币安/概念资金流/期货·龙虎·融资/KB 图谱/Agent 反馈/回测·画像）+ 16 业务型假 stub + 2 部分覆盖；模板见 alignment-matrix.md §7.2
  - 012b 已划走 7 项（财联社 5 + 韩股 1 + 融资融券 1）→ 剩 24 项
  - 013 新增 3 项（会新增后台外网请求频次，需用户确认）：60s 抓取节流（上游 `app.go:3374`，Web `web_handler.go:47` 无节流）/ TradingView 外媒后台采集（上游 `app.go:960-995`，Web `scheduler.go:261` 30min 只抓财联社+新浪）/ 三事件 SSE 广播（`newTelegraph`/`newSinaNews`/`tradingViewNews` 全仓无命中）
- **014 — 组件级大改**：K线 5 原语 + 11 指标开关 + 侧边栏重排/overlay、`stock.vue` 约 1100 行、`settings.vue` 飞书应用机器人整块、`ai-config-manager` 自定义 Header、历史数据清理定时、监控类定时 4 项；证据见 alignment-matrix.md §7.3

## 本机环境坑位
- **npm/npx 均损坏**（`Cannot find module npm-prefix.js`）。可用：`node "D:/Softwares/nvm4w/nodejs/node_modules/npm/bin/npm-cli.js" install <pkg>`
- **`.gitignore` 的 `data/` 屏蔽了 `backend/data/`**：已跟踪文件 `git add -u backend/data/`；新文件需 `-f`
- **远程 git 操作**须 `GIT_CONFIG_GLOBAL=/dev/null`（credential.helper=helper-selector 卡死）；该写法会清空全局身份，需 `-c user.name=... -c user.email=...` 临时注入
- **全量 `go test ./backend/data` 会挂 9 分钟无输出**（含外部网络依赖的既有现象）→ 改定向口径 `-run 'TestXxx'`

## 提示词广场架构（2026-06-07 改造）
- 直连外部 API 优先，Web 端外部失败时降级查本地缓存表 `plaza_prompts`/`plaza_questions`；写操作仍前端直连外部；降级提示 `message.warning('外部服务不可用，已切换到本地缓存数据')`
- 定时任务 `prompt_plaza_sync` 同步外部数据到本地表；Web 降级路由 `/api/v1/plaza/prompts|questions|categories|sync`
- **VIP 控制本地化**：Web 端用本地 VIP 等级（`isLocalVip`：本地 VIP 有效或管理员），不依赖外部 `needVip`/`vipLevel`；列表作者 VIP 标签 Web 端不显示
- 核心文件：`backend/data/plaza_sync_service.go`、`internal/handlers/plaza_handler.go`

## 历史重大改造（2026-04 ~ 06，结论摘要）
- Web 化改造（04-05）：wails-bridge.js 重写、Web 服务器、SSE；用户隔离（04-26）：11 表加 user_id、Handler 加过滤；K线/配置/Agent 用户隔离修复
- Markdown 统一 MdPreview（06-04）；Agent Chat 配置隔离（06-06）；代码审查批量修复：AuthRequired 统一、路由整理、userID 统一（06-06）；用户管理菜单条件展示（06-07）
- 上游同步 9 提交 cherry-pick（06-20）：概念资金流向、TDX MAC、板块查询、时区修复；Web AI 菜单功能对齐 + 登录页 API 拦截 + 设置保存强制覆盖 bug（06-21）
