# MEMORY.md - go-stock 项目长期记忆

> 批次细节 `.devflow/<req-id>/`(017~029)｜逐日 `.workbuddy/memory/`｜教训全文 `.devflow/memory/LESSONS.md`（均 git 跟踪）。只留**跨批次仍生效**的结论。

## 项目 / 构建 / 仓库
- go-stock：AI 股票分析工具，桌面 Wails + Web 二次开发。Go + Wails + Vue 3.5.33 + NaiveUI + Vite｜GORM/SQLite｜OpenAI 兼容接口。
- 目录：`backend/data/`(数据/行情/AI) `backend/agent/`(Agent/CronTask) `backend/models/` `internal/handlers/`(Gin) `internal/webserver/server.go`(路由+Migrate) `frontend/src/services/wails-bridge.js`(Web API 桥)。
- 上游 `github.com/ArvinLovegood/go-stock`(origin/dev)；`dev-web` 走**功能块移植**(不 merge)，同步前沿 `dbdf8e7`。**Web 编译** `go build -o go-stock-web.exe ./web/`；根包需 Wails toolchain。
- **DB = SQLite 单文件**：`web/main.go`(`GO_STOCK_DB_PATH`) → `db.Init` → `backend/apppath.resolve()`。本机桌面 `D:\Softwares\go-stock\data\stock.db`｜Web `E:\LLM\go-stock\data\stock.db`。

## 核心铁律
- **桌面端不改动**；隔离只施加于「用户私有」数据；所有用户可见的数据**只存一份**（`user_id=0` 共享）。
- 路由 `/api/v1/public` 免认证｜`/api/v1/` protected｜`/api/v1/admin` AdminRequired。响应 `gin.H{"code":0,"message":"success","data":...}`（错 `code:-1`）。
- ⚠️ **禁改 `frontend/wailsjs/`**（Wails 生成物）；Web 端只改 `wails-bridge.js`。
- ⚠️ **禁 git stash**（两次损坏仓库）；**提交必须精确清单** `git add -- <file>`，禁 `git add -A`。`.gitignore` 的 `data/` 屏蔽 `backend/data/`：已跟踪用 `git add -u backend/data/`，新文件需 `-f`。`.workbuddy/` 被忽略但已跟踪 → 用 `git add -u --`。
- ⚠️ **「归档自称已提交」不可信** —— 必须实测 `git log` / `LESSONS.md`。

## ⚠️ 五条不可违背的检查纪律
1. **「文件同步到位」≠「能力可达」**：每批必做集合差 `handlers` → `server.go` 路由 → `bridge` 导出 → 组件调用。
2. **双分支分叉不能用提交数判覆盖**（origin/dev 独有 67 / dev-web 独有 297）→ 符号级集合差 + merge-base 三方比对。
3. **「签名带 userID」≠「调用方真传了 userID」**：看**赋值点**而非签名（变体：实例持有 ≠ 方法体用了；无 ctx 构造器天然拿不到；composable 局部函数 ≠ 组件可用）。
4. **审查守卫自己也要被审查**：文本定位守卫可能假 PASS/假 FAIL → 必须做**负向验证**（人为破坏必须 FAIL）。
5. **数据定性先于加列**：先判「读路径是否可见给他人」→ 共享型落 `user_id=0`、私有型落用户 ID。先加列再补归属注入 = 制造副本（023/025 各犯一次）。

