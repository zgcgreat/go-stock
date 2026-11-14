# 032 批次：Agent 工具层用户隔离收口（信号工具 userID 漏接 + 工具缓存键跨用户串味）

> 范围：Agent 工具层（`backend/agent/tools/`）与 data 层工具（`backend/data/tool_*.go`）的
> 用户隔离缺口收口 + `signal_record` 表语义口径澄清。
> 触发来源：031 收尾后的 027/028 遗留盘点 → 316 条 protected 路由集合差扫描（0 缺陷）
> → 转入**工具层**（路由之外的第二套鉴权面）深挖。
> 桌面端零改动（`app.go` / `frontend/wailsjs/` / `app_signal_monitor.go` 均无 diff）。

---

## 1. 入场实测：为什么选这一批

031 收尾后盘点 027/028 遗留，逐项用**实测**（而非记忆）复核：

| 遗留项 | 实测结论 | 是否立项 |
|---|---|---|
| `prompt_templates` 的 `is_public`/`user_id=0` 语义重构 | 两分支在 Web 库**各有生产入口**（桌面 `AddPrompt(prompt,0)` 落 user_id=0；Web handler 直接写 `IsPublic`），当前库恰好 0 行是**数据现象**不是「无写入路径」→ 语义重构需产品决策 | 否（需产品决策） |
| `chat_memory` 71 行 NULL 归属认领 | 71 行对 Web **不可见**（`user_id = ?` 匹配不到 NULL）→ 不构成越权；认领需产品决策 | 否（需产品决策） |
| `ai_config` 4 对「同 key 不同名」 | **已自然消解**：`aiConfigContentEqual` 全不满足（差异在 model_name/max_tokens/thinking/base_url 等实质字段）→ 现存数据本就合法必须保留 | 否（已消解，仅补注释） |
| `signal_record` 拆「信号事实 vs 用户可见性」 | **前提被证伪**（详见 §3）→ 降级为口径澄清 | 部分（只改注释） |
| **Agent 工具层 userID 漏接** | **真缺陷**（详见 §2） | **是** |

同时做了一次 **316 条 protected 路由的完整集合差扫描**（`handlers` → `server.go` → `data` 层）：
**隔离完好 316 / 真缺陷 0**。说明 HTTP 路由层已收敛，剩余风险在**工具层**（第二套鉴权面）。

---

## 2. 缺陷 A：信号工具硬编码 userID=0（Web 普通用户可读全库信号流水）

### 证据链

```
internal/handlers/ai_handler.go:398   AgentChat（protected，任意登录用户可调）
  → backend/agent/agent_api.go:483    tools.WithAgentMeta(ctx, AgentMeta{UserID: req.UserID})
    → backend/agent/agent.go:913      buildStaticTools() 装配 tools.GetAllDataTools()
      → backend/agent/tools/data_tools_wrapper.go:7698  "GetSignalRecords"  ← NewDataToolWrapper（无 ctx）
        → :7748  data.NewSignalRecordService().GetSignalRecordPage(*query, 0)   ← 硬编码 0
```

`GetSignalRecordPage` 的 `ApplyUserFilter(q, 0)` 在 userID=0 时**跳过过滤** →
返回**全库**信号流水（含他人监控的标的、命中说明、价格、信号族）。

同样问题在 `backend/data/tool_signal_record.go:35` / `:118`（data 层工具链，
`ctx.UserID` 已在 `ToolContext` 里可用，只是没用）。

### 修法

- 两处改为 `NewDataToolWrapperWithCtx` + `agentUserID(ctx)`（`data_tools_wrapper.go`）
- data 层改为 `ctx.UserID`（`tool_signal_record.go`）
- 两条工具加入 014 批次既有守卫的 `mustPassUserIDTools` 白名单

---

## 3. 缺陷 B：工具结果缓存键不含 userID（跨用户串味 = 隔离在缓存层被击穿）

### 这是本批最重要的发现

`backend/agent/tools/data_tools_cache.go` 的缓存键：

```go
func buildCacheKey(toolName, argsJSON string) string {   // 修复前
    return fmt.Sprintf("%s|%s", toolName, args)
}
```

**不含 userID**。而 `InvokableRun`（`:195` 读 / `:207` 写）**无条件**走缓存。

