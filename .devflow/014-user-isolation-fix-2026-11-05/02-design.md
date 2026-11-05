# DESIGN: 014-user-isolation-fix-2026-11-05

- **Req ID**: `014-user-isolation-fix-2026-11-05`
- **创建日期**: `2026-11-05`
- **版本**: `v1.0`
- **template-version**: `v1.0.0`
- **状态**: `已确认`
- **关联**: `@.devflow/014-user-isolation-fix-2026-11-05/01-analysis.md`、`@.devflow/013-user-isolation-audit-2026-11-05/audit-report.md`
- **作者**: AI（Architect 角色）+ 人工 review

---

<!-- 必填段落清单
1. 0. 技术栈选定
2. 0.5 既有架构对齐（brownfield 必填）
3. 1. 决策清单
4. 宪法检查
5. 复杂性追踪
6. 2. 数据流 / 架构图
7. 3. 关键状态机（如有）
8. 4. ADR 索引
9. 5. 风险
10. 6. 不在范围
11. 7. 测试策略
12. 8. 部署与运维
13. 9. 架构沉淀建议
-->

## 0. 技术栈选定

- **选定**：沿用现有栈，**零新增依赖**（R7.1：变栈视为开启新需求）
- **后端**：Go 1.21+ ｜ Gin ｜ GORM v1.25 + `gorm.io/driver/sqlite` + `modernc.org/sqlite`（纯 Go，无 CGO）
- **前端**：Vue 3.5.33 + NaiveUI + Vite ｜ Pinia ｜ `services/wails-bridge.js` 桥接层
- **新增文件（仅 3 类）**：
  1. `backend/data/user_filter.go` — 统一用户过滤助手 + 敏感字段投影
  2. `backend/data/user_filter_test.go` — 字段名单守卫测试
  3. `tools/fix-user-isolation/main.go` — 存量清洗命令
  4. `tools/isolation-verify/main.go` — 越权用例验证器（Go 内置 `net/http/httptest`）
- **不引入**：任何新的 ORM 扩展、HTTP 客户端、测试框架

## 0.5 既有架构对齐（brownfield 必填）

| 既有约束 | 本设计的对齐方式 |
|---|---|
| **桌面端不改动**（项目宪法硬约束） | ① 不改 `backend/data/settings_api.go` 的 `Settings` 结构体字段与 json tag；② 脱敏在 **Web handler 层**用投影函数实现，桌面端 `GetConfig` 走原路径不受影响；③ 所有新增 userID 参数一律 **userID=0 时保持原行为**（桌面单用户语义） |
| `userID=0` 不过滤 / `userID>0` 过滤 | 统一助手 `ApplyUserFilter(q, userID)` 内部 `if userID > 0 { Where("user_id = ?", userID) }`，与既有 `applySignalUserFilter`（`backend/data/signal_record_api.go:171-176`）**完全同构** |
| **禁改 `frontend/wailsjs/`**（Wails 生成物） | 前端只改 `frontend/src/services/wails-bridge.js`、`frontend/src/utils/auth.js`、`frontend/src/components/layout/WebLayout.vue`、`frontend/src/views/settings.vue` |
| **禁 `git stash` / 提交必须精确清单** | 本批次全程不 stash；提交用 `git add -- 精确文件清单` |
| **三处成对集合差检查**（012 血泪） | 新增/修改 handler 后，必须核对 `internal/handlers` → `server.go` 路由 → `wails-bridge.js` 导出 三处 |
| 已有正确实现是死代码 | `services/trading_service.go:613` `CheckFrequentTradingWithUser` 已正确 → 本批次**改调用点**而非重写 |
| SSRF 校验已存在但不可跨包 | `isSSRFBlockedHost`/`isPrivateIP` 在 `internal/handlers/web_handler.go:756-798` 未导出 → 搬到 `backend/security` 导出，`internal/handlers` 改为调用新位置（**保留原函数名做薄包装，避免改动 5 个既有调用点**） |
| SQLite 专有语法已在迁移中 | `internal/migrations/web_migrations.go:62` 用 `pragma_table_info` → 新增迁移**沿用同一套 `migrateMissingColumns` 模式**（该文件已有 MySQL 不兼容的既存事实，列为遗留风险） |

