# 042 测试报告

- **Req ID**: `042-upstream-web-sync-2026-11-28`
- **执行时间**: 2026-11-28 03:04~03:09

## 测试矩阵

| # | 测试 | 命令 | 结果 |
|---|---|---|---|
| 1 | 全量编译（签名变更溢出检查） | `go build ./...` | ✅ BUILD_EXIT=0（5m26s） |
| 2 | 上游新增代理测试 | `go test ./backend/agent -run 'TestNewChatModelTransport\|TestResolveAIProxy'` | ✅ ok 2.777s |
| 3 | 上游新增域名判定测试 | `go test ./backend/data -run 'TestIsDomesticHost'` | ✅ ok 12.654s |
| 4 | 041 静态前缀字节稳定 | `go test ./backend/agent -run TestStaticSysPromptPrefixByteStable -v` | ✅ PASS |
| 5 | 041 用户维度 profile 装配 | `go test ./backend/agent -run TestPromptAssemblyUsesUserScopedProfile -v` | ✅ PASS |
| 6 | 041 recall 缓存未使用 | `go test ./backend/agent -run TestRecallCacheNotUsed -v` | ✅ PASS |
| 7 | 041 prune 按用户分组 | `go test ./backend/agent -run TestPruneGroupsByUser -v` | ✅ PASS |
| 8 | 审阅/策略用户隔离 | `go test ./backend/agent -run TestReviewAndStrategyIsolationByUser -v` | ✅ PASS |
| 9 | 提示词模板缓存用户维度 | `go test ./backend/agent -run TestPromptTemplateCacheUserDimension -v` | ✅ PASS |
| 10 | gofmt 去 CR 误报复查（3 精修文件） | `sed 's/\r$//' + gofmt -d` | ✅ 全部 OK |
| 11 | 隔离三锚点源码守卫 | grep 断言 | ✅ `loadUserProfileFor(req.UserID)` / `Metadata["user"]` / `UserID: o.UserID` 全在 |
| 12 | 改动范围 | `git diff HEAD --stat` | ✅ 正好 7 文件，无越界 |

## 假绿规避记录

- 初次 `-run 'TestPromptIsolation041'` 显示 `[no tests to run]`（假绿）→ 查真实测试函数名（`TestStaticSysPromptPrefixByteStable` 等 4 个）→ 用 `-v` + grep `=== RUN` 确认 6 个测试真实执行并 PASS（L-73/L-74 教训落地）。

## 前端验证

- 本次零前端文件改动 → 无需重建 dist，无浏览器实机验证项。
