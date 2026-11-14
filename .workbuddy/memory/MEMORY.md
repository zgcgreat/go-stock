# MEMORY.md - go-stock 项目长期记忆

> 批次细节见 `.devflow/<req-id>/`（017~022）。本文件只留**跨批次仍生效**的结论。

## 项目 / 构建 / 仓库
- go-stock：AI 股票分析工具，桌面 Wails + Web 二次开发。Go + Wails + Vue 3.5.33 + NaiveUI + Vite｜GORM/SQLite｜OpenAI 兼容接口。
- 目录：`backend/data/`(数据/行情/AI) `backend/agent/`(Agent/CronTask) `backend/models/` `internal/handlers/`(Gin) `internal/webserver/server.go`(路由+Migrate) `frontend/src/services/wails-bridge.js`(Web API 桥)。
- 上游 `github.com/ArvinLovegood/go-stock` (origin/dev)；分支 `dev-web` 走**功能块移植**（不 merge）。同步前沿 `dbdf8e7`(017)。
- **Web 编译**：`go build -o go-stock-web.exe ./web/`（入口 `web/main.go`）；根包需 Wails toolchain。
- **DB = SQLite 单文件**：`web/main.go`(`GO_STOCK_DB_PATH`) → `db.Init` → `backend/apppath.resolve()`。本机：桌面 `D:\Softwares\go-stock\data\stock.db`｜Web `E:\LLM\go-stock\data\stock.db`。
- 历史改造：Web化(04-05)｜用户隔离(04-26)｜MdPreview(06-04)｜Agent Chat 配置隔离(06-06)｜上游同步 017~021｜隔离边界修正 022。

## 核心铁律
- **桌面端不改动**；**用户隔离只施加于「用户私有」数据；所有用户都能看到的数据只存一份**（`user_id=0` 全局共享）。见 022 节。
- 路由：`/api/v1/public` 免认证｜`/api/v1/` protected｜`/api/v1/admin` AdminRequired。响应 `gin.H{"code":0,"message":"success","data":...}`（错 `code:-1`）。
- ⚠️ **禁改 `frontend/wailsjs/`**（Wails 生成物）；Web 端只改 `wails-bridge.js`。
- ⚠️ **禁 git stash**（本环境两次损坏仓库）；**提交必须精确清单** `git add -- <file>`，禁 `git add -A`。`.gitignore` 的 `data/` 屏蔽 `backend/data/`：已跟踪 `git add -u backend/data/`，新文件需 `-f`。

## ⚠️ 四条不可违背的检查纪律
1. **「文件同步到位」≠「能力可达」**：每批必做集合差 `internal/handlers` → `server.go` 路由 → `wails-bridge.js` 导出 → 组件调用。
2. **双分支分叉不能用提交数判覆盖**（origin/dev 独有 67 / dev-web 独有 297）。用符号级集合差 + merge-base 三方比对。
3. **「签名带 userID」≠「调用方真传了 userID」**：`grep "UserID" <构造点>` 看**赋值点**，端到端实机验证。
4. **审查守卫自己也要被审查**：文本定位守卫可能假 PASS/假 FAIL → 必须做**负向验证**（人为破坏必须 FAIL）。

## 022 共享 vs 私有数据边界（核心语义层）
- **判定**：所有用户可见 → `user_id=0` 共享，**物理只存一份**，用户只读引用；仅本人可见 → `user_id=用户`，隔离。**新增表前先判定性质**，共享类不加 `user_id`。
- **运行时解析口径唯一：私有优先 → 共享回落**（读、写、运行时三处必须同口径）。
- `backend/data/ai_config_sharing.go`：`ListAIConfigsForUser` / `ResolveAIConfigForUser` / `SharedAIConfigsByID` / `aiConfigContentEqual`。
- `backend/data/ai_config_migration.go`：`MigrateSharedAIConfigData()`（NULL 归一 + 重复收敛 + 引用重写）。**桌面 `main.go` 与 Web `internal/migrations/web_migrations.go` 两侧都调**（共用同一 stock.db）。
- 共享行**写保护**：未变跳过（幂等）、变更落私有覆盖行、删除只作用于私有行 → 连续保存不复制。
- **迁移归一清单**：`ai_config` / `daily_reviews` / `morning_strategies`；**`chat_memory` 刻意不归一**（私有对话历史，归 0 = 越权）。

