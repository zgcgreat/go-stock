# WAVE LOGS: 012-upstream-web-full-audit-2026-11-05

- **Req ID**: `012-upstream-web-full-audit-2026-11-05`
- **template-version**: `v1.0.0`
- **创建日期**: `2026-11-05`

---

## Wave 总览表

| Wave | 任务 | 文件 | 结果 |
|---|---|---|---|
| Wave 0 | 本地自研改动隔离提交 | 19 文件 / +2987 行 | ✅ `719dbe7` |
| Wave 1 · T1 | 上游 README 同步 | `README.md` +2 | ✅ |
| Wave 1 · T2 | bridge 9 断链 + 2 悬空 + 5 假 stub 判定 | `wails-bridge.js` +84/-12 | ✅ 9 导出 + 2 悬空 |
| Wave 1 · T3 | 前端 4 项小改动 | `market.vue` `settings.vue` `WebLayout.vue` | ✅ |
| Wave 2 · T4 | 调度器政策新闻 + 默认种子 | `scheduler.go` +112 | ✅ |
| Wave 3 · T5 | 全量验证 | 见 `05-test-report.md` | ✅ |
| Wave 4 · T6 | 分层提交 | 见 `sync-analysis.md` | 进行中 |

## 各 Wave 执行记录

### Wave 0 · 隔离提交

- 精确暂存 19 个本地自研文件（`backend/agent/*`、`backend/data/tool_*.go`），`git add -f` 绕过 `.gitignore` 的 `data/` 屏蔽。
- 提交 `719dbe7 feat(local): 补齐桌面 App 能力对应的 AI 工具集（12 新工具 + 注册表接线）`。
- 提交后 `git status --short` 中不再出现这些文件，工作区对同步操作干净。
- 未带入 3 个 `.devflow-kit/*/sync-analysis.md` 历史删除。

### Wave 1 · T1 上游同步

- `4dcfd76` 在 README 第 6 行 badge 块后新增引用行 + 空行。本地该插入点零偏离，直接插入。
- `git diff -- README.md` 仅 +2 行；Web 专属 Docker 部署段落（第 379 行起）未动。

### Wave 1 · T2 bridge 接线

- 在「概念板块」注释块后新增 9 个同名导出，路径逐一对照 `server.go:358-368` 与 `:373`：
  `GetConceptList` / `AddConcept` / `UpdateConcept` / `RemoveConcept` / `AddStockConcept` / `RemoveStockConcept` / `GetAllStockConcepts` / `GetStockConceptsByStockCode` / `GetDailyOperationPlanByID`。
- 参数适配：`AddConcept` 兼容字符串与对象两种调用形态；`RemoveStockConcept` 用 axios DELETE 的 `data` 配置传 body（handler 用 `ShouldBindJSON`）；写操作自动继承 `conceptAdmin` 的 `AdminRequired`。
- `GetMachineId` / `CheckDeviceBinding` 的 Web 分支由「请求未注册 `/device/*`」改为明确 no-op（返回空串 / `{bound:false}`），桌面分支保持不变。
- 关于 5 个「已有端点可复用」的假 stub（`GetAllStockInfoById` / `InitializeGroupSort` / `GetLatestTradingDay` / `IsTradingDay` / `GetStockCommonKLine`）：复核后判定其返回值被前端当作「Web 不支持」语义消费，贸然改成真实请求可能改变现有页面分支行为，**本批不改**，随 16 项假 stub 一并登记 013 批次。此为相对 `03-tasks.md` T2 的显式收缩。

### Wave 1 · T3 前端 4 项

- `market.vue`：新增 `BitgetFuturesList` import 与「美股合约」页签（本地无 `isCustomBuild` 概念，按 007 决策不加门控）；`polymarketMarkets` 由 2 条过期的 2026-09 数据替换为上游 6 条（10 月决议 5 档 + NVIDIA 1 档）。
- `settings.vue`：新增「合约行情」`n-form-item-gi` 开关与初值/回读/提交/导入 4 处 JS 映射；后端 `UpdateConfig` 与 `UpdateConfigByUserID` 两处 `enable_contracts` 映射经 grep 确认已存在，无需改后端。
- `WebLayout.vue`：导入 `InformationCircleOutline`（已验证 `@vicons/ionicons5/index.d.ts:660` 存在），`mainTabs` 在「设置」后加「关于」入口，指向既有 `/about` 路由。

