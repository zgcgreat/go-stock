# 030 事件订阅泄漏收口 — 方案设计

> 批次 `.devflow/030-event-cleanup-2026-11-14/`｜日期 2026-11-14｜前序 029（快讯链路，已闭环 `c90f239`）
> 铁律：**桌面端不改动**（`app.go` / `frontend/wailsjs/` 零 diff）；Web 端只改 `frontend/src/components/**` 的组件源码，不改 `services/wails-bridge.js` 的 `EventsOff` 语义。

## 1. 触发与范围

029 收尾时登记遗留：Web 侧 `EventsOff` 是 no-op（`services/wails-bridge.js:1103-1108` 只处理 Wails 分支），
组件若只调用 `EventsOff` 而不调用 `EventsOn` 返回的 cleanup，路由往返会持续累积 `web-event-*` 监听器
→ 同一条事件被重复消费 N 次（快讯重复插入、通知重复弹出、进度条重复推进）。

本批范围：**对实测确认的泄漏订阅点逐个补 cleanup**，保留现有桌面侧 `EventsOff` 调用。
不含后端改动、不含 HTTP 方法契约变更、不含 `services/wails-bridge.js` 语义改动。

## 2. 入场实测（代码级，取代 MEMORY 的估算）

### 2.1 全站订阅面（实测，非估算）

| 口径 | 数量 | 说明 |
|---|---|---|
| `EventsOn(` 调用点 | **22 文件 / 43 处** | 含 `services/wails-bridge.js:1092` 定义 1 处、`market.vue:229` helper 内 1 处 |
| 组件订阅点 | **41 处 / 21 文件** | 扣除上述 2 处非订阅调用 |
| 已有 cleanup（029 及更早批次已修） | **7 文件 / 14 处** | `market`(5 经 helper) / `Home`(1) / `MassBacktestPanel`(3) / `MarketSignalScanPanel`(2) / `MassZoneScanPanel`(2) / `MorningStrategy`(2) / `researchIndex`(1) |
| 仅依赖 no-op `EventsOff` | **13 文件 / 30 处** | 本批候选池 |
| 本批实际改造 | **12 文件 / 27 处** | 扣除 `signalMonitor.ts` 2 处（幂等单例，非泄漏）+ `App.vue:1183` newsPush 1 处（仅桌面分支注册） |

> MEMORY 里「约 20 个订阅点」为 029 时的粗估，实测为 30；已在会话续接时回填订正。

### 2.2 六条决定方案的关键事实（实测）

1. **6 个组件从 `wailsjs/runtime` 导入，但 Web 端拿到的仍是同一份 bridge**。
   `frontend/vite.config.js:27-32` 把 `../`/`../../`/`../../../wailsjs/runtime` 与 `runtime/runtime`
   全部 alias 到 `src/utils/wails-bridge.js`，而该文件只有一行 `export * from '../services/wails-bridge.js'`。
   ⇒ 不存在「另一套不返回 cleanup 的运行时」，逐文件内联改造对所有 13 个文件同构可行。
2. **`agent-chat.vue:759` 的 `EventsOff("agent-message", handleAgentMessage)` 第二参是 handler**。
   桌面原生签名是 `EventsOff(eventName, ...额外事件名)`（见 `frontend/wailsjs/runtime/runtime.js:41`），
   该写法本就与签名不符。本批**只叠加 cleanup，不纠正既有桌面写法**（桌面端不改动 + 回归最小化）。
3. **`signalMonitor.ts` 不是泄漏点**。`startSignalMonitors():1399` 首行 `if (started) return`，
   VIP 校验失败时的 `started = false` 复位发生在**任何 `EventsOn` 注册之前**（1408-1417），
   因此模块级全局最多注册一次，不随路由挂载累积。⇒ 排除，仅登记定性。
4. **`App.vue:1183` 的 `newsPush` 只在桌面分支注册**。`onBeforeMount` 在 `1160-1163`
   `if (isWebMode.value) { ...; return }` 提前返回，Web 端根本不会走到 `GetConfig().then()` 里的
   `EventsOn("newsPush")`。⇒ Web 端无泄漏，仅保留原 `EventsOff("newsPush")`，不动该处。
5. **两类「完全无解绑」文件**：`PolicyNewsList.vue`（`385` 订阅，import 里**没有**
   `onBeforeUnmount`/`onUnmounted`，脚本到 `398` 结束无卸载钩子）与 `kline-analysis.vue`
   （`440` 订阅，`443` 的 `onBeforeUnmount` 只清 resize/keydown/timer）。
   这两处必须**新增** cleanup 收集与卸载逻辑，而非在既有钩子里追加一行。
