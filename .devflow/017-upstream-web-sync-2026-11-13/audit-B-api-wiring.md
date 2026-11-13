# 017 批次 · 后端 API 符号级集合差审计（audit-B · api-wiring）

- **审计日期**: 2026-11-13
- **模式**: 只读审计（全程 `git show` / `git grep` / `Read` / `Grep`，零源码改动；仅产出本文件）
- **分支基线**: 本地 `dev-web` @ `32bbfa0`；上游 `origin/dev` @ `dbdf8e7`；`merge-base` = `c26304f`
- **本轮上游 5 提交** `4dcfd76..dbdf8e7`: `3aa0c20` → `3bcf7bb` → `fdef448` → `fd4db49` → `dbdf8e7`
- **方法**: 四层符号级集合差 + merge-base 三方比对（不用提交数判覆盖）
- **历史基线**: `.devflow/012-upstream-web-full-audit-2026-11-05/alignment-matrix.md` §3（P0-A 9 / P0-B 2 / P1 31 / 假 stub 16）、`.devflow/013-user-isolation-audit-2026-11-05/audit-report.md` §3 F7

> **铁律复核**：`frontend/wailsjs/` 为 Wails 生成物（`App.js` 首行 `DO NOT EDIT`），禁改；Web 端唯一可改层是 `frontend/src/services/wails-bridge.js`。本审计确认「文件同步到位 ≠ 能力可达」：大量底层函数/handler/路由齐备，但 bridge 缺同名导出（或 Web 分支返回假值）导致功能不可达。

---

## ① 结论摘要与数字

| 维度 | 数字 | 证据 |
|---|---|---|
| 上游 `origin/dev` `App.js` 导出函数 | **414** | `git show origin/dev:frontend/wailsjs/go/main/App.js` 全文 `^export function` |
| 本地 `wails-bridge.js` 导出函数 | **386**（385 `export function` + 1 `export async function SaveWordFile`） | `wails-bridge.js:894` |
| 精确同名覆盖 | **366** | 集合交集 |
| **集合差1：上游有 / bridge 缺（A−B）** | **48** | 见 §2.1 |
| ├ 真缺口（含 2 项部分覆盖） | **33** | 25 项 P1 仍缺 + 6 个本轮新 API + 2 项部分覆盖 |
| └ 刻意不适用 / Web 等价实现 | **15** | 等价 6 + 桌面专用 9（含 `RestartApp`） |
| 集合差1 反向：bridge 独有（B−A） | **20** | 见 §2.1 末 |
| `internal/handlers/*.go` 导出 gin handler（`c *gin.Context`） | **337** | 28 个文件 |
| `server.go` `/api/v1` 路由注册行 | **337**（另 1 条根 `/health` 匿名函数 `:86`） | `internal/webserver/server.go` |
| **集合差2：有 handler 无路由（A−B）** | **0** | 337 全部被注册 |
| 集合差2 反向：路由指向不存在 handler | **0**（仅 2 个非函数符号） | `CronSchedulerHooks:41,42`、`UserSetting:711` |
| 补充：net/http 风格死代码 handler | **3** | `auth_handler.go:44/111/167` 全仓零注册 |
| **集合差3：有端点但 bridge 无对应 HTTP 调用（机械差集）** | **37** → 甄别后 **10** 项前端零引用 | 见 §2.3 |
| 集合差3 反向：bridge 调用了但后端无路由 | **9** → **7** 真悬空 + 2 误报 | 见 §2.3 |
| **集合差4：业务型假 stub（Web 分支返回假值）** | **16** | 与 012 §3.6 完全一致，**0/16 解桩** |
| bridge 中「Web 分支无任何 HTTP 调用」的导出函数 | 53（16 假 stub + 37 合理降级/等价/桌面适配） | 见 §2.4 |
| **本轮 6 个新 API（MASS 扫描/回测）** | **4 层全缺**：底层 data 文件 + handler + 路由 + bridge | 见 §3 |

**一句话结论**：上游本轮新增 6 个 API 在 Web 侧**从底层文件到 bridge 全链路零命中**（功能完全不可达）；历史欠账中 P0-A/P0-B 已 100% 闭环、P1 仅 7/32 闭环（012b 补的 7 个），**16 项假 stub 一项未解**、**25 项端点级真缺口仍在**。后端 handler↔路由层健康（0 悬空、0 断链），瓶颈全部集中在「文件同步到位但 bridge 层缺同名导出 / 返回假值」。

---

## ② 四类集合差逐项表

### 2.1 集合差1：`origin/dev:App.js` 导出集 → `wails-bridge.js` 导出集（A−B = 48 项）

> 计算：`A` = App.js 全部 `export function`（414）；`B` = bridge 全部 `export [async] function`（386）；`A−B` = 48。逐条判定「真缺口 / Web 独有等价实现 / 刻意不适用」。

#### 2.1.1 真缺口 33 项（应补 handler→路由→bridge 三层；含 2 项部分覆盖）

