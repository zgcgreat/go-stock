# TASKS: 014-user-isolation-fix-2026-11-05

- **Req ID**: `014-user-isolation-fix-2026-11-05`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/014-user-isolation-fix-2026-11-05/02-design.md`、`@.devflow/014-user-isolation-fix-2026-11-05/01-analysis.md`
- **创建日期**: `2026-11-05`
- **模式**: Strict（Phase 3 任务拆分为强制阶段）

---

<!-- 必填段落清单
1. 执行顺序
2. 任务清单
3. 状态字段说明
4. 阻塞日志
5. Fix 任务（来自 REVIEW / INTEGRATION）
-->

## 执行顺序

### DAG 概览

```
W1 (并行 5 个，无依赖)
  T01 统一过滤助手 + 脱敏白名单   ┐
  T02 SSRF 函数导出到 security    │
  T03 crypto fallback key 修复     ├─→ W2 (并行 8 个，依赖 W1 对应任务)
  T04 8 张模型补 UserID + 复合索引 │
  T05 写路径 user_id 赋值修复      ┘
        │
        ├─ T06 settings 脱敏复制 + 留空保护
        ├─ T07 handler 脱敏投影接入
        ├─ T08 迁移补列 + 复合索引
        ├─ T09 路由收口（admin 分组）
        ├─ T10 cron SSRF + TaskType + UserID
        ├─ T11 check-frequent 改走 services
        └─ T12 ai_assistant / agent_feedback 写路径
        │
        └─→ W3 (并行 6 个)
             T13 Agent 侧跨用户读取修复
             T14 UserRootDir + 画像/报告归档分目录
             T15 前端存储命名空间化 + 登出吊销
             T16 前端设置页密钥「已配置」显示
             T17 admin 越权防护 + DeleteUser 级联清理
             T18 PlazaProxy 路径穿越防护
             │
             └─→ W4 (并行 4 个)
                  T20 isolation-verify 验证器
                  T21 fix-user-isolation 清洗命令
                  T22 白名单守卫单元测试
                  T23 静态检查脚本
                  │
                  └─→ W5 T24 全量复现 + 回归 + 报告
```

### Wave 说明

| Wave | 任务 | 并行性 | 理由 |
|---|---|---|---|
| W1 | T01-T05 | 全并行 | 各自独立文件，无交叉写入 |
| W2 | T06-T12 | 全并行 | 均依赖 W1 的产物，但互不冲突（T07 依赖 T01；T09 依赖 T04；其余独立） |
| W3 | T13-T18 | 全并行 | 后端 Agent 层与前端层互不冲突 |
| W4 | T20-T23 | 全并行 | 纯新增文件 |
| W5 | T24 | 单任务 | 集成验收，依赖全部 |

### 提交切分（每 Wave 一个 commit，可单独回滚）

| Commit | 内容 | 回滚影响 |
|---|---|---|
| C1 | W1 | 纯新增/局部改动，安全 |
| C2 | W2 | 密钥止血 + 越权堵口，**建议单独先上线** |
| C3 | W3 | 结构性收敛 + 前端 |
| C4 | W4 | 工具链 |
| C5 | W5 | 验收报告（仅 .devflow 产物） |

---

## 任务清单

```xml
<task id="T01" parallel="true" status="pending">
  <name>新增统一用户过滤助手与敏感字段白名单投影</name>
  <read_files>
    backend/data/signal_record_api.go
    backend/data/settings_api.go
    backend/models/models.go
  </read_files>
  <write_files>
    backend/data/user_filter.go
  </write_files>
  <action>
    新建 backend/data/user_filter.go，实现三件事：
    1) ApplyUserFilter(q *gorm.DB, userID uint) *gorm.DB —— 严格照抄 backend/data/signal_record_api.go:171-176 的 applySignalUserFilter 形态：userID>0 时加 Where("user_id = ?", userID)，否则原样返回。见 D5。
    2) 公开字段白名单：定义 publicSettingFields 集合（Settings 的非敏感字段）与 sensitiveSettingFields 集合（tushareToken / dingRobot / feishuSecret / feishuAppSecret / okxApiKey / okxSecretKey / okxPassphrase / okxLiveApiKey / okxLiveSecretKey / okxLivePassphrase / iwencaiApiKey / emApiKey / deepSeekSearchApiKey 等），AIConfig.ApiKey 单独处理。见 D1/D2。
    3) ToPublicSettingConfig(cfg *SettingConfig) map[string]any 与 ToPublicAIConfigs(cfgs []*AIConfig) []map[string]any：按白名单输出原值，敏感字段删除并追加 xxxConfigured 布尔位；新字段默认不输出（白名单默认安全）。见 D1。
    不得修改 backend/data/settings_api.go 的 Settings 结构体定义与 json tag。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./backend/data/ && go vet ./backend/data/
  </verify>
  <done>AC-1 AC-2 AC-12 的代码基础就位，桌面端 Settings 结构体零改动</done>
  <depends_on></depends_on>
