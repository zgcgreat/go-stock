# WAVE LOGS: 040 上游同步

- **Req ID**: `040-upstream-web-sync-2026-11-22`

## W1 data 层 ✅
- sponsor_vip.go + v2 三函数/常量；resolveSponsorVipStatus 切 DecodeSponsorCode（覆盖 ForUser 两链路）。
- stock_data_api.go + stockCodeVariants + DisableUnfollowedStockAlerts(userID)。

## W2 handler 层 ✅
- web_handler.go /sponsor/check 切统一入口。
- stock_follow_handler.go 取关联动带 userID。

## W3 前端 ✅
- stock.vue 重构 + clearable ×7（3→10）。
- settings.vue 参数绑定修复（未动 label-placement/入口）。

## W4 验证 ✅
- go build 三包 + 全量 ./backend/... ./internal/... ./web/... 全绿。
- go test 定向 sponsor/stock + v2/隔离专项 + 工具缓存隔离层全绿。
- vite build 16m45s 绿；bundle 关键字命中。
- 三层集合差齐全；L-72 非破坏性重跑缓存隔离测试绿。

## W5 交付 ✅
- dist 换盘部署（备份 dist-old-040）。
- 精确清单提交 505e843（17 文件 +802/-42）。
- 安全欠账登记 MEMORY.md + 工作日志。
