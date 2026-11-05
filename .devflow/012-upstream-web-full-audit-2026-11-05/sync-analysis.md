# 012 上游同步 + 全量对齐审计（d18a0eb..4dcfd76，2026-11-05）

上游区间：`d18a0eb..origin/dev(4dcfd76)`，共 **1 个提交**。
执行前基线：`dev-web == 011 同步完成态`（`5afa23c`）+ 技能广场 Web 化改造链。
**本批特殊性**：上游本轮只有 README 推广位 2 行、功能零变更；用户额外要求「逐一对比每一个功能、每一个页面，是否存在没有同步到的」，故本批 = **上游同步 + 全仓覆盖审计 + P0 缺口闭环 + 大件欠账登记**。完整矩阵见 `alignment-matrix.md`。

## 上游 1 提交清单

| 提交 | 内容 | 规模 |
|------|------|------|
| 4dcfd76 | docs: README 前排新增 TRAE AI 编程工具邀请推广位 | `README.md` +2 行 |

`git log d18a0eb..origin/dev` 仅此 1 个；无新增 App 方法、无新增端点、无新增组件、无 schema 变更。因此审计发现的全部差异均为 **001~011 批次的历史累计欠账**，不是本轮引入。

## 全量审计结论（四路并行只读）

| 维度 | 上游 | Web | 未同步 |
|---|---|---|---|
| 前端路由 | 19 | 28（含 10 Web 独享） | 0 |
| 前端菜单功能项 | 56 | 20 一级 Tab + 内嵌页签 | 1（关于入口） |
| 前端组件 | 80 | 93（79 同名 + 13 Web 独享） | 1（BitgetFuturesList 零引用） |
| 前端关键功能点 | 30 组 | — | 7 组 |
| 后端 App 方法 | 430（406 导出） | bridge 369 导出 / 精确覆盖 349 | 31 端点级 + 9 断链 + 2 部分覆盖 |
| Web 接线健康 | — | 2 悬空路由 + 16 业务型假 stub | 18 处 |
| 定时任务 | 21 类 | 11 项 | 3 个 P0 + 6 个 P1 |
| AI 工具注册表 / 迁移 | 165 工具 / 206 组 | 185 / 227（多出为本地自研） | 0 |
| 历史欠账 | — | K线 5 原语 0/5 已修 | 2 组 |

**根因判定**：不是「上游文件没同步」——限定目录内上游 A 类文件 0 个，28/28 底层 `backend/data|agent` 函数已在库，`kline/` 21 文件与三面板字节级一致。缺的是 **Web 三层接线（handler → 路由 → bridge 导出）** 与 **调度器注册**；另有 3 个大文件被 Web 主动精简。因「功能块移植」按面板整块推进，零散数据 API 与注册点从未被单列登记。

## 处理分层

### A. 直接同步（本地零偏离，1 文件）

- `README.md`：在第 6 行 badge 块后插入上游 TRAE 引用行 + 空行；本地该插入点零偏离，Web 专属 Docker 部署段落（第 379 行起）保留。

### B. Web 接线层修复（P0，1 文件）

`frontend/src/services/wails-bridge.js`：

1. **补 9 个同名导出**（后端 handler 与路由早已就绪，此前前端不可达）：
   `GetConceptList` `AddConcept` `UpdateConcept` `RemoveConcept` `AddStockConcept` `RemoveStockConcept` `GetAllStockConcepts` `GetStockConceptsByStockCode` `GetDailyOperationPlanByID`。路径逐一对照 `server.go:358-368` 与 `:373`；写操作继承 `conceptAdmin` 的 `AdminRequired`。`AddConcept` 兼容字符串/对象两种调用形态，`RemoveStockConcept` 用 axios DELETE 的 `data` 传 body。
2. **清 2 个悬空路由**：`GetMachineId` / `CheckDeviceBinding` 的 Web 分支原请求 `/device/machine-id` `/device/check-binding`（后端零注册，会落到 NoRoute 回退 HTML 静默降级）。改为桌面授权专用 no-op，桌面分支不变。

### C. 前端小改动（4 项，3 文件）

1. `market.vue`：补 `BitgetFuturesList` import + 「美股合约」页签（Web 无 `isCustomBuild` 概念，按 007 决策不加门控）。
2. `market.vue`：`polymarketMarkets` 由 2 条过期的 2026-09 数据替换为上游 6 条（10 月决议 5 档 + NVIDIA 1 档）。
3. `settings.vue`：补「合约行情」`enableContracts` 开关 + 初值/回读/提交/导入 4 处映射。后端 `UpdateConfig` 与 `UpdateConfigByUserID` 两处 `enable_contracts` 映射已存在，`WebLayout.vue` 早已读取该配置 —— 属于「链路齐、只缺设置入口」的断链。
4. `WebLayout.vue`：`mainTabs` 补「关于」入口（`/about` 路由早已存在但需手输 URL），导入 `InformationCircleOutline`。

### D. 后端调度器补齐（P0 2 项，1 文件）

`internal/webserver/scheduler.go`：

