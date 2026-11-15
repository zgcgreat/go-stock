# MEMORY.md - go-stock 项目长期记忆

> 批次细节 `.devflow/<req-id>/`(017~033)｜逐日 `.workbuddy/memory/`｜教训全文 `.devflow/memory/LESSONS.md`｜提交哈希 `git log`（均 git 跟踪）。只留**跨批次仍生效**的结论与操作口径；已闭合批次的修复明细见各批次 `08-archive.md`。

## 项目 / 构建 / 仓库

- go-stock：AI 股票分析工具，桌面 Wails + Web 二次开发。Go + Wails + Vue 3.5.33 + NaiveUI + Vite｜GORM/SQLite｜OpenAI 兼容接口。
- 目录：`backend/data/`(数据/AI) `backend/agent/`(Agent/CronTask) `backend/models/` `internal/handlers/`(Gin) `internal/webserver/server.go`(路由+Migrate) `frontend/src/services/wails-bridge.js`(API 桥)。
- 上游 `github.com/ArvinLovegood/go-stock`(origin/dev)；`dev-web` 走**功能块移植**(不 merge)。**Web 编译** `go build -o go-stock-web.exe ./web/`；根包需 Wails toolchain。**端口** `GO_STOCK_WEB_PORT`（默认 8080，`--port` 不生效）。
- **DB = SQLite 单文件**：`web/main.go`(`GO_STOCK_DB_PATH`) → `db.Init` → `backend/apppath.resolve()`。桌面 `D:\Softwares\go-stock\data\stock.db`｜Web `E:\LLM\go-stock\data\stock.db`。

## 核心铁律

- **桌面端不改动**；隔离只施加于「用户私有」数据；所有用户可见的数据**只存一份**（`user_id=0` 共享）。
- 路由 `/api/v1/public` 免认证｜`/api/v1/` protected｜`/api/v1/admin` AdminRequired。响应 `gin.H{"code":0,"message":"success","data":...}`（错 `code:-1`）。
- ⚠️ **禁改 `frontend/wailsjs/`**（Wails 生成物）；Web 端只改 `services/wails-bridge.js`。
- ⚠️ **禁 git stash**（两次损坏仓库）；**提交必须精确清单** `git add -- <file>`，禁 `git add -A`。`.gitignore` 的 `data/` 屏蔽 `backend/data/`：已跟踪用 `git add -u backend/data/`，新文件需 `-f`。`.workbuddy/` 已跟踪 → `git add -u --`。
- ⚠️ **「归档自称已提交」不可信** —— 必须实测 `git log` / `LESSONS.md`。

## ⚠️ 六条不可违背的检查纪律

1. **「文件同步到位」≠「能力可达」**：每批必做集合差 `handlers` → `server.go` 路由 → `bridge` 导出 → 组件调用；**改共享实现后还要重跑历史批次负向脚本**（L-72）。
2. **双分支分叉不能用提交数判覆盖** → 符号级集合差 + merge-base 比对。
3. **「签名带 userID」≠「调用方真传了 userID」**：看**赋值点**而非签名（变体：实例持有 ≠ 方法体用了；无 ctx 构造器天然拿不到；composable 局部函数 ≠ 组件可用）。
4. **审查守卫自己也要被审查**：文本定位守卫可能假 PASS/假 FAIL → 必须**负向验证**（人为破坏必须 FAIL）；且守卫要覆盖**完整失效面**（032：只锁 `buildCacheKey` 抓不到「调用点硬编码 0」，须另锁调用点）。
5. **数据定性先于加列**：先判「读路径是否可见给他人」→ 共享型落 `user_id=0`、私有型落用户 ID。先加列再补归属注入 = 制造副本。
6. **隔离与写语义的每一层都要独立成立**：data 层过滤正确 ≠ 缓存层正确（032）≠ 写操作不被缓存 / 写后读不陈旧（033）。

## 隔离语义核心（022~027）

