# 036 设计：补齐桌面端 OKX 信号自动交易派发路径

日期：2026-11-15　｜　类型：缺陷修复（小批次）　｜　前置批次：034 已闭环、035 UI 可达性已闭环

---

## 1. 结论与根因（代码级证据）

`SaveSignalRecords` 的 data 层返回 `(news []models.SignalRecord, err error)`，`news` 是**本次真正新增或环境合并**的信号；OKX 自动交易只对这部分下单。

| 端 | 落库调用 | 是否派发 |
|---|---|---|
| Web | `internal/handlers/signal_handler.go:34` `news, err := ...SaveSignalRecords(items, getUserID(c))` | `:39-41` `if len(news) > 0 { go data.DispatchOKXSignalTrades(news) }` ✅ |
| 桌面 | `app_signal_monitor.go:71` `if _, err := data.NewSignalRecordService().SaveSignalRecords(items, 0); err != nil {` | **用 `_` 丢弃 `news`，无派发** ❌ |

链路：前端 `kline/signalMonitor.ts` 算出信号 → `SaveSignalRecords`（bridge `:3792`，Wails 分支走 `window.go.main.App.SaveSignalRecords`）→ 桌面 Go 落库 → **断**。Web 分支走 `POST /signals/records` → handler 落库 → `DispatchOKXSignalTrades`，链路完整。

因此桌面端「信号流水能看到，但 OKX 模拟盘/实盘/股票永续自动交易永远不下单」。这不是算法或配置问题，是**单一调用点漏了返回值消费**。

### 1.1 派发函数的安全性（已读 `backend/data/okx_signal_trade.go:360-395`）

- 三个开关 `Enable` / `Live` / `StockEnable` 全关时**直接 return，零开销**；
- `go` 异步执行，内部保证同时只跑一个调度协程；
- 只对 `Family == "" || "buysell"` 且代码匹配加密标的的信号入队；
- 下单前有「该信号已在该环境下单」幂等检查（`:490`）。

⇒ 补调用不会给未开启自动交易的用户带来任何行为变化，也不会重复下单。

---

## 2. 范围与破例边界

**唯一生产改动**：`app_signal_monitor.go` 的 `SaveSignalRecords` 一个函数，约 6 行。

- 这是继 035「仅 `App.vue` 挂载层」之后的**第二次「桌面端不改动」破例**，理由是同一功能（信号监控）的链路闭环，且缺陷根因就落在这个文件里，无法在 Web 侧或共享层等价修复（见 §3 备选否决）。
- **明确不碰**：`app.go`、`frontend/wailsjs/`、`frontend/src/**`、`internal/handlers/**`、`backend/data/okx_signal_trade.go`、任何配置/表结构。
- 新增文件：批次目录（`00-design.md` / `08-archive.md` / `guard_check.py` / `negative_check.py`）、`app_signal_monitor_dispatch_test.go`（main 包测试）、记忆文件。

---

## 3. 方案

### 3.1 主方案（采纳）

```go
// dispatchOKXSignalTrades 是 OKX 自动交易派发入口。
// 声明为包级变量，使 main 包单测能确定性验证「落库 → 派发」链路（L-73 证据口径）；
// 生产行为与直接调用 data.DispatchOKXSignalTrades 完全一致。
var dispatchOKXSignalTrades = data.DispatchOKXSignalTrades

func (a *App) SaveSignalRecords(items []models.SignalRecord) string {
    news, err := data.NewSignalRecordService().SaveSignalRecords(items, 0)
    if err != nil {
        logger.SugaredLogger.Errorf("SaveSignalRecords error:%s", err.Error())
        return err.Error()
    }
    if len(news) > 0 {
        go dispatchOKXSignalTrades(news)
    }
    return ""
}
```

与 Web handler 逐行对称：**错误优先返回、`news` 非空才起协程、返回空串语义不变**（前端不阻塞等待）。

### 3.2 否决的备选

