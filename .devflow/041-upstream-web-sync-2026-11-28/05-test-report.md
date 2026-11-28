# TEST REPORT: 041 全量同步

- **Req ID**: `041-upstream-web-sync-2026-11-28`

## 测试矩阵

| 项 | 命令 | 结果 |
|---|---|---|
| 后端编译 | go build ./backend/... ./internal/... ./web/... | ✅（各 Wave + 最终复查） |
| 隔离负向×4 | go test ./backend/agent -run 'TestStaticSysPromptPrefix\|TestPromptAssemblyUsesUserScopedProfile\|TestRecallCacheNotUsed\|TestPruneGroupsByUser' | ✅ |
| TDX 落库去重 | go test ./backend/data -run TestSaveTdxUnusualEventsDedup | ✅ |
| data 定向 | go test ./backend/data -run 'TdxUnusual\|StockHolderNum\|SponsorCodeV2' | ✅ 7.9s |
| 前端构建 | vite build --outDir dist-check-041 | ✅ 5m22s |
| bundle 验证 | 关键字/API 路径命中（holderInfo_/POC/筹码/tdx-unusual路径等） | ✅ |
| 三层集合差 | grep data→handler→route→bridge | ✅ 全链路可达 |
| gofmt | 3 处对齐后复查（CRLF 安全口径） | ✅ |

## AC 覆盖
全量同步 20 提交（17 功能 + 3 跳过）；三项用户决策全执行；隔离改造 6 条全锁死。

## 已知非本批问题
- vite chunk >1500kB 警告（既有）。
- Web LTM 运行时仍禁用（配置能力已落地，待产品决策启用）。
- b9d356a 页签滚动跳过（Web 类名不存在，问题不复现）。