</task>

<task id="T02" parallel="true" status="pending">
  <name>SSRF 校验函数导出到 backend/security 供跨包复用</name>
  <read_files>
    internal/handlers/web_handler.go
  </read_files>
  <write_files>
    backend/security/ssrf.go
    internal/handlers/web_handler.go
  </write_files>
  <action>
    把 internal/handlers/web_handler.go:756-798 的 isSSRFBlockedHost 与 isPrivateIP 原样搬到新文件 backend/security/ssrf.go，导出为 IsSSRFBlockedHost / IsPrivateIP（保持全部地址段判断逻辑：环回 / 链路本地 / 10.x / 172.16-31.x / 192.168.x / CGNAT 100.64-127.x / 198.18-19.x / IPv6 唯一本地）。
    internal/handlers/web_handler.go 内保留同名薄包装函数转发到新位置，使 web_handler.go:817/876/2508 与 plaza_handler.go:239/422 五个既有调用点零改动。见 D10。
    循环依赖检查：backend/security 不得 import internal/handlers 或 backend/agent。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./backend/security/ ./internal/handlers/ && go vet ./backend/security/
  </verify>
  <done>AC-8 的 SSRF 判定能力可被 backend/agent 调用，既有 5 个调用点行为不变</done>
  <depends_on></depends_on>
</task>

<task id="T03" parallel="true" status="pending">
  <name>修复 crypto.go 的 43 字节 fallback key</name>
  <read_files>
    backend/security/crypto.go
  </read_files>
  <write_files>
    backend/security/crypto.go
  </write_files>
  <action>
    backend/security/crypto.go:19 的 devFallbackKey 当前是 43 字节，aes.NewCipher 报 invalid key size 43，未设 GO_STOCK_SECRET_KEY 时加解密必然失败。
    改法（D24）：让 fallback 分支复用 getKey() 已有的归一化逻辑（22-31 行的截断/补齐到 32 字节），而不是直接 return 原始常量；同时把常量改为恰好 32 字节以消除歧义。
    保持 GO_STOCK_SECRET_KEY 分支语义完全不变（已有密文不得解不开）。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./backend/security/ && go test ./backend/security/ -run TestCrypto -count=1
  </verify>
  <done>AC-24：未设环境变量时加解密往返成功，且既有密文仍可解</done>
  <depends_on></depends_on>
</task>

<task id="T04" parallel="true" status="pending">
  <name>8 张模型补 UserID 字段并修正唯一索引</name>
  <read_files>
    backend/models/models.go
    backend/models/signal_trade_record.go
    backend/models/signal_record.go
  </read_files>
  <write_files>
    backend/models/models.go
    backend/models/signal_trade_record.go
  </write_files>
  <action>
    给 8 个 model 补 UserID 字段（gorm:"index"）：SignalTradeRecord(backend/models/signal_trade_record.go:12)、Skill(models.go:1910)、CustomStrategy(1942)、MCPServer(1855)、DailyReview(2136)、MorningStrategy(2165)、PromptBacktestTask(2194)、PromptBacktestPick(2221)。见 D13。
    DailyReview.ReviewDate(models.go:2140) 与 MorningStrategy.StrategyDate(models.go:2169) 的单列 uniqueIndex 改为复合唯一索引 (user_id + 日期列)，索引名参考 backend/models/signal_record.go:19-23 的 idx_signal_unique 写法。见 D14。
    不得改动其它字段与既有 TableName。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./backend/models/ && go vet ./backend/models/
  </verify>
  <done>AC-15 的模型层部分就位；同一天不同用户可共存（唯一性由迁移层落地验证）</done>
  <depends_on></depends_on>
</task>

<task id="T05" parallel="true" status="pending">
  <name>修复数据层写路径的 user_id 赋值缺失</name>
  <read_files>
    backend/data/stock_data_api.go
    backend/data/prompt_template_api.go
    backend/data/stock_group_api.go
    backend/data/fund_data_api.go
    backend/data/signal_record_api.go
  </read_files>
  <write_files>
    backend/data/stock_data_api.go
    backend/data/prompt_template_api.go
    backend/data/stock_group_api.go
    backend/data/fund_data_api.go
  </write_files>
  <action>
    修「读对写错」类缺陷（割裂 A），一律采用 D6 的签名强制形态：函数签名带 userID uint，并在函数内部赋值给落库对象，不依赖调用方预置。
    目标点：
    1) stock_data_api.go:544 Follow / 564 UnFollow / 574 SetCostPriceAndVolume / 588 SetAlarmChangePercent / 664 SetTradingPrice / 693 —— 写操作补 user_id，且按 stock_code 的删改必须带 user_id 条件（否则跨用户覆盖他人持仓成本与止盈止损）。
    2) prompt_template_api.go:90 AddPrompt 复制 template.UserID、119 DelPrompt / 132 Update 按 id 操作时补归属校验。
    3) stock_group_api.go:58 AddGroup / 131 AddStockGroup 补 UserID、143/149 RemoveGroup 按 group_id 删时补归属。
    4) fund_data_api.go:937 FollowFund 补 UserID。
    桌面端调用点传 userID=0 保持原行为。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./backend/data/ && go vet ./backend/data/
  </verify>
  <done>AC-13 AC-14 的数据层部分就位</done>
  <depends_on></depends_on>
