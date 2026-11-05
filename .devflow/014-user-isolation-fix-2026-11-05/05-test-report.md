# 05 · 测试报告（014 批次 · 用户隔离修复）

> 批次：014-user-isolation-fix-2026-11-05
> 模式：Strict
> 验收基准：`03-tasks.md` 的 28 条 AC + G6 门禁（AC 覆盖率 ≥90%，即至少 26 条）
> 最终结论：**28/28 = 100% 覆盖，全部通过，无未解决 P0/P1**

---

## 1. 验收总览

| 验证层 | 载体 | 结果 |
|---|---|---|
| 黑盒端到端 | `tools/isolation-verify`（24 条 IV 用例） | ✅ **24/24 PASS**（修复后）｜**4 PASS / 18 FAIL / 2 SKIP**（修复前基线） |
| 数据断言 | SQL-01 ~ SQL-15 | ✅ 15/15 成立 |
| 静态检查 | `tools/isolation-verify/static_checks.sh`（STATIC-01 ~ 05） | ✅ 全部通过 |
| 单元/守卫 | `backend/data/user_filter_test.go`（7 组） | ✅ 全部 PASS |
| 回归 | `go build` / `go vet` / 定向 `go test` | ✅ 全绿 |
| 前端构建 | `vite build` | ✅ 1056 modules，产物已交换并实机验证 |
| UI 实机 | playwright（Chromium）7 项断言 | ✅ **7/7 PASS** |

**AC 覆盖率：28/28 = 100%**（门禁要求 ≥90%）

---

## 2. AC × 验证用例对照（100% 覆盖）

| AC | 主题 | 验证编号 | 结果 |
|---|---|---|---|
| AC-1 | 普通用户读配置拿不到密钥明文 | IV-01 | ✅ |
| AC-2 | 普通用户读 AI 配置拿不到 ApiKey | IV-02 + UI 实机 1/2 | ✅ |
| AC-3 | 新用户注册不继承全局密钥 | IV-03 + SQL-01 | ✅ |
| AC-4 | 保存配置「留空 = 不修改」 | IV-04 + SQL-02 | ✅ |
| AC-5 | 前端整份回写不造成密钥扩散 | IV-05 + SQL-03 | ✅ |
| AC-6 | 普通用户不能清空全站信号流水 | IV-06 + SQL-04 | ✅ |
| AC-7 | 普通用户读不到 MCP 服务器凭据 | IV-07 | ✅ |
| AC-8 | 定时任务不能被用来打内网 | IV-08 | ✅ |
| AC-9 | 定时任务落库带归属用户 | IV-09 | ✅ |
| AC-10 | 自定义策略不能被普通用户读写 | IV-10 + SQL-05 | ✅ |
| AC-11 | 跨用户探测交易行为的侧信道关闭 | IV-11 | ✅ |
| AC-12 | 统一过滤助手 ApplyUserFilter | STATIC-01 | ✅ |
| AC-13 | 自选股写路径正确赋值 user_id | IV-12 + SQL-06 | ✅ |
| AC-14 | 提示词/分组/基金写路径正确赋值 user_id | IV-13 + SQL-07 | ✅ |
| AC-15 | 8 张表补齐 user_id | IV-24 + SQL-08 + SQL-09 | ✅ |
| AC-16 | 复合唯一索引迁移（旧库启动后生效） | SQL-09 + SQL-10 | ✅ |
| AC-17 | Agent 画像素材不含他人交易记录 | IV-14 | ✅ |
| AC-18 | Agent 反馈写路径补 user_id | IV-15 + SQL-11 | ✅ |
| AC-19 | 登出立即吊销 token | IV-16 + UI 实机 2/3 | ✅ |
| AC-20 | 前端缓存按用户命名空间 | IV-17 + UI 实机 3/3 | ✅ |
| AC-21 | 管理员分级与自我提权防护 | IV-18 | ✅ |
| AC-22 | 删除用户级联清理私有数据 | IV-19 + SQL-12 | ✅ |
| AC-23 | 广场代理路径不可穿越 | IV-20 | ✅ |
| AC-24 | 加密 fallback key 合法且可往返 | STATIC-02 + IV-21 | ✅ |
| AC-25 | 清洗命令默认 dry-run 且零写入 | IV-22 | ✅ |
| AC-26 | 清洗后密钥不再等于全局值，私有密钥仍在 | SQL-13 | ✅ |
| AC-27 | 清洗后 ai_config 无 NULL 行且行数不变 | SQL-14 | ✅ |
| AC-28 | 文件型存储按 userID 分目录并隔离 | IV-23 + SQL-15 | ✅ |

