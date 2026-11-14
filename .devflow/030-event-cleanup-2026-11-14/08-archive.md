# 030 事件订阅泄漏收口 — 归档

> 批次 `.devflow/030-event-cleanup-2026-11-14/`｜日期 2026-11-14｜前序 029 `c90f239`
> 结论：**12 文件 / 27 处订阅全部补上 cleanup，双端 `EventsOff` 语义并存；四层验证全绿，桌面端零改动。**

## 1. 触发与结论

029 遗留：Web 侧 `EventsOff` 是 no-op（`services/wails-bridge.js:1103-1108`），组件若只调用
`EventsOff` 而不调用 `EventsOn` 返回的 cleanup，路由往返会累积 `web-event-*` 监听器 →
同一条事件被消费 N 次（快讯重复插入、通知重复弹出、进度条重复推进）。

本批对实测确认的泄漏订阅点**逐个补 cleanup**，保留现有桌面侧 `EventsOff` 调用。
无后端改动、无 HTTP 契约变更、无 bridge 语义改动、无新增依赖。

## 2. 用户决策（本批口径）

| 决策点 | 结论 |
|---|---|
| 下批范围 | 事件订阅泄漏收口（029 直接遗留） |
| 改造范式 | **逐文件内联**（沿用 029 `market.vue` 的 `eventCleanups` + `onEvent`），零新增模块 |
| `signalMonitor.ts` 幂等单例 | **不纳入**，登记「已定性：非泄漏」，代码零改动 |
| `App.vue` 根组件 | **只修 3 个 setup 顶层订阅**，`newsPush` 仅桌面分支注册、保留原 `EventsOff` |
| `GET /telegraph/refresh` 改 POST | **不顺带**，本批保持纯前端订阅收口，HTTP 契约变更单列批次 |

实施时做了一处收敛：**12 文件统一用数组 helper，不混用单变量**（原设计允许单订阅文件用
单变量）。理由：守卫可用单一模式做集合差，负向验证用同一套破坏用例；混用会让 6 个文件
各有一个不同变量名，弱断言假绿风险显著上升（L-58）。设计文档已同步订正。

## 3. 入场实测（取代 MEMORY 估算）

| 口径 | 数量 | 说明 |
|---|---|---|
| `EventsOn(` 调用点 | **22 文件 / 43 处** | 含 bridge 定义 1 处、`market.vue` helper 内 1 处 |
| 组件订阅点 | **41 处 / 21 文件** | 扣除上述 2 处非订阅调用 |
| 已有 cleanup（029 及更早） | **7 文件 / 14 处** | `market`(5)/`Home`(1)/`MassBacktestPanel`(3)/`MarketSignalScanPanel`(2)/`MassZoneScanPanel`(2)/`MorningStrategy`(2)/`researchIndex`(1) |
| 仅依赖 no-op `EventsOff` | **13 文件 / 30 处** | 候选池 |
| **本批实际改造** | **12 文件 / 27 处** | 扣除 `signalMonitor.ts` 2 处 + `App.vue:1183` newsPush 1 处 |

> MEMORY 里「约 20 个订阅点」是 029 粗估，实测 30 → 已在会话续接时回填订正。

### 六条决定方案的关键事实

1. **6 个组件从 `wailsjs/runtime` 导入，Web 端拿到的仍是同一份 bridge**：
   `frontend/vite.config.js:27-32` 把 `../`/`../../`/`../../../wailsjs/runtime` 与
   `runtime/runtime` 全部 alias 到 `src/utils/wails-bridge.js`（只有一行
   `export * from '../services/wails-bridge.js'`）⇒ 不存在「另一套不返回 cleanup 的运行时」。
2. **`agent-chat.vue:759` 的 `EventsOff("agent-message", handleAgentMessage)` 第二参是 handler**，
   与桌面原生签名 `EventsOff(eventName, ...额外事件名)` 不符。本批**只叠加 cleanup，不纠正**。
