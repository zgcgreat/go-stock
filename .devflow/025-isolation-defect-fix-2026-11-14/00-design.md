# 025 批次设计：隔离缺陷修复（审计 → 定性纠正 → 越权写收口）

> 批次目录：`.devflow/025-isolation-defect-fix-2026-11-14/`
> 前序：024 `50d8b16`（可见性口径统一 + 共享型数据定性纠正）
> 触发：用户提问「全部完成了吗？所有数据隔离都是最佳方案的吗？」→ 全表隔离审计

---

## 0. 结论先行

024 把 `prompt_templates` 的可见性谓词统一了、把 `custom_strategies` 拉回共享型，
但**没有对全仓做一次系统性的隔离定性审计**。025 补上这一层，审计 19 张带 `user_id` 的表，
找出并修复 **3 类共 4 处缺陷**，其中 D-2 是**真实的越权写**（普通用户可经 AI 对话改写全局 MCP 配置）。

**关键判断纠正**：`skills` / `mcp_servers` **不是私有型数据**。
此前模型加了 `user_id` 列、迁移清单也列了它们，看起来像私有型；
但三处独立证据一致指向**共享型**：

| 证据 | 位置 | 内容 |
|---|---|---|
| 路由注释 | `internal/webserver/server.go:431/435` | 「全局共享配置，写操作需管理员」 |
| 写权限 | `server.go:442-449` / `468-479` | 写操作全部挂 `AdminRequired` |
| Agent 消费 | `backend/agent/agent.go:857/1458/1491` | `GetEnabledSkills()` 不带任何用户过滤，直接进 `buildSkillPrompt` |

第三点尤其关键：**若按 user_id 过滤，多用户下技能会「凭空消失」**（Agent 运行时读不到）。
这与 023 在 `custom_strategies` 上的错误是同型 —— 先加 user_id 列，再补归属注入，
却从未验证读路径是否真的需要隔离。

---

## 1. 缺陷清单（全部实测确认，非推测）

### D-1（共享型定性错误）`skills`

| 项 | 修复前 | 修复后 |
|---|---|---|
| 读路径 | 不过滤（共享语义 ✓） | 不过滤（不变） |
| 写路径 | `Create` 不注入 → 落 0（✓），但 `ShouldBindJSON` 可绑定 `json:"userId"` → **客户端可伪造** | 强制 `UserID=0` + json tag 改 `"-"` |
| 迁移 | 不在 NULL 归一清单 → `user_id IS NULL` 的行对所有用户不可见 | 归一为 0 |

### D-2（共享型定性错误 + 真实越权写）`mcp_servers`

同 D-1 的定性问题，**外加一条独立的越权路径**：

```
/api/v1/ai/agent-chat          ← 全体登录用户可访问（server.go:122，无 AdminRequired）
  └─ backend/agent/agent.go:943  装配 tools.GetMCPServerTools()
       ├─ CreateMCPServer    ← 写
       ├─ UpdateMCPServer    ← 写
       ├─ DeleteMCPServer    ← 写
       ├─ EnableMCPServer    ← 写
       └─ TestMCPServer      ← 发起外部请求（SSRF 面）
```

Web 路由侧这些写操作全挂 `AdminRequired`，**Agent 工具层却没有任何门控** ——
普通用户通过聊天即可改写全局 MCP 配置（含 `headers` 凭据），完全绕过 `AdminRequired`。

> 注：`GetSkillTools()`（mcp_skill_tools.go:457）**从未被装配**，是死代码；
> 但 skill 的 4 个写工具仍按同口径改造，防止将来被装配时立刻产生越权。

### D-3（归属丢失 + 额度串用）`signal_trade_record`

| 子项 | 问题 | 证据 |
|---|---|---|
| D-3a | `okxTPSLCloseRecord` 构造平仓流水时**不设 UserID** → 落 `user_id=0`；读路径 `GetSignalTradePage` 在 `userID>0` 时按 `user_id` 过滤 → **Web 用户永远看不到自己的止盈止损平仓记录** | `okx_tpsl_monitor.go:343` vs `okx_signal_trade.go:1567` |
| D-3b | `okxSignalEntriesToday`（单日开仓上限）**不带 user_id 条件** → A 用户开仓占满 B 用户额度 | `okx_signal_regime.go:115`；同文件 `okxSwapCountToday` 早已修过此问题 |

D-3a 的修复难点：TP/SL 监控是**全局单例**（`okxTPSLStartOnce`），交易所账户级持仓不携带 Web 用户身份。
解法：`okxTPSLOwnerUserID` 从该合约**最近一笔成功开仓流水**反查归属
（与同文件的 `okxEntryScoreOf` 同源同法）；查不到（手动仓/桌面端）→ 落 0，沿用桌面语义。

### 观察项（不改，记入待办）