### 0.5.1 本次需求 触碰模块 + 新增模块

> 这是 Phase 3 任务 `write_files` 的**唯一合法边界**（R7.3）。超出此范围的写入在 4-dev 步骤 5 verify 会被拦截。

**新增文件（4 个）**：
- `backend/data/user_filter.go`
- `backend/data/user_filter_test.go`
- `tools/fix-user-isolation/main.go`
- `tools/isolation-verify/main.go`

**触碰模块（按目录）**：
- `backend/data/` — `settings_api.go`（脱敏复制 + 留空保护）、`stock_data_api.go`（写路径 user_id）、`prompt_template_api.go`、`stock_group_api.go`、`fund_data_api.go`、`ai_assistant_api.go`
- `backend/models/` — `models.go`、`signal_trade_record.go`（补 UserID / 复合索引）
- `backend/security/` — `crypto.go`（fallback key）、新增 SSRF 导出
- `backend/services/` — `trading_service.go`（仅核对，不改语义）
- `backend/agent/` — `cron_task_api.go`、`daily_review_api.go`、`morning_strategy_api.go`、`user_profile_learner.go`、`agent_context.go`、`agent_api.go`、`agent.go`、`agent_feedback_api.go`
- `internal/handlers/` — `setting_handler.go`、`ai_handler.go`、`web_handler.go`、`okx_handler.go`、`admin_handler.go`、`plaza_handler.go`
- `internal/webserver/` — `server.go`（路由收口）
- `internal/migrations/` — `web_migrations.go`（补列 + 复合索引）
- `frontend/src/services/` — `wails-bridge.js`（仅存储 key 命名空间相关导出）
- `frontend/src/utils/` — `auth.js`
- `frontend/src/components/layout/` — `WebLayout.vue`
- `frontend/src/views/` — `settings.vue`（若存在；否则在 `frontend/src/components/` 下定位设置页组件）

**禁动清单（不得写入）**：
- `frontend/wailsjs/**`
- `frontend/dist/**`
- `backend/data/settings_api.go` 中 `Settings` 结构体的字段定义与 json tag（只改函数体）
- `app.go` / `main.go` 的桌面端业务分支
- `go.mod` / `go.sum`

## 1. 决策清单

