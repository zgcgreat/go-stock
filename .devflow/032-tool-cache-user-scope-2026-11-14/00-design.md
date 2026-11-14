# 032 批次设计：Agent 工具层用户隔离收口

> 范围：Agent 工具层（`backend/agent/tools/`）与 data 层工具（`backend/data/tool_*.go`）的
> 用户隔离缺口收口 + `signal_record` 表语义口径澄清。
> 桌面端零改动。

---

## 1. 背景与触发

031 收尾后盘点 027/028 遗留，逐项**实测**复核（不凭记忆）：

| 遗留项 | 实测结论 | 立项 |
|---|---|---|
| `prompt_templates` 的 `is_public`/`user_id=0` 语义重构 | 两分支各有生产入口（桌面 `AddPrompt(prompt,0)` 落 user_id=0；Web handler 直写 `IsPublic`），当前库 0 行是**数据现象**不是「无写入路径」→ 需产品决策 | 否 |
| `chat_memory` 71 行 NULL 归属认领 | 71 行对 Web **不可见**（`user_id = ?` 匹配不到 NULL）→ 不构成越权；认领需产品决策 | 否 |
| `ai_config` 4 对「同 key 不同名」 | **已自然消解**：`aiConfigContentEqual` 全不满足（差异在 model_name/max_tokens/thinking/base_url 等实质字段） | 否（仅补注释） |
| `signal_record` 拆「信号事实 vs 用户可见性」 | 前提被证伪（§4）→ 降级为口径澄清 | 部分 |

同时做了 **316 条 protected 路由的完整集合差扫描**（handlers → server.go → data 层）：
**隔离完好 316 / 真缺陷 0**。HTTP 路由层已收敛 → 剩余风险在**工具层**（第二套鉴权面）。

---

## 2. 缺陷 A：信号工具硬编码 userID=0

### 调用链（实测）

```
internal/handlers/ai_handler.go:398   AgentChat（protected，任意登录用户可调）
  → backend/agent/agent_api.go:483    tools.WithAgentMeta(ctx, AgentMeta{UserID: req.UserID})
    → backend/agent/agent.go:913      buildStaticTools() 装配 tools.GetAllDataTools()
      → backend/agent/tools/data_tools_wrapper.go:7698  "GetSignalRecords"（NewDataToolWrapper，无 ctx）
        → :7748  GetSignalRecordPage(*query, 0)   ← 硬编码 0 → ApplyUserFilter 跳过过滤 → 全库
```

`GetSignalStats`（`:7782`）与 data 层 `backend/data/tool_signal_record.go:35/:118` 同型。

### 决策 D1：改用 `NewDataToolWrapperWithCtx` + `agentUserID(ctx)`

- 工具实现是**进程级单例**（`staticToolsOnce`），无法在构造期捕获 userID → 必须走 ctx 链
- `InvokableRun(ctx, ...)` 已有 ctx，**不需要改架构**
- 已有 29 处 `NewDataToolWrapperWithCtx` 先例（如 `AiRecommendStocks`，023 批次 F5 同型修复）

---

## 3. 缺陷 B：工具结果缓存键不含 userID（本批核心）

### 机制

```go
func buildCacheKey(toolName, argsJSON string) string {   // 修复前
    return fmt.Sprintf("%s|%s", toolName, args)
}
```

`InvokableRun` 无条件走缓存（读 `:195` / 写 `:207`）。
工具本身**已正确按 userID 隔离**，但用户 A 调用后结果进缓存 → 用户 B 用同参数调用**命中 A 的条目**
→ **data 层的隔离在缓存层被击穿**。

### 决策 D2：仅私有工具的缓存键插入 userID 段

- **不**给全部工具加段：全局共享工具（142 个）会变成「每用户一份」，内存 ×N、命中率崩塌
- 私有工具名单 `privateCacheScopeTools`（6 个）由**返回值数据源**判定，不靠工具名猜

### 决策 D3：用户段用显式命名空间

```
userID=0 → "u:shared"（桌面/机器人/恢复链路，单用户语义）
userID>0 → "u:<id>"
```

