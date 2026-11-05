# 014 用户隔离修复 —— 边界与异常路径审查报告

> 审查对象：`a383bd2`（修复前）→ `831da27`（当前 HEAD）
> 审查角度：**边界与异常路径**（空值 / 零值 / 并发竞态 / 编码绕过 / 时序 / 事务边界 / 错误吞异常）
> 审查方式：**实际执行验证** —— 编写临时 Go 测试（`zz_edge*_tmp_test.go`）在真实 SQLite 库、
> 真实 DNS、真实 HTTP 建连下逐条验证，验证完成后全部删除临时文件，仓库源文件零修改。
> 审查日期：2026-11-05
>
> **追加轮次（2026-11-05 晚）**：审查期间 HEAD 前进到 `a08e3c9`（新增 `d0fee3d` / `a08e3c9` 两个 commit）。
> 其中 `d0fee3d` 引入了 3 个新的 cron 执行器（`daily_review` / `morning_strategy` / `recommend_backtest`），
> 打开了新的隔离面。**第二轮**（EDGE-15 ~ EDGE-19）对这些新路径做了补充实测，
> 并顺带发现 014 批次「加了 `user_id` 列但读写路径未接上」的**半完成隔离**。
> 两个追加 commit 未触及第一轮审查的任何文件（`git diff --stat 831da27..HEAD` 仅 `cron_task_api.go` +99 行），
> 故 EDGE-01 ~ EDGE-14 结论**全部不受影响**。

---

## 1. 结论

### 总体判断：**主流程修复扎实，但存在 3 个 P0 级边界漏洞与 1 个 P1 持久性降级**

> **两轮合计结论**：P0×4 / P1×5 / P2×7，共 **19 项 EDGE**。
> 第一轮（EDGE-01 ~ EDGE-14）针对 `a383bd2 → 831da27`；
> 第二轮（EDGE-15 ~ EDGE-19）针对 HEAD 前进后新增的 cron 执行器与「半完成隔离」面。

014 批次的主流程（配置三分类模型、`ApplyUserFilter`、`ToPublicSettingConfig`、
`UpdateConfigByUserID` 归属校验、admin 越权收口）实现质量高，**实测未发现名单重叠、
未登记字段、字段归属错乱、admin 提权/越级等问题**。

但边界路径上仍存在**未走主流程的旁路**，其中 3 个是 013 审计 P0 的同类复发：

| 级别 | 数量 | 摘要 |
|---|---|---|
| **P0** | 4 | ① 画像设置接口把全局行 14 个密钥整行复制给新用户<br>② 用户画像「公共目录回退」跨用户可读<br>③ 广场代理把服务端会话 Token 转发到用户指定主机<br>④ **（第二轮）`GetSettingConfig()` 把所有用户的 AI 配置连同明文 ApiKey 载入内存** |
| **P1** | 5 | ④ SSRF 校验与建连两次独立解析（DNS rebinding 窗口）<br>⑤ 唯一索引降级后永久不修复<br>⑥ 停用/删除用户的旧 token 仍有效<br>⑦ 迁移的历史行全部归入 `user_id=0`<br>⑧ **（第二轮）提示词回测任务/选股「加了 user_id 列但读写路径全未接」** |
| **P2** | 7 | ⑨~⑮ 路径编码变体放行 / 吊销黑名单无界增长 / 孤儿行残留 / 密钥无法用空白清除 / user_id 负数环绕 / 解析失败 fail-closed 误伤业务 / 迁移失败仅告警 |
| **P1/P2** | 3 | **（第二轮）⑯ 推荐回测结果表无 `user_id` 列且挂在非 admin 路由**<br>**⑰ cron 复盘/盘前策略用全局 AI 配置 ID**<br>**⑱ `GetSettingConfig()` 的 `First()` 取到任意用户行**<br>**⑲ `FirstAiConfigId()` 不校验 aiConfigId 归属** |

**核心判断**：014 批次修的是「**主流程的字段级脱敏**」，但漏掉了三类**旁路**：
1. **复制路径旁路**（EDGE-01）—— 修好了 `GetSettingConfigByUserID`，但 `SetProfileLearnAiConfigIdByUserID`
   用了另一条未脱敏的复制路径；
2. **回退路径旁路**（EDGE-02）—— 主路径分目录隔离了，但公共目录回退把隔离抵消；
3. **出网路径旁路**（EDGE-03/04）—— 主机校验做了，但目标主机本身由用户完全控制。

第二轮补充了第四类：
4. **半完成隔离旁路**（EDGE-16 / EDGE-18）—— 014 批次给 `prompt_backtest_tasks` /
   `prompt_backtest_picks` 补了 `UserID` 字段和迁移，但**写入不赋值、读取不过滤**，
   加了列等于没加；而 `GetSettingConfig()` 这条「桌面端全局语义」的读取路径在 Web 端
   被 cron 执行器复用，把所有用户的密钥拖进了跨用户任务。

> **本次审查全部结论均有实测证据**，证据中的 `t.Logf` 输出为实际运行结果。

---

## 2. 边界问题清单

### EDGE-01 —— P0：`SetProfileLearnAiConfigIdByUserID` 把全局行 14 个密钥整行复制给新用户

**位置**：`backend/agent/user_profile_api.go:199-208`

**触发条件（具体输入值）**：
1. 全局行（`user_id=0`）的 `settings` 表中配有密钥，例如
   `tushare_token='GLOBAL-TUSHARE'`、`okx_api_key='GLOBAL-OKX-APIKEY'`、
   `okx_secret_key='GLOBAL-OKX-SECRET'`、`okx_passphrase='GLOBAL-OKX-PASS'`、
   `okx_live_api_key` / `okx_live_secret_key` / `okx_live_passphrase`、
   `iwencai_api_key` / `em_api_key` / `deepseek_search_api_key`、
   `ding_robot`（内含 access_token）、`feishu_robot`（内含 hook token）、
   `feishu_secret`、`feishu_app_secret`；
2. 新注册用户（尚无自己的 `settings` 行）；
3. 该用户调用 `POST /api/v1/user-profile/learn-ai-config`，body `{"aiConfigId": 5}`。

**实测结果**（`backend/agent` 包临时测试）：
```
[INFO] [agent/user_profile_api.go:207] 画像学习模型已设置为 aiConfigId=5 (userID=77，自默认配置复制)
新用户行 user_id=77 复制后：
  TushareToken="GLOBAL-TUSHARE"
  OKXApiKey="GLOBAL-OKX-APIKEY" OKXSecretKey="GLOBAL-OKX-SECRET" OKXPassphrase="GLOBAL-OKX-PASS"
  OKXLiveApiKey="GLOBAL-OKX-LIVE-API" OKXLiveSecretKey="GLOBAL-OKX-LIVE-SECRET" OKXLivePassphrase="GLOBAL-OKX-LIVE-PASS"
  IwencaiApiKey="GLOBAL-IWENCAI" EmApiKey="GLOBAL-EM" DeepSeekSearchApiKey="GLOBAL-DEEPSEEK"
  DingRobot="https://oapi.dingtalk.com/robot/send?access_token=GLOBAL-DING"
  FeishuRobot="https://open.feishu.cn/open-apis/bot/v2/hook/GLOBAL-FEISHU" FeishuSecret="GLOBAL-FEISHU-SECRET" FeishuAppSecret="GLOBAL-FEISHU-APP-SECRET"
=> 泄漏到用户行的机密字段数: 14 / 14
```

**对照组**（同一全局行，走已修复的 `GetSettingConfigByUserID`）：
```
GetSettingConfigByUserID(88): TushareToken="" OKXApiKey=""
```
→ 主路径已正确脱敏，**旁路未修**。

**根因**：`user_profile_api.go:199` 用 `db.Dao.Where("user_id = ?", 0).First(&def)` 取出**整行** `Settings`，
随后 `db.Dao.Create(&def)` 直接建行。代码注释自称「复制系统默认配置为新用户行（对齐 GetSettingConfigByUserID 的复制语义）」，
但 **`GetSettingConfigByUserID` 的复制语义是「只复制公开字段」（`CopyPublicSettingValues`）**，
此处并未调用它 —— 属于**语义漂移**（与 014 批次修复 `GetSettingConfigByUserID` 时犯的同一类错）。

**可达性**：`internal/webserver/server.go:565` → `POST /api/v1/user-profile/learn-ai-config` →
`internal/handlers/web_handler.go:2652` → `agent.NewUserProfileApi().SetProfileLearnAiConfigIdByUserID(userID, req.AiConfigId)`。
路由仅挂 `AuthRequired`，**任意登录用户**即可触发。

**影响**：新用户拿到管理员/全局的 **OKX 实盘与模拟盘 API Key+Secret+Passphrase**（可下单、可提现）、
Tushare Token、DeepSeek 搜索 Key、钉钉/飞书 Webhook（含 access_token）。
`okxEnableTrade` / `okxAutoPoolLive` 等开关虽然也在公开名单里会被复制为 `true`，
但 `OKXLiveApiKey` 等密钥一旦到手，用户自己的配置行即可用管理员的额度与权限发起实盘交易。

**建议修法**：
```go
// backend/agent/user_profile_api.go:199-208
def := data.Settings{}
if e := db.Dao.Where("user_id = ?", 0).First(&def).Error; e == nil {
    // 与 GetSettingConfigByUserID 对齐：只复制公开字段，机密字段留空
    newRow := &data.Settings{}
    data.CopyPublicSettingValues(newRow, &def)
    newRow.UserID = userID
    newRow.ProfileLearnAiConfigId = aiConfigId
    if e := db.Dao.Create(newRow).Error; e != nil { ... }
}
```
> 注意 `CopyPublicSettingValues` 是 `backend/data` 包的**导出函数**，可直接复用，
> 且已由 `settings_public_test.go` 守卫覆盖 —— 修复后应同时补一条守卫断言：
> 「任何以 `user_id=0` 全局行为模板创建用户行的路径，都必须经 `CopyPublicSettingValues`」。

---

### EDGE-02 —— P0：用户画像「公共目录回退」跨用户可读

**位置**：`backend/agent/user_profile_learner.go:78-81`（`userProfilePaths`）、
`backend/agent/user_profile_learner.go:95-98`（`userProfileDisabledPaths`）、
消费点 `backend/agent/agent_context.go:132-135`（`loadUserProfileFor`）、
`backend/agent/user_profile_learner.go:104-110`（`IsUserProfileEnabledFor`）

**触发条件（具体输入值）**：
1. 公共目录 `<RootDir>/memory/user_profile.md` 存在（分目录上线前的历史画像，或桌面端用户写入）；
   文件内容例如 `- 用户 1 的私密持仓：某某股票 10000 股`；
