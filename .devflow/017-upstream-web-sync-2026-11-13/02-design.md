# DESIGN: 017-upstream-web-sync-2026-11-13 — 上游同步与全量对齐

- **Req ID**: 017-upstream-web-sync-2026-11-13
- **template-version**: `v1.0.0`
- **创建日期**: 2026-11-13
- **关联**: `@.devflow/017-upstream-web-sync-2026-11-13/01-analysis.md`、`01b-context.md`、`02a-variants.md`

---

<!-- 必填段落清单
1. 0. 技术栈选定
2. 0.5 既有架构对齐（brownfield 必填）
3. 1. 决策清单
4. 宪法检查
5. 复杂性追踪
6. 2. 数据流 / 架构图
7. 3. 关键状态机（如有）
8. 4. ADR 索引
9. 5. 风险
10. 6. 不在范围
11. 7. 测试策略
12. 8. 部署与运维
13. 9. 架构沉淀建议
-->

## 0. 技术栈选定

| 层 | 技术 | 本批动作 |
|---|---|---|
| 后端 | Go + Gin + GORM/SQLite | 新增 2 个 `backend/data` 文件、1 个 handler 文件、6 条路由；**不改 go.mod** |
| 事件 | SSE `BroadcastEvent`（`internal/handlers/event_handler.go`） | 复用 `broadcastScanEvent` 范式，新增 5 类 MASS 事件 |
| 前端桥 | `frontend/src/services/wails-bridge.js` | 新增 6 个同名导出（Wails 分支 + Web REST 分支） |
| 前端组件 | Vue 3.5.33 + NaiveUI | 新增 2 个 Panel + 1 个 composable；既有组件**定点替换** |
| 构建 | Vite → `frontend/dist`；`go build -o ... ./web/` | 重建 dist 并实机验证 |

## 0.5 既有架构对齐（brownfield 必填）

- **三层接线模板（016 铁律）**：`internal/handlers/signals_mass_handler.go`（薄转发 + 回调注入）→ `internal/webserver/server.go`（`globalAdmin` / `protected` 分组）→ `wails-bridge.js`（同名导出）→ 组件调用。
- **既有扫描范式**：`internal/handlers/signal_handler.go:144-200` 的 `broadcastScanEvent(eventName,payload)` + `StartMarketSignalScanHandler` / `Stop...` / `Get...Status` / `Get...Hits` 四件套。MASS 六端点**原样复制该范式**，不改事件总线。
- **可行性实测（推翻审计 C 的依赖担忧）**：上游 `mass_zone_scanner.go` / `mass_backtest.go` 的 import 仅标准库 + `go-stock/backend/logger`；调用符号为 `GetKLineData` / `GetAllStockList` / `NewTdxKLineApi` / `okxMassIndex` / `okxMassAdaptiveThresholds` / `okxMassQuantileValue`，**本地全部已存在**（`backend/data/okx_mass_gate.go:135/206/229`、`tdx_kline_api.go:31/472/1362`）。**不依赖**本轮新增的 `GetKLineDataBefore`，也不依赖 gotdx 升级 → 可整文件移植。
- **回调注入设计**：上游 `app.go` 的 6 个方法只是把 `data.Mass*Callbacks` 接到 `runtime.EventsEmit`。Web 侧不移植 `app.go`，在 handler 里把同样的回调接到 `broadcastScanEvent`（SSE），**不碰 `runtime.*`**（Wails v2 在 ctx 非法时 `os.Exit(1)`）。
- **两代分叉清单**（禁止整取上游版）：`SignalMonitorPanel.vue`、`MarketSignalScanPanel.vue`、`FloatingAgentAssistant.vue`、`StockLightweightKlineChart.vue`、`aiRecommendStocksList.vue`、`kline-analysis.vue`、`kline/time.ts`。

## 1. 决策清单

