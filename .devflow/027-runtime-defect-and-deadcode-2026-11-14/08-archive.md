# 027 归档 — 运行时缺陷修复 + 死代码地雷清理 + 悬空引用归一

> 批次目录：`.devflow/027-runtime-defect-and-deadcode-2026-11-14/`
> 模式：Standard｜前置裁剪：Phase 0/1 条件跳过（brownfield + 修复类任务 + 上下文完备）
> 产物：`00-design.md`（方案与证据）、`guard_check.py`（静态守卫）、
> `negative_check.py`（负向验证）、`live_check.py`（实机接口层）、
> `ui_check.js` / `ui_neg_check.js`（实机 UI 层 + 负向实机）

## 一、本批修掉了什么

| ID | 级别 | 缺陷 | 性质 |
|----|------|------|------|
| F1 | P0 | `FloatingAgentAssistant.vue` 调用未定义的 `modelLabelForConfig` → 实机 ReferenceError | 真实运行时缺陷（登录即命中） |
| F2 | P1 | `backend/services/{settings,config}_service.go` 零调用却含全表 `DELETE FROM ai_config` / 跨用户读写 | 接线即炸的地雷 |
| F3 | P1 | 两个 Agent 浮窗 `.edge-trigger` 逐字重叠 → 旧入口被完全遮住，用户不可达 | 能力不可达 |
| F4 | P2 | `cron_tasks.id=1` 的 `aiConfigId=173` 悬空 → 每日 8:00 必然失败 | 存量脏引用 |

## 二、验证矩阵（全部实测）

```
编译        go build ./backend/... ./internal/... ./web/...   ✅
vet         go vet ./backend/data/ ./internal/migrations/   ✅
Go 守卫     TestMigrateCronTaskDanglingAIConfigRefs ×5      ✅ 5/5
静态守卫    guard_check.py                                 ✅ 4/4 (G1~G4)
负向验证    negative_check.py                              ✅ 8/8 + 恢复校验 OK
实机接口    live_check.py                                  ✅ 18/18
实机 UI     ui_check.js                                    ✅ 6/6
负向实机    ui_neg_check.js break/fixed                     ✅ 双向闭环
```

**负向实机闭环**（本批最强证据）：

```
破坏版 dist → console: ReferenceError: modelLabelForConfig is not defined   ← 复现 ✅
修复版 dist → ReferenceError=0                                             ← 不复现 ✅
```

即：证明 F1 的错误路径**在浏览器里确实被执行**，且修复后确实消失。

## 三、关键定性纠正（避免下一批重走弯路）

1. **`backend/services` 整包不是死代码**。`trade_handler.go` / `web_handler.go` /
   `daily_review_api.go` / `bk_dict_tool.go` 四处真实调用 `GetTradingService` /
   `GetQueryBKDictService`。**只有** `settings_service.go` / `config_service.go` 零调用。
   已逐个核对 `TradingService` 的读/写/统计口径，`user_id` 过滤一致，**隔离无误**。
   → 教训：**「某文件是死代码」≠「某包是死代码」**，必须全仓 grep 每个符号的调用方。
2. **两个浮窗不是重复实现，是两个不同后端通道**：
   旧 `FloatingAiAssistant` = `SummaryStockNews`（AI 资讯摘要），
   新 `FloatingAgentAssistant` = `ChatWithAgent`（Agent 编排）。
   → 只能错开入口，**不能删**任何一个。
3. **`aiConfigId = 0` 不是「自动选第一个」的通用语义**：
   `FirstAiConfigId` 支持 0，但 `newStockAiAgent` 的 `lo.Find(item.ID == 0)` 匹配不到任何行。
   → 悬空引用必须归一到**真实可解析的 ID**，不能归 0。
4. **共享配置对所有用户可解析**（私有优先 → 共享回落）。构造「用户无可用配置」场景时，
   库里必须一条 `user_id=0` 的配置都不存在 —— 否则用户其实能回落共享配置。
   （本批首个 Go 测试就因这个前提写错而失败，修正后才绿。）

## 四、新增教训（已回写 MEMORY.md）

### L-53 负向验证脚本自身会污染工作区

两次实测踩中：

- `io.open(path,"w").write(content)` 走 8KB 缓冲，**不 close 就不落盘**
  → 破坏可能没进磁盘（假 PASS 风险）；恢复写回悬在缓冲区，脚本退出才 flush，
  最终落盘可能是**破坏版** → 后续 dist 重建构建出带 ReferenceError 的产物，
  **实机验证结论被反转**。
- 辅助函数**命名与语义相反**（`exists()` 的实现是「删除并返回是否删成功」）
  → 恢复校验里一句 `if not exists(target)` 把**源文件删了**。

修法：`with io.open(...) as f:` 显式关闭；`file_exists()` / `remove_file()` 语义分名；
负向脚本跑完逐文件比对基线，不一致即判失败。

### L-54 行为级断言必须证明「路径确实被走过」

本批 UI 断言一度是弱断言：Agent 面板因 **VIP2 门槛**打不开 → 切换模型根本没发生
→ 「无错误」恒真。
最终证据链：
- `localStorage` 中 `u:<uid>:go-stock-agent-last-model-id` 被写入
  → `aiConfigId` 确实被赋值 → `watch(aiConfigId)` 确实执行过；
- **负向实机**：破坏版 dist 必须复现 ReferenceError。

### L-55 同名近似文件极多，必须按路径精确定位

`FloatingAiAssistant.vue`(旧,1482 行) vs `FloatingAgentAssistant.vue`(新,2886 行)｜
`backend/services/settings_service.go` vs `backend/data/settings_api.go`｜
`useAgentStream.js` 内局部函数 vs 组件作用域。
凭名字认同一律出错 —— 本批 F1 的根因正是「局部函数未导出」被误当成「组件里有同名函数」。

## 五、本批未做（需产品决策，另行立项）

- `prompt_templates` 的 `is_public` 与 `user_id=0` **语义重构**（只统一了可见性谓词，未动字段语义）
- `signal_record` 拆「信号事实 vs 用户可见性」
- `chat_memory` 71 行 NULL 归属认领（私有对话历史，无法可靠反推）
- `ai_config` 4 对「同 key 不同名」保留
- `ai-assistant-web/` 独立服务仍用不过滤的 `GetPromptTemplateByID`（单用户服务，不在范围）
- 013（24 项端点级接线欠账 + 16 业务型假 stub）／014（组件级大改）历史欠账

## 六、收尾

- 测试数据（u027alice / u027bob / u027uialice）已清理
- Web 服务已停止，dist 保留修复版产物（`frontend/dist`）
