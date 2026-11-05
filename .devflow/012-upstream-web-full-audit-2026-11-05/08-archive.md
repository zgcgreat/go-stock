# ARCHIVE: 012-upstream-web-full-audit-2026-11-05

- **Req ID**: `012-upstream-web-full-audit-2026-11-05`
- **template-version**: `v1.0.0`
- **创建日期**: `2026-11-05`

---

## 归档清单

| 产物 | 内容 |
|---|---|
| `00-strategy.md` | YC 六问、G0 自检、范围与边界 |
| `01-analysis.md` | 4 个用户故事、8 条 AC、范围切分、非功能需求 |
| `01b-context.md` | 9 项技术决策捕获（REST/DB/错误/UI/认证/性能/安全/待澄清/理由） |
| `02-design.md` | 13 段设计（技术栈、既有架构对齐、7 条决策、宪法检查、数据流、ADR、风险、测试、运维、沉淀建议） |
| `02a-variants.md` | 3 变体加权评分（A 2.20 / B 4.75 / C 3.85），选 B |
| `03-tasks.md` | 6 任务 / 5 Wave / Kahn 拓扑 / 7 必填子元素 |
| `alignment-matrix.md` | **核心交付**：逐功能逐页面对齐矩阵，8 节完整四态清单与 013/014 欠账单 |
| `04-wave-logs.md` | Wave 执行记录、失败重试、4 条偏差、G5 自检 |
| `05-test-report.md` | 5 轮测试矩阵、8 条 AC 映射、回归保护 |
| `06-review.md` | 三层对抗审查（6 Blind / 7 Edge / 8 AC），0 Critical 0 High |
| `07-canary.md` | 自托管等价灰度方案、阈值表、行为变更提示、回滚路径 |
| `sync-analysis.md` | 沿 009~011 惯例的批次执行记录与提交拆分 |

源码交付：`README.md`、`frontend/src/services/wails-bridge.js`、`frontend/src/components/{market,settings,layout/WebLayout}.vue`、`internal/webserver/scheduler.go`（6 文件 / +241 行）。
前置隔离提交：`719dbe7`（19 文件 / +2987 行，本地自研，非本批范围）。

## LESSONS 提名与去重结果

| # | 教训 | 去重 | 归档去向 |
|---|---|---|---|
| L-1 | **「文件同步到位」≠「能力可达」**：本批 28/28 底层函数与 handler/路由全在库，却因缺 bridge 导出让 9 项功能不可达。每批同步必须做 `handler → 路由 → bridge` 三处成对的集合差检查 | 新增（009~011 只核对当次区间改动文件，无此检查） | `.devflow/memory/LESSONS.md` + 项目 MEMORY.md |
| L-2 | **双分支分叉不能用提交数判覆盖**：功能块移植不产生共同提交（`origin/dev` 独有 67 / `dev-web` 独有 297），必须用符号级集合差 + merge-base 三方比对，并区分 D 行是「本地独有」而非「上游删除」 | 新增 | 同上 |
| L-3 | **定时任务两套注册需逐批复核**：概念资金流事故已修，但本批又发现 3 个新 P0（默认 CronTask 种子 / 政策新闻入库 / 历史数据清理）。应在每批同步验收清单固化「上游 21 类 vs Web scheduler 清单」对照 | 与 MEMORY.md 既有条目合并（不重复建条） | 项目 MEMORY.md 追加复核结果 |
| L-4 | **补齐上游默认定时任务前先判断行为变更**：AI 生成类任务会消耗额度，直接照搬会改变既有部署行为；用「表空才 seed」的保守策略可做到新库修好、老库零变化 | 新增 | `.devflow/memory/LESSONS.md` |
| L-5 | DevFlow 产物模板校验会拦截 CJK 尖括号占位符（如「临时目录」写成尖括号形式），写产物时一律用具体值 | 新增 | `.devflow/memory/LESSONS.md` |

去重结论：5 条中 4 条新增、1 条与既有记忆合并，无重复条目。

## Domain Skills 晋升

| 候选 | 判定 |
|---|---|
| `upstream-web-sync-audit`（三处成对集合差 + 定时任务对照 + 四态分类的可重复审计流程） | **晋升为项目 Domain Skill 候选**，建议 013 批次把它脚本化后落 `.devflow/memory/domain-skills/`；本批先以 `alignment-matrix.md` 第 8 节的方法论形式沉淀 |
| `three-layer-wiring-check` | 与上一项合并，不单独晋升 |

## TEMPORARY 清理记录

| 临时项 | 处置 |
|---|---|
| `frontend/tmp-build-012/`（vite 隔离构建产物） | 保留为验证证据，未合入任何 commit（untracked）；如需清理由维护者决定，避免触发批量删除保护 |
| `C:\Users\Joy\.workbuddy\skills\devflow\.devflow`（误 init 产生的流程产物） | 未删除用户目录文件；与项目 `.devflow` 隔离，不影响流程 |
| `.devflow-kit/009~011/sync-analysis.md` 的 3 个历史删除 | 会话开始前已存在，本批不处理、不提交；其等价文档已在 `.devflow/009~011/` 保留 |
| 后台 go test 任务 | 结果已并入 `05-test-report.md`，无残留进程 |

## 状态归档与 G8 自检

- [x] Phase 0~8 全部产物齐备且模板校验通过
- [x] 11 个产物落 `.devflow/012-upstream-web-full-audit-2026-11-05/`
- [x] LESSONS 已提名、去重、写入项目记忆
- [x] 013/014 批次欠账已完整登记（31 端点级接线、16 假 stub、5 原语、stock.vue 1100 行、飞书机器人、历史数据清理等），附三层接线模板与前置条件
- [x] 行为变更（8 个默认定时任务、政策新闻常态写入）已在 `07-canary.md` 与 `sync-analysis.md` 显著提示
- [x] 提交链 B1~B4 + docs 精确清单，可逐批回滚
- [x] 未使用 `git stash`、未 `git add -A`、未触碰 `frontend/wailsjs/` 与桌面根包

**G8 通过，批次归档完成。**