- **022~027 判定 + 解析口径**：所有用户可见 → `user_id=0` **只存一份**，仅本人可见 → `user_id=用户`；**新增表前先判性质**。运行时**私有优先→共享回落**（`ResolveAIConfigForUser`｜`ResolvePromptTemplateForUser`；可见性谓词唯一来源 `ApplyPromptTemplateVisibility(q,userID)` = `(user_id=? OR user_id=0 OR is_public=?)`，桌面 0 不过滤）。⚠️ **两共享分支不可压成一维**：`user_id=0`=平台预置（无人可改）｜`is_public=true`=发布者公开（**发布者保留写权限**）。
- **共享型三表** `custom_strategies`｜`skills`｜`mcp_servers`：写路径恒落 0 + 归属列 `json:"-"`（否则 `ShouldBindJSON` 可伪造 `userId`；私有型 `json:"-" form:"-"`）+ 归并迁移 + **共享行写保护**（未变跳过→变更落私有覆盖行→删除只作用私有行）。迁移 `MigrateShared*Data()` 三函数桌面 `main.go` 与 Web `web_migrations.go` **两侧都调**，归一 6 表（见 027 归档）；**`chat_memory` 刻意不归一**（归 0 = 越权），统计重复需 `Unscoped()`。
- ⚠️ **Agent 工具层 = 第二套鉴权面**：`/api/v1/ai/agent-chat` 全体可访问 → 写类工具**必须** `NewDataToolWrapperWithCtx` + 门控（`IsUserAdmin` + `mcpWriteGuard`，fail-closed，桌面 0 放行）；**读类工具也须用 ctx 版传 `agentUserID(ctx)`**（032）；角色判定唯一来源 `user_role.go`。
- ⚠️ **缓存键必须含 userID**（串味成越权）：**每层缓存独立隔离**。032：`data_tools_cache.go` 键原为「工具名|参数」→ 用户 B 命中 A 的条目。修法：仅**6 个私有工具**插用户段（名单 `privateCacheScopeTools` + `userScopeSegment`：`0`→`u:shared`，`>0`→`u:<id>`）；**全局共享 key 格式必须不变**（否则公共数据按用户各存一份，内存 ×N）。⚠️ 私有 TTL 可能来自**组默认**（`GetFollowedStocks` 在 `GroupBase:60`），**只扫精确表会漏**。
- ⚠️ **写工具绝不进缓存 + 写后必须失效**（033）：缓存命中 `InvokableRun` 直接 return → 写操作被缓存 = 副作用静默丢失（4 个推送工具落 `GroupBase:60`，同一 message 60s 内第二次**不发送**）。修法：① `writeSideEffectTools`(31 个写工具) 作 `cacheTTLForTool` **第 0 级硬闸**优先于精确表/组默认；② **用户级 epoch** 写后失效（`sync.RWMutex` + `map[uint]uint64`），私有 key = `<工具名>|u:<段>@<epoch>|<参数>`，全局 key **一字不变**；`resetToolResultCache` 同步清 epoch。⚠️ **`Clear()` 不可用**（连带清 158 个公共工具缓存且跨用户影响）；按用户分代而非全局，否则反向打破 032 边界。⚠️ **已知限制**：交易记录经 Web UI 写、**不走 `InvokableRun`** → epoch 感知不到跨进程写，60s 内可能读旧值（未修，需决策）。
- ⚠️ **元信息反查必须同口径**：`skills`/`mcp_servers` 共享型（`GetEnabledSkills()` 不过滤）→ **按 user_id 过滤会让技能凭空消失**。
- ⚠️ **多变体必须对称校验**（同步/异步、桌面/Web）：031 `AddFilesToKBByUserID` 漏 KB 存在性校验 → 缺 KB 回 `code:0`。

## 近期批次关键口径（028~033，明细见归档）

- **028~031 已闭合**：KB 分片（`UserRootDir(0)=RootDir()`，可见性唯一来源 `knowledge_base_store.go:resolveKBShardFor`；建库需 embedding 服务）｜快讯（`ShouldFetchNews` 按 source 分键、`telegraph_list` 共享、`runNewsFlashTask` 内置 goroutine）｜订阅 cleanup（`stock.vue` 877、同名事件禁批量解绑）｜KB 文件导入（multipart 显式 `'Content-Type': undefined`、同步 handler）；明细见各归档。
- **032 Agent 工具层隔离**：信号工具（`GetSignalRecords`/`GetSignalStats`）改 `NewDataToolWrapperWithCtx` + `agentUserID(ctx)`（data 层改 `ctx.UserID`）；缓存键补用户段（见上）。**`signal_record` 表语义**：实为「**用户监控实例流水**」非市场事实表 —— `minScore`（per-user 共振门槛，参与入选判定）证伪「事实共享」→ 027 遗留降级为口径澄清，**不改表结构**；`At` 字段注释已订正（不用于排序/未读角标）。
- **033 缓存写语义收口**：全量枚举 221 工具 / 158 个 TTL>0 → **仅 4 个写工具漏配**；生产链路**无写后失效**；集成测试修复前 2 红 1 绿证明是真缺陷。落地 D1 名单硬闸 + D2 用户级 epoch（见上）。**证据口径**：工具缓存的确定性证据由 Go 集成测试（`InvokableRun`）提供；工具调用由 LLM 决策，HTTP 层无法确定性触发 → 不以「发中文碰运气」当证据，实机只做进程级回归。