| # | 决策 | 依据 | 影响面 |
|---|---|---|---|
| D1 | MASS 后端 2 个**新增文件整取上游** | 新增文件无两代分叉、无 Web 独有改造、无新库依赖 | `backend/data/mass_*.go` |
| D2 | 6 端点照搬 `signal_handler.go` 四件套范式 | 最小改动、既有实机验证过 | 1 个新 handler 文件 + server.go 6 行 |
| D3 | 写端点 `globalAdmin`、读端点 `protected` | 对齐 `market-scan/start|stop` 与 `status|hits` 分级 | 6 条路由 |
| D4 | SSE 沿用全局广播，**不做 per-user 过滤** | 与 016 既有边界一致；进度/命中属公共行情数据（铁律：公共数据不按 userID 过滤）；per-user 改造会动事件总线，回归面大 | 登记为已知边界 |
| D5 | 新增前端组件整块移植为独立文件；既有组件**按 hunk 定点替换** | 012b 教训 | 7 个文件 |
| D6 | 所有新增 localStorage 键改 `scopedKey()` | 014 用户隔离铁律 | 2 个组件 + 1 个 composable |
| D7 | K 线分页修复先修 `formatYmd*` 悬空引用 | Web 当前「加载更早历史」会抛 ReferenceError，属既有缺陷 | `kline/time.ts` + chart import |
| D8 | 7 条 404 死调用改为明确 no-op + `console.warn` | 012 P0-B 范式；补 7 条后端路由属 013 批次范围，本批不动后端 | `wails-bridge.js` 7 处 |
| D9 | 不本轮升级 `go.mod` | `modernc.org/sqlite` 跨版本需全量 DB 回归 | 0 个依赖文件 |
| D10 | 25 项 P1 端点缺口 / 16 项假 stub 只审计登记 | 4517 行同步叠加回归面过大，独立批次 | 对齐矩阵 |

## 宪法检查

| 项目铁律 | 本批遵守方式 | 验证 |
|---|---|---|
| 桌面端不改动 | 不移植 `app.go`，不改桌面根包 | `git diff --name-only HEAD` 清单核对（AC-11） |
| 用户隔离 | 新增 localStorage 走 `scopedKey()`；公共行情数据不按 userID 过滤 | 负向验证 |
| 路由三段式 + 响应格式 | 6 端点全部 `gin.H{"code":0,...}` | handler review |
| 禁改 `frontend/wailsjs/` | 只在 `wails-bridge.js` 补导出 | 清单核对 |
| 禁 `git stash` / 禁 `git add -A` | 精确清单提交；临时还原用 python `copy2` | 提交记录 |
| 集合差必做 | 四层集合差已在 audit-B 完成，实施后再做一次 | AC-1 |
| 签名带 userID ≠ 调用方真传 | 本批无新增 userID 参数链路，登记 N/A | — |
| 守卫自身负向验证 | 已发现并清零 `state.json` 残留门控假 PASS | 00-strategy.md 记录 |

## 复杂性追踪

| 复杂度来源 | 处置 |
|---|---|
| 上游 5 提交 35 文件 / 93 符号 | 四路并行审计 + 逐符号三态表（`audit-D`） |
| 双分支深度分叉（上游独有 67 / Web 独有 333 提交） | 三方比对（`merge-base c26304f`），不按提交数判覆盖 |
| 7 个两代分叉组件 | 只按 hunk 应用上游增量，不动 Web 独有代码 |
| 全局单例 + SSE 广播的多用户语义 | D4 沿用既有边界，登记不隐瞒 |
| 工作区 83 个既有未提交改动 | 精确清单提交，不碰无关文件 |
| 门控状态残留假 PASS | 已备份清零（铁律 4） |

## 2. 数据流 / 架构图

