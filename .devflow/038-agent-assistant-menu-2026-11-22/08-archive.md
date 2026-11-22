# 038 — 归档：Web 智能工具 AI 菜单下线

## 决策与范围
- 用户中途变更需求：从「把 AI 菜单改成打开右侧 AI agent 助手抽屉」改为「直接把 AI 菜单下线，先不改其他的」。
- 最终实施：仅 `WebLayout.vue` 删除 `mainTabs` 中 `key:'agent'` 的 AI 菜单项 + 清理唯一 Robot import，共 1 文件 3 行变更。
- 明确保留：右侧 AI agent 助手抽屉/浮标（`FloatingAgentAssistant.vue`）、位置键 `go-stock.trigger.ai`、VIP2 门槛、`#/agent` 全页路由与 `ROUTE_TAB_MAP.agent`、信号监控菜单与全局事件、所有桌面端文件。

## 验证
- 静态守卫 11/11 PASS；浏览器实测 5173 dev server：左侧无 AI 项、信号监控仍在、右侧两条浮标与两个抽屉 DOM 均在。
- DevFlow G5 门控：AC 覆盖 100%（8/8），门控全绿。

## 经验（供 LESSONS 参考）
- **用户需求中途收窄时，以最后一句原话为准，并把变更决策写入设计文档的「需求变更」章节**，而非按最初的长方案继续做——本次若按原方案加了 2 文件 ~12 行事件代码，就违背了用户「先不改其他的」。
- **Fast 模式的产物名是门控链单一来源**：即使设计中已写 `02-design.md`，进入 Phase 4 后仍须按引擎契约产出 `04-wave-logs.md`，`phase --output` 会拒绝替代文件名。
- **浏览器验证的 DOM 选择器要消歧**：「信号监控」同时出现在左侧菜单与右侧浮标，`scrollIntoView` 会命中第一个（右侧浮标）；须按 `getBoundingClientRect().x < 260` 限定左侧区域，才能拿到真实的左侧菜单文本。

## 产物
- `02-design.md`（含需求变更章节）、`04-wave-logs.md`、`05-test-report.md`、`guard_check.py`（11 项静态守卫）。