| # | 符号 | App.js 行 | 分类 | 历史归属 |
|---|---|---|---|---|
| 1 | `BuildKBGraph` | `:77` | 真缺口 | P1 知识库图谱 |
| 2 | `ClearAgentFeedback` | `:117` | 真缺口 | P1 Agent 反馈 |
| 3 | `DeleteAgentFeedback` | `:193` | 真缺口 | P1 Agent 反馈 |
| 4 | `DeleteKBGraph` | `:233` | 真缺口 | P1 知识库图谱 |
| 5 | `GetAllIndustryPlates` | `:409` | 真缺口 | P1 行业板块 |
| 6 | `GetBinanceLongShortRatio` | `:493` | 真缺口 | P1 币安合约 |
| 7 | `GetBinanceOpenInterestHist` | `:497` | 真缺口 | P1 币安合约 |
| 8 | `GetFuturesMemberRank` | `:633` | 真缺口 | P1 期货/龙虎 |
| 9 | `GetHistoryTdxMinuteTimeData` | `:657` | 真缺口 | P1 TDX |
| 10 | `GetHistoryTdxTransactionData` | `:661` | 真缺口 | P1 TDX |
| 11 | `GetKBGraph` | `:689` | 真缺口 | P1 知识库图谱 |
| 12 | `GetKBGraphBuildStatus` | `:693` | 真缺口 | P1 知识库图谱 |
| 13 | `GetKeyDeptPolicyNews` | `:705` | 真缺口 | P1 复盘/新闻 |
| 14 | `GetLatestDailyReview` | `:717` | 真缺口 | P1 复盘/新闻 |
| 15 | `GetLatestMorningStrategy` | `:721` | 真缺口 | P1 复盘/新闻 |
| 16 | `GetLhbSeatDetail` | `:733` | 真缺口 | P1 期货/龙虎 |
| 17 | `GetPromptTemplateBacktestStats` | `:897` | 真缺口（bridge 有 `GetPromptTemplateBacktestDetail:3583`、`GetRecommendBacktestStats:3594` 但无同名统计） | P1 回测/画像 |
| 18 | `GetTdxSymbolBelongBoard` | `:1033` | 真缺口 | P1 TDX |
| 19 | `GetTdxTransactionData` | `:1037` | 真缺口 | P1 TDX |
| 20 | `GetUserProfileSnapshot` | `:1089` | 真缺口 | P1 回测/画像 |
| 21 | `IndustryDetail` | `:1145` | 真缺口 | P1 行业板块 |
| 22 | `IndustryKLine` | `:1149` | 真缺口 | P1 行业板块 |
| 23 | `IndustryRealHead` | `:1153` | 真缺口 | P1 行业板块 |
| 24 | `RefreshAllTdxTransactionData` | `:1285` | 真缺口 | P1 TDX |
| 25 | `RefreshHistoryTdxTransactionData` | `:1289` | 真缺口 | P1 TDX |
| 26 | `StartMassZoneScan` | `:1517` | **真缺口（本轮新增）** | §3 |
| 27 | `StopMassZoneScan` | `:1541` | **真缺口（本轮新增）** | §3 |
| 28 | `GetMassZoneScanStatus` | `:777` | **真缺口（本轮新增）** | §3 |
| 29 | `StartMassBacktest` | `:1513` | **真缺口（本轮新增）** | §3 |
| 30 | `StopMassBacktest` | `:1537` | **真缺口（本轮新增）** | §3 |
| 31 | `GetMassBacktestStatus` | `:773` | **真缺口（本轮新增）** | §3 |
| 32 | `GetConceptFundFlowList` | `:529` | **部分覆盖**：bridge 仅 `GetConceptFundFlowListByDate`（`:1834` → `/market/concept-fund-flow/list`），缺同名 | 012 §3.5 |
| 33 | `GetConceptFundFlowTopList` | `:537` | **部分覆盖**：bridge 仅 `GetConceptFundFlowTopListByDate`（`:1845` → `/market/concept-fund-flow/top`），缺同名 | 012 §3.5 |

> 注：TDX 域 bridge 当前仅 `GetTdxMinuteTimeData`（`:2272` → `/tdx/minute`）与 `GetAllTdxTransactionData`（`:2280` → `/tdx/transactions`）两条，`server.go:385,386` 也仅这两条路由；上表 6 项 TDX 全部悬空。

#### 2.1.2 Web 独有等价实现 6 项（不计缺口，实测验证）

| 符号 | App.js 行 | Web 等价实现（文件:行） | 判定 |
|---|---|---|---|
| `SendFeishuMessage` | `:1437` | `SendFeishuMessageByType` `wails-bridge.js:947` → `POST /feishu/message` | 等价 |
| `TestDingDingNotice` | `:1561` | `SendDingDingMessageByType:924` / `SendDingDingMessage:940` → `POST /dingding/message` | 等价 |
| `TestFeishuNotice` | `:1565` | `SendFeishuMessageByType:947` | 等价 |
| `ImportSkillPackage` | `:1137` | `ImportSkills:2828` → multipart `POST /skills/import`（`:2843,2849`） | 等价 |
| `PickKBFilePath` | `:1261` | 上游另有复数版 `PickKBFilePaths`（bridge `:1215` 为**假 stub**：`Promise.resolve({code:1,...})`）；真正承接是 `AddKBDocument:1190` → `/knowledge-base/add-doc:1192` | 等价（**修正 012 §3.7**：非同名等价，实为复数版 stub + 另一入口） |
| `UploadKBFile` | `:1641` | `UploadKBFiles:1185` 同为假 stub（`Promise.resolve({code:1,message:'Web端暂不支持文件上传'})`）；承接同上 `AddKBDocument:1190` | 等价（同上修正） |

#### 2.1.3 刻意不适用（桌面专用）9 项

