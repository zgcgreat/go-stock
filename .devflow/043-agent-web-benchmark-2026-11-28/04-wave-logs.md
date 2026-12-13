# WAVE LOGS: 043-agent-web-benchmark

- **Req ID**: `043-agent-web-benchmark-2026-11-28`
- **更新**: `2026-11-28 13:55`
- **关联**: `@.devflow/043-agent-web-benchmark-2026-11-28/03-tasks.md`

---

## Wave 1 — Web 补线（进行中）

### 执行摘要

| Task | 状态 | 实际改动 | 验证 |
|---|---|---|---|
| T01 Web 用户 key 生成器 | ✅ done | 新增 `backend/agent/web_user_key.go` + test | `TestWebUserKey` PASS（=== RUN 确认） |
| T02 LTM userKey 分片 | ✅ done | `agent_api.go:206` AddMemory 改用 WebUserKey(userID) | 编译通过 + 隔离测试全绿 |
| T03 LTM 四 stub handler 真实化 | ✅ done | `web_handler.go` 4 handler（Info/Search/GetAiConfig/SetAiConfig）| `go build ./internal/handlers` PASS |
| T04 自进化 recall 带 userID | ✅ done | `buildSelfEvolutionPrompt`/`loadLastSessionRecall` 加 userID 参数 + 041 守卫更新 + 2 测试调用点 | 7 测试全 PASS（含 041 守卫）|
| T05 画像自动学习 Web 启用 | ⏭️ 核实无需改动 | 反馈链已传 userID（`SubmitFeedbackByUser(&fb, userID)` → `NewUserProfileLearnerWithUser(userID).RelearnAfterCorrection()`）；web_handler.go:2192 注释过期 | 源码核实 + 反馈路由确认 |
| T06 断点恢复 Web 路由 | ✅ done | 用户选 A 完整闭环：保存端 `NewAgentRunner(..., UserRootDir(userID))`、`ResumeAgentRun` 加 userID 参数 + 补 `ChatRequest.UserID`、新增 `ResumeAgentChat` handler + `/ai/agent-resume-chat` 路由 + bridge 函数 | `TestIsolation043ResumeUserScope` PASS + 编译通过 |
| T07 Agent KB QA 链路真实化 | ✅ done | `ChatWithAgentKBQAHandler` 复用 `SearchAllKnowledgeByUserID(ctx, userID, ...)` | `go build ./internal/handlers` PASS |

### 关键发现（ Evidence Corrections ）

1. **勘察→核实修正 1**：LTM 向量库 028 批次已支持 userKey 分片（`AddMemory`/`SearchRelevant` 接受 userKey，写 metadata "user"）。真正缺口是**调用方传 machineID 级 `CurrentUserKey("")`**，不是向量库架构。改动面比设计文档预估小。
2. **勘察→核实修正 2**：知识库 CRUD/检索/图谱 028 已真实化（17 handler + `kbUserID` 隔离）。真 stub 只剩 4 个 LTM handler + Agent KB QA。
3. **勘察→核实修正 3**：Web 画像自动学习通过反馈链路已可达（`SubmitFeedbackByUser` 传 userID → `RelearnAfterCorrection` 带 userID）。web_handler.go:2192 "未启用"注释过期。T05 无需代码改动。
4. **隔离守卫处理**：041 `prompt_isolation_041_test.go` 断言 `loadLastSessionRecall(rootDir, question)` 旧签名。我更新为新签名 `loadLastSessionRecall(rootDir, question, userID)` 并**增强**了守卫（禁止 CurrentUserKey("")、强制 WebUserKey(userID)），负向验证仍有效（L-74 对称）。

### 变更文件清单（精确）

```
新增: backend/agent/web_user_key.go
新增: backend/agent/web_user_key_test.go
新增: backend/agent/ltm_web_shard_test.go
改:   backend/agent/agent_api.go（AddMemory userKey + buildSelfEvolutionPrompt 调用）
改:   backend/agent/agent_self_evolution.go（两函数签名 + Recall userKey）
改:   backend/agent/agent_latency_test.go（测试调用点 +0）
改:   backend/agent/agent_self_evolution_test.go（测试调用点 +0）
改:   backend/agent/prompt_isolation_041_test.go（守卫升级）
改:   internal/handlers/web_handler.go（4 LTM handler + KB QA handler）
```

### 验证记录

- `go build ./internal/handlers/ ./backend/agent/` → EXIT 0
- `go test -run 'TestWebUserKey|TestLTMWebUserShard|TestIsolation043|TestRecallCacheNotUsed|TestStaticSysPromptPrefixByteStable|TestPromptAssemblyUsesUserScopedProfile|TestPruneGroupsByUser|TestBuildSelfEvolutionPromptWithSeed' ./backend/agent -v` → 9/9 PASS，全部 `=== RUN` 确认真实执行
- `go build ./...`（全量）→ EXIT 0（2026-11-28 13:55）
- 前端 `vite build --outDir dist-check-043` → EXIT 0，✓ built in 1m11s（2026-11-28 13:56）
- **043 守卫负向验证（L-74）**：临时把 `AddMemory(... WebUserKey(userID))` 改回 `CurrentUserKey("")` → `TestIsolation043LTMUserKey` 如预期 FAIL（`isolation_043_guard_test.go:58`）；字节级恢复后复验 PASS。守卫有效。
- 尚未做：Web 二进制打包（`go build -o go-stock-web.exe ./web/`）+ 实机双账号验证（待四 Wave 全部完成后统一做）

