# 盲审报告（Blind Review）— go-stock 用户数据隔离

**审查范围**：`a383bd2`（修复前基线）→ HEAD
**审查方式**：仅基于最终代码形态独立排查，不参考 `.devflow/` 下任何开发过程文档
**审查目标**：验证「用户 A 的配置密钥、交易记录、Agent 画像、定时任务、自选股、提示词等，绝不能被用户 B 读到或改到」

---

## 一、结论

**存在 P0/P1 级隔离缺陷。共发现 8 条 P1（跨用户读写）与 2 条 P2（局部瑕疵）。**

修复批次在**配置脱敏层**（`backend/data/user_filter.go` 三分类模型）与**HTTP handler 层**做得相当扎实——我逐条验证了配置读取脱敏、新用户继承策略、「留空=不修改」写策略、管理员提权防护、SSRF 守卫、级联清理等，均未发现可利用缺陷。

但修复**只覆盖了 HTTP handler 这一条入口**。项目实际存在**第二条入口：Agent 工具层**（`backend/agent/tools/data_tools_wrapper.go`）。Web 用户通过 `POST /api/v1/ai/agent-chat` 即可让 LLM 调用这批内置工具，而这些工具中有一批**直接调用未加 user_id 过滤的 data 层函数**，绕过了 handler 层的全部隔离逻辑。**这构成本次修复的最大遗漏，也是最严重的一类缺陷。**

此外还存在两处 HTTP 层的真实隔离缺口（操作计划工具链跨用户读写、交易记录收盘价快照缺条件更新）。

### 缺陷分级汇总

| 编号 | 级别 | 位置 | 一句话 |
|---|---|---|---|
| BLIND-01 | **P1** | `backend/agent/tools/data_tools_wrapper.go:6607,6701` | Agent 工具 `GetTradingRecordList`/`GetTradingRecordStatistics` 读全站交易记录与持仓统计 |
| BLIND-02 | **P1** | `backend/agent/tools/data_tools_wrapper.go:6207` | Agent 工具 `GetStockGroups` 读全站分组与分组内股票 |
| BLIND-03 | **P1** | `backend/agent/tools/data_tools_wrapper.go:2546` | Agent 工具 `GetFollowedStocks` 读全站自选股与成本价/持仓量 |
| BLIND-04 | **P1** | `backend/agent/tools/data_tools_wrapper.go:2050,2089` | Agent 工具 `GetDailyOperationPlanList`/`UpdateDailyOperationPlan` 跨用户**读写**操作计划 |
| BLIND-05 | **P1** | `backend/agent/tools/data_tools_wrapper.go:6797` + `backend/data/prompt_template_api.go:159,167` | Agent 工具 `GetPromptTemplate` 按 ID 读任意用户私有提示词全文 |
| BLIND-06 | **P1** | `backend/agent/user_profile_api.go:197-208` | 画像学习模型设置把全局行（含全部密钥）整行复制给用户 |
| BLIND-07 | **P1** | `backend/services/trading_service.go:583-584` | 交易记录更新二次写入缺 `user_id` 条件，跨用户改写收盘价快照 |
| BLIND-08 | **P1** | `backend/data/okx_signal_trade.go:1505` / `:1529` | `signal_trade_record` 写入恒为 `user_id=0`，读取完全不过滤，全站流水对所有普通用户可见 |
| BLIND-09 | P2 | `backend/agent/user_profile_learner.go:73,131` | 用户画像读取回退到公共目录，跨用户共享画像文本 |
| BLIND-10 | P2 | `backend/data/stock_group_api.go:121` | `GetGroupStockByGroupId` 无 user_id 过滤，可跨用户探测分组归属 |

---

## 二、缺陷清单

### BLIND-01 — Agent 工具读取全站交易记录与持仓统计（P1）

**精确位置**
- `backend/agent/tools/data_tools_wrapper.go:6607` — `GetTradingRecordList` 工具注册
- `backend/agent/tools/data_tools_wrapper.go:6650-6657` — 调用 `data.NewStockDataApi().GetTradingRecordList(...)`，**构造 query 时未设置 `UserID`**
- `backend/agent/tools/data_tools_wrapper.go:6701` — `GetTradingRecordStatistics` 工具注册
- `backend/agent/tools/data_tools_wrapper.go:6705` — 调用 `data.NewStockDataApi().GetTradingRecordStatistics()`，**该函数签名不接收 userID**
- `backend/data/stock_data_api.go:2835-2885` — data 层 `GetTradingRecordList` 的 `q` 构造全程**无 `user_id` 条件**（`awk` 提取整个函数体，`UserID`/`user_id` 匹配数为 0）
- `backend/data/stock_data_api.go:3090-3100` — data 层 `GetTradingRecordStatistics`：`db.Dao.Model(&TradingRecord{}).Order(...).Find(&records)` 无过滤

**问题描述**

Web handler 层是隔离的（`internal/handlers/trade_handler.go:35` → `backend/services/trading_service.go:157`，其中 `if query.UserID > 0 { q = q.Where("user_id = ?", query.UserID) }`）。但 Agent 工具层**直接调用 data 层无过滤版本**，把 service 层的隔离逻辑整个绕开。

`GetTradingRecordStatistics` 更是把全站交易记录读进内存做 FIFO 计算，输出的是**全站账户的持仓成本、持仓市值、总盈亏、收益率**——这不是「记录列表泄露」，而是「整个投资组合的财务视图泄露」。

**可复现攻击路径**

1. 用户 B（普通注册用户）持有效 token，调用 `POST /api/v1/ai/agent-chat`（路由见 `internal/webserver/server.go:122`，挂在 protected 组）。
2. 请求体：`{"question":"帮我看看我的交易日志和持仓盈亏统计","aiConfigId":<B 自己的 AI 配置 ID>,"agentMode":"React"}`。
3. `internal/handlers/ai_handler.go:317` → `agent.ChatWithContext(...)` → `backend/agent/agent_api.go:246` 取 `req.AIConfigID`。
4. `backend/agent/agent.go:883` 把 `tools.GetAllDataTools()` 全部注册进工具集；`backend/agent/tools/tool_groups.go:242-243` 中 `GetTradingRecordList`/`GetTradingRecordStatistics` 属于 `GroupOperations`，问题中「交易日志」「交易记录」「盈亏」「持仓」均命中该组关键词（`tool_groups.go:445-446`）。
5. LLM 调 `GetTradingRecordList` / `GetTradingRecordStatistics` → `data_tools_wrapper.go:6650` / `:6705` → data 层无过滤查询。
6. **B 的回答里出现 A 的全部交易记录（含股票代码、成交价、成交量、盈亏金额）与全站持仓成本/市值/总收益。**

**建议修法**

工具改为 `NewDataToolWrapperWithCtx`，从 `agentUserID(ctx)` 取当前用户 ID，并给 data 层函数补 `userID` 参数：

```go
// data 层签名补 userID
func (receiver StockDataApi) GetTradingRecordList(query TradingRecordListQuery) (...) {
    q := db.Dao.Model(&TradingRecord{})
    if query.UserID > 0 { q = q.Where("user_id = ?", query.UserID) }
    ...
}
func (receiver StockDataApi) GetTradingRecordStatistics(userID uint) (...) {
    q := db.Dao.Model(&TradingRecord{})
    if userID > 0 { q = q.Where("user_id = ?", userID) }
    ...
}
```

```go
// 工具层改用带 ctx 构造器
tools = append(tools, NewDataToolWrapperWithCtx(
    "GetTradingRecordList", "...", params,
    func(ctx context.Context, args string) (string, error) {
        uid := agentUserID(ctx)
        pageData, err := data.NewStockDataApi().GetTradingRecordList(data.TradingRecordListQuery{
            UserID: uid, /* ... */
        })
        ...
    },
))
```

