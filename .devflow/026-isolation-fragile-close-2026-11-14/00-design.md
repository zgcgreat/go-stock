# 026 — 隔离结构脆弱点收口 + 功能断裂修复

> 批次：`026-isolation-fragile-close-2026-11-14`
> 前置：025 全表隔离审计（19 张带 `user_id` 的表）已完成并提交 `4256577`。
> 本批处理 025 归档中标注的「结构脆弱类（当前不越权但迟早出事）」遗留项，
> 并在审计过程中新发现 1 处功能断裂 + 1 处潜在密钥越权路径。

---

## 1. 审计输入与范围

025 遗留段原文：

> **025 遗留（结构脆弱类，当前不越权但迟早出事）**：`agent_feedback` Web 读路径是**空实现**
> （能写不能读，需补 `ListFeedbackForUser`/`FeedbackStatsForUser` 隔离变体）｜
> `followed_fund` data 层 `GetFollowedFund`/`GetFollowedFundPaged` **无 userID 参数**
> （Web handler 直查兜住，但未来新调用点会泄露）｜
> `models.OldSettings` 与 `data.Settings` 同表但**无 UserID 字段**（当前只读迁移用，未来误写会清空整行含归属）｜
> `ai_config` 的 `db.Dao.Save(cfg)` 全列覆盖（隐式依赖前端不回写 `deletedAt`）。

本批对上述 4 项逐项**实测复核**（不凭 025 的描述直接动手），复核过程中新发现 2 项。

**判定口径**（沿用 022/025 铁律）：

- 私有型：仅本人可见 → `user_id = 用户`，读路径必须按 user_id 过滤，写路径由服务端注入。
- 共享型：全员可见 → `user_id = 0`，物理只存一份，读路径不过滤。
- `user_id = 0` 同时承担「桌面端单用户上下文」语义 → 桌面端查询不套用 Web 隔离。

---

## 2. 逐项复核结论

### F1 · `agent_feedback` Web 读路径 —— **P0 功能断裂（含潜在越权接线陷阱）**

| 环节 | 实际状态 | 证据 |
|---|---|---|
| 写路径 | **正常落库**，服务端注入 user_id | `internal/handlers/web_handler.go:2710` → `SubmitFeedbackByUser(&fb, userID)` |
| 读路径（list） | **硬编码空列表** | `web_handler.go:2350-2360` `ListAgentFeedbackPaged` 返回 `{"list":[], "total":0}` |
| 读路径（stats） | **硬编码空统计** | `web_handler.go:2345-2348` `GetAgentFeedbackStats` 返回全 0 |
| 注释 | 「agent 反馈未落库，返回空统计」 —— **与事实矛盾** | 写路径确实落库 |
| data 层能力 | `ListFeedback` / `FeedbackStats` **存在但都是全表读** | `backend/agent/agent_feedback_api.go`（`q := db.Dao.Model(&models.AgentFeedback{})` 无 user_id 条件） |
| 前端 | 4 个 API 齐备 + `user-profile.vue` 消费方齐备 | `frontend/src/services/wails-bridge.js:1308/1313/1319/1326/4090` |
| 库内现状 | `agent_feedback` **0 行** | `SELECT COUNT(*) FROM agent_feedback` → 0 |

**双重缺陷**：

1. **功能断裂**：Web 用户提交反馈后，「Agent 对我的了解」页永远显示 0 条 —— 提交是**假成功**。
2. **接线陷阱**：若图省事把 Web handler 直接接到现有 `ListFeedback`/`FeedbackStats` →
   **泄露全体用户的反馈全文**（`question` / `response` 原文入库，`ToPublic` 脱敏投影不覆盖此表）。

**修法**：新增 `ListFeedbackForUser(userID, page, pageSize)` / `FeedbackStatsForUser(userID)`；
`userID == 0` 不过滤（桌面端语义），`userID > 0` 加 `Where("user_id = ?", userID)`。
现有全表版**保留**（桌面端 `app.go:4245/4250` 的 Wails 绑定依赖它们，签名不可变）。