| # | 决策 | 选择 | 备选与否决理由 |
|---|---|---|---|
| D1 | 密钥脱敏落点 | **Web handler 层白名单投影**（`data.ToPublicSettingConfig`） | 否决「改 `Settings` json tag」：桌面端 Wails 绑定同消费该结构，会导致桌面端保存设置时清空密钥；否决「黑名单」：新增敏感字段会默认泄露，**白名单默认安全** |
| D2 | 白名单完整性保障 | **编译期守卫测试**：`settings_public_test.go` 用反射遍历 `Settings` 全部字段，断言每个字段要么在公开白名单、要么在敏感黑名单中，新增字段未登记则**测试失败** | 否决「人工 review」：字段新增是高频动作，必须机器拦 |
| D3 | 全局配置继承 | **只复制非敏感字段**（`GetSettingConfigByUserID` 中 `*settings = *defaultSettings` 改为按白名单逐字段拷贝） | 否决「保留整行复制」：这是 P0 泄露直接成因 |
| D4 | 密钥写入语义 | **留空 = 不修改**：`UpdateConfigByUserID` 对敏感字段做「空值跳过」 | 否决「空值即清空」：前端整份回写会误删用户自有密钥 |
| D5 | 用户过滤助手位置 | **`backend/data/user_filter.go` 导出 `ApplyUserFilter(q *gorm.DB, userID uint) *gorm.DB`** | 否决「只在 handler 层」：data 层与 agent 层绕过 handler（割裂 C），助手必须最底层；否决「放 internal/middleware」：data 层不能 import internal 层 |
| D6 | 写路径 userID 传递 | **函数签名强制带 `userID uint`，函数内部赋值**（`SaveSignalRecords` 已是此形态，见 `signal_record_api.go:66-73`） | 否决「靠调用方预置」：013 证明这是漏写根因 |
| D7 | `DELETE /signals/trades` | **移到 `globalAdmin` 分组**（`server.go:190-191`），同时给 `signal_trade_record` 补 `UserID` 字段 | 否决「仅加 where 条件」：该表是全站级信号流水，语义上就是 admin 数据，普通用户本就无权清空 |
| D8 | MCP 读侧凭据 | **读路由移入 `mcpAdmin` 分组**（`server.go:413-414`），写侧已在其中 | 否决「响应字段剥离」：MCP 配置是全局共享资源，普通用户无查看理由 |
| D9 | `custom_strategies` 写 | **移入 admin 分组**，同时补 `UserID` 字段（读写按 user_id） | 否决「只补 user_id 不收口」：公共策略池由 admin 维护更合理 |
| D10 | Cron SSRF | **`backend/security` 导出 `IsSSRFBlockedHost`，`executePromptPlazaSync` 在使用 `params.ApiBase` 前校验**；`TaskType` 加白名单校验 | 否决「在 handler 层校验」：`Params` 是 JSON 字符串，创建时校验一次不够，执行时仍需校验（参数可被 UPDATE 改） |
| D11 | Cron 归属 | `ChatRequest.UserID = task.UserID`（字段已存在 `backend/agent/agent_api.go:150`） | — |
| D12 | 频繁交易侧信道 | **handler 改调 `services.CheckFrequentTradingWithUser(code, userID)`**（正确实现已存在） | 否决「在 data 层加过滤」：会造成桌面/服务层双实现 |
| D13 | 8 张表补 user_id | 模型加 `UserID uint \`gorm:"index"\`` + `internal/migrations/web_migrations.go:15-28` 数组补 8 张表名 | — |
| D14 | 唯一索引冲突 | `daily_reviews.reviewDate` / `morning_strategies.strategyDate` 的**单列 uniqueIndex 改为复合** `(user_id, review_date)`，并写迁移**删旧索引建新索引** | 否决「只加 user_id 不改索引」：否则 B 用户当天无法生成报告（013 已确认此缺陷） |
| D15 | Agent 侧跨用户读取 | `daily_review_api.go` / `morning_strategy_api.go` 的交易记录来源改走 **services 层带 userID 的实现**；`user_profile_learner.go` 的交易数据同样改走 services 层 | 否决「在 data 层补过滤」：data 层 `GetTradingRecordList` 被桌面端共用，改签名影响面大 |
| D16 | 文件型隔离 | 新增 `agent.UserRootDir(userID uint) string` → `root/users/{userID}/`；**userID=0 时返回原 root**（桌面端零影响） | 否决「改 `RootDir()` 签名」：18 处包内调用 + 2 处外部调用，改签名波及 Agent 全链路；新增函数只让需要隔离的域改用 |
| D17 | 用户画像路径 | `user_profile_learner.go:51` 与 `agent_context.go:113` **两处手工重复拼接**都要改 | 单改一处会导致读写的不是同一个文件 |
| D18 | 存量清洗 | `tools/fix-user-isolation`：默认 dry-run，`--apply` 前自动备份库 | 否决「服务启动时自动清洗」：生产数据不可由服务自动改写 |
| D19 | 孤儿 AI 配置 | `user_id IS NULL` 的 `ai_config` 行归位到 `user_id=0` | 否决「删除」：这些是管理员的真实付费配置，删了等于丢密钥 |
| D20 | 已扩散密钥 | 清洗时**只清空「与全局行逐字节相同」的副本**，用户自己配的（不同于全局的）保留 | 否决「一律清空用户行密钥」：会误删用户私有配置 |
| D21 | 登出吊销 | `WebLayout.vue:135` 改为 `await apiService.logout()`（`api.js:109` 已实现）后再 `Auth.clearToken()` | — |
| D22 | 前端存储命名空间 | `auth.js` 增加 `forUser(userId)` 前缀生成器；**token 与 user_info 保持全局键**（多标签页需共享会话），**业务偏好类缓存**按用户命名空间 | 否决「token 也命名空间化」：会导致多标签页互相踢下线；业务偏好键才是跨用户串味的主因（34 个 key 中 20+ 个是偏好类） |
| D23 | `PermissionRequired` | **不启用**（全仓零使用，启用会与现有 `AdminRequired` 双轨且需重定义权限矩阵） | 改为：修 `admin_handler.go` 的自我提权/越权（AC-21），`PermissionRequired` 列为遗留 |
| D24 | `crypto.go` fallback key | 改为 **32 字节**，且 fallback 分支复用 `getKey()` 已有的归一化逻辑（22-31 行） | 否决「只改常量长度」：环境变量分支有归一化，fallback 分支没有，两条路径行为应一致 |
| D25 | 验证载体 | `tools/isolation-verify/main.go`（Go，`httptest` 起真实 server + 隔离 DB），产出 JSON + 文本报告 | 否决「pytest」：项目无 python 依赖；否决「go test」：需要真实端口与 DB 隔离，命令行程序更可控 |