于是：工具本身**已正确按 userID 隔离**（data 层走 `ApplyUserFilter`），
但用户 A 调用过一次后结果进了缓存，用户 B 用**同样的参数**再调一次
→ **命中 A 的缓存条目** → 直接拿到 A 的私有数据。
**data 层的隔离在缓存层被击穿。**

### 受影响的 6 个工具（TTL>0 且返回值含用户私有数据）

| 工具 | TTL | 数据源表 |
|---|---|---|
| `GetFollowedStocks` | 60（**组默认** GroupBase） | `followed_stock` + `group_stock_info` |
| `GetDailyOperationPlanList` | 60 | `daily_operation_plan` |
| `GetTradingRecordList` | 60 | `trading_records` |
| `GetTradingRecordStatistics` | 60 | `trading_records` |
| `ListPromptTemplates` | 300 | `prompt_templates` |
| `GetPromptTemplate` | 300 | `prompt_templates`（全文） |

> ⚠️ `GetFollowedStocks` 的 TTL 来自**组默认**（`GroupBase:60`），不在精确表里 ——
> 只扫 `cacheTTLByTool` 精确表会**漏掉它**。这是本项最容易漏的点。

其余 142 个 TTL>0 的工具经逐一核实均为**全局共享**（行情/财报/榜单/日历等无 user_id 维度），
**不动**（否则公共数据按用户各存一份，内存 ×N）。

### 修法

`buildCacheKey` 改为三段式，**仅私有工具**插入 userID 隔离段：

```
<工具名>|<用户段>|<参数 JSON>
用户段：userID=0 → "u:shared"（桌面/机器人/恢复链路，单用户语义）
        userID>0 → "u:<id>"
```

- 新增 `privateCacheScopeTools`（6 个）+ `isPrivateCacheScopedTool` + `userScopeSegment`
- `getCachedToolResult` / `setCachedToolResult` 签名加 `userID uint`
- `InvokableRun` 两个调用点传 `agentUserID(ctx)`
- **全局工具的 key 格式保持不变**（历史缓存条目不失效，命中率不塌）

### 前提核实：桌面 userID=0 与 Web userID=0 会不会撞号？

| 环节 | 证据 |
|---|---|
| 桌面端恒 0 | `app_common.go:380/459` 调 `ChatWithContext` 不传 `UserID` → 零值 0 |
| Web 端恒 >0 | `auth_middleware.go:148` `GenerateToken(user.ID)`，`models/user.go:10` 自增主键从 1 起 |
| Web 无匿名降级 | AI 路由挂 `protected` 组强制 `AuthRequired()`，无 token 直接 401；`AuthOptional` 全仓未挂任何路由 |
| 例外（已确认安全） | `agent_resume.go:66`（恢复链路）与 `feishu_bot.go:399`（机器人）不传 UserID → 恒 0，与桌面同属「单用户语义」，不会与 Web 真实用户撞号 |

---

## 4. `signal_record` 表语义澄清（027 遗留降级项）

### 前提被证伪

原假设「信号是市场客观事实，值对所有用户相同 → 应事实共享 + 可见性关联表」。
实测**证伪**：`minScore`（共振路数门槛）是**用户私有配置**
（`signalMonitor.ts:827→834→853` → `calc.ts:2040,2042`，localStorage key 带 `u:<userId>:` 前缀），
参与信号**入选判定**。用户 A（4 路）与用户 B（7 路）对**同一根 K 线**会得出不同结论 ——
共享模型只能选「都看到」或「都看不到」，两者都不对。
另有 `families`/`klt`（per-user）与监控起点（前端内存 baselines，决定「只上报比上次基线更新的信号」）。

**结论**：本表是「**用户监控实例流水**」，不是市场事实表；按 user_id 物理隔离是**语义正确**的，
不是冗余存储。027 遗留降级为口径澄清，不改表结构。

### 附带订正：`At` 字段注释是错的

原注释「命中时刻（墙钟毫秒），用于排序与未读角标」—— 实测**两者都不对**：
- 排序用的是 `bar_time`（`signal_record_api.go:212` / `:316` 的 `ORDER BY bar_time`）
- 未读角标是**前端内存计数**（`SignalMonitorPanel.vue:160` 的 `state.newCount`），与本字段无关
- 唯一消费方是 AI 工具的 Markdown 时间列（`tool_signal_record.go`）