## 隔离语义核心（022~027）
- **判定**：所有用户可见 → `user_id=0` 共享且**物理只存一份**；仅本人可见 → `user_id=用户`。**新增表前先判定性质**。
- **运行时解析口径唯一：私有优先 → 共享回落**（读/写/运行时同口径）：`data.ResolveAIConfigForUser`｜`data.ResolvePromptTemplateForUser`（私有 → `user_id=0` 预置 → `is_public=true` 公共）。**可见性谓词单一来源** `data.ApplyPromptTemplateVisibility(q,userID)` = `(user_id=? OR user_id=0 OR is_public=?)`；桌面 0 不过滤。⚠️ **两个共享分支不可压成一维**：`user_id=0`=平台预置（无人可改）｜`is_public=true`=发布者公开（**发布者保留写权限**）。
- **共享型三表范式**（写路径恒落 0 + 归属列 `json:"-"` + 归并迁移）：`custom_strategies`｜`skills`｜`mcp_servers`。⚠️ json tag 必须 `"-"`（`ShouldBindJSON` 会绑定可导出字段 → 客户端伪造 `userId` 写出无主行）；私有型用 `json:"-" form:"-"`。
- **共享行写保护**：未变跳过（幂等）→ 变更落私有覆盖行 → 删除只作用私有行，**判据落在写路径幂等上**。
- **迁移入口** `MigrateShared*Data()` 三函数：桌面 `main.go` 与 Web `internal/migrations/web_migrations.go` **两侧都调**。归一 6 表（`ai_config`/`daily_reviews`/`morning_strategies`/`custom_strategies`/`skills`/`mcp_servers`）；**`chat_memory` 刻意不归一**（私有对话，归 0 = 越权）。⚠️ 统计重复必须 `Unscoped()`。
- ⚠️ **Agent 工具层 = 第二套鉴权面**：路由 `AdminRequired` ≠ 工具层拦住；`/api/v1/ai/agent-chat` 全体可访问 → 写类工具**必须** `NewDataToolWrapperWithCtx` + 门控（`data.IsUserAdmin` + `tools.mcpWriteGuard`，fail-closed，桌面 userID=0 放行）；角色判定唯一来源 `backend/data/user_role.go`（反向依赖会成环）。
- ⚠️ **缓存键必须含 userID**（同一 ID 对不同用户结果不同 → 串味成越权）；**元信息反查必须同口径**（名称走全表映射 = 泄露，023 F10）。
- **025 全表审计**（19 张带 `user_id` 表）：私有 12｜共享 4｜缺陷 3（已修）。`skills`/`mcp_servers` 共享型（`AdminRequired` + `GetEnabledSkills()` 不过滤）→ **按 user_id 过滤会让技能凭空消失**。
- **026**：`data.Settings` 不映射旧密钥列（只有 `models.OldSettings` 映射，**不是死模型**）｜`updateMultipleModel()` 读 settings/ai_config 必须 `user_id=0`｜`agent_feedback` 私有型 → 不接桌面全表版。
- **OKX**：`signal_trade_record` 私有；TP/SL 全局单例无用户上下文 → 归属靠 `okxTPSLOwnerUserID` 反查最近成功开仓流水；「单日额度」查询都带 user_id。

