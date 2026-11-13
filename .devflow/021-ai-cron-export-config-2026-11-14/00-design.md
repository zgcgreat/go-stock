# 021 设计：ExportConfig 脱敏导出 + SetStockAICron 个股 AI 定时（收敛 019 剩 11 项）

- **批次**：021-ai-cron-export-config
- **日期**：2026-11-14
- **来源欠账**：019 §1.2「刻意不接线 11 项」的再评估与收敛
- **纪律**：桌面根包不改动；`frontend/wailsjs/` 不改动；Web 端只改 `wails-bridge.js`

---

## 1. 结论先行：11 项重新分类

019 把 11 项判为「刻意不接线」，理由是「跨用户 / 删除型破坏性 / 需隔离变体」。
本轮**重新做了一次消费方审计**（`git grep` 全树 vue/js/ts + Go 层），结论与 019 不同：

| 分类 | 数量 | 符号 | 处置 |
|---|---|---|---|
| **A 有真实 UI 入口** | 2 | `ExportConfig`（settings.vue:744）、`SetStockAICron`（stock.vue:2107） | **本批接线** |
| **B 上游无手写 UI 消费方** | 9 | KB 图谱×4（`BuildKBGraph`/`GetKBGraph`/`GetKBGraphBuildStatus`/`DeleteKBGraph`）、删除型×5（`AddAllStockInfo`/`DeleteAllStockInfo`/`BatchDeleteAllStockInfo`/`DeleteStockChangeHistory`/`CheckStockBaseInfo`） | **继续不接线**（理由修正，见 §2） |

### 1.1 A 类为什么必须接

- `ExportConfig`：Web 端当前返回**空字符串** → 设置页「导出配置」按钮点了没反应（功能缺失）。
  桌面端返回**含明文密钥**的 JSON（`tushareToken` / `iwencaiApiKey` / `emApiKey` / 各 AI 配置 `apiKey`）。
  → Web 端必须**脱敏后导出**，绝不能照搬桌面行为。
- `SetStockAICron`：Web 端当前返回**硬编码字符串「设置成功」** → **假成功**（比缺失更糟：用户以为定时已生效）。
  → 必须真接线并让调度真正生效。

### 1.2 B 类为什么不接（019 理由修正）

019 的理由是「跨用户 / 删除型破坏性 / 需隔离变体」。本轮补充的关键事实：

- 上游这 9 个符号**只出现在 Wails 自动生成绑定** `frontend/wailsjs/go/main/App.{d.ts,js}` 中，
  **没有任何手写 UI 消费**（上游也没有「知识图谱」UI）。
- 即：接线后在 Web 端**没有任何调用方** → 纯增攻击面、零用户可见价值
  （删除型端点还会扩大全局表的破坏面）。

> **L-25 教训**：端点「缺失」不等于功能「缺失」。判断一个 API 该不该接，
> 必须先查**消费方**（谁调用它），再查**能力**（后端有没有）。
> 019 把「bridge 缺导出」等同于「功能缺失」，属于**能力面 ≠ 功能面**的误判。

**未来要做这些 UI 时的前置要求**（写在这里，避免再次踩坑）：
1. KB 图谱：图谱文件当前落盘在 `deepAgentRootDir()`（= 全局 `RootDir()`），**未按用户归属化**；
   Web 多用户下需先做 `UserRootDir(userID)` 归属化（与 014 的 `UserRootDir` 体系一致），
   且 `kbMetaInMemory` 的 KB 列表也是全局内存 → 归属化必须同时覆盖「KB 列表」与「图谱文件」。
2. 删除型×5：`AllStockInfo` 是**全局主数据表**（无 `user_id`）→ Web 端只能挂 `globalAdmin` + 审计，
   不能按普通用户放行。
3. `CheckStockBaseInfo`：Web scheduler 已有 `fetchStockBasic` 复用其逻辑（定时跑），仅缺「手动触发」端点。

---

## 2. A 类实现设计

### 2.1 ExportConfig → `GET /api/v1/config/export`（protected）

```
data.GetSettingConfigByUserID(userID)      // 用户隔离的设置 + AI 配置
  → data.ToPublicSettingConfig(cfg)        // 现成脱敏投影：机密字段只留 <field>Configured 布尔位
  → json.MarshalIndent
  → {code:0, message:"success", data:"<json 文本>"}
```

- 复用 `backend/data/user_filter.go` 里 014 批次已建的 `ToPublicSettingConfig`，**不新造脱敏逻辑**。
- 响应类型保持 `string`（桌面端也是字符串），`settings.vue` 的 `message.info(res)` 不用改。
- 铁律：不采信 body；`userID` 只来自认证上下文。

