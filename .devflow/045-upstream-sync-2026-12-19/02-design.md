# DESIGN: 045-upstream-sync

- **Req ID**: `045-upstream-sync-2026-12-19`
- **template-version**: `v1.0.0`
- **状态**: 已确认（用户 044 口径沿用 + 本次三项决策）

---

## 0. 技术栈选定

Go 1.x + Vue3 + NaiveUI + Vite + SQLite/GORM；3-way merge（`git merge-tree`/`git merge-file`）；符号差脚本兜底（GitNexus 索引重建被 safe-delete 拦截，沿用 12-13 旧索引，不阻塞）。

## 0.5 既有架构对齐（brownfield）

### 0.5.1 本次需求触碰的既有模块

- `app.go` + 9 个域服务文件（上游拆为 `app_*_service.go` + 域子文件）
- `backend/data` 平铺包（隔离补丁层）+ 22 子包（044 起并存）
- `backend/agent`（工具/缓存/隔离守卫）
- `frontend/src`（composables 拆分 + 135 vue / 42 js / 25 ts）
- `frontend/wailsjs`（21 个域绑定生成物，禁改）
- `frontend/src/services/wails-bridge.js`（Web 唯一桥）
- `internal/handlers` + `internal/webserver/server.go`（REST 接线）

### 0.5.2 既有抽象沿用对照表

| 既有抽象 | 本批处理 | 理由 |
|---|---|---|
| `data.ApplyUserFilter`（唯一入口） | 保留，随包迁移核验 | 隔离纪律 5/6 |
| `ResolveAIConfigForUser`/`ResolvePromptTemplateForUser` | 保留 | 私有优先共享回落 |
| `wiringOK`/`wiringBad`/`wiringFail` | 新增 handler 沿用 | Web 响应统一口径 |
| `extractApiData` | 保留 | bridge 解包唯一入口 |
| 3-way merge + A/B/C/D 分层 | 沿用 044 方法（L-80） | 避免行级拼接破坏 |
| Web VIP=users 表（d92c98e） | 保护项 | 用户本批次确认保留 |

### 0.5.3 沿用模式 vs 引入新模式

全部沿用 044 模式，不引入新架构。Wails 域绑定（9 服务）为上游既有模式，本批跟随；Web 侧通过 alias 映射到 bridge，不引入第二套绑定体系。

## 1. 决策清单

- **D1**：3-way merge，merge-base=`b79d582`，ours=HEAD（含隔离/VIP/布局增量），theirs=origin/dev。
- **D2**：A/B/C/D 分层——A 纯新增直取；B Web 镜像层保留 ours；C 冲突按 `git merge-file` 文本 3-way + 人工裁决（隔离/VIP/布局优先 ours，纯功能优先 theirs）；D Web 专用改动保护（d92c98e/575b207）。
- **D3**：wailsjs 域 import 迁移——上游 `frontend/wailsjs/` 生成物不手改；前端 src 的域 import 经 Vite alias 解析到 bridge；缺失导出由集合差脚本定位并补齐。
- **D4**：架构跟随——app.go 域服务拆分取上游代码；桌面专用入口（app_windows.go/main.go）行为不变。
- **D5**：新功能 Web 接线按四层集合差（handlers→server→bridge→组件）；外部 WS 功能代码落地、不可达登记 v2。
- **D6**：每 Wave 编译门 + 全量真实 vite build + playwright 视觉冒烟（L-83/L-84）。
- **D7**：数据库新增表由 Web Migrate 创建；既有库原地打开验证。

## 宪法检查 (Constitution Gate)

### 实现前门禁
- **简单性**：不新增抽象层；仅迁移与补齐，符合。
- **反抽象**：不引入新 wrapper 体系；044 桥接沿用，符合。
- **集成优先**：每 Wave 编译/构建即集成验证，符合。

### 逐条宪法合规
- 桌面端零改动：✅（D4）
- wailsjs 禁改：✅（D3）
- 用户可见数据 user_id=0：✅（D2 保护）
- 认证/权限档：✅（01b 锁定）
- 提交精确清单/禁 stash：✅（沿用铁律）

### 违规说明
无。

## 复杂性追踪

- 304 文件 / 105 冲突 / 9 个新域服务 / 151+ import 迁移 → 复杂性集中在 Wave 0（架构层）与 Wave 3（前端 import 解析）。
- 缓解：3-way merge 自动消解大部分；冲突脚本分类；编译门分批拦截。

## 2. 数据流 / 架构图

```
origin/dev (60 commits)
        │ 3-way merge (base=b79d582)
        ▼
[Wave 0] Go 架构层：域服务拆分 + 包路径迁移 → go build 门
[Wave 1] Go 功能层：K线订单流/筹码缓存 + AI 工具 + 隔离补丁迁移 → go build 门
[Wave 2] Web 接线层：handlers/server/bridge 集合差补齐 → go build 门
[Wave 3] 前端层：composables 拆分 + 域 import alias + 新组件 → vite build 门
[Wave 4] 视觉冒烟：行情/首页/设置 + 新功能页面 → 截图门
        ▼
dist 换装 → go-stock-web.exe 重建 → canary
```

## 3. 关键状态机

无新增状态机。

## 4. ADR 索引

- ADR-044-01：3-way merge + 并存桥接（沿用）
- ADR-045-01：Web VIP 只认 users 表（d92c98e 本批保护）
- ADR-045-02：域 import 经 alias→bridge，不生成第二套绑定

## 5. 风险

- R1 wailsjs 域 import alias 解析（AC-5）— 高
- R2 新缓存表迁移/写锁（AC-7）— 中
- R3 赞助码同步与 Web VIP 口径冲突（AC-9）— 高
- R4 105 冲突中隔离/VIP/布局保护项被覆盖（AC-3）— 高
- R5 GitNexus 索引不可用（已降级符号差）— 低

## 6. 不在范围

见 01-analysis.md「范围切分 v2/out」：外部 WS 服务端、圣诞特效视觉、依赖升级、桌面行为改动、wailsjs 生成物手改。

## 7. 测试策略

- 每 Wave：`go build ./...` + `go vet ./...`
- 全量后：vite build（真实，非 lint）+ 隔离测试 + 四层集合差脚本
- 视觉：playwright + chrome，行情页截图（L-84）、VIP /sponsor/info 实测
- DB：Web 冷启动 + sqlite3 表清单

## 8. 部署与运维

Web 二进制 `go build -o go-stock-web-045.exe ./web/`；dist 换装备份 `dist-old-045`；canary 端口 `GO_STOCK_WEB_PORT`（非 8080）；8080 用户实例勿动。

## 9. 架构沉淀建议

### 9.1 新增可复用抽象
无（本批为迁移批次）。

### 9.2 项目级技术决策
域 import 经 alias→bridge 的 Web 适配口径（ADR-045-02）。

### 9.3 跨模块契约
无新增（沿用 handlers→server→bridge→组件四层）。

### 9.4 依赖升级
上游 gotdx 升级（D2 功能层带入）；前端依赖升级推迟（v2）。

### 9.5 禁动清单变化
无。
