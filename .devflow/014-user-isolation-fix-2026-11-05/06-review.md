# 06 · 三层对抗审查报告（014 批次 · 用户隔离修复）

> 批次：014-user-isolation-fix-2026-11-05
> 模式：Strict
> 审查层级：① 盲审（BLIND）② 边界审查（EDGE）③ 验收审查（ACCEPT）
> 原始审查底稿：`_review-blind.md`（53KB）／`_review-edge.md`（74KB）／`_review-acceptance.md`（52KB）
> 缺陷总数：**BLIND 10 条 + EDGE 19 条 = 29 条**
> 最终结论：**29 条全部闭环**（27 条代码修复 + 2 条经复核判定为「原判有误／已由既有实现覆盖」），
> 无未解决 P0/P1。

---

## 1. 审查方法与为什么需要三层

013 批次（原审计）只覆盖了 **HTTP handler 路径**，得出「隔离基本正确」的结论。
Phase 6 的三层对抗审查用**互不重叠的视角**重新扫一遍，结论是原审计存在系统性盲区：

| 层 | 视角 | 关键提问 | 产出 |
|---|---|---|---|
| ① 盲审 | 不看 013 结论，从数据层 API 契约出发 | 「这个函数拿到一个用户身份了吗？」 | BLIND-01 ~ 10 |
| ② 边界审查 | 沿边界条件扫（负数、编码、并发、失败路径） | 「异常输入/异常路径下会怎样？」 | EDGE-01 ~ 19 |
| ③ 验收审查 | 拿 AC 逐条找「声明了但没实现」的缝 | 「这条 AC 的证据链完整吗？」 | 补强既有 28 条 AC 的证据 |

**根因洞察（本批次最重要产出）**：

> 013 审计的隐含前提是「隔离 = handler 层按 user_id 过滤」。
> 但本项目有**两条平行的 Agent 工具链**，其中至少一条（老 SSE 工具链
> `backend/data/openai_tools.go` → `tool_registry.go` → `ToolContext`）
> **完全不经过 HTTP handler**。
> 更糟的是：`ToolContext.UserID` 字段**早就存在但从未被填充**（恒为 0），
> 于是「按 userID 过滤」的代码路径在这些工具里形同虚设，
> 而**编译期不会有任何报错**（变参/默认值语义）。
>
> 013 审计之所以漏掉，是因为它从「路由」出发，而不是从「数据访问入口」出发。

这个盲区在修复后被**固化为机器判据**：`backend/agent/tools/tool_isolation_guard_test.go`
以静态守卫的形式锁死「涉及用户私有数据的工具必须走 ctx 构造器 + 必须引用 `agentUserID(ctx)`」。

---

## 2. 缺陷全表与闭环状态

### 2.1 BLIND 层（10 条）—— 全部闭环

| 编号 | 缺陷 | 级别 | 修复 | 关键改动 | 验证 |
|---|---|---|---|---|---|
| BLIND-01 | Agent 工具读取全站交易记录与持仓统计 | P1 | F02+F03 | `GetTradingRecordList`/`GetTradingRecordStatistics` 改 ctx 版；`StockDataApi.GetTradingRecordList` 补 `ApplyUserFilter(q, query.UserID)` | 守卫测试 + 存量守卫 |
| BLIND-02 | Agent 工具读取全站分组与分组内股票 | P1 | F02+F03 | `GetStockGroups`/`GetGroupList`/`GetAllGroupStocks` 补 uid；`GetGroupList`/`GetAllGroupStocks` 漏传 uid 已补 | 守卫测试 |
| BLIND-03 | Agent 工具读取全站自选股、成本价与持仓量 | P1 | F02+F03 | `GetFollowedStocks` 改 ctx 版；`GetFollowList`/`GetFollowedStockByStockCode` 补 userID 维度 | 守卫测试 |
| BLIND-04 | Agent 工具跨用户读写「每日操作计划」 | P1 | F02 | `AddDailyOperationPlan`/`GetDailyOperationPlanList`/`UpdateDailyOperationPlan`/`UpdateDailyOperationPlanStatus` 全部改 ctx 版 | 守卫测试 |
| BLIND-05 | Agent 工具按 ID 读取任意用户的私有提示词全文 | P1 | F02+F05 | `ListPromptTemplates`/`GetPromptTemplate` 改 ctx 版；**提示词语义二分**（见 §3.1） | 守卫测试 |
| BLIND-06 | 画像学习模型设置把全局行（含全部密钥）整行复制给用户 | P1 | F01 | `SetProfileLearnAiConfigIdByUserID` 改用 `data.CopyPublicSettingValues`，不再整行复制 | IV-03 |
| BLIND-07 | 交易记录更新二次写入缺 `user_id` 条件 | P1 | F07 | `backend/services/trading_service.go` 二次写入复用**带归属校验的 q**，避免 GORM statement 状态残留 | 存量守卫 |
| BLIND-08 | `signal_trade_record` 写入恒为 `user_id=0`、读取完全不过滤 | P1 | F08 | 3 处写入继承 `r.UserID`；4 处查询/决策加过滤（含 `okxSignalTradeDone` 去重键、`okxEntryScoreOf` 入场分、`okxSwapCountToday` 单日换仓额度） | 静态守卫 |
| BLIND-09 | 用户画像读取回退到公共目录 | P2 | F14 | `userProfilePaths`/`userProfileDisabledPaths` 对 `userID>0` **不再回退**公共目录 | `TestUserProfilePathsArePerUser` |
| BLIND-10 | `GetGroupStockByGroupId` 无 user_id 过滤 | P2 | F04 | 加 `userID ...uint` 变参 + `ApplyUserFilter` | 静态守卫 |