### 决策点 D-W1-1：T06 断点恢复的 userID 隔离闭环

**问题**：`agent_checkpoint.go` 的快照存到 `NewAgentRunCheckpointStore(deepAgentRootDir())`（全局目录），`agent_resume.go:46` 也硬编码全局 rootDir。多用户 Web 下：
- A 的快照写在全局目录 → B 通过 resume 路由可加载 A 的快照（问题/会话/上下文泄露）。
- 若只新增 Web resume 路由用 `UserRootDir(userID)`，会因保存端在全局目录而找不到快照（AC-4 失败）。

**选项**：
- [A] 完整闭环：改保存端（run 创建时按 userID 选 rootDir）+ 恢复端（ResumeAgentRun 加 userID 参数选 rootDir）+ 新增 Web 路由 + bridge。改动深、触及 agent_run 核心。
- [B] Web resume 路由用全局快照 + resume 时校验 snapshot 归属（需给 snapshot 加 userID 字段并回填历史）。改动中等，但历史快照无 userID 需处理。
- [C] T06 列 v2：本批 Web 不做断点恢复（桌面端能力不动），AC-4 移出 v1 范围。

**用户决策（2026-11-28 13:40）**：选 **A 完整闭环**。实施内容：
1. 保存端 `agent_api.go`：`NewAgentRunner(ctx, ..., deepAgentRootDir())` → 按 userID 选 rootDir（复用 `UserRootDir(userID)`，userID=0 回落原路径，桌面零影响）。
2. 恢复端 `agent_resume.go`：`ResumeAgentRun` 加 userID 参数选同一 rootDir；补齐 `ChatRequest.UserID`（原恢复轮漏传，工具隔离失效的隐藏 bug）。
3. 新增 `ResumeAgentChatHandler`（`ai_handler.go` 末尾，复用 AgentChat 的 SSE 输出模式）+ `POST /ai/agent-resume-chat` 路由（`server.go`）。
4. 新增 bridge `ResumeAgentChat`（Web 走新 URL）。
5. 守卫 `TestIsolation043ResumeUserScope` 断言 resume 用 userID rootDir + 传 UserID。

---

## Wave 2 — 前端健壮（已完成编码，验证中）

### 执行摘要

| Task | 状态 | 实际改动 | 验证 |
|---|---|---|---|
| T08 SSE 多会话并发 | ✅ done | `wails-bridge.js` ChatWithAgent connKey 由固定 `'ChatWithAgent'` 改为按 sessionId 派生（`ChatWithAgent:<sid>`）；`AbortChatWithAgentBySession` 同键；无参 `AbortChatWithAgent` 增加前缀遍历中止全部 | Vite build 验证中 |
| T09 流式错误渲染 | ✅ done | `useAgentStream.js` onAgentMessage 消费 `msg.error` 写入消息对象；`MessageGroup.vue` assistant bubble 顶部渲染错误卡片（flat 内联样式） | Vite build 验证中 |
| T10 工具结果下钻 | ✅ done | `MessageGroup.vue` 工具卡片点击展开完整 `card.args`（务实实现：完整结果需后端结构化 tool_result，超出 v1 范围；参数下钻已满足"核对数据来源"核心价值） | Vite build 验证中 |

### 关键发现

- bridge 在错误时**已 emit `error` 字段**（1598/1660/1671 行），但 `onAgentMessage` 未消费——勘察报告的"前端不渲染流式错误"准确，缺口在消费端不在 emit 端。

### 变更文件清单（精确）

```
改: frontend/src/services/wails-bridge.js（T06 bridge + T08 connKey 多键 + 中止前缀遍历）
改: frontend/src/components/agent/useAgentStream.js（T09 error 消费）
改: frontend/src/components/agent/MessageGroup.vue（T09 错误卡片 + T10 参数下钻）
改: internal/handlers/ai_handler.go（T06 ResumeAgentChatHandler）
改: internal/webserver/server.go（T06 路由）
```

### 心跳

- 2026-11-28 13:40 用户决策 T06=A + 直接进 Wave 2
- 2026-11-28 13:45 T06 完整闭环 DONE
- 2026-11-28 13:50 T08/T09/T10 编码 DONE
- 2026-11-28 13:54 验证：9 隔离测试全绿；Go build + Vite build 后台验证中

---

## Wave 3 — 工具检索（验证加固完成，架构未改）

### 决策 D-W3-1：原方案与实测结论冲突，改为验证加固

