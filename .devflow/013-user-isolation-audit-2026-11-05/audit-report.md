# Web端用户数据隔离审计报告

> req-id: `013-user-isolation-audit-2026-11-05`
> 模式: Strict ｜ 范围: 数据层 / Handler 层 / 路由层 / 前端桥接层 / 文件型存储
> 方法: 静态审计（逐文件 Read/Grep）+ **实机端到端验证**（隔离库 + 金丝雀密钥 + 活体监听器）

---

## 0. 结论先行

**隔离逻辑不完整，且存在多个可实机利用的高危漏洞。**

现状可概括为三层割裂：

| 层 | 评级 | 一句话结论 |
|---|---|---|
| 身份认证层 | 🟢 A | JWT 签名校验健全，**userID 全程服务端解析，客户端不可伪造**（无 query/param 取 userID 的路径） |
| 服务端业务隔离 | 🔴 D | **少数表做对了**（trades / follows / groups / prompts / plans / cron / settings 均带 `user_id` 过滤），**大量表根本没做**；且存在 **4 类"读对了但写错了"** 的割裂 |
| 前端状态隔离 | 🔴 F | 30 个 localStorage key **0 个**按用户隔离；登出清理覆盖率 **6.7%**；token 全局单槽导致多标签页**互相顶号** |

**最关键的一句话**：服务端隔离不是"覆盖不全"，而是**"读路径多数做对了、写路径与全局配置路径几乎裸奔"**。

---

## 1. 实机验证清单（全部为真实 HTTP 调用结果，非源码推断）

测试环境：独立 SQLite 副本 `C:/tmp/goaudit/audit.db`，端口 18099，攻击者账号 `attacker1`（userId=8, role=user）。

### V1 ✅ 全局密钥下发 —— 严重（已实机确认）

```
攻击者:  POST /api/v1/auth/register  →  新建普通用户（注册流程不 seed settings 行）
攻击者:  GET  /api/v1/config
```

**实际响应中泄露 13 个全局密钥字段**（`userId` 被改写成 8，但值全是全局 user_id=0 的那一行）：

| 字段 | 泄露值 | 敏感度 |
|---|---|---|
| `okxLiveApiKey` | CANARY_OKX_LIVE_KEY | 🔴 **OKX 实盘交易 Key** |
| `okxLiveSecretKey` | CANARY_OKX_LIVE_SECRET | 🔴 **实盘 Secret** |
| `okxLivePassphrase` | CANARY_OKX_LIVE_PASSPHRASE | 🔴 **实盘口令** |
| `okxApiKey` / `okxSecretKey` / `okxPassphrase` | CANARY_OKX_* | 🟠 模拟盘三件套 |
| `tushareToken` | CANARY_TUSHARE_SECRET | 🟠 Tushare Token |
| `feishuSecret` / `feishuAppSecret` | CANARY_FEISHU_* | 🟠 飞书应用密钥 |
| `dingRobot` | CANARY_DING_ROBOT | 🟠 钉钉机器人 |
| `iwencaiApiKey` / `emApiKey` / `deepSeekSearchApiKey` | CANARY_* | 🟠 数据源 Key |

**根因**：`backend/data/settings_api.go:629-650` `GetSettingConfigByUserID` 在用户无自有行时执行
`*settings = *defaultSettings`（整行浅拷贝）+ 复制 `user_id=0` 的全部 AIConfig。
`Settings` 结构体所有敏感字段 json tag 均为明文（`settings_api.go:40-108`，无 `json:"-"`）。
调用点：`internal/handlers/setting_handler.go:282`（`GET /config`）、`internal/handlers/ai_handler.go:265`（`GET /ai/configs`）。

### V2 ✅ LLM API Key 泄露 —— 严重（已实机确认）

```
攻击者:  GET /api/v1/ai/configs
→ { "name": "GLOBAL-LLM", "apiKey": "CANARY_LLM_APIKEY", "userId": 8 }
```
全局 LLM 供应商 Key 明文下发，新用户首访即取得 → **无限额度盗用，费用计入部署方**。

