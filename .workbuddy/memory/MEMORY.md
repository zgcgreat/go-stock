# MEMORY.md - go-stock 长期记忆

> 批次细节 `.devflow/<req-id>/`｜逐日 `.workbuddy/memory/`｜教训 `.devflow/memory/LESSONS.md`(L-53~L-82)｜哈希 `git log`。只留跨批次生效口径。

## 项目 / 构建
- AI 股票分析工具，桌面 Wails + Web 二开。Go + Vue3 + NaiveUI + Vite｜GORM/SQLite。后端 `backend/data/`(044 起平铺包+22 子包并存，隔离补丁在平铺层)、`backend/agent/`、`backend/localapi/`(044 新增,仅代码落地不暴露)、`internal/handlers/`(Gin)、`internal/webserver/server.go`(路由+Migrate)；Web 桥 `frontend/src/services/wails-bridge.js`。
- 上游 `ArvinLovegood/go-stock`(origin/dev)，dev-web 走功能块移植(不 merge)。Web `go build -o go-stock-web.exe ./web/`；端口 `GO_STOCK_WEB_PORT`。
- DB=SQLite 单文件；Web `E:\LLM\go-stock\data\stock.db`，桌面 `D:\Softwares\go-stock\data\stock.db`。

## 铁律
- 桌面端不改动(例外仅浮标挂载层 + 036 信号派发)；隔离只施加用户私有数据；用户可见数据只存一份(`user_id=0` 共享)。
- `/api/v1/public` 免认证｜`/api/v1/` protected｜`/api/v1/admin` AdminRequired；响应 `{"code":0,"message":"success","data":...}`(错 `code:-1`)；`/user/profile` 扁平结构。
- ⚠️ 禁改 `frontend/wailsjs/`(Wails 生成物)，Web 只改 `services/wails-bridge.js`。禁 git stash；提交精确清单 `git add -- <file>`，禁 `-A`；`.workbuddy/` 已跟踪用 `git add -u --`。归档「已提交」不可信 → 实测 `git log`/`LESSONS.md`。

## 六条检查纪律
1 文件同步≠能力可达(集合差 handlers→server→bridge→组件)；2 分叉用符号级集合差+merge-base，不比提交数；3 签名带 userID≠调用方真传(看赋值点)；4 守卫须负向验证+覆盖失效面；5 数据定性先于加列；6 每层独立成立(data≠缓存≠写语义≠外部入口≠用户可见)。

## 隔离语义(022~034)
- 可见他人→`user_id=0`；仅本人→用户 ID；私有优先共享回落(`ResolveAIConfigForUser`/`ResolvePromptTemplateForUser`)。`user_id=0`=平台预置 ≠ `is_public=true`=发布者公开。
- 共享三表 `custom_strategies`/`skills`/`mcp_servers`：写恒落 0 + 归属列 `json:"-"` + 归并迁移 + 共享行写保护，两侧 `MigrateShared*Data()` 都调；`chat_memory` 刻意不归一。
- Agent 工具层=第二鉴权面：写类 `NewDataToolWrapperWithCtx`+门控 fail-closed，读类也传 `agentUserID(ctx)`；角色唯一源 `user_role.go`。
- 缓存键含 userID(032 六私有工具)；写工具禁缓存+写后失效(033 `writeSideEffectTools`)；外部写入口不可封→6 私有读工具 TTL=0(034)，032/033 保留纵深，恢复缓存须先封写入口。
- 元信息反查同口径(`GetEnabledSkills()` 不过滤)；多变体对称校验；HTTP 层无法触发 LLM 工具调用 → Go 集成测试(`InvokableRun`)。

