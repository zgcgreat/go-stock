# 022 设计：用户隔离边界修正 —— 私有才隔离，共享只存一份

- 批次：022-shared-vs-private-data-boundary-2026-11-14
- 触发：用户指示「**只有用户私有数据才做隔离，所有用户都能看到的数据就只存一份**」
- 前置：017~021 上游同步与逐页对齐已收敛；021 遗留 2 项真实缺陷 + 本轮新发现 1 项架构缺陷

---

## 1. 根因：AI 配置的「共享/私有」语义被实现成了「复制」

### 1.1 现状链路（已逐行核实）

| 步骤 | 代码位置 | 行为 |
|---|---|---|
| 读 | `GetSettingConfigByUserID(userID)`（settings_api.go:632） | 用户**没有 settings 行**时，把全局 AI 配置**复制成 `ID=0` 的内存副本**返回（`CopyPublicAIConfigValues`） |
| 写 | `updateAiConfigsByUserID(userID, cfgs)`（settings_api.go:894） | 凡 ID 不在「本用户私有行集合」里的 cfg，一律 `cfg.ID=0; Create(cfg)` → **新建私有副本** |
| 载体 | `settings.vue`（`formValue.openAI.aiConfigs`）/ `ai-config-manager.vue` | 前端整份回写 `aiConfigs` 列表 |

**复合效应**：读回来的共享配置带着 `ID=0` → 保存时被当成「新建」→ 每保存一次就多一份私有副本。

### 1.2 实测证据（`E:\LLM\go-stock\data\stock.db`）

- `ai_config` 共 89 行：
  - **9 行 `user_id IS NULL`**（桌面时代全局配置，含真实 apiKey）→ SQLite 下 `user_id = 0` **匹配不到 NULL** → `GetSettingConfig()` 整批查不到 → 所有走全局配置的路径（定时任务 / 行情客户端 / 推送 / 爬虫）都拿不到 AI 配置。**= 021 遗留②**
  - **user_id=1 名下 80 行**，11 个配置各重复 8 / 4 / 2 次（deepseek = 303,313,323,333,343,353,363,373 …），同组各行的 `api_key` 完全相同。
- 其中 4 个（scnet / qwen3-coder-plus / kimi-k2.5 / deepseek）与共享行同名同 url 同 model **同 key** → 是共享配置的复制品。

### 1.3 三重缺陷

| 编号 | 缺陷 | 后果 |
|---|---|---|
| **D-A** | 共享数据被复制成 N 份 | 违反「共享只存一份」；库里 80 行垃圾；副本是**空壳**（`CopyPublicAIConfigValues` 不复制机密字段）→ 出现在用户列表里却不可用 |
| **D-B** | 私有配置运行时不可解析 | `NewDeepSeekOpenAi` 固定用 `GetSettingConfig()`（只加载 `user_id=0`）→ 用户自己的配置在定时任务 / Agent 链路永远解析不到。**= 021 遗留①** |
| **D-C** | `NULL` 语义错位 | 存量共享配置的 `user_id IS NULL` ≠ `0` → 全局配置查不到；同时 `chat_memory` 等表的 NULL 行属**漏写 user_id 的私有数据**，若一并归 0 会把私有数据变成全局数据（越权） |

---

## 2. 分类判定（本批的核心原则落地）

| 数据 | 性质 | 判定依据 | 存储 |
|---|---|---|---|
| AI 配置的**定义**（name/baseUrl/modelName/参数） | 所有用户都能看到 | 实例级配置，人人可引用 | `user_id=0` **只存一份** |
| AI 配置的**凭据**（apiKey/extraHeaders） | 实例级共享凭据 | 与定义同行 | `user_id=0` 那一行；**响应恒脱敏** |
| 用户自己新建/修改的 AI 配置 | **用户私有** | 只有本人能改能删 | `user_id=用户`，**隔离** |
| 用户的密钥类设置（tushare/飞书/webhook…） | **用户私有** | 持有即可调用第三方 | `user_id=用户`，**隔离**（014 已实现） |
| `daily_reviews` / `morning_strategies` 存量 NULL 行 | 桌面时代全局 | 桌面单用户库产物 | 归 `user_id=0`（桌面语义） |
| `chat_memory` 存量 NULL 行 | **用户私有（漏写归属）** | 对话历史是私有数据 | **禁止归 0**（会变全局数据 → 越权） |
| 复盘 / 晨策略 / 定时任务 / 自选股 / 分组 / 提示词 / MCP / 技能 | 用户私有 | 只有本人可见 | `user_id=用户`（既有，014 已实现） |

