# 029 快讯链路 3 项接线（013 欠账收口）— 方案设计

> Req-ID：`029-newsflash-link-2026-11-14`
> 前置登记：`.devflow/012-upstream-web-full-audit-2026-11-05/market-newsflash-diff.md` §5、`alignment-matrix.md:317`
> 铁律：**桌面端不改动**｜共享数据只存一份｜提交精确清单禁 `git add -A`

---

## 1. 触发与范围

用户选定 013 欠账的「快讯链路 3 项」：60s 抓取节流 / TradingView 外媒后台采集 / 三事件 SSE 广播。
012 归档明确标注：**后两项会新增后台外网请求频次，需用户确认后再动** —— 本批已通过 AskUserQuestion 完成口径确认（见 §3）。

范围仅 `frontend/dist` 之外的 Web 侧数据链路；不改 UI 布局、不动 012 已闭环的 9 个行情 API 与 `MarketOverview.vue`。

---

## 2. 入场实测（代码级，取代记忆里的粗粒度描述）

| # | 欠账 | 桌面端现状 | Web 端现状 | 判定 |
|---|---|---|---|---|
| 1 | 60s 抓取节流 | `app.go:2818-2844` `telegraphShouldRefetch()`：包级 mutex + `time.Time`，全局单例，**一次放行三源** | `web_handler.go:48-64` `RefreshTelegraphList` 每请求按 source 同步抓源、无节流；`web_handler.go:1292-1316` `GetHotWords?refresh=1` 同样无节流 | **半实现** |
| 2 | TradingView 外媒后台采集 | 采集函数完整 `market_news_api.go:1011-1112`；`app.go:876-887` cron `@every {interval+10}s` 常规采集 | 仅 `web_handler.go:56-58` 手动同步 case；`scheduler.go:280-291 fetchHotWords()` 只有财联社+新浪且 30min；`cron_task_api.go:384-393 executeNewsFetch` 只有财联社 | **半实现** |
| 3 | 三事件 SSE 广播 | `app.go:855/868/881` `runtime.EventsEmit` → `newTelegraph` / `newSinaNews` / `tradingViewNews` | `event_handler.go:111-122 BroadcastEvent` 的 3 个调用点全为信号监控类；三个快讯事件**全仓零 Web 生产者** | **Web 完全缺失** |

**共同根因**：Web 缺 `app.go` startup 里那套「后台 cron 抓取 + 事件推送」的等价实现。

### 2.1 四条决定方案的关键事实（实测）

1. **三源抓取函数返回的是「本次新入库的增量条目」，不是全量列表**：
   `TelegraphList`（去重 `cnt>0 continue` → append）、`GetSinaNews`（`cnt==0` 才 Create + append）、`TradingViewNews`（`cnt>0 continue` → append）均返回 `*[]models.Telegraph` 增量。
   ⇒ 桌面端 emit 的就是增量，前端 `market.vue:269/277/285` 的 `pop × N` + `unshift(...data)` 语义与之匹配。Web **只要接住返回值广播即可，三个订阅零改动**。
2. **Web SSE 总线已具备完整管道**：`BroadcastEvent("event: <name>\ndata: <json>\n\n")`（`event_handler.go:111-122`）→ `wails-bridge.js:1077-1090 parseSSEBlock` 自动 JSON 化 → `CustomEvent('web-event-'+name)` → `EventsOn` 回调。缺的只是生产者。
3. **广播载荷与现有 GET 天然同构**：`GET /telegraph` 返回 `gin.H{"data": news}`，SSE 用 `json.Marshal(news)`，都是同一 `models.Telegraph` + `encoding/json` ⇒ 前端 `news-list` 已能消费，无需字段适配。
4. **`RefreshTelegraphList` 当前丢弃抓源返回值**（直接 `newsApi.TelegraphList(30)` 不接收）⇒ 接线必须改为接收。

### 2.2 实测顺带发现的既有缺陷

