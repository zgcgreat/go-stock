# Implementation Context (Phase 1b Decisions)
> Generated: 2026-12-13 | Source: Phase 1b | Req-ID: 044-upstream-full-sync-2026-12-13

---

## API Design — Style / Versioning / Auth / Error Format

- **Style**：沿用上游既有 Gin 路由风格；本批新增 local REST + MCP 接口（`da94bef`）按上游原样同步，本批**仅同步代码，不对外开放**（Web 端不新增对外暴露）。
- **Versioning**：`/api/v1/public` 免认证 / `/api/v1/` protected / `/api/v1/admin` AdminRequired 口径不变。
- **Auth**：既有 JWT 认证不变；新增接口不得开辟无鉴权写入口。
- **Error Format**：`{"code":0,"message":"success","data":...}`（错 `code:-1`）不变。
- **决策**：D-API-1 `[CONFIRMED]` 全量同步上游 API 代码，但 Web 端暴露面维持现状，local REST+MCP 仅代码落地。

## Data Storage — Client + Server (DB / Cache / File Storage)

- **DB**：SQLite 单文件，Web `E:\LLM\go-stock\data\stock.db`，桌面 `D:\Softwares\go-stock\data\stock.db`，不变。
- **Schema**：上游 `bafd0f6` modernc 时间格式修复、`4539168` FollowedFund 关联名修复按上游同步；不做破坏性迁移。
- **Cache**：工具缓存键含 userID、写后失效语义（032/033）迁移到新包结构后必须保持；私有读工具 TTL=0（034）保持。
- **决策**：D-DATA-1 `[CONFIRMED]` 跟随上游数据层架构重构（backend/data 子包拆分），隔离语义原样迁移。

## Error Handling — User-Facing / Network / Background retry

- **User-Facing**：沿用现有前端错误提示体系。
- **Network**：上游代理语义（042：AI 请求只看 AI 配置单项开关）不变；本批上游无代理语义回退。
- **Background retry**：定时任务/后台任务沿用 `data.SafeEventsEmit`；新增后台能力按上游同步并保持隔离。
- **决策**：D-ERR-1 `[DEFAULT]` 错误处理跟随上游实现，本地隔离相关的 fail-closed 行为优先。

## UI Layout — Login / Dashboard / Grid

- **设置页**：上游 `87027fe`/`e49d40a`/`783c17b` 将设置页重构为标签页布局 + 配置项分组 + 飞书状态轮询 → 跟随上游，但 Web 端需保留隔离相关配置项（`user_id` 分片相关 UI）。
- **资讯 AI 解读**：`b636037`/`be20b1f`/`86cfff3`/`4a8c057`/`d3ad250`/`b79d582` 导出图片/Markdown、分享、布局修复 → 跟随上游。
- **菜单**：上游 `d4fe314`/`ca54e55`/`4e2ce1e`/`82408bd` 设置菜单路由/懒加载/低分辨率修复 → 跟随上游；Web 菜单口径（039 决策：政策/龙虎一级入口已下线）保持。
- **决策**：D-UI-1 `[CONFIRMED]` 前端 UI 全量跟随上游；Web 特有的隔离配置与菜单口径不回退。

## Authentication — Method / Storage / Rotation

- **Method**：JWT，不变。
- **Storage**：token 在 register/login 响应顶层，前端 `utils/auth.js` 用 `u:<uid>:` 前缀，不变。
- **Rotation**：不变。
- **VIP 校验**：上游 `9707827` 统一 VIP 口径（本地赞助码硬门槛）→ 跟随；注意 040 安全欠账（v1 赞助码硬编码 key 可伪造提权，仅 `/sponsor/info`）本批不修（既有决策）。
- **决策**：D-AUTH-1 `[CONFIRMED]` 鉴权体系不变，VIP 口径跟随上游。

## Performance Targets — LCP / FCP / CLS / TTI

- **决策**：D-PERF-1 `[DEFAULT]` 本批为功能/架构同步，无新增性能硬指标；以「不引入明显退化」为准，沿用现有可观测性。

## Security Constraints — CORS / Rate Limiting / XSS

- **多用户隔离（最高优先）**：用户可见数据 `user_id=0` 共享、私有数据 userID 分片、Agent 工具层第二鉴权面 fail-closed、缓存键含 userID —— 迁移后全部保持（AC-3）。
- **桌面端零改动**：桌面专用入口不改，`frontend/wailsjs/` 禁改（AC-5）。
- **新增 local REST+MCP**：仅代码同步，不对外开放，避免新写入口破坏鉴权（D-API-1）。
- **决策**：D-SEC-1 `[CONFIRMED]` 隔离与铁律为准入门，任何上游改动与之冲突时以隔离为先，逐 hunk 手工合并。

## Open Questions (NEEDS CLARIFICATION)

- 无阻塞性未决项。三项关键决策（模式/检查点/同步范围）用户已确认。
- 非阻塞待定：上游新增 local REST+MCP 的 Web 暴露范围 → 登记为 v2（Phase 5/6 若发现安全面再评估）。
- 非阻塞待定：生产 `frontend/dist` 重建部署 → 视前端改动量在 Phase 7 灰度决定。

## Decision Rationale

| 决策 | 选择 | 理由 |
|------|------|------|
| 模式 | Strict 全流程 | 498 文件 + 架构重构 + 隔离补丁，命中多条 Strict 自动升级规则 |
| 043 脏工作区 | 先提交检查点（`8d4646b`） | 干净基线可回滚，符合禁 stash/禁 -A 铁律 |
| 同步范围 | 全量跟随上游架构（否决功能优先跳过） | 用户 12-13 12:55 原话；避免维护两套包结构的不可逆成本 |
| 隔离处置 | 逐 hunk 手工迁移到新包结构 | 跟随上游架构的同时保住 dev-web 核心价值 |
| 桌面端/生成物 | 零改动 | 项目铁律 |

---

> 决策覆盖率：5/5 关键决策 CONFIRMED（100%，≥70% 门槛）；无阻塞性 NEEDS CLARIFICATION。