---

## 3. 改动清单

### D1 `backend/data/ai_config_sharing.go`（新）
- `ListAIConfigsForUser(userID) []*AIConfig`
  私有行（`user_id=userID`）+ 共享行（`user_id=0`）**回落合并**；共享行对用户**只读**。
- `ResolveAIConfigForUser(userID, aiConfigID) (*AIConfig, bool)`
  **私有优先 → 共享回落**。运行时唯一解析口径。
- `aiConfigContentEqual(a, b)`：比较非机密字段是否实质变更（供写路径判定）。

### D2 `backend/data/settings_api.go`
- `GetSettingConfigByUserID`：**删除**「复制成 ID=0 内存副本」分支，改用 `ListAIConfigsForUser`。
  → 共享配置以**真实 ID** 返回，用户在下拉框里选共享配置**立刻可用**（当前返回 ID=0 = 选中也用不了）。
- `updateAiConfigsByUserID`：
  - 命中**私有行** → 就地更新（机密字段留空 = 继承原值）。
  - 命中**共享行** → **绝不改共享行**：内容未变则**跳过**（幂等，不产生副本）；有实质变更则**创建私有覆盖行**（`ID=0`）。
  - `ID=0` → 新建私有行。
  - 删除：**只删私有行**，绝不删共享行。

### D3 `backend/data/openai_api.go`
- `NewDeepSeekOpenAi(ctx, id, userID...)`：`userID>0` 时
  - AI 配置 → `ResolveAIConfigForUser`（私有优先 → 共享回落）；
  - prompt / questionTemplate / timeout / kDays 等设置项 → `GetSettingConfigByUserID(userID)`（**Web 用户的私有设置真正生效**）。
  - `userID==0`（桌面）→ 行为完全不变。

### D4 `internal/handlers/stock_ai_cron_handler.go`
- `buildStockAnalysisParams`：改用 `data.ListAIConfigsForUser(userID)`，**私有优先 → 共享回落**，与运行时解析口径**完全一致**（消除 L-26 的口径分裂）。

### D5 `backend/data/ai_config_migration.go`（新）
- `MigrateSharedAIConfigData()`（幂等，桌面 / Web 两侧启动都执行）：
  1. **NULL 归一**：`ai_config` / `daily_reviews` / `morning_strategies` 的 `user_id IS NULL` → `0`。
     **明确排除 `chat_memory`**（私有数据漏写归属，归 0 即越权）。
  2. **重复收敛**：`ai_config` 按「归一化后内容指纹」分组，组内保留 1 行，其余硬删，
     并把**所有引用**（`daily_reviews` / `morning_strategies` / `prompt_backtest_tasks` /
     `settings.*_ai_config_id` / `followed_stock.ai_config_id` / `cron_tasks.params.aiConfigId`）
     **重写到保留行**，避免悬空引用。

### D6 `frontend/src/components/ai-config-manager.vue`
- 共享配置（`userId === 0`）显示「共享」标记，**禁用编辑 / 删除**（共享数据不能被单个用户改或删），
  保留「复制」用于派生私有配置。

---

## 4. 不变量（守卫断言对象）

1. `GetSettingConfigByUserID` **不得**出现 `newCfg.ID = 0` 的共享复制分支。
2. `updateAiConfigsByUserID` 必须能识别共享行，且**删除语句必须带 `user_id = ?`**（不得删共享行）。
3. `NewDeepSeekOpenAi` 在 `userID>0` 时**必须**走私有优先解析，不得只查 `user_id=0`。
4. `buildStockAnalysisParams` 与运行时解析**必须同源**（同一函数）。
5. NULL 归一的表清单**必须包含** `ai_config` / `daily_reviews` / `morning_strategies`，
   且**必须不包含** `chat_memory`。
6. 去重**必须先重写引用再删行**（顺序不可颠倒）。

---

## 5. 验证计划

- 静态守卫：上述 6 条不变量逐条断言（含「顺序」类断言）。
- **负向验证**：人为破坏 5 处（删共享行保护 / 改回全局优先 / 把 chat_memory 加进归一清单 / 调换重写与删除顺序 / 让 GetSettingConfigByUserID 回到复制分支）→ 守卫**必须 FAIL**。
- 实机：双用户库验证 —— 用户 A 私有配置可被定时任务解析；共享配置对用户 B 可见可选用；用户 B 保存设置**不产生副本**；用户 A 删除自己的私有配置不影响共享。
- 存量回归：迁移后 `ai_config` 行数从 89 收敛到预期值，引用不悬空。
