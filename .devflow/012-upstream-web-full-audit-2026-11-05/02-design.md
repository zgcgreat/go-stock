# DESIGN: 012-upstream-web-full-audit-2026-11-05

- **Req ID**: `012-upstream-web-full-audit-2026-11-05`
- **template-version**: `v1.0.0`
- **主产出**: `@.devflow/012-upstream-web-full-audit-2026-11-05/alignment-matrix.md`
- **创建日期**: `2026-11-05`

---

## 0. 技术栈选定

| 层 | 技术 | 本批是否变更 |
|---|---|---|
| 后端 | Go + Gin + GORM(SQLite) + robfig/cron | 否，仅复用 |
| 前端 | Vue 3 + NaiveUI + Vite + lightweight-charts | 否，仅复用 |
| 桥接 | `frontend/src/services/wails-bridge.js`（Web/桌面双分支） | 改（补 9 导出、清 2 悬空） |
| 调度 | `internal/webserver/scheduler.go` | 改（补 2 任务） |
| 审计工具 | `git show` / `git diff` / `git ls-tree` / `grep` 集合差 | 只读，零依赖 |

## 0.5 既有架构对齐（brownfield 必填）

- 桌面端 `app.go` 的 cron 注册与 Web 端 `internal/webserver/scheduler.go` 是**两套独立注册**，新增采集能力必须同时看两侧（MEMORY.md 血泪教训；本批第三路审计确认概念/板块资金流已在 Web 注册）。
- Web 端 `App.Xxx` 能力落地需**三处成对**：`internal/handlers/*.go` → `internal/webserver/server.go` 路由 → `wails-bridge.js` 导出。本批发现的 9 项断链正是「前两处齐、第三处缺」。
- `frontend/wailsjs/` 为 Wails 生成物，禁止触碰；`models.ts` 是历史例外，随上游同步。
- 设置页 `settings.vue` 有本地独特结构：`openAI.aiConfigs` 数组、4 处 JS 映射（init/readback/submit/import）、`isWebMode` 门控、`isCustomBuild` 恒 false；手工合并必须保留这些偏离。
- 用户隔离：`GetSettingConfigByUserID` / `UpdateConfigByUserID`，新增设置项需同步两处 map。

## 1. 决策清单

| # | 决策 | 影响文件 |
|---|---|---|
| D1 | 同步 `4dcfd76` README +2 行，插入点与 Web 专属部署段互不干涉 | `README.md` |
| D2 | 补 9 个概念管理/计划详情 bridge 导出，指向已注册端点，不新增 handler | `wails-bridge.js` |
| D3 | 2 个设备绑定函数改桌面专用语义，Web 分支不再请求未注册路由 | `wails-bridge.js` |
| D4 | 4 项前端小改动：美股合约页签、Polymarket 数据、enableContracts 开关、关于入口 | `market.vue`、`settings.vue`、`WebLayout.vue` |
| D5 | 调度器补政策新闻 5min ticker + 默认 CronTask 幂等 seed | `scheduler.go`（必要时 `backend/` 共享小函数） |
| D6 | 31 端点级接线 / 5 原语 / stock.vue 1100 行 / 飞书机器人 / 历史数据清理 → 登记 013/014 批次 | `alignment-matrix.md`、`sync-analysis.md` |
| D7 | 本地自研 12 文件先独立提交 `719dbe7`，后续 commit 全部精确清单 | git 历史 |

## 宪法检查

- **项目宪法**：`.devflow/PROJECT_CONSTITUTION.md` 由 init 生成（模板态，未定制）。
- **长期记忆宪法**（`.workbuddy/memory/MEMORY.md`）逐条核对：桌面端不改动 ✅ / 用户隔离不破坏 ✅ / 响应格式一致 ✅ / 禁止整取上游图表组件 ✅ / 禁止触碰 wailsjs ✅ / 后台任务走 SafeEventsEmit ✅ / 禁用 git stash ✅ / 精确清单提交 ✅。
- 无冲突项。

## 复杂性追踪

| 复杂度源 | 处置 |
|---|---|
| 双分支 67 vs 297 独有提交无法用提交数判覆盖 | 改用符号级集合差 + merge-base 三方比对 |
| 31 端点级缺口涉及 6 组业务、签名各异 | 本批不实现，登记精确清单与三层接线模板 |
| 2000 行级 K线组件差异 | 禁止整取，另批做变体比对 |
| 删除型定时任务（历史数据清理） | 另批，避免本批引入不可逆行为 |
| `frontend/dist` 批量删除保护 | `vite build --outDir frontend/tmp-build-012 --emptyOutDir false`，不走 npx |

## 2. 数据流 / 架构图

```
origin/dev (上游 4dcfd76)
   │  git show / diff / ls-tree（只读）
   ▼
四路并行审计 ──► alignment-matrix.md（四态矩阵 + 缺口清单）
   │
   ├─ P0 低风险组 ──► B1 README / B2 bridge / B3 前端 / B4 调度器
   │                     │
   │                     ▼
   │              go build + go vet + go test + vite build + 连线核对
   │                     │
   │                     ▼
   │              B1~B4 精确清单 commit
   └─ 大件组 ──► 013/014 批次欠账登记（附每项三层接线位置）
```

