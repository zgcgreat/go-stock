# CONTEXT: 045-upstream-sync

- **Req ID**: `045-upstream-sync-2026-12-19`
- **template-version**: `v1.0.0`
- **决策依据**: 用户 2026-12-19 三项确认（Strict 全量 / 装 GitNexus / 沿用 044 口径）

---

## API Design — Style / Versioning / Auth / Error Format

沿用既有铁律，不随上游桌面直调改造：`/api/v1/public` 免认证｜`/api/v1/` protected｜`/api/v1/admin` AdminRequired；响应统一 `{"code":0,"message":"success","data":...}`（错 `code:-1`）；`/user/profile` 保持扁平结构。上游 044 新增的 localAPI 仅代码落地不暴露（044 口径延续）。本批新增 REST 入口须按既有 handler 权限档。

## Data Storage — Client + Server (DB / Cache / File Storage)

DB=SQLite 单文件（Web `E:\LLM\go-stock\data\stock.db`）。上游 `1b14688` 新增 K线订单流/筹码明细缓存表——Web 沿用同库，迁移由 `internal/webserver/server.go` Migrate 触发；写锁遵循既有 GORM 单连接口径。用户可见数据 `user_id=0` 共享；私有数据 userID 分片。缓存键含 userID（032 纪律），写后失效。

## Error Handling — User-Facing / Network / Background retry

Web bridge 统一 `wiringFail` 风格（catch 返回安全默认值 + console.warn），不暴露服务端细节。外部 WS（弹幕/公告 `8.134.249.145:16688`）不可达视为环境噪音，不阻塞页面渲染；后台重试沿用既有 SSE/定时器口径。前端构建错误必须实测（L-83），不能只靠 go build。

## UI Layout — Login / Dashboard / Grid

沿用 039 菜单口径（首页｜行情交易｜复盘策略｜研究分析｜智能工具｜系统）；政策/龙虎一级入口保持下线（内容在行情页 tab）。**保护项**：044 高度链修复（WebAppShell 全局 scrollbar 规则 / market-page-card / pane overflow-y）不得被上游样式覆盖；上游圣诞特效仅代码落地（非 12/24-26 窗口不验收）。域命名空间 import（wailsjs/go/&lt;domain&gt;）须经 alias 可达（AC-5）。

## Authentication — Method / Storage / Rotation

JWT token 顶层返回，localStorage `u:<uid>:` 命名空间（utils/auth.js）；重启 JWT 变→重登。角色唯一源 `backend/data/user_role.go`；Web VIP 只认 users 表 vipLevel/vipEndAt + 角色（d92c98e），admin 自动 VIP2；上游赞助码同步服务端（df332f6）不成为 Web VIP 来源（AC-9）。弹幕聊天室 WS 强制 JWT 鉴权（上游口径，Web 需接同一 token）。

## Performance Targets — LCP / FCP / CLS / TTI

无硬性数值目标；沿用上游 `perf(kline)` 近期优先缓存策略。前端首屏体积遵循上游 composables 拆分优化；不引入额外全量轮询。K线订单流明细缓存用 SQLite 减少网络往返。

## Security Constraints — CORS / Rate Limiting / XSS

CORS/限流沿用 `internal/webserver` 既有中间件；Markdown 渲染沿用 `sanitizeMd`（XSS 防护）；Agent 工具层第二鉴权面 fail-closed 不回退；写类工具禁缓存（033）。v1 赞助码硬编码 key 提权欠账（040，用户不修）在 Web 侧已通过 VIP 用户表口径规避，本批不得重新引入。

## Open Questions (NEEDS CLARIFICATION)

- 弹幕聊天室/公告频道依赖外部 WS 服务，Web 端是否暴露入口？→ 本批按「代码同步 + 可达即验，不可达登记 v2」处理，不阻塞门控。
- 上游圣诞特效非节日窗口如何验收？→ 代码落地，v2 窗口期视觉验收。
- 前端依赖升级（md-editor-v3 v7）？→ 044 已登记推迟，本批不动 package.json（除非上游强制）。

## Decision Rationale

1. **全量跟随架构**（用户确认）：044 L-81 教训——并存桥接只过渡，跳过架构将形成第三次双分叉。
2. **3-way merge base=b79d582**（L-80）：避免行级拼接破坏（044 曾丢 150+ 工具注册）。
3. **Web VIP 只认 users 表**（d92c98e）：上游赞助码同步与桌面逻辑不引入 Web 判定。
4. **真实 vite build + 视觉截图**（L-83/L-84）：044 两次翻车点，本批列强制门控。
5. **GitNexus 符号影响链**：304 文件同步用图谱核对跨模块调用，减少漏接线。