### F2 · `followed_fund` data 层无 userID —— P1 结构脆弱

| 位置 | 现状 | 证据 |
|---|---|---|
| data 层 `GetFollowedFund()` | **全表读** | `backend/data/fund_data_api.go:490` `db.Dao.Preload("FundBasic").Find(&funds)` |
| data 层 `GetFollowedFundPaged()` | **全表读** | `fund_data_api.go:855` `db.Dao.Model(&FollowedFund{})` 无 user_id |
| Web handler | **直查 db 且正确隔离** | `internal/handlers/fund_handler.go:339/205` `db.Dao.Where("user_id = ?", userID)` |
| 唯一 data 层调用方 | 桌面端 `app.go:2359/2395` | 桌面端语义 → 不套用 Web 隔离 |

Web 路径当前**不越权**（handler 没调 data 层），但 data 层是**公开 API** ——
未来任何新调用点直接调 `GetFollowedFund()` 就会泄露全体用户的关注列表。

**修法**：data 层两个方法加 `userID uint` 参数；`userID > 0` 时加 user_id 条件；`userID == 0` 不过滤（桌面端，行为零变化）。
Web handler 保留现有直查（它有 legacy `code`/`name` 与 Web `fund_code`/`fund_name` 的双字段兼容条件，
data 层暂不具备），但补注释指明 data 层已具备隔离变体。

### F3 · `models.OldSettings` —— P2 死模型 + 归属字段缺失

- 全仓使用点：**仅 `main.go:253` `updateMultipleModel()`**（且该调用点**已被注释**，见 F5）。
- `settings` 表**有** `user_id` 列（`PRAGMA table_info` 第 40 位），`OldSettings` 结构体**无**该字段。
- 上游 `origin/dev` 同样保留此模型（历史遗留）。
- 风险：结构体字段比表少 → 任何 `Save`/`Create` 都会把该行**除 user_id 外的全部列写成零值**。

**修法**：给 `OldSettings` 补 `UserID uint` 字段（gorm column `user_id`）+ 注释「仅迁移读，禁止写入」。
补字段后若有人误用，归属至少被显式管理，不会留 NULL 无主行。`AutoMigrate` 不会改变表结构（列已存在）。

### F4 · `ai_config` `Save(cfg)` 全列覆盖 —— P2 隐式依赖（**已实测证明**）

**实测**（独立临时库 + 真实 GORM 行为，非推测）：

```
保存前 created_at = 2025-03-04 05:06:07 +0000 UTC
保存后 created_at = 0001-01-01 00:00:00 +0000 UTC
结论：Save 抹掉了 created_at → 变成零值
```

成因：GORM `Save` 对已有主键行执行全列 UPDATE。请求体反序列化的 `cfg.CreatedAt` 是零值 → 直接落库。

**为什么当前没炸**：`ToPublicAIConfig` 的公开字段白名单 `publicAIConfigFields` 恰好含 `"CreatedAt"`
（`backend/data/user_filter.go:190`）→ 前端拿到的 config 带 createdAt → 整体回传 → 后端拿到非零值。
即**正确性依赖「脱敏白名单里恰好留着一个时间戳字段」**，一旦有人从白名单删掉它（脱敏视角完全合理的改动），
所有 Web 用户的 AI 配置创建时间会集体归零。

**修法**：`updateAiConfigsByUserID` 在 `Save` 前从库中旧行回填 `cfg.CreatedAt` / `cfg.DeletedAt`
→ 正确性不再依赖前端回传什么。

### F5 · `updateMultipleModel` 读 settings 无 user_id —— P1 潜在密钥越权（**新发现**）