| 符号 | App.js 行 | 不适用理由 |
|---|---|---|
| `GetFeishuBotStatus` | `:601` | 飞书机器人进程启停，Web 无长驻进程 |
| `StartFeishuBot` | `:1501` | 同上 |
| `StopFeishuBot` | `:1529` | 同上 |
| `ListSkillFiles` | `:1233` | 桌面文件系统级 Skill CRUD（012 §3.7） |
| `ReadSkillFile` | `:1281` | 同上 |
| `WriteSkillFile` | `:1657` | 同上 |
| `DeleteSkillFile` | `:261` | 同上 |
| `VacuumDatabase` | `:1649` | 本地 SQLite 维护，Web 后端自管 |
| `RestartApp` | `:1325` | 桌面应用重启（012 §7.4 列为刻意不适用） |

#### 2.1.4 集合差1 反向：bridge 独有 20 项（B−A，Web 自研/运行时适配，非缺口）

`BrowserOpenURL`、`Environment`、`EventsEmit`、`EventsOff`、`EventsOn`、`ExportAllSkills`、`ExportSkillByID`、`FetchAndSaveBKFundFlow`、`GetContractProxy`、`GetMarketSignalScanHits`、`Hide`、`ImportSkills`、`PlazaSession`、`Quit`、`SetContractProxy`、`WindowFullscreen`、`WindowReload`、`WindowSetTitle`、`WindowUnfullscreen`、`isWailsMode`。
（均为 Web 运行时适配 / 前端等价 / Wails 事件系统替代，见 §5。）

---

### 2.2 集合差2：`internal/handlers/*.go` → `server.go` 路由

> `A` = handlers 中所有 `func Xxx(c *gin.Context)` 导出函数 = 337（`internal/handlers/` 28 个文件）；`B` = `server.go` 中 `handlers.Xxx` 引用 = 339 个去重符号 / 340 次出现。

| 方向 | 结果 | 证据 |
|---|---|---|
| **A−B：有 handler 但没路由（悬空）** | **0 项** | 337 个 gin handler 全部出现在 `server.go` 的 `handlers.Xxx` 引用中 |
| **B−A：路由指向不存在的 handler** | **0 项真断链**；仅 2 个非函数符号 | `CronSchedulerHooks` `server.go:41,42`（变量赋值）、`UserSetting` `server.go:711`（类型）；二者均非 handler |

**补充发现（非标准签名，值得 P2 清理）**：`internal/handlers/auth_handler.go` 中 3 个 net/http 风格函数 `HandleLogin:44`、`HandleRegister:111`、`HandleGetUserProfile:167`（`(w http.ResponseWriter, r *http.Request)`）**全仓零引用**（`grep -rn` 仅命中注释行），为遗留死代码；`server.go` 的认证路由实际走 `handlers.Register/Login/Logout`（`:100-102`）。另有 8 个 `TestXxx` 测试函数、3 个辅助函数（`AdminEnsureInitialAdmin:109`、`BroadcastEvent:113`、`RestartSignalTickInterval:101`）同属非 handler 导出，正常。

路由组前缀（`server.go`）：`v1 := Group("/api/v1") :90`、`public := v1.Group("/public") :93`、`auth := v1.Group("/auth") :98`、`protected := v1.Group("/") :106`；Admin 子组 `globalAdmin:189` / `okxAdmin:236` / `policyAdmin:319` / `hotMoneyAdmin:325` / `reviewAdmin:336` / `conceptAdmin:366` / `skillAdmin:395` / `mcpAdmin:421` / `strategyAdmin:457` / `backtestAdmin:579` / `admin := protected.Group("/admin") :599`。337 条注册中方法分布 GET 207 / POST 85 / PUT 24 / DELETE 22（另 `:86` 根 `/health` 用匿名函数）。

---

### 2.3 集合差3：`server.go` 路由 → `bridge` HTTP 调用

> 机械算法：把 `server.go` 337 条路由按路由组前缀拼成 `/api/v1/...`，归一化参数（`:id`/`${}`→`:P`）后与 `wails-bridge.js` 所有 HTTP 调用路径（266 个去重路径 / 327 次调用）比对。baseURL = `/api/v1`（`api.js` `VITE_API_BASE_URL || '/api/v1'`，`wails-bridge.js:171`）。**机械差集 37 项含大量误报**（字符串拼接 `/x/' + id`、SSE `fetch(fullUrl)`、`api.js` 承接、组件直连、proxy 转发），逐项甄别如下。

#### 2.3.1 机械差集 37 项甄别结果：27 项「前端可达（非缺口）」+ 10 项「前端零引用」

**A. api.js 承接（11 项）**——Web 认证/基础数据走独立 `services/api.js`，非 bridge：

| 端点 | server.go | api.js 证据 |
|---|---|---|
| `POST /auth/register` | `:100` | `api.js:83` |
| `POST /auth/login` | `:101` | `api.js:97` |
| `POST /auth/logout` | `:102` | `api.js:111` |
| `POST /ai/analyze` | `:121` | `api.js:189` |
| `GET /settings` | `:257` | `api.js:291` |
| `PUT /settings/:key` | `:259` | `api.js:309`（`/settings/${key}`） |
| `GET /public/health` | `:95` | `api.js:328` |
| `GET /stocks/:code` | `:115` | `api.js:151`（`/stocks/${code}`） |
| `GET /stocks/:code/minute` | `:118` | `api.js:169` |
| `GET /stocks/basic` | `:112` | `api.js:142,179` |
| （+ `POST /ai/analyze` bridge 内亦有 `:722`） | | |