`GetTradingRecordStatistics` 同理。

---

### BLIND-02 — Agent 工具读取全站分组与分组内股票（P1）

**精确位置**
- `backend/agent/tools/data_tools_wrapper.go:6207` — `GetStockGroups` 工具注册
- `backend/agent/tools/data_tools_wrapper.go:6213-6214` — `groupApi.GetGroupList()` + `groupApi.GetAllGroupStocks()`
- `backend/data/stock_group_api.go:64-67` — `GetGroupList()`：`receiver.dao.Order("sort ASC").Find(&groups)`，**无 user_id 条件**
- `backend/data/stock_group_api.go:129-133` — `GetAllGroupStocks()`：`receiver.dao.Preload("GroupInfo").Find(&stockGroup)`，**无 user_id 条件**
- 模型有 UserID 字段：`backend/data/stock_group_api.go:14`（`Group.UserID`）、`:26`（`GroupStock.UserID`）——**字段存在但读路径没用**，属典型「假隔离」

**问题描述**

`stock_groups` 与 `group_stock_info` 两张表都带 `user_id` 列，写路径已用 `ApplyUserFilter` 隔离（`stock_group_api.go:57,73,137`），Web handler 也自建了带过滤的 SQL（`internal/handlers/stock_group_handler.go:33`：`db.Dao.Where("user_id = ?", userID)`）。**但 Agent 工具走的是无过滤的 `GetGroupList()`/`GetAllGroupStocks()`。**

分组名本身是用户自定义的敏感信息（用户可能命名为「我的主仓」「老板看好」「某某计划」），分组内股票代码则直接泄露持仓意向。

**可复现攻击路径**

1. 用户 B 调 `POST /api/v1/ai/agent-chat`，question = 「列出我的股票分组和每个分组里的股票」。
2. 「分组」「股票」命中 `GroupOperations`（`tool_groups.go:246`、`tool_groups.go:347` 组含「关注」「自选」「加入分组」等关键词）。
3. LLM 调 `GetStockGroups` → `data_tools_wrapper.go:6213` → `GetGroupList()` 返回**全站所有用户**的分组（ID + 名称 + 排序），`GetAllGroupStocks()` 返回**全站所有用户**的分组-股票归属关系。
4. **B 得到 A 的完整分组结构：分组 ID、分组名、分组内每一只股票代码。**

**建议修法**

```go
// data 层补 userID 参数
func (receiver StockGroupApi) GetGroupList(userID uint) []Group {
    var groups []Group
    ApplyUserFilter(receiver.dao.Model(&Group{}).Order("sort ASC"), userID).Find(&groups)
    return groups
}
func (receiver StockGroupApi) GetAllGroupStocks(userID uint) []GroupStock {
    var stockGroup []GroupStock
    ApplyUserFilter(receiver.dao.Model(&GroupStock{}).Preload("GroupInfo"), userID).Find(&stockGroup)
    return stockGroup
}
```

工具层改 `NewDataToolWrapperWithCtx` 并传 `agentUserID(ctx)`。

> 注：`CreateStockGroup`（`data_tools_wrapper.go:6257,6265`）虽已改用 `agentUserID(ctx)`，但它内部用 `groupApi.GetGroupList()` 做**「同名分组是否存在」的幂等判断**——修复 `GetGroupList` 签名后此处必须同步改为 `GetGroupList(agentUserID(ctx))`，否则仍会跨用户命中他人同名分组并复用其 GroupID。

---

### BLIND-03 — Agent 工具读取全站自选股、成本价与持仓量（P1）

**精确位置**
- `backend/agent/tools/data_tools_wrapper.go:2546` — `GetFollowedStocks` 工具注册
- `backend/agent/tools/data_tools_wrapper.go:2565` — `GetGroupStockByGroupId(groupId)`（指定 groupId 分支）
- `backend/agent/tools/data_tools_wrapper.go:2567` — `GetFollowedStockByStockCode(gs.StockCode)`，**不传 userID**
- `backend/agent/tools/data_tools_wrapper.go:2578` — `data.NewStockDataApi().GetFollowList(0)`，**userID 硬编码为 0**
- `backend/data/stock_data_api.go:727-742` — `GetFollowList`：`db.Dao.Model(&FollowedStock{}).Order(...).Find(&result)`，**无 user_id 条件**
- `backend/data/stock_data_api.go:857-861` — `GetFollowedStockByStockCode`：`Where("stock_code = ?")` **无 user_id 条件**
- 模型有 UserID：`backend/data/stock_data_api.go:150` — `FollowedStock.UserID`
- 工具分组：`backend/agent/tools/tool_groups.go:28` — `GetFollowedStocks` 属于 **GroupBase**（**常驻注入，任何问题都会带上**）

**问题描述**

这是本次发现中**触发门槛最低**的一条：`GetFollowedStocks` 在 `GroupBase` 组，`MatchedToolGroups` 无条件包含 `GroupBase`（`tool_groups.go:470`），因此该工具对**任何** Agent 问题都可见，无需用户说出关键词。

而 `GetFollowList` 返回的字段包含 `CostPrice`（成本价）与 `Volume`（持仓量）——这是用户**持仓的核心财务数据**。同一张表的其他读路径已用 `ApplyUserFilter` 隔离（`stock_data_api.go:527,538,545,555,577,589,605,626,639,645,654,661,669,686,708,718`），只有这一条漏了。

**可复现攻击路径**

1. 用户 B 调 `POST /api/v1/ai/agent-chat`，question = 「我关注了哪些股票？」（或任意问题，`GetFollowedStocks` 常驻可见）。
2. LLM 调 `GetFollowedStocks`，不传 groupId → 走 `data_tools_wrapper.go:2578` → `GetFollowList(0)`。
3. `stock_data_api.go:732`：`db.Dao.Model(&FollowedStock{}).Order("sort asc,time desc").Find(&result)` → 返回**全站所有用户**的自选股。
4. **B 拿到 A 的自选股列表 + 每只股票的建仓成本价 + 持仓数量。**若 A 在 `groupId>0` 分支，A 的分组内股票明细（`data_tools_wrapper.go:2565-2575`）也会一并泄露。

**建议修法**

```go
// data 层补 userID
func (receiver StockDataApi) GetFollowList(groupId int, userID uint) *[]FollowedStock {
    var result *[]FollowedStock
    q := db.Dao.Model(&FollowedStock{})
    if userID > 0 { q = q.Where("user_id = ?", userID) }
    if groupId == 0 {
        q.Order("sort asc,time desc").Find(&result)
    } else {
        infos := NewStockGroupApi(db.Dao).GetGroupStockByGroupId(groupId, userID)
        codes := ...
        q.Where("stock_code in ?", codes).Order("sort asc,time desc").Find(&result)
    }
    return result
}
func (receiver StockDataApi) GetFollowedStockByStockCode(code string, userID uint) FollowedStock {
    var result FollowedStock
    q := db.Dao.Model(&FollowedStock{}).Where("stock_code = ?", normalizeStockCode(code))
    if userID > 0 { q = q.Where("user_id = ?", userID) }
    q.First(&result)
    return result
}
```

工具层改用 `NewDataToolWrapperWithCtx` + `agentUserID(ctx)`。

---

### BLIND-04 — Agent 工具跨用户读写「每日操作计划」（P1，含写）

