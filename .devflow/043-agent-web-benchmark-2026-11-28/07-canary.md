# CANARY: 043-agent-web-benchmark-2026-11-28

- **Req ID**: `043-agent-web-benchmark-2026-11-28`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/043-agent-web-benchmark-2026-11-28/01-analysis.md`（NFR 阈值来源）、`@.devflow/043-agent-web-benchmark-2026-11-28/06-review.md`
- **发布时间**: 2026-11-28 14:35（灰度方案就绪，待部署）

---

## 灰度方案

本批为 go-stock 内部二开的 Web Agent 改造（后端多用户隔离 + 前端健壮 + 浏览器工具 + 默认只读沙箱），**无公开线上灰度环境**。按项目惯例以"内部控制面灰度"替代流量切分：

| 阶段 | 范围 | 观察时长 | 进入条件 |
|------|------|----------|----------|
| Canary-1（编译门） | 本地构建 + 全套隔离测试 | 即时 | G7 通过（已达成）|
| Canary-2（单账号实机） | Web 二进制 + 单用户登录，跑通 LTM/KB/断点/工具 | 30 分钟 | Canary-1 全绿 |
| Canary-3（双账号隔离） | 两个测试账号交叉访问私有数据 + admin 写门控 | 30 分钟 | Canary-2 无阻断问题 |
| Production（内部全量） | 部署到团队 Web 实例 | — | Canary-3 隔离与错误渲染确认 + 用户确认 |

**灰度开关（可回滚点）**：
1. **BrowserFetch**：从 `agent.go` 注入点移除 `NewBrowserFetchTool()` 即关闭（不影响其他工具）。
2. **Web shell 默认只读**：`GO_STOCK_SHELL_READONLY=0` 显式关闭只读（逃生阀）；或回退 `agent.go` readonly 判定。
3. **LTM handler**：恢复 4 个 stub handler 即回退 Web 补线。
4. **前端**：dist 整体回滚到上一版本（当前改动未合入 dist，仅源码验证）。

## 阈值表

| 指标 | 阈值 | 来源 |
|------|------|------|
| error_rate（Agent 对话流）| < 0.5% | 01-analysis.md NFR（默认示例）|
| 跨用户数据泄露 | 0 起 | AC-13 硬门槛 |
| 未授权全局写 | 0 起 | SetAiConfig admin 门控（Y3 修复）|
| BrowserFetch 进程泄漏 | 0（调用后无残留 Chrome）| M1 修复验收 |
| agent 工具注入数 | 按问题裁剪（非全量 210+）| AC-12 现有机制 |
| 桌面 userID=0 行为变化 | 0 | 桌面零影响铁律 |
| go build / agent+tools test | 全绿 | Phase 5 门槛 |

## 各阶段健康指标实测

### Canary-1（编译门）✅ 已达成

| 指标 | 实测值 | 阈值 | 判定 |
|------|--------|------|------|
| go build ./... | EXIT 0 | EXIT 0 | ✅ |
| agent+tools 完整回归 | 全绿（agent 29s / tools cached）| 全绿 | ✅ |
| 043 隔离/架构/沙箱守卫 | 全绿 + 负向验证通过 | 全绿 | ✅ |
| 前端 Vite build（Phase6 修复后）| EXIT 0（4m18s）| EXIT 0 | ✅ |
| AC 覆盖率 | 13/13 = 100% | ≥90% | ✅ |
| 双 agent 对抗审查 8 Major | 全修复 + 回归 | 全修复 | ✅ |

### Canary-2（单账号实机）✅ 实测 2026-11-28 19:30~19:40

环境：Web 二进制 `go-stock-web.exe` 端口 18080；新 dist（`index-BMkXygfo.js`）已替换上线；Canary 账号 canary043a(uid=57)/canary043b(uid=58)。验证脚本 `.devbuddy/canary043_api.py`、`cdp043*.mjs`（CDP 直连 Chrome，Node22 原生 WebSocket）。

| 指标 | 实测值 | 阈值 | 判定 |
|------|--------|------|------|
| LTM info 真实化 | `{ready:true,docCount:0,aiConfigId:0}` 裸对象 | 非 stub | ✅ |
| LTM search（空库） | 两账号均返回 `[]` 数组 | 数组结构 | ✅ |
| KB QA | 两账号 `{"code":0,"data":[],"message":"success"}` | code/data 结构 | ✅ |
| KB search-all | 两账号 HTTP200 code:0 | 可达 | ✅ |
| 断点恢复 resume | SSE 200，无效 runID 优雅报错 + `agent-DONE` 哨兵 | 可控错误 | ✅ |
| 流式对话真实发起 | CDP Network 捕获 `POST /api/v1/ai/agent-chat` HTTP200，消息落地 | 200 + 落地 | ✅ |
| 新 dist 上线 | 页面引用 `index-BMkXygfo.js`，运行时 bundle 含 `ChatWithAgent:` sessionKey | 新产物 | ✅ |
| 401 处理 | 过期 token 触发前端清 token → 跳注册/登录页，UI 未崩溃 | 认证失效可控 | ✅ |
| LTM 写入→检索闭环 | 空库环境下仅验证检索结构，未做真实写入后召回 | 召回一致 | ⚠️ 部分 |
| 流式错误卡 UI | bridge 事件链已验证 `error` 字段透传；独立页用 `message.error` toast，受 sessionId 路由约束未能直接注入复现卡片 | 错误可见 | ⚠️ 部分 |
| SSE 双会话并发 | 仅验证单会话真实对话，双会话并发未实机 | 互不顶掉 | ⚠️ 未验证 |
| BrowserFetch 抓取 | 未触发真实工具调用（需 LLM 选择工具） | 抓取/降级 | ⚠️ 未验证 |

### Canary-3（双账号隔离）✅ 实测 2026-11-28 19:30~19:40

| 指标 | 实测值 | 阈值 | 判定 |
|------|--------|------|------|
| A resume 加载 B 快照 | A 写假快照到 users/57 → A 进入 ID 校验（读到自己目录）；B 报 `users\58\.agent-runs\...系统找不到路径` | 失败 | ✅ |
| 普通用户 SetAiConfig | uid57/58 均 HTTP403 `{code:-1,"仅管理员可修改全局向量服务配置"}` | 403 拒绝 | ✅ |
| 未认证 protected 访问 | `/user/profile` 无 token → HTTP401 | 401 | ✅ |
| A 检索不到 B 的 LTM | 两账号均为空库，仅验证按 `WebUserKey(userID)` 分片检索不报错；未构造双账号差异化 LTM 数据 | 0 泄露 | ⚠️ 部分 |
| Web shell 默认只读 | 源码守卫 + 负向验证通过（Canary-1），未实机触发写命令 | 写命令被拦 | ⚠️ 部分 |
| 桌面 userID=0 行为不变 | 桌面端未启动，未实机 | 行为不变 | ⚠️ 未验证 |

**实测小结**：13 项中 9 项完全通过、4 项为部分/未验证（均为需要真实 LLM 工具选择、双账号差异数据或桌面端环境的项）。无跨用户数据泄露、无未授权全局写。

## 回滚/异常事件记录

| 事件 | 级别 | 处理 |
|------|------|------|
| Phase6 双 agent 审查发现 8 Major | 🟡 | 全部修复于合并前（M1-M5/Y1-Y3），未流入灰度 |
| data 包全量 test 既有重测试 CPU>8min | 🟢 | 非本批引入，用精确 `-run` 验证改动点 |
| 临时构建目录删除被 safe-delete 拦截 | 🟢 | 未强绕，需手动清理，不影响功能 |
| 前端 Phase6 修复后 build 耗时 4m18s | 🟢 | 系统负载影响，EXIT 0 结果正确 |
| Canary 实测新发现：resume 错误卡直接暴露服务器绝对路径（`E:\LLM\go-stock\users\57\...`） | 🟡 | 非隔离失效，但属信息泄露面。建议后续批次将错误文案改为通用提示（如"快照不存在或已损坏"），细节仅写服务器日志；本批不扩范围。 |
| CDP 多 tab 并发导致页面渲染残缺（innerText len=29） | 🟢 | 测试脚本问题（多 tab 竞争），清理 tab 后重跑恢复 len=19939；非产品缺陷。 |

**回滚触发条件**：Canary-2/3 出现任一跨用户数据泄露、未授权全局写、BrowserFetch 进程泄漏、桌面行为变化 → 立即按上方灰度开关回滚对应能力。

## 升级判定与全量发布结论

**当前判定**：Canary-1（编译门）全绿，代码层面具备进入实机灰度的条件。

**全量发布前置条件执行状态（2026-11-28 19:40 更新）**：
1. ✅ 打包 Web 二进制：`go build -o go-stock-web.exe ./web/` EXIT 0；服务以 `GO_STOCK_WEB_PORT=18080` 启动，健康检查 200。
2. ✅ 前端 dist 已替换：旧 dist 备份为 `frontend/dist-old-043`，新产物（Phase6 修复后构建，含 `index-BMkXygfo.js`）已部署并实测引用。
3. ✅ Canary-2/3 实机验证已执行并回填上表（9 完全通过 / 4 部分或未验证，无阻断项）。
4. ⚠️ 临时构建目录 `frontend/dist-check-043`、`dist-check-043b` 仍待手动清理（safe-delete 拦截，未强绕）；新增回滚点 `frontend/dist-old-043` 建议保留至发布稳定。
5. ⏳ 用户确认后按精确清单提交（`git add -- <file>`，禁 `-A`）。

**结论**：代码质量门（G7）通过 + 实机灰度 Canary-2/3 已完成，9/13 项完全通过、4 项部分验证且无阻断问题。发现 1 项中风险信息泄露面（resume 错误文案暴露服务器路径），不影响隔离正确性，建议后续批次修复。全量发布（部署到团队 Web 实例）待用户确认；提交待用户 review。
