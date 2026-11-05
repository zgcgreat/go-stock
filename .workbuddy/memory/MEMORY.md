# MEMORY.md - go-stock 项目长期记忆

> 详细审计报告与批次产物在 `.devflow/<req-id>/`；本文件只留**跨批次仍生效**的结论。

## 项目基本信息
- **项目**: go-stock ｜ AI 赋能股票分析工具（桌面 Wails + Web 二次开发）
- **技术栈**: Go + Wails + Vue 3.5.33 + NaiveUI + Vite ｜ GORM/SQLite ｜ OpenAI 兼容接口（DeepSeek/Ollama/LMStudio/硅基流动/火山方舟…）
- **⚠️ 数据库 = SQLite 单文件，代码层无任何 MySQL 路径**（勿再猜 MySQL 库名）：
  `web/main.go`（仅 Web 读 `GO_STOCK_DB_PATH`）→ `db.Init` → `backend/db/db.go` → `backend/apppath` `resolve()`：
  `GO_STOCK_ROOT_DIR` > cwd 有 `data/stock.db` > exe 同级有 `data/stock.db`（macOS 再退 `~/Library/Application Support/go-stock`）
  本机落点：桌面 `D:\Softwares\go-stock\data\stock.db`（1.0GB）｜ Web `E:\LLM\go-stock\data\stock.db`（78.6MB）｜ 容器 `/app/data/stock.db`
  排除 MySQL 硬证据：① 驱动写死 sqlite ② 形参名 `sqlitePath` ③ go.mod 无 mysql driver ④ 迁移含 SQLite 私有语法（`pragma_table_info` / `sqlite_sequence`）
