# 021 归档：ExportConfig 脱敏导出 + SetStockAICron 个股 AI 定时（收敛 019 剩 11 项）

- **批次**：021-ai-cron-export-config
- **日期**：2026-11-14
- **来源欠账**：019 §1.2「刻意不接线 11 项」的再评估
- **纪律**：桌面根包不改动；`frontend/wailsjs/` 不改动；Web 端只改 `wails-bridge.js`

---

## 1. 结论先行

019 判定的 11 项「刻意不接线」，本轮重新做了**消费方审计**后拆成两类：

| 分类 | 数量 | 处置 |
|---|---|---|
| 有真实 UI 入口 | 2 | **本批接线**（ExportConfig 脱敏导出、SetStockAICron 个股 AI 定时） |
| 上游无手写 UI 消费方 | 9 | **继续不接线**（KB 图谱×4、删除型×5），但**理由修正**并写明未来接线的前置要求 |

### 1.1 消费方审计（关键事实）

- 上游这 9 个符号**只出现在 Wails 自动生成绑定** `frontend/wailsjs/go/main/App.{d.ts,js}`，
  **没有任何手写 UI 消费**（上游也没有「知识图谱」UI）。
  → 接线后在 Web 端**没有任何调用方** = 纯增攻击面、零用户可见价值。
- 真正有 UI 入口的只有 2 个：`settings.vue:744 ExportConfig()`、`stock.vue:2107 SetStockAICron(...)`，
  且两者在 Web 端**都是假实现**：
  - `ExportConfig` 返回**空字符串** → 设置页「导出配置」点了没反应（功能缺失）。
  - `SetStockAICron` 返回**硬编码「设置成功」** → **假成功**（比缺失更糟，用户以为定时已生效）。

> **L-25（新）**：端点「缺失」≠ 功能「缺失」。判断一个 API 该不该接，必须先查**消费方**（谁调用），
> 再查**能力**（后端有没有）。019 把「bridge 缺导出」等同于「功能缺失」，是**能力面 ≠ 功能面**的误判。

---

## 2. 实施内容

### 2.1 ExportConfig → `GET /api/v1/config/export`（protected）

```
data.GetSettingConfigByUserID(userID)   // 用户隔离的设置 + AI 配置
  → data.ToPublicSettingConfig(cfg)     // 现成脱敏投影（014 批次已建），机密字段只留 <field>Configured
  → json.MarshalIndent
  → {code:0, message:"success", data:"<json 文本>"}
```

- **不复用桌面端行为**：桌面 `app.ExportConfig` 直接 Marshal 整个 `SettingConfig`，
  含 `tushareToken` / `iwencaiApiKey` / `emApiKey` / 各 AI 配置 `apiKey` **明文密钥** → Web 端照搬即泄露。
- 响应仍是字符串（与桌面一致），`settings.vue` 的 `message.info(res)` 不需要改。

### 2.2 SetStockAICron → `POST /api/v1/stocks/ai-cron`（protected）

**桌面语义**（app.go）：写 `FollowedStock.cron` + 重建**内存** cron 条目。
**Web 差异**：scheduler 是 `cron_tasks` 表驱动，没有「按股票代码的内存条目」。

**复用点（关键发现）**：Web 端 `backend/agent/cron_task_api.go` 已有 `stock_analysis` 任务类型 ——
白名单已含、执行器 `executeStockAnalysis` 已实现且带 `task.UserID` 隔离、
参数结构 `promptId/aiConfigId/sysPromptId/thinking/stockCode/stockName/agentMode` 齐备。
→ **不新建调度器机制**，只把「关注股上的 cron」落成一条 `stock_analysis` 的 CronTask。

**落地顺序（有意为之）**：
1. 校验 cron 表达式（`ValidateCronExpr`；桌面与 Web 同为 6 位含秒格式，已核对兼容）
2. 解析股票名（请求参数 → 关注股表 → `stock_basic` 基础表兜底；新增 `data.GetStockBasicNameByCode`）
3. **先**组装任务参数（内含 AI 配置可用性校验）→ 失败则**不落任何库**
4. 写 `FollowedStock.cron`（`data.SetStockAICron`，data 层已按 userID 隔离）
5. upsert CronTask（唯一键：user_id + task_type=stock_analysis + target=股票代码）
6. 调度器同步：`CronSchedulerHooks.AddCronTask` / `RemoveCronTask`
   （`handlers.CronSchedulerHooks` 函数指针 + server.go 启动注入 → **无循环依赖**）

**为什么第 3 步必须在前**：否则「没有可用 AI 配置」时会出现
「关注股 cron 已写入、但没有任何定时任务」的不一致状态（界面显示已设、实际不跑）。
守卫 C5 专门锁这个顺序。

**aiConfigId 的选取必须与运行时可解析范围一致**：
`data.NewDeepSeekOpenAi` 用 `data.GetSettingConfig()` 取配置，而该函数**只加载 `user_id=0` 的全局 AI 配置**
（014 批次 F09「只取全局 AI 配置」）→ 优先取全局非 embedding 配置；
且 `GetSettingConfigByUserID` 给「无配置用户」复制的是 **ID=0 的空壳**默认配置，
这类行没有真实主键，不能当 aiConfigId（否则任务执行时拿到空配置必然失败）。
两者都取不到 → **明确报错「未找到可用的 AI 配置，请先在设置中配置 AI 服务」**，不创建注定失败的任务。

---

## 3. 三层接线清单

