# 033 批次：工具结果缓存的「写语义」完整收口

> 范围：`backend/agent/tools/` 的工具结果内存缓存（032 同层）。
> 触发来源：032 顺带发现清单 ①② —— ① 4 个推送工具是写操作却继承 `GroupBase:60`；
> ② `GetDailyOperationPlanList` 60s TTL 导致 Agent 读到旧值。
> **桌面端零改动**（`app.go` / `frontend/wailsjs/` / `app_signal_monitor.go` 均无 diff）。

---

## 1. 入场实测（否决「凭记忆选题」）

### 1.1 全量枚举（Python 解析 `tool_groups.go` + `data_tools_cache.go`，复现三级查找）

| 项 | 实测值 |
|---|---|
| `toolGroupMap` 已分组工具 | **221** |
| `cacheTTLByTool` 精确配置 | 53 |
| `groupDefaultTTL` 组默认 | 8 组（`GroupCrypto` **未配置** → 落第 3 步返回 0） |
| TTL>0 的工具 | **158** |
| **TTL>0 且名称带写操作前缀** | **4**（且仅这 4 个） |

4 个全部来自 `GroupBase` 组默认 60s：
`SendDingDingMessage`｜`SendToDingDing`｜`SendFeishuMessage`｜`SendToFeishu`

`GroupBase` 里其余写操作都已被精确表设 0（`CleanupStockCodes` /
`CreateAiRecommendStocks` / `BatchCreateAiRecommendStocks` /
`SavePromptTemplate` / `DeletePromptTemplate` / `GetCurrentTime`）——
说明这是**逐个手工配置时的漏项**，不是设计意图。

### 1.2 副作用核实

`data_tools_wrapper.go:1408-1500`：4 个工具 handler 分别调
`data.NewDingDingAPI().SendToDingDing(...)` / `data.NewFeishuAPI().SendToFeishu(...)`
→ **真实外部 HTTP 写**。而 `InvokableRun:198-201` 缓存命中直接 `return cached`，
**handler 完全不执行** → 60s 内同一 message 第二次推送是**静默失败**（返回上次的「成功」）。

### 1.3 写后失效机制核实

全仓 grep `resetToolResultCache` / `Del` / `Invalidate` / `Clear()`：
**唯一实现是测试用的 `resetToolResultCache()`**，生产链路**没有任何写后失效**。

`data_tools_wrapper.go` 已注册 **31 个写工具**，其中 9 个会改变 6 个私有读工具的返回值：

| 私有读工具（TTL） | 对应 Agent 写工具 |
|---|---|
| `GetFollowedStocks`(60，组默认) | `FollowStock`｜`AddStockToGroup`｜`RemoveStockFromGroup`｜`BatchMoveStocksToGroup` |
| `GetDailyOperationPlanList`(60) | `AddDailyOperationPlan`｜`UpdateDailyOperationPlan`｜`UpdateDailyOperationPlanStatus` |
| `ListPromptTemplates`(300) / `GetPromptTemplate`(300) | `SavePromptTemplate`｜`DeletePromptTemplate` |
| `GetTradingRecordList`(60) / `GetTradingRecordStatistics`(60) | **无 Agent 写路径**（经 Web UI 写入，跨进程，本批不覆盖） |

### 1.4 运行时复现（集成测试，注入式同名 wrapper，不触发真实副作用）

新增 `tool_cache_write_semantics_integration_test.go`，修复前实测：

```
--- FAIL: TestWriteToolMustNeverBeCached
    handler 实际执行 1 次（期望 2 次）—— 日志出现 "cache hit"
--- FAIL: TestWriteMustInvalidatePrivateReadCache
    写操作后仍返回 "模板列表V1"（期望 "模板列表V2"）
--- PASS: TestWriteDoesNotInvalidateGlobalSharedToolCache  ← 基线，修复后必须保持 PASS
```

→ **两个真缺陷，同根因：缓存层不区分写语义。** 不是理论推演。

### 1.5 本批不做（边界）

- `GetTradingRecordList/Statistics` 的跨进程陈旧：写路径不经 `InvokableRun`，
  用户态失效机制无法覆盖 → 记为已知限制，文档说明，不改表结构、不加轮询。
