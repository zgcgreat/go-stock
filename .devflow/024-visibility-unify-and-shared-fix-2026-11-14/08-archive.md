# 024 归档：可见性口径统一 + 共享型数据定性纠正

> 批次目录：`.devflow/024-visibility-unify-and-shared-fix-2026-11-14/`
> 前序：023 `97f9934`（隔离越权修复 + 共享副本收敛）
> 状态备份：`.devflow/state.024-backup.json`

---

## 0. 结论先行

023 把「读路径越权」修干净了，但**没有覆盖到「口径分裂」这一层**。024 的研究结论是：

> **同一张表 `prompt_templates` 在同一个库里同时存在 5 套不同的可见性谓词；
> 同一张表 `custom_strategies` 存在「读公共、写私有、删无校验」三重分裂，
> 其中「写私有」是 023 亲手引入的回归。**

本批次把可见性谓词收敛成**一处定义**，把回测的模板引用从**全表读**改成**按可见性解析**，
把 `custom_strategies` 拉回**共享型只存一份**，把模板反查**加上用户维度**，把一处**重复实现**合并。

**额外收获**：修正了 023 引入的**桌面端回归**（`Resolve` 在 `userID=0` 时读不到普通私有模板）。

---

## 1. 触发背景（全部为实测）

### 1.1 `prompt_templates` 的 5 套可见性谓词

| # | 位置 | 谓词 | 可达性 | 与 Resolve 一致 |
|---|---|---|---|---|
| P1 | `internal/handlers/prompt_handler.go:36` | `user_id = ? OR is_public = true` | **Web 列表唯一入口**（7 个前端消费方） | ✗ 缺 `user_id = 0` |
| P2 | `backend/data/prompt_template_api.go` `GetPromptTemplates` | `ApplyUserFilter` | 仅桌面 | ✗ |
| P3 | `backend/data/prompt_template_api.go` `GetPromptTemplateList` | `ApplyUserFilter` | 仅桌面 | ✗ |
| P4 | `backend/data/prompt_template_api.go` `ResolvePromptTemplateForUser` | 私有 → `user_id=0` → `is_public` | 运行时 | **基准** |
| P5 | `backend/agent/cron_task_guard.go` | `UserID==uid \|\| UserID==0 \|\| IsPublic` | 定时任务守卫 | ✓ |
| P6 | `backend/agent/prompt_backtest_api.go` | `Where("id IN ?")` **全表** | **Web 端点** | ✗ **越权** |
| P7 | `backend/agent/prompt_backtest_engine.go` | `Where("id IN ?")` **全表** | 回测引擎 | ✗ **越权** |
| P8 | `backend/agent/template_backtest.go` | `Find(&items)` **全表** + 5min 缓存 | 模板名反查/归因 | ✗ **越权** |

**实测口径差**（本库 `data/stock.db`）：

```
prompt_templates 总行数: 19
按 user_id:            {1: 19}
按 (user_id, is_public): {(1, 0): 19}
user_id = 0 的平台预置:  0 行
is_public = 1 的行:      0 行
```

**当前数据形态掩盖了口径分裂**（P1 与 P4 恰好等价），但：
1. 一旦出现平台预置行（`user_id=0`），P1 立刻比 P4 窄 → 「详情能打开、列表里选不到」；
2. P6/P7/P8 是**与数据形态无关**的真越权。

### 1.2 `custom_strategies`：读公共、写私有、删无校验

| 路径 | 现状 | 位置 |
|---|---|---|
| 读（全部） | **不过滤** —— 所有用户可见 | `backend/data/custom_strategy_api.go` |
| 读（Web handler） | 注释明写 `_ = userID // CustomStrategy 目前为公共数据，不做用户隔离` | `internal/handlers/web_handler.go` |
| 读（路由注释） | 「**公共策略池**：读取全员可见，写入仅管理员」 | `internal/webserver/server.go:495` |
| 写（Web handler） | `strategy.UserID = userID` → **落私有** | `internal/handlers/web_handler.go`（014 批次 T09） |
| 写（Agent 新工具） | `UserID: agentUserID(ctx)` → **落私有** | `backend/agent/tools/data_tools_wrapper.go`（**023 F8 引入**） |
| 写（Agent 旧工具） | **不注入** → 落 `user_id=0`（共享） | `backend/data/tool_custom_strategy.go` |
| 删 | **无归属校验** | `backend/data/custom_strategy_api.go` |

