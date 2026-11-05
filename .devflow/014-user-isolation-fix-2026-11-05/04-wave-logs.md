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

### 3.1 任务完成情况

| 任务 | 状态 | 关键产出 |
|---|---|---|
| T13 Agent 侧跨用户读取修复 | ✅ | `user_profile_learner.go` 六处读取按 userID 过滤；`chat_memory` 加 user_id；`AgentMeta.UserID` 补赋值；`agent_feedback` 加 user_id |
| T14 画像/报告归档按 userID 分目录 | ✅ | `agent.UserRootDir()`；`userProfilePaths()` 主路径 + 公共目录回退；`archiveAnalysisReport` 分目录 |
| T15 登出吊销 token + 缓存命名空间 | ✅ | `WebLayout.handleLogout` 调 `apiService.logout()`；`Auth.forUser/clearUserNamespace`；13 处业务缓存命名空间化 |
| T16 设置页密钥「已配置」显示 | ✅ | `settings.vue` 13 处密钥提示 + 保存时不下发密钥（Web 端），桌面端行为不变 |
| T17 admin 提权防护 + 删用户级联 | ✅ | `admin_guard.go` 4 个判定函数 + 运行时发现私有表级联清理 |
| T18 广场代理路径穿越防护 | ✅ | `sanitizePlazaProxyPath` + `pathWithinBase` + 拼接后主机/路径复核 |

### 3.2 T13：Agent 侧跨用户读取修复（AC-17）

**六处读取点全部改为按 userID 过滤**（`backend/agent/user_profile_learner.go`）：

| 数据 | 原实现 | 现实现 |
|---|---|---|
| 关注列表 | `db.Dao.Model(&data.FollowedStock{})` | `data.ApplyUserFilter(..., u.userID)` |
| 股票分组 | `db.Dao.Model(&data.Group{})` | 同上 |
| 交易记录 | `db.Dao.Model(&data.TradingRecord{})` | 同上 |
| 对话历史 | `db.Dao.Model(&db.ChatMemory{})` | 同上（依赖 `chat_memory.user_id` 新列） |
| AI 推荐 | `db.Dao.Model(&models.AiRecommendStocks{})` | 同上 |
| 显式反馈 | 按 machineID 的 user_key | Web 端按 `user_id` / `u:<userID>` 前缀 |

**复盘 / 盘前**（`daily_review_api.go` / `morning_strategy_api.go`）：素材拼装改走
`services.GetTradingService().GetTradingRecordList({UserID})` 与 `GetTradingRecordStatistics(userID)`；
报告行本身的读（按日期取 / 列表 / 最新 / 删除）全部加 `data.ApplyUserFilter`。

**对话记忆**（`backend/db/chat_memory.go` + `backend/agent/chat_memory.go`）：
`ChatMemory` 补 `UserID uint`；新增 `GetRecentChatMemoryByUser` / `ClearChatMemoryByUser`；
`ChatMemoryService` 携带 userID，`agent_api.go` 改用 `NewChatMemoryServiceWithUser(..., req.UserID)`。

### 3.3 ⚠️ T13 顺带发现并修复的隐性断链（此前 W1/W2 未暴露）

**`tools.AgentMeta.UserID` 从未被赋值** → `agentUserID(ctx)` 恒返回 0 →
T05 改造的 Agent 工具（关注 / 分组 / 成本价 / 止盈止损 / 删分组）在 Web 端
**全部落进全局桶（user_id=0）**：用户的操作既不生效在自己账号下，又被所有用户共享。

- 根因：`backend/agent/agent_api.go` 构造 `tools.WithAgentMeta(ctx, tools.AgentMeta{...})` 时
  只填了模型/提示词元数据，漏了 `UserID`。
- 影响面：T05 的 12 个写路径（Follow / AddGroup / AddStockGroup / SetCostPriceAndVolume /
  SetTradingPrice / UpdateGroup / RemoveGroup / 概念分组 …）+ T13 的 `toolUserID(ctx)`。
