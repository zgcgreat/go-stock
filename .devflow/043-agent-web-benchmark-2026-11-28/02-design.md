# DESIGN: 043-agent-web-benchmark

- **Req ID**: `043-agent-web-benchmark-2026-11-28`
- **创建日期**: `2026-11-28`
- **版本**: `v1.0`
- **template-version**: `v1.0.0`
- **状态**: `待确认`
- **关联**: `@.devflow/043-agent-web-benchmark-2026-11-28/01-analysis.md`、`@.devflow/043-agent-web-benchmark-2026-11-28/01b-context.md`
- **作者**: AI（Architect 角色）+ 人工 review

---

## 0. 技术栈选定

- **选定**：沿用现有 Go + Vue3 全栈，不引入新框架
- **前端**：Vue 3 + NaiveUI + Vite（现有），`md-editor-v3` / DOMPurify 复用
- **后端**：Gin v1.10 + eino v0.9.18（三模式 Agent + ADK 中间件）
- **数据库**：SQLite（GORM v1.31.2）+ chromem-go v0.7.0 向量库
- **部署**：现有 Web 二进制（`go build ./web/`）+ 磁盘 `frontend/dist`
- **关键依赖**：chromem-go（LTM/KB）、`toolsearch` 中间件（eino ADK 自带）、`md-editor-v3`（前端渲染）
- **理由**：AC 全部可在现有栈内闭环；用户决策锁定"不升级 eino、不引容器"，新栈只会引入全量回归。
- **明确排除**：①LangGraph/自研 Agent 框架（丢弃 210+ 工具与隔离投资）；②Redis 缓存（SQLite 单文件部署定位不需要）；③容器级沙箱（v1 明确降级只读）。

## 0.5 既有架构对齐（brownfield 必填）

### 0.5.1 本次需求触碰的既有模块

```
触碰模块（grep 实证）：
- internal/handlers/web_handler.go（4 个 LTM stub + ChatWithAgentKBQAHandler）
- internal/webserver/server.go（616-618 LTM/KB QA 路由；新增断点恢复路由）
- backend/agent/long_term_memory.go（initLongTermMemoryStore / SearchRelevant / AddMemory）
- backend/agent/agent_self_evolution.go（loadLastSessionRecall，CurrentUserKey 需带 userID）
- backend/agent/agent_checkpoint.go / agent_resume.go（已实现，缺 Web 路由）
- backend/agent/agent.go（getToolsByQuestion / buildStaticTools / alwaysVisibleTools）
- backend/agent/tools/tool_groups.go（分类与常驻白名单）
- backend/agent/tools/web_search_tool.go（WebFetch，浏览器工具增强点）
- frontend/src/services/wails-bridge.js（createSSEConnection / ChatWithAgent / abortSSEByKey）
- frontend/src/components/agent/useAgentStream.js（onAgentMessage / abortStreamCore）
- frontend/src/components/agent/MessageGroup.vue（工具卡片渲染）

复用不改动：
- backend/data/user_filter.go（ApplyUserFilter 唯一过滤助手）
- backend/data/user_role.go（IsUserAdmin 角色唯一来源）
- backend/agent/tools/data_tools_cache.go（两级缓存 + 用户段 + epoch）
- internal/handlers/knowledge_base_handler.go（028 已真实化，17 handler + kbUserID 隔离）

禁动清单：
- frontend/wailsjs/（Wails 生成物，铁律）
- 桌面端 main.go / app.go（铁律，本批零桌面改动）
- go.mod（eino 保持 v0.9.18）
```

### 0.5.2 既有抽象沿用对照表

| 本次需要 | 既有有没有？路径 | 决定 |
|---|---|---|
| 用户 ID 获取 | `middleware.GetUserIDFromContext`（ai_handler.go:337） | 沿用 |
| 用户隔离过滤 | `backend/data/user_filter.go ApplyUserFilter` | 沿用（唯一助手） |
| 写类权限门控 | `mcpWriteGuard` + `IsUserAdmin`（fail-closed） | 沿用 |
| 向量库 | `chromem-go`（long_term_memory.go / knowledge_base.go） | 沿用，改造 key 分片 |
| KB 检索 handler | `knowledge_base_handler.go`（028 已真实化） | 沿用，仅补 Agent KB QA 链路 |
| 工具按需检索 | eino `toolsearch.NewMiddleware`（现仅 MCP） | 扩展覆盖内置工具 |
| 浏览器取数 | `web_search_tool.go`（DeepSeek Search API） | 增强，chromedp 复用（MarkdownToImage 已用） |
| 文件/Shell 沙箱 | `filesystem_backend.go` + `streaming_shell.go`（只读模式） | 沿用降级能力 |
| SSE 事件通道 | `wails-bridge.js EventsOn/EventsEmit` | 沿用，改多 key |
| 用户命名空间 key | `utils/auth.js u:<uid>:` + `sk()` | 沿用 |