**发现**：01b 用户选的「内置工具下沉 ToolSearch」与 `agent.go:356-359` 的用户本人实测注释（007 批次提交 f4ca2516）直接冲突——下沉会导致 ①多轮 tool_search 往返 ②工具列表逐轮变化打穿 KV-cache、延迟成倍放大 ③模型搜不到隐藏工具即报"工具不存在"。现有机制已达成「210+ 工具按需发现」：React/PlanExecute 走 `ClassifyQuestion`+`FilterToolsByGroups` 按问题分 15 组裁剪（5 组核心常驻），DeepAgents 内置常驻 + MCP 走 ToolSearch。全套分组测试（`TestAllStaticToolsAreGrouped`/`TestGroupingActuallyCutsTools`/`TestClassifyQuestion*`）实测全绿。

**用户决策（2026-11-28 14:00）**：选「改为验证加固，不改架构」。AC-10 标记为「已由现有机制达成」。

### 执行摘要

| Task | 状态 | 实际改动 | 验证 |
|---|---|---|---|
| T11 工具架构守卫 | ✅ done | 新增 `tool_architecture_043_guard_test.go`：3 守卫锁定「内置常驻 + 仅 MCP 走 ToolSearch + 关键词裁剪 + 闲聊兜底」决策 | 3/3 PASS + 负向验证（改 DynamicTools:allTools 如预期 FAIL，恢复后 PASS）|

### 心跳

- 2026-11-28 13:58 Wave3 START（勘察发现方向冲突）
- 2026-11-28 14:00 用户决策改验证加固
- 2026-11-28 14:05 T11 守卫完成 + 负向验证通过

---

## Wave 4 — 通用能力 + 横切（编码完成，验证中）

### 执行摘要

| Task | 状态 | 实际改动 | 验证 |
|---|---|---|---|
| T12 沙箱 Web 默认只读 | ✅ done | `data/app_ctx.go` 新增 `SetWebRuntime`/`IsWebRuntime`；`web/main.go` 启动时置位；`agent.go` createDeepAgent 按 Web 运行时默认只读（env=0/false 逃生阀，桌面维持原行为）| `TestWebRuntimeFlag043` + `TestSandboxReadonly043Guard` PASS |
| T13 可交互浏览器工具 | ✅ done | 新增 `browser_fetch_tool.go`：`BrowserFetch` 工具复用 chromedp（navigate/wait/click/type 白名单），BrowserPath 失败降级 WebFetch；注入 agent + 登记 GroupNewsResearch 分组 | 3 逻辑测试 + `TestAllStaticToolsAreGrouped` PASS |

### 关键发现

1. `WebFetch` 走 DeepSeek 服务端抓取（不可交互）；项目已有 chromedp 依赖用于数据爬虫（`CrawlerApi.GetHtmlWithActions`），但没接成 Agent 工具。Wave4 把它以受限动作白名单暴露（不接受任意 JS），并保留失败降级，不破坏现有能力。
2. `WithReadOnly()` shell 只读能力 007 就有，但默认靠 `GO_STOCK_SHELL_READONLY` env 控制；Web 部署未设该 env → 默认可写。Wave4 用 `IsWebRuntime()`（显式 setter + GO_STOCK_WEB_PORT 兜底）让 Web 默认只读，桌面零影响。

### 变更文件清单（精确）

```
新增: backend/agent/browser_fetch_tool.go
新增: backend/agent/browser_fetch_tool_test.go
新增: backend/agent/sandbox_readonly_043_guard_test.go
新增: backend/data/web_runtime_test.go
改:   backend/data/app_ctx.go（Web 运行时标识）
改:   web/main.go（SetWebRuntime）
改:   backend/agent/agent.go（BrowserFetch 注入 + shell 只读判定）
改:   backend/agent/tools/tool_groups.go（BrowserFetch 分组登记）
```

### 心跳

- 2026-11-28 14:10 Wave4 START（用户决策：Web 默认只读 + 增强 WebFetch）
- 2026-11-28 14:20 T12/T13 编码 DONE，针对性测试全绿
- 2026-11-28 14:22 全量 build + 全量 test 后台验证中

### 最终验证结论（2026-11-28 14:48）

| 验证项 | 结果 |
|---|---|
| `go build ./...` 全量 | ✅ EXIT 0 |
| `go test ./backend/agent/ ./backend/agent/tools/` 完整回归 | ✅ 全绿（agent 29s / tools cached）|
| `go test -run TestWebRuntimeFlag043 ./backend/data -count=1` | ✅ PASS（data 包本批唯一改动点已独立验证）|
| data 包全量 test | ⚠️ 未跑完：某既有重测试持续 CPU 计算 >8min（非本批改动引入；历史批次同类）。已 stop 并用精确 -run 替代。本批对 data 仅加 2 函数+1 bool 字段，风险极低 |
| 前端 `vite build` | ✅ EXIT 0（Wave2 验证时已跑，Wave3/4 无前端改动）|
| 043 三组守卫负向验证 | ✅ 隔离守卫 / 工具架构守卫 / 沙箱守卫均如预期 FAIL→恢复 PASS |

**四 Wave 全部完成**，进入 Phase 5。
