# 014-user-isolation-fix-2026-11-05 · 验收审计报告

**审查员角色**：Acceptance Auditor（第三层 · 验收标准审计）
**审查对象**：批次 `014-user-isolation-fix-2026-11-05` 的 AC-1 ~ AC-28 全部 28 条验收标准
**仓库**：`e:/LLM/go-stock`（分支 `dev-web`）
**审查基线**：`a383bd2..HEAD` 的 90 个已提交变更文件 + 工作区未提交的 25 个改动文件（以工作区最终形态判断）
**快照时间**：2026-11-05 20:20 ~ 20:55

---

## 一、审查范围、方法与独立性声明

### 1.1 独立性声明

本报告为**第三位独立审查员**的产出。审查全程**未阅读**同批次目录下的 `_review-blind.md` 与 `_review-edge.md`，所有结论均从源码、运行时行为与实证测试独立得出。本报告不引用、不复述其他审查员的具体结论；第 5 节仅说明本层独立发现的方法学差异。

### 1.2 审查范围

| 维度 | 范围 |
|---|---|
| AC 定义来源 | `.devflow/014-user-isolation-fix-2026-11-05/01-analysis.md` 第 36~205 行（28 条，权威） |
| 设计依据 | `02-design.md`（D1~D25）、`03-tasks.md`（T01~T23） |
| 代码基线 | `a383bd2..HEAD` 已提交变更 + 工作区未提交变更（F01~F17 系列修复） |
| 覆盖层次 | HTTP 入口（`internal/webserver/server.go` 路由 → `internal/handlers/*`）→ data 层（`backend/data/*`）→ 模型层（`backend/models/*`）→ 前端（`frontend/src/*`） |

`05-test-report.md` 在本次审查中**仅作为「待验证的声明」参考**，不作为证据。所有 ✅ 结论均带有本审查员亲自执行或亲自读码确认的 `file:line` 与实测输出。

### 1.3 审查方法

1. **静态读码**：逐条 AC 定位实现点，阅读函数体确认语义（不依赖函数名/注释判断）。
2. **链路追踪**：每条涉及越权的 AC，均从 HTTP 路由出发，沿 handler → service → data → model 逐层追踪到 SQL 条件。
3. **临时实证测试**：编写 13 个 `zz_acc_` 前缀的临时 Go 测试（含 1 个仅用于探针、已删除），在隔离 SQLite 库 + `httptest` 真实路由 + 真实 JWT 下运行。**全部测试文件已在审查结束前删除**（详见第 6 节）。
4. **编译与静态检查**：`go build ./backend/... ./internal/... ./tools/...` 通过；`go test ./backend/agent/tools/ -run "TestPrivateDataTools|TestNoUserIDArgument|TestUserIDPropagated|TestAgentUserIDNeverZero"` 通过。
5. **前端静态扫描**：对 `frontend/src/` 全量 grep `localStorage.setItem|getItem`，逐点判定是否经 `scopedKey()`/`Auth.forUser()` 命名空间化。

### 1.4 方法学声明（重要）

审查期间工作区处于**并发变更状态**：`backend/agent/tools/data_tools_wrapper.go`、`backend/agent/recommend_backtest.go`、`internal/handlers/web_handler.go`、`backend/agent/user_profile_learner.go` 等文件在审查过程中被另一进程逐个落盘（mtime 连续变动 20:23~20:49），期间多次出现瞬时编译失败（如 `recommend_backtest.go:982 undefined: a`、`web_handler.go:2810 undefined: userID`）。

**处理方式**：所有结论均以**最终稳定形态**（全量 `go build` 通过后的形态）为准，并在报告中标注快照时间点。瞬时编译失败**不计为缺陷**。但审查结束时的最终形态中，仍存在的缺陷如实记入缺口清单。

---

## 二、AC 覆盖总览表

| AC-N | 标题 | 结论 | 证据 (file:line) | 备注 |
|---|---|---|---|---|
| AC-1 | 普通用户读配置拿不到任何密钥明文 | ✅ 通过 | `internal/handlers/setting_handler.go:286` → `backend/data/user_filter.go:ToPublicSettingConfig` | 实证：12 个明文哨兵全部不在响应中，含 `*Configured` 布尔位 |
| AC-2 | 普通用户读 AI 配置拿不到任何 ApiKey 明文 | ✅ 通过 | `internal/handlers/ai_handler.go:262` → `backend/data/user_filter.go:ToPublicAIConfigs` | 实证：apiKey/extraHeaders 不出响应 |
| AC-3 | 新用户注册不再继承全局密钥 | ✅ 通过 | `backend/data/settings_api.go:632` `GetSettingConfigByUserID` | 实证：新用户 `tushareTokenConfigured=false`，settings 行未被自动创建 |
| AC-4 | 保存配置时「留空 = 不修改」 | ✅ 通过 | `backend/data/settings_api.go:854` `ApplySensitiveWritePolicy` | 实证：`okxLiveApiKey` 留空保持原值 `KEEP_ME` |
| AC-5 | 前端不再把读到的配置整份回写 | ✅ 通过 | `frontend/src/components/settings.vue:72` `secretValue()` / `:79` `sanitizeAiConfigsForSave()` | 14 个密钥字段全部经 `secretValue` 包装，空值 → `undefined` → JSON.stringify 丢弃 |
| AC-6 | 普通用户不能清空全站信号流水 | ✅ 通过 | `internal/webserver/server.go:203`（`globalAdmin` 分组） | 实证：普通用户 DELETE /signals/trades → 403，2 行流水仍在 |
| AC-7 | 普通用户读不到 MCP 服务器的凭据 | ✅ 通过 | `internal/handlers/mcp_redact.go:26` `redactMCPServer` | 实证：5 个凭据哨兵不在普通用户响应中，管理员仍可见 |
| AC-8 | 定时任务不能被用来打内网 | ⚠️ 部分 | `backend/agent/cron_task_guard.go:154` `ValidatePlazaApiBase` | 执行期校验前置于任何请求（`cron_task_api.go:670`），但**创建期不校验**，见 GAP-04 |
| AC-9 | 定时任务执行时带上归属用户 | ✅ 通过 | `backend/agent/cron_task_api.go:440`（`UserID: task.UserID`）、`:327`、`:449`、`:477`、`:502` | 5 类用户私有数据相关任务全部透传 task.UserID |
| AC-10 | 自定义策略不能被普通用户读写 | ✅ 通过 | `internal/webserver/server.go:455-460`（`strategyAdmin` 分组） | 实证：POST/DELETE /custom-strategies 均 403，管理员策略仍在 |
| AC-11 | 跨用户探测交易行为的侧信道关闭 | ✅ 通过 | `internal/handlers/web_handler.go:756` → `services.CheckFrequentTradingWithUser` | 实证：有/无受害者记录时响应完全一致 |
| AC-12 | 统一过滤助手存在且被复用 | ✅ 通过 | `backend/data/user_filter.go:ApplyUserFilter` | 静态计数 **71 处**引用点（AC 要求 ≥5） |
| AC-13 | 自选股写路径正确赋值 user_id | ⚠️ 部分 | `internal/handlers/stock_follow_handler.go:33,48`（写入正确）；`:209`（更新静默失败） | 写入侧 ✅；更新侧存在 GORM 静默失败，见 GAP-01 |
| AC-14 | 提示词/分组/基金写路径正确赋值 user_id | ✅ 通过 | `backend/data/prompt_template_api.go:96`、`stock_group_api.go:48,147`、`fund_data_api.go:942` | 实证通过 |
| AC-15 | 8 张缺隔离字段的表补齐 user_id 并完成存量迁移 | ✅ 通过 | `backend/data/user_isolation_migration.go:28`（10 张表）、`:46`（复合索引） | 实证：旧形状库迁移后列补齐、行数不变、复合唯一索引建立、同日期两用户可共存 |
| AC-16 | 缺失的 user_id 列在迁移中补齐 | ⚠️ 部分 | `backend/data/user_isolation_migration.go:169,178`、`internal/migrations/web_migrations.go:67` | 迁移本身 ✅；但**仅 SQLite 方言**，见 GAP-03 |
| AC-17 | Agent 侧不再读取全用户数据 | ⚠️ 部分 | `backend/agent/agent_api.go:478`（`UserID: req.UserID` ✅）；`backend/agent/tools/data_tools_wrapper.go:2150,2233` ❌ | 实证：读到他人计划 `VICTIM_SECRET_NAME`（user_id=2），见 GAP-02 |
| AC-18 | ai_assistant / agent_feedback 写路径补 user_id | ✅ 通过 | `backend/data/ai_assistant_api.go:69,82,92`、`backend/agent/agent_feedback_api.go:63,86` | 服务端注入归属，幂等键含 `user_key` |
| AC-19 | 登出立即吊销 token | ✅ 通过 | `internal/handlers/auth_handler.go:358` → `internal/middleware/auth_middleware.go:46` | 实证：登出后旧 token GET /config → 401 |
| AC-20 | 前端缓存按用户命名空间 | ⚠️ 部分 | `frontend/src/utils/auth.js:78,87`（机制 ✅）；`frontend/src/components/promptPlaza.vue:54,55,459-461,481-484` ❌ | 同库内 `skillPlaza.vue` 已改而 `promptPlaza.vue` 未改，见 GAP-05 |
| AC-21 | 管理员分级与自我提权防护 | ✅ 通过 | `internal/handlers/admin_guard.go:44,68,96` | 实证：提权/重置密码/删账号均 403，角色未变 |
| AC-22 | 删除用户级联清理私有数据 | ✅ 通过 | `internal/handlers/admin_guard.go:115,131` | 运行时枚举 `sqlite_master`，实证清理 followed_stock/prompt_templates/trading_records/daily_operation_plan |
| AC-23 | 广场代理路径不可穿越 | ✅ 通过 | `internal/handlers/plaza_handler.go:~390-412` `sanitizePlazaProxyPath` | 实证：`..` 段被拒绝 |
| AC-24 | 加密 fallback key 合法 | ✅ 通过 | `backend/security/crypto.go:27` `devFallbackKey` | 实证：32 字节，`aes.NewCipher` 不报错，加解密往返成功 |
| AC-25 | 一键清洗脚本默认 dry-run 且可备份 | ✅ 通过 | `tools/fix-user-isolation/main.go:61,89,96-102` | 实证：dry-run 零写入 + `--apply` 生成 `.bak`（16 KB） |
| AC-26 | 清洗脚本重置已扩散的全局密钥副本 | ✅ 通过 | `backend/data/user_isolation_cleanup.go:214` `ApplyUserIsolationCleanup` | 实证：与全局相同的密钥被清空，用户私有密钥保留 |
| AC-27 | 清洗脚本归位孤儿 AI 配置 | ✅ 通过 | `backend/data/user_isolation_cleanup.go`（`UPDATE ai_config SET user_id = 0 WHERE user_id IS NULL`） | 实证：NULL 行归零、行数不变、幂等 |
| AC-28 | 文件型存储按 userID 分目录并迁移旧数据 | ⚠️ 部分 | `backend/agent/agent.go:646` `UserRootDir`；`backend/agent/user_profile_learner.go:74` | 分目录 ✅、不回退公共目录 ✅；但**无迁移脚本、无归属清单**，见 GAP-06 |