```
[上游 origin/dev@dbdf8e7]
   │ 功能块移植（不 merge）
   ├── 新增文件（整取）: mass_zone_scanner.go / mass_backtest.go
   │                     MassZoneScanPanel.vue / MassBacktestPanel.vue / useEdgeTriggerDrag.ts
   └── 修改文件（定点 hunk）: tdx/eastmoney/sina_kline_api.go, time.ts, 5 个两代分叉组件
                              agent.go / agent_api.go, aiRecommendStocksList.vue
        │
        ▼
[Web 后端]  data.StartMassZoneScan(req, callbacks)  ← 单实例、300ms 节流、TDX 顺序扫描
        │        OnProgress / OnHit（或 OnEvent / OnResult）
        ▼
   signals_mass_handler.go：把回调接到 broadcastScanEvent(...)
        │
        ▼
   BroadcastEvent → SSE /events/stream（缓冲 8、满即丢、断线不回放）
        │
        ▼
[前端桥] wails-bridge.js EventsOn → CustomEvent 分发
        │   + 6 个同名 REST 导出（start/stop/status × 2）
        │   + 016b 式 status 只读轮询兜底（SSE 断流时）
        ▼
[组件] SignalMonitorPanel → massScan 页签 → MassZoneScanPanel / MassBacktestPanel
        floating 边缘触发条 → useEdgeTriggerDrag（scopedKey 持久化）
```

**权限面**：`/api/v1/signals/mass/*/start|stop` 与 `/mass/backtest/*` → `globalAdmin`；`/mass/*/status` → `protected`。

## 3. 关键状态机（如有）

MASS 扫描/回测沿用上游单例状态机：`idle → running → (stopping) → finished/error`，由 `Get*Status()` 暴露 `{running,total,scanned,hits|events,current,startedAt,finishedAt,error}`。

- **并发保护**：`Start*` 在已 running 时返回 `error` → handler 映射 HTTP 409（对齐 `StartMarketSignalScanHandler`）。
- **前端防闪回**：组件挂载先拉 status 拿 `startedAt` 作为批次标识；progress 事件按同批次过滤；新批次清空 rows（016 范式）。
- **SSE 断流兜底**：仅 running 时 2.5s 轮询 status；同批次 `scanned` 倒退则丢弃快照（016b 范式）。

## 4. ADR 索引

| ADR | 决策 | 状态 |
|---|---|---|
| ADR-017-01 | MASS 后端新增文件整取上游、不升级依赖 | 已接受（实测依赖符号齐全） |
| ADR-017-02 | 用 handler 回调注入替代 `app.go` 的 `runtime.EventsEmit` | 已接受 |
| ADR-017-03 | MASS 六端点权限分级 admin/protected | 已接受 |
| ADR-017-04 | SSE 全局广播沿用 016 边界，不做 per-user | 已接受，登记已知限制 |
| ADR-017-05 | 两代分叉组件一律定点 hunk 替换 | 已接受（012b 教训） |
| ADR-017-06 | 7 条 404 改明确 no-op 而非补后端路由 | 已接受（补路由归 013） |
| ADR-017-07 | 门控状态 init 后必须清零复核 | 已接受（本批实证） |

## 5. 风险

| # | 风险 | 等级 | 缓解 |
|---|---|---|---|
| R1 | SSE 全局广播导致多用户看到彼此扫描进度 | 中 | 端点 admin 限流 + 只广播公共行情数据；登记为已知边界，写入 08-archive |
| R2 | 整取 `agent_api.go` 覆盖 014 Agent Chat 配置隔离 | 高 | 取前必做 `git diff <base> HEAD -- <file>`；只应用上游新增 hunk |
| R3 | 移植 `StockLightweightKlineChart.vue` 覆盖 Web 独有 `DRAWING_TOOLS` / 11 指标开关 | 高 | 只应用与分页、effectiveCode、formatYmd 相关的 hunk；`git diff` 逐段确认 |
| R4 | `market_signal_scanner.go` 与本地 016 的 +102 行分叉冲突 | 中 | 上游仅 +16 行配置化；按 hunk 手工合并，不整取 |
| R5 | 上游组件使用裸 localStorage 键 | 中 | 全部替换 `scopedKey()` |
| R6 | 83 个既有未提交改动被误提交 | 中 | `git add -- 精确文件清单`，提交前后各核对一次 |
| R7 | 重建 dist 后浏览器缓存旧 chunk | 低 | 校验首页 `assets/index-[hash].js`，实机硬刷新 |
| R8 | MASS 扫描高 CPU/网络消耗 | 中 | 单例 + 可停止 + admin 限流 + 进度可观测 |

