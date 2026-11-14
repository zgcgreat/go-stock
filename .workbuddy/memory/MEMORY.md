# MEMORY.md - go-stock 项目长期记忆

> 批次细节 `.devflow/<req-id>/`(017~031)｜逐日 `.workbuddy/memory/`｜教训全文 `.devflow/memory/LESSONS.md`｜提交哈希 `git log`（均 git 跟踪）。只留**跨批次仍生效**的结论与操作口径；已闭合批次的修复明细见各批次 `08-archive.md`，不在此重复。

## 项目 / 构建 / 仓库
- go-stock：AI 股票分析工具，桌面 Wails + Web 二次开发。Go + Wails + Vue 3.5.33 + NaiveUI + Vite｜GORM/SQLite｜OpenAI 兼容接口。
- 目录：`backend/data/`(数据/行情/AI) `backend/agent/`(Agent/CronTask) `backend/models/` `internal/handlers/`(Gin) `internal/webserver/server.go`(路由+Migrate) `frontend/src/services/wails-bridge.js`(Web API 桥)。
- 上游 `github.com/ArvinLovegood/go-stock`(origin/dev)；`dev-web` 走**功能块移植**(不 merge)。**Web 编译** `go build -o go-stock-web.exe ./web/`；根包需 Wails toolchain。
- **DB = SQLite 单文件**：`web/main.go`(`GO_STOCK_DB_PATH`) → `db.Init` → `backend/apppath.resolve()`。桌面 `D:\Softwares\go-stock\data\stock.db`｜Web `E:\LLM\go-stock\data\stock.db`。

## 核心铁律
- **桌面端不改动**；隔离只施加于「用户私有」数据；所有用户可见的数据**只存一份**（`user_id=0` 共享）。
- 路由 `/api/v1/public` 免认证｜`/api/v1/` protected｜`/api/v1/admin` AdminRequired。响应 `gin.H{"code":0,"message":"success","data":...}`（错 `code:-1`）。
- ⚠️ **禁改 `frontend/wailsjs/`**（Wails 生成物）；Web 端只改 `services/wails-bridge.js`。
- ⚠️ **禁 git stash**（两次损坏仓库）；**提交必须精确清单** `git add -- <file>`，禁 `git add -A`。`.gitignore` 的 `data/` 屏蔽 `backend/data/`：已跟踪用 `git add -u backend/data/`，新文件需 `-f`。`.workbuddy/` 被忽略但已跟踪 → `git add -u --`。
- ⚠️ **「归档自称已提交」不可信** —— 必须实测 `git log` / `LESSONS.md`。

## ⚠️ 五条不可违背的检查纪律
1. **「文件同步到位」≠「能力可达」**：每批必做集合差 `handlers` → `server.go` 路由 → `bridge` 导出 → 组件调用。
2. **双分支分叉不能用提交数判覆盖** → 符号级集合差 + merge-base 三方比对。
3. **「签名带 userID」≠「调用方真传了 userID」**：看**赋值点**而非签名（变体：实例持有 ≠ 方法体用了；无 ctx 构造器天然拿不到；composable 局部函数 ≠ 组件可用）。
4. **审查守卫自己也要被审查**：文本定位守卫可能假 PASS/假 FAIL → 必须**负向验证**（人为破坏必须 FAIL）。
5. **数据定性先于加列**：先判「读路径是否可见给他人」→ 共享型落 `user_id=0`、私有型落用户 ID。先加列再补归属注入 = 制造副本（023/025 各犯一次）。