**统计**：✅ 通过 **22** 条 · ⚠️ 部分实现 **6** 条 · ❌ 未实现 **0** 条 · ⚳ 无法验证 **0** 条

---

## 三、逐条 AC 详述

> 排序：**未达标项（⚠️ 部分）置前**，其次为通过项中需要特别说明的实现特征。

### ⚠️ AC-13 · 自选股写路径正确赋值 user_id —— 部分实现

**通过的部分**

`POST /api/v1/stocks/follow` 的写路径完全正确：

- `internal/handlers/stock_follow_handler.go:33` — 查重条件 `stock_code = ? AND user_id = ?`，跨用户同代码互不冲突；
- `internal/handlers/stock_follow_handler.go:42-48` — `newFollow := &data.FollowedStock{StockCode: ..., Name: ..., UserID: userID}`，`UserID` 由服务端从 `middleware.GetUserIDFromContext(c)` 注入，不采信客户端传参；
- 实测 SQL：`INSERT INTO followed_stock (user_id, stock_code, name, ...) VALUES (1,"600519","茅台",...)` — `user_id=1`（调用者 id），非 0。

`UnFollow`（`stock_follow_handler.go:106`）、`SetStockSort`（`:272`）的删除/更新条件均带 `user_id`，隔离正确。

**未通过的部分**

`POST /api/v1/stocks/cost`（`SetCostPriceAndVolume`，`internal/handlers/stock_follow_handler.go:209`）**返回 200「Cost info updated successfully」，但数据库中 `cost_price` / `volume` 仍为 0**。

开启 GORM SQL 日志后的实际执行序列：

```
[rows:1] SELECT * FROM `followed_stock` WHERE (stock_code = "600519" AND user_id = 1) AND `followed_stock`.`is_del` = 0 ORDER BY `followed_stock`.`user_id` LIMIT 1
WHERE conditions required
[rows:0] UPDATE `followed_stock` SET `cost_price`=50,`volume`=3 WHERE `followed_stock`.`is_del` = 0
```

**根因**：`FollowedStock` 结构体（`backend/data/stock_data_api.go:149-169`）**没有主键字段**（无 `ID uint`），只有 `StockCode` 复合索引。`db.Dao.Model(&follow).Updates(...)` 在没有主键值可用的 struct 上，链式条件只带出了 soft-delete 的 `is_del = 0`，GORM 判定缺少 WHERE 条件而**拒绝执行**，返回 `WHERE conditions required`。handler **未检查 `Updates` 的返回错误**（`:209` 直接丢弃返回值），因此错误被静默吞掉，接口返回成功。

同一模式在 `SetAlarmChangePercent`（`:247`，`db.Dao.Model(&follow).Update("alarm_change_percent", ...)`）重复出现，同样静默失败。

**为什么判定为「部分实现」而非「通过」**：AC-13 的验收标准明确包含「`SetCostPriceAndVolume` 只影响 user_id=8 的行」。当前实现下该操作**对任何行都不生效**（受害者行同样不受影响，因安全侧成立，但本人行的写入也失败），功能语义未达成。属于「写路径 user_id 赋值正确，但更新动作本身失效」。

**补充**：data 层的 `data.SetCostPriceAndVolume`（`backend/data/stock_data_api.go:589`）有 user_id 过滤且能生成正确 SQL，但其 WHERE 用 `normalizeStockCode(stockCode)` 归一为 `sh600519`，而 handler 写入时用的是**原始代码** `600519`，两者对不上（实测 `rows:0`）。这是 HTTP 层与 Agent 层两条写路径的股票代码格式不一致问题，见 GAP-02。

---

### ⚠️ AC-17 · Agent 侧不再读取全用户数据 —— 部分实现

**通过的部分**

Agent 会话入口的归属链路是完整的，未出现「签名带 userID 但调用方没传」的历史坑：