```go
// main.go:253
func updateMultipleModel() {
    oldSettings := &models.OldSettings{}
    db.Dao.Model(oldSettings).First(oldSettings)          // ← 无 user_id 条件
    aiConfig := &data.AIConfig{}
    db.Dao.Model(aiConfig).First(aiConfig)                // ← 无 user_id 条件
    if oldSettings.OpenAiEnable && oldSettings.OpenAiApiKey != "" && aiConfig.ID == 0 {
        aiConfig.ApiKey = oldSettings.OpenAiApiKey          // ← 复制到 user_id=0 的全局行
        ...
        db.Dao.Model(aiConfig).Create(aiConfig)
    }
}
```

`settings` 表现存 4 行，`user_id` 分别是 **0 / 1 / 2 / 5**（`PRAGMA` 实测）。
`First()` 按主键升序取第一行 → **不保证是 user_id=0 的那行**。

**越权链**：若首行是某 Web 用户的私有 settings（`open_ai_enable=1` 且有 key），
且 `ai_config` 表当时为空 → 桌面端启动会把**该用户的 OpenAI 密钥**复制成一条
`user_id = 0` 的**全局共享** ai_config → 之后**所有用户**的 AI 请求都回落到这条共享配置 →
**一个用户的密钥被全体用户间接使用**。

**当前状态**：调用点 `main.go:339` 是 `//updateMultipleModel()` —— **已被注释**，故当前不可达；
且 `ai_config` 现有 21 行（非空），第二个条件也不成立。两重侥幸。

**修法**（不删除函数，因为可能被重新启用）：
1. 两个 `First` 都加 `Where("user_id = ?", 0)` —— 桌面端只读自己的全局配置。
2. 注释写明「为何必须带 user_id 过滤」，避免将来有人「简化」掉。
3. 调用点保持注释，但把「保持注释的原因」写清楚。

---

## 3. 与其它批次的口径一致性检查

| 检查项 | 结论 |
|---|---|
| 桌面端行为是否改变 | **零改变**。F2/F3/F4/F5 全部保持 `userID=0` 语义不变；F1 桌面端走原有全表版函数，签名未动。 |
| 共享型数据是否被误加隔离 | 无。F1/F2 涉及的表（`agent_feedback` / `followed_fund`）均为**私有型**（`user_id` 列 + Web 端按用户过滤），与 025 结论一致。 |
| 读写口径是否同源 | F1 新增的两个隔离变体与已存在的 `ClearFeedbackForUser` / `DeleteFeedbackForUser` 同口径（同一 user_id 维度、同一 `userID==0` 分支语义）。 |
| 是否触碰共享型三表 | 未触碰 `custom_strategies` / `skills` / `mcp_servers`。 |
| 是否需要迁移 | **不需要**。本批全是读路径接线与写路径字段回填，无存量数据重分布。 |

---

## 4. 验收标准（AC）

| AC | 内容 | 验证手段 |
|---|---|---|
| AC1 | `ListFeedbackForUser` / `FeedbackStatsForUser` 存在，userID>0 时按 user_id 过滤，userID=0 时不过滤 | Go 单测（独立临时库，双用户数据） |
| AC2 | Web handler 的 feedback 读路径不再返回硬编码空值，且只返回当前用户数据 | Go 单测 + 实机 API（Alice/Bob 双用户） |
| AC3 | `followed_fund` data 层两个方法带 userID 参数且 userID>0 时过滤 | Go 单测 + 静态守卫 |
| AC4 | `OldSettings` 含 UserID 字段 | 静态守卫 |
| AC5 | `Save(cfg)` 不再抹零 `created_at` | Go 单测（复现 026 实测场景，断言 created_at 保留） |
| AC6 | `updateMultipleModel` 两处 `First` 均带 `user_id = 0` | 静态守卫 + 负向破坏 |
| AC7 | 桌面端调用点签名不变、编译通过、`go vet` 通过 | `go build ./...` + `go vet` |
| AC8 | 负向用例能真实变红（守卫自身可信） | 负向脚本逐例破坏 + 断言 |

