# MEMORY.md - go-stock 项目长期记忆

> 批次细节 `.devflow/<req-id>/`｜逐日 `.workbuddy/memory/`｜教训 `.devflow/memory/LESSONS.md`｜哈希 `git log`（均 git 跟踪）。只留跨批次生效的口径。

## 项目 / 构建
- AI 股票分析工具，桌面 Wails + Web 二开。Go + Vue3 + NaiveUI + Vite｜GORM/SQLite。目录：`backend/data/`(数据/AI) `backend/agent/` `internal/handlers/`(Gin) `internal/webserver/server.go`(路由+Migrate) `frontend/src/services/wails-bridge.js`(API 桥)。
- 上游 `ArvinLovegood/go-stock`(origin/dev)；`dev-web` 走功能块移植(不 merge)。Web 编译 `go build -o go-stock-web.exe ./web/`；端口 `GO_STOCK_WEB_PORT`(默认 8080)。
- DB=SQLite 单文件：`web/main.go`(`GO_STOCK_DB_PATH`)→`db.Init`。桌面 `D:\Softwares\go-stock\data\stock.db`｜Web `E:\LLM\go-stock\data\stock.db`。

## 铁律
- 桌面端不改动(例外见浮标口径 + 036 信号派发)；隔离只施加于用户私有数据；用户可见数据只存一份(`user_id=0` 共享)。
- 路由 `/api/v1/public` 免认证｜`/api/v1/` protected｜`/api/v1/admin` AdminRequired。响应 `gin.H{"code":0,"message":"success","data":...}`(错 `code:-1`)；**`/user/profile` 是扁平结构**，非此包装。
- ⚠️ 禁改 `frontend/wailsjs/`(Wails 生成物)，Web 端只改 `services/wails-bridge.js`。
- ⚠️ 禁 git stash；提交必须精确清单 `git add -- <file>`，禁 `git add -A`。`.gitignore` 的 `data/` 屏蔽 `backend/data/`(已跟踪 `git add -u`，新文件 `-f`)；`.workbuddy/` 已跟踪 → `git add -u --`。
- ⚠️ 「归档自称已提交」不可信 → 实测 `git log` / `LESSONS.md`。

## 六条检查纪律
1. 「文件同步到位」≠「能力可达」：每批做集合差 handlers→server.go→bridge→组件；改共享实现后重跑历史负向脚本(L-72)。
2. 双分支分叉不能用提交数判覆盖 → 符号级集合差 + merge-base。
3. 「签名带 userID」≠「调用方真传」：看赋值点(实例持有≠方法体用了；无 ctx 构造器拿不到)。
4. 守卫自己也要被审查：负向验证(人为破坏必须 FAIL) + 覆盖完整失效面。
5. 数据定性先于加列：先判读路径是否可见他人 → 共享型 0 / 私有型用户 ID。
6. 每层独立成立：data 过滤≠缓存(032)≠写语义(033)≠外部写入口(034)≠「用户看得见」(035)。

