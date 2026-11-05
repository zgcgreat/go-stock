# 「市场快讯」页签 双端逐项对比（2026-11-05 复核）

> 触发：用户反馈「市场资讯/市场快讯 这个页面与桌面端不一致」。
> 范围：`market.vue` 第一个页签「市场快讯」，**不含**行情页其余页签。
> 基准：`origin/dev` = `4dcfd76`（桌面）/ `dev-web` HEAD（Web）。
> 方法：`git show` / `git diff` / 逐行 `diff -u` / 三层接线 grep / `sqlite3` 实测。

---

## 1. 结论先行

「市场快讯」页签由三部分组成：**① 页签骨架（market.vue 模板）② 三个新闻列表（newsList.vue）③ 顶部图表面板（AnalyzeMartket.vue）④ 10 秒轮询 + 事件推送数据链路**。

- ① ② **完全一致**：模板段逐行 `diff -u` 零差异；`newsList.vue` 仅第 2 行 import 路径差异（Web 走 `services/wails-bridge.js`，桌面走 `wailsjs/go/main/App`）。
- ③ **是两代完全不同的组件**，不是「同一组件少几个功能」：Web 2048 行 / 上游 1222 行，`git diff` 达 979+/1805−。两端功能点几乎不重叠。
- ④ **上游新增的 9 个 API 在 Web 侧 handler / 路由 / bridge 全为 0**，且刷新节流、外媒后台采集、3 个实时事件推送均缺失。

即：**肉眼不一致的主因是顶部图表面板整体未同步**；新闻列表本身没问题，但其数据链路有 4 处行为差异。

---

## 2. 页签骨架与新闻列表（完全一致）

| 项 | 桌面 `origin/dev` | Web `dev-web` | 结论 |
|---|---|---|---|
| `market.vue` 「市场快讯」Tab 模板 | 587-608 行 | 578-599 行 | 逐行 `diff -u` 零差异 |
| 顶部 `<AnalyzeMartket :dark-theme :chart-height="300" />` | 有 | 有 | 一致（组件内容不同，见第 3 节） |
| 三列网格 `:cols="foreignNewsList.length?3:2"` | 有 | 有 | 一致 |
| 财联社电报 / 新浪财经 / 外媒 三个 `news-list` | 有 | 有 | 一致，`ReFlesh` 回调一致 |
| `newsList.vue` | 77 行 | 77 行 | 仅 import 路径 1 行差异 |
| 新闻数据变量与 10 秒轮询 | 195-290 行 | 195-290 行 | 一致（`GetTelegraphList` 三源 + `newTelegraph`/`newSinaNews`/`tradingViewNews` 三个 EventsOn + `startTradingTimers` 1000*10） |

---

## 3. 顶部图表面板 `AnalyzeMartket.vue`（核心差异）

| | 桌面 `origin/dev` | Web `dev-web` |
|---|---|---|
| 行数 | 1222 | 2048 |
| 定位 | 新版「市场概览快照」 | 旧版 + Web 自研「异动分析套件」 |
| 依赖 API | 10 个 | 8 个 |
| 三层接线 | 桌面 Wails 直调 | Web 侧 8 个全通；上游 10 个中 **9 个 Web 零接线** |

### 3.1 上游独有、Web 完全没有的 8 个功能点