- 修复：`agent_api.go` 补 `UserID: req.UserID`。

> **教训**：「函数签名带 userID」≠「调用方真的传了 userID」。
> 中间隔着 context 传递时，**签名正确但值恒为 0** 是最难发现的一类缺陷 ——
> 与 012 批次「文件同步到位 ≠ 能力可达」同源，必须做**端到端实机验证**而非只看签名。

### 3.4 T14：画像 / 报告归档按 userID 分目录（AC-28）

- 新增 `agent.UserRootDir(userID uint) string`：`userID==0` → `RootDir()`（桌面端零影响）；
  `userID>0` → `RootDir()/users/<userID>`。
- 画像路径统一由 `userProfilePaths(userID)` 解析，返回**主路径 + 公共目录回退路径**：
  读侧主路径未命中则回退公共目录（迁移前的历史画像不丢），写侧一律落主路径。
- **读写同源**：`user_profile_learner.go`（写）与 `agent_context.go` 的 `loadUserProfileFor()`
  （读）复用同一个 `userProfilePaths`，避免 R5「两处手工拼接不一致」。
- `archiveAnalysisReport(ctx, ...)` 改按 `UserRootDir(userID)` 归档，userID 取自 ctx 的 AgentMeta。
- 报告归档读取（`gatherArchivedReportQuestions`）同时扫用户目录与公共目录并按绝对路径去重。

### 3.5 T15：登出吊销 token + 业务缓存按用户命名空间（AC-19 / AC-20）

**登出**：`WebLayout.handleLogout` 的 `onPositiveClick` 改为 async，先
`await apiService.logout()`（服务端 `POST /auth/logout` → `middleware.RevokeToken`），
失败也继续清理本地状态并给出「服务端吊销失败」提示。
**注意**：必须**先记住 userId 再调 logout** —— `apiService.logout()` 会清掉 `user_info`，
之后再取就拿不到命名空间前缀了。

**命名空间**：`utils/auth.js` 新增 `currentUserId()` / `forUser(key)` / `clearUserNamespace(userId)`，
前缀格式 `u:<userId>:`；token 与 user_info 保持全局键（多标签页共享会话）。
桌面端无 `user_info` → `forUser` 原样返回 key，**桌面端行为零变化**。

已命名空间化的业务缓存（13 类）：

| 文件 | 键 |
|---|---|
| `kline/signalMonitor.ts` | `signal-monitor-settings`、`okx-signal-monitor-settings`、`okx-live-signal-monitor-settings`、`okx-pool-15m-migrated` |
| `FloatingAgentAssistant.vue` | `go-stock-agent-*` 共 10 个（模型 / 提示词 / 技能 / 会话 / 模式 / 思考 / 记忆） |
| `agent/useAgentSessions.js` | `go-stock-agent-active-session`（与上表同键，必须同源） |
| `FloatingAiAssistant.vue` | `go-stock-ai-last-model-id` |
| `DailyReview.vue` / `MorningStrategy.vue` | `dailyReviewUserChoice` / `morningStrategyUserChoice`（改为**惰性函数**，登录信息在模块加载后才就绪） |
| `OKXTradingPanel.vue` | `okxPanelLever:*`、`okxPanelSplitPct:*`、`okx-up-color`、`okx-panel-refresh-base-*` |
| `aiRecommendStocksList.vue` | `ai-recommend-signal-autoscan` |
| `kline-analysis.vue` | `kline-recent-stocks` |
| `plazaAuthModal.vue` / `skillPlaza.vue` | `promptPlazaToken` / `promptPlazaUsername` / `promptPlazaPassword` |

### 3.6 T16：设置页密钥「已配置」显示 + 保存不下发密钥（AC-5）

- 读取 `GET /config` 后记录每个密钥字段的 `xxxConfigured` 布尔位 →
  界面显示「已配置（留空表示不修改）」/「未配置」，共 13 处提示。
