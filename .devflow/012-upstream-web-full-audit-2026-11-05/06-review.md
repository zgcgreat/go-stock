# REVIEW: 012-upstream-web-full-audit-2026-11-05 — 三层对抗审查

- **Req ID**: `012-upstream-web-full-audit-2026-11-05`
- **template-version**: `v1.0.0`
- **创建日期**: `2026-11-05`

---

## 审查范围与方法

| 线 | 方法 | 覆盖 |
|---|---|---|
| Blind Hunter | 不看设计文档，只按「新增代码可能怎么坏」逐行审 diff | 6 个改动文件、+241 行 |
| Edge Case Hunter | 边界/空值/权限/启动顺序/兼容形态 | 新增 9 个 bridge 函数、2 个调度器函数、4 处表单映射 |
| Acceptance Auditor | 逐条对照 `01-analysis.md` 的 8 个 AC + 用户三项选择 | 8/8 |

证据来源：`git diff`、`go build`、`go vet`、`gofmt -l`、`vite build`、路径交叉核对、`web/main.go` 启动顺序、`settings_api.go` 映射 grep、`@vicons/ionicons5/index.d.ts` 图标导出。

## Blind Hunter 发现

| # | 发现 | 严重度 | 处置 |
|---|---|---|---|
| B-1 | `seedDefaultCronTasks()` 直接访问 `db.Dao`，若调度器早于 `db.Init()` 启动会 nil panic | 高（假设） | **已排除**：`web/main.go:43` `db.Init()` → `:49 MigrateAllTables()` → `:66 scheduler.Start()`，顺序安全；且 `Count().Error` 有错误分支 |
| B-2 | `RemoveStockConcept` 用 axios `delete(url, {data: body})`，若 axios 版本不支持 DELETE body 会静默丢参 | 中 | **已排除**：handler 用 `c.ShouldBindJSON`；axios `client.delete` 第二参 config 支持 `data`，为项目既有惯例（`ClearSignalTradeRecords` 用 `params` 同族） |
| B-3 | `AddConcept` 若前端传 `undefined`，Web 分支发 `{name: undefined, sort: 0}` → handler 400 | 低 | 已有 `.catch` 返回后端 message；桌面分支不受影响；不阻断 |
| B-4 | 新增 `InformationCircleOutline` 若图标包无此导出，运行时 `h(undefined)` 报错 | 中 | **已排除**：`@vicons/ionicons5/index.d.ts:660` 与 `es/InformationCircleOutline.js` 均存在；`vite build` 通过 |
| B-5 | `runPolicyNewsTask` 启动立即抓取全部部委政策新闻（并发上限 10），启动阶段可能日志噪音/外部超时 | 低 | 独立 goroutine、recover 兜底、`stopChan` 可停止；上游桌面端是「启动 1 分钟后先抓一次」，本批改为立即一次与既有 ticker 模式一致。登记为可优化项 |
| B-6 | `git diff --stat` 中出现 3 个 `.devflow-kit/*/sync-analysis.md` 删除 | 中 | **非本批改动**（会话开始前已存在）；分层提交使用精确清单，明确排除，不带入任何 commit |

## Edge Case Hunter 发现

| # | 边界 | 结论 |
|---|---|---|
| E-1 | 历史配置无 `enableContracts` 字段 | 回读/导入两处均用 `typeof === 'boolean'` 保护，保留初值 `true`（与后端 `default:true`、`WebLayout` 默认显示一致），不会把菜单误关 |
| E-2 | `cron_tasks` 表已有任意任务（老库） | `seedDefaultCronTasks` 整体跳过，零行为变化；不会突然新增 AI 额度消耗任务 |
| E-3 | `cron_tasks` 表空但部分同名任务残留（异常态） | 逐项 `ExistsByName` 幂等，不重复创建 |
| E-4 | `GetMachineId` / `CheckDeviceBinding` Web 返回空值 | 与修复前「NoRoute → HTML → `res.data?.data` 恒 undefined → 空值」的实际结果一致，无回归；桌面分支原样保留 |
| E-5 | 概念写操作由非管理员调用 | 路由归属 `conceptAdmin`（`AdminRequired`），与修复前后端权限设计一致；bridge 只补导出，不提权 |
| E-6 | 6 位秒级 cron 表达式在 `cron.New(cron.WithSeconds())` 下 | 8 个表达式均为 6 位，`0 0 18 * * 1-5` 等语法有效；`go build`/`go vet` 通过，运行时 `AddFunc` 有错误日志 |
| E-7 | `polymarketMarkets` 从 2 条变 6 条 | `v-for` 按 `marketSlug` 作 key，6 条 slug 互不重复；`n-grid :cols="2"` 自动换行，无布局溢出风险 |

## Acceptance Auditor 核验

| AC | 核验结果 |
|---|---|
| AC-1 上游区间完整盘点 | ✅ `git log d18a0eb..origin/dev` = 1 提交，`git diff --stat` = README +2 |
| AC-2 全量对齐矩阵 | ✅ `alignment-matrix.md` 8 节，四态标注，逐项证据；185 前端项 / 430 后端方法 / 21 vs 11 定时任务清单 |
| AC-3 本轮上游变更同步 | ✅ README 精确 +2 行，Docker 部署段落保留 |
| AC-4 bridge 断链修复 | ✅ 9/9 导出命中，路径与 `server.go:358-373` 一致 |
| AC-5 悬空路由清理 | ✅ `device/machine-id`、`device/check-binding` 全仓 0 命中 |
| AC-6 前端 4 项 | ✅ `BitgetFuturesList` 2 处引用、settings 6 处 `enableContracts`、`key:'about'` 存在、Polymarket 6 条 |
| AC-7 调度器 P0 | ✅ `runPolicyNewsTask` + `seedDefaultCronTasks` 已注册；`go build`/`vet` 通过；幂等策略已核 |
| AC-8 零回归与可回滚 | ✅ build/vet/gofmt/vite 全绿；6 文件精确清单；B1~B4 独立 commit |

用户三项选择复核：Strict ✅｜审计+修复+分层提交 ✅｜本地自研先隔离提交（`719dbe7`）✅。

## 严重度汇总与决策

| 级别 | 数量 | 内容 |
|---|---|---|
| Critical | 0 | — |
| High | 0 | — |
| Medium | 2 | ① 未做浏览器/Playwright 实机验证；② 013 批次仍有 31 端点级接线与 5 原语欠账（已完整登记，非本批回归） |
| Low | 3 | B-3 / B-5 / 历史 `.devflow-kit` 删除未清理 |

决策：Medium ①接受（本批改动集中在接线层与后台调度，UI 仅 3 个静态入口，沿用 009~011 验证基线；如维护者要求实机截图，另开一轮启动服务验证）；Medium ②为已登记的后续批次，不影响本批交付完整性。无 Critical/High，无需返工。

## 结论与 G7 建议

**G7 通过**。本批所有改动均为增量接线与数据补齐，未改认证/用户隔离/桌面根包/生成物；验证命令全绿；8 条 AC 全部满足；提交清单精确可回滚。建议进入 Phase 7 Canary（本仓库为自托管单机部署，Canary 以「本地构建产物 + 分层可回滚提交」形式落地，不做生产灰度）。