**023 的注释把判断做反了**：

> 「023 批次 F8：必须带上归属用户 —— 原实现漏了 UserID，Agent 保存的自定义策略全部落到 user_id=0（全局）。」

但 `user_id=0` 恰恰是**共享型数据的正确落库值**（022 铁律：所有用户都能看到的数据就只存一份）。
真实 bug 不是「漏了归属注入」，而是**读路径不隔离**。023 在**未判定数据性质**的前提下
把「漏了归属注入」当成 bug 修 → **写私有 + 读共享 = 每次保存产生一份副本，且副本对所有用户可见**（L-29 同型）。

同时新旧两个 Agent 工具实现因此**行为分裂**：一个落私有、一个落共享。

### 1.3 `applySignalUserFilter` 重复实现

`backend/data/signal_record_api.go` 与 `backend/data/user_filter.go` 的 `ApplyUserFilter`
语义完全一致，违反 MEMORY.md「全仓唯一过滤助手」约定。

---

## 2. 落地内容

### F1（P0）可见性谓词单一定义

新增 **`data.ApplyPromptTemplateVisibility(q, userID)`**（全仓唯一定义）：

```go
func ApplyPromptTemplateVisibility(q *gorm.DB, userID uint) *gorm.DB {
	if userID == 0 {
		return q
	}
	return q.Where("(user_id = ? OR user_id = 0 OR is_public = ?)", userID, true)
}
```

配套 `data.PromptTemplateVisibleTo(t, userID)`（逐条判断版，与谓词同语义）。

统一了 P1/P2/P3/P5 四处口径；P4（`Resolve`）的三级解析与之语义等价。

**两个共享分支不可压成一维**：`user_id=0` = 实例级平台预置（无人可改）；
`is_public=true` = 发布者主动公开自己的模板（**发布者保留写权限**）。谓词只管可见性，写权限单独处理。

### F2（P0）回测模板引用按可见性解析

新增 `agent.resolveBacktestTemplates(userID, ids)`：逐 ID 走 `ResolvePromptTemplateForUser`，
**任一解析不到 → 整体拒绝**（不静默跳过 —— 假成功比失败更危险，L-25）。

- 创建侧（`prompt_backtest_api.go`）：替换全表 `Count` 校验 + 全表 `Find` 取名；
- 引擎侧（`prompt_backtest_engine.go`）：存量任务**二次校验**，解析不到 → 任务标记失败。

**顺带修掉既有缺陷**：原 `Count(&cnt) != len(ids)` 在 `templateIds` 含重复 ID 时会误报
「部分提示词模板不存在」（重复 ID 不会让 Count 变多）。

### F3（P0）`custom_strategies` 拉回共享型只存一份

- 新增常量 `data.CustomStrategySharedOwner = 0`；
- 写路径（Web handler + 两个 Agent 工具）**一律落 `user_id = 0`**，忽略调用方传入的 UserID；
  **撤销 023 在 Agent 新工具注入的 `UserID: agentUserID(ctx)`**，并把注释改写为
  「显式写 0 并说明理由，避免下一个批次再顺手补上」；
- 写路径**幂等**：按 `(owner, name)` 查重，同名走更新而非新建副本（L-29）；
- 删除：只允许删除共享行（`user_id = 0`），私有行拒绝；
- 存量迁移 `data.MigrateSharedCustomStrategyData()`：私有行 → 共享行（**保留全部行，不丢数据**），
  仅当 `(name, query, description, sort_order)` **逐字符完全相同**才合并重复；
  桌面 `main.go` 与 Web `internal/migrations/web_migrations.go` **两侧都调用**（共用同一 stock.db）。

> **产品语义备选**：若产品意图其实是「策略应私有」，那要改的是**读路径**（Web 用户看不到别人的策略），
> 属产品行为变更，须单列批次并同步前端。本批次按**现有读路径定义的数据性质**对齐写路径，不擅自改产品语义。