### V3 ✅ 密钥横向扩散（写回）—— 严重（已实机确认）

```
攻击者:  POST /api/v1/config   （复刻前端 settings.vue saveConfig 的整份回写）
DB 结果: id=7 | user_id=8 | tushare_token=CANARY_TUSHARE_SECRET
                | okx_live_api_key=CANARY_OKX_LIVE_KEY
                | okx_live_secret_key=CANARY_OKX_LIVE_SECRET
                | em_api_key=CANARY_EM_KEY | feishu_secret=CANARY_FEISHU_SECRET
```
全局密钥被**永久复制进每个用户自己的 settings 行**。N 个用户 = N 份管理员密钥副本，
一次备份/SQL 注入即全量扩散且无法追责来源。

### V4 ✅ 普通用户清空全站信号流水 —— 高（已实机确认）

```
攻击者(user 8): DELETE /api/v1/signals/trades
删除前: 2 条（管理员的实盘/模拟盘订单）
删除后: 0 条   ← 全表被清空
```
根因：`backend/data/okx_signal_trade.go:1573-1577` 用 `gorm.Session{AllowGlobalUpdate: true}` 且**无任何 user_id 条件**；
`backend/models/signal_trade_record.go:12-35` 模型层**根本没有 UserID 字段**；
路由 `internal/webserver/server.go:185` 挂在普通 protected 组，**未挂 globalAdmin**。

### V5 ✅ MCP 凭据跨用户读取 —— 高（已实机确认）

```
攻击者: GET /api/v1/mcp/servers
→ { "name":"ADMIN_PRIVATE_MCP",
    "url":"http://10.0.0.5:8080/mcp",
    "headers":"{\"Authorization\":\"Bearer CANARY_MCP_TOKEN\"}",
    "command":"/usr/bin/admin-tool", "args":"[\"--secret\",\"flag\"]" }
```
写侧已挂 `mcpAdmin`，**读侧 `server.go:409-411` 仍是普通 protected** → 任意用户读到内网地址 + Bearer Token + 执行入口。

### V6 ✅ 自定义策略 IDOR + 全局写 —— 高（已实机确认）

```
攻击者: DELETE /api/v1/custom-strategies/1   → "删除成功"，管理员策略被删（COUNT 2→0）
攻击者: POST   /api/v1/custom-strategies     → "添加成功"，全局策略表被污染
```
根因：`models.CustomStrategy` 无 user_id；`backend/data/custom_strategy_api.go:93` 仅 `Where("id=?")`；
路由 `server.go:441-442` 未挂 Admin 组（与 concepts/skills/mcp 的既有约定不一致）。

### V7 ✅ Cron 任务 SSRF —— 高（已实机确认，端到端命中）

```
攻击者: POST /api/v1/cron-task  { taskType:"prompt_plaza_sync",
                                  params:{ apiBase:"http://127.0.0.1:18111", ... } }
攻击者: POST /api/v1/cron-task/5/execute
```
**活体监听器实收 4 个请求**（证明 SSRF 真实生效，非仅配置写入）：

```
[LISTENER] POST /auth/login        body={"password":"p","username":"u"}
[LISTENER] GET  /prompts?page=1...      Auth=Bearer STOLEN_BY_SSRF
[LISTENER] GET  /questions?page=1...    Auth=Bearer STOLEN_BY_SSRF
[LISTENER] GET  /skills?page=1...       Auth=Bearer STOLEN_BY_SSRF
```
根因：`backend/agent/cron_task_api.go:540` `data.NewPlazaSyncService(params.ApiBase)` **未走 `isSSRFBlockedHost`**；
`params.ApiBase` 完全由客户端经 `cron-task` 的 `Params` JSON 注入。
把 `apiBase` 换成 `http://169.254.169.254/latest/meta-data/` 即可打云元数据。

### V8 ✅ 登出不吊销 token —— 高（已实机确认）