- `market.vue:226-227` `onBeforeUnmount` 只 `EventsOff("newTelegraph")` / `("newSinaNews")`，**漏 `tradingViewNews`**；且 `market.vue` 与 `Home.vue:39/53` 的 `EventsOn` 全部丢弃 cleanup 返回值，而 Web 端 `EventsOff` 是 **no-op**（`wails-bridge.js:1103-1108`）⇒ Web 事件通道一旦启用，组件卸载不解绑，重复进入页面会累积监听。
- `GET /telegraph/refresh` 带写副作用（抓源入库），与 `GetHotWords?refresh=1` 的做法口径不一致。**本批不改 HTTP 方法**（用户已确认范围）。
- 前端 `market.vue:241-246` 每 **10s** 调 `ReFlesh` 三源 → 当前 18 次/分钟抓源写库（SQLite 单写者），这是节流的直接动因。

---

## 3. 用户决策（本批口径）

| 决策点 | 结论 |
|---|---|
| Web 后台三源采集节拍 | **60s 统一 + `isTradingTime()` 交易时段门控**（三源各 1 次/分钟；外媒 1 列表 + 最多 11 详情 ≈ 12 请求/分钟，合计约 14 次/分钟，为桌面 ~65 次/分钟的 1/5） |
| SSE 广播触发范围 | **所有抓源入口统一广播，仅增量非空时推**（后台任务 + `/telegraph/refresh` + `GetHotWords?refresh=1` + `fetchHotWords`） |
| 顺带修复边界 | **只修事件订阅泄漏**（cleanup + 漏掉的解绑），**不动** HTTP 方法与组件调用契约 |

---

## 4. 核心定性（先于动手，防止制造副本 / 越权）

- **数据性质**：`models.Telegraph`（`backend/models/models.go:422-435`）**无 `user_id`**，三源均为全市场公开快讯，所有用户看到同一份 ⇒ **共享型全局单表**，符合「共享数据只存一份」铁律。⇒ **本批绝不加 `user_id` 列、绝不做按用户广播**。
- **广播范围**：`BroadcastEvent` 已是对所有认证连接一视同仁的全局广播，与共享语义一致 ⇒ 不引入用户维度。
- **节流粒度**：共享数据 ⇒ 节流键按 **source**（`"财联社电报"` / `"新浪财经"` / `"外媒"`）分键、**全局进程级**，不按用户。
  ⚠️ **不能照抄桌面全局单例一次放行三源**：Web `RefreshTelegraphList` 是单源抓，照抄会导致「点过外媒后 60s 内点财联社被误拦」。
- **包依赖方向**：`internal/webserver/server.go` 已 import `internal/handlers`；`internal/handlers` **不反向 import webserver**（用 `CronSchedulerHooks` 回调解耦）⇒ `scheduler.go` 调 `handlers.BroadcastNewsIncrement` **不成环**。
- **节流函数落点**：放 `backend/data`（handlers 与 webserver 都依赖它）。桌面端 `app.go` 使用自己的 `telegraphShouldRefetch`，**不调用新函数 ⇒ 桌面端零影响**。
- **定时任务性质**：新增的是 `scheduler.go:45-75 Start()` 里的**内置 goroutine + ticker**，与 `runHotWordsTask` 同型；**不经过** `SupportedCronTaskTypes` 白名单 / `executeTaskByType` switch ⇒ 不触发「双向一致」铁律。设计文档显式记录，避免被误判为漏改。
- **`web_handler.go` 格式**：该文件 import 区有历史遗留的不规则缩进，记忆明确「不要跑 `gofmt -w`」⇒ 新增逻辑放**独立新文件**，原文件只做最小行内改动。

---

## 5. 设计方案

### D1 统一抓源节流 — 新增 `backend/data/news_fetch_throttle.go`

```go
const NewsFetchThrottleInterval = 60 * time.Second
func ShouldFetchNews(source string) bool   // 按 source 分键，map[string]time.Time + sync.Mutex
```
- 未到期返回 `false`（调用方跳过抓源，仍照常读 DB 返回）；到期更新时间戳并返回 `true`。
- **手动刷新与后台任务共用同一组键** ⇒ 同一 source 全局最多 1 次/60s 抓源，避免双通道叠加。
- 桌面端零调用。

### D2 SSE 广播助手 — 新增 `internal/handlers/news_event.go`