## 隔离语义核心（022~027）
- **判定**：所有用户可见 → `user_id=0` 共享且**物理只存一份**；仅本人可见 → `user_id=用户`。**新增表前先判定性质**。
- **运行时解析口径唯一：私有优先 → 共享回落**（读/写/运行时同口径）：`data.ResolveAIConfigForUser`｜`data.ResolvePromptTemplateForUser`（私有 → `user_id=0` 预置 → `is_public=true` 公共）。**可见性谓词单一来源** `data.ApplyPromptTemplateVisibility(q,userID)` = `(user_id=? OR user_id=0 OR is_public=?)`；桌面 0 不过滤。⚠️ **两个共享分支不可压成一维**：`user_id=0`=平台预置（无人可改）｜`is_public=true`=发布者公开（**发布者保留写权限**）。
- **共享型三表范式**（写路径恒落 0 + 归属列 `json:"-"` + 归并迁移）：`custom_strategies`｜`skills`｜`mcp_servers`。⚠️ json tag 必须 `"-"`（`ShouldBindJSON` 会绑定可导出字段 → 客户端伪造 `userId`）；私有型 `json:"-" form:"-"`。**共享行写保护**：未变跳过（幂等）→ 变更落私有覆盖行 → 删除只作用私有行。
- **迁移入口** `MigrateShared*Data()` 三函数：桌面 `main.go` 与 Web `internal/migrations/web_migrations.go` **两侧都调**。归一 6 表（`ai_config`/`daily_reviews`/`morning_strategies`/`custom_strategies`/`skills`/`mcp_servers`）；**`chat_memory` 刻意不归一**（私有对话，归 0 = 越权）。⚠️ 统计重复必须 `Unscoped()`。
- ⚠️ **Agent 工具层 = 第二套鉴权面**：路由 `AdminRequired` ≠ 工具层拦住；`/api/v1/ai/agent-chat` 全体可访问 → 写类工具**必须** `NewDataToolWrapperWithCtx` + 门控（`data.IsUserAdmin` + `tools.mcpWriteGuard`，fail-closed，桌面 userID=0 放行）；角色判定唯一来源 `backend/data/user_role.go`（反向依赖会成环）。
- ⚠️ **缓存键必须含 userID**（串味成越权）；**元信息反查必须同口径**（名称走全表映射 = 泄露，023 F10）。`skills`/`mcp_servers` 共享型（`GetEnabledSkills()` 不过滤）→ **按 user_id 过滤会让技能凭空消失**。
- ⚠️ **同一能力的多变体必须对称校验**（同步/异步、桌面/Web）：031 `AddFilesToKBByUserID` 漏 KB 存在性校验 → 缺 KB 仍回 `code:0`（L-69）。