- `backend/agent/agent_api.go:477-488` — `tools.WithAgentMeta(ctx, tools.AgentMeta{UserID: req.UserID, ...})`，`UserID` 确实来自 HTTP 请求的 `req.UserID`；
- `backend/agent/tools/data_tools_wrapper.go:66` — `AgentMeta` 结构含 `UserID uint`；
- `backend/agent/tools/data_tools_wrapper.go:160` — `agentUserID(ctx)` 从 ctx 的 AgentMeta 取值；
- `backend/agent/tools/data_tools_wrapper.go:196-203` — `InvokableRun` 优先走 `handlerCtx`。

25 个涉及用户私有数据的工具已改为 ctx 版并透传 `agentUserID(ctx)`（`data_tools_wrapper.go` 工作区 F02~F06 修复）。`backend/agent/tools/group_concept_helpers.go` 的分组/概念工具亦已加 userID 参数。`user_profile_learner.go:361,443,462,519,586` 五处素材聚合全部经 `data.ApplyUserFilter`。`daily_review_api.go` / `morning_strategy_api.go` 所有方法签名加 `userID uint`。

**未通过的部分**

`backend/agent/tools/data_tools_wrapper.go:2150` 与 `:2233` 调用 `data.NewDailyOperationPlanApi().GetDailyOperationPlanByID(planID)` **未传 userID**。

- `:2150` 属 `UpdateDailyOperationPlan` 工具（注册于 `:2090`）；
- `:2233` 属 `UpdateDailyOperationPlanStatus` 工具（注册于 `:2208`）。

`backend/data/daily_operation_plan_api.go:70` 的签名是 `GetDailyOperationPlanByID(id uint, userID ...uint)`，不传时 `firstUserID` 返回 0 → **不加任何过滤**。

**实证输出**（本审查员自建测试，真实 GORM + 真实数据层）：

```
victim plan id=1 user_id=2
不传 userID 读到: id=1 user_id=2 stock_name="VICTIM_SECRET_NAME" stock_code="600999"
AC-17 缺陷确认：不传 userID 时读到他人计划 "VICTIM_SECRET_NAME"（user_id=2）
传 userID=1 结果：err=record not found（预期读不到，符合隔离预期）
```

写侧是安全的：`UpdateDailyOperationPlanStatus`（`:2236`）与 `SaveDailyOperationPlan`（`daily_operation_plan_api.go:118-128`）本身都带 `user_id` 条件，跨用户写不进去。但**读侧拿到的 `existing` 内容会进入工具返回值**：

- `data_tools_wrapper.go:2241` — `return fmt.Sprintf("✅ %s(%s) 操作计划状态已更新", existing.StockName, existing.StockCode), nil`
- `data_tools_wrapper.go:2154-2160` — `updated := *existing` 后把 `existing.StockCode` / `existing.StockName` 作为更新基值

即：攻击者可让 Agent 用任意 `planId` 探出他人计划的股票名称与代码。**跨用户数据外泄成立（P1）**。

**附带发现**：`backend/agent/tools/tool_isolation_guard_test.go`（工作区新增的静态守卫）**存在假阳性**。其 `TestUserIDPropagatedToDataLayer` 用 `toolBlock(src, strings.TrimSpace(line))` 定位工具块——传入的是**整行代码文本**而非工具名，而 `toolBlock` 内部按 `"工具名"` 字面量查找（`:60` `strings.Index(src, "\""+toolName+"\"")`），整行文本永远匹配不上 → `ok=false` → `continue` → **该断言对所有目标函数全部被跳过**。实测：

```
用整行文本定位工具块 ok=false（期望 true，实际 false 说明守卫跳过检查）
用真实工具名 UpdateDailyOperationPlan 定位 ok=true
```

因此该守卫虽然 5 条用例全 PASS，却**没有拦住本条真实缺陷**。守卫文件 `:151` 恰好把 `GetDailyOperationPlanByID(` 列入 targets 清单，说明编写者意图覆盖该函数，但实现缺陷使其失效。见 GAP-07。

---

### ⚠️ AC-20 · 前端缓存按用户命名空间 —— 部分实现

**通过的部分**

`frontend/src/utils/auth.js` 的机制是完整且正确的：

- `:67` `currentUserId()` — 兼容 `userId` / `id` 两种字段名；
- `:78` `forUser(key)` — 生成 `u:<userId>:<key>` 前缀，无登录用户时原样返回（桌面端零影响）；
- `:87` `clearUserNamespace(userId)` — 按 `u:<uid>:` 前缀批量 `localStorage.removeItem`；
- `:114` 具名导出 `scopedKey(key)` 供非组件模块使用。

`frontend/src/components/layout/WebLayout.vue:151-174` 的 `handleLogout()` 顺序正确：先取 `uid = Auth.currentUserId()` → `await apiService.logout()`（先吊销后端 token）→ `Auth.clearUserNamespace(uid)` → `Auth.clearToken()`。

已命名空间化的点：`FloatingAgentAssistant.vue:579` `const sk = (k) => scopedKey(k)`、`FloatingAiAssistant.vue:336`、`OKXTradingPanel.vue:90`、`DailyReview.vue:80`、`MorningStrategy.vue:82`、`useAgentSessions.js`、`aiRecommendStocksList.vue`、`signalMonitor.ts` —— 全部经 `scopedKey` / `choiceStorageKey()`。

**未通过的部分**

`frontend/src/components/promptPlaza.vue` 仍使用**未命名空间化的全局键**，且**读写不一致**：

| 行 | 键 | 操作 |
|---|---|---|
| `:23` | `promptPlazaToken` | 读（桌面端分支） |
| `:54` | `promptPlazaUsername` | 读（登录框初值） |
| `:55` | `promptPlazaPassword` | 读（登录框初值，**明文密码落 localStorage**） |
| `:459-461` | `promptPlazaToken` / `promptPlazaUsername` / `promptPlazaPassword` | 写（登录成功） |
| `:481-484` | 同上 | 写（注册成功） |

`frontend/src/components/promptQa.vue:21`、`promptTemplateList.vue:315,355` 同样读裸键 `promptPlazaToken`。

**同批次已改造的对照**：`frontend/src/components/skillPlaza.vue` 在 `:34,59-60,104-106,150-152,253,348-350,370-372,395` 全部使用 `scopedKey('promptPlazaToken')` / `scopedKey('promptPlazaUsername')` / `scopedKey('promptPlazaPassword')`。两个组件读写的是**同一批 global 键**，一个命名空间化、一个没有 —— 改造遗漏而非设计取舍。

**后果**：A 退出后 `Auth.clearUserNamespace(A)` 清不掉 `promptPlazaToken` / `promptPlazaUsername` / `promptPlazaPassword`（无 `u:<A>:` 前缀）；B 登录同一浏览器后，`promptPlaza.vue:54-55` 会把 A 的广场账号与**明文密码**读进登录框。`promptQa.vue:21` 与 `promptTemplateList.vue:315,355` 会用 A 的广场 token 调广场接口。

**AC-20 的验证方式本身也不达标**：AC 原文要求 `IV-17`（浏览器侧存储快照比对），而 `tools/isolation-verify/cases_core.go:886-935` 的 `iv17` 实现是**静态字符串检查** —— 读 `frontend/src/utils/auth.js` 断言含 `forUser` / `clearUserNamespace` / `currentUserId` / `"u:"`，再断言 4 个文件含 `scopedKey` 字样。它既不比对浏览器存储快照，也**没有覆盖 `promptPlaza.vue`**，因此对本条真实缺口完全无感。见 GAP-08。

---

### ⚠️ AC-16 · 缺失的 user_id 列在迁移中补齐 —— 部分实现