- 保存时 `secretValue(v)`：**仅当用户本次显式输入了新值**才带上该字段，
  空值一律置 `undefined`（`JSON.stringify` 直接丢弃），密钥明文不再出现在请求体里。
- AI 配置列表同步处理：`sanitizeAiConfigsForSave` 剔除空的 `apiKey` / `extraHeaders`。
- **桌面端保持原样**（`isWebMode` 为假时 `secretValue` 原样返回），清空即清空，行为零变化。
- 服务端第二道防线仍在：`ApplySensitiveWritePolicy`（留空 = 不修改）与
  `updateAiConfigsByUserID` 的「机密字段留空 = 继承库中原值」。

### 3.7 T17：admin 提权防护 + 删用户级联清理（AC-21 / AC-22）

新增 `internal/handlers/admin_guard.go`：

| 函数 | 规则 |
|---|---|
| `requireAdminOperateTarget` | 操作者须为 admin/super_admin；**目标是 super_admin 时只有 super_admin 能操作** |
| `requireRoleChangeAllowed` | 授予 admin/super_admin 角色只有 super_admin 可以；**修改自己的角色禁止升权**（允许自降权） |
| `requireUserDeleteAllowed` | `PermUserDelete` 只授予 super_admin（对齐 `rolePermissions`） |
| `cascadeDeleteUserPrivateData` | **运行时发现**所有带 `user_id` 列的表并逐表清理（不硬编码清单，迁移新增的表自动纳入） |

接入 5 个 handler：`UpdateUserInfoHandler` / `UpdateUserRoleHandler` /
`ResetUserPasswordHandler` / `UpdateUserActiveStatus` / `CreateUser` / `DeleteUserHandler`。
删用户时同步清理该用户的 `UserRootDir` 目录（画像 / 报告归档）。

### 3.8 T18：广场代理路径穿越防护（AC-23）

- `sanitizePlazaProxyPath(raw)`：反斜杠归一 → **先拒绝任何 `..` 段**（不做「清理后放行」，
  避免 `....//` 与 `%2e%2e` 编码变体绕过）→ `path.Clean` → 必须以 `/` 开头。
- `pathWithinBase(target, base)`：归一化后仍需落在 base 的路径前缀之内。
- 拼接后再解析一次完整 URL，复核**主机未变**且**路径未越界**，并对最终主机再做一次 SSRF 判定。

### 3.9 本批次新增测试

| 测试 | 覆盖 |
|---|---|
| `TestUserProfileGatherIsolatesByUser` | AC-17：画像六处读取隔离 + 反向校验（不是全空）+ 桌面端不过滤 |
| `TestUserProfilePathsArePerUser` | AC-28：用户路径互不相同、与桌面端不冲突、回退路径统一 |
| `TestReviewAndStrategyIsolationByUser` | AC-17：复盘 / 盘前的取、列表、删隔离 |
| `TestAdminGuardPrivilegeEscalation` | AC-21：提权 / 越级 / 自我提权 / 删除权限 |
| `TestCascadeDeleteUserPrivateData` | AC-22：级联清理 + 不误删他人数据 |
| `TestSanitizePlazaProxyPathRejectsTraversal` / `...AcceptsNormalPaths` / `TestPathWithinBase` | AC-23：路径穿越拒绝 / 正常路径归一 / 前缀校验 |

### 3.10 验证结果

| 验证项 | 结果 |
|---|---|
| `go build ./backend/... ./internal/... ./web/` | ✅ |
| `go build .`（桌面根包） | ✅ |
| `go vet ./backend/agent/ ./backend/data/ ./backend/models/ ./backend/db/ ./backend/security/ ./internal/handlers/ ./internal/webserver/ ./internal/migrations/` | ✅ |
| `go test ./backend/agent/ -run 'TestUserProfile\|TestReviewAndStrategy\|TestValidateCronTask\|TestValidatePlazaApiBase'` | ✅ |
| `go test ./internal/handlers/ -run 'TestAdminGuard\|TestCascade\|TestSanitizePlaza\|TestPathWithinBase'` | ✅ |
| `go test ./backend/data/ -run TestUserIsolation` | ✅ |
| `vite build`（前端） | ✅ 1056 modules transformed |
| `frontend/dist` 产物交换 | ✅ `assets/index-DFwsKWQb.js`（与构建产物一致） |

