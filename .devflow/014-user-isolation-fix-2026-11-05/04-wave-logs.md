# 04 · Wave 执行日志（014-user-isolation-fix-2026-11-05）

本文件记录 Phase 4 实施阶段的逐 Wave 实际动作、偏差与验证结果。
产物与代码严格对应：每条「实际改动」都可在对应 commit 的 diff 中复核。

---

## Wave 1（T01–T05，5 任务并行）

### 实际改动清单

| 任务 | 状态 | 文件 | 实际动作 |
|---|---|---|---|
| T01 统一过滤助手 + 脱敏白名单 | ✅ | `backend/data/user_filter.go`（新增，404 行） | `ApplyUserFilter` / 公开白名单 87 项 / 敏感名单 14 项 / `ToPublicSettingConfig` / `ToPublicAIConfigs` / `CopyPublicSettingValues` / `CopyPublicAIConfigValues` / `SettingFieldNames` / `AIConfigFieldNames` |
| T02 SSRF 导出到 security | ✅ | `backend/security/ssrf.go`（新增）、`internal/handlers/web_handler.go` | 原样搬迁 `IsSSRFBlockedHost` / `IsPrivateIP`；handler 侧保留同名薄包装，既有 5 个调用点零改动 |
| T03 crypto fallback key 修复 | ✅ | `backend/security/crypto.go` | 常量改为**恰好 32 字节**（`go-stock-dev-fallback-key-32byte`）+ `normalizeKey()` 统一归一化，环境变量分支语义不变 |
| T04 8 模型补 UserID + 复合索引 | ✅ | `backend/models/models.go`、`backend/models/signal_trade_record.go` | SignalTradeRecord / Skill / CustomStrategy / MCPServer / DailyReview / MorningStrategy / PromptBacktestTask / PromptBacktestPick 补 `UserID`；DailyReview·MorningStrategy 单列 uniqueIndex → 复合 `(user_id, 日期)` |
| T05 数据层写路径 user_id | ✅ | `backend/data/stock_data_api.go`、`prompt_template_api.go`、`stock_group_api.go`、`fund_data_api.go` + `tool_*.go` + `backend/agent/tools/*` + `app*.go` | 7 个关注类写方法 + 提示词增删 + 分组增删改排 + 基金关注/取消全部改为「签名带 userID、内部赋值、条件带 user_id」 |

### 白名单统计（脚本程序化提取，非手抄）

- `Settings`：**101 个 json 字段** = 87 公开 + 14 敏感
  - 97 个显式 `json:` tag 字段 + `gorm.Model` 摊平出的 `ID` / `CreatedAt` / `UpdatedAt` / `DeletedAt`
  - 敏感 14 项：`tushareToken` `dingRobot` `feishuRobot` `feishuSecret` `feishuAppSecret`
    `okxApiKey` `okxSecretKey` `okxPassphrase` `okxLiveApiKey` `okxLiveSecretKey` `okxLivePassphrase`
    `iwencaiApiKey` `emApiKey` `deepSeekSearchApiKey`
- `AIConfig`：**20 个 json 字段** = 18 公开 + 2 敏感（`apiKey`、`extraHeaders`）

> **相对设计的唯一增补**：`feishuRobot` 与 `extraHeaders` 被纳入敏感类。
> 理由：飞书机器人 Webhook URL 尾部本身就是凭据（等价于密钥）；`extraHeaders` 常含
> `Authorization: Bearer sk-xxx`。二者泄露后果与 apiKey 同级，且 Web 前端未提供其编辑入口，隐藏无副作用。

### 验证结果

| 项 | 结果 |
|---|---|
| `go build ./...`（含桌面端根包） | ✅ |
| `go build -o go-stock-web.exe ./web/` | ✅ |
| `go vet ./backend/... ./internal/...` | ✅ |
| `go test ./backend/agent/...` | ✅ ok 40.4s / 3.9s |
| `go test ./backend/data -run 'TestFollow\|TestGroup\|TestPrompt\|TestFund\|TestStockGroup'` | ✅ ok |
| 投影行为临时断言（敏感字段不出现在响应、`<field>Configured` 存在、公开字段保留、复制不携密） | ✅ 通过（临时测试已删，正式守卫测试在 T22） |

### 与设计的偏差（已回写 D 决策）

