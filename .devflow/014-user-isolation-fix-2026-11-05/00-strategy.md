# STRATEGY: 014-user-isolation-fix-2026-11-05 — YC六问战略评估

- **Req ID**: `014-user-isolation-fix-2026-11-05`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/014-user-isolation-fix-2026-11-05/01-analysis.md`（下游）
- **创建日期**: `2026-11-05`
- **状态**: `已确认`
- **上游**: `@.devflow/013-user-isolation-audit-2026-11-05/audit-report.md`（纯审计，零改动，10 项实机复现）

---

## YC 六问逐项回答

> 本批次是**存量系统的安全加固与缺陷修复**（非新产品），六问按 DevFlow「内部工具 / Bug fix」豁免条款做**等价映射**：痛点/现状/优势/获客/变现/倍速 → 风险敞口/隔离现状/修复杠杆/可验证性/长期维护/加速路径。

### Q1 痛点有多痛？ → 5/5

**A. 部署级凭据泄露（已实机复现）**
普通用户 `GET /api/v1/config` 实测拿到 **13 个全局密钥**，含 OKX **实盘** Key/Secret/Passphrase；
`GET /api/v1/ai/configs` 实测拿到全局 LLM ApiKey；`POST /api/v1/config` 把它**固化进自己的行**。
生产库已出现实锤：`user_id=1` 与 `user_id=5` 的 `tushare_token` 与全局行**逐字节相同**，`em_api_key` 同。

**B. 数据销毁级越权（已实机复现）**
普通用户 `DELETE /api/v1/signals/trades` 把管理员的信号流水 **2 条 → 0 条**（全表删，模型无 UserID 字段）。

**C. 内网探测级 SSRF（已端到端命中）**
普通用户建 `prompt_plaza_sync` 定时任务，`apiBase` 指向本地监听器，实测服务端发出 **4 个请求**，
含 `POST /auth/login` 明文密码。`backend/agent/cron_task_api.go:540` 未过 `isSSRFBlockedHost`。

**D. 会话吊销缺失**
前端 `WebLayout.vue:138` 登出**从不调** `apiService.logout()`（死代码在 `api.js:109-119`），实测 token **24h 内持续可用**。

**不修的代价**：这是一套**部署在公网、允许多普通用户注册**的 Web 端（生产库实有 6 个普通用户）。
当前状态等价于「任何注册用户都能拿到管理员的交易密钥、清空全站流水、探测内网」。

### Q2 现有方案有哪些？为什么不够好？ → 4/5

| 现有做法 | 为什么不够好 |
|---|---|
| 桌面端 `userID=0` 不过滤 / Web 端 `userID>0` 过滤 | 设计正确，但**过滤点散落在 3 套并行实现**（data 层 / services 层 / handler 层手写 `db.Dao`），同一业务三处口径不一 → 必然复发 |
| `signal_record_api.go:171` `applySignalUserFilter` | 是全仓**唯一**成型的过滤助手，但只服务 signal_record，其余 50+ 张表各写各的 |
| `services/trading_service.go:613` `CheckFrequentTradingWithUser` | 正确实现已存在，但 `web_handler.go:752` 调的是 data 层无过滤版本 → 正确代码是死代码 |
| `internal/middleware/role.go` `PermissionRequired` | **全仓零使用** → admin/super_admin 分级形同虚设 |
| 「数据表加 `user_id` 列」 | 只覆盖了 55 张表中的 **14 张**；`signal_trade_record` / `daily_reviews` / `morning_strategies` 等 8 张**模型层就没设计隔离** |
| `apppath.RootDir()` 文件型存储 | 全局单根，skills/画像/报告归档/知识库**零用户维度** |

**结论**：不是「漏了几个 if」，而是**没有统一的强制点**。逐条打补丁 = 下次新增入口必然重犯。

### Q3 我们的独特优势是什么？ → 5/5

**证据链已经建好，不是从零排查。**
013 批次产出 10 项**实机端到端复现**（隔离 SQLite 副本 + 金丝雀密钥 + 活体 HTTP 监听器），
每个修复项都带**精确 `文件:行号`**，且已做过**对照组**（V10 证明 trades/follows/groups/prompts/plans/cron 读写路径实测正确），
避免"以为全错"式过度修复。修复范围、影响面、回归风险在动手前已量化完毕。

### Q4 怎么让修复「可被信任」？（获客映射） → 5/5

**双轨验证，不靠人工回归肉眼判断。**
1. **实机端到端复现脚本**：同一套 10 项攻击用例，修复前 FAIL、修复后必须全部 PASS（不是"看起来没问题"）。
2. **静态集合差检查**（012 批次血泪固化）：`internal/handlers` → `server.go` 路由 → `wails-bridge.js` 导出 三处成对集合差，
   防止「文件同步到位 ≠ 能力可达」。

### Q5 怎么控制长期维护成本？（变现映射） → 4/5

**用「一个强制点」换掉「N 个自觉点」**：
- 统一 `applyUserFilter(q, userID)` 助手（照抄已验证的 `applySignalUserFilter` 形态）
- 写路径**签名强制带 `userID uint` 并在函数内部赋值**，消除「靠调用方记得预置」模式
- Web 侧**专用 DTO 剥离密钥**，桌面端 `Settings` 结构一个字不动 → 遵守「桌面端不改动」硬约束，回归面压到最小
- 存量脏数据用**一键清洗脚本**（默认 dry-run + 先备份）处理，而不是留 TODO 给未来的人

**弱点**：本批次仍属「补丁收敛」，未做到「新入口默认安全」（如 lint 规则强制 handler 必须用过滤助手）。→ 列入 Phase 1 follow-up。

### Q6 2 倍速验证：如果资源翻倍，最快拿什么结果？ → 5/5

**加 1 个人专职写「越权攻击用例集」**，把 013 的 10 项扩展成 30+ 项参数化用例（每个 user_id 字段一个变体），
并接进 CI。这样「以后新增接口是否漏隔离」从**靠人记得**变成**机器判定**。

**本批次的替代答案**（用户已确认）：先做「代码 + 一键清洗脚本」双轨修复 + 实机复现回归，
把可验证性在**本批次内**建立起来，再谈 CI 常态化。

---

## 回答汇总

```
1. 痛点：部署级凭据泄露 + 数据销毁级越权 + 内网 SSRF + 会话不吊销，4 类均已实机复现，生产库已有扩散实锤
2. 现有方案：过滤点散落 3 套并行实现 + 唯一助手只服务 1 张表 + 正确代码是死代码 + 模型层 8 张表无隔离字段
3. 独特优势：013 审计已产出 10 项实机复现 + 精确行号 + 对照组，修复范围与回归面在动手前已量化
4. 可信度：实机攻击用例集（修复前 FAIL / 修复后 PASS）+ 三层集合差静态检查，不靠肉眼回归
5. 维护成本：用 applyUserFilter 统一助手 + 签名强制 userID + Web 侧 DTO（桌面端零改动）把 N 个自觉点收敛为 1 个强制点
6. 2 倍速：30+ 参数化越权用例接 CI；本批次先建立「一键清洗 + 实机复现」双轨
```

---

## G0 门控自检

- **满意回答数**: 6/6（G0 通过条件：≥4）
- **判定**: **通过**
- **用户确认**: 用户于 2026-11-05 16:05 通过选择题确认：Strict 模式 / Web 侧专用 DTO / 代码+一键清洗脚本 / 按 userID 分目录+迁移旧数据
- **Weak Areas**:
  - Q5 弱点 → Phase 1 follow-up：CI 常态化越权用例集（本批次不纳入，列为遗留项）
  - Q4 弱点 → Phase 1 follow-up：`wails-bridge.js` alias 只覆盖 3 种路径深度，未来更深路径会击穿 → 补 ESLint `no-restricted-imports`

---

## 范围与边界

- **背景**: go-stock Web 端（公网多用户）的用户隔离不完整，013 批次实机复现 10 项高危，生产库已出现密钥横向扩散实锤
- **目标**: 关闭 013 报告 §4 的 P0×7 + P1×7 + P2×6 共 20 项修复项，且**桌面端零影响**、**Web 端能力不降级**
- **范围**:
  - **改**：`backend/data/settings_api.go`（脱敏 DTO + 写入端留空保护）、`backend/data/stock_data_api.go`（写路径 user_id 赋值）、
    `backend/data/prompt_template_api.go` / `stock_group_api.go` / `fund_data_api.go`（写路径归属）、
    `backend/data/okx_signal_trade.go`（删除条件化）、`backend/agent/cron_task_api.go`（SSRF + 归属校验）、
    `backend/agent/daily_review_api.go` / `morning_strategy_api.go` / `user_profile_learner.go`（Agent 侧过滤 + 分目录）、
    `backend/services/trading_service.go`（侧信道改走正确实现）、`internal/handlers/*`（脱敏投影 + 路由挂 Admin）、
    `internal/webserver/server.go`（路由权限）、`backend/models/models.go`（8 张表补 UserID）、
    `internal/migrations/web_migrations.go`（补列迁移）、`backend/security/crypto.go`（43 字节 key bug）、
    `frontend/src/components/layout/WebLayout.vue`（登出调 logout）、`frontend/src/services/wails-bridge.js`（存储命名空间化）、
    新增 `tools/fix-user-isolation/`（清洗脚本）
  - **不改**: `frontend/wailsjs/`（Wails 生成物）｜ 桌面端 `app.go` / `main.go` 业务逻辑 ｜ `backend/data/settings_api.go` 的 `Settings` 结构体字段与 json tag（改则波及桌面端 Wails 绑定）
  - **数据**: 存量脏数据清洗走**独立脚本**，默认 dry-run、先备份，不在代码路径里自动改生产数据

---

## Surface Budget 设置（可选）

- **预算**: 未设置（按需加载，无预算硬约束）
- **预设**: medium — Scale=Standard（6 个模块），TechStack=Go+Vue

---

## Phase 1 跟进项（follow-up-queue）

| # | 跟进项 | 归口 |
|---|---|---|
| F1 | CI 常态化越权用例集（30+ 参数化用例） | 遗留，本批次不做 |
| F2 | ESLint `no-restricted-imports` 禁止绕过 `wails-bridge.js` 直接 import wailsjs | 遗留，本批次不做 |
| F3 | 新增 handler 必须用 `applyUserFilter` 的 lint 强制 | 遗留，本批次不做 |
| F4 | 「新入口默认安全」框架化改造（中间件层强制 userID 上下文） | 遗留，本批次不做 |

---
> 本文件是 Phase 0 主产物；需求方向与边界的细化确认见 `00-requirements.md`，AC 细化进入 `01-analysis.md`。