## 隔离语义核心(022~034)
- 判定：所有用户可见→`user_id=0` 只存一份；仅本人可见→用户 ID。私有优先→共享回落(`ResolveAIConfigForUser`｜`ResolvePromptTemplateForUser`；可见性谓词唯一来源 `ApplyPromptTemplateVisibility`)。⚠️ 两共享分支不可压成一维：`user_id=0`=平台预置｜`is_public=true`=发布者公开(保留写权限)。
- 共享型三表 `custom_strategies`｜`skills`｜`mcp_servers`：写路径恒落 0 + 归属列 `json:"-"` + 归并迁移 + 共享行写保护；`MigrateShared*Data()` 桌面 `main.go` 与 Web `web_migrations.go` 两侧都调；`chat_memory` 刻意不归一。
- ⚠️ Agent 工具层=第二套鉴权面：写类工具 `NewDataToolWrapperWithCtx` + 门控(`IsUserAdmin`+`mcpWriteGuard`，fail-closed)；读类也须传 `agentUserID(ctx)`；角色判定唯一来源 `user_role.go`。
- ⚠️ 缓存键必须含 userID(032)：仅 6 私有工具插用户段(`privateCacheScopeTools`+`userScopeSegment`)；全局 key 不变。私有 TTL 可能来自组默认(`GetFollowedStocks` 在 `GroupBase:60`)。
- ⚠️ 写工具绝不进缓存+写后失效(033)：`writeSideEffectTools`(31) 作 `cacheTTLForTool` 第 0 级硬闸 + 用户级 epoch；`Clear()` 不可用(连带清 158 公共缓存)。
- ⚠️ 写入口不可封闭时不要缓存私有数据(034)：3 套外部写入口全不经过 `InvokableRun` → 6 私有读工具 TTL 强制 0，硬闸复用 `privateCacheScopeTools` 优先于精确表与组默认。032 用户段 / 033 epoch 保留作纵深防御。代价：统计类全量 FIFO、自选带 groupId N+1；恢复缓存须先封闭写入口。
- ⚠️ 元信息反查同口径：`GetEnabledSkills()` 不过滤 → 按 user_id 过滤会让技能消失。多变体对称校验(同步/异步、桌面/Web)。证据口径：工具缓存用 Go 集成测试(`InvokableRun`)，HTTP 层无法确定性触发 LLM 工具调用；034 全包实测 6 处历史 FAIL(预估 4) → 证据迁移(L-73)。

## 关键文件索引
- `backend/agent/tools/data_tools_cache.go`(`privateCacheScopeTools`/`userScopeSegment`/`writeSideEffectTools`/`bumpPrivateCacheEpoch`/`isPrivateCacheScopedTool`/`cacheTTLForTool`)｜`data_tools_wrapper.go`(`InvokableRun`)；守卫与集成测试 `tool_cache_*_test.go`、`tool_desc_trim_test.go`、`tool_isolation_guard_test.go`(032 `negative_check.py` N6/N11)。
- `backend/data/user_filter.go`(`ApplyUserFilter` 唯一过滤助手)｜`user_isolation_migration.go`｜`ai_config_sharing.go`｜`prompt_template_api.go`｜`user_role.go`｜`cron_task_ref_migration.go`(悬空 aiConfigId 归该用户首个可解析 ID，不归 0)｜`mcp_redact.go`｜`admin_guard.go`｜`utils/auth.js`(`u:<userId>:`)。
- ⚠️ `data.FollowedStock` 无主键 → 显式 `Where(...)` 不丢 error。⚠️ `backend/services/settings_service.go`+`config_service.go` 已 027 删除但整包仍活跃。

## 前端 dist / 实机验证
- Web serve `frontend/dist` 磁盘目录：改源码必须重建(4~9 分钟)。`node node_modules/vite/bin/vite.js build --outDir <临时> --emptyOutDir false` → `mv dist dist-old-X && cp -r 临时 dist`(**`mv` 到 dist 会被拒，用 cp**)。重启后 JWT 随机变 → 需重登。
- 实机：`go build -o go-stock-web-xxx.exe ./web/` 必须 `run_in_background:true`；token 在 `POST /api/v1/auth/register|login` 响应体顶层；playwright `NODE_PATH="D:/Softwares/nvm4w/nodejs/node_modules" node x.js` + `chromium.launch({channel:'chrome'})`；`networkidle` 超时 → `domcontentloaded`；hash 路由 `/#/xxx`。
- ⚠️ 8080 可能是用户自己的服务(`main.exe`) → 不要误杀，用 `GO_STOCK_WEB_PORT` 换端口。
- ⚠️ 本机可能同时有 8080(磁盘 dist) 与 5173(Vite dev server，绑 `[::1]`，`/api` proxy 到 8080)：排查「页面没变」先枚举监听端口；两者加载路径独立，重建 dist 不影响 dev server。8080 静态响应无 `Cache-Control` → 旧 index.html 被启发式缓存，用 `?v=<版本>` / Ctrl+Shift+R / 无痕；旧 hash 请求命中 SPA 回退返回 HTML(200 但非 JS)。5173 HMR 失效时页面仍是旧模块 → 必须整页刷新。
- 路径坑：Write 写 `/tmp/x` 落 `C:\tmp\x` → 统一 `C:/tmp/`。表名坑：`daily_operation_plan`(单数)｜`trading_records`｜`telegraph_list`。
- 定时任务两套独立注册(桌面 `app.go` / Web `scheduler.go`)：switch case 与 `SupportedCronTaskTypes` 双向一致。⚠️ wails runtime v2 ctx 非法 → `os.Exit(1)` → 后台统一 `data.SafeEventsEmit`。
- ⚠️ Vite alias 链：`vite.config.js:27-32` 把各深度 `wailsjs/runtime` 与 `wailsjs/go/main/App` 映射到 `src/utils/wails-bridge.js` → `export * from '../services/wails-bridge.js'`；改 bridge 改 `services/` 那份(L-68)。

