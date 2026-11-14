# 023 归档：隔离越权修复 + 共享副本收敛

- 批次：023-isolation-leak-and-shared-duplicate-2026-11-14
- 触发：022 收尾后对全仓隔离逻辑做系统审计（2 个并行审计 agent + 人工逐条验证）
- 状态：已完成（守卫 42/42、负向 18/18、Go 测试负向 4/4、实机 14/14、UI 2/2）

---

## 1. 本批推翻了此前两个乐观判断

| 此前判断 | 审计结论 |
|---|---|
| 013/014 认为「隔离已收敛」 | **不成立** —— 存在 **5 处 P0 级跨用户读写**，其中 3 处能读出他人**私有提示词全文** |
| 022 认为「共享只存一份已落地」 | **只落地了一半** —— 写路径已幂等，但存量里仍有 **3 对跨 owner 副本**（api_key 与共享行逐字符相同，是纯复制品） |

### 1.1 越权点根因：铁律 3 的方法级变体

> 签名带 userID ≠ 调用方真传了 userID（铁律 3）在**方法级**的变体：
> **实例持有 userID ≠ 方法体内真的用了它**。

| # | 位置 | 现象 |
|---|---|---|
| P0-1 | `backend/agent/template_backtest.go` `loadBacktestRowsByTemplate` / `ListBacktestByTemplate` / `ListBacktestBySkill`、`recommend_backtest.go` `BacktestStats` | `RecommendBacktestApi` 实例**已持有** `a.userID`，handler 也**确实传了** `agent.NewRecommendBacktestApi(userID)`，但方法体内 `q := db.Dao.Model(...)` **未加 user_id 条件** |
| P0-2 | `backend/data/ai_response_result_api.go` `GetAIResponseResultList` | query 无 user_id；`AIResponseResultQuery` 结构体**连 UserID 字段都没有** |
| P0-3 | `backend/data/prompt_template_api.go` `GetPromptTemplateByIDWithVersion` | 无 user_id 过滤；其调用方 `agent_api.go` 的 `sysPromptId` **来自客户端请求体** |

**同文件已有正确范式**（`recommend_backtest.go` 的 `listBacktest`、`template_backtest.go` 的 `TemplateBacktestStatsForUser` 都带 `Where("user_id = ?")`）—— 证明这是**遗漏而非设计**。

### 1.2 越权点的第四种形态（022 遗留、本批关闭）

| 位置 | 现象 |
|---|---|
| `backend/agent/tools/data_tools_wrapper.go` `AiRecommendStocks` / `GetAIAnalysisHistory` | 越权工具用的是**无 ctx 版**构造器 `NewDataToolWrapper` → 天然拿不到 userID；改用 `NewDataToolWrapperWithCtx` + `agentUserID(ctx)` |

---

## 2. 改动清单（12 个源码 + 2 个测试 + 4 个批次产物）

### A 组 · P0 越权（读）

| 编号 | 问题 | 修法 |
|---|---|---|
| F1 | 回测明细跨用户读（含 `SystemPrompt`/`UserPrompt` 全文快照） | `loadBacktestRowsByTemplate` 加 userID 形参；两个公开方法用 `a.userID` 过滤；模板解析抽为共用函数 `resolveTemplateContentForUser`（避免两处口径漂移） |
| F2 | 回测统计 `BacktestStats` 跨用户读 | 补 `Where("user_id = ?", a.userID)` |
| F3 | 私有提示词模板经 `sysPromptId` 跨用户读全文 | **新增 `data.ResolvePromptTemplateForUser(userID, id)`**（三级口径，见 §3） |
| F4 | `ai_response_result` 列表跨用户读 | `AIResponseResultQuery` 补 `UserID uint`（`json:"-" form:"-"` 防伪造）+ `ApplyUserFilter` |
| F5 | `ai_recommend_stocks` 工具读跨用户 | 改用 `NewDataToolWrapperWithCtx`，构造 query 补 `UserID: agentUserID(ctx)` |

### B 组 · P0 越权（写）