</task>

<task id="T06" parallel="true" status="pending">
  <name>settings 全局模板只复制非敏感字段 + 密钥留空不修改</name>
  <read_files>
    backend/data/settings_api.go
    backend/data/user_filter.go
  </read_files>
  <write_files>
    backend/data/settings_api.go
  </write_files>
  <action>
    两处改动，只改函数体，不动 Settings 结构体：
    1) GetSettingConfigByUserID（settings_api.go:617-660）：删掉 635 行的 *settings = *defaultSettings 整行浅拷贝与 641 行复制 user_id=0 的 AI 配置。改为按公开字段白名单逐字段拷贝非敏感值，敏感字段一律留空；AI 配置同理只拷贝非敏感字段。见 D3。
    2) UpdateConfigByUserID（settings_api.go:723+）：对敏感字段做「留空 = 不修改」——构建 Updates map 时跳过值为空字符串的敏感字段键，其余字段照常。见 D4。
    注意 695-707 行 UpdateContractProxies 用的是 user_id=0 的全局行（合约代理是全局资源），该处不动。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./backend/data/ && go vet ./backend/data/
  </verify>
  <done>AC-3 AC-4 的服务端语义就位：新用户不继承全局密钥；空值不覆盖既有密钥</done>
  <depends_on>T01</depends_on>
</task>

<task id="T07" parallel="true" status="pending">
  <name>handler 层接入脱敏投影</name>
  <read_files>
    internal/handlers/setting_handler.go
    internal/handlers/ai_handler.go
    backend/data/user_filter.go
  </read_files>
  <write_files>
    internal/handlers/setting_handler.go
    internal/handlers/ai_handler.go
  </write_files>
  <action>
    1) setting_handler.go:280 GetAppConfig：把 data.GetSettingConfigByUserID(userID) 的结果改为经 data.ToPublicSettingConfig 投影后返回（响应 data 仍是 map，结构与前端既有取值兼容，敏感字段消失、改为 xxxConfigured 布尔）。
    2) ai_handler.go:263 GetAIConfigs：settingConfig.AiConfigs 改为经 data.ToPublicAIConfigs 投影。
    3) ai_handler.go:62 与 ai_handler.go:339 的其它配置读取点：若响应体含密钥同样走投影（逐个核对，桌面无关的 Web 路由才改）。
    不得改动 UpdateAppConfig / UpdateAiConfigs 的入参绑定逻辑（写入端由 T06 的留空保护兜底）。见 D1。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./internal/handlers/ && go vet ./internal/handlers/
  </verify>
  <done>AC-1 AC-2：GET /config 与 GET /ai/configs 响应体不含任何密钥明文</done>
  <depends_on>T01</depends_on>
</task>

<task id="T08" parallel="true" status="pending">
  <name>迁移补 8 张表的 user_id 列并重建复合唯一索引</name>
  <read_files>
    internal/migrations/web_migrations.go
    backend/models/models.go
  </read_files>
  <write_files>
    internal/migrations/web_migrations.go
  </write_files>
  <action>
    1) web_migrations.go:15-28 的 migrateUserIDColumns 数组补 8 张表：daily_reviews / morning_strategies / prompt_backtest_tasks / prompt_backtest_picks / skills / custom_strategies / mcp_servers / signal_trade_record。沿用同文件既有的补列模式。
    2) 新增复合唯一索引迁移：检测 daily_reviews 与 morning_strategies 的旧单列唯一索引（SQLite 下由 gorm uniqueIndex 自动命名），DROP 后按 (user_id, 日期列) 重建。迁移必须幂等（重复执行不报错），且失败不阻断服务启动。
    3) 沿用该文件既有的 migrateMissingColumns 辅助模式，不引入新的 SQLite 专有语法（AC 校验项 STATIC-04）。见 D13 D14。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./internal/migrations/ && go vet ./internal/migrations/
  </verify>
  <done>AC-15 AC-16：旧库启动后 8 张表具备 user_id 列、复合唯一索引生效、数据不丢</done>
  <depends_on>T04</depends_on>
