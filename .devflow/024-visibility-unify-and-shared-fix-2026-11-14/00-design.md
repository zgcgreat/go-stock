# 024 设计：可见性口径统一 + 共享型数据定性纠正

> 批次目录：`.devflow/024-visibility-unify-and-shared-fix-2026-11-14/`
> 前序批次：023 `97f9934`（隔离越权修复 + 共享副本收敛）
> 状态备份：`.devflow/state.024-backup.json`

---

## 0. 结论先行

023 把「读路径越权」修干净了，但**审计没有覆盖到「口径分裂」这一层**。本批次的研究结论是：

> **同一张表 `prompt_templates` 在同一个库里同时存在 5 套不同的可见性谓词；同一张表 `custom_strategies` 存在「读公共、写私有、删无校验」三重分裂。后者中的「写私有」是 023 亲手引入的回归。**

本批次做 5 件事：把可见性谓词收敛成**一处定义**，把回测的模板引用从**全表读**改成**按可见性解析**，把 `custom_strategies` 拉回**共享型只存一份**，把模板反查**加上用户维度**，把一处**重复实现**合并。

---

## 1. 触发背景（全部为实测，非推断）

### 1.1 `prompt_templates` 的 5 套可见性谓词

| # | 位置 | 谓词 | 可达性 | 与 Resolve 一致 |
|---|---|---|---|---|
| P1 | `internal/handlers/prompt_handler.go:36` | `user_id = ? OR is_public = true` | **Web 列表唯一入口**（7 个前端消费方） | ✗ 缺 `user_id = 0` |
| P2 | `backend/data/prompt_template_api.go:22-31` `GetPromptTemplates` | `ApplyUserFilter` → `user_id = ?` | 仅桌面（`app.go:2420`） | ✗ |
| P3 | `backend/data/prompt_template_api.go:44` `GetPromptTemplateList` | `ApplyUserFilter` | 仅桌面（`app_common.go:654`） | ✗ |
| P4 | `backend/data/prompt_template_api.go:211` `ResolvePromptTemplateForUser` | 私有 → `user_id=0` → `is_public` | 运行时（023 新增） | **基准** |
| P5 | `backend/agent/cron_task_guard.go:169` | `UserID==uid \|\| UserID==0 \|\| IsPublic` | 定时任务守卫 | ✓ |
| P6 | `backend/agent/prompt_backtest_api.go:129,136` | `Where("id IN ?")` **全表** | **Web 端点**（管理员） | ✗ **越权** |
| P7 | `backend/agent/prompt_backtest_engine.go:346` | `Where("id IN ?")` **全表** | 回测引擎执行 | ✗ **越权** |
| P8 | `backend/agent/template_backtest.go:100` | `Find(&items)` **全表** + 5min 缓存 | 模板名反查 / 归因 | ✗ **越权** |

**实测口径差**（本库 `data/stock.db`）：

```
prompt_templates 总行数: 19
按 user_id:      {1: 19}
按 (user_id, is_public): {(1, 0): 19}
user_id = 0 的平台预置: 0 行
is_public = 1 的行:     0 行
```

即：本库当前**只有 uid=1（admin）的 19 个私有模板**，没有任何 `user_id=0` 行，也没有任何 `is_public=1` 行。

这导致两件事：

1. **当前数据形态掩盖了口径分裂** —— P1 与 P4 在本库恰好等价（因为 `user_id=0` 与 `is_public=1` 都是 0 行）。**一旦出现平台预置行（`user_id=0`），P1 立刻比 P4 窄**：`Resolve` 能读到、P1 列表读不到 → 用户「详情能打开、列表里选不到」。
2. **P6/P7/P8 是与数据形态无关的真越权** —— 只要库里有第二个用户的私有模板，即可被引用。

### 1.2 `custom_strategies`：读公共、写私有、删无校验