### 2.2 SetStockAICron → `POST /api/v1/stocks/ai-cron`（protected）

**桌面语义**（app.go `SetStockAICron`）：写 `FollowedStock.cron` + 重建**内存** cron 条目
（`a.cron.Remove(entryID)` → `a.cron.AddFunc(cronText, a.AddCronTask(follow))`）。

**Web 差异**：scheduler 是 **`cron_tasks` 表驱动**（`cronEntrys map[uint]cron.EntryID` 按 CronTask.ID），
没有「按股票代码的内存条目」这套设施。

**复用点（关键发现）**：Web 端 `backend/agent/cron_task_api.go` **已有** `stock_analysis` 任务类型：
- 白名单 `SupportedCronTaskTypes` 已含 `"stock_analysis"` ✅（双向一致铁律已满足）
- 执行器 `executeStockAnalysis` 已实现，且**带 `task.UserID` 隔离** ✅
  （`NewDeepSeekOpenAi(ctx, aiConfigId, task.UserID)` + `SaveAIResponseResult(..., task.UserID)`）
- 参数结构：`promptId/aiConfigId/sysPromptId/thinking/stockCode/stockName/agentMode`

→ 因此 Web 端**不需要新建调度器机制**，只需把「关注股上的 cron」落成一条 `stock_analysis` 的 CronTask。

**落地流程**：
1. 校验 cron 表达式（`CronTaskApi.ValidateCronExpr`，与桌面同为 6 位含秒格式，**已验证兼容**）
2. 写 `FollowedStock.cron`：`data.SetStockAICron(cron, code, userID)`（data 层已按 userID 隔离）
3. 查该用户下 `task_type=stock_analysis` 且 Target=该股票 的任务：
   - 命中 → 更新 cronExpr / params / enable
   - 未命中 → 创建（`CronTaskApi.Create` 内置类型白名单 + 引用归属 + SSRF 校验）
4. 调度器同步：`CronSchedulerHooks.AddCronTask(task)` / `RemoveCronTask(id)`
   （`handlers.CronSchedulerHooks` 函数指针 + server.go 启动注入，**避免 handlers→webserver 循环依赖**）
5. `cron` 传空 = 关闭该股票的定时分析（停用任务 + 摘除调度条目）

**参数取值**：
- `aiConfigId`：该用户首个非 embedding 的 AI 配置（`GetSettingConfigByUserID(userID).AiConfigs`）
- `promptId`/`sysPromptId`：0（用默认模板；guard 对 id≤0 直接跳过归属校验）
- `thinking`：取该 AI 配置的 `Thinking`
- `stockName`：优先取请求参数，回退查关注股表（`GetFollowedStockByStockCode(code, userID)`）

**任务去重语义**：按 `(user_id, task_type=stock_analysis, target=股票代码)` 唯一。
若用户在「定时任务」页也为该股建过 `stock_analysis` 任务，则以关注股这里设置的 cron 为准（同一意图，取其一）。
匹配用归一化 key（前缀式 `sh600000` 与后缀式 `600000.SH` 视为同一标的）。

---

## 3. 三层接线清单

| 层 | 文件 | 改动 |
|---|---|---|
| handler | `internal/handlers/stock_ai_cron_handler.go`（新） | `ExportConfigHandler` + `SetStockAICronHandler` + 3 helper |
| 路由 | `internal/webserver/server.go` | `protected.GET("/config/export")`、`protected.POST("/stocks/ai-cron")` |
| bridge | `frontend/src/services/wails-bridge.js` | `ExportConfig` / `SetStockAICron` 的 Web 分支改真 REST |

不涉及：后端 data/agent 层（能力已在库）、DB schema、go.mod、桌面根包、`frontend/wailsjs/`。

---

## 4. 验证计划

1. `go build ./web/` 退出码 0
2. 静态守卫：2 路由存在 + 2 handler 存在 + bridge 2 分支非假值 + **B 类 9 项仍无 bridge 导出**
3. **负向验证**（铁律 4）：人为破坏必须 FAIL
   - 去掉 `getUserID(c)` → FAIL
   - 去掉 `ToPublicSettingConfig`（改回裸 Marshal）→ FAIL
   - 删掉路由 → FAIL
   - bridge 回退假值 → FAIL
   - 把 cron 任务 userID 写成 0 → FAIL
4. 实机（808x 实例 + playwright）：登录 → 调 2 端点 → 断言
   - 导出 JSON **不含** apiKey 明文、含 `<field>Configured`
   - 设置 cron → DB 出现该用户的 stock_analysis 任务 → 再 GET 定时任务列表能看到
   - 清空 cron → 任务被停用
   - 无 token → 401
