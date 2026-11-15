# 034 批次设计：私有工具缓存的「外部写入口」可见性收口

- 批次目录：`.devflow/034-private-cache-external-write-2026-11-15/`
- 日期：2026-11-15
- 前置批次：032（缓存键用户隔离）、033（写工具不缓存 + 用户级 epoch 写后失效）
- 铁律：**桌面端零改动**（`app.go` / `frontend/wailsjs/` / `app_signal_monitor.go`）
- 提交纪律：**精确清单 `git add -- <file>`**，禁 `git add -A` / `git stash`

---

## 1. 入场实测（不凭记忆选题）

### 1.1 起点：033 记录的「已知限制」

> 交易记录经 Web UI 写入不走 `InvokableRun` → epoch 感知不到跨进程写，60s 内 Agent 仍可能读旧值（未修，需决策）。

**本批先实测这条限制的真实边界，而不是直接照抄「交易记录」四个字。**

### 1.2 私有读工具 → 表 → 写入口的完整集合差

032 定性的 6 个私有读工具及其数据源：

| 工具 | TTL（033 后） | 数据源 |
|---|---|---|
| `GetFollowedStocks` | **60（组默认 GroupBase，不在精确表）** | `followed_stock` / `group_stock_info` / `stock_groups` |
| `GetDailyOperationPlanList` | 60（精确） | `daily_operation_plan` |
| `GetTradingRecordList` | 60（精确） | `trading_records` |
| `GetTradingRecordStatistics` | 60（精确） | `trading_records`（FIFO 全量计算） |
| `ListPromptTemplates` | 300（精确） | `prompt_templates` |
| `GetPromptTemplate` | 300（精确） | `prompt_templates` |

**实测发现的写入口至少 3 套，全部不经过 `InvokableRun`：**

| # | 入口 | 证据 | 是否 bump epoch |
|---|---|---|---|
| 1 | Web HTTP handler → `backend/services` → `backend/data` | `internal/webserver/server.go` 的 `/prompts/templates`(POST/PUT/DELETE)、`/trades`(POST/PUT/DELETE/import)、`/daily-operation-plans`(POST/DELETE/PUT status/alert)、`/groups/:id/stocks`、`/stocks/trading-price`、`/prompts/legacy-*`，共 **9+ handler**；静态扫描命中 30 个写函数 | ❌ |
| 2 | `backend/data/tool_*.go` 的 OpenAI 直连工具链 | `tool_registry.go` 的 `registerToolHandler` → `openai_tools.go:870` `toolHandlers[call.Name]`；`handleSavePromptTemplate` / `handleAddDailyOperationPlan` / `handleSetTradingPrice` / `handleAddStockToGroup` 等均写同类表 | ❌ |
| 3 | 定时任务 / 后台 goroutine / 跨进程实例 / 运维直改 DB | 进程内 `privateCacheEpoch` 是 `map[uint]uint64`，只对**本进程**的 `InvokableRun` 可见 | ❌ |

写入口明细（函数体级扫描，30 个写函数）：
- Web handler 9 个：`stock_follow_handler.go` 的 `FollowStock` / `UnfollowStock` / `SetAlarmChangePercent`；`stock_group_handler.go` 的 `AddGroup` / `RemoveGroup` / `UpdateGroup` / `UpdateGroupSort` / `AddStockGroup` / `RemoveStockGroup`
- data 层 21 个：`daily_operation_plan_api.go`(3) / `prompt_template_api.go`(1) / `stock_data_api.go`(9) / `stock_group_api.go`(8)，另有 `services/trading_service.go`(3) 与 `data.ImportTradingRecords` 等

### 1.3 排除项（实测证伪，不立项）

- **越权写缺陷**：`data.StockDataApi.DeleteTradingRecord(id)` 确实没有 `user_id` 过滤，但 Web 侧走的是 `services.TradingService.DeleteTradingRecord(id, userID)`（`trading_service.go:601` 有 `Where("user_id = ?", userID)`），`UpdateTradingRecord` 同样带归属条件（`F07` 已修过快照补写语句）。桌面端 userID=0 单用户语义不过滤符合铁律 → **不成立**。
- **`chat_memory` 死代码 / `prompt_templates` 语义重构 / 71 行 NULL 认领**：需产品决策，且「不可见即安全」，不构成本批缺陷。
- **桌面端 OKX 信号派发 / `CreateKnowledgeBase` 丢 embedding**：桌面铁律，不动。