| 路径 | 现状 | 位置 |
|---|---|---|
| 读（全部） | **不过滤** —— 所有用户可见 | `backend/data/custom_strategy_api.go:18`（List）、`:57`（GetAll） |
| 读（Web handler） | 注释明写 `_ = userID // CustomStrategy 目前为公共数据，不做用户隔离` | `internal/handlers/web_handler.go:2004` |
| 写（Web handler） | `strategy.UserID = userID` → **落私有** | `internal/handlers/web_handler.go:2018` |
| 写（Agent 新工具） | `UserID: agentUserID(ctx)` → **落私有**（023 F8 引入） | `backend/agent/tools/data_tools_wrapper.go:7868` |
| 写（Agent 旧工具） | **不注入** → 落 `user_id=0`（共享） | `backend/data/tool_custom_strategy.go:83` |
| 删 | **无归属校验** —— 任何人可删任意行 | `backend/data/custom_strategy_api.go:94-104` |

**关键矛盾**：`023` 把 Agent 新工具的 `UserID` 注入当成「修 bug」来做，注释写的是
「原实现漏了 UserID，Agent 保存的自定义策略全部落到 user_id=0（全局）」。
但 `user_id=0` 恰恰是**共享型的正确落库值**（022 铁律：所有用户都能看到的数据只存一份）。
真实 bug 不是「漏了归属注入」，而是**读路径不隔离**。023 的修复把「写私有」补上了，却没动读路径 →
**写私有 + 读共享 = 每次保存产生一份副本，且副本对所有用户可见**（L-29 同型问题）。

同时新旧两个 Agent 工具实现现在**行为不一致**：一个落私有、一个落共享。

**实测**：`custom_strategies` 当前 0 行（`user_id` 列存在，无数据）→ 存量无副本，但写路径随时会制造。

### 1.3 `applySignalUserFilter` 重复实现

`backend/data/signal_record_api.go:171` 与 `backend/data/user_filter.go:36` 的 `ApplyUserFilter`
语义完全一致（`userID > 0` 时 `user_id = ?`，否则不过滤），注释里也互相引用。
违反 MEMORY.md「全仓唯一过滤助手」约定 → 本批次收敛。

---

## 2. 范围

| ID | 优先级 | 范围 | 涉及文件 |
|---|---|---|---|
| **F1** | P0 | `prompt_templates` 可见性谓词**收敛到一处定义**并统一 P1/P2/P3/P5 | `backend/data/prompt_template_api.go`（新增 helper）、`internal/handlers/prompt_handler.go` |
| **F2** | P0 | 回测模板引用从**全表读**改为**按可见性解析**；解析不到即拒绝（创建时 + 引擎执行时二次校验） | `backend/agent/prompt_backtest_api.go`、`backend/agent/prompt_backtest_engine.go` |
| **F3** | P0 | `custom_strategies` 拉回**共享型只存一份**：写路径落 `user_id=0`、删除加归属校验、新旧 Agent 工具统一、存量收敛 | `backend/data/custom_strategy_api.go`、`internal/handlers/web_handler.go`、`backend/agent/tools/data_tools_wrapper.go`、`backend/data/tool_custom_strategy.go`、迁移 |
| **F4** | 中 | `matchPromptTemplateID` 全表反查 → **加用户维度**（反查范围 = 用户可见集合；缓存按 userID 分桶） | `backend/agent/template_backtest.go`、`backend/agent/recommend_backtest.go` |
| **F5** | 低 | `applySignalUserFilter` → 收敛到 `ApplyUserFilter` | `backend/data/signal_record_api.go` |

### 明确不做

- ❌ 重构 `is_public` 字段语义（保持「发布者主动公开自己的模板」这一现义）
- ❌ `signal_record` 拆「信号事实 vs 用户可见性」（需单列批次，涉及表结构）
- ❌ `chat_memory` 71 行 NULL 的归属认领（需单列批次）
- ❌ `cron_task id=1` 的 `aiConfigId=173` 悬空引用（**更早的历史欠账**，非本批范围）
- ❌ 前端 `modelLabelForConfig` ReferenceError（属 014 组件级欠账）
- ❌ `prompt_templates` 表结构变更（不新增列、不改列语义）

---

## 3. 关键设计决策

### D1：可见性谓词单一定义

新增 **唯一** 的可见性谓词：