| 编号 | 问题 | 修法 |
|---|---|---|
| F6 | 回测横截面 `adj_return_pct` **跨用户写**（查询侧有条件、写侧无） | `Update` 补 `user_id` 条件，写读同源 |
| F7 | 待回测计数跨用户统计（与同函数内「已回测集合」口径矛盾） | 补 `Where("user_id = ?", a.userID)` |

### C 组 · 归属注入缺失

| 编号 | 问题 | 修法 |
|---|---|---|
| F8 | `ai_recommend_stocks` / `custom_strategies` 写入端未注入 UserID → 全落 `user_id=0` → **Web 用户看不到自己产生的数据** | `data_tools_wrapper.go`（`injectRecommendMeta` / `SaveCustomStrategy`）、`auto_recommend_saver.go`、`tool_search_etf_stock.go` 三处注入 `agentUserID(ctx)`；**服务端注入覆盖模型伪造值** |

### D 组 · 共享副本收敛

| 编号 | 问题 | 修法 |
|---|---|---|
| F9 | `ai_config` 3 对跨 owner 复制品（id=375/376/377 vs 4/5/6，api_key 与 `extra_headers` 逐字符相同） | 新增 `collapseCrossOwnerAICopies()`：前置零值归一（`embedding_model` NULL/`''`、`extra_headers` NULL/`''`、`context_window` NULL/0）→ 按凭据逐字符索引共享行 → 要求 `aiConfigContentEqual` 成立 → **先 `rewriteAIConfigReferences` 后 `Delete`** |

### E 组 · 实机验证新发现（本批追加修复）

| 编号 | 问题 | 修法 |
|---|---|---|
| **F10** | `TemplateBacktestDetail` 的「无匹配行」分支用**全表** `promptTemplateNameMap()[templateId]` 取模板名 —— 数据行已按 `user_id` 过滤，**名称却未过滤**；`templateId` 来自客户端 query ⇒ **传他人私有模板 ID 即可拿到其名称** | 新增 `promptTemplateNameForUser(userID, templateID)`（走 `ResolvePromptTemplateForUser`），与数据侧**同口径**；桌面端（userID=0）行为不变 |

---

## 3. 关键设计决策

### D1 · F3 的修法不能是「加 user_id 过滤」

`GetPromptTemplateByIDWithVersion` 的注释写明其用途是「读取系统提示词（sysPromptId 指向 user_id=0 的平台预置模板）」。
若简单套 `ApplyUserFilter`，Web 用户的系统提示词功能**直接回归**。正确做法是复用 022 已确立的唯一口径，
**并在其上增加第三级**（023 新增，因为库里存在「发布者主动公开」的模板）：

```
私有优先 → 共享回落
  1) user_id = userID 且 userID > 0   → 用户的私有模板
  2) user_id = 0                      → 平台预置模板（共享，人人可读）
  3) is_public = true                 → 已发布公共模板（发布者主动公开）
  4) 都不中                           → 读不到（他人私有模板被挡住）
```

**与 `ResolveAIConfigForUser`（022）完全同构** —— 同一原则在两类数据上的两种表现，不引入新语义概念。

### D2 · F9 的收敛必须条件严格，绝不能无条件跨 user_id 合并

反例：`id=373`（uid=1，deepseek）与 `id=1`（uid=0）api_key 相同但 `thinking` 不同 → 用户**有意**改过，属独立配置。
因此收敛判据必须**同时**满足：① 私有行 `api_key` 逐字符等于某条共享行；② `extra_headers` 同样逐字符相等；
③ 非机密字段（13 个）实质相同；④ `embedding_model` 先做 NULL/`''` 归一。**任一不满足一律保留私有行**
（宁可留冗余，不可误删用户私有配置）。

### D3 · 收敛顺序：先重写引用，后删行

复用 022 已验证的 `rewriteAIConfigReferences(oldID, newID)`，**顺序不可颠倒**（守卫 G33 锁定）。

### D4 · 缓存键必须含 userID（引入 Resolve 后的新增风险面）