## 关键文件
`backend/agent/tools/data_tools_cache.go`｜`data_tools_wrapper.go`｜`backend/data/user_filter.go`(`ApplyUserFilter` 唯一)｜`user_isolation_migration.go`｜`ai_config_sharing.go`｜`prompt_template_api.go`｜`cron_task_ref_migration.go`｜`mcp_redact.go`｜`admin_guard.go`｜`utils/auth.js`(`u:<uid>:`)。`data.FollowedStock` 无主键→显式 `Where` 不丢 error。

## 前端 / dist / 实机
- serve 磁盘 `frontend/dist`：改源码须重建(4~9min)：`vite build --outDir 临时` → `mv dist dist-old-X && cp -r 临时 dist`(`mv` 到 dist 被拒)。重启 JWT 变→重登。
- `go build ... ./web/` 须后台跑；token 在 register/login 响应顶层；playwright `NODE_PATH=... node x.js` + chrome channel；`domcontentloaded`；hash 路由 `/#/xxx`。
- 8080 可能用户自有服务勿杀，用 `GO_STOCK_WEB_PORT`；5173 dev server(`[::1]` proxy 8080)独立于 dist；缓存用 `?v=` / 强刷。
- 路径坑 `/tmp/x`→`C:\tmp\x`；表名 `daily_operation_plan`/`trading_records`/`telegraph_list`；定时任务桌面 `app.go`/Web `scheduler.go` 双向一致，后台 `data.SafeEventsEmit`；Vite alias `wailsjs`→`utils/wails-bridge.js`→`services/wails-bridge.js`。
- 坑：`gofmt -l` CRLF 误报(`sed 's/\r$//'`)；npm 坏用绝对 node 路径；`go test -run 'A|B'` Windows 管道符；API 字段 PascalCase；隐藏元素 `textContent`；破坏性脚本给足超时+SIGTERM 快照恢复。
- 「元素在 DOM」≠「用户看得见」：浮标 `float` 态 48px 球无文字、`left` 贴边；查 `u:<uid>:go-stock.trigger.*` 形态。

## 已关闭批次 / 欠账
- 021~044。041 上游 20 提交全量同步，新增共享表 `tdx_unusual_events`；Web LTM 仍 501 禁用；LTM prune 按 `Metadata["user"]` 分组；eino 未升级(v0.9.18 已够)。042 代理语义变更(AI 配置单独开关，关闭恒直连)；`global` 分流失效不修。044 上游 67 提交全量同步(`e8a646f..b79d582`，提交 `7e803ea`)：平铺 data 包+22 子包并存，4 个 alias/bridge 衔接；localAPI(21)/compact(12)/Gemini/飞书增强代码落地；Web LTM 仍 501 禁用；eino 仍未升级。教训 L-80~L-82(3-way merge 同步法/并存桥接/审查先核实基线)。044 运行时交付(`defa99d`+二轮)：修 5 处前端合并回归 + router.js import 段重建 + 10 文件缺失导入 + settings 广场账号脚本块补齐，浏览器 8 路由冒烟全过；补 TDX 异动画像/模板归因回填/币安交易面板 14 Env 双通道；`template_backfill` NULL 扫描修复；6 个遗漏文件入库(app_binance 对、BinanceTradingPanel、StockUnusualProfileModal、markdown.js、vipStatus.js)；dist 已换装(备份 dist-old-044)、冒烟 5 项全过。
- 浮标：只留 `FloatingAgentAssistant`=`ChatWithAgent`(VIP2)，Web 键 `scopedKey('go-stock.trigger.signal.v2')`，admin 自动 VIP2(`wails-bridge.js:979`)。
- 040 安全欠账(用户不修)：v1 赞助码硬编码 key 可伪造提权(仅 `/sponsor/info`)。
- 未修：`GetChatMemoryList` 无 userID(死代码)；034 性能代价；桌面 `CreateKnowledgeBase` 丢 embedding 配置。
- Web 菜单口径(039 决策)：首页｜行情交易｜复盘策略｜研究分析｜智能工具｜系统；政策/龙虎一级入口已下线(内容保留行情页 tab)。