## 关键文件索引

- 033：`backend/agent/tools/data_tools_cache.go`(`writeSideEffectTools`/`cacheTTLForTool` 第 0 级/`bumpPrivateCacheEpoch`/epoch 版 `buildCacheKey`)｜`data_tools_wrapper.go`(`InvokableRun` bump)｜`tool_cache_write_semantics_guard_test.go`｜`tool_cache_write_semantics_integration_test.go`。
- 032：`data_tools_cache.go`(`privateCacheScopeTools`/`userScopeSegment`)｜`data_tools_wrapper.go`｜`tool_cache_isolation_guard_test.go`｜`tool_cache_user_scope_integration_test.go`｜`tool_isolation_guard_test.go`(`mustPassUserIDTools`)。
- `backend/data/user_filter.go`：`ApplyUserFilter`（全仓唯一过滤助手）+ `ToPublic*` + `ApplySensitiveWritePolicy`；`user_isolation_migration.go`：补列 + 复合唯一索引（缺列 Fatal）。
- `backend/data/ai_config_sharing.go`｜`prompt_template_api.go`｜`user_role.go`｜`cron_task_ref_migration.go`（悬空 aiConfigId 归**该用户首个可解析 ID**，**不归 0**）；`mcp_redact.go`｜`cron_task_guard.go`｜`admin_guard.go`｜`utils/auth.js`(`u:<userId>:`)。
- ⚠️ `data.FollowedStock` 无主键 → 显式 `Where(...)` 且不丢 error。⚠️ `backend/services/settings_service.go` + `config_service.go` 已 027 删除，但**整包仍活跃**。

## 前端 dist / 实机验证 / 定时任务（每批必用）

- Web serve **`frontend/dist` 磁盘目录**：**改源码必须重建**。绕删除保护：`node node_modules/vite/bin/vite.js build --outDir <临时> --emptyOutDir false` → `mv dist dist-old-X && cp -r 临时 dist`。重启后 JWT 随机变 → 需重新登录。
- 实机：`go build -o go-stock-web-xxx.exe ./web/` → **必须 `run_in_background:true`**；重启前 `taskkill //PID <pid> //F`；token 在 `POST /api/v1/auth/register|login` **响应体顶层**；playwright `NODE_PATH="D:/Softwares/nvm4w/nodejs/node_modules" node x.js` + `chromium.launch({channel:'chrome'})`，**`networkidle` 超时** → `domcontentloaded`；**hash 路由** `/#/xxx`。
- ⚠️ **8080 可能被用户自己的服务占用**（`main.exe`）→ **不要误杀**，用 `GO_STOCK_WEB_PORT` 换端口。
- **路径坑**：Write 写 `/tmp/x` 落 `C:\tmp\x` → 统一 `C:/tmp/`。韩股 code 必须 `100.KS11`/`177.000660`。**表名坑**：`daily_operation_plan`（单数）｜`trading_records`｜`telegraph_list`。
- **定时任务两套独立注册**（桌面 `app.go` / Web `scheduler.go`）：**执行器 switch case 与 `SupportedCronTaskTypes` 须双向一致**。
- ⚠️ **wails runtime** v2 `runtime.*` ctx 非法时 `log.Fatalf` → `os.Exit(1)`（recover 拦不住）→ 后台任务统一 `data.SafeEventsEmit`。
- ⚠️ **Vite alias 链**：`vite.config.js:27-32` 把各深度 `wailsjs/runtime[/runtime]` alias 到 `utils/wails-bridge.js`（**非另一套运行时**）；`../../wailsjs/go/main/App` → `src/utils/wails-bridge.js` → `export * from '../services/wails-bridge.js'` → **改 bridge 必须改 `services/` 那份**；源码可能不含字面量 `wails-bridge`（守卫正则须容忍别名，L-68）。

## 其它已踩坑

