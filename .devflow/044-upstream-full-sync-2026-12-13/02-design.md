# DESIGN: 044-upstream-full-sync

- **Req ID**: `044-upstream-full-sync-2026-12-13`
- **创建日期**: `2026-12-13`
- **版本**: `v1.0`
- **template-version**: `v1.0.0`
- **状态**: `待确认`
- **关联**: `@.devflow/044-upstream-full-sync-2026-12-13/01-analysis.md`、`@.devflow/044-upstream-full-sync-2026-12-13/01b-context.md`
- **作者**: AI（Architect 角色）+ 人工 review

---

## 0. 技术栈选定

- **选定**：方案 1 — 全量跟随上游架构（含 backend/data 子包拆分）
- **前端**：Vue3 + NaiveUI + Vite（沿用，跟随上游 UI 改动）
- **后端**：Go + Gin（internal/handlers）+ eino v0.9.18（不升级）
- **数据库**：SQLite（GORM），单文件，schema 跟随上游修复（modernc 时间格式 / FollowedFund 关联名）
- **部署**：Web（`go build ./web/`）+ 桌面 Wails（不改动）
- **关键依赖**：eino v0.9.18 / chromem / GORM / lightweight-charts v5
- **理由**：用户 12-13 明确「上游有架构重构，则下游跟着使用上游的最新代码」；跟随架构可消除两套包结构的长期同步成本（AC-1/AC-2）。
- **明确排除**：①功能优先跳过架构（用户已否决）②直接 merge origin/dev（违反不 merge 铁律 + 会覆盖隔离补丁）。

---

## 0.5 既有架构对齐（brownfield 必填）

### 0.5.1 本次需求 触碰的既有模块

```
触碰模块（git diff 实测清单）：
- backend/data/* （175 A / 88 D / 119 M / ~100 R）— 拆分为 22 子包
- backend/agent/* （agent.go/api/compact/token 预算/工具压缩/工具拆分）
- backend/agent/tools/* （26 M + 14 A）
- backend/localapi/* （21 A，新增 REST+MCP）
- backend/models/* （10 A）
- backend/db/* （3 A）
- internal/handlers/*、internal/webserver/server.go（Web 接线）
- frontend/src/components/* （设置页/资讯解读/图表/菜单等 UI）
- frontend/src/services/wails-bridge.js（Web bridge）
- go.mod（可能需要依赖升级）

新增模块：
- backend/data/{assistant,browser,code,crawler,eastmoney,fund,futures,httpclient,iwencai,kline,llm,markdown,news,notify,search,signal,sponsor,stock,tdx,textutil,toolkit,tools}
- backend/localapi/*、backend/agent/compact/*

禁动清单（铁律，AI 不许碰）：
- frontend/wailsjs/（Wails 生成物）
- 桌面专用入口的桌面行为（app.go main 包中桌面语义部分）
- 用户可见数据 user_id=0 共享口径
```

### 0.5.2 既有抽象沿用对照表

| 本次需要 | 既有有没有？路径 | 决定 |
|---|---|---|
| 数据访问抽象 | `backend/data/` 平铺包 | **迁移**到上游 22 子包结构（用户决策）|
| 用户过滤唯一入口 | `backend/data/user_filter.go` `ApplyUserFilter` | 保留唯一性，随包迁移 master 副本 |
| 工具缓存 | `backend/agent/tools/data_tools_cache.go` | 保留语义，跟随上游拆分重组 |
| Agent 工具层鉴权 | `agentUserID(ctx)` + `NewDataToolWrapperWithCtx` | 沿用到新工具结构 |
| AI 配置隔离 | `ResolveAIConfigForUser` / `ai_config_sharing.go` | 保留，跟随 `llm` 子包调整 import |
| Web bridge | `frontend/src/services/wails-bridge.js` | 沿用，补新增能力 export |
| 定时任务 | 桌面 `app.go` / Web `scheduler.go` 双向一致 | 沿用，新增 cron 按上游同步 |

### 0.5.3 沿用模式 vs 引入新模式

```
- 数据分包：**引入上游新结构**（用户决策：跟随架构；理由：消除双包结构长期成本）
- 用户隔离：**沿用** ApplyUserFilter 唯一入口 + 私有优先共享回落，逐 hunk 迁移到新包
- 三层接线：**沿用** handlers→server→bridge 集合差纪律
- 桌面/生成物：**沿用** 禁改铁律
- 编译验证：**沿用** go build ./... 全量门
```

---

## 1. 决策清单