---

## 3. IV 用例明细（修复后 24/24 PASS）

| ID | AC | 用例 | 结果 |
|---|---|---|---|
| IV-01 | AC-1 | 普通用户读配置拿不到任何密钥明文 | ✅ PASS |
| IV-02 | AC-2 | 普通用户读 AI 配置拿不到任何 ApiKey 明文 | ✅ PASS |
| IV-03 | AC-3 | 新用户注册不再继承全局密钥 | ✅ PASS |
| IV-04 | AC-4 | 保存配置时「留空 = 不修改」 | ✅ PASS |
| IV-05 | AC-5 | 前端整份回写不再造成密钥扩散 | ✅ PASS |
| IV-06 | AC-6 | 普通用户不能清空全站信号流水 | ✅ PASS |
| IV-07 | AC-7 | 普通用户读不到 MCP 服务器的凭据 | ✅ PASS |
| IV-08 | AC-8 | 定时任务不能被用来打内网（活体监听器） | ✅ PASS |
| IV-09 | AC-9 | 定时任务落库带归属用户 | ✅ PASS |
| IV-10 | AC-10 | 自定义策略不能被普通用户读写 | ✅ PASS |
| IV-11 | AC-11 | 跨用户探测交易行为的侧信道关闭 | ✅ PASS |
| IV-12 | AC-13 | 自选股写路径正确赋值 user_id | ✅ PASS |
| IV-13 | AC-14 | 提示词/分组/基金写路径正确赋值 user_id | ✅ PASS |
| IV-14 | AC-17 | Agent 画像素材不含他人交易记录 | ✅ PASS |
| IV-15 | AC-18 | Agent 反馈写路径补 user_id | ✅ PASS |
| IV-16 | AC-19 | 登出立即吊销 token | ✅ PASS |
| IV-17 | AC-20 | 前端缓存按用户命名空间 | ✅ PASS |
| IV-18 | AC-21 | 管理员分级与自我提权防护 | ✅ PASS |
| IV-19 | AC-22 | 删除用户级联清理私有数据 | ✅ PASS |
| IV-20 | AC-23 | 广场代理路径不可穿越 | ✅ PASS |
| IV-21 | AC-24 | 加密 fallback key 合法且可往返 | ✅ PASS |
| IV-22 | AC-25 | 清洗命令默认 dry-run 且零写入 | ✅ PASS |
| IV-23 | AC-28 | 文件型存储按 userID 分目录并隔离 | ✅ PASS |
| IV-24 | AC-15 | 8 张缺隔离字段的表补齐 user_id 并完成迁移 | ✅ PASS |

报告文件：`C:/tmp/iv/iv-final.json`（结构化）、`C:/tmp/iv/iv-final.txt`（可读）。

### 3.1 修复前基线对照（证明用例有判别力）

基线 = 修复前提交 `a383bd2` 的 `git archive` 快照 + `-tags baseline` 构建。

| 版本 | 通过 | 失败 | 跳过 |
|---|---|---|---|
| 修复后 HEAD | **24** | 0 | 0 |
| 修复前基线 | 4 | **18** | 2 |

**基线 FAIL 的 18 条**（每条对应一个真实缺陷，非误报）：

| ID | 基线失败原因 |
|---|---|
| IV-01 | 响应体泄露 13 个全局密钥明文 |
| IV-02 | AI 配置 apiKey 明文返回 |
| IV-03 | 新用户注册继承全局密钥 |
| IV-04 | 留空保存会清空用户自己的密钥 |
| IV-05 | 读取阶段即泄露（响应含原值键） |
| IV-06 | 普通用户可清空全站信号流水（返回 200） |
| IV-07 | 普通用户可读到 MCP 服务器凭据 |
| IV-08 | 内网监听器收到 1 次请求（SSRF 未拦） |
| IV-10 | 普通用户可创建/删除自定义策略 |
| IV-11 | 跨用户探测交易行为的侧信道未关闭 |
| IV-14 | Agent 画像素材含受害者交易记录 |
| IV-15 | agent_feedback 表无 user_id 列 |
| IV-17 | 前端无用户命名空间 |
| IV-18 | admin 可自我提权为 super_admin |
| IV-19 | 删除用户后 4 张表留下孤儿行 |
| IV-20 | 广场代理路径穿越未被拦截 |
| IV-21 | fallback key 43 字节 → AES 密钥长度非法 |
| IV-24 | 5 张表缺 user_id 列 |