**精确位置**
- `backend/agent/tools/data_tools_wrapper.go:2050` — `GetDailyOperationPlanList` 工具注册
- `backend/agent/tools/data_tools_wrapper.go:2079-2080` — `data.BuildPlanQuery(args)` 后调 `GetDailyOperationPlanList(query)`，**未传 userID**
- `backend/data/tool_daily_operation_plan.go:262-278` — `buildPlanQuery` 构造的 query **不含 UserID 字段**
- `backend/data/daily_operation_plan_api.go:18-25` — `GetDailyOperationPlanList(query, userID ...uint)` 用 `firstUserID(userID)` 过滤；**不传则 `firstUserID` 返回 0 → 不过滤**（`daily_operation_plan_api.go:179-184`）
- `backend/agent/tools/data_tools_wrapper.go:2089` — `UpdateDailyOperationPlan` 工具注册
- `backend/agent/tools/data_tools_wrapper.go:2148` — `GetDailyOperationPlanByID(planID)`，**未传 userID**
- `backend/agent/tools/data_tools_wrapper.go:2197` — `SaveDailyOperationPlan(updated)`，**未传 userID**
- `backend/data/daily_operation_plan_api.go:70-80` / `:110-122` — 读写两处都靠 `firstUserID(userID) > 0` 才加条件，不传即不过滤

**问题描述**

这是本次发现中**唯一一条跨用户写**。操作计划里包含用户的**具体操作方案、量化价位、买卖纪律、情景预案**（见 `backend/data/daily_operation_plan_api.go` 的 `Scenarios`/`Discipline`/`OverallJudgment`/`RiskWarning` 字段），是用户最核心的私有策略内容。

对比 HTTP handler 层是**完全正确**的（`internal/handlers/daily_operation_plan_handler.go:26/47/76` 全部传 `userID`）。Agent 工具层完全没传。

**可复现攻击路径**

1. 用户 B 调 `POST /api/v1/ai/agent-chat`，question = 「列出我的每日操作计划」。
2. 「操作计划」「每日计划」命中 `GroupOperations`（`tool_groups.go:447`）。
3. LLM 调 `GetDailyOperationPlanList` → `data_tools_wrapper.go:2080` → `firstUserID(nil)` 返回 0 → 无 `user_id` 条件 → 返回**全站所有用户**的操作计划。
4. **B 读到 A 的完整操作方案：买点/卖点价位、止损位、仓位纪律、风险提示、情景预案。**
5. **写路径（升级为 P1 写）**：B 继续说「把计划 3 的止损价改成 5 元」→ LLM 调 `UpdateDailyOperationPlan(planId=3)` → `data_tools_wrapper.go:2148` `GetDailyOperationPlanByID(3)` 读到 **A 的**计划 → `:2197` `SaveDailyOperationPlan(updated)` 走 `daily_operation_plan_api.go:110-122`，`firstUserID` 为 0 → `updateQ` 只带 `id = ?` → **直接改写 A 的操作计划**。

**建议修法**

data 层已有 `userID ...uint` 变参，工具层只需补传：

```go
tools = append(tools, NewDataToolWrapperWithCtx(
    "GetDailyOperationPlanList", "...", params,
    func(ctx context.Context, args string) (string, error) {
        query := data.BuildPlanQuery(args)
        result, err := data.NewDailyOperationPlanApi().GetDailyOperationPlanList(query, agentUserID(ctx))
        ...
    },
))

tools = append(tools, NewDataToolWrapperWithCtx(
    "UpdateDailyOperationPlan", "...", params,
    func(ctx context.Context, args string) (string, error) {
        uid := agentUserID(ctx)
        existing, err := data.NewDailyOperationPlanApi().GetDailyOperationPlanByID(planID, uid)
        if err != nil || existing.ID == 0 { return "❌ 计划不存在", nil }
        ...
        result := data.NewDailyOperationPlanApi().SaveDailyOperationPlan(updated, uid)
        ...
    },
))
```

`UpdateDailyOperationPlanStatus` / `UpdateDailyOperationPlanAlert`（`data_tools_wrapper.go` 内对应注册点）同改。

---

### BLIND-05 — Agent 工具按 ID 读取任意用户的私有提示词全文（P1）

**精确位置**
- `backend/agent/tools/data_tools_wrapper.go:6783` — `GetPromptTemplate` 工具注册
- `backend/agent/tools/data_tools_wrapper.go:6797` — `data.NewPromptTemplateApi().GetPromptTemplateByID(int(id))`，**无 userID**
- `backend/data/prompt_template_api.go:159-163` — `GetPromptTemplateByID`：`db.Dao.Model(&models.PromptTemplate{}).Where("id=?", id).First(prompt)`（`:161`），**无 user_id 过滤**
- `backend/data/prompt_template_api.go:167-171` — `GetPromptTemplateByIDWithVersion`：同样 `Where("id=?", id).First(prompt)`（`:169`），**无 user_id 过滤**
- 模型有 UserID：`backend/models/models.go:298` — `PromptTemplate.UserID`
- 工具分组：`backend/agent/tools/tool_groups.go:282` — `GetPromptTemplate` 属于 **GroupBase（常驻可见）**
- 缓存放大器：`backend/agent/sysprompt_cache.go:355-383` — `getCachedPromptTemplateWithVersion` 以模板 ID 为键做进程级缓存，**缓存本身也不带用户维度**

**问题描述**

这是**两处独立缺陷的叠加**，且第二条把它升级为 P1：

**入口 A（工具层）**：模型层已有归属校验范式——`AddPrompt`（`prompt_template_api.go:91-135`）与 `DelPrompt`（`:141-156`）都做了 `tmp.UserID != userID` 的归属校验，且 Web handler 层（`internal/handlers/prompt_handler.go:38`）用 `Where("user_id = ? OR is_public = ?", userID, true)` 正确过滤。**唯独读函数 `GetPromptTemplateByID` 与 `GetPromptTemplateByIDWithVersion` 完全没有任何归属判断。**

**入口 B（HTTP 层，更严重）**：`backend/agent/agent_api.go:303` — `sysPrompt, metaSysPromptVersion = getCachedPromptTemplateWithVersion(*sysPromptId)`，而 `sysPromptId` 来自**请求体**，全程无归属校验。Web 端 `POST /api/v1/ai/agent-chat` 的 `sysPromptId` 字段在 `internal/handlers/ai_handler.go:321` 定义、`:403` 透传，**普通用户可直接指定任意模板 ID**，服务端会把他人的私有提示词全文注入自己的系统提示词。

**可复现攻击路径**

1. 用户 A 创建私有提示词模板「我的抄底策略」，模板 ID = 12，`user_id = A`，`is_public = false`。
2. 用户 B 调 `POST /api/v1/ai/agent-chat`：
   ```json
   {"question":"用我的策略分析一下贵州茅台","sysPromptId":12,"aiConfigId":<B 自己的 ID>,"agentMode":"React"}
   ```
3. `internal/handlers/ai_handler.go:403` 透传 `SysPromptID: effectiveSysPromptId` → `backend/agent/agent_api.go:246` `sysPromptId := req.SysPromptID` → `:303` `getCachedPromptTemplateWithVersion(12)` → `prompt_template_api.go:171` `Where("id=?", 12).First(prompt)` → **无 user_id 条件，命中 A 的私有模板**。
4. A 的提示词全文被拼进 B 的系统提示词，B 可通过让模型复述系统提示词来完整获取内容（提示词里常含账号信息、策略细节、甚至用户自己写进去的凭据）。
5. **旁路（工具层）**：B 让 Agent 调 `GetPromptTemplate(id=12)` → `data_tools_wrapper.go:6797` → 同样无过滤，模板全文直接作为工具结果返回给 B。ID 可枚举（`id=1,2,3...`）。

**建议修法**

**入口 A**：`GetPromptTemplateByID` / `GetPromptTemplateByIDWithVersion` 增加 `userID` 参数并做归属判定：

```go
func (t PromptTemplateApi) GetPromptTemplateByID(id int, userID uint) string {
    prompt := &models.PromptTemplate{}
    q := db.Dao.Model(&models.PromptTemplate{}).Where("id=?", id)
    // 私有模板仅本人可读；公开模板任意人可读
    if userID > 0 {
        q = q.Where("user_id = ? OR is_public = ?", userID, true)
    }
    q.First(prompt)
    return prompt.Content
}
```