## 宪法检查

| 宪法条款 | 检查结论 |
|---|---|
| 桌面端不改动 | ✅ `Settings` 结构体零改动；新增 userID 参数一律 0 值保持原行为；`RootDir()` 保留，新增 `UserRootDir()` |
| 禁改 `frontend/wailsjs/` | ✅ 本批次不触碰该目录 |
| 禁 git stash | ✅ 全程不用 stash；文件备份用 python `shutil.copy2` 到 gitignored 目录 |
| 提交必须精确清单 | ✅ `git add -- <file>` 逐项，不用 `git add -A` |
| 三处成对集合差检查 | ✅ Phase 5 的 `STATIC-05`：新增/改动的 handler 必须同时出现在 `server.go` 路由与 `wails-bridge.js` |
| 不改 DB 引擎 | ✅ 保持 SQLite；MySQL 适配另立批次 |
| 不引入新依赖 | ✅ 仅标准库 |
| 用户确认过的决策不得擅自变更 | ✅ D1/D2/D18/D16 严格按用户确认的四个选项落地 |

**结论**：通过。

## 复杂性追踪

| 新增复杂度 | 引入位置 | 消解手段 |
|---|---|---|
| 白名单投影 DTO | `backend/data/user_filter.go` | 守卫测试 `settings_public_test.go` 反射断言字段全覆盖 |
| 新增 userID 参数（函数签名变化） | 自选股/提示词/分组/基金/复盘/策略/画像/报告归档 | 全部提供 `userID=0` 的桌面兼容路径；调用链逐层改造时同步更新 |
| 新增 `UserRootDir` | `backend/agent/agent.go` | 只让 4 个高私有度域改用，其余保持 `RootDir()` |
| 复合唯一索引迁移 | `internal/migrations/web_migrations.go` | 迁移函数幂等：检测旧索引 → DROP → CREATE；SQLite 语法 `DROP INDEX IF EXISTS` |
| 清洗脚本 | `tools/fix-user-isolation/main.go` | dry-run 默认 + 自动备份 + 可重复执行（幂等） |
| 验证器 | `tools/isolation-verify/main.go` | 隔离 DB + 独立端口 + 一次性清理 |

**净增复杂度**：可控。所有新增点都遵循「userID=0 时行为不变」这一单一规则，使桌面端回归面为零。