**通过的部分**

`backend/data/user_isolation_migration.go:56` `MigrateUserIsolationSchema` 与 `internal/migrations/web_migrations.go:14` `ApplyWebCompatibilityMigrations` 的补列逻辑经实证验证：

- `ensureUserIDColumn`（`:71`）逐表检测并补列；
- `rebuildCompositeUniqueIndex`（`:90`）动态发现旧单列唯一索引 → DROP → CREATE `(user_id, review_date)` 复合唯一索引，失败时降级为普通索引；
- `internal/webserver/server.go:710` 在服务启动时调用 `ApplyWebCompatibilityMigrations()`。

实证（构造「修复前形状」的旧库：无 `user_id` 列 + 单列 `UNIQUE(review_date)` 索引，直接调 `data.MigrateUserIsolationSchema()`）：列补齐、行数不变、复合索引建立、同日期不同用户可共存、同用户重复被拒、二次迁移幂等。

**未通过的部分**

AC-16 原文要求「**SQLite 与 MySQL 方言均可用**」。当前实现是 **SQLite 方言专用**：

- `backend/data/user_isolation_migration.go:169-184` — `sqliteTableExists` / `sqliteColumnExists` 直接查 `sqlite_master` 与 `pragma_table_info`；
- `internal/migrations/web_migrations.go:67` — `SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`；
- `internal/handlers/admin_guard.go:117-120` — `SELECT m.name FROM sqlite_master m WHERE ... pragma_table_info(m.name) ...`（AC-22 的级联枚举同理）。

在 MySQL 上，`sqlite_master` 与 `pragma_table_info` 均不存在，迁移与级联清理会直接报错。`02-design.md` §0.5 已把「MySQL 不兼容」列为既存遗留风险，但 AC-16 的原文要求并未被满足。见 GAP-03。

---

### ⚠️ AC-8 · 定时任务不能被用来打内网 —— 部分实现

**通过的部分**

SSRF 防护已下沉到 `backend/security/ssrf.go`（D10），并在**任何请求发出之前**执行：

- `backend/agent/cron_task_guard.go:154` `ValidatePlazaApiBase` — 强制 `http/https` 协议 + `security.IsSSRFBlockedHost`；
- `backend/agent/cron_task_api.go:670` — 校验点位于 `data.NewPlazaSyncService(params.ApiBase)` 构造与 `sync.Login(...)` **之前**，失败即 return，绝不发出请求；
- `backend/security/ssrf.go:22` `IsSSRFBlockedHost` — DNS 解析真实 IP 后判私网，防 DNS 重绑定；`:41` `IsPrivateIP` 覆盖 loopback / link-local / 10.x / 172.16-31 / 192.168 / CGNAT / 基准网段 / 169.254。

AC-8 的 Then 是「创建被拒绝（400）**或**任务执行时不向该地址发出任何请求」——执行期不发出请求已满足该条。

**未通过的部分**

`backend/agent/cron_task_api.go:26-38` 的 `Create` 只调用 `ValidateCronTaskType` + `ValidateCronTaskReferences`，**不调用 `ValidatePlazaApiBase`**；`Update`（`:40-52`）同样。全仓 `ValidatePlazaApiBase` 的调用点仅 1 处（`cron_task_api.go:670`，执行期）。

因此用户可以把 `params.apiBase` 指向内网地址**成功创建**任务，落库保存，直到调度触发时才失败。AC-8 的前半句「创建被拒绝（400）」未满足；同时内网地址被持久化进 `cron_tasks.params`。见 GAP-04。

---

### ⚠️ AC-28 · 文件型存储按 userID 分目录并迁移旧数据 —— 部分实现

**通过的部分**

- `backend/agent/agent.go:646` `UserRootDir(userID)` — `userID == 0` 返回 `RootDir()`（桌面端行为零变化），`userID > 0` 返回 `<root>/users/<userID>/`；
- `backend/agent/agent_api.go:170-176` `archiveAnalysisReport` — 报告归档落 `UserRootDir(userID)/memory/<date>/`；
- `backend/agent/user_profile_learner.go:74-88` `userProfilePaths` — 画像主路径 `<UserRootDir>/memory/user_profile.md`；
- **工作区 F14 修正**：Web 用户**不再回退公共目录**（`user_profile_learner.go:87` 返回空 fallback），修复了「公共目录是全体 Web 用户共享、回退等于任意用户读到他人画像」的跨用户读取问题；禁用标记路径（`:91-103`）同步处理；
- `internal/handlers/admin_handler.go` `DeleteUserHandler` — 删用户时 `os.RemoveAll(agent.UserRootDir(userID))` 清理文件目录。

**未通过的部分**

AC-28 明确要求「**迁移脚本把旧数据按归属分派，无法判定的留在公共目录并输出清单**」。当前实现中：

- `tools/` 目录下只有 `fix-user-isolation`（纯数据库）、`isolation-verify`、`gen-sponsor-code`、`review_run`、`weekly_scan`、`update_admin_role.go` —— **无任何文件迁移入口**；
- 全仓 grep `UserRootDir|users/` 命中的生产代码只有 `backend/agent/agent.go`、`agent_api.go`、`user_profile_learner.go`、`internal/handlers/admin_handler.go`、`internal/webserver/server.go`，**没有把旧文件从公共目录搬到 `<root>/users/<id>/` 的脚本**；
- **没有「输出归属清单」的机制**（AC 要求的 `SQL-15` 迁移后目录归属清单无对应实现）。

结果是：分目录上线前产生的历史画像/报告仍留在公共目录，Web 用户**看不到**自己早期的画像（F14 修正选择了「宁可看不到，也不让互相看到」的安全侧），历史数据事实上成为孤儿。

另需标注一处**设计与 AC 的口径差异**：AC-28 提到「skills 与知识库」也应分目录，但 `03-tasks.md` T14 第 5 步与 `02-design.md` §6 明确「skills 与知识库本批次不拆（VD-3 C2）」。此项属设计决策与 AC 原文的口径差，非实现缺陷，但 AC-28 的字面要求未被完整满足。见 GAP-06。

---

### ✅ 通过项要点补充

以下 AC 结论为通过，但补充若干需要留意的实现特征（**不构成缺口**）：

**AC-1 / AC-2 / AC-3 / AC-4 / AC-5（密钥止血链）**
- 脱敏白名单在 `backend/data/user_filter.go`：`publicSettingFields`（87 个公开字段）+ `sensitiveSettingFields`（14 个机密字段），投影函数 `ToPublicSettingConfig` / `ToPublicAIConfigs` / `ToPublicAIConfig`。
- `internal/handlers/setting_handler.go:286` `GetAppConfig` → `data.GetSettingConfigByUserID(userID)` + `data.ToPublicSettingConfig(config)`，双保险。
- `internal/handlers/ai_handler.go:262` `GetAIConfigs` → `data.ToPublicAIConfigs(settingConfig.AiConfigs)`。
- 新用户继承路径：`backend/data/settings_api.go:654` 新用户走 `CopyPublicSettingValues`（只复制公开字段，**不复制机密字段**），`:663` AI 配置走 `CopyPublicAIConfigValues`。工作区 F01 修复已把 `backend/agent/user_profile_api.go` 的 `SetProfileLearnAiConfigIdByUserID` 同样切到 `CopyPublicSettingValues`。
- 工作区 F09：`backend/data/settings_api.go:587` `GetSettingConfig()` 已限定 `Where("user_id = ?", 0)`，避免把全局行当作用户行返回。
- `ApplySensitiveWritePolicy`（`backend/data/user_filter.go`）配合 `sensitiveSettingColumns` 的 json名→列名映射，实现「留空 = 不修改」；`internal/handlers/setting_handler.go` 的 `UpdateAppConfig` 一次性读入 body（`io.ReadAll`），支持 `clearSensitiveFields` 显式清除。
- 前端 `settings.vue:72` `secretValue()`：Web 模式空值返回 `undefined`（`JSON.stringify` 直接丢弃该键），桌面端原样返回（清空即清空，行为零变化）；`:79` `sanitizeAiConfigsForSave()` 同理处理 `apiKey` / `extraHeaders`。

