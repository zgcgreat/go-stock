# MEMORY.md - go-stock 项目长期记忆

> 批次细节见 `.devflow/<req-id>/`（017~026）。本文件只留**跨批次仍生效**的结论。

## 项目 / 构建 / 仓库
- go-stock：AI 股票分析工具，桌面 Wails + Web 二次开发。Go + Wails + Vue 3.5.33 + NaiveUI + Vite｜GORM/SQLite｜OpenAI 兼容接口。
- 目录：`backend/data/`(数据/行情/AI) `backend/agent/`(Agent/CronTask) `backend/models/` `internal/handlers/`(Gin) `internal/webserver/server.go`(路由+Migrate) `frontend/src/services/wails-bridge.js`(Web API 桥)。
- 上游 `github.com/ArvinLovegood/go-stock` (origin/dev)；分支 `dev-web` 走**功能块移植**（不 merge）。同步前沿 `dbdf8e7`(017)。
- **Web 编译**：`go build -o go-stock-web.exe ./web/`（入口 `web/main.go`）；根包需 Wails toolchain。
- **DB = SQLite 单文件**：`web/main.go`(`GO_STOCK_DB_PATH`) → `db.Init` → `backend/apppath.resolve()`。本机：桌面 `D:\Softwares\go-stock\data\stock.db`｜Web `E:\LLM\go-stock\data\stock.db`。
- 历史改造：Web化(04-05)｜用户隔离(04-26)｜MdPreview(06-04)｜Agent Chat 配置隔离(06-06)｜上游同步 017~021｜隔离边界修正 022~026。

## 核心铁律
- **桌面端不改动**；**用户隔离只施加于「用户私有」数据；所有用户都能看到的数据只存一份**（`user_id=0` 全局共享）。
- 路由：`/api/v1/public` 免认证｜`/api/v1/` protected｜`/api/v1/admin` AdminRequired。响应 `gin.H{"code":0,"message":"success","data":...}`（错 `code:-1`）。
- ⚠️ **禁改 `frontend/wailsjs/`**（Wails 生成物）；Web 端只改 `wails-bridge.js`。
- ⚠️ **禁 git stash**（本环境两次损坏仓库）；**提交必须精确清单** `git add -- <file>`，禁 `git add -A`。`.gitignore` 的 `data/` 屏蔽 `backend/data/`：已跟踪 `git add -u backend/data/`，新文件需 `-f`。
- ⚠️ **「归档自称已提交」不可信** —— 必须实测 `git log` / `.devflow/memory/LESSONS.md`。

## ⚠️ 五条不可违背的检查纪律
1. **「文件同步到位」≠「能力可达」**：每批必做集合差 `internal/handlers` → `server.go` 路由 → `wails-bridge.js` 导出 → 组件调用。
2. **双分支分叉不能用提交数判覆盖**（origin/dev 独有 67 / dev-web 独有 297）。用符号级集合差 + merge-base 三方比对。
3. **「签名带 userID」≠「调用方真传了 userID」**：看**赋值点**而非签名。
   变体：实例持有 userID ≠ 方法体真用了它；Agent 工具用无 ctx 构造器 → 天然拿不到 userID；**组合式函数内的局部函数未导出 ≠ 组件可用**。
4. **审查守卫自己也要被审查**：文本定位守卫可能假 PASS/假 FAIL → 必须做**负向验证**（人为破坏必须 FAIL）。
5. **数据定性先于加列**：先判「读路径是否可见给他人」，共享型 → 写路径落 `user_id=0`；私有型 → 落用户 ID。**先加 user_id 列再补归属注入 = 可能制造副本**（023/025 各犯一次）。

## 隔离语义核心（022~026 收敛结论）
- **判定**：所有用户可见 → `user_id=0` 共享，**物理只存一份**；仅本人可见 → `user_id=用户`，隔离。**新增表前先判定性质**。
- **运行时解析口径唯一：私有优先 → 共享回落**（读、写、运行时三处必须同口径）。
  `data.ResolveAIConfigForUser` / `data.ResolvePromptTemplateForUser`（模板三级：私有 → `user_id=0` 平台预置 → `is_public=true` 公共 → 读不到）。