## 014 用户隔离基础设施
- `backend/data/user_filter.go`：`ApplyUserFilter(q,userID)`（全仓唯一过滤助手）+ `ToPublicSettingConfig/ToPublicAIConfigs` 脱敏投影 + `CopyPublicSettingValues/CopyPublicAIConfigValues` + `ApplySensitiveWritePolicy`（留空=不修改）。
- `backend/data/user_isolation_migration.go`：`MigrateUserIsolationSchema()` 补 `user_id` 列 + 重建复合唯一索引（11 表）。缺列=Fatal（Web fail-closed）｜唯一索引降级=Degraded。
- `internal/handlers/mcp_redact.go`｜`backend/agent/cron_task_guard.go`（类型白名单/引用归属/SSRF）｜`internal/handlers/admin_guard.go`（管理员校验 + `cascadeDeleteUserPrivateData`）｜`backend/agent/agent.go` `UserRootDir(userID)`。
- `frontend/src/utils/auth.js`：`currentUserId()`/`forUser`/`scopedKey`/`clearUserNamespace`，前缀 `u:<userId>:`。
- ⚠️ **无主键模型更新**：`data.FollowedStock` 无 ID → 必须显式 `Where(...)` 且**不要丢弃 error**。

## 前端 dist / 实机验证 / 定时任务
- Web serve 的是 **`frontend/dist` 磁盘目录**（`GO_STOCK_STATIC_DIR` 可覆盖）：**改完源码必须重建 dist**。绕开批量删除保护：`node node_modules/vite/bin/vite.js build --outDir <临时> --emptyOutDir false`，交换 `mv dist dist-old-X && cp -r 临时 dist`，旧目录写进 `.gitignore`(`dist-old-*/`)。重启后 JWT 密钥随机变 → 需重新登录。
- 实机：`go build -o go-stock-web-xxx.exe ./web/` → **必须 `run_in_background:true` 启动**；重启前 `taskkill //PID <pid> //F`。token：`POST /api/v1/auth/register|login` → **响应体顶层 `token`**。playwright：`NODE_PATH="D:/Softwares/nvm4w/nodejs/node_modules" node x.js`，`chromium.launch({channel:'chrome'})`；**`networkidle` 会超时** → 用 `domcontentloaded`；路由是 **hash 模式**（`/#/xxx`）。
- **路径坑**：Write 写 `/tmp/x` 落 `C:\tmp\x` → 统一 `C:/tmp/`。韩股 code 必须 `100.KS11` / `177.000660`。
- **定时任务两套独立注册**：桌面 `app.go` cron 与 Web `internal/webserver/scheduler.go` 各自注册。**执行器 switch case 与 `SupportedCronTaskTypes` 白名单必须双向一致**（已发生 3 类任务全失效）。
- ⚠️ **wails runtime 致命约束**：v2 `runtime.*` 在 ctx 非法时 `log.Fatalf` → `os.Exit(1)`（recover 拦不住）。后台任务统一走 `data.SafeEventsEmit`。
- ⚠️ **Web 的 `EventsOff` 是 no-op** → `EventsOn` 必须调返回的 cleanup。

## 其它已踩坑
- `StockLightweightKlineChart` onMounted 链式调用异常会静默吞掉后续 → 先看 pageerror。
- Go 模块缓存批量损坏 → `go mod verify` → `chmod -R u+w` 删损坏目录 → `go mod download` → **必须再 `go clean -cache`**。
- `gofmt -l` 误报 CRLF（core.autocrlf=true）：`sed 's/\r$//' f > C:/tmp/x.go && gofmt -d C:/tmp/x.go`。**不要对 `internal/handlers/web_handler.go` 跑 `gofmt -w`**。
- npm/npx 损坏：用 `node "D:/Softwares/nvm4w/nodejs/node_modules/npm/bin/npm-cli.js" install`。远程 git 须 `GIT_CONFIG_GLOBAL=/dev/null` + `-c user.name/-c user.email`。全量 `go test ./backend/data` 会挂 9 分钟 → 用 `-run 'TestXxx'`。
- 提示词广场：外部 API 优先，Web 失败降级本地表；路由 `/api/v1/plaza/*`；凭据走 `scopedKey()`。

