# 041 上游同步影响分析：b20b5af..origin/dev（20 提交）

- **基线**: dev-web HEAD=`30f0fee`（040 已同步至 b20b5af）
- **上游**: `b20b5af..origin/dev` = 20 提交，线性（0 merge）
- **新 release tag**: v2026.11.26.2 / .27.1 / .27.2 / .27.3 / .28.1
- **口径**: 沿用 037/040 功能块移植（不 merge），桌面根包零改动，先分析后同步
- **方法**: 3 路符号级 Explore（AI 核心 / 前端 UI / 桌面文档）+ 主代理实测复核

---

## 1. 提交全景与四层处置

| 层 | 提交 | 处置 | 理由 |
|---|---|---|---|
| **跳过** | `39aabe4` 更新通知 / `b8535cb` 新闻通知限宽 / `afe2a8b` docs / `d70fbcc` 手册PDF | 跳过 | 桌面/CI 专属；Web CheckUpdate 恒 false；docs 沿用 037/040 先例 |
| **跳过（根包）** | `app.go`×3 / `main.go`×1 / `frontend/wailsjs/**`×4 | 跳过 | 桌面根包 + Wails 生成物（铁律禁改），Web 走 wails-bridge.js |
| **安全摘取** | `f54f94d` 工具描述+常驻 / `2993f63` 模型元数据 / `4e22cda` K线VPVR / `b98c969`+`ba5c93a` 资金流向图 / `59204fc` 版本标签 / `b9d356a` 页签滚动 / `9f74aaf` 北交所3行 | 手工摘取 | 描述/元数据/纯前端，bridge 齐备或零偏离 |
| **全链接线（需决策）** | `9f74aaf` TDX 异动看板 / `b1d3bca` 股东数据+批量行情 / `e41384c` 骨架屏 | 需决策 | 缺 data/落库/handler/route/bridge/组件/菜单 7 层 |
| **隔离高危（需决策）** | `8116dec` 提示词重构+recall缓存 / `8892bde` LTM保留+向量库分离 / `8752f7c` 设置页+预热 / `28532b2`+`1260c3f`+`3e6055b` 卡片UI | 需决策 | 跨用户串味 + eino 跨版本 + Web LTM 禁用 |

---

## 2. 关键实测复核（非推测）

| 事实 | 证据 | 结论 |
|---|---|---|
| Web LTM 禁用 | `web_handler.go:2167-2189` 返回 501/`ready:false`/空数组 | 8752f7c 保留策略 UI 在 Web 是空功能 |
| eino 版本 | `go.mod:19` = v0.9.18，ark v0.1.69 | 8116dec 的 CachedTokens 需 v0.9.23，跨版本升级 |
| recall 缓存无 user 键 | 上游 `agent_self_evolution.go:69/217-227` `recallCacheVal` 键=归一化问题 | dev-web 走 `SearchRelevant(...,CurrentUserKey(""))` 用户维度，摘取即串味 |
| 本地隔离逻辑 | `agent_api.go:309/328` `getCachedPromptTemplateWithVersion(req.UserID,...)`/`loadUserProfileFor(req.UserID)` | 8116dec 整文件 checkout 会丢隔离 |
| 数据工具隔离核心 | `data_tools_wrapper.go:182-227` `InvokableRun` + `data_tools_cache.go` 三组名单 | 上游 3 次改动全在 `GetAllDataTools()` 描述/限流/注册，**未碰隔离核心** |

---

## 3. 隔离风险专项

### 3.1 `data_tools_wrapper.go`：初判推翻
上游 f54f94d/8116dec/9f74aaf 的 3 次改动**全部不在隔离核心区**——改的是工具描述文本、K线限流（250 根）、工具注册/分组。`InvokableRun`/epoch/`writeSideEffectTools`/`privateCacheScopeTools` 一行未动。
- **但禁止整文件 checkout**：dev-web 行号大幅偏移（上游 `toIntDay` 1431 ↔ dev-web 1537），且 dev-web 在 `InvokableRun` 上方新增 `AgentMeta`/`WithAgentMeta`/`agentUserID`/`NewDataToolWrapperWithCtx` 100+ 行。
- 可摘：描述文本、5×300s TTL、5 工具移入常驻、250 限流。

### 3.2 recall 缓存（L-70 命中）
上游 `loadLastSessionRecallCached` 单条进程级缓存，键 = `strings.Fields(strings.ToLower(question))`，**无 user 键**。Web 路径 `ai_handler.go:101-109`（已传 UserID）→ `ChatWithContext` → `buildSelfEvolutionPrompt` → recall 缓存可达。用户 A 的召回结果 60s 内可能返回给用户 B。
- 处置：丢弃该缓存，或键注入 `CurrentUserKey("")`/userID。

### 3.3 LTM prune 全局删除
上游 `pruneLongTermMemory` 用 `coll.Count()` 全局计数、`scanLTMDocInfos` 只读 date/ID，**不读 dev-web 写入的 `Metadata["user"]`**。后果：A 的大量写入触发 B 的旧记忆被删。
- 但 Web 端 LTM 已禁用 → 此风险当前在 Web 不可达；桌面端需按用户分组改造。

### 3.4 提示词组装与可见性谓词
8116dec 未改 `ResolvePromptTemplateForUser`/`ApplyPromptTemplateVisibility`。但 `agent_api.go` 上游用无参 `loadUserProfile()`，dev-web 是 `loadUserProfileFor(req.UserID)`——整文件 checkout 丢隔离。私有模板若进入"静态前缀"会破坏前缀缓存收益并违反 L-70 精神。

---

## 4. 三层接线缺口（以 TDX 异动看板为例）

| 层 | dev-web 现状 | 缺口 |
|---|---|---|
| data 模型 | `MigrateAllTables()` 无 `TdxUnusualEvent` | 加模型+迁移 |
| 落库 | `tdx_unusual_monitor.go` 只推送不落库 | 看板恒空 |
| handler | 无统计查询 handler | 新增 4 handler |
| route | `server.go` 无异动统计端点 | 新增 protected GET |
| bridge | `wails-bridge.js` 无 `GetTdxUnusual*` | 新增 4 export |
| 组件 | `TdxUnusualStatsPanel.vue` 不存在 | checkout 新建 |
| 菜单/页签 | Web 走 `WebLayout.vue:mainTabs`，App.vue menuOptions 无效 | WebLayout 入口 + RESEARCH_TABS 白名单 |

股东数据类似：需要 handler/route/bridge + `GetFollowStockInfos` 批量端点；`stock.vue` 偏离 1548 行。

---

## 5. 缓存键合规判定
- 股东数据 localStorage 缓存 `holderInfo_YYYY-MM_code` 不含 userID → **合规**：浏览器端隔离 + 公开市场数据（共享型语义）。
- 资金流向图 8 个 API 在 bridge 全部有真实 HTTP 实现 → 零缺口。
- K线 VPVR 两 JS 文件（measurePrimitive/volumeProfilePrimitive）零偏离 → 可直接 checkout。

---

## 6. 待用户决策（3 项，见 AskUserQuestion）

1. **本批同步范围**：保守（安全摘取 6 项）/ 中等（+全链接线）/ 激进（全量含高危改造）
2. **隔离高危项**：全跳过（Web LTM 禁用）/ 只摘提示词两段式+改造缓存 / 向量库分离+五层接线
3. **全链路新功能**：TDX 看板+股东数据是否本批做

---

## 7. 附：各提交 disposition 明细见 02-design.md（决策后生成）