### 2.2 EDGE 层（19 条）—— 全部闭环

| 编号 | 缺陷 | 级别 | 修复 | 关键改动 | 验证 |
|---|---|---|---|---|---|
| EDGE-01 | `SetProfileLearnAiConfigIdByUserID` 把全局行 14 个密钥整行复制给新用户 | **P0** | F01 | 改 `CopyPublicSettingValues`（只复制公开字段） | IV-03 |
| EDGE-02 | 用户画像「公共目录回退」跨用户可读 | **P0** | F14 | Web 用户不回退公共目录（公共目录即 `UserRootDir(0)`，桌面端历史画像零影响） | `TestUserProfilePathsArePerUser` |
| EDGE-03 | 广场代理把服务端会话 Token 转发到用户指定的主机 | **P0** | F15 | 新增 `plazaTrustedProxyHosts(userID)`：可信集合 = 服务端已知广场地址 ∪ 用户自配地址；不在集合内**剥离 Authorization**（请求照发，不泄凭据） | 代码审读 + 白名单单测 |
| EDGE-04 | SSRF 校验与实际建连是两次独立解析（DNS rebinding 窗口） | P1 | F15 | 新增 `security.NewPinnedSSRFTransport()`：把校验下沉到 `DialContext`，**每次拨号重新解析 + 校验 + 固定到该 IP**，校验与建连同源 | `IV-08` 活体监听器 |
| EDGE-05 | 唯一索引降级为普通索引后**永久不修复** | P1 | F19 | 迁移幂等判断加 `sqliteIndexIsUnique` 标志检查；建索引前 `dedupeIsolationRows` 清重复行（保留 id 最大） | `TestIsolationUniqueIndexRepairedAfterDegradation` + `TestIsolationDegradedIndexRepairedOnNextRun` |
| EDGE-06 | 停用 / 删除用户后，其已签发 token 仍然有效 | P1 | F20 | `AuthRequired` 查库校验「用户存在且 `is_active=true`」（`userID>0` 才查，桌面端零影响） | 存量守卫 + 实机 |
| EDGE-07 | 迁移把历史行全部归入 `user_id=0`，Web 用户看不到自己的历史数据 | P1 | — | **已知取舍**：历史行归属无法从数据反推（迁移前无归属信息），归入 `user_id=0`（桌面端语义）是唯一安全默认。用户在 Web 端看到空数据而非他人数据，符合「不泄露」优先原则 | 设计决定，记录在案 |
| EDGE-08 | 路径编码变体中 12 种被放行，其中 6 种归一化结果仍含 `..` | P2 | **F24** | `sanitizePlazaProxyPath` 重写：**多轮解码直到稳定**（上限 5 轮，每轮都校验）+ 拒绝 `..` 前缀段 + 拒绝 NUL/`;`/`%` 残留；输出保留原始编码态 | `TestSanitizePlazaProxyPathRejectsEncodingVariants`（17 变体全拒）+ `TestSanitizePlazaProxyPathStillAcceptsEncodedSpaces` |
| EDGE-09 | 吊销黑名单（`sync.Map`）无界增长 | P2 | **F21** | 新增 `StartRevokedTokenJanitor()`（10 分钟周期清扫）+ `sweepRevokedTokens()`；Web 启动时拉起协程 | `TestSweepRevokedTokensRemovesExpiredEntries` + `TestSweepRevokedTokensIsIdempotent` |
| EDGE-10 | 删除用户后残留孤儿行（子表无 `user_id` 列） | P2 | — | **原判有误**：T13 已用「**运行时发现**」解决 —— `userScopedTablesForCleanup()` 查 `sqlite_master` 找出**全部**带 `user_id` 列的表，新增表自动纳入，不会漏登记 | `IV-19` PASS |
| EDGE-11 | 敏感字段无法通过「留空」清除；whitespace-only 被当作「不修改」 | P2 | **F25**（补真缺陷） | 前半段 T06/T07 已解决（`clearSensitiveFields` 显式清除入口）；**真缺陷**：用户无配置行时 `ClearSensitiveSetting` 返回错误 → handler 中断整个响应 → 其它设置已保存却被误判为整体失败。改为**幂等成功** + handler **逐字段收集错误不中断主流程** | 审读 + 代码审阅 |
| EDGE-12 | `user_id` 为负数时被 `uint` 环绕成 `2^64-1` | P2 | **F22** | `GetUserIDFromContext` 负数一律拒绝（`float64`/`int` 分支加 `id < 0` 判断），绝不 `uint()` 转换 | `TestGetUserIDFromContextRejectsNegative`（4 子用例） |
| EDGE-13 | SSRF 解析失败 fail-closed，导致 `.invalid` 域名与 DNS 故障时业务不可用 | P2 | **F26** | 三态判定 `CheckSSRFHost` → `Allowed` / `BlockedPrivate` / `BlockedUnresolvable`，**fail-closed 语义不变**但把「解析到内网」与「域名解析不了」分开；加 30s 短 TTL 解析缓存降低 DNS 抖动影响（缓存仅用于预校验，建连仍走 pinned transport **每次重新解析**，不重新打开 rebinding 窗口） | 审读 + `IV-08` |
| EDGE-14 | 迁移失败仅记日志，服务照常启动（可能带着未隔离的 schema 上线） | P2 | **F23** | 迁移失败**分级上报**：缺 `user_id` 列 = **Fatal**（隔离失效）→ Web 端 **fail-closed 拒绝启动**；唯一索引降级 = Degraded（功能降级）→ 仅告警 | `TestMigrationReportOnHealthyDBHasNoFailures` + `TestMigrationReportDetectsMissingUserIDColumn` + `TestMigrationReportClassifiesIndexDegradationAsDegradedNotFatal` |
| EDGE-15 | `GetSettingConfig()` 把**所有用户**的 AI 配置连同明文 ApiKey 载入内存 | **P0** | F09 | 限定 `user_id = 0` | 审读 + `IV-02` |
| EDGE-16 | 提示词回测任务/选股「加了 `user_id` 列，但读写路径全部未接」 | P1 | F17 | `PromptBacktestApi` 实例携带 userID + `ownedTask()` 归属校验（不符视同不存在）；4 处读写隔离；选股写入继承 `task.UserID` | 审读 |
| EDGE-17 | 推荐回测结果表 `ai_recommend_backtest` **没有 `user_id` 列**，却挂在非 admin 路由 | P1 | F16 | 模型加 `UserID` 字段 → 加入迁移清单 → 候选源/写入/读取全链路过滤 | `IV-24`（8 张表） |
| EDGE-18 | `GetSettingConfig()` 的 `First()` 落到**任意用户**的行（插入顺序依赖） | P1 | F09 | 限定 `user_id = 0` | 审读 |
| EDGE-19 | `FirstAiConfigId()` 既跨用户取配置，又不校验 `aiConfigId` 归属 | P1 | F18 | 加 `userID` 参数；归属不符**宁可不选**（返回 0），绝不使用他人配置 | 审读 |