## 028 知识库（KB）隔离 + 图谱接线
- **存储型隔离范式**（先例 014 用户画像）：`UserRootDir(0)=RootDir()`（桌面零影响）｜`UserRootDir(uid>0)=RootDir()/users/<uid>/`。KB 元信息/向量库/图谱文件/**内存状态 map** 四者全分片，状态 key 带 `u<uid>:` 前缀（否则同名 KB 跨用户串味）。
- **可见性口径唯一来源** `backend/agent/knowledge_base_store.go:resolveKBShardFor(userID,kbName)` = 私有优先 → 共享回落；**读写路径都走它**（028 修掉「列表可见但读不到内容」）。
- **共享型靠白名单** `systemSharedKBNames`（当前仅 `A股基础数据`）→ `kbOwnerUserID()`=0 → 物理只存一份、列表全用户可见但**只读**（写/删在**数据层** fail-closed）；共享 KB 图谱也共享；禁止用户创建同名副本。
- **前端**：KB 全走 `services/wails-bridge.js` 的 `kbData()` 解包；图谱 UI 在 `knowledge-base-manager.vue`「知识图谱」页签（ECharts graph，不新增依赖）。⚠️ **Vite alias 链**：`../../wailsjs/go/main/App` → `src/utils/wails-bridge.js` → `export * from '../services/wails-bridge.js'` → **改 bridge 必须改 `services/` 那份**。
- ⚠️ 桌面端 `CreateKnowledgeBase` 的 embedding 配置被 bridge 丢弃（只转发 2 参）→ 铁律「桌面不改动」**刻意未修**。

## 029 快讯链路（013 收口，详见 `.devflow/029-*/08-archive.md`）
- **共同根因**：Web 缺桌面 `app.go` startup「后台 cron 抓取 + 事件推送」等价实现；三项欠账全在 Web 侧。
- **统一节流** `data.ShouldFetchNews(source)`：**按 source 分键** 60s、进程级全局；4 个抓源入口（`/telegraph/refresh` 3 / `GetHotWords?refresh=1` 2 / `scheduler.fetchHotWords` 2 / 新增 `fetchNewsFlash` 3）共 10 处共用键。⚠️ 不能照抄桌面「一次放行三源」（Web 单源抓会误拦）；桌面零调用。
- **SSE 广播** `handlers.BroadcastNewsIncrement`：三事件名映射 `newTelegraph`/`newSinaNews`/`tradingViewNews` + **仅增量非空才推**；三源抓取函数返回的正是「本次新入库增量」，载荷与 `GET /telegraph` 同构 → 前端三个订阅零适配。
- **数据定性**：`telegraph_list`（`models.Telegraph.TableName()` 覆写，**不是 `telegraphs`**）**无 user_id 共享型**，绝不加列 / 按用户广播。
- **后台任务** `scheduler.runNewsFlashTask`：60s ticker + `isTradingTime()` 门控、启动抓一次；属**内置 goroutine**，不走 `SupportedCronTaskTypes` 白名单 / 执行器 switch。
- ⚠️ **Web `EventsOff` no-op → 必须存 `EventsOn` 返回的 cleanup**（精确到单个 handler）；本批只修 `market.vue`(5 订阅，补漏 `tradingViewNews`) / `Home.vue`，**全站其余约 20 个订阅点仍泄漏**（单列批次）。不要改 bridge 按名字批量解绑（同名多订阅方会误杀，L-63）。

## 关键文件索引
- `backend/data/news_fetch_throttle.go` / `internal/handlers/news_event.go`(029)：统一节流 / SSE 广播助手；`internal/webserver/scheduler.go` 新增 `runNewsFlashTask`。
- `backend/agent/knowledge_base_store.go`(028)：分片注册表｜`resolveKBShardFor`｜`kbOwnerUserID`/`IsSystemSharedKBName`；`internal/handlers/knowledge_base_handler.go`：19 handler + 图谱 4 项，`kbUserID(c)` 取不到身份 → 0（fail-safe）。
- `backend/data/user_filter.go`：`ApplyUserFilter`（全仓唯一过滤助手）+ `ToPublic*` + `ApplySensitiveWritePolicy`；`user_isolation_migration.go`：补列 + 复合唯一索引（缺列=Fatal）。
- `backend/data/ai_config_sharing.go`｜`prompt_template_api.go`｜`user_role.go`｜`cron_task_ref_migration.go`（悬空 aiConfigId 归到**该用户首个可解析配置 ID**，**不归 0**）；`internal/handlers/mcp_redact.go`｜`cron_task_guard.go`｜`admin_guard.go`｜`frontend/src/utils/auth.js`(`u:<userId>:`)。⚠️ `data.FollowedStock` 无主键 → 必须显式 `Where(...)` 且不丢 error。

## 前端 dist / 实机验证 / 定时任务
- Web serve **`frontend/dist` 磁盘目录**：**改源码必须重建**。绕删除保护：`node node_modules/vite/bin/vite.js build --outDir <临时> --emptyOutDir false` → `mv dist dist-old-X && cp -r 临时 dist`（`dist-old-*/` 已忽略，`GO_STOCK_STATIC_DIR` 可覆盖）。重启后 JWT 随机变 → 需重新登录。
- 实机：`go build -o go-stock-web-xxx.exe ./web/` → **必须 `run_in_background:true`**（默认 8080，`--port` 不生效），重启前 `taskkill //PID <pid> //F`；token 在 `POST /api/v1/auth/register|login` **响应体顶层 `token`**；playwright `NODE_PATH="D:/Softwares/nvm4w/nodejs/node_modules" node x.js` + `chromium.launch({channel:'chrome'})`，**`networkidle` 会超时** → `domcontentloaded`；路由 **hash 模式** `/\#/xxx`。
- **路径坑**：Write 写 `/tmp/x` 落 `C:\tmp\x` → 统一 `C:/tmp/`。韩股 code 必须 `100.KS11`/`177.000660`。
- **定时任务两套独立注册**（桌面 `app.go` / Web `internal/webserver/scheduler.go`）：**执行器 switch case 与 `SupportedCronTaskTypes` 白名单必须双向一致**（已发生 3 类任务全失效）。
- ⚠️ **wails runtime** v2 `runtime.*` 在 ctx 非法时 `log.Fatalf` → `os.Exit(1)`（recover 拦不住）→ 后台任务统一 `data.SafeEventsEmit`；**Web 的 `EventsOff` 是 no-op** → `EventsOn` 必须调返回的 cleanup。

## 其它已踩坑
- `gofmt -l` 误报 CRLF（core.autocrlf=true）：`sed 's/\r$//' f > C:/tmp/x.go && gofmt -d C:/tmp/x.go`；**不要对 `internal/handlers/web_handler.go` 跑 `gofmt -w`**。
- npm/npx 损坏 → `node "D:/Softwares/nvm4w/nodejs/node_modules/npm/bin/npm-cli.js" install`；远程 git 须 `GIT_CONFIG_GLOBAL=/dev/null` + `-c user.name/-c user.email`；全量 `go test ./backend/data` 挂 9 分钟 → 用 `-run`。
- **Go 测试必须 `t.TempDir()` 独立库**（既有测试直连生产库，别效仿）；驱动名 `sqlite`(modernc) 非 `sqlite3`；显式 `sqlDB.Close()` 否则 Windows 删临时目录报占用。
- ⚠️ **同名近似文件极多**：`FloatingAiAssistant.vue`(旧) vs `FloatingAgentAssistant.vue`(新)｜`backend/services/settings_service.go` vs `backend/data/settings_api.go` → **改前按路径精确定位**。