### 0.5.3 沿用模式 vs 引入新模式

```
- 数据访问：沿用 GORM + 现有 DB 单例，不引入新 ORM
- 向量隔离：沿用 028 双库分离 + Metadata["user"]——新模式仅是把 machineID key 改为含 userID（无新抽象）
- Agent KB QA：沿用 knowledge_base_handler.go 的检索函数，补Route handler（不新建检索逻辑）
- SSE 并发：沿用 createSSEConnection，改 key 由 sessionId 派生（无新抽象）
- 工具检索：沿用 eino toolsearch 中间件，把内置工具标记后纳入（无新框架）
- 错误渲染：引入新 UI 状态分支（错误消息卡片），理由：现有 onAgentMessage 无 error 消费
```

**关键事实修正（勘察→核实）**：勘察报告称"KB 问答是 stub"。源码核实：知识库 CRUD/检索/知识图谱 028 批次已真实化（17 handler + 全路由 + `kbUserID` 隔离），真正 stub 的只有 4 个 LTM handler（GetAiConfigId 返 0 / SetAiConfigId 501 / Info 假数据 / Search 空数组）+ `ChatWithAgentKBQAHandler`（Agent 内 KB QA 链路）。设计据此收窄改动面。

## 1. 决策清单

| # | 决策 | 备选 | 选择理由 | 取舍代价 |
|---|---|---|---|---|
| D1 | LTM 向量库按 userID 分片 | 单库+查询过滤 / Web 禁用 | userID 分片彻底消除串味，沿用 028 口径 | 每个用户独立集合，存储开销随用户数线性增长 |
| D2 | Agent KB QA 复用现有 KB handler | 新建独立检索逻辑 | 028 已真实化，避免重复实现与口径分叉 | 需处理 KB handler 与 AgentMeta 的 userID 传递一致性 |
| D3 | 沙箱沿用 DeepAgents 只读文件+Shell | 容器级隔离 / 完全禁用 | 用户决策降级，不依赖 Web 容器环境 | 通用代码执行能力受限（无网络/写盘） |
| D4 | 浏览器工具复用 chromedp 增强 WebFetch | 引入 playwright / 不动 | chromedp 已在 go.mod 且用于 MarkdownToImage | 无头浏览器在部分部署环境需额外依赖 |
| D5 | SSE key 由 sessionId 派生 | 保持单 key / 改 WebSocket | 最小改动解决并发互顶，不动协议 | 需前端 bridge + abort 两端同步改 key |
| D6 | 内置工具接 ToolSearch，保留常驻白名单 | 全量注入 / 只优化关键词 | token 开销可量化下降，核心工具不"消失" | 需防工具检索漏召回（负向测试覆盖） |
| D7 | v1 前端只做健壮性三项 | Artifacts/分支树/语音全做 | 控制 dist 重建与回归面 | 增强体验能力列 v2 |

## 宪法检查 (Constitution Gate)

项目宪法为模板空文件（无额外约束），按 DevFlow 通用条款检查：

| 条款 | 检查项 | 通过? | 原因 |
|---|---|---|---|
| Article I (库优先) | 复用 eino/chromem-go 现有库 | ✅ | 无重复造轮子 |
| Article II (CLI 接口) | 能力通过 HTTP API 暴露 | ✅ | 新端点走 /api/v1/ |
| Article III (测试先行) | AC→测试用例先行 | ✅ | 13 AC 已在 01-analysis，TASK 阶段先写测试 |
| Article VII (简单性) | 不引入新项目/新框架 | ✅ | 全在现有两项目内 |
| Article VIII (反抽象) | 直接用 eino 中间件 | ✅ | 未自建 Agent 抽象 |
| Article IX (集成优先) | 契约（API/SSE 事件）已定义 | ✅ | 见 §2/§3 |

