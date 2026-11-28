# 042 上游同步影响分析：d70fbcc..e8a646f（1 提交）

- **基线**: dev-web HEAD=`61bda89`（041 已同步至 d70fbcc）
- **上游**: `d70fbcc..e8a646f` = 1 提交，7 文件，+358/-115
- **主题**: `fix(ai): AI请求与爬虫代理彻底分离，AI配置代理开关单项优先`
- **分析时间**: 2026-11-28 10:56

## 1. 提交意图拆解（上游做了什么）

| 层 | 改动 | 语义 |
|---|---|---|
| 代理策略 | AI chat/embedding/Agent 请求**不再读全局爬虫代理**，只看 AI 配置自身 `HttpProxyEnabled` + `HttpProxy` | 单项关闭 → 恒直连（即使全局代理开启）；单项开启但未填地址 → 直连，不回退全局 |
| 环境劫持 | 7 个 provider 分支（openai/deepseek/ark/qwen/openrouter/claude/ollama/gemini）显式注入 `HTTPClient` | 屏蔽 `HTTP_PROXY`/`HTTPS_PROXY` 环境变量隐式劫持 |
| embedding | chromem-go 裸 `http.Client` 改自建 `newOpenAICompatEmbeddingFunc`（复刻 v0.7.0 逻辑） | 修复国内端点被环境变量代理断连（EOF/TLS 超时） |
| 老问答链路 | `askAiInternal` / `AskAiWithToolsDepth` 单项代理关闭时改 `CreateDirectHTTPClientWithTimeout` | `global` 模式下 AI 请求不被爬虫代理劫持 |
| 抓取分流 | 新增 `IsDomesticHost` / `ResolveProxyURLForEndpoint`（30+ 国内 AI 平台/图床/CDN 后缀） | 抓取类请求按目标域名分流，国内恒直连 |
| 视觉图片 | `imageDataToBase64` 外链下载改用 `ResolveProxyURLForEndpoint(img)` | 国内图床不再被代理断连 |
| 清理/测试 | 删除无调用 `buildProxyHTTPClient`；新增 `httpclient_test.go`（22 例域名判定）+ proxy test 4→5 例 | 单元测试覆盖 |

## 2. 本地偏离面（d70fbcc..HEAD，关键：不能整文件 checkout）

| 文件 | 本地偏离 | 同步策略 |
|---|---|---|
| `backend/agent/chat_model_factory.go` | **0** | ✅ 可直接 checkout 上游版 |
| `backend/agent/chat_model_factory_proxy_test.go` | **0** | ✅ 可直接 checkout 上游版 |
| `backend/data/httpclient.go` | **0** | ✅ 可直接 checkout 上游版 |
| `backend/data/httpclient_test.go` | 不存在（上游新增） | ✅ 直接新增 |
| `backend/agent/agent_api.go` | 129 行（041 提示词两段式 + `loadUserProfileFor(req.UserID)` 隔离） | ⚠️ 精准 reapplay 2 行 imageDataToBase64 |
| `backend/agent/long_term_memory.go` | 429 行（041 双库分离 + `Metadata["user"]` prune + embedding 熔断 + 双库索引） | ⚠️ 精准 reapplay 注释 + import + embedFunc 构造 + 4 个新函数 |
| `backend/data/openai_tools.go` | 12 行（014 F12 UserID 透传 + `SaveAIResponseResult` userID 变参） | ⚠️ 精准 reapplay 2 处 client 选择 |

## 3. 隔离 / 铁律风险审查

