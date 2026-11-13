# TEST REPORT: 017-upstream-web-sync-2026-11-13

- **Req ID**: 017-upstream-web-sync-2026-11-13
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/017-upstream-web-sync-2026-11-13/01-analysis.md`（13 条 AC）、`04-wave-logs.md`

---

<!-- 必填段落清单
1. 0. 本次测试矩阵（风险驱动）
2. 第 1 轮 · 功能测试
3. 第 2 轮 · 性能测试
4. 第 3 轮 · 安全测试
5. 第 4 轮 · 兼容性测试
6. 第 5 轮 · 可观测性验证
7. 新增测试登记
8. 回归保护
-->

## 0. 本次测试矩阵（风险驱动）

| 风险 | 等级 | 测试手段 | 结果 |
|---|---|---|---|
| 四层接线缺一环 → Web 能力不可达（铁律 1） | 高 | `017_guard.py` 四层集合差 6×4 + 实机 curl + playwright | ✅ 24/24 |
| 端点权限分级错误 → 任意用户触发全市场扫描 | 高 | curl 非 admin 实测 + 守卫按注册行判定 + 负向 N1 | ✅ |
| `EventsOff` no-op → 监听泄漏（016 铁律） | 高 | 守卫 cleanup 语句检查 + 负向 N2 | ✅ |
| `formatYmd*` 悬空引用 → K 线加载历史抛错 | 高 | 守卫定义/import 双查 + 实机 K 线页 + 负向 N3 | ✅ |
| 整取上游覆盖 Web 独有改造 | 高 | 三方比对 + `git diff --stat` 逐文件复核 + 回归项 grep | ✅ |
| 静默吞错 → 故障不可观测 | 中 | 守卫 404 段检查 + 负向 N4 | ✅ |
| localStorage 串用户 | 中 | `scopedKey` 静态检查 4 组件 | ✅ |
| 守卫自身假 PASS / 假 FAIL（铁律 4） | 高 | 正向 53 项 + 5 组人为破坏负向验证 | ✅ 53/53 + 5/5 |

### 0.1 AC → 用例映射表（G6 覆盖率来源）

| AC | 类型 | 用例 / 命令 | 结果 |
|---|---|---|---|
| AC-1 | static+e2e | `017_guard.py` 四层集合差 24 断言；`go build ./web/`；实机 6 端点 | ✅ |
| AC-2 | security | curl 非 admin 3 个 start → 403；守卫权限 6 断言；负向 N1 | ✅ |
| AC-3 | e2e | playwright：信号面板 → `MASS预警扫描` 页签 → 面板渲染 + status 200 | ✅ |
| AC-4 | static | 守卫 `隔离/SignalMonitorPanel.vue` / `隔离/FloatingAgentAssistant.vue`；组件文件存在性 | ✅ |
| AC-5 | build+unit | `go build ./backend/data`；3 个 `*_kline_api.go` diff 复核；保留 sina 兜底 grep | ✅ |
| AC-6 | static+e2e | 守卫 `K线/*` 4 断言；playwright K 线分析页 0 pageerror；负向 N3 | ✅ |
| AC-7 | unit+build | `go test ./backend/agent -run TestReactTurnRouter -count=1` 12/12；`go build ./web/` | ✅ |
| AC-8 | static | `aiRecommendStocksList.vue` diff 7 hunk；`scopedKey` 6 处命中；vite build | ✅ |
| AC-9 | static | 守卫 404 段 9 断言；`grep` 复验 7 个 no-op；负向 N4 | ✅ |
| AC-10 | doc | `alignment-matrix-017.md` 存在且含 9 节四态清单；抽样 10 项二次 grep | ✅ |
| AC-11 | git | `git status --short` 清单核对；无桌面根包 / 无 `frontend/wailsjs/`；无 `git stash` | ✅ |
| AC-12 | regression | grep `GetMarketSignalScanHits` / `hydrateHits` / `pollStatus` / `MarketOverview` / sina 海外兜底 | ✅ |
| AC-13 | build+e2e | `go build` 0 / `vite build` 0 / dist 主 chunk / playwright 0 pageerror | ✅ |

**AC 覆盖率：13/13 = 100%（门槛 ≥90%），失败用例 0（无 ❌）。**

> **复核命令口径（收尾补充）**：必须显式指定本批目录 —— `devflow gates --ac .devflow/017-upstream-web-sync-2026-11-13` → `100% (13/13)`。
> 不带目录参数时该命令缺省扫描 `.devflow` 根目录，会报 `100% (8/8)`（旧批次分母），属假 PASS，已登记为 L-20。

## 第 1 轮 · 功能测试

| # | 用例 | 步骤 | 期望 | 实际 |
|---|---|---|---|---|
| F-01 | 编译 | `go build -o go-stock-web-017.exe ./web/` | EXIT=0 | ✅ EXIT=0（14s） |
| F-02 | 前端构建 | `vite build --outDir C:/tmp/gs-vite-017 --emptyOutDir false` | EXIT=0 | ✅ EXIT=0（1m8s） |
| F-03 | dist 生效 | `mv dist dist-old-017` + 交换；`curl /` | 首页引用新 chunk | ✅ `assets/index-7jU09_pj.js`，HTTP 200 |
| F-04 | MASS 只读端点 | curl 4 个 status/hits（Bearer token） | 200 | ✅ 4/4 200 |
| F-05 | MASS 写端点 | curl 3 个 start（非 admin） | 403 | ✅ 3/3 403 |
| F-06 | MASS 页签 | playwright 打开信号监控 → 点 `MASS预警扫描` | 面板渲染 + status 请求 | ✅ `massPanelRendered=true`，`200 /api/v1/signals/mass/zone-scan/status` |
| F-07 | 首页 | playwright `/#/home` | 内容 >100 字符、0 pageerror | ✅ |
| F-08 | K 线页 | playwright `/#/kline-analysis` | 无 ReferenceError | ✅ 0 pageerror |
| F-09 | Agent 路由单测 | `go test ./backend/agent -run TestReactTurnRouter -count=1` | 12/12 | ✅ 12/12 PASS |
| F-10 | 四层集合差 | `017_guard.py` | 53/53 | ✅ 53/53 PASS |
| F-11 | 7 条 404 | grep `unsupportedWebApi` | 7/7 | ✅ 7/7 |
| F-12 | 白名单↔执行器 | 审计 C 静态比对 | 双向差 0 | ✅ 12↔12 |

## 第 2 轮 · 性能测试

- 本批为功能同步，**未引入新的首屏指标回归**：`vite build` 主 chunk `index-7jU09_pj.js`（7197 kB）与既有体积同量级，仅既有的 chunk >1500kB 警告。
- MASS 扫描/回测为高消耗后台任务：沿用上游**单例互斥 + 300ms 进度节流 + TDX 单连接顺序扫描**，写端点限 `globalAdmin`；未做并发压测（需真实行情数据源，登记为后续验证项）。
- SSE `BroadcastEvent` 缓冲 8、满即丢；沿用 016b 正交轮询兜底设计，本批未改事件总线，无新增广播频率。

## 第 3 轮 · 安全测试

| # | 检查 | 结果 |
|---|---|---|
| S-01 | 6 端点权限分级：4 写 `globalAdmin`、2 读 `protected` | ✅ 守卫 6 断言 + curl 实测 |
| S-02 | 非 admin 不能启动全市场扫描/回测 | ✅ 403（3/3） |
| S-03 | 后台回调不调用 `runtime.EventsEmit`（避免 `os.Exit(1)`） | ✅ 2 个 `mass_*.go` 零命中，handler 全走 `broadcastScanEvent` |
| S-04 | 新增 localStorage 键走 `scopedKey()` | ✅ 4 组件静态检查通过 |
| S-05 | 无新增 schema / migration / 新依赖 | ✅ `go.mod`、`go.sum`、Migrate 零改动 |
| S-06 | 未引入 `v-html` / 未绕过 MCP 脱敏 | ✅ 新增组件沿用既有渲染 |
| S-07 | 输入校验：`ShouldBindJSON` + 400；重复 Start 由单例返回 409 | ✅ handler 实现 |

## 第 4 轮 · 兼容性测试

- **桌面 Wails 分支**：6 个 bridge 导出用 `window.go?.main?.App?.Xxx` 可选链安全降级（010 未绑定这些方法），不会破坏桌面构建；`EventsOff` 保留作桌面双保险。
- **Web 分支**：Vite alias 把 `../../wailsjs/go/main/App` 与 `../../wailsjs/runtime` 都指向 `src/utils/wails-bridge.js`，新增组件沿用上游 import 路径即可，零额外配置。
- **浏览器**：Chrome（playwright `channel:'chrome'`）实机通过；`waitUntil:'domcontentloaded'`（项目已知 `networkidle` 会超时）。
- **Go 依赖**：本地 lancet v2.3.9 已导出 `IsNumberStr`；本地 gotdx 2026-08-29 已含 `MACSymbolBars` 等所需 API，无需升级。
- **CRLF**：`gofmt -l` 的 CRLF 假阳性按项目约定用去 CR 后比对，未对 `web_handler.go` 跑 `gofmt -w`。

## 第 5 轮 · 可观测性验证

- 7 条悬空 404 由 `.catch(()=>[])` 静默吞错改为 `unsupportedWebApi()`：返回降级值的同时 `console.warn('[Web 未接线] …（登记 013 批次）')`，故障可定位。
- MASS 进度 5 类 SSE 事件 + status 只读端点 + 面板挂载即拉 status，进度/失败/停止状态均可观测。
- 负向验证（**项目铁律 4：守卫自己也要被审查**）：

| # | 人为破坏 | 期望 | 实际 |
|---|---|---|---|
| N1 | 把 `globalAdmin.POST(mass/zone-scan/start)` 降级为 `protected.POST` | 守卫 FAIL | ✅ 检出 |
| N2 | 删除 `MassZoneScanPanel.vue` 的 `massEventCleanups` cleanup | 守卫 FAIL | ✅ 检出 |
| N3 | 删掉 `time.ts` 的 `formatYmdCompactShanghai` 导出 | 守卫 FAIL | ✅ 检出 |
| N4 | 把 404 no-op 改回 `.catch(() => [])` | 守卫 FAIL | ✅ 检出 |
| N5 | 删掉 bridge 的 `export function StartMassBacktest` | 守卫 FAIL | ✅ 检出 |

- **守卫自身被审查 2 轮**：首轮正向 52/53（注释文本命中导致假 FAIL）、负向 N1/N2 漏检；修正为「剔除注释行 + 按端点注册行前缀 + 检查 cleanup 关键语句」后，正向 **53/53 PASS**、负向 **5/5 检出**。

### 已知既有问题（非本批回归，如实登记）

| # | 现象 | 判定 | 去向 |
|---|---|---|---|
| P2-01 | `signalMonitor.ts` 无条件 `PUT /signals/scan-interval`（`globalAdmin`），普通用户打开信号监控面板会产生一条 403 console 噪声 | 013/014 既有设计，本批未改该链路 | 013 批次（前端按角色收敛调用） |
| P2-02 | MASS 进度 SSE 全局广播，管理员之间可互见进度（公共行情数据，无敏感信息） | 与 016 边界一致，02a 枪战 A2 已确认 | 落库方案 B 统一解决 |

## 新增测试登记

| # | 测试 | 位置 | 类型 |
|---|---|---|---|
| T-017-1 | `017_guard.py`（53 断言：四层集合差 / 权限 / cleanup / K线 / 404 / 隔离 / runtime / ring buffer） | `C:/tmp/017_guard.py`（临时验证脚本，未入库） | 静态守卫 |
| T-017-2 | `017_negcheck.py`（5 组人为破坏负向验证） | `C:/tmp/017_negcheck.py` | 负向验证 |
| T-017-3 | `017_e2e2.js`（playwright：首页 / 信号面板 / MASS 页签 / status 200 / K线页 / 0 pageerror） | `C:/tmp/017_e2e2.js` | E2E |
| T-017-4 | `backend/agent/agent_api_router_test.go`（273 行，上游随 `fdef448` 带入） | 仓库内 | 单测 12/12 |

> 说明：T-017-1~3 为批次验证脚本，按项目惯例放 `C:/tmp/` 不入库；若后续需要长期回归，建议把 `017_guard.py` 提升为仓库内 `scripts/guard_upstream_sync.py`（登记 v2）。

## 回归保护

| 回归项 | 检查 | 结果 |
|---|---|---|
| 016 `/signals/market-scan/hits` 回放 | `grep GetMarketSignalScanHits` + 实机 200 | ✅ 保留 |
| 016b 2.5s status 轮询兜底 | `grep pollStatus` 未动 | ✅ 保留 |
| 016 ring buffer（`market_signal_scanner.go` +102 行） | 守卫 `GetMarketSignalScanHits` + `hitBuf` | ✅ 保留 |
| 014 用户隔离 / `scopedKey` | 4 组件静态检查 | ✅ 保留 |
| 014 Agent Chat 配置隔离 | 三方比对 + `go test` | ✅ 保留 |
| 012b `MarketOverview.vue` 市场快讯叠加 | 文件存在性 + 未纳入本批改动 | ✅ 保留 |
| sina 海外指数腾讯兜底 | T04 明确声明保留 | ✅ 保留 |
| 012 P0-A 9 / P0-B 2 / 6 项 P0 | `alignment-matrix-017.md` §6 | ✅ 未回退 |
| 定时任务白名单↔执行器 12↔12 | 审计 C | ✅ 双向差 0 |

---

> **G6 结论**：13/13 AC 有用例映射（100% ≥ 90%），0 个 ❌ 用例；构建、单测、静态守卫、负向验证、浏览器实机全绿 → **G6 PASS**。