### 1.4 私有读工具名单完整性复核（集合差，防漏）

- 全量枚举 `toolGroupMap` 221 工具 → TTL>0 共 **154**（033 后写工具硬闸生效）。
- 提取 `backend/data` + `backend/services` 中**函数体本身**做 `user_id` 过滤的 133 个方法名，与 154 个可缓存工具的 handler 体做交叉。
- 初筛 23 命中 → 收紧到函数体级后 11 命中 → 人工剔除 `GetSettingConfig` / `NewFundApi` / `NewStockDataApi` 等配置与构造器误报（L-66「代码形状」假阳性）→ **恰好 6 个，与 032 名单一致，无遗漏**。
- `GetStockGroups`（`mustPassUserIDTools` 白名单内）TTL=0，不进缓存，不受影响。

### 1.5 包依赖方向约束

`backend/agent/tools` → import `backend/data`（`data_tools_wrapper.go:14`）；`backend/data` **无任何反向 import**。
因此「让所有写入口直接调 `bumpPrivateCacheEpoch`」需要把 epoch 下沉到零依赖包或加回调，且要改 20+ 处、仍覆盖不了跨进程。

### 1.6 运行时复现（确定性证据，修复前）

新增 `tool_cache_external_write_integration_test.go`，用注入式同名 wrapper 模拟：
首次 `InvokableRun` 读 V1 → **直接改数据源**（模拟外部入口写库，不经过 `InvokableRun`）→ 二次 `InvokableRun` 期望 V2。

```
修复前实测：6/6 子测试全红
  GetFollowedStocks / GetDailyOperationPlanList / GetTradingRecordList /
  GetTradingRecordStatistics / ListPromptTemplates / GetPromptTemplate
  → 全部「仍返回陈旧缓存 "V1"（期望 V2）」
  TestExternalWriteDoesNotBreakUserIsolation → 红（缓存命中导致 handler 少执行）
  TestExternalWriteGlobalToolStillCached   → 绿（基线，全局工具仍缓存）
```

**结论：不是理论推演，是运行时可复现的数据正确性问题。**

---

## 2. 方案对比与选型

| 方案 | 做法 | 覆盖 3 套入口 | 覆盖跨进程 | 复杂度 | 新失败模式 | 跨批次影响 |
|---|---|---|---|---|---|---|
| **A** 全写入口埋点 bump | epoch 下沉零依赖包 + 20~30 处写函数显式调用 | ⚠️ 靠枚举，未来新增必漏 | ❌ | 中 | 漏埋点 / 部分函数拿不到 userID | 小 |
| **B（选中）** 私有读工具 TTL 强制 0 | 复用 `privateCacheScopeTools` 作为 `cacheTTLForTool` 第 0 级硬闸 | ✅ 天然全覆盖 | ✅ | **极低** | 无 | **中（需改 032 证据链）** |
| **C** GORM 全局 AfterCreate/Update/Delete 回调 | 反射取 model 的 UserID 自动 bump | ✅ 走 GORM 的都覆盖 | ❌ | 中高 | 全局回调影响所有表；`Update("status",...)` 拿不到 UserID | 小 |
| **D** SQLite `PRAGMA data_version` 拼进 key | 读缓存时查其它连接的提交计数 | ✅ | ✅ | 高 | 引入 DB 依赖；连接池复用语义坑；每次读多一次 PRAGMA | 小 |

### 选型理由（B）

1. **写入口集合不可封闭**：实测已有 3 套入口 + 30 个写函数 + 多层 `services` 转发，且会持续新增。任何「枚举写入口」的方案（A）都在和时间赛跑 —— 这正是 L-70「守卫须覆盖完整失效面」的反面教材。
2. **进程内状态天然覆盖不了跨进程**：DB 是 SQLite 单文件，Web 服务可以多实例，桌面/运维也可直接写库（B 与 D 可覆盖，A/C 不行）。
3. **缓存收益与正确性风险不对称**：这 6 个工具是**低频、小数据量的用户私有查询**，Agent 调用的端到端延迟由 LLM 推理（秒级）主导；而缓存它们已经连续制造了 032（跨用户串味）与 033（写后陈旧）两个缺陷。**缓存了不该缓存的东西**。
4. **实现最简、无新依赖、无新失败模式**，符合「保守增量、不引入新问题、可回滚」。
5. **032/033 的隔离与失效代码不删除**，保留为**纵深防御**：若将来有人重新给私有工具配 TTL，用户隔离段与 epoch 仍在位，且守卫会立即拦下（见 D3/AC）。

