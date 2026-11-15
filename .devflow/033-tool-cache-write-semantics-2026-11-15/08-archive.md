# 033 批次：工具结果缓存的「写语义」完整收口

> 范围：`backend/agent/tools/` 的工具结果内存缓存（032 同层）。
> 触发来源：032 顺带发现清单 ①②。
> **桌面端零改动**（`app.go` / `frontend/wailsjs/` / `app_signal_monitor.go` 均无 diff）。

---

## 1. 入场实测（否决「凭记忆选题」）

| 项 | 实测值 |
|---|---|
| `toolGroupMap` 已分组工具 | **221** |
| `cacheTTLByTool` 精确配置 | 53（改后 57） |
| `groupDefaultTTL` 组默认 | 8 组（`GroupCrypto` **未配置** → 落第 3 步返回 0） |
| TTL>0 的工具 | **158** |
| **TTL>0 且名称带写操作前缀** | **4，且仅这 4 个** |

4 个全部来自 `GroupBase` 组默认 60s：
`SendDingDingMessage`｜`SendToDingDing`｜`SendFeishuMessage`｜`SendToFeishu`

`GroupBase` 里其余写操作都已被精确表设 0 → 这是**逐个手工配置时的漏项**，不是设计意图。

**副作用核实**：`data_tools_wrapper.go:1408-1500`，4 个 handler 分别调
`data.NewDingDingAPI().SendToDingDing(...)` / `data.NewFeishuAPI().SendToFeishu(...)`，
是真实外部 HTTP 写。`InvokableRun:198-201` 缓存命中直接 `return cached`，
**handler 完全不执行** → 60s 内同一 message 第二次推送**静默失败**（返回上次的「成功」）。

**写后失效机制核实**：全仓 grep `resetToolResultCache` / `Del` / `Invalidate` / `Clear()`，
唯一实现是**测试用**的 `resetToolResultCache()`，生产链路**没有任何写后失效**。

`data_tools_wrapper.go` 已注册 **31 个写工具**，其中 9 个会改变 6 个私有读工具的返回值：

| 私有读工具（TTL） | 对应 Agent 写工具 |
|---|---|
| `GetFollowedStocks`(60，组默认) | `FollowStock`｜`AddStockToGroup`｜`RemoveStockFromGroup`｜`BatchMoveStocksToGroup` |
| `GetDailyOperationPlanList`(60) | `AddDailyOperationPlan`｜`UpdateDailyOperationPlan`｜`UpdateDailyOperationPlanStatus` |
| `ListPromptTemplates`(300) / `GetPromptTemplate`(300) | `SavePromptTemplate`｜`DeletePromptTemplate` |
| `GetTradingRecordList`(60) / `GetTradingRecordStatistics`(60) | **无 Agent 写路径**（经 Web UI 写入，跨进程，本批不覆盖） |

### 运行时复现（修复前，注入式同名 wrapper，不触发真实副作用）

```
--- FAIL: TestWriteToolMustNeverBeCached
    handler 实际执行 1 次（期望 2 次）—— 日志出现 "cache hit"
--- FAIL: TestWriteMustInvalidatePrivateReadCache
    写操作后仍返回 "模板列表V1"（期望 "模板列表V2"）
--- PASS: TestWriteDoesNotInvalidateGlobalSharedToolCache  ← 基线
```

→ **两个真缺陷，同根因：缓存层不区分写语义。** 不是理论推演。

---

## 2. 设计决策

### D1 写工具 TTL 强制 0 —— 「显式名单优先」而非「再补 4 行精确配置」

只给 4 个推送工具补精确 0 能修当前 bug，但**防不住复发**（下次有人往 `GroupBase`
加写工具、或调组默认，又会漏）。新增 `writeSideEffectTools`（31 个已注册写工具）+
`isWriteSideEffectTool`，在 `cacheTTLForTool` **最前面**作为第 0 级硬闸：

```go
func cacheTTLForTool(name string) int {
    if isWriteSideEffectTool(name) { return 0 }   // 0. 防复发硬闸
    // 1. 精确配置 → 2. 组默认 → 3. 返回 0
}
```

同时在精确表里给 4 个推送工具显式写 0（可读性 + 双保险）。
守卫做 `data_tools_wrapper.go` 写前缀候选 → 名单的**集合差**。

### D2 写后失效 —— 用户级 epoch

`freecache` 不支持前缀删除/枚举 key；`Clear()` 会连带清掉 158 个公共工具缓存
（F10 3600s / 财报 300s）且跨用户互相影响 → **不可用**。

维护 `privateCacheEpoch map[uint]uint64`（`sync.RWMutex`），写工具 `err==nil` 成功后
`bumpPrivateCacheEpoch(userID)`；`buildCacheKey` 在**私有工具分支**把 epoch 拼进用户段：

```
私有工具 key：<工具名>|u:<用户段>@<epoch>|<参数 JSON>
  用户段：userID=0 → "shared"，>0 → "<id>"
全局共享工具 key：<工具名>|<参数 JSON>   ← 自 032 起一字不变
```

