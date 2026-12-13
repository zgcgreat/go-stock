# 01B-CONTEXT: 043-agent-web-benchmark — Implementation Context (Phase 1b Decisions)

- **Req ID**: `043-agent-web-benchmark-2026-11-28`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/043-agent-web-benchmark-2026-11-28/01-analysis.md`
- **Generated**: `2026-11-28 12:05` | Source: Phase 1b

---

## API Design — Style / Versioning / Auth / Error Format

- **Style**: REST（沿用 Gin 路由 + 现有 `/api/v1/` 前缀）
- **Versioning**: URL 前缀 `/api/v1/`（不新增版本）
- **Auth**: protected 路由（`server.go` 现有 middleware + `GetUserIDFromContext`）；新增端点一律 protected，写类工具二次门控
- **Error Format**: `gin.H{"code":0,"message":"success","data":...}`（错 `code:-1`）；`/user/profile` 例外扁平。移除 LTM/KB 的 501 stub，改用统一错误格式

## Data Storage — Client + Server (DB / Cache / File Storage)

- **Client**: localStorage（会话草稿/模型选择，沿用现有 `sk()` 用户命名空间键）
- **Server DB**: SQLite 单文件（现有 GORM）；`chat_memory` / `ai_assistant_sessions` 不改表结构
- **Cache**: 沿用 `data_tools_cache.go` 两级缓存；新增向量库按 userID 分片（chromem collection key 含 userID，沿用 028 双库分离 + `Metadata["user"]`）
- **File Storage**: 向量库落 `<exe_dir>/memory/.vectorstore/`（现有）；画像 `memory/user_profile.md` 按 userID 分片（沿用 `utils/auth.js` 的 `u:<uid>:` 口径）

## Error Handling — User-Facing / Network / Background retry

- **User-Facing**: 流式 `error` 字段必须在消息区渲染错误卡片（改 `onAgentMessage`），并结束 loading 态；不再静默吞掉
- **Network**: SSE 断线沿用现有 5-10s 重连；写类工具沿用瞬态错误重试（800ms 退避一次）
- **Background retry**: 无新增队列；画像学习/LTM 入库沿用现有异步 goroutine

## UI Layout — Login / Dashboard / Grid

- **Login**: 不改（现有）
- **Dashboard**: 右侧抽屉 60vw 浮标面板保持不变（常驻 DOM）
- **Grid**: 工具卡片增加可展开详情区；报告入口从 Modal 调整为独立画布列 v2，v1 保持 Modal

## Authentication — Method / Storage / Rotation

- **Method**: JWT（现有），新增端点走同一 middleware
- **Storage**: 沿用现有（localStorage / Cookie，由 `wails-bridge.js` 封装）
- **Rotation**: 不改（现有刷新策略）

## Performance Targets — LCP / FCP / CLS / TTI

- **LCP / FCP / CLS / TTI**: 无量化指标（内部二开工具，沿用现状）
- **工具注入**: token 开销须可量化下降（AC-12），通过"内置工具接 ToolSearch + 核心常驻白名单"实现
- **SSE 并发**: 双会话并行不得增加单会话首字节延迟；替换固定 SSE key

## Security Constraints — CORS / Rate Limiting / XSS

- **CORS**: 沿用现有配置，不新增
- **Rate Limiting**: 无新增限流（沿用现有）
- **XSS**: 沿用 DOMPurify（`format.js` sanitizeMd）；工具详情展开内容同样走 sanitize
- **隔离硬约束**: 私有数据 userID 分片、写类工具 admin 门控 fail-closed、共享型三表 `user_id=0` 口径不变、禁改 wailsjs、桌面端不改动

## Open Questions (NEEDS CLARIFICATION)

- 无（四项关键决策已于 2026-11-28 由用户全部确认，覆盖率 100%）

## Decision Rationale

| # | 决策点 | 选项 | 用户选择 | 理由 |
|---|---|---|---|---|
| 1 | LTM/KB 用户隔离 | A 按 userID 分片 / B 复用单库+过滤 / C Web 继续禁用 | **A** | 彻底消除跨用户串味，沿用 028 双库分离 + `Metadata["user"]` 分组成熟口径 |
| 2 | 通用能力实施力度 | A 浏览器优先+沙箱只读 / B 全做含容器 / C 顺延 v2 | **A** | 复用现有 chromedp，沙箱降级现有 DeepAgents 只读，风险可控、不依赖容器环境 |
| 3 | 前端体验范围 | A 健壮性优先 / B 全做含 Artifacts / C 只修错误+并发 | **A** | v1 聚焦错误渲染/SSE 并发/工具下钻，Artifacts/分支树/语音列 v2，控制 dist 重建与回归面 |
| 4 | 工具检索架构 | A 内置工具接 ToolSearch / B 只优化关键词裁剪 / C 不动 | **A** | 语义检索从 MCP 扩到内置工具，保留核心常驻白名单防工具"消失" |

---

> 本文件是 Phase 2 方案设计的契约约束；所有设计变体必须满足上述决策。
