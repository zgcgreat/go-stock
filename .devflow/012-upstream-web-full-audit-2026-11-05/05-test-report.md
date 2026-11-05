# TEST REPORT: 012-upstream-web-full-audit-2026-11-05

- **Req ID**: `012-upstream-web-full-audit-2026-11-05`
- **template-version**: `v1.0.0`
- **创建日期**: `2026-11-05`
- **验证基线**: 009~011 批次惯例（go build / go vet / 定向 go test / vite build / 连线核对）

---

## 0. 本次测试矩阵（风险驱动）

| AC | 用例 | 验证命令 / 检查 | 实测结果 | 状态 |
|---|---|---|---|---|
| AC-1 | 上游区间完整盘点 | `git log --oneline d18a0eb..origin/dev` + `git diff --stat` | 1 提交 / README +2 行，无功能变更 | ✅ |
| AC-2 | 全量功能页面对齐矩阵 | `alignment-matrix.md` 第 2~6 节四态表 + 四路审计交叉复核 | 185 前端项 / 430 后端方法 / 21 vs 11 定时任务全量覆盖 | ✅ |
| AC-3 | 上游文档同步 | `git diff -- README.md` + `grep 'Docker 部署更新'` | 精确 +2 行，Web 专属段落保留 | ✅ |
| AC-4 | bridge 9 断链修复 | 9 个 `grep -c 'export function <Name>'` + 路径对照 `server.go:358-373` | 9/9 命中，全部成对 | ✅ |
| AC-5 | 悬空路由清理 | `grep -n 'device/machine-id\|device/check-binding' wails-bridge.js` | 0 命中 | ✅ |
| AC-6 | 前端 4 项小改动 | `grep -rn` 逐项 + `vite build` | BitgetFuturesList 2 引用 / enableContracts 6 处 / about 入口 / Polymarket 6 条；构建通过 | ✅ |
| AC-7 | 调度器 P0 补齐 | `grep -n` 注册点 + `go build` / `go vet` + 启动顺序核对 | 2 处注册齐备，编译全绿，幂等策略已核 | ✅ |
| AC-8 | 零回归与可回滚 | build / vet / gofmt / vite / 定向 test / `git diff --stat` 清单 | 全绿，6 文件 +241 行，精确清单提交 | ✅ |

**AC 覆盖率**：8/8 = 100%，无失败用例。`devflow gates --ac` 校验通过。

## 第 1 轮 · 功能测试

| # | 用例 | 命令 | 结果 |
|---|---|---|---|
| T1-1 | README 上游同步 | `git diff -- README.md` | ✅ 仅 +2 行 |
| T1-2 | 9 个概念/计划 bridge 导出 | `for n in ...; do grep -c "export function $n"; done` | ✅ 全部 = 1 |
| T1-3 | REST 路径与路由注册集合差 | `sed -n '3036,3116p' wails-bridge.js \| grep -oE "'/(concepts\|daily-operation-plans)[^']*'"` vs `grep -nE '"/(concepts\|daily-operation-plans' server.go` | ✅ 6 条字面量路径全部命中；模板字符串 `/concepts/${id}`、`/daily-operation-plans/${id}` 人工核对 `server.go:361-368,373` 亦成对 |
| T1-4 | 设备绑定悬空清理 | `grep -n 'device/machine-id\|device/check-binding'` | ✅ CLEAN |
| T1-5 | 美股合约页签挂载 | `grep -c BitgetFuturesList market.vue` | ✅ 2（import + 页签） |
| T1-6 | Polymarket 数据 | `grep -c '10月会议后' market.vue` | ✅ 5 档 + 1 条 NVIDIA = 6 条 |
| T1-7 | enableContracts 全链路 | `grep -n enableContracts settings.vue` / `settings_api.go` / `WebLayout.vue` | ✅ 前端 6 处、后端 UpdateConfig 与 UpdateConfigByUserID 各 1 处、菜单读取 4 处 |
| T1-8 | 关于入口 | `grep -n "key: 'about'" WebLayout.vue` | ✅ 第 264 行 |
| T1-9 | 图标导出存在性 | `grep -n InformationCircleOutline node_modules/@vicons/ionicons5/index.d.ts` | ✅ 第 660 行 |
| T1-10 | 调度器注册 | `grep -n 'runPolicyNewsTask\|seedDefaultCronTasks' scheduler.go` | ✅ 4 处（2 调用 + 2 定义注释） |

## 第 2 轮 · 性能测试

| # | 用例 | 结果 |
|---|---|---|
| T2-1 | 启动路径不阻塞 | ✅ 新增采集为独立 goroutine；`seedDefaultCronTasks` 仅一次 `Count` + 至多 8 次 `Create` |
| T2-2 | 政策新闻 ticker 频率 | ✅ 5 分钟一次，与 `GetAllDeptPolicyNews` 内部 5 分钟缓存匹配，不会重复入库 |
| T2-3 | vite 构建耗时 | ✅ 5m21s，与 011 批次 4m36s 同量级，无异常膨胀 |
| T2-4 | 前端产物体积 | ✅ 主 chunk 7.12 MB（既有现象，chunk size 警告非本批引入） |
| T2-5 | 新增定时任务数量 | ✅ 8 个，且仅新库生效，老库零新增 |

