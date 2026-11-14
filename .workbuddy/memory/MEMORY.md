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

## 025 共享型数据全表定性（2026-11-14 审计结论）
- **全表审计 19 张带 `user_id` 的表**：私有型 12（读写口径一致）｜共享型 4｜**实现有缺陷 3**。
- **`skills` / `mcp_servers` = 共享型**（025 定性纠正，023/024 未覆盖）：
  三处独立证据 —— 路由注释「全局共享配置，写操作需管理员」(`server.go:431/435`)｜
  写操作挂 `AdminRequired`(`server.go:442/468`)｜Agent 运行时 `GetEnabledSkills()` **不带用户过滤**
  (`agent.go:857/1458/1491`)。**若按 user_id 过滤，多用户下技能会「凭空消失」。**
- **共享型三表范式**（写路径恒落 0 + json tag `"-"` + 归并迁移）：
  `custom_strategies`(`CustomStrategySharedOwner`)｜`skills`(`SkillSharedOwner`)｜`mcp_servers`(`MCPServerSharedOwner`)。
- **共享型归属列的 json tag 必须是 `"-"`**：`ShouldBindJSON` 会绑定可导出字段 → 客户端可伪造 `userId` 写出无主行。
  `models.Skill` / `models.MCPServer` 已改（025）；新增共享型表时**直接用 `"-"`**。
- **共享型迁移**：`data.MigrateSharedConfigData()`（改归属 + NULL 归一 + 完全重复合并，幂等）。
  ⚠️ **桌面 `main.go` 与 Web `internal/migrations/web_migrations.go` 两侧都调**（共用同一 stock.db）。
- ⚠️ **Agent 工具层 = 第二套鉴权面**：Web 路由挂 `AdminRequired` ≠ 工具层也拦住。
  `/api/v1/ai/agent-chat` 全体用户可访问 → 写类工具**必须** `NewDataToolWrapperWithCtx` +
  门控（025 新增 `data.IsUserAdmin` + `tools.mcpWriteGuard`，fail-closed，桌面 userID=0 放行）。
- **`backend/data/user_role.go`**：`IsUserAdmin(userID)` —— backend 层唯一的角色判定
  （`internal/middleware.IsAdmin` 不能被 `backend/agent/tools` 反向依赖，会成环）。
- **OKX 流水**：`signal_trade_record` 是私有型；TP/SL 监控是**全局单例**无用户上下文 →
  归属靠 `okxTPSLOwnerUserID` 从最近成功开仓流水反查；所有「单日额度」类查询都要带 user_id。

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
- ⚠️ **L-35**：`body()` 提取的函数体**含签名行** → 用形参名定位顺序 = 恒真假 PASS。顺序断言必须用**分支内部的语义锚点**。
- ⚠️ **L-36**：同函数内多处**相同**子串 → `in` 判定只查一处 = 假 PASS。必须 count≥N + 按语义分段定位。
- ⚠️ **L-37**：破坏锚点**不连续**（中间夹注释行）→ `replace` 静默替换 0 次 = **空破坏 = 假绿**。破坏必须校验内容真变了。
- ⚠️ **L-38**：`rfind` 会命中函数**开头**的同名语句 → 判「末尾语义」用 `find(sub, start)`。
- ⚠️ **L-39**：负向判定要**期望全集命中**（任一命中会放过弱断言）。
- ⚠️ **L-40**：数据按 user_id 过滤了、**名称等元信息走全表** = 同口径漏点（ID 来自客户端 + 全表映射 = 可利用）。
- ⚠️ **L-41**：判「副本」只用凭据相同会大量误报（多配置共用同一 key 是常态）→ 必须叠加非机密内容实质相同。
- ⚠️ **L-42**：**提取失败 → 空串 → 断言恒真** = 假 PASS 的另一条路径。Agent 工具是**匿名函数注册**（工具名=字符串字面量）→ `body()` 提不到 → 改 `region(src,'"工具名"')`；守卫必须带**提取非空自检**（G00）。
- ⚠️ **L-43**：**占位符个数必须 == 参数个数**。024 首版谓词 2 个 `?` 传了 3 个参数 → 运行时 `is_public = 7` → 公开模板对所有人不可见；**静态文本断言查不出**（字符串完全正确），只有运行测试能抓 → 守卫加 G45 + 运行时绑定必须有测试覆盖。
- ⚠️ **L-44**：**「漏了归属注入」≠「应该补上归属注入」** —— 先判定数据性质（读路径是否可见给他人）。共享型 → 写路径必须落 `user_id=0`；私有型 → 才落用户 ID。023 对 `custom_strategies` 判断做反 → 制造副本。
- ⚠️ **L-45**：**子串包含断言会被「更长但同前缀的串」逃逸**（`"return q" in b` ← `return q.Where(...)`）。断言要落到**实际赋值/取值**上；自检问句：把目标换成更长的语义不同的串，断言还抓得住吗？
- ⚠️ **L-25**：端点「缺失」≠ 功能「缺失」→ **先查消费方，再查能力**；**假成功比缺失更危险**。
- ⚠️ **L-26/L-27**：参数里的外部 ID 必须与「运行时可解析范围」一致；**先校验后落库**，失败路径不留半成品。
- ⚠️ **L-23**：新增工具栏按钮必须先查重名（同名碰撞 = 能力不可达）。
- ⚠️ **L-24**：移植函数体 ≠ 函数可用，import 清单要单独核对。