2. 任意 Web 用户（`userID=2`）的**主路径** `<RootDir>/users/2/memory/user_profile.md` 缺失；
3. 该用户发起 Agent 对话 → `agent_api.go:322` → `loadUserProfileFor(req.UserID)`。

**实测结果**（`backend/agent` 包临时测试）：
```
user=1 primary=...\users\1\memory\user_profile.md
user=1 fallback=...\memory\user_profile.md
user=2 primary=...\users\2\memory\user_profile.md
user=2 fallback=...\memory\user_profile.md
用户 2 读到的画像内容: "- 用户 1 的私密持仓：某某股票 10000 股"
=> 跨用户泄漏：用户 2 读到了公共目录里的画像内容
```
禁用标记同样跨用户：
```
用户 2 的画像启用状态（公共目录有禁用标记）= false
=> 跨用户影响：用户 1 的公共禁用标记让用户 2 的画像被禁用
```

**根因**：分目录改造把**主路径**隔离了，但保留了**公共目录回退**（`fallback`）以兼容历史数据。
问题在于回退目标是**所有用户共享的同一目录**，且**回退条件是「主路径内容为空」**——
新建 Web 用户的主路径必然为空，于是**必然**回退到公共目录。
`Clear` 的注释（`user_profile_learner.go:206`：「公共目录的历史画像保留（其它用户可能仍在读）」）
证明这是**设计已知**的，但设计者没意识到在 Web 多用户下「其它用户」= 任意其他租户。

**影响**：用户画像含持仓、关注标的、风险偏好等敏感金融信息；
同时一个用户的「禁用画像」操作会**静默关闭**其他用户的画像功能（可用性越界）。

**建议修法**：
1. **回退必须一次性迁移，不能长期回退**：迁移时把公共目录画像**复制**到每个已有 Web 用户的
   `users/<id>/memory/user_profile.md`，然后移除 `fallback` 分支；
2. 若必须保留回退，则回退路径应带用户维度（例如 `memory/legacy-<userID>/user_profile.md`），
   或回退仅在 **userID==0（桌面端）** 时生效 —— `userProfilePaths` 已经在 `userID==0` 时返回空 fallback，
   只需把 `userID>0` 的 fallback 一并去掉；
3. `IsUserProfileEnabledFor` 同理：禁用标记**不得**跨用户回退。

---

### EDGE-03 —— P0：广场代理把服务端会话 Token 转发到用户指定的主机

**位置**：`internal/handlers/plaza_handler.go:469-480`（`base = req.ApiBase`）、
`internal/handlers/plaza_handler.go:571`（`request.SetHeader("Authorization", "Bearer "+session.Token)`）、
`internal/handlers/plaza_handler.go:580`（`request.Execute(method, target)`）

**触发条件（具体输入值）**：
`POST /api/v1/plaza/proxy`，body：
```json
{"method":"GET","apiBase":"http://evil.example.com:61923","path":"/prompts"}
```
- `evil.example.com` 解析到**公网 IP**（SSRF 校验只拦内网/保留段，**不做主机白名单**）；
- 或该域名采用 DNS rebinding：第 1 次解析返回公网 IP（骗过校验），第 2 次解析（实际建连）返回 `127.0.0.1`。

**实测结果（端到端，含真实 DNS rebinding 与真实 HTTP 建连）**：
```
步骤1 SSRF 校验 isSSRFBlockedHost("evil.example.com") = false
请求成功: HTTP 200
内部服务器收到的 Host 头       = "evil.example.com:61923"
内部服务器收到的路径          = "/prompts"
内部服务器收到的 Authorization = "Bearer PLAZA-SESSION-TOKEN-SECRET"
累计 DNS 查询次数 = 4
=> P0: SSRF 校验放行后实际建连命中内网，广场会话 Token 被转发到内网服务
```
> 测试用受控 DNS 服务器实现 rebinding（第 1 次 lookup 返回 `93.184.216.34`，第 2 次返回 `127.0.0.1`），
> `Authorization` 头由测试内的本地监听器捕获。**结论成立**：校验与建连之间存在可利用窗口。

**根因（三个叠加）**：
1. `req.ApiBase` **完全由请求体控制**，而 SSRF 校验只判断「是不是内网」，不判断「是不是广场服务」；
2. 服务端持有的广场会话 `Bearer Token` 无条件转发给该目标（`:571`）；
3. SSRF 校验（`net.LookupIP`）与实际建连（`net/http` 自行解析）是**两次独立解析**，
   校验结果**未被 pin 到 DialContext**，结构上无法防 rebinding（详见 EDGE-04）。

**影响**：
- **Token 外泄**：任意登录用户可把自己的广场 Token 导到自己控制的服务器（公网路径即成立，
  无需 rebinding）。若能诱导管理员操作该接口，则泄漏的是管理员的广场 Token；
- **内网探测与访问**：配合 rebinding，可访问 `127.0.0.1` 上的服务（如本机 `stock.db` 管理接口、
  云元数据 `169.254.169.254`）。

**建议修法**：
1. **主机白名单**：`apiBase` 必须落在 `data.PromptPlazaApiBases(...)` 返回的候选集合内
   （含 `DefaultPromptPlazaApiBase` 与 `PromptPlazaApiFallbacks`），
   否则一律拒绝 —— 广场地址是**服务端配置**，不该由用户指定；
2. 若确需支持自定义广场实例，则 Token **不得**转发到非白名单主机
   （按 host 分支决定是否带 `Authorization` 头）；
3. SSRF 校验后**把已解析 IP pin 进 DialContext**（见 EDGE-04）。

---

### EDGE-04 —— P1：SSRF 校验与实际建连是两次独立解析（DNS rebinding 窗口）

**位置**：`backend/security/ssrf.go:22-38`（`IsSSRFBlockedHost` 内部 `net.LookupIP`）
vs `internal/handlers/plaza_handler.go:580`（`request.Execute` 由 `net/http` 自行解析）
vs `backend/agent/cron_task_api.go:669-674` + `backend/data/plaza_sync_service.go:36-42`（同理）

**触发条件（具体输入值）**：
受控 DNS：第 1 次 `LookupIP` 返回 `93.184.216.34`（公网），第 2 次返回 `127.0.0.1`（内网）。

**实测结果**：
```
第 1 次查询后 IsSSRFBlockedHost("rebind.attacker.test") = false（放行）
累计 DNS 查询次数 = 2
第 2 次解析 "rebind.attacker.test" -> [127.0.0.1]
累计 DNS 查询次数 = 4
=> 校验与建连使用两次独立解析，中间存在 DNS rebinding 窗口
```
```
校验1 blocked=false (查询数 +2)
校验2 blocked=true (查询数 +2)
第 3 次解析（建连时）-> [127.0.0.1]
=> PlazaProxy 对同一主机做了 2 次 SSRF 校验，每次都是独立 DNS 解析；
   随后的实际 HTTP 建连是第 3 次解析。
```
补充：`http.DefaultTransport.DialContext 是否为 nil: false`，
但**没有任何机制把校验时解析到的 IP 用于建连** —— `IsSSRFBlockedHost` 只返回 bool，
**不返回已解析 IP**，调用方在结构上无法 pin。

**根因**：`IsSSRFBlockedHost` 的签名 `func(host string) bool` 丢掉了「解析结果」这一必要信息。
注释里写的「解析真实 IP 后校验，防 DNS 重绑定」**并未真正实现** —— 它防的是「直接写内网 IP」，
防不住「域名指向变化」。

**影响**：EDGE-03 的利用前提；即便加了主机白名单，用户若能控制白名单域名的 DNS（较难）仍可绕过。

**建议修法**：把判定改为**返回已解析 IP 列表**并在建连时 pin：
```go
// backend/security/ssrf.go
func ResolveAndCheckHost(host string) ([]net.IP, error) // 解析 + 校验，返回可 pin 的 IP
// 调用方：
ips, err := security.ResolveAndCheckHost(host)
tr.DialContext = func(ctx, network, addr) (net.Conn, error) {
    // 从 addr 取 host:port，把 host 换成已校验的 ip，保留原 Host 头
}
```

---

### EDGE-05 —— P1：唯一索引降级为普通索引后**永久不修复**（隔离约束永久失效）

**位置**：`backend/data/user_isolation_migration.go:119-131`（降级分支）、
`backend/data/user_isolation_migration.go:107-117`（第 2 步「目标索引已存在且列正确 → 无需重建」）

**触发条件（具体输入值）**：
`daily_reviews` 表存在**重复的 `review_date`**（旧单列唯一索引不存在或已被手工删掉），
例如两行 `review_date='2026-01-01'`。迁移时 `ALTER TABLE ADD COLUMN user_id INTEGER DEFAULT 0`
把两行都回填为 `user_id=0`，于是 `(0, '2026-01-01')` 重复 → 建唯一索引失败。

**实测结果**：
```
--- 第 1 次迁移（模拟第 1 次启动）---
[WARN] create unique index idx_daily_review_unique on daily_reviews(user_id, review_date) failed
       (constraint failed: UNIQUE constraint failed: daily_reviews.user_id, daily_reviews.review_date (2067)),
       fallback to non-unique index
  索引 idx_daily_review_unique: unique=0
--- 第 2 次迁移（模拟第 2 次启动）---
  索引 idx_daily_review_unique: unique=0     ← 未修复
--- 第 3 次迁移 ---
  索引 idx_daily_review_unique: unique=0     ← 仍未修复
同用户(1)同日两条复盘: e1=<nil> e2=<nil>   ← 唯一约束已失效
```
**根因**：第 2 步的幂等判断只看**列集合**（`cols[0]=="user_id" && cols[1]==dateColumn`），
**不检查 `unique` 标志**。降级建的普通索引列集合完全正确 → 后续每次启动都判定「无需重建」→ 永不修复。

**并发场景下的触发**：实测并发写入期间迁移会命中同一降级路径
（`TestEdgeMigrationWithConcurrentWrites` 中出现同样的 WARN，且并发写入本身 0 错误、数据不丢）。

**影响**：降级是**静默**的（仅 WARN 日志，无告警、无启动失败）。
后果是「同一用户同一天只能有一条复盘/盘前策略」这一**隔离约束永久失效**，
同一用户可写入多条同日复盘（复盘内容可能互相覆盖/污染统计）。

**建议修法**：
1. 第 2 步的幂等判断改为**同时校验 `unique=1`**：
   ```go
   // 已是目标复合唯一索引 -> 跳过
   if isUniqueIndexWithCols(indexName, "user_id", dateColumn) { return }
   ```
