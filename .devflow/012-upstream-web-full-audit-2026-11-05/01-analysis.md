# ANALYSIS: 012-upstream-web-full-audit-2026-11-05

- **Req ID**: `012-upstream-web-full-audit-2026-11-05`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/012-upstream-web-full-audit-2026-11-05/alignment-matrix.md`、`@.devflow/memory/CONTEXT.md`

---

## 用户故事

- **US-1**：作为 dev-web 维护者，我想知道上游 dev 每个功能与每个页面在 Web 端是否落地，以便把「刻意偏离」和「漏同步」分开，不再靠猜。
- **US-2**：作为维护者，我想把本轮上游变更同步进来，且不覆盖 Web 专属的用户隔离、认证与本地自研代码。
- **US-3**：作为维护者，我想让已实现但不可达的能力（端点已就绪却缺 bridge 导出、组件存在却零引用）真正可用。
- **US-4**：作为维护者，我想让缺常写入源的数据表不再空白，且所有改动可回滚、可追溯。

## 验收准则（AC）

### AC-1 · 上游区间完整盘点

- **Given** 本地 `origin/dev` 已 fetch 到 `4dcfd76`，同步前沿为 `d18a0eb`
- **When** 执行 `git log --oneline d18a0eb..origin/dev` 与 `git diff --stat`
- **Then** 产出该区间全部提交清单与文件级变更，并判定哪些属于 Web 构建范围
- **验证方式**: `git log --oneline d18a0eb..origin/dev` + `git diff --stat d18a0eb..origin/dev`

### AC-2 · 全量功能/页面对齐矩阵

- **Given** 上游 80 个组件、19 条路由、56 个菜单项、430 个 App 方法、21 类定时任务
- **When** 生成 `alignment-matrix.md`
- **Then** 每项标注「已对齐 / 等价实现 / 刻意不适用 / 未同步」四态之一，附证据路径与行号，且给出缺口总数与分类数字
- **验证方式**: 人工复核 alignment-matrix.md 第 2~6 节表格 + 四路审计原始结论

### AC-3 · 本轮上游变更同步

- **Given** `4dcfd76` 在 README 头部 badge 区新增 2 行，本地该插入点零偏离
- **When** 同步该改动
- **Then** 本地 README 该段与上游一致，且 Web 专属 Docker 部署段落完整保留
- **验证方式**: `git diff 4dcfd76^ origin/dev -- README.md` 与 `git diff HEAD -- README.md` 比对

### AC-4 · bridge 断链修复

- **Given** `AddConcept` 等 9 个上游能力在 Web 已有 handler 与路由，但 `wails-bridge.js` 零导出
- **When** 补齐 9 个同名导出并指向已注册 REST 端点
- **Then** 9 个函数均存在导出、Web 分支发起真实 HTTP 请求、路径与 `server.go` 注册一致
- **验证方式**: `grep -c 'export .*function <Name>' wails-bridge.js` 逐个 = 1；路径与 server.go 交叉核对

### AC-5 · 悬空路由清理

- **Given** `GetMachineId` / `CheckDeviceBinding` 的 Web 分支请求 `/device/machine-id`、`/device/check-binding`，后端零注册
- **When** 改为桌面专用语义（不再发 HTTP）
- **Then** `wails-bridge.js` 不再包含这两个未注册路径，且不改变桌面分支行为
- **验证方式**: `grep -n 'device/machine-id\|device/check-binding' wails-bridge.js` 无输出

### AC-6 · 前端 4 项小改动

- **Given** 美股合约页签缺失、Polymarket 数据过期、`enableContracts` 无设置入口、关于页无菜单入口
- **When** 分别补 import+页签、5 档数据、表单项与 4 处 JS 映射、一级菜单项
- **Then** `BitgetFuturesList` 有引用、设置页可修改 `enableContracts` 且 `WebLayout` 读取生效、`/about` 有可见入口、Polymarket 数组与上游一致
- **验证方式**: `grep -rn` 逐项 + `vite build` 通过

### AC-7 · 调度器 P0 补齐

- **Given** Web `scheduler.go` 缺政策新闻定时入库与默认 CronTask 种子，`policy_news` 与 `cron_tasks` 新库无常态写入源
- **When** 增加 5 分钟 ticker 与幂等 seed
- **Then** 两个任务在 `Start()` 中注册、`go vet` 与 `go build` 通过、重复启动不产生重复任务
- **验证方式**: `go build ./...`（Web 范围）+ `grep -n` 注册点 + 单测/逻辑复核

### AC-8 · 零回归与可回滚

- **Given** 基线 `go build ./backend/... ./internal/... ./web/` 通过（2026-11-05 11:35 实测）
- **When** 全部改动完成
- **Then** 同范围 build/vet/test 仍全绿，`vite build` 通过，且提交为 B1~B4 精确清单（不含本地自研、不含 .devflow-kit 删除）
- **验证方式**: `05-test-report.md` 记录全部命令与结果；`git show --stat <commit>` 核对清单

## 范围切分

| 层 | 本批 | 013/014 批次 |
|---|---|---|
| 上游同步 | README +2 行 | 无（本轮零功能变更） |
| 前端 | 4 项小改动 | K线 5 原语+侧边栏重排、stock.vue 约 1100 行、飞书应用机器人、ai-config Header |
| Web 接线 | 9 断链 + 2 悬空 + 已有端点的假 stub | 31 端点级三层接线 + 16 假 stub 余项 |
| 调度器 | 政策新闻定时、CronTask 种子 | 历史数据清理（需抽共享函数）、监控类 4 项 |
| 文档 | 对齐矩阵 + 执行记录 + 欠账清单 | — |

## 非功能性需求

- **零回归**：不改动桌面根包、`frontend/wailsjs/`、认证中间件与用户隔离逻辑；所有新增 REST 复用既有 `gin.H{"code":0,...}` 信封与 `AuthRequired` 分组。
- **可回滚**：每批 commit 独立、文件清单精确，禁止 `git add -A`。
- **可追溯**：缺口逐项登记证据（文件:行号），修复后在对齐矩阵回填状态。
- **构建**：Go 侧 `go build`/`go vet` 全绿；前端 `vite build` 通过（沿用绕开批量删除保护的做法）。
- **性能**：新增 ticker 5 分钟一次，复用已有 API，不引入新外部依赖。

## 依赖与假设

- 假设 `origin/dev` 已 fetch（已验证 `d18a0eb..4dcfd76`）。
- 假设 009~011 批次 D 类判定仍成立（第四路审计已逐项复核，仍适用）。
- 假设工作区 12 个本地自研文件已由 `719dbe7` 隔离提交（已验证 `git status` 不再出现）。
- 依赖 `backend/data` / `backend/agent` 共享包中的底层函数已随历史批次落地（第二、三路审计 28/28 命中确认）。
- 环境约束：禁用 `git stash`；远程 git 操作用 `GIT_CONFIG_GLOBAL=/dev/null`；`npm/npx` 损坏，`vite build` 走 `node node_modules/vite/bin/vite.js`。

## 需求完整性检查（SDD 强制 · 融合 spec-kit）

- [x] 所有名词已定义：上游=origin/dev，Web 端=dev-web 分支的 Gin 服务 + Vue 前端，功能块移植=不 merge 不 cherry-pick 的手工同步路线。
- [x] 每个 AC 有 Given/When/Then 与可执行验证方式，共 8 条，覆盖同步、审计、修复、零回归四类。
- [x] 边界明确：桌面专用、生成物、本地自研、大件回迁逐项列出。
- [x] 无 NEEDS CLARIFICATION 遗留项；模式、交付深度、本地改动处置三项已由用户 2026-11-05 明确选择。
- [x] 与 `00-strategy.md` 范围一致，无扩张。