### F4（中）模板反查加用户维度

- `loadPromptTemplatesCached(userID uint)`：缓存键升维为 `map[uint]promptTemplateListCacheEntry`，
  加载走统一可见性谓词；
- `matchPromptTemplateID(systemPrompt, userID)`、`promptTemplateNameMap(userID)`、
  `computeTemplateStats(rows, withCurve, userID)` 全部带用户维度；
- `GetPromptBacktestTaskDetail` 的名称映射也改为 `promptTemplateNameMap(a.userID)`。

**同时修掉功能性 bug**：用户 A 与 B 有内容相同的模板时，全表反查的遍历顺序决定命中谁 →
**A 的回测行被归因到 B 的模板 ID**，而 023 刚给统计查询加了 `user_id` 过滤 →
**A 自己的回测统计凭空消失**。

### F5（低）重复过滤实现收敛

删除 `backend/data/signal_record_api.go` 的 `applySignalUserFilter`，3 处调用点统一到
`backend/data/user_filter.go` 的 `ApplyUserFilter`（全仓唯一过滤助手）。

### 额外：修正 023 引入的桌面端回归

`ResolvePromptTemplateForUser` 在 `userID=0`（桌面语义）时，原实现只查 `user_id=0` 与 `is_public`，
**读不到 uid=1 的 19 个普通私有模板** → 桌面端 Agent 选自己的模板时系统提示词静默变空。
024 补上桌面端分支（按 ID 直取），并同步修正了 023 的单元测试断言
（原断言「桌面端读不到他人私有」把 `userID=0` 误当成「什么都不该读到」）。

---

## 3. 验证

| 层次 | 手段 | 结果 |
|---|---|---|
| 静态守卫 | `guard.py`（剥注释 + 语义锚点 + 提取自检） | **45/45** |
| 负向验证 | `negative_check.py`（35 个破坏用例） | **35/35 真实 FAIL**，还原后全绿 |
| Go 单元 | `backend/data/isolation_024_test.go`（独立临时库） | 6 个测试全 PASS |
| Go 单元 | `backend/agent/template_list_cache_isolation_024_test.go` | 3 个测试全 PASS |
| Go 测试负向 | `negative_go_test.py`（7 个破坏用例） | **7/7 真实 FAIL**，还原后全绿 |
| 实机 API | 双用户（bob 普通 / adm 管理员）+ 三用户模板 | **14/14** |
| 迁移 | 存量私有行归并 + **二次启动幂等** | 「改归属 1 行」→ 二次「改归属 0 行、合并 0 行」 |
| UI | Playwright 实拍 + 网络响应拦截 | **3/3**，pageerror **0** |
| 回归 | `go build ./backend/... ./internal/... ./web/` + `go build .` | exit 0 |
| 静态检查 | `go vet ./backend/... ./internal/...` | 0 问题 |

### 实机 UI 证据

bob（普通用户）的「提示词模板」下拉**正好 2 项**：

```
024-PLATFORM-PRESET (stock)   ← 平台预置可见（F1 修复的核心：024 之前列表看不到它）
024-ALICE-PUBLIC (stock)      ← 他人公开的可见
（无 024-ALICE-PRIVATE）        ← 他人私有不可见
```

浏览器真实接口响应：`["024-PLATFORM-PRESET","024-ALICE-PUBLIC"]`。

---

## 4. 过程中发现的问题（最值钱的一批）

### 4.1 Go 单元测试抓出**守卫查不出的真 bug**

谓词写了 **2 个占位符却传了 3 个参数**（多传一个 `userID`）：

```go
q.Where("(user_id = ? OR user_id = 0 OR is_public = ?)", userID, userID, true)
//                                              ↑ 多余      ↑ is_public 变成 7
```

运行时 SQL 变成 `is_public = 7` → **公开模板对所有用户都不可见**。
而守卫 G01 的文本断言（字符串模式完全正确）**一直是绿的**。
→ 新增 G45 专门校验「`?` 个数 == 参数个数」，并加负向用例 T1。