</task>

<task id="T09" parallel="true" status="pending">
  <name>路由越权收口至 admin 分组</name>
  <read_files>
    internal/webserver/server.go
  </read_files>
  <write_files>
    internal/webserver/server.go
  </write_files>
  <action>
    按 VD-2 的分域判据调整路由挂载：
    1) server.go:185 DELETE /signals/trades 从 protected 移入 globalAdmin 分组（server.go:190-191）。
    2) server.go:409-412 GET /mcp/servers 与 /mcp/servers/:id 与 /mcp/servers/:id/tools 与 /mcp/tools 从 protected 移入 mcpAdmin 分组（server.go:413-414）。写侧 416-421 已在 mcpAdmin，不动。
    3) server.go:441-442 POST /custom-strategies 与 DELETE /custom-strategies/:id 移入 admin 分组（server.go:579-580）。GET 保持 protected（公共策略池可读）。
    4) 保持 globalAdmin / mcpAdmin / admin 各组的现有 AdminRequired() 挂载不变。见 D7 D8 D9。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./internal/webserver/ && go vet ./internal/webserver/
  </verify>
  <done>AC-6 AC-7 AC-10：三类越权路由对普通用户返回 403</done>
  <depends_on>T04</depends_on>
</task>

<task id="T10" parallel="true" status="pending">
  <name>cron 任务 SSRF 拦截 + TaskType 白名单 + UserID 传递</name>
  <read_files>
    backend/agent/cron_task_api.go
    backend/agent/agent_api.go
    backend/security/ssrf.go
  </read_files>
  <write_files>
    backend/agent/cron_task_api.go
  </write_files>
  <action>
    1) executePromptPlazaSync（cron_task_api.go:507）：在使用 params.ApiBase（537 行 NewPlazaSyncService 之前）插入 security.IsSSRFBlockedHost 校验，命中内网/环回/链路本地则返回明确错误并中止，不发起任何请求。解析出的 host 需含端口时先剥离端口再判定。
    2) executeTaskByType（cron_task_api.go:237-261）：TaskType 增加白名单校验，未知类型直接报错返回（当前 default 分支只打日志）。
    3) executeMarketAnalysis（cron_task_api.go:396-401）与 executeStockAnalysis：ChatRequest 补 UserID: task.UserID（字段已存在 backend/agent/agent_api.go:150）。
    4) 创建与更新任务时校验 params.PromptId / params.AiConfigId 归属当前用户（避免引用他人配置）。见 D10 D11。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./backend/agent/ && go vet ./backend/agent/
  </verify>
  <done>AC-8 AC-9：内网地址被拦截且监听器零命中；Agent 调用携带 task.UserID</done>
  <depends_on>T02</depends_on>
</task>

<task id="T11" parallel="true" status="pending">
  <name>频繁交易检查改走带用户过滤的 services 实现</name>
  <read_files>
    internal/handlers/web_handler.go
    backend/services/trading_service.go
  </read_files>
  <write_files>
    internal/handlers/web_handler.go
  </write_files>
  <action>
    web_handler.go:746-754 的 CheckFrequentTrading handler：取 middleware.GetUserIDFromContext(c)，改调 backend/services/trading_service.go:613 的 CheckFrequentTradingWithUser(stockCode, userID)，不再调用 data 层无过滤版本。
    同时核对 services 版缺少 data 版的「7 天内 5 次上限」检查（stock_data_api.go:3910-3919）。若该上限是产品要求，则在 services 版补齐以保持两端语义一致；若不是，在本任务产物中记录该差异（AC 风险 R8）。
    不得改动 data 层的 CheckFrequentTrading（桌面端共用）。见 D12。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./internal/handlers/ && go vet ./internal/handlers/
  </verify>
  <done>AC-11：跨用户探测交易行为的侧信道关闭</done>
  <depends_on></depends_on>
</task>

<task id="T12" parallel="true" status="pending">
  <name>AI 会话与 Agent 反馈写路径补归属</name>
  <read_files>
    backend/data/ai_assistant_api.go
    backend/agent/agent_feedback_api.go
    internal/handlers/web_handler.go
    backend/models/models.go
  </read_files>
  <write_files>
    backend/data/ai_assistant_api.go
    backend/agent/agent_feedback_api.go
    internal/handlers/web_handler.go
    backend/models/models.go
  </write_files>
  <action>
    1) backend/data/ai_assistant_api.go:77 的更新分支补 .Where("user_id = ?", userID) 条件（查询侧 71 行已有），防同 sessionId 跨用户互相覆盖。
    2) backend/agent/agent_feedback_api.go:63-64 的幂等查询补 user_key 条件；fb.UserKey 允许由 handler 传入但需服务端覆盖为可信值。
    3) internal/handlers/web_handler.go:2670 SubmitAgentFeedbackHandler：服务端覆盖 fb.UserKey（用当前登录用户 id 派生），不接受前端伪造值。
    4) backend/models/models.go 的 AgentFeedback 补 UserID 字段（gorm:"index"），使其可按用户隔离。见 D6。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./backend/data/ ./backend/agent/ ./internal/handlers/ && go vet ./backend/data/
  </verify>
  <done>AC-18：会话与反馈落库归属正确，幂等更新不误改他人</done>
  <depends_on></depends_on>