**B. 组件直连（9 项）**——`UserManager.vue` / `skillPlaza.vue` 直接用 `apiService.client`：

| 端点 | server.go | 组件证据 |
|---|---|---|
| `GET /admin/users` | `:602` | `UserManager.vue:200,201` |
| `PUT /admin/users/status` | `:603` | `UserManager.vue:241` |
| `PUT /admin/users/:id` | `:605` | `UserManager.vue:283` |
| `PUT /admin/users/:id/vip` | `:609` | `UserManager.vue:340` |
| `PUT /admin/users/:id/role` | `:608` | `UserManager.vue:364` |
| `PUT /admin/users/password` | `:607` | `UserManager.vue:389` |
| `GET /plaza/skills` | `:162` | `skillPlaza.vue` |
| `GET /plaza/skills/:extId` | `:164` | `skillPlaza.vue:426`（`fetch('/api/v1/plaza/skills/${id}')`） |
| `GET /plaza/skills/categories` | `:163` | `skillPlaza.vue` |

**C. bridge 内字符串拼接 / SSE / Blob（7 项）**——有真实调用，机械正则因非字面量漏抓：

| 端点 | server.go | bridge 证据 |
|---|---|---|
| `GET /agent/prompt-backtest/tasks/:id` | `:572` | `:3563`（`'/agent/prompt-backtest/tasks/' + taskId`） |
| `POST /agent/prompt-backtest/tasks/:id/delete` | `:582` | `:3377`（拼接） |
| `POST /ai/agent-chat` | `:122` | `:1421,1422`（SSE `fetch(fullUrl)`，`:3754`） |
| `DELETE /ai/assistant/session/:sessionId` | `:139` | `:1955`（`'/ai/assistant/session/' + sessionId`） |
| `GET /events/stream` | `:213` | `:1025`（SSE `fetch(fullUrl)`，`:1006`） |
| `POST /mcp/servers/:id/oauth` | `:432` | `:3946`（`'/mcp/servers/' + id + '/oauth'`） |
| `GET /skills/export` / `/skills/:id/export` | `:392,394` | `:2858` / `:2878`（Blob 下载） |

**D. 真「前端零引用」10 项**（bridge / api.js / 组件全文均无调用）：

| 端点 | server.go | 判定 |
|---|---|---|
| `POST /market/concept-fund-flow/fetch` | `:517` | 手动触发抓取端点，前端无入口（P2，调度器内部触发用） |
| `GET /plaza/categories` | `:152` | 走后端代理 `/plaza/proxy`（见下），前端不直连 |
| `GET /plaza/prompts` | `:150` | 同上 |
| `GET /plaza/prompts/:extId` | `:151` | 同上 |
| `GET /plaza/questions` | `:153` | 同上 |
| `GET /plaza/questions/:extId` | `:154` | 同上 |
| `POST /plaza/skills/refresh` | `:199` | 管理端点，前端无 UI 入口 |
| `POST /plaza/sync` | `:197` | 同上 |
| `POST /plaza/sync/cron-task` | `:198` | 同上 |
| `GET /plaza/sync/status` | `:156` | 同上 |

> plaza 9 项属**架构差异（刻意不适用）**：`wails-bridge.js:3240-3253` `PromptPlazaRequest` 统一 `POST /plaza/proxy`（`server.go:158`），把目标 `path`/`apiBase` 放进请求体由后端 `PlazaProxy` 转发，避免 HTTPS 混合内容/CORS。故 server.go 的 `/plaza/prompts` 等直连端点是后端代理能力，Web 前端「不直接调」符合设计。4 个 `/plaza/sync*` 为管理员手动同步端点，前端未暴露 UI（P2 评估）。

#### 2.3.2 集合差3 反向：bridge 调用了但 `server.go` 无路由（9 项 → 7 真悬空 + 2 误报）

| bridge 路径 | bridge 行 | 后端 | 判定 |
|---|---|---|---|
| `/stocks/${code}/chip-distribution` | `:3006` | `server.go` 无 `chip` 路由 | **真悬空 404** |
| `/stocks/${code}/tdx/call-auction` | `:3015` | `server.go` 仅 `:385,386` 两条 TDX 路由 | **真悬空 404** |
| `/stocks/${code}/tdx/category-content` | `:3022` | 同上 | **真悬空 404** |
| `/stocks/${code}/tdx/categories` | `:3029` | 同上 | **真悬空 404** |
| `/stocks/${code}/tdx/company-info` | `:3036` | 同上 | **真悬空 404** |
| `/stocks/${code}/tdx/finance-info` | `:3043` | 同上 | **真悬空 404** |
| `/stocks/${code}/tdx/xdxr-info` | `:3050` | 同上 | **真悬空 404** |
| `/groups/${id}/stocks?stockCode=...` | `:654` | `server.go:281` `DELETE /groups/:id/stocks` | 误报（query string 归一化差异） |
| `https://web.ifzq.gtimg.cn/appstock/app/minute/query?...` | `:549` | 外部腾讯行情 URL | 误报（外部直连，非后端路由） |

> 7 项真悬空全部位于 `wails-bridge.js:3006-3050`，且均 `.catch(() => [])` / `.catch(() => ({}))` 静默吞错 → **与 013 §3 F7「7 条 404 死导出」完全吻合，仍未闭环**（见 §4）。

---

### 2.4 集合差4：业务型假 stub（Web 分支返回固定值 / 空数组 / null / 仅 warn 后 return）