- 桌面端 OKX 信号自动交易无派发路径（`app_signal_monitor.go:71`）→ **桌面端铁律，不动**。
- `backend/db/chat_memory.go:28-41` 死代码 → 零调用，低价值。
- `prompt_templates` 语义重构 / `chat_memory` 71 行 NULL → **需产品决策**。
- MCP 动态工具（`EnableMCPServer` 等）：在 `GroupOperations`（默认 0），且动态工具
  不注册进 `toolGroupMap` → 天然 TTL=0，不在名单内。

---

## 2. 设计决策

### D1 写工具 TTL 强制 0 —— 用「显式名单优先」而非「再补 4 行精确配置」

只给 4 个推送工具补 `cacheTTLByTool[name]=0` 能修当前 bug，但**防不住复发**：
下次有人往 `GroupBase` 加写工具、或调组默认，又会漏。

**方案**：新增 `writeSideEffectTools`（当前 31 个已注册写工具）+
`isWriteSideEffectTool(name)`，在 `cacheTTLForTool` **最前面**判定：

```go
func cacheTTLForTool(name string) int {
    // 0. 写操作一律不缓存（优先于精确表与组默认，防新增工具漏配）
    if isWriteSideEffectTool(name) { return 0 }
    // 1. 精确配置 → 2. 组默认 → 3. 返回 0
}
```

同时在 `cacheTTLByTool` 里给 4 个推送工具显式写 0（可读性 + 双保险）。
**守卫用集合差**：从 `data_tools_wrapper.go` 提取全部 `NewDataToolWrapper*` 工具名 →
写前缀筛选 → 要求每个候选都在 `writeSideEffectTools` 里（L-19/纪律 1）。

### D2 写后失效 —— 用户级 epoch（generation），只作用于私有工具

`freecache` 不支持按前缀删除/枚举 key，`Clear()` 会连带清掉 158 个公共工具缓存
（F10 3600s / 财报 300s），且跨用户互相影响 → **不可用**。

**方案**：维护 `privateCacheEpoch map[uint]uint64`（`sync.RWMutex` 保护），
写工具 `err == nil` 成功后 `bumpPrivateCacheEpoch(userID)`；
`buildCacheKey` 在**私有工具分支**把 epoch 拼进用户段：

```
修复后私有工具 key：<工具名>|u:<用户段>@<epoch>|<参数 JSON>
  用户段：userID=0 → "shared"，>0 → "<id>"
全局共享工具 key：<工具名>|<参数 JSON>   ← 保持 032 的格式，一字不变
```

旧 epoch 的条目自然不可达，由 freecache 的 TTL/LRU 回收，无需主动删除。
`resetToolResultCache()` 同步清 epoch map（测试隔离）。

**为什么按用户而不是全局**：用户 A 写操作不应让用户 B 的私有缓存失效
（032 刚建立的隔离边界不能被 033 反向打破）。

### D3 不破坏 032 的两条铁律

- 全局共享工具 key 格式**不变** → `TestBuildCacheKeyGlobalToolUnchanged` 保持全绿；
  新增断言「epoch 变化后全局工具 key 仍完全相同」。
- 缓存调用点仍传 `agentUserID(ctx)` → 032 的 `TestCacheCallSitesPassUserID`
  **不改一处**，bump 单独调一次 `agentUserID(ctx)`，避免动 032 守卫锁定的文本。

### D4 桌面 userID=0 同样生效

epoch map 的 key 是 `uint`，0 是合法键（桌面/飞书机器人/恢复链路的单用户域）。
桌面端写后让私有读缓存失效是正确行为；`app.go` 等桌面文件零改动。

### D5 失败语义

- `err != nil` → 不 bump（数据可能未变）。
- handler 返回「校验失败」字符串但 `err=nil`（如「消息内容不能为空」）→ 会 bump，
  代价只是多一次重新查库，**无害**，选择保守（fail-safe 方向：宁可多失效，不可少失效）。

---

## 3. 改动清单