3. **`signalMonitor.ts` 不是泄漏点**：`startSignalMonitors():1399` 首行 `if (started) return`，
   VIP 失败时的 `started = false` 复位发生在任何注册之前 ⇒ 模块级全局最多注册一次。
4. **`App.vue:1183` 的 `newsPush` 只在桌面分支注册**：`onBeforeMount` 中
   `if (isWebMode.value) { ...; return }` 提前返回 ⇒ Web 端无泄漏。
5. **两类「完全无解绑」**：`PolicyNewsList.vue`（连卸载钩子都没有）、
   `kline-analysis.vue`（`onBeforeUnmount` 只清 resize/keydown/timer）。
6. **`stock.vue` 有两个 `onBeforeUnmount`**：`775`（仅 `unwatch()`）与 `877`（清 ws/定时器/
   10 个 `EventsOff`）；10 个订阅在 **`onBeforeMount`:541** 内（实施时经 git hunk 头复核，
   原设计误写为 `onMounted:778`，已订正）⇒ cleanup 必须收进 `877` 那个钩子。

### 逐文件改造清单

| # | 文件 | 订阅数 | 卸载钩子 | 既有 `EventsOff` |
|---|---|---|---|---|
| 1 | `stock.vue` | 10 | `onBeforeUnmount`（第二个） | 10 个保留 |
| 2 | `App.vue` | 3 | `onBeforeUnmount` | 4 个保留（含 newsPush） |
| 3 | `about.vue` | 2 | `onBeforeUnmount` | 2 个保留 |
| 4 | `DailyReview.vue` | 2 | `onUnmounted` | 2 个保留 |
| 5 | `FloatingAgentAssistant.vue` | 2 | `onBeforeUnmount` | 2 个保留 |
| 6 | `FloatingAiAssistant.vue` | 2 | `onBeforeUnmount` | 2 个保留 |
| 7 | `fund.vue` | 1 | `onBeforeUnmount` | 1 个保留 |
| 8 | `agent-chat.vue` | 1 | `onBeforeUnmount` | 1 个保留（第二参原样） |
| 9 | `PolicyNewsList.vue` | 1 | **新增** `onBeforeUnmount` | 原 0，未凭空新增 |
| 10 | `PromptBacktest.vue` | 1 | `onUnmounted` | 1 个保留 |
| 11 | `kline-analysis.vue` | 1 | `onBeforeUnmount` | 原 0，未凭空新增 |
| 12 | `knowledge-base-manager.vue` | 1 | `onUnmounted` | 1 个保留 |

## 4. 核心定性

- **双端语义必须并存**：Web `EventsOff` no-op、桌面 `EventsOff` 有效 ⇒ 既有 `EventsOff`
  一律保留，`EventsOn` 返回的 cleanup 是**叠加**而非替换。桌面 Wails 的
  `EventsOnMultiple` 同样返回 cleanup（`runtime.js:35-39`），行为等价且幂等。
- **不按事件名批量解绑**（L-63）：`agent-message` 同时被 `agent-chat.vue` 与常驻浮窗
  `FloatingAgentAssistant`（`AGENT_EVENT` 同值）订阅；`updateVersion`/`updateNeedAdmin`
  同时被 `stock.vue` 与 `about.vue` 订阅 ⇒ 让 `EventsOff` 具备批量移除能力会误杀他人订阅。
  **`services/wails-bridge.js` 零 diff**。
- **桌面端不改动**：`app.go`、`frontend/wailsjs/**`、后端全部零 diff。
- **不引入共享 composable**：已修 7 文件范式各异，抽取会迫使重构 → 回归面不可控。

## 5. 代码改动清单