| # | 功能点 | 上游位置 | 依赖 API | Web 状态 |
|---|---|---|---|---|
| 1 | 全球主要股指跑马灯 `n-marquee` | `AnalyzeMartket.vue:1031-1040` | `GetIndexQuotes` / `GlobalStockIndexes` | ❌ 无（Web 是折叠面板里的静态 n-tag） |
| 2 | 市场情绪条：热度°、总成交额 + 放量/缩量、上涨/下跌、涨停/跌停 | `:1043-1067` | `GetMarketEmotion` | ❌ 无 |
| 3 | A 股四大指数实时报价（涨跌幅染色） | `:1069-1078` | `GetIndexQuotes` | ❌ 无 |
| 4 | `n-date-picker` 日期选择 + 历史日期回看 | `:1079-1088`；`onDateChange` `:211` | `GetMarketStatisticByDate` / `GetIndexTline(date)` | ❌ 无（Web 只看当日） |
| 5 | 指数分时图 + 板块锚点标注 | `:1090-1096`；`handleTlineChart` `:235` | `GetIndexTline` + `GetSectorAnchors` | ❌ 无 |
| 6 | 融资融券余额/净流入趋势图 | `:1107-1113`；`handleRzrqChart` `:912` | `RzrqTrend` | ❌ 无 |
| 7 | 三图右上角「全屏查看」弹窗（Esc / 遮罩关闭、渲染复用） | `:1091/:1100/:1109` + `:1117-1137`；`openFullscreen` `:45` | — | ❌ 无 |
| 8 | 韩国市场三卡：KOSPI / SK海力士 / 三星电子，分时↔日K 切换、标题栏折叠 + `localStorage` 持久化、单卡错误态 | `:1141-1197`；`fetchKoreaCard` `:260` | `GetGlobalIndexTrend` + `GetKoreaDayKLine` | ❌ 无 |

### 3.2 Web 独有、上游已删除的 7 个功能点（**不能整取上游**）

| # | 功能点 | Web 位置 | 依赖 API |
|---|---|---|---|
| 1 | `n-collapse` 主要股指折叠面板（含国旗图标 + 数字动画） | `AnalyzeMartket.vue:1916-1932` | `GlobalStockIndexes` |
| 2 | 涨跌家数 / 涨跌停 / 概念异动 三图一行 | `:1943-1951` | `GetTodayMarketStatistic` |
| 3 | 热词 treemap（可点击下钻） | `:1953/:1974`；`handleTreemap` `:1806` | `GetTodayMarketStatistic` |
| 4 | 按天涨跌 / 涨跌停分析（近 30 日双图） | `:1957/:1976-1987` | `GetRecentDaysMarketStatistic` |
| 5 | 历史异动分析：异动次数 + 类型分布，点击下钻维度详情弹窗 | `:1961/:1988-1997` + `:2041` | `GetDailyChangeStats` / `GetChangeTypeDailyStats` / `GetTypeStatsByDate` / `GetDailyDimensionStats` |
| 6 | 异动排行：股票 / 行业 / 概念，当日/3/5/10 日切换 | `:1965/:1998-2006` | `GetChangeRank` |
| 7 | 利好 / 利空异动排行（6 图，当日/3/5/10/30 日切换） | `:1969/:2007-2039` | `GetChangeRank` |

### 3.3 唯一共有

`GetTodayMarketStatistic`（涨跌停图数据源）、`GlobalStockIndexes`（指数展示）——但渲染方式完全不同。

---

## 4. API 集合差与三层接线实测

上游组件 import 10 个 API（`AnalyzeMartket.vue:4-14`），Web 组件 import 8 个（`:4-13`）。交集仅 2 个。

| 上游新增 API | 底层 `backend/data` 函数 | Web handler | Web 路由 | Web bridge | 状态 |
|---|---|---|---|---|---|
| `GetIndexQuotes` | ✅ `cls_market_api.go` | ❌ | ❌ | ❌ | ❌ 零接线 |
| `GetIndexTline` | ✅ `cls_market_api.go` | ❌ | ❌ | ❌ | ❌ 零接线 |
| `GetMarketEmotion` | ✅ `cls_market_api.go` | ❌ | ❌ | ❌ | ❌ 零接线 |
| `GetSectorAnchors` | ✅ `cls_market_api.go` | ❌ | ❌ | ❌ | ❌ 零接线 |
| `GetGlobalIndexTrend` | ✅ `eastmoney_kline_api.go` | ❌ | ❌ | ❌ | ❌ 零接线 |
| `GetKoreaDayKLine` | ✅ `korea_stock_api.go` | ❌ | ❌ | ❌ | ❌ 零接线 |
| `RzrqTrend` | ✅ `market_news_api.go` | ❌ | ❌ | ❌ | ❌ 零接线 |
| `GetMarketStatisticByDate` | 上游在 `app.go:4626` 直查表；Web 自己实现 | ✅ `web_handler.go:1088` | ✅ `/market/statistic/by-date` | ✅ `:1701` | ✅ Web 已等价 |
| `GlobalStockIndexes` | ✅ | ✅ | ✅ | ✅ | ✅ 两端共有 |
| `GetTodayMarketStatistic` | ✅ | ✅ | ✅ | ✅ | ✅ 两端共有 |