### 不选 D 的补充

`PRAGMA data_version` 确实能感知「其它连接」的写入，但：
- 需让 `backend/agent/tools` 直接持有 `*sql.DB`，引入跨层依赖；
- Go `database/sql` 连接池复用下「同一连接既读又写」时该值不变，仍需 epoch 兜底 → 两套机制并存；
- 每次缓存读增加一次 PRAGMA 往返，抵消大部分缓存收益；
- 语义细节易踩坑，验证成本高，与「低风险」目标相悖。

**代价（如实记录）**：`GetTradingRecordStatistics` 每次全量加载该用户交易记录做 FIFO；`GetFollowedStocks` 带 `groupId` 时是 N+1 查询。个人数据量通常几十~几百条，且 Web UI 走自己的 `services` 层（不经工具缓存），影响面限于 Agent 工具调用。若未来确需恢复缓存，**前提是先建立可封闭的写入口通知机制**（A/C/D 之一），不得只把 TTL 调回去。

---

## 3. 决策

- **D1**：把 032 已建立的 `privateCacheScopeTools`（6 个私有读工具名单）接入 `cacheTTLForTool` **第 0 级硬闸**，与 033 的 `isWriteSideEffectTool` 并列；`isPrivateCacheScopedTool(name)` 命中即返回 0，**优先于精确表与组默认**。
  - **复用而非新增第二份名单**：单一事实来源，避免两份名单漂移；032 静态守卫 G6.2 / 033 静态守卫 G7.2「名单恰为 6 个」都不用改。
  - ⚠️ 必须拦住 `GetFollowedStocks`（TTL 来自 `GroupBase:60` 组默认，只改精确表会漏 —— 033 已踩过同型坑）。
- **D2**：从 `cacheTTLByTool` 精确表移除这 6 个工具的 TTL 行（避免「配了却不生效」的误导性配置），统一由硬闸判定。写工具硬闸、全局共享工具的 TTL 与 key 格式**一字不变**。`privateCacheScopeTools` 的注释从「可缓存工具集」订正为「涉及用户私有数据的工具集（034 起不缓存）」。
- **D3**：**保留** `privateCacheScopeTools` / `userScopeSegment` / `privateCacheEpoch` / `buildCacheKey` 的隔离与 epoch 分支，更新注释为「纵深防御：034 起私有数据不缓存；若误配 TTL，隔离与写后失效仍在位」。不删除，避免 032/033 静态守卫大面积失效（L-72）。
- **D4**：**跨批次兼容改造（L-72 要求）**。实施后 `go test ./backend/agent/tools/ -count=1` 全包实测共 **6 处 FAIL**（入场预估 4 处，多出的 2 处正是 L-72 提醒的「不能靠预估，必须全量重跑」）。逐项处理，不删断言、不放宽核心语义：
  1. 032 Go 守卫 `TestPrivateCacheScopeToolsAreCached`（断言名单工具 TTL>0）→ 改为断言 **TTL=0**，并注明名单保留为纵深防御；
  2. 032 Go 守卫 `TestCacheReadWriteIsolatedByUser`（直接调 `setCachedToolResult` 写私有工具，TTL=0 后写不进）→ 改为**直测 `buildCacheKey` 的用户隔离**（构造 key 而非依赖缓存读写入库），保留隔离证据且不再依赖 TTL；
  3. 032 集成测试 `TestInvokableRunCacheDoesNotLeakAcrossUsers` / `TestInvokableRunDesktopSharesCache` 的「应命中缓存」断言 → 改为「每次重新执行 handler 且结果按用户正确」；**核心隔离断言 `r2 == "uid=2"` 保留**；
  4. `tool_desc_trim_test.go` 的 `TestCacheTTLForToolPrecise` / `TestCacheTTLForToolGroupDefault` 两条「操作类查询 60s / GroupBase 60s」用例，改用**全局共享工具**做样例（精确表与组默认行为本身不变），并新增一条断言锁「6 个私有工具 TTL=0」；
  5. 032 负向 N11（移除隔离段 → 032 集成测试变红）在 TTL=0 后不可达 → 改为「移除 034 硬闸 → 034 集成测试变红」，保持负向验证仍是运行时证据；
  6. 032/033 静态守卫、033 Go 守卫与负向：实施后**全量重跑**，逐个修（静态守卫无 TTL 断言，预计全绿）。