</task>

<task id="T13" parallel="true" status="pending">
  <name>Agent 侧复盘/盘前/画像不再读取全用户交易数据</name>
  <read_files>
    backend/agent/daily_review_api.go
    backend/agent/morning_strategy_api.go
    backend/agent/user_profile_learner.go
    backend/services/trading_service.go
    backend/data/stock_data_api.go
  </read_files>
  <write_files>
    backend/agent/daily_review_api.go
    backend/agent/morning_strategy_api.go
    backend/agent/user_profile_learner.go
  </write_files>
  <action>
    割裂 C 修复：三个 Agent 入口在拼装 prompt 素材时，当前调用的是 data 层忽略 UserID 的 GetTradingRecordList / GetTradingRecordStatistics（daily_review_api.go:194/210、morning_strategy_api.go:236、user_profile_learner.go:281）。
    改为走 backend/services/trading_service.go 中已正确过滤的实现，并把当前任务所属的 userID 传进去（userID=0 时保持桌面行为）。
    不得修改 data 层 GetTradingRecordList 的签名（桌面端共用，会引发回归）——见 D15。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./backend/agent/ && go vet ./backend/agent/
  </verify>
  <done>AC-17：为用户 B 生成的复盘/盘前/画像素材不含用户 A 的交易明细</done>
  <depends_on>T11</depends_on>
</task>

<task id="T14" parallel="true" status="pending">
  <name>用户画像与报告归档按 userID 分目录</name>
  <read_files>
    backend/agent/agent.go
    backend/agent/user_profile_learner.go
    backend/agent/agent_context.go
    backend/agent/agent_api.go
  </read_files>
  <write_files>
    backend/agent/agent.go
    backend/agent/user_profile_learner.go
    backend/agent/agent_context.go
    backend/agent/agent_api.go
  </write_files>
  <action>
    1) backend/agent/agent.go 新增 UserRootDir(userID uint) string：userID==0 时返回原 RootDir()（桌面端零影响），userID>0 时返回 filepath.Join(RootDir(), "users", strconv.FormatUint(uint64(userID), 10))。不改 RootDir() 签名。见 D16。
    2) 用户画像路径两处**手工重复拼接**都要改：user_profile_learner.go:51 的 userProfilePath() 与 agent_context.go:113 的 loadUserProfile() —— 两处必须指向同一路径，否则读写不一致（风险 R5）。
    3) 报告归档 agent_api.go:171-173 的 filepath.Join(rootDir, "memory", 日期) 改为按 userID 分目录。
    4) 旧数据回退规则：读取时先查用户目录，未命中回退公共目录（迁移前的老用户历史数据不丢）。见 02a M-3。
    5) 上述涉及 userID 的函数需向上追溯调用链补 userID 参数；userID=0 保持原行为。skills 与知识库本批次不拆（VD-3 C2）。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./backend/agent/ && go vet ./backend/agent/
  </verify>
  <done>AC-28 的代码部分就位：A 与 B 的画像/报告互不可见，旧数据仍可读</done>
  <depends_on></depends_on>
</task>

<task id="T15" parallel="true" status="pending">
  <name>前端登出吊销 token + 业务缓存按用户命名空间</name>
  <read_files>
    frontend/src/components/layout/WebLayout.vue
    frontend/src/utils/auth.js
    frontend/src/services/api.js
    frontend/src/services/wails-bridge.js
  </read_files>
  <write_files>
    frontend/src/components/layout/WebLayout.vue
    frontend/src/utils/auth.js
    frontend/src/services/wails-bridge.js
  </write_files>
  <action>
    1) WebLayout.vue:127-141 handleLogout：改为 async，onPositiveClick 先 await apiService.logout()（api.js:109 已实现，服务端会吊销 token），try/catch 兜底后再 Auth.clearToken() + 跳转。apiService 已在 105 行 import。见 D21。
    2) auth.js 新增 forUser(userId) 前缀生成器与 clearUserNamespace(userId)（按前缀批量清理 localStorage）。token 与 user_info 保持全局键（多标签页共享会话，不做命名空间化）。见 D22。
    3) 业务偏好类缓存改为按用户命名空间：signal-monitor-settings / okx-signal-monitor-settings / okx-live-signal-monitor-settings（signalMonitor.ts:103-105）、go-stock-agent-* 与 go-stock-ai-* 系列（FloatingAgentAssistant.vue:564-573、FloatingAiAssistant.vue:331、useAgentSessions.js:16）、dailyReviewUserChoice / morningStrategyUserChoice、okxPanelLever:* / okxPanelSplitPct:* 等。
    4) 前端 source 改动后必须重新构建 dist（frontend/dist 是 Web 端实际服务的目录，见项目记忆「改了源码 ≠ 用户看到」）。
  </action>
  <verify>
    cd e:/LLM/go-stock/frontend && node node_modules/vite/bin/vite.js build --outDir ../frontend-dist-tmp --emptyOutDir false && cd .. && grep -c "apiService.logout" frontend/src/components/layout/WebLayout.vue
  </verify>
  <done>AC-19 AC-20：登出后旧 token 立即失效；B 登录读不到 A 的业务缓存</done>
  <depends_on></depends_on>