> 扫描方法：把 bridge 按 `export [async] function` 切成 386 个函数块，筛出「Web 分支（排除 `if (isWailsMode())` 块后）无任何 `apiService.client` / `fetch` / `connectSSE` 调用」的函数 = 53 个；再剔除「间接调其他 bridge 导出函数」「Blob 下载」「abortSSE」「桌面运行时 no-op」等合理等价，剩 **16 项业务型假 stub**（上游有真实业务行为、Web 返回假值、整块功能不可达）。

#### 2.4.1 业务型假 stub 16 项（逐项：函数名 + 行号 + 降级返回值 + 上游真实行为 + 可复用端点）

| # | 函数 | 行号 | Web 降级返回值 | 上游真实行为 | 已有可复用端点（server.go） |
|---|---|---|---|---|---|
| 1 | `SetStockAICron` | `:609-614` | `Promise.resolve('设置成功')` | 设置个股 AI 分析定时任务 | — |
| 2 | `SetTradingPrice` | `:616-621` | `Promise.resolve('设置成功')` | 设置成本价/止盈止损 | — |
| 3 | `InitializeGroupSort` | `:668-673` | `Promise.resolve(true)` | 初始化分组排序 | `PUT /groups/:id/sort :278`（`UpdateGroupSort:659` 已用） |
| 4 | `AddPrompt` | `:1323-1326` | `Promise.resolve('添加成功')` | 新增提示词 | `POST /prompts/templates :145`（`AddPromptTemplate:1328` 已用） |
| 5 | `DelPrompt` | `:1598-1601` | `Promise.resolve('删除成功')` | 删除提示词 | `DELETE /prompts/templates/:id :147` |
| 6 | `ExportConfig` | `:1624-1627` | `Promise.resolve('')` | 导出配置到文件 | —（可用 Blob 下载等价） |
| 7 | `GetAllStockInfoById` | `:2069-2072` | `Promise.resolve(null)` | 按 ID 查全量个股信息 | `GET /stocks/all-info/list :356`（`GetAllStockInfoList:2074` 已用） |
| 8 | `AddAllStockInfo` | `:2655-2658` | `Promise.resolve(false)` | 批量新增个股基础信息 | — |
| 9 | `BatchDeleteAllStockInfo` | `:2680-2683` | `Promise.resolve('Web mode not supported')` | 批量删除 | — |
| 10 | `CheckStockBaseInfo` | `:2685-2688` | `Promise.resolve(false)` | 校验并补全股票基础信息 | — |
| 11 | `DeleteAllStockInfo` | `:2697-2700` | `Promise.resolve(false)` | 清空个股基础信息 | — |
| 12 | `DeleteStockChangeHistory` | `:2709-2712` | `Promise.resolve()` | 删除异动历史 | — |
| 13 | `GetLatestTradingDay` | `:2728-2731` | `Promise.resolve('')` | 取最近交易日 | `GET /market/trading-time :175`（`IsTradingTime:2792` 已用） |
| 14 | `IsTradingDay` | `:2733-2736` | `Promise.resolve(false)` | 判断指定日期是否交易日 | 同上 |
| 15 | `GetStockCommonKLine` | `:2761-2764` | `Promise.resolve([])` | 取通用 K 线 | `GET /stocks/:code/kline :116` |
| 16 | `GetTradingRecordById` | `:2771-2774` | `Promise.resolve(null)` | 按 ID 查交易记录 | — |

> **与 012 §3.6 完全一致，16/16 全部未闭环**。其中 5 项（#3 #4 #7 #13 #14 #15 共 6 个端点归属）明确「已有端点可复用却仍 stub」，修复成本最低。
> **上游真实行为对照**：`IsTradingTime` 系列（`:2792-2814`）已于 004 批1 解桩改走 `/market/trading-time`（注释 `:2788-2791` 明确「原 Web 模式硬编码返回 false」），但同域的 `GetLatestTradingDay`/`IsTradingDay` 仍停在假值 —— 同根因、同端点、未一起修，是最典型的「整块功能假实现」。

#### 2.4.2 「合理失败降级 / 等价实现 / 刻意不适用」37 项（**不是**假 stub，勿误修）

| 类别 | 函数（行号） | 说明 |
|---|---|---|
| 间接调其他 bridge 导出函数（真实 HTTP 在被调用方） | `AddCronTask:2660`（→`CreateCronTask`）、`BatchDeleteAIResponseResult:2672`（→`DeleteAIResponseResult`）、`GlobalStockIndexesReadable:2374`（→`GlobalStockIndexes`）、`AbortChatWithAgent:1162` / `AbortSummaryStockNews:1317` / `AbortSummaryStockNewsByEvent:3747` / `AbortChatWithAgentBySession:3756`（→ `abortSSEByKey`） | 有等价实现 |
| Blob / 浏览器下载等价 | `SaveAsMarkdown:867`、`SaveImage:877`、`SaveWordFile:894`、`ExportSessionMarkdown:4069`（`[007]` 注释 `:4066-4068`） | 前端等价 |
| 后端自动保存（合理 no-op） | `SaveAIResponseResult:833-839`（注释「Web 模式下 AI 结果已由后端自动保存」） | 刻意不适用 |
| 桌面文件对话框/上传（Web 走 `AddKBDocument:1190`） | `UploadKBFiles:1185`、`PickKBFilePaths:1215`（返回「Web端暂不支持…」） | 刻意不适用（见 §2.1.2） |
| Wails 事件 / 窗口 / 运行时适配 | `EventsOn:1078` `EventsOff:1089` `EventsEmit:1096` `WindowFullscreen:1106` `WindowUnfullscreen:1113` `WindowReload:1120` `WindowSetTitle:1134` `Quit:1142` `Hide:1152` `Environment:1127` `GetVersionInfo:958` `BrowserOpenURL:2650` `RestartAsAdmin:2895` `HideToTray:3057` `ShowFromTray:3063` `QuitApp:3083` `SendDesktopNotification:3764`（`[007]` `:3762` 用浏览器 Notification） | 桌面运行时适配 |
| 设备绑定（012 已显式改 no-op） | `GetMachineId:3073`（`Promise.resolve('')`）、`CheckDeviceBinding:3078`（`Promise.resolve({bound:false})`）；注释 `:3069-3071` `[012] … 改为明确 no-op` | 刻意不适用（P0-B 闭环证据） |
| 推送 / 调度 / 更新 / 时区 / 检查更新 | `NewsPush:2816`（Web 用 SSE 等价）、`InitCronTasks:2783`（Web 后端调度器自管）、`CheckUpdate:1548`（桌面安装包更新）、`GetTimezone:2766`（固定 `Asia/Shanghai`，轻微） | 刻意不适用 / 边缘项 |