2. 降级时应**留下可见痕迹**：把降级状态写入 `version_info` 或启动时打印 `ERROR` 级日志，
   并提供 `tools/fix-user-isolation` 的「修复唯一索引」子命令（先去重再重建）。
3. 更根本的修法：迁移时先**对存量重复行去重**（保留最新一条，其余归档），
   再建唯一索引 —— 让降级路径只在真正的异常数据下触发。

---

### EDGE-06 —— P1：停用 / 删除用户后，其已签发 token 仍然有效

**位置**：`internal/middleware/auth_middleware.go:141-167`（`AuthRequired` 只验签不查库）、
`internal/middleware/auth_middleware.go:110-127`（`ParseToken` 只查吊销黑名单，不查用户状态）

**触发条件（具体输入值）**：
1. 用户登录拿到 token（24h 有效期）；
2. 管理员 `PUT /api/v1/admin/users/status` 把该用户 `is_active` 置 `false`，
   或 `DELETE /api/v1/admin/users/:id` 删除该用户；
3. 该用户继续用旧 token 访问受保护接口。

**实测结果**：
```
用户被停用后，旧 token 解析: err=<nil>     ← 停用用户的旧 token 仍然可用
--- 删除用户 ---
用户被删除后，旧 token 解析 err=<nil>       ← 已删除用户的 token 仍然有效
删除后上下文 user_id=1 exists=true
```

**根因**：`AuthRequired` 只做「验签 + 查吊销黑名单」，**从不查 `users` 表的 `is_active` / 存在性**。
JWT 里也没有 `role`（这本身是对的，见下方「已验证正确的部分」），但用户状态缺失同样导致「停用/删除无效」。

**影响**：
- **停用形同虚设**：被停用的账号在被停用后仍可读写自己的全部数据、调用 AI、发起交易；
- **删除后残留访问**：删用户只清理了 `user_id` 维度的行 + 文件目录，
  旧 token 仍可访问该 userID 下的路径（新建数据）—— 与刚删除的用户在库中留下新的「幽灵数据」。

**建议修法**：在 `AuthRequired` 中加一次**低成本的用户状态校验**（可加短 TTL 缓存避免每请求查库）：
```go
c.Set("user_id", claims.UserID)
if !middleware.IsUserActive(claims.UserID) {   // 查库：存在 && is_active
    c.JSON(http.StatusUnauthorized, ...); c.Abort(); return
}
```
> 登出路径已正确吊销 token（见下方），停用/删除路径缺同等的「立即失效」能力。

---

### EDGE-07 —— P1：迁移把历史行全部归入 `user_id=0`，Web 用户看不到自己的历史数据

**位置**：`backend/data/user_isolation_migration.go:78`
（`ALTER TABLE " + table + " ADD COLUMN user_id INTEGER DEFAULT 0"`）

**触发条件（具体输入值）**：
任意一张历史表（如 `daily_reviews`）中有存量行，例如
`review_date='2026-01-01', content='用户A的复盘'`。

**实测结果**：
```
迁移后行: review_date="2026-01-01" content="用户A的复盘" -> user_id=0
迁移后行: review_date="2026-01-02" content="用户B的复盘" -> user_id=0
Web 用户(1) 可见的历史复盘行数=0 (期望 0)
user_id=0（桌面端/全局）行数=2
```

**判定**：**已知取舍，不是 bug**（代码注释与 `user_isolation_migration_test.go:98-101`
的断言「存量数据未回填 user_id」都明确了这一语义）。但它有**两个副作用**需要记录：

1. **归属不可恢复**：历史行原本属于哪个用户，迁移后**永久丢失**（没有任何线索可反推）；
2. **`user_id=0` 是「全局/桌面端」桶，不是「垃圾桶」**：迁移后所有历史数据堆在 `user_id=0`。
   若有 Web 端代码路径读 `user_id=0`（桌面语义）而不带用户过滤，就会把**所有用户的历史数据**
   混入 Web 响应 —— 当前 `ApplyUserFilter` 对 `userID>0` 一律加 `user_id = ?` 过滤，未暴露，
   但**任何未来新增的「桌面端兼容读」路径都会踩到这个雷**。

**建议修法**：
1. 迁移前**快照用户与历史数据的关联**（若旧库有 `created_at` + 操作日志，可尽力回溯），
   或至少导出「历史行清单」供人工归属（`user_isolation_cleanup.go:195-205` 的 `ManualReview`
   已对 `settings` 的 NULL 归属做了人工确认，但**未覆盖 `daily_reviews` 等 10 张表**）；
2. 给 `user_id=0` 的 Web 读路径加显式守卫：在 `ApplyUserFilter` 里注释清楚
   「`userID>0` 时**绝不**读 `user_id=0`」，并加一条守卫测试断言。

---

### EDGE-08 —— P2：路径编码变体中 12 种被放行，其中 6 种归一化结果仍含 `..`

**位置**：`internal/handlers/plaza_handler.go:391-412`（`sanitizePlazaProxyPath`）

**触发条件（具体输入值）与**实测结果**（逐条）：

| 输入 `req.Path` | 结果 | 归一化值 | 判定 |
|---|---|---|---|
| `..%2f` | 拒绝 | — | OK |
| `%2e%2e/` | 拒绝 | — | OK |
| `/./../` | 拒绝 | — | OK |
| `\..\` | 拒绝 | — | OK |
| `..` | 拒绝 | — | OK |
| `prompts/%2e%2e/%2e%2e/admin` | 拒绝 | — | OK |
| `%2e%2e%2fadmin` | 拒绝 | — | OK |
| `..%2F..%2F` | 拒绝 | — | OK |
| `/prompts/..%00/../admin` | 拒绝 | — | OK |
| `../../../../..`（500 层） | 拒绝 | — | OK |
| `....//` | **放行** | `/....` | `..` 前缀残留 |
| `..;/` | **放行** | `/..;` | `..` 前缀残留 |
| `..%252f`（双重编码） | **放行** | `/..%252f` | `..` 前缀残留 |
| `..%00` | **放行** | `/..%00` | `..` 前缀残留 |
| `..%c0%af` | **放行** | `/..%c0%af` | `..` 前缀残留 |
| `..%ef%bc%8f` | **放行** | `/..%ef%bc%8f` | `..` 前缀残留 |
| `..%c1%1c` | **放行** | `/..%c1%1c` | `..` 前缀残留 |
| `..\x00/` | **放行** | `/..\x00` | `..` 前缀残留 |
| `..%ef%bc%8e%ef%bc%8e/` | **放行** | `/..%ef%bc%8e%ef%bc%8e` | `..` 前缀残留 |
| `prompts/..;/admin` | **放行** | `/prompts/..;/admin` | `..` 前缀残留 |
| `....//....//admin` | **放行** | `/..../..../admin` | `..` 前缀残留 |
| `..././` | **放行** | `/...` | `..` 前缀残留 |
| `.` | 放行 | `/` | OK |
| ``（空串） | 放行 | `/` | OK |

**关键实测**：归一化结果送进 `url.Parse` 后的**实际线上路径**：
```
"..%252f"           -> parsedPath="/api/..%2f"     wire="/api/..%252f"
"..%00"             -> parsedPath="/api/..\x00"    wire="/api/..%00"
"..;"               -> parsedPath="/api/..;"       wire="/api/..;"
"prompts/..;/admin" -> parsedPath="/api/prompts/..;/admin"  wire="/api/prompts/..;/admin"
"..%ef%bc%8f"       -> parsedPath="/api/..／"      wire="/api/..%ef%bc%8f"
```
**能否穿出去？—— 当前代码路径下不能**，因为有第二道防线 `pathWithinBase`（`:515`）：
```
输入="..%252f"   -> clean="/..%252f"  target="https://proxy.example.com/api/..%252f"  withinBase=true
输入="..;/"      -> clean="/..;"      target="https://proxy.example.com/api/..;"     withinBase=true
输入="..%00"     -> clean="/..%00"    target="https://proxy.example.com/api/..%00"   withinBase=true
```
所有放行变体的 `path.Clean` 结果都是**以 `/` 开头且不含 `..` 段**的路径，
拼接后仍在 base 前缀内（`withinBase=true`），**未能跳出 `/api`**。

**但仍有三个实质风险**：
1. **双重编码 `..%252f` 的 wire 形态是 `/api/..%252f`** —— 若**上游广场服务**（或其前置的 Nginx/CDN）
   会做**二次 URL 解码**，则它看到的是 `/api/../`，可跳出 `/api`。
   当前防线只保证「发出去的字符串」安全，**不保证「上游解析后的路径」安全**。
2. **`..;`（Tomcat/Spring 语义）** 在 Java 系上游会被当作 `..` 处理，同样可跳出 base。
3. **NUL 字节 `..%00`** 在部分上游（Java `URLDecoder`、某些 C 库）会被截断为 `..`。
4. **代码注释承诺与实现不符**：注释写「归一化结果必须以 `/` 开头」且暗示「不含 `.` / `..` 段」，
   但实测 `/..%252f`、`/..;` 等**都含 `..` 前缀**。若后续有人误以为「已归一化安全」而移除
   `pathWithinBase` 第二道防线，就会直接被打穿。

**建议修法**：
1. **多次解码直到稳定**（循环 `url.PathUnescape`，上限 3~5 轮），每轮都检查 `..` 段；
2. **显式拒绝含 `..` 前缀的段**（不只是「段等于 `..`」）——
   即 `strings.HasPrefix(seg, "..")` 也拒绝（可排除 `...` 这类合法名，代价极小）；
3. **拒绝含 `%` 未解码残留、含 `;`、含 NUL（`\x00`）的段**；
4. **加白名单**：广场代理只应访问固定前缀下的固定端点集合，比「拒绝 `..`」更可靠；
5. 修正注释，使其与实测行为一致（当前注释会误导后续维护者）。

---

### EDGE-09 —— P2：吊销黑名单（`sync.Map`）无界增长

**位置**：`internal/middleware/auth_middleware.go:52`（`var revokedTokens sync.Map`）、
`internal/middleware/auth_middleware.go:59-65`（`RevokeToken`）、
`internal/middleware/auth_middleware.go:68-84`（`IsTokenRevoked`）

**触发条件**：反复登出（每次登出写入一条 `jti -> 过期时间`）。

**实测结果**：
```
=> 每次登出向 sync.Map 写一条；过期项仅在 IsTokenRevoked 被查询时才删除。
   长期运行 + 反复登出 => 无界增长。
```
**根因**：过期项**仅在恰好被查询到时**才 `Delete`。若某 jti 登出后再未被使用，其条目**永久驻留**。