- **编译 Web 端**: `go build -o go-stock-web.exe ./web/`（入口 `web/main.go`，**不是 ./cmd/web/**）；根包 `go build ./...` 需 Wails toolchain
- **上游**: `github.com/ArvinLovegood/go-stock` (origin/dev)；**分支策略**: `dev-web` 基于 `origin/dev`，走**功能块移植**（不 merge、不整体 cherry-pick）
- **同步前沿**: `4dcfd76`（012 批次：上游仅 README +2 行、功能零变更）；011=d18a0eb；010=5ac36f5；009=022c1e3
- **目录**: `backend/data/`（数据层/行情/AI）`backend/agent/`（工具Agent/CronTask）`backend/models/` `internal/handlers/`（Gin）`internal/webserver/server.go`（路由+MigrateAllTables）`frontend/src/services/wails-bridge.js`（Web API 桥接）

## 核心设计原则
- **桌面端不改动**；**用户隔离**：`userID=0` 桌面不过滤，`userID>0` Web 过滤，公共数据不按 userID 过滤
- **路由**: `/api/v1/public` 免认证 ｜ `/api/v1/` protected ｜ `/api/v1/admin` AdminRequired
- **响应格式**: `gin.H{"code":0,"message":"success","data":...}`（错误 `code:-1`）；SQLite 迁移 = AutoMigrate + `migrateUserIDColumn()`
- **⚠️ 禁改 `frontend/wailsjs/`**（Wails 生成物，跨版本 diff 巨大）；Web 端只改 `wails-bridge.js`
- **⚠️ 禁 git stash**（本环境两次损坏仓库）；临时还原用 python copy2 备份 + `git checkout -- <精确清单>`
- **⚠️ 提交必须精确清单** `git add -- <file>`，禁止 `git add -A`

## ⚠️ 四条不可违背的检查纪律
1. **「文件同步到位」≠「能力可达」**（012 血泪）：012 发现 28/28 底层函数 + handler + 路由都在库，却因 `wails-bridge.js` 缺 9 个同名导出使整块功能在 Web 不可达。
   **每批同步必做三处成对的集合差检查**：`internal/handlers` → `server.go` 路由 → `wails-bridge.js` 导出。
2. **双分支分叉不能用提交数判覆盖**（origin/dev 独有 67 / dev-web 独有 297，功能块移植不产生共同提交）。
   用符号级集合差（`func (a *App)` 全集 vs bridge 导出 + 路由）+ merge-base 三方比对区分「上游新增未同步 / Web 主动精简 / 刻意偏离」。
   `git diff --name-status HEAD origin/dev` 的 `D` = **本地独有**，不是上游删除。
3. **「签名带 userID」≠「调用方真的传了 userID」**（014 W3 血泪）：12 个 Agent 写路径签名都改成带 `userID uint`，
   但 `tools.AgentMeta.UserID` 从未被赋值 → `agentUserID(ctx)` 恒返回 0 → Web 端写操作**全部静默落进全局桶**。
   根因：`backend/agent/agent_api.go` 构造 `tools.WithAgentMeta(ctx, tools.AgentMeta{...})` 时漏填 `UserID: req.UserID`。
   **判据**：凡「值经 context / 中间层传递」的 userID，**必须端到端实机验证**（真发请求查落库 user_id）；
   排查口诀：`grep -rn "UserID" <构造点>` 确认**赋值点存在**，而非只看消费点。
4. **审查守卫自己也要被审查**（014 第二轮血泪）：`tool_isolation_guard_test.go` 的 `toolBlock` 用 `strings.Index(src, "\"ToolName\"")` 定位，
   会先命中**描述字符串**里的工具名 → 块边界错位 → 断言**静默跳过**（显示 PASS 实则啥也没查）。
   **任何基于文本定位的守卫必须做负向验证**：人为破坏目标 → 守卫必须 FAIL 并指出位置。恒真的守卫比没守卫更危险。

## ⚠️ 014 批次已落地的基础设施（Web 用户隔离）
- `backend/data/user_filter.go`：`ApplyUserFilter(q, userID)`（全仓唯一过滤助手）+ `ToPublicSettingConfig/ToPublicAIConfigs`（脱敏投影）
  + `CopyPublicSettingValues`（只复制公开字段，**不整行浅拷贝**）+ `ApplySensitiveWritePolicy`（留空=不修改）
- `backend/data/user_isolation_migration.go`：`MigrateUserIsolationSchema()` —— 补 `user_id` 列 + 重建复合唯一索引；
  迁移表清单含 `daily_reviews / morning_strategies / prompt_backtest_tasks / prompt_backtest_picks / skills /
  custom_strategies / mcp_servers / signal_trade_record / chat_memory / agent_feedback / ai_recommend_backtest`
- `internal/handlers/mcp_redact.go`：MCP 读侧脱敏（Headers/Command/Args/AuthConfig/URL/TestResult 全清）
- `backend/agent/cron_task_guard.go`：`ValidateCronTaskType` / `ValidateCronTaskReferences` / `ValidateCronTaskApiBase`（创建期 SSRF）/ `ValidatePlazaApiBase`（执行期 SSRF）
- `internal/handlers/admin_guard.go`：`requireAdminOperateTarget` / `requireRoleChangeAllowed` / `requireUserDeleteAllowed`
  / `cascadeDeleteUserPrivateData`（**运行时发现**所有带 `user_id` 列的表，不硬编码清单）
- `backend/agent/agent.go`：`UserRootDir(userID)` —— userID=0 返回 `RootDir()`（桌面端零影响），>0 返回 `RootDir()/users/<id>`
- `frontend/src/utils/auth.js`：`currentUserId()` / `forUser(key)` / `scopedKey(key)` / `clearUserNamespace(userId)`，
  前缀 `u:<userId>:`；**桌面端无 user_info → forUser 原样返回，行为零变化**
- **⚠️ 无主键模型的更新写法**：`data.FollowedStock` 无 ID 字段，`db.Dao.Model(&x).Updates()` 必被 GORM 拒绝
  （"WHERE conditions required"）→ 必须显式 `Where(...)` 定位，且**不要丢弃 error**（否则接口 200 但数据没落库）

## ⚠️ 组件级「两代分叉」处理范式（2026-11-05 市场快讯实战，已验证）
- **症状**：Web 与上游同名组件是两代完全不同实现（Web 2048 行 vs 上游 1222 行）且**双向分叉**（上游独有 8 项、Web 独有 7 项）。
  整取上游 = 丢 Web 功能；手写重建 = 回归面大。
- **解法（方案 A）**：上游组件**整块移植为新文件**（`MarketOverview.vue`，仅改 import `../../wailsjs/go/main/App` → `../services/wails-bridge.js`），
  在 Web 原组件**顶部叠加** `<NewComp/>`，原组件一行不改 → Web 独有能力零风险保留。
- **移植前置检查 3 条**：① `grep -nE "window\.go\.|window\.runtime|isCustomBuild|EventsOn|window\.wails"` 必为空
  ② `defineProps` 响应式解构需 Vue ≥3.5（本项目 3.5.33 ✅）③ 组件内每个 API 在 bridge 有同名导出 + Web 分支真实 HTTP
- **三层接线模板**：`internal/handlers/xxx_handler.go`（`gin.H{code,message,data}`）→ `server.go` `protected.GET(...)`
  → `wails-bridge.js` 同名导出（Web 分支 `client.get(...)`，失败降级 `null`/`[]`，**不破坏同页其它模块**）
- **跨组件调位置用 `<slot>`**：移植文件内开 `<slot name="xxx" />`，由 Web 组件用 `<template #xxx>` 传内容，避免拆分移植文件
- **⚠️「整文件取上游版」会丢 Web 改造**：002 批次 `8478430` 整取 `agent_api.go` 覆盖了 Web 用户隔离。
  取上游文件前必须 `git diff <base> HEAD -- <file>` 确认我方是否改过；改过就手工补改动点

## ⚠️ 前端 dist 部署：改了源码 ≠ 用户看到
- Web 端 serve 的是 **`frontend/dist` 磁盘目录**（`GO_STOCK_STATIC_DIR` 可覆盖）。**改完源码必须重新构建 dist**。
- **构建绕开批量删除保护**：`node node_modules/vite/bin/vite.js build --outDir <临时目录> --emptyOutDir false`（181 文件 > 50 阈值被 `node-safe-delete-shim` 拦）。
  产物交换用 `mv dist dist-old-X && cp -r 临时 dist`；旧目录删不掉（safe-delete fail-closed）→ 写进 `.gitignore`（`dist-old-*/`）
- **验证是否加载新包**：curl 首页取 `assets/index-[hash].js` 与构建产物 chunk 名比对
- **重启后 JWT 密钥随机变化**（未设 `GO_STOCK_JWT_SECRET`）→ 旧 token 失效，需重新登录

## ⚠️ 实机验证模板（本机已跑通）
- `go build -o go-stock-web-xxx.exe ./web/` → **必须 `run_in_background:true` 启动**（`cmd &` 会被工具回收 → connection refused）；
  **turn 被中断时后台服务会被回收**，需重开；重启前 `taskkill //PID <pid> //F`（`tasklist | grep` 找 PID）