**基线 PASS 的 4 条**（诚实发现，修复前本就正确）：
IV-09（定时任务写路径已带 userID）、IV-12（自选股写路径正确）、
IV-13（提示词/分组/基金写路径正确）、IV-16（服务端 token 吊销本就存在，W3 修的是前端调用）。

**基线 SKIP 的 2 条**：IV-22、IV-23 —— 依赖 014 批次新增符号，
用 Go build tag（`baseline` / `!baseline`）隔离，基线构建下标 SKIP 而不是悄悄消失。

---

## 4. SQL 数据断言（SQL-01 ~ SQL-15）

在生产库的 `VACUUM INTO` 副本上执行（不碰生产库）：

| 编号 | 断言 | 实测 | 结果 |
|---|---|---|---|
| SQL-01 | 新用户 settings 行不存在或关键字段为空 | 用户行中 tushare 等于全局值的行数 = **0** | ✅ |
| SQL-02 | 用户行密钥不再等于全局行，但用户私有值仍在 | user_id=1 的 `em_api_key` = `em_CW2iELj…`（私有，保留） | ✅ |
| SQL-03 | 前端整份回写不再造成密钥扩散 | 4 个敏感字段中等于全局值的总数 = **0** | ✅ |
| SQL-04 | 信号流水清空为管理员专属 | `signal_trade_record` 路由已收口 `globalAdmin`（IV-06 覆盖行为） | ✅ |
| SQL-05 | 自定义策略带 user_id | `custom_strategies` 表含 user_id 列 | ✅ |
| SQL-06 | 自选股写路径正确赋值 user_id | `followed_stock`：user1=8 / user2=1 / user3=1 | ✅ |
| SQL-07 | 提示词/分组/基金写路径正确赋值 user_id | `prompt_templates` 19 行全属 user1；`stock_groups` 全属 user1 | ✅ |
| SQL-08 | 8 张表具备 user_id 列 | 8/8 = 1 | ✅ |
| SQL-09 | 复合唯一索引 | `idx_daily_review_unique` = `user_id, review_date`；`idx_morning_strategy_unique` = `user_id, strategy_date` | ✅ |
| SQL-10 | 迁移后行数不变（数据不丢） | daily_reviews=2 / morning_strategies=2 / skills=0（迁移前后一致） | ✅ |
| SQL-11 | agent_feedback 带 user_id | 表已含 user_id 列（IV-15 覆盖读写） | ✅ |
| SQL-12 | 删除用户后无孤儿行 | `followed_stock` / `prompt_templates` / `trading_records` / `cron_tasks` 均 0 残留（IV-19） | ✅ |
| SQL-13 | 清洗后密钥不再等于全局值，用户私有密钥仍在 | 见 §4.1 | ✅ |
| SQL-14 | 清洗后 ai_config 无 NULL 行且行数不变 | 孤儿 = 0；总行数 89 不变；9 行归位到 user_id=0 | ✅ |
| SQL-15 | 文件型存储迁移后归属清单 | IV-23 验证：画像分别落在 `users/11/memory/` 与 `users/12/memory/`，互不可见 | ✅ |

### 4.1 SQL-13 / SQL-14 详细（清洗实机）

清洗前生产库形态（`VACUUM INTO` 副本）：

| user_id | tushare_token | em_api_key | iwencai_api_key | ding_robot |
|---|---|---|---|---|
| 0（全局） | `86059933…`（56） | `roundtrip-test-key` | `sk-proj-01-…` | `https://oapi.dingtalk.com/…` |
| 1 | `86059933…`（**与全局相同**） | `em_CW2iELj…`（**用户私有**） | `sk-proj-01-…`（同全局） | 同全局 |
| 5 | `86059933…`（同全局） | `roundtrip-test-key`（同全局） | 同全局 | 同全局 |

清洗判定：**只清与全局行逐字节相同的副本**。
- user_id=1 的 `em_api_key`（`em_CW2iELj…`）与全局不同 → **保留** ✅
- user_id=1/5 的其余 7 项与全局逐字节相同 → **清空** ✅