**AC-6 / AC-10（路由收口）**
- `internal/webserver/server.go:189-204` `globalAdmin` 分组内含 `DELETE /signals/trades`（`:203`）；
- `:455-460` `strategyAdmin` 分组含 `POST/DELETE /custom-strategies`（用无前缀 admin 分组，避免改动前端契约）。二者均经 `AdminRequired`（`internal/middleware/admin.go:11`，非管理员 403）。

**AC-7（MCP 凭据脱敏）**
- `internal/handlers/mcp_redact.go:26` `redactMCPServer` 清空 `Headers` / `Command` / `Args` / `AuthConfig` / `URL` / `TestResult`；`:47` `callerIsAdmin` 为 **fail-closed**（查角色失败即视为非管理员）。
- `internal/webserver/server.go:417-418` 的 `GET /mcp/servers` 与 `GET /mcp/servers/:id` 留在 protected 分组，靠 handler 层脱敏 —— 路径是「返回 403 **或** 响应中不含凭据字段」，AC-7 满足。

**AC-9（cron 执行归属）**
- `backend/agent/cron_task_api.go:440` `executeMarketAnalysis` — `ChatRequest{... UserID: task.UserID}`；`:449` `SaveAIResponseResult(..., task.UserID)`；
- `:327` `executeStockAnalysis` — `GetUserPromptTemplateByID(params.PromptId, task.UserID)`；`:331` `NewDeepSeekOpenAi(ctx, params.AiConfigId, task.UserID)`；`:339` `SaveAIResponseResult(..., task.UserID)`；
- `:477` `executeDailyReview` / `:502` `executeMorningStrategy` — 传 `task.UserID`；
- `internal/handlers/web_handler.go:487` `CreateCronTask` — `task.UserID = userID` 服务端注入，不采信客户端传参。

**AC-12（统一过滤助手）**
`ApplyUserFilter(dbQuery *gorm.DB, userID uint) *gorm.DB` 语义经实证：userID=0 不加条件（桌面端不过滤），userID=2 只返回该用户的行。静态引用点 **71 处**，远超 AC 要求的 5 处。

**AC-15（表结构迁移）**
`backend/data/user_isolation_migration.go:28` 覆盖 11 张表（AC 要求的 8 张 + `chat_memory` + `agent_feedback` + `ai_recommend_backtest`），超集覆盖；`:46` 复合唯一索引重建 `daily_reviews` / `morning_strategies`。

**AC-18（写路径归属）**
- `backend/data/ai_assistant_api.go:69-73` 查询带 `user_id`、`:82-85` 更新条件与查询条件**同源**（都带 `user_id`）、`:92-96` 创建时 `UserID: userID`；
- `backend/agent/agent_feedback_api.go:63-67` 服务端覆盖 `fb.UserID` 与 `fb.UserKey = "u:<userID>"`；`:86` 幂等查询条件含 `user_key`（原缺此条件会覆盖他人反馈行）。
- 读侧 `ListFeedback` / `FeedbackStats` / `DeleteFeedback`（`:128/:165/:183`）**未按用户过滤**，但 Web 端 HTTP handler（`internal/handlers/web_handler.go:2325-2341`）是**硬编码空返回 stub**，不实际读库，故当前不构成越权读；Web 端也不暴露删除/清空反馈的路由。

**AC-19（登出吊销）**
`internal/handlers/auth_handler.go:358` `Logout` 解析 token → `middleware.RevokeToken(claims.ID, exp.Time)`；`internal/middleware/auth_middleware.go:46` 吊销黑名单（内存 `sync.Map`，jti → 过期时间），`:126` 在 `ParseToken` 中校验。实证：登出后用旧 token 请求 `GET /api/v1/config` → 401。

**AC-21（管理员分级）**
`internal/handlers/admin_guard.go`：`:44` `requireAdminOperateTarget`（admin 不可碰 super_admin）、`:68` `requireRoleChangeAllowed`（禁止自我提权；授予 admin/super_admin 仅 super_admin）、`:96` `requireUserDeleteAllowed`（仅 super_admin 可删）。已接入 `UpdateUserInfoHandler` / `UpdateUserRoleHandler` / `ResetUserPasswordHandler` / `UpdateUserActiveStatus` / `CreateUser` / `DeleteUserHandler`。实证：普通用户提权 / 重置他人密码 / 删账号均 403，角色未变。

**AC-22（级联删除）**
`internal/handlers/admin_guard.go:115` `userScopedTablesForCleanup` **运行时枚举** `sqlite_master` 中所有带 `user_id` 列的表（不硬编码清单，新迁移的表自动纳入）；`:131` `cascadeDeleteUserPrivateData` 逐表 `DELETE FROM \`%s\` WHERE user_id = ?`，单表失败只记日志不阻断其余表。表名经 `:108` `safeIdentifier` 正则校验，杜绝 SQL 拼接注入。实证：删除用户后 `daily_operation_plan` / `followed_stock` / `prompt_templates` / `trading_records` 均被清理。`cron_tasks` 表有 `user_id` 列（`backend/models/models.go:1698`），自动纳入清理范围。

**AC-24（fallback key）**
`backend/security/crypto.go:27` `devFallbackKey = "go-stock-dev-fallback-key-32byte"` — 32 字节，AES-256 合法值。`:41` `normalizeKey` 统一处理超长截断 / 不足零填充，`getKey`（`:29`）两分支共用。实证：长度断言 + `aes.NewCipher` 不报错 + fallback 分支加解密往返成功。

**AC-25 / AC-26 / AC-27（存量清洗）**
- `tools/fix-user-isolation/main.go:39-42` 参数：`--db` / `--apply` / `--json` / `--no-backup`，默认 dry-run；
- `:128-142` `openDB(path, readOnly)` 在 dry-run 时追加 `&_pragma=query_only(1)` —— **写操作被 SQLite 层面拒绝**，是比「代码里不写」更强的保证；
- `:96-102` `--apply` 前自动备份为 `<db>.YYYYMMDD-HHMMSS.bak`；
- `:104-106` 单事务执行，失败回滚；`:109-115` apply 后幂等复核（`after.Total() != 0` 即报错）；
- `backend/data/user_isolation_cleanup.go:100` `PlanUserIsolationCleanup` 纯只读，三类处理：与全局行**逐字节相同**的密钥 → `SecretResets`；`ai_config WHERE user_id IS NULL` → `AIConfigRelocations`；`signal_trade_record` / `settings` 归属不明 → `ManualReview`（人工清单，不自动改）；
- `:214` `ApplyUserIsolationCleanup` 的 UPDATE 带旧值条件，天然幂等。

**实证（命令层端到端，本审查员自建）**：构造含「扩散密钥 + 孤儿 AI 配置」的库 → dry-run 输出变更清单且**数据零变化**（`u1.ts` / `u5.em` / `aiNull` / 行数四项前后一致）→ `--apply` 生成 `.bak`（16 KB）→ 结果 `u1.ts=""`（扩散密钥已清）、`u5.em="PRIVATE_EM_5"`（用户私有密钥**保留**）、`aiNull=0`（孤儿归位）、`settings` 行数不变（3→3）。