> **区分口径**：「合理的失败降级」= 有真实 HTTP 调用、仅 `.catch(() => 默认值)` 兜底（如 `GetGroupStockList:675`、`:682` 的 `.catch`），**不列入假 stub**；「整块功能假实现」= Web 分支**完全没有 HTTP 调用**、直接返回固定值（上表 16 项）。另有 `GetStockCommonKLine:2761` 等看似「合理返回空数组」，但其 Web 分支无任何 HTTP 请求，属后者。

---

## ③ 本轮 6 个新 API 三层（实测四层）接线现状

**来源**：`3aa0c20`（`feat: MASS 预警扫描周期与趋势过滤可配置，新增 MASS 区间扫描与策略回测…`），是 5 提交中唯一改 `App.js` 的提交：

```
COMMIT 3aa0c20
+export function GetMassBacktestStatus() {   ...
+export function GetMassZoneScanStatus() {   ...
+export function StartMassBacktest(arg1) {   ...
+export function StartMassZoneScan(arg1) {   ...
+export function StopMassBacktest() {        ...
+export function StopMassZoneScan() {        ...
```

**上游 Go 实现（存在，能力真实）**：`origin/dev:app.go:2293-2352`（6 个 `App` 方法）；底层 `origin/dev:backend/data/mass_zone_scanner.go:118,139,149`、`origin/dev:backend/data/mass_backtest.go:261,282,292`。

**本地 Web 侧四层核对（全部零命中）**：

| 层 | 应有内容 | 本地实测 | 证据 |
|---|---|---|---|
| ① 底层 data 函数 | `backend/data/mass_zone_scanner.go` / `mass_backtest.go` | **文件不存在** | `ls backend/data/mass_*` → No such file；`grep -rln "MassZoneScan\|MassBacktest" backend/` → 0 文件 |
| ② handler | `internal/handlers/*` 中 `StartMassZoneScanHandler` 等 | **零命中** | `grep -rn "MassZoneScan\|MassBacktest" internal/` → 0 |
| ③ 路由 | `server.go` 中 `/api/v1/.../mass-*` | **零命中** | `internal/webserver/server.go` 全文 0 |
| ④ bridge 导出 | `wails-bridge.js` `export function StartMassZoneScan` 等 | **零命中** | `grep -n "MassZoneScan\|MassBacktest\|MassZone" wails-bridge.js` → 0（同名导出差集见 §2.1.1 #26-31） |

> 本地全仓仅命中前端 K 线绘图原语 `massZonePrimitive.js`（`StockLightweightKlineChart.vue:28,1646-1679`），是 **Web 独享的 K 线绘图 primitive**，与上游 `MassZoneScan` 区间扫描/回测 API **不是同一能力**，不可据此认为「已同步」。

**merge-base 三方比对（不用提交数判覆盖）**：
- `git show c26304f:frontend/wailsjs/go/main/App.js | grep -c "MassZoneScan\|MassBacktest"` = **0**（共同祖先后无此能力）
- 上游 `origin/dev @ dbdf8e7`：6 个 API 全在（`App.js:773,777,1513,1517,1537,1541`）
- 本地 `dev-web @ 32bbfa0`：**0**
- 结论：6 个 API 是**上游在分叉后单侧新增**，Web 分支从未同步，且**不是「文件同步到位但 bridge 缺导出」**（这一批连底层文件都缺），属最彻底的不可达。

**结论**：用户特别关注的 6 个 API，Web 侧 handler / 路由 / bridge **三层全部缺失**（实测连底层 data 层也缺），需整体移植 `backend/data/mass_*.go` 后按三层接线模板补齐，工作量与风险评估应单列批次。

---

## ④ 历史欠账复核表（全部用实际 grep / 集合差验证，不照抄结论）

