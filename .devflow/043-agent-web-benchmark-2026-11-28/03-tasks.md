# TASK: 043-agent-web-benchmark

- **Req ID**: `043-agent-web-benchmark-2026-11-28`
- **创建日期**: `2026-11-28`
- **版本**: `v1.0`
- **template-version**: `v1.0.0`
- **状态**: `待确认`
- **关联**: `@.devflow/043-agent-web-benchmark-2026-11-28/01-analysis.md`、`@.devflow/043-agent-web-benchmark-2026-11-28/02-design.md`、`@.devflow/043-agent-web-benchmark-2026-11-28/02a-variants.md`
- **作者**: AI（Planner 角色）+ 人工 review

---

## 执行顺序

采用 **V2 风险递进**（用户 2026-11-28 确认）。四个业务 Wave 顺序执行，每 Wave 内任务并行，Wave 间顺序依赖：

```
Wave 1（Web 补线 · 隔离风险最高）: T01 → T02 → (T03 ∥ T04) ; T01 → T05 ; T06 ; T01 → T07
Wave 2（前端健壮）: T08 → T09 ; T10
Wave 3（工具检索）: T11 → T12
Wave 4（通用能力 + 横切）: T13 ; T14 ; T15（依赖 T07/T09/T12）

拓扑 Wave（Kahn 自动重算，机器校验结果）:
  拓扑W1: T01, T06, T08, T10, T11, T13, T14
  拓扑W2: T02, T05, T07, T09, T12
  拓扑W3: T03, T04, T15
```

> 业务 Wave = 执行分组（按 V2 顺序）；拓扑 Wave = 依赖层级（机器校验用）。二者不冲突。

## 任务清单

