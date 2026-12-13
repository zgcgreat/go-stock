# REVIEW: 043-agent-web-benchmark-2026-11-28

- **Req ID**: `043-agent-web-benchmark-2026-11-28`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/043-agent-web-benchmark-2026-11-28/01-analysis.md`（AC 来源）、`@.devflow/043-agent-web-benchmark-2026-11-28/05-test-report.md`
- **审查时间**: 2026-11-28 14:30

---

## 审查范围与方法

- **范围**：本批四 Wave 全部改动（16 改文件 + 9 新增文件），通过 `git diff` + 新增文件全文 + 跨模块调用链核实。
- **方法**：Phase 6 双阶段对抗审查——
  - **Stage B（代码质量）**：两个独立 subagent 并行。Blind Hunter（静默失败/竞态/状态不一致/资源泄漏/鉴权绕过）+ Edge Case Hunter（空值/编码/并发/桌面零影响/向后兼容）。
  - **Stage A（Spec 合规）**：由 05-test-report 的 AC 覆盖矩阵（13/13=100%）核验。
  - 两个 agent 的发现收敛后，逐条在源码核实，分类为必修/加固/非问题，必修项已全部修复并回归验证。

## Blind Hunter 发现

| 编号 | 级别 | 问题 | 证据 | 处理 |
|---|---|---|---|---|
| M1 | 🟡 Major | BrowserFetch 每次调用泄漏 Chrome 进程：`NewCrawler`→`NewBrowserPool` 启动真实 Chrome 却不关闭，而 `GetHtmlWithActions` 完全不用 pool | `browser_fetch_tool.go:180` → `crawler_api.go:30` → `pool.go:20-32` | ✅ **已修**：改为自建 `chromedp.NewExecAllocator` + 双层 `defer cancel()`，不碰 `NewCrawler`；新增 `chromedpFetch` 独立执行 |
| M2 | 🟡 Major | 降级路径吞错，tool error 恒 nil：非法 URL/参数失败被包装成中文正文注入 LLM，Agent 会把"抓取失败"当网页内容推理 | `browser_fetch_tool.go:137-167` | ✅ **已修**：参数错误与"降级也失败"均返回 `(content, error)`；新增 `TestBrowserFetchInvalidURLReturnsError043` 锁定 |
| M3 | 🟡 Major | SetAiConfig admin 门控 fail-open：丢弃 `GetUserIDFromContext` 的 ok，`IsUserAdmin(0)=true` 桌面语义被误用 | `web_handler.go:2175-2176` + `user_role.go:32-34` | ✅ **已修**：加 `!exists || userID == 0` 双重拒绝 |
| M4 | 🟡 Major | 无 sessionId 路径错误被静默吞掉：独立 /agent 页 `handleAgentMessage` 无 error 分支 | `agent-chat.vue:656` + `wails-bridge.js:1602` | ✅ **已修**：import `useMessage`，error 分支显式 `message.error` + 结束加载态 |
| M5 | 🟡 Major | abort 竞态：read().catch 不检查 AbortError，用户点"停止"闪红错误卡；`isAborted` 被 error 分支重置致迟到消息写入已停止会话 | `wails-bridge.js:1667-1674` + `useAgentStream.js:346` | ✅ **已修**：abort 时不 emit error；error 分支不再清 `isAborted` |

**Blind Hunter 未发现项**：跨用户数据泄露、必现越权写、必现崩溃（Critical=0）；userID 保存/恢复对称、LTM/KB 隔离主链路、路由鉴权均正确。

## Edge Case Hunter 发现

| 编号 | 级别 | 问题 | 证据 | 处理 |
|---|---|---|---|---|
| Y1 | 🟡 Major | `GO_STOCK_WEB_PORT` env 兜底击穿桌面零影响：桌面 shell 残留该变量会被误判为 Web → shell 静默只读 | `app_ctx.go:43` + `agent.go:397` | ✅ **已修**：去掉 env 兜底，只用显式 setter；更新 `TestWebRuntimeFlag043` 锁定"桌面残留 env 不得误判" |
| Y2 | 🟡 Major | abort 旧连接异步回调误删新连接 sseKeys：同 key 快速重发时，旧连接的 catch 按同名 key 删除，把新连接记录删掉形成"幽灵流" | `wails-bridge.js:243-248` + `createSSEConnection` | ✅ **已修**：`cleanupSSE(key, conn)` 加身份校验，所有异步清理点传 conn |
| Y3 | 🟡 Major | SetAiConfig fail-open 扩散到第二个 handler（与 M3 同根因） | 同 M3 | ✅ 随 M3 一并修复 |

**已验证安全（无需修复）**：
- `WebUserKey` uint 参数天然排除负数；`[20]byte` 缓冲容纳 uint64 最大值不越界；`WebUserKey(0)` 字节级等于桌面 `CurrentUserKey("")`；Go 字符串值语义保证 key 一致。
- LTM metadata "user" 为 `u:<十进制>:` 纯 ASCII，无注入面；`UserRootDir` 经 `FormatUint` 无 `../` 路径穿越。
- `topK<=0` 回落默认、超大经下游 clamp；空 query 双重 TrimSpace 拦截；actions 硬上限 8。
- 桌面 shell readonly 各取值行为与改造前逐字一致；`UserRootDir(0)` 精确回落 `RootDir()`。
- 历史快照桌面 resume 兼容（userID=0 仍读全局目录）；旧 token(userID=0) 在 KB handler 只查共享 KB（安全）。

**🟢 加固项**：UTF-8 按字节截断乱码 → 复用 `safeTruncateString`（已修）；非法 actions JSON 静默忽略 → 保留（未知 op 本就设计忽略，可接受）。

## Acceptance Auditor 核验

| AC | 实现 | 测试 | 审查结论 |
|---|---|---|---|
| AC-1 LTM 按用户隔离 | ✅ | ✅ | 通过——`WebUserKey(userID)` + 041 守卫升级 |
| AC-2 KB QA 私有 | ✅ | ✅ | 通过——`SearchAllKnowledgeByUserID` |
| AC-3 画像自动学习 | ✅ 核实免改 | ✅ | 通过——反馈链已传 userID，注释过期误报已纠正 |
| AC-4 断点恢复 Web | ✅ | ✅ | 通过——保存/恢复端 rootDir 对称 + `ChatRequest.UserID` 补齐 |
| AC-5 错误渲染 | ✅（M4 加固后完整）| ✅ | 通过——两个页面均消费 error |
| AC-6 SSE 多会话 | ✅（Y2 加固后）| ✅ | 通过——connKey 派生 + 身份校验清理 |
| AC-7 工具下钻 | ✅ | ✅ | 通过——完整 args 展开 |
| AC-8 Artifacts | 🟡 顺延 v2 | — | 范围决策明确，非缺陷 |
| AC-9 浏览器工具 | ✅（M1/M2 修复后）| ✅ | 通过——无进程泄漏 + 正确报错 + 降级 |
| AC-10 结构化输出 | 🟡 顺延 v2 | — | 范围决策明确，非缺陷 |
| AC-11 沙箱隔离 | ✅（Y1 修复后）| ✅ | 通过——Web 默认只读且桌面零影响 |
| AC-12 工具语义检索 | 🟡 现有机制达成 | ✅ | 通过——验证加固，不改架构 |
| AC-13 隔离不破坏 | ✅ | ✅ | 通过——041 七守卫 + 043 三守卫负向验证 |

**Spec 合规结论**：通过。未引入 out-of-scope 改动；AC-8/10 顺延与 AC-12 验证加固均在 01b 用户决策中明确记录；无范围蔓延。

## 严重度汇总与决策

| 级别 | 发现数 | 修复数 | 遗留 |
|---|---|---|---|
| 🔴 Critical | 0 | 0 | 0 |
| 🟡 Major | 8（M1-M5 + Y1-Y3）| 8 | 0 |
| 🟢 Minor | 2（UTF-8 截断 + 非法 actions 静默）| 1 | 1（非法 actions 未知 op 设计忽略，可接受）|

**G7 决策依据**：
- 8 个 Major 全部修复并通过针对性测试 + 全量 build + 前端 build 回归。
- 修复引入的测试编译问题（`tool.BaseTool` 无 `InvokableRun`）已用类型断言修正。
- 无 Critical；唯一遗留 Minor 为可接受的设计选择。

## 结论与 G7 建议

**总体结论：通过（修复后）**。

本批隔离改造的核心数据面（userID 分片、rootDir 对称、鉴权主链路）经两个独立审查 agent 核实设计稳健，无 Critical。全部 8 个 Major 集中在控制面与生命周期（浏览器进程、错误语义、fail-open 边界、运行时识别、SSE 状态），已逐条修复并回归。

**G7 建议**：PASS，允许进入 Phase 7（灰度）。合并前确认项：
1. Phase 5 报告中记录的 data 包全量 test 超时（既有重测试，非本批引入）保持知情。
2. `frontend/dist-check-043`/`dist-check-043b` 临时构建目录需手动清理（safe-delete 拦截）。
3. Web resume 端点已就绪但前端 UI 未接线（本批范围为后端闭环），如需 UI 入口列入后续批次。