## 023 隔离越权修复 + 共享副本收敛
- **审计推翻了 013/014「隔离已收敛」与 022「共享只存一份已落地」**：实测 5 处 P0 跨用户读写（3 处能读出他人**私有提示词全文**）+ 3 对跨 owner 副本。
- **越权点第四形态**：铁律 3「签名带 userID ≠ 调用方真传了」的**方法级**变体 → **实例持有 userID ≠ 方法体内真的用了它**（`RecommendBacktestApi` 持有 `a.userID` 但查询没加条件）。
- **第四形态之五**：Agent 工具用**无 ctx 版**构造器（`NewDataToolWrapper`）→ 天然拿不到 userID → 须改 `NewDataToolWrapperWithCtx`。
- **Resolve 三级口径**（`data.ResolvePromptTemplateForUser`）：私有(user_id=userID) → 平台预置(user_id=0) → 已发布公共(is_public=true) → 读不到。与 022 `ResolveAIConfigForUser` 同构。
- ⚠️ **缓存键必须含 userID**（`map[promptTemplateCacheKey]{userID,id}`）：引入私有优先后**同一模板 ID 对不同用户结果不同**，键不含 userID = 属主读过一次后他人命中缓存 = **缓存串味成越权**。
- ⚠️ **防伪造归属标签**：归属字段必须 `json:"-" form:"-"`，否则 `ShouldBindQuery` 可被客户端伪造 userId。
- ⚠️ **跨 owner 收敛三条严格判据**：`api_key` 逐字符同 + `extra_headers` 逐字符同 + `aiConfigContentEqual` 非机密字段实质同；**先重写引用后删行**。NULL/`''` 零值差异会让指纹天然不等 → 必须先归一。
- **F10（实机新发现）**：`TemplateBacktestDetail` 空行分支用全表 `promptTemplateNameMap()[id]` 取名 → 传他人私有模板 ID 即可拿到名称 → 改 `promptTemplateNameForUser`（同口径）。
- 迁移幂等实测：二次启动「归一 0 行、收敛重复 0 行」；`ai_config` 24→21 行（9 共享 + 12 私有），**真副本对数 = 0**（粗判据 4 对为「同 key 不同名」，按保守原则保留）。
- 验证体系：守卫 42/42 + 负向 18/18 + Go 测试 4/4 + **Go 测试负向 4/4** + 实机 API 14/14 + Playwright UI 2/2。
- **Go 测试必须用 `t.TempDir()` 独立库**（`backend/data` 下既有测试直连生产库 `../../data/stock.db`！别效仿）；驱动名是 `sqlite`（modernc）非 `sqlite3`；需显式 `sqlDB.Close()` 否则 Windows 删临时目录报文件占用。