### 3.11 本波次的工具性教训

1. **`AgentMeta.UserID` 这类「跨 ctx 传递的值」必须做端到端实机验证**：
   T05 把 12 个写路径的签名改对了，但因为 `AgentMeta.UserID` 没赋值，
   Web 端这些写操作**全部静默落到全局桶**。签名审查通过 ≠ 功能可用。
2. **模块级 `const` 缓存 key 在登录前求值会拿到错误结果**：
   `dailyReviewUserChoice` 这类「登录后才确定命名空间」的键必须改成**惰性函数**，
   否则模块加载早于登录时，前缀为空 → 退化成全局键。
3. **登出要先取 userId 再调 logout**：`apiService.logout()` 会清 `user_info`，
   顺序反了命名空间清理就是空操作。
4. **Web 端脱敏后前端必须自己收敛 payload**：服务端「留空 = 不修改」是第一道防线，
   前端不下发密钥是第二道，缺一不可。


---

## Wave 4（T20–T23，4 任务并行）✅ 已完成

> 本波次产出「验证器 + 清洗工具 + 守卫测试 + 静态检查」四件套，
> 目的是让「隔离是否正确」从人工审查变成**可重复执行的机器判据**。

### 4.1 T20：`tools/isolation-verify` 黑盒验证器（AC-1~AC-28 的自动化载体）

**设计原则（决定了本波次全部实现方式）**：

1. **黑盒优先**：验证器只通过 **HTTP + 数据库查询**做断言，**不引用本批次新增的内部符号**。
   这样同一份用例代码既能跑「修复后 HEAD」，也能跑「修复前基线」，
   两份报告可逐条对比 → 用例的判别力可被证明，而不是靠人相信。
2. **完全隔离**：验证器起独立 `httptest.Server` + 独立 DB 副本（`VACUUM INTO` 快照，
   能读穿 WAL 产出一致快照；失败回退「主文件 + wal + shm」三件套复制），
   不碰生产库，不占固定端口。
3. **不泄露生产密钥**：库里的密钥用**哨兵值**（`IV_SENTINEL_*`）覆盖后再断言，
   报告里只打印掩码，任何时候都不打印真实密钥。

**24 条用例**：IV-01~IV-21 + IV-24（核心，黑盒）+ IV-22/IV-23（依赖新符号，
用 Go build tag `!baseline` / `baseline` 隔离，基线构建下标记为 SKIP 而不是悄悄消失）。

**双向验证结果**：

| 版本 | 结果 | 说明 |
|---|---|---|
| 修复后 HEAD | **24/24 PASS** | 全绿 |
| 修复前基线（`a383bd2` 快照 + `-tags baseline`） | **4 PASS / 18 FAIL / 2 SKIP** | 逐条确认用例能抓住真实漏洞 |

基线 FAIL 清单（每条都对应一个真实缺陷，非误报）：
IV-01（泄露 13 个全局密钥）、IV-02（apiKey 明文）、IV-03（新用户继承全局密钥）、
IV-04（留空被清空）、IV-05（读取阶段即泄露）、IV-06（普通用户删全站流水返回 200）、
IV-07（MCP 凭据可读）、IV-08（内网监听器收到 1 次请求，SSRF 未拦）、
IV-10（普通用户建/删策略成功）、IV-11（侧信道未关）、IV-14（画像素材含他人记录）、
IV-15（agent_feedback 无 user_id 列）、IV-17（前端无命名空间）、
IV-18（admin 自我提权成功）、IV-19（4 张表留下孤儿行）、
IV-20（路径穿越未拦）、IV-21（fallback key 43 字节非法）、IV-24（5 张表缺 user_id）。

