# 027 — 运行时缺陷修复 + 死代码地雷清理 + 悬空引用归一

> 批次目录：`.devflow/027-runtime-defect-and-deadcode-2026-11-14/`
> 前置批次：026 隔离结构脆弱点收口 → 提交 `dbf979c`
> 模式：Standard｜Phase 0/1 条件跳过（brownfield + 修复类任务 + 上下文完备）
> 触发来源：026 实机 UI 验证唯一失败项 `modelLabelForConfig is not defined` + 026 遗留清单

## 1. 批次目标

把 026 遗留清单里**不涉及产品语义决策**的三类欠账一次性收口：

1. 实机可触发的**前端运行时缺陷**（P0）；
2. 零调用的**死代码地雷**（含全表 `DELETE FROM ai_config`）；
3. 存量**悬空引用**（定时任务指向已删除的 AI 配置）。

**明确不在本批范围**（需产品决策，另行立项）：
`prompt_templates` 的 `is_public`/`user_id=0` 语义重构、`signal_record` 拆分、
`chat_memory` 71 行 NULL 归属认领、`ai_config` 4 对「同 key 不同名」保留。

## 2. 缺陷清单（全部实测定位，非推测）

### F1（P0 · 实机可触发）前端 ReferenceError

- **现象**：`FloatingAgentAssistant.vue` 的 `watch(aiConfigId)` 调用 `modelLabelForConfig(val)`，
  实机抛 `ReferenceError: modelLabelForConfig is not defined`。
- **根因**：该函数是 `frontend/src/components/agent/useAgentStream.js:58` 的
  **内部局部函数**，既未导出也不在组件作用域内。组件在 composable 拆分（阶段3）后
  保留了调用点，却丢失了定义。
- **触发链**：`onMounted → loadAiConfigs() → aiConfigId.value = … → watch(aiConfigId)`。
  **与是否打开 Agent 面板无关**（面板需 VIP2），配置列表加载即触发。
- **影响面**：`App.vue:1237` 渲染 `<FloatingAgentAssistant>`，所有 Web 用户登录即命中。

### F2（P1 · 数据地雷）`backend/services` 两个零调用文件

- `settings_service.go` / `config_service.go` **零调用方**
  （`GetSettingsService` / `GetConfigService` 全仓零命中）。
- 内含：`DELETE FROM ai_config`（全表，删光**所有用户**的 AI 配置）、
  `DELETE FROM ai_config WHERE id NOT IN ?`（删光他人配置）、
  不带 `user_id` 的 `Updates`（跨用户改写）、全表 `Find(&aiConfigs)`（**读出他人 API Key 明文**）。
- **不是活跃越权点，但一旦被接线即成立** —— 典型的「看起来像正常 service 层」的接线地雷。
- ⚠️ **重要纠正**：`backend/services` **整包不是死代码**。`trade_handler.go` /
  `web_handler.go` / `daily_review_api.go` / `bk_dict_tool.go` 四处真实 import 并调用
  `GetTradingService` / `GetQueryBKDictService`。已逐个核对 `TradingService` 的读/写/统计口径，
  `user_id` 过滤一致，**隔离无误**。只有上述两文件零调用。

### F3（P1 · 能力不可达）两个 Agent 浮窗触发条完全重叠

- `FloatingAiAssistant.vue`（AI 资讯助手，`SummaryStockNews` 通道）与
  `FloatingAgentAssistant.vue`（Agent 助手，`ChatWithAgent` 通道）是**两个不同后端能力**，
  **不能删任何一个**。
- 但两者 `.edge-trigger` 的 CSS **逐字相同**：`fixed / top:50% / right:0 / z-index:9998`，
  同 z-index 下后渲染的 Agent 助手把旧触发条**完全遮住且无法点击**
  → 「AI 资讯摘要助手」入口**用户不可达**。
- 既有做法：`SignalMonitorPanel.vue` 已用 `defaultTopOffset: 130` 错开 —— 唯独旧浮窗没做。

### F4（P2 · 悬空引用）定时任务指向已删除的 AI 配置

- `cron_tasks.id=1`（回踩5日线选股 / market_analysis）的 `params.aiConfigId = 173`，
  而 `ai_config` 实存 id 为 `1,2,4,5,6,7,8,9,10,303,312,352,362,372,373,374,378,379,380,381,382`
  —— **无 173** → 该任务每日 8:00 必然失败（Agent 侧 `newStockAiAgent` 按 ID 找不到配置即报错）。
- 存量数据不会被 `ValidateCronTaskReferences` 拦住（那道闸只在**入库前**生效）。

## 3. 方案