> 前 7 项即 012 对齐矩阵 §3.4 登记的「财联社 5 + 复盘/新闻/韩股 1 + 融资融券 1」013 批次欠账；**但 012 矩阵漏登记了 `AnalyzeMartket.vue` 这个组件本身的分叉**（见 §7 补登记）。

---

## 5. 数据链路 4 项行为差异

| # | 项 | 桌面 | Web | 影响 |
|---|---|---|---|---|
| 1 | 快讯抓取节流 | `app.go:3374-3389` `telegraphShouldRefetch()` **60 秒**内只读库不抓源；上游注释明确说明「10s 刷新三源会形成约 54 次/分钟请求 + 大量写库，在 SQLite 单写者模型下拖慢页面自身查询」 | `web_handler.go:47-63` `RefreshTelegraphList` **每次请求直接抓源，无节流**；前端 10s 轮询 × 3 源 = 18 次/分钟抓源 | ⚠️ Web 写库压力大、页面可能卡顿；上游已修而 Web 未同步 |
| 2 | 后台采集周期与源 | `app.go:960-995` `@every {RefreshInterval+10}s`（默认极小）三任务：财联社 / 新浪 / **TradingView 外媒**；`app.go:1397` `NewsPush` 推送 | `scheduler.go:261-291` `runHotWordsTask` **30 分钟**，且 `fetchHotWords()` 只调 `TelegraphList(30)` + `GetSinaNews(30)`，**无 `TradingViewNews()`** | ⚠️ 外媒无后台常态写入源（当前表内 246 条来自前端轮询补抓） |
| 3 | 实时推送 | `app.go:962/977/990` `runtime.EventsEmit("newTelegraph"/"newSinaNews"/"tradingViewNews")` + `NewsPush` | Web SSE 总线（`wails-bridge.js:1011` `startWebEventStream`）**未广播这三个事件名**（全仓 grep 无命中） | ⚠️ 桌面端新快讯即时插顶；Web 靠 10s 轮询整表替换兜底，无推送 |
| 4 | 列表条数 | `GetTelegraphList` 内部 `Limit(50)`（`market_news_api.go:269`） | `web_handler.go` 再截 `limit=50` | ✅ 一致，非差异 |

三源落库实测（`sqlite3 data/stock.db`）：`财联社电报 2123` / `新浪财经 3309` / `外媒 246` / `telegraph_list` 合计 5678 行 → **新闻列表不空白**，不一致不在数据有无。

---

## 6. 根因

1. 上游在 011 前后把 `AnalyzeMartket.vue` 整体重写为「市场快照 + 韩国市场」新形态，并新增 9 个 `app.go` 方法与 `backend/data` 数据源。
2. 同步采用「功能块移植」，只把 `backend/data` 底层函数搬进 Web 仓库（012 审计确认 28/28 在库），**未做 `handler → server.go 路由 → wails-bridge.js 导出` 三处成对**，也未同步该组件。
3. Web 分支同期沿另一条路线给 `AnalyzeMartket.vue` 加了 7 个异动分析模块，形成**双向分叉**——因此「整取上游文件」不是修复，会丢 Web 独有功能。

---