旧 epoch 条目自然不可达，由 freecache TTL/LRU 回收，无需主动删除。
`resetToolResultCache()` 同步清 epoch map（测试隔离）。
**按用户分代而非全局**：用户 A 写操作不应让用户 B 的私有缓存失效
（032 刚建立的隔离边界不能被 033 反向打破）。

### D3 不破坏 032 的两条铁律

- 全局共享工具 key 格式**不变** → `TestBuildCacheKeyGlobalToolUnchanged` 保持全绿，
  新增「epoch 变化后全局 key 仍完全相同」断言。
- 缓存调用点仍传 `agentUserID(ctx)` → 032 的 `TestCacheCallSitesPassUserID`
  **一处未改**；bump 单独调一次 `agentUserID(ctx)`，避免动守卫锁定的文本。

### D4 桌面 userID=0 同样生效

epoch map 的 key 是 `uint`，0 是合法键（桌面 / 飞书机器人 / Agent 恢复链路单用户域）。
桌面端写后让私有读缓存失效是正确行为；桌面文件零改动。

### D5 失败语义

`err != nil` → 不 bump（数据可能未变）。handler 返回「校验失败」字符串但 `err=nil`
（如「消息内容不能为空」）→ 会 bump，代价只是多一次查库，**无害**；
方向选择 fail-safe（宁可多失效，不可少失效）。

---

## 3. 改动清单（源码 2 改 2 增）

| 文件 | 改动 |
|---|---|
| `backend/agent/tools/data_tools_cache.go` | +`sync`；4 个推送工具精确表补 0；新增 `writeSideEffectTools`(31) + `isWriteSideEffectTool`；`cacheTTLForTool` 加第 0 级判定；新增 epoch map / `bumpPrivateCacheEpoch` / `privateCacheEpochFor`；`buildCacheKey` 私有分支拼 epoch；`resetToolResultCache` 同步清 epoch |
| `backend/agent/tools/data_tools_wrapper.go` | `InvokableRun` 在 `err==nil` 且是写工具时 bump epoch（**+6 行，两个 032 缓存调用点未动**） |
| `backend/agent/tools/tool_cache_write_semantics_integration_test.go` | **新增** 3 条运行时集成测试 |
| `backend/agent/tools/tool_cache_write_semantics_guard_test.go` | **新增** 12 条 Go 守卫（集合差 / 硬闸 / 调用层 / epoch / 全局 key / 桌面 0） |
| `.devflow/033-.../` | `00-design.md`｜`guard_check.py`(55 项)｜`negative_check.py`(11 破坏)｜`live_check.py`(16 项)｜本归档 |
| `.workbuddy/memory/*`｜`.devflow/memory/LESSONS.md` | 记忆回填（L-71） |

**未做**：`app.go`｜`frontend/wailsjs/`｜`app_signal_monitor.go`｜任何前端源码｜任何 DB schema。

---

## 4. 验证总账

| 层 | 结果 | 说明 |
|---|---|---|
| 静态守卫 | **55/55** | G00 提取自检 5 项 + G1 集合差 + G2 第 0 级硬闸 + G3 epoch + G4 key + G5 调用层 + G6 测试资产 + G7 032 回归 + G8 桌面零 diff + G9 文档 |
| 负向验证 | **28/28** | 11 个破坏用例 N1~N11 + 3 基线 + 11 恢复 + 3 收尾；**每个破坏都校验内容真变了** |
| Go 守卫 | **12 条全绿** | `tool_cache_write_semantics_guard_test.go` |
| Go 集成测试 | **3 条全绿** | 修复前 2 红 1 绿 → 修复后 3 绿 |
| 032 回归 | **37/37 + 25/25 + Go 12 条全绿** | 隔离段 / 全局 key / 调用点全部保持 |
| 实机 | **16/16** | 真实 Web 进程（8093）健康检查 + 双用户隔离回归 + 写后 HTTP 立即可见 + 未认证 401 + 清理 |
| 编译 / vet | exit 0 | `go build ./...`｜`go vet` 三包｜`go test ./backend/agent/tools/` 全包 8.8s |
| 桌面端 diff | **0 行** | `app.go` / `frontend/wailsjs/` / `app_signal_monitor.go` |

### 负向验证覆盖的完整失效面（L-70 正面应用）

