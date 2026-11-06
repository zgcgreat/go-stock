# 016 · Web「信号监控 → 全市场扫描」结果持久化诊断

- 日期：2026-11-06
- 模式：Lean（只读诊断，0 源码改动）
- 范围：止于 Phase 2（根因结论 + 修复方案设计），不进入 Phase 4 实施
- 需求原话：「分析 web 端 信号监控 里的 全市场扫描 的扫描结果是否有存表，现在扫描后切换菜单结果就没有了，是怎么回事」

---

## 一、结论先行

1. **没有存表，一处都没有。** 全市场扫描的命中结果只存在于前端组件 `MarketSignalScanPanel.vue` 的 `rows = ref([])` 这一块内存里。Go 侧 `MarketSignalHit` 是**纯 DTO**（无 gorm tag、无 `TableName()`、无 `db.Create/Save`），扫描器单例只保存 `progress` 进度快照（含 `Hits` 计数），不保存任何命中明细；Web 的 SSE 是 fire-and-forget 广播，无缓存、无回放。
2. **切换页签必丢**：`SignalMonitorPanel.vue:663` 用 `v-if="activeTab === 'marketScan'"` 挂载面板，切到别的页签 → 组件销毁 → `rows` 被回收；切回来是全新实例，`rows` 为空。`onMounted` 只调 `GetMarketSignalScanStatus()` 恢复「已完成：扫描 N 只，命中 M 条」这行**文字**，不会重放明细，所以会出现「进度还在、结果空了」的观感。
3. **根因是上游原始设计，不是 Web 移植丢功能**：012 批次 `alignment-matrix.md:83` 记录 `MarketSignalScanPanel.vue` 与 `origin/dev` **字节级一致**；010 批次从上游 `9f7b0f6` 移植该功能时，Web 侧只补了 3 个 REST/SSE 端点，上游本身就没有结果持久化。
4. **另有两个 Web 特有的加重因素**（详见 §4）：`EventsOff` 在 Web 分支是 no-op 导致监听泄漏；SSE 断线重连无 `Last-Event-ID` 回放，页面刷新后命中永久丢失。

---

## 二、证据链（逐层，含行号）

| 层 | 文件:行 | 事实 |
|---|---|---|
| 前端状态 | `frontend/src/components/MarketSignalScanPanel.vue:57` | `const rows = ref([])` —— 唯一的结果容器，纯内存 |
| 前端写入 | 同上 `:106-109` | `onHit(h) { rows.value.push(h) }` —— 唯一写入来源是 SSE 事件 |
| 前端清空 | 同上 `:82` | `startScan()` 首行 `rows.value = []` —— 每轮扫描主动清空 |
| 前端恢复 | 同上 `:111-117` | `onMounted` 仅 `EventsOn×2` + `GetMarketSignalScanStatus()` + `GetConfig()`；**无任何读取历史命中的调用** |
| 前端销毁 | `SignalMonitorPanel.vue:663` | `<MarketSignalScanPanel v-if="activeTab === 'marketScan'" />`，无 `<KeepAlive>`（已 grep 确认 App.vue / WebAppShell / SignalMonitorPanel 均无） |
| Go DTO | `backend/data/market_signal_scanner.go:75-93` | `type MarketSignalHit struct` 只有 `json:` tag，无 `gorm:`、无 `TableName()` |
| Go 无落库 | 同上 `:17-26` | import 仅 `context/fmt/strconv/strings/sync/time` + `logger`；**无 `db`/`gorm`/`models`** |
| Go 单例只存进度 | 同上 `:113-121, :154-160` | `marketSignalScanner{mu, running, cancel, progress}`；`GetMarketSignalScanStatus()` 返回 `MarketSignalScanProgress`（只有 `Hits` 计数，无明细） |
| Go 命中出口 | 同上 `:370-375` | `s.progress.Hits++` 后 `cbs.OnHit(hit)` —— 只回调，不落盘 |
| Web 回调 | `internal/handlers/signal_handler.go:143-150, :161-168` | `broadcastScanEvent("marketSignalScanHit", h)` → `BroadcastEvent` |
| SSE 广播 | `internal/handlers/event_handler.go:111-122` | 遍历在线 channel `select { case ch <- msg: default: }` —— 缓冲满直接丢弃，无持久化、无 last-event 缓存 |
| SSE 握手 | 同上 `:56-59` | 新连接只发 `: connected\n\n` 注释行，**不重放历史事件** |
| 前端订阅 | `frontend/src/services/wails-bridge.js:1078-1087, :1015-1059` | SSE → `CustomEvent('web-event-*')`；`EventsOn` 返回 cleanup 闭包 |
| 三层接线 | `server.go:193-194, :207` + bridge `:3673-3696` | start/stop/status 三端点齐备；**不存在 `/signals/market-scan/hits` 查询端点**（集合差结论） |
| DB 实证 | `data/stock.db` | SQLite 共 **55 张表**，含 scan/signal/market 关键字的仅 `market_statistic` / `signal_record` / `signal_trade_record`；**无扫描结果表** |