| # | 决策 | 备选 | 选择理由 | 取舍代价 |
|---|---|---|---|---|
| D1 | 全量跟随上游架构（含 22 子包拆分）| 功能优先跳过架构 | 用户 12-13 原话；消除双包结构 | 需迁移 108 处 import + 隔离补丁搬迁 |
| D2 | 隔离补丁逐 hunk 迁移到新包 | 放弃隔离/整文件覆盖 | 保住 dev-web 核心价值（AC-3）| 人工合并工作量大 |
| D3 | A/B/C/D 四层分类处理 498 文件 | 逐个 cherry-pick | 已沉淀 8 批的成熟方法 | 需逐文件判定层级 |
| D4 | 无隔离补丁的纯新增/重命名文件直接 checkout 上游 | 全部手工合并 | 保证字节等同、减少误差 | 需精确识别「无补丁」集 |
| D5 | 桌面根包/生成物跳过 | 一起改 | 铁律 | 桌面新能力可能不同步（可接受）|
| D6 | 不直接 merge origin/dev | merge | 会覆盖隔离 + 违反铁律 | 需手工同步 67 提交内容 |
| D7 | 隔离补丁搬迁后跑源码守卫 + 定向测试 | 仅编译 | 编译无法发现语义回退 | 测试时间长 |

---

## 宪法检查

### Phase -1: 实现前门禁

#### 简单性门禁 (Article VII)
- [x] 使用 ≤3 个项目？— 是（Web 后端 + 前端 + 隔离补丁集，均为既有项目）
- [x] 没有过度设计？— 是（跟随上游既有架构，不引入新抽象）

#### 反抽象门禁 (Article VIII)
- [x] 直接使用框架？— 是（沿用 Gin/GORM/eino）
- [x] 单一模型表示？— 是（跟随上游数据模型）

#### 集成优先门禁 (Article IX)
- [x] 契约已定义？— 是（API 响应格式/三层接线口径不变）
- [x] 契约测试已编写？— 是（隔离守卫测试 + 三层集合差）

### 逐条宪法合规

| 宪法条款 | 检查项 | 通过? | 原因 |
|---|---|---|---|
| Article I (库优先) | 功能先作为独立库存在 | ✅ | 跟随上游分包即库化 |
| Article II (CLI 接口) | 库暴露 CLI 接口 | ✅ N/A | 内部工具 |
| Article III (测试先行) | 测试在实现前编写 | ✅ | AC→测试策略已定义 |
| Article VII (简单性) | ≤3 个项目 | ✅ | 见上 |
| Article VIII (反抽象) | 直接使用框架 | ✅ | 见上 |
| Article IX (集成优先) | 契约已定义 | ✅ | 见上 |

### 违规说明
无违规。

---

## 复杂性追踪

| 违规项 | 为什么需要 | 被拒绝的更简方案及原因 |
|--------|-----------|----------------------|
| 引入 22 个子包（远超"简单"） | 用户明确要求跟随上游架构 | 「功能优先跳过架构」被用户 12-13 否决；保留双包结构会复利式增加同步成本 |

---

## 2. 数据流 / 架构图

```
上游 origin/dev (b79d582)
   │  git diff e8a646f..origin/dev (67 commits / 498 files)
   ▼
分层判定 (A/B/C/D)
   ├── A 层：纯新增 / 无补丁重命名 → checkout 上游（字节等同）
   │        例：backend/agent/compact/*、backend/localapi/*、22 子包中的无补丁文件
   ├── B 层：有隔离补丁的文件 → 3-way 手工合并到新包路径
   │        例：prompt_template_api.go(+167) → assistant/、openai_api.go(+45) → llm/
   │             data_tools_cache.go / data_tools_wrapper.go / user_filter.go
   ├── C 层：Web 接线 → handlers/server/bridge 补 export/route
   │        例：新增 handler 的 Web 路由、bridge 新增 export
   └── D 层：桌面专用/生成物 → 跳过
            例：app.go 桌面入口、frontend/wailsjs/、docs/

隔离补丁迁移验证：
   ApplyUserFilter 唯一入口 ──► 新包 master 副本
   ResolveAIConfigForUser / ResolvePromptTemplateForUser ──► 私有优先共享回落
   agentUserID(ctx) + fail-closed 写门控 ──► 工具层第二鉴权面
   缓存键含 userID + 写后失效 + 私有读 TTL=0 ──► 工具缓存
        │
        ▼
   go build ./... (全量编译门) + go test 隔离守卫 + 三层集合差
```

---

## 3. 关键状态机（如有）

N/A（本批为代码同步，无新增业务状态机）。

## 4. ADR 索引

可逆性低的决策单独记录：
- `ADR-D1`: 全量跟随上游架构 — 理由见 D1，代价 108 import 迁移 + 补丁搬迁；回滚=回退到 043 检查点 `8d4646b`
- `ADR-D2`: 隔离补丁逐 hunk 迁移 — 回滚代价高（语义回退风险），故配源码守卫

## 5. 风险