```
前端"退出登录" → Auth.clearToken() 只做 localStorage.removeItem('token')
服务端侧: GET /config 仍 HTTP 200  ← token 未失效，仍可用满 24h
对照:     POST /api/v1/auth/logout → GET /config HTTP 401  ← 后端吊销功能是好的
```
根因：`frontend/src/components/layout/WebLayout.vue:138` 从未调用 `apiService.logout()`；
`frontend/src/services/api.js:109-119` 的 `/auth/logout` 调用是死代码（全库无调用点）。

### V9 ✅ 跨用户交易行为侧信道 —— 高（已实机确认）

```
受害者 user7 刚买入 600519
攻击者 user8: GET /api/v1/trades/check-frequent?stockCode=600519
→ data:false  ← 反映了「别人」的交易行为
```
根因：`internal/handlers/web_handler.go:752` 调用 `data.NewStockDataApi().CheckFrequentTrading(stockCode)`，
该实现（`backend/data/stock_data_api.go:3894-3920`）**无 user_id 条件**，统计全体用户。
同文件 `backend/services/trading_service.go:613` 已有正确的 `CheckFrequentTradingWithUser` 版本但未被使用。
双向危害：① 探测他人近期是否交易某股 ② 他人下单导致自己被错误限流。

### V10 ✅ 隔离**做对了**的部分（对照组，务必保留）

| 场景 | 结果 | 证据 |
|---|---|---|
| `GET /api/v1/trades` 读他人交易记录 | ✅ 返回 0 条 | `backend/services/trading_service.go:171-173` 正确过滤 |
| `GET /api/v1/stocks/follow/list` | ✅ 返回 0 条 | `internal/handlers/stock_follow_handler.go` 带 `user_id` |
| `GET /api/v1/prompts/templates` | ✅ 返回 0 条 | `internal/handlers/prompt_handler.go` 带 `user_id` |
| `POST /api/v1/stocks/follow` 写归属 | ✅ 落库 `user_id=8` | handler 层直写，正确赋值 |
| `POST /api/v1/prompts/templates` 写归属 | ✅ 落库 `user_id=8` | 同上 |

> ⚠️ **重要修正**：`backend/data/stock_data_api.go:2810` 的 `GetTradingRecordList` 确实忽略 `query.UserID`，
> 但 **Web handler 走的是 `backend/services/trading_service.go`（已正确过滤）**，该函数当前仅被
> **Agent 侧** `backend/agent/daily_review_api.go:194` 使用 → 风险面是「复盘报告混入他人交易明细」，而非 Web 列表越权。

---

## 2. 四类系统性割裂（修复时按这个分类，不要逐条打补丁）

### 割裂 A：读对写错（模型有 user_id，data 层写入不赋值）

| 表 | 症状 | 位置 |
|---|---|---|
| `followed_stock` | `Follow` 落 `user_id=0`；`UnFollow`/`SetCostPriceAndVolume`/`SetAlarmChangePercent`/`SetTradingPrice` 按 `stock_code` 删改，**跨用户覆盖他人持仓成本与止盈止损** | `backend/data/stock_data_api.go:544/564/574/588/664/693` |
| `prompt_templates` | `AddPrompt` 不复制 `template.UserID` → 落 0；`DelPrompt`/`Update` 按 id 无归属 | `backend/data/prompt_template_api.go:90/119/132` |
| `stock_groups` / `group_stock_info` | `AddGroup`/`AddStockGroup` 不赋 UserID；`RemoveGroup` 等按 group_id 删 | `backend/data/stock_group_api.go:58/131/143/149` |
| `followed_fund` | `FollowFund` 不赋 UserID | `backend/data/fund_data_api.go:937` |
| `ai_config` | ~~`updateAiConfigs` 全表删~~ **【2026-11-05 复核修正：Web 端不成立，降级为桌面路径遗留】** Web 的 `POST /config` → `UpdateConfigByUserID` → `updateAiConfigsByUserID`（`:857`，先 `Where("user_id = ?").Delete` 再强制 `ID=0` 重建）**带过滤，无 IDOR**；`PUT /ai/configs` 同理。全表 `DELETE FROM ai_config`（`:484`）仅在桌面路径 `UpdateConfig`/`UpdateAiConfigsOnly` 与死代码 `backend/services/settings_service.go:72` 中调用，Web handler 零引用 | `backend/data/settings_api.go:484/516/553/857` |