---

## 四、验收缺口清单

> 编号 `GAP-01` ~ `GAP-08`。严重度按「越权影响面 × 可达性 × 数据敏感度」评定。
> **P0** = 直接跨用户数据泄露/篡改；**P1** = 功能失效或隔离面存在可利用缺口；**P2** = 纵深防御/健壮性/验收方式缺陷。

---

### GAP-01 · 自选股成本价/报警线更新被 GORM 静默拒绝，接口却返回成功

| 项 | 内容 |
|---|---|
| **关联 AC** | AC-13（次要影响 AC-5 的「非密钥字段正常更新」语义） |
| **严重度** | **P1** |
| **file:line** | `internal/handlers/stock_follow_handler.go:209`（`SetCostPriceAndVolume`）、`:247`（`SetAlarmChangePercent`）；根因在 `backend/data/stock_data_api.go:149-169`（`FollowedStock` 无主键字段） |
| **复现路径** | ① `POST /api/v1/stocks/follow`（token=普通用户）→ 200，落库 `user_id=1` 行；② `POST /api/v1/stocks/cost` body `{"stockCode":"600519","costPrice":50,"volume":3}` → 200 `Cost info updated successfully`；③ `SELECT cost_price, volume FROM followed_stock` → 仍为 `0` / `0`。GORM 日志显示 `WHERE conditions required` + `UPDATE ... WHERE is_del = 0`（rows:0）。`SetAlarmChangePercent` 同样现象。 |
| **建议修法** | ① 给 `FollowedStock` 补主键 `ID uint \`gorm:"primaryKey"\``（或改用 `db.Dao.Model(&data.FollowedStock{}).Where("stock_code = ? AND user_id = ?", code, userID).Updates(...)` —— 与 data 层 `stock_data_api.go:589` 的写法对齐）；② **必须检查 `Updates` 的 `.Error` 与 `.RowsAffected`**，失败时返回 5xx 而非 200，禁止丢弃返回值；③ 顺带统一 HTTP 层与 data 层的股票代码格式（handler 写 `600519`，data 层查 `sh600519`，`normalizeStockCode` 只在 data 层调用导致两边对不上）。 |

---

### GAP-02 · Agent 工具层读操作计划未透传归属，可探测他人计划

| 项 | 内容 |
|---|---|
| **关联 AC** | AC-17 |
| **严重度** | **P1**（跨用户数据外泄：股票代码 + 股票名称 + 计划内容经 Agent 对话返回） |
| **file:line** | `backend/agent/tools/data_tools_wrapper.go:2150`（`UpdateDailyOperationPlan`）、`:2233`（`UpdateDailyOperationPlanStatus`）；被调函数 `backend/data/daily_operation_plan_api.go:70`（`GetDailyOperationPlanByID(id uint, userID ...uint)`，`firstUserID` 空参返回 0 → 不过滤） |
| **复现路径** | ① 用户 2 创建 `daily_operation_plan`（`stock_name='VICTIM_SECRET_NAME'`, `stock_code='600999'`, `user_id=2`）；② 用户 1 在 Agent 会话中调用 `UpdateDailyOperationPlanStatus`，`planId` = 该计划 ID；③ 工具先执行 `GetDailyOperationPlanByID(planID)` → 读到 `user_id=2` 的行 → `:2241` 返回 `fmt.Sprintf("✅ %s(%s) 操作计划状态已更新", existing.StockName, existing.StockCode)` → 用户 1 的对话中直接出现受害者的股票名与代码。**写侧安全**（`UpdateDailyOperationPlanStatus` 本身带 `user_id` 条件，更新落到 0 行），故是「读泄露 + 写失败」组合。 |
| **建议修法** | ① 两处调用改为 `GetDailyOperationPlanByID(planID, agentUserID(ctx))`；② `UpdateDailyOperationPlan` 工具内 `updated := *existing` 的基值来源同样必须带归属；③ 更稳妥的做法：把 `GetDailyOperationPlanByID` 的 `userID ...uint` 改为**必填** `userID uint`（桌面端显式传 0），从签名上消除「忘传就不过滤」的可能；④ 同步修复 GAP-07 的守卫，使其能真正拦住此类漏传。 |

---

### GAP-03 · user_id 补列与级联清理仅支持 SQLite 方言，AC 明文要求 MySQL 亦可用

| 项 | 内容 |
|---|---|
| **关联 AC** | AC-16（直接）、AC-22（次要：级联枚举同样硬编码 SQLite） |
| **严重度** | **P1** |
| **file:line** | `backend/data/user_isolation_migration.go:169`（`sqliteTableExists`）、`:178`（`sqliteColumnExists`）；`internal/migrations/web_migrations.go:67`（`pragma_table_info`）；`internal/handlers/admin_guard.go:117-120`（`sqlite_master` + `pragma_table_info`） |
| **复现路径** | 在 MySQL 库上启动 Web 服务 → `migrateUserIDColumn` 执行 `SELECT COUNT(*) FROM pragma_table_info(?)`，MySQL 无此表函数 → 报错，`user_id` 列不补齐；`MigrateUserIsolationSchema` 的表存在性检测同样失败 → 复合唯一索引不重建 → `daily_reviews` 仍受单列 `UNIQUE(review_date)` 约束，**同一天不同用户互相覆盖**（AC-15/AC-16 的核心目标在 MySQL 上失效）；`cascadeDeleteUserPrivateData` 枚举表失败 → 返回 nil → 删用户时私有数据全部残留。 |
| **建议修法** | 用 GORM 的 `db.Dao.Migrator().HasTable(table)` / `HasColumn(table, "user_id")` 替代原生 `sqlite_master` / `pragma_table_info` 查询（GORM 会按方言生成对应 SQL）；`userScopedTablesForCleanup` 改为遍历 GORM 元数据或用方言无关的信息模式查询。若 MySQL 支持不在本批次范围，需在 AC-16 验收口径中显式标注为「仅 SQLite」并更新 AC 原文，避免验收标准与实现长期背离。 |

---

### GAP-04 · 定时任务创建期不校验 apiBase，内网地址可持久化入库

| 项 | 内容 |
|---|---|
| **关联 AC** | AC-8 |
| **严重度** | **P1** |
| **file:line** | `backend/agent/cron_task_api.go:26-38`（`Create`）、`:40-52`（`Update`）—— 均只调 `ValidateCronTaskType` + `ValidateCronTaskReferences`，未调 `ValidatePlazaApiBase`；`ValidatePlazaApiBase` 全仓唯一调用点在 `:670`（执行期） |
| **复现路径** | 普通用户 `POST /api/v1/cron-task`，`taskType=prompt_plaza_sync`，`params={"apiBase":"http://127.0.0.1:8080","username":"u","password":"<加密串>"}` → 创建成功（`cron_tasks.params` 中持久化内网地址）；更新路径同理。任务在调度触发时才在 `:670` 被拒绝。 |
| **建议修法** | 在 `Create` / `Update` 中，于 `ValidateCronTaskReferences` 之后追加：当 `task.TaskType == "prompt_plaza_sync"` 时调用 `ValidatePlazaApiBase(params.ApiBase)`，失败即返回 400。使「创建期拒绝」与「执行期不发出请求」双保险同时成立（AC-8 的 Then 是「或」关系，两条都满足最稳）。 |

---

### GAP-05 · 前端广场凭据仍存于未命名空间化的全局键，A 退出后 B 仍可读