| ID | 方案 | 关键约束 |
|----|------|---------|
| F1 | 把 `modelLabelForConfig` 提为 `useAgentStream.js` 的**模块级导出** `resolveModelLabel(options, configId)`；composable 与组件共用同一实现 | **单一来源**，禁止「复制一份到组件里」再次分叉 |
| F2 | 删除 `settings_service.go` / `config_service.go` | 能力在 `backend/data/settings_api.go` 已有等价实现（`UpdateConfig`/`GetSettingConfig`/`GetSettingConfigByUserID`/`UpdateConfigByUserID`/`SettingsApi.Export`），且 Web 路径已按用户维度隔离 |
| F3 | 旧浮窗 `.edge-trigger` 上移到 `top: calc(50% - 130px)`，形成三档错开 | 旧组件是**纯 CSS 定位**（无位置持久化）→ 改一处即对所有用户生效；**不动** Agent 助手的 `storageKey`（否则老用户 localStorage 会恢复旧位置） |
| F4 | 新增 `data.MigrateCronTaskDanglingAIConfigRefs()`：悬空引用归一到**该用户运行时可解析范围内的首个配置 ID** | 判据用 `ResolveAIConfigForUser`（官方唯一口径）；**不归 0**（0 在 `newStockAiAgent` 里匹配不到任何行）；无任何可解析配置时保持原值（fail-closed）；桌面 `main.go` + Web `internal/migrations/web_migrations.go` 两侧调用 |

### F4 归一目标值为何不是 0

`aiConfigId = 0` 在 `newStockAiAgent` 里 `lo.Find(AiConfigs, item.ID == 0)` 匹配不到任何行
（AI 配置 ID 从 1 起）→ 仍会失败。归到真实可解析的 ID 才能让任务**真正恢复**。

### F4 为何用 `json.RawMessage`

用 `map[string]any` 解析会把大整数转 `float64` 造成精度漂移；用 `json.RawMessage`
则未改动的字段**保留原始字节**。

## 4. 验收标准（AC）与实测结果

| AC | 内容 | 结果 |
|----|------|------|
| AC-1 | F1 修复：组件不再抛 ReferenceError，且模型展示名解析单一来源 | 静态守卫 G1 ✅｜负向 N1/N2 ✅｜实机 UI U4/U5/U6 ✅｜**负向实机**（破坏版 dist 必须复现）✅ |
| AC-2 | F2 删除后无回归，且 Web 保存不得误删他人配置 | 静态守卫 G2 ✅｜负向 N3 ✅｜实机 API T9~T16 ✅ |
| AC-3 | F3 三个触发条互不重叠 | 静态守卫 G3 ✅｜负向 N4/N5 ✅｜实机 UI U2/U3（top=345/475/605px）✅ |
| AC-4 | F4 悬空引用归一且幂等，其余参数不动 | Go 行为守卫 5 个测试 ✅｜负向 N8 ✅｜实机 API T3~T8（173→373）✅ |

### 实机数据

```
cron_tasks.id=1  params: {"agentMode":"","aiConfigId":373,"promptId":27,"sysPromptId":21,"thinking":true}
                                  ↑ 173(悬空) → 373(user_id=1 的首个可解析私有配置)
                    promptId=27 / sysPromptId=21 保持不变 ✅
```

## 5. 本批新增的工程教训

**L-49：负向验证脚本自身会污染工作区 —— 必须显式关闭文件 + 跑完做恢复校验。**

本批实测踩中两次：

1. `io.open(path, "w").write(content)` 走 8KB 缓冲，**不 close 就不落盘**
   → 破坏内容可能根本没写进磁盘（假 PASS 风险），恢复写回也悬在缓冲区，
   脚本退出时才 flush，最终落盘的可能是**破坏版** → 后续 dist 重建直接构建出带
   ReferenceError 的产物，**实机验证结论被反转**。
2. 辅助函数命名与语义相反（`exists()` 的实现其实是「删除并返回是否删成功」）
   → 恢复校验里一句 `if not exists(target)` 直接把**源文件删了**。

修法：`with io.open(...) as f:` 显式关闭；`file_exists()` / `remove_file()` 语义分名；
负向脚本跑完逐文件比对基线，不一致即判失败。

**L-50：行为级断言必须证明「路径确实被走过」。**
本批 UI 断言一度是弱断言（面板因 VIP2 门槛打不开 → 切换模型根本没发生 → 「无错误」恒真）。
最终用「`localStorage` 中 `go-stock-agent-last-model-id` 被写入」证明 `aiConfigId` 确实被赋值过
→ watch 确实执行过；再用**负向实机**（破坏版 dist 必须复现 ReferenceError）闭环。

## 6. 产物

| 文件 | 说明 |
|------|------|
| `guard_check.py` | 静态守卫（正向）G1~G4 |
| `negative_check.py` | 负向验证（破坏必须变红）+ 恢复校验 |
| `live_check.py` | 实机接口层验证（18 项） |
| `ui_check.js` | 实机 UI 层验证（6 项） |
| `ui_neg_check.js` | 负向实机验证（break/fixed 双模式） |
| `backend/data/cron_task_ref_migration_027_test.go` | F4 行为级 Go 守卫（5 个测试） |