```go
// ApplyPromptTemplateVisibility 提示词模板的可见性谓词（024 批次 F1）。
// 语义：自己的 + 平台预置(user_id=0) + 别人主动公开的(is_public=true)。
// userID=0（桌面端单用户）→ 不过滤，沿用桌面语义。
func ApplyPromptTemplateVisibility(q *gorm.DB, userID uint) *gorm.DB {
    if userID == 0 {
        return q
    }
    return q.Where("(user_id = ? OR user_id = 0 OR is_public = ?)", userID, userID, true)
}
```

**为什么 `user_id = 0` 与 `is_public = true` 是两个独立分支**（这是 023 遗留里最模糊的一点）：

- `user_id = 0` = **平台预置**：实例级共享一份，物理只存一份，无人可改；
- `is_public = true` = **发布者主动公开自己的私有模板**：物理仍是发布者那一份，**发布者保留写权限**，别人只读。

两者都是「共享可见」，但**写权限归属不同**。压成一维会丢掉写权限信息 —— 所以谓词保留两个分支，而**写路径**单独按「私有优先 → 平台预置回落」处理。

### D2：回测引用「解析不到 = 拒绝」，不是「读到了就用」

F2 的关键取舍：**不回退到全表**。

客户端传来的 `templateIds` 必须逐个通过可见性解析；**任何解析不到的 ID 都直接拒绝整个请求**，并返回「模板不存在或无权访问」。
理由：静默跳过会让用户以为对比了 3 个模板、实际只跑了 1 个 —— **假成功比失败更危险**（L-25）。

引擎侧保留**二次校验**：存量任务（023 之前创建的、已引用他人模板）在执行时必须重新解析，
解析不到 → 任务标记失败并写明原因，**不得**用旧的全表读兜底。

### D3：`custom_strategies` 定性为**共享型**，撤销 023 的归属注入

判定依据链（每一步都可证伪）：

1. 读路径 `GetCustomStrategyList` / `GetAllCustomStrategies` **无 `user_id` 条件** → 所有用户可见；
2. Web handler 注释明写「CustomStrategy 目前为公共数据，不做用户隔离」；
3. 022 铁律（用户明确下达）：**所有用户都能看到的数据只存一份**；
4. ⇒ 它是共享型数据，正确落库值是 `user_id = 0`，**物理只存一份**。

因此 F3 要做的是：

- 写路径（Web handler + 两个 Agent 工具）**一律落 `user_id = 0`**；
- **撤销 023 在 `data_tools_wrapper.go` 注入的 `UserID: agentUserID(ctx)`**，并把注释改写为
  「本表是共享型数据，正确落库值是 `user_id=0`；注入用户 ID 会制造副本」——
  **保留字段名不删代码路径**，改为显式传 `UserID: 0` 并说明理由，避免下一个批次再「顺手补上」；
- 删除：`DELETE /custom-strategies/:id` 已在 `strategyAdmin` 分组（`AdminRequired`），
  data 层补「仅可删除共享行（`user_id = 0`）」的显式校验，防止未来出现私有行后被误删；
- 存量收敛：把 `user_id > 0` 的行归并到 `user_id = 0`（同 `name + query` 去重，保留一份），
  并**重写引用**（若 `custom_strategies` 被别处按 ID 引用）。

> **如果产品意图其实是「策略应私有」**，那要改的是**读路径**（Web 用户看不到别人的策略），
> 那是产品行为变更，必须单列批次并同步前端。本批次按**现有读路径定义的数据性质**对齐写路径，不擅自改产品语义。

### D4：反查必须加用户维度（既是越权也是功能性 bug）

`matchPromptTemplateID` 按「系统提示词内容前缀匹配」在**全表**里找模板 ID。它有两个问题：

1. **越权**：可反查到他人私有模板的 ID；
2. **功能性 bug（更隐蔽）**：若用户 A 与用户 B 有**内容相同**的模板，遍历顺序决定命中谁 →
   A 的回测行可能被归因到 **B 的模板 ID**。而 023 刚给统计查询加了 `user_id = ?` 过滤 →
   **A 自己的回测统计会凭空消失**（归因到了 B 的模板，被 user_id 过滤掉）。

F4 的做法：反查范围 = 用户可见集合（与 D1 谓词一致），缓存按 `userID` 分桶（键含 userID）。

### D5：`applySignalUserFilter` 直接删除，统一用 `ApplyUserFilter`

