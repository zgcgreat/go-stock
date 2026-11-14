# 026 — 隔离结构脆弱点收口 + 功能断裂修复（归档）

> 批次目录：`.devflow/026-isolation-fragile-close-2026-11-14/`
> 前置批次：025 全表隔离审计（19 张带 `user_id` 的表）→ 提交 `4256577`
> 模式：Strict｜Phase 0/1 跳过（brownfield + 需求由 025 审计结论直接给出）

---

## 1. 本批目标

025 归档把 4 项标为「结构脆弱类（当前不越权但迟早出事）」遗留。本批对每项**实测复核**（不凭 025 的描述直接动手），
复核过程中新发现 2 项：

| ID | 问题 | 级别 | 状态 |
|---|---|---|---|
| F1 | `agent_feedback` Web 读路径**硬编码空值** → 提交反馈是假成功 | **P0 功能断裂** | 已修 |
| F2 | `followed_fund` data 层读路径无 userID（公开 API，未来调用点会泄露） | P1 结构脆弱 | 已修 |
| F3 | `models.OldSettings` 缺 `UserID` 字段（同表结构不对齐） | P2 结构脆弱 | 已修 |
| F4 | `ai_config` `Save(cfg)` 全列覆盖 → 实测抹零 `created_at` | P2 隐式依赖 | 已修 |
| F5 | `updateMultipleModel` 读 settings/ai_config 不带 `user_id` → 潜在密钥提升为全局共享 | **P1 潜在越权** | 已修 |
| F6 | Web handler 的 feedback 读路径接线（F1 的 handler 侧） | — | 已修 |

---

## 2. 核心发现

### F1 —— 反馈读路径断裂，且修错方向会直接泄露

- 写路径一直正常：`web_handler.go:2710` `SubmitFeedbackByUser(&fb, userID)` → 服务端注入归属。
- 读路径是**硬编码空值**：`GetAgentFeedbackStats` / `ListAgentFeedbackPaged` 直接返回 0/空列表，
  注释写「agent 反馈未落库」—— **与事实矛盾**。
- 前端 `wails-bridge.js` 4 个 API + `user-profile.vue` 消费方**齐备** → 只差后端接线。
- 库中 `agent_feedback` **0 行** → Web 端从未有人提交过反馈（功能从未被真正用过）。

**双重缺陷**：① 用户提交反馈后页面永远显示 0 条（假成功）；
② 图省事直接接桌面端全表版 `ListFeedback`/`FeedbackStats` → **泄露全体用户的 question/response 原文**。

修法：新增 `ListFeedbackForUser` / `FeedbackStatsForUser`（userID>0 加 `user_id` 条件，==0 不过滤），
Web handler 改接这两个；桌面端全表版**保留**（`app.go:4245/4250` 的 Wails 绑定依赖，签名不可变）。

### F4 —— 「没炸」不等于「对」

实测（独立临时库 + 真实 GORM）：

```
保存前 created_at = 2025-03-04 05:06:07 +0000 UTC
保存后 created_at = 0001-01-01 00:00:00 +0000 UTC   ← 被抹零
```

成因：GORM `Save` 对已有主键行执行全列 UPDATE，请求体反序列化出的 `cfg.CreatedAt` 是零值。
**当前之所以没暴露**：脱敏投影的公开字段白名单 `publicAIConfigFields` 恰好含 `"CreatedAt"`
（`user_filter.go:190`）→ 前端拿到的 config 带 createdAt → 整体回传 → 后端拿到非零值。
即**正确性依赖「脱敏白名单里恰好留着一个时间戳字段」**——一旦有人从白名单删掉它（脱敏视角完全合理的改动），
所有 Web 用户的 AI 配置创建时间会集体归零。

修法：`Save` 前从库中旧行回填 `cfg.CreatedAt` / `cfg.DeletedAt` → 正确性不再依赖前端回传什么。
（保留 `Save` 全列覆盖是有意设计：用户需要能清空某字段，`Updates` 会跳过零值。）

### F5 —— 一个被注释掉的函数，藏着密钥提升路径

```go
db.Dao.Model(oldSettings).First(oldSettings)   // 无 user_id 条件
...
aiConfig.ApiKey = oldSettings.OpenAiApiKey       // 复制到 user_id=0 的全局行
```

