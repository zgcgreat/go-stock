# 01B-CONTEXT: 014-user-isolation-fix-2026-11-05 — Implementation Context (Phase 1b Decisions)

- **Req ID**: `014-user-isolation-fix-2026-11-05`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/014-user-isolation-fix-2026-11-05/01-analysis.md`
- **Generated**: 2026-11-05 16:20 | Source: Phase 1b

---

<!-- 必填段落清单
1. API Design — Style / Versioning / Auth / Error Format
2. Data Storage — Client + Server (DB / Cache / File Storage)
3. Error Handling — User-Facing / Network / Background retry
4. UI Layout — Login / Dashboard / Grid
5. Authentication — Method / Storage / Rotation
6. Performance Targets — LCP / FCP / CLS / TTI
7. Security Constraints — CORS / Rate Limiting / XSS
8. Open Questions (NEEDS CLARIFICATION)
9. Decision Rationale
-->

## API Design — Style / Versioning / Auth / Error Format

- **Style**: REST（现有风格不变；本次不引入 GraphQL/gRPC）
- **Versioning**: URL 前缀 `/api/v1/`（`/api/v1/public` 免认证 ｜ `/api/v1/` protected ｜ `/api/v1/admin` AdminRequired）
- **Auth**: `internal/middleware` 的 `AuthRequired` 中间件挂 userID 进 context；**本次新增**：写侧越权路由补挂 `AdminRequired`（signals/trades 删除、custom-strategies 写、MCP 读）
- **Error Format**: 保持 `gin.H{"code":0,"message":"success","data":...}`，错误 `code:-1`；越权统一 403 + `code:-1`
- **新增响应契约（脱敏）**：
  - `GET /api/v1/config` → `data` 中密钥字段替换为布尔标记 `xxxConfigured`，**不再返回明文**
  - `GET /api/v1/ai/configs` → 每个元素含 `apiKeyConfigured: bool`，`apiKey` 字段**不出现在响应中**
  - 兼容性：前端 `settings.vue` 需同步适配（读取时记录「已配置」状态，保存时不下发密钥字段）

## Data Storage — Client + Server (DB / Cache / File Storage)

- **Client**: localStorage（**本次改造为按用户命名空间**：`storageKeys.forUser(userId)` 前缀 `gostk:{userId}:`，登出按前缀批量清理）
- **Server DB**: SQLite 单文件（GORM + modernc 纯 Go 驱动），**不改引擎**；路径由 `backend/apppath` 的 `resolve()` 决定，本批次不动
- **Cache**: 无独立缓存层；前端 Pinia + localStorage 承担
- **File Storage**: 本地文件系统，**本次改造为按 userID 分目录**：`root/users/{userID}/{子目录}/`（用户画像 / 报告归档 / skills / 知识库），旧数据由迁移脚本按归属分派，无法判定的留公共目录并出清单

## Error Handling — User-Facing / Network / Background retry

- **User-Facing**: 越权 → 403 + 明确文案「无权访问该资源」；脱敏**不报错**（正常返回 + `已配置` 标记，避免用户以为配置丢失）；清洗脚本 → 默认 dry-run 输出变更清单，不弹错误
- **Network**: 前端沿用 `wails-bridge.js` 现有 `client.get/post` 封装，失败降级 `null`/`[]`，**不破坏同页其它模块**（012 批次血泪：单点失败不得拖垮整页）
- **Background retry**: 定时任务遇 SSRF 拦截 → 记录 `last_run_result` 明确错误原因，不静默重试打内网

## UI Layout — Login / Dashboard / Grid

- **Login**: 不改版式；**改行为** —— 登出必须先 `await apiService.logout()` 吊销服务端会话，再清本地
- **Dashboard**: 不改
- **Grid**: 不改
- **本次唯一前端交互变更点**：`settings.vue` 的密钥展示改为「已配置/未配置」+ 空密码框不回传；`WebLayout.vue` 登出链路；`auth.js` 的 storage key 命名空间化

## Authentication — Method / Storage / Rotation

- **Method**: JWT（`internal/middleware` 解析 Bearer token）
- **Storage**: localStorage `token` 键（改为命名空间化存储）
- **Rotation**: 本次**强制登出即吊销**（调用 `POST /api/v1/auth/logout`），解决「token 24h 不失效」
- **强制检查**：所有 protected 路由必须有 `AuthRequired`；本次审计发现的漏挂逐条补齐并加静态检查（`STATIC-03`：路由表逐条匹配中间件）

## Performance Targets — LCP / FCP / CLS / TTI

- **LCP / FCP / CLS / TTI**: 无前端性能目标变更（无 UI 改动）
- **后端指标**：`GET /config` 脱敏为**内存字段投影**，额外开销 ≤ 5ms，**不新增 DB 查询**；`applyUserFilter` 为纯条件拼接，零额外查询
- **启动影响**：迁移新增 8 张表的补列与复合索引，**首次启动一次性**，耗时需 ≤ 2s（超出则改为惰性迁移）

## Security Constraints — CORS / Rate Limiting / XSS

- **CORS**: 沿用现状，不新增跨域面
- **Rate Limiting**: 本次**不做**（列为遗留）；但 cron SSRF 拦截是强制的
- **XSS**: 脱敏 DTO 不回显用户输入的密钥内容到 HTML（前端用 `已配置` 文案，非明文渲染）
- **机密三分类（本次核心安全模型）**：
  1. `运行时全局配置` — user_id=0，**仅 admin 可读**
  2. `用户私有配置` — user_id>0，仅本人可读写
  3. `机密凭据` — **任何普通用户响应体中不得出现明文**，只暴露「是否已配置」
- **强制落点**：
  - SSRF：`cron-task` 的 `params.apiBase` 必须过 `isSSRFBlockedHost`（复用 `backend/data` 已有实现）
  - 路径穿越：`PlazaProxy` 的 `req.Path` 走 `path.Clean` + 拒绝 `..`
  - 越权写：所有按 id 操作的路由必须校验资源归属
  - 文件型：路径模型必须含 userID，禁止直接拼接用户可控片段

## Open Questions (NEEDS CLARIFICATION)

- **无**。4 项关键决策已于 2026-11-05 16:05 由用户通过选择题确认：
  1. 模式 = Strict
  2. 密钥脱敏 = Web 侧专用 DTO（桌面端零改动）
  3. 存量脏数据 = 代码 + 一键清洗脚本（dry-run + 备份 + apply）
  4. 文件型存储 = 按 userID 分目录 + 迁移旧数据
- **残留待定（不阻塞实现，Phase 5 验收时确认）**：生产 MySQL 环境的对应代码未获取，本批次的实机验证在 SQLite 上进行；MySQL 方言兼容性靠 `STATIC-04`（无 SQLite 私有语法新增）保证

## Decision Rationale

| 决策点 | 选定 | 否决项与理由 |
|---|---|---|
| 脱敏落点 | **Web 侧专用 DTO 投影** | 否决「改 `Settings` 的 json tag」：桌面端 Wails 绑定同样消费该结构，加 `json:"-"` 会让桌面端读不到密钥 → 保存设置时清空密钥，**违反「桌面端不改动」硬约束** |
| 默认值模板 | **只复制非敏感字段** | 否决「保留整行复制」：这是 P0 泄露的直接成因（W2 根因） |
| 密钥写入 | **留空 = 不修改** | 否决「空值即清空」：前端整份回写会把空值落库，误删用户自己的密钥 |
| 过滤助手位置 | **data 层下沉** `applyUserFilter(q, userID)` | 否决「只在 handler 层过滤」：data 层与 agent 层绕过 handler（割裂 C），助手必须在最底层 |
| 写路径 userID | **函数签名强制带 + 内部赋值** | 否决「靠调用方预置」：013 已证明这是漏写根因（割裂 A） |
| 存量清洗 | **独立命令 + dry-run + 备份** | 否决「代码路径自动清洗」：生产数据不可由服务启动时自动改写 |
| 文件隔离 | **按 userID 分目录 + 迁移** | 否决「不迁移」：不迁移等于旧用户的画像/报告直接失效 |
| 桌面端 | **零改动** | 任何触达 `Settings` 结构体 json 契约的方案一律否决 |

---