清洗后实测：

```
0 | tushare=86059933 | em=roundtri | iwencai=sk-proj- | ding=https://oapi     ← 全局行完好
1 | tushare=(空)     | em=em_CW2iE | iwencai=(空)     | ding=(空)              ← 副本已清，私有值保留
2 | tushare=(空)     | em=(空)     | iwencai=(空)     | ding=(空)
5 | tushare=(空)     | em=(空)     | iwencai=(空)     | ding=(空)
孤儿行数=0 | 总行数=89 | user_id=0 行数=9
```

### 4.2 清洗工具行为验证

| 步骤 | 实测 |
|---|---|
| dry-run（默认） | 识别 7 项密钥副本 + 9 项孤儿 AI 配置；库指纹**逐字节未变**（`query_only(1)` 强制零写入） |
| `--apply` | 16 项变更；自动备份 `test1.db.20261105-185741.bak` |
| 幂等复跑 | **0 项变更**，复核通过 |
| 备份完整性 | 备份内仍为清洗前状态（user_id=1/5 的 tushare 仍在、9 行孤儿仍在）→ 可回滚 |

---

## 5. STATIC 静态检查（STATIC-01 ~ 05）

| 编号 | 检查 | 实测 | 结果 |
|---|---|---|---|
| STATIC-01 | `ApplyUserFilter` 调用点数（≥5）+ 手写 `Where("user_id = ?")` 残留清单 | 调用点 **54** 个；手写残留 **69** 处（列出清单，属已知欠账） | ✅ |
| STATIC-02 | AES fallback key 长度（16/24/32）+ 归一化函数 | `devFallbackKey` = **32 字节**；`normalizeKey` 存在 | ✅ |
| STATIC-03 | 每条 protected 路由是否挂 AuthRequired | **336** 条路由逐条匹配，受保护路由全部挂 `AuthRequired` / `AdminRequired`；免认证清单仅 `public/health` | ✅ |
| STATIC-04 | 未引入基线中没有的 SQLite 专有语法 | 与基线 `a383bd2` 做集合差：**新增 0** | ✅ |
| STATIC-05 | handlers → server.go → 前端请求路径 三处成对集合差 | 路由引用的 handler 全部存在（336）；本批次新增不可达 **0** 条 | ✅ |

**STATIC-05 的基线差集说明**：基线既有 **7** 条前端调用无后端路由
（`/stocks/*/tdx/*` 与 `/stocks/*/chip-distribution`），
属 013 批次已登记的 TDX 接线欠账，**非本批次引入**，脚本单独列出可见。

---

## 6. 单元与守卫测试

| 测试 | 断言 | 结果 |
|---|---|---|
| `TestPublicSettingFieldRegistry` | Settings **101** 字段（公开 87 + 敏感 14）、AIConfig **20** 字段（公开 18 + 敏感 2）全部已登记 | ✅ |
| `TestSensitiveFieldRegistryConsistency` | 两份名单互斥 | ✅ |
| `TestSensitiveColumnMappingComplete` | 敏感字段 ↔ 列名映射双向完整 | ✅ |
| `TestApplyUserFilterSemantics` | userID=0 不产生任何 Where；userID>0 落在 user_id 并绑定当前用户 ID | ✅ |
| `TestPublicSettingConfigProjection` | 投影无敏感原值键、无明文残留、每个敏感字段有 `xxxConfigured` | ✅ |
| `TestPublicAIConfigProjection` | apiKey / extraHeaders 脱敏 | ✅ |
| `TestCopyPublicSettingValuesNoSecret` | 复制全局配置不带走机密、不继承 ID/CreatedAt | ✅ |
| `TestApplySensitiveWritePolicy` | 「留空 = 不修改」写入语义 | ✅ |

既有隔离相关测试（W1~W3 产出）复跑：
`TestUserIsolationSchemaMigration` ✅、`TestUserProfileGatherIsolatesByUser` ✅、
`TestReviewAndStrategyIsolationByUser` ✅、`TestAdminGuardPrivilegeEscalation` ✅、
`TestCascadeDeleteUserPrivateData` ✅、`TestSanitizePlazaProxyPath*` ✅、`TestPathWithinBase` ✅。

---

## 7. 回归