| 用例 | 破坏 | 变红的判定 |
|---|---|---|
| N1 | 名单移除 4 个推送工具 | 033 守卫 + Go 名单集合差 |
| N2 | 删除 `cacheTTLForTool` 第 0 级硬闸 | 033 守卫 + Go 硬闸断言 |
| N3 | `InvokableRun` 移除写后 bump | 033 守卫 + Go 调用层 + **集成测试** |
| N4 | 私有 key 去掉 epoch | 033 守卫 + 集成测试 + Go key 断言 |
| N5 | 全局工具 key 也拼 epoch | 033 守卫 + Go 全局 key + **集成测试** |
| N6 | 名单加入未注册幽灵工具 | 033 守卫 + Go 名单无漂移 |
| N7 | reset 不清 epoch | 033 守卫 |
| N8 | bump 改成全局单键 | 033 守卫 + Go epoch 按用户单调 |
| N9 | bump 调用点硬编码 0 | 033 守卫 + Go 调用层 |
| N10 | **032** 缓存读调用点硬编码 0 | **032** 守卫 + 032 Go 调用点守卫 |
| N11 | 集成测试移除一条 | 033 守卫 |

### 脚本自身缺陷（本轮实测抓到）

1. **负向脚本首次运行被 SIGTERM 中断，留下两处破坏残留** —— 累计 `go test`
   超过 Bash 默认 120s 超时 → 进程被 kill，`Breakage.__exit__` 未执行；
   下次运行基线全 FAIL，且 N8/N10 锚点因文件已被改而「未命中」。
   **修法**：脚本启动前对 3 个会被改的源码做内存快照，注册
   `signal.SIGTERM/SIGINT` handler + `atexit`，中断时无条件恢复；
   并把 Bash 超时显式调到 600s。→ 新增教训 **L-71**。
2. `atexit` 恢复会重写文件内容（内容逐字节相同，git 视为未变），需在脚本头注明快照口径。
3. 破坏锚点必须用**文件实际内容**（gofmt 之后）—— 本次 4 个推送工具补 0 后
   对齐空格由 gofmt 改过，锚点按格式化后的文本写。

### 跨批次影响：032 负向脚本锚点过期（已由 033 修复）

033 改了 `buildCacheKey`（私有分支加 epoch），且 `gofmt -w` 重排了
`privateCacheScopeTools` 的对齐空格 → **032 负向脚本 4 个固定文本锚点全部失效**
（N4 缓存键去掉隔离段 / N6 移出名单 / N7 全局工具加用户段 / N11 集成测试负向），
提交后终检实测 032 负向 **17/25**。这不是 032 隔离回归（032 静态守卫 37/37、
Go 守卫、集成测试都全绿），而是**破坏夹具按旧代码形状写死**（L-66/L-68 同族）。

修法（`.devflow/032-.../negative_check.py`）：
- `apply_break` 支持 `re:` 前缀正则锚点（`re.subn` + lambda 返回 new，避免反斜杠被当组引用）；
- N4/N7/N11 用 `\tscope := ""\n\tif isPrivateCacheScopedTool\(...\) \{\n(?:\t\t.*\n)*?\t\}`
  匹配 if 块，**不再依赖块内实现行**（将来 034 再加逻辑也不会失效）；
- N6 用 `\s+` 容忍 gofmt 对齐空格变化；
- 脚本头注明锚点口径变更原因。
修复后 032 负向重跑 **25/25 全绿**。

### 证据口径（不夸大）

Agent 工具缓存的**确定性运行时证据**由 Go 集成测试提供（真实走 `InvokableRun`）。
工具调用由 LLM 决策，HTTP 层无法确定性触发指定工具，
故**不以「发一句中文让 Agent 碰巧选工具」当证据**；
实机层只负责进程级回归与清理，不冒充工具层证据。

---

## 5. 本批不做 / 已知限制（如实记录）

- **已知限制**：`GetTradingRecordList` / `GetTradingRecordStatistics` 的数据经 Web UI 写入，
  **不经过 `InvokableRun`** → 用户态 epoch 机制无法感知跨进程写入，
  60s 内 Agent 仍可能读到旧值。本批**不假装修好**，不改表结构、不加轮询。
  若后续要收口，需引入进程间失效广播或把这两个工具 TTL 调 0（产品/性能决策）。
- **032 顺带发现余项**（未修，已入 MEMORY）：桌面端 OKX 信号自动交易无派发路径
  （`app_signal_monitor.go:71`，桌面铁律不动）｜`backend/db/chat_memory.go:28-41`
  `GetChatMemoryList` 无 user_id 过滤（零调用死代码）。
- **需产品决策**：`prompt_templates` 语义重构｜`chat_memory` 71 行 NULL 归属认领。
- MCP 动态工具（`EnableMCPServer` 等）不在 `toolGroupMap`、天然 TTL=0，不在名单内。

---

## 6. 提交与清理

- 特性提交：精确清单（仅 033 的 8 个文件），禁 `git add -A`。
- 记忆提交：独立一笔。
- 提交后终检（L-64）：已提交态重跑 033 守卫 55/55、负向 28/28、032 守卫 37/37、
  Go 全量、build/vet、桌面 diff 0 行。
- 运行时清理：`go-stock-web-033.exe` 已删、8093 已停（主动 kill，后台任务 exit 1 属预期）、
  测试用户 `n033usera/n033userb` 残留 0、`C:/tmp` 无 033 残留；
  8080 上用户自己的 `main.exe` **未误杀**。
