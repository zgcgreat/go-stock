# 038 — Web「智能工具」AI 菜单项接入 AI agent 助手：轻量设计

> 模式：Lean ｜ Phase 2 ｜ 需求：把「智能工具」里的 `AI` 替换成「AI agent助手」入口，同时保留右侧抽屉弹框。

## 1. 现状盘点（brownfield）

| 面 | 现状 | 证据 |
|---|---|---|
| 菜单项 | `mainTabs` 中 `{ key:'agent', label:'AI', icon:Robot, route:{name:'agent'}, agentOnly:true, group:'智能工具' }`，点击走 `router.push` 到 `#/agent` 全页 | `WebLayout.vue:289,420-435` |
| 同类范式 | 信号监控是「菜单派发 `go-stock:open-signal-monitor` → 顶层 `SignalMonitorPanel` 监听 → 只打开抽屉、不切路由、不改 activeKey」 | `WebLayout.vue:291,425-428`；`SignalMonitorPanel.vue:302-320,675-689` |
| AI agent 助手 | 唯一 AI 浮标组件 `FloatingAgentAssistant.vue`，挂在 `App.vue:1267`，右侧抽屉常驻 DOM + `drawer-open` class 滑入；VIP2 门槛在 `togglePanel()` | `FloatingAgentAssistant.vue:24-27,1594-1674` |
| 触发条位置键 | `sk('go-stock.trigger.ai')`，Web 多用户命名空间 `u:<userId>:` | `FloatingAgentAssistant.vue:1642-1649` |
| 浮标可见性 | `showButton = computed(() => route.name !== 'agent')` → `/agent` 全页隐藏触发条 | `FloatingAgentAssistant.vue:620-622` |
| `/agent` 路由 | 仍存在（`router.js:51`），全页 agentChat 组件 | `router.js` |

## 2. 需求语义确认（关键取舍）

「AI 替换成 AI agent助手」= 左侧「智能工具」组里那个叫 `AI` 的**菜单项**，改成打开 AI agent 助手；「同时保留右边的弹框」= 右侧抽屉 + 浮标触发条都保留，不删。

与 035 已落地的信号监控菜单完全同构：菜单是「打开顶层抽屉」的快捷入口，而非路由页。`#/agent` 全页不删除（避免破坏既有直接访问路径），只是菜单不再指向它。

## 3. 设计决策（ADR）

### ADR-1：复用「全局事件 → 顶层组件监听」范式，不新增路由 / 不改挂载点
- 决策：`WebLayout` 菜单项改为 `action:'openAgentAssistant'`（去掉 `route`），点击 `window.dispatchEvent(new CustomEvent('go-stock:open-agent-assistant'))`；`FloatingAgentAssistant` 在 `onMounted` 注册监听、`onBeforeUnmount` 解绑。
- 理由：与 `openSignalMonitor` 逐行对称；抽屉已是 App.vue 唯一挂载点且常驻 DOM；避免路由/activeKey 高亮错位（035 已踩坑）。
- 备选否决：让菜单继续 `router.push('/agent')` —— 那是当前行为，不满足需求；动态挂载第二份助手 —— 违反 035「唯一挂载点 + 模块级单例」铁律。

### ADR-2：菜单入口「只打开、不 toggle」，复用 `togglePanel()` 的 VIP2 门槛
- 决策：新增 `openPanelFromMenu()`：`if (panelVisible.value) return; await togglePanel()`。不新增 VIP 逻辑，不改 `ensureVipInfo()`。
- 理由：与 `SignalMonitorPanel.openPanelFromMenu()` 完全一致；防止第二次点菜单把已打开的抽屉关掉；VIP2 判定唯一来源保持不变。

### ADR-3：桌面端零改动
- 决策：只在 Web 组件 `WebLayout.vue` 改菜单定义与事件派发；`FloatingAgentAssistant.vue` 只加一个 window 事件监听（桌面 Wails 环境无该事件派发，行为不变）。不改 `App.vue`、`router.js`、`wailsjs/`、任何 Go 文件。
- 理由：遵守「桌面端不改动」铁律（035/036 两次破例均有明确用户授权且逐行对称，本次不需要）。

### ADR-4：可见性 / 文案 / 键名最小化
- 保留 `key:'agent'` 与 `agentOnly:true`（`enableAgent` 开关语义不变）；`ROUTE_TAB_MAP.agent='agent'` 保留（直接访问 `#/agent` 时高亮仍正确）。
- `label: 'AI'` → `label: 'AI agent助手'`。
- 新事件名 `go-stock:open-agent-assistant`，与 `go-stock:open-signal-monitor` 命名族一致。

## 4. 验收标准（AC）

| # | 断言 |
|---|---|
| AC1 | Web「智能工具」组显示「AI agent助手」菜单项，仍受 `enableAgent` 控制显隐 |
| AC2 | 点击该项：不切路由、不改 activeKey；派发 `go-stock:open-agent-assistant` |
| AC3 | AI agent 助手收到事件后打开右侧抽屉；已打开时保持；VIP 不足走既有提示 |
| AC4 | 右侧浮标触发条与抽屉保留，`go-stock.trigger.ai` 位置键不变；信号监控菜单不受影响 |
| AC5 | 桌面端相关文件 diff = 0（App.vue / router.js / wailsjs / Go） |
| AC6 | `#/agent` 全页仍可直接 URL 访问 |

## 5. 影响面与验证计划

- 改动文件：`frontend/src/components/layout/WebLayout.vue`（2 行）、`frontend/src/components/FloatingAgentAssistant.vue`（约 6 行）。
- 验证：静态守卫 + 负向脚本（空破坏 / 锚点落在可执行行）；Vite build 通过；5173 dev server 浏览器实测（菜单文案、点击抽屉打开、URL 不变、浮标仍在）。
- 回归：信号监控菜单仍可打开其抽屉；`/agent` 全页 URL 直达正常。

## 6. 风险

- 5173 是 Vite dev server，HMR 可能留旧模块 → 浏览器验证必须整页刷新。
- 8080 可能是用户自己的服务 → 不碰、不重启。

## 7. 需求变更（用户决策，覆盖第 2~5 节方案）

> 用户原话：「算了 直接把 AI菜单下线点，先不改其他的」

- **决策**：不实施 ADR-1~4 的「菜单打开抽屉」方案。直接从 `mainTabs` **移除 `AI` 菜单项**（key=`agent`）。
- **范围**：仅删 `WebLayout.vue` 中 1 行；不改 `FloatingAgentAssistant.vue`、不改 `router.js`、不改 `App.vue`、不改任何 Go 文件。右侧抽屉 + 浮标触发条保持现状。
- **模式**：降为 Fast（1 文件 / 1 行）。
- **AC 更新**：
  - AC1′ Web「智能工具」组不再显示 `AI` 菜单项；
  - AC2′ 右侧 AI agent 助手抽屉与浮标仍在，`go-stock.trigger.ai` 不变，信号监控菜单不受影响；
  - AC3′ `#/agent` 全页 URL 直达仍可用（仅菜单不再有对应高亮项）；`ROUTE_TAB_MAP.agent` 保留不动。
