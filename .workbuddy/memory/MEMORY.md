# MEMORY.md - go-stock 长期记忆

> 批次细节 `.devflow/<req-id>/`｜逐日 `.workbuddy/memory/`｜教训 `.devflow/memory/LESSONS.md`(L-53~L-82)｜哈希 `git log`。只留跨批次生效口径。

## 项目 / 构建
- AI 股票分析工具，桌面 Wails + Web 二开。Go + Vue3 + NaiveUI + Vite｜GORM/SQLite。后端 `backend/data/`(平铺包+22 子包并存，隔离补丁在平铺层)、`backend/agent/`、`backend/localapi/`、`internal/handlers/`(Gin)、`internal/webserver/server.go`(路由+Migrate)；Web 桥 `frontend/src/services/wails-bridge.js`。上游 `ArvinLovegood/go-stock`(origin/dev)；Web `go build -o go-stock-web.exe ./web/`；端口 `GO_STOCK_WEB_PORT`。DB=SQLite；Web `E:\LLM\go-stock\data\stock.db`。

## 铁律
- 桌面端不改动(例外仅浮标挂载层 + 036 信号派发)；隔离只施加用户私有数据；用户可见数据只存一份(`user_id=0` 共享)。
- `/api/v1/public` 免认证｜`/api/v1/` protected｜`/api/v1/admin` AdminRequired；响应 `{"code":0,"message":"success","data":...}`(错 `code:-1`)；`/user/profile` 扁平结构。
- ⚠️ 禁改 `frontend/wailsjs/`(Wails 生成物)，Web 只改 `services/wails-bridge.js`。禁 git stash；提交精确清单 `git add -- <file>`，禁 `-A`；`.workbuddy/` 已跟踪用 `git add -u --`。归档「已提交」不可信 → 实测 `git log`/`LESSONS.md`。

## 六条检查纪律
1 文件同步≠能力可达(集合差 handlers→server→bridge→组件)；2 分叉用符号级集合差+merge-base，不比提交数；3 签名带 userID≠调用方真传(看赋值点)；4 守卫须负向验证+覆盖失效面；5 数据定性先于加列；6 每层独立成立(data≠缓存≠写语义≠外部入口≠用户可见)。

## 隔离语义(022~034)
- 可见他人→`user_id=0`；仅本人→用户 ID；私有优先共享回落(`ResolveAIConfigForUser`)。共享三表 `custom_strategies`/`skills`/`mcp_servers`：写恒落 0 + 归并迁移 + 共享行写保护，两侧 `MigrateShared*Data()` 都调；`chat_memory` 刻意不归一。
- Agent 工具层=第二鉴权面：写类 `NewDataToolWrapperWithCtx`+门控 fail-closed，读类也传 `agentUserID(ctx)`；角色唯一源 `user_role.go`。缓存键含 userID(032 六私有工具)；写工具禁缓存+写后失效(033)；外部写入口不可封→6 私有读工具 TTL=0(034)。

## 关键文件
`backend/agent/tools/data_tools_cache.go`｜`data_tools_wrapper.go`｜`backend/data/user_filter.go`(`ApplyUserFilter` 唯一)｜`user_isolation_migration.go`｜`ai_config_sharing.go`｜`admin_guard.go`｜`utils/auth.js`(`u:<uid>:`)。`data.FollowedStock` 无主键→显式 `Where` 不丢 error。