- **可见性谓词单一来源**：`data.ApplyPromptTemplateVisibility(q, userID)` = `(user_id = ? OR user_id = 0 OR is_public = ?)`；`userID=0`（桌面）不过滤。配套 `PromptTemplateVisibleTo(t, userID)`。
  ⚠️ **两个共享分支不可压成一维**：`user_id=0`=平台预置（无人可改）｜`is_public=true`=发布者公开（**发布者保留写权限**）。
- **共享型三表范式**（写路径恒落 0 + 归属列 json tag `"-"` + 归并迁移）：
  `custom_strategies`(`CustomStrategySharedOwner`)｜`skills`(`SkillSharedOwner`)｜`mcp_servers`(`MCPServerSharedOwner`)。
- ⚠️ **共享型归属列 json tag 必须是 `"-"`**：`ShouldBindJSON` 会绑定可导出字段 → 客户端可伪造 `userId` 写出无主行。私有型归属字段用 `json:"-" form:"-"`。
- **共享行写保护**：未变跳过（幂等）→ 变更落私有覆盖行 → 删除只作用于私有行。**判据必须落在写路径幂等上**。
- **迁移入口**：`data.MigrateSharedAIConfigData()` / `MigrateSharedCustomStrategyData()` / `MigrateSharedConfigData()`
  —— 桌面 `main.go` 与 Web `internal/migrations/web_migrations.go` **两侧都调**（共用同一 stock.db）。
  ⚠️ 统计重复必须 `Unscoped()`（GORM 默认过滤 `deleted_at`）。
- **迁移归一清单**：`ai_config` / `daily_reviews` / `morning_strategies` / `custom_strategies` / `skills` / `mcp_servers`；**`chat_memory` 刻意不归一**（私有对话历史，归 0 = 越权）。
- ⚠️ **Agent 工具层 = 第二套鉴权面**：Web 路由挂 `AdminRequired` ≠ 工具层也拦住。
  `/api/v1/ai/agent-chat` 全体用户可访问 → 写类工具**必须** `NewDataToolWrapperWithCtx` + 门控
  （`data.IsUserAdmin` + `tools.mcpWriteGuard`，fail-closed，桌面 userID=0 放行）。
  `backend/data/user_role.go` 是 backend 层唯一角色判定（`internal/middleware.IsAdmin` 不能被 `backend/agent/tools` 反向依赖，会成环）。
- ⚠️ **缓存键必须含 userID**：引入私有优先后同一 ID 对不同用户结果不同 → 键不含 userID = **缓存串味成越权**。
- ⚠️ **元信息反查必须同口径**：数据按 user_id 过滤了、名称等元信息走全表映射 = 可利用泄露（023 F10）。
- **OKX 流水**：`signal_trade_record` 是私有型；TP/SL 监控是**全局单例**无用户上下文 → 归属靠 `okxTPSLOwnerUserID` 从最近成功开仓流水反查；所有「单日额度」类查询都要带 user_id。

## 025 全表审计结论（19 张带 `user_id` 的表）
- 私有型 12（读写口径一致）｜共享型 4｜**实现有缺陷 3**（025 已修）。
- **`skills` / `mcp_servers` = 共享型**（025 定性纠正）：三处独立证据 —— 路由注释「全局共享配置，写操作需管理员」(`server.go:431/435`)｜写操作挂 `AdminRequired`(`server.go:442/468`)｜Agent 运行时 `GetEnabledSkills()` **不带用户过滤**(`agent.go:857/1458/1491`)。**若按 user_id 过滤，多用户下技能会「凭空消失」。**
- **D-2 越权写（真实可利用，已修）**：`/ai/agent-chat` 全体用户可访问，`agent.go:943` 装配 `GetMCPServerTools` 含 5 个写工具但工具层无门控 → 普通用户经 AI 对话可改写全局 MCP 配置（含 headers 凭据），绕过 `AdminRequired`。修法：`mcpWriteGuard` + 9 工具 ctx 化 + `IsUserAdmin`。
- **D-3（已修）**：`okxTPSLCloseRecord` 不设 UserID → 落 0 → Web 用户看不到自己的止盈止损流水；`okxSignalEntriesToday` 缺 user_id → A 用户占满 B 用户单日开仓额度。