| 历史欠账 | 登记来源 | 实测现状 | 判定 |
|---|---|---|---|
| **P0-A 9 项**（概念管理 8 + 计划详情 1，缺 bridge 同名导出） | 012 §3.2 | bridge 已有全部同名导出：`GetConceptList:3096`、`AddConcept:3103`、`UpdateConcept:3111`、`RemoveConcept:3118`、`AddStockConcept:3125`、`RemoveStockConcept:3132`、`GetAllStockConcepts:3142`、`GetStockConceptsByStockCode:3149`、`GetDailyOperationPlanByID:3159`；注释 `:3094-3095` `[012] … 后端 handler 与路由早已就绪，此前缺 bridge 同名导出` | **9/9 已闭环** ✅ |
| **P0-B 2 项**（`GetMachineId`/`CheckDeviceBinding` 悬空路由 `/device/*`） | 012 §3.3 | 已改为明确 no-op：`GetMachineId:3073` → `Promise.resolve('')`、`CheckDeviceBinding:3078` → `Promise.resolve({bound:false})`；注释 `:3069-3071` `[012] … 改为明确 no-op`，不再请求未注册路由 | **2/2 已闭环** ✅ |
| **P1 32 项**（端点级真实缺口） | 012 §3.4 | **7 项已闭环**（012b 补的 `GetIndexQuotes:1717`/`GetIndexTline:1724`/`GetSectorAnchors:1731`/`GetMarketEmotion:1738`/`GetGlobalIndexTrend:1745`/`GetKoreaDayKLine:1752`/`RzrqTrend:1759`，均不在 A−B 差集中）；**25 项仍缺**（= §2.1.1 #1-25） | **7/32 闭环，25 未闭环** ⚠️ |
| 部分覆盖 2 项（`GetConceptFundFlowList`/`TopList`） | 012 §3.5 | bridge 仍只有 `...ByDate` 变体（`:1834`/`:1845`），同名导出仍缺 | **未闭环** |
| **假 stub 16 项** | 012 §3.6 | 16 项全部仍在 Web 分支返回固定值（§2.4.1 逐项行号），**0/16 解桩**；012 §7.1 计划的「5 个已有端点的假 stub 一并修」未落地 | **0/16 闭环** ❌ |
| 5 项「已有端点可复用」端点是否健在 | 012 §3.6 | `GET /stocks/all-info/list :356`、`PUT /groups/:id/sort :278`、`GET /market/trading-time :175`、`GET /stocks/:code/kline :116`、`POST|GET|PUT|DELETE /prompts/templates :144-147` 全部在册 | 端点齐备，修复前置条件成立 ✅ |
| **013 §3 F7**：7 条 404 死导出 / 13 条后端有路由但 bridge 缺失 | 013 `:204` | 7 条 404 死调用**仍存在**（`wails-bridge.js:3006` chip + `:3015,3022,3029,3036,3043,3050` 六个 tdx，`server.go` 仅 `:385,386` 两条 TDX 路由），且 `.catch` 静默吞错；「13 条后端有路由但 bridge 缺失」本次以符号级集合差1（A−B=48，含 33 真缺口）与集合差3（10 项前端零引用）重新刻画，不再沿用旧计数 | **7 条未闭环** ❌ |
| 012 §3.8 / 010 C 类 8 项接线健在 | 012 §3.8 | `/signals/*`、`/stocks/realtime-quotes` 等仍在 `server.go`，bridge 无回归 | 仍健在 ✅ |
| K线 5 原语 / `stock.vue` 1100 行 / 飞书机器人 / `enableContracts` 等前端欠账 | 012 §6 / §7.3 | 属前端/大文件批次（本次 audit-A / audit-C 范围），本 API 审计不重复判定 | 不在本文件范围 |

---

## ⑤ 刻意不适用清单（不计缺口）

1. **桌面专用 9 项 API**（§2.1.3）：飞书机器人启停 3、Skill 文件级 CRUD 4、`VacuumDatabase`、`RestartApp`。
2. **Web 独有等价实现 6 项 API**（§2.1.2）：`SendFeishuMessage` / `TestDingDingNotice` / `TestFeishuNotice` / `ImportSkillPackage` / `PickKBFilePath` / `UploadKBFile`（均有 bridge 侧不同名等价或 `AddKBDocument` 承接）。
3. **bridge 独有 20 项**（§2.1.4）：Web 自研 / Wails 运行时适配（Events* / Window* / Quit / Hide / Environment / isWailsMode 等）。
4. **bridge 内 37 项合理降级/等价/桌面 no-op**（§2.4.2）：Blob 下载、abortSSE、间接调用、设备绑定 no-op、NewsPush/InitCronTasks/CheckUpdate/GetTimezone 等。
5. **plaza 代理架构差异**：`/plaza/prompts|questions|categories|...` 直连端点由 `/plaza/proxy`（`server.go:158`）转发（`wails-bridge.js:3240-3253`），前端不直连符合设计。
6. **2 个非函数符号**：`CronSchedulerHooks`（`server.go:41,42`）、`UserSetting`（`:711`）—— 非「路由指向不存在 handler」。
7. **3 个 net/http 死代码 handler**（`auth_handler.go:44/111/167`）：遗留未用，非功能缺口（P2 清理项）。
8. `frontend/wailsjs/` 生成物（`DO NOT EDIT`）、桌面根包 `app.go`、24 个 Go 未导出方法：按铁律一律不改、不计缺口。

---

## ⑥ 可安全修复的缺口优先级建议（P0 / P1 / P2）

> 所有修复仅允许改 `frontend/src/services/wails-bridge.js`（及按需新增 `internal/handlers/*`、`server.go` 路由）；**`frontend/wailsjs/` 禁改**；响应统一 `gin.H{"code":0,"message":"success","data":...}`；路由组 `/api/v1/public` 免认证、`/api/v1/` protected、`/api/v1/admin` AdminRequired。

