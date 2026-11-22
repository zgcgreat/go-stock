# 038 — Phase 4 实施日志（Fast）

## 需求最终口径
用户原话：「算了 直接把 AI菜单下线点，先不改其他的」——只从 Web「智能工具」组下线 `AI` 菜单项，右侧 AI agent 助手抽屉/浮标、`#/agent` 全页、信号监控菜单全部保留。

## Wave 1：WebLayout 菜单项下线
- 文件：`frontend/src/components/layout/WebLayout.vue`
- 改动 1：删除 `mainTabs` 中的 `{ key:'agent', label:'AI', icon:Robot, route:{name:'agent'}, agentOnly:true, group:'智能工具' }`，替换为 `[038]` 下线说明注释。
- 改动 2：删除唯一引用该图标的 `import { Robot } from '@vicons/fa'`（死代码清理，同一改动范围内）。
- 未动：`ROUTE_TAB_MAP.agent`、`enableAgent` 加载逻辑、`router.js`、`App.vue`、`FloatingAgentAssistant.vue`、`SignalMonitorPanel.vue`、所有 Go 文件、`frontend/wailsjs/`。

## 最终 diff（git diff --stat）
```
frontend/src/components/layout/WebLayout.vue | 3 +-- (1 行删除 + 1 行 import 删除 + 1 行注释)
```

## 自检
- 桌面端相关文件 diff = 0 ✅
- 右侧抽屉/浮标/位置键/VIP 门槛未动 ✅
- 信号监控菜单与其全局事件未动 ✅
