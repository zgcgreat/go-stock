# 037 上游同步（ac9bcfa..4350076，2026-11-22）

> merge-base=`c26304fafab0796765147c7db5049a9c3686319b`；018 已同步至 `ac9bcfa`。
> 本批 = `ac9bcfa..origin/dev` 真实未同步 **9 提交 / 63 文件 / +3863−186**。
> 模式 Strict（高风险：新数据源 + 主图原语 + 算法重构 + 三层接线缺口）。

## 0. 关键结论（结论先行）

1. **不是一个口径，而是两条已分叉的演进路线**。上游把买卖点从 14 路重构为 **15 路**（新增 SMI 基础维度，门槛 4/6/7→5/8/9）；dev-web 在 014/018 走了 **14+4 路扩展**（BIAS/形态/获利盘/多周期，满分 18/14，门槛仍 4/6/7，且 minScore 按 `u:<uid>:` per-user 隔离）。照搬上游会把"用户私有信号判定口径"改写，且前端 calc.ts 与 Go scanner 必须严格对称，否则图上箭头与扫描命中逐根漂移。
2. **隔离倒退陷阱**：`origin/dev` 的 `models/signal_record.go` / `signal_trade_record.go` **删除了 UserID 与复合唯一索引**，`okx_signal_trade.go` 移除了 userID 参数。整文件覆盖 = 跨用户串读 + 全表删除。只允许摘算法/字段，保留 Web 版本。
3. **真实能力缺口（L-72：文件到位≠能力可达）**：Yahoo 港美股日线、Bloomberg 新闻、Public Macro、TDX 异动、板块映射、SMI 第15路 —— 桌面端靠 `app*.go` 导出方法暴露，Web 端需补 data 源文件 + handler + 路由 + bridge（部分还需 cron/SSE）。
4. **零缺口（无需动）**：信号流水筛选 8/8 齐备（Web 还更强，带 userID）、SMI 共振前端自算已可达、韩股日K、OKX 品类、MASS 扫描。

## 1. 9 提交 · 逐提交三态

| 提交 | 内容 | 分层 | 处理 |
|---|---|---|---|
| `88e4821` | Yahoo Finance 数据源 | A(data新文件)+B(fallback)+C(工具注册) | 移植 data + wrapper 工具组 + fallback 分支 |
| `d2d120a` | 4 反转指标（假突破/RSI摆动/衰竭量/双底顶） | A(新文件 reversal.js)+B(K线/ tips) | 直拷 reversal.js + 手工并 K线原语 |
| `113aa4a` | SMI 主图叠加 + 预测买卖点 + TDX异动 + Bloomberg新闻源 | A(多新文件)+B(App/settings/market)+C | 分拆处理，SMI 原语直拷，TDX/Bloomberg 补三层 |
| `0869742` | 买卖点重构 15 路 + SMI 并入自动交易 | **B(高风险分叉)** | ⚠️ 需决策，见 §3 |
| `17ac457` | 信号流水跨天常驻/默认区间滚动 | B(纯前端) | 手工合并 SignalMonitorPanel/signalMonitor.ts |
| `64f5f5b` | 板块/概念过滤 + SMI 接入 Go 共振 | A(useStockBoard.js)+B(面板)+C(端点是缺口) | 补 data 方法 + handler + 路由 + bridge |
| `35f80f0` | docs 交流群号 | D(跳过) | 不改代码 |
| `9679ee6` | 快捷指数切换 + 板块展示（主体） | B(K线/kline-analysis/面板) | 手工合并，取修正后值 |
| `4350076` | 单行补丁（创业板指 399006.SZ） | B | 与 9679ee6 合并取最终值 |

## 2. A/B/C/D 分层清单

### A. 直接同步（新文件 / 本地零偏移）—— 11 个新文件 + 8 个测试
- `backend/data/yahoo_finance_api.go` (+239)、`public_macro_api.go` (+175)、`bloomberg_news_api.go` (+119)、`tdx_unusual_api.go` (+30)
- `backend/data/tool_bloomberg_news.go` (+32)、`backend/agent/tools/{yahoo_finance,public_macro,bloomberg_news}_tools.go`
- `frontend/src/components/kline/{smiZonePrimitive.js(+470), reversal.js(+151)}`、`useStockBoard.js(+58)`、`BloombergMarketNews.vue(+63)`
- 8 个 `_test.go` 随代码移植（锁定算法与映射口径）
- 依赖已具备：`goquery v1.13.0` 在 go.mod；`CreateGlobalProxiedHTTPClient` 在 httpclient.go:139

