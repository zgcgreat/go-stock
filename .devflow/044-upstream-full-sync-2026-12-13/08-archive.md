# ARCHIVE: 044-upstream-full-sync

- **Req ID**: `044-upstream-full-sync-2026-12-13`
- **template-version**: `v1.0.0`
- **模式**: Strict（全量 Phase 0-8）
- **上游区间**: `e8a646f..origin/dev(b79d582)`，67 提交 / 498 文件 / +142,438−39,107
- **代码提交**: `7e803ea`
- **043 检查点**: `8d4646b`

---

## 归档清单

| 产物 | 文件 | 门控 |
|------|------|------|
| 战略 | 00-strategy.md | G0 ✅ |
| 分析 | 01-analysis.md（7 AC） | G1/G2 ✅ |
| 决策 | 01b-context.md | G2.5 ✅ |
| 设计 | 02-design.md（13 段 + 2 ADR） | G3 ✅ |
| 变体 | 02a-variants.md（V1 胜出） | G3.5 ✅ |
| 任务 | 03-tasks.md（4 任务） | G4 ✅ |
| 波次 | 04-wave-logs.md（4 Wave） | G5 ✅ |
| 测试 | 05-test-report.md（8 段，AC 7/7） | G6 ✅ |
| 审查 | 06-review.md（双 agent，2 缺陷已修） | G7 ✅ |
| 灰度 | 07-canary.md（三级灰度） | G7.5 ✅ |

- 8/12 阶段门控全通过，无 skip（skips=[]）。
- 代码改动：428 文件 staged（175 新增 / 64 删除 / ~190 修改），含 4 个 044 桥接文件。

## LESSONS 提名与去重结果

提名 3 条（写入 `.devflow/memory/LESSONS.md`）：
- **L-80**：分叉分支全量同步架构重构的正确做法——3-way merge(base=最后同步前沿) 自动归位重命名/干净 hunk，隔离补丁逐 hunk 迁移；禁止「平铺取 ours + 追加 theirs 行」的线段拼接（会丢工具注册/破坏函数括号）。
- **L-81**：跟随上游架构 ≠ 完全替换本地实现——隔离补丁在平铺层时，保留平铺 + 上游子包并存 + alias/bridge 衔接，是"跟随架构 + 保隔离"的最小侵入解；删除重复文件时须证明符号有替代（逐一 grep 上游/本地）。
- **L-82**：高风险同步的双 agent 审查要区分「本批回归」与「既有/D 层状态」——本批审查 4 项中 2 项是 HEAD 既有的未实现（TDX App 方法、AbortSummaryByEvent）被误报为回归，须用 `git grep HEAD` 核实基线后再决定是否修复，避免为既有状态做无意义改动。

去重：与 L-75（需求变更留痕）、L-77（实测注释优先）、L-79（双 agent 审查）无重复，三条均为新方法。

## Domain Skills 晋升

- 无新 domain skill 晋升。3-way merge 同步法的内核已沉淀在 LESSONS L-80~L-82，暂不单列 domain skill（场景特定，复用价值在方法论层）。

## TEMPORARY 清理记录

- 删除临时文件：`/tmp044_*.go`、`/c/tmp/mt044.out`、`.devflow/044-*/tmp/`（merge-tree 输出/冲突清单）。
- 保存但排除提交：`.devflow/state.043-backup.json`（回退点备份，沿用历史批次惯例保留）。
- 工作区预存 junk（dist-check-*, .gitnexus, .zcode, .openidea, .learnings 等）未纳入提交（junk count=0 核验）。

## 需求变更留痕

- **初选**（12-13 12:52）：同步范围=「功能优先，跳过架构重构」（用户 AskUserQuestion 选择）。
- **变更**（12-13 12:55）：用户原话「上游有架构重构，则下游跟着使用上游的最新代码」→ 方案替换为全量同步档（架构重构跟随上游 + 隔离补丁迁移到新包结构）。
- **影响**：Phase 2 从「跳过 backend/data 包拆分/app.go 拆分/local MCP」改为「纳入并迁移隔离」；Wave 按架构层优先重排。043 检查点不变。
- 三处记录：00-strategy「需求变更」章节、04-wave-logs 偏差记录、本文件。

## 状态归档与 G8 自检

- DevFlow 状态：Phase 8，12 门控全 passed，skips=[]，5 outputs + 后续产物已记录。
- 代码提交：`7e803ea`（044 全量同步）；检查点 `8d4646b`（043）。
- **G8 自检**：
  - AC 覆盖 7/7 = 100% ✅
  - 编译门 go build ./... + go build ./web/ + go vet 全绿 ✅
  - 隔离守卫 5 类面保留 + 隔离测试全 PASS ✅
  - 铁律：wailsjs diff=0、桌面零改动、共享口径保持 ✅
  - 双 agent 审查 Critical=0，2 缺陷已修 ✅
  - 需求变更三处留痕 ✅
- **遗留（登记 v2）**：local REST+MCP（21 文件）与 compact 运行时接入仅代码落地不暴露；上游 templateIDResolver 性能优化未接入；llm 链 userID 注入（当前 uid 恒 0 桌面语义，非缺陷）；上游既有测试失败项未修。
- **前端依赖升级（延后，未纳入 044）**：frontend/package.json 的 md-editor-v3 ^5.8.5→^7.1.0 + 新增 markdown-it ^15.0.2 + vite.config.js 大包拆分，与 package-lock.json 锁文件不一致（锁仍 v5.8.5），直接提交会破坏 `npm ci`；已回退这 4 个配置文件到 HEAD。同步的前端源码仅用 MdPreview 稳定 API，v5.8.5 兼容；依赖升级须单独跑 npm install + vite build + 浏览器实测后成批。
- **运行时交付**：Canary-3（生产 dist 重建 + 浏览器实测）建议用户执行；本批前端以冲突合并为主，UI 功能落地但未浏览器实测。
