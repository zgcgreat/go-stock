# STRATEGY: 017-upstream-web-sync-2026-11-13 — YC六问战略评估

- **Req ID**: `017-upstream-web-sync-2026-11-13`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/017-upstream-web-sync-2026-11-13/01-analysis.md`（下游）
- **创建日期**: `2026-11-13`
- **状态**: `已确认`

---

<!-- 必填段落清单
1. YC 六问逐项回答
2. 回答汇总
3. G0 门控自检
4. 范围与边界
5. Surface Budget 设置（可选）
-->

## YC 六问逐项回答

- **Q1 痛点有多痛？** — [A] 致命 / [B] 很痛 / [C] 一般 / [D] 不痛 → **B（很痛）**。上游 `origin/dev` 从 `4dcfd76` 前进到 `dbdf8e7`（5 提交 / 35 文件 / +4517−196），Web 分支 `dev-web` **一个都没同步**。已实测：新增的 `mass_zone_scanner.go`、`mass_backtest.go`、`MassZoneScanPanel.vue`、`MassBacktestPanel.vue`、`useEdgeTriggerDrag.ts` 全仓零命中，6 个新 API 在 data / handler / route / bridge **四层全缺**。不做的代价：MASS 预警扫描与策略回测整块功能在 Web 端完全不可达，且上游已修复的 K 线分页边界 bug 在 Web 仍在；更严重的是 Web 侧 `StockLightweightKlineChart.vue:3524/3529` 调用了 `kline/time.ts` 未定义且未 import 的 `formatYmdCompactShanghai` / `formatYmdHmsCompactShanghai`，「加载更早历史」当前会抛 ReferenceError。
- **Q2 现有方案有哪些？** — [A] 整分支 merge / [B] 逐文件 cherry-pick / [C] 功能块移植 / [D] 不处理 → **C（功能块移植）**。`dev-web` 与 `origin/dev` 双分支深度分叉（上游独有 67 提交 / Web 独有 333 提交），merge 会冲掉 Web 的用户隔离（014）、扫描结果回放（016）、市场快讯两代组件叠加（012b）；逐文件 cherry-pick 会带入桌面根包与 `frontend/wailsjs/` 生成物（项目宪法级禁令）。既有范式是「组件级两代分叉处理」+「三层接线模板」，本批沿用。
- **Q3 你的独特优势是什么？** — 本仓已有 009~016 共 8 个批次的移植经验与 `.devflow/012-.../alignment-matrix.md` 全量对齐基线；`.workbuddy/memory/MEMORY.md` 沉淀了四条不可违背的检查纪律（能力可达集合差 / 三方比对 / 端到端 userID / 守卫负向验证）。本批把「逐一对比每一个功能、每一个页面」做成**机器可复核的四类集合差 + 三态清单**，而不是靠文件名相似度判断。
- **Q4 怎么获客？** — 内部工程任务，不适用外部获客。用户入口即本仓 Web 端（`internal/webserver/server.go` 路由 + `frontend/dist`）。「获客成本」等价于接入成本：每新增一个端点需 handler→route→bridge 三层同步，任一环缺失即能力不可达。
- **Q5 怎么赚钱？** — 不适用商业模式。价值度量是「Web 端可达功能数」与「回归缺陷数」：本批目标把 5 个新提交的 93 个符号从「已同步 1 / 部分 28 / 未同步 56」推进到可验收，且**不引入新回归**。
- **Q6 2倍速验证** — 若资源翻倍，最快路径是「四路并行只读审计 → 汇总三态矩阵 → 按 Wave 并行接线」。已执行：4 个独立审计面（前端页面/路由/组件、后端四类集合差、定时任务/数据层、5 提交逐符号）并行产出 `audit-A/B/C/D-*.md`，主会话对关键结论做二次 grep 实测复核（见 01-analysis.md「需求完整性检查」），再进入实施。

## 回答汇总

```
1. 痛点：上游 5 提交零同步，MASS 整块不可达；Web 自身还有 formatYmd 悬空引用导致「加载更早历史」坏掉
2. 现有方案：merge / cherry-pick 均不可行，沿用功能块移植 + 三层接线模板
3. 独特优势：8 个批次经验 + 012 对齐基线 + 四条检查纪律 + 本批四类集合差机器复核
4. 获客：内部工程，入口是 server.go 路由与 frontend/dist，成本即三层接线完整度
5. 赚钱：不适用；度量=Web 可达功能数↑ + 回归缺陷数=0
6. 2倍速：四路并行审计已完成，按 Wave 并行接线
```

## G0 门控自检

- **满意回答数**: 6/6（G0 通过条件：≥4）
- **判定**: 通过
- **用户确认**: 用户于 2026-11-13 19:18 起通过选择题确认三项决策：`全量审计+同步(推荐)` / `全链路三层接线(推荐)` / `Strict(推荐)`；另在需求原话中明确「上游有更新，同步到web端，并且逐一对比每一个功能、每一个页面，是否存在没有同步到的」。

## 范围与边界

- **背景**: `dev-web` 分支是桌面 Wails 应用的 Web 二次开发分支，采用功能块移植（不 merge 上游）。上游同步前沿停在 `4dcfd76`（012 批次），现已到 `dbdf8e7`。
- **目标**: ① 同步本轮 5 个上游提交到 Web 端（全链路三层接线）；② 产出覆盖**每一个功能 / 每一个页面**的三态对齐矩阵（已同步 / 未同步 / 刻意不适用），并复核 013/014/015/016 历史欠账是否闭环。
- **范围**:
  - **in（v1 本批）**：MASS 区间扫描与策略回测（后端 data + handler + route + bridge + 2 个 Panel + 配置化 + 边缘拖拽吸附）；K 线分页边界修复（eastmoney/sina/tdx）与「加载更早历史」交互 + `formatYmd*` 悬空引用修复；Agent 流式输出路由；买卖点信号面板历史轮次回看；7 条 404 死调用去静默吞错；全量对齐矩阵。
  - **v2 登记不本批**：25 项 P1 端点级真缺口、16 项业务型假 stub（013 批次）、014 组件级大改（K线 5 原语 / `stock.vue` ~1100 行 / `settings.vue` 飞书机器人 / 监控类定时 4 项）、`go.mod` 跨版本依赖升级（涉及 `modernc.org/sqlite` 全量 DB 回归）、桌面发版文档 README。
  - **out（铁律）**：桌面端零改动；`frontend/wailsjs/` 生成物零改动；禁止 `git stash`；禁止 `git add -A`；禁止整文件覆盖两代分叉组件。
- **不计缺口（刻意不适用）**：桌面根包 `app.go` 的 Wails 载体方法（Web 需 REST/SSE 等价物）、上游 `App.d.ts` / `App.js` / `models.ts` 生成物、桌面专用菜单与设备绑定、广场账号区块（Web JWT 已覆盖）、VIP 赞助码、上游 2026.11 发版文案（会宣传 Web 尚未实现的 MASS 功能）。

## Surface Budget 设置（可选）

- **预算**: 未设置
- **预设**: large（Strict 全量 Phase 0→8 + 四路并行审计 + 实机验证）

---

> **门控状态清理记录**：`devflow init --mode strict` 后 `state.json` 仍残留 014 批次的 12 个已通过门控与 11 个产物记录，会导致 017 批次**假 PASS**（命中 014 目录下同名产物）。已备份为 `.devflow/state.014-backup.json` 后清空 `gates/outputs/approvals/skips`，复核 `phase --status` 显示「0 个已通过 / 门控合规 ⛔」。此即项目铁律第 4 条「审查守卫自己也要被审查」的实证。