**影响**：内存泄漏（每条约 100 字节量级，10 万次登出 ≈ 10MB；长期运行的服务会持续增长）。

**建议修法**：加后台清理协程（定期扫描并删除已过期项），或改用有界 TTL 缓存（如 `patrickmn/go-cache`），
或按 `exp` 分桶的定时清扫。

---

### EDGE-10 —— P2：删除用户后残留孤儿行（子表无 `user_id` 列）

**位置**：`internal/handlers/admin_guard.go:115-126`（`userScopedTablesForCleanup` 运行时发现）、
`internal/handlers/admin_guard.go:131-148`（`cascadeDeleteUserPrivateData`）

**触发条件（具体输入值）**：用户 5 拥有 `mcp_servers` 一行（`id=X`）与 `mcp_server_tools` 一行
（`mcp_server_id=X`），以及 `ai_recommend_stocks` 一行与 `ai_recommend_backtest` 一行。
调用 `DELETE /api/v1/admin/users/5`。

**实测结果**：
```
删除前: mcp_server_tools=1, ai_recommend_backtest=1
[INFO] 级联清理用户 5 的私有数据：表=ai_recommend_stocks 行数=1
[INFO] 级联清理用户 5 的私有数据：表=mcp_servers 行数=1
cascadeDeleteUserPrivateData(5) 删除行数=2
删除后: mcp_server_tools=1（父行已删，成孤儿）, ai_recommend_backtest=1
mcp_server_tools 孤儿行数 = 1
ai_recommend_backtest 孤儿行数 = 1
```

**实测「漏表」检查**（真实生产 schema，55 张表）：
```
userScopedTablesForCleanup 发现 25 张带 user_id 的表:
[agent_feedback ai_assistant_sessions ai_config ai_recommend_stocks ai_response_result
 chat_memory cron_tasks custom_strategies daily_operation_plan daily_reviews
 followed_fund followed_stock group_stock_info mcp_servers morning_strategies
 prompt_backtest_picks prompt_backtest_tasks prompt_templates settings
 signal_record signal_trade_record skills stock_groups trading_records user_settings]
```
**无「有 `user_id` 却未被清理」的漏表**（`users` 表无 `user_id` 列，且被 `:134` 显式跳过）。

**「误表」检查**：
```
t_without_uid 被发现=false（正确，无 user_id 的表未被纳入）
t_without_uid 剩余行数=1（正确，未被误删）
```

**误判风险（`user_id` 语义相同的表都被清理，符合预期）**：
`settings` / `ai_config` / `cron_tasks` / `prompt_templates` 等虽名为「全局」，
但它们都有 `user_id` 列且 `user_id=0` 表示全局 —— 级联清理只删 `user_id = 5`，
**不会误删全局行**（实测 `users` 表不在清单、`settings` 全局行不受影响）。

**结论**：`userScopedTablesForCleanup` 的「运行时发现」策略**有效**（无漏表、无误表），
但**子表级联缺失**：父表被删、子表因无 `user_id` 列而残留孤儿行。
孤儿行本身不含用户身份（不含 `user_id`），**不构成跨用户泄漏**，但会持续占用空间、
并在 ID 复用时可能「张冠李戴」。

**建议修法**：为 `mcp_server_tools` / `ai_recommend_backtest` 等子表补 `user_id` 列，
或在级联清理里按「父表 ID 集合」追加删除（`DELETE FROM mcp_server_tools WHERE mcp_server_id IN (...)`）。

---

### EDGE-11 —— P2：敏感字段无法通过「留空」清除；whitespace-only 被当作「不修改」

**位置**：`backend/data/user_filter.go:428-439`（`ApplySensitiveWritePolicy`）、
`backend/data/user_filter.go:256-270`（`isEmptyValue`）、`backend/data/user_filter.go:445-462`（`ClearSensitiveSetting`）

**触发条件（具体输入值）与实测结果**：
```
值=""             -> tushare_token 是否保留在 updates: false   (dark_theme=true)
值="   "          -> tushare_token 是否保留在 updates: false   (dark_theme=true)
值="\t\n "        -> tushare_token 是否保留在 updates: false   (dark_theme=true)
值="sk-real-key"  -> tushare_token 是否保留在 updates: true    (dark_theme=true)
值="  sk-key"     -> tushare_token 是否保留在 updates: true    (dark_theme=true)
```
- **whitespace-only 被当作「未填写」** → 该列不进 `Updates` → **保持库中原值**。
  这是**安全的选择**（避免误清密钥），但语义上「用户想把密钥改成空格」被静默忽略。
- **主动清除有路径**（不算缺陷）：`ClearSensitiveSetting` + `clearSensitiveFields` 请求字段。
  实测：
  ```
  清除后 TushareToken="" OKXApiKey="user-okx"      ← 只清目标字段，其余保留
  清除未知字段 -> 未知的敏感字段：notAField
  用户无配置行时清除 -> 用户 999 尚无配置
  ```
- **但存在一处真实缺陷**：`ClearSensitiveSetting` 在**用户无配置行**时返回错误
  `用户 %d 尚无配置`（`user_filter.go:459`）。此时 `internal/handlers/setting_handler.go:337-343`
  会**中断整个响应**并返回 `code:1` —— 用户的其它设置已经保存成功，却收到「清除字段失败」
  的提示，前端可能误判为整体失败。**建议**：清除失败应**逐字段收集错误**、
  不中断主流程，或把「用户无配置行」视为「无需清除」的幂等成功。

**建议修法**：
1. `ClearSensitiveSetting` 对 `RowsAffected == 0` 返回 `nil`（幂等语义：本来就没有，清除也算成功）；
2. `setting_handler.go:336-344` 改为收集全部错误后统一返回，不中断主流程；
3. 文档明确写出「敏感字段的清除入口是 `clearSensitiveFields`，常规保存中的空白值一律视为不修改」。

---

### EDGE-12 —— P2：`user_id` 为负数时被 `uint` 环绕成 `2^64-1`

**位置**：`internal/middleware/auth_middleware.go:204-223`（`GetUserIDFromContext`）

**触发条件（具体输入值）**：上下文 `user_id` 为 `float64(-1)`（例如上游反序列化出负数）。

**实测结果**：
```
user_id=-1.0 -> id=18446744073709551615 exists=true
=> 负数被转成 uint 环绕为 18446744073709551615（= 2^64-1），会成为不存在的用户 ID
```
**影响**：当前**不可达**（`AuthRequired` 只写入 `claims.UserID`，JWT 里是 `uint`），
但 `GetUserIDFromContext` 是**公共 helper**，89 处 handler 用 `userID, _ :=` 忽略 `exists`。
一旦将来有代码写入负数或超大值，会得到一个「看似合法」的、不存在的用户 ID，
配合 `ApplyUserFilter` 会查不到数据（fail-closed，不泄漏），但**掩盖了真实错误**。

**建议修法**：`GetUserIDFromContext` 在 `id == 0` 时返回 `(0, false)`；
`float64` 分支加 `if id < 0 { return 0, false }` 与 `id > math.MaxUint32` 上界检查。

---

### EDGE-13 —— P2：SSRF 解析失败 fail-closed，导致 `.invalid` 域名与 DNS 故障时业务不可用

**位置**：`backend/security/ssrf.go:27-31`

**触发条件（具体输入值）**：`nonexistent-host-xyz.invalid`（RFC 2606 保留域，必然解析失败）；
或生产环境 DNS 故障 / 域名下线。

**实测结果**：
```
IsSSRFBlockedHost("nonexistent-host-xyz.invalid") = true     ← 全部拒绝
IsSSRFBlockedHost("proxy.sparkmemory.top")         = false    ← 正常域名放行
IsSSRFBlockedHost("go-stock.sparkmemory.top")      = false
IsSSRFBlockedHost("stock.sparkmemory.top")         = false
IsSSRFBlockedHost("api.deepseek.com")              = false
```
**判定**：fail-closed 是**正确的安全默认值**（宁可不可用也不放行未知目标），
但**当前实现把「解析失败」与「解析到内网」混为一谈**，两者都返回 `true`，
导致：
- 调用方无法区分「目标是内网（安全事件）」与「DNS 故障（运维事件）」；
- 广场代理对所有广场域名的**每次请求**都要做 2 次 DNS 解析（实测 `IsSSRFBlockedHost` 单次触发 2 个 DNS 查询），
  DNS 抖动会直接让广场功能整体不可用。

**建议修法**：把判定改为三态（`Allowed` / `BlockedPrivate` / `BlockedUnresolvable`），
对 `BlockedUnresolvable` 返回**明确的运维错误码**（区别于安全拦截），
并对广场已知域名做**短 TTL 的解析结果缓存**，减少 DNS 查询次数与抖动影响。

---

### EDGE-14 —— P2：迁移失败仅记日志，服务照常启动（可能带着未隔离的 schema 上线）

**位置**：`backend/data/user_isolation_migration.go:56-67`（`MigrateUserIsolationSchema` 逐表独立、失败仅 `return`）

**触发条件（具体输入值）**：某张表的 `ALTER TABLE ADD COLUMN` 失败（如 `daily_reviews` 已存在但结构异常，
或磁盘满 / 库被锁）。

**实测结果**：
```
--- 迁移在异常 schema 下 ---
[INFO] Migrated: added user_id column to daily_reviews
=> 迁移在异常 schema 下未 panic（错误被吞掉，服务继续启动）
迁移后列: [weird_col user_id]
索引: idx_daily_reviews_review_date unique=1     ← 旧单列唯一索引未被重建
```
**实测（逐表独立，无全局事务）**：
```
daily_reviews 列: [id review_date user_id]
morning_strategies 列: [id strategy_date user_id]
=> 迁移逐表独立，单表失败不影响其它表（无全局事务回滚）
```
**实测（`db.Dao == nil`）**：
```
[WARN] migrate user isolation schema skipped: db not initialized
=> db.Dao == nil 时迁移安全跳过
```

**判定**：设计文档明确「失败不阻断启动」，这是**有意的可用性取舍**（避免迁移异常导致 Web 起不来）。
但**缺一条关键的安全闸**：迁移失败后，服务会带着**未隔离的 schema** 对外提供服务，
而 `user_id` 列缺失会让 `ApplyUserFilter` 的 `WHERE user_id = ?` 直接 **SQL 报错**
（`no such column: user_id`）—— 表现为 500 而非数据泄漏（fail-closed），**可接受**。

**真正的隐患**是 EDGE-05 的静默降级：唯一索引建不出来时**只有 WARN**，没有任何「本次启动隔离能力降级」的显式信号。

**建议修法**：
1. 迁移结束时**汇总检查**：若任一表缺 `user_id` 列或唯一索引降级，打印 `ERROR` 级日志
   （或写入 `version_info` 供 `/health` 上报）；
