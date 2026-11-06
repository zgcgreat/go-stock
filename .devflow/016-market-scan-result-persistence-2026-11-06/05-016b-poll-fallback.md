# 016b · 「扫描中 0/0 · 命中 0」根治记录（运行期轮询兜底）

- 日期：2026-11-06 11:42-12:05
- 触发：用户反馈界面一直停在「扫描中 0/0 · 命中 0」，指令「根治」
- 范围：**仅前端 1 个文件**（`MarketSignalScanPanel.vue`），后端/路由/bridge 均未改；重建 `frontend/dist`

---

## 一、诊断结论（实机取证，非推断）

当时 8080 实例上有一轮 11:26:56 启动、正常运行的扫描：

| 证据 | 实测 |
|---|---|
| `GET /signals/market-scan/status` | `running:true, total:16960, scanned:6027→14446, hits:30→49`（最终 16960/16960、56 命中） |
| `/events/stream` 直连 8 秒 | 20 条 `marketSignalScanProgress`，数据为真实进度 |
| `GET /signals/market-scan/hits` | 返回 29+ 条真实命中 |
| 新开页面 | T0 即显示「扫描中 5840/16960 · 命中 30」，12 秒内 progressEvents 20→57 |
| 首页 chunk | `index-CvzgtE42.js`（016 版本） |

**后端、SSE 广播、前端代码链路本身全部正常**，卡的是那个标签页的显示状态：

1. `progress` 只在 `onMounted` 拉一次 `status`，之后 100% 依赖 SSE；
2. `startScan()` 写入本地占位 `{running:true, scanned:0, hits:0}`，`total` 既不重置也不从服务端取；
3. 该标签页 SSE 未送达（断连/后台休眠/服务重启后重连失败/token 401 循环）→ 永久停在占位值。

**负向验证**（`C:/tmp/diag016d.js`）：`page.route` 掐断 SSE + 固定 status 为 0/0 → T0 与 T+12 均为「扫描中 0/0 · 命中 0」，`statusCalls=1`（无轮询）。

关联既有缺陷（010 上游设计，非 016 回归）：`BroadcastEvent` 缓冲 8、满即丢、断线不回放、无 `Last-Event-ID`；016 方案 C 的 hits 回放只在**组件挂载时**触发，覆盖不到「运行中 SSE 断流」。

---

## 二、改动（1 文件，`frontend/src/components/MarketSignalScanPanel.vue`）

| 改动 | 说明 |
|---|---|
| `startPolling()` + `POLL_INTERVAL_MS=2500` | 组件挂载期常驻定时器，仅当 `progress.running` 时发一次轻量 `status` 请求；卸载 `clearInterval` |
| `pollStatus()` | 拉 status → `applyProgress`；仅当「服务端累计命中数 > 本地行数」**且**「较上次补漏有增长」时补拉 `hits`（`HYDRATE_MIN_GAP_MS=5000` 二次限流），按 `batchId` 一致性丢弃过期快照 |
| `applyProgress(p, fromSse)` | 统一进度入口；轮询快照在同批次内 `scanned` 小于当前值则丢弃，避免进度倒退一帧 |
| 降级对象防护 | bridge 失败降级为 `{running:false}`（无 `batchId` 字段），`pollStatus` 不覆盖运行中的界面 |
| `startScan()` | 占位值显式重置 `total/current/batchId`；成功后**立即** `await pollStatus()` 拿真实 total，再解除 `newBatchStarted`（新批次不回放上一轮命中） |
| `scanSummary` | `running && !total && !scanned` 时显示「正在连接行情源并获取股票列表…」，不再输出误导性的「扫描中 0/0」 |
| `lastHydratedHits` | 挂载回放后记录已补齐的命中数，避免 SSE 断流时反复拉全量 hits 快照 |

设计取舍：**不引入 SSE 心跳/重连改造**，用只读 status 轮询做正交兜底。SSE 正常时每 2.5s 仅一次小请求；SSE 断流时进度与命中都能自愈，且不会因为「断流」本身反复拉全量结果。

---

## 三、验证结果（全绿，`C:/tmp/verify017.js`）

| 场景 | 结果 |
|---|---|
| A 真实后端（此时扫描已完成） | T0「已完成：扫描 16960 只，命中 56 条」+ 56 行；切页签 3 次 `web-event-*` 监听 active **12 → 12**；0 pageerror |
| B **SSE 掐断 + 挂载时只有 0/0** | T0「正在连接行情源并获取股票列表…」→ T+9「扫描中 8888/16960 · 命中 3 · 当前 测试股 000001」+ 3 行；`hitsCalls@T+9=2`（挂载回放 1 + 补漏 1，**未反复拉全量**）；切页签 3 次后 7 秒 status 增量 2（单 timer，不叠加）；0 pageerror |
| C **负向验证** | 掐断 SSE 且让第 2 次起的 status 全失败 → T0 与 T+7 均停在「正在连接行情源并获取股票列表…」、0 行 → 证明 B 的恢复确实来自轮询，无其它隐藏路径 |
| 构建 | `vite build` EXIT=0，主 chunk `index-CEuw2K2j.js`（旧 `index-CvzgtE42.js`），已交换 `frontend/dist`，8080 首页返回新 chunk |
| 截图 | `C:/tmp/verify017.png` — 进度条 52%、进度文字与 3 条命中列表正常，无错乱/报错弹窗 |

---

## 四、边界与遗留

1. **轮询只在面板组件挂载期间存在**；切到其它页签时组件被 `v-if` 销毁、定时器随之清理，重新挂载会立即拉一次 status + hits（016 既有行为），不影响恢复。
2. **服务重启仍丢结果**：方案 C 是进程内 ring buffer，跨重启持久化须走方案 B（落库）。
3. 扫描器仍是进程级全局单例、结果未按用户归属；`start/stop` 仍限 `globalAdmin`，`status/hits` 为 protected，权限边界未变。
4. 桌面 Wails 分支仍是降级空快照（010 跳过根包的既有欠账，本批未扩大范围）。
5. 磁盘遗留 `frontend/dist-017/`、`dist-018/`、`dist-old-017-pre/`、`dist-old-018-pre/`（均被 `.gitignore` 的 `dist-[0-9]*/` / `dist-old-*/` 覆盖）。
6. 未对 Go 后端做任何改动，无需重新编译 exe；**新 dist 需刷新浏览器生效**（8080 服务按磁盘目录 serve，已确认返回新 chunk）。

---

## 五、回滚

`git checkout -- frontend/src/components/MarketSignalScanPanel.vue` 会**同时丢掉 016 方案 C 的前端回填**（两者在同一文件），如需只回退 016b，请手工移除 `pollStatus/startPolling/applyProgress` 与 `startPolling()` 调用并把 `startScan()` 还原为占位赋值。dist 回滚：把 `frontend/dist-old-018-pre` 换回 `frontend/dist`（**勿用 git stash**）。