```go
var newsEventNames = map[string]string{
    "财联社电报": "newTelegraph",
    "新浪财经":   "newSinaNews",
    "外媒":       "tradingViewNews",
}
func BroadcastNewsIncrement(source string, news *[]models.Telegraph)
```
- `news == nil || len(*news) == 0` → 直接 return（**仅增量非空时推**）。
- 未知 source → return（不广播）。
- `json.Marshal(news)` → `BroadcastEvent(fmt.Sprintf("event: %s\ndata: %s\n\n", name, payload))`。
- 序列化失败只记日志、不 panic（后台 goroutine 安全）。

### D3 Web 后台采集任务 — `internal/webserver/scheduler.go`

```
Start() 增加 go s.runNewsFlashTask()          // 与既有 5 个内置任务并列
runNewsFlashTask():
    s.fetchNewsFlash()                         // 启动无条件抓一次（沿用 runHotWordsTask 模式）
    ticker := time.NewTicker(60 * time.Second)
    loop: stopChan 退出 / ticker.C 且 isTradingTime() → s.fetchNewsFlash()
fetchNewsFlash():
    recover 兜底（同 fetchHotWords）
    三源各自：if data.ShouldFetchNews(src) { news := api.Xxx(...); handlers.BroadcastNewsIncrement(src, news) }
```

### D4 四个抓源入口接线（全部接住返回值 + 节流 + 广播）

| 入口 | 改造 |
|---|---|
| `web_handler.go:48-64 RefreshTelegraphList` | 3 个 case 各自 `ShouldFetchNews(src)` → 抓 → `BroadcastNewsIncrement(src, news)`；节流未放行也要照常读 DB 返回 |
| `web_handler.go:1292-1316 GetHotWords?refresh=1` | 两源各自判节流 + 广播（保留「DB 无 24h 新闻」兜底条件） |
| `scheduler.go:280-291 fetchHotWords()` | 两源同样走统一节流 + 广播；**保留 30min 抓取不删除**（避免行为回归），重复请求被节流自然吸收 |
| `scheduler.go:45-75 Start()` | 注册 `runNewsFlashTask` |

> 各入口统一形态：`if data.ShouldFetchNews(src) { handlers.BroadcastNewsIncrement(src, api.Xxx(...)) }`。
> `RefreshTelegraphList` 中 `source=""` 不匹配任何 case，保持「纯读库」现状不变。

### D5 前端事件订阅泄漏修复

- `market.vue`：把 `changeMarketTab` / `newTelegraph` / `newSinaNews` / `tradingViewNews` / `summaryStockNews`（若同文件订阅）的 `EventsOn` 返回值收集为 `cleanup` 数组；`onBeforeUnmount` 里逐个调用，并**补上漏掉的 `tradingViewNews`**；保留原有 `EventsOff` 调用（桌面端语义不变，Web 端靠 cleanup 生效）。
- `Home.vue:39/53`：同样保存 `EventsOn("newTelegraph")` 的 cleanup 并在卸载时调用。
- **不改** `ReFlesh` 调用、不改 bridge、不改 HTTP 方法。

### 5.1 数据流（改造后）

```
Web 后台 60s ticker（交易时段） ─┐
前端 10s ReFlesh → /telegraph/refresh ─┼→ data.ShouldFetchNews(src) 60s 闸门
GetHotWords?refresh=1 ────────────┤        │ 放行
scheduler 30min fetchHotWords ────┘        ↓
                                三源抓取 → 增量 *[]Telegraph
                                        ↓
                          handlers.BroadcastNewsIncrement（非空才推）
                                        ↓
                    BroadcastEvent → GET /events/stream → parseSSEBlock
                                        ↓
                    CustomEvent('web-event-newTelegraph' 等)
                                        ↓
               market.vue / Home.vue EventsOn → pop×N + unshift(...data)
```

---

## 6. 排除项（明确不做）

| 项 | 理由 |
|---|---|
| 桌面端 `app.go` 任何改动 | 铁律；新增函数桌面零调用 |
| `telegraphs` 加 `user_id` / 按用户广播 | 共享型数据，加了就是制造副本（023/025 教训） |
| `/telegraph/refresh` 改 POST | 用户确认「只修订阅泄漏」，且需同步改 bridge + 组件调用方，回归面扩大 |
| 改 `SupportedCronTaskTypes` / `executeTaskByType` | 内置 goroutine 不走该链路；改了反而制造类型语义污染 |
| 012 已闭环的 `MarketOverview.vue` / 9 个行情 API | 不在本批范围 |
| Web 端文件批量导入、桌面端 embedding 配置（028 遗留） | 另批 |
| `ai-assistant-web/` 独立服务 | 不在范围 |