## 2. 数据流 / 架构图

### 2.1 修复后的请求链路（Web 端）

```
浏览器
  │  Authorization: Bearer <JWT>
  ▼
gin: protected group (AuthRequired)         ← 身份层（013 评级 A，无需改）
  │  ctx: userID (uint, 服务端解析)
  ▼
handler 层  ────────────────────────────────────────┐
  │ ① 取 userID = middleware.GetUserIDFromContext(c) │
  │ ② 敏感响应走 data.ToPublicSettingConfig(cfg)    │ ← 新增：白名单投影
  │ ③ 写操作补 AdminRequired（路由层）               │
  ▼                                                 │
data 层  ────────────────────────────────────────┐  │
  │ ① ApplyUserFilter(q, userID)  ← 新增统一助手  │  │
  │ ② 写函数签名带 userID，内部强制赋值              │  │
  │ ③ 敏感字段：留空=不修改                        │  │
  ▼                                                │  │
GORM (SQLite)                                      │  │
                                                    │  │
admin 层                                            │  │
  │ globalAdmin / mcpAdmin / skillAdmin            │  │
  ▼                                                │  │
backend/agent 层 ─────────────────────────────────┘  │
  │ ① 复盘/盘前：交易记录走 services 层（带 userID）  │
  │ ② cron：执行前校验 apiBase + TaskType 白名单      │
  │ ③ 文件：UserRootDir(userID) → root/users/{id}/   │
  ▼
```

### 2.2 配置三分类模型（本次核心）

```
┌─────────────────────────────────────────────────────────────┐
│ Settings 表（存储不变，结构不变）                            │
├──────────────┬──────────────────────┬───────────────────────┤
│ 运行时全局    │ 用户私有             │ 机密凭据               │
│ user_id=0    │ user_id>0            │ 散布在两类行中         │
│ 只 admin 可读 │ 仅本人可读写          │ 永不进入普通用户响应    │
├──────────────┴──────────────────────┴───────────────────────┤
│ 响应投影：ToPublicSettingConfig(cfg)                          │
│   ├─ 白名单字段 → 原值输出                                    │
│   ├─ 敏感字段   → 删除 + 输出 xxxConfigured: bool              │
│   └─ 新增字段   → 默认不输出（白名单默认安全）                  │
│ 守卫测试：反射断言 Settings 全部字段已登记                     │
└─────────────────────────────────────────────────────────────┘
```

### 2.3 文件型隔离路径模型

```
root/                              ← RootDir()（桌面端保持不变）
├─ skills/                         ← 全局共享（技能是公共资产，不拆）
├─ memory/
│  ├─ user_profile.md              ← 桌面端（userID=0）
│  ├─ 2026-11-05/                  ← 桌面端报告归档
│  └─ users/
│     ├─ 5/                        ← UserRootDir(5)
│     │  ├─ memory/user_profile.md
│     │  └─ memory/2026-11-05/
│     └─ 8/
│        ├─ memory/user_profile.md
│        └─ memory/2026-11-05/
└─ knowledge/                      ← 知识库：暂不拆（共享知识是产品特性）
```

**迁移规则**：旧的 `memory/user_profile.md` 与 `memory/YYYY-MM-DD/` 无法自动判定归属 → 保留在原位作为**公共兜底**，用户首次产生新数据后写入自己的目录；读取时「先读用户目录，无则回退公共目录」。

## 3. 关键状态机（如有）

### 3.1 密钥配置的「读取 → 编辑 → 保存」状态机

```
[服务端持有真值]
   │ GET /config
   ▼
[响应只含 xxxConfigured 布尔]  ──用户不改动──→ [保存：不下发密钥字段] ──→ [服务端真值不变]
   │
   └─ 用户输入新密钥 → 前端只在该字段有值时下发 → 服务端仅对「非空」字段执行更新
```

