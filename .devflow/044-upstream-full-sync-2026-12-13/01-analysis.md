# ANALYSIS: 044-upstream-full-sync

- **Req ID**: `044-upstream-full-sync-2026-12-13`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/044-upstream-full-sync-2026-12-13/00-strategy.md`、`@.devflow/memory/CONTEXT.md`

---

## 5 Whys 根因分析

**起点**：「同步上游最新更新到 Web 端，最小侵入原始代码」+「上游有架构重构，则下游跟着使用上游的最新代码」
**根因**：dev-web 分支为隔离而长期分叉（不 merge、逐功能移植），落后上游 67 提交且架构（backend/data 包拆分、app.go service 拆分、data_tools_wrapper 拆分）已分叉，能力差距与后续同步成本复利式上升。

1. **为什么能力差距扩大？** → Web 端未跟进上游 67 提交的功能。
2. **为什么没跟进？** → 隔离补丁（022~043）与上游改动交织，需逐功能手工移植，成本高。
3. **为什么手工成本高？** → 上游做了架构重构（包迁移），同一逻辑在两套包结构下重复处理。
4. **为什么要分叉？** → 用户可见数据隔离要求桌面端零改动、Web 端 userID 分片。
5. **为什么现在必须全量？** → 架构再不分叉跟随，后续每次同步都要维护两套结构，成本不可逆。→ **结论：全量跟随上游架构 + 迁移隔离补丁。**

## 用户故事

- **US-1**：作为 Web 端用户，我想用上 Gemini 原生 API / 资讯 AI 解读导出分享 / 设置页标签化等新能力，以便与桌面端体验对齐。
- **US-2**：作为多用户系统维护者，我想让上游架构重构（backend/data 子包、app.go service、data_tools_wrapper 拆分）在 Web 端落地，以便后续同步不再维护两套包结构。
- **US-3**：作为维护者，我想让 022~043 用户隔离能力在迁移后仍成立，以便全量同步不引入跨用户数据串味。
- **US-4**：作为维护者，我想让桌面端零改动、生成物禁改的铁律被遵守，以便不破坏桌面构建。

## 验收准则（AC）

### AC-1 · 全量同步范围落地
- **Given** 上游 `e8a646f..origin/dev` 共 67 提交 / 498 文件
- **When** 按 A/B/C/D 分层完成同步（含架构重构层）
- **Then** 每个文件落入四层之一且有逐文件处理记录，无「既未同步也无跳过理由」的孤儿文件
- **验证方式**: `04-wave-logs.md` 逐文件清单 + `git diff --stat`

### AC-2 · 编译门全绿
- **Given** 架构重构改变了包路径与 import
- **When** 执行全量编译
- **Then** `go build ./...` 退出码 0，无包缺失/import 未解析/符号未定义
- **验证方式**: `go build ./...`（BUILD_EXIT=0）

### AC-3 · 隔离补丁迁移不回退
- **Given** 022~043 隔离补丁随上游包迁移需搬迁
- **When** 迁移 `user_filter.go`/`data_tools_cache.go`/`data_tools_wrapper.go`/`mcp_redact.go` 等
- **Then** 三类隔离守卫仍成立：用户可见数据 `user_id=0` 共享、私有数据 userID 分片、工具层第二鉴权面 fail-closed
- **验证方式**: `go test ./backend/... -run 'TestPromptIsolation041|Test.*Isolation|Test.*Cache|Test.*Proxy'` + 源码守卫 grep

### AC-4 · 三层能力集合差闭合
- **Given** 上游新增 handler / 路由 / 工具
- **When** 完成 Web 接线
- **Then** handlers→server→bridge→组件 四层集合差为 0（新增能力均有可达路径，或明确登记为 Web 不适用）
- **验证方式**: 符号级集合差脚本 + `06-review.md`

### AC-5 · 桌面端与生成物零改动
- **Given** 铁律要求桌面端不改动、`frontend/wailsjs/` 禁改
- **When** 同步涉及 app.go/service 拆分
- **Then** 桌面专用入口保持原行为，wailsjs 目录零 diff
- **验证方式**: `git diff --name-only -- frontend/wailsjs/` 为空 + 桌面构建入口审查

### AC-6 · 前端构建门（如涉及前端改动）
- **Given** 本批含大量前端 UI 改动（设置页/资讯解读/图表等）
- **When** 前端源码同步完成后构建
- **Then** `vite build`（临时 outDir）零编译错误
- **验证方式**: `npx vite build --outDir dist-check-044`

### AC-7 · 需求变更留痕
- **Given** 用户中途从「功能优先跳过架构」改为「全量跟随上游架构」
- **When** 归档
- **Then** `00-strategy.md` 与 `08-archive.md` 均记录变更前后的原话与影响范围
- **验证方式**: 文档审查

---

## 范围切分

### v1（本次必做）
- 架构重构层：`backend/data` 子包拆分（crawler/assistant/eastmoney/browser/code/notify/sponsor）、`app.go` service 拆分、`data_tools_wrapper.go`/`models.go` 拆分、token 预算/工具压缩重构、local REST+MCP
- 后端功能层：Gemini 原生 API、飞书增强、截断续跑、会话轮数上限、MCP 工具预算注入、Prompt caching、新闻工具、币安/OKX、TDX 异动等
- 前端 UI 层：设置页标签化、资讯 AI 解读导出/分享、Yahoo 兜底、币安信号下单、图表/趋势/页签修复、追问布局等
- Web 接线层：`internal/handlers/*`、`webserver/server.go`、`services/wails-bridge.js`
- 隔离补丁迁移：022~043 全部隔离能力搬到上游新包结构

### v2（下一轮考虑，不本次）
- 上游未竟测试失败项（历史 `TestMtfScoreSeriesUptrend` 等）修复
- 生产 `frontend/dist` 重建部署与实机浏览器冒烟（如前端改动量大，另行安排）
- 上游新增 local REST+MCP 接口的 Web 端暴露与安全审计（若需对外开放）

### out（永远不做）
- 桌面端行为改动（铁律）
- `frontend/wailsjs/` 生成物改动（铁律）
- 用户可见数据改回 userID 私有共享（违反共享口径）

---

## 非功能性需求

- **性能**：编译/构建在合理时长内完成；不引入明显的启动或查询性能退化
- **可访问性**：沿用现有，无新增要求
- **安全**：多用户隔离不回退；新增 local REST+MCP 接口不得破坏鉴权边界（本批仅同步代码，不对外开放）
- **兼容性**：Web 端 Go 版本/eino 版本沿用现有（v0.9.18 不升级，除非架构重构强制）
- **可观测性**：沿用现有日志/守卫

## 依赖与假设

- 上游 `origin/dev` 已 fetch 到本地（`b79d582`）；`e8a646f` 为 042 已同步前沿
- GitNexus 已安装（v1.6.12），索引后台建立中，失败则回退 git diff + grep
- 043 检查点已提交（`8d4646b`），工作区干净
- 假设上游架构重构的 Go 包层改动可在 Web 端复用，桌面专用入口（`app.go` main 包）按需裁剪

## 术语表

| Term | Definition | Example |
|------|-----------|---------|
| A/B/C/D 分层 | 同步分类法：A 直接 checkout / B 手工合并隔离 / C Web 接线 / D 桌面专用跳过 | `app.go` 属 D |
| 隔离补丁 | dev-web 分支为多用户隔离对上游代码做的定制（022~043） | `user_filter.go` |
| 符号级集合差 | 按函数/导出符号比对四层能力可达性，非按文件名 | handlers→server→bridge |
| 架构重构层 | 改变包路径/import 的上游改动，决定后续文件路径 | backend/data 子包拆分 |

## 需求完整性检查（SDD 强制 · 融合 spec-kit）

- [x] 无 `[NEEDS CLARIFICATION]` 标记残留
- [x] 所有歧义已澄清（用户三次决策已记录，方向变更已留痕）
- [x] 需求可测试且无歧义（7 条 AC 均 Given/When/Then）
- [x] 成功标准可度量（编译退出码/集合差/守卫测试）
- [x] 范围边界清晰（v1/v2/out 齐全）
- [x] 非功能性需求已显式列出
- [x] 依赖与假设已记录

## G2 Gate 自检

- **AC 可测性**：7/7 AC 附验证方式 ✅
- **范围清晰度**：v1/v2/out 齐全 ✅
- **术语表**：4 条 ≥3 ✅
- **风险平衡**：编译/隔离/桌面铁律三类风险均有 AC 覆盖 ✅
- **Phase 0 一致性**：范围与 00-strategy「全量跟随上游架构」一致 ✅