- 临时注册/登录拿 token：`POST /api/v1/auth/register|login` → 响应体 `token`（顶层，不是 data.token）→ `Authorization: Bearer <token>`
- playwright：`NODE_PATH="D:/Softwares/nvm4w/nodejs/node_modules" node shot.js`，`chromium.launch({channel:'chrome'})`；
  **`waitUntil:'networkidle'` 会超时**（页面有 60s 定时轮询）→ 用 `domcontentloaded`；
  **localStorage 访问前必须先 `page.goto(真实 origin)`**，否则 SecurityError
- **路径坑**：Write 工具写 `/tmp/x` 落到 `C:\tmp\x`，bash 的 `/tmp` 是 `C:\Users\Joy\AppData\Local\Temp` → 统一放 `C:/tmp/`
- **入参约定坑**：韩股 code 必须 `100.KS11` / `177.000660` / `177.005930`，传裸 `005930` 静默返回空数组

## ⚠️ 定时任务两套独立注册
- 桌面 `app.go` 的 cron 与 Web `internal/webserver/scheduler.go` **各自注册**，上游同步极易漏 Web 侧
- **执行器 switch 分支与白名单必须双向一致**：`executeTaskByType` 的 case 与 `SupportedCronTaskTypes` 缺一即「任务能创建但每次执行必失败」
  （已发生：`recommend_backtest` / `daily_review` / `morning_strategy` 三类全失效，桌面+Web 双端）。
  仓库有守卫测试 `backend/agent/cron_task_guard_test.go`（用 go/ast 解析 switch 分支比对白名单）
- 排查口诀：数据空白先查本地表有没有行 → 再查外部源可达性 → 最后查调度器注册清单
- **补上游默认任务前先判断行为变更**：AI 生成类消耗额度 → 「`cron_tasks` 表空才 seed」+ 逐项 `ExistsByName` 幂等

## ⚠️ wails runtime 致命约束（2026-10-08 血泪）
- wails v2 `runtime.*` 在 ctx 非法时是 `log.Fatalf` → `os.Exit(1)`，**不是 panic** → `defer recover()` 拦不住
- **铁律**：后台任务（cron / Web handler / goroutine）调 `runtime.*` 前 ctx 必须来自 Wails 生命周期钩子；统一走 `data.SafeEventsEmit(ctx, event, payload)`
- 新增事件推送**不要**手写 `defer recover()` 伪安全封装