6. **`stock.vue` 有两个 `onBeforeUnmount`**：`775`（仅 `unwatch()`）与 `877`（清 ws/定时器/10 个
   `EventsOff`）。10 个订阅全部在 **`onBeforeMount`:541** 内（实施时经 git hunk 头复核），
   ⇒ cleanup 必须收进 `877` 那个钩子，放错钩子会导致守卫假绿（钩子存在但没调用 cleanup）。

### 2.3 逐文件改造清单（精确到钩子）

| # | 文件 | 订阅数 | 注册位置 | 卸载钩子 | 现有 `EventsOff` | 改造要点 |
|---|---|---|---|---|---|---|
| 1 | `stock.vue` | 10 | **`onBeforeMount`:541 内 `584~746`**（实施时经 git hunk 头复核，非 `onMounted`） | `onBeforeUnmount`:877（第二个） | 10 个 (`895-904`) | 数组收集 → 在 **877** 钩子清空 |
| 2 | `App.vue` | 3 | setup 顶层 `1019/1022/1026` | `onBeforeUnmount:1045` | 4 个 (`1051-1054`) | 数组收集 3 个；`newsPush` 的 `EventsOff` 原样保留 |
| 3 | `about.vue` | 2 | setup 顶层 `148/200` | `onBeforeUnmount:142` | 2 个 | 数组收集 |
| 4 | `DailyReview.vue` | 2 | `onMounted` 内 `352/353` | `onUnmounted:356` | 2 个 | 数组收集（注意钩子名是 `onUnmounted`） |
| 5 | `FloatingAgentAssistant.vue` | 2 | `onMounted:2174` 内 `2175/2177` | `onBeforeUnmount:2207` | 2 个 | 数组收集 |
| 6 | `FloatingAiAssistant.vue` | 2 | `ensureSummaryEvent():828`（懒注册+幂等标志）｜`onMounted:859` 内 `860` | `onBeforeUnmount:833` | 2 个 | 懒注册那处 cleanup 也要存；卸载时与 `hasSummaryEvent=false` 同处复位 |
| 7 | `fund.vue` | 1 | setup 顶层 `13` | `onBeforeUnmount:17` | 1 个 | 单变量 |
| 8 | `agent-chat.vue` | 1 | `onBeforeMount:762` 内 `764` | `onBeforeUnmount:755` | 1 个（带第二参） | 单变量；**不改** `EventsOff` 第二参 |
| 9 | `PolicyNewsList.vue` | 1 | setup 顶层 `385` | **无** | **无** | 新增 `onBeforeUnmount` import + 钩子 |
| 10 | `PromptBacktest.vue` | 1 | `onMounted:394` 内 `397` | `onUnmounted:400` | 1 个 | 单变量 |
| 11 | `kline-analysis.vue` | 1 | `onMounted` 内 `440` | `onBeforeUnmount:443` | **无** | 在既有钩子内追加 cleanup 调用（不新增 `EventsOff`） |
| 12 | `knowledge-base-manager.vue` | 1 | `onMounted` 内 `2119` | `onUnmounted:2122` | 1 个 | 单变量 |
| — | `signalMonitor.ts` | 2 | `startSignalMonitors:1430/1433` | 模块级（无） | 无 | **排除**：幂等单例，登记定性 |

合计 **12 文件 / 27 处**。

## 3. 用户决策（本批口径）

| 决策点 | 结论 |
|---|---|
| 改造范式 | **逐文件内联**（沿用 029 `market.vue` 的 `eventCleanups` 数组 + 局部 helper），零新增模块、零新增依赖 |
| `signalMonitor.ts` 幂等单例 | **不纳入**，登记「已定性：非泄漏」，代码零改动 |
| `App.vue` 根组件 | **只修 3 个 setup 顶层订阅**；`newsPush` 仅桌面分支注册，保留原 `EventsOff` 不动 |
| `GET /telegraph/refresh` 改 POST | **不顺带**，本批保持纯前端订阅收口，HTTP 契约变更单列批次 |

## 4. 核心定性（先于动手）