前提核实：桌面端恒 0（`app_common.go:380/459` 不传 UserID）；Web 端恒 >0
（`users` 自增主键从 1 起 + `AuthRequired` 无 token 直接 401，`AuthOptional` 全仓未挂路由）；
例外（`agent_resume.go:66`、`feishu_bot.go:399`）恒 0 且属单用户语义 → 不撞号。

### 决策 D4：全局工具的 key 格式**保持不变**

历史缓存条目不失效，命中率不塌。守卫 `TestBuildCacheKeyGlobalToolUnchanged` 锁死这一点。

---

## 4. `signal_record` 表语义澄清

### 前提证伪

「信号是市场客观事实 → 应事实共享 + 可见性关联表」**不成立**：
`minScore`（共振路数门槛）是**用户私有配置**（`signalMonitor.ts:827→834→853` →
`calc.ts:2040,2042`，localStorage key 带 `u:<userId>:` 前缀），参与信号**入选判定**。
用户 A（4 路）与 B（7 路）对同一根 K 线结论不同 → 共享模型只能选「都看到」或「都看不到」，都不对。
另有 `families`/`klt`（per-user）与监控起点（前端内存 baselines）。

**结论**：本表是「用户监控实例流水」，按 user_id 物理隔离是**语义正确**的 → 不改表结构，只澄清口径。

### 附带订正

`At` 字段原注释「用于排序与未读角标」**是错的**：
排序用 `bar_time`（`signal_record_api.go:212`/`:316`），未读角标是前端内存计数
（`SignalMonitorPanel.vue:160` 的 `state.newCount`），唯一消费方是 AI 工具的 Markdown 时间列。

---

## 5. 改动清单

| 文件 | 改动 |
|---|---|
| `backend/agent/tools/data_tools_wrapper.go` | 2 个信号工具改 `NewDataToolWrapperWithCtx` + `agentUserID(ctx)`；缓存读写调用点传 `agentUserID(ctx)` |
| `backend/agent/tools/data_tools_cache.go` | 新增 `privateCacheScopeTools`(6) / `isPrivateCacheScopedTool` / `userScopeSegment`；`buildCacheKey` / `getCachedToolResult` / `setCachedToolResult` 签名加 userID |
| `backend/data/tool_signal_record.go` | 2 处改 `ctx.UserID` |
| `backend/data/signal_record_api.go` | 表语义注释同步 |
| `backend/models/signal_record.go` | 表语义声明 + `At` 注释订正 + minScore 因果链 |
| `backend/agent/tools/tool_desc_trim_test.go` | 适配新签名 |
| `backend/agent/tools/tool_cache_isolation_guard_test.go` | **新增**：9 条缓存隔离守卫 |
| `backend/agent/tools/tool_cache_user_scope_integration_test.go` | **新增**：3 条运行时集成测试 |

---

## 6. 验收标准

| AC | 内容 | 验证 |
|---|---|---|
| AC1 | 信号工具按 userID 隔离 | 静态守卫 G1/G3 + Go 守卫 |
| AC2 | 缓存键含 userID（仅私有工具） | 静态守卫 G4/G5 + Go 守卫 |
| AC3 | 6 个私有工具全部纳入名单 | `TestPrivateCachedToolsMustScopeUserIDInCacheKey` |
| AC4 | 全局工具缓存仍跨用户复用 | `TestInvokableRunGlobalToolCacheShared` |
| AC5 | 桌面端零改动 | 静态守卫 G9 + `git diff` |
| AC6 | 运行时确实不再串味 | 集成测试 + 负向验证（移除隔离段 → 变红） |
| AC7 | 守卫不是假绿 | 11 个破坏用例全 FAIL + 恢复全绿 |

---

## 7. 风险与排除项

- **风险**：缓存键变更导致历史条目失效 → 排除（全局工具 key 格式不变；私有工具失效仅一次）
- **风险**：桌面端 userID=0 与 Web 撞号 → 已核实不可能
- **排除**：`prompt_templates` 语义重构、`chat_memory` NULL 认领（需产品决策）
- **排除**：`signal_record` 事实共享改造（前提证伪 + 会引入 OKX `envs` 串味等新风险）
- **排除**：桌面端 `app.go` / `frontend/wailsjs/` / `app_signal_monitor.go`（铁律：桌面端不改动）