</task>

<task id="T16" parallel="true" status="pending">
  <name>前端设置页密钥改为「已配置」显示且保存不下发密钥</name>
  <read_files>
    frontend/src/views/settings.vue
    frontend/src/components/settings.vue
    frontend/src/services/wails-bridge.js
  </read_files>
  <write_files>
    frontend/src/views/settings.vue
    frontend/src/components/settings.vue
    frontend/src/services/wails-bridge.js
  </write_files>
  <action>
    1) 定位 Web 端设置页组件（frontend/src/views/settings.vue 或 frontend/src/components/settings.vue，二者取实际存在者）。
    2) 读取 /config 后：密钥输入框不显示明文，改为「已配置 / 未配置」标签 + 空输入框 + 提示「留空表示不修改」。
    3) 保存时构造的 payload **不含任何密钥字段**（除非用户本次显式输入了新值）。这是防止密钥横向扩散扩散到每个用户行的前端侧措施（AC-5），服务端 T06 的留空保护是第二道防线。
    4) 不得改 frontend/wailsjs/。
  </action>
  <verify>
    cd e:/LLM/go-stock/frontend && node node_modules/vite/bin/vite.js build --outDir ../frontend-dist-tmp --emptyOutDir false
  </verify>
  <done>AC-5：保存请求体不含密钥值；用户仍可编辑自己未配置的密钥字段</done>
  <depends_on>T07</depends_on>
</task>

<task id="T17" parallel="true" status="pending">
  <name>admin 越权/提权防护 + 删除用户级联清理</name>
  <read_files>
    internal/handlers/admin_handler.go
    backend/models/user.go
    internal/webserver/server.go
  </read_files>
  <write_files>
    internal/handlers/admin_handler.go
  </write_files>
  <action>
    1) 自我提权防护：普通用户不得修改自身 role 为 admin；UpdateUserInfoHandler / UpdateUserRoleHandler / ResetUserPasswordHandler / UpdateUserActiveStatus 必须校验操作者具备目标权限（admin vs super_admin 分级参考 internal/middleware/role.go:30-44 的 rolePermissions）。PermissionRequired 本批次不启用（D23），改为在 handler 内显式判定。
    2) DeleteUserHandler 级联清理：删除用户时一并清理该用户在各私有表的数据（自选股 / 提示词 / 交易记录 / 定时任务 / 会话 / 反馈 / 分组等），不留孤儿行。
    3) 不得修改 backend/models/user.go 的字段定义。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./internal/handlers/ && go vet ./internal/handlers/
  </verify>
  <done>AC-21 AC-22：普通用户无法提权或操作他人账号；删用户不留私有数据孤儿行</done>
  <depends_on></depends_on>
</task>

<task id="T18" parallel="true" status="pending">
  <name>广场代理路径穿越防护</name>
  <read_files>
    internal/handlers/plaza_handler.go
  </read_files>
  <write_files>
    internal/handlers/plaza_handler.go
  </write_files>
  <action>
    PlazaProxy 的 req.Path 做 path.Clean 归一化并拒绝含 .. 的路径；归一化后仍需校验目标在允许的广场根路径内。base 的 SSRF 校验（plaza_handler.go:422 调 isSSRFBlockedHost）保持不变，改为调用 T02 导出的 security.IsSSRFBlockedHost。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build ./internal/handlers/ && go vet ./internal/handlers/
  </verify>
  <done>AC-23：含 .. 的路径被拒绝，不返回越界文件</done>
  <depends_on>T02</depends_on>
</task>