1. `runPolicyNewsTask`：启动立即一次 + 5 分钟 ticker 调 `GetAllDeptPolicyNews(100)`（内部按 URL 去重入库 + 5 分钟缓存）。修复 `policy_news` 表无常态写入源导致的「表 0 行 / UI 空白」，与概念资金流向历史事故同型。
2. `seedDefaultCronTasks`：仿上游 `app.go:3988-4095` 补 8 个默认任务（异动保存 1 / 每日复盘 1 / 盘前策略 1 / 推荐回测 3·5·10·20·30 日 5 个）。
   **保守策略**：先查 `cron_tasks` 表行数，非空（既有部署）整体跳过，仅新库首次启动创建；按 `ExistsByName` 逐项幂等。避免对现有部署突然新增 AI 调用类任务。上游 `catchUpRecommendBacktest` 启动补跑未移植，登记 013。

### E. 刻意不适用 / 跳过（沿用 009~011 D 类判定）

- 桌面根包 `app.go` `main.go` `app_okx*.go` `update_helper_*`、`frontend/wailsjs/` 生成物、`App.vue` 桌面菜单 / RestartApp / isCustomBuild 门控 —— 第四路审计逐项复核，仍适用，本轮上游零变动。
- 24 个 Go 未导出方法、8 个桌面专用方法（飞书机器人启停 / Skill 文件级 CRUD / VacuumDatabase）、广场账号区块（Web JWT 会话已覆盖）、赞助码 VIP（`!isWebMode`）。
- 本地自研 12 个 `tool_*.go` + `daily_review_tool.go`：**非上游文件、非缺口**，按用户选择先独立提交 `719dbe7`。

### F. 欠账登记（另开批次）

**013 · 端点级接线**：31 个端点级缺口 + 2 个部分覆盖 + 16 个业务型假 stub。底层函数 28/28 已在库，统一按三层模板补：
`internal/handlers/<域>_handler.go` → `server.go` 路由 → `wails-bridge.js` 导出。
分组：财联社 5 / 行业板块 4 / TDX 6 / 最新复盘·盘前 2 / 币安 2 / 概念资金流 2 / 期货·龙虎·融资 3 / 知识库图谱 4 / Agent 反馈 2 / 回测·画像 2。

**014 · 大文件功能回迁**：K线 5 原语 + 11 指标开关 + 侧边栏重排（上游差异 2030+/508- 行，**禁止整取**）、`stock.vue` 约 1100 行（需先确认 Web 后端 TDX 接口）、`settings.vue` 飞书应用机器人整块、`ai-config-manager` 自定义 Header、历史数据清理定时（需把 `cleanHistoricalData()` 从桌面根包下沉）、监控类定时 4 项。

完整逐项清单、证据与前置条件见 `alignment-matrix.md` 第 7 节。

## 提交拆分计划（沿 009~011 惯例，精确清单）

| 提交 | 内容 |
|---|---|
| 前置 `719dbe7` | 本地自研 12 工具 + 注册表接线（用户选择先隔离，已完成） |
| B1 | `README.md`（上游 4dcfd76 同步） |
| B2 | `frontend/src/services/wails-bridge.js`（9 导出 + 2 悬空清理） |
| B3 | `market.vue` / `settings.vue` / `WebLayout.vue`（4 项前端） |
| B4 | `internal/webserver/scheduler.go`（政策新闻 + 默认种子） |
| docs | `.devflow/012-*/` 全部流程产物 + 项目记忆更新 |

**不使用 `git add -A`**；明确排除 3 个 `.devflow-kit/*/sync-analysis.md` 历史删除与 `frontend/tmp-build-012/` 验证产物。

## 验证基线

| 命令 | 结果 |
|---|---|
| 基线 `go build ./backend/... ./internal/... ./web/`（11:35） | ✅ exit 0 |
| 改动后 `go build` 同范围 | ✅ exit 0 |
| `go vet` 同范围 | ✅ exit 0 |
| `gofmt -l internal/webserver/scheduler.go` | ✅ 空 |
| `go test ./backend/data ./backend/agent/tools ./internal/... ./web/` | 见 `05-test-report.md` |
| `node node_modules/vite/bin/vite.js build --outDir tmp-build-012 --emptyOutDir false` | ✅ built in 5m21s（仅既有 chunk size 警告） |
| 9 个新导出 grep / 2 个悬空路径 grep / 路由集合差 | ✅ 9/9、0、全成对 |
| `git diff --stat` 本批源码 | 6 文件 / +241 行 |

## ⚠️ 行为变更提示（部署前必读）

1. **新库**首次启动会自动创建 8 个默认定时任务，其中「每日复盘」「盘前策略」会调用 AI 配置，可能产生额度消耗。既有库（`cron_tasks` 非空）整体跳过，零变化。不希望启用可在定时任务页禁用/删除。
2. `policy_news` 表开始 5 分钟常态写入（此前无写入源，UI 空白），属预期修复。
3. UI 新增「美股合约」页签、「关于」入口与「合约行情」设置开关。
4. 未做浏览器实机截图验证（沿用 009~011 基线），如需实机 UAT 另开一轮。

## 同步后状态

- 同步前沿：`4dcfd76`
- 本轮上游功能变更：0（仅文档）
- 历史累计缺口：已闭环 10 项 P0，登记 013/014 批次共 60+ 项，全部附精确清单与证据