`settings` 表是多用户的（实测 `user_id` = 0/1/2/5 四行），`First()` 按主键升序取首行 → **不保证是 user_id=0 那行**。
若首行是某 Web 用户的私有行且 `ai_config` 当时为空 → 桌面端启动会把**该用户的 OpenAI 密钥**复制成一条
`user_id=0` 的**全局共享** ai_config → 之后**所有用户**的 AI 请求都回落到它 → 一个用户的密钥被全体间接使用。

当前**双重侥幸**不可达：调用点 `main.go:339` 是 `//updateMultipleModel()`（已注释）；且 `ai_config` 现有 21 行（非空）。

修法：函数体两处 `First` 都加 `Where("user_id = ?", 0)`；调用点保持注释并写明「为何保持注释」。

### F3 —— 复核推翻了 025 的定性

025 描述「`OldSettings` 当前只读迁移用」。实测复核发现：

- `data.Settings` **没有** `OpenAiApiKey` / `OpenAiBaseUrl` 字段 —— 只有 `OpenAiEnable`。
  → 旧版 OpenAI 密钥列**只有 `OldSettings` 映射**（密钥后来迁到 `ai_config` 表，`Settings` 不再承载）。
- 因此 `OldSettings` **不是死模型**，而是「旧版 OpenAI 列的唯一读取模型」。
- 但它**确实缺 `UserID` 字段** → 与 `settings` 表结构不对齐，误用会留 NULL 无主行。补齐是对的。

---

## 3. 改动清单

| 文件 | 改动 |
|---|---|
| `backend/agent/agent_feedback_api.go` | 新增 `ListFeedbackForUser` / `FeedbackStatsForUser`（+ `gorm.io/gorm` import） |
| `internal/handlers/web_handler.go` | 2 个 feedback 读 handler 从硬编码空值改为接隔离变体（**未跑 gofmt -w**，见 MEMORY） |
| `backend/data/fund_data_api.go` | 新增 `applyFollowedFundUserScope` 助手；`GetFollowedFund` / `GetFollowedFundPaged` 加 `userID` 参数，4 处查询全部经助手 |
| `backend/data/settings_api.go` | `Save(cfg)` 前从旧行回填 `CreatedAt` / `DeletedAt` |
| `backend/models/models.go` | `OldSettings` 补 `UserID` 字段 + 「禁止用于写入」警示 |
| `main.go` | `updateMultipleModel` 两处 `First` 加 `user_id=0` 过滤；调用点注释写明保持原因 |
| `app.go` | 桌面端两处调用传 `0`（Wails 对外签名不变） |
| `backend/agent/agent_feedback_api_026_test.go` | 新增：F1 行为级 5 例 |
| `backend/data/fund_user_scope_026_test.go` | 新增：F2 行为级 + 结构级 3 例 |
| `backend/data/isolation_026_test.go` | 新增：F3/F4/F5/F6 共 8 例 |

**未改动**：任何前端文件、任何共享型表（`custom_strategies`/`skills`/`mcp_servers`）、任何迁移逻辑。

---

## 4. 验证结果

| 验证 | 结果 | 说明 |
|---|---|---|
| `go build ./...` | ✅ 通过 | 根包需 Wails toolchain，本次未触发 |
| `go vet`（4 包） | ✅ 通过 | 无告警 |
| Go 单测 | ✅ **16/16** | 独立临时库（`t.TempDir()`），绝不连生产库 |
| 负向验证 | ✅ **11/11 真实变红** | 破坏 → 守卫变红；含基线前置检查（基线红则直接判失败） |
| 实机 API | ✅ **20/20** | Alice/Bob 双用户真实 HTTP；含「Bob 列表不含 Alice 原文」跨用户断言 |
| Playwright UI | ✅ **5/6** | 唯一失败是既有欠账 `modelLabelForConfig`（023 已记录，本批未碰前端 → 非本批引入） |
| 桌面端行为 | ✅ 零改变 | `userID=0` 分支保持不过滤；Wails 对外签名未变 |
| 数据迁移 | 不需要 | 本批无存量数据重分布 |
| 测试数据清理 | ✅ 已清净 | `u026%` 用户 0 行；孤儿 feedback 0 行 |
| 服务状态 | ✅ 已停 | 日志 panic/fatal 计数 **0** |