```xml
<task id="T01" parallel="true" status="pending">
  <name>Web 用户维度 key 统一生成器</name>
  <read_files>
    backend/agent/agent_feedback_api.go（CurrentUserKey 现状）
    utils/auth.js（u:<uid>: 口径）
    .workbuddy/memory/MEMORY.md（028 双库分离口径）
  </read_files>
  <write_files>
    backend/agent/web_user_key.go（新增）
    backend/agent/web_user_key_test.go（新增）
  </write_files>
  <action>
    新增 Web 用户维度 key 生成器：接受 userID，产出形如 u:<userID>: 的分片前缀，供 LTM/KB/画像/自进化统一调用。
    沿用 utils/auth.js 的 u:<uid>: 口径与 028 双库分离约定；桌面端 userID=0 分支返回原 key（零影响）。
    写单元测试覆盖 userID=0 与 userID>0 两分支，防桌面回归。
  </action>
  <verify>
    go test -run TestWebUserKey ./backend/agent -v（确认 === RUN 真实执行，防假绿）
  </verify>
  <done>生成器产出正确分片 key；桌面 userID=0 分支字节稳定；AC-13 隔离基础就绪</done>
  <depends_on></depends_on>
</task>

<task id="T02" parallel="false" status="pending">
  <name>LTM 向量库按 userID 分片</name>
  <read_files>
    backend/agent/long_term_memory.go（initLongTermMemoryStore / SearchRelevant / AddMemory）
    backend/agent/web_user_key.go（T01 产出）
    backend/data/ltm_retention.go（Metadata["user"] 分组口径）
  </read_files>
  <write_files>
    backend/agent/long_term_memory.go（仅 Web 路径注入 userID 分片）
    backend/agent/ltm_web_shard_test.go（新增）
  </write_files>
  <action>
    把 chromem collection key 从 machineID 级改为含 userID 分片（用 T01 生成器），沿用 028 双库分离语义。
    桌面分支（userID=0）保持原 key 不变——严禁改桌面路径（ADR-001）。
    AddMemory/SearchRelevant 的 Web 调用须从 AgentMeta 拿 userID（沿用 agentUserID(ctx) 口径）。
    测试用 t.TempDir() 独立库，两 userID 交叉验证：A 写入 B 检索不到。
  </action>
  <verify>
    go test -run TestLTMWebUserShard ./backend/agent -v
  </verify>
  <done>AC-1：A 可检索自己记录，B 检索不到 A；桌面分支零影响</done>
  <depends_on>T01</depends_on>
</task>

<task id="T03" parallel="true" status="pending">
  <name>LTM 四个 stub handler 真实化</name>
  <read_files>
    internal/handlers/web_handler.go（2166-2188 四个 stub）
    backend/agent/long_term_memory.go（T02 产出）
    internal/webserver/server.go（616-618 路由）
  </read_files>
  <write_files>
    internal/handlers/web_handler.go（仅四个 LTM handler）
  </write_files>
  <action>
    GetAiConfigId 保持返 0（自动默认值）；SetAiConfigId 从 501 改为真实设置；
    Info 从假数据改为真实 ready/documentCount（按 userID）；Search 从空数组改为真实检索结果（按 userID）。
    统一响应格式 gin.H{"code":0,"message":"success","data":...}；沿用 middleware 拿 userID。
  </action>
  <verify>
    go build -o go-stock-web-043.exe ./web/ （后台跑）+ API 实测两账号交叉
  </verify>
  <done>AC-1/AC-2：端点不再返回 501/stub 形状；按 userID 隔离</done>
  <depends_on>T02</depends_on>
</task>

<task id="T04" parallel="true" status="pending">
  <name>自进化 recall 带 userID</name>
  <read_files>
    backend/agent/agent_self_evolution.go（loadLastSessionRecall / CurrentUserKey("")）
    backend/agent/web_user_key.go（T01 产出）
  </read_files>
  <write_files>
    backend/agent/agent_self_evolution.go（仅 recall key 注入点）
  </write_files>
  <action>
    buildSelfEvolutionPrompt 的 loadLastSessionRecall 调用改为用 req.UserID 构造 key（经 T01 生成器）。
    沿用 041 口径：fail-closed 丢弃无 userID 的进程级缓存，直连用户维度检索。
    桌面 userID=0 分支保持原行为。
  </action>
  <verify>
    go test -run TestPromptAssemblyUsesUserScopedProfile ./backend/agent -v（历史负向脚本重跑，L-72）
  </verify>
  <done>AC-1/AC-13：自进化召回按 userID 隔离；桌面分支零影响；历史隔离测试不退化</done>
  <depends_on>T02</depends_on>
</task>

<task id="T05" parallel="true" status="pending">
  <name>画像自动学习 Web 启用</name>
  <read_files>
    internal/handlers/web_handler.go（2191-2200 画像 handler）
    backend/agent/agent_context.go（loadUserProfileFor）
    backend/data/user_settings API
  </read_files>
  <write_files>
    internal/handlers/web_handler.go（仅画像 handler）
    backend/agent/agent_self_evolution.go（画像学习触发点）
  </write_files>
  <action>
    把 Web 画像从"仅文本持久化"改为"自动学习启用"：对话后触发画像提取，写入按 userID 分片的 user_profile。
    沿用现有 user_settings 表（userID 列已有，零 schema 变更）；不引入新表。
  </action>
  <verify>
    go test -run TestProfileIsolation ./backend/agent -v + API 实测
  </verify>
  <done>AC-3：画像按 userID 更新；其他用户画像不受影响</done>
  <depends_on>T01</depends_on>
</task>

<task id="T06" parallel="true" status="pending">
  <name>断点恢复 Web 路由</name>
  <read_files>
    backend/agent/agent_checkpoint.go / agent_resume.go（已实现）
    internal/webserver/server.go（路由注册风格）
    internal/handlers/ai_handler.go（AgentChat handler 风格）
  </read_files>
  <write_files>
    internal/webserver/server.go（新增 protected POST /ai/agent/resume）
    internal/handlers/ai_handler.go（新增 ResumeAgentHandler）
    frontend/src/services/wails-bridge.js（新增 bridge 函数）
  </write_files>
  <action>
    为已有的 checkpoint/resume 能力补 Web HTTP 路由与 bridge。沿用 protected 鉴权 + userID 隔离（checkpoint 按 userID 读取）。
    不改 agent_checkpoint.go / agent_resume.go 核心逻辑（已实现）。
    ⚠️ bridge 只改 services/ 那份，禁改 wailsjs/（L-68）。
  </action>
  <verify>
    go build -o go-stock-web-043.exe ./web/ + API 实测 checkpoint→resume 从断点继续
  </verify>
  <done>AC-4：resume 从断点继续；无路由时明确错误非 404</done>
  <depends_on></depends_on>
</task>

<task id="T07" parallel="true" status="pending">
  <name>Agent KB QA 链路真实化</name>
  <read_files>
    internal/handlers/web_handler.go（2186-2188 ChatWithAgentKBQAHandler stub）
    internal/handlers/knowledge_base_handler.go（028 已真实化的检索函数）
    backend/agent/web_user_key.go（T01 产出）
  </read_files>
  <write_files>
    internal/handlers/web_handler.go（仅 ChatWithAgentKBQAHandler）
  </write_files>
  <action>
    ChatWithAgentKBQAHandler 从 stub 改为复用 knowledge_base_handler.go 的检索函数（kbUserID 已隔离）。
    不新建检索逻辑，只补 Agent 调用链；userID 经 kbUserID(c) 传递保持一致。
  </action>
  <verify>
    go build -o go-stock-web-043.exe ./web/ + API 实测两账号交叉
  </verify>
  <done>AC-2：Agent KB QA 返回真实答案；跨用户检索不到他人文档</done>
  <depends_on>T01</depends_on>
</task>

<task id="T08" parallel="true" status="pending">
  <name>SSE 多会话 key 派生</name>
  <read_files>
    frontend/src/services/wails-bridge.js（createSSEConnection / ChatWithAgent / abortSSEByKey）
    frontend/src/components/agent/useAgentStream.js（会话状态隔离）
  </read_files>
  <write_files>
    frontend/src/services/wails-bridge.js（仅 SSE key 相关行）
  </write_files>
  <action>
    把固定 key 'ChatWithAgent' 改为按 sessionId 派生（如 `ChatWithAgent:<sessionId>`）。
    ChatWithAgent 与 AbortChatWithAgentBySession 两端 key 必须一致；沿用 EventsOn 返回的 cleanup（L-17）。
    ⚠️ 只改 services/ 那份 bridge，禁改 wailsjs/。
  </action>
  <verify>
    playwright 实机双会话并发验证：两路 SSE 互不顶掉、互不中止
  </verify>
  <done>AC-6：双会话并发互不干扰；abort 不串会话</done>
  <depends_on></depends_on>
</task>

<task id="T09" parallel="true" status="pending">
  <name>流式错误渲染</name>
  <read_files>
    frontend/src/services/wails-bridge.js（error emit 点 1598/1660/1671）
    frontend/src/components/agent/useAgentStream.js（onAgentMessage）
    frontend/src/components/agent/MessageGroup.vue（消息渲染）
  </read_files>
  <write_files>
    frontend/src/components/agent/useAgentStream.js（error 消费分支）
    frontend/src/components/agent/MessageGroup.vue（错误卡片）
  </write_files>
  <action>
    onAgentMessage 读取 msg.error 字段，落一条 error 类型消息并显示失败原因，结束 loading 态。
    沿用现有消息渲染范式（不引入新 UI 框架）；错误内容走 DOMPurify sanitize。
  </action>
  <verify>
    构造 error SSE + playwright 实机验证错误卡片可见
  </verify>
  <done>AC-5：错误可见、loading 结束、不再静默吞掉</done>
  <depends_on>T08</depends_on>
</task>

<task id="T10" parallel="true" status="pending">
  <name>工具结果下钻</name>
  <read_files>
    frontend/src/components/agent/MessageGroup.vue（工具卡片 88-111）
    frontend/src/components/agent/useAgentStream.js（tool_calls 聚合）
  </read_files>
  <write_files>
    frontend/src/components/agent/MessageGroup.vue（工具卡片展开区）
  </write_files>
  <action>
    工具卡片点击后展开原始参数与完整结果（可折叠）。沿用现有卡片状态机，不重构消息渲染。
    展开内容走 sanitizeMd；不打断对话上下文。
  </action>
  <verify>
    playwright 实机验证：点击工具卡片展开详情、再点击收起
  </verify>
  <done>AC-7：工具结果可下钻</done>
  <depends_on></depends_on>
</task>

<task id="T11" parallel="true" status="pending">
  <name>内置工具接 ToolSearch</name>
  <read_files>
    backend/agent/agent.go（getToolsByQuestion / buildStaticTools / alwaysVisibleTools）
    backend/agent/tools/tool_groups.go（分组 / 常驻白名单）
    backend/agent/tools/tool_desc_trim.go（MarkMCPTools 现状）
  </read_files>
  <write_files>
    backend/agent/agent.go（内置工具标记 + ToolSearch 注入）
    backend/agent/tools/tool_groups.go（常驻白名单调整）
  </write_files>
  <action>
    把 eino toolsearch.NewMiddleware 的覆盖范围从 MCP 扩展到内置工具：非核心组工具标记为动态，由 ToolSearch 按需召回。
    核心常驻白名单（11 个）强制保留，防工具"消失"（ADR-003，L-72 负向必跑）。
    桌面端 userID=0 走同一逻辑（无桌面专属分支，因工具层本就共享）。
  </action>
  <verify>
    go test -run TestToolSearchBuiltin ./backend/agent -v + token 开销对比脚本
  </verify>
  <done>AC-12：注入工具数与 token 估算量化下降；核心工具不消失</done>
  <depends_on></depends_on>
</task>

<task id="T12" parallel="true" status="pending">
  <name>工具检索负向回归</name>
  <read_files>
    backend/agent/tools/tool_groups.go（T11 产出）
    .devflow/memory/LESSONS.md（L-72 历史负向脚本口径）
  </read_files>
  <write_files>
    backend/agent/tool_search_negative_043_test.go（新增）
  </write_files>
  <action>
    负向验证：人为破坏常驻白名单/动态标记后测试必须 FAIL（防假绿，L-74 守卫审查）。
    覆盖失效面：核心工具逐类召回、问题分类边界、空结果降级。
  </action>
  <verify>
    go test -run TestToolSearchNegative043 ./backend/agent -v（确认 === RUN 真实执行）
  </verify>
  <done>AC-12/AC-13：负向破坏必 FAIL，工具检索不退化</done>
  <depends_on>T11</depends_on>
</task>

<task id="T13" parallel="true" status="pending">
  <name>WebFetch 浏览器工具增强</name>
  <read_files>
    backend/agent/tools/web_search_tool.go（WebFetch 现状）
    backend/agent/tools/markdown_image_tool.go（chromedp 复用点）
  </read_files>
  <write_files>
    backend/agent/tools/web_search_tool.go（WebFetch 增强）
    backend/agent/tools/web_fetch_043_test.go（新增，含降级路径）
  </write_files>
  <action>
    复用现有 chromedp 增强 WebFetch：支持多步导航/点击取数，返回结构化结果。
    失败降级到现有 DeepSeek Search API（AC-9 降级路径）；超时与失败处理沿用瞬态重试口径。
    不引入 playwright 等新依赖。
  </action>
  <verify>
    go test -run TestWebFetchEnhanced ./backend/agent/tools -v（本地测试页面）
  </verify>
  <done>AC-9：浏览器取数可用；依赖缺失时降级不报错</done>
  <depends_on></depends_on>
</task>

<task id="T14" parallel="true" status="pending">
  <name>只读沙箱 Web 可达</name>
  <read_files>
    backend/agent/agent.go（createDeepAgent 挂载点）
    backend/agent/tools/filesystem_backend.go / streaming_shell.go（只读模式）
    internal/handlers/ai_handler.go（agentMode 参数）
  </read_files>
  <write_files>
    backend/agent/agent.go（仅 Web 侧 DeepAgents 沙箱可达性调整）
  </write_files>
  <action>
    确认 Web 端 DeepAgents 模式下文件/Shell 只读沙箱可达（GO_STOCK_SHELL_READONLY 默认）。
    若受 rootDir 限制导致 Web 不可用，补 Web 专用 rootDir 配置；不改沙箱核心实现。
    负向测试：越权访问宿主文件必须被拦截。
  </action>
  <verify>
    go test -run TestSandboxReadOnly043 ./backend/agent -v + 负向越权测试
  </verify>
  <done>AC-11：沙箱 Web 可达且越权被拦截</done>
  <depends_on></depends_on>
</task>

<task id="T15" parallel="false" status="pending">
  <name>横切隔离负向回归</name>
  <read_files>
    .devflow/memory/LESSONS.md（L-72/L-73/L-74）
    backend/agent/（T01~T14 全部新增测试）
  </read_files>
  <write_files>
    backend/agent/isolation_regression_043_test.go（新增汇总回归）
  </write_files>
  <action>
    汇总回归：重跑历史隔离负向脚本（032~042）+ 本批新增负向用例。
    覆盖：LTM/KB/画像/自进化/工具检索/沙箱六面的跨用户与写权限。
    守卫自身审查：人为破坏任一隔离点必须 FAIL（L-74）。
  </action>
  <verify>
    go test -run 'TestIsolation|TestWebUserShard|TestToolSearch' ./backend/agent -v（Windows 注意 | 管道符 → 分多次跑）
  </verify>
  <done>AC-13：全部新增能力隔离不破坏；历史负向不退化</done>
  <depends_on>T07,T09,T12</depends_on>
</task>
```