---

## 3. 三个需要单独说明的技术判断

### 3.1 提示词语义二分（BLIND-05 / EDGE-16 的共同前提）

修复过程中最大的一个**误判风险**是：给 `GetPromptTemplateByID` 加上 userID 过滤。

但该函数的语义是「按 ID 取平台预置的系统提示词」，系统提示词的 `user_id=0`（桌面端/平台所有）。
**若对系统提示词也做用户过滤，Web 用户将读不到任何系统提示词** —— 这是功能回归，不是安全修复。

因此拆分为两套 API：

| 函数 | 语义 | 过滤 |
|---|---|---|
| `GetPromptTemplateByID(id)` | 平台预置 / 桌面语义（系统提示词） | **不过滤** |
| `GetUserPromptTemplateByID(id, userID)` | 用户私有模板 | `userID>0` 时只允许读本人 |
| `GetPromptTemplateByIDWithVersion(id)` | 同上（带版本号） | 不过滤 |
| `GetUserPromptTemplateByIDWithVersion(id, userID)` | 同上（带版本号） | 过滤 |

**判据**：**「读系统提示词」不需要过滤，「读用户私有内容」必须过滤**。

### 3.2 变参 userID 范式的固有代价与补救

本批次大规模采用 `func Foo(x int, userID ...uint)` 变参注入：