基线 PASS（诚实发现，修复前本就正确）：IV-09（定时任务写路径带 userID）、
IV-12（自选股写路径正确）、IV-13（提示词/分组/基金写路径正确）、
IV-16（服务端 token 吊销本就存在，W3 修的是前端调用）。

### 4.2 T21：存量清洗（AC-25/26/27）

- `backend/data/user_isolation_cleanup.go`：清洗**核心逻辑**放在 data 层，
  命令行工具与验证器 IV-22 **共用同一份实现** —— 避免「测的和跑的不是一个东西」。
- `tools/fix-user-isolation/main.go`：默认 dry-run（连接开 `_pragma=query_only(1)`，
  任何写操作被 SQLite 直接拒绝）→ `--apply` 前自动备份 → 事务内执行 → 幂等复核。
- 清洗语义（**只清扩散副本，不动用户私有配置**）：
  ① 用户行中与全局行**逐字节相同**的密钥字段清空；② `ai_config` 中 `user_id IS NULL`
  归位到 `user_id=0`；③ 归属无法自动判定的（如 `signal_trade_record` 历史行）只出清单。

**实机端到端验证（对生产库 VACUUM 副本）**：

| 步骤 | 结果 |
|---|---|
| dry-run | 识别 7 项密钥副本 + 9 项孤儿 AI 配置；库指纹**逐字节未变**（零写入成立） |
| `--apply` | 16 项变更；备份 `test1.db.20261105-185741.bak` 生成 |
| SQL-13 | user_id=0 全局行完好；user_id=1 的扩散副本已清空，**用户私有 `em_CW2…` 完整保留** |
| SQL-14 | 孤儿 0 行；ai_config 总行数 89 不变；9 行归位到 user_id=0 |
| 幂等复跑 | **0 项变更**，复核通过 |
| 备份完整性 | 备份内仍为清洗前状态（user_id=1/5 的 tushare 仍在、9 行孤儿仍在）→ 可回滚 |

### 4.3 T22：`backend/data/user_filter_test.go` 守卫测试

| 测试 | 覆盖 |
|---|---|
| `TestPublicSettingFieldRegistry` | Settings 101 字段（公开 87 + 敏感 14）、AIConfig 20 字段（公开 18 + 敏感 2）**全部已登记**，未登记则失败并打印字段名 |
| `TestSensitiveFieldRegistryConsistency` | 两份名单**互斥**（同时出现 = 以原值泄露） |
| `TestSensitiveColumnMappingComplete` | 敏感字段 ↔ 数据库列名映射**双向完整**（缺映射 = 「留空=不修改」失效） |
| `TestApplyUserFilterSemantics` | userID=0 **不产生任何 Where**；userID>0 落在 `user_id` 列并绑定当前用户 ID |
| `TestPublicSettingConfigProjection` | 投影输出**无敏感原值键**、**无明文残留**、每个敏感字段有 `xxxConfigured` 布尔位 |
| `TestPublicAIConfigProjection` | apiKey / extraHeaders 同样脱敏 |
| `TestCopyPublicSettingValuesNoSecret` | 复制全局配置给新用户时**不带走机密**，也不继承 ID / CreatedAt |
| `TestApplySensitiveWritePolicy` | 「留空 = 不修改」的写入语义 |

### 4.4 T23：`tools/isolation-verify/static_checks.sh` 静态检查

| 编号 | 检查内容 | 结论 |
|---|---|---|
| STATIC-01 | `ApplyUserFilter` 调用点 54 个（阈值 ≥5）；手写 `Where("user_id = ?")` 残留 69 处（列出清单，属已知欠账，不判 FAIL） | PASS |
| STATIC-02 | `devFallbackKey` = 32 字节（AES 合法）；`normalizeKey` 存在；无 43 字节历史常量残留 | PASS |
| STATIC-03 | 336 条路由逐条匹配中间件，受保护路由全部挂了 `AuthRequired` / `AdminRequired`；免认证清单仅 `public/health` | PASS |
| STATIC-04 | 与基线做集合差：本批次**未引入**基线中没有的 SQLite 专有语法 | PASS |
| STATIC-05 | handlers → server.go → 前端请求路径 三处成对集合差 | PASS |