```
新增  .devflow/030-event-cleanup-2026-11-14/00-design.md      方案设计
新增  .devflow/030-event-cleanup-2026-11-14/apply_changes.py   带断言的实施脚本（留档可复查）
新增  .devflow/030-event-cleanup-2026-11-14/guard_check.py     静态守卫 94 项
新增  .devflow/030-event-cleanup-2026-11-14/negative_check.py  负向验证 16 用例
新增  .devflow/030-event-cleanup-2026-11-14/live_check.py      实机 HTTP/SSE
新增  .devflow/030-event-cleanup-2026-11-14/ui_check.js        Playwright 行为级
修改  frontend/src/App.vue                          +13 -3
修改  frontend/src/components/stock.vue            +20 -10
修改  frontend/src/components/PolicyNewsList.vue   +14 -2（新增卸载钩子 + import）
修改  frontend/src/components/DailyReview.vue      +12 -2
修改  frontend/src/components/FloatingAgentAssistant.vue  +12 -2
修改  frontend/src/components/FloatingAiAssistant.vue     +12 -2
修改  frontend/src/components/about.vue            +12 -2
修改  frontend/src/components/PromptBacktest.vue   +11 -1
修改  frontend/src/components/agent-chat.vue       +11 -1
修改  frontend/src/components/fund.vue             +11 -1
修改  frontend/src/components/kline-analysis.vue   +11 -1
修改  frontend/src/components/knowledge-base-manager.vue  +11 -1
重建  frontend/dist/（磁盘产物，被 .gitignore 排除，不入库）
```

**统一 helper**（每个文件内联，setup 顶层）：
```js
// 030：Web 端 EventsOff 是 no-op（services/wails-bridge.js），
// 必须保存 EventsOn 返回的 cleanup 才能在卸载时真正移除监听；
// 桌面端 Wails 同样返回 cleanup，与既有 EventsOff 并存（重复解绑幂等）。
const eventCleanups = []
function onEvent(name, callback) {
  const cleanup = EventsOn(name, callback)
  if (typeof cleanup === 'function') eventCleanups.push(cleanup)
}
```
**卸载钩子内**（既有 `EventsOff` 之后）：
```js
  eventCleanups.forEach(fn => fn())
  eventCleanups.length = 0
```

## 6. 验证总账

| 层 | 脚本 | 结果 | 覆盖 |
|---|---|---|---|
| 静态守卫 | `guard_check.py` | **94 / 94** | G00 非空自检｜helper 四要素｜27 处集合差｜EventsOn 残留｜钩子函数体级断言｜EventsOff 清单｜特殊形态｜排除项内容级证据｜dist 产物｜文档齐备 |
| 负向验证 | `negative_check.py` | **34 / 34** | 16 破坏用例 + 16 恢复校验 + 基线 + 收尾 |
| 实机 | `live_check.py` | **14 / 14** | 服务健康｜首页引用新 chunk `index-DwXuSUQl.js`｜chunk 可下载且含关键事件名｜SSE 握手｜028/029 接口无回归｜无 5xx｜测试用户清理 |
| UI | `ui_check.js` | **13 / 13** | 3 轮路由往返净增 `net1=net2=net3=5`（不增长）｜卸载真实调用 remove=7｜同名 `agent-message` add/remove 配平（未误杀浮窗）｜无 pageerror / 5xx｜截图正常 |
| 构建 | vite build | ✅ | 182 文件；主 chunk `index-BOc8q3k2.js` 7006672 B → `index-DwXuSUQl.js` 7008322 B（+1650） |
| 编译 | `go build ./web/` | ✅ | `go-stock-web-030.exe` |

**UI 行为级证据（关键）**：
```
U3b 第一轮往返后本批事件名覆盖 19/24（路径确实被走过）
U4  路由组件卸载时真实调用 cleanup，本批路由事件 remove=7
U5  第1轮 net=5 第2轮 net=5（不增长）｜全站 add=42 remove=36
U6  第3轮 net=5（放大泄漏信号仍未出现）
U7  同名 agent-message 进出 /agent：Δadd=1 Δremove=1（常驻浮窗未被误杀）
```

截图：`C:/tmp/n030-stock.png`（股票页渲染正常，导航/分组页签/表格列头/浮窗触发条齐全；
「无数据」是新建测试用户无自选股，属预期）。

## 7. 实机中抓出并修正的验证脚本缺陷

1. **守卫 G5b 假 FAIL**：用完整调用串 `EventsOff("name")` 匹配事件名清单，漏了
   `agent-chat.vue` 带第二参的形态 → 改为提取 `EventsOff` **第一参数集合**。