## 024 可见性口径统一 + 共享型数据定性纠正
- **审计推翻了 023 的两个隐含判断**：① 同一张 `prompt_templates` 存在 **5 套可见性谓词**（列表 `user_id OR is_public` / data 层 ApplyUserFilter×2 / Resolve 三级 / cron 守卫三元 / 回测全表×2 / 模板名全表映射）；② `custom_strategies` 是「**读公共、写私有、删无校验**」——**「写私有」是 023 亲手引入的回归**。
- ⚠️ **可见性谓词单一来源**：`data.ApplyPromptTemplateVisibility(q, userID)` = `(user_id = ? OR user_id = 0 OR is_public = ?)`；`userID=0`（桌面）不过滤。配套 `data.PromptTemplateVisibleTo(t, userID)`（逐条判断版）。**两个共享分支不可压成一维**：`user_id=0`=平台预置（无人可改）｜`is_public=true`=发布者公开（**发布者保留写权限**）。
- ⚠️ **023 引入的桌面端回归**：`ResolvePromptTemplateForUser` 漏了 `userID==0` 分支 → 桌面端 Agent 选自己私有模板时**系统提示词静默变空** → 024 补「按 ID 直取」，并同步修正 023 的单元测试断言（原断言把 `userID=0` 误当「什么都读不到」）。
- ⚠️ **回测模板引用必须按可见性解析**：`agent.resolveBacktestTemplates(userID, ids)` 逐 ID 走 Resolve，**任一解析不到 → 整体拒绝**（不静默跳过）。顺带修掉 `Count != len(ids)` 在**重复 ID** 时误报「模板不存在」的既有缺陷。
- ⚠️ **`custom_strategies` 定性 = 共享型**（依据链：读路径完全不过滤 + handler 注释「公共数据」+ 路由注释「公共策略池」+ 022 铁律）→ 写路径一律落 `data.CustomStrategySharedOwner = 0`；**撤销 023 的 `UserID: agentUserID(ctx)` 注入**并把注释改写为「显式写 0 并说明理由，避免下批再顺手补上」；写路径按 `(owner,name)` 查重实现**幂等**；删除只允许共享行；迁移 `MigrateSharedCustomStrategyData`（改归属**保留全部行**，仅内容**逐字符全同**才合并）。
- ⚠️ **模板反查必须带用户维度**：`loadPromptTemplatesCached(userID)` 缓存键升维为 `map[uint]...`；`matchPromptTemplateID(prompt, userID)` / `promptTemplateNameMap(userID)` / `computeTemplateStats(rows, withCurve, userID)`。**同时修功能性 bug**：A/B 有内容相同模板时全表反查按遍历顺序命中 → **A 的回测行被归因到 B 的模板 ID**，而统计带 `user_id` 过滤 → **A 的回测统计凭空消失**。
- **F5**：`applySignalUserFilter` 已删除，3 处统一到 `ApplyUserFilter`（全仓唯一过滤助手）。
- **验证体系**：守卫 **45/45**（含 G00 提取非空自检 + G45 占位符校验）｜负向 **35/35** 真实 FAIL｜Go 测试 **9/9**（独立临时库）｜Go 测试负向 **7/7**｜实机 API **14/14**｜迁移**二次启动幂等**（「改归属 1 行」→「0 行/0 行」）｜Playwright UI **3/3**，pageerror 0。
- **UI 证据**：bob 的模板下拉正好 2 项 = `024-PLATFORM-PRESET`（**平台预置可见 = F1 修复的核心**）+ `024-ALICE-PUBLIC`；`024-ALICE-PRIVATE` 不可见。
- **本批抓出的「守卫自身」问题（5 类）**：① **提取失败→空串→恒真**（匿名函数注册，工具名是字面量）② **占位符/参数错位**（静态断言查不出）③ 三处**弱断言**（子串被同前缀长串逃逸）④ 破坏用例自身设计错 2 处 ⑤ 实机脚本设计错 2 处。