2. `/health` 端点增加 `isolationSchemaOK` 字段，让运维可观测。

---

## 2.5 第二轮：HEAD 前进后新增路径的边界审查（EDGE-15 ~ EDGE-19）

> 触发原因：审查期间 HEAD 从 `831da27` 前进到 `a08e3c9`。`d0fee3d` 引入 3 个新的 cron 执行器
> （`daily_review` / `morning_strategy` / `recommend_backtest`），全部由**用户可在 Web 端创建的定时任务**
> 驱动（`internal/webserver/server.go:435` `POST /cron-task` 挂在 `protected` 组，非 admin）。
> 这些执行器复用了大量「桌面端全局语义」的读取路径，实测发现 5 处新的隔离缺口。

### EDGE-15 —— P0：`GetSettingConfig()` 把**所有用户**的 AI 配置连同明文 ApiKey 载入内存

**位置**：`backend/data/settings_api.go:584`
```go
result = db.Dao.Model(&AIConfig{}).Find(&aiConfigs)   // ← 无任何 user_id 过滤
```
配套：`backend/data/settings_api.go:577` `db.Dao.Model(&Settings{}).First(settings)` 同样无 `user_id` 条件。

**触发条件（具体输入值）**：库中存在 ≥2 个用户的 `ai_config` 行，且全局行 `settings.open_ai_enable = true`。
**任何**调用 `data.GetSettingConfig()` 的路径都会拿到全部用户的 AI 配置。

**实测结果**：
```
[GetSettingConfig()] 返回 AiConfigs 数 = 2
  -> id=1 user_id=1 name="用户1的私密配置" apiKey="USER1-SECRET-KEY" baseUrl="https://user1.example.com"
  -> id=2 user_id=2 name="用户2的私密配置" apiKey="USER2-SECRET-KEY" baseUrl="https://user2.example.com"
>> 确认：GetSettingConfig() 未按 user_id 过滤，返回了 2 个用户的 AI 配置（含各自的 ApiKey）
```
对照（正确路径）：
```
[GetSettingConfigByUserID(1)] AiConfigs 数 = 1
  -> id=1 user_id=1 name="用户1的私密配置" apiKey="USER1-SECRET-KEY"
```

**为何定 P0**：
1. `AIConfig.ApiKey` 是**明文**存在 `ai_config` 表里的供应商密钥（不是加密存储），
   一次全局读取就把全体用户的明文密钥拖进同一份内存结构；
2. `GetSettingConfig()` 返回的 `SettingConfig.AiConfigs` 是 `[]*AIConfig`（**完整结构体，非脱敏投影**），
   与 `ToPublicAIConfigs` 的脱敏语义完全相反；
3. 它是**桌面端语义**（userID=0 = 全局），但 `GetSettingConfigByUserID` 只对 `settings` 表做了
   `user_id` 过滤，**`ai_config` 表在全局路径上从未被隔离**——这是 014 批次改造时漏掉的一半。

**危害路径（当前 HEAD 全部可达）**：
- `backend/agent/daily_review_api.go:474` `FirstAiConfigId()` → 见 EDGE-19；
- `backend/agent/agent_api.go:353` / `:1078` → 用全局 `AiConfigs` 反查 `aiConfigId`；
- `backend/agent/chat_model_factory.go:416` / `:455` → `buildProxyHTTPClient` /
  `buildChatModelHTTPClient` 用全局行的 `HttpProxy`；
- `backend/agent/knowledge_base_api.go:60` / `:87` / `:288`、`long_term_memory.go:304` / `:321`、
  `stock_basic_info_kb.go:121`、`user_profile_api.go:141`、`user_profile_learner.go:1022`；
- `backend/data/dingding_api.go:41` / `:91`、`feishu_api.go:37` / `:119` → 推送走全局机器人。

**建议修法**：
1. `GetSettingConfig()` 的 AIConfig 查询必须加 `Where("user_id = ?", 0)`（与 `settings` 的桌面语义对齐）；
2. 更稳妥的做法：**引入 `GetSettingConfigForUser(userID uint)` 单一入口**，
   桌面端传 0、Web 端传实际 userID，内部统一处理 `settings` + `ai_config` 两张表的过滤，
   逐步替换所有裸 `GetSettingConfig()` 调用点（`grep -rn "GetSettingConfig()" backend/ internal/`）；
3. 补一条**静态守卫测试**（与 014 批次 T23 的集合差检查同风格）：
   断言 `GetSettingConfig()` 返回的每个 `AIConfig.UserID == 0`。

---

### EDGE-16 —— P1：提示词回测任务/选股「加了 `user_id` 列，但读写路径全部未接」

**位置**：
- 字段已加（014 批次 T04，`backend/models/models.go:2212` / `:2241`）✅
- 迁移已加（`backend/data/user_isolation_migration.go:31-32`）✅
- **但业务路径完全未接**：
  - 写入不赋值：`backend/agent/prompt_backtest_api.go:123` 的 `models.PromptBacktestTask{...}` 字面量**不含 UserID** → 落库恒为 0；
  - 写入不赋值：`backend/agent/prompt_backtest_engine.go:436` 的 `models.PromptBacktestPick{...}` 字面量**不含 UserID** → 落库恒为 0；
  - 列表不过滤：`backend/agent/prompt_backtest_api.go:146` `db.Dao.Model(&models.PromptBacktestTask{}).Order(...).Find(&list)`；
  - 详情不过滤：`backend/agent/prompt_backtest_api.go:170` `db.Dao.First(&task, taskId)` —— **按 ID 直取，不校验归属**；
  - 选股不过滤：`backend/agent/prompt_backtest_api.go:197` `Where("task_id = ?", taskId)`；
  - 删除不过滤：`backend/agent/prompt_backtest_api.go:155` `db.Dao.First(&task, taskId)` → `db.Dao.Delete(...)`。

**触发条件（具体输入值）**：Web 端注册两个用户 A(uid=1) / B(uid=2)，A 创建提示词回测任务后，
B 调用 `GET /agent/prompt-backtest/tasks`（`internal/webserver/server.go:569`，**挂在 `protected` 非 admin 组**）。

**实测结果**：
```
[GetPromptBacktestTaskList 原样查询] 命中 2 条
  -> id=2 user_id=2 name="B的回测任务"
  -> id=1 user_id=1 name="A的私有回测任务"
>> 确认：任务列表不按 user_id 过滤，A 能看到 B 的任务（以及反之）

[GetPromptBacktestTaskDetail(A的任务ID=1)] 取到 user_id=1 name="A的私有回测任务"
>> 确认：按 ID 直接取任务，不校验访问者是否为任务归属人 → B 可读 A 的任务详情

[GetPromptBacktestPicks(A的任务ID)] 命中 1 条
  -> stock=sh600519 A的私有选股 reason="A的私有理由" rawOutput="A的私有原始AI输出"
>> 确认：A 的选股记录（含 RawOutput 原始 AI 输出）对任意用户可读

[DeletePromptBacktestTask] 可按 ID 取到他人任务 user_id=2 name="B的回测任务"（无归属校验）
```

**危害**：`PromptBacktestPick.RawOutput` 存的是**AI 调用的原始输出**（模型可能回显提示词、
内部推理、甚至用户塞进 prompt 的敏感信息）；`Reason` / `StockName` 是选股依据。
这些字段跨用户可读。

**这是 014 批次特有的「半完成隔离」**：字段加了、迁移加了、唯独业务代码一行没改 ——
比「完全没做隔离」更危险，因为后续开发者看到 `UserID` 字段会**误以为该表已隔离**。

**建议修法**：
1. `CreatePromptBacktestTask` 签名加 `userID uint`，写入时 `UserID: userID`；
2. `StartPromptBacktestTask` → engine 写 pick 时透传 `task.UserID`；
3. `GetPromptBacktestTaskList(userID)` / `GetPromptBacktestTaskDetail(taskId, userID)` /
   `GetPromptBacktestPicks(taskId, userID, ...)` / `DeletePromptBacktestTask(taskId, userID)`
   全部加 `WHERE user_id = ?`（`userID == 0` 时不过滤，保持桌面语义）；
4. **补一条守卫测试**：遍历 `backend/models/` 中所有带 `UserID` 字段的结构体，
   断言其**每一个**查询入口都带 `user_id` 过滤 —— 这是本次批次最该有、却缺失的自动化防线
   （详见 §4.6）。

---

### EDGE-17 —— P1：推荐回测结果表 `ai_recommend_backtest` **没有 `user_id` 列**，却挂在非 admin 路由

**位置**：
- 模型无 `UserID` 字段：`backend/models/models.go:2402-2424`（26 个字段，**无 user_id**）
- 不在迁移清单：`backend/data/user_isolation_migration.go:28-39`（10 张表，**不含** `ai_recommend_backtest`）
- 查询不过滤：`backend/agent/recommend_backtest.go:564`（`listBacktest`）、`:505`（`recomputeCrossSectionAdj`）、
  `:622`（`fillPageCrossSectionAdj`）
- 候选源不过滤：`backend/agent/recommend_backtest.go:115-118`（`runBacktest` 取全部用户的 `AiRecommendStocks`）
- 写入不带归属：`backend/agent/recommend_backtest.go:289` `models.AiRecommendBacktest{...}` 无 `UserID`

**触发条件（具体输入值）**：Web 端用户 A 产生 AI 推荐并跑回测 →
`ai_recommend_backtest` 落一行（含 `SystemPrompt` / `UserPrompt` 全文快照、`ConfigName`）；
任意登录用户 B 调用 `GET /agent/backtest`（`internal/webserver/server.go:572`，**`protected` 组，非 admin**）。

**实测结果**：
```
[schema] ai_recommend_backtest 列 = [id created_at updated_at deleted_at recommend_id stock_code
 stock_name rating period_days recommend_time recommend_price end_price return_pct benchmark_pct
 excess_pct outcome model_name config_name system_prompt user_prompt sys_prompt_id prompt_hash
 sys_prompt_version skill_id buy_premium_pct adj_return_pct]
>> 确认：ai_recommend_backtest 无 user_id 列 → 回测结果无法按用户归属

[listBacktest 原样查询] total=1 命中 1 条
  -> stock=sh600519 A的私有回测标的 configName="A的私有配置名"
     sysPrompt="A的私有系统提示词全文" userPrompt="A的私有用户提示词全文"
>> 确认：回测明细不按 user_id 过滤（表也无该列），任意登录用户可读到他人回测明细与提示词快照
```
交叉验证（候选源也跨用户）：
```
[runBacktest 原样查询] 命中 2 条推荐
  -> user_id=1 sh600519 A的推荐
  -> user_id=2 sz000001 B的推荐
>> 确认：runBacktest 的候选查询未按 user_id 过滤，跨用户纳入 2 条
```