## 026 两条必须记住的语义
- ① **`data.Settings` 不映射 `open_ai_api_key`/`open_ai_base_url`** —— 密钥已迁到 `ai_config` 表；旧版密钥列**只有 `models.OldSettings` 映射** → 它**不是死模型**，别当死代码删。
- ② **`updateMultipleModel()`（`main.go`，调用点已注释）读 settings/ai_config 必须带 `user_id=0`** —— `settings` 表多用户（实测 4 行），`First()` 首行不保证是 user_id=0。
- **`agent_feedback` 是私有型**（question/response 原文入库）→ **绝不能**接桌面端全表版（`app.go:4245/4250` Wails 绑定，保留但 Web 不用）。

## 关键文件索引
- `backend/data/user_filter.go`：`ApplyUserFilter(q,userID)`（全仓唯一过滤助手）+ `ToPublicSettingConfig/ToPublicAIConfigs` 脱敏投影 + `CopyPublic*Values` + `ApplySensitiveWritePolicy`（留空=不修改）。
- `backend/data/user_isolation_migration.go`：`MigrateUserIsolationSchema()` 补 `user_id` 列 + 重建复合唯一索引（11 表）。缺列=Fatal（Web fail-closed）｜唯一索引降级=Degraded。
- `backend/data/ai_config_sharing.go`：`ListAIConfigsForUser` / `ResolveAIConfigForUser` / `SharedAIConfigsByID` / `aiConfigContentEqual`。
- `backend/data/prompt_template_api.go`：`ApplyPromptTemplateVisibility` / `PromptTemplateVisibleTo` / `ResolvePromptTemplateForUser`。
- `backend/data/user_role.go`：`IsUserAdmin(userID)`（fail-closed）。
- `backend/data/fund_data_api.go`：`applyFollowedFundUserScope`（followed_fund 全查询统一过此助手）。
- `backend/data/cron_task_ref_migration.go`：`MigrateCronTaskDanglingAIConfigRefs()`（定时任务悬空 aiConfigId 归一到**该用户首个可解析配置 ID**；**不归 0** —— 0 在 `newStockAiAgent` 里匹配不到任何行）。
- `internal/handlers/mcp_redact.go`｜`backend/agent/cron_task_guard.go`（类型白名单/引用归属/SSRF）｜`internal/handlers/admin_guard.go`（管理员校验 + `cascadeDeleteUserPrivateData`）｜`backend/agent/agent.go` `UserRootDir(userID)`。
- `frontend/src/utils/auth.js`：`currentUserId()`/`forUser`/`scopedKey`/`clearUserNamespace`，前缀 `u:<userId>:`。
- ⚠️ **无主键模型更新**：`data.FollowedStock` 无 ID → 必须显式 `Where(...)` 且**不要丢弃 error**。