1. **T05 的作用域超出原任务描述**：原任务只列了 4 个 data 文件，但改签名必然牵连
   `backend/data/tool_*.go`（Agent 工具注册表）与 `backend/agent/tools/*`（eino 工具层）。
   处置：在这两处引入 **userID 载体**——
   - `data.ToolContext.UserID`（data 层工具）
   - `tools.AgentMeta.UserID`（eino 层工具）
   - eino 工具新增 `NewDataToolWrapperWithCtx` 构造器（工具是**进程级单例**，
     `buildStaticTools` 的 `staticToolsOnce`，构造期拿不到 userID，只能在执行期从 ctx 取）。
   **T13 只需在 Agent 入口把真实 userID 注入这两处载体即可闭环。**
2. **`Group`/`GroupStock`/`PromptTemplate`/`FollowedFund` 的 Web handler 早已自建隔离逻辑**
   （`internal/handlers/stock_follow_handler.go`、`stock_group_handler.go`、`fund_handler.go`），
   data 层函数实际只被桌面端与 Agent 工具调用。因此 T05 的收益是
   **「桌面端调用点显式化 + Agent 工具路径开始受约束」**，而非修复 Web handler。

### 过程中的两个自查纠错（重要教训）

1. **脚本吞代码**：首次用「行数组切分 → 转换 → 重新 join」的方式改
   `backend/agent/tools/data_tools_wrapper.go` 时，`continue` 分支跳过了向输出数组
   追加内容的步骤，**导致 348 行工具参数定义被静默删除**（8168 → 7820 行），
   而 `go build` 仍然通过（工具参数是 map 字面量，删掉也能编译）。
   处置：`git checkout --` 回滚 → 重写脚本（先整文件字符串替换、再做行块转换，
   转换分支必须 `out.extend(block)`）→ **加行数断言**（8168 → 8205，净增 37 行 = 新增代码量）。
   **教训：批量改超长文件必须断言行数变化，不能只看编译是否通过。**
2. **gofmt 噪音**：`gofmt -w backend/agent/tools/` 与 `internal/handlers/web_handler.go`
   把仓库里**既有��坏缩进**整片重排（web_handler.go 产生 175 行纯空白 diff）。
   处置：`git checkout --` 回滚 `web_handler.go`，改为只重放必要改动（7 增 / 36 删）；
   `okx_tool.go` / `bk_dict_tool.go` / `streaming_shell_test.go` 三个纯格式化文件一并回滚。
   `backend/models/models.go` 的对齐变化是 gofmt 在新增字段后的必然重排，保留。

### 顺带修复的既有编译错误（与用户隔离无关，HEAD 上已损坏）

根包（桌面端 Wails）在 HEAD 上**本就无法编译**，导致「桌面端零影响」无法用编译验证。
本批次一并修复（独立 commit C0，便于单独回滚）：

| 位置 | 错误 | 修复 |
|---|---|---|
| `app_common.go:380` | `ChatWithContext` 位置参数与 `ChatRequest` 结构体签名不匹配 | 改为结构体传参，逐字段对应原位置参数 |
| `app_common.go:446` | 同上（KB 问答路径） | 同上 |
| `app_signal_monitor.go:71` | `SaveSignalRecords` 返回 2 值，调用点按 1 值接收 | 改为 `if _, err := ...` |
| `app_signal_monitor.go:91` | `ClearSignalRecords(0)` 缺参数 | 改为 `ClearSignalRecords("", 0)` |
| `main.go:193` | 用了 `filepath.Join` 但未 import | 补 `"path/filepath"` |

修复后 `go build ./...`（含根包）通过。

### 遗留观察（不在 013 审计范围，登记备查）

- `stock_concepts` / `concept_stock` 表**无 user_id**：概念是全局共享词表（设计如此），
  但「概念-股票归属」是全局的 → 用户 A 给某股票打的概念标签，用户 B 关注同一股票时可见。
  影响面是标签名（非机密），本批次不改；后续可按 `UserID` 补列。
- `ai_config` 生产库 9 行 `user_id IS NULL`（桌面全局配置）：SQLite 下 `Where("user_id = ?", 0)`
  **不匹配 NULL**，因此这些行既不会被复制给新用户、也不会被 Web 读到
  （即 AC-2 在 SQLite 上当前**未实际发生泄露**）；但若换到 MySQL
  （`user_id bigint unsigned NOT NULL DEFAULT 0`）这 9 行会变成 0 → 复制路径命中 → **泄露成立**。
  T06 移除复制路径后两种引擎都安全。

