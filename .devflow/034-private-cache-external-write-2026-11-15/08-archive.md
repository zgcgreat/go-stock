# 034 批次归档：私有读工具缓存的「外部写入口」可见性收口

- 批次目录：`.devflow/034-private-cache-external-write-2026-11-15/`
- 日期：2026-11-15
- 前置：032（缓存键用户隔离）、033（写工具不缓存 + 用户级 epoch 写后失效）
- 状态：**已闭环**（四层验证 + 两批历史回归 + 精确清单提交 + 提交后终检）

---

## 1. 起点与实测结论

### 1.1 033 记录的已知限制

> 交易记录经 Web UI 写入不走 `InvokableRun` → epoch 感知不到跨进程写，60s 内 Agent 仍可能读旧值（未修，需决策）。

本批**先实测真实边界，不照抄「交易记录」四个字**，结论是范围远超记录。

### 1.2 失效面实测（完整集合差）

6 个私有读工具 → 4 类私有表 → **至少 3 套写入口，全部不经过 `InvokableRun`**：

| # | 入口 | 证据 |
|---|---|---|
| 1 | Web HTTP handler → `backend/services` → `backend/data` | `/prompts/templates`、`/trades`、`/daily-operation-plans`、`/groups/:id/stocks`、`/stocks/trading-price`、`/prompts/legacy-*` 等 9+ handler；函数体级扫描命中 30 个写函数 |
| 2 | `backend/data/tool_*.go` 的 OpenAI 直连工具链 | `tool_registry.go` 的 `registerToolHandler` → `openai_tools.go:870` `toolHandlers[call.Name]` |
| 3 | 定时任务 / 后台 goroutine / 跨进程实例 / 运维直改 DB | `privateCacheEpoch` 是进程内 `map[uint]uint64`，只对本进程的 `InvokableRun` 可见 |

包依赖：`backend/agent/tools` → import `backend/data`，**反向不成立** → 所有写入口无法直接调 `bumpPrivateCacheEpoch`。

### 1.3 排除项（实测证伪）

- **越权写**：`data.StockDataApi.DeleteTradingRecord(id)` 无 `user_id` 过滤，但 Web 侧走 `services.TradingService.DeleteTradingRecord(id, userID)`（`trading_service.go:601` 带归属条件），`UpdateTradingRecord` 同；桌面 userID=0 单用户不过滤符合铁律 → **不成立**。
- 需产品决策项（`prompt_templates` 语义、`chat_memory` NULL 认领）、桌面端欠账 → 不立项。

### 1.4 私有工具名单完整性

221 个已分组工具 / 154 个 TTL>0 → 提取 `backend/data` + `backend/services` 中**函数体本身**做 `user_id` 过滤的 133 个方法名做交叉 → 初筛 23 命中 → 收紧后 11 → 剔除 `GetSettingConfig` / `NewFundApi` / `NewStockDataApi` 等配置与构造器误报（L-66 假阳性）→ **恰好 6 个，无遗漏**。

另实测：`GetSignalRecords` / `GetSignalStats` / `GetStockGroups` / `AiRecommendStocks` / `GetAIAnalysisHistory` 这 5 个同样按 userID 取数，但 TTL 本就为 0（不缓存），已被自然覆盖；不过它们**不在** 032 名单内，将来误配 TTL 会串味 → 034 新增集合差守卫补上。

### 1.5 运行时复现（修复前确定性证据）

`tool_cache_external_write_integration_test.go` 用注入式同名 wrapper：首次 `InvokableRun` 读 V1 → **直接改数据源**（模拟外部入口写库）→ 二次 `InvokableRun` 期望 V2。

```
修复前：6/6 子测试全红
  GetFollowedStocks / GetDailyOperationPlanList / GetTradingRecordList /
  GetTradingRecordStatistics / ListPromptTemplates / GetPromptTemplate
  → 全部「仍返回陈旧缓存 V1（期望 V2）」
  TestExternalWriteDoesNotBreakUserIsolation → 红
  TestExternalWriteGlobalToolStillCached   → 绿（基线）
修复后：全绿
```

---

## 2. 方案对比与选型

| 方案 | 覆盖 3 套入口 | 覆盖跨进程 | 复杂度 | 跨批次影响 |
|---|---|---|---|---|
| A 全写入口埋点 bump（epoch 下沉零依赖包） | ⚠️ 靠枚举，未来必漏 | ❌ | 中 | 小 |
| **B（选中）私有读工具 TTL 强制 0** | ✅ 天然全覆盖 | ✅ | **极低** | 中（改 032 证据链） |
| C GORM 全局 AfterCreate/Update/Delete 回调 | ✅ 走 GORM 的都覆盖 | ❌ | 中高 | 小 |
| D SQLite `PRAGMA data_version` 拼进 key | ✅ | ✅ | 高 | 小 |

