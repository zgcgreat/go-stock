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

## Wave 2（T06–T12，8 任务并行）

> 待执行。

---

## Wave 3（T13–T18，6 任务并行）

> 待执行。

---

## Wave 4（T20–T23，4 任务并行）

> 待执行。

---

## Wave 5（T24 集成验收）

> 待执行。