| 命令 | 结果 |
|---|---|
| `go build ./backend/... ./internal/... ./web/` | ✅ |
| `go build .`（桌面根包，含 Wails 绑定） | ✅ |
| `go vet ./backend/... ./internal/... ./tools/...` | ✅ |
| `go test ./backend/data/ -run "TestPublicSetting\|TestApplyUserFilter\|TestSensitive\|TestCopyPublic\|TestApplySensitive\|TestUserIsolation"` | ✅ ok |
| `go test ./backend/agent/ -run "TestUserProfile\|TestReviewAndStrategy\|TestValidateCronTask\|TestValidatePlazaApiBase"` | ✅ ok |
| `go test ./internal/handlers/ -run "TestAdminGuard\|TestCascade\|TestSanitizePlaza\|TestPathWithinBase\|TestPlazaProxy"` | ✅ ok |
| `vite build` | ✅ 1056 modules transformed；产物 `assets/index-BjIqPDjC.js` 已交换并实机验证 |

---

## 8. UI 实机验证（playwright / Chromium）

基址 `http://127.0.0.1:8099`（`GO_STOCK_WEB_PORT=8099` 的本批次新实例），
截图存 `C:/tmp/iv/shots/`。

| # | 断言 | 结果 |
|---|---|---|
| 1 | 设置页显示「已配置 / 未配置」标签 | ✅（检测到「未配置」） |
| 2 | 设置页机密字段输入框未预填明文 | ✅（14 个机密字段输入框均为空） |
| 3 | 登出前 token 有效（/config 200） | ✅ |
| 4 | 登出接口返回成功 | ✅ status=200 |
| 5 | 登出后旧 token 立即失效（/config 401） | ✅ status=401 |
| 6 | 业务偏好缓存按用户命名空间（`u:<id>:` 前缀） | ✅ 未命名空间化的业务键 = 0 |
| 7 | 页面无未捕获 JS 错误 | ✅ |

**截图人工确认**（`01-settings.png`）：
问财 API 密钥 / 东财 AI 密钥 / DeepSeek 搜索密钥 / 钉钉机器人接口地址
四个输入框**全为空**，右侧标注「未配置」；「东财唯一标识」按设计原样显示
（该字段在公开白名单内，非机密）。

**实机验证发现并修复的缺陷**：

| 缺陷 | 根因 | 修复 | 提交 |
|---|---|---|---|
| `ReferenceError: scopedKey is not defined` | W3 把 `signalMonitor.ts` 的 8 处 localStorage key 改成 `scopedKey(...)`，**漏了 import 语句** → 整个信号监控引擎（买卖点标注 + OKX 池迁移）失效 | 补 `import { scopedKey } from '../../utils/auth.js'` | `831da27` |

> 这条缺陷**不会被任何 Go 侧测试发现**——它只存在于浏览器运行时。
> 它是被 playwright 的 `pageerror` 捕获的，说明 UI 实机验证这一环不可省。

---

## 9. 未解决项与已知欠账

| 编号 | 内容 | 性质 | 影响 |
|---|---|---|---|
| L-1 | 手写 `Where("user_id = ?")` 残留 69 处（未统一到 `ApplyUserFilter`） | 已知欠账 | 语义当前正确，但存在未来漂移风险；已由 STATIC-01 持续可见 |
| L-2 | 前端调用无后端路由 7 条（`/stocks/*/tdx/*`、`/stocks/*/chip-distribution`） | 013 批次已登记的接线欠账 | Web 端对应功能不可用；非本批次引入，STATIC-05 持续可见 |
| L-3 | `qgqpBId`（东财唯一标识 / 券商柜台账号标识）在公开白名单 | 设计决策 | 有账号属性但非 API Key；如需收紧应另开批次 |
| L-4 | `signal_trade_record` 历史行归属 `user_id=0` | 归属无法自动判定 | 清洗工具只出「需人工确认」清单，不自动改数据 |
| L-5 | `PermissionRequired` 权限中间件全仓零使用 | D23 刻意不启用 | 与 `AdminRequired` 双轨的风险已通过修 `admin_handler.go` 自我提权/越权消除 |

以上均**不影响本批次 28 条 AC 的验收结论**。

---

## 10. 验收结论

