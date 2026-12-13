# CANARY: 044-upstream-full-sync

- **Req ID**: `044-upstream-full-sync-2026-12-13`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/044-upstream-full-sync-2026-12-13/06-review.md`

---

## 灰度方案

本批为代码同步（非绿色发布），灰度分三级：
- **Canary-1 编译门**（本批内已完成）：`go build ./...` + `go build ./web/` + `go vet` 全绿；零冲突标记；gofmt 通过。
- **Canary-2 隔离门**（本批内已完成）：隔离守卫源码 grep + `go test` 隔离集（data + agent 全 PASS）。
- **Canary-3 运行时**（建议由用户执行）：生产 `frontend/dist` 重建 + Web 服务启动 + 登录冒烟 + 关键页面（设置页标签化、资讯AI解读、自选股/合约）实测。本批前端以冲突合并为主，UI 功能已落地但未浏览器实测。

## 阈值表

| 指标 | 阈值 | Canary-1/2 实测 | Canary-3（待用户） |
|------|------|----------------|-------------------|
| go build ./... | 退出码 0 | ✅ 0 | — |
| go build ./web/ | 退出码 0 | ✅ 0 | — |
| go vet | 退出码 0 | ✅ 0 | — |
| 冲突标记残留 | 0 | ✅ 0 | — |
| 隔离守卫（5 类面） | 全部保留 | ✅ 全部 | — |
| 隔离测试 | 全 PASS | ✅ 全 PASS | — |
| wailsjs diff | 0 | ✅ 0 | — |
| 浏览器 PAGE_ERRORS | 0 | — | 待测 |
| 登录/关键页可达 | 200 | — | 待测 |

## 各阶段健康指标实测

- Canary-1（2026-12-13）：go build ./... 稳定绿（连续 3 次，含 go clean -cache 后）；go build ./web/ 绿；go vet 绿；gofmt 全通过；`git grep '^<<<<<<<'` 零结果。
- Canary-2（2026-12-13）：隔离守卫 ApplyUserFilter=1 定义/89 引用、loadUserProfileFor=2、Metadata[user]=2、NewDataToolWrapperWithCtx=31、IsWebRuntime=2；backend/data 隔离测试 8 PASS+1 SKIP；backend/agent 三包隔离测试全 PASS；双 agent 审查 2 真实缺陷已修。
- Canary-3：未执行（需用户在浏览器实测）。

## 回滚/异常事件记录

- **回滚点**：043 检查点 commit `8d4646b`（本批前干净基线）；本批产物尚未提交（工作区态）。
- **回滚命令**：`git reset --hard 8d4646b`（谨慎：会丢弃 044 全部工作区改动，仅在确认回退时执行）。
- **细粒度回退**：本批新增桥接文件（4 个 `*_044*.go` / alias_044.go）可单独删除；恢复的文件用 `git checkout HEAD -- <file>`。
- **异常事件**：编译收敛阶段约 30 轮符号错误（平铺↔子包分叉），均逐轮修复；非阻塞 flaky（并行 go test DB 时序）重跑通过。无数据丢失事件。

## 升级判定与全量发布结论

- **判定**：Canary-1/2 全部达标 → 代码层可进入提交。Canary-3（运行时）建议用户执行后再视为"完全交付"。
- **提交策略**：043 检查点已独立提交（`8d4646b`）；044 全量同步作为一个功能整体提交（精确 git add，禁 -A）。
- **全量发布结论**：代码同步完成、编译/隔离门全绿、铁律满足、审查缺陷已修。建议提交后由用户在浏览器实测关键页面（Canary-3）；local REST+MCP 与 compact 运行时接入登记 v2。未发现阻断性风险。