**危害**：`SystemPrompt` / `UserPrompt` 是**用户自撰的完整提示词全文**，属于用户最私有的创作资产之一；
`ConfigName` 是用户自定义的策略名。这些通过 5 个挂在 `protected` 组的路由
（`/agent/backtest`、`/by-prompt`、`/by-template`、`/by-skill`、`/stats`）全部跨用户可读。
另注：`/agent/backtest/by-prompt?prompt=<原文>` 提供了**按提示词全文精确检索**他人数据的能力。

**注**：`runBacktest` 本身在 `a383bd2` 之前就存在（`d1bcab1` / `87828a7`），
但 014 批次给 `ai_recommend_stocks` 加了 `user_id` 并把 `GetAiRecommendStocksList` 做了过滤，
却**没给它的下游产物 `ai_recommend_backtest` 加列** —— 隔离链条在这里断掉了。
这属于「上游隔离了、下游没跟上」的典型漏网。

**建议修法**：
1. `models.AiRecommendBacktest` 补 `UserID uint \`gorm:"column:user_id;index"\``；
2. `isolationUserIDTables` 加入 `"ai_recommend_backtest"`；
3. `runBacktest` 写回测行时从 `r.UserID`（`AiRecommendStocks` 已有）继承 `UserID`；
4. `listBacktest` / `recomputeCrossSectionAdj` / `fillPageCrossSectionAdj` 加 `user_id` 过滤；
5. 5 个 backtest 查询路由的 handler 需取 `userID` 并透传（**当前一个都没取**）。

---

### EDGE-18 —— P1：`GetSettingConfig()` 的 `First()` 落到**任意用户**的行（插入顺序依赖）

**位置**：`backend/data/settings_api.go:577`
```go
result := db.Dao.Model(&Settings{}).First(settings)   // ← 无 WHERE user_id = 0
```
`First()` 的语义是「按主键升序取第一行」，**不是**「取 `user_id=0` 的全局行」。

**触发条件（具体输入值）**：先创建用户 1 的 `settings` 行（id=1），再创建全局行（id=2）——
即**用户行比全局行先落库**。Web 端首次部署时，若先有用户注册再补全局行，就会命中。

**实测结果**：
```
[GetSettingConfig()] 实际取到 user_id=1 feishuRobot="https://open.feishu.cn/open-apis/bot/v2/hook/USER1-ROBOT"
                      feishuSecret="USER1-SECRET"
>> 确认：全局配置读取取到了**用户 1 的行**（不是 user_id=0 的全局行），因为 First() 无 user_id 条件
[SQL 验证] settings 按 id 升序第一行的 user_id = 1
```

**危害**：`GetSettingConfig()` 的返回值被用于：
- **飞书/钉钉推送**（`feishu_api.go:119` `SendToFeishu`、`dingding_api.go:41`）→ 用户 2 的复盘报告
  会被推到**用户 1 的机器人 webhook**，用户 1 的机器人密钥被用作用户 2 的出网凭据；
- **出网代理**（`chat_model_factory.go:416` / `:455`）→ 用户 1 的代理地址被静默套用到用户 2 的所有 AI 请求；
- **全局开关**（`OpenAiEnable` / `FeishuPushEnable` / `DingPushEnable`）→ 由随机用户的行决定。

注意这与 EDGE-15 的 `settings` 侧是**同一个根因**（`First()` 缺 `user_id = 0`），
但 EDGE-18 的危害面是「读到**谁的**配置」，EDGE-15 的危害面是「读到**几个用户**的 AI 配置」。

**建议修法**：`GetSettingConfig()` 的 settings 查询改为
`db.Dao.Model(&Settings{}).Where("user_id = ?", 0).First(settings)`；
同时 AIConfig 查询补 `Where("user_id = ?", 0)`（与 EDGE-15 同一处修复）。
**注意**：桌面端也走 `GetSettingConfig()`，修复后桌面端行为不变（桌面端全局行就是 `user_id=0`）。

---

### EDGE-19 —— P1：`FirstAiConfigId()` 既跨用户取配置，又不校验 `aiConfigId` 归属

**位置**：`backend/agent/daily_review_api.go:470-479`
```go
func FirstAiConfigId(aiConfigId int) int {
    if aiConfigId > 0 {
        return aiConfigId                       // ← 不校验该 ID 属于哪个用户
    }
    config := data.GetSettingConfig()           // ← 全局语义，且不带 user_id 过滤（EDGE-15）
    if len(config.AiConfigs) > 0 {
        return int(config.AiConfigs[0].ID)      // ← 取的是「全体用户配置里 id 最小的那个」
    }
    return 0
}
```
调用点（HEAD 新增的 cron 执行器 + 存量提示词回测）：
- `backend/agent/cron_task_api.go:497`（`daily_review`，新增）
- `backend/agent/cron_task_api.go:521`（`morning_strategy`，新增）
- `backend/agent/prompt_backtest_api.go:117`（存量）

**触发条件（具体输入值）**：
- (a) `aiConfigId = 0` 且库中**用户 1 的 AI 配置 id 更小** → 回退到用户 1 的配置 ID；
- (b) `aiConfigId = 5` 且 id=5 属于用户 2 → 函数原样返回 5，**不做任何归属检查**。

**实测结果**：
```
[FirstAiConfigId(0)] -> id=1，其 user_id=1 apiKey="USER1-SECRET-KEY"
>> 确认：全局回退取到了用户 1 的 AI 配置 id=1（其 ApiKey 被 cron 任务使用）

[FirstAiConfigId(2)] -> 2 （B 的配置 ID，函数不做归属校验）
>> 确认：FirstAiConfigId 不校验 aiConfigId 归属，任意用户可指定他人配置 ID
```

**下游是否有二次防线（实测结论：部分有，但不完整）**：
- **AI 配置最终落地**：`newStockAiAgent`（`backend/agent/agent_api.go:71-85`）在 `userID > 0` 时
  用 `GetSettingConfigByUserID(userID)`，其 `AiConfigs` 只含本人配置，`lo.Find` 找不到会报
  「未找到 ID 为 x 的 AI 配置」→ **这一层拦住了越权使用他人密钥**。实测：
  ```
  [GetSettingConfigByUserID(A)] AiConfigs 数 = 0
  >> 确认：A 的配置列表中不含 B 的配置 id=2，newStockAiAgent 的 lo.Find 会报
          「未找到 ID 为 2 的 AI 配置」→ 该防线有效
  ```
  但注意 (a) 情形下 `FirstAiConfigId(0)` 返回的是**全局语义下**的 ID，
  而 `newStockAiAgent` 用的是**用户语义**的配置列表 → 两套 ID 域不一致，
  表现为 **cron 复盘任务直接失败**（找不到配置），属可用性缺陷而非泄漏。
- **推送凭据无二次防线**：`pushReportExternal`（`backend/agent/daily_review_api.go:482-497`）
  直接用 `data.NewFeishuAPI().SendToFeishu` / `NewDingDingAPI().SendToDingDing`，
  内部走 `GetSettingConfig()` → **用户 1 的机器人地址 + 用户 1 的签名密钥**
  （见 EDGE-18 实测）。这条路径**没有任何 userID 参数**，无法做归属隔离。

**建议修法**：
1. `FirstAiConfigId` 改签名为 `FirstAiConfigId(userID uint, aiConfigId int) int`：
   - `aiConfigId > 0` 时，从 `GetSettingConfigByUserID(userID)` 的列表里校验该 ID 存在，否则报错；
   - `aiConfigId <= 0` 时，从**该用户自己的**配置列表取第一个，不得用全局列表；
2. `pushReportExternal` 改签名为 `pushReportExternal(userID uint, title, content string, ...)`，
   内部按 userID 取该用户的机器人配置；桌面端传 0；
3. 与 EDGE-15 / EDGE-18 合并修复（同一处 `GetSettingConfig` 的语义收口）。

---

## 3. 已验证**正确**的边界（避免误报，记录在案）

以下项目经实测确认无问题，不应被后续改动破坏：