### UI 证据（截图 `C:/tmp/026-ui-user-profile.png`）

「我的画像」页在改前**恒为空**（后端硬编码），改后真实渲染：

- 统计卡：总反馈 **3** / 有用 **2** / 没用 **1** / 采纳率 **66.7%**
- 「最近反馈记录」表格 3 行，含时间、评价（👍/👎）、分类、问题原文、原因

### 负向用例清单（11 例，全部真实变红）

| # | 破坏内容 | 变红的守卫 |
|---|---|---|
| N1 | `followed_fund` 查询不再经助手包裹 | data/基金用户隔离守卫 |
| N2 | 助手去掉 `userID>0` 判定 | data/基金用户隔离守卫 |
| N3 | 助手把 userID 换成写死值 | data/基金用户隔离守卫 |
| N4 | `OldSettings` 去掉 UserID 字段 | data/隔离守卫 |
| N5 | `OldSettings` 去掉禁写警示 | data/隔离守卫 |
| N6 | `ai_config` 保存不再回填 CreatedAt | data/隔离守卫 |
| N7 | 桌面迁移读 settings 不再按 user_id=0 过滤 | data/隔离守卫 |
| N8 | 桌面迁移读 ai_config 不再按 user_id=0 过滤 | data/隔离守卫 |
| N9 | feedback 统计 handler 改回硬编码空值 | data/隔离守卫 |
| N10 | feedback 列表 handler 改用全表版 | data/隔离守卫 |
| N11 | 反馈读路径去掉 user_id 过滤 | agent/反馈隔离守卫 |

---

## 5. 本批抓出的「脚本/守卫自身」问题（4 类）

1. **N1 锚点缩进不匹配** —— 源码是 `\tquery := applyFollowedFundUserScope(...)`，锚点写成 `\tapplyFollowedFundUserScope(...)`
   → 静默「锚点缺失」。**教训**：负向用例的锚点必须照抄真实源码（含赋值前缀与缩进）。
2. **实机脚本 `r["id"]` 索引错误** —— `sqlite3` 返回的是 tuple，不是 dict。
3. **实机断言忽略软删** —— `AgentFeedback` 内嵌 `gorm.Model` → `Delete` 是**软删**，行仍在表里；
   断言 `COUNT(*) WHERE id=?` 会误判「没删掉」。必须看 `deleted_at IS NULL`（L-30 软删残留陷阱）。
4. **GORM AutoMigrate 同表多模型会互相覆盖结构** —— 测试里同时 `AutoMigrate(&OldSettings{}, &Settings{})`
   会丢掉 `OldSettings` 独有的 `open_ai_api_key` / `tushare_token` 等列（后者的结构接管建表结果）。
   生产库不受影响（历次迁移累积而成），但**测试建表必须只放一个同表模型**。

---

## 6. 遗留（明确不在本批范围）

| 遗留 | 理由 |
|---|---|
| `FloatingAgentAssistant.vue` 的 `modelLabelForConfig` 未定义（UI 验证唯一失败项） | 023 批次已记录的 014 组件级欠账；本批未碰前端文件，修它需重建 dist，属独立批次 |
| `prompt_templates` 的 `is_public` 与 `user_id=0` 语义重构 | 024 遗留，须单列批次（涉及字段语义与产品规则） |
| `chat_memory` 71 行 NULL 归属认领 | 私有对话历史，无法可靠反推归属，需产品决策 |
| `signal_record` 拆「信号事实 vs 用户可见性」 | 024 遗留 |
| `data.Settings` 不映射 `open_ai_api_key` 列 | **有意为之**（密钥已迁到 `ai_config` 表，Settings 不承载凭据）；实测确认一致，非缺陷 |

---

## 7. 提交

精确清单暂存（`git add -- <file>`，禁 `git add -A`）：工作区仍有大量**前批遗留的无关改动**
（`backend/agent/tools/*`、`frontend/src/components/DailyOperationPlan.vue` 等），一律不提交。
