# CANARY: 012-upstream-web-full-audit-2026-11-05

- **Req ID**: `012-upstream-web-full-audit-2026-11-05`
- **template-version**: `v1.0.0`
- **创建日期**: `2026-11-05`

---

## 灰度方案

本项目为自托管单机 Web 应用，无生产多实例灰度环境。Canary 等价落地为三层：

1. **构建产物层**：`vite build` 输出到隔离目录 `frontend/tmp-build-012`（`--emptyOutDir false`），不覆盖正在服务的 `frontend/dist`；产物通过后才允许部署替换。
2. **提交层**：B1~B4 + docs 共 5 个独立 commit，每个可单独 `git revert`；本地自研改动已前置隔离为 `719dbe7`，与本批完全解耦。
3. **运行层**：新增调度任务随 `web/main.go` 的 `scheduler.Start()` 生效；`seedDefaultCronTasks` 仅在 `cron_tasks` 表为空时执行，既有部署零行为变化，等价「默认不灰度，按需启用」。

## 阈值表

| 指标 | 阈值 | 实测 |
|---|---|---|
| `go build ./backend/... ./internal/... ./web/` | exit 0 | ✅ 0 |
| `go vet` 同范围 | exit 0 | ✅ 0 |
| `gofmt -l` 新增 Go 文件 | 空 | ✅ 空 |
| `vite build` | 完成且无 error | ✅ built in 5m21s（仅 chunk size 警告，为既有现象） |
| 9 个 bridge 新导出 | 9/9 命中 | ✅ 9/9 |
| 悬空 REST 路径 | 0 | ✅ 0 |
| 本批源码改动规模 | ≤12 文件 / ≤400 行 | ✅ 6 文件 / +241 行 |
| 误提交文件 | 0 | ✅ 精确清单，排除 3 个历史删除与 19 个本地自研文件 |
| AC 覆盖率 | ≥90% 且无 ❌ | ✅ 见 `05-test-report.md` |

## 各阶段健康指标实测

| 阶段 | 检查 | 结果 |
|---|---|---|
| 阶段 1 · 提交前 | 基线 `go build` | ✅ 2026-11-05 11:35 全绿 |
| 阶段 2 · 改动后 | build / vet / gofmt | ✅ 全绿 |
| 阶段 3 · 前端 | vite build 隔离产物 | ✅ 通过 |
| 阶段 4 · 连线 | 9 导出 ↔ server.go 路由集合差 | ✅ 全部成对 |
| 阶段 5 · 启动顺序 | `db.Init` → `MigrateAllTables` → `scheduler.Start` | ✅ `web/main.go:43,49,66` |
| 阶段 6 · 分层提交 | `git show --stat` 逐批核对 | 进行中，见 `sync-analysis.md` |

## 回滚/异常事件记录

| 事件 | 影响 | 处置 |
|---|---|---|
| `devflow init` 误落技能目录 | 未污染项目源码 | 项目目录重新 init；技能目录那份流程产物保持不动，不删除用户目录文件 |
| 前台 `go test` 被 SIGTERM | 无源码影响 | 改后台任务重跑，结果记入 `05-test-report.md` |
| 模板校验 2 处 FAIL | 门控未通过 | 替换 CJK 尖括号占位符后 6/6 PASS |
| Phase 1 G2 人工门拦截 | 无法推进 | 用用户选择题确认凭证通过，凭证哈希入 `state.approvals` |

回滚路径（如部署后发现异常）：`git revert <docs> → <B4> → <B3> → <B2> → <B1>`；前端恢复上一版 `frontend/dist`；`cron_tasks` 新种子任务可在定时任务页禁用或删除，无 schema 变更需回滚。

## 升级判定与全量发布结论

所有阈值达成，无 Critical/High 审查发现，AC 全覆盖，提交可独立回滚。**判定：可全量发布**（即合并入 `dev-web` 分支并部署 Web 端）。

行为变更提示（部署前需知）：
- 新库首次启动会自动创建 8 个默认定时任务（异动保存 1 + 每日复盘 1 + 盘前策略 1 + 推荐回测 5）；其中复盘/盘前会调用 AI 配置，可能产生额度消耗。既有库（表非空）不受影响。不希望启用可在定时任务页禁用。
- 新增政策新闻 5 分钟采集会使 `policy_news` 表开始常态写入，属预期修复（此前表 0 行 / UI 空白）。
- 「美股合约」「关于」入口变为可见，「合约行情」开关可在设置页修改。