---

## 7. 验收标准（AC）

| # | 标准 |
|---|---|
| AC1 | `ShouldFetchNews` 按 **source 分键**、间隔 60s；同 source 60s 内第二次返回 false，不同 source 互不干扰 |
| AC2 | `BroadcastNewsIncrement` 映射三个事件名正确；`nil` / 空增量不产生广播；载荷可被 `parseSSEBlock` 解析 |
| AC3 | `Start()` 注册 `runNewsFlashTask`，ticker = 60s 且 tick 受 `isTradingTime()` 门控，`stopChan` 可退出 |
| AC4 | **四个**抓源入口全部接住返回值并广播（集合差守卫：调用点 ⊆ 三源函数） |
| AC5 | `app.go` 与 `frontend/wailsjs/` **零 diff**；`models.Telegraph` 仍无 `user_id` |
| AC6 | `market.vue` 与 `Home.vue` 的快讯 `EventsOn` 全部保存 cleanup 并在卸载时调用；`tradingViewNews` 补上解绑 |
| AC7 | 三层接线集合差：`BroadcastNewsIncrement` → 4 个调用点 → SSE 事件名 → 前端 3 个订阅名，一一对应 |
| AC8 | `go build ./...` + `go vet ./backend/data/ ./internal/handlers/ ./internal/webserver/` + 前端 vite build 全绿 |
| AC9 | 实机：`/telegraph/refresh` 60s 内二次调用不触发抓源；SSE 连接能收到三事件；UI 无 pageerror、重复进入页面监听不累积 |

---

## 8. 风险与对策

| 风险 | 对策 |
|---|---|
| 新增外网请求频次 | 60s + 交易时段门控 + 手动/后台共享节流键；外媒详情请求最多 11 条/轮 |
| 多入口并发写 SQLite | 三源写入本就 `FirstOrCreate` 幂等；节流把并发压到 1 次/60s/source |
| 交易时段外无新数据 | 启动时无条件抓一次（沿用 `runHotWordsTask` 既有模式），三事件自然为空 → 不广播 |
| SSE 慢消费者阻塞 | `BroadcastEvent` 已有 `select/default` 丢弃语义，不改 |
| `web_handler.go` 被 gofmt 破坏 | 新增逻辑独立文件；原文件只做行内最小改动，提交前 diff 核对 |
| 后台 goroutine panic | `fetchNewsFlash` 带 `recover`（与 `fetchHotWords` 同型） |
| 误把内置任务塞进白名单 | 设计 §4 显式定性；守卫反向断言「白名单未新增 news_flash 类型」 |
| 前端 cleanup 改动影响桌面 EventsOff | 保留原 `EventsOff` 调用；cleanup 在桌面端是 Wails 返回的卸载函数，语义等价 |

---

## 9. 验证策略

1. **静态守卫** `guard_check.py`：函数体级断言（避免 L-58 全文件子串逃逸）、保留提取非空自检 G00、三层集合差、桌面零 diff、`models.Telegraph` 无 user_id、前端 cleanup 覆盖全部快讯订阅。
2. **负向验证** `negative_check.py`：≥10 个破坏用例（删节流、改事件名、删广播、删 ticker 注册、删 cleanup…）必须 FAIL，且每例做恢复校验 + 收尾全绿。
3. **Go 单元验证**：节流按 source 分键、广播 JSON 载荷格式（直接调 `BroadcastNewsIncrement` 并用 SSE 客户端读取）。
4. **实机** `live_check.py`：启动 Web 服务 → 注册用户 → SSE 长连接 → 触发 `/telegraph/refresh` → 断言 60s 内二次调用不抓源、三事件名可达。
5. **UI** `ui_check.js`：Playwright 进入 `/#/market`，无 pageerror；重复进入/离开页面断言 `CustomEvent` 监听数不累积；截图留存。
6. **桌面零影响**：`git diff -- app.go frontend/wailsjs/` 为空 + `go build ./...`（根包含桌面包）通过。