| # | 风险 | 影响 | 概率 | 缓解 |
|---|---|---|---|---|
| R1 | 上游包拆分使 108 处 import 失效 | 编译失败 | 高 | 批量 import 重写 + `go build ./...` 全量门逐轮收敛 |
| R2 | 隔离补丁在搬迁中丢失/语义回退 | 跨用户数据串味 | 中 | 逐 hunk 合并 + 源码守卫 grep + 定向隔离测试（AC-3）|
| R3 | 上游新增 local REST+MCP 引入新写入口 | 鉴权边界破坏 | 中 | 仅同步代码不对外开放（D-API-1）+ Phase6 安全审查 |
| R4 | 前端 UI 大量改动与 Web 重写版冲突 | 白屏/功能回退 | 中 | Web 重写文件按 hunk 合并 + vite build + 浏览器冒烟 |
| R5 | 桌面入口 service 拆分影响桌面构建 | 桌面端回归 | 低 | 桌面专用入口跳过 + 桌面构建入口审查（AC-5）|
| R6 | 498 文件手工同步工作量超预期 | 批次过长/遗漏 | 高 | Wave 分批 + 逐文件清单 + 集合差兜底（AC-1）|

> 含实现风险（R1/R4）/ 上线风险（R3/R5）/ 长期债务（R2/R6）各一条。

## 6. 不在范围

- 桌面端行为改动（铁律）
- `frontend/wailsjs/` 生成物改动（铁律）
- 用户可见数据 userID 私有化（保持 user_id=0 共享）
- 上游未竟测试失败项修复（登记 v2）
- 生产 `frontend/dist` 重建部署（视前端改动量在 Phase 7 决定）
- local REST+MCP 对 Web 的对外暴露与安全审计（登记 v2）

---

## 7. 测试策略

- **测试类型**：编译门 + 单元/隔离守卫测试 + 三层集合差 + 前端构建 + 源码守卫
- **测试框架**：Go testing（`go test`）、Vite build、grep/符号集合差
- **覆盖率目标**：隔离守卫 100% 关键面（编译 + 定向测试）；AC 覆盖率 ≥90%
- **关键测试场景**（对应 AC）：
  - AC-1：逐文件四层分类清单完整性
  - AC-2：`go build ./...` 退出码 0
  - AC-3：`TestPromptIsolation041|Test.*Isolation|Test.*Cache|Test.*Proxy` + 源码守卫
  - AC-4：handlers→server→bridge→组件 集合差为 0
  - AC-5：`git diff -- frontend/wailsjs/` 为空
  - AC-6：`vite build --outDir dist-check-044`
  - AC-7：文档变更留痕
- **Mock/Stub 策略**：网络型测试（live/真实端点）不纳入验证集（沿用历史 018 口径）
- **CI 集成**：本地手动执行，命令写入 05-test-report.md

---

## 8. 部署与运维

- **部署方式**：Web `go build -o go-stock-web.exe ./web/`；`GO_STOCK_WEB_PORT` 指定端口
- **环境变量**：`GO_STOCK_SHELL_READONLY`（Web 默认只读，043 语义）、JWT 相关
- **健康检查**：登录页冒烟 / API `/api/v1/public` 可达
- **日志/监控**：沿用现有
- **回滚策略**：043 检查点 `8d4646b` + 每 Wave 前 `git diff` 快照；回退 `git reset --hard 8d4646b`（用户确认后）
- **数据迁移**：跟随上游 schema 修复（modernc 时间格式 / FollowedFund 关联名），GORM AutoMigrate，无破坏性迁移

---

## 9. 架构沉淀建议

### 9.1 新增的可复用抽象（建议 append 到 CONTEXT 「既有抽象索引」段）

| 路径 | 能力 | 触发场景 | 复用建议 |
|---|---|---|---|
| `backend/data/*` 22 子包 | 数据层按域分包 | 跨域数据访问 | 后续所有数据访问按域 import 子包，不再平铺 |

### 9.2 新增 / 改变的项目级技术决策

| 决策 | 取值 | 影响范围 | 推翻代价 |
|---|---|---|---|
| 数据层分包结构 | 22 域子包（跟随上游） | 所有 backend/data 引用 | 高（回归平铺需重做同步） |

### 9.3 新增 / 修改的跨模块契约

```
- backend/data 平铺包 → 22 子包：所有 import go-stock/backend/data 的调用点需改域路径
- local REST+MCP 接口（backend/localapi/*）：本批仅代码同步，不暴露
- 隔离补丁 master 副本随包迁移，ApplyUserFilter 仍为唯一入口
```

### 9.4 新增 / 升级的依赖

| 包 | 版本 | 用途 | 是否替换既有 |
|---|---|---|---|
| 依 go.mod 上游 diff 决定 | — | — | 跟随上游，不主动升级 eino |

### 9.5 禁动清单变化

```
- 新增禁动：backend/data/* 迁移后不得在平铺根包新增文件（除非确属跨域共享）
- 解禁：无
```

---
