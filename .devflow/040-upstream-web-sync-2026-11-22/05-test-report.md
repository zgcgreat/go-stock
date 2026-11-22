# TEST REPORT: 040 上游同步

- **Req ID**: `040-upstream-web-sync-2026-11-22`

## 测试矩阵

| 项 | 命令 | 结果 |
|---|---|---|
| 后端编译 | go build ./backend/... ./internal/... ./web/... | ✅ |
| 定向单测 | go test ./backend/data -run 'Sponsor\|StockFollow\|UnFollow' | ✅ 14.6s |
| v2 验签专项 | go test -run TestSponsorCodeV2SignAndVerify -v | ✅ 4 子用例 |
| 取关隔离负向 | go test -run TestDisableUnfollowedStockAlerts_UserIsolation | ✅ A 取关不关 B/桌面 |
| 代码变体 | go test -run TestStockCodeVariants | ✅ |
| 工具缓存隔离(L-72) | go test ./backend/agent/tools -run Isolation\|UserScope\|WriteSemantics\|ExternalWrite\|Guard | ✅ |
| 前端构建 | vite build --outDir dist-check-040 | ✅ 16m45s |
| 三层集合差 | grep data→handler→route→bridge | ✅ 全链路可达 |
| gofmt | sed 去 CRLF 后 gofmt -d（本次改动文件） | ✅ |

## AC 覆盖
AC-1~AC-6 全部覆盖（分析产物 + 决策凭证 + 隔离负向 + 验证门禁 + 提交）。

## 已知非本批问题
- vite chunk >1500kB 警告（既有）。
- web_handler.go import 空格 gofmt 差异（既有，未 -w 避免大 diff）。
- TestMtfScoreSeriesUptrend 既有失败（上游自身）。