### Wave 2 · T4 调度器

- `runPolicyNewsTask`：启动立即一次 + 5 分钟 ticker，调 `data.NewPolicyNewsApi().GetAllDeptPolicyNews(100)`（该函数内部按 URL 去重持久化并带 5 分钟缓存）；recover 兜底、`stopChan` 可停止。
- `seedDefaultCronTasks`：仿上游 `app.go:3988-4095`，补 1 个异动数据保存 + 每日复盘 + 盘前策略 + 5 个持有期回测，共 8 个默认任务。
- **保守策略**：先 `db.Dao.Model(&models.CronTask{}).Count(&count)`，表非空（既有部署）整体跳过，仅新库首次启动创建；避免对现有部署突然新增 AI 调用类任务。按 `ExistsByName` 逐项幂等。
- `CronTaskApi.GetAll()` / `ExistsByTaskType()` / `ExistsByName()` 均为全局查询（`UserID=0`），与桌面默认任务口径一致，Web 端可读到。

## 失败与重试记录

| 时间 | 事件 | 处置 |
|---|---|---|
| 11:34 | `devflow init --help` 误在技能目录执行，把 `.devflow/` 建到技能安装目录 | 在项目目录重新 `init --mode strict`，产物落在 `E:\LLM\go-stock\.devflow`；技能目录那份未改动源码，不影响流程 |
| 11:36 | 模板校验 `02-design.md` / `03-tasks.md` 因 CJK 尖括号占位符 FAIL | 把尖括号包裹的「临时目录」「每个commit」写法替换为具体值 `frontend/tmp-build-012` 与 `HEAD~N`，复检 6/6 PASS |
| 11:37 | `phase --next` 在 Phase 1 被 G2 人工门拦下 | 用用户 11:32 选择题确认凭证执行 `phase --gate G2 --note` 后继续 |
| 12:0x | `go test ./backend/data ./backend/agent/tools` 前台被 SIGTERM（编译耗时长） | 改后台任务重跑，见 `05-test-report.md` |

## 偏差记录

1. T2 收缩：5 个已有端点的假 stub 不在本批修，理由见上文，登记 013 批次。
2. T4 收缩：默认 CronTask 种子改为「仅新库生效」，上游桌面端是「按 TaskType 逐个补缺」。理由：避免对既有 Web 部署突然新增 2 个 AI 生成任务 + 5 个回测任务消耗额度；新库空白这一 P0 症状已修复。
3. 上游 `catchUpRecommendBacktest`（启动补跑）未移植，登记 013 批次。
4. 未做浏览器/Playwright 实机验证：本批改动集中在 bridge 接线与后台调度，UI 侧仅新增 3 个静态入口；沿用 009~011 批次验证基线（go build/vet/test + vite build + 连线核对）。已在 `06-review.md` 登记为残留风险。

## G5 构建门自检

- [x] `go build ./backend/... ./internal/... ./web/` → exit 0
- [x] `go vet` 同范围 → exit 0
- [x] `gofmt -l internal/webserver/scheduler.go` → 空
- [x] `vite build --outDir tmp-build-012 --emptyOutDir false` → ✓ built in 5m21s
- [x] 9 个新导出逐个 `grep` = 1；`/device/*` 路径 0 命中
- [x] 本批源码改动 6 文件 / +241 行（不含 3 个历史删除），在 Surface Budget ≤12 文件 / ≤400 行内
- [x] 未触碰 `frontend/wailsjs/`、桌面根包、认证中间件、用户隔离逻辑
- [x] 未使用 `git stash`；未 `git add -A`