- `chat_memory` 71 行 `user_id IS NULL`：MEMORY 已决策「chat_memory 刻意不归一」（归 0 = 越权），
  且 NULL 在 `WHERE user_id = ?` 下永不匹配 → 对 Web 不可见属 **fail-closed**（不泄露）。
  这些是桌面端历史数据（`ai-config-*` 会话），归属无法从 `ai_assistant_sessions` 可靠反推。
- `agent_feedback` Web 读路径返回空实现（能写不能读）—— 功能缺口，非越权，另批处理。
- `followed_fund` data 层 `GetFollowedFund/GetFollowedFundPaged` 无过滤（Web handler 直查兜住）——
  当前不越权，但结构脆弱。

---

## 2. 落地清单（13 文件）

| 文件 | 改动 |
|---|---|
| `backend/models/models.go` | `Skill.UserID` / `MCPServer.UserID` 的 json tag → `"-"`（阻断客户端伪造） |
| `backend/data/skill_api.go` | 新增 `SkillSharedOwner = 0`；`Create` 强制归零；`Update` 归正归属 |
| `backend/data/mcp_server_api.go` | 新增 `MCPServerSharedOwner = 0`；`Create` 强制归零；`Update` 归正归属 |
| `backend/data/shared_config_migration.go` | **新增**：`MigrateSharedConfigData`（改归属 + NULL 归一 + 完全重复合并，幂等） |
| `backend/data/user_role.go` | **新增**：`IsUserAdmin(userID)`（admin/super_admin 判定，fail-closed；userID=0 桌面语义放行） |
| `backend/agent/tools/mcp_skill_tools.go` | 新增 `mcpWriteGuard`；9 个写工具改 ctx 化并接入门控 |
| `backend/data/okx_tpsl_monitor.go` | 新增 `okxTPSLOwnerUserID`；`okxTPSLCloseRecord` 带 userID |
| `backend/data/okx_signal_regime.go` | `okxSignalEntriesToday` 补 userID 维度 |
| `backend/data/okx_signal_trade.go` | `okxSignalOpenBlock` 补 userID 参数并透传 |
| `main.go` | 调用 `MigrateSharedConfigData()`（桌面侧） |
| `internal/migrations/web_migrations.go` | 调用 `MigrateSharedConfigData()`（Web 侧，与桌面共用同一 stock.db） |
| `backend/data/isolation_025_test.go` | **新增** 5 个测试 |
| `backend/data/okx_user_scope_025_test.go` | **新增** 4 个测试 |
| `backend/agent/tools/mcp_skill_write_guard_025_test.go` | **新增** 4 个测试 |

---

## 3. 验证

| 项 | 结果 |
|---|---|
| Go 编译（`go build ./...`） | 通过 |
| `go vet`（data / agent/tools / models） | 通过 |
| Go 单测 · data 层 | 9/9 通过（独立临时库） |
| Go 单测 · agent/tools 层 | 4/4 通过 |
| 负向验证（`negative_check.py`） | **14/14 真实变红** |
| 实机验证（`live_check.py`） | **11/11 通过** |

### 实机关键证据

普通用户在 `/api/v1/ai/agent-chat` 里要求 Agent 创建 MCP 服务器，服务端日志：

```
agent turn trace: ... tools=1 tokens(in=38772/out=214/total=38986) [CreateMCPServer(ok)]
```

工具**被真实调起**（排除「工具没被调起」的假通过），返回内容为：

> 这不是参数错误，而是**权限限制**（工具正常响应了 `status=ok`，但业务层拒绝执行）。
> 1. 使用具备管理员权限的账号登录后重试；

数据库中 `025-agent-mcp` **零行**。同一路径用管理员账号请求 → 落库 1 行且 `user_id=0`（功能未被改死）。

---

## 4. 本批抓出的「脚本自身」问题

1. **负向脚本的守卫下标错位**：新增一个守卫后，所有 `expect_fail=[1]` 的用例全部指向错误的守卫，
   报出一堆「假 PASS」。根因是**用下标标识守卫**。修复：改用**守卫名字**。
   → 新教训 **L-46**。
2. **守卫的块定位方向错**：`tools = append(tools, NewDataToolWrapperWithCtx(\n "CreateMCPServer",`
   —— 工具名在构造器**之后**，从工具名往后找构造器永远找不到，导致 9 个工具全部误报 FAIL。
   根因是**块起点在锚点之前**。修复：用 `LastIndex` 向前定位构造器调用。
   → 新教训 **L-47**。
3. 实机脚本 `http()` 返回值解包错误（2 值当 3 值解）→ 已修。

---

## 5. 遗留待办（不属本批）

- `chat_memory` 71 行 NULL 归属认领（需产品决策：桌面历史数据归谁）。
- `agent_feedback` Web 读路径补隔离变体（当前是空实现）。
- `followed_fund` data 层补 userID 变参。
- `signal_record` 拆分为「信号事实」与「用户可见性」两层。
- 013 的 24 项端点级三层接线欠账 + 16 业务型假 stub（与隔离无关）。