| 检查项 | 实测结论 |
|---|---|
| `Settings` 字段登记完备性 | 101 个字段 = 公开 87 + 敏感 14，**未登记 0 个**；两个名单**无重叠** |
| `sensitiveSettingFields` ↔ `sensitiveSettingColumns` | 14 ↔ 14 **一一对应**，无缺项（否则写路径不脱敏） |
| `ToPublicSettingConfig` 对敏感字段 | 只输出 `<field>Configured` 布尔位，`apiKey` / `extraHeaders` 原值**不在响应里** |
| `ToPublicSettingConfig(nil)` | 返回空 map（非 nil），不会输出 `null` |
| `GetSettingConfigByUserID(0)` | 返回**全局行**，含全局密钥（桌面端语义，符合预期）；Web 路径**不会**误传 0（`AuthOptional` 未挂任何路由，`AuthRequired` 必设 `user_id`） |
| `GetSettingConfigByUserID` 用户行不存在 | 密钥字段**全为空**（`TushareToken="" OKXApiKey="" IwencaiApiKey=""`）→ 复制路径已正确脱敏 |
| `CopyPublicSettingValues` | 复制后 `TushareToken="" OKXApiKey="" DingRobot=""` → **未泄漏** |
| `UpdateConfigByUserID(userID, 携带他人 ID=5)` | 走 Create 分支新建 `user_id=9` 的行，**未修改**他人行（`id=2 user_id=5 prompt=""` 未变） |
| `UpdateAiConfigsByUserID(9, 携带他人 ID=1)` | 他人行 `id=1 user_id=7 apiKey="VICTIM-APIKEY"` **未被改动**；攻击者提交被当作新建 `id=2 user_id=9` |
| `IsSSRFBlockedHost` 各种 IP 形式 | `127.0.0.1` / `0.0.0.0` / `[::1]` / `::1` / `0177.0.0.1` / `2130706433` / `127.1` / `localtest.me` / `::ffff:127.0.0.1` / `0x7f.0.0.1` / `127.0.0.1.nip.io` / `①②⑦.0.0.1` / `127。0。0。1` **全部拦截（true）** |
| `ValidatePlazaApiBase` | `file://` / `gopher://` 被协议检查拦；`http://user:pass@127.0.0.1/` 主机检查拦；空串走默认地址并校验 |
| `normalizeKey` 各种长度 | 空串 / 空格 / 1 字节 / 32 / 33 / 64 字节 / 32 个多字节 rune → **一律 32 字节**，`aes.NewCipher` 不会失败 |
| `EncryptString("")` / `DecryptString("")` | 均返回 `("", nil)`，不报错 |
| `DecryptString` 密文损坏 | 非法 base64 → `illegal base64 data`；长度不足 → `ciphertext too short`；篡改 → `illegal base64 data` / `cipher: message authentication failed`；**均返回 error，不静默返回空串**（配置不会被悄悄清空） |
| 换密钥后解密 | 返回 `cipher: message authentication failed`（不会错解出明文） |
| `UserRootDir` 各 userID | `0` → `RootDir()`；`1` → `RootDir()/users/1`；`999999` → `.../users/999999`；`maxUint` → `.../users/18446744073709551615`。**1~200 连续 userID 路径两两不同**，十进制格式化单射，**无碰撞** |
| `UserRootDir` 路径穿越 | userID 是 `uint`，`strconv.FormatUint` 输出恒为纯数字，**无 `..` 注入可能** |
| 登出吊销 | 登出后旧 token 立即 `token has been revoked`；**同用户的另一个 token 不受影响**（不误伤多标签页） |
| JWT 载荷 | `Claims{UserID, Username, RegisteredClaims}` —— **不含 role**，权限每次查库（`IsAdmin` 查 `users` 表）→ **改角色后旧 token 立即降权**（实测降级后 `IsAdmin=false`） |
| admin 自我提权 | `admin→自己 super_admin` = 拒绝；`admin→自己 admin` = 拒绝；`admin→自己 user` = 允许（自降权，合理） |
| admin 互提权 | `admin→另一个 admin super_admin` = 拒绝；`admin→普通用户 admin` = 拒绝；`super_admin→admin super_admin` = 允许 |
| admin 越级操作 | `admin→super_admin` = 拒绝；`admin→另一个 admin` = 允许；`super_admin→super_admin` = 允许 |
| admin 删除权限 | `admin→任意用户` = 全拒绝；`super_admin→任意` = 允许（含自己 → 但 `DeleteUserHandler:372` 有自删拦截） |
| 普通用户越权 | `IsAdmin=false`；`requireAdminOperateTarget` / `requireRoleChangeAllowed` / `requireUserDeleteAllowed` 全部拒绝 |
| 级联清理表发现 | 真实 schema 下**无漏表**（无 `user_id` 却带该列的表）；**无误表**（无 `user_id` 的表不被清理、不被误删） |
| 级联清理单表失败 | 触发器 `RAISE(ABORT)` 阻断 `t_locked` 时，`t_ok` 仍被清理（`t_ok` 剩余 0 行）、`t_locked` 保留 2 行 → **单表失败不阻断其余表**（错误被吞但已记 WARN） |
| `cleanup` 的 NULL vs 空串判定 | 用户行 NULL + 全局行非空 → **不清理**（正确，用户自有值保留）；全局行 NULL + 用户行有值 → **不清理**（0 条）；全局行空串 + 用户行 NULL → **不清理**（0 条）；仅「用户行 == 全局行逐字节相同」才清理（仅 userID=5 命中）→ **NULL/空串无误判** |
| `cleanup` 幂等 | 第二次 `PlanUserIsolationCleanup` 条目数 = **0**；`ApplyUserIsolationCleanup` 第二次 0 写入 |
| `cleanup` 事务 | `ApplyUserIsolationCleanup` 在**单事务**内完成，每条 UPDATE 带「旧值」条件（天然幂等 + 防误改） |
| 迁移幂等 | 连续执行 3 次，`daily_reviews` 列 = `[id review_date user_id]`，索引 `idx_daily_review_unique unique=1`，**无重复创建** |
| 迁移失败不阻断启动 | 异常 schema 下不 panic；`db.Dao == nil` 安全跳过 |
| 迁移数据完整性 | `ALTER TABLE ADD COLUMN ... DEFAULT 0` 后存量行 `user_id IS NULL` 计数 = **0**（全部回填 0），行数不变（数据不丢） |
| 复合唯一索引语义 | 同一天 `user1` / `user2` 均可写入；同一天 `user1` 重复 → `UNIQUE constraint failed`（隔离约束生效） |
| `IsSSRFBlockedHost` 空串 / 空格 | 均返回 `true`（拒绝），无空指针/异常 |
| `crypto` 密钥环境变量 | `""` / `" "` / `"A"` / 33 字节 → 加解密**均成功**（`normalizeKey` 兜底），无 `invalid key size` |
| `GetSettingConfigByUserID(userID)` 的 AIConfig | 只含**本人**配置（实测 user1 → 1 条，user2 的不在内）→ **该函数本身是正确的**（问题在全局版 `GetSettingConfig`，见 EDGE-15） |
| `newStockAiAgent` 的 AI 配置归属 | `userID>0` 时用 `GetSettingConfigByUserID(userID)` + `lo.Find(id)` → 越权指定他人 `aiConfigId` 会报「未找到 ID 为 x 的 AI 配置」，**密钥不被他人使用**（`backend/agent/agent_api.go:71-85`） |
| 新用户继承全局 AI 配置的脱敏 | `GetSettingConfigByUserID(新用户)` → `apiKey=""`（`CopyPublicAIConfigValues` 生效）；且**不落库**（实测 `user_id=99` 的 `AIConfig` 行数 = 0）→ **无密钥残留** |
| 新用户继承全局 settings 的脱敏 | `GetSettingConfigByUserID(新用户)` → `feishuRobot="" dingRobot="" feishuSecret=""` → **敏感字段未继承** |
| `GetSettingConfigByUserID(userID)` 的 settings 查询 | 带 `WHERE user_id = ?` → **不会**取到他人行（与全局版 `GetSettingConfig` 形成对照） |
| Web handler 主路径的配置读取 | `ai_handler.go` / `setting_handler.go` / `web_handler.go` / `market_overview_handler.go` **全部**用 `GetSettingConfigByUserID(userID)`；AI 配置列表经 `ToPublicAIConfigs` 脱敏后才返回前端 |
| 追加 commit 未触及被审文件 | `git diff --stat 831da27..HEAD` 仅 `backend/agent/cron_task_api.go` +99 行 → **EDGE-01 ~ EDGE-14 结论全部不受影响** |
| `prompt_backtest_picks` 迁移 | 已在 `isolationUserIDTables` 清单内，列会正确补上（**问题在业务代码未使用该列**，见 EDGE-16） |

---

## 4. 边界测试建议（建议纳入自动化测试）

按优先级列出可直接落地的测试用例。

### 4.1 密钥复制路径守卫（对应 EDGE-01，**最高优先级**）

```go
// backend/data/user_isolation_secret_copy_test.go
// 断言：任何「以 user_id=0 全局行为模板创建用户行」的路径都不得携带机密字段。
func TestNoSecretCopyToNewUserRow(t *testing.T) {
    // 1) 造全局行，14 个敏感字段全部填入可识别值
    // 2) 调用 agent.NewUserProfileApi().SetProfileLearnAiConfigIdByUserID(新用户ID, 1)
    // 3) 读新用户行，断言 14 个敏感字段**全部为空**
    // 4) 断言全局行本身未被修改
}
```
> 建议同时加**静态扫描守卫**：遍历 `backend/` 下所有 `Where("user_id = ?", 0)` / `Where("user_id = 0")`
> 的调用点，断言其结果**不得**直接 `Create` 到 `user_id > 0` 的行
> （可用 `go/ast` 实现，或在 CI 中用 grep 规则卡住 `user_profile_api.go` 这类模式）。

### 4.2 画像跨用户隔离（对应 EDGE-02）

```go
// backend/agent/user_profile_isolation_test.go
func TestUserProfileNoCrossUserFallback(t *testing.T) {
    t.Setenv("GO_STOCK_ROOT_DIR", t.TempDir())
    // 1) 在公共目录写画像 + 禁用标记
    // 2) 用户 2 读取：断言得到空内容（不读到公共目录）
    // 3) 断言用户 2 的启用状态不受公共禁用标记影响
}
```

### 4.3 广场代理目标主机白名单（对应 EDGE-03 / EDGE-04）

```go
// internal/handlers/plaza_proxy_target_test.go
func TestPlazaProxyRejectsNonWhitelistedHost(t *testing.T) {
    // apiBase = "http://attacker.example.com" -> 期望 400（不在白名单）
    // apiBase = "https://proxy.sparkmemory.top/api" -> 期望放行
}
func TestPlazaProxyDoesNotLeakTokenToForeignHost(t *testing.T) {
    // 断言：目标主机非白名单时，Authorization 头**不会**被写入
}
```

### 4.4 DNS rebinding 回归（对应 EDGE-04）

复用本次审查的受控 DNS 服务器方案（`net.DefaultResolver` 注入 + 自建 UDP DNS 响应器），
断言「校验放行后，建连使用的 IP 与校验时一致」（修好 EDGE-04 后应成立）。
这是**唯一能自动化验证 rebinding 防护**的方式，值得固化为常驻用例。

### 4.5 唯一索引降级可恢复（对应 EDGE-05）

```go
// backend/data/user_isolation_migration_test.go 追加
func TestMigrationRepairsDegradedUniqueIndex(t *testing.T) {
    // 1) 造重复 review_date -> 迁移 -> 断言索引 unique=0
    // 2) 清掉重复行 -> **再次迁移** -> 断言索引 unique=1（当前实现会失败）
}
```

### 4.6 停用 / 删除后 token 立即失效（对应 EDGE-06）

```go
// internal/middleware/auth_middleware_test.go
func TestDeactivatedUserTokenRejected(t *testing.T) {
    // 登录拿 token -> 停用用户 -> 用旧 token 请求受保护接口 -> 期望 401
}
func TestDeletedUserTokenRejected(t *testing.T) {
    // 登录拿 token -> 删除用户 -> 用旧 token 请求受保护接口 -> 期望 401
}
```

### 4.7 路径编码变体矩阵（对应 EDGE-08）

把本次实测的 25 个变体固化为表驱动用例，**断言「归一化结果不含 `..` 前缀」**（比现有的
「段等于 `..`」更严格），并补充双重编码 / NUL / `;` / Unicode 斜杠的变体。

### 4.8 敏感字段清除的边界（对应 EDGE-11）

```go
// 1) 用户无配置行时 clearSensitiveFields -> 期望 200 + 不报错（幂等）
// 2) 清除一个字段后，其余敏感字段**必须**保持原值
// 3) whitespace-only 值 -> 断言库中原值不变（安全语义）+ 断言有显式清除入口可用
```

### 4.9 `user_id` 取值合法性（对应 EDGE-12）

```go
// GetUserIDFromContext 传入 float64(-1) / 0 / 超大值 -> 期望 (0, false)
```