### 为什么容易误判为「有存表」

| 表 | 实际用途 | 写入方 | 与全市场扫描的关系 |
|---|---|---|---|
| `signal_record` | 后台**监控池**的买卖点信号流水（`(user_id,code,klt,family,kind,bar_time)` 唯一） | 前端 `kline/signalMonitor.ts:698, :1224` → `SaveSignalRecords` → Web `POST /signals/records` (`signal_handler.go:24-34`) | ❌ 零调用关系。字段虽相似（`code/klt/kind/price/score/detail`），但扫描器从未构造 `models.SignalRecord` |
| `signal_trade_record` | OKX 自动交易流水 | `backend/data/okx_signal_trade.go` | ❌ 无关 |
| `market_statistic` | 行情统计 | 行情采集 | ❌ 无关 |

> `backend/models/signal_record.go:7-9` 明确写着「信号本身由前端 TypeScript 算法算出，Go 侧只负责落库与查询」——那是监控池链路；全市场扫描是**另一套 Go 版算法**（`signal_algo.go`），两条链路彼此独立。

---

## 三、「切换菜单」场景判定（用户口径消歧）

| 用户可能的动作 | 组件是否销毁 | 结果是否丢失 | 判据 |
|---|---|---|---|
| A. 抽屉内切页签（股票监控 / OKX / 全市场扫描） | ✅ 销毁（`v-if` + 无 KeepAlive） | **必丢**（可稳定复现） | 切走再切回，「命中信号」变 0 条，但「已完成：命中 N 条」文字可能仍在（来自 status 快照） |
| B. 仅关闭抽屉（关闭按钮 / 点遮罩） | ❌ 不销毁（`SignalMonitorPanel.vue:8` 注释：关闭态仅隐藏不销毁；`:407-409` 只置 `visible=false`） | **不丢** | 重开抽屉结果应仍在 |
| C. 切左侧主菜单（SPA 路由跳转） | ❌ 不销毁（`WebAppShell.vue:4-21` 的 `WebLayout` 常驻，`SignalMonitorPanel` 挂在 `WebLayout.vue:83` 且位于 `<RouterView>` 之外） | **理论上不丢** | 若确实丢了，实际触发条件应是**整页刷新**：F5 / 手改地址栏 / 登录态失效跳 `/login`（`isAuthPage` 会让 `WebAppShell` 改挂裸 `RouterView`，整个布局重建）/ 服务端重启后的 SSE 重连 |
| D. 页面刷新 / 浏览器重启 | ✅ 销毁 | **必丢** | SPA 内存状态不跨刷新；`GetMarketSignalScanStatus()` 只回进度计数，`progress` 在 Go 进程内也是内存态，服务重启后连计数都没了 |

> 结论：无论 A/C/D 中的哪一种，**只要组件或页面重建，结果就不可恢复**，因为全链路没有任何一层持有明细数据。

---

## 四、Web 特有的两个加重因素（顺带发现的缺陷）

1. **监听泄漏**：`wails-bridge.js:1089-1094` 的 `EventsOff` 在 Web 分支是空实现（注释写明「由 `EventsOn` 返回的 cleanup 负责移除」），但 `MarketSignalScanPanel.vue:118-121` 的 `onBeforeUnmount` 调的正是 `EventsOff(...)`。后果：组件销毁后旧 handler 仍挂在 `window` 上，继续把新命中 push 进已不可见的旧 `rows`（内存泄漏）；反复切页签会累积多个 handler，重复消费同一条 SSE 消息。**不影响"结果消失"的直接观感，但会让方案 A 的修复不彻底。**
2. **SSE 无回放**：`event_handler.go:113-122` 广播给「当前在线」的连接，慢消费者直接丢包；`connectWebEventStream()` 断线后 5-10s 重连，但服务端无 `Last-Event-ID`、无 ring buffer。因此扫描过程中切标签页导致连接抖动、或页面刷新，期间的命中**永久丢失**，连 Go 进程都拿不回来。