| 项 | 内容 |
|---|---|
| **关联 AC** | AC-20 |
| **严重度** | **P1**（同一浏览器切号后泄露广场账号 + **明文密码** + 广场 token） |
| **file:line** | `frontend/src/components/promptPlaza.vue:23`（读 `promptPlazaToken`）、`:54`（读 `promptPlazaUsername`）、`:55`（读 `promptPlazaPassword`）、`:459-461`（写）、`:481-484`（写）；`frontend/src/components/promptQa.vue:21`；`frontend/src/components/promptTemplateList.vue:315,355` |
| **复现路径** | ① 用户 A 在 `promptPlaza.vue` 登录广场 → `:459-461` 写 `localStorage.setItem('promptPlazaToken'/'promptPlazaUsername'/'promptPlazaPassword', ...)`；② A 退出登录 → `WebLayout.vue:170` `Auth.clearUserNamespace(A)` 只清 `u:<A>:` 前缀键，**这三个全局键不在清理范围**（`auth.js:90` 前缀过滤）；③ 用户 B 在同一浏览器登录 → `promptPlaza.vue:54-55` 把 A 的用户名与**明文密码**读入登录框；`promptQa.vue:21` / `promptTemplateList.vue:315,355` 用 A 的广场 token 调接口。 |
| **建议修法** | ① `promptPlaza.vue` / `promptQa.vue` / `promptTemplateList.vue` 的三处键统一改为 `scopedKey('promptPlazaToken')` / `scopedKey('promptPlazaUsername')` / `scopedKey('promptPlazaPassword')`（与已改造的 `skillPlaza.vue:34,59-60,104-106,150-152,253,348-350,370-372,395` 对齐）；② 兼容期读旧键时**只作为迁移来源**（读一次即写入命名空间键后删除旧键），不要继续把旧键当主存储；③ 追加一次全仓 `localStorage` 键使用点普查，把 `MarketOverview.vue:85,138`（`koreaChartsVisible`，纯 UI 偏好，严重度低）等遗漏一并收敛。 |

---

### GAP-06 · 旧文件无迁移脚本、无归属清单，AC-28 的后半分句未实现

| 项 | 内容 |
|---|---|
| **关联 AC** | AC-28 |
| **严重度** | **P2**（不产生跨用户读取——F14 修正后 Web 用户不回退公共目录；但分目录上线前的历史画像/报告成为孤儿，用户永久看不到自己的早期数据，且 AC 要求的清单产出缺失） |
| **file:line** | 缺失面：`tools/` 目录（只有 `fix-user-isolation`（纯数据库）/ `isolation-verify` / `gen-sponsor-code` / `review_run` / `weekly_scan` / `update_admin_role.go`）；期望的对齐点 `backend/agent/agent.go:646` `UserRootDir`、`backend/agent/user_profile_learner.go:74` `userProfilePaths`；`backend/agent/user_profile_api.go` 的画像路径构造 |
| **复现路径** | 分目录上线前的库：公共目录 `<root>/memory/user_profile.md` 存在历史画像 → 升级后 Web 用户 `UserRootDir(uid)/memory/user_profile.md` 不存在 → `userProfilePaths` 的 fallback 为空（`user_profile_learner.go:87`）→ 用户读不到自己的历史画像；没有任何脚本会把它搬进用户目录，也没有工具会输出「哪些文件归属哪个用户、哪些无法判定」的清单。 |
| **建议修法** | 新增 `tools/fix-user-file-isolation`（或并入 `fix-user-isolation` 的 `--files` 子命令）：扫描 `<root>` 下的 `memory/`、`reports/`、`skills/`、`knowledge/` 等公共目录，按「内容中的可识别归属线索（文件名中的 userId、画像内的邮箱/账号、最近修改时间与用户创建时间的匹配）」分派到 `<root>/users/<userID>/`；**无法判定的留在公共目录并输出清单**（可复用 `fix-user-isolation` 的 `ManualReview` 三段式结构：计划 → 幂等 apply → 复核）。同时在 AC-28 中明确 skills/知识库是否纳入本批次（当前 T14 第 5 步与设计 §6 明确不拆），消除设计与 AC 原文的口径差。 |

---

### GAP-07 · Agent 工具层隔离守卫存在假阳性，断言对所有目标函数被跳过

| 项 | 内容 |
|---|---|
| **关联 AC** | AC-17（防护网失效，直接导致 GAP-02 未被拦截）、AC-12（`STATIC-01` 性质的检查） |
| **严重度** | **P2** |
| **file:line** | `backend/agent/tools/tool_isolation_guard_test.go:166`（`toolBlock(src, strings.TrimSpace(line))`）、`:58-76`（`toolBlock` 实现，`:60` 按 `"工具名"` 字面量查找） |
| **复现路径** | `TestUserIDPropagatedToDataLayer` 遍历 `targets` 中的调用字符串后，用**整行代码文本**去 `toolBlock` 里定位工具块。`toolBlock` 内部执行 `strings.Index(src, "\""+toolName+"\"")`，整行文本（如 `existing, err := data.NewDailyOperationPlanApi().GetDailyOperationPlanByID(planID)`）永远匹配不到 → `ok=false` → `continue` → **对 `GetTradingRecordList` / `GetFollowList` / `GetDailyOperationPlanByID` 等 13 个 target 的断言全部被跳过**。实测探针：`用整行文本定位工具块 ok=false` / `用真实工具名 UpdateDailyOperationPlan 定位 ok=true`。该文件 `:151` 恰好把 `GetDailyOperationPlanByID(` 列入 targets，说明意图覆盖但实现失效 —— 5 条用例全 PASS 却没拦住 GAP-02。 |
| **建议修法** | ① `toolBlock` 的定位改为「从行号反查所属工具注册块」（用 `NewDataToolWrapperWithCtx(` / `NewDataToolWrapper(` 的出现位置切块，而非按工具名查找），或在 `toolBlock` 找不到时**判定为失败**而非 `continue`；② 对每个 target 断言「该调用行所在的工具块内必须出现 `agentUserID(ctx)` 或块内归属变量」时，**找不到归属块必须报错**，禁止静默跳过；③ 增加一条「`GetDailyOperationPlanByID(` 的每次调用，参数列表中必须出现归属」的直接断言（当前实现下会立即失败，正好暴露 GAP-02）。 |

---

### GAP-08 · AC-20 的 IV-17 验证方式是静态字符串检查，不满足 AC 要求的浏览器存储快照比对

| 项 | 内容 |
|---|---|
| **关联 AC** | AC-20（验收方式本身不达标） |
| **严重度** | **P2** |
| **file:line** | `tools/isolation-verify/cases_core.go:886-935`（`iv17` 实现） |
| **复现路径** | `iv17` 读 `frontend/src/utils/auth.js` 源码，断言其字符串包含 `forUser` / `clearUserNamespace` / `currentUserId` / `"u:"`，再断言 4 个文件源码含 `scopedKey` 字样。它既不模拟浏览器 localStorage、也不做「A 登录 → A 退出 → B 登录 → B 读不到 A 缓存」的快照比对；且其覆盖的 4 个文件中**不含 `promptPlaza.vue`**，因此对 GAP-05 完全无感。AC-20 原文要求的是「浏览器侧存储快照比对」。 |
| **建议修法** | ① `iv17` 改为在隔离页面环境中注入一个 localStorage 桩（记录 setItem/getItem/removeItem 调用），依次执行「A 登录 → A 写入业务缓存 → A 登出（触发 `clearUserNamespace`）→ B 登录 → B 读取」，断言 B 读不到 A 的任何键、且 A 的 `u:<A>:` 前缀键已被批量清除；② 把 `promptPlaza.vue` / `promptQa.vue` / `promptTemplateList.vue` 纳入「必须使用 `scopedKey`」的文件清单，或改为**全仓 localStorage 键普查**（断言除 `token` / `user_info` / `__auth_logout_ts__` 外，所有业务键都经 `scopedKey`），避免再次遗漏。 |