### 割裂 B：模型层无隔离字段（根本没设计隔离）

`signal_trade_record`、`daily_reviews`、`morning_strategies`（**带 uniqueIndex 一天一条 → 后生成覆盖先生成**）、
`prompt_backtest_tasks`(+picks)、`skills`、`custom_strategies`、`mcp_servers`(+tools)、`chat_memory`。

### 割裂 C：Agent 侧绕过 services 层

`backend/agent/daily_review_api.go:194/210` 调 `data.NewStockDataApi().GetTradingRecordList/GetTradingRecordStatistics`
→ **全用户交易记录**进 AI 复盘 prompt（会推到飞书/钉钉）；
`backend/agent/morning_strategy_api.go:236` 与 `backend/agent/user_profile_learner.go:281`
读**全用户自选股**（含成本价/止盈止损）→ 喂给 AI + 写进全局画像文件。

### 割裂 D：文件型存储零用户维度

`backend/agent/agent.go:610` `RootDir()` 为全局单根目录，**全盘无一处按 userID 分目录**：
skills(`agent.go:442`) / 报告归档(`agent_api.go:173`) / 用户画像(`user_profile_learner.go:51`) /
learnings(`agent_self_evolution.go:185`) / 知识库向量库(`knowledge_base.go:231`) / 导出文件(`tool_export_table.go:105`)。

---

## 3. 前端隔离（独立于后端的高危面）

| # | 问题 | 位置 | 实害 |
|---|---|---|---|
| F1 | **token / user_info 全局单槽，无用户维度** | `frontend/src/utils/auth.js:3-4` | 同浏览器多标签页登录不同用户 → **后登录者 token 覆盖前者，前者的请求头被换成别人的有效凭据**，界面显示的是别人的数据 |
| F2 | **26 个业务 localStorage key 零隔离、零登出清理** | 全部 key 定义点；清理点仅 `auth.js:23-29`（只删 2 个） | `go-stock-agent-active-session`（**他人聊天记录**）、`signal-monitor-settings`（**他人监控池**）、`promptPlazaPassword`（**外部广场明文密码**）等全部留存给下一位登录者 |
| F3 | **登出不调后端 `/auth/logout`** | `WebLayout.vue:138`；死代码在 `api.js:109-119` | 服务端 token 24h 内持续有效（已实机确认 V8） |
| F4 | **跨标签页登出广播失效** | `auth.js:27-28` set-then-remove；`auth.js:50` `onCrossTabLogout` 全库零调用点 | Tab A 登出，Tab B 不知情继续用旧 token |
| F5 | **前端用可伪造的 `user_info.role` 做 UI 授权** | `FloatingAiAssistant.vue:677-683`、`TradingRecordManager.vue:248-254`、`WebLayout.vue:152-155` | 客户端授权（非安全边界），误导性 UI |
| F6 | **广场明文密码落 localStorage** | `skillPlaza.vue:349,371`、`promptPlaza.vue:461,484`、`plazaAuthModal.vue:146` | Web 端已改服务端会话制，但**写入路径未随之关闭** |
| F7 | **bridge 导出 ↔ 后端路由失配** | 7 条 404 死导出（`wails-bridge.js:3006-3050`，`.catch(()=>({}))` 静默吞错）；13 条后端有路由但 bridge 缺失 | 功能不可达 + 故障不可观测 |

> ✅ **修正一条常见误解**：Web 端**并没有**残留原生 wailsjs 调用。`frontend/vite.config.js:22-33` 用 alias 把
> `'../wailsjs/go/main/App'` 等重定向到桥接层；实测构建产物 `frontend/dist/assets/**` 中
> `window['go']['main']['App']` 出现 **0 次**。但 alias 是**相对路径前缀匹配**，只覆盖 3 种深度，
> 未来新增 `../../../../wailsjs/...` 会击穿护栏导致 Web 端白屏 —— 建议补 ESLint `no-restricted-imports`。