## 状态字段说明

- `status="pending"` — 未开始
- `status="in_progress"` — 进行中（同时只允许一个非 [P] 任务为此状态）
- `status="done"` — 已完成（verify 通过）
- `status="blocked"` — 阻塞（必须在文件末尾「阻塞日志」记录）

## 阻塞日志

| 任务 | 阻塞原因 | 待人工决策项 | 时间 |
|---|---|---|---|
|  |  |  |  |

## Fix 任务（来自 REVIEW / INTEGRATION）

> Phase 6 对抗审查或 Phase 7 灰度发现问题时，在此追加 Fix 任务（T-F01 起）。当前无。

## 自检记录（AI 人工核验，非机器检查）

- **NON_ATOMIC_TASK**：T02/T11 涉及文件 ≤4、预估改动 <500 行，符合原子性；其余任务均 ≤4 文件。
- **DAG 深度**：拓扑 Wave 3 层 ≤ 15/2，符合。
- **Wave 并行度**：拓扑 W1 有 7 个独立任务（7/15≈47%），低于 60% 建议值——原因：业务 Wave 按 V2 风险递进串行（用户确认），拓扑并行度让位于风险可控，已在 ADR/V2 记录取舍。
- **WARN_VERIFY_ABSENT**：15 任务均有 verify 命令，无缺失。
- **机器校验**：`devflow task --file 03-tasks.json` 通过（15 任务 / 依赖完整 / 无环 / Wave 自动重算）。