### 4.10 SSRF 三态返回与解析失败可观测（对应 EDGE-13）

```go
// 1) 解析失败与解析到内网 -> 期望返回**不同的**错误分类
// 2) 已知广场域名 -> 断言 DNS 查询次数被缓存（同一 host 多次调用只查一次）
```

### 4.11 级联清理的子表级联（对应 EDGE-10）

```go
// 删用户后断言 mcp_server_tools / ai_recommend_backtest 无孤儿行
```

### 4.12 已验证正确的项目 → 固化为回归用例

上表「已验证正确」中与**安全语义**强相关的项目，建议固化为常驻回归测试，防止后续改动回退：

- `Settings` 字段登记完备性（**已有** `settings_public_test.go`，保持）；
- `sensitiveSettingFields` ↔ `sensitiveSettingColumns` 一一对应（**建议新增**）；
- `ToPublicSettingConfig` 不含密钥原值（**已有**，建议补 `nil` 输入用例）；
- `UpdateConfigByUserID` / `UpdateAiConfigsByUserID` 的**归属校验**（携带他人 ID 不生效）；
- `UserRootDir` 的**路径唯一性**（1~1000 连续 userID 两两不同）；
- `IsSSRFBlockedHost` 的 **IP 形式矩阵**（含八进制 / 十进制 / IPv4-mapped / Unicode 变体）；
- `crypto` 的**密钥归一化矩阵**（空 / 空格 / 1 字节 / 33 字节 / 多字节 rune）；
- `DecryptString` 的**损坏输入矩阵**（不静默返回空串）；
- admin 权限**矩阵**（本次的 3 个矩阵表可直接转为表驱动用例）；
- `cleanup` 的 **NULL vs 空串矩阵**；
- 迁移的**幂等 + 降级可恢复**。

### 4.13 全局配置读取的用户隔离（对应 EDGE-15 / EDGE-18，**第二轮最高优先级**）

```go
// backend/data/setting_config_isolation_test.go
func TestGlobalConfigNeverReadsOtherUsersAIConfigs(t *testing.T) {
    // 1) 造全局行(open_ai_enable=true) + 用户 1 / 用户 2 各一个 ai_config（含可识别 ApiKey）
    // 2) cfg := GetSettingConfig()
    // 3) 断言 len(cfg.AiConfigs) == 0（全局语义只应看到 user_id=0 的配置）
    // 4) 对每个 cfg.AiConfigs 断言 c.UserID == 0
}
func TestGlobalConfigReadsGlobalRowNotFirstRow(t *testing.T) {
    // 1) **先**插用户 1 的 settings 行，再插 user_id=0 的全局行（构造 First() 顺序依赖）
    // 2) cfg := GetSettingConfig()
    // 3) 断言 cfg.UserID == 0 且 cfg.FeishuRobot == 全局行的值（当前实现会取到用户 1 的行）
}
```

### 4.14 「带 `UserID` 字段的表必须被过滤」的通用守卫（对应 EDGE-16，**最该有的自动化防线**）

这是本批次**最关键的结构性缺失**：模型加了 `UserID`，但没有任何机制保证业务代码真的用了它。

```go
// backend/data/isolation_guard_test.go
// 用 go/ast 扫描 backend/ + internal/ 下所有 db.Dao / Dao.Model(...) 查询调用，
// 对每个命中「模型带 UserID 字段」的表，断言其查询链上存在 user_id 过滤（或显式豁免名单）。
func TestEveryUserScopedModelQueryIsFiltered(t *testing.T) {
    // 1) 用反射枚举 backend/models 中所有含 UserID 字段的结构体 → 得到「需隔离表清单」
    // 2) 用 go/ast 遍历所有 *.go，找出 db.Dao.Model(&X{}) / db.Dao.Where(...) 链
    // 3) 对每个 X ∈ 需隔离表清单，断言其查询含 "user_id" 过滤
    //    —— 豁免名单必须**显式登记**并写明理由，禁止静默豁免
}
```
> 该守卫在本次实测中**会直接抓出** `prompt_backtest_api.go`（EDGE-16）与
> `recommend_backtest.go`（EDGE-17）两处漏网，也能防止后续新增表再次踩坑。
> 建议与 014 批次 T23 的「静态集合差检查脚本」合并到同一个 CI 阶段。

### 4.15 跨用户读取的负向用例（对应 EDGE-16 / EDGE-17）

```go
// internal/handlers/cross_user_read_test.go
// 造用户 A / B 各一条数据，然后以 B 的身份访问所有读接口，断言拿不到 A 的内容：
func TestCrossUserReadDenied(t *testing.T) {
    // GET /agent/prompt-backtest/tasks        -> 不含 A 的任务
    // GET /agent/prompt-backtest/tasks/:A_id   -> 404 / 403
    // GET /agent/prompt-backtest/picks?taskId=A_id -> 不含 A 的选股
    // GET /agent/backtest                      -> 不含 A 的回测明细
    // GET /agent/backtest/by-prompt?prompt=A的提示词全文 -> 空结果
    // DELETE /agent/prompt-backtest/tasks/:A_id -> 拒绝且 A 的任务仍在
}
```

### 4.16 AI 配置 ID 的归属校验（对应 EDGE-19）

```go
// backend/agent/ai_config_ownership_test.go
func TestAiConfigIdOwnershipChecked(t *testing.T) {
    // 1) 用户 A 调用 FirstAiConfigId(A, 用户的B的aiConfigId) -> 期望报错而非返回该 ID
    // 2) 用户 A 调用 FirstAiConfigId(A, 0) -> 期望返回 A 自己列表里的 ID（不是全局第一个）
    // 3) cron 复盘任务在 aiConfigId=0 时 -> 期望能跑通（当前会因 ID 域不一致而失败）
}
func TestPushUsesOwnUserRobot(t *testing.T) {
    // 用户 A / B 各配不同飞书机器人 -> 触发 A 的 cron 复盘 -> 断言请求发往 A 的 webhook
}
```

### 4.17 cron 执行器的任务归属回归（对应 EDGE-15 ~ EDGE-19 的共同入口）

```go
// backend/agent/cron_task_isolation_test.go
func TestCronExecutorsRespectTaskOwner(t *testing.T) {
    // 造 userID=1 与 userID=2 各一条推荐 / 一条复盘素材
    // 1) daily_review   -> 断言只读 userID=1 的素材，生成物落在 user_id=1
    // 2) morning_strategy -> 同上
    // 3) recommend_backtest -> 断言只回测 userID=1 的推荐，写入带 user_id=1
    // 4) 断言推送（飞书/钉钉）使用 task.UserID 对应的机器人
}
```
> 注意 `POST /cron-task` 挂在 `protected`（非 admin）组 → **任何登录用户都能创建这三种任务**，
> 所以这三条执行器的归属隔离必须在**服务端强制**，不能依赖前端传参。

---

## 5. 附：本次审查的方法与可复现性

- **临时测试文件**（**共 18 个，全部已删除**）：
  - 第一轮（15 个）：`backend/security/zz_edge_tmp_test.go`、`zz_edge2_tmp_test.go`、
    `backend/data/zz_edge{1..6}_tmp_test.go`、`backend/agent/zz_edge_tmp_test.go`、
    `internal/handlers/zz_edge{1..6}_tmp_test.go`；
  - 第二轮（3 个）：`backend/agent/zz_edge_cron_tmp_test.go`、
    `zz_edge_cron2_tmp_test.go`、`zz_edge_cron3_tmp_test.go`。
  - 验证完成后**已全部删除**，仓库源文件**零修改**
    （`git status --short | grep -c zz_edge` = 0，`go build ./...` 通过）。
- **环境**：Go 1.27.2 / Windows 11；真实 SQLite（modernc 驱动）；真实 DNS（含自建 UDP DNS
  响应器实现 rebinding）；真实 TCP 监听（验证 Token 转发）。
- **注意**：部分用例在 Windows 上出现 `TempDir RemoveAll cleanup: ... The process cannot access the file`
  的清理告警 —— 这是 Windows 文件锁与测试进程退出时序导致的 **TempDir 清理告警**，
  **不是断言失败**；相关断言本身均已通过。
- **两轮审查范围**：
  - 第一轮：`a383bd2` → `831da27`（对应 EDGE-01 ~ EDGE-14）；
  - 第二轮：`831da27` → `a08e3c9`（对应 EDGE-15 ~ EDGE-19）。
    `git diff --stat 831da27..HEAD` 确认追加 commit **仅**改动 `backend/agent/cron_task_api.go`（+99 行），
    **未触及**第一轮审查的任何文件 → 第一轮结论**全部不受影响**。

---

## 6. 修复优先级建议（给实施方）

| 顺序 | EDGE | 一句话 | 修复成本 |
|---|---|---|---|
| 1 | **EDGE-15** | `GetSettingConfig()` 的 AIConfig 查询加 `WHERE user_id = 0` | **低**（一行） |
| 2 | **EDGE-18** | `GetSettingConfig()` 的 settings 查询加 `WHERE user_id = 0` | **低**（一行） |
| 3 | **EDGE-01** | `SetProfileLearnAiConfigIdByUserID` 改用 `CopyPublicSettingValues` | **低** |
| 4 | **EDGE-16** | 提示词回测任务/选股的读写路径接上 `user_id` | **中**（4 处签名 + 4 处查询） |
| 5 | **EDGE-17** | `ai_recommend_backtest` 补 `user_id` 列 + 迁移 + 过滤 | **中**（含数据回填） |
| 6 | **EDGE-19** | `FirstAiConfigId` / `pushReportExternal` 加 `userID` 参数 | **中** |
| 7 | **EDGE-03** | 广场代理 `apiBase` 改白名单 | **中** |
| 8 | **EDGE-04** | SSRF 校验改为返回已解析 IP 并 pin | **中** |
| 9 | **EDGE-05** | 唯一索引幂等判断补 `unique` 标志检查 | **低** |
| 10 | **EDGE-06** | `AuthRequired` 增加 `is_active` / 存在性校验 | **低** |
| 11 | **EDGE-02** | 画像公共目录回退改为「仅桌面端」 | **低** |
| 12 | EDGE-13~14 / 07~12 | 见各条建议 | 低~中 |

> **建议的前置动作**：先落地 §4.14 的 **「带 `UserID` 字段的表必须被过滤」静态守卫**，
> 再逐条修复 —— 该守卫会持续防止新增表再次踩坑，也是本次两轮审查暴露出的**根因**：
> **014 批次建立了「模型带 UserID + 迁移补列」的规范，但缺少「业务代码必须真的用它」的强制机制。**