| 文件 | 改动 |
|---|---|
| `backend/agent/tools/data_tools_cache.go` | 新增 `writeSideEffectTools` + `isWriteSideEffectTool`；`cacheTTLForTool` 增加第 0 级判定；4 个推送工具精确表补 0；新增 epoch map / `bumpPrivateCacheEpoch` / `privateCacheEpochFor`；`buildCacheKey` 私有分支拼 epoch；`resetToolResultCache` 同步清 epoch |
| `backend/agent/tools/data_tools_wrapper.go` | `InvokableRun` 在 `err==nil` 且是写工具时 bump epoch（**只加 3 行，不动 032 的两个缓存调用点**） |
| `backend/agent/tools/tool_cache_write_semantics_integration_test.go` | **新增**（入场已写）3 条运行时集成测试 |
| `backend/agent/tools/tool_cache_write_semantics_guard_test.go` | **新增** Go 守卫：名单完整性 / 写工具 TTL=0 / epoch 单调 / 全局 key 不受 epoch 影响 / 私有 key 随 epoch 变化 / 桌面 0 生效 |
| `.devflow/033-.../guard_check.py` | 静态守卫（G0 提取自检 + 集合差 + 失效面覆盖） |
| `.devflow/033-.../negative_check.py` | 负向验证（破坏用例 + 恢复 + 基线 + 收尾） |
| `.devflow/033-.../live_check.py` | 实机：Web 服务启动 + 健康检查 + 032 隔离回归 + 提示词写后立即可见 |
| `.devflow/033-.../00-design.md` / `08-archive.md` | 文档 |
| `.workbuddy/memory/*` / `.devflow/memory/LESSONS.md` | 记忆回填 |

**不做**：`app.go`｜`frontend/wailsjs/`｜`app_signal_monitor.go`｜任何前端源码｜任何 DB schema。

---

## 4. 验收标准

- **AC1** 4 个推送工具（及全部 31 个写工具）`cacheTTLForTool == 0`，且**不依赖**精确表/组默认的巧合。
- **AC2** 相邻两次同参数调用写工具，handler **执行 2 次**（运行时证据）。
- **AC3** 写工具成功后，私有读工具**重新执行 handler** 拿到新值（运行时证据）。
- **AC4** 全局共享工具 key 与缓存命中行为**完全不受写操作影响**（032 铁律回归）。
- **AC5** 用户 A 写操作**不影响**用户 B 的私有读缓存命中（032 隔离边界不被反向打破）。
- **AC6** 桌面 `userID=0` 同样写后失效；`app.go` / `frontend/wailsjs/` / `app_signal_monitor.go` **0 行 diff**。
- **AC7** 守卫自己过负向验证：人为破坏（移除第 0 级判定 / 去掉 epoch / 全局工具也加 epoch /
  写工具漏出名单 / 调用点不 bump）**必须变红**；恢复后全绿。
- **AC8** `go build ./...` + `go vet` + 032 全部守卫（37/37、25/25、Go 12 条）保持全绿。

---

## 5. 风险与缓解

| 风险 | 缓解 |
|---|---|
| epoch 引入共享可变状态 + 并发 | `sync.RWMutex`；写入只在 `InvokableRun` 成功路径；读用 RLock；集成测试覆盖并发不变量（epoch 单调） |
| epoch 让同一用户全部私有缓存一起失效（写模板连带自选股重查） | 写操作低频；失效只是一次查库，不是错误；比 `Clear()` 清 158 个公共条目的代价小得多 |
| 改 `buildCacheKey` 破坏 032 守卫 | 全局分支**一字不改**；新增断言锁死；032 全部守卫在提交后终检中重跑 |
| 写名单将来漂移 | 守卫做 `data_tools_wrapper.go` 写前缀集合差；名单自身加「非空 + 与源文件一致」自检 |
| 跨进程写入（Web UI 改交易记录）仍读到旧值 | **明确记为已知限制**，不假装修好；文档与归档如实写明 |
| freecache 旧 epoch 条目占内存 | 8MB LRU + 原 TTL 到期自动回收；不主动 Del |

---

## 6. 验证分层口径

| 层 | 证据类型 | 覆盖 |
|---|---|---|
| 静态守卫 | 文本 + 集合差 | 名单完整性、第 0 级判定、epoch 实现、调用点 bump、桌面零 diff |
| 负向验证 | 人为破坏必须 FAIL | 完整失效面（含「守卫只锁实现层、不锁调用层」的 L-70 复发检查） |
| Go 守卫 + 集成测试 | 运行时（注入式同名 wrapper） | AC2/AC3/AC4/AC5 + 032 回归 |
| 实机 | 真实 Web 进程 HTTP | 服务可启动、032 隔离回归、提示词写后立即可见、清理 |
| 提交后终检 L-64 | 已提交态重跑 | 守卫 + 负向 + Go + build/vet + 桌面 diff |

> Agent 工具缓存的**确定性运行时证据**由 Go 集成测试提供：工具调用由 LLM 决策，
> HTTP 层无法确定性触发指定工具，故不以「发一句中文让 Agent 碰巧选工具」当证据。
> 实机层负责进程级回归与清理，不冒充工具层证据。