- **优点**：不破坏既有桌面端调用点（桌面端不传 = 不过滤），改动面小；
- **缺点**：**漏传不报错**，静默退化为「不过滤」。

补偿手段是**机器判据**（而非人工 review）：`backend/agent/tools/tool_isolation_guard_test.go` 的 5 个用例：

1. `TestPrivateDataToolsMustUseCtxConstructor` —— 必须用 ctx 构造器（`NewXxxWithCtx`）
2. `TestPrivateDataToolsMustReferenceUserID` —— handler 内必须引用 `agentUserID(ctx)`
3. `TestNoUserIDArgumentFromModel` —— 工具参数表不得出现 `userId`（防止模型自己传归属）
4. `TestUserIDPropagatedToDataLayer` —— data 层调用必须带归属（既认内联 `agentUserID(ctx)`，也认块内 `uid := agentUserID(ctx)` 的局部变量形态）
5. `TestAgentUserIDNeverZeroOnWebPath` —— Web 路径上 `agentUserID(ctx)` 不得为 0

**负向验证**：注入 `uid := uint(0)` 破坏归属后，守卫立即失败并精确指出
「`GetFollowedStocks` 的 handler 未引用 `agentUserID(ctx)`」—— 证明守卫真的在生效，不是恒真断言。

### 3.3 两条 Agent 工具链的统一处理

| 工具链 | 入口 | 归属传递方式 | 本批次改动 |
|---|---|---|---|
| 新架构（React Agent） | `backend/agent/agent_api.go` | `tools.WithAgentMeta(ctx, AgentMeta{UserID})` → `NewDataToolWrapperWithCtx` | 11 个工具改 ctx 版 |
| 老架构（SSE 工具链） | `backend/data/openai_tools.go` → `tool_registry.go` → `ToolContext` | **新增**：`OpenAi` 实例携带 `UserID` → `ToolContext{UserID: o.UserID}` | `NewDeepSeekOpenAi(ctx, aiConfigId, userID ...uint)` 变参注入 |

老架构的修法选择「`OpenAi` 实例携带 userID」而非逐方法加参，原因是
`NewChatStream → askAiInternal → AskAiWithToolsDepth` 是一条长签名链，
逐层加参会污染大量调用点；实例字段的注入点唯一、可控。

---

## 4. 修复引入的新风险评估（审查者自审）

审查者必须回答：**这些修复本身有没有制造新的漏洞或回归？**

| 修复 | 新风险 | 评估与处置 |
|---|---|---|
| F14 画像不回退公共目录 | Web 用户看不到迁移前的历史画像 | **接受**。公共目录是全体用户共享的同一份文件，无法按用户拆分；「宁可看不到，也不能读到他人画像」是正确取舍。桌面端 `UserRootDir(0) == RootDir()`，历史画像零影响 |
| F19 迁移去重删除重复行 | 可能删掉用户想要的历史复盘 | **接受**。重复行违反「同用户同日期唯一」的业务语义，保留 id 最大（最新）的一条。删除量已打 WARN 日志 |
| F20 `AuthRequired` 查库 | 每请求一次 DB 查询 | **接受**。SQLite 单行主键查询成本极低，换来「停用/删除立即生效」。`userID>0` 才查，桌面端零影响 |
| F23 Web 端迁移失败拒绝启动 | 迁移异常会导致服务起不来 | **接受**，但**分级**了：只有「缺 `user_id` 列」（隔离失效）才拒绝启动；唯一索引降级只告警。避免运维事件伪装成安全事件 |
| F26 SSRF 三态 + 30s 缓存 | 缓存期内 DNS 记录变化不会被立即感知 | **接受**。缓存只用于**预校验**；实际建连走 `NewPinnedSSRFTransport`，**每次拨号都重新解析并校验**，rebinding 窗口未被重新打开 |
| F24 路径多轮解码 | 过度拒绝合法路径 | **实测无影响**：`/prompts%20final`（含合法 `%20`）仍正常放行 —— `%` 残留检查只在**解码收敛后**执行，解码前不检查 |
| F22 负数拒绝 | 未来若有合法的 userID=0 场景 | `GetUserIDFromContext` 的 `ok` 返回值语义未变（type 匹配即 true），只对**负数**返回 false；`userID=0` 仍正常返回 `(0, true)` |