## 复杂性追踪

无宪法违规，不需额外理由。

## 2. 数据流 / 架构图

```
四方向改造在现有架构中的位置：

                    ┌───────────────── 前端 (Vue3) ─────────────────┐
                    │  FloatingAgentAssistant.vue                     │
   [方向B] 错误卡片 ←── onAgentMessage(error)  [useAgentStream.js]     │
   [方向B] SSE并发  ←── createSSEConnection(sessionId) [wails-bridge]  │
   [方向B] 工具下钻  ←── MessageGroup 工具卡片展开区                    │
                    └──────────────┬──────────────────────────────────┘
                                   │ SSE /api/v1/ai/agent-chat
                    ┌──────────────▼──────────────────────────────────┐
                    │  Gin handler (ai_handler.go)                     │
                    │  AgentChat → ChatWithContext                     │
                    └──────────────┬──────────────────────────────────┘
                                   │
        ┌──────────────────────────┼──────────────────────────┐
        ▼                          ▼                          ▼
 [方向D] toolsearch        [方向A] LTM/KB 补线        [方向C] 工具增强
 getToolsByQuestion         Web handler stub→真实       WebFetch+chromedp
 内置工具常驻白名单         按 userID 分片            沙箱沿用只读
        │                          │                          │
        ▼                          ▼                          ▼
  eino Agent (react/       chromem-go (collection      filesystem_backend
  planexecute/deep)        key=userID) + KB handler    streaming_shell(readonly)
        │
        └──> agent_checkpoint.go ──[方向A] 新增 Web 路由──> /ai/agent/resume
```

## 3. 关键状态机

**SSE 连接状态（方向 B）**：
```
idle ──send──> connecting(sessionKey) ──data──> streaming ──agent-DONE──> idle
                      │                            │
                    error ──> error-card           └──abort──> stopped
```
- 每个 sessionId 独立 conn；旧实现 `createSSEConnection('ChatWithAgent')` 单 key → 新会话顶掉旧会话。

**工具检索状态（方向 D）**：
```
question ──ClassifyQuestion──> core组(常驻) + 候选组 ──toolsearch语义召回──> Top-K 注入
                                      │
                                      └──常驻白名单(11)强制保留──> 防工具消失
```

## 4. ADR 索引

- `@.devflow/043-agent-web-benchmark-2026-11-28/adr-001-ltm-user-shard.md`（D1，低可逆）
- `@.devflow/043-agent-web-benchmark-2026-11-28/adr-002-sse-session-key.md`（D5，中可逆）
- `@.devflow/043-agent-web-benchmark-2026-11-28/adr-003-toolsearch-builtin.md`（D6，低可逆）

## 5. 风险

| # | 风险 | 影响 | 概率 | 缓解 |
|---|---|---|---|---|
| R1（实现） | LTM 按 userID 分片改动 `CurrentUserKey("")` 波及桌面端共享函数 | 破坏桌面隔离 | 中 | 只在 Web 路径注入 userID；保留桌面 userID=0 分支；负向测试双端对称 |
| R2（实现） | 内置工具接 ToolSearch 后某些工具漏召回，用户"功能消失" | Agent 能力退化 | 中 | 核心常驻白名单强制保留 + 每类问题负向用例（L-72 重跑历史脚本） |
| R3（上线） | SSE 多 key 改动引入连接泄漏或 abort 错会话 | 前端内存泄漏/串话 | 中 | 每会话 cleanup 用 `EventsOn` 返回函数（L-17 同源）；双会话并发实机验证 |
| R4（长期债务） | LTM 分片后存储随用户数线性增长，无清理策略 | 磁盘膨胀 | 高 | 复用 `ltm_retention.go` 按 user 分组 prune；v1 加容量监控计数 |
| R5（环境） | chromedp 无头浏览器在目标部署环境缺系统依赖 | 浏览器工具失败 | 中 | 失败降级到现有 WebFetch（DeepSeek Search）；AC-9 含降级路径 |
| R6（回归） | 前端 dist 重建 4-9 分钟，多轮迭代耗时 | 交付周期拉长 | 高 | 集中一次改完再重建；用临时 outDir + cp 切换（MEMORY 口径） |