## 前端 / dist / 实机
- serve 磁盘 `frontend/dist`：改源码须重建：`vite build --outDir 新目录` → `mv dist dist-old-X && cp -r 新目录 dist`。重启 JWT 变→重登。token 在 register/login 响应顶层；playwright 装独立 `.smoke/`；hash 路由 `/#/xxx`。
- 8080 可能用户自有服务勿杀，用 `GO_STOCK_WEB_PORT`；5173 dev server 独立于 dist；路径坑 `/tmp/x`→`C:\tmp\x`；`go test -run 'A|B'` Windows 管道符；API 字段 PascalCase。
- 坑：npm install --no-save 破坏 node_modules（estree-walker 升 3.x 破 CJS、prune 孤儿包）→`npm i <pkg>@<old> --no-save --prefer-offline` 恢复；safe-delete 钩子拦 >50 文件删除→build 用全新 outDir；`| tail` 吞退出码须 pipefail。
- 「元素在 DOM」≠「用户看得见」：浮标 `float` 态 48px 球无文字；查 `u:<uid>:go-stock.trigger.*` 形态。vue 编译过≠运行可达，import 缺失只在浏览器 setup 爆；naive-ui 全局注册无需 import。

## 已关闭批次 / 欠账
- 021~044（细节见 `.devflow/memory/LESSONS.md`）。
- 浮标：只留 `FloatingAgentAssistant`=`ChatWithAgent`(VIP2)，Web 键 `scopedKey('go-stock.trigger.signal.v2')`，admin 自动 VIP2。
- 040 安全欠账(用户不修)：v1 赞助码硬编码 key 可伪造提权。未修：`GetChatMemoryList` 无 userID(死代码)；034 性能代价；桌面 `CreateKnowledgeBase` 丢 embedding 配置。
- Web 菜单口径(039)：首页｜行情交易｜复盘策略｜研究分析｜智能工具｜系统；政策/龙虎一级入口已下线。

## 045 批次（前端已交付 `113a08b`，Go 侧全绿）
- 上游全量 3-way merge(base b79d582,205 冲突)：App 嵌 9 域 Service；上游拆 stock.vue→8 个 use* composable，merge 双留→Babel AST 批量删 HEAD 份（工具 `.devflow/045-upstream-sync-2026-12-19/scripts/`）。⚠️ ObjectPattern 解构不可按属性删；App.vue onEvent/isTokenExpired、router.js Auth 是 merge 易丢 import 点。dist 备份 dist-old-045，冒烟 8 路由 0 JS 错误。
- eino 仍未升级；Web LTM 仍 501 禁用。

## 048（commit 0cee3df，2027-01-02）
- 上游 13 提交（982c4d0→805110e）3-way merge，13 冲突；新增 /ai/test、/contracts/okx/derivatives、/signals/wave-trend/scan/*；signal_record 加 pool 列（AutoMigrate 补）。
- ⚠️ 045/046 冲突处理遗留：settings.vue 丢了 UpdateConfig 调用（保存失效）、stock.vue/K线图成旧版残留；已改取上游拆分版+补本地补丁。

## 049 清理 app.go 遮蔽方法（commit 37e5a36，2027-01-02）
- app.go 删 264 个与 9 域 Service 同名的旧 *App 方法（5396→1122 行；AST 按位置删，51 个顶层助手符号未动 + 删 8 个失效 import），App 方法集改由服务提升提供（461 个服务方法，无歧义/无自递归）。
- 服务已含 014/026 隔离补丁；8 个方法返回类型别名不同但参数不变（桌面 wailsjs 无需改）。
- 测试注意：TestCheckStockBaseInfo / TestCheckUpdate 在 NewApp() 无 Wails ctx 下本就失败（runtime.EventsEmit / WithTimeout(nil)），非回归。
- 049b（`ea0474d`）测试崩溃修复：Wails `getFrontend` 对无效 ctx 是 **log.Fatalf 杀进程**（无 panic 栈，表现为测试在下一个用例期间静默退出）→ `app_common.go` 加 `safeEventsEmit`（ctx 无 frontend 值跳过），stock/system 两个服务 36 处替换；`TestProxySpeed` 加 nil→Background 兜底；`TestCheckUpdate` 改 opt-in（`GO_STOCK_TEST_CHECKUPDATE=1`），因为它会真实 `update.Apply` 覆盖本机二进制。其余 ~60 处 `runtime.EventsEmit` 直调仍在 agent/monitor/notify 等文件（同隐患，未替换）。