> 附注（非本次问题）：`market-scan/start|stop` 挂在 `globalAdmin`（`server.go:189-194`，需管理员），而 `status` 是普通 `protected`；扫描器是**进程级全局单例**，命中却广播给所有在线连接 → 多用户下存在串扰，若做持久化需先明确结果归属。

> 附注 2（Web 不受影响）：010 批次 `sync-analysis.md:66-70` 明确「跳过桌面根包 / wailsjs 生成物」，全仓 grep 无 `func (a *App) StartMarketSignalScan`。因此 **Wails 桌面模式下该面板的 API 调用为 undefined**；Web 走 Vite alias（`vite.config.js:24-32` → `src/utils/wails-bridge.js` → re-export `services/wails-bridge.js`），不受影响。

---

## 五、修复方案设计（备选，本批不实施）

| 方案 | 改动面 | 做法 | 优点 | 缺点 |
|---|---|---|---|---|
| **A 前端提升状态**（最小） | 2-3 文件 | 把 `rows` 提到模块级 composable（`marketScanStore.ts`）或给面板加 `<KeepAlive>`；同时把 `onBeforeUnmount` 改为调用 `EventsOn` 返回的 cleanup（修监听泄漏） | 零 DB、零迁移、改动小、可快速验证 | 刷新 / 服务重启仍丢；多标签页不共享；不解决 SSE 回放 |
| **B 落库 + 回放**（推荐） | 约 7-9 文件 | ① 新增 `models.MarketSignalScanHit`（含 `batch_id` / `user_id` / `created_by`，索引 batch_id）② `MigrateAllTables` 注册 ③ `progress` 增加 `BatchID` ④ `OnHit` 回调除广播外批量 upsert ⑤ 新增 `GET /signals/market-scan/hits?batch=last` ⑥ 前端 `onMounted` 拉最近一轮命中 ⑦ 批次清理（保留最近 N 轮 / 行数上限） | 刷新、切菜单、服务重启均可恢复；可做历史对比 | 改动最大；需过用户隔离与数据归属设计；命中量大时需限流 |
| **C 服务端内存 ring buffer**（过渡） | 3-4 文件 | scanner 单例加 `hits []MarketSignalHit` + `batchID`，新增 hits 查询端点，不落库 | 无需迁移，进程内可回放，改动适中 | 服务重启仍丢；内存需设上限 |

**推荐 B**，实施时须遵守项目既有铁律：
- **三处集合差**：新增 handler → `server.go` 路由注册 → `wails-bridge.js` 同名导出（012 教训），并补 `GetMarketSignalScanHits` 到 bridge；
- **用户隔离**：`userID=0` 桌面不过滤、`userID>0` Web 过滤；但扫描器是全局单例，建议 `created_by` 记发起者 + 结果按发起者可见（或明确设为全局公开数据，二者择一并在设计文档写死）；
- **不要改 SSE 推送语义**，落库只用于回放，避免影响实时性；
- **前端改完必须重建 `frontend/dist`**（Web serve 磁盘目录，`GO_STOCK_STATIC_DIR` 可覆盖）；
- 方案 B 完成后需做负向验证：人为清空 `rows` / 切换页签 / 刷新页面，三次均应能从接口恢复明细；守卫类断言需做人为破坏必须 FAIL 的验证。

---

## 六、验证记录

| 项 | 结果 |
|---|---|
| 静态证据链（12 处文件:行号） | ✅ 已逐条读取核对 |
| SQLite 实际表清单（`data/stock.db`，55 表） | ✅ 无扫描结果表 |
| 三层集合差（handlers → server.go → bridge 导出） | ✅ start/stop/status 齐备；确认缺 hits 查询端点 |
| `KeepAlive` 全链路排查 | ✅ 无 |
| 上游一致性（012 alignment-matrix.md:83） | ✅ 组件字节级一致 → 上游设计问题 |
| DevFlow `doctor`（项目目录） | ✅ 19/19 项通过 |
| 实机复现（启动 Web 服务 + 全市场扫描跑完 + 切页签截图） | ⚠️ **未执行**：需通达信行情主站可达且单轮扫描数分钟；本批为静态诊断，结论由代码 + DB 实证闭合。若需实机确认，建议下批补 |

> 状态机说明：本批为**只读诊断**，未驱动 `phase-engine` 改写 `.devflow/state.json`（该文件保存 015 批次的 G0-G8 已通过状态，重写会造成状态污染）。产物按 015 惯例直接落 `.devflow/016-*/01-analysis.md`。