---

### 缺口汇总

| 编号 | 关联 AC | 严重度 | 一句话 |
|---|---|---|---|
| GAP-01 | AC-13 | **P1** | `POST /stocks/cost` 与 `/stocks/alarm` 的更新被 GORM 以「WHERE conditions required」静默拒绝，接口仍返回 200 |
| GAP-02 | AC-17 | **P1** | Agent 工具层 `GetDailyOperationPlanByID` 漏传 userID，可读到他人计划的代码与名称 |
| GAP-03 | AC-16 / AC-22 | **P1** | 补列 / 复合索引重建 / 级联枚举全部硬编码 SQLite，MySQL 上 AC-16 失效 |
| GAP-04 | AC-8 | **P1** | 定时任务创建期不校验 `apiBase`，内网地址可入库 |
| GAP-05 | AC-20 | **P1** | 广场凭据存于未命名空间化的全局键，切号后泄露账号与明文密码 |
| GAP-06 | AC-28 | P2 | 无文件迁移脚本、无归属清单；skills/知识库口径与 AC 不一致 |
| GAP-07 | AC-17 / AC-12 | P2 | 隔离守卫 `toolBlock` 定位失效，断言被静默跳过（假阳性） |
| GAP-08 | AC-20 | P2 | IV-17 为静态字符串检查，不满足 AC 要求的浏览器存储快照比对 |

**P0 缺口：0 条** · **P1 缺口：5 条**（GAP-01 ~ GAP-05）· **P2 缺口：3 条**（GAP-06 ~ GAP-08）

---

## 五、与前两层的关系说明

本层为第三位独立审查员，**未阅读**同批次的 `_review-blind.md` 与 `_review-edge.md`，以下仅说明本层的独立工作方法与覆盖侧重，不涉及其他审查层的具体结论：

1. **判定口径的差异**：本层的判定标准是「从 HTTP 入口到 data 层逐层追踪 + 运行时实证」，而非「函数是否存在」或「注释是否声称已修复」。因此本层会区分「隔离条件正确但功能动作未生效」（GAP-01）与「隔离条件正确且功能生效」（AC-1~AC-12 的大部分通过项）。这类区分只有把代码真正跑起来（开启 GORM SQL 日志观察实际执行的 SQL）才能得出。

2. **并发工作区状态的处理**：审查期间工作区被另一进程持续修改（F01~F17 系列逐个落盘）。本层的做法是：记录瞬时编译失败 → 等待全量 `go build` 通过 → 在最终稳定形态上重新核验全部结论。因此 GAP-01 ~ GAP-05 这 5 条 P1 缺口，是**在并发修复全部落盘之后**仍然成立的结论（尤其 GAP-01 已复核两次：20:42 与 20:50 两次 SQL 日志观测结果一致）。

3. **守卫测试的独立复核**：本层对 `backend/agent/tools/tool_isolation_guard_test.go` 做了**独立的失效验证**（自建探针确认 `toolBlock` 定位返回 `false`），而非采信其 PASS 结果。这是 GAP-07 的来源，也解释了为何 GAP-02 能同时存在于「5 条守卫用例全绿」的状态下。

4. **本层未发现的类别**：本层未发现 P0 级（可直接跨用户读写密钥 / 交易流水）的缺口。所有涉及密钥的读取路径（`GET /config`、`GET /ai/configs`）都经白名单投影并有实证支撑。

---

## 六、审查方法说明

### 6.1 临时测试清单（全部已删除）

| 文件 | 覆盖 AC | 关键断言 |
|---|---|---|
| `backend/data/zz_acc_audit_test.go` | AC-1 / AC-2 / AC-3 / AC-4 / AC-12 / AC-26 / AC-27 | 12 个明文哨兵不在响应中；`tushareTokenConfigured` 布尔位存在；新用户不继承全局密钥；`okxLiveApiKey` 留空保持 `KEEP_ME`；`ApplyUserFilter` 的 userID=0/2 语义；清洗的密钥重置 / AI 归位 / dry-run 零写入 / 幂等 |
| `backend/data/zz_acc_crypto_audit_test.go` | AC-24 | fallback key 长度 32 字节 + `aes.NewCipher` 不报错 + 加解密往返 |
| `internal/webserver/zz_acc_routes_audit_test.go` | AC-6 / AC-7 / AC-10 / AC-15 / AC-16 / AC-19 / AC-21 | 真实 `initRouter()` + 真实 JWT + 隔离 SQLite：普通用户 403、MCP 凭据脱敏、登出后旧 token 401、提权被拒、迁移补列与复合索引 |
| `internal/webserver/zz_acc_round2_audit_test.go` | AC-11 / AC-13 / AC-14 / AC-17 / AC-22 / AC-23 | 侧信道一致、提示词隔离、级联删除、路径穿越、**AC-13 与 AC-17 两项 FAIL（缺陷确认）** |
| `internal/webserver/zz_acc_round3_test.go` | AC-17 | 读侧泄露的最小复现（`VICTIM_SECRET_NAME`） |
| `internal/webserver/zz_acc_round4_test.go` | AC-25 / AC-26 / AC-27 | 命令层端到端：dry-run 零写入 + `--apply` 自动备份 + 私有密钥保留 + NULL 归位 + 行数不变 |
| `internal/webserver/zz_acc_dbg_test.go` | AC-13 诊断 | 开启 GORM SQL 日志，定位 `WHERE conditions required` 根因 |
| `backend/agent/tools/zz_acc_guard_probe_test.go` | GAP-07 探针 | 验证 `toolBlock` 对整行文本定位返回 `false`（**已提前删除**） |

### 6.2 实证结果汇总

```
backend/data      8 个用例：全部 PASS
internal/webserver 7 个用例：5 PASS / 2 FAIL（AC-13 更新失效、AC-17 读侧泄露 —— 均为缺陷确认）
backend/agent/tools  5 条守卫用例：全部 PASS（但经本层探针验证存在假阳性 → GAP-07）
```

### 6.3 编译与静态检查

```
go build ./backend/... ./internal/... ./tools/...        → PASS（审查末尾稳定态）
go test ./backend/agent/tools/ -run "TestPrivateDataTools|TestNoUserIDArgument|TestUserIDPropagated|TestAgentUserIDNeverZero" → PASS
```

### 6.4 清理状态

所有 `zz_acc_` 前缀的临时测试文件与探针文件**均已删除**，最终校验：

```
git status --short | grep -c zz_acc   →  0
```

**本审查未修改任何源文件**。所有写操作仅限于本报告文件 `.devflow/014-user-isolation-fix-2026-11-05/_review-acceptance.md` 与上述临时测试文件（后者已清理）。

### 6.5 已知局限

1. AC-20 的「浏览器侧存储快照比对」未在本环境执行（无浏览器自动化环境），本层以静态扫描 + 逻辑推演替代，并据此判定 IV-17 验证方式不达标（GAP-08）。
2. MySQL 方言路径未实测（GAP-03 基于 SQL 构造方式与 GORM API 使用推断，非运行时实证）。
3. AC-28 的「迁移后目录归属清单」因实现不存在，无可验证对象。
4. 本层未覆盖 `05-test-report.md` 中与 AC-1~AC-28 无关的其它批次内容。

---

*本报告由 Acceptance Auditor 独立产出，结论均可通过报告中标注的 `file:line` 与临时实证测试复现。*
