# 016 · 方案 C 实施记录（服务端内存回放）

- 日期：2026-11-06 10:08-10:35
- 触发：用户在 `01-analysis.md` 的方案 A/B/C 中选 **C 实施**
- 门控：G3 由用户「按C实施」显式确认；本批未改写 `.devflow/state.json`（保存 015 的 G0-G8，避免状态污染）
- 范围：**进程内可回放，不落库**（服务重启后结果仍不可恢复，属方案 C 既定边界）

---

## 一、改动清单（6 文件，+186/-21 + 新测试文件）

| 文件 | 改动 |
|---|---|
| `backend/data/market_signal_scanner.go` | `+marketScanHitBufferLimit=5000`；`+MarketSignalScanHits{batchId,startedAt,hits,truncated,total}`；`progress.BatchID`；单例加 `hitBuf/hitHead/hitCount/hitTotal/batchSeq`；抽 `beginBatch()` 供生产与测试共用；`Start` 调 `beginBatch()` 开新批次；`+appendHit()` 环形写入并同步 `progress.Hits`；`+GetMarketSignalScanHits()` 返回深拷贝；`emitHit` 由「只回调」改为「写缓冲 + 回调」；顺手修一处历史 gofmt 空白差异（4 行） |
| `backend/data/market_signal_scanner_buffer_test.go` | 新增 6 个单测（保序 / 新批次清空 / 溢出保留最新 / 快照隔离 / JSON 契约 / 空快照形状） |
| `internal/handlers/signal_handler.go` | `+GetMarketSignalScanHitsHandler` → `gin.H{code:0,message,data}` |
| `internal/webserver/server.go` | `protected.GET("/signals/market-scan/hits", ...)`（与 status 同组，**不放 globalAdmin**，权限边界不放宽） |
| `frontend/src/services/wails-bridge.js` | `+GetMarketSignalScanHits()`：Web 走 REST、失败降级空快照；Wails 分支用可选链安全降级（010 未绑定 App 方法） |
| `frontend/src/components/MarketSignalScanPanel.vue` | `rows` 加 `seenKeys` 幂等去重；`mergeHits/clearRows`；`hydrateHits()` 挂载时串行 status→hits 回填 + batchId 一致性校验 + `newBatchStarted` 防旧批次闪回；`hitsTruncated` 提示；`EventsOff` 空实现改为调 `EventsOn` 返回的 cleanup；启动失败回滚标记并重新回填 |

**三层集合差核对（012 铁律）**：`data.GetMarketSignalScanHits` → `GetMarketSignalScanHitsHandler` → `server.go` 路由 → `wails-bridge.js` 导出 → 组件 import/调用，**5 处同名符号全部到位**（grep 输出见验证记录）。

---

## 二、关键设计取舍

1. **真环形缓冲而非切片移位**：固定 `make([]MarketSignalHit, 5000)` + `head/count`，写入 O(1)；溢出淘汰最旧，`Total` 记累计、`Truncated=true` 提示前端。避免全市场扫描上万条命中时的 O(n) 搬移。
2. **每轮扫描一个 batchId**（`毫秒时间戳-序号`），`beginBatch()` 清空缓冲；`finish()` 不清空，供扫描完成后回放。
3. **批次一致性防竞态**：前端先取 status 拿 `batchId`，再拉 hits；若期间已发起新扫描（`newBatchStarted`）或 batchId 不一致，丢弃旧快照。SSE 实时命中与回放经 `seenKeys`（`code|kind|time`）幂等合并，不会重复。
4. **只读端点放 protected**：start/stop 仍是 `globalAdmin`（011 加固），普通用户能看结果但不能启动扫描。实机验证 403 未被放宽。
5. **不改 SSE 推送语义**：落缓冲只是旁路，实时性不变；`BroadcastEvent` 的 fire-and-forget 缺陷仍在，但切页签/刷新场景已由回放兜住。
6. **顺手修监听泄漏**：Web 的 `EventsOff` 是 no-op，组件卸载必须用 `EventsOn` 返回的 cleanup，否则每次切页签累积监听、同一条 SSE 被重复消费。桌面 Wails 分支保留原 `EventsOff` 调用（该事件仅本组件订阅）。

---

## 三、验证结果（全绿）