**选 B 的理由**：
1. 写入口集合**不可封闭**（3 套入口 / 30 写函数 / 多层转发 / 会持续新增），任何枚举方案都在和时间赛跑 —— L-70「完整失效面」的反面教材。
2. 进程内状态天然覆盖不了跨进程（SQLite 单文件可多实例、运维可直改库）。
3. 这 6 个工具是**低频、小数据量的用户私有查询**，Agent 端到端延迟由 LLM 推理主导；缓存它们已连续制造 032（跨用户串味）与 033（写后陈旧）两个缺陷 —— **缓存了不该缓存的东西**。
4. 最简、无新依赖、无新失败模式、可回滚。

**不选 D**：需让 `agent/tools` 持有 `*sql.DB`（跨层依赖）；连接池复用下「同一连接既读又写」`data_version` 不变，仍需 epoch 兜底；每次缓存读多一次 PRAGMA 抵消收益；语义坑多、验证成本高。

**代价（如实记录）**：`GetTradingRecordStatistics` 每次全量加载该用户交易记录做 FIFO；`GetFollowedStocks` 带 `groupId` 时是 N+1 查询。个人数据量通常几十~几百条，Web UI 走自己的 `services` 层（不经工具缓存），影响仅限 Agent 工具调用。**若未来要恢复缓存，前提是先建立可封闭的写入口通知机制**，不得只把 TTL 调回去。

---

## 3. 实施

### 3.1 主改动（`backend/agent/tools/data_tools_cache.go`）

- **复用** 032 的 `privateCacheScopeTools`（6 个工具名单）作为 `cacheTTLForTool` **第 0 级硬闸**：`isPrivateCacheScopedTool(name)` 命中即 `return 0`，优先于精确表与组默认。**不新增第二份名单**（单一事实来源，避免漂移）。
- 从 `cacheTTLByTool` 精确表移除这 6 个工具的 TTL 行（避免「配了却不生效」的误导性配置）。
- ⚠️ 硬闸必须压过**组默认**：`GetFollowedStocks` 的 TTL 原本来自 `GroupBase:60`，只改精确表会漏（033 已踩过同型坑）。
- **保留** `privateCacheScopeTools` / `userScopeSegment` / `privateCacheEpoch` / `buildCacheKey` 的隔离与 epoch 分支，注释订正为「纵深防御：034 起运行时不缓存；若误配 TTL>0，隔离与写后失效仍在位，守卫立即拦下」。不删除，避免两批静态守卫大面积失效（L-72）。
- 全局共享工具的 TTL 与 key 格式**一字不变**；033 写工具硬闸保持第 0 级优先。

### 3.2 跨批次兼容改造（L-72：改共享实现必须全量重跑历史批次）

实施后 `go test ./backend/agent/tools/ -count=1` 全包实测 **6 处 FAIL**（入场预估 4 处，多出的 2 处正是「不能靠预估」的证明）：

| # | 位置 | 原断言 | 改造 |
|---|---|---|---|
| 1 | 032 Go 守卫 `TestPrivateCacheScopeToolsAreCached` | 名单工具 TTL>0 | 改名 `...AreNotCached`，断言 **TTL=0** + 名单恰 6 个；注释说明语义反转 |
| 2 | 032 Go 守卫 `TestCacheReadWriteIsolatedByUser` | 走 `setCachedToolResult` 写私有工具 | 改为**直接操作缓存实例 + 用生产 `buildCacheKey` 构造 key**，绕开 TTL 门控，仍验证缓存层跨用户不串味 |
| 3 | 032 集成 `TestInvokableRunCacheDoesNotLeakAcrossUsers` | 用户 1 二次应命中缓存 | 改为「每次重新执行 handler 且结果按用户正确」；**核心隔离断言 `r2=="uid=2"` 原样保留** |
| 4 | 032 集成 `TestInvokableRunDesktopSharesCache` | 桌面应命中缓存（1 次） | 改为「每次执行 handler 且结果稳定」 |
| 5 | `tool_desc_trim_test.go` `TestCacheTTLForToolPrecise` | `GetTradingRecordList=60` | 改锁 `=0`；组默认样例换成全局工具 `QueryStockCodeInfo` |
| 6 | `tool_desc_trim_test.go` `TestCacheTTLForToolGroupDefault` | `GetFollowedStocks=60` | 新增「034 硬闸压过组默认」用例锁 `=0` |

**032 负向脚本**两处锚点随实现演进失效，一并修复：
- **N6**（私有工具移出名单）：名单行尾注释被改写 → 锚点改为「可选行尾注释」正则 `(?: [^\n]*)?`；
- **N11**（运行时负向证据）：TTL=0 后「移除隔离段」不再影响运行时 → 破坏目标改为**移除 034 硬闸**，断言 `TestExternalWriteMustBeVisibleToPrivateReadTools/GetFollowedStocks` 变红（顺带守住「只改精确表会漏组默认工具」）。