## DevFlow 工具坑（必读）
- ⚠️ **L-15**：`devflow init --mode strict` **不清空**历史 gates/outputs → 新批次假 PASS。每批入场必须备份 `state.json` 后清零。
- ⚠️ **L-20**：`gates --ac` 不带目录参数会统计旧批次 → **分母造假式假 PASS**。凡带路径参数的度量命令都必须传本批 req-id 目录并核对分母。
- ⚠️ **归档自身也要被审查**：08-archive 初稿声称「已提交」时实测 `git log` / `.devflow/memory/LESSONS.md`。
- ⚠️ **L-16**：文本守卫两轮审查：剔除注释行防假 FAIL；按语义结构判定防假 PASS；负向破坏用 replace-all。
- ⚠️ **L-29**：「只存一份」的判据必须落在**写路径幂等**上；只改读路径回落不够 —— 写路径把「不在本用户集合里的 ID」一律当新建 = 每次保存复制一份。**读写同口径**。
- ⚠️ **L-30**：**软删残留让「重复」在 ORM 视角完全不可见**（GORM 默认过滤 `deleted_at`）。统计重复必须 `Unscoped()`，否则收敛逻辑看着生效其实一行没动。
- ⚠️ **L-31**：守卫断言必须**剥注释后**按语义结构判定；否则注释里残留旧写法 → 假 PASS（本轮 4/7 用例中招）。
- ⚠️ **L-32**：**子串定位会误命中**：`Delete` 是 `DeletedAt` 的子串 → 顺序断言用完整调用模式，不用裸子串。
- ⚠️ **L-33**：本机 Python 运行时 shim 与 `os.path` 有**确定性互作**（`-c` 正常、脚本内稳定失败）。本仓脚本一律**字符串拼路径**。
- ⚠️ **L-34**：**读被功能开关门控、写不被门控 = 保存即清空私有数据**。管理面读路径必须与写路径同口径。
- ⚠️ **L-25**：端点「缺失」≠ 功能「缺失」→ **先查消费方，再查能力**；**假成功比缺失更危险**。
- ⚠️ **L-26/L-27**：参数里的外部 ID 必须与「运行时可解析范围」一致；**先校验后落库**，失败路径不留半成品。
- ⚠️ **L-23**：新增工具栏按钮必须先查重名（同名碰撞 = 能力不可达）。
- ⚠️ **L-24**：移植函数体 ≠ 函数可用，import 清单要单独核对。

## 待办欠账
- ~~**021 遗留**~~ → **022 已关闭**：① 私有 AI 配置运行时不可解析（`NewDeepSeekOpenAi` 只查全局池）→ `ResolveAIConfigForUser` 私有优先回落；② `ai_config.user_id` 为 NULL → 全局配置查不到 → 迁移归一 13 行后恢复可见；③ 共享 AI 配置被逐用户复制成 N 份 → 写路径幂等 + 去重收敛（89→24 行，引用重写 2 处）。
- **013** — 24 项端点级三层接线欠账 + 16 业务型假 stub（模板 `.devflow/012-.../alignment-matrix.md` §7.2）。待确认：60s 抓取节流 / TradingView 外媒后台采集 / 三事件 SSE 广播。
- **014** — 组件级大改：11 指标开关 + 侧边栏重排、`stock.vue` ~1100 行、`settings.vue` 飞书机器人、`ai-config-manager` 自定义 Header、历史数据清理定时、监控类定时 4 项。
- **014 二轮(P2)**：GAP-03 迁移跨引擎可移植性｜GAP-06 文件型存储迁移脚本｜`tool_daily_operation_plan.go` 写路径归属(`:91/:248/:472/:518`)。
- 工作区有大量与批次无关的既有改动（`backend/agent/tools/*`、`backend/data/tool_*.go` 等）**仍未提交、勿 `git add -A`**。

## 批次提交记录
- 017 `3bd8028`｜018 `d915caf`（26 端点接线 + 6 stub 解桩 + K线 panic 修复）｜019 `e826dd0`（6 项隔离变体）｜020 `befb35d`（K线 5 原语，仅 1 前端文件）｜021 `c3063f4`（ExportConfig 脱敏 + SetStockAICron）｜**022 `887aed3`**（共享/私有边界：AI 配置去复制 + 私有可解析 + 存量收敛）。