## 其它已踩坑
- `gofmt -l` 误报 CRLF(core.autocrlf=true)：`sed 's/\r$//' f > C:/tmp/x.go && gofmt -d C:/tmp/x.go`；勿对 `web_handler.go` 跑 `gofmt -w`。
- npm/npx 损坏 → `node "D:/Softwares/nvm4w/nodejs/node_modules/npm/bin/npm-cli.js" install`；远程 git 须 `GIT_CONFIG_GLOBAL=/dev/null` + `-c user.name/-c user.email`；全量 `go test ./backend/data` 挂 9 分钟 → 用 `-run`。
- Go 测试必须 `t.TempDir()` 独立库；驱动名 `sqlite`(modernc) 非 `sqlite3`；显式 `sqlDB.Close()`。
- ⚠️ 同名近似文件：`FloatingAiAssistant.vue`(旧) vs `FloatingAgentAssistant.vue`(新)｜`app_signal_monitor.go` 在仓库根目录。
- ⚠️ Windows `go test -run 'A|B'` 把 `|` 当管道符；实机 API 列表字段 PascalCase(`ID`/`Price`/`StockCode`) → 断言假红；隐藏元素取文本用 `textContent`(`innerText` 返回空串)。
- ⚠️ 破坏性脚本累计 go test 超 Bash 默认 120s → 给足超时 + SIGTERM/atexit 快照恢复(L-71)。
- ⚠️ **「元素在 DOM、坐标在视口内」≠「用户看得见」(035)**：可拖拽浮标持久化 `side`，`float` 态 48px 圆球隐藏文字、`left` 态贴左边缘，`clampToViewport` 只保证在视口内。排查「功能没了」要检查 `u:<uid>:go-stock.trigger.*` 的形态。

## DevFlow 陷阱索引
- 全文 `.devflow/memory/LESSONS.md`，L-53~L-74。最新五条：L-70 缓存层是独立鉴权面｜L-71 破坏性脚本中断原子性｜L-72 改共享实现须重跑历史负向脚本｜L-73 语义变更会退化历史运行时证据｜L-74 守卫与负向提取口径必须对称、锚点不得落在注释里。
- 每批必查四条：提取失败→空串→断言恒真｜弱断言/裸子串误命中｜空破坏=假绿｜clone 到干净机器守卫还跑得起来吗(L-65)。工具链：`devflow init --mode strict` 不清历史 gates；`gates --ac` 不带目录参数会统计旧批次；脚本一律字符串拼路径。