### B. 手工合并（Web 重写 / 用户隔离偏离）
- `signal_algo.go`(+148)：SMI 三函数 + 常量，经 `BuySellPointsValues` 生效（⌀ 口径决策）
- `calc.ts`(+168)：14→15 路、`routes/mode` 参数（⌀ 口径决策）
- `signalMonitor.ts`(+116)、`SignalMonitorPanel.vue`(+195)、`StockLightweightKlineChart.vue`(+118)：保留 Web `scopedKey` 隔离 + 4 路指标
- `MarketSignalScanPanel.vue`(+132)、`aiRecommendStocksList.vue`(+76)、`kline-analysis.vue`(+12)、`App.vue`(+17)、`market.vue`(+4)、`settings.vue`(+10)
- `constants.ts`/`tips.ts`：文案 14→15 + 4 反转 key（手工并，勿抹掉 Web 4 路 tips）
- `models/*`、`okx_signal_trade.go`：**只摘字段，严禁覆盖隔离**

### C. Web 三层接线（缺口，必须新建）
| 能力 | 需补 handler | 需补路由 | 需补 bridge | 备注 |
|---|---|---|---|---|
| Bloomberg 新闻 | `bloomberg_handler.go` | `protected.GET /news/bloomberg` | `GetBloombergMarketNews` | data 文件也缺 |
| 板块映射 | `stock_board_handler.go` | `protected.GET /stocks/board-info` | `GetStockBoardInfoList` | data 方法也缺 |
| Yahoo 日线 fallback | 无（stock_handler 已有） | 无 | 无 | 仅补 `sina_kline_api.go` 分支 + data 文件 |
| TDX 异动 | 需自建 cron + SSE（替代 runtime.EventsEmit） | — | — | P2，Web 无对应调度器时不强求 |
| Public Macro | 仅 agent 工具，无桌面导出方法 | — | — | P1，作为工具注册即可 |

### D. 跳过（桌面根包 / 生成物 / docs）
- `app.go`、`app_common.go`、`app_tdx_unusual_monitor.go`、`update_helper_darwin.go`（桌面根包，铁律不改动）
- `frontend/wailsjs/*`（Wails 生成物，Web 只改 `services/wails-bridge.js`）
- `README.md`、`docs/*`（交流群号等，非代码）

## 3. ⌀ 核心决策：15 路口径 vs 14+4 扩展（不可逆，需用户拍板）

**分叉实证**：
- dev-web `signal_algo.go:982`：满分 14，扩展 18/14；`market_signal_scanner.go:78,257` 硬编码门槛 4/6/7；`signal_record.go:14-19` 明确 minScore 是 per-user（`u:<uid>:`）配置
- 上游 `signal_algo.go:1193`：满分 15，扩展 19/15；门槛 5/8/9；新增 SMI 基础维度（`smiValues`/`smiZoneThresholds`/`computeSmiSignals`）
- 前端 `calc.ts:1754` dev-web MAX=14 vs 上游 `BUY_SELL_MAX_SCORE=15`

**风险**：
1. 改门槛 = 改写所有存量用户信号判定（A 存 4 路、B 存 7 路的语义全部漂移）
2. 前端 calc.ts 与 Go scanner 必须对称，否则 `signal_record.go:8-10` 注释警告的"图上箭头与扫描命中逐根漂移"
3. 018/4路指标图表（ceff5b5）正是基于 4 个扩展维度，口径变更会波及刚交付的可视化

**候选方案**：见对话中的选择题。

## 4. 落地波次

- W1：A 层新文件 + 工具注册 + fallback（Yahoo/PublicMacro/Bloomberg/TDX data + agent tools + data/tools.go + wrapper + tool_groups）
- W2：C 层三层接线（Bloomberg handler/路由/bridge + 板块 data 方法/handler/路由/bridge）
- W3：B 层纯前端安全项（快捷指数 9679ee6+4350076 / 流水筛选 17ac457 / 反转原语 / 面板板块过滤 / Bloomberg UI / 常数文案）—— ⌀ 口径项除外
- W4：⌀ 口径项（按 §3 决策结果执行）
- W5：门禁验证（go test 定向 + vite build + 三层集合差 + 隔离负向脚本 + 浏览器冒烟）
- W6：dist 重建部署 + 精确提交

## 5. 隔离红线（贯穿全批）

- `SignalRecord.UserID` / `SignalTradeRecord.UserID` / 复合唯一索引 / `okx_*` 的 userID 参数：保留 Web 版本，一律不随上游删除
- 新增工具若涉及用户私有数据须传 userID；本批新增工具均为公开数据（行情/宏观/新闻/板块），无 userID 需求
- 新 handler 读接口挂 `protected`，全站级写挂 `globalAdmin`（server.go 现有规律）
- `frontend/wailsjs/` 禁改；Web bridge 只改 `services/wails-bridge.js`

## 6. 证据来源
- 三个只读 Explore agent 符号级分析（后端增量 / 三层接线 / 前端冲突面）
- 交叉验证：`signal_algo.go:978-1001`、`market_signal_scanner.go:73-95,245-263`、`signal_record.go:5-50`、`go.mod:13`、`httpclient.go:139`