## DevFlow 陷阱索引
- 全文见 `.devflow/memory/LESSONS.md`（git 跟踪可 grep）。**L-53~L-63**（027~029）：负向脚本污染｜行为级断言须证明路径被走过｜文件死≠包死｜内存态副产物也要分片｜列表可见≠内容可读｜全文件子串被同族逃逸｜前端信封隐式契约｜双端共用 bridge｜**元数据空结果→断言恒真**｜**UI 断言要落到改动边界**｜**别按事件名批量解绑**。
- 每批必查三条：**提取失败→空串→断言恒真**（带提取非空自检 G00）｜**弱断言/裸子串误命中**（落到具体函数体、剥注释后判定）｜**空破坏=假绿**（校验内容真变了、负向脚本用守卫名字定位）。
- **工具链**：`devflow init --mode strict` 不清空历史 gates/outputs → 新批次假 PASS（入场备份 `state.json` 后清零）；`gates --ac` 不带目录参数会统计旧批次 → 分母造假；本机 Python shim 与 `os.path` 有确定性互作 → 脚本一律**字符串拼路径**。

## 待办欠账
- 已关闭批次 **021~029**（明细见 git log 与每日日志）。
- **029 遗留**：全站约 20 个 `EventsOn` 订阅点（`App.vue`/`stock.vue`/`knowledge-base-manager.vue:2119` 等）仍依赖 no-op `EventsOff`，路由往返累积监听 → **单列批次逐个补 cleanup**（不要按名字批量解绑，L-63）｜`GET /telegraph/refresh` 带写副作用（未改 POST）。
- **028 遗留**：Web 端**文件批量导入**未接（需 multipart 端点 + 浏览器选择改造，bridge 占位已引导用「手动录入」）｜桌面端 `CreateKnowledgeBase` 丢 embedding 配置（刻意未修）｜长期记忆 `qa_history` 只做存储隔离、跨会话继承语义未动。
- **027 遗留（须单列批次）**：`prompt_templates` 的 `is_public`/`user_id=0` 语义重构｜`signal_record` 拆「信号事实 vs 用户可见性」｜`chat_memory` 71 行 NULL 归属认领（**需产品决策**）｜`ai_config` 4 对「同 key 不同名」｜`ai-assistant-web/` 独立服务仍用不过滤的 `GetPromptTemplateByID`。
  ⚠️ `backend/services/settings_service.go` + `config_service.go` 已于 027 删除（零调用 + 全表 DELETE 地雷）；**`backend/services` 整包仍活跃**。
- **014 欠账**：组件级大改（11 指标开关 + 侧边栏重排、`stock.vue` ~1100 行、飞书机器人、自定义 Header、历史数据清理/监控定时）；二轮 P2：GAP-03 跨引擎迁移｜GAP-06 文件型存储迁移脚本｜`tool_daily_operation_plan.go` 写路径归属(`:91/:248/:472/:518`)。
- **013** ✅ 029 收口（快讯链路 3 项）；5 项 `AddAllStockInfo` 等前端零消费方 → 桌面专用，不接。
- ⚠️ **两个 Agent 浮窗不能删任何一个**：旧 `FloatingAiAssistant`=`SummaryStockNews`｜新 `FloatingAgentAssistant`=`ChatWithAgent`（需 **VIP2**，非 VIP UI 验证打不开属正常）；触发条已三档错开。
- 工作区有大量与批次无关的既有改动（`backend/agent/tools/*`、`backend/data/tool_*.go`、部分前端组件）**仍未提交、勿 `git add -A`**。

## 批次提交记录
- 017 `3bd8028`｜018 `d915caf`｜019 `e826dd0`｜020 `befb35d`｜021 `c3063f4`｜022 `887aed3`｜023 `97f9934`｜024 `50d8b16`｜025 `4256577`｜026 `dbf979c`｜027 `6941a97`｜027 记忆回填 `41e7adc`｜**028 `b65653c`**（KB 图谱 4 项接线 + KB 私有隔离化 + 027 遗留 `main.go` 编译修复）。
