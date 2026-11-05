# ANALYSIS: 014-user-isolation-fix-2026-11-05

- **Req ID**: `014-user-isolation-fix-2026-11-05`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/014-user-isolation-fix-2026-11-05/00-strategy.md`、`@.devflow/013-user-isolation-audit-2026-11-05/audit-report.md`

---

<!-- 必填段落清单
1. 用户故事
2. 验收准则（AC）
3. 范围切分
4. 非功能性需求
5. 依赖与假设
6. 需求完整性检查（SDD 强制 · 融合 spec-kit）
-->

## 用户故事

- **US-1**：作为**部署方（管理员）**，我要 Web 端的普通用户绝对读不到我配的交易密钥/LLM Key，以便我敢把服务开放给外部用户。
- **US-2**：作为**普通用户**，我要我的自选股/持仓/提示词/定时任务只对我可见，以便我不被别人窥探、也不被别人清空。
- **US-3**：作为**普通用户**，我要我退出登录后 token 立刻失效，以便共享电脑/借出设备时不被冒用。
- **US-4**：作为**普通用户**，我要我的密钥配置在 Web 端可编辑可保存，以便我不必依赖桌面端。
- **US-5**：作为**运维**，我要一条命令就能查出并清掉生产库里已扩散的脏数据，以便不必手工写 SQL 误伤生产。
- **US-6**：作为**开发者**，我要新增数据访问时有一个统一的用户过滤助手，以便不会重犯「同一个业务三套隔离实现」的错。

---

## 验收准则（AC）

> 每条 Given/When/Then 必须可验证。`验证方式` 列的 `IV-xx` 指向 `tools/isolation-verify/` 攻击用例编号
> （本批次新增，Phase 4 产出）：`IV-01`…`IV-24` 为实机端到端用例，`SQL-xx` 为 SQL 断言，`STATIC-xx` 为静态集合差检查。

### W1 · 密钥止血（P0，对应审计 P0#1/2/3）

#### AC-1 · 普通用户读配置拿不到任何密钥明文
- **Given** 生产库存在 user_id=0 的全局 settings 行，且该行配置了 tushare_token、em_api_key、okx_live_api_key、okx_live_secret_key、okx_live_passphrase、feishu_secret、feishu_app_secret、deepseek_search_api_key、iwencai_api_key、ding_robot 等敏感字段
- **When** 普通用户（user_id>0）调用 `GET /api/v1/config`
- **Then** 响应中**不含任何密钥明文值**；仅出现「是否已配置」的布尔标记（`*Configured: true/false`）；且响应声明的 userId 等于调用者自己的 id
- **验证方式**: `IV-01`（遍历响应全部字符串值，断言无生产库中出现过的密钥原文）

#### AC-2 · 普通用户读 AI 配置拿不到任何 ApiKey 明文
- **Given** 存在归属某用户的 AI 配置行，其 api_key 非空
- **When** 普通用户调用 `GET /api/v1/ai/configs`
- **Then** 响应中不含 api_key 明文，只含 `apiKeyConfigured` 布尔位
- **验证方式**: `IV-02`

#### AC-3 · 新用户注册不再继承全局密钥
- **Given** 全局行（user_id=0）配置了 tushare_token 与 em_api_key
- **When** 一个**没有 settings 行**的新用户调用 `GET /api/v1/config`
- **Then** 响应中的 tushareToken/emApiKey 为「未配置」，且响应体内不出现全局密钥原文；用户行**未被自动创建**且不含密钥
- **验证方式**: `IV-03` + `SQL-01`（断言新用户 settings 行不存在或关键字段为空）

#### AC-4 · 保存配置时「留空 = 不修改」
- **Given** 用户已配置了自己的 okxLiveApiKey（值 K）
- **When** 调用 `POST /api/v1/config`，请求体中 okxLiveApiKey 为空字符串或缺省
- **Then** 数据库中该用户的 okx_live_api_key 仍等于 K（不被清空）；其它非空字段正常更新
- **验证方式**: `IV-04` + `SQL-02`

#### AC-5 · 前端不再把读到的配置整份回写造成密钥扩散
- **Given** Web 端 `settings.vue` 读取 `/config` 后保存
- **When** 保存动作触发
- **Then** 请求体中**不含任何密钥字段的值**（脱敏后的占位不落库）；数据库中该用户行不新增全局密钥副本
- **验证方式**: `IV-05`（拦截保存请求，检查 payload）+ `SQL-03`

### W2 · 越权堵口（P0，对应审计 P0#4/5/6/7）

#### AC-6 · 普通用户不能清空全站信号流水
- **Given** `signal_trade_record` 存在 2 行管理员流水
- **When** 普通用户调用 `DELETE /api/v1/signals/trades`
- **Then** 返回 403，且 2 行流水**仍在**
- **验证方式**: `IV-06` + `SQL-04`

#### AC-7 · 普通用户读不到 MCP 服务器的凭据
- **Given** `mcp_servers` 存在 1 行含 headers（含 Bearer token）、command、args、url 的管理员配置
- **When** 普通用户调用 `GET /api/v1/mcp/servers` 与 `GET /api/v1/mcp/servers/1`
- **Then** 返回 403，或响应中不含 headers/command/args/authConfig 字段
- **验证方式**: `IV-07`

#### AC-8 · 定时任务不能被用来打内网
- **Given** 普通用户拥有写 cron-task 的权限
- **When** 创建 `prompt_plaza_sync` 任务且 `params.apiBase` 指向内网地址（127.0.0.1 / 169.254.169.254 / 10.x / 192.168.x / localhost）
- **Then** 创建被拒绝（400）或任务执行时**不向该地址发出任何请求**
- **验证方式**: `IV-08`（活体监听器断言 0 请求命中）

#### AC-9 · 定时任务执行时带上归属用户
- **Given** 普通用户创建的 `executeMarketAnalysis` 任务
- **When** 任务被触发执行
- **Then** 下游调用携带 `UserID = task.UserID`，不落到 user_id=0
- **验证方式**: `IV-09`（断言调用参数中的 user_id）

#### AC-10 · 自定义策略不能被普通用户读写
- **Given** `custom_strategies` 存在管理员私有策略
- **When** 普通用户调用 `POST /api/v1/custom-strategies` 与 `DELETE /api/v1/custom-strategies/1`
- **Then** 两者均返回 403，且管理员策略仍在
- **验证方式**: `IV-10` + `SQL-05`

#### AC-11 · 跨用户探测交易行为的侧信道关闭
- **Given** 受害者 user7 刚买入 600519
- **When** 攻击者 user8 调用 `GET /api/v1/trades/check-frequent?stockCode=600519`
- **Then** 只基于攻击者自己的交易记录判定，响应不因受害者的交易而变化
- **验证方式**: `IV-11`（同一场景下有/无受害者记录，响应完全一致）

### W3 · 结构性收敛（P1，对应审计 P1#8~14）

#### AC-12 · 统一过滤助手存在且被复用
- **Given** 新增 `applyUserFilter(q *gorm.DB, userID uint) *gorm.DB` 助手
- **When** 静态检查全仓 data 层
- **Then** 助手存在，且至少 5 处原本各自手写 `Where("user_id = ?", userID)` 的函数改为调用它
- **验证方式**: `STATIC-01`（grep 计数 + 助手引用点列表）

#### AC-13 · 自选股写路径正确赋值 user_id
- **Given** 普通用户 user8 执行 `POST /api/v1/stocks/follow`
- **When** 查询数据库
- **Then** 新行 user_id = 8（非 0）；`UnFollow` / `SetCostPriceAndVolume` / `SetAlarmChangePercent` / `SetTradingPrice` 只影响 user_id=8 的行，user7 的同代码行不受影响
- **验证方式**: `IV-12` + `SQL-06`

#### AC-14 · 提示词/分组/基金写路径正确赋值 user_id
- **Given** 普通用户创建提示词模板、分组、关注基金
- **When** 查询数据库
- **Then** 三类新行的 user_id 均为调用者 id；删除/更新只影响自己的行
- **验证方式**: `IV-13` + `SQL-07`

#### AC-15 · 8 张缺隔离字段的表补齐 user_id 并完成存量迁移
- **Given** `signal_trade_record`、`daily_reviews`、`morning_strategies`、`prompt_backtest_tasks`、`prompt_backtest_picks`、`skills`、`custom_strategies`、`mcp_servers` 模型无 UserID 字段
- **When** 执行迁移
- **Then** 8 张表新增 user_id 列并完成默认值回填；`daily_reviews` / `morning_strategies` 的唯一索引改为 (user_id, date) 复合索引，同一天不同用户不再互相覆盖
- **验证方式**: `SQL-08`（information_schema 断言列存在）+ `SQL-09`（断言同日期两用户可共存）

#### AC-16 · 缺失的 user_id 列在迁移中补齐
- **Given** 已有库缺少某些表的 user_id 列
- **When** 启动 Web 服务
- **Then** 迁移自动补列且**不丢失已有数据**；SQLite 与 MySQL 方言均可用
- **验证方式**: `SQL-10`（对旧库副本启动后断言列存在且行数不变）

#### AC-17 · Agent 侧不再读取全用户数据
- **Given** 用户 A 有交易记录，用户 B 无
- **When** 为用户 B 生成复盘报告 / 盘前策略 / 用户画像
- **Then** 生成的 prompt 素材中**不含用户 A 的交易记录或持仓**
- **验证方式**: `IV-14`（断言生成的 prompt 文本不含 A 的股票代码与价格）

#### AC-18 · ai_assistant / agent_feedback 写路径补 user_id
- **Given** 普通用户创建 AI 会话消息与提交 Agent 反馈
- **When** 查询数据库
- **Then** 落库行带正确的 user_id；幂等更新按 user_key 匹配，不误改他人
- **验证方式**: `IV-15` + `SQL-11`

### W4 · 纵深防御（P2，对应审计 P2#16~20）

#### AC-19 · 登出立即吊销 token
- **Given** 用户已登录获得 token
- **When** 在 Web 端点击退出登录
- **Then** 前端先调用后端 `/api/v1/auth/logout` 吊销，再清本地；吊销后用旧 token 请求 `GET /api/v1/config` 返回 401
- **验证方式**: `IV-16`

#### AC-20 · 前端缓存按用户命名空间
- **Given** 用户 A 登录产生若干 localStorage 缓存
- **When** A 退出、用户 B 在同一浏览器登录
- **Then** B 读不到 A 的缓存；A 退出时其命名空间前缀被批量清理
- **验证方式**: `IV-17`（浏览器侧存储快照比对）

#### AC-21 · 管理员分级与自我提权防护
- **Given** 普通用户与 admin 用户
- **When** 普通用户尝试修改自身 role 为 admin / 重置他人密码 / 删除他人账号
- **Then** 全部被拒绝（403）；admin 的这些操作有独立校验
- **验证方式**: `IV-18`

#### AC-22 · 删除用户级联清理私有数据
- **Given** 存在一个带自选股/提示词/交易记录/定时任务的普通用户
- **When** 管理员删除该用户
- **Then** 该用户在这些私有表中的数据被一并清理，不留孤儿行
- **验证方式**: `IV-19` + `SQL-12`

#### AC-23 · 广场代理路径不可穿越
- **Given** `PlazaProxy` 的 req.Path 参数
- **When** 传入含 `..` 的路径
- **Then** 请求被拒绝，不返回越界文件
- **验证方式**: `IV-20`

#### AC-24 · 加密 fallback key 合法
- **Given** 未设置 `GO_STOCK_SECRET_KEY`
- **Then** `backend/security/crypto.go` 的 fallback key 长度必须是 AES 合法值（16/24/32 字节），加解密往返成功
- **验证方式**: `STATIC-02`（长度断言）+ `IV-21`（加解密往返）

### W5 · 存量清洗与文件隔离（对应审计 P0#2 的历史数据 + P2#15）

#### AC-25 · 一键清洗脚本默认 dry-run 且可备份
- **Given** `tools/fix-user-isolation` 命令
- **When** 不带 `--apply` 运行
- **Then** 只打印将要执行的变更清单（受影响表/行数/字段），**不写库**；带 `--apply` 时先自动备份数据库文件，再执行变更
- **验证方式**: `IV-22`（对库副本运行 dry-run，断言数据零变化）

#### AC-26 · 清洗脚本重置已扩散的全局密钥副本
- **Given** 用户 1 与用户 5 的 settings 行持有与全局行相同的 tushare_token / em_api_key
- **When** 执行 `--apply`
- **Then** 这些用户行中**与全局行完全相同**的密钥字段被清空（用户自己配的、不同于全局的密钥**保留**）
- **验证方式**: `SQL-13`（清洗后断言值不再等于全局行，且用户私有密钥仍在）

#### AC-27 · 清洗脚本归位孤儿 AI 配置
- **Given** `ai_config` 存在 9 行 user_id IS NULL
- **When** 执行 `--apply`
- **Then** 这些行被归位到 user_id=0（全局配置），从而能被全局读取路径正确命中；总行数不变
- **验证方式**: `SQL-14`（清洗后断言无 NULL 行且行数不变）

#### AC-28 · 文件型存储按 userID 分目录并迁移旧数据
- **Given** 用户画像、报告归档、skills、知识库当前共用全局单根目录
- **When** 用户 A 与用户 B 各自产生数据
- **Then** 分别写入 `<root>/users/<userID>/` 下的子目录；A 读不到 B 的文件；迁移脚本把旧数据按归属分派，无法判定的留在公共目录并输出清单
- **验证方式**: `IV-23`（跨用户读文件断言失败）+ `SQL-15`（迁移后目录归属清单）

---

## 5 Whys 根因追问（Phase 1 核心方法）

> 目标不是「逐条修 20 个洞」，而是找到**为什么隔离会反复失效**的根因，否则修完还会复发。

| # | 问 | 答（带证据） |
|---|---|---|
| W1 | 为什么普通用户能读到管理员的交易密钥？ | `GetSettingConfigByUserID`（`backend/data/settings_api.go:629-650`）在用户无 settings 行时，执行 `*settings = *defaultSettings` **整行浅拷贝** |
| W2 | 为什么会有整行复制这个动作？ | 代码假设「全局行 = 新用户的配置模板」—— 没有 settings 行就给一份默认的 |
| W3 | 为什么把全局行当模板是错的？ | 全局行的语义是**部署方的运行时配置**（含实盘交易密钥），不是**新用户该拿到的默认值**。两个语义被塞进了同一行 |
| W4 | 为什么两个语义能混在一起？ | `Settings` 是**单一结构体**，既当数据库存储、又直接当 API 响应契约（json tag 全是明文），**没有"机密"这个概念** |
| W5 | 为什么没有"机密"概念？ | 隔离工作自 2026-04 起只做了一件事——**按 `user_id` 过滤**。这是「行级隔离」思路，而密钥泄露是**列级问题**，行级过滤对它无效 |

**根因判定**：
> 缺少「**配置三分类模型**」——`运行时全局配置` / `用户私有配置` / `机密凭据` 三者本应分离存储与分离投影，
> 但当前被压在同一张 `settings` 表、同一行、同一份 JSON 契约里。
> 只要三者还共用一份响应结构，「加 where 条件」就永远堵不住密钥泄露。

**由此推出的三条设计原则**（贯穿 Phase 2 与 Phase 4）：
- **P-A**：机密字段**不得进入任何用户可读响应**——通过 Web 侧 DTO 投影实现，不改存储结构（桌面端零影响）
- **P-B**：「复制默认值」与「复制机密」必须分离——模板复制只允许复制非敏感字段
- **P-C**：机密写入必须**显式**——"留空 = 不修改"，杜绝前端整份回写把机密扩散成 N 份

**同理映射到其它三类割裂**：
| 割裂 | 5 Whys 根因 | 对应原则 |
|---|---|---|
| A 读对写错 | 写方法签名不带 userID → 依赖调用方「记得预置」→ 新增调用点必然漏 | **签名强制带 userID，函数内部赋值** |
| B 模型层无隔离字段 | 隔离是「后加的补丁」，没进建模阶段 → 新表默认无隔离 | **模型层强制声明业务性质（私有/全局）** |
| C Agent 侧绕过 services | services 层与 data 层并存，两套都能被调 → Agent 走了旧的那套 | **收敛为单一实现，过滤助手下沉到 data 层** |
| D 文件型存储零用户维度 | 文件路径由 `RootDir()` 全局单根决定，从未把 userID 纳入路径模型 | **路径模型 = root/users/{userID}/{子目录}/** |

---


---

## 范围切分

### v1（本次必做）

- W1 密钥止血（AC-1~5）
- W2 越权堵口（AC-6~11）
- W3 结构性收敛（AC-12~18）
- W4 纵深防御（AC-19~24）
- W5 存量清洗 + 文件隔离（AC-25~28）
- 新增 `tools/isolation-verify/` 攻击用例集（IV-01~IV-24），作为 Phase 5 的执行载体
- 新增 `tools/fix-user-isolation/` 清洗命令（dry-run + 备份 + apply）

### v2（下一轮考虑，不本次）

- CI 常态化接入越权用例集（每 PR 自动跑 IV 套件）
- ESLint `no-restricted-imports` 禁止绕过 `wails-bridge.js` 直接 import wailsjs
- handler 层 lint 规则：新增数据访问必须走 `applyUserFilter`
- 「新入口默认安全」框架化改造（中间件层强制 userID 上下文注入）

### out（永远不做）

- 不改桌面端业务逻辑（`app.go` / `main.go` / `backend/data/settings_api.go` 的 `Settings` 结构体字段与 json tag）
- 不改 `frontend/wailsjs/`（Wails 生成物）
- 不引入新的第三方依赖（ORM helper、清洗脚本、校验工具均用标准库 + 现有依赖实现）
- 不做数据库引擎迁移（保持 SQLite；生产 MySQL 的适配另立批次）

---

## 非功能性需求

- **性能**: 单次 `GET /config` 的额外开销 ≤ 5ms（脱敏为内存字段投影，不增加 DB 查询）；`applyUserFilter` 为零额外查询（纯条件拼接）
- **可访问性**: 无（本批次无 UI 交互变更，仅前端存储与登出逻辑）
- **安全**: 任何响应体中不得出现生产库密钥原文；`internal/handlers` 全部路由必须有 AuthRequired 或 AdminRequired；清洗脚本默认不写库；备份文件权限受限
- **兼容性**: Go 1.21+；SQLite（modernc 纯 Go 驱动，**不引入 CGO**）；Vue 3.5.33 + NaiveUI 不变；桌面端 Wails 绑定零变更（`frontend/wailsjs/` 不动）
- **可观测性**: 越权拒绝需打日志（路由 + userID + 资源 id），便于事后审计；清洗脚本输出结构化变更报告

---

## 依赖与假设

- 依赖：GORM v1.25 + gorm.io/driver/sqlite + modernc.org/sqlite（已有）；gin（已有）；无新增依赖
- 依赖：`internal/migrations/web_migrations.go` 的补列机制（已有）承载 AC-16；需扩展为多表批量 + 复合唯一索引
- 假设 1：生产库为 SQLite 单文件（本仓库代码只支持 SQLite，已代码级追链确认）
- 假设 2：桌面端与 Web 端共享同一份 `Settings` 模型 → 故脱敏**只能**在 Web 侧用 DTO 投影实现（用户已确认此方案）
- 假设 3：`signal_trade_record` 等表的历史行归属无法自动判定 → 迁移时统一归入 user_id=0（全局），并在清洗报告中列出待人工确认项
- 假设 4：用户同意按 userID 分目录并迁移旧数据（用户已确认）

---

## 需求完整性检查（SDD 强制 · 融合 spec-kit）

- [x] 无 `[NEEDS CLARIFICATION]` 标记残留
- [x] 所有歧义已澄清并标记移除（4 项关键决策已于 2026-11-05 16:05 由用户确认）
- [x] 需求可测试且无歧义（28 条 AC 全部 Given/When/Then + 具体验证方式编号）
- [x] 成功标准可度量（IV/SQL/STATIC 三类可执行断言）
- [x] 范围边界清晰（v1/v2/out 齐全）
- [x] 非功能性需求已显式列出（含安全与兼容性）
- [x] 依赖与假设已记录