## 近期批次关键口径（028~031，明细见各 `08-archive.md`）
- **028 KB 隔离**：`UserRootDir(0)=RootDir()`（桌面零影响）｜`UserRootDir(uid>0)=RootDir()/users/<uid>/`；KB 元信息/向量库/图谱文件/**内存状态 map** 四者全分片，状态 key 带 `u<uid>:` 前缀（否则同名 KB 跨用户串味）。可见性唯一来源 `backend/agent/knowledge_base_store.go:resolveKBShardFor(userID,kbName)` = 私有优先 → 共享回落，**读写都走它**（修掉「列表可见但读不到内容」）。共享型靠白名单 `systemSharedKBNames`（仅 `A股基础数据`）→ `kbOwnerUserID()`=0 → 物理只存一份、列表全用户可见但**只读**（写/删在数据层 fail-closed）；共享 KB 图谱也共享；禁止创建同名副本。**建库需 embedding AI 服务**（`createKnowledgeBaseInternal` 校验 embedding 配置）→ 无向量模型时建库即失败，UI/实机验证不能依赖建库成功。
- **029 快讯链路**（013 收口）：三项欠账全在 Web 侧、桌面零 diff。统一节流 `data.ShouldFetchNews(source)` = **按 source 分键** 60s 进程级全局（4 个抓源入口 10 处共用；不能照抄桌面「一次放行三源」）。SSE 广播 `handlers.BroadcastNewsIncrement` = 三事件名 `newTelegraph`/`newSinaNews`/`tradingViewNews` + **仅增量非空才推**，载荷与 `GET /telegraph` 同构 → 前端零适配。数据定性：`telegraph_list`（`models.Telegraph.TableName()` 覆写，**不是 `telegraphs`**）**无 user_id 共享型**，绝不加列/按用户广播。后台任务 `scheduler.runNewsFlashTask` = 60s ticker + `isTradingTime()` 门控，属**内置 goroutine**，不走白名单/执行器 switch。
- **030 事件订阅泄漏收口**：12 文件 / 27 处补 `eventCleanups` + `onEvent` helper，既有 `EventsOff` **一条不少**（双端并存，桌面侧 `EventsOff` 有效不能删）。⚠️ `stock.vue` 两个 `onBeforeUnmount`（`775` 仅 unwatch｜`877` 清 10 个 `EventsOff`），10 个订阅在 `onBeforeMount:541` → cleanup 必须进 **877**。`agent-chat.vue` 的 `EventsOff` 第二参是 handler（与桌面签名不符）→ 刻意不纠正、只叠加 cleanup。**同名事件多订阅方**（L-63）：`agent-message`=`agent-chat.vue`+常驻浮窗｜`updateVersion`/`updateNeedAdmin`=`stock.vue`+`about.vue` → 禁止按名字批量解绑。`signalMonitor.ts` 幂等单例与 `App.vue` 的桌面-only `newsPush` **已定性非泄漏**，不修。
- **031 Web KB 文件批量导入**（028 遗留）：`ImportKBFilesHandler` + `POST /knowledge-base/import-files` + bridge `UploadKBFiles` 真实 multipart（**显式 `'Content-Type': undefined`** 覆盖 axios 默认 json，否则丢 boundary）+ 组件 `pickWebFiles()`（隐藏 `input[type=file][multiple]`）。**同步 handler + `defer os.RemoveAll(tmpDir)`**（异步变体下目录会在 goroutine 读文件时被删 → 竞态+泄漏）。上传文件名只用 `filepath.Base(fh.Filename)` 防 `../../` 穿越；单文件 10MB 上限。

## 关键文件索引
- 031：`internal/handlers/knowledge_base_handler.go`(`ImportKBFilesHandler`)｜`backend/agent/knowledge_base.go`(`AddFilesToKBByUserID`)。029：`backend/data/news_fetch_throttle.go`｜`internal/handlers/news_event.go`｜`internal/webserver/scheduler.go`(`runNewsFlashTask`)。028：`backend/agent/knowledge_base_store.go`(`resolveKBShardFor`/`kbOwnerUserID`)｜`internal/handlers/knowledge_base_handler.go`(19 handler + 图谱 4 项，`kbUserID(c)` → 0 fail-safe)。
- `backend/data/user_filter.go`：`ApplyUserFilter`（全仓唯一过滤助手）+ `ToPublic*` + `ApplySensitiveWritePolicy`；`user_isolation_migration.go`：补列 + 复合唯一索引（缺列=Fatal）。
- `backend/data/ai_config_sharing.go`｜`prompt_template_api.go`｜`user_role.go`｜`cron_task_ref_migration.go`（悬空 aiConfigId 归到**该用户首个可解析配置 ID**，**不归 0**）；`mcp_redact.go`｜`cron_task_guard.go`｜`admin_guard.go`｜`utils/auth.js`(`u:<userId>:`)。
- ⚠️ `data.FollowedStock` 无主键 → 显式 `Where(...)` 且不丢 error。⚠️ `backend/services/settings_service.go` + `config_service.go` 已 027 删除（零调用 + 全表 DELETE 地雷），但**整包仍活跃**。

## 前端 dist / 实机验证 / 定时任务（每批必用）
- Web serve **`frontend/dist` 磁盘目录**：**改源码必须重建**。绕删除保护：`node node_modules/vite/bin/vite.js build --outDir <临时> --emptyOutDir false` → `mv dist dist-old-X && cp -r 临时 dist`（`dist-old-*/` 已忽略，`GO_STOCK_STATIC_DIR` 可覆盖）。重启后 JWT 随机变 → 需重新登录。
- 实机：`go build -o go-stock-web-xxx.exe ./web/` → **必须 `run_in_background:true`**（默认 8080，`--port` 不生效），重启前 `taskkill //PID <pid> //F`；token 在 `POST /api/v1/auth/register|login` **响应体顶层 `token`**；playwright `NODE_PATH="D:/Softwares/nvm4w/nodejs/node_modules" node x.js` + `chromium.launch({channel:'chrome'})`，**`networkidle` 会超时** → `domcontentloaded`；路由 **hash 模式** `/#/xxx`。
- **路径坑**：Write 写 `/tmp/x` 落 `C:\tmp\x` → 统一 `C:/tmp/`。韩股 code 必须 `100.KS11`/`177.000660`。
- **定时任务两套独立注册**（桌面 `app.go` / Web `scheduler.go`）：**执行器 switch case 与 `SupportedCronTaskTypes` 白名单必须双向一致**（已发生 3 类任务全失效）。
- ⚠️ **wails runtime** v2 `runtime.*` 在 ctx 非法时 `log.Fatalf` → `os.Exit(1)`（recover 拦不住）→ 后台任务统一 `data.SafeEventsEmit`。
- ⚠️ `vite.config.js:27-32` 把各深度的 `wailsjs/runtime[/runtime]` 全 alias 到 `utils/wails-bridge.js` → **不是另一套运行时**，全站拿到同一个返回 cleanup 的 `EventsOn`。
- ⚠️ **Vite alias 链**：`../../wailsjs/go/main/App` → `src/utils/wails-bridge.js` → `export * from '../services/wails-bridge.js'` → **改 bridge 必须改 `services/` 那份**；源码里可能根本不出现字面量 `wails-bridge`（守卫正则须容忍别名路径，L-68）。