此前缓存键只有模板 ID（`map[int]`），因为「按 ID 直取」对所有人结果相同。
引入「私有优先 → 共享回落」后，**同一个模板 ID 对不同用户的解析结果可能不同**：
属主命中私有分支、他人落到共享分支甚至读不到。若缓存键不含 userID，
**属主读过一次后，他人会命中该缓存条目 → 缓存串味成越权**。
改为 `map[promptTemplateCacheKey]`，键 = `{userID, id}`；失效按 `k.id == id` 跨 userID 清理。

---

## 4. 不变量（实测验证后全部成立）

| # | 不变量 | 验证方式 |
|---|---|---|
| 1 | Web 端读 `ai_recommend_backtest` / `ai_response_result` / `ai_recommend_stocks` 都带 user_id 条件 | 守卫 G15/G17/G19/G21/G22 + Go 测试负向 |
| 2 | Web 端写 `ai_recommend_backtest` 的条件与查询侧同源 | 守卫 G20（要求条件出现 ≥2 次且位于 Update 之前） |
| 3 | `sysPromptId` 指向他人私有模板 → 读不到（含**名称**） | 实机 V3b + 守卫 G38 |
| 4 | 指向 `user_id=0` 平台预置 → 读得到（第二级回落精确验证） | 实机 V4c/V4d + Go 测试 T3 负向 |
| 5 | `ai_config` 中不存在「私有行与共享行凭据+内容均相同」的副本 | 实测真副本对数 = **0**（迁移后 24 → 21 行：9 共享 + 12 私有） |
| 6 | Web 用户产生的 AI 推荐 / 自定义策略 `user_id` = 该用户（非 0） | 实机 V1（`user_id=43` 落库） |
| 7 | `chat_memory` 的 NULL 行**不被归一** | 守卫 G35 + 负向 N17 |
| 8 | 桌面端（`userID=0`）行为**完全不变** | Go 测试「桌面端读平台预置 / 读不到他人私有」两条 |

---

## 5. 验证记录

| 类别 | 手段 | 结果 |
|---|---|---|
| 静态守卫 | `guard.py`（42 条，剥注释后按语义结构判定） | **42/42 PASS** |
| 负向验证 | `negative_check.py`（18 个用例，人为破坏必须 FAIL） | **18/18** 真实 FAIL；还原后守卫全绿 |
| Go 测试 | `backend/data/isolation_023_test.go`（2 例）+ `backend/agent/sysprompt_cache_isolation_023_test.go`（2 例） | **4/4 PASS**（独立临时库，不碰生产库） |
| Go 测试负向 | 人为破坏 4 处 → 对应测试必须 FAIL | **4/4** 真实 FAIL；还原后全绿 |
| 编译 | `go build ./backend/... ./internal/... ./web/` + `go vet` | exit 0 / 0 问题 |
| 实机（API） | 双用户 A(uid=43)/B(uid=44) 14 项断言 | **14/14 PASS** |
| 数据 | `ai_config` 真副本对数 | **0**（粗判据 4 对均为「同 key 不同名」，按 D2 正确保留） |
| UI | Playwright 实拍：`/#/prompt-backtest` 模板下拉、`/#/backtest-stats`、`/#/agent` | **2/2 PASS**；023 引入的 pageerror = **0** |

### 5.1 实机验证矩阵（`C:/tmp/verify023.py`）

| 编号 | 断言 | 结果 |
|---|---|---|
| V1 | A 创建的模板 `user_id = A` | PASS |
| V2a/b | A 看得到自己的私有模板；B 看不到 | PASS |
| V2c | B 看得到已发布公共模板（`is_public=1`，共享可见） | PASS |
| V2d | 列表口径不含 `user_id=0 且 is_public=0` 的纯平台预置（**已知遗留**，双轨统一单列批次） | PASS（缺口符合预期） |
| V3a/b | A 读自己的模板拿到名称；**B 读 A 的模板名称为空**（F10 修复） | PASS |
| V4a/b | A/B 读 `is_public=1` 的平台预置 → 都拿到名称 | PASS |
| V4c/d | A/B 读 `is_public=0` 的纯平台预置 → 都拿到名称（**第二级回落精确验证**） | PASS |
| V5a/b/c | A 读得到自己的回测行；**B 读不到**（回测含提示词全文快照）；B 列表为空 | PASS |

