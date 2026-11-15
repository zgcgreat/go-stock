# 036 归档：补齐桌面端 OKX 信号自动交易派发路径

日期：2026-11-15　｜　状态：**已闭环**　｜　前置：034 / 035 均已提交

---

## 1. 结论

桌面端「信号流水能看到，但 OKX 模拟盘 / 实盘 / 股票永续自动交易从不下单」的根因是
`app_signal_monitor.go:71` 用 `_` 丢弃了 `SaveSignalRecords` 返回的 `news`（本次真正新增/环境合并的信号）。
Web 侧 `internal/handlers/signal_handler.go:34-41` 一直正确消费并派发。本批把桌面侧补齐成与 Web 逐行对称的形态，
**单一生产文件、+12/-1 行**，无表结构 / 配置 / 前端改动。

---

## 2. 改动清单

| 文件 | 变更 |
|---|---|
| `app_signal_monitor.go` | 新增包级变量 `dispatchOKXSignalTrades = data.DispatchOKXSignalTrades`（可注入测试点）；`SaveSignalRecords` 改为 `news, err := ...`，错误优先返回，`len(news) > 0` 时 `go dispatchOKXSignalTrades(news)`；返回空串语义不变 |
| `app_signal_monitor_dispatch_test.go` | 新增 main 包集成测试：`t.TempDir()` 独立 SQLite + `AutoMigrate(&models.SignalRecord{})` + `MigrateSignalRecordSchema()`，spy 替换派发入口，覆盖 A 新增派发 / B 重复不派发 / C 落库失败不派发 |
| `.devflow/036-.../` | `00-design.md`、`08-archive.md`、`guard_check.py`、`negative_check.py`、`live_check.py` |

**否决的备选**：把派发塞进 data 层（分层污染 + Web 重复调度）、前端 bridge 再调一次（拿不到 data 包、绕过开关与幂等）、只修 Web（本来就是对的）。见 `00-design.md` §3.2。

### 2.1 破例边界核验（第二次「桌面端不改动」破例）

- `git diff HEAD -- app.go` / `frontend/wailsjs/` / `internal/handlers/signal_handler.go` / `backend/data/okx_signal_trade.go` 均为 **0 行**；
- `app_signal_monitor.go` 的 diff 只有 1 个 hunk，且 5 个其它函数（`signalMonitorTick` / `NotifySignal` / `GetSignalRecordPage` / `ClearSignalRecords` / `GetSignalStats`）关键语句全部保持，守卫 G4 锁住；
- 第一次破例是 035「仅 `App.vue` 挂载层」，本次是同一信号链路的闭环，范围更小。

---

## 3. 验证结果

| 层 | 结果 |
|---|---|
| 静态守卫 `guard_check.py` | **33 PASS / 0 FAIL**（G00 提取自检 / G1 news 消费 / G2 两端对称 / G3 派发变量 / G4 破例边界 / G5 测试资产 / G6 设计口径） |
| 负向 `negative_check.py` | **7 PASS / 0 FAIL**（N1 派发条件 / N2 丢弃 news / N3 失异步 / N4 空实现 / N5 绕过变量 / N6 测试资产 / N7 Web 对称侧）；每次破坏守卫必红、逐字节恢复、恢复后守卫必绿 |
| Go 集成测试 | `go test . -run TestSaveSignalRecordsDispatchesOKX -count=1` **PASS**（A/B/C 三用例，1.97s） |
| 编译 / 静态检查 | `go build ./...` **OK**｜`go vet ./...` **OK**｜`go build -o ... ./web/` **OK**（1m34s） |
| Web 实机回归 | 8097 隔离端口 + 独立 DB，`live_check.py` **9 PASS / 0 FAIL**：注册取 token → POST 落库 → GET 可见 → `user_id` 不外泄 → 重复上报不增行 → 未认证 401 → 清空端点 |
| 历史批次 | 本批未改共享实现（`data_tools_cache.go` / `wrapper` / `data` 层零改动），故 **L-72 不触发**；负向脚本只碰本批 3 个文件，恢复后已逐字节核验 |

### 3.1 负向验证抓到的两处「夹具自身」缺陷（重点）

1. **守卫提取器口径不一致**：首轮 N6 未变红。G5 用**未剥注释**的测试文件全文查 `t.TempDir()`，
   而说明注释里正好写了这个词 → 断言恒真（L-58 变体）。修法：G5 改用 `strip_go_comments(test_src)`，
   并给 G00 增加「剥注释后测试代码长度 > 500」自检。
2. **负向锚点落在注释里**：修完守卫 N6 仍不变红。`replace(old, new, 1)` 命中的第一处
   `t.TempDir()` 仍在注释里，代码行没被改。修法：N6 锚点换成完整调用行
   `db.Init(filepath.ToSlash(filepath.Join(t.TempDir(), "signal_dispatch_036.db")))`。

⇒ 沉淀 **L-74**：守卫内所有提取器必须同口径剥注释；负向锚点必须带上下文指向可执行代码行，
「文件变了」不等于「守卫看的那一层变了」。两处修完守卫 33/33、负向 7/7。

---

## 4. 证据口径（L-73，不夸大）

- 桌面 Wails 运行时无法在 CI 确定性拉起；**确定性行为证据由 main 包 Go 集成测试提供**（真实走
  `SaveSignalRecords` + 临时库 + spy 捕获派发），不以「编译过了」或静态守卫冒充链路贯通。
- spy 替换的是派发入口本身，**未触发真实 OKX 下单**，也不需要打开自动交易开关；
  真实开关语义与下单幂等由 `okx_signal_trade.go` 既有实现与测试覆盖，本批未改。
- 实机只证明 Web 路径无回归；**不宣称桌面端真机已跑通 OKX 下单**。

---

## 5. 清理

- 8097 隔离服务已停（主动 kill）；`go-stock-web-036.exe` 与 `C:/tmp/verify-036.db*` 已删。
- 生产库 `E:\LLM\go-stock\data\stock.db` 未写入（`n036` 测试账号 0，users 仍 44）；隔离库账号随库文件删除。
- 8080 / 5173 用户自己的服务全程未碰，复测均 200。
- 负向破坏无残留：`git diff --numstat HEAD -- app_signal_monitor.go internal/handlers/signal_handler.go backend/data/okx_signal_trade.go app.go` 只剩预期的 `12 1 app_signal_monitor.go`。

---

## 6. 提交清单

- 特性：`app_signal_monitor.go` + `app_signal_monitor_dispatch_test.go` + `.devflow/036-*/`（5 个文件）。
- 记忆：`.workbuddy/memory/MEMORY.md`、`2026-11-15.md`、`.devflow/memory/LESSONS.md`（新增 L-74）。
- 全程精确清单 `git add -- <file>`（`.workbuddy/` 被 ignore 但已跟踪 → `git add -u --`），
  未 `git add -A`、未 `git stash`；工作区既有无关改动未被夹带。

---

## 7. 遗留与不立项

- **已关闭欠账**：桌面 OKX 信号自动交易无派发路径（本批）。
- **仍未修**：`GetChatMemoryList` 无 user_id 过滤（零调用死代码）；034 私有读工具不缓存的性能代价（恢复缓存需先封闭外部写入口，另立项）；028 桌面 `CreateKnowledgeBase` 丢 embedding 配置；014 组件级大改 / GAP-03/06 迁移 / `tool_daily_operation_plan.go` 写路径归属。
- **需产品决策**：`prompt_templates` 语义重构、`chat_memory` 71 行 NULL 认领。
- 035 的浮标 / 菜单实现、OKX 交易策略与开关语义均未改动。