| 层 | 文件 | 改动 |
|---|---|---|
| data | `backend/data/stock_data_api.go` | 新增 `GetStockBasicNameByCode` + `stockCodeSymbol`（股票名兜底） |
| handler | `internal/handlers/stock_ai_cron_handler.go`（新） | `ExportConfigHandler` + `SetStockAICronHandler` + 5 helper |
| 路由 | `internal/webserver/server.go` | `protected.GET("/config/export")`、`protected.POST("/stocks/ai-cron")` |
| bridge | `frontend/src/services/wails-bridge.js` | `ExportConfig` / `SetStockAICron` 的 Web 分支改真 REST |

未涉及：DB schema、go.mod、桌面根包、`frontend/wailsjs/`、cron 任务类型白名单（`stock_analysis` 已在白名单）。

---

## 4. 验证（全绿）

### 4.1 静态守卫 `C:/tmp/021_guard.py` — **63/63 PASS**

A 三层接线齐全（7）/ B 用户隔离（10）/ C 脱敏（7，含「先校验后落库」顺序）/ D 任务类型双向一致（7）/
E B 类 9 项仍未接线（4）。

> 守卫首轮报 5 处 FAIL —— 是**守卫自身定义错误**：那 5 个符号在 bridge 里本来就有**既有假 stub**，
> 真正的不变量是「不得发真实请求」而非「不得存在导出」。已改为断言真实不变量（铁律 4 的又一次应用）。

### 4.2 负向验证 `C:/tmp/021_negcheck.py` — **5/5 真实 FAIL**

| 注入 | 期望失败断言 |
|---|---|
| 去掉 `getUserID(c)` | B1 |
| 脱敏改回裸序列化 | C1 |
| 删掉 `/config/export` 路由 | A3 |
| bridge 回退假值 | A6 |
| CronTask 用户归属写 0 | B5 |

还原后复跑 PASS；工作树无残留（`copy2` 备份还原，未用 `git stash`）。

> 守卫在 gofmt 重排结构体字段对齐后**失效过一次**（`UserID:     userID` 的字面匹配失效），
> 修正为正则后又暴露一个**假 PASS**：B5 原本只查「任意处出现 `UserID: userID`」，
> 而文件里第二处 `UserID:` 属于 `CronTaskQuery`（查询过滤）→ 破坏任务创建处的归属仍能匹配。
> 最终改为两条更强的不变量：① **任务创建字面量内**绑定 `userID`；② **全文件禁止** `UserID: 0`。
> 这再次印证铁律 4：守卫自身的每次「顺手改」都必须重新做负向验证。

### 4.3 实机验证（两阶段）— **37/37 PASS**

**Phase A（8084 / 用户 dev 库）**：该库 `ai_config` 行的 `user_id` 全是 **NULL**
（SQLite 下 `user_id = 0` 不匹配 NULL）→ 解析不到任何 AI 配置。
- 期望「业务报错 + 不产生任务 + 不写关注股 cron」→ **全部符合**
- 报错文案：`未找到可用的 AI 配置，请先在设置中配置 AI 服务`
- 直接查库确认 `followed_stock` 无残留 cron ✅

**Phase B（8085 / 独立临时库 `GO_STOCK_DB_PATH`，种入 user_id=0 的 AI 配置）**：
- 创建 → 落库 → `aiConfigId=1`（全局可解析）→ `stockName=浦发银行`（基础表兜底）→ 归属当前用户
- 幂等：重复设置返回同一 taskId，未产生重复任务，cron 已更新
- 非法 cron 被拒（`expected exactly 6 fields`）
- 关闭 cron → `enable=false`
- 跨用户隔离：另一用户看不到该任务，且能建自己的任务
- 无 token → 401（两个端点）

**调度器真实注册**（服务端日志，非仅 DB 断言）：
```
[Scheduler] 添加定时任务: 个股AI分析-sh600000-浦发银行 (cron=0 0 9 * * * entryID=9)
[Scheduler] 添加定时任务: 个股AI分析-sh600000-浦发银行 (cron=0 30 18 * * * entryID=10)
[Scheduler] 移除定时任务调度 (ID=9 entryID=10)
[Scheduler] 添加定时任务: 个股AI分析-sh600000-浦发银行 (cron=0 0 9 * * * entryID=11)
```

### 4.4 构建

- `go build ./web/` 退出码 0
- vite 构建 exit 0（前端 bridge 改动已进 dist）

---

## 5. 边界与遗留

- **Web 用户私有 AI 配置在定时任务路径不可解析**（014 既有边界，非本批引入）：
  `NewDeepSeekOpenAi` 只查全局池。本批按「全局优先」对齐运行时行为；
  若要让用户私有配置在 cron 路径生效，需改 `NewDeepSeekOpenAi` 的解析源 → 独立批次（影响所有定时任务）。
- **存量库 `ai_config.user_id` 为 NULL** → `GetSettingConfig()` 查不到 → Web 端所有走
  `NewDeepSeekOpenAi` 的定时任务都拿不到配置。属数据层遗留（014 F09 的已知副作用），
  需独立决策：数据迁移（NULL→0）还是改查询口径。
- 任务唯一键 `(user_id, task_type, target)`：若用户在「定时任务」页也为该股建过 `stock_analysis`，
  以关注股这里设置的 cron 为准（同一意图只保留一条）。
- 关闭 cron 采用**停用**（enable=false）而非删除任务，历史统计保留。

---

## 6. 提交

精确清单提交（未使用 `git add -A`），工作区其余无关改动未纳入。