工具层改 `NewDataToolWrapperWithCtx` + `agentUserID(ctx)`。

**入口 B**：在 `backend/agent/agent_api.go:303` 之前插入归属校验——复用 cron 任务守卫已有的归属判定范式（`backend/agent/cron_task_guard.go` 的 `ValidateCronTaskReferences`：允许本人 + `user_id=0` 全局 + `is_public`）：

```go
} else {
    if req.UserID > 0 && !data.PromptTemplateReadableByUser(*sysPromptId, req.UserID) {
        ch <- &schema.Message{Role: schema.Assistant, Content: "❌ 该提示词模板不存在或不属于当前用户"}
        close(ch)
        return
    }
    sysPrompt, metaSysPromptVersion = getCachedPromptTemplateWithVersion(*sysPromptId)
}
```

**同时**：`getCachedPromptTemplateWithVersion` 的缓存键（`sysprompt_cache.go:377`）应改为 `(userID, id)` 复合，否则修好归属校验后，A 的模板仍可能被 B 命中缓存（缓存是进程级 `map[int]promptTemplateEntry`）。建议缓存键改为按 user 分桶，或在缓存 miss/命中时都做一次归属校验。

---

### BLIND-06 — 画像学习模型设置把全局行（含全部密钥）整行复制给用户（P1）

**精确位置**
- `backend/agent/user_profile_api.go:190-215` — `SetProfileLearnAiConfigIdByUserID`
- `backend/agent/user_profile_api.go:196-208` — 关键缺陷块：
  ```go
  def := data.Settings{}
  if e := db.Dao.Where("user_id = ?", 0).First(&def).Error; e == nil {
      def.ID = 0
      def.UserID = userID
      def.ProfileLearnAiConfigId = aiConfigId
      if e := db.Dao.Create(&def).Error; e != nil {   // ← 整行写入，含全部敏感列
  ```
- 路由：`internal/webserver/server.go:565` — `protected.POST("/user-profile/learn-ai-config", handlers.SetProfileLearnAiConfigIdHandler)`
- handler：`internal/handlers/web_handler.go:2643-2660`
- 对照实现（正确）：`backend/data/settings_api.go:635-651` — `GetSettingConfigByUserID` 用 `CopyPublicSettingValues(settings, defaultSettings)` **只拷公开字段**
- 敏感字段清单：`backend/data/user_filter.go:152-167`（14 项）+ `:390-405`（`sensitiveSettingColumns` 列名映射）

**问题描述**

代码注释自称「对齐 GetSettingConfigByUserID 的复制语义」（`user_profile_api.go:198`），**但实现完全不是**：

- `GetSettingConfigByUserID` 走 `CopyPublicSettingValues`（`user_filter.go:339-357`），该函数**只遍历 `publicSettingFields` 白名单**，14 个敏感字段一律留空。
- `SetProfileLearnAiConfigIdByUserID` 走 `db.Dao.Create(&def)`，`def` 是从全局行 `First` 出来的**完整结构体**，GORM `Create` 会把**所有非零字段**原样写入新行。

因此全局行（`user_id=0`）里的 `tushareToken`、`okxApiKey`、`okxSecretKey`、`okxPassphrase`、`okxLiveApiKey`、`okxLiveSecretKey`、`okxLivePassphrase`、`feishuAppSecret`、`dingRobot`、`feishuRobot`、`feishuSecret`、`iwencaiApiKey`、`emApiKey`、`deepSeekSearchApiKey` 全部被复制进用户自己的行。

**可复现攻击路径**

1. 管理员（`user_id=0` 的全局行持有全部密钥）在设置页填好 Tushare token、OKX 实盘密钥、飞书 App Secret 等并保存。
2. 用户 B（新注册，尚未有 settings 行）调 `POST /api/v1/user-profile/learn-ai-config`，body `{"aiConfigId":1}`。
3. `internal/handlers/web_handler.go:2650` 取 `userID = B` → `user_profile_api.go:191` 查 B 的行 → `ErrRecordNotFound` → 走 `:197-208` 的复制分支 → `Create(&def)` → **B 的行现在持有管理员的全部密钥**。
4. B 之后调 `GET /api/v1/config` → `internal/handlers/setting_handler.go:288` `GetSettingConfigByUserID(B)` → B 命中自己的行 → 返回值经 `ToPublicSettingConfig` 脱敏（密钥不出响应体），**但 B 的行里已经存着这些密钥**。
5. **实际危害**：B 的行带着管理员的 OKX **实盘**密钥，而 `backend/data/okx_client.go:75-95` `okxGetCredentialsForEnv` 读的是全局行（`GetSettingConfig()`，即 `First` 无 user 过滤，取的是库里第一行 settings）——若 B 的行恰好排在前面（`First` 按主键升序，实际是 `user_id=0` 行的 id 更小，通常安全），风险随数据分布而变；但**无论 `First` 取到哪行，`okxGetCredentialsForEnv` 都可能取到 B 复制来的密钥**。更直接的后果是：密钥扩散到每个注册用户的行里，任何一处 SQL 注入/备份泄露/日志打印都会把管理员密钥一并带出。

**建议修法**

改用与 `GetSettingConfigByUserID` 相同的公开字段复制语义：

```go
case errors.Is(err, gorm.ErrRecordNotFound):
    def := data.Settings{}
    if e := db.Dao.Where("user_id = ?", 0).First(&def).Error; e == nil {
        newRow := data.Settings{}
        CopyPublicSettingValues(&newRow, &def)   // 只拷公开字段
        newRow.ID = 0
        newRow.UserID = userID
        newRow.ProfileLearnAiConfigId = aiConfigId
        if e := db.Dao.Create(&newRow).Error; e != nil {
            return fmt.Errorf("初始化用户设置失败: %w", e)
        }
        ...
    }
```

同时 `backend/agent/user_profile_api.go:141` 的 `GetProfileLearnAiConfigId`（桌面语义）与 `:168-186` 的 `SetProfileLearnAiConfigId`（无 user_id 过滤，用 `db.Dao.First(&s)`）也应在 Web 路径上确认未被误用——目前 Web handler 走的是 `ByUserID` 版本（`web_handler.go:2638,2650`），这两处是桌面专用，可不改，但建议加注释固化语义。

---

### BLIND-07 — 交易记录更新二次写入缺 `user_id` 条件（P1）

**精确位置**
- `backend/services/trading_service.go:562-589` — `UpdateTradingRecord`
- `backend/services/trading_service.go:572-579` — 主更新**有**过滤：`q := db.Dao.Model(&data.TradingRecord{}).Where("id = ?", record.ID)` + `if record.UserID > 0 { q = q.Where("user_id = ?", record.UserID) }`
- `backend/services/trading_service.go:583-584` — **缺陷点**：
  ```go
  if err := db.Dao.Model(&data.TradingRecord{}).Where("id = ?", record.ID).
      Update("recorded_close_price", record.RecordedClosePrice).Error; err != nil {
  ```
  **缺 `user_id` 条件**
- 攻击者可控制该字段：`backend/data/stock_data_api.go:193` — `RecordedClosePrice float64 \`json:"recordedClosePrice" gorm:"column:recorded_close_price"\``（**有 json tag，可从请求体直接指定**）
- handler 入口：`internal/handlers/trade_handler.go:97-133`（`record.UserID = getUserID(c)` 覆写，请求体的 userId 无效）
- 路由：`internal/webserver/server.go:168` — `protected.PUT("/trades/:id", handlers.UpdateTradeRecord)`
- 列表盈亏计算使用该字段：`backend/data/stock_data_api.go:193` 注释 + `trading_service.go` 的 profit 计算路径