## 其它已踩坑
- `gofmt -l` 误报 CRLF（core.autocrlf=true）：`sed 's/\r$//' f > C:/tmp/x.go && gofmt -d C:/tmp/x.go`；**不要对 `internal/handlers/web_handler.go` 跑 `gofmt -w`**。
- npm/npx 损坏 → `node "D:/Softwares/nvm4w/nodejs/node_modules/npm/bin/npm-cli.js" install`；远程 git 须 `GIT_CONFIG_GLOBAL=/dev/null` + `-c user.name/-c user.email`；全量 `go test ./backend/data` 挂 9 分钟 → 用 `-run`。
- **Go 测试必须 `t.TempDir()` 独立库**（既有测试直连生产库，别效仿）；驱动名 `sqlite`(modernc) 非 `sqlite3`；显式 `sqlDB.Close()` 否则 Windows 删临时目录报占用。
- ⚠️ **同名近似文件极多**：`FloatingAiAssistant.vue`(旧) vs `FloatingAgentAssistant.vue`(新)｜`backend/services/settings_service.go` vs `backend/data/settings_api.go` → **改前按路径精确定位**。

## DevFlow 陷阱索引
- 全文见 `.devflow/memory/LESSONS.md`（git 跟踪可 grep），**L-53~L-69**（027~031）。最新五条：**L-65 守卫基线不得依赖未跟踪的本地运行时目录（L-64 同源）**｜**L-66 用「代码形状」判越界会被同族范式制造假 FAIL**｜**L-67 UI 断言要匹配组件挂载时机（常驻 vs 路由）**｜**L-68 守卫正则须匹配真实导入别名路径 + 负向锚点须用文件实际行尾（CRLF 用单行锚点）**｜**L-69 多变体必须对称校验；实机断言要区分「链路贯通」与「外部依赖可用」**。
- 每批必查四条：**提取失败→空串→断言恒真**（带提取非空自检 G00）｜**弱断言/裸子串误命中**（落到具体函数体、剥注释后判定）｜**空破坏=假绿**（校验内容真变了、行为级断言须证明路径被走过）｜**clone 到干净机器守卫还跑得起来吗**（L-65）。
- **工具链**：`devflow init --mode strict` 不清空历史 gates/outputs → 新批次假 PASS（入场备份 `state.json` 后清零）；`gates --ac` 不带目录参数会统计旧批次 → 分母造假；本机 Python shim 与 `os.path` 有确定性互作 → 脚本一律**字符串拼路径**。

## 待办欠账
- 已关闭批次 **021~031**；**013** ✅ 029 收口；5 项 `AddAllStockInfo` 等前端零消费方 → 桌面专用，不接。
- **027 遗留（须单列批次）**：`prompt_templates` 的 `is_public`/`user_id=0` 语义重构｜`signal_record` 拆「信号事实 vs 用户可见性」｜`chat_memory` 71 行 NULL 归属认领（**需产品决策**）｜`ai_config` 4 对「同 key 不同名」｜`ai-assistant-web/` 独立服务仍用不过滤的 `GetPromptTemplateByID`。
- **028 遗留**：~~Web 文件批量导入未接~~ ✅ **031 已收口**｜桌面 `CreateKnowledgeBase` 丢 embedding 配置（刻意未修）｜`qa_history` 只做存储隔离、跨会话继承语义未动。
- **014 欠账**：组件级大改（11 指标开关 + 侧边栏重排、`stock.vue` ~1100 行、飞书机器人、自定义 Header、历史数据清理/监控定时）；二轮 P2：GAP-03 跨引擎迁移｜GAP-06 文件型存储迁移脚本｜`tool_daily_operation_plan.go` 写路径归属(`:91/:248/:472/:518`)。
- ⚠️ **两个 Agent 浮窗不能删任何一个**：旧 `FloatingAiAssistant`=`SummaryStockNews`｜新 `FloatingAgentAssistant`=`ChatWithAgent`（需 **VIP2**，非 VIP UI 验证打不开属正常）。
- 工作区有大量与批次无关的既有改动（`backend/agent/tools/*`、`backend/data/tool_*.go`、部分前端组件）**仍未提交、勿 `git add -A`**。