## 7. 修复方案（**已选定 A 并于 2026-11-05 实施完毕**）

| 方案 | 做法 | 优点 | 代价 / 风险 |
|---|---|---|---|
| **A 增量叠加（推荐）** | 保留 Web 2048 行版；新建 `MarketSnapshotBar.vue`（跑马灯 + 情绪条 + A股指数 + 日期选择）与 `KoreaMarketCards.vue`（三卡），三图一行改为「分时/涨跌停/融资融券」并加全屏；同时补 7 个 API 三层接线 | 不丢 Web 7 个异动模块，对齐上游 8 个新模块 | 需 7 组 handler + 路由 + bridge + 2 个新组件；海外数据源需先验证可达性 |
| **B 整取对齐** | 用 `git show origin/dev:.../AnalyzeMartket.vue` 覆盖 + 补 7 个 API 接线 | 文件级与上游一致 | **丢 Web 独有 7 个模块**（异动分析/排行/热词），且 `wailsjs` 直引需改 bridge |
| **C 最小闭环** | 只修数据链路 3 项：60s 抓取节流、外媒后台采集 + 三事件 SSE 广播、周期对齐；UI 分叉另批 | 低风险、见效快、零 UI 回归 | 页面外观仍与桌面不同 |

**前置风险**：本机 `push2his.eastmoney.com` 历史 K 线连接被重置（项目记忆已登记），`GetGlobalIndexTrend` / `GetKoreaDayKLine` 属海外数据源，**接线后韩国三卡仍可能空白**，建议先在网络层验证再接 UI。

---

## 8. 顺带发现（非本页签）

`market.vue` 上游还有「永续合约」「美股永续」两个 `BinanceFuturesList` 页签，Web 未挂载；012 对齐矩阵 §8 已判定为「Web `AllContracts.vue` 等价」并排除误报，本次维持该判定。

---

## 9. 方案 A 实施结果（012b 批次，已闭环）

**实施方式与原方案的差异**：原方案 A 设想「新建 `MarketSnapshotBar.vue` + `KoreaMarketCards.vue` 两个组件 + 改三图行」。实操中改为**整块移植上游 `AnalyzeMartket.vue` → `MarketOverview.vue`（仅改 import 来源），零逻辑改动**，再在 Web 原组件 `AnalyzeMartket.vue` 顶部叠加 `<MarketOverview/>`。理由：

- 上游该组件内部已把 8 个新模块整合为一个自洽单元（跑马灯 / 情绪条 / A股指数 / 日期回看 / 分时图+板块锚点 / 融资融券 / 全屏 / 韩国三卡），拆成两个新组件需重写其共享状态（`koreaCards` 配置、日期选择、图表 ref 注册）；
- 整块移植可**逐字节比对**上游逻辑，回归面比手写重建小；
- Web 原组件一行未改 → Web 独有 7 个异动模块零风险保留。

### 9.1 交付物

| 层 | 文件 | 内容 |
|---|---|---|
| Handler | `internal/handlers/market_overview_handler.go`（新，99 行） | 7 个端点；响应格式 `gin.H{code,message,data}`；错误走 `code:-1` + 日志，不 panic |
| 路由 | `internal/webserver/server.go` | `protected.GET` × 7（`/market/index-quotes` `/index-tline` `/sector-anchors` `/emotion` `/global-index-trend` `/korea-day-kline` `/rzrq-trend`） |
| Bridge | `frontend/src/services/wails-bridge.js`（+54 行） | 7 个同名导出，Web 分支真实 HTTP；失败降级为 `null`/`[]`，**不破坏 Web 原异动模块** |
| 前端 | `frontend/src/components/MarketOverview.vue`（新，1222 行，上游移植） | 上游 8 个新模块；`defineProps` 响应式解构（Vue 3.5.33 支持） |
| 前端 | `frontend/src/components/AnalyzeMartket.vue`（+5 行） | 顶部叠加 `<MarketOverview :dark-theme :chart-height/>`，原逻辑零改动 |