**问题描述**

这是**典型的「假隔离」**：同一函数内，主更新加了 `user_id` 条件（看起来很严谨），但紧随其后的第二条 `Update` 语句只按 `id` 过滤。注释解释这条语句存在的原因（GORM `Updates(struct)` 忽略零值字段），但**补写时忘了补上过滤条件**。

而且这个字段是攻击者完全可控的：`fillTradingRecordCloseSnapshot`（`trading_service.go:655-670`）只在 `record.RecordedClosePrice <= 0` 时才去拉行情填充，**攻击者在 JSON body 里直接写 `"recordedClosePrice": 99999` 即可绕过填充**，原值直达这条无过滤的 UPDATE。

**可复现攻击路径**

1. 用户 A 有一条交易记录，id = 7，`user_id = A`。
2. 用户 B 调 `PUT /api/v1/trades/7`，body：
   ```json
   {"stockCode":"600519","direction":"买入","price":100,"volume":100,"recordedClosePrice":1}
   ```
3. `internal/handlers/trade_handler.go:117` 绑定 → `:115` `record.ID = 7`、`:116` `record.UserID = B`（服务端注入，防伪造）。
4. `trading_service.go:572-579` 主更新：`WHERE id = 7 AND user_id = B` → **命中 0 行**，但 GORM `Updates` 对 0 行命中**不返回 error**（`.Error` 为 nil），流程继续。
5. `trading_service.go:583-584` 补写：`WHERE id = 7`（**无 user_id**）→ **命中 A 的记录**，把 `recorded_close_price` 改成攻击者指定的值。
6. **A 的交易记录被跨用户篡改**，且列表页的盈亏金额/盈亏率随之被污染（该字段是列表盈亏计算的首选来源，见 `stock_data_api.go:192-193` 注释）。

**建议修法**

```go
if err := db.Dao.Model(&data.TradingRecord{}).
    Where("id = ? AND user_id = ?", record.ID, record.UserID).
    Update("recorded_close_price", record.RecordedClosePrice).Error; err != nil {
```

同时给主更新补 `RowsAffected == 0` 的判定，避免「0 行命中被当成成功」掩盖越权：

```go
res := q.Updates(&record)
if res.Error != nil { ... }
if res.RowsAffected == 0 && record.UserID > 0 {
    return fmt.Errorf("交易记录 %d 不存在或不属于当前用户", record.ID)
}
```

> 附带发现（同一函数的同类模式）：`backend/data/stock_data_api.go:275` 的异步回写 `Where("id = ? AND (recorded_close_price IS NULL OR recorded_close_price = 0)", bf.id)` 同样只有 `id` 条件，但它由服务端内部的 FIFO 计算驱动、`bf.id` 来自本用户已过滤的记录集，暂不构成跨用户写；建议一并补 `user_id` 条件作为纵深防御。

---

### BLIND-08 — `signal_trade_record` 写入恒为 `user_id=0`、读取完全不过滤（P1）

**精确位置**
- 模型已加 UserID 字段：`backend/models/signal_trade_record.go:17` — `UserID uint \`json:"-" gorm:"column:user_id;index"\``（**字段存在、归属不外泄，设计是对的**）
- **写路径从未赋值**：
  - `backend/data/okx_signal_trade.go:1505-1510` — `okxSaveSignalTradeRecord(rec)`：`db.Dao.Create(&rec)`，**`rec.UserID` 从未被赋值**
  - 构造点 `backend/data/okx_signal_trade.go:466-483`（开仓）、`:936-955`（反向平仓）、`:1384-1403`（满仓换仓平仓）、`backend/data/okx_tpsl_monitor.go:362-370`（止盈止损平仓）——**四处均未设置 `UserID`**
  - 结论：**所有信号交易流水的 `user_id` 恒为 0**
- **读路径完全不过滤**：`backend/data/okx_signal_trade.go:1529` — `dbQuery := db.Dao.Model(&models.SignalTradeRecord{})`，后续只加 keyword/status/env/时间条件，**无 user_id**
- **查询模型无用户维度**：`backend/models/signal_trade_record.go:59-66` — `SignalTradeQuery` 结构体**没有 UserID 字段**，从设计上就没预留过滤入口
- handler：`internal/handlers/okx_handler.go:289-298` — `GetSignalTradePageHandler`；`:337-347` — `parseSignalTradeQuery` 也无用户维度
- 路由：`internal/webserver/server.go:184` — `protected.GET("/signals/trades", handlers.GetSignalTradePageHandler)`（**普通用户可访问**）
- 清空路由已正确收口：`internal/webserver/server.go:203` — `globalAdmin.DELETE("/signals/trades", ...)`（挂在 `middleware.AdminRequired()` 组内）
- 对照：`signal_record`（信号流水，非交易流水）已正确隔离：`backend/data/signal_record_api.go:190` — `applySignalUserFilter(dbQuery, userID)`

**问题描述**

修复批次给 `SignalTradeRecord` 加了 `UserID` 字段（`models/signal_trade_record.go:19` 注释写着「Web 端由服务端按登录用户注入」），**但没有任何一处真正注入过**。字段是空的、查询模型没有过滤入口——**「假隔离」的教科书案例**：schema 上看着隔离了，行为上完全没隔离。

同时 `ClearSignalTradeRecords`（`okx_signal_trade.go:1569-1577`）用 `AllowGlobalUpdate: true` 全表删，路由已收口到 `globalAdmin`（这一点是对的），但普通用户仍能通过 `GET /signals/trades` 看到全站所有用户的 OKX 自动交易流水。

**可复现攻击路径**

1. 用户 A 的信号面板上报信号 → `internal/handlers/signal_handler.go:34` `SaveSignalRecords(items, getUserID(c))`（**这一步是按用户隔离的**，`signal_record_api.go:73-75` 强制 `items[i].UserID = userID`）→ `:40` `DispatchOKXSignalTrades(news)`。
2. `backend/data/okx_signal_trade.go:358` → `okxSignalTradeOne` → `:466` 构造 `rec`（**无 UserID**）→ `:1508` `Create(&rec)` → 落库 `user_id = 0`。
3. 用户 B 调 `GET /api/v1/signals/trades?page=1&pageSize=50`（`internal/webserver/server.go:184`，protected 组，无需管理员）。
4. `internal/handlers/okx_handler.go:290` → `data/okx_signal_trade.go:1529` `dbQuery := db.Dao.Model(&models.SignalTradeRecord{})` **无 user_id 条件** → `:1550` `Find(&list)` 返回**全站所有用户的流水**。
5. **B 看到 A 的 OKX 自动交易流水：合约代码、方向、下单价格、数量、金额、OKX 订单号（`OrdId`）、实盘/模拟盘标识、失败原因。**`OrdId` + 实盘标识的组合可直接用于关联订单查询。

**建议修法**

三处齐改：

1. **写入注入 userID**：`okxSaveSignalTradeRecord` 改为接收 userID 并赋值；上游 `DispatchOKXSignalTrades(news)` 的 `news` 已带 `models.SignalRecord.UserID`（`signal_record.go:18`），可从 `r.UserID` 透传：
   ```go
   func DispatchOKXSignalTrades(news []models.SignalRecord) {
       ...
       okxSignalTradeOne(t.rec, cfg, amount, simulated)   // rec.UserID 已带
   }
   func okxSignalTradeOne(r models.SignalRecord, ...) {
       rec := models.SignalTradeRecord{ UserID: r.UserID, ... }
   }
   ```
   `okx_tpsl_monitor.go:362` 的平仓流水同理（需从上下文传入 userID）。

2. **查询模型加 UserID**：`backend/models/signal_trade_record.go:59-66` 的 `SignalTradeQuery` 增 `UserID uint` 字段。