**关键不变式**：`服务器存储的密钥值` 只可能被「用户显式输入了新值」改变，不可能被「空值/未下发」改变。

### 3.2 清洗脚本状态机

```
DRY_RUN ──(无参数)──→ 打印变更清单（表/行数/字段/前后值掩码）──→ 退出，DB 零写入
   │
   └──(--apply)──→ ① 备份 DB 文件（带时间戳）──→ ② 逐项事务执行 ──→ ③ 输出结构化报告
                                                          │
                                                          └─ 任一步失败 → 回滚该事务 + 保留备份 + 非零退出码
```

## 4. ADR 索引

| ADR | 标题 | 状态 | 位置 |
|---|---|---|---|
| ADR-001 | 配置三分类模型（全局 / 用户私有 / 机密）与白名单投影 | Accepted | 本文件 §1 D1-D4 |
| ADR-002 | 统一用户过滤助手下沉至 data 层 | Accepted | 本文件 §1 D5-D6 |
| ADR-003 | SSRF 校验函数迁至 `backend/security` 并导出 | Accepted | 本文件 §1 D10 |
| ADR-004 | 文件型存储路径模型引入 userID 层 | Accepted | 本文件 §1 D16-D17 |
| ADR-005 | 存量脏数据用独立清洗命令处理，服务启动零自动改写 | Accepted | 本文件 §1 D18-D20 |
| ADR-006 | 越权写路由收口至 admin 分组而非仅加 user_id | Accepted | 本文件 §1 D7-D9 |
| ADR-007 | 桌面端零改动约束的落地手法（userID=0 保持原行为） | Accepted | 本文件 §0.5 |

## 5. 风险

| # | 风险 | 概率 | 影响 | 缓解 |
|---|---|---|---|---|
| R1 | **前端整份回写把脱敏后的空值落库**，导致用户自有密钥被清 | 中 | 高 | 服务端「留空=不修改」是最终防线；前端只下发有值字段；IV-04 验证 |
| R2 | 脱敏后前端设置页显示异常（用户看不到自己配的密钥） | **高** | 中 | 前端改为「已配置/未配置」标签 + 空输入框 + 提示「留空表示不修改」；IV-05 验证 |
| R3 | `daily_reviews` 复合索引迁移在旧 SQLite 库上失败 | 中 | 中 | 迁移函数幂等 + 失败不阻断启动 + 清洗脚本可手工重跑；SQL-09 验证 |
| R4 | 给 8 张表加 `user_id` 后历史行全为 0，Web 用户看不到自己的历史数据 | **高** | 中 | 历史行归属无法自动判定 → 归 `user_id=0`；清洗报告列出待人工确认项；前端对「无归属数据」给明确提示 |
| R5 | `UserRootDir` 改造波及 Agent 调用链，遗漏某处导致画像读写不一致 | 中 | 高 | 路径拼接只有 2 处手工重复（`user_profile_learner.go:51`、`agent_context.go:113`），两处**同时**改；IV-23 验证 |
| R6 | `signal_trade_record` 移入 globalAdmin 后，桌面端 Web 用户失去该功能 | 低 | 中 | 桌面端 Wails 绑定路径不变（`app.go` 不受影响）；仅 Web 路由收口 |
| R7 | 清洗脚本误删用户私有密钥 | 低 | **高** | 只清空「与全局行逐字节相同」的副本；`--apply` 前强制备份；dry-run 默认 |
| R8 | `check-frequent` 改走 services 后，7 天 5 次上限检查丢失（data 层有，services 层无） | 中 | 低 | 验收时确认该上限是否为产品要求；若需要，在 services 版补齐（保持两端语义一致） |
| R9 | 验证器起真实 server 时与运行中的 Web 实例抢端口 | 中 | 低 | 验证器用 `httptest` 随机端口 + 独立 DB 副本，不依赖固定端口 |
| R10 | `crypto.go` fallback key 改动导致**已加密数据解不开** | 中 | **高** | 改的是**未设环境变量时**才走的 fallback 分支；已用 `GO_STOCK_SECRET_KEY` 加密的数据不受影响；清洗脚本同时报告「哪些数据由 fallback 加密」 |