## 待办欠账
- 已关闭批次 021~036（035 浮标 UI、036 桌面信号派发）、037~039（037 上游同步、038 AI 菜单下线、039 Web 菜单分组对齐桌面）；013 ✅ 029 收口；5 项 `AddAllStockInfo` 等前端零消费方 → 桌面专用。需产品决策：`prompt_templates` 语义重构｜`chat_memory` 71 行 NULL 认领。
- **Web 菜单分组口径(2026-11-22 039 产品决策，039d 复核后定稿)**：首页(独立)｜行情交易=自选/行情/K线/合约/基金｜复盘策略(原「计划复盘」更名)=计划/复盘/晨报/回测/回测统计｜研究分析=研究/知识库｜智能工具=信号监控/画像｜系统=设置/关于/用户管理(admin)/游资(admin)。**已下线的一级菜单项：政策、龙虎** —— 二者是「行情」页内 tab 的重复入口（market.vue:614「政策新闻」tab=`<PolicyNewsList/>`、market.vue:910「游资动向」tab=`<LhbHotMoneyDaily/>`，与菜单路由同组件），桌面端一级菜单只有「市场行情」→ 消除双入口，内容保留在行情页内 tab（路由/页面保留，URL 直达可用）。分组依据=三重证据(桌面端页内 tab 口径 + 页面真实职责实读 + 数据性质与消费者)：游资=席位名录维护配置页(上游为设置页抽屉，Web 唯一宿主=该页，删则不可达)归系统｜画像=AI 偏好学习归智能工具｜回测/回测统计=策略验证归复盘策略。**教训：先问「它是不是别处的重复入口」，再谈归属分组**（前三轮错在给重复入口找分组）。
- **已修(036)**：桌面 OKX 信号自动交易无派发路径 —— `app_signal_monitor.go` 的 `SaveSignalRecords` 原本用 `_` 丢弃 `news`，现消费并 `go dispatchOKXSignalTrades(news)`，与 `internal/handlers/signal_handler.go:34-41` 逐行对称；包级可注入变量 + `app_signal_monitor_dispatch_test.go`(临时库 + spy) 提供桌面侧确定性证据。第二次桌面端破例，范围仅该函数 +12/-1。
- 未修：② `GetChatMemoryList` 无 user_id 过滤(零调用死代码)；③ 034 性能代价(见上)。028 遗留：桌面 `CreateKnowledgeBase` 丢 embedding 配置。014 欠账：组件级大改、GAP-03/06 迁移、`tool_daily_operation_plan.go` 写路径归属。
- **040 安全欠账(用户决策不修)**：v1 赞助码默认 AES key 硬编码 + `tools/gen-sponsor-code` 可伪造任意 vipLevel v1 码 → Web 未注入正式 key 时任何登录用户可自助提权(仅影响 `/sponsor/info` 组件；K线/基金/AI 门控走 `/user/profile` 不受影响)。040 已对齐 v2 Ed25519 验签算法但 Web 不放开入口，v1 兼容分支仍在。收紧需评估存量 v1 兑换用户。
- 已关闭批次追加 040（上游 4350076..b20b5af 3 提交同步：赞助码v2验签对齐+取关联动带userID+输入框clearable+设置页参数绑定；docs 跳过）。上游 `stockCodeVariants` 的 us 分支是死代码(normalizeStockCode 统一 gb_)，勿擅自扩展匹配面。
- 已关闭批次追加 041（上游 b20b5af..origin/dev 20 提交全量同步，用户三项决策均选最激进：全量/AI全摘改造/两个新功能都做）。新增共享型表 `tdx_unusual_events`（TdxUnusualEvent，无 user_id）；TDX 异动看板 researchIndex tab + 7 路由/bridge；股东数据 stock.vue 卡片+表格列；资金流向图；K线 VPVR；LTM 保留策略设置 UI。
- **041 关键口径（跨批次生效）**：①eino 升级前先查本地基线——v0.9.18 已含 `CachedTokens`，上游 v0.9.22→23 的升级对本地多余，剥离 `CacheWriteTokens` 即可零风险摘统计，**未升级 eino**。②上游无 user 键的进程级缓存（recallCacheVal）一律不摘：`buildSelfEvolutionPrompt` 签名无 userID → fail-closed 丢弃，直连 `loadLastSessionRecall`（用户维度检索）。③LTM prune 必须按 `Metadata["user"]` 分组（本地 `ltm_retention.go`），A 超限不删 B；上游全局按 date 删是隐性 P1。④Web LTM 仍禁用（web_handler 501），只落配置能力未启用运行时；`vectorstore.go` 双库分离与本地 028 用户分片冲突，未摘。⑤采集落库要与用户通知开关解耦：无人开启时仍须落库，否则看板恒空。⑥`git merge-file` 大面积双向偏离会跨全文件冲突 → 改「上游版覆盖 + reapplay 本地偏离」。
- 041 隔离负向测试 `backend/agent/prompt_isolation_041_test.go`（源码守卫，含 `stripGoComments` 防注释误命中 L-74）；TDX 落库去重 `backend/data/tdx_unusual_stats_041_test.go`。dist 备份 `frontend/dist-old-041`。
- 已关闭批次追加 042（上游 d70fbcc..e8a646f 1 提交，用户三项决策全选推荐：代理语义全量/ LTM 精修 / 图片下载上游分流版）。提交 `a692e13`(7文件+361/-118) + 归档。AI chat/embedding/老问答链路不再读全局爬虫代理，只看 AI 配置单项开关(关闭恒直连、开启不回退全局)；7 provider 显式注入 HTTPClient 屏蔽环境变量代理；新增 `IsDomesticHost`/`ResolveProxyURLForEndpoint` 国内域名白名单(30+后缀)；`imageDataToBase64` 三方差异采用上游分流版(本地原恒直连)。零前端改动、dist 无需重建。
- **042 关键口径（跨批次生效）**：①代理语义行为变更——此前靠全局代理跑 AI 的用户须在 AI 配置页单独开启，否则断连（灰度提示已记 archive）。②`chat_model_factory.go` 零本地偏离可整文件覆盖，但 `agent_api.go`/`long_term_memory.go`/`openai_tools.go` 有本地二开必须逐 hunk reapplay，三处隔离锚点 `loadUserProfileFor(req.UserID)`/`Metadata["user"]`/`UserID: o.UserID` 全保留。③上游 LTM 单库版 import 的 `compress/gzip`/`encoding/gob` 本地双库版不用——照搬上游 import 会触发未使用编译错，精修前先 grep 使用点。④**假绿再复现**：`go test -run 'TestPromptIsolation041'` 名字不存在时 Go 返回 `[no tests to run]` + exit 0；041 真实测试名是 `TestStaticSysPromptPrefixByteStable`/`TestPromptAssemblyUsesUserScopedProfile`/`TestRecallCacheNotUsed`/`TestPruneGroupsByUser`，必须用 `-v` + grep `=== RUN` 确认真实执行。`go build ./...` 全量约 5.5 分钟(需后台跑)。⑤**042 复审发现的已知缺陷（用户决策不修，保持与上游一致）**：`HttpProxyMode=global` 模式下国内域名分流失效——`ResolveProxyURLForEndpoint` 对国内返回空串 → `CreateProxiedHTTPClient(timeout,"")` 克隆 `sharedTransport`(global 模式已被 ConfigureFromSettings 设了代理) 但空 proxyURL 分支不清 Proxy → 国内图床仍走代理。`overseas`(默认)模式无此问题；本地同步前 `imageDataToBase64` 用 `CreateHTTPClientWithTimeout` 同样受 global 影响，无退化。后续若修须在 `CreateProxiedHTTPClient` 空分支显式 `tr.Proxy=nil` + 负向测试，并接受偏离上游。⑥提交说明"7 个 provider"实为 8 个分支(含 Ark/火山)，全部已注入 HTTPClient。
- **浮标口径(2026-11-15 产品决策，覆盖旧「两个浮窗不能删」)**：只保留 1 个 AI 助手 `FloatingAgentAssistant`=`ChatWithAgent`(VIP2)；旧 `FloatingAiAssistant`=`SummaryStockNews` 文件保留不挂载。`SignalMonitorPanel` 统一挂 `App.vue` 顶层(桌面/Web 互斥渲染=全局唯一挂载点，引擎模块级单例)。Web 端浮标位置键 `scopedKey('go-stock.trigger.signal.v2')`(用 `Auth.currentUserId()` 判空，桌面仍用原键＝零影响)；WebLayout「智能工具」组有「信号监控」菜单项，派发 `go-stock:open-signal-monitor` 让面板只打开不 toggle、不切路由不改 activeKey。admin 在 Web 端自动 VIP2(`wails-bridge.js:979`)。此为「桌面端不改动」铁律的用户明确授权例外(仅 App.vue 挂载层)。036 追加第二次破例：仅 `app_signal_monitor.go` 的 `SaveSignalRecords`(+12/-1)，`app.go`/`wailsjs`/`signal_handler.go`/`okx_signal_trade.go` diff 全 0。
- 工作区有大量与批次无关的既有改动仍未提交、勿 `git add -A`。`frontend/dist-*` 历史构建目录删除会 fail-closed 拦下，属既有惯例，勿反复 `rm -rf`。