## 7. 执行记录（2026-11-22）

### 7.1 用户决策
- 15 路口径：**全盘跟进上游**（§3 选项 2）。执行后实测澄清：门槛档位值仍是 4/6/7（未变 5/8/9），5/8/9 只是 Go 内部 19/15 放大后的有效门槛；4 个扩展维度在 Go 打分层完整保留，4 路可视化不受影响。

### 7.2 已落地（W1-W4）
- **W1 data 层**：checkout 8 data + 3 agent tools 新文件（含 11 测试）；摘取 `TdxUnusualNotify`（Settings + 两个 updates map，Web 隔离字段保留）；Yahoo fallback 分支（`sina_kline_api.go`，只摘新增、保留 dev-web 海外指数腾讯支持）；`tool_eastmoney_kline.go` 传 adjustFlag；工具注册（wrapper 回测拦截 + 3 工具组 + tool_groups 分组/关键词 + data/tools.go Bloomberg 定义）。
- **W2 三层接线**：新建 `bloomberg_handler.go`/`stock_board_handler.go` + server.go 两条 protected 路由 + bridge 两函数；移植 `GetStockBoardInfoList` data 方法；checkout 板块测试。
- **W3/W4 前端**：15 路注册表 + SMI 第15路 + routes/mode 组合（calc.ts，esbuild 转译后 node 断言 routes=15/groups=5/smiZone OK）；SMI 主图原语 + 4 反转指标叠加 K线（Agent，v5 markers 独立句柄共存，4 路指标零破坏）；流水跨天常驻（signalMonitor.ts + Panel）；路由勾选 UI；板块/概念过滤（useStockBoard.js + 两面板，Agent）；Bloomberg UI + App 菜单 + market tab；TDX 设置 UI；触发时间显示。
- **后端 ScoreMode**：`models.SignalRecord.ScoreMode` 字段 + `okxScoreGateApplies` + 两处门槛判断放行 any/all（隔离字段/索引全保留）。

### 7.3 验证
- `go build ./backend/... ./internal/...` ✅；`go build ./web/` ✅
- 新增 data 单测全 PASS（Yahoo/PublicMacro/Bloomberg/SMI/板块/TDX 设置）；工具隔离历史测试全 PASS（L-72）
- `node --test reversal.test.mjs` 6/6 PASS；calc.ts esbuild+node 断言 PASS
- vite build 最终版（`dist-check-037-final`）见 §7.5 回填

### 7.4 欠账 / 诚实登记
- **TDX 异动 Web 推送调度器**：设置项 UI 与落库已同步，但 Web 端无 `app_tdx_unusual_monitor.go` 等价 cron + SSE（`runtime.EventsEmit` 无 Web 对应），开关开启后不会有异动推送。需 Web scheduler 新建守护协程（复用 newsPush SSE）方可生效——本批未做，登记欠账。
- **快捷指数切换**：K线组件 emit 端因与 Web 重写版 `loadData/setupPoll` 深度耦合、属 018 记录的三-way 冲突区，未移植；`kline-analysis.vue` 已加接收端但无触发源（无害死代码，quickTitle 恒 null）。登记欠账。
- **折叠统计区**（collapseStats/Signals/Trades，9679ee6）：未移植（面板增强，非打分对称必需）。
- `TestMtfScoreSeriesUptrend` 既有失败（上游自身问题，非本批引入）未处理。

### 7.5 运行时交付（已实测）
- 生产 `frontend/dist` 已重建部署（`dist-check-037-final` ← 11-22 14:37，旧备份 `dist-old-037`）；bundle 关键字核对 smiZone/彭博市场/所属板块/假突破/全部命中均命中。
- 5173 dev 冒烟：`PAGE_ERRORS=0`，`#app` 挂载正常（500 events/stream 是 8080 无服务时的代理良性错误，404=favicon）。
- 独立 Web 实例（18080/测试DB，自动初始化 5519 条 AllStockInfo）实测：
  - `/api/v1/stocks/board-info` code=0、5519 条、字段完整；免认证 401 ✅
  - `/api/v1/news/bloomberg` code=0、降级空数组（Bloomberg RSS 本机不可达 curl HTTP=000，走设计内的降级语义，非 bug）
  - 已认证 playwright：market/kline/signal 三页均挂载，`pageErrors=[]`（signal 页 100 字为 VIP2 门槛提示，测试账号非 VIP）
- 临时进程（18080 Web + 5173 Vite）已停，未触碰用户 8080 服务。

### 7.6 提交
- 精确清单提交（禁 git add -A）：本批 26 修改 + 27 新增 = 53 文件（含 1 份本文档；排除 dist-check*/old* 临时构建目录与既有未跟踪噪声）。
- 工作日志（`.workbuddy/memory/`）与 `.devflow/state.json` 不随本批提交，沿 017/018 惯例由独立记忆提交回填。