3. **读路径过滤**：`okx_signal_trade.go:1529` 起加条件：
   ```go
   dbQuery := db.Dao.Model(&models.SignalTradeRecord{})
   if query.UserID > 0 {
       dbQuery = dbQuery.Where("user_id = ?", query.UserID)
   }
   ```
   `internal/handlers/okx_handler.go:337-347` 的 `parseSignalTradeQuery` 补 `UserID: getUserID(c)`。

**注意**：`okxSignalTradeDone`（`okx_signal_trade.go:305-319`）与 `okxSwapCountToday`（`:1222-1234`）的防重/风控计数也按全库统计，补 userID 过滤后需确认是否改变业务语义（防重窗口可能是跨用户的全局约束，需产品决策）。

---

### BLIND-09 — 用户画像读取回退到公共目录（P2）

**精确位置**
- `backend/agent/user_profile_learner.go:68-80` — `userProfilePaths(userID)`：
  ```go
  primary = filepath.Join(UserRootDir(userID), "memory", "user_profile.md")
  if userID == 0 { return primary, "" }
  return primary, filepath.Join(root, "memory", "user_profile.md")   // ← 公共目录回退
  ```
- `backend/agent/user_profile_learner.go:149-164` — `readProfileFile()`：主路径未命中时 `os.ReadFile(fallback)`
- `backend/agent/agent_context.go:114-134` — `loadUserProfileFor(userID)`：`:130-134` 同样回退公共目录，且**回退内容被注入系统提示词**
- `backend/agent/user_profile_learner.go:105-121` — `IsUserProfileEnabledFor`：主路径无禁用标记时**回退公共目录的禁用标记**
- 目录隔离本身正确：`backend/agent/agent.go:646-652` — `UserRootDir(userID)` → `RootDir()/users/<userID>`（userID>0 时）

**问题描述**

写入路径是隔离的（`UserRootDir(userID)`），但**读取路径有一个指向公共目录的回退**。任何 Web 用户只要自己的目录里还没有画像，就会读到公共目录 `RootDir()/memory/user_profile.md` 的内容——而这个文件在「分目录上线前」是**桌面端单用户（即管理员/首个使用者）的画像**。

画像内容是用户偏好（关注标的、持仓、操作风格），被注入到 Agent 系统提示词后，Agent 的回答会带着 A 的偏好——既是隐私泄露，也影响回答质量。

禁用标记回退（`:105-121`）方向相反但同样跨用户：公共目录存在 `user_profile.disabled` 时，**所有** Web 用户的画像都会被静默禁用。

**可复现攻击路径**

1. 桌面端（或迁移前）用户 A 的画像写入 `RootDir()/memory/user_profile.md`，内容含「我长期持有 贵州茅台 / 只做白酒 / 关注宏观利率」。
2. 新注册用户 B 的 `RootDir()/users/<B>/memory/user_profile.md` 不存在。
3. B 调 `POST /api/v1/ai/agent-chat` → `backend/agent/agent_api.go:322` `sysPrompt += loadUserProfileFor(req.UserID)` → `agent_context.go:131-134` 回退读到公共目录 → **A 的画像被注入 B 的系统提示词**。
4. B 问「根据我的偏好推荐股票」，Agent 会基于 A 的持仓偏好回答；B 反复追问即可逐步还原 A 的画像内容。

**建议修法**

回退逻辑只应在**该用户确实是迁移前的主人**时生效。可选方案：

- **方案 A（推荐，最小改动）**：迁移时把公共目录画像**一次性搬迁**到对应的用户目录（需要建立「公共目录画像归属哪个用户」的映射，桌面语义下即 `user_id=0` 或首个用户），搬迁完成后**删除回退逻辑**。
- **方案 B**：回退时校验公共画像的归属标记（如画像文件里写 `owner_user_id`），不匹配则不回退。
- **方案 C（保守）**：保留回退但仅在 `userID>0` 且**该用户是唯一用户**时生效——多用户场景直接不回退。

同时 `IsUserProfileEnabledFor`（`:105-121`）的禁用标记回退建议一并按方案 B/C 收敛。

---

### BLIND-10 — `GetGroupStockByGroupId` 无 user_id 过滤（P2）

**精确位置**
- `backend/data/stock_group_api.go:121-125` — `GetGroupStockByGroupId(groupId int)`：
  ```go
  receiver.dao.Preload("GroupInfo").Where("group_id = ?", groupId).Find(&stockGroup)
  ```
  **无 user_id 条件**
- 模型有 UserID：`backend/data/stock_group_api.go:26` — `GroupStock.UserID`
- 调用点：
  - `internal/handlers/stock_follow_handler.go:142` — `GetFollowList` handler 的 groupId 分支
  - `backend/agent/tools/data_tools_wrapper.go:2565` — Agent 工具 `GetFollowedStocks` 的 groupId 分支
  - `backend/data/tool_agent_extra.go:225` — 另一套工具的同名路径
  - `backend/data/stock_data_api.go:734` — `GetFollowList` 的 groupId 分支
  - `backend/data/tool_follow_stock.go:156`、`backend/data/tool_group_concept_manage.go:86,131` — 幂等查重路径

**问题描述**

与 BLIND-03 不同，这条**在 HTTP handler 层被兜住了**：`internal/handlers/stock_follow_handler.go:142` 拿到 `groupStocks` 后，`:159-161` 又用 `Where("stock_code IN ? AND user_id = ?", stockCodes, userID)` 重新查了一遍自己的关注表，**最终返回的只有 B 自己的股票**。

但仍存在两个问题：
1. **存在性探测**：B 传 `groupId=5`（A 的分组），若 `:143 len(groupStocks) == 0` 则返回空列表，若 A 的分组有股票则 `stockCodes` 非空——虽然最终仍按 `user_id` 过滤，但**响应内容的长度差异可让 B 推断出「groupId=5 是否属于某个有股票的分组」**。
2. **Agent 工具路径未兜住**：`data_tools_wrapper.go:2565-2575` 拿到 `groupStocks` 后逐条调 `GetFollowedStockByStockCode(gs.StockCode)`，而该函数也无 user_id 过滤（见 BLIND-03）——所以 Agent 工具路径下这条会**直接泄露 A 的分组内股票的名称/成本价/持仓量**（该问题已在 BLIND-03 中计分，此处记录其成因）。

**可复现攻击路径**

1. 用户 B 调 `GET /api/v1/groups/5/stocks`（`internal/webserver/server.go:277`）—— groupId 是他人的。
2. `internal/handlers/stock_follow_handler.go:142` 返回 A 的分组内股票代码 → `:159` 按 `user_id = B` 重新查 → **返回 B 自己的股票**（不泄露 A 的数据）。
3. 但通过响应 `data` 的**长度差异**，B 可枚举探测：A 的分组里有哪些股票被 B 也关注了（交集信息），以及哪些 groupId 存在且非空。
4. Agent 路径（`data_tools_wrapper.go:2565`）则是完整泄露，见 BLIND-03。

**建议修法**

```go
func (receiver StockGroupApi) GetGroupStockByGroupId(groupId int, userID uint) []GroupStock {
    var stockGroup []GroupStock
    ApplyUserFilter(receiver.dao.Model(&GroupStock{}).Preload("GroupInfo").Where("group_id = ?", groupId), userID).Find(&stockGroup)
    return stockGroup
}
```

所有调用点同步补 `userID`（handler 传 `getUserID(c)`，工具传 `agentUserID(ctx)`）。

---

## 三、已正确实现的隔离点（已实际验证）

以下检查点均经过代码走查与行号核对，确认**未发现**可利用缺陷。

### 3.1 基础设施与语义约定