---

## 4. 修复优先级

### P0（立即，阻断性安全）

| # | 动作 | 位置 |
|---|---|---|
| 1 | **`GET /config` / `GET /ai/configs` 响应剥除全部密钥字段**（改 `json:"-"` 或专用 DTO 掩码） | `backend/data/settings_api.go:40-108, 278-300` |
| 2 | **移除 `GetSettingConfigByUserID` 的「整行复制全局密钥」逻辑**；如需模板，只复制非敏感字段 | `backend/data/settings_api.go:629-650` |
| 3 | `UpdateConfigByUserID` 对密钥字段做**「留空=不修改」**保护 | `backend/data/settings_api.go:723+` |
| 4 | **`DELETE /signals/trades` 挂 `globalAdmin`** | `internal/webserver/server.go:185` |
| 5 | `GET /mcp/servers*` 响应剥离 `Headers`/`AuthConfig`/`Command`/`Args`，或挂 `mcpAdmin` | `server.go:409-411` + `backend/models/models.go:1855-1877` |
| 6 | **cron `Params.apiBase` 补 `isSSRFBlockedHost`**；`TaskType` 白名单；`PromptId`/`AiConfigId` 校验归属；`executeMarketAnalysis` 传 `UserID: task.UserID` | `backend/agent/cron_task_api.go:291/393/396-401/540` |
| 7 | **`POST/DELETE /custom-strategies` 挂 Admin 组**（或给模型加 user_id 做 per-user） | `server.go:441-442` |

### P1（结构性，堵住复发）

| # | 动作 |
|---|---|
| 8 | **建统一过滤助手**：参照 `backend/data/signal_record_api.go:171` `applySignalUserFilter` 与 `daily_operation_plan_api.go:179` `firstUserID`，抽 `applyUserFilter(q, userID)` 供全数据层复用 |
| 9 | **写方法签名强制带 `userID uint` 并在函数内部赋值**（消除「靠调用方记得预置」模式） |
| 10 | **`CheckFrequentTrading` 改用 `services/trading_service.go:613` 的 `CheckFrequentTradingWithUser`** |
| 11 | **前端 token/缓存按用户命名空间**：`storageKeys.forUser(userId)` 前缀 + 登出按前缀批量清理 |
| 12 | **`handleLogout` 先 `await apiService.logout()` 再清本地** |
| 13 | **`ai_assistant_api.go:78-81` 更新分支补 `user_id`**；`agent_feedback_api.go:63-64` 幂等更新补 `user_key` |
| 14 | **`signal_trade_record` 等 8 张表加 UserID + 迁移补列**；`daily_reviews`/`morning_strategies` 的 uniqueIndex 改为 `(user_id, date)` |

### P2（纵深防御）

| # | 动作 |
|---|---|
| 15 | `RootDir()` 扩展为 `RootDir(userID)` → `<root>/users/<userID>/`；至少优先拆 `user_profile_learner.go:51`（画像，私有度最高）与 `agent_api.go:173`（报告归档） |
| 16 | 启用 `PermissionRequired`（`internal/middleware/role.go` 已定义但**全仓零使用**）→ 恢复 admin/super_admin 分级 |
| 17 | admin 组补 self-check（`UpdateUserInfoHandler`/`UpdateUserRoleHandler`/`ResetUserPasswordHandler`/`UpdateUserActiveStatus`），与 `DeleteUserHandler:349` 的严谨做法对齐 |
| 18 | `DeleteUser` 级联清理该用户所有私有表数据 |
| 19 | `PlazaProxy` 的 `req.Path` 做 `path.Clean` + 拒绝 `..` |
| 20 | **修 `backend/security/crypto.go:19` 的 `devFallbackKey`**：43 字节 → `aes.NewCipher` 报 `invalid key size 43`，未设 `GO_STOCK_SECRET_KEY` 时加解密**必然失败** |

---