### 9.2 实机验证（Chrome + Playwright，独立测试库 8099 端口）

**外部数据源可达性**（接线前先验证，消除 §7 的前置风险）：

| 源 | 用途 | 结果 |
|---|---|---|
| `x-quote.cls.cn` | 财联社指数报价/分时/板块锚点/情绪 | HTTP 200，0.21s |
| `push2his.eastmoney.com` | 海外指数分时（东财主源） | HTTP 200，0.19s（**项目记忆登记的「连接被重置」问题本轮已恢复**） |
| `api.finance.naver.com` | 韩股日K/分时兜底 | HTTP 200，1.48s |

**7 个端点实测**（注册临时账号取 token 直调）：

| 端点 | 实测返回 | 判定 |
|---|---|---|
| `/market/index-quotes` | 上证 3689.79 / 深证 11498.77 / 创业板 2576.28 / 科创50 … | ✅ 真实数据 |
| `/market/index-tline` | `date=2026-11-05` + 分时 items（含 balance/amount） | ✅ |
| `/market/sector-anchors` | 黄金概念 / 短剧 / 创新药 … 带 `float` 方向 | ✅ |
| `/market/emotion` | `market_degree=79`、shsz_balance=1.46万亿、up/fall=4792/676、涨停 42/15/2 | ✅ |
| `/market/global-index-trend` | KOSPI/SK海力士/三星电子 分时（KOSPI 5580.09、SK 1320000、三星 213000） | ✅ |
| `/market/korea-day-kline` | 250 根日K（`177.000660` / `177.005930` / `100.KS11`） | ✅ |
| `/market/rzrq-trend` | 2026-05-06 起逐日 rzye/rzjlr/spj | ✅ |

> 韩股 code 格式必须为 `100.KS11` / `177.000660` / `177.005930`（`naverSymbolFromStockCode` 硬编码映射），传裸 `005930` 返回空数组——**非缺陷，是入参约定**。

**浏览器实机**（`/#/market` → 点「市场快讯」页签）：**无 pageerror**；新端点调用全部 200；页面渲染出全球股指跑马灯（道琼斯/纳指/标普/上证/深证/富时100/日经225/DAX）、情绪条（热度 79°、总成交额 1.46万亿放量 +5393亿、涨跌家数 4793/62、涨停 60/跌停 0）、指数分时+板块异动标记图、涨跌停家数占比图、融资融券走势图、韩国三卡（分时↔日K 切换，折叠态持久化）、下方 Web 自研异动套件（涨跌家数/涨跌停/异动排行/财联社电报/新浪财经）**完整保留**。

### 9.3 提交

`7ceb14d` B5a 后端接线 → `13b0c2f` B5b bridge → `766e8d3` B5c 前端组件。均精确清单，未 `git add -A`、未触碰 `.devflow-kit/*` 既有删除、未碰 `frontend/wailsjs/`。

### 9.4 本批仍未闭环（转入 013 批次）

方案 A 只覆盖 **UI 区块 + API 接线**。§5 的 **3 项数据链路行为差异**（60s 抓取节流 / TradingView 外媒后台常态采集 / 三事件 SSE 广播）**不在 A 范围内**，仍为欠账：

| 项 | 现状 | 建议 |
|---|---|---|
| 抓取节流 | Web 每请求直抓源（18 次/分钟写库） | 移植上游 `telegraphShouldRefetch()` 60s 节流 |
| 外媒采集 | 无后台常态源，靠前端轮询补抓 | `scheduler.go` 增 `TradingViewNews()` 采集任务 |
| SSE 推送 | 三事件名全仓无广播 | `internal/webserver` SSE 总线补 `newTelegraph`/`newSinaNews`/`tradingViewNews` |

> 行为变更提示：后两项会新增后台外网请求频次（与桌面端一致），需用户确认后再动。