<task id="T20" parallel="true" status="pending">
  <name>实现越权用例验证器 isolation-verify</name>
  <read_files>
    internal/webserver/server.go
    internal/handlers/auth_handler.go
    .devflow/013-user-isolation-audit-2026-11-05/audit-report.md
  </read_files>
  <write_files>
    tools/isolation-verify/main.go
  </write_files>
  <action>
    新建 Go 命令（仅标准库 + 项目内包）：
    1) 复制生产库到临时目录作为隔离 DB，起真实 Web server（httptest 随机端口，不依赖固定端口）。
    2) 注册两个用户：攻击者 userA（普通）与受害者 userB；播种跨用户数据（全局密钥、admin 的信号流水、MCP 配置含 Bearer token、自选股、提示词、交易记录）。
    3) 实现 IV-01 ~ IV-24 共 24 条用例（对照 01-analysis.md 的 AC 清单），每条输出 PASS/FAIL + 断言详情。
    4) 活体监听器（net.Listen）验证 SSRF 用例：断言内网监听器收到 0 请求。
    5) 输出 JSON + 文本报告；退出码非 0 表示有用例失败。
    关键：用例必须能在修复前 FAIL、修复后全 PASS —— 本任务完成后先跑一次记录「修复前基线」。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build -o /dev/null ./tools/isolation-verify/ && go run ./tools/isolation-verify/ --report C:/tmp/iv-baseline.json
  </verify>
  <done>AC 的 IV 类验证手段就位，并产出修复前基线报告</done>
  <depends_on>T01</depends_on>
</task>

<task id="T21" parallel="true" status="pending">
  <name>实现存量清洗命令 fix-user-isolation</name>
  <read_files>
    backend/data/settings_api.go
    backend/models/models.go
    backend/db/db.go
  </read_files>
  <write_files>
    tools/fix-user-isolation/main.go
  </write_files>
  <action>
    新建 Go 命令：
    1) 默认 dry-run：只打印变更清单（表名 / 影响行数 / 字段名 / 前后值掩码），**零写入**。
    2) --apply 时：先把 DB 文件复制为 stock.db.YYYYMMDD-HHMMSS.bak，再在事务中执行：
       ① 把用户行中「与全局行逐字节相同」的密钥字段清空（用户自己配的、不同于全局的保留）——对应 D20 与 AC-26；
       ② 把 ai_config 中 user_id IS NULL 的行归位到 user_id=0（不删行，保留管理员真实付费配置）——对应 D19 与 AC-27；
       ③ 输出「归属无法自动判定、需人工确认」的清单（如 signal_trade_record 历史行归入 user_id=0）。
    3) 必须幂等：重复执行结果一致。
    4) 禁止在服务启动路径中自动调用本命令（AC-25）。
  </action>
  <verify>
    cd e:/LLM/go-stock && go build -o /dev/null ./tools/fix-user-isolation/ && go run ./tools/fix-user-isolation/ --db C:/tmp/fix-test.db
  </verify>
  <done>AC-25 AC-26 AC-27：dry-run 零写入、apply 有备份、清洗语义正确且幂等</done>
  <depends_on></depends_on>
</task>

<task id="T22" parallel="true" status="pending">
  <name>白名单完整性守卫单元测试</name>
  <read_files>
    backend/data/settings_api.go
    backend/data/user_filter.go
  </read_files>
  <write_files>
    backend/data/user_filter_test.go
  </write_files>
  <action>
    用反射遍历 Settings 的全部字段与 AIConfig 的全部字段，断言每个字段都被登记在「公开白名单」或「敏感黑名单」之一；未登记字段导致测试失败并打印字段名。
    同时断言：ApplyUserFilter 在 userID=0 时不追加任何 Where 条件、在 userID>0 时追加 user_id 条件；ToPublicSettingConfig 的输出中不出现任何敏感字段名，且敏感字段对应的 xxxConfigured 布尔位存在。
    该测试是 D2 的落地手段（白名单默认安全的兜底）。
  </action>
  <verify>
    cd e:/LLM/go-stock && go test ./backend/data/ -run "TestPublicSetting|TestApplyUserFilter" -count=1
  </verify>
  <done>AC-12 的守护机制就位：新增 Settings 字段未登记时 CI 会红</done>
  <depends_on>T01</depends_on>
</task>

<task id="T23" parallel="true" status="pending">
  <name>静态集合差检查脚本</name>
  <read_files>
    internal/webserver/server.go
    frontend/src/services/wails-bridge.js
    internal/handlers
  </read_files>
  <write_files>
    tools/isolation-verify/static_checks.sh
  </write_files>
  <action>
    写一个静态检查脚本，产出 STATIC-01 ~ STATIC-05 的结论：
    01 ApplyUserFilter 的引用点数量（断言 ≥5）与手写 Where("user_id = ?") 的残留点清单；
    02 crypto fallback key 长度断言（16/24/32 之一）；
    03 server.go 中每条 protected 路由是否挂了 AuthRequired（逐条匹配中间件，列出未挂的）；
    04 本批次新增代码中不出现新的 SQLite 专有语法（pragma_ / sqlite_ / AUTOINCREMENT）；
    05 internal/handlers → server.go 路由 → wails-bridge.js 导出 三处成对集合差（012 批次血泪固化）。
  </action>
  <verify>
    cd e:/LLM/go-stock && bash tools/isolation-verify/static_checks.sh
  </verify>
  <done>AC 的 STATIC 类验证手段就位</done>
  <depends_on></depends_on>