## 5. 审计方法与边界

- **静态审计**：逐文件 Read/Grep，覆盖 `backend/models/*`、`backend/data/*`、`backend/agent/*`、`backend/services/*`、`internal/handlers/*`、`internal/webserver/server.go`、`internal/middleware/*`、`frontend/src/**`
- **实机验证**：隔离 SQLite 副本 + 金丝雀密钥 + 活体 HTTP 监听器，10 项端到端复现（V1–V10）
- **对照组**：V10 验证了做对的部分，避免"以为全错"式误判
- **本次审计零源码改动**，仅产出本报告
- **未覆盖**：`frontend/dist` 构建产物未重建；`backend/services` 未逐函数复核（仅在交叉验证时引用）；上游 `origin/dev` 未纳入对比（本次只审 Web 端隔离）

---

## 6. 给后续批次的一句话

**不要再逐条打补丁。** 当前同一个业务存在 2–3 套并行实现（自选股：data 层无隔离 / services 层有隔离 / handler 层手写 db.Dao 有隔离），
不先收敛到单一实现，下次新增入口必然重犯。建议顺序：
**① 先补密钥脱敏（止血）→ ② 建 applyUserFilter 统一助手 → ③ 收敛三套实现 → ④ 再补数据层缺列 → ⑤ 前端命名空间化**。

---

## 7. 复核补录（2026-11-05 15:50–16:00）：数据库定位 + 生产数据实锤

### 7.1 数据库位置的代码级结论

**go-stock 的数据库是 SQLite 单文件，代码层面不存在任何 MySQL 连接路径。**

路径解析链（全部由代码决定，无配置文件）：

| 环节 | 位置 | 行为 |
|---|---|---|
| 入口 | `web/main.go:42-43` | **仅 Web 端**读 `GO_STOCK_DB_PATH` |
| 入口 | `main.go:81`（桌面）/ `ai-assistant-web/server.go:57` | `db.Init("")` |
| 落点 | `backend/db/db.go:73,86-88` | 路径为空 → `apppath.File("stock.db")` |
| 解析 | `backend/apppath/apppath.go` `resolve()` | ① `GO_STOCK_ROOT_DIR` ② cwd 下有 `data/stock.db` ③ exe 同级有 `data/stock.db` ④ macOS `.app` → `~/Library/Application Support/go-stock` ⑤ 其它平台 → exe 同级 ⑥ `os.UserConfigDir()/go-stock` ⑦ `os.TempDir()/go-stock` |
| 容器 | `Dockerfile:50` / `docker-compose.yml:25` | `/app/data/stock.db`，挂载 `./data:/app/data` |

本机实测落点：
- 桌面端（PID 24844）→ `D:/Softwares/go-stock/data/stock.db`（1.0 GB + 392 MB WAL，活跃写入）
- Web 端（PID 16732，14:09 启动）→ `E:/LLM/go-stock/data/stock.db`（78.6 MB + WAL，活跃写入）

**5 条硬证据排除 MySQL**：
1. `backend/db/db.go:96` `gorm.Open(sqlite.New(sqlite.Config{DriverName:"sqlite", ...}))` —— 驱动写死，无分支
2. `backend/db/db.go:73` 形参名即 `sqlitePath`；`resolveDBPath`（`:36-43`）只做文件路径处理（截掉 `?` 后缀）
3. `go.mod:63,66` 仅 `gorm.io/driver/sqlite` + `modernc.org/sqlite`；全仓 0 处 mysql driver；`git log --all --grep=mysql` 无命中
4. 迁移路径含 **SQLite 私有语法**，在 MySQL 上直接语法报错：
   - `internal/migrations/web_migrations.go:62` `SELECT COUNT(*) FROM pragma_table_info(?)`
   - `internal/migrations/web_migrations.go:64` `ALTER TABLE ... ADD COLUMN user_id INTEGER DEFAULT 0`
   - `backend/data/settings_api.go:485` `DELETE FROM sqlite_sequence`
   - `backend/data/signal_record_api.go:41` 查 `sqlite_master`