| 备选 | 否决理由 |
|---|---|
| 把派发塞进 `data.SignalRecordService.SaveSignalRecords` | 违反分层（data 层不该起业务协程）；Web handler 已显式派发会**重复调度**；Web 的 userID 语义与桌面 0 不同，副作用归属不清 |
| 在 `wails-bridge.js` 里前端再调一次派发 | 前端无法访问 `data` 包；且会绕过 Go 侧开关与幂等检查 |
| 只修 Web 端 / 不动桌面 | Web 端本来就是对的，修不到根因 |

---

## 4. 验证矩阵

| 层 | 内容 | 通过标准 |
|---|---|---|
| 静态守卫 `guard_check.py` | ① 桌面不再丢弃 `news`；② 桌面与 Web 两端派发条件对称；③ 破例边界（本批 diff 只含 1 个生产文件）；④ 包级变量指向 `data.DispatchOKXSignalTrades`；⑤ 提取器自检（G00，L-58） | 全绿 |
| 负向 `negative_check.py` | 破坏 ① 删掉 `if len(news) > 0` 分支 ② 改回 `_, err :=` ③ 把派发变量指向空实现 ④ 去掉 `go` 关键字：守卫每次必须 FAIL；每条恢复后逐字节一致；带 L-71 抗中断快照 | 全红→全绿 |
| Go 集成测试 `app_signal_monitor_dispatch_test.go` | `t.TempDir()` 独立 SQLite + `db.Init` + `MigrateSignalRecordSchema`；spy 替换 `dispatchOKXSignalTrades`；用例 A 新增信号→派发收到同批记录；用例 B 重复上报→`news` 为空→**不派发**；用例 C 落库失败→不派发 | 3/3 |
| 编译 / 静态检查 | `go build ./...`、`go vet ./...`、`go test . -run TestSaveSignalRecordsDispatchesOKX`（精确 `-run`，不跑会碰生产 `./data/stock.db` 的既有 `app_test.go` 用例） | exit 0 |
| Web 实机回归 | 隔离端口 + 独立 DB，`POST /signals/records` 落库后 `GET /signals/records` 可见，确认 036 未影响 Web 路径 | PASS |

### 4.1 证据口径（L-73，不夸大）

- 桌面 Wails 运行时无法在 CI 里确定性拉起；**确定性行为证据由 main 包 Go 集成测试提供**（真实走 `SaveSignalRecords` + 临时库 + spy），不以「编译过了」冒充链路贯通证据。
- 静态守卫负责锁住「两端对称」与「破例边界」，负向脚本验证守卫自身会变红。
- 实机只做 Web 端回归（证明本批无回归），**不宣称桌面端真机已跑通**。

---

## 5. 风险与回滚

- 风险点：包级变量在并发测试下被替换 → 集成测试不并行（`t.Parallel` 禁用），生产只在初始化时读；无数据竞争面。
- 回滚：单次 `git revert <特性提交>` 即可，无表结构/配置迁移，无数据写入格式变化。
- 定制版（`-tags custom`）按 `custom_build_on.go` 说明跳过 OKX 调度；`DispatchOKXSignalTrades` 内部开关判定仍会先返回，定制版行为不变。

---

## 6. 不做什么

- 不改 OKX 交易策略、开关语义、下单参数；
- 不补 Web 端（已正确）；
- 不动 035 的浮标 / 菜单实现；
- 不处理其它待办欠账（`prompt_templates` 语义重构、`chat_memory` NULL 认领、034 性能代价、014 组件级大改）—— 它们需要产品决策或独立立项。

---

## 7. 归档与提交

- 特性提交：`app_signal_monitor.go` + `app_signal_monitor_dispatch_test.go` + `.devflow/036-*/`（00-design / 08-archive / guard_check.py / negative_check.py / live_check.py）。
- 记忆提交：`.workbuddy/memory/MEMORY.md`、`2026-11-15.md`、`.devflow/memory/LESSONS.md`（如新增教训）、`08-archive.md`。
- 精确清单 `git add -- <file>`，禁 `git add -A` / `git stash`；L-64 提交后终检。