| 风险点 | 判定 | 依据 |
|---|---|---|
| AI 配置代理是否跨用户串味 | ✅ 无新增风险 | `aiConfig.HttpProxyEnabled/HttpProxy` 本就是 AIConfig 自身字段，`ResolveAIConfigForUser` 私有优先→共享回落的既有语义未变；本次只改变"读谁"，不改"读哪份配置" |
| `chat_model_factory.go` 整文件覆盖丢隔离 | ✅ 无隔离代码 | 该文件零本地偏离，041/040 隔离改动均不在其中（`loadUserProfileFor` 在 `agent_api.go`） |
| LTM embedding 双库分离被覆盖 | ⚠️ **高危** | 上游 `long_term_memory.go` diff 基于上游单库版；本地 041 已改双库 + prune 按 `Metadata["user"]` 分组。必须逐 hunk 精修，禁止整文件覆盖 |
| `Metadata["user"]` prune 被破坏 | ✅ 不触碰 | 上游本次 diff 只动 embedding 函数区（276~400 行），prune 区在本地 `ltm_retention.go`（独立文件），无交叉 |
| `agent_api.go` 提示词两段式被覆盖 | ⚠️ **高危** | 必须只替换 `imageDataToBase64` 内 2 行，禁止 checkout |
| `openai_tools.go` UserID 透传被覆盖 | ⚠️ **高危** | 014 F12 的 `UserID: o.UserID` + `SaveAIResponseResult` 变参必须保留，只替换 client 选择 2 处 |
| 桌面端零改动 | ✅ 满足 | 7 文件无 `app.go`/`main.go`/`wailsjs/`；`agent_api.go` 是后端包共享，桌面端行为受益于代理修复（非破坏性） |
| 前端 dist 是否需重建 | ✅ 不需要 | 本次零前端文件改动；AI 配置代理开关 UI 在 `ai-config-manager.vue:516` 已存在，语义变化是纯后端 |

## 4. 隐藏差异（上游基线 ≠ 本地实现，需单独决策）

**`imageDataToBase64` 图片下载客户端三方不一致**：
- 上游 d70fbcc（基线）：`data.CreateGlobalProxiedHTTPClient(60s)` —— 跟随全局爬虫代理
- 本地 dev-web：**`data.CreateHTTPClientWithTimeout(60s)`** —— 041/更早批次已偏离为直连
- 上游 e8a646f（目标）：`data.CreateProxiedHTTPClient(60s, data.ResolveProxyURLForEndpoint(img))` —— 国内直连/海外走代理

→ 结论：本地已修"国内图床被断连"的一半问题（恒直连），但丧失了海外图床走代理能力。同步到目标版可两者兼得，**采用上游目标版**。

## 5. 影响矩阵

| 维度 | 影响 | 风险等级 |
|---|---|---|
| AI 请求代理 | 行为变更：AI 请求从"跟随全局代理"改为"只看 AI 配置单项代理" | 中（用户需在 AI 配置页单独开启代理；此前靠全局代理的用户会断连 → 需在灰度说明中提示） |
| 全局代理模式（HttpProxyMode=global） | AI 请求从"走代理"改为"直连"（单项关闭时） | 中（同上） |
| 爬虫/新闻/图床抓取 | 国内域名新增直连白名单，海外仍走代理 | 低（修复性） |
| 多用户隔离 | 无新增面；既有 041 隔离代码全部保留 | 低 |
| 前端/API/路由 | 零改动 | 无 |
| 编译/测试 | `buildChatModelHTTPClient` / `newChatModelTransport` 签名变更（2 处调用 + 3 处测试） | 中（需全量 go build + 定向 go test） |

## 6. 验证计划

1. `go build ./...`（全量编译，捕获签名变更溢出）
2. `go test ./backend/agent -run 'TestNewChatModelTransport|TestResolveAIProxy'`（上游新增测试）
3. `go test ./backend/data -run 'TestIsDomesticHost'`（22 例域名判定）
4. `go test ./backend/agent -run 'TestPromptIsolation041'`（041 隔离守卫回归）
5. `go test ./backend/agent -run 'Test.*Proxy|Test.*Cache'`（代理+缓存面回归）
6. 源码守卫：确认 `loadUserProfileFor(req.UserID)` / `Metadata["user"]` / `UserID: o.UserID` 三处仍在
7. 三层集合差：本次零路由/零 handler/零 bridge 改动 → 无需前端集合差

## 7. 决策点（待用户确认）

- **D1**：代理语义变更是否全量同步？→ 建议全量（上游修复明确，且本地已偏离到恒直连，同步后能力更完整）
- **D2**：LTM embedding 是精修同步还是跳过？→ 建议精修同步（Web LTM 运行时虽 501 禁用，但配置能力已落，保持源码一致避免后续启用时踩坑）
- **D3**：`imageDataToBase64` 三方差异采用哪版？→ 建议采用上游目标版（国内直连 + 海外走代理）