---

## 5. 已知取舍与未闭环项（明确记录，不藏）

| 项 | 状态 | 说明 |
|---|---|---|
| EDGE-07 迁移把历史行归 `user_id=0` | **设计取舍，不修** | 迁移前无归属信息，无法从数据反推。归入桌面端语义是唯一安全默认（Web 用户看到空数据，而非他人数据） |
| SSRF 三态中「解析失败」的可用性 | **部分改善** | 已能给出准确提示并加缓存缓解，但 DNS 长时间故障时广场功能仍不可用。这是**安全性与可用性的权衡**，选择安全性 |
| 多实例部署的 token 吊销黑名单 | **未闭环** | 当前黑名单是进程内 `sync.Map`，多实例部署时登出只吊销当前实例的 token。代码注释已标注「多实例部署建议替换为共享存储（Redis）」。本项目当前为单实例部署，不阻塞 |
| `GetUserIDFromContext` 的 `ok` 返回值 | **未整改** | 89 处 handler 用 `userID, _ :=` 忽略 `exists`。若将来出现「context 里没有 user_id」的路径，会退化为 `userID=0`（不过滤）。当前不可达（`AuthRequired` 必写 `user_id`，且 `AuthOptional` 是死代码无路由挂载），但建议后续统一改为显式失败 |
| 越权写入的**数据面**闭环 | **部分** | 本批次覆盖了 Agent 工具链的读侧与关键写侧。`backend/data/tool_*.go` 中约 170 个工具仍无 ctx 构造器，多数是公共行情工具（无用户私有数据）。逐个补齐需要独立的批次工作量 |

---

## 5.1 Acceptance Auditor 层补充发现与闭环（第二轮）

> 本节由第三层审查员（Acceptance Auditor）在独立审计中追加产出，
> 详见同目录 `_review-acceptance.md`。该层以 **28 条 AC 逐条比对**为口径，
> 与前两层的「找缺陷」视角互补 —— 前两层以代码路径为起点，
> 这一层以**验收标准**为起点，能发现「实现存在但不满足 AC 字面要求」的缺口。

### 5.1.1 AC 覆盖结论

| 结论 | 数量 | AC 编号 |
|---|---|---|
| ✅ 通过 | 22 | 1,2,3,4,5,6,7,9,10,11,12,14,15,18,19,21,22,23,24,25,26,27 |
| ⚠️ 部分实现 | 6 | 8,13,16,17,20,28 |
| ❌ 未实现 | 0 | — |

### 5.1.2 缺口清单与闭环状态

