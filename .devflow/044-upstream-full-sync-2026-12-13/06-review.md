# REVIEW: 044-upstream-full-sync

- **Req ID**: `044-upstream-full-sync-2026-12-13`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/044-upstream-full-sync-2026-12-13/05-test-report.md`

---

## 审查范围与方法

按 L-79（高风险批次合并前强制双路独立审查），并行跑两个只读 subagent：
- **Blind Hunter（隔离回归面）**：审 5 条隔离不变量 + 4 个新建桥接文件 + 平铺/子包 stock_data_api。
- **Edge Case Hunter（合并正确性面）**：审删除文件安全性、桩函数、去重误删、"仅代码落地"能力。

两路均给 file:line 证据，收敛去重后逐条核实。

## Blind Hunter 发现

- **结论：未发现隔离回归（严重度：无）**。
- 5 条不变量全部成立：ApplyUserFilter 唯一助手（working 89 处引用）；ResolvePromptTemplateForUser 私有优先→共享回落（prompt_template_api.go:256）；agent 工具层 agentUserID(ctx)+缓存键含 uid+私有读 TTL=0（data_tools_wrapper.go:206,218）；loadUserProfileFor(req.UserID)（agent_api.go:337）+ LTM 按 Metadata["user"]（ltm_retention.go:71）；Follow/UnFollow/GetFollowList 带 userID（平铺 stock_data_api.go:513,572,799 + 子包 stock/stock_data_api.go:308,436,580）。
- 桥接文件均无回归：user_filter_bridge.go:14-20 转发唯一入口；tools/alias_044.go 桥到 stock.StockDataApi（私有读经 stockdata.ApplyUserFilter）；stock/alias_044.go 纯类型别名；tdx_unusual_stats.go 新增为公开市场数据结构无 userID 维度。
- **留意项（非缺陷）**：llm 链（openai_tools.go:837 / tool_agent_extra.go:224 等）无 userID 注入，但该链 `NewDeepSeekOpenAi` 无 userID 参数、uid 恒 0=桌面语义；Web 多用户走保留注入的 flat 版（openai_tools.go:953）；日后 llm 链接入 userID 需补回。

## Edge Case Hunter 发现

收敛去重后 4 项，逐条核实：

| # | 发现 | 核实结论 | 处理 |
|---|------|---------|------|
| 1 | TDX 看板 App 方法删除致 undefined | **非本批回归**：HEAD 从未有 `func (a *App) GetTdxUnusual*`（git grep HEAD 空）；Web 端 TDX 走 handlers（upstream041_handler.go + server.go:237-240 `/tdx/unusual/*`），bridge Web 分支正常；Wails 分支本就是 HEAD 既有未实现状态。桌面 D 层，不在 Web 目标内 | 接受（D 层跳过） |
| 2 | `promptTemplateTypeUser` 值错误导致用户模板归因恒 0 | **真实缺陷（Major）**：template_backfill.go 写成"用户自定义Prompt"，正确为"模型用户Prompt"（origin/dev:template_backtest.go:114），致 matchUserPromptTemplateID 恒 0、回填失效 | ✅ 已修为"模型用户Prompt"，build 绿 |
| 3 | AbortSummaryStockNewsByEvent 缺失致中断失效 + summarySession 互冲 | **非本批回归**：bridge 中该 export 在 HEAD 已存在（HEAD wails-bridge.js:4114-4117 与原样一致），app.go 的 AbortSummaryStockNews() 也在 HEAD 存在；Web 模式走 API 路径，Wails 未实现为既有状态。summarySession 单实例为 dev-web 既有实现 | 接受（既有状态，非 044 引入） |
| 4 | safeTruncateString 字节截断致中文乱码 | **真实缺陷（Minor）**：browser_fetch_tool.go:238 用 `s[:n]`，中文边界可能乱码 | ✅ 已改为 rune-safe（`[]rune`），build 绿 |

- 删除安全性确认：10 个 data_tools_*.go（工具清单与上游零差异）、10 个 models_*.go（类型零差异）、data 下 *_models.go（符号有替代）、stock_bridge/tdx_bridge/binance_bridge（函数已并入）、localapi/compact（落地正常）— 均无用户可见功能丢失。

## Acceptance Auditor 核验

- AC-1~AC-7：全部有验证映射（AC 覆盖 7/7 = 100%）。
- AC-3（隔离不回退）：Blind Hunter 独立确认 5 不变量成立 + 测试全绿。
- AC-5（桌面零改动/生成物零改）：wailsjs diff=0，桌面 service 文件=0，app.go 单体保留。
- AC-7（需求变更留痕）：00-strategy「需求变更」章节 + 本文件 + 08-archive 三处记录。

## 严重度汇总与决策

| 严重度 | 数量 | 处理 |
|--------|------|------|
| Critical | 0 | — |
| Major | 1（#2 模板类型常量） | 已修复，build 绿 |
| Minor | 1（#4 截断乱码） | 已修复，build 绿 |
| 非缺陷（既有/D层） | 2（#1 TDX、#3 Abort） | 接受并记录 |
| 留意项 | 1（llm 链 userID） | 登记 v2，当前非缺陷 |

## 结论与 G7 建议

- 双路审查共收敛 4 项，2 项真实缺陷已修复并回归编译/隔离测试，2 项为既有/D 层状态非 044 引入。
- **未发现项**（与"没审到"区分）：Critical=0；隔离链路对称（5 不变量 + 4 桥接全核）；桌面回落精确（wailsjs 零 diff）；删除面 30+ 文件逐一确认无用户可见功能丢失。
- G7 建议：通过。灰度分两级——① 编译/隔离测试已过（本批内完成）；② 生产 dist 重建 + 实机登录冒烟建议由用户在 Phase 7 决定（本批前端改动以冲突合并为主，UI 功能落地但需浏览器实测）。local REST+MCP / compact 运行时接入登记 v2。