**STATIC-05 的判定口径（关键设计）**：

1. 第三层用**前端实际请求路径**而不是 bridge 的导出函数名 —— 函数名可能与 handler 名不同
   （`GetStockBasics` ↔ `getStockBasics`），但**路径必须落地**。
2. 前端路径必须同时捕获**单引号静态路径**与**模板字符串动态路径**
   （`client.get(\`/stocks/${code}/kline\`)`），`${...}` 与后端 `:param` 双向归一为通配符。
3. 引入 **基线差集**：本项目 Web 端长期存在「桌面端有、Web 端未接线」的存量欠账
   （013 批次已登记 24 项）。静态检查若把存量欠账也算 FAIL，就没有可执行的结论。
   因此只有「当前不可达 − 基线不可达」才判 FAIL。
   → 实测：**新增 0 条**；基线既有 7 条（`/stocks/*/tdx/*` 与 `/stocks/*/chip-distribution`）
   被识别为 013 批次登记的 TDX 接线欠账，单独列出可见。

### 4.5 本波次的工具性教训

1. **黑盒验证器是「用例有判别力」的证明手段**：只有同一份代码在修复前 FAIL、
   修复后 PASS，才说明用例测到了真东西。基线快照用 `git archive a383bd2 | tar -xf -`
   获取（只读、不动工作树、不用 git stash / worktree）。
2. **黑盒验证器不能「引用新符号」**：一旦引用，基线就编译不过，差集对比无从谈起。
   确实依赖新符号的用例（IV-22/IV-23）用 Go build tag 隔离，基线下标 SKIP 而非消失。
3. **断言太弱 = 假通过**：IV-20 原断言只看 `code != 0`，修复前实现会把穿越后的路径
   真的发出去、上游失败后也返回 `code:1` → 基线也 PASS。加固为
   「必须 HTTP 400 **且** 拒绝原因指向 path/路径」后才具备判别力。
   同理 IV-01 增加「`tushareTokenConfigured` 必须为 true」防止「读不到数据」导致的空洞通过。
4. **`modernc.org/sqlite` 的时间戳陷阱**：`datetime('now')` 写入的是 TEXT，
   驱动回读时**不会**转成 `time.Time`，GORM 扫描直接报
   `unsupported Scan, storing driver.Value type string into type *time.Time`，
   整条读链路**静默失败**返回空列表 → 看起来「没有泄露」。
   必须用 GORM 绑定 `time.Time` 回填（驱动写成 `time.Time.String()` 格式才可回读）。
5. **AES 密钥长度必须先固定**：修复前 `getKey()` 不做归一化，43 字节 fallback
   会让 `aes.NewCipher` 报错 → 依赖加密参数的用例**假通过**。
   验证器启动期断言固定密钥恰好 32 字节。
6. **Windows 版 Python 的 stdout 默认 CRLF**：给 TSV 最后一列带上 `\r`，
   导致 bash 的 `[ -n "$mws" ]` 恒真 → 「无中间件」被误判为「有中间件」。
   解析器抽成独立脚本 `_static_routes.py`，主流程与基线差集**共用同一个解析器**，
   保证两侧口径一致。
7. **gin 的 `Group()` 会继承父组中间件**：静态检查若不模拟继承，
   所有 admin 子组路由都会被误判为「没挂 AuthRequired」。
8. **路径穿越校验必须排在主机可达性判断之前**：路径穿越是**纯输入校验**，
   与目标主机无关。若排在 SSRF 主机检查之后，主机 DNS 不可达时
   （`IsSSRFBlockedHost` 把解析失败按可疑处理返回 true），请求会先命中
   「不允许访问内网地址」，真正的穿越请求被一个**语义无关的拒绝码**吞掉，
   既掩盖问题，也让「路径穿越已被拒绝」无法被独立验证。

---

## Wave 5（T24 集成验收）

> 待执行。
