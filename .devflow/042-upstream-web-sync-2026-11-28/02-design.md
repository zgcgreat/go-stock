# 042 同步方案设计

- **Req ID**: `042-upstream-web-sync-2026-11-28`
- **基线**: d70fbcc..e8a646f（1 提交，代理分离修复）
- **模式**: Strict（架构语义变更 + 3 文件本地偏离）

## 1. 波次计划（Wave）

| Wave | 内容 | 文件 | 策略 |
|---|---|---|---|
| W1 | 零偏离文件直接覆盖 + 新增测试 | `chat_model_factory.go` / `chat_model_factory_proxy_test.go` / `httpclient.go` / `httpclient_test.go` | `git checkout e8a646f -- <files>` |
| W2 | 精修 agent_api | `agent_api.go` | 只替换 `imageDataToBase64` 内 2 行（注释 + 客户端构造） |
| W3 | 精修 LTM embedding | `long_term_memory.go` | 逐 hunk：注释 2 行 + import 5 个 + embedFunc 构造 1 行 + 新增 4 函数 |
| W4 | 精修 openai_tools | `openai_tools.go` | 只替换 432/435、773/776 两处 client 选择 |
| W5 | 编译 + 定向测试 + 隔离守卫 | — | 见 sync-analysis.md 第 6 节 |

## 2. 精修锚点（精确行号/文本）

### W2 `agent_api.go`
```
- // 下载外链图片转 base64
- resp, err := data.CreateHTTPClientWithTimeout(60 * time.Second).R().Get(img)
+ // 下载外链图片转 base64（属抓取网页数据，走全局爬虫代理；国内图床直连避免被代理断连）
+ resp, err := data.CreateProxiedHTTPClient(60*time.Second, data.ResolveProxyURLForEndpoint(img)).R().Get(img)
```
⚠️ 必须保留同文件的 `loadUserProfileFor(req.UserID)`（041 隔离）。

### W3 `long_term_memory.go`
1. 头部注释 2 行：`chromem-go 的 NewEmbeddingFuncOpenAICompat 直接调用` → `自建 embedding 函数，代理规则与聊天模型一致`
2. import 增补：`bytes` / `encoding/json` / `math` / `net/http`（`sync` 本地已有）
3. `buildEmbeddingFuncWith` 内第 383 行注释 + 第 393 行：
   ```
   - // chromem-go 的 NewEmbeddingFuncOpenAICompat 内部已实现：
   + // newOpenAICompatEmbeddingFunc 内部已实现（逻辑复刻自 chromem-go）：
   - embedFunc := chromem.NewEmbeddingFuncOpenAICompat(baseUrl, aiConfig.ApiKey, model, nil)
   + embedFunc := newOpenAICompatEmbeddingFunc(baseUrl, aiConfig.ApiKey, model, buildEmbeddingHTTPClient(aiConfig))
   ```
4. `buildEmbeddingFuncWith` 函数结束后插入 4 个新函数：`buildEmbeddingHTTPClient` / `newOpenAICompatEmbeddingFunc` / `isNormalizedVectorL2` / `normalizeVectorL2`（取自上游 diff，无命名冲突已验证）
5. ⚠️ 保留 041 的 `Metadata["user"]` 分组 prune、`embeddingFailedCfgIDs` 熔断、双库索引——本次不动这些区域

### W4 `openai_tools.go`
两处（432/435、773/776）：
```
- client = CreateHTTPClientWithTimeout(timeout)
+ // AI 模型请求不使用爬虫代理：显式直连，即使全局代理为「全局所有请求」模式
+ client = CreateDirectHTTPClientWithTimeout(timeout)
```
⚠️ 必须保留 `UserID: o.UserID`（014 F12）与 `SaveAIResponseResult(..., userID ...uint)` 变参。

## 3. 验证清单（G5/G6 门控）

- [ ] `go build ./...` 全绿
- [ ] `go test ./backend/agent -run 'TestNewChatModelTransport|TestResolveAIProxy|TestPromptIsolation041'`
- [ ] `go test ./backend/data -run 'TestIsDomesticHost'`
- [ ] 隔离守卫三处源码锚点仍在（`loadUserProfileFor(req.UserID)` / `Metadata["user"]` / `UserID: o.UserID`）
- [ ] `git diff --stat` 与 Wave 清单一致（7 文件，无越界）
- [ ] 前端 dist 无需重建（零前端改动）

## 4. 回滚点

- 代码回滚：`git checkout 61bda89 -- <7 files>`（精确清单）
- 上游引用不动：`origin/dev` 保持 e8a646f

## 5. 待决策项

D1 代理语义全量同步 / D2 LTM embedding 精修同步 / D3 imageDataToBase64 采用上游目标版 —— 见 sync-analysis.md 第 7 节。