2. **守卫 G7.7 假 FAIL**：把 029 `market.vue` 自带的同款 `onEvent` helper 当成 030 痕迹
   → 改为只按本批独有 `// 030：` 注释标记判定（内容级，不依赖 git diff）。
3. **负向脚本类型错误**：把 `failed` 从 set 改成 list 后残留 `expect - failed` 集合减法
   → 改为「完整行 + 前缀匹配」的 `missing_from()`。
4. **负向 N12 空破坏**：只改注释不会让检查函数签名的 G7.1 变红 → 改为真正破坏签名。
5. **UI U3 假 FAIL**：初始停在 `/home`，本批只有 4 个常驻订阅会注册，路由组件订阅尚未走到
   → 拆成 U3（常驻订阅提取自检）+ U3b（第一轮往返后覆盖 19/24 的行为级证据）。**L-62 同类**。
6. **守卫 G8 不可持久（L-64 同类）**：原依赖被 `.gitignore` 排除的 `dist-old-030/` 做基线，
   换台机器守卫恒红 → 把 029 产物基线固化为常量
   （`index-BOc8q3k2.js` / 7006672 B / `"function"` 335 → 当前 347，+12），
   负向 N16 也改为自包含构造，不再读外部目录。

## 8. 排除项（明确未做）

- ❌ `services/wails-bridge.js` / `utils/wails-bridge.js` / `frontend/wailsjs/**` / `vite.config.js`
- ❌ `app.go`、桌面端、`backend/**`、`internal/**`
- ❌ 029 已修 7 文件（范式不统一但功能正确）
- ❌ `signalMonitor.ts`（幂等单例，非泄漏）
- ❌ 共享 composable / 新增 npm 依赖
- ❌ `GET /telegraph/refresh` 的 HTTP 方法
- ❌ `agent-chat.vue` 的 `EventsOff` 第二参（桌面侧既有写法）
- ❌ 工作区与批次无关的既有改动（`backend/agent/tools/*`、`backend/data/tool_*.go`、
  `DailyOperationPlan.vue`/`MorningStrategy.vue`/`researchIndex.vue`）**未纳入提交**

## 9. 新增教训（回填 `.devflow/memory/LESSONS.md`）

- **L-65**：守卫/负向脚本不得依赖**未纳入版本控制的本地运行时目录**（如 `dist-old-*`）
  做基线 —— 与 L-64「不依赖未提交状态」同源。基线必须固化为常量或写进批次内文件，
  否则换机器/清目录后守卫恒红。
- **L-66**：判断「本批是否越界改了某文件」时，**同名 helper / 同族范式会制造假 FAIL**。
  `market.vue`（029）与 030 的 helper 完全同名同形 → 只能用本批独有标记（如 `// 030：`）
  做内容级判定，不能用「是否含某段代码」。
- **L-67**：UI 断言必须匹配组件的**挂载时机**。常驻组件（App.vue / 浮窗）在初始路由就注册，
  路由组件订阅要进入页面才走到；用「初始态覆盖数」当路径证据会假 FAIL（L-62 的时间维度版本）。

## 10. 遗留（登记，不在本批范围）

- `GET /telegraph/refresh` 仍带写副作用（未改 POST，需扩大回归范围）。
- 028 遗留：Web 文件批量导入、桌面 `CreateKnowledgeBase` 丢 embedding 配置、`qa_history` 语义。
- 027 遗留：`prompt_templates` 语义重构、`signal_record` 拆分、`chat_memory` 71 行 NULL
  归属认领（需产品决策）、`ai_config` 同 key 不同名、`ai-assistant-web/` 独立服务。
- 014 欠账：组件级大改与二轮 P2。
- ⚠️ 全站仍有**非本批**订阅点（`signalMonitor.ts` 2 处为幂等单例，非泄漏；
  `App.vue` 的 `newsPush` 仅桌面分支）——已定性，无需修复。

## 11. 提交

- 主提交：待回填
- 记忆/归档回填：待回填
