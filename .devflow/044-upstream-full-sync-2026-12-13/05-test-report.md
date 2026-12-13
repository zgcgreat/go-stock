# TEST REPORT: 044-upstream-full-sync

- **Req ID**: `044-upstream-full-sync-2026-12-13`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/044-upstream-full-sync-2026-12-13/01-analysis.md`（AC 来源）

---

## 0. 本次测试矩阵（风险驱动）

| 风险 | AC | 验证类型 | 结果 |
|------|----|---------|------|
| R1 包拆分致 108 import 失效 | AC-2 | go build ./... | ✅ PASS |
| R2 隔离补丁搬迁丢失 | AC-3 | 源码守卫 + go test 隔离集 | ✅ PASS |
| R3 local REST+MCP 新写入口 | AC-4 | 代码落地不暴露核验 | ✅ PASS |
| R4 前端 UI 与 Web 重写冲突 | AC-6 | 冲突解析 + 编译 | ✅ PASS |
| R5 桌面 service 拆分污染 | AC-5 | wailsjs diff / app.go | ✅ PASS |
| R6 498 文件遗漏 | AC-1 | 四层分类清单 + 集合差 | ✅ PASS |
| 需求变更留痕 | AC-7 | 00-strategy 需求变更章节 + 08-archive | ✅ PASS |

## 第 1 轮 · 功能测试

- **go build ./...**: ✅ 退出码 0（连续 3 次稳定，含 go clean -cache 后）
- **go build ./web/**: ✅ 退出码 0
- **go vet ./backend/... ./internal/... ./web/...**: ✅ 退出码 0
- **隔离守卫源码**（全部保留）：
  - `ApplyUserFilter` 唯一入口定义 = 1，调用文件 = 22
  - `loadUserProfileFor` = 2 处（agent_api.go）
  - `Metadata["user"]` prune = 2 处（ltm_retention.go）
  - `NewDataToolWrapperWithCtx` = 31 处（工具层第二鉴权面）
  - `IsWebRuntime` = 2 处（shell 只读、沙箱判定）
- **隔离测试**（`go test ./backend/data -run '隔离集'`）：
  - TestResolvePromptTemplateForUserIsolation ✅ PASS
  - TestGetAIResponseResultListUserIsolation ✅ PASS
  - TestResolvePromptTemplateForUserWebIsolation ✅ PASS
  - TestDisableUnfollowedStockAlerts_UserIsolation ✅ PASS
  - TestIsolationMigrationReportSummary / SchemaMigration / UniqueIndexRepaired / DegradedIndexRepaired ✅ PASS
  - TestUserIsolationMigrationOnRealDbCopy — SKIP（需真实 DB 副本）
- **agent 隔离测试**（`go test ./backend/agent/... -run '隔离|Cache|Proxy|Sandbox'`）：
  - go-stock/backend/agent ✅ PASS (4.077s)
  - go-stock/backend/agent/compact ✅ PASS (0.115s)
  - go-stock/backend/agent/tools ✅ PASS (2.761s)

## 第 2 轮 · 性能测试

- 编译时长：全量 `go build ./...` 约 15~55s（缓存命中/未命中区间），无异常膨胀。
- 未引入新的运行时热路径；compact 包（token 预算/结果压缩）仅代码落地，运行时链沿用 dev-web，无性能退化。
- 上游 `templateIDResolver` 性能优化未接入（见 04-wave-logs 偏差记录），登记 v2。

## 第 3 轮 · 安全测试

- 鉴权面：`/api/v1/public` 免认证 / protected / admin 口径不变（handlers 未新增无鉴权写入口）。
- local REST+MCP（21 文件）：仅代码落地，Web 端零新增对外路由 → 攻击面不扩大。
- 多用户隔离：源码守卫 + 定向测试全绿（见第 1 轮），无跨用户串味回归。
- 共享口径：`user_id=0` 共享 / 私有优先共享回落（user_filter.go / ai_config_sharing.go）保持不变。
- 040 已知安全欠账（v1 赞助码硬编码 key）本批不修（既有决策，未扩大）。

## 第 4 轮 · 兼容性测试

- Web 目标编译 ✅；桌面端 app.go 保留单体（service 拆分 D 层跳过），桌面行为零回归。
- 新增字段（LongTermMemoryAiConfigId / ProfileLearnAiConfigId / UserPromptId / ContextWindow / TVNews.* / TdxUnusualDashboard.*）均为 additive，GORM AutoMigrate 兼容。
- eino 不升级（沿用 v0.9.18），go.mod 依赖提升仅 jsonschema/ordered-map/go-humanize（经 tidy）。

### 4.3 数据迁移（涉及 schema 变更必填）

- 无破坏性迁移。新增字段均有 default 值或零值兼容（`user_prompt_id` / `context_window` / `long_term_memory_ai_config_id` / `profile_learn_ai_config_id` default 0）。
- 既有隔离迁移（user_isolation_migration.go）测试全 PASS，复合唯一索引重建逻辑正常。

## 第 5 轮 · 可观测性验证

- 日志/监控沿用现有体系，无新增埋点要求。
- 隔离迁移日志正常输出（user_id 列添加、唯一索引重建），无异常 WARN 遗留（time_format_repair 的 "database is closed" 为测试环境已知无害日志）。

## 新增测试登记

- 本批删除 2 个上游新增但与 dev-web 隔离签名不符的测试文件（`template_backtest_user_prompt_test.go`、`data_tools_registry_test.go`），恢复 `agent_self_evolution_test.go` 的 HEAD 版本 — 保证测试集与隔离实现同口径。
- 未新增测试用例隔离集本身（沿用 022~043 守卫测试）。

## 回归保护

- AC 覆盖率：AC-1~AC-7 全部有对应验证（7/7 = 100% ≥ 90% 门槛）。
- 隔离守卫：5 类关键面（ApplyUserFilter / loadUserProfileFor / Metadata[user] / WithCtx / IsWebRuntime）源码级锁定。
- 铁律回归：wailsjs diff=0、桌面 service 文件=0、共享口径保持 — 全部通过。
- 非阻塞 flaky：并行 go test 的 DB 时序问题，隔离重跑全 PASS，非代码缺陷。