已在 `models/signal_record.go` 与 `data/signal_record_api.go` 同步订正。

---

## 5. 验证总账

| 层 | 结果 | 说明 |
|---|---|---|
| 静态守卫 | **37/37** | `guard_check.py`：G0 提取自检 + G1 信号工具 WithCtx + G2 无残留 + G3 data 层 + G4 缓存键 + G5 调用点 + G6 私有名单 + G7 守卫测试存在 + G8 表语义 + G9 桌面零 diff |
| 负向验证 | **25/25** | `negative_check.py`：11 个破坏用例（N1~N11）+ 恢复校验 + 基线 + 收尾 |
| Go 守卫测试 | **全绿** | 新增 `tool_cache_isolation_guard_test.go`（9 条）+ `tool_cache_user_scope_integration_test.go`（3 条集成）；014 批次既有 `tool_isolation_guard_test.go` 保持全绿 |
| 实机验证 | **15/15** | `live_check.py`：双用户 HTTP 隔离（交易记录 + 提示词模板）+ 未认证 401 + 清理 |
| 编译 / vet | exit 0 | `go build ./...`；`go vet` 三包 |
| 桌面端 diff | **0 行** | `app.go` / `frontend/wailsjs/` / `app_signal_monitor.go` 均无 diff |

### 负向验证抓到的「守卫自身缺陷」（3 处）

1. **静态守卫的 `block_of` 提取器 terminator 不匹配** —— 对 `data_tools_cache.go`（以 `\n}` 结尾）
   用了 `"\n\t))"` → 提取为空 → 10 条断言恒 FAIL。修法：按文件实际格式分派 `func_block`（`\n}`）
   与 `block_of`（`\n\t))`），且**提取失败必须当失败处理**（L-58）。
2. **负向脚本 N5 的 `go test -run 'A|B'` 在 Windows shell 下被当管道符** → 报「不是内部或外部命令」
   → 守卫未变红但判定为「未变红」失败。修法：不走 shell，用列表参数传参。
3. **N10 桌面文件路径写错**（`backend/agent/app_signal_monitor.go` → 实际在**根目录**）。

### Go 守卫的「假绿」与补强

初版守卫只断言「`buildCacheKey` 含隔离段」，**负向验证发现它抓不到**
「调用点硬编码 `userID=0`」这一破坏 —— 因为基于函数的断言仍全绿。
补 `TestCacheCallSitesPassUserID`（直接锁死两个调用点的实参）后，
该破坏被立即抓住。这是 **L-64/L-67 的同源教训**：守卫要覆盖**完整的失效面**，不只是自己实现的那一层。

### 集成测试证明「修复前运行时确实串味」

`tool_cache_user_scope_integration_test.go` 走真实 `InvokableRun` 链路，
构造两个不同 userID 的 ctx 调用同一私有工具：
- 修复后：用户 2 **重新执行 handler**，拿到自己的结果；用户 1 二次调用命中自己的缓存
- **负向验证**（移除隔离段）：用户 2 拿到 `"uid=1"` → 测试变红，**证明这不是理论推演而是真实缺陷**

---

## 6. 本批不做 / 遗留

- **不做**：`prompt_templates` 语义重构、`chat_memory` NULL 认领 → **需产品决策**，
  且当前**不构成越权**（不可见即安全）。
- **不做**：`signal_record` 事实共享 + 可见性表 → 前提被证伪，改造会引入
  OKX `envs` 串味（模拟盘信号被派发到实盘）等**新风险**，收益在本地库（0 个跨用户重复组）无法论证。
- **顺带发现，未修**：
  1. 4 个推送工具（`SendDingDingMessage`/`SendToDingDing`/`SendFeishuMessage`/`SendToFeishu`）
     是**写操作**却继承 `GroupBase` 的 60s TTL → 同一 message 60 秒内第二次调用**不会真正发送**。
  2. `GetDailyOperationPlanList` 的 60s TTL → 用户刚改完计划后 Agent 可能读到旧值。
  3. 桌面端 OKX 信号自动交易**无派发路径**（`app_signal_monitor.go:71` 丢弃了 `news` 返回值）。
  4. `backend/db/chat_memory.go:28-41` 的 `GetChatMemoryList` 无 user_id 过滤（全仓无调用者，死代码）。