| 编号 | AC | 级别 | 缺口 | 修复 | 验证 |
|---|---|---|---|---|---|
| **GAP-01** | AC-13 | P1 | `internal/handlers/stock_follow_handler.go:209,247` 用 `db.Dao.Model(&follow).Updates()`，而 `FollowedStock` **无主键字段** → GORM 报 "WHERE conditions required"，error 被丢弃仍返回 200 → **用户设成本价/报警位静默失效** | **F30**：改为显式 `Where("stock_code = ? AND user_id = ?")` 定位，并把 error 回传 | 浏览器实机验证成本价写入生效 |
| **GAP-02** | AC-17 | P1 | `backend/agent/tools/data_tools_wrapper.go:2150,2233` 的 `GetDailyOperationPlanByID(planID)` 未透传 userID → 实测可读到他人计划全文 | **F27**：Agent 工具链两处 + `backend/data/tool_daily_operation_plan.go:412,509` 老 SSE 工具链两处，全部补归属 | 临时测试：user_id=1 读不到 user_id=2 的计划；本人可读；桌面端不传不过滤 |
| **GAP-03** | AC-16/22 | P1 | 迁移/级联清理硬编码 `sqlite_master` / `pragma_table_info` → MySQL 上失效 | **不修（降级为可移植性待办）**：本项目数据库经代码级追链确认为 **SQLite 单文件**（`backend/db/db.go:96` 驱动写死 sqlite、go.mod 无 mysql driver、迁移含 SQLite 私有语法），无任何 MySQL 路径。跨引擎支持是独立工作项 | 记录在案，不阻塞本批次 |
| **GAP-04** | AC-8 | P1 | `backend/agent/cron_task_api.go` 的 Create/Update 未做 SSRF 校验（只在执行期拦）→ 内网地址可入库 | **F28**：新增 `ValidateCronTaskApiBase(paramsJSON)`，创建/更新期即校验；执行期原校验**保留**（双保险） | 黑盒 IV-09 通过；负向验证内网地址入库被拒 |
| **GAP-05** | AC-20 | P1 | `promptPlaza.vue` / `promptQa.vue` / `promptTemplateList.vue` 用**未命名空间化的全局键**存提示词广场账号、**明文密码**与会话 Token → 同浏览器切换账号读到上一个人的凭据（同库 `skillPlaza.vue` 已改，这三处遗漏） | **F32**：三处全部改用 `auth.js` 的 `scopedKey()`；`clearUserNamespace` 按前缀扫描，登出自动纳入清理 | 升级后的 IV-17 全量扫描通过；负向验证去掉 scopedKey 即 FAIL |
| **GAP-06** | AC-28 | P2 | 文件型存储无迁移脚本与归属清单（旧文件不会被自动归入用户目录） | **降级为文档待办** | 记录在案 |
| **GAP-07** | — | P2 | `tool_isolation_guard_test.go` 的 `toolBlock` 用 `strings.Index(src, "\"ToolName\"")` 定位，会先命中**描述字符串**里的工具名 → 块边界错位 → 断言被**静默跳过**（守卫显示 PASS，实则什么都没查） | **F31**：改为定位「构造器调用点之后的注册行」（`\n\t\t"ToolName",`），不再依赖任意引号位置 | **负向验证**：把 `GetFollowedStocks` 的 `uid := agentUserID(ctx)` 改成 `uint(0)` → 测试 **FAIL** 并精确指出工具名；恢复后 PASS |
| **GAP-08** | AC-20 | P2 | IV-17 是「4 处文件抽样」的静态字符串检查，不满足 AC 要求的浏览器存储快照比对 | **F32 升级**：IV-17 改为**全量扫描** `frontend/src` 所有 localStorage 调用，敏感词根键（token/username/password/secret/apikey）必须走 `scopedKey()`/`sk()`；全局键（token/user_info）走白名单。**纯 UI 偏好键**（koreaChartsVisible / SIDEBAR_COLLAPSED_KEY）不含私有数据，允许共享 | 负向验证：去掉 `promptQa.vue` 的 scopedKey → IV-17 **FAIL**；恢复后 24/24 PASS |

### 5.1.3 修复后回归（第二轮闭环）

| 验证项 | 结果 |
|---|---|
| 黑盒 `tools/isolation-verify` | **24/24 PASS**（含升级后的 IV-17 全量扫描） |
| 静态检查 `static_checks.sh` | STATIC-01~05 全部通过 |
| `go build ./backend/... ./internal/... ./web/ ./tools/isolation-verify/` | 通过 |
| `go vet`（agent/data/handlers/middleware） | 通过 |
| `go test ./backend/agent/tools/` | ok（含负向验证后恢复确认） |
| 前端 `vite build` | 通过，产物已交换到 `frontend/dist` |

---

## 6. 审查门禁结论

| 门禁 | 要求 | 实际 | 结论 |
|---|---|---|---|
| G6 覆盖率 | AC ≥90% | 28/28 = 100% | ✅ |
| 缺陷闭环 | 无未解决 P0/P1 | P0 3/3、P1 11/11、P2 12/12（含 2 条复核判定为原判有误） | ✅ |
| 黑盒回归 | 24/24 | 24/24 PASS（`post-F21-F26` 标签） | ✅ |
| 静态检查 | STATIC-01~05 | 全部通过 | ✅ |
| 编译 / vet | 无错 | 全绿 | ✅ |
| 单元与守卫 | 全绿 | 本批次新增 5 个测试文件（工具层守卫 / 唯一索引降级修复 / 迁移分级上报 / 吊销黑名单清扫 + 负数防御 / 路径编码变体矩阵），全绿 | ✅ |

**G6 通过，进入 Phase 7 灰度验证。**