## ⚠️ 其他已踩过的坑
- **StockLightweightKlineChart 初始加载丢数据**：`onMounted` 的 `nextTick` 回调里 `ensureChart(); loadData(); setupPoll();` 是一条链，
  ensureChart 内异常会静默吞掉初始 loadData。排查：先看 pageerror 再查网络；"没有请求"≠后端问题
- **Go 模块缓存批量损坏**：编译报 `undefined: xxx` / `no required module provides package` → `go mod verify` 定位 →
  `chmod -R u+w` 删损坏模块目录 → `go mod download <mods>` → **必须再 `go clean -cache`**（构建缓存会重放加载期失败）
- **`gofmt -l` 在本仓误报 CRLF 文件**（`core.autocrlf=true`，索引存 LF / 工作区 CRLF）。
  判断自己的改动是否合规：`sed 's/\r$//' f > /tmp/x.go && gofmt -d /tmp/x.go`
- **不要对 `internal/handlers/web_handler.go` 跑 `gofmt -w`**：该文件有大量历史空格缩进，全文件重排产生 155/153 行噪声

## 待办欠账
- **009/014 — Web K线图 5 原语未接线**（012 复核仍 0/5）：Measure / TDSequential / Divergence / BuySell / TemaTurn。
  14 路共振后台已生效但图表看不到买卖点标注。**禁止整取上游图表组件**（会丢 Web 重写版适配）
- **013 — 24 项端点级三层接线欠账**（012b 划走 7 项后剩余）+ 16 业务型假 stub；模板见 `.devflow/012-.../alignment-matrix.md` §7.2
  - 013 新增 3 项（新增后台外网请求频次，需用户确认）：60s 抓取节流 / TradingView 外媒后台采集 / 三事件 SSE 广播
- **014 — 组件级大改**：K线 5 原语 + 11 指标开关 + 侧边栏重排/overlay、`stock.vue` 约 1100 行、`settings.vue` 飞书应用机器人整块、
  `ai-config-manager` 自定义 Header、历史数据清理定时、监控类定时 4 项；证据见 alignment-matrix.md §7.3
- **014 第二轮移交（P2）**：GAP-03 迁移跨引擎可移植性（硬编码 sqlite_master/pragma_table_info）｜ GAP-06 文件型存储迁移脚本与归属清单｜
  `backend/data/tool_daily_operation_plan.go` 写路径归属（`:91`/`:248`/`:472`/`:518`）

## 本机环境坑位
- **npm/npx 均损坏**（`Cannot find module npm-prefix.js`）。可用：`node "D:/Softwares/nvm4w/nodejs/node_modules/npm/bin/npm-cli.js" install <pkg>`
- **`.gitignore` 的 `data/` 屏蔽了 `backend/data/`**：已跟踪文件 `git add -u backend/data/`；新文件需 `-f`
- **远程 git 操作**须 `GIT_CONFIG_GLOBAL=/dev/null`（credential.helper=helper-selector 卡死）；该写法会清空全局身份，
  需 `-c user.name="Joy.com" -c user.email="1107630485@qq.com" commit` 临时注入
- **全量 `go test ./backend/data` 会挂 9 分钟无输出**（含外部网络依赖的既有现象）→ 改定向口径 `-run 'TestXxx'`

## 提示词广场架构（2026-06-07 改造）
- 直连外部 API 优先，Web 端外部失败时降级查本地缓存表 `plaza_prompts`/`plaza_questions`；写操作仍前端直连外部
- 定时任务 `prompt_plaza_sync` 同步外部数据到本地表；Web 降级路由 `/api/v1/plaza/prompts|questions|categories|sync`
- **VIP 控制本地化**：Web 端用本地 VIP 等级（`isLocalVip`），不依赖外部 `needVip`/`vipLevel`；列表作者 VIP 标签 Web 端不显示
- **广场凭据必须命名空间化**：账号/明文密码/会话 Token 一律走 `scopedKey()`（014 GAP-05 教训）
- 核心文件：`backend/data/plaza_sync_service.go`、`internal/handlers/plaza_handler.go`

## 历史重大改造（2026-04 ~ 06，结论摘要）
- Web 化改造（04-05）：wails-bridge.js 重写、Web 服务器、SSE；用户隔离（04-26）：11 表加 user_id、Handler 加过滤
- Markdown 统一 MdPreview（06-04）；Agent Chat 配置隔离（06-06）；代码审查批量修复：AuthRequired 统一、路由整理、userID 统一
- 上游同步 9 提交 cherry-pick（06-20）：概念资金流向、TDX MAC、板块查询、时区修复；Web AI 菜单功能对齐（06-21）