### 4.2 守卫的「提取失败 → 空串 → 恒真」假 PASS

Agent 工具是通过 `NewDataToolWrapperWithCtx("工具名", ...)` 注册的**匿名函数**，
工具名是**字符串字面量**而非函数名 → `body(src, "SaveCustomStrategy")` 提取必然得到空串，
而「空串不含某模式」**恒真** → G27/G28 双双假 PASS。
→ 新增 `region()`（按字符串锚点定位）+ **G00 提取非空自检**（所有关键提取必须非空）。

### 4.3 三处弱断言（子串包含被更长同前缀串逃逸）

| 断言 | 原写法 | 逃逸方式 | 修正 |
|---|---|---|---|
| G02 | `"return q" in vis` | `return q.Where(...)` 也含该子串 | 正则要求 `return q` 后**直接换行** |
| G26 | `"strategy.UserID = userID" not in f_wh` | `= 999999` 逃逸 | 抓取**实际赋值目标**，要求是共享常量 |
| G44 | 同 G02 | 同上 | 改为覆盖谓词/Resolve/缓存**三条**桌面路径 |

### 4.4 破坏用例本身设计错误（两处）

| 用例 | 问题 | 修正 |
|---|---|---|
| N9 | 正则锚点与实际代码结构不匹配 → 锚点未找到 | 改用**整块文本**抓取再交换 |
| T7 | 破坏只给类型名**加了个注释** → 行为未变 → 测试当然不失败 | 改为读写都指向**固定 0 号桶**（真破坏） |

### 4.5 实机验证脚本自身的两处设计错误

| 问题 | 修正 |
|---|---|
| 把「alice 私有模板」的归属设成了 **bob**，又用 bob 的令牌验证「bob 看不到」→ 自相矛盾 | 引入第三个用户 alice 作为模板属主 |
| `seed_tpl(..., is_public=0)` 应为 `1` | 修正参数 |

### 4.6 一次「守卫守卫自己」的连带修正

023 的 `guard.py` 里 G29 是**文件级断言**（`"UserID:" in src and "ctx.UserID" in src`）。
这类断言在文件结构变化后可能失效。024 未追改历史批次，但本批次的所有断言都改成了
**函数体/区域级** + 提取自检。

---

## 5. 新增教训（`.devflow/memory/LESSONS.md` L-42 ~ L-45）

- **L-42** 提取失败 → 空串 → 断言恒真 = 假 PASS 的另一条路径
- **L-43** 占位符数量与参数数量必须一一对应（静态断言查不出，只有运行测试能抓）
- **L-44** 「漏了归属注入」≠「应该补上归属注入」—— 先判定数据性质再决定写路径
- **L-45** 子串包含断言会被「更长但同前缀的串」逃逸 → 断言要落到**实际赋值/实际取值**上

---

## 6. 遗留（需单列批次）

- `signal_record` 拆「信号事实 vs 用户可见性」
- `chat_memory` 71 行 NULL 的归属认领
- `cron_task id=1` 的 `aiConfigId=173` 悬空引用（**更早的历史欠账**）
- `prompt_templates` 的 `is_public` 与 `user_id=0` 双轨**语义重构**（本批只统一了可见性谓词，未动字段语义）
- `custom_strategies` 若要私有化 → 需同步改读路径 + 前端（产品决策）
- 前端 `FloatingAgentAssistant.vue:708` 的 `modelLabelForConfig` ReferenceError（属 014 组件级欠账）
- `ai-assistant-web/` 独立服务仍在用不过滤的 `GetPromptTemplateByID`（单用户服务，不在范围）

---

## 7. 批次产物

| 文件 | 说明 |
|---|---|
| `00-design.md` | 设计文档（范围 F1~F5、决策 D1~D5、7 条不变量、验证计划） |
| `guard.py` | 静态守卫 45 条断言（含 G00 提取自检、G45 占位符校验） |
| `negative_check.py` | 守卫负向验证 35 个用例 |
| `negative_go_test.py` | Go 测试负向验证 7 个用例 |
| `08-archive.md` | 本文件 |