- **双端语义必须并存**：Web `EventsOff` 是 no-op，桌面 `EventsOff` 有效。因此**所有现有 `EventsOff`
  调用一律保留**，`EventsOn` 返回的 cleanup 是**叠加**而非替换。029 的 `market.vue:224-231`
  注释已确立该范式，本批沿用。
- **不按事件名批量解绑**（L-63）：同名事件可能有多个订阅方（如 `newTelegraph` 有 `market.vue`
  与 `Home.vue` 两个消费者），让 `EventsOff` 具备批量移除能力会误杀他人订阅。
  ⇒ **禁止修改 `services/wails-bridge.js` 的 `EventsOff` 实现**，本批该文件零 diff。
- **桌面端不改动**：本批只涉及 `frontend/src/components/**` 与 `frontend/src/App.vue` 的组件源码；
  这些文件是双端共用的，改动只增加对 `EventsOn` 返回值的保存与调用，
  桌面 Wails 的 `EventsOnMultiple` 同样返回 cleanup（`runtime.js:35-39`），行为等价且幂等。
  `app.go` 与 `frontend/wailsjs/` 零 diff。
- **不引入共享 composable**：已修 7 文件范式各异，抽取会迫使重构它们 → 回归面不可控。
- **数据/后端零改动**：无表结构、无路由、无 API、无模型改动。

## 5. 设计方案

### D1 统一范式（每个文件内联，不抽模块）

```js
// 030：Web 端 EventsOff 是 no-op（services/wails-bridge.js），
// 必须保存 EventsOn 返回的 cleanup 才能在卸载时真正移除监听；
// 桌面端 Wails 同样返回 cleanup，与既有 EventsOff 并存（重复解绑幂等）。
const eventCleanups = []
function onEvent(name, callback) {
  const cleanup = EventsOn(name, callback)
  if (typeof cleanup === 'function') eventCleanups.push(cleanup)
}

onBeforeUnmount(() => {
  EventsOff("xxx")           // 既有调用，原样保留（桌面端有效）
  eventCleanups.forEach(fn => fn())
  eventCleanups.length = 0
})
```

**订阅数 1~10 的 12 个文件全部统一用数组 helper**（不混用单变量），
与已修的 `market.vue` / `MassBacktestPanel.vue` 同构。理由：守卫可用单一模式做
「订阅点 ⊆ cleanup 收集点」集合差，负向验证也能用同一套破坏用例；混用单变量
会让 6 个文件各有一个不同变量名，弱断言假绿风险显著上升（L-58）。

### D2 特殊形态处理

- **`FloatingAiAssistant.vue`**：`ensureSummaryEvent()` 是带 `hasSummaryEvent` 幂等标志的懒注册。
  该处也统一走 `onEvent`（cleanup 进同一数组）；卸载钩子在置 `hasSummaryEvent = false` 的
  **同一钩子内**清空数组，保证「标志复位」与「监听移除」不先后顺序分叉。
- **`PolicyNewsList.vue`**：import 增加 `onBeforeUnmount`，新增钩子只做 cleanup 调用
  （该事件没有桌面 `EventsOff` 调用，不凭空新增一个 no-op 调用）。
- **`kline-analysis.vue`**：同理，只追加 cleanup 调用，不新增 `EventsOff`。
- **`App.vue`**：3 个顶层订阅用数组；`newsPush` 分支不碰，`EventsOff("newsPush")` 保留。
- **`agent-chat.vue`**：保留 `EventsOff("agent-message", handleAgentMessage)` 原样。

### D3 卸载时机的正确性

`eventCleanups` 的声明必须位于**组件 setup 作用域**内，且清空动作落在**真正执行资源清理的**
那个钩子（如 `stock.vue:877` 而非 `775`）。守卫须按「具体钩子函数体」断言，不能只查文件里
是否出现 `eventCleanups`（L-58 同族逃逸 / L-54 行为级断言须证明路径被走过）。

### 5.1 改造后数据流

```
EventsOn(name, cb) ──► services/wails-bridge.js
   │  Web:   addEventListener('web-event-'+name, handler) ──► 返回 removeEventListener 闭包
   │  Wails: window.runtime.EventsOnMultiple(...)          ──► 返回 cleanup
   ▼
组件 eventCleanups[]  ──► onBeforeUnmount/onUnmounted ──► 逐个调用（Web 真正解绑）
既有 EventsOff(name)  ──► 同钩子内保留（桌面有效 / Web no-op，幂等）
```

## 6. 排除项（明确不做）