| 项 | 结果 |
|---|---|
| `gofmt -d`（去 CRLF 自查，4 个 Go 文件 + 测试） | 全部干净；scanner.go 保持 CRLF 458 行未被转成 LF |
| `go build -o go-stock-web-016.exe ./web/` | ✅ BUILD OK |
| `go test ./backend/data -run TestMarketScanHitBuffer -count=1 -v` | ✅ **6/6 PASS**（2.8s） |
| **负向验证**（014 铁律：守卫自己也要被审查） | 3 次人为破坏均被测试捕获：① `Truncated` 恒 false → FAIL ② 回放起点恒 0 → FAIL ③ `beginBatch` 不清空 hitCount → FAIL；恢复后字节级还原 + 复跑 PASS |
| vite build → `dist-016` | ✅ 1m17s，主 chunk `index-CvzgtE42.js`（旧 `index-CRVh9JFK.js`）；已交换 `frontend/dist`，旧目录 `dist-old-016-pre`（gitignore 覆盖） |
| 服务启动 + 首页 | ✅ `http://127.0.0.1:8086/health` 200；首页返回新 chunk |
| curl：无 token 访问 hits | ✅ HTTP 401（路由存在且受保护） |
| curl：带 token 访问 hits | ✅ `{"code":0,"data":{"batchId":"","startedAt":0,"hits":[],"truncated":false,"total":0}}`（**hits 为 [] 非 null**） |
| curl：status | ✅ 含 `batchId` 字段 |
| curl：普通用户 POST start | ✅ HTTP 403（权限边界未放宽） |
| Playwright/Chrome 实机 | ✅ 抽屉打开、4 次「全市场扫描」挂载各发出 1 次 `/signals/market-scan/hits` 且全 200；`web-event-*` 监听 active **12 → 12** 不累积（3 次往返 add 12→18 / remove 0→6）；**0 pageerror**；`VERIFY016: PASS` |
| 截图 | `C:/tmp/verify016.png` — 页签选中、筛选条件与空状态正常，无报错弹窗 |
| `devflow doctor` | ✅ 19/19 |

---

## 四、副作用与遗留（需用户知晓）

1. **注册了测试账号**：`devflow016` / `Test@016dev`（role=user，id=19），用于实机取 token。仅新增一行 users 记录，**未删除**（避免动生产 DB 关联数据）；如不需保留请自行清理。
2. **Playwright 用 `page.route` 拦截了 `/api/v1/user/profile`** 模拟管理员态以通过 VIP2 门槛（`SIGNAL_MONITOR_VIP_LEVEL=2`），**只在浏览器内生效，未改服务端数据/代码**。
3. **临时 Web 服务（8086）已停止**；`go-stock-web-016.exe` 为本批构建产物，未提交。
4. **方案 C 的固有边界**：结果是进程内内存，**服务重启 / 换实例 / 多副本部署后仍不可回放**；要跨重启必须走方案 B（落库）。扫描器仍是进程级全局单例，命中与结果对所有在线用户可见，未做用户归属（方案 B 需先定归属）。
5. **未做真实扫描的非空回放实机验证**：单轮全市场扫描需通达信行情主站可达且耗时数分钟，且 start 仅管理员可调用。非空语义由 6 个单测（走生产 `beginBatch/appendHit/GetMarketSignalScanHits` + JSON 契约）覆盖；如需端到端非空验证，下批用管理员账号跑一轮并中途切页签。
6. **桌面 Wails 分支仍是降级**：010 批次跳过桌面根包，`App.GetMarketSignalScanHits` 未绑定，bridge 返回空快照；该面板在桌面端 `StartMarketSignalScan` 本就不可用，属既有欠账，本批未扩大范围。
7. 磁盘遗留 `frontend/dist-016/`、`frontend/dist-old-016-pre/`（均被 `.gitignore` 的 `dist-[0-9]*/`、`dist-old-*/` 覆盖），与 015 惯例一致。

---

## 五、回滚方式

`git checkout -- backend/data/market_signal_scanner.go internal/handlers/signal_handler.go internal/webserver/server.go frontend/src/services/wails-bridge.js frontend/src/components/MarketSignalScanPanel.vue` + 删除新测试文件 + 把 `frontend/dist-old-016-pre` 换回 `frontend/dist`（**勿用 git stash**，本环境两次损毁仓库）。注意替换 dist 后需重启或等下次请求读磁盘。