---

## Wave 2（T06–T12，7 任务）

> 波次主题：**密钥止血 + 越权堵口**。设计标注「建议单独先上线」——本波次关闭了
> 013 审计中全部 P0（全局密钥泄露）与三类越权路由，风险收益比最高。

### 2.1 任务完成情况

| 任务 | 主题 | 状态 | 关键产出 |
|---|---|---|---|
| T06 | settings 全局模板只复制非敏感字段 + 密钥留空不修改 | ✅ | `CopyPublicSettingValues` / `CopyPublicAIConfigValues` / `ApplySensitiveWritePolicy` / `updateAiConfigsByUserID` 重写为就地更新 |
| T07 | handler 层接入脱敏投影 | ✅ | `GET /config`、`GET /ai/configs` 响应体不含任何密钥明文 |
| T08 | 迁移补 8 张表 user_id + 重建复合唯一索引 | ✅ | 新增 `backend/data/user_isolation_migration.go` |
| T09 | 路由越权收口至 admin 分组 | ✅ | 3 类路由收口 + MCP 读侧脱敏 |
| T10 | cron SSRF + TaskType 白名单 + UserID 传递 + 引用归属 | ✅ | 新增 `backend/agent/cron_task_guard.go` |
| T11 | 频繁交易检查改走 services 的带用户过滤实现 | ✅ | 顺手修掉 Web 端响应结构错误（前端检查恒为放行） |
| T12 | ai_assistant / agent_feedback 写路径归属 | ✅ | 会话更新补 user_id、反馈幂等键补 user_key |

### 2.2 T06/T07：密钥止血（AC-1 ~ AC-4）

**问题**：`GetSettingConfigByUserID` 用 `*settings = *defaultSettings` 整行浅拷贝，
把全局行（user_id=0）的 13 个密钥原样复制给新用户；注册不 seed settings 行 → **新用户必然命中**。

**改法**：
- 全局模板 → 新用户：只按**公开字段白名单**逐字段拷贝，敏感字段一律留空；
  AI 配置同理（`apiKey` / `extraHeaders` 不复制，且显式 `ID = 0` 避免主键冲突）。
- 写入端「留空 = 不修改」：`ApplySensitiveWritePolicy` 在构造 Updates map 时
  剔除值为空的敏感列 → 前端整份回写不会清空用户自己的密钥。
- 显式清除入口：`clearSensitiveFields` → `ClearSensitiveSetting(userID, jsonName)`，
  前端可在「已配置」态提供「清除」按钮（T16）。
- `updateAiConfigsByUserID` 由「软删全部 + 重建（ID 归零）」改为**就地更新**：
  - 修复「前端每次保存后 configId 失效」；
  - 修复生产库 user_id=1 名下 80 行里 70 行是软删残留的堆积；
  - 机密字段留空时继承库中原值；引用他人 ID 视为新建（不覆盖他人行）；
  - 本轮未出现的行 `Unscoped()` 硬删。

**读侧投影**：`ToPublicSettingConfig` / `ToPublicAIConfigs` 输出公开字段，
敏感字段删除并追加 `<字段名>Configured` 布尔位。

> ⚠️ 桌面端零改动：`Settings` 结构体与 json tag 未动，投影只在 Web handler 层调用。

### 2.3 T08：迁移层（AC-15 / AC-16）

**计划偏离（有依据）**：计划把 8 张表加进 `internal/migrations/web_migrations.go` 的
`migrateUserIDColumns` 数组（Web 专属文件）。实际改为新建
`backend/data/user_isolation_migration.go`（桌面 + Web 共用），理由：

- 桌面端与 Web 端**共用同一个 `data/stock.db`**；
- 索引重建（单列日期 → `(user_id, 日期)` 复合）属于 schema 语义变更，
  若只在 Web 侧执行，桌面端单独启动时会遗留旧单列唯一索引，
  两个实例交替启动会让索引状态随启动顺序漂移；
- `data.MigrateSignalRecordSchema` 已是同一模式（`main.go:319` 与 `web_migrations.go:34` 双调用），
  新迁移沿用该范式 → 两侧都调用 `data.MigrateUserIsolationSchema()`。

