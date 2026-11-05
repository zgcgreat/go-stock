# CONTEXT: 012-upstream-web-full-audit-2026-11-05 — 技术决策捕获

- **Req ID**: `012-upstream-web-full-audit-2026-11-05`
- **template-version**: `v1.0.0`
- **创建日期**: `2026-11-05`

---

## API Design — Style / Versioning / Auth / Error Format

- **Style**: Gin REST，桌面 Wails `App.Xxx` 方法 → Web 同名 Handler + `wails-bridge.js` 同名导出函数（Web 分支走 HTTP，桌面分支直调 App）。
- **Versioning**: 路径前缀 `/api/v1/`；公开路由 `/api/v1/public/` 与 `/api/v1/auth/` 免认证；`/api/v1/` protected 走 `AuthRequired`；`/api/v1/admin` 走 `AdminRequired`。
- **Auth**: JWT，axios 拦截器统一携带；无 token 的业务请求被拦截。用户隔离由 `GetUserIDFromContext` 提供，`userID=0` 桌面不过滤、`userID>0` Web 过滤。
- **Error Format**: `gin.H{"code": 0, "message": "success", "data": ...}`；流式场景用 SSE（`/events/stream`、`marketSignalScanProgress`、`marketSignalScanHit`）。
- **本批约束**: 新增能力复用既有路由组与信封，不新增鉴权语义；桌面专用的设备绑定能力不再发 HTTP。

## Data Storage — Client + Server (DB / Cache / File Storage)

- **Server DB**: GORM + 本地 SQLite，`db.Init()` 触发共享 `AutoMigrate()`，`webserver.MigrateAllTables()` 补 Web 专属表，`internal/migrations/web_migrations.go` 做显式补列。
- **Server Cache**: 进程内缓存（行情、合约列表、信号扫描状态）；`backend/agent/tools/data_tools_cache.go` 提供工具侧缓存。
- **File Storage**: 技能文件走服务器 `skills/` 目录（Web 用 multipart 上传替代桌面文件对话框）；导出文件走浏览器 Blob 下载。
- **Client**: NaiveUI 组件本地状态 + localStorage 用户会话；无前端持久库。
- **本批约束**: `policy_news` 与 `cron_tasks` 缺常态写入源，通过调度器补齐，不改表结构。

## Error Handling — User-Facing / Network / Background retry

- **User-Facing**: 组件内 `message.error/warning`；广场降级时提示「外部服务不可用，已切换到本地缓存数据」。
- **Network**: axios 拦截器统一处理 401；SSE 断线由 `connectSSE` 管理。
- **Background retry**: 后台任务统一走 `data.SafeEventsEmit(ctx, ...)`，禁止裸调 `runtime.*`（Wails 在 ctx 非法时是 `log.Fatalf`/`os.Exit(1)`，`defer recover()` 拦不住）。
- **本批约束**: 新增 ticker 内 panic 不得影响主流程，采集失败只记日志不中断调度。

## UI Layout — Login / Dashboard / Grid

- **Login**: `/login`、`/register` 为 Web 独享路由，桌面端无登录页。
- **Dashboard**: `frontend/src/App.vue` 在 `isWebMode=false` 渲染桌面菜单；Web 模式渲染 `WebAppShell → WebLayout.vue`，一级菜单为 `mainTabs` 数组（20 项），另有用户下拉菜单。
- **Grid**: NaiveUI `n-grid` / `n-form-item-gi`；设置页按卡片分区（基础设置 / 通知设置 / AI 设置），Web 版 AI 配置内联 `openAI.aiConfigs` 数组，与上游单配置结构不同。
- **本批约束**: 新表单项沿用本地 `n-form-item-gi` 结构与 4 处 JS 映射（init/readback/submit/import）。

## Authentication — Method / Storage / Rotation

- **Method**: 账号密码登录换 JWT；提示词/技能广场登录下沉后端，凭据与 Token 不暴露到前端。
- **Storage**: 前端 localStorage 保存 token，路由守卫校验 `isTokenExpired`。
- **Rotation**: 401 触发重新派生广场登录 Token 并自动重试；Web 会话与广场会话解耦。
- **本批约束**: 不碰认证链路。

## Performance Targets — LCP / FCP / CLS / TTI

- 本项目为自托管桌面级 Web 应用，无公开 SLO。实测关注点：`vite build` 产物可加载、K线首屏不因新增 ticker 变慢、政策新闻 5 分钟采集不阻塞启动。
- 启动路径新增任务均为异步 goroutine，不增加首屏阻塞。

## Security Constraints — CORS / Rate Limiting / XSS

- **CORS**: 同源部署；广场类外部调用已改后端代理以规避浏览器预检拦截。
- **Rate Limiting**: 外部行情源由共享包节流；新增政策新闻 ticker 沿用 `GetAllDeptPolicyNews(100)` 既有节流。
- **XSS**: Markdown 统一 `MdPreview` 渲染；Polymarket 嵌入使用 `ld+json` 与 iframe，本批只替换数据数组，不引入新 HTML 注入面。
- **本批约束**: 不新增外部 URL（README 的 TRAE 链接为上游原文同步，纯文档）。

## Open Questions (NEEDS CLARIFICATION)

- 无阻塞性待澄清项。以下为已裁决事项，记录备查：
  - README 的 TRAE 推广链接是否保留上游引流位 → 按 001~011 惯例同步；若维护者视 dev-web 为独立发行版，可在后续批次移除。
  - `settings.vue` 飞书「应用机器人」整块与 Web 多配置 `aiConfigs` 结构的关系 → 归 013 批次评估，本批不动。
  - 历史数据清理定时是否本批上线 → 否，涉及删除型操作与共享函数抽取，归 013 批次。

## Decision Rationale

| 决策 | 选择 | 理由 |
|---|---|---|
| 模式 | Strict | 跨模块全仓审计 + 存量改造，命中高风险自动升级 |
| 同步路线 | 功能块移植，不 merge | 保住 Web 用户隔离/认证改造（002 批次事故教训） |
| 审计方法 | 双分支符号级集合差 + merge-base 三方比对 | 提交数无法反映覆盖（功能块移植不产生共同提交） |
| 本地自研改动 | 先独立 commit 隔离 | 用户选择，避免同步操作覆盖 12 个文件与 1206 行 |
| 修复分拣 | P0 闭环 + 大件登记另批 | 控制单批回归面，2000 行级图表合并禁止整取上游组件 |
| 图表组件 | 禁止整文件取上游版 | Web 版已独立演进 `DRAWING_TOOLS`，整取会丢适配 |
| 生成物 | 不碰 `frontend/wailsjs/` | Wails 自动生成，跨版本 diff 巨大 |
