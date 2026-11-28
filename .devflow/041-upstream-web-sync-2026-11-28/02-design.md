# 02 DESIGN: 041 全量同步

- **Req ID**: `041-upstream-web-sync-2026-11-28`

## ADR（架构决策记录）

### ADR-1：隔离高危改造的安全口径（L-70 护航）
- **上下文**：上游 recall 缓存无 user 键、prune 全局按 date 删、提示词静态前缀可能含私有内容。
- **决策**：
  1. recall 缓存：键注入 `CurrentUserKey("")` + `req.UserID`；若 Web 无 userID 上下文则**丢弃缓存**（fail-closed，优先安全）。
  2. LTM prune：改造为按 `Metadata["user"]` 分组计数/删除，上限 `GetLongTermMemoryMaxCount()` 按用户而非全局。
  3. 提示词两段式：静态前缀只放无用户态的规则文本；`loadUserProfileFor(req.UserID)` 与私有模板（`getCachedPromptTemplateWithVersion(req.UserID,...)`）强制放运行时后缀。
  4. `agent_api.go` **不整文件 checkout**，只在本地结构上叠加两段式，保留全部 userID 传参。
- **理由**：用户选全摘，但跨用户串味是 P1 红线，改造优先于照搬。

### ADR-2：Web LTM 启用路径
- **上下文**：Web handler 返回 501/ready:false，用户要求全量同步（含保留策略）。
- **决策**：保留策略设置 API + 五层接线补齐；但向量库启用需 chromem-go 依赖实测——若 Web 编译/运行不支持，则设置 API 仍保留（供未来启用），handler 维持"未启用"提示，不强行启用向量库。
- **理由**：区分"配置能力同步"与"运行时启用"，避免引入不可控的向量库依赖。

### ADR-3：全链路新功能分层
- **决策**：TDX 看板/股东数据按 data→handler→route→bridge→component 逐层接线，每层独立过编译；迁移表加入 `MigrateAllTables()`；组件加 WebLayout 入口而非 App.vue menuOptions。
- **理由**：Web 与桌面菜单机制不同（039 口径）。

## 风险登记
| 风险 | 等级 | 缓解 |
|---|---|---|
| eino 跨版本破坏 Agent 链路 | 高 | Wave 1 单独 go build ./backend/agent/...，失败即回退 |
| recall 缓存跨用户串味 | P1 | 键加 user 段或丢弃；负向测试锁死 |
| prune 跨用户删数据 | P1 | 按 Metadata[user] 分组；负向测试锁死 |
| 大组件 checkout 丢 Web 偏离 | 中 | 手工摘取，不整文件覆盖；偏离表见 sync-analysis |
| stock.vue 偏离 1548 行 | 中 | 只摘股东数据块，不整文件覆盖 |

## 测试策略
- go build 全量（含 eino 升级后）
- go test 定向：TDX/股东/提示词/LTM prune/隔离负向
- 隔离负向新增：recall 缓存 A/B 用户不串味、prune A 超限不删 B
- vite build + bundle 关键字
- 三层集合差 data→handler→route→bridge→component

## Wave 计划
W1 data 基础 → W2 AI 核心 → W3 三层接线 → W4 前端 → W5 验证交付