## 前端 dist / 实机验证 / 定时任务
- Web serve 的是 **`frontend/dist` 磁盘目录**（`GO_STOCK_STATIC_DIR` 可覆盖）：**改完源码必须重建 dist**。绕开批量删除保护：`node node_modules/vite/bin/vite.js build --outDir <临时> --emptyOutDir false`，交换 `mv dist dist-old-X && cp -r 临时 dist`，旧目录写进 `.gitignore`(`dist-old-*/`)。重启后 JWT 密钥随机变 → 需重新登录。
- 实机：`go build -o go-stock-web-xxx.exe ./web/` → **必须 `run_in_background:true` 启动**（`--port` 参数不生效，默认 8080）；重启前 `taskkill //PID <pid> //F`。token：`POST /api/v1/auth/register|login` → **响应体顶层 `token`**。playwright：`NODE_PATH="D:/Softwares/nvm4w/nodejs/node_modules" node x.js`，`chromium.launch({channel:'chrome'})`；**`networkidle` 会超时** → 用 `domcontentloaded`；路由是 **hash 模式**（`/#/xxx`）。
- **路径坑**：Write 写 `/tmp/x` 落 `C:\tmp\x` → 统一 `C:/tmp/`。韩股 code 必须 `100.KS11` / `177.000660`。
- **定时任务两套独立注册**：桌面 `app.go` cron 与 Web `internal/webserver/scheduler.go` 各自注册。**执行器 switch case 与 `SupportedCronTaskTypes` 白名单必须双向一致**（已发生 3 类任务全失效）。
- ⚠️ **wails runtime 致命约束**：v2 `runtime.*` 在 ctx 非法时 `log.Fatalf` → `os.Exit(1)`（recover 拦不住）。后台任务统一走 `data.SafeEventsEmit`。
- ⚠️ **Web 的 `EventsOff` 是 no-op** → `EventsOn` 必须调返回的 cleanup。

## 其它已踩坑
- `StockLightweightKlineChart` onMounted 链式调用异常会静默吞掉后续 → 先看 pageerror。
- Go 模块缓存批量损坏 → `go mod verify` → `chmod -R u+w` 删损坏目录 → `go mod download` → **必须再 `go clean -cache`**。
- `gofmt -l` 误报 CRLF（core.autocrlf=true）：`sed 's/\r$//' f > C:/tmp/x.go && gofmt -d C:/tmp/x.go`。**不要对 `internal/handlers/web_handler.go` 跑 `gofmt -w`**。
- npm/npx 损坏：用 `node "D:/Softwares/nvm4w/nodejs/node_modules/npm/bin/npm-cli.js" install`。远程 git 须 `GIT_CONFIG_GLOBAL=/dev/null` + `-c user.name/-c user.email`。全量 `go test ./backend/data` 会挂 9 分钟 → 用 `-run 'TestXxx'`。
- **Go 测试必须用 `t.TempDir()` 独立库**（`backend/data` 下既有测试直连生产库 `../../data/stock.db`！别效仿）；驱动名是 `sqlite`（modernc）非 `sqlite3`；需显式 `sqlDB.Close()` 否则 Windows 删临时目录报文件占用。
- ⚠️ **同名近似文件极多**：`FloatingAiAssistant.vue`(旧,47KB) vs `FloatingAgentAssistant.vue`(新,105KB)｜`backend/services/settings_service.go` vs `backend/data/settings_api.go`｜`useAgentStream.js` 内局部函数未导出。**改前必须按路径精确定位，别凭名字认同一**。
- 提示词广场：外部 API 优先，Web 失败降级本地表；路由 `/api/v1/plaza/*`；凭据走 `scopedKey()`。

## DevFlow 教训（压缩索引，详见 `.devflow/memory/LESSONS.md`）
**守卫自身审查（假 PASS/假 FAIL 的来源）**
- **提取失败 → 空串 → 断言恒真**：必须带**提取非空自检**（G00）。Agent 工具是匿名函数注册 → `body()` 提不到 → 用 `region(src,'"工具名"')`。
- **弱断言**：裸子串会被「更长同前缀串」逃逸（`"return q" in b` ← `return q.Where(...)`）→ 断言落到**实际赋值/取值**上。
- **裸子串误命中**：`Delete` 是 `DeletedAt` 的子串 → 用完整调用模式；同函数多处相同子串 → `count>=N` + 分段定位。
- **注释残留**：断言必须**剥注释后按语义结构判定**；`body()` 含签名行 → 用**分支内部的语义锚点**判顺序。
- **定位方向**：注册块/函数体起点**可能在锚点之前** → `Index` 与 `LastIndex` 分别覆盖两种形态。
- **空破坏 = 假绿**：破坏锚点不连续（夹注释）→ `replace` 静默替换 0 次 → 必须校验**内容真变了**。
- **负向脚本禁用下标标识守卫**：新增守卫会让全部下标错位 → 一串假 PASS。改用**守卫名字**查找。
- **负向判定要期望全集命中**（任一命中会放过弱断言）。
- **占位符个数必须 == 参数个数**（L-43）：静态文本断言查不出 → 只有运行测试能抓 → 守卫加 G45。
- **行为级断言要证明「确实被调起」**：只断言「没落库」时「工具根本没被调用」会同样通过 → 配一条日志/trace 正向证据。