两者语义完全一致（`userID > 0` → `user_id = ?`；否则不过滤），保留两份只会漂移。
`ApplyUserFilter` 是 MEMORY.md 约定的**全仓唯一过滤助手**。

---

## 4. 不变量

- **I1**：`prompt_templates` 的可见性谓词在全仓**只有一处定义**（`ApplyPromptTemplateVisibility`），
  P1/P2/P3/P4/P5 全部由它派生；P4 的三级解析与 P5 的归属校验必须与它**语义等价**。
- **I2**：任何把**客户端提供的模板 ID** 直接用于取**内容**的读取，必须经过可见性解析
  （`ResolvePromptTemplateForUser` 或统一谓词）。
  允许两类例外，二者都**不取内容**、只做判定：
  ① 「取行 + 判归属」的守卫模式（如 `cron_task_guard.checkPromptTemplateOwnership`）；
  ② 写路径的按 ID 取行（如 `AddPrompt` 的归属校验）。
  **禁止**的是「按 ID 直取内容/名称而不做归属判定」。
  > 实现期修正：本条初稿写成「全仓不得出现裸 `Where("id = ?")` 读取」，
  > 过于绝对 —— 守卫与写路径的按 ID 取行是合法且必要的。已按上述收敛。
- **I3**：共享型数据（`custom_strategies`）的写路径**必须落 `user_id = 0`**，
  且同一逻辑内容**只存一份**（不产生副本）。
- **I4**：桌面端（`userID = 0`）行为**完全不变** —— 所有新增过滤在 `userID == 0` 时不生效。
- **I5**：任何**带用户维度的缓存**，键必须包含 userID（023 的 `promptTemplateCache` 已升维，
  本批次的 `promptTemplateListCache` 同步升维）。
- **I6**：归属字段必须 `json:"-" form:"-"`，防客户端伪造。

---

## 5. 验证计划

| 层次 | 手段 | 通过标准 |
|---|---|---|
| 静态 | `guard.py`（剥注释后按语义结构判定） | 全部 PASS |
| 负向 | `negative_check.py`（人为破坏必须 FAIL，含「破坏确实改变了文件」双层兜底） | 全部真实 FAIL；还原后守卫全绿 |
| 单元 | 新增 Go 测试（独立临时库，绝不连生产库） | 全 PASS + **负向验证**（人为破坏必须 FAIL） |
| 实机 | 双用户（admin + 新用户）HTTP 矩阵 | 全 PASS |
| UI | Playwright 实拍 + pageerror 计数 | 截图证据 + 023 引入的 pageerror 保持 0 |
| 回归 | `go build ./backend/... ./internal/... ./web/` + `go build .`（桌面根包） | exit 0 |
| 存量 | 迁移前后行数/归属分布对比 + **二次运行幂等** | 副本数 0，二次运行「收敛 0 行」 |

---

## 6. 风险与回滚

| 风险 | 缓解 |
|---|---|
| 统一谓词后 Web 用户可见模板变多（多出 `user_id=0` 行） | 这是修正而非放宽；`user_id=0` 本就是平台预置语义 |
| `custom_strategies` 写路径改回共享后，多个用户互相覆盖 | 已是现状（读路径本就全开）；写路径幂等化（同名不新建副本） |
| F4 缓存升维涉及既有缓存结构 | 键类型改为结构体，失效逻辑同步改；`InvalidateAll` 覆盖全量 |
| 迁移误删用户数据 | 收敛只在「`name + query` 逐字符相同」时去重；不同内容的行全部保留（仅改归属） |

---

## 7. 与既有批次的关系

- **承接 022**：022 确立了「共享只存一份」的判据与铁律，本批次把它应用到 `custom_strategies`，
  并修正 023 对该表的误判（D3）。
- **承接 023**：023 确立了 `Resolve` 三级解析与缓存 userID 维度，本批次的 D1/F4 与之同构；
  023 遗留清单里「`prompt_templates` 的 `is_public` 与 `user_id=0` 双轨统一」即本批次 F1。
- **不动**：桌面端（`app.go` / `app_common.go` 的 Wails 绑定）行为不变，仅共享同一份 data 层实现。