## 6. 不在范围

- Artifacts 独立画布、消息分支树、语音输入、附件类型扩展（列 v2）
- AI 生图、多角色子代理团队编排（列 v2）
- 容器级代码沙箱（用户决策降级，v1 只读）
- 桌面端任何改动、上游同步、eino 升级、赞助码体系
- 知识库 CRUD/检索改造（028 已真实化，本批只补 Agent KB QA 链路）

## 7. 测试策略

- **测试类型**：Go 集成测试（临时库）+ HTTP API 测试 + 实机浏览器（playwright）+ 源码守卫（负向）
- **测试框架**：Go `testing`（`-run` 定向）、playwright（chrome channel）
- **覆盖率目标**：13 AC 100% 有对应用例（G6 AC 覆盖 ≥90% 门槛）
- **关键测试场景**：
  - AC-1/2/3：两 userID 交叉，A 可见、B 不可见（负向必 FAIL）
  - AC-4：checkpoint 恢复从断点继续
  - AC-5：构造 error SSE → 前端错误卡片可见
  - AC-6：双会话并发互不顶掉
  - AC-9：浏览器工具取数 + 无依赖时降级
  - AC-10：schema 校验合法 JSON
  - AC-12：注入工具数/token 量化下降
  - AC-13：历史负向脚本回归（L-72）
- **Mock/Stub 策略**：向量库用 `t.TempDir()` 独立库；浏览器工具用本地测试页面；SSE 用构造事件流
- **CI 集成**：`go test -run <定向>` + vite build + 实机 UAT；失败阻断推进（G6）

## 8. 部署与运维

- **部署方式**：现有 Web 二进制 + 磁盘 dist；本批前端改动须重建 dist
- **环境变量**：沿用 `GO_STOCK_DB_PATH` / `GO_STOCK_WEB_PORT`；LTM 分片不新增 env（复用现有 embedding 配置）
- **健康检查**：现有 `/api/v1/public` 探活；新增端点随 protected 组
- **日志/监控**：复用 `AgentTurnTrace` + `[STATS]`；LTM 分片加容量计数（风险 R4）
- **回滚策略**：dist 备份 `dist-old-043` + 二进制换盘灰度；DB 无 schema 变更（零迁移风险）
- **数据迁移**：LTM 集合 key 变更需一次性回填脚本（旧 machineID key → userID key）；**v1 决策：不迁移历史**
  （Web 原 501 未落库，无需迁移；桌面端 key 不变）

## 9. 架构沉淀建议

### 9.1 新增的可复用抽象

| 路径 | 能力 | 触发场景 | 复用建议 |
|---|---|---|---|
| `backend/agent/web_user_key.go`（拟定） | Web 用户维度 key 统一生成器 | LTM/KB/画像等所有需 userID 分片的 Web 能力 | 以后 Web 新增用户隔离能力统一走此生成器 |

### 9.2 新增 / 改变的项目级技术决策

| 决策 | 取值 | 影响范围 | 推翻代价 |
|---|---|---|---|
| Web LTM 隔离 | 按 userID 分片（028 口径） | 所有 Web 向量检索能力 | 高（需全量回填） |
| SSE 并发 | sessionId 派生 key | 全部 Web Agent 会话 | 低（改 key 逻辑） |
| 内置工具检索 | 接 eino toolsearch | 210+ 工具注入策略 | 中（需重调白名单） |

### 9.3 新增 / 修改的跨模块契约

```
- 新增 POST /api/v1/ai/agent/resume（断点恢复，protected）
- 修改 4 个 KB LTM handler 形状：501/stub → 真实数据（统一 code/message/data 格式）
- SSE 事件新增 error 字段消费约定（前端 onAgentMessage）
- chromem collection key 约定：u:<userID>:qa_history（Web）/ machineID（桌面，不变）
```

### 9.4 新增 / 升级的依赖

无（全部复用现有依赖）。

### 9.5 禁动清单变化

```
- 新增禁动：backend/agent/long_term_memory.go 的桌面分支（userID=0）不得改动
- 新增禁动：knowledge_base_handler.go 已真实化的 17 handler 不得回退为 stub
```