</task>

<task id="T24" parallel="false" status="pending">
  <name>全量实机复现 + 回归 + 验收报告</name>
  <read_files>
    .devflow/014-user-isolation-fix-2026-11-05/01-analysis.md
    .devflow/014-user-isolation-fix-2026-11-05/02-design.md
  </read_files>
  <write_files>
    .devflow/014-user-isolation-fix-2026-11-05/05-test-report.md
  </write_files>
  <action>
    1) 跑 tools/isolation-verify 全量用例，要求 IV-01 ~ IV-24 全 PASS（对照 T20 的修复前基线）。
    2) 跑 tools/fix-user-isolation 的 dry-run 与 apply（对隔离库副本），核对 SQL-01 ~ SQL-15。
    3) 跑 tools/isolation-verify/static_checks.sh，核对 STATIC-01 ~ STATIC-05。
    4) 回归：go build ./web/、go build ./backend/...、go vet、现有定向 go test；确认桌面端 go build ./... 通过（Wails toolchain）。
    5) playwright 实机确认设置页「已配置」显示与登出吊销流程，截图存档。
    6) 产出 05-test-report.md，AC 覆盖率 ≥90%（28 条中至少 26 条有通过用例）。
  </action>
  <verify>
    cd e:/LLM/go-stock && go run ./tools/isolation-verify/ --report C:/tmp/iv-final.json && bash tools/isolation-verify/static_checks.sh
  </verify>
  <done>全部 AC 有验证结论，AC 覆盖率 ≥90%，无未解决 P0/P1 缺陷</done>
  <depends_on>T20,T21,T22,T23,T06,T07,T08,T09,T10,T11,T12,T13,T14,T15,T16,T17,T18</depends_on>
</task>
```

---

## 状态字段说明

- `status="pending"` — 未开始
- `status="in_progress"` — 进行中（同时只允许一个非 `[P]` 任务为此状态）
- `status="done"` — 已完成（verify 通过）
- `status="blocked"` — 阻塞（必须在文件末尾「阻塞日志」记录）

**AC 覆盖对照**（G6 覆盖率 ≥90% 的依据）：

| AC | 承载任务 | 验证编号 |
|---|---|---|
| AC-1 | T07 | IV-01 |
| AC-2 | T07 | IV-02 |
| AC-3 | T06 | IV-03, SQL-01 |
| AC-4 | T06 | IV-04, SQL-02 |
| AC-5 | T16 | IV-05, SQL-03 |
| AC-6 | T09 | IV-06, SQL-04 |
| AC-7 | T09 | IV-07 |
| AC-8 | T02, T10 | IV-08 |
| AC-9 | T10 | IV-09 |
| AC-10 | T09 | IV-10, SQL-05 |
| AC-11 | T11 | IV-11 |
| AC-12 | T01, T22 | STATIC-01 |
| AC-13 | T05 | IV-12, SQL-06 |
| AC-14 | T05 | IV-13, SQL-07 |
| AC-15 | T04, T08 | SQL-08, SQL-09 |
| AC-16 | T08 | SQL-10 |
| AC-17 | T13 | IV-14 |
| AC-18 | T12 | IV-15, SQL-11 |
| AC-19 | T15 | IV-16 |
| AC-20 | T15 | IV-17 |
| AC-21 | T17 | IV-18 |
| AC-22 | T17 | IV-19, SQL-12 |
| AC-23 | T18 | IV-20 |
| AC-24 | T03 | STATIC-02, IV-21 |
| AC-25 | T21 | IV-22 |
| AC-26 | T21 | SQL-13 |
| AC-27 | T21 | SQL-14 |
| AC-28 | T14, T21 | IV-23, SQL-15 |

**覆盖率：28/28 = 100%**（门禁要求 ≥90%）

---

## 阻塞日志

> 暂无阻塞。运行时如出现，按 `task_id | 阻塞描述 | 尝试过的方案 | 需要谁决策 | 时间` 追加。

---

## Fix 任务（来自 REVIEW / INTEGRATION）

> Phase 6 三层对抗审查（Blind / Edge / Acceptance）与 Phase 5 测试失败项，在此登记为 Fix 任务，格式同上（id / name / read_files / write_files / action / verify / done / depends_on）。

**当前：空**（Phase 5/6 尚未执行）
