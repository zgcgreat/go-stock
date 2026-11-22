# 039 — Phase 4 实施日志（Lean，含 039b 追加）

## 需求最终口径
- 039a（首轮确认）：Web 菜单分组对齐桌面端语义——基金/政策/龙虎/游资 → 行情交易；计划复盘=计划/复盘/晨报；智能工具=仅信号监控。
- 039b（用户复核反馈 2026-11-22 21:04）：「还有些菜单不正确，比如回测应该在复盘策略分类下，深度认真分析」→ 深读组件逐页复核后追加 3 处：回测/回测统计 → 复盘策略；画像 → 智能工具；「计划复盘」组更名「复盘策略」。

## Wave 1：WebLayout 菜单分组（039a）
- `mainTabs` group 字段 4 处：fund / policyNews / lhbHotMoney / hotMoneySeats → '行情交易'。

## Wave 2：039b 追加
- `mainTabs` group 字段 5 处：dailyOperationPlans / dailyReview / morningStrategy / promptBacktest / backtestStats → '复盘策略'（其中前三处由 '计划复盘' 更名）；userProfile → '智能工具'。
- `GROUP_ORDER`：'计划复盘' → '复盘策略'。
- 未动：路由、ROUTE_TAB_MAP、isTabVisible、activeMainTab、菜单点击/信号监控事件（035）、AI 菜单下线注释（038）、所有 Go 文件、`frontend/wailsjs/`、桌面端 App.vue。

## 最终 diff（git diff --stat）
```
frontend/src/components/layout/WebLayout.vue | 12 insertions / 13 deletions（含 038 既有未提交改动）
```

## 自检（Phase 6）
- 桌面端 App.vue 无 [039] 标记（guard 断言）✅
- ROUTE_TAB_MAP / isTabVisible / 事件逻辑 diff = 0 ✅
- 守卫负向验证两轮：破坏 fund → FAIL(2) ✓；破坏 userProfile → FAIL(3) ✓；恢复后 PASS ✅