| 检查点 | 位置 | 验证结论 |
|---|---|---|
| 统一过滤助手语义 | `backend/data/user_filter.go:36-41` | `userID > 0` 加 `Where("user_id = ?")`，`== 0` 不过滤。语义与 `signal_record_api.go` 的 `applySignalUserFilter` 一致 ✓ |
| 公开/敏感名单互斥完备 | `backend/data/user_filter.go:56-198` + `user_filter_test.go` | 87 公开 + 14 敏感 = Settings 全部 101 个 json 字段；白名单 default-safe，未登记字段不输出 ✓ |
| 敏感列名映射完备 | `backend/data/user_filter.go:390-405` | 14 项 json 名 → 数据库列名映射齐全，写入端 `ApplySensitiveWritePolicy` 依赖它 ✓ |
| 反射摊平与 encoding/json 语义对齐 | `backend/data/user_filter.go:209-252` | `json:"-"` 跳过、匿名嵌入递归摊平，与 encoding/json 一致 ✓ |

### 3.2 配置读取脱敏（核心要求）

| 检查点 | 位置 | 验证结论 |
|---|---|---|
| `GET /config` 响应体无密钥明文 | `internal/handlers/setting_handler.go:286-294` → `data.ToPublicSettingConfig` (`user_filter.go:281-299`) | 敏感字段只输出 `<字段名>Configured` 布尔位，原值不进响应 ✓ |
| `POST /config` 回读同样脱敏 | `internal/handlers/setting_handler.go:346-352` | ✓ |
| `GET /ai/configs` 响应体无 apiKey | `internal/handlers/ai_handler.go:262-281` → `data.ToPublicAIConfigs` (`user_filter.go:303-330`) | `apiKey`/`extraHeaders` 只出布尔位 ✓ |
| `User.Password` 不外泄 | `backend/models/user.go:13` | `json:"-"`，GORM 标签独立不受影响 ✓ |
| `HandleGetUserProfile` 不返回密码 | `internal/handlers/auth_handler.go:177-192` | 手工列字段，不序列化整个 user ✓ |

### 3.3 配置写入语义

| 检查点 | 位置 | 验证结论 |
|---|---|---|
| 新用户继承全局行只拷公开字段 | `backend/data/settings_api.go:635-651` → `CopyPublicSettingValues` (`user_filter.go:339-357`) | 只遍历 `publicSettingFields` 白名单，14 敏感字段留空 ✓（**与 BLIND-06 的错误实现形成鲜明对照**） |
| 新用户继承 AI 配置只拷公开字段 | `backend/data/settings_api.go:643-651` → `CopyPublicAIConfigValues` (`user_filter.go:361-379`) | `apiKey`/`extraHeaders` 不拷贝 ✓ |
| 「留空 = 不修改」写策略 | `backend/data/settings_api.go:839` `ApplySensitiveWritePolicy` (`user_filter.go:428-439`) | 敏感字段为空 → `delete(updates, column)`，库中原值保留 ✓ |
| 显式清除密钥入口 | `backend/data/user_filter.go:445-462` `ClearSensitiveSetting` + `internal/handlers/setting_handler.go:336-344` | 按 user_id 定位行、按列名清空 ✓ |
| 前端配合剔除空密钥 | `frontend/src/components/settings.vue:84-85` | `if (typeof out.apiKey !== 'string' \|\| out.apiKey.trim() === '') delete out.apiKey` ✓ |
| 请求体 userId 不可伪造 | `backend/data/settings_api.go:732` `s.Settings.UserID = userID` | 服务端覆盖，body 里的 UserID 无效 ✓ |
| AI 配置归属校验 | `backend/data/settings_api.go:884-936` `updateAiConfigsByUserID` | 只从本用户既有行继承机密值；引用他人 ID 视为新建；删除带 `id AND user_id` ✓ |

### 3.4 交易记录与持仓

| 检查点 | 位置 | 验证结论 |
|---|---|---|
| 列表按用户过滤 | `backend/services/trading_service.go:157-172` | `if query.UserID > 0 { q.Where("user_id = ?") }` ✓ |
| 统计按用户过滤 | `backend/services/trading_service.go:405` | 带 userID 参数 ✓ |
| 单条读取按用户过滤 | `backend/services/trading_service.go:545-552` | ✓ |
| 删除按用户过滤 | `backend/services/trading_service.go:592-597` | ✓ |
| 主更新按用户过滤 | `backend/services/trading_service.go:572-579` | ✓（但补写语句有漏，见 BLIND-07） |
| 频繁交易检查按用户过滤 | `backend/services/trading_service.go:611-651` | 24h 与 7d 两条都带 user_id ✓ |

### 3.5 分组 / 自选 / 基金

| 检查点 | 位置 | 验证结论 |
|---|---|---|
| 分组 Web 列表按用户过滤 | `internal/handlers/stock_group_handler.go:33` | `db.Dao.Where("user_id = ?", userID)` ✓ |
| 分组写路径全部隔离 | `backend/data/stock_group_api.go:55-57,68-101,137-145` | 全部走 `ApplyUserFilter` ✓ |
| 自选股写路径全部隔离 | `backend/data/stock_data_api.go:527-718` | 14 处全部走 `ApplyUserFilter` ✓ |
| 基金关注按用户过滤 | `backend/data/fund_data_api.go:936-960` | ✓ |
| 关注列表 handler 兜底 | `internal/handlers/stock_follow_handler.go:131,159-161` | `user_id` 条件齐 ✓ |

### 3.6 提示词 / 复盘 / 晨报 / 定时任务 / 会话

| 检查点 | 位置 | 验证结论 |
|---|---|---|
| 提示词列表按用户过滤 | `internal/handlers/prompt_handler.go:38` | `Where("user_id = ? OR is_public = ?", userID, true)` ✓ |
| 提示词更新/删除带归属 | `internal/handlers/prompt_handler.go` | `id = ? AND user_id = ?` ✓ |
| 提示词写入归属校验 | `backend/data/prompt_template_api.go:91-135,141-156` | `AddPrompt`/`DelPrompt` 有 `tmp.UserID != userID` 拒绝 ✓（**读函数有漏，见 BLIND-05**） |
| 复盘 / 晨报按用户过滤 | `backend/agent/morning_strategy_api.go:57,68,79,174,179,254,288,310,329,333,350` | 全部 `ApplyUserFilter` ✓ |
| 复盘唯一索引重建 | `backend/data/user_isolation_migration.go:90-113` | `UNIQUE(review_date)` → `UNIQUE(user_id, review_date)` ✓ |
| 定时任务 CRUD/搜索/启停全按用户过滤 | `backend/agent/cron_task_api.go:26-242` | ✓ |
| 定时任务引用归属校验 | `backend/agent/cron_task_guard.go` | promptId/aiConfigId 允许本人 + `user_id=0` 全局 + `is_public` ✓ |
| 定时任务类型白名单 | `backend/agent/cron_task_guard.go` `SupportedCronTaskTypes` | ✓ |
| 广场代理 SSRF 校验 | `backend/agent/cron_task_api.go:636-700` `ValidatePlazaApiBase` | 构造服务与发请求**之前**校验 ✓ |
| AI 会话读写改名置顶列表删除 | `backend/data/ai_assistant_api.go` | 全部带 user_id ✓ |
| 对话记忆按用户读写 | `backend/db/chat_memory.go:49,77` | ✓ |
| 每日操作计划 HTTP 层全隔离 | `internal/handlers/daily_operation_plan_handler.go:26,47,76` | 全部传 userID ✓（**工具层有漏，见 BLIND-04**） |
| Agent 反馈 user_key 服务端注入 | `backend/agent/agent_feedback_api.go:51-98` | `fb.UserID`/`fb.UserKey = "u:<userID>"` 覆盖请求体 ✓ |

### 3.7 管理员权限与提权防护