**实现要点**：
- 补列前先判表存在（表由 GORM AutoMigrate 负责建，迁移不越权建表）；
- 旧索引**不硬编码名字**（GORM 无名 `uniqueIndex` 的自动命名在不同库上可能不同），
  改为动态发现「unique 且列集合恰好等于日期列」的索引并 DROP，
  跳过 `sqlite_autoindex_*`（表级 UNIQUE 约束的隐式索引，不可 DROP）；
- 目标索引已存在且列正确 → 直接返回（幂等）；存在但列不对 → 先删再建；
- 建索引失败（存量 `(user_id, 日期)` 重复）→ 降级为普通索引并记警告，**不阻断启动**。

**验证**：
- 单测 `TestUserIsolationSchemaMigration`：构造旧版 schema → 迁移 → 逐项断言
  （user_id 列到位 / 旧索引删除 / 复合索引列组合正确 / 存量数据不丢且已回填 /
  同日不同用户可共存 / 同用户同日仍唯一 / 重复执行幂等）；
- 生产库副本演练 `TestUserIsolationMigrationOnRealDbCopy`：
  5 张表补列（daily_reviews、morning_strategies、skills、custom_strategies、mcp_servers），
  3 张表已有 user_id（prompt_backtest_tasks、prompt_backtest_picks、signal_trade_record）；
  2 个旧单列索引删除 + 2 个复合索引建立；**8 张表行数全部不变**。

### 2.4 T09：越权收口（AC-6 / AC-7 / AC-10）

| 路由 | 原挂载 | 新挂载 | 说明 |
|---|---|---|---|
| `DELETE /signals/trades` | protected | `globalAdmin` | 全站级清空，普通用户会连坐清空全站流水 |
| `GET /mcp/servers/:id/tools`、`GET /mcp/tools` | protected | `mcpAdmin` | 只含工具名/描述/schema，无凭据；仅 MCP 管理页使用 |
| `POST /custom-strategies`、`DELETE /custom-strategies/:id` | protected | `strategyAdmin`（无前缀 + AdminRequired） | 公共策略池写入仅管理员 |

**两处有依据的偏离**：

1. **MCP 读侧改为「脱敏」而非「整条挂 Admin」**（AC-7 明确允许二选一）：
   `skill-manager.vue:395` 的「技能绑定 MCP 服务器」下拉需要 `GET /mcp/servers` 返回
   `name`/`id`，整条挂 Admin 会让普通用户的技能页直接 403 而无法绑定。
   实现改为 handler 层对非管理员清空 `headers`/`command`/`args`/`authConfig`/`url`/`testResult`
   （`internal/handlers/mcp_redact.go`），管理员仍看完整配置。

2. **自定义策略用无前缀 admin 分组而非复用 `/admin` 分组**：
   `admin := protected.Group("/admin")` 复用会把路径改成 `/admin/custom-strategies`，
   与前端 `wails-bridge.js` 已固定的 `/custom-strategies` 契约冲突。

**附带**：`SaveCustomStrategy` 写入前用服务端 userID 覆盖请求体的 `userId`（防冒名写入），
数据层 create 分支补 `UserID` 落库；update 分支保留原归属（不改写他人 owner）。

### 2.5 T10：cron 守卫（AC-8 / AC-9）

新增 `backend/agent/cron_task_guard.go`：
- **SSRF**：`ValidatePlazaApiBase` 复用 `backend/security` 的同一份判定
  （含 DNS 重绑定防护），校验放在构造服务与发起任何请求**之前**；
  空 apiBase 回落到 `data.DefaultPlazaApiBase`（新导出常量，默认值只写一份）。
- **类型白名单**：`SupportedCronTaskTypes`（9 项，与执行器 switch 分支一致），
  在 `Create`/`Update` 前置校验。
  > 计划说「executeTaskByType 的 default 分支只打日志」——实测该分支**已经**返回
  > `fmt.Errorf`，要求已满足；额外补的是「创建期前置校验」（比执行期报错更早、更友好）。
- **引用归属**：`ValidateCronTaskReferences` 校验 params 里的
  `promptId`/`sysPromptId`/`aiConfigId`（含 snake_case 变体）归属，
  允许本人与全局（user_id=0 或 NULL），他人私有资源一律拒绝。
  > AI 配置的 `user_id` 存量库可能为 NULL（SQLite 下 `user_id = 0` 不匹配 NULL），
  > 因此用「取出来判断字段值」而非 SQL 条件过滤，避免 NULL 行被误判越权。