## 待办欠账
- ~~**021 遗留**~~ → **022 已关闭**：① 私有 AI 配置运行时不可解析（`NewDeepSeekOpenAi` 只查全局池）→ `ResolveAIConfigForUser` 私有优先回落；② `ai_config.user_id` 为 NULL → 全局配置查不到 → 迁移归一 13 行后恢复可见；③ 共享 AI 配置被逐用户复制成 N 份 → 写路径幂等 + 去重收敛（89→24 行，引用重写 2 处）。
- ~~**023 遗留（已由 024 关闭）~~：`prompt_templates` 双轨统一 → **024 F1 统一可见性谓词**（语义重构仍欠）｜`custom_strategies` 定性 → **024 F3 定为共享型**｜`promptTemplateNameMap`/`loadPromptTemplatesCached` 全表读 → **024 F4 加用户维度**｜`applySignalUserFilter` 重复实现 → **024 F5 收敛**｜回测模板引用全表读 → **024 F2 改按可见性解析**。
- **024 遗留（须单列批次）**：`prompt_templates` 的 `is_public` 与 `user_id=0` **语义重构**（本批只统一了可见性谓词，未动字段语义）｜`custom_strategies` 若要私有化 → 需同步改**读路径 + 前端**（**产品决策**，本批按现状读路径定性对齐写路径）｜`signal_record` 拆「信号事实 vs 用户可见性」｜`chat_memory` 71 行 NULL 归属认领｜`backend/services/settings_service.go` 死代码｜`cron_task id=1` 的 `aiConfigId=173` 悬空（**更早的历史欠账**）｜`ai_config` 4 对「同 key 不同名」保留｜`ai-assistant-web/` 独立服务仍用不过滤的 `GetPromptTemplateByID`（单用户，不在范围）。
- **025 遗留（结构脆弱类，当前不越权但迟早出事）**：`agent_feedback` Web 读路径是**空实现**（能写不能读，需补 `ListFeedbackForUser`/`FeedbackStatsForUser` 隔离变体）｜`followed_fund` data 层 `GetFollowedFund`/`GetFollowedFundPaged` **无 userID 参数**（Web handler 直查兜住，但未来新调用点会泄露）｜`models.OldSettings` 与 `data.Settings` 同表但**无 UserID 字段**（当前只读迁移用，未来误写会清空整行含归属）｜`ai_config` 的 `db.Dao.Save(cfg)` 全列覆盖（隐式依赖前端不回写 `deletedAt`）。
- **前端既有缺陷（023 实机发现，非 023 引入）**：`frontend/src/components/FloatingAgentAssistant.vue:708` 调用 `modelLabelForConfig` 但该文件未定义它 → Agent 助手浮窗 ReferenceError（属 014 组件级欠账）。
- **013** — 24 项端点级三层接线欠账 + 16 业务型假 stub（模板 `.devflow/012-.../alignment-matrix.md` §7.2）。待确认：60s 抓取节流 / TradingView 外媒后台采集 / 三事件 SSE 广播。
- **014** — 组件级大改：11 指标开关 + 侧边栏重排、`stock.vue` ~1100 行、`settings.vue` 飞书机器人、`ai-config-manager` 自定义 Header、历史数据清理定时、监控类定时 4 项。
- **014 二轮(P2)**：GAP-03 迁移跨引擎可移植性｜GAP-06 文件型存储迁移脚本｜`tool_daily_operation_plan.go` 写路径归属(`:91/:248/:472/:518`)。
- 工作区有大量与批次无关的既有改动（`backend/agent/tools/*`、`backend/data/tool_*.go` 等）**仍未提交、勿 `git add -A`**。

## 批次提交记录
- 017 `3bd8028`｜018 `d915caf`（26 端点接线 + 6 stub 解桩 + K线 panic 修复）｜019 `e826dd0`（6 项隔离变体）｜020 `befb35d`（K线 5 原语，仅 1 前端文件）｜021 `c3063f4`（ExportConfig 脱敏 + SetStockAICron）｜022 `887aed3`（共享/私有边界：AI 配置去复制 + 私有可解析 + 存量收敛）｜023 `97f9934`（隔离越权修复：5 处 P0 跨用户读写 + 3 对跨 owner 副本收敛 + 缓存 userID 维度 + F10 名称泄露）｜024 `50d8b16`（可见性口径统一：谓词单一来源 + 回测引用按可见性解析 + custom_strategies 拉回共享型 + 反查加用户维度 + 修正 023 桌面端回归）｜**025 `4256577`**（全表隔离审计 19 表：skills/mcp_servers 定性纠正为共享型 + json tag 阻断伪造归属 + **Agent 工具层越权写收口**（`/ai/agent-chat` 可改全局 MCP 配置）+ OKX TP/SL 流水归属反查 + 单日开仓额度加用户维度）。

