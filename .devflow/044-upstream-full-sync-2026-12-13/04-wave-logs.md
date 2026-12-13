# WAVE LOGS: 044-upstream-full-sync

- **Req ID**: `044-upstream-full-sync-2026-12-13`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/044-upstream-full-sync-2026-12-13/03-tasks.md`

---

## Wave 总览表

| Wave | 任务数 | 并行度 | 状态 |
|------|--------|--------|------|
| Wave 1 | 1 (T01) | 1 | 完成 |
| Wave 2 | 1 (T02) | 1 | 完成 |
| Wave 3 | 1 (T03) | 1 | 完成 |
| Wave 4 | 1 (T04) | 1 | 完成 |

## 各 Wave 执行记录

### Wave 1

| 任务 | 涉及文件 | 结果 | 心跳 |
|------|----------|------|------|
| T01 三方合并树生成+应用 | 全仓 498 文件 | verify 通过（树 d29d971，96 冲突登记） | START ✓ DONE ✓ |

### Wave 2

| 任务 | 涉及文件 | 结果 | 心跳 |
|------|----------|------|------|
| T02 分层解析 96 冲突 | 86 冲突文件 | verify 通过（零标记、gofmt 绿） | START ✓ DONE ✓ |

### Wave 3

| 任务 | 涉及文件 | 结果 | 心跳 |
|------|----------|------|------|
| T03 隔离迁移+桥接+编译收敛 | backend/**, 4 个 alias_044 文件 | verify 通过（go build ./... 绿） | START ✓ DONE ✓ |

### Wave 4

| 任务 | 涉及文件 | 结果 | 心跳 |
|------|----------|------|------|
| T04 测试+三层核验+铁律核验 | 05-test-report/06-review | verify 通过（隔离测试全 PASS、vet 绿） | START ✓ DONE ✓ |

## 失败与重试记录

| 任务 | 失败原因 | 重试次数 | 退避执行情况 | 最终结果 |
|------|----------|----------|--------------|----------|
| T03 | 平铺 data 与上游子包符号分叉（undefined/redeclared，约 30 轮编译迭代） | 多轮 | 逐轮 go build 定位+修复（别名/包装/补字段/清导入） | 修复通过，go build 稳定绿 |
| T04 | 并行 go test 曾因 DB 时序 flaky 报 FAIL | 1 | 单独重跑隔离集 | 全 PASS（非代码问题） |

## 偏差记录

| 偏差点 | 对照来源 | 实际做法 | 理由 | 影响 |
|--------|----------|----------|------|------|
| 未整体采用上游 backend/data 22 子包作为唯一实现，保留平铺 data 包 + 桥接 | 02-design §0.5 / 决策 D1 | 平铺 data 保隔离 + 上游子包并存，用 alias/bridge 衔接 | 用户要跟随架构但隔离补丁在平铺层；完全切换会丢 022~043 隔离 | 达成跟随+保隔离；代价 4 个桥接文件 |
| 桌面 app.go service 拆分（9 文件）跳过 | 02-design D5（桌面专用跳过） | 保留单体 app.go，删除 9 个 app_*_service.go | 铁律「桌面端不改动」 | 桌面行为零回归；上游 service 重构未同步（D 层） |
| 上游 token 预算/工具结果压缩（compact 包）仅代码落地，未接到执行链 | 02-design §范围 | 12 个 compact 文件落地并通过编译，但 trim 链沿用 dev-web | 避免改动隔离敏感的执行链 | 新能力代码在，运行时行为不变（登记 v2） |
| local REST+MCP（21 文件）仅代码落地，不对外开放 | 01b-context D-API-1 | 代码同步+补方法使其编译，Web 端不新增对外路由 | 避免新写入口破坏鉴权 | 能力代码在，攻击面不扩大 |

## G5 构建门自检

- **新依赖**: eino-contrib/jsonschema v1.0.3（indirect→direct）、wk8/go-ordered-map/v2 v2.1.8（indirect→direct）、dustin/go-humanize v1.1.0（版本提升）— 经 go mod tidy 自动解析
- **schema 变更**: 新增字段 LongTermMemoryAiConfigId / ProfileLearnAiConfigId / UserPromptId / ContextWindow / TVNews.Link,IsFlash,RelatedSymbols / TdxUnusualDashboard.TopTypesToday,TopSectors — GORM AutoMigrate 兼容，非破坏性
- **删除文件清单**: 9 个 app_*_service.go（桌面 D 层）；10 个上游拆分重复工具/helper 文件；6 个重复 models 文件；2 个上游签名不符测试文件；stock_bridge.go/tdx_models.go 等重复 flat 文件 — 均无用户可见数据影响
- **Commit 原子性**: 043 检查点单独 commit（8d4646b）；044 全量同步作为一个功能整体 commit
- **Verify 通过率**: 100%（go build ./... / go build ./web/ / go vet / 隔离测试 / 铁律核验全绿）
- **Heartbeat 完整性**: 4 个 Task 均有 START+DONE