5. 本机 MySQL 8.4（10 个业务库）用 go-stock 的 **54 张表名全库匹配 → 0 命中**

### 7.2 生产数据实锤（真实库 `E:/LLM/go-stock/data/stock.db`，只读查询）

| 现象 | 证据 | 含义 |
|---|---|---|
| **密钥横向扩散已发生** | user_id=1 与 user_id=5 的 settings 行，其 `tushare_token` 与全局行(user_id=0)**逐字节相同**；user_id=5 的 `em_api_key` 亦相同；user_id=2 未扩散 | 割裂 A 不再是理论风险，真实库里已有 2 个用户持有管理员全局密钥副本 |
| **9 个真实付费 LLM Key 处于孤儿行** | `ai_config` 9 行 `user_id=NULL`（deepseek / scnet / kimi-k2.5 / claude-kiro / glm / openai-codex-oauth + 2 个本地），`api_key` 长度 35~73、`sk-` 开头 | ① `WHERE user_id = ?` 恒不命中（NULL≠N）→ 任何用户都读不到；② `Where("user_id = ?", userID).Delete()` 也**永远删不掉** → 永久残留；③ 来源是 AutoMigrate 加列时旧行为 NULL，非写入不赋值 |
| 桌面端读路径不过滤 | `backend/data/settings_api.go:584` `db.Dao.Model(&AIConfig{}).Find(&aiConfigs)` | 会把全部 89 行（含 admin 的 80 行）读进内存。**但** `internal/handlers/contract_handler.go:32` 只输出 `BinanceProxy/BitgetProxy` 两个字段 → **不泄露 api_key**（此条不作为漏洞计） |
| 真实账号结构 | `users`：1 admin + 6 普通用户（test / test1 / test123 / diag_test_tmp / devflow_test_1011 / tmp_verify_012b） | 隔离缺陷的实际受害面：所有普通用户均可触发 |

### 7.3 自我纠正（上一版报告的误判）

**`ai_config` 的 `DELETE FROM ai_config` 全表删，对 Web 端不成立。** 已修正 §3 割裂 A 表格。
- Web `POST /config` → `data.UpdateConfigByUserID` → `updateAiConfigsByUserID`（`:857`）：先 `Where("user_id = ?").Delete` 再强制 `ID=0` 重建 → **有过滤、无 IDOR**
- Web `PUT /ai/configs` → `data.UpdateAiConfigsByUserID` → 同上
- 全表删仅存在于桌面路径（`UpdateConfig` / `UpdateAiConfigsOnly`）与**死代码** `backend/services/settings_service.go:72`（`SettingsService`/`ConfigService` 在 `internal/handlers` 与 `internal/webserver` 中**零引用**）

### 7.4 若生产环境确实是 MySQL：结论只会更严重

审计根因全在 **Go 代码层**（ORM 查询条件、路由挂载、前端调用），与 DB 引擎无关，换 MySQL 后 10 项复现**全部依然成立**，另有 2 处放大：

1. **全局 AI 配置泄露面放大**：MySQL 上 GORM 的 `uint` `user_id` 生成 `bigint unsigned NOT NULL DEFAULT 0` → 那 9 个带真实 key 的配置在 MySQL 上就是 `user_id=0` → `backend/data/settings_api.go:641` 的 `Where("user_id = ?", 0)` **直接命中** → 新用户注册即白拿 6 个真实付费 key。SQLite 上因历史迁移残留 NULL 而侥幸躲过。
2. **无 WHERE 全表 DELETE 后果放大**：`DELETE FROM signal_trade_record`（`backend/data/okx_signal_trade.go:1573`）与桌面路径的 `DELETE FROM ai_config`（`:484`）在 InnoDB 上是无 WHERE 全表 DELETE → **全表行锁 + redo/binlog 膨胀**，比 SQLite 更慢且更易拖垮实例。

**前置动作**：需要生产环境那份代码（或其 go.mod / db 初始化实现）才能对 MySQL 做实机复现；本仓库这份代码无法连接 MySQL。