- **D5**：新增 034 Go 守卫（名单完整性、硬闸优先级、6 工具 TTL=0、组默认不漏、全局工具不受影响）+ 静态守卫 `guard_check.py` + 负向 `negative_check.py` + 实机 `live_check.py`。
- **D6**：桌面端 `app.go` / `frontend/wailsjs/` / `app_signal_monitor.go` **零 diff**。

---

## 4. 改动清单

| 文件 | 改动 |
|---|---|
| `backend/agent/tools/data_tools_cache.go` | `cacheTTLForTool` 第 0 级加 `isPrivateCacheScopedTool` 硬闸（复用 032 名单）；精确表移除 6 行；订正 032/033 注释为「纵深防御 + 034 起不缓存」口径 |
| `backend/agent/tools/tool_cache_external_write_integration_test.go` | **新增**：6 工具外部写可见性复现 + 用户隔离基线 + 全局缓存基线 |
| `backend/agent/tools/tool_cache_external_write_guard_test.go` | **新增**：Go 守卫（名单集合差、硬闸优先级、TTL=0、组默认、全局不受影响） |
| `backend/agent/tools/tool_cache_isolation_guard_test.go` | 改 `TestPrivateCacheScopeToolsAreCached` 语义为 TTL=0 |
| `backend/agent/tools/tool_cache_user_scope_integration_test.go` | 改 2 处「应命中缓存」断言与注释 |
| `.devflow/032-.../negative_check.py` | 改 N11 破坏目标为 034 硬闸 |
| `.devflow/034-.../00-design.md` / `08-archive.md` / `guard_check.py` / `negative_check.py` / `live_check.py` | 本批文档与四层验证脚本 |
| `.workbuddy/memory/MEMORY.md` / `2026-11-15.md` / `.devflow/memory/LESSONS.md` | 记忆回填（新增 L-73） |

---

## 5. 验收标准 AC

- **AC1** 6 个私有读工具 `cacheTTLForTool` 全部返回 0，且 `GetFollowedStocks`（组默认）不漏。
- **AC2** 154 个全局共享工具的 TTL 与缓存 key 格式不变；写工具硬闸（033）不受影响。
- **AC3** 034 集成测试修复前 6 红 / 1 红 / 1 绿，修复后全绿（含 6 子测试）。
- **AC4** 034 静态守卫全绿（含 G00 提取非空自检、集合差、完整失效面）。
- **AC5** 034 负向验证全绿：每个破坏用例都能被抓住，且校验「内容真变了」（L-58）、具备中断原子性（L-71）。
- **AC6** 实机验证：Web 服务进程级回归（双用户 HTTP 隔离 + 写后立即可见 + 清理）。
- **AC7** **032 静态守卫 37/37 + 负向 25/25、033 静态守卫 55/55 + 负向 28/28、两批 Go 守卫与集成测试全绿**（L-72 终检范围）。
- **AC8** `go build ./...` / `go vet` / `go test ./backend/agent/tools/` 全绿；桌面端 diff **0 行**；工作区既有无关改动不被误提交。

---

## 6. 风险与排除项

- **性能**：见 §2「代价」。本批不引入缓存替代方案，如需恢复须另立项并先解决写入口封闭性。
- **跨批次守卫语义变更**：D4 只调整「实现细节断言」（是否命中缓存），**不放宽任何隔离/正确性断言**；核心断言 `r2 == "uid=2"`、静态守卫 G4/G5/G6、负向 N1~N10 全部保留。改完必须全量重跑并在归档中逐项说明（L-72）。
- **epoch 成为不可达路径**：`getCachedToolResult` 在 TTL<=0 时提前 return，`buildCacheKey` 对私有工具不再被运行时调用。这是**有意保留的纵深防御**，不是死代码遗留；守卫仍锁住其实现，防止将来误配 TTL 时裸奔。
- **不改**：桌面端、Web handler / `services` / `data` 层写逻辑、GORM 配置、前端组件。
- **不立项**：需产品决策的 `prompt_templates` 语义重构、`chat_memory` NULL 认领；014 组件级大改欠账。