### 5.2 UI 实拍证据

- **Alice** 的「提示词模板」下拉：3 项 —— `023-ALICE-OWNED-CHECK`、`023-ALICE-PRIVATE-SECRET`、`023-PLATFORM-PRESET-SHARED`
- **Bob** 的同一���拉：**仅 1 项** —— `023-PLATFORM-PRESET-SHARED`（平台预置共享可见，A 的两个私有模板完全不可见）

---

## 6. 本批同时修掉的既有缺陷

| 缺陷 | 位置 | 说明 |
|---|---|---|
| 筛选条件从未生效 | `ai_response_result_api.go` `GetAIResponseResultList` | 原 `q.Where(...)` / `q.Or(...)` **未回写返回值** → Count 与 Find 实为全表查询；改为 `q = q.Where(...)` |
| 缓存键缺 userID 维度 | `backend/agent/sysprompt_cache.go` | 见 D4 |
| 回测统计口径分裂 | `recommend_backtest.go` `countPendingBacktest` | 同函数内「已回测集合」按用户过滤、「推荐记录」未过滤 → 计数自相矛盾 |

---

## 7. 明确不做（遗留，须单列批次）

| 遗留项 | 原因 |
|---|---|
| `signal_record` 拆「信号事实 vs 用户可见性」 | 改动面含索引重建 |
| `custom_strategies` 是否改判为共享型 | 需产品侧确认（本批只补 UserID 注入，不改可见性口径） |
| `prompt_templates` 的 `is_public` 与 `user_id=0` **双轨统一** | 实机 V2d 已量化缺口：列表口径不含 `user_id=0 且 is_public=0` 的纯平台预置 |
| `chat_memory` 71 行 NULL 的归属认领 | 需原属主信息，不做猜测迁移 |
| `promptTemplateNameMap` / `loadPromptTemplatesCached` 全表读 | 本批已把**可利用路径**（F10）堵住；全表读本身按 P2-6 留待专项 |
| `backend/services/settings_service.go` 死代码删除 | 避免与批次无关的改动 |
| `applySignalUserFilter` 重复实现收敛 | 与本批无交集 |
| `cron_task id=1` 的 `aiConfigId=173` 悬空引用 | 已比对 `stock.db.023bak` / `stock.db.022bak`：173 在 022 迁移前的 89 行状态**就不存在** → 更早的历史欠账，非本批造成 |
| `ai_config` 中「同 key 不同名」的 4 对 | 按 D2 属用户自定义命名，保留（误删风险 > 冗余收益） |

### 7.1 实机新发现的前端既有缺陷（非 023 引入）

| 缺陷 | 位置 | 影响 |
|---|---|---|
| `modelLabelForConfig is not defined` | `frontend/src/components/FloatingAgentAssistant.vue:708` 调用了该函数，但该文件**未定义**它（只有 `useAgentStream.js` 与 `FloatingAiAssistant.vue` 各自定义了一份） | 右侧「Agent 助手」浮窗 ReferenceError，属 014 组件级批次的欠账 |

---

## 8. 批次产物

```
.devflow/023-isolation-leak-and-shared-duplicate-2026-11-14/
├── 00-design.md          # 设计文档（范围 9 项 + 关键决策 + 不变量）
├── 08-archive.md         # 本文件
├── guard.py              # 静态守卫 42 条
├── negative_check.py     # 负向验证 18 用例（含还原机制自审）
├── state.023-backup.json # state.json 备份
```

源码：`backend/data/{prompt_template_api.go, ai_response_result_api.go, ai_config_migration.go, tool_search_etf_stock.go}`、
`backend/agent/{sysprompt_cache.go, agent_api.go, cron_task_api.go, template_backtest.go, recommend_backtest.go, auto_recommend_saver.go}`、
`backend/agent/tools/data_tools_wrapper.go`、`backend/models/models.go`、
测试：`backend/data/isolation_023_test.go`、`backend/agent/sysprompt_cache_isolation_023_test.go`