- ❌ 不改 `frontend/src/services/wails-bridge.js`（`EventsOff` 保持 no-op，禁止按名批量解绑）。
- ❌ 不改 `frontend/src/utils/wails-bridge.js`、`frontend/wailsjs/**`、`frontend/vite.config.js`。
- ❌ 不改 `app.go`、`backend/**`、`internal/**`、`frontend/dist` 之外的后端任何文件。
- ❌ 不重构 029 已修的 7 个文件（范式不统一但功能正确）。
- ❌ 不抽共享 composable、不新增 npm 依赖。
- ❌ 不改 `GET /telegraph/refresh` 的 HTTP 方法。
- ❌ 不动 `signalMonitor.ts`（幂等单例，非泄漏）。
- ❌ 不纠正 `agent-chat.vue` 的 `EventsOff` 第二参（桌面侧既有写法，回归风险外溢）。

## 7. 验收标准（AC）

| # | 标准 |
|---|---|
| AC1 | 本批 12 文件 / 27 处 `EventsOn` 全部保存返回值，且在**卸载钩子的函数体内**被调用（集合差守卫：订阅点 ⊆ cleanup 收集点） |
| AC2 | 每个文件的 cleanup 清空动作落在**正确的那个**卸载钩子（`stock.vue` 必须是 877 那个，不是 775）；按函数体提取断言 |
| AC3 | 既有 `EventsOff` 调用**一条不少**（桌面端有效），`agent-chat.vue` 的第二参原样保留 |
| AC4 | `PolicyNewsList.vue` 与 `kline-analysis.vue` 从「零解绑」变为有 cleanup；不凭空新增 `EventsOff` |
| AC5 | `FloatingAiAssistant.vue` 懒注册 cleanup 与 `hasSummaryEvent` 复位在同一钩子，标志与监听状态一致 |
| AC6 | `services/wails-bridge.js`、`utils/wails-bridge.js`、`frontend/wailsjs/**`、`app.go`、后端全部**零 diff** |
| AC7 | 7 个已修文件零 diff；`signalMonitor.ts` 零 diff；`GET /telegraph/refresh` 路由零 diff |
| AC8 | `frontend/dist` 已重建且产物包含本批 cleanup 痕迹；vite build 通过 |
| AC9 | 实机 UI：同一页面反复进出 N 次后，`web-event-*` 监听器数量不增长（按事件名分组统计，只统计本批事件，L-62） |
| AC10 | 守卫 + 负向 + 实机 + UI 四层全绿，且**提交后**重跑守卫/负向仍全绿（L-64） |

## 8. 风险与对策

| 风险 | 对策 |
|---|---|
| 误删 `EventsOff` 导致桌面端行为变化 | AC3 逐文件计数守卫 + 负向验证；改造只做「叠加」 |
| cleanup 放进错误钩子（`stock.vue` 双钩子） | AC2 函数体级断言；负向用例专门把清空移到 775 钩子，守卫必须 FAIL |
| 守卫用「文件里出现 `eventCleanups`」弱断言假绿 | 断言落到具体卸载钩子函数体（提取括号配对），并带提取非空自检 G00 |
| `EventsOn` 返回非函数（理论上桌面兼容） | 统一 `if (typeof cleanup === 'function')` 防御，与 029 一致 |
| 懒注册幂等标志与监听状态分叉 | AC5 定点断言；负向用例删除复位处的 cleanup 调用，守卫必须 FAIL |
| 提交后 `git diff` 归零使守卫恒 FAIL（L-64） | 守卫全部用**内容级证据**，不依赖工作区相对 HEAD 有 diff |

## 9. 验证策略

1. `guard_check.py`：结构集合差 + 函数体级提取 + 内容级证据（提交后可运行）+ G00 非空自检。
2. `negative_check.py`：≥ 12 个破坏用例（逐个文件删 cleanup / 删清空调用 / 移到错误钩子 /
   删 `EventsOff` / 改 bridge / 改 `signalMonitor.ts`），每个必须 FAIL 且恢复后 PASS。
3. `live_check.py`：真实启动 Web 服务，验证 SSE 总线与页面可加载、API 正常，无 pageerror。
4. `ui_check.js`（Playwright）：按事件名分组统计 `web-event-*` add/remove，**只统计本批 27 个事件名**，
   路由往返 3 次后净增为 0；避免全站约 20 个既有订阅点稀释结论（L-62）。
5. 提交后终检：守卫 / 负向在已提交态重跑（L-64）。