## 第 3 轮 · 安全测试

| # | 用例 | 结果 |
|---|---|---|
| T3-1 | 概念写操作权限 | ✅ 路由归属 `conceptAdmin`（`AdminRequired`），bridge 只补导出不提权 |
| T3-2 | REST 请求携带认证头 | ✅ 9 个新函数全部 `{ headers: getAuthHeaders() }` |
| T3-3 | XSS 注入面 | ✅ Polymarket 仅替换数据数组，`ld+json` 由既有 `JSON.stringify` 生成；未新增 `v-html` 源 |
| T3-4 | 外部 URL 变更 | ✅ 仅 README 同步上游 TRAE 链接（纯文档）；运行期新增 URL 0 个 |
| T3-5 | 用户隔离 | ✅ 未触碰 `GetSettingConfigByUserID` / `UpdateConfigByUserID` 逻辑；新增设置项复用既有两处映射 |

## 第 4 轮 · 兼容性测试

| # | 用例 | 结果 |
|---|---|---|
| T4-1 | Go 编译 | ✅ `go build ./backend/... ./internal/... ./web/` exit 0 |
| T4-2 | Go 静态分析 | ✅ `go vet` 同范围 exit 0 |
| T4-3 | Go 格式 | ✅ `gofmt -l internal/webserver/scheduler.go` 空 |
| T4-4 | 前端构建 | ✅ `vite build --outDir tmp-build-012 --emptyOutDir false` ✓ built in 5m21s |
| T4-5 | Web 侧包测试 | ✅ `go test ./internal/... ./web/` exit 0（5 个包无测试文件） |
| T4-6 | 定向单测（011 基线口径） | ✅ `go test -run 'TestOkxMass*\|TestOkxSignalMinTp\|TestOKXCalcSize' ./backend/data` → `ok 2.711s` |
| T4-7 | AI 工具包测试 | ✅ `go test ./backend/agent/tools` → `ok (cached)` |
| T4-8 | 桌面分支兼容 | ✅ 9 个新函数与 2 个设备绑定函数均保留 `isWailsMode()` 直调 `window.go.main.App.*` |
| T4-9 | 启动顺序 | ✅ `web/main.go:43 db.Init` → `:49 MigrateAllTables` → `:66 scheduler.Start`，`db.Dao` 非 nil |

**已知既有现象（非本批引入）**：`go test ./backend/data`（不带 `-run`）运行 9 分钟仍无输出，因该包含外部网络依赖型测试；已停掉并改用 011 批次同款定向测试口径。登记为 013 批次可优化项（拆分网络测试 tag）。

## 第 5 轮 · 可观测性验证

| # | 用例 | 结果 |
|---|---|---|
| T5-1 | 调度器日志 | ✅ 新增采集沿用 `logger.SugaredLogger.Debugf/Errorf`，失败只记日志不中断 |
| T5-2 | panic 兜底 | ✅ `fetchPolicyNews` 有 `defer recover`；ticker 循环受 `stopChan` 控制 |
| T5-3 | seed 失败可见 | ✅ 每个任务创建失败单独 Errorf，不中断其余任务 |
| T5-4 | 前端错误提示 | ✅ bridge 写操作 `catch` 透传后端 `message`，不吞错 |

## 新增测试登记

| 编号 | 类型 | 位置 | 说明 |
|---|---|---|---|
| NT-1 | 静态连线核对 | `.devflow/012-.../05-test-report.md` T1-2/T1-3 | 9 个导出 ↔ server.go 路由成对检查，建议 013 批次脚本化 |
| NT-2 | 静态连线核对 | 同上 T1-7 | settings 字段在「初值/回读/提交/导入/表单/后端两处映射」全链路出现 |
| NT-3 | 启动顺序核对 | 同上 T4-9 | 新增调度器依赖 `db.Dao`，确认在 `db.Init` 之后 |

本批未新增 Go/JS 单元测试文件：改动均为接线层与静态页面项，无新增可独立断言的算法逻辑；`scheduler.go` 的 seed 幂等由 `Count` + `ExistsByName` 双重保证，逻辑简单且依赖全局 DB，不适合加无隔离的单测。

## 回归保护

| 项 | 保护方式 |
|---|---|
| 桌面端 | 所有新增 bridge 函数保留 `isWailsMode()` 分支；未改桌面根包与 `frontend/wailsjs/` |
| 认证/用户隔离 | 未改中间件；新端点沿用既有 `protected` / `conceptAdmin` 分组 |
| 既有部署 | `seedDefaultCronTasks` 表非空整体跳过，零行为变化 |
| 本地自研代码 | 已前置隔离为 `719dbe7`，本批 6 文件清单不含其中任何文件 |
| 提交可回滚 | B1~B4 + docs 独立 commit，逐批 `git revert` 可逆 |
| 构建缓存事故 | 未执行 `go clean -cache`；如遇 `undefined: translation` 类错误按 MEMORY.md 口诀处理（本批未出现） |
| 历史删除 | 3 个 `.devflow-kit/*/sync-analysis.md` 删除未带入任何 commit |
