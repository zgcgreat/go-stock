# 023 设计：隔离越权修复 + 共享副本收敛

- 批次：023-isolation-leak-and-shared-duplicate-2026-11-14
- 触发：022 收尾后对全仓隔离逻辑做系统审计
- 前置：022 已确立「私有才隔离、共享只存一份、解析口径私有优先→共享回落」

---

## 1. 触发背景

022 之后对 26 张带 `user_id` 的表做了一次系统审计（两个并行审计 agent + 人工逐条验证）。
审计推翻了两个此前的乐观判断：

1. **013/014 审计认为隔离已经收敛**——实际上存在 **5 处 P0 级跨用户读写**，其中 3 处能读出
   他人**私有提示词全文**。这些点当时不在 013/014 的检查清单里（清单只覆盖了「端点接线」与
   「字段级过滤」，没覆盖**方法级：实例持有 userID 但方法体内没用**这一形态）。
2. **022 声称「共享只存一份」已落地**——写路径确实修好了，但存量里还剩 **3 对跨 owner 副本**，
   且这 3 对的 `api_key` 与共享行**逐字符相同**（即纯复制品，不是用户自己的配置）。

### 1.1 越权点根因（同一形态，6 处）

> **签名带 userID ≠ 调用方真传了 userID**（铁律 3）在方法级的变体：
> **实例持有 userID ≠ 方法体内真的用了它**。

| # | 位置 | 现象 |
|---|---|---|
| P0-1 | `backend/agent/template_backtest.go:406/434/476`、`recommend_backtest.go:806` | `RecommendBacktestApi` 实例**已持有 `a.userID`**，handler 也**确实传了** `agent.NewRecommendBacktestApi(userID)`，但方法体内 `q := db.Dao.Model(&models.AiRecommendBacktest{})` **未加 user_id 条件** |
| P0-2 | `backend/data/ai_response_result_api.go:23` | `GetAIResponseResultList` 的 query 无 user_id；`AIResponseResultQuery` 结构体**连 UserID 字段都没有** |
| P0-3 | `backend/data/prompt_template_api.go:192` `GetPromptTemplateByIDWithVersion` | 无 user_id 过滤；其调用方 `agent_api.go:304` 的 `sysPromptId` **来自客户端请求体** |

**同文件已有正确范式**：`recommend_backtest.go:589` `listBacktest` 与 `template_backtest.go:362`
`TemplateBacktestStatsForUser` **都带** `Where("user_id = ?")` —— 证明这是遗漏而非设计。

### 1.2 共享副本残留（实测库 `E:\LLM\go-stock\data\stock.db`）

`ai_config` 24 行中，**3 对跨 owner 副本**，`api_key` 与共享行逐字符相同：

| 共享行 (uid=0) | 私有副本 (uid=1) | 差异 | api_key |
|---|---|---|---|
| id=4 `scnet` | id=375 | 仅 `embedding_model` NULL vs `''` | **完全相同** |
| id=5 `qwen3-coder-plus` | id=376 | 仅 `embedding_model` | **完全相同** |
| id=6 `kimi-k2.5` | id=377 | 仅 `embedding_model` | **完全相同** |

022 的 `dedupeAIConfigs` 分组键是 `user_id + 内容指纹`（`ai_config_migration.go:142`）→
**跨 user_id 的重复不合并**。当时的理由「私有配置与共享配置是两份不同的东西」在本库不成立：
这 3 对带着**共享行的明文凭据**，是纯复制品。
且 `embedding_model` 的 NULL vs `''` 差异说明它们是**同一次写入在不同零值处理下的产物**，
不是用户有意创建的独立配置 —— 而这恰好让指纹永远不相等，所以 022 收敛不到它们。

---

## 2. 本批范围（9 项，全部已逐条人工验证）

### A 组 · P0 越权（读）

| 编号 | 问题 | 位置 | 修法 |
|---|---|---|---|
| F1 | 回测明细跨用户读（含 `SystemPrompt`/`UserPrompt` 全文快照） | `template_backtest.go:406/434/476` | `loadBacktestRowsByTemplate` 加 userID 形参；两个公开方法用 `a.userID` 过滤 |
| F2 | 回测统计 `BacktestStats` 跨用户读 | `recommend_backtest.go:806` | 补 `Where("user_id = ?", a.userID)` |
| F3 | 私有提示词模板经 `sysPromptId` 跨用户读全文 | `prompt_template_api.go:192` + `agent_api.go:304` | **新增 `ResolvePromptTemplateForUser(userID, id)`**：私有优先 → `user_id=0` 回落 |
| F4 | `ai_response_result` 列表跨用户读（Agent 工具） | `ai_response_result_api.go:23` | `AIResponseResultQuery` 补 UserID 字段 + 条件 |
| F5 | `ai_recommend_stocks` 工具读跨用户 | `data_tools_wrapper.go:1186` | 构造 query 时补 `UserID: agentUserID(ctx)` |

### B 组 · P0 越权（写）

| 编号 | 问题 | 位置 | 修法 |
|---|---|---|---|
| F6 | 回测横截面 `adj_return_pct` **跨用户写** | `recommend_backtest.go:543` | `Update` 补 `user_id` 条件；查询侧已有条件，两侧同源 |
| F7 | 回测待回测计数跨用户统计 | `recommend_backtest.go:990` | 补 `Where("user_id = ?", a.userID)` |