Web 能力可达链路（本批修复的断点标 ★）：

```
Vue 组件 ──► wails-bridge.js  ★9 导出缺失 / ★2 悬空
        ──► axios /api/v1/* ──► server.go 路由（298 条）
        ──► handlers/*.go（106 个 Handler 后缀 + 大量无后缀）
        ──► backend/data|agent 共享函数（28/28 已在库）
        ──► SQLite

scheduler.go ──► ★政策新闻 5min 采集 ──► policy_news 表
             ──► ★CronTask 幂等 seed ──► cron_tasks 表 ──► CronTaskApi.ExecuteTask
```

## 3. 关键状态机（如有）

- **CronTask seed 幂等**：`Start()` 时对每个默认任务类型 `ExistsByTaskType` → 不存在才 `Create`；重复启动不产生重复行，用户手工禁用/删除后不再强制重建（沿用上游 `InitCronTasks` 语义）。
- **政策新闻 ticker**：启动立即跑一次 → 每 5 分钟跑一次；单次失败记日志、不中断 ticker、不 panic 外溢。
- **bridge 双分支**：`isWailsMode()` 为真直调 `window.go.main.App`，否则走 REST；本批新增导出沿用该结构。

## 4. ADR 索引

| ADR | 结论 | 来源 |
|---|---|---|
| ADR-001 不同步上游整文件到 Web | 002 批次事故 | `.workbuddy/memory/MEMORY.md` |
| ADR-002 图表组件只接 script 功能部分 | 011 批次决策 | `.devflow/011-.../sync-analysis.md` |
| ADR-003 桌面 cron 与 Web scheduler 双注册需逐批复核 | 概念资金流向事故 | `.workbuddy/memory/MEMORY.md` |
| ADR-004 Web 端无定制版概念，`isCustomBuild` 恒 false | 007 决策 | `.devflow/010-.../sync-analysis.md` |
| ADR-012 本批 P0 闭环 + 大件登记另批 | 本次 Phase 2a 变体 B | `02a-variants.md` |

## 5. 风险

| 风险 | 等级 | 缓解 |
|---|---|---|
| 补 bridge 导出时路径写错导致 404 | 中 | 逐项与 `server.go` 注册路径交叉核对，AC-4 验证 |
| 政策新闻 ticker 与手动端点并发写库 | 中 | 复用共享 API 既有幂等/去重；ticker 内失败只记日志 |
| CronTask seed 覆盖用户自定义配置 | 中 | `ExistsByTaskType` 幂等，已存在不改写 |
| settings.vue 手工合并破坏 4 处 JS 映射 | 中 | 沿 009/010/011 模式补字段映射，逐处 grep 验证 |
| vite build 触发批量删除保护 | 低 | 临时 outDir + `--emptyOutDir false` |
| 误提交本地自研文件 | 低 | 已先隔离提交；后续全部精确清单 |

## 6. 不在范围

桌面根包与 `wailsjs/` 生成物、`App.vue` 桌面菜单、K线 5 原语与侧边栏重排、`stock.vue` 约 1100 行回迁、飞书应用机器人整块、`ai-config-manager` 自定义 Header、31 端点级三层接线、16 个假 stub 余项、历史数据清理定时、监控类定时 4 项、广场账号区块（Web JWT 会话已覆盖核心诉求）。详见 `alignment-matrix.md` 第 7 节。

## 7. 测试策略

- **静态**：`go build ./backend/... ./internal/... ./web/`、`go vet` 同范围、`go test ./backend/data ./backend/agent/tools`（含本批相关 Case）。
- **前端**：`node node_modules/vite/bin/vite.js build --outDir frontend/tmp-build-012 --emptyOutDir false`。
- **连线核对**：9 个新导出逐个 `grep` 导出数与 REST 路径；`server.go` 路由与 bridge 路径集合差复查；`BitgetFuturesList` 引用非零；`enableContracts` 在设置页出现。
- **AC 覆盖**：8 条 AC 全部映射到测试用例，见 `05-test-report.md`。
- **回归**：`git diff --stat` 核对本批文件清单，确认不含本地自研 19 文件与 `.devflow-kit` 删除。

## 8. 部署与运维

- Web 端更新 = 重新部署，无应用内自更新；新增调度任务随 `web/main.go` 启动生效，无需迁移。
- 无新增外部依赖、无新增环境变量、无数据库 schema 变更。
- 回滚：按 B4→B3→B2→B1 逆序 `git revert`，每批独立可回滚。

## 9. 架构沉淀建议

- 把「三处成对」检查（handler / 路由 / bridge）做成可重复执行的集合差脚本，纳入每批上游同步的验收清单，避免 012 这类断链再次累积。
- 把上游定时任务清单与 Web `scheduler.go` 清单做成对照表，每批同步强制复核。
- 建立「刻意不适用」白名单文件（桌面根包、wailsjs、isCustomBuild 门控），让后续审计自动剔除误报。