**语义与数据判定**
- 「只存一份」的判据落在**写路径幂等**上；写路径把「不在本用户集合里的 ID」一律当新建 = 每次保存复制一份 → **读写同口径**。
- **读被功能开关门控、写不被门控 = 保存即清空私有数据** → 管理面读路径必须与写路径同口径。
- 判「副本」只用凭据相同会大量误报 → 必须叠加**非机密内容实质相同**（逐字符）。
- **外部 ID 必须与「运行时可解析范围」一致**；**先校验后落库**，失败路径不留半成品。
- 端点「缺失」≠ 功能「缺失」→ **先查消费方，再查能力**；**假成功比缺失更危险**。
- 移植函数体 ≠ 函数可用，import 清单要单独核对；新增工具栏按钮先查重名。
- **「死代码」判定必须实测调用方**（grep 全仓符号名），不能凭目录位置猜。

**工具链**
- `devflow init --mode strict` **不清空**历史 gates/outputs → 新批次假 PASS。每批入场备份 `state.json` 后清零。
- `gates --ac` 不带目录参数会统计旧批次 → **分母造假式假 PASS**。凡带路径参数的度量命令必须传本批 req-id 目录并核对分母。
- 本机 Python 运行时 shim 与 `os.path` 有**确定性互作** → 本仓脚本一律**字符串拼路径**。

**027 新增（L-49~L-51）**
- ⚠️ **L-49 负向脚本自身会污染工作区**：`io.open(p,"w").write(c)` 走 8KB 缓冲，**不 close 不落盘**
  → ① 破坏可能没进磁盘（假 PASS 风险）② 恢复写回悬在缓冲区，脚本退出才 flush，最终落盘可能是**破坏版**
  → 后续 dist 重建构建出带缺陷的产物，**实机结论被反转**。
  另：辅助函数**命名与语义相反**（`exists()` 实为「删除并返回是否删成功」）→ 恢复校验一句
  `if not exists(target)` 把**源文件删了**。
  修法：`with io.open(...) as f:` 显式关闭；`file_exists()`/`remove_file()` 分名；负向脚本跑完逐文件比对基线。
- ⚠️ **L-50 行为级断言必须证明「路径确实被走过」**：面板因 **VIP2 门槛**打不开 → 切换模型根本没发生
  → 「无错误」恒真。证据链：`localStorage` 写入 `go-stock-agent-last-model-id` 证明 `aiConfigId` 被赋值过
  → watch 确实执行；再配**负向实机**（破坏版 dist 必须复现缺陷）闭环。
- ⚠️ **L-51 同名近似文件极多**，必须按路径精确定位：`FloatingAiAssistant.vue`(旧) vs
  `FloatingAgentAssistant.vue`(新)｜`backend/services/settings_service.go` vs `backend/data/settings_api.go`｜
  composable 内部局部函数 vs 组件作用域。**「文件是死代码」≠「包是死代码」** —— 必须全仓 grep 每个符号的调用方
  （`backend/services` 整包仍被 4 处真实调用 `GetTradingService`）。