032 静态守卫 37 项、033 静态守卫 55 项**均无 TTL 断言，未改动、全绿**。033 Go 守卫 / 集成测试 / 负向 28 项全部保持原样且全绿。

---

## 4. 验证总账

| 层 | 结果 |
|---|---|
| 034 静态守卫 `guard_check.py` | **77/77**（G00 提取自检、实现/配置/名单/调用/测试资产层、G10 历史兼容修复层） |
| 034 负向 `negative_check.py` | **33/33**（12 个破坏用例 N1~N12，覆盖实现/配置/名单/纵深防御/调用/测试资产/**历史兼容**层；含基线 4 + 收尾 5） |
| 034 Go 守卫 `tool_cache_external_write_guard_test.go` | **7 条全绿**（含「源文件私有读候选 → 名单」集合差 + G00 自检） |
| 034 集成 `tool_cache_external_write_integration_test.go` | **3 条 / 6 子测试全绿**（修复前 6 红 + 1 红 + 1 绿） |
| 032 回归 | 静态守卫 **37/37**｜负向 **25/25**｜Go 守卫与集成全绿 |
| 033 回归 | 静态守卫 **55/55**｜负向 **28/28**｜Go 守卫与集成全绿 |
| 实机 `live_check.py` | **20/20**（8094 双用户隔离 + Web UI 写后可见 + **直改 DB 外部写入口实证** + 未认证 401 + 清理） |
| 编译 | `go build ./...` / `go vet` / `go test ./backend/agent/tools/` 全包 exit 0 |
| 桌面端 | `app.go` / `frontend/wailsjs/` / `app_signal_monitor.go` diff **0 行** |

### 4.1 负向验证抓到的守卫自身缺陷

- **N3 锚点因 gofmt 对齐空格变化未命中**（`\t"SearchFund":       300,` 实为 6 空格）→ 改用实际文本 → 33/33。这是 L-58「空破坏=假绿」的防护生效（`Breakage` 会直接报「锚点未命中」而不是静默通过）。
- **实机 L10/L11 假红**：交易记录列表 JSON 用 **PascalCase**（`ID` / `Price` / `StockCode`），脚本按小驼峰取字段得 `None` → 加 `field(row, *names)` 兼容两种口径 → 20/20。断言失败是脚本自身问题，不是链路缺陷（L-69「实机断言要区分链路贯通与字段名」）。
- **032 负向 N6 锚点过期**：见 §3.2，正则化后 25/25。
- 负向脚本带 **L-71 中断原子性**（启动快照 + SIGTERM/SIGINT/atexit 恢复 + 收尾逐字节比对），本次无残留。

### 4.2 证据口径（不夸大）

Agent 工具缓存的**确定性行为证据**由 Go 集成测试（真实走 `InvokableRun`）提供；工具调用由 LLM 决策，HTTP 层无法确定性触发指定工具 → **不以「发中文碰运气」当证据**。实机只做进程级回归 + 外部写入口存在性实证（Web UI 写 / 直改 DB 写后 HTTP 立即可见）。

---

## 5. 提交清单

- 特性：`.devflow/034-.../`（00-design / 08-archive / guard_check.py / negative_check.py / live_check.py）+ `backend/agent/tools/data_tools_cache.go` + 034 两个新测试文件 + 跨批次兼容的 3 个既有测试文件 + 032 负向脚本。
- 记忆：`.workbuddy/memory/MEMORY.md`、`2026-11-15.md`、`.devflow/memory/LESSONS.md`（新增 L-73）。
- 全程**精确清单 `git add -- <file>`**，未 `git add -A`、未 `git stash`；工作区既有无关改动未被误提交。

---

## 6. 已知限制与后续

- **性能代价**见 §2。恢复缓存需先解决写入口封闭性，另立项。
- 033 的 epoch 分支在正常运行下**不可达**（`getCachedToolResult` 在 TTL<=0 时提前 return）。这是**有意保留的纵深防御**，不是死代码遗留；守卫锁住其实现，防止将来误配 TTL 时裸奔。
- 本批未改：桌面端、Web handler / `services` / `data` 层写逻辑、GORM 配置、前端组件。
- 不立项（需产品决策）：`prompt_templates` 语义重构、`chat_memory` 71 行 NULL 认领；014 组件级大改欠账。

---

## 7. 清理

- 8094 服务已停（PID 16648，主动 kill）；`go-stock-web-034.exe` 已删。
- 测试用户 `n034usera` / `n034userb` / `n034probe` 及其数据残留 **0**；无 `data/users/` 私有分片残留。
- 8080 上用户自己的 `main.exe` **未误碰**。