### P0（本轮最紧急，符号级能力完全不可达 / 故障不可观测）

| # | 缺口 | 类型 | 落地要点 |
|---|---|---|---|
| 1 | **6 个 MASS API 四层接线** | 上游新增功能 | 先移植 `backend/data/mass_zone_scanner.go` + `mass_backtest.go` → 新增 6 个 handler → `server.go` 注册 6 条 `/api/v1/...` → bridge 补 6 个 `export function`（同名 + Web 分支真实 HTTP）。**需先评估批量扫描/回测的服务端长任务模型与并发安全**（§3） |
| 2 | **7 条 404 死调用**（chip-distribution + 6 个 tdx） | 悬空 HTTP + 静默吞错 | `wails-bridge.js:3006,3015,3022,3029,3036,3043,3050`：要么补后端 7 条路由 + handler，要么改为明确 no-op + `console.warn`（参照 P0-B 处置），**必须去掉 `.catch(()=>[])` 静默吞错**，否则故障不可观测（013 §3 F7 未闭环项） |

### P1（端点级真缺口 + 假 stub 解桩，按「已有可复用端点优先」排序）

| # | 组 | 项数 | 说明 |
|---|---|---|---|
| 3 | **16 项假 stub 解桩**（§2.4.1） | 16 | **最便宜的 6 项先做**：`InitializeGroupSort`（复用 `/groups/:id/sort:278`）、`AddPrompt`/`DelPrompt`（`/prompts/templates:144-147`）、`GetAllStockInfoById`（`/stocks/all-info/list:356`）、`GetLatestTradingDay`/`IsTradingDay`（`/market/trading-time:175`）、`GetStockCommonKLine`（`/stocks/:code/kline:116`）——端点全在，仅 bridge Web 分支改真实 HTTP |
| 4 | 其余 10 项假 stub | 10 | `SetStockAICron`/`SetTradingPrice`/`ExportConfig`/`AddAllStockInfo`/`BatchDeleteAllStockInfo`/`CheckStockBaseInfo`/`DeleteAllStockInfo`/`DeleteStockChangeHistory`/`GetTradingRecordById` 等，需确认后端是否已有对应 data 函数与端点（删除型操作独立评审） |
| 5 | **P1 25 项端点级真缺口**（§2.1.1 #1-25） | 25 | 按三层模板补：TDX 6（`tdx_kline_api.go` 已在库）、行业板块 4、知识库图谱 4（需异步任务模型评估，可降 P2）、复盘/新闻 3、Agent 反馈 2、回测画像 2、币安 2、期货龙虎 2 |
| 6 | 2 项部分覆盖 | 2 | `GetConceptFundFlowList`/`GetConceptFundFlowTopList` 补同名导出（复用现有 `/market/concept-fund-flow/list|top`，加参数适配） |

### P2（清理 / 架构确认，低风险）

| # | 缺口 | 处置 |
|---|---|---|
| 7 | 10 项前端零引用端点 | `/plaza/sync*` 4 项：确认是否需暴露管理员 UI；plaza 直连端点 5 项：保持 proxy 架构、登记为刻意不适用；`POST /market/concept-fund-flow/fetch :517`：确认是否仅调度器内部触发 |
| 8 | 3 个 net/http 死代码 handler | `internal/handlers/auth_handler.go:44,111,167` 删除或标注 deprecated（无功能影响） |
| 9 | 边缘固定值 | `GetTimezone:2766`（固定 `Asia/Shanghai`）、`UploadKBFiles:1185` / `PickKBFilePaths:1215`（假 stub 但属桌面专用）：登记刻意不适用，或补 `console.warn` 提升可观测性 |
| 10 | 2 个非函数符号 | `CronSchedulerHooks:41,42`、`UserSetting:711` 无需处理（非断链） |

---

## 附：审计方法与误报排除

- **符号级集合差**（非提交数）：集合差1 用 `git show origin/dev:...App.js` 与本地 `wails-bridge.js` 的 `export [async] function` 名字做集合运算（`SaveWordFile` 因 `export async function` 单列，避免漏算）；集合差2 用 `func Xxx(c *gin.Context)` 正则 + `handlers.Xxx` 引用；集合差3 解析 `Group()` 前缀链拼完整 `/api/v1` 路径后归一化参数比对；集合差4 按函数块切分 + Web 分支 HTTP 调用检测。
- **merge-base 三方比对**：`c26304f` 的 `App.js` 对 6 个 MASS API 命中 0，证明是上游分叉后单侧新增，非「共同祖原有、Web 精简」。
- **已排除误报**：`api.js` 承接 11 项、组件直连 9 项、bridge 字符串拼接/SSE/Blob 7 项、plaza proxy 9 项、`/groups/:id/stocks?stockCode=` query 差异、外部腾讯行情 URL、`AddCronTask`/`BatchDeleteAIResponseResult`/`GlobalStockIndexesReadable` 间接调用、Blob 下载 4 项、abortSSE 4 项、桌面运行时 no-op 约 20 项、3 个 net/http 死代码。
- **交叉验证**：P0-A 9 / P0-B 2 闭环、P1 7 项闭环、16 项假 stub 未解桩、7 条 404 死调用、6 个新 API 四层零命中 —— 均由 `Read` 逐段读函数体 + `grep -rn` 实测确认，非仅凭 012/013 结论。
- **只读声明**：全程未创建/修改/删除任何源码文件；仅产出本审计文件。