## 待办欠账
- **已关闭**：021→022（私有 AI 配置可解析 / NULL 归一 / 去复制）｜023→024（可见性谓词统一 / custom_strategies 拉回共享型 / 模板反查加用户维度）｜025（三类缺陷）｜026（结构脆弱点收口）。
- **026 遗留（须单列批次）**：`prompt_templates` 的 `is_public` 与 `user_id=0` **语义重构**（只统一了可见性谓词，未动字段语义）｜`signal_record` 拆「信号事实 vs 用户可见性」｜`chat_memory` 71 行 NULL 归属认领（私有对话历史，无法可靠反推，**需产品决策**）｜`ai_config` 4 对「同 key 不同名」保留｜`ai-assistant-web/` 独立服务仍用不过滤的 `GetPromptTemplateByID`（单用户，不在范围）。
  ⚠️ `backend/services/settings_service.go` + `config_service.go` **已于 027 删除**（零调用 + 全表 DELETE 地雷）；
  `backend/services` **整包仍活跃**（`GetTradingService`/`GetQueryBKDictService` 被 4 处调用，隔离口径无误）。
- **前端既有缺陷（023 实机发现，027 已修）**：`FloatingAgentAssistant.vue` 的 `watch(aiConfigId)` 调用未定义的 `modelLabelForConfig`（它是 `useAgentStream.js` 的**内部局部函数**，未导出）→ ReferenceError。修法：`useAgentStream.js` 导出模块级 `resolveModelLabel(options, configId)`，组件与 composable 共用单一来源。
  ⚠️ **两个 Agent 浮窗是不同后端通道，不能删任何一个**：旧 `FloatingAiAssistant`=`SummaryStockNews`（资讯摘要）｜新 `FloatingAgentAssistant`=`ChatWithAgent`（Agent 编排）。027 已把旧浮窗触发条上移到 `calc(50% - 130px)`，与 Agent 助手(50%)、信号监控(50%+130px) 三档错开。
  ⚠️ Agent 助手面板需 **VIP2** 才能打开（`togglePanel` 校验 `vipLevel < 2`）—— 非 VIP 用户做 UI 验证时**面板打不开**属正常，watch 仍在 `onMounted → loadAiConfigs()` 时触发。
- **013** — 24 项端点级三层接线欠账 + 16 业务型假 stub（模板 `.devflow/012-.../alignment-matrix.md` §7.2）。待确认：60s 抓取节流 / TradingView 外媒后台采集 / 三事件 SSE 广播。
- **014** — 组件级大改：11 指标开关 + 侧边栏重排、`stock.vue` ~1100 行、`settings.vue` 飞书机器人、`ai-config-manager` 自定义 Header、历史数据清理定时、监控类定时 4 项。
- **014 二轮(P2)**：GAP-03 迁移跨引擎可移植性｜GAP-06 文件型存储迁移脚本｜`tool_daily_operation_plan.go` 写路径归属(`:91/:248/:472/:518`)。
- 工作区有大量与批次无关的既有改动（`backend/agent/tools/*`、`backend/data/tool_*.go`、部分前端组件）**仍未提交、勿 `git add -A`**。

## 批次提交记录
- 017 `3bd8028`｜018 `d915caf`｜019 `e826dd0`｜020 `befb35d`｜021 `c3063f4`｜022 `887aed3`（共享/私有边界）｜023 `97f9934`（隔离越权修复 5 处 P0 + 副本收敛 + 缓存 userID 维度）｜024 `50d8b16`（可见性口径统一 + custom_strategies 拉回共享型 + 反查加用户维度）｜025 `4256577`（全表隔离审计：skills/mcp_servers 定性纠正 + json tag 阻断伪造归属 + Agent 工具层越权写收口 + OKX TP/SL 归属反查 + 单日开仓额度加用户维度）｜026 `dbf979c`（隔离结构脆弱点收口：agent_feedback Web 读路径接线 + followed_fund data 层加 userID + OldSettings 补 UserID + ai_config Save 回填 created_at + updateMultipleModel 读 settings 加 user_id=0）。
