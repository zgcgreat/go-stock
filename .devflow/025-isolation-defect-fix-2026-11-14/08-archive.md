# 025 归档：隔离缺陷修复（审计 → 定性纠正 → 越权写收口）

> 批次目录：`.devflow/025-isolation-defect-fix-2026-11-14/`
> 前序：024 `50d8b16`
> 状态备份：`.devflow/state.025-backup.json`

---

## 0. 结论先行

用户问「全部完成了吗？所有数据隔离都是最佳方案的吗？」
→ **不是。** 全表审计 19 张带 `user_id` 的表，发现 **3 类共 4 处缺陷**，其中 1 处是真实越权写。

本批次修复：

| 缺陷 | 表 | 类型 | 严重度 |
|---|---|---|---|
| D-1 | `skills` | 共享型定性错误 + 客户端可伪造归属 | 中 |
| D-2 | `mcp_servers` | 同 D-1 + **Agent 工具层越权写** | **高** |
| D-3a | `signal_trade_record` | TP/SL 平仓流水丢归属（Web 看不到自己的记录） | 中 |
| D-3b | `signal_trade_record` | 单日开仓上限跨用户串用 | 中 |

**核心判断**：`skills` / `mcp_servers` 是**共享型**（全局共享配置，写操作需管理员），
此前被误当作私有型。三处独立证据：路由注释、`AdminRequired`、`GetEnabledSkills()` 无过滤。

---

## 1. D-2 的越权路径（真实可利用）

```
/api/v1/ai/agent-chat        ← 全体登录用户可访问
  └─ agent.go:943 装配 GetMCPServerTools()
       ├─ CreateMCPServer  / UpdateMCPServer / DeleteMCPServer
       ├─ EnableMCPServer
       └─ TestMCPServer    ← 发起外部请求（SSRF 面）
```

Web 路由侧这些写操作全挂 `AdminRequired`，**Agent 工具层却毫无门控**。
普通用户通过 AI 对话即可改写全局 MCP 配置（含 `headers` 凭据），完全绕过 `AdminRequired`。

---

## 2. 落地清单（13 文件）

**源码 11**：
`backend/models/models.go`（json tag → `"-"`）、
`backend/data/skill_api.go`（`SkillSharedOwner`）、
`backend/data/mcp_server_api.go`（`MCPServerSharedOwner`）、
`backend/data/shared_config_migration.go`（**新增**）、
`backend/data/user_role.go`（**新增** `IsUserAdmin`）、
`backend/agent/tools/mcp_skill_tools.go`（`mcpWriteGuard` + 9 工具 ctx 化）、
`backend/data/okx_tpsl_monitor.go`（`okxTPSLOwnerUserID`）、
`backend/data/okx_signal_regime.go`、`backend/data/okx_signal_trade.go`、
`main.go` + `internal/migrations/web_migrations.go`（迁移两侧接入）

**测试 3**（**新增**）：
`backend/data/isolation_025_test.go`（5 个）、
`backend/data/okx_user_scope_025_test.go`（4 个）、
`backend/agent/tools/mcp_skill_write_guard_025_test.go`（4 个）

**批次产物 4**：`00-design.md`、`08-archive.md`、`negative_check.py`、`live_check.py`

---

## 3. 验证结果

| 项 | 结果 |
|---|---|
| `go build ./...` | 通过 |
| `go vet`（data / agent/tools / models） | 通过 |
| Go 单测 · data 层 | 9/9 通过（独立临时库） |
| Go 单测 · agent/tools 层 | 4/4 通过 |
| 负向验证 `negative_check.py` | **14/14 真实变红** |
| 实机验证 `live_check.py` | **11/11 通过** |
| 管理员经 Agent 写 MCP（功能未改死） | 落库 1 行，`user_id=0` |

### 实机关键证据

普通用户经 `/api/v1/ai/agent-chat` 请求创建 MCP，服务端日志：

```
agent turn trace: ... tools=1 tokens(in=38772/out=214/total=38986) [CreateMCPServer(ok)]
```

工具**被真实调起**（排除「工具没被调起」的假通过），返回内容为：

> 这不是参数错误，而是**权限限制**（工具正常响应了 `status=ok`，但业务层拒绝执行）。
> 1. 使用具备管理员权限的账号登录后重试；

数据库 `025-agent-mcp` **零行**。同一路径管理员账号 → 落库 1 行且 `user_id=0`。

### 测试数据清理

`u025normal` / `u025admin` 用户与 `025-` 前缀数据已删净（查库确认 0 行）；
Web 服务已停；保留备份 `C:/tmp/stock.db.025bak` 与日志 `C:/tmp/025server.log`。

---

## 4. 本批新增教训（L-46 ~ L-48）

- **L-46**：负向脚本**不要用下标标识守卫** —— 新增守卫会让全部下标错位（一串假 PASS）。
- **L-47**：源码块定位方向 —— 注册块**起点在锚点之前**（构造器在工具名之前）。
- **L-48**：「应该被拦住」的断言必须配一条「**确实尝试了**」的正向证据。

---

## 5. 遗留待办

- `chat_memory` 71 行 NULL 归属认领（需产品决策：桌面历史数据归谁）。
- `agent_feedback` Web 读路径补隔离变体（当前空实现）。
- `followed_fund` data 层补 userID 变参。
- `signal_record` 拆分「信号事实」与「用户可见性」。
- 013 的 24 项端点级接线欠账 + 16 业务型假 stub（与隔离无关）。