- **UserID 传递**：`executeMarketAnalysis` 的 `ChatRequest` 补 `UserID: task.UserID`。
- **附带修复**：`Update` 命中 0 行（目标任务不存在或不属于当前用户）原先返回 nil，
  handler 会回「更新成功」——属于「静默失败 + 假成功反馈」，现改为返回明确错误。

### 2.6 T11：频繁交易检查（AC-11）

- handler 从 `data.NewStockDataApi().CheckFrequentTrading`（无过滤）改为
  `services.GetTradingService().CheckFrequentTradingWithUser(stockCode, userID)`。
- **补齐 R8 差异**：services 版原本只有「24 小时内同股票买入」一条，
  缺 data 层的「7 天内买入 ≥ 5 次」上限 → 两端语义不一致
  （前端提示与实际写入闸门给出不同结论）。判定该上限是既有产品规则（data 层有明确文案），
  故在 services 版补齐。
- **顺手修掉一个静默失效的 Bug**：原 handler 把 `(bool, string)` 元组直接塞进 `data`，
  JSON 序列化成**数组**；而前端按桌面端契约读 `{canTrade, msg}`
  → `res.canTrade === undefined` → Web 端该检查**恒为放行**。现返回 `{canTrade, msg}`。

### 2.7 T12：写路径归属

- `ai_assistant_api.go`：查询侧已按 `user_id` 过滤，但**更新分支只按 session_id**，
  会把同 session_id 的他人会话消息一并覆盖 → 更新条件补 `user_id`，与查询条件同源。
- `agent_feedback_api.go`：幂等查询缺 `user_key` 条件 → 任意用户提交同
  `session+question` 会命中并**覆盖他人反馈行** → 幂等键补 `user_key`。
- `SubmitAgentFeedbackHandler`：`user_key` 改由服务端按登录用户注入为 `u:<userID>`。
  原实现采信请求体 `userKey`（可伪造），且未传时回落 `CurrentUserKey`
  （machineID+sessionID）——Web 端所有用户跑在同一台服务器上 machineID 相同，
  user_key 会跨用户撞车。桌面端 `CurrentUserKey` 保持不变。

### 2.8 本波次验证

| 项 | 结果 |
|---|---|
| `go build ./...`（含桌面根包） | ✅ |
| `go build ./web/` | ✅ |
| `go vet ./backend/... ./internal/...` | ✅ |
| `go test ./backend/agent/...` | ✅ 53.1s + 3.9s |
| `go test ./backend/data -run 'TestFollow\|TestGroup\|TestPrompt\|TestFund\|TestStockGroup\|TestUserIsolation\|TestTrade'` | ✅ 2.8s |
| `go test ./backend/services/...` | ✅（无测试文件） |
| 新增单测 | `TestUserIsolationSchemaMigration`、`TestUserIsolationMigrationOnRealDbCopy`、`TestValidatePlazaApiBase`、`TestValidatePlazaApiBaseNoRequestIssued`、`TestValidateCronTaskType`、`TestValidateCronTaskReferences` |

### 2.9 本波次的工具性教训

1. **`gofmt -l` 在本仓库不可直接当门禁**：工作区文件是 CRLF（`core.autocrlf=true`），
   gofmt 输出 LF → **每个 CRLF 文件都被误报**。判断真实格式问题必须用
   `git show HEAD:<file> | gofmt -d | wc -l`（对 blob 判断），或
   `git diff --stat`（对工作区判断，git 会归一化行尾）。
2. **不要对历史遗留文件整跑 `gofmt -w`**：`internal/handlers/web_handler.go` 在 HEAD 上
   就有 379 行 gofmt 差异（既有格式债），整跑会产生 164+/152- 的纯噪音 diff。
   本波次的做法：只保留自己的行级改动（该文件最终 diff = 37 行增量）。
3. **GORM v1.31.2 的 `AutoMigrate` 返回 `error` 而非 `*DB`**：
   写 `db.Dao.AutoMigrate(...).Error` 编译能过（`.Error` 落到接口的 `Error()` 方法值），
   但 `go vet` 会报 "arg err is a func value, not called"。
   正确写法：`if err := db.Dao.AutoMigrate(...); err != nil {}`。

---

## Wave 3（T13–T18，6 任务并行）

> 待执行。

---

## Wave 4（T20–T23，4 任务并行）

> 待执行。

---

## Wave 5（T24 集成验收）

> 待执行。