---

## 5. 设计决策记录

| 决策 | 选择 | 理由 |
|---|---|---|
| F1 是否直接复用全表 `ListFeedback` | **否** | 会泄露全体用户反馈原文；必须新增隔离变体 |
| F1 是否删除桌面端全表版 | **否** | `app.go:4245/4250` 的 Wails 绑定依赖，签名不可变 |
| F2 是否让 Web handler 改走 data 层 | **否** | Web handler 有 legacy `code`/`name` + Web `fund_code`/`fund_name` 双字段兼容条件，data 层不具备；强行合并会改变搜索语义。保守方案：data 层补参数 + Web 侧加注释指明 |
| F3 是否直接删除 `OldSettings` | **否** | 上游 `origin/dev` 仍保留，且 `main.go` 有引用；删除会让上游同步冲突。补字段 + 标注禁写更稳 |
| F4 是否改用 `Updates` 显式列 | **否** | `Save` 全列覆盖是**有意设计**（用户需要能清空某字段，`Updates` 跳过零值）。只回填时间戳，最小改动 |
| F5 是否删除 `updateMultipleModel` | **否** | 保留并修好 —— 它可能被重新启用；删除会让「上游同款迁移」在同步时反复冲突 |
| 是否需要写迁移 | **否** | 无存量数据重分布 |

---

## 6. 风险与回滚

| 风险 | 缓解 |
|---|---|
| F1 接线后 Web 首次真正返回数据 → 可能暴露之前被空实现掩盖的历史数据 | `agent_feedback` 表实测 0 行，无历史数据可暴露；且新读路径严格按 user_id 过滤 |
| F2 改签名影响桌面端 Wails 绑定 | `App.d.ts` 由 Wails 生成、**禁改**；桌面端 `app.go` 传 0，`GetFollowedFund()`/`GetFollowedFundPaged()` 的 **Wails 对外签名不变**（只是 Go 内部方法加了参数）→ 绑定无需重生成 |
| F4 回填 CreatedAt 覆盖了「用户故意改创建时间」的极端场景 | 创建时间不是用户可编辑字段；且当前行为是抹零（更糟），回填是严格改善 |
| F5 加 `user_id=0` 后桌面端读不到自己「非 0 归属」的旧配置 | 桌面端配置的 `user_id` 恒为 0（`UpdateConfig` → `settings.UserID = 0` 链路），不存在非 0 归属的桌面配置 |
| 全批回滚 | 单批提交，`git revert` 即可；无数据迁移、无 schema 变更 |

---

## 7. 产物清单

| 文件 | 性质 |
|---|---|
| `backend/agent/agent_feedback_api.go` | 改：新增 2 个隔离变体 |
| `internal/handlers/web_handler.go` | 改：feedback 读路径接线（**不跑 gofmt -w**，见 MEMORY） |
| `backend/data/fund_data_api.go` | 改：2 个方法加 userID 参数 |
| `backend/data/settings_api.go` | 改：Save 前回填 CreatedAt/DeletedAt |
| `backend/models/models.go` | 改：OldSettings 补 UserID |
| `main.go` | 改：updateMultipleModel 加 user_id=0 过滤 |
| `app.go` | 改：桌面端调用点传 0 |
| `backend/agent/agent_feedback_api_026_test.go` | 新增：F1 单测 |
| `backend/data/fund_user_scope_026_test.go` | 新增：F2 单测 |
| `backend/data/ai_config_createdat_026_test.go` | 新增：F4 单测 |
| `backend/data/isolation_026_test.go` | 新增：F3/F5/F6 静态守卫 |
| `.devflow/026-.../guard.py` | 新增：静态守卫脚本 |
| `.devflow/026-.../negative_check.py` | 新增：负向验证脚本 |
| `.devflow/026-.../live_check.py` | 新增：实机 API 验证 |