### C 组 · 归属注入缺失（数据不可见的另一面）

| 编号 | 问题 | 位置 | 修法 |
|---|---|---|---|
| F8 | `ai_recommend_stocks` / `custom_strategies` 写入端未注入 UserID → 全部落 `user_id=0` → **Web 用户看不到自己产生的数据**（实测 36 行推荐全在 uid=0） | `data_tools_wrapper.go:1767`、`auto_recommend_saver.go:107`、`data_tools_wrapper.go:7843` | 用现成 `agentUserID(ctx)` 注入 |

### D 组 · 共享副本收敛

| 编号 | 问题 | 位置 | 修法 |
|---|---|---|---|
| F9 | `ai_config` 3 对跨 owner 复制品 | `ai_config_migration.go:126` | 新增**条件严格的**跨 owner 收敛：仅当私有行 `api_key`+`extra_headers` 与某共享行**逐字符相同**、且非机密字段实质相同时才删私有行并重写引用。前置：`embedding_model` NULL/`''` 归一 |

### 明确不做（本批不扩张）

- `signal_record` 拆「信号事实 vs 用户可见性」——改动面含索引重建，**单列批次**。
- `custom_strategies` 是否该改判为共享型——**需产品侧确认**，本批只补 UserID 注入（不改变可见性口径）。
- `prompt_templates` 的 `is_public` 与 `user_id=0` 双轨统一——**单列批次**（本批只保证 F3 不越权）。
- `chat_memory` 71 行 NULL 的归属认领——需原属主信息，**不做猜测迁移**。
- `backend/services/settings_service.go` 死代码删除——**不做**，避免与批次无关的改动。

---

## 3. 关键设计决策

### D1 · F3 的修法不能是「加 user_id 过滤」

`GetPromptTemplateByIDWithVersion` 的注释写明：

> 用途：读取系统提示词（sysPromptId 指向 user_id=0 的平台预置模板）。
> 若按当前用户过滤，Web 用户将读不到任何系统提示词 —— 这是功能回归。

若简单套 `ApplyUserFilter`，Web 用户的系统提示词功能**直接回归**。正确做法是复用 022 已确立的
**唯一口径**：

```
私有优先 → 共享回落
  1) user_id = userID 且 userID > 0   → 用户的私有模板
  2) user_id = 0                      → 平台预置模板（共享，人人可读）
  3) 都不中                           → 读不到（他人私有模板被挡住）
```

**这与 `ResolveAIConfigForUser`（022）完全同构** —— 同一原则在两类数据上的两种表现，
不需要引入新的语义概念。

### D2 · F9 的收敛必须条件严格，绝不能无条件跨 user_id 合并

反例：id=373 `deepseek`（uid=1）与 id=303 `deepseek`（uid=1，软删）api_key 相同但 `thinking` 不同
→ 用户**有意**改过 thinking，属独立配置。

因此 F9 的收敛判据必须同时满足：
1. 私有行的 `api_key` **逐字符等于**某条共享行；
2. `extra_headers` 同样逐字符相等；
3. 非机密字段（`aiConfigContentEqual` 的 13 个字段）实质相同；
4. `embedding_model` 先做 NULL/`''` 归一，否则指纹天然不等。

只要 1~3 任一不满足，**一律保留私有行**（宁可留冗余，不可误删用户私有配置）。

### D3 · 收敛顺序：先重写引用，后删行

复用 022 已验证的 `rewriteAIConfigReferences(oldID, newID)`（覆盖 `ai_config_id` 动态列 /
`settings` 具名列 / `cron_tasks.params` JSON 三类来源），**先重写后删**，顺序不可颠倒。

---

## 4. 不变量（本批完成后必须成立）

1. Web 端任何读 `ai_recommend_backtest` / `ai_response_result` / `ai_recommend_stocks` 的路径，
   都带 `user_id` 条件（`userID=0` 桌面语义除外）。
2. Web 端任何**写** `ai_recommend_backtest` 的路径，条件与查询侧同源。
3. `sysPromptId` 指向他人私有模板 → **读不到**；指向 `user_id=0` 平台预置模板 → **读得到**。
4. `ai_config` 中不存在「私有行的 api_key 与共享行逐字符相同」的副本。
5. Web 用户产生的 AI 推荐 / 自定义策略，其 `user_id` = 该用户（非 0）。
6. `chat_memory` 的 NULL 行**不被归一**（越权防护）。
7. 桌面端（`userID=0`）行为**完全不变**。

---

## 5. 验证计划

| 类别 | 手段 |
|---|---|
| 静态守卫 | `guard.py`：剥注释后按语义结构判定，锁住「读路径有 user_id」「写路径与读同源」「Resolve 私有优先→共享回落」「注入 UserID」 |
| 负向验证 | `negative_check.py`：人为破坏 7~8 处，必须全部 FAIL |
| 编译 | `go build ./web/` + 桌面根包 `go build .` + `gofmt`/`go vet` |
| 实机 | 双用户：A 的私有模板/推荐/回测 → B 读不到；A 的平台预置模板 → B 读得到 |
| 数据 | 迁移后 `ai_config` 副本对数 = 0；`ai_recommend_stocks` 的 user_id 分布 |
| UI | Playwright 实拍，无 pageerror |

---

## 6. 产物

- `.devflow/023-isolation-leak-and-shared-duplicate-2026-11-14/{00-design.md, 08-archive.md, guard.py, negative_check.py}`