| 检查点 | 位置 | 验证结论 |
|---|---|---|
| 路由分组收口 | `internal/webserver/server.go:188-206`（globalAdmin）、`:234-241`（okxAdmin）、`:332-339`（reviewAdmin）、`:455-459`（strategyAdmin） | 全站级/资金类写操作挂 `AdminRequired()` ✓ |
| 管理员不得操作超管 | `internal/handlers/admin_guard.go` `requireAdminOperateTarget` | ✓ |
| 禁止自我提权 | `internal/handlers/admin_guard.go` `requireRoleChangeAllowed` | 禁自我提权、授予 admin 需超管 ✓ |
| 删用户需超管 | `internal/handlers/admin_guard.go` `requireUserDeleteAllowed` | ✓ |
| 级联清理 | `internal/handlers/admin_handler.go` `cascadeDeleteUserPrivateData` | 运行时从 `sqlite_master`/`pragma_table_info` 枚举所有含 `user_id` 列的表 + `safeIdentifier` 正则防注入 ✓ |
| 删除用户清文件目录 | `internal/handlers/admin_handler.go` | `os.RemoveAll(agent.UserRootDir(targetID))` ✓ |
| MCP 凭据对非管理员脱敏 | `internal/handlers/mcp_redact.go` + `internal/handlers/web_handler.go:1831,1850` | Headers/Command/Args/AuthConfig/URL/TestResult 全清 ✓，`callerIsAdmin` fail-closed ✓ |

### 3.8 网络安全与迁移

| 检查点 | 位置 | 验证结论 |
|---|---|---|
| SSRF 防护 | `backend/security/ssrf.go` `IsSSRFBlockedHost`/`IsPrivateIP` | 含 DNS 重绑定防护、解析失败按可疑拒绝；被 handlers 与 agent 共用 ✓ |
| 广场代理路径穿越 | `internal/handlers/plaza_handler.go:391-412` | 拒绝任何 `..` 段并解码 `%2e%2e` ✓ |
| 广场代理主机一致性 + 禁重定向 | `internal/handlers/plaza_handler.go:427-607` | `pathWithinBase` 前缀约束 + `NoRedirectPolicy` ✓ |
| Schema 迁移双端一致 | `backend/data/user_isolation_migration.go` + `internal/migrations/web_migrations.go` + `main.go` | Web/桌面两侧启动都执行 ✓ |
| 存量清洗默认 dry-run + 幂等 | `backend/data/user_isolation_cleanup.go:95-236` | 密钥清空带旧值条件保证幂等；`ai_config` 中 `user_id IS NULL` 归位到 0 ✓ |

### 3.9 前端 localStorage 命名空间

| 检查点 | 位置 | 验证结论 |
|---|---|---|
| 命名空间生成 | `frontend/src/utils/auth.js:13` + `scopedKey` | 前缀 `u:<userId>:`；桌面端无 `user_info` 时原样返回 ✓ |
| 登出清理 | `frontend/src/utils/auth.js` `clearUserNamespace(userId)` + `frontend/src/services/api.js:59,113` | 业务缓存 + `user_info` 一并清 ✓ |
| 业务组件已命名空间化 | `FloatingAgentAssistant.vue`、`DailyReview.vue`、`MorningStrategy.vue`、`kline/signalMonitor.ts`、`kline-analysis.vue`、`OKXTradingPanel.vue`、`useAgentSessions.js`、`aiRecommendStocksList.vue` | 均已用 `sk()`/`scopedKey()` ✓ |

---

## 四、给修复方的建议（按优先级）

### 立刻修（P1，全部集中在「Agent 工具层未透传 userID」这一个根因）

**根因**：修复批次建立了正确的 HTTP handler 层隔离，但 Agent 工具层（`backend/agent/tools/data_tools_wrapper.go`）走的是另一条调用链——`data.NewXxxApi()` 直连 data 层，绕过了 handler。data 层函数的 `userID` 参数要么不存在，要么是可选变参（`userID ...uint`），**不传就静默降级为「不过滤」而非「拒绝」**。

1. **建立守卫机制**：仿照 `backend/data/user_filter.go` 的做法，在 Agent 工具层加一条**编译期/测试期可验证的规则**——凡是读用户私有表的工具，必须使用 `NewDataToolWrapperWithCtx` 且必须传 `agentUserID(ctx)`。建议加一个守护测试：遍历 `GetAllDataTools()` 返回的工具，断言其名字不在「用户私有数据工具」黑名单内（黑名单：`GetTradingRecordList`、`GetTradingRecordStatistics`、`GetFollowedStocks`、`GetStockGroups`、`GetStockConcepts`、`GetDailyOperationPlanList`、`UpdateDailyOperationPlan`、`UpdateDailyOperationPlanStatus`、`UpdateDailyOperationPlanAlert`、`GetPromptTemplate`、`GetAiRecommendStocksList`）。
2. **把「静默降级」改成「显式拒绝」**：data 层 `userID ...uint` 变参的语义应改为——Web 路径未传 userID 时**返回错误**而非不过滤。这能一次性消灭整类问题。当前 `firstUserID`（`backend/data/daily_operation_plan_api.go:179-184`）返回 0 时静默不过滤，是这批缺陷的共同放大器。
3. **逐条修 BLIND-01 ~ BLIND-05**（工具层补 ctx + userID 透传）。
4. **BLIND-06**：改用 `CopyPublicSettingValues`。
5. **BLIND-07**：`trading_service.go:583` 补 `user_id` 条件 + 主更新补 `RowsAffected == 0` 判定。
6. **BLIND-08**：`signal_trade_record` 三处齐改（写入注入 / query 加字段 / 读路径过滤）。

### 需要产品决策

- **BLIND-05 入口 B**：`sysPromptId` 是否允许引用他人的 `is_public=false` 模板？建议允许引用 `is_public=true` 与 `user_id=0` 的全局模板，其余一律拒绝。
- **BLIND-05 缓存**：`getCachedPromptTemplateWithVersion` 的缓存键需按 user 分桶，否则修好归属校验仍会命中跨用户缓存。
- **BLIND-08 的 `okxSignalTradeDone`**：防重窗口是全局还是按用户？按用户过滤后语义会变，需产品确认。

### 建议排期

- **BLIND-09 / BLIND-10**：P2，可与下批次一并处理；BLIND-09 的公共目录画像建议**一次性搬迁 + 删除回退**，从根上消除。

---

## 五、审查方法说明

- 全程**未读** `.devflow/` 下任何开发过程文档（策略/分析/设计/任务拆分/波次日志），仅以最终代码形态独立判断；`05-test-report.md` 与 `_review-edge.md` 亦未作为依据。
- 覆盖范围：`git diff --name-status a383bd2 HEAD` 的全部 90 个改动文件，加上与之耦合的未改动文件（`backend/data/stock_data_api.go`、`backend/data/stock_group_api.go`、`backend/data/stock_concept_api.go`、`backend/data/prompt_template_api.go`、`backend/agent/tools/tool_groups.go`、`backend/data/tool_daily_operation_plan.go`、`backend/data/tool_agent_extra.go` 等）。
- 缺陷判定标准：**每条都有精确 file:line**，且**有从 HTTP 入口到 data 层的完整可复现调用链**；不含「可能存在」式猜测。凡是无法从代码静态确认可达性的疑似问题（如需假设特定数据库行序、或需管理员先误配），一律未计入 P1，只在对应条目中作为加剧因素说明。
- 已核对并排除的误报：`internal/handlers/stock_follow_handler.go:142` 的分组跨用户读取（被 `:159-161` 的 user_id 过滤兜住，降级为 P2）；`backend/data/okx_signal_trade.go:1569` 的全表删（路由已收口到 globalAdmin，列为已正确实现）。