## 6. 不在范围

- 25 项 P1 端点级真缺口、16 项假 stub（→ 013 批次）
- 014 组件级大改（K线 5 原语 / `stock.vue` / `settings.vue` 飞书机器人 / 监控类定时）
- `go.mod` / `go.sum` 依赖升级
- 桌面端根包与 `frontend/wailsjs/`
- 上游 2026.11 发版文档与 README 更新日志
- MASS 结果的跨重启持久化（落库方案 B）
- per-user SSE 过滤与跨用户隔离改造

## 7. 测试策略

| 层 | 内容 | AC |
|---|---|---|
| 静态 | 四类集合差复跑、`gofmt`（避开 CRLF 误报）、`gates --template` 全产物 | AC-1/10/11 |
| 构建 | `go build -o go-stock-web-017.exe ./web/`；`go test ./backend/data -run 'TestMass'`（若上游带单测） | AC-1/5/13 |
| 前端 | Vite build 重建 dist，校验主 chunk hash | AC-13 |
| 实机 | playwright 登录 → 信号监控 MASS 页签 → 启动/停止 → SSE 进度 → 0 pageerror；K线「加载更早历史」不抛错 | AC-3/6/13 |
| 负向验证 | ① 去掉 6 端点 admin 分级必须 FAIL；② 断 SSE 后轮询兜底能自愈、轮询也断则卡住；③ 故意不补 `formatYmd*` 则加载历史抛错；④ 守卫状态残留不清零则假 PASS | AC-2/6/9 + 铁律 4 |
| 回归 | 016 `/hits` 回放、016b 轮询、014 隔离、012b 市场快讯叠加均保留 | AC-12 |

## 8. 部署与运维

- Web 服务：`go build -o go-stock-web-017.exe ./web/`；`GO_STOCK_STATIC_DIR` 指向重建后的 `frontend/dist`；DB 路径 `GO_STOCK_DB_PATH`（默认 `data/stock.db`）。
- 实机启动一律 `run_in_background:true`；重启前 `taskkill //PID <pid> //F`；未设 `GO_STOCK_JWT_SECRET` 时重启后需重新登录。
- dist 重建按项目约定：`node node_modules/vite/bin/vite.js build --outDir dist-tmp-017 --emptyOutDir false`，再 `mv dist dist-old-017 && cp -r dist-tmp-017 dist`，旧目录写入 `.gitignore`。
- 回滚：每个 Wave 结束后记录 `04-wave-logs.md` 的精确文件清单；单文件用 `git checkout -- 精确文件路径` 还原（**禁止 stash**）。

## 9. 架构沉淀建议

1. **新增文件 vs 修改文件的移植判据**应写入 LESSONS：新增且无 Wails 依赖、依赖符号本地齐全 → 可整取；同名已存在 → 必须三方比对后按 hunk 定点替换。
2. **「整取上游会丢 Web 改造」的反向补充**：本次证明「新增文件整取」是安全的低风险路径，避免一刀切禁止整取带来的重写成本。
3. **DevFlow 守卫自身状态**需纳入每批入场检查：`devflow init` 不清空历史 gates/outputs，跨批次复用会假 PASS。
4. **MASS 全局单例 + SSE 广播**的跨用户语义与 016 同源，建议后续统一评估「扫描结果按用户归属」的落库方案 B，一次性解决 016/017 两批的边界。

---

> 设计枪战的三个高风险决策点（VD-1 SSE 串扰 / VD-2 后端移植策略 / VD-3 两代分叉组件处理）见 `02a-variants.md`。
