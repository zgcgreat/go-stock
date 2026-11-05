# 经验教训库

> 由 devflow init 生成；012 批次追加 4 条。

## 012 · 上游 Web 同步审计（2026-11-05）

### L-1 「文件同步到位」≠「能力可达」
28/28 底层 `backend/data|agent` 函数、handler、路由都已在库，却因 `wails-bridge.js` 缺 9 个同名导出，导致整块概念管理与操作计划详情在 Web 端不可达。
**规则**：每批上游同步必须做 `internal/handlers → server.go 路由 → wails-bridge.js 导出` 三处成对的集合差检查，不能只核对「本次区间改动文件」。另有 2 个 bridge Web 分支请求后端零注册的 `/device/*` 路径，被 NoRoute 回退成 HTML 后静默降级。

### L-2 双分支分叉不能用提交数判覆盖
`origin/dev` 独有 67 / `dev-web` 独有 297 提交，但功能块移植不产生共同提交，提交数与覆盖率无关。
**规则**：用符号级集合差（上游 `func (a *App)` 全集 vs bridge 导出 + server.go 路由）+ merge-base 三方比对（`git diff c26304f origin/dev` 与 `git diff c26304f HEAD`）区分「上游新增未同步」「共同祖原有而 Web 主动精简」「Web 刻意偏离」。`git diff --name-status HEAD origin/dev` 中 `D` = 本地独有，不是上游删除；`+` 行是上游侧。

### L-3 补上游默认定时任务前先判断行为变更
上游 `InitCronTasks` 会创建 8 个默认任务，其中复盘/盘前调 AI 会产生额度消耗；Web 照搬会改变既有部署行为。
**规则**：用「表空才 seed」的保守策略（先 `Count()`，非空整体跳过）+ 逐项 `ExistsByName` 幂等，做到新库修好、老库零变化。

### L-4 DevFlow 产物模板校验会拦截 CJK 尖括号
模板检查器把「尖括号内以中文开头」判为未替换占位符。写产物时一律用具体值（如 `frontend/tmp-build-012`），不要在正文中复述占位符本身。

### 与既有记忆合并
「桌面 app.go cron 与 Web scheduler 两套注册」条目（2026-10-10）在 012 批次再次命中：概念资金流已修，但新发现 3 个 P0（默认 CronTask 种子 / 政策新闻定时入库 / 历史数据清理）。每批同步验收清单应固化「上游 21 类 vs Web scheduler 清单」对照。