## 6. 不在范围

- 桌面端业务逻辑与 Wails 绑定（`frontend/wailsjs/`、`app.go` 的业务分支）
- 数据库引擎迁移到 MySQL（生产 MySQL 环境代码未获取，另立批次）
- 速率限制 / CORS / XSS 全面加固（AC 仅覆盖本次发现的越权与泄露面）
- `PermissionRequired` 权限矩阵重定义（遗留）
- CI 常态化接入越权用例集（遗留，Phase 0 已登记 F1）
- ESLint `no-restricted-imports`（遗留，F2）
- 知识库 / 长期记忆向量库的文件级隔离（共享知识是产品特性，本批次只拆用户画像与报告归档）
- 广场外部服务的凭据加密存储改造（`promptPlazaPassword` 明文存 localStorage 是前端问题，已识别但不在本批次范围，记入遗留）

## 7. 测试策略

| 层次 | 手段 | 覆盖 |
|---|---|---|
| **单元** | `backend/data/user_filter_test.go` | ① 白名单守卫（反射断言 `Settings` 字段全覆盖）② `ApplyUserFilter` 在 userID=0/>0 的行为 ③ `ToPublicSettingConfig` 不输出任何敏感字段名 |
| **实机端到端** | `tools/isolation-verify/main.go`（Go，`httptest` + 隔离 DB 副本 + 活体监听器） | IV-01 ~ IV-24，**修复前必须 FAIL，修复后必须全 PASS** |
| **数据断言** | 清洗前后 SQL 对比 | SQL-01 ~ SQL-15 |
| **静态** | grep/集合差脚本 | STATIC-01 ~ STATIC-05（助手引用数、crypto key 长度、路由中间件覆盖、三层集合差、无新增 SQLite 私有语法） |
| **回归** | `go build ./web/` + `go vet` + 现有 `go test` 定向用例 | 桌面端编译通过（`go build ./...` 需 Wails toolchain，见项目记忆） |
| **人工** | playwright 截图确认设置页「已配置」显示与登出流程 | AC-2 / AC-19 / AC-20 的 UI 侧 |

**门禁**：G6 要求 AC 覆盖率 ≥90%（28 条 AC → 至少 26 条有对应用例且用例全绿）。

## 8. 部署与运维

- **无配置项新增**，无环境变量新增
- **迁移**：Web 端首次启动执行 `MigrateAllTables` + `internal/migrations` 补列；桌面端 `main.go:300-314` 的 AutoMigrate 同步受益
- **回滚**：
  - 代码回滚：`git revert` 单个提交即可（每个 Wave 一个提交，可单独回滚）
  - 数据回滚：清洗脚本自动备份 `stock.db.YYYYMMDD-HHMMSS.bak`；迁移为**只加列不改数据**，回滚代码后多余列保留无害
- **上线顺序**：W1（密钥止血）**先单独上线**并验证 → W2 → W3 → W4 → W5（清洗与文件迁移最后做）
- **监控**：越权拒绝打日志（路由 + userID + 资源 id）

## 9. 架构沉淀建议

1. **配置三分类模型**应成为项目宪法条目：新增配置字段时必须声明属于「全局 / 用户私有 / 机密」哪一类
2. **数据访问三段式约定**：`ApplyUserFilter` → 写函数签名带 userID → 模型声明 `UserID`；三者缺一即为技术债
3. **文件路径约定**：任何持久化到文件的功能，其路径必须经 `agent.UserRootDir(userID)` 派生，禁止直接 `filepath.Join(root, ...)`
4. **验证器常态化**：`tools/isolation-verify` 应成为每个涉及用户数据改动的 PR 的必跑项

---