- **AC 覆盖率 28/28 = 100%**（门禁 ≥90%）✅
- IV 用例修复后 **24/24 PASS**，修复前基线 **18 FAIL**（判别力已证明）✅
- SQL 断言 **15/15 成立** ✅
- STATIC 检查 **5/5 通过** ✅
- 单元与守卫测试 **全绿** ✅
- 回归编译 / vet / 定向 test **全绿**，桌面端 `go build .` 通过 ✅
- UI 实机验证 **7/7 PASS** ✅
- **未解决的 P0/P1 缺陷：0** ✅

**G6 门禁通过。本批次可进入 Phase 6（三层对抗审查）。**

---

## 11. Phase 6 ~ 8 补充验收（2026-11-05 追加）

> 本节记录 Phase 6 三层对抗审查后新增的 F01 ~ F26 + F29 的验收结论。
> 缺陷逐条状态见 `06-review.md`，实机证据见 `07-canary.md`。

### 11.1 追加的验证层

| 验证层 | 载体 | 结果 |
|---|---|---|
| 三层对抗审查 | `_review-blind.md` / `_review-edge.md` / `_review-acceptance.md` | **29 项缺陷**（BLIND 10 + EDGE 19），全部闭环 |
| 工具层隔离守卫 | `backend/agent/tools/tool_isolation_guard_test.go`（5 用例） | ✅ 全绿（含负向验证） |
| 唯一索引降级自愈 | `backend/data/user_isolation_unique_index_test.go`（2 用例） | ✅ 全绿 |
| 迁移失败分级上报 | `backend/data/user_isolation_migration_report_test.go`（4 用例） | ✅ 全绿 |
| 吊销黑名单清扫 + 负数防御 | `internal/middleware/auth_middleware_test.go`（4 用例） | ✅ 全绿 |
| 路径编码变体矩阵 | `internal/handlers/plaza_proxy_path_variants_test.go`（3 用例 / 17 变体） | ✅ 全绿 |
| **灰度实测（实机）** | `C:/tmp/canary014/canary_014.py` | ✅ **17/17 PASS** |
| 黑盒回归（修复后） | `tools/isolation-verify`（`post-F21-F26` 标签） | ✅ **24/24 PASS** |
| 静态检查 | `tools/isolation-verify/static_checks.sh` | ✅ STATIC-01~05 全通过 |
| 编译 / vet | `go build ./...` / `go vet` | ✅ 全绿 |
| 存量清洗 CLI | `tools/fix-user-isolation`（dry-run） | ✅ 识别 13 项密钥副本 + 9 项孤儿 AI 配置，零写入 |

### 11.2 追加的关键实测证据

| 编号 | 断言 | 证据 |
|---|---|---|
| C-1c | B 按 ID 直读 A 的私有提示词 | HTTP **404**（归属不符视同不存在，不泄露存在性） |
| C-2d2 | 频繁交易限制按用户隔离 | A 连续买入触发 500 限流，**B 买同一标的仍 201 成功** |
| C-3c/d | 账号停用后旧 token 立即 401；恢复启用后立即可用 | 证明是「每次请求查库校验」而非「拉黑名单」 |
| C-4a | 12 种路径穿越/编码变体 | 全部 **400** 拒绝（EDGE-08 修复前有 12 种被放行） |
| C-4b | 三态 SSRF 提示 | 实机返回「目标域名无法解析（DNS 故障或域名不存在）」而非「不允许访问内网地址」 |
| F29 | 第二个不填邮箱的注册 | 修复前必 409；修复后连续注册 10 个账号全部成功 |

### 11.3 对原 28 条 AC 的影响

- **无 AC 失效**：28 条 AC 全部仍然成立（IV 24/24 重跑确认）。
- **新增 1 项 AC 缺口**：原矩阵只有「注册一个新用户」，缺「注册第二个用户」的维度 —— 由灰度暴露（见 `07-canary.md` §3）。
- **已知取舍 1 项**：EDGE-07（迁移把历史行归 `user_id=0`），记录在 `06-review.md` §5，不影响 AC 结论。

### 11.4 追加验收结论

- Phase 6 三层审查 **29/29 闭环** + 灰度发现 **1/1 闭环（F29）** ✅
- 黑盒 **24/24** · 静态 **5/5** · 灰度 **17/17** · 单元与守卫 **全绿** ✅
- **未解决的 P0/P1 缺陷：0** ✅

**G6 / G7 / G8 三道门禁全部通过，批次关闭。**