- `gofmt -l` 误报 CRLF（core.autocrlf=true）：`sed 's/\r$//' f > C:/tmp/x.go && gofmt -d C:/tmp/x.go`；**勿对 `web_handler.go` 跑 `gofmt -w`**。
- npm/npx 损坏 → `node "D:/Softwares/nvm4w/nodejs/node_modules/npm/bin/npm-cli.js" install`；远程 git 须 `GIT_CONFIG_GLOBAL=/dev/null` + `-c user.name/-c user.email`；全量 `go test ./backend/data` 挂 9 分钟 → 用 `-run`。
- **Go 测试必须 `t.TempDir()` 独立库**；驱动名 `sqlite`(modernc) 非 `sqlite3`；显式 `sqlDB.Close()` 否则 Windows 删临时目录报占用。
- ⚠️ **同名近似文件**：`FloatingAiAssistant.vue`(旧) vs `FloatingAgentAssistant.vue`(新)｜`backend/services/settings_service.go` vs `backend/data/settings_api.go`｜`app_signal_monitor.go` 在**仓库根目录**。
- ⚠️ **Windows 下 `go test -run 'A|B'` 走 shell 会把 `|` 当管道符** → 用列表参数（不走 shell）。
- ⚠️ **破坏性脚本累计 go test 会超 Bash 默认 120s** → 显式给足超时；脚本必须有 SIGTERM/atexit 快照恢复（L-71），否则中断后源码残留破坏、下次基线全 FAIL。

## DevFlow 陷阱索引

- 全文见 `.devflow/memory/LESSONS.md`（git 跟踪可 grep），**L-53~L-72**（027~033）。最新五条：**L-68 守卫正则须匹配别名路径 + 负向锚点用实际行尾**｜**L-69 多变体须对称校验；实机断言区分「链路贯通」与「外部依赖可用」**｜**L-70 缓存层是独立鉴权面，守卫须覆盖完整失效面**｜**L-71 破坏性脚本须具中断原子性**｜**L-72 改共享实现后须重跑历史批次负向脚本（锚点会随实现演进失效）**。
- 每批必查四条：**提取失败→空串→断言恒真**（带提取非空自检 G00）｜**弱断言/裸子串误命中**（落到具体函数体、剥注释后判定）｜**空破坏=假绿**（校验内容真变了）｜**clone 到干净机器守卫还跑得起来吗**（L-65）。
- **工具链**：`devflow init --mode strict` 不清历史 gates → 新批次假 PASS；`gates --ac` 不带目录参数会统计旧批次 → 分母造假；Python shim 与 `os.path` 有互作 → 脚本一律**字符串拼路径**。

## 待办欠账

- 已关闭批次 **021~033**；**013** ✅ 029 收口；5 项 `AddAllStockInfo` 等前端零消费方 → 桌面专用
- **需产品决策（不构成越权）**：`prompt_templates` 的 `is_public`/`user_id=0` 语义重构（两分支**各有生产入口**：桌面 `AddPrompt(prompt,0)` 落 0；Web handler 直写 `IsPublic`）｜`chat_memory` 71 行 NULL 认领（对 Web **不可见**即安全）｜`ai_config` 4 对同 key 不同名 —— **已消解**（差异在 model_name/max_tokens/thinking/base_url，数据合法须保留）。
- **未修**：① 桌面端 OKX 信号自动交易**无派发路径**（`app_signal_monitor.go:71` 丢弃 `news`，桌面铁律不动）；② `backend/db/chat_memory.go:28-41` `GetChatMemoryList` 无 user_id 过滤（零调用，死代码）；③ **033 已知限制**：交易记录经 Web UI 写入不走 `InvokableRun` → epoch 感知不到，60s 内 Agent 可能读旧值（要收口需进程间失效广播或 TTL 调 0）。
- **028 遗留**：桌面 `CreateKnowledgeBase` 丢 embedding 配置（刻意未修）｜`qa_history` 跨会话继承语义未动。
- **014 欠账**：组件级大改（11 指标开关 + 侧边栏重排、`stock.vue` 3341 行、飞书机器人、自定义 Header、历史数据清理/监控定时）；P2：GAP-03 跨引擎迁移｜GAP-06 存储迁移｜`tool_daily_operation_plan.go` 写路径归属（明细见 014 归档）。
- ⚠️ **两个 Agent 浮窗不能删**：旧 `FloatingAiAssistant`=`SummaryStockNews`｜新 `FloatingAgentAssistant`=`ChatWithAgent`（需 **VIP2**）。
- 工作区有大量与批次无关的既有改动（`backend/agent/tools/*`、`backend/data/tool_*.go`、部分前端组件）**仍未提交、勿 `git add -A`**。
