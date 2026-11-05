# TASKS: 012-upstream-web-full-audit-2026-11-05 — Wave 计划

- **Req ID**: `012-upstream-web-full-audit-2026-11-05`
- **template-version**: `v1.0.0`
- **创建日期**: `2026-11-05`

---

## 执行顺序

```
Wave 0 (已完成) ─ 隔离提交本地自研改动 719dbe7
      │
      ▼
Wave 1 ─ T1 上游同步 README ──────────────┐
      │                                   │
      ├── T2 bridge 断链 9 + 悬空 2 ──────┤
      │                                   ├─► Wave 3 ─ T5 全量验证 ─► Wave 4 ─ T6 分层提交
      ├── T3 前端 4 项小改动 ─────────────┤
      │                                   │
      ▼                                   │
Wave 2 ─ T4 调度器 P0 两项 ────────────────┘
```

依赖：T1/T2/T3/T4 之间无文件冲突（分别落 README / bridge / 3 个 vue / scheduler.go），可并行；T5 依赖全部完成；T6 依赖 T5 通过。Kahn 拓扑：Wave0 → {Wave1, Wave2} → Wave3 → Wave4。

## 任务清单

### T1 · 同步上游 4dcfd76

- **id**: T1
- **name**: 同步 README TRAE 推广位 2 行
- **read_files**: `README.md`、`git show 4dcfd76 -- README.md`
- **write_files**: `README.md`
- **action**: 在第 6 行 badge 块后插入上游新增的引用行与空行，保留 Web 专属 Docker 部署段落（第 379 行起）
- **verify**: `git diff HEAD -- README.md` 仅 2 行新增；`grep -n 'Docker 部署更新' README.md` 仍在
- **done**: 否

### T2 · bridge 断链与悬空清理

- **id**: T2
- **name**: 补 9 个概念管理/计划详情导出并清理 2 个设备绑定悬空路径
- **read_files**: `frontend/src/services/wails-bridge.js`、`internal/webserver/server.go`、`internal/handlers/stock_concept_handler.go`、`internal/handlers/daily_operation_plan_handler.go`
- **write_files**: `frontend/src/services/wails-bridge.js`
- **action**: 按已注册 REST 路径补 9 个同名导出（AddConcept / AddStockConcept / GetConceptList / GetAllStockConcepts / GetStockConceptsByStockCode / UpdateConcept / RemoveConcept / RemoveStockConcept / GetDailyOperationPlanByID）；GetMachineId 与 CheckDeviceBinding 的 Web 分支改为桌面专用语义，不再请求 `/device/*` 未注册路由
- **verify**: 9 个 `export` 逐个命中；`grep -n 'device/machine-id\|device/check-binding'` 无输出；所有新增路径与 server.go 注册一致
- **done**: 否

### T3 · 前端 4 项小改动

- **id**: T3
- **name**: 美股合约页签 / Polymarket 数据 / enableContracts 开关 / 关于入口
- **read_files**: `frontend/src/components/market.vue`、`frontend/src/components/settings.vue`、`frontend/src/components/layout/WebLayout.vue`、`frontend/src/components/BitgetFuturesList.vue`、`git show origin/dev:frontend/src/components/market.vue`、`git show origin/dev:frontend/src/components/settings.vue`
- **write_files**: `frontend/src/components/market.vue`、`frontend/src/components/settings.vue`、`frontend/src/components/layout/WebLayout.vue`
- **action**: market.vue 补 BitgetFuturesList import + 「美股合约」页签、polymarketMarkets 数组替换为上游 5 档；settings.vue 补 enableContracts 表单项与 init/readback/submit/import 四处映射；WebLayout.vue mainTabs 补 about 项
- **verify**: `grep -rn 'BitgetFuturesList' frontend/src/` 非零；`grep -n 'enableContracts' settings.vue` 非零；`grep -n 'about' WebLayout.vue` 非零；vite build 通过
- **done**: 否

### T4 · 调度器 P0 两项

- **id**: T4
- **name**: 政策新闻定时入库 + 默认 CronTask 幂等 seed
- **read_files**: `internal/webserver/scheduler.go`、`internal/handlers/web_handler.go`（政策新闻手动端点）、`backend/data/policy_news_api.go`、`backend/agent/cron_task_api.go`、`git show origin/dev:app.go`（InitCronTasks 3988-4095）
- **write_files**: `internal/webserver/scheduler.go`
- **action**: Start() 注册 5min 政策新闻 ticker（复用 GetAllDeptPolicyNews(100)）；仿上游做默认 CronTask 幂等 seed（ExistsByTaskType → Create），失败只记日志
- **verify**: `go build ./backend/... ./internal/... ./web/` 与 `go vet` 同范围全绿；`grep -n` 确认注册点
- **done**: 否

### T5 · 全量验证

- **id**: T5
- **name**: 静态构建 + 连线核对 + AC 覆盖
- **read_files**: `05-test-report.md`（待产出）、`alignment-matrix.md`
- **write_files**: `05-test-report.md`、`alignment-matrix.md`（回填状态）
- **action**: 执行 go build / go vet / go test / vite build / 9 导出与路由交叉核对 / git diff 清单核对；8 条 AC 全部映射到测试表格行
- **verify**: `devflow gates --phase 6` 通过，AC 覆盖率 100% 且无失败用例
- **done**: 否

### T6 · 分层提交

- **id**: T6
- **name**: B1~B4 + docs 精确清单提交
- **read_files**: `git status --short`、`git diff --cached --name-only`
- **write_files**: `sync-analysis.md`、`08-archive.md`
- **action**: B1 README / B2 bridge / B3 前端 / B4 调度器 / docs 流程产物，逐批精确 git add；禁止 git add -A，禁止带入 .devflow-kit 删除与本地自研文件
- **verify**: `git show --stat HEAD~N` 逐批核对文件清单符合预期
- **done**: 否

## 状态字段说明

- **done**: 否 / 是（仅当 verify 全部通过才可置「是」）
- **Wave**: Wave 0 已完成；Wave 1 与 Wave 2 并行；Wave 3 串行验证；Wave 4 提交
- **阻塞条件**: 任一 `go build` / `vite build` 失败 → 停止 Wave 3，回到对应任务修复

## 阻塞日志

| 时间 | 任务 | 阻塞 | 处置 |
|---|---|---|---|
| 2026-11-05 11:35 | Wave 0 | 无（基线 go build 全绿） | 已提交 `719dbe7` |
| 2026-11-05 11:34 | 入场检测 | 情况 B 需停等，但用户已确认「立即执行」取向 | 复用外部上下文并 `--set-doc` 落库，记录于 `00-strategy.md` G0 自检 |

## Fix 任务（来自 REVIEW / INTEGRATION）

- 暂无。Phase 6 三层对抗审查后如有发现，在此追加 `FIX-N` 任务并注明来源（Blind / Edge / Acceptance）。
