# ARCHIVE: 017-upstream-web-sync-2026-11-13

- **Req ID**: 017-upstream-web-sync-2026-11-13
- **template-version**: `v1.0.0`
- **创建日期**: 2026-11-13
- **关联**: `@.devflow/017-upstream-web-sync-2026-11-13/alignment-matrix-017.md`

---

<!-- 必填段落清单
1. 归档清单
2. LESSONS 提名与去重结果
3. Domain Skills 晋升
4. TEMPORARY 清理记录
5. 状态归档与 G8 自检
-->

## 归档清单

### 流程产物（`.devflow/017-upstream-web-sync-2026-11-13/`）

| 文件 | 内容 |
|---|---|
| `00-strategy.md` | YC 六问 6/6，范围与边界，门控状态清理记录 |
| `01-analysis.md` | 6 个用户故事 / 13 条 AC / v2-out 切分 / 6 项二次实测复核 |
| `01b-context.md` | 9 段决策捕获 / 4 项 Open Questions 处置 |
| `02-design.md` | 10 项决策 / 7 条 ADR / 8 项风险 / 三层接线架构图 |
| `02a-variants.md` | VD-1/2/3 枪战，胜出 A2(4.35) / B1(4.60) / C2(4.35) |
| `03-tasks.md` | 20 任务 / Wave DAG / 5 段阻塞日志 / Fix 任务 |
| `04-wave-logs.md` | 4 Wave 执行记录 / 8 项失败重试 / 5 项偏差 / G5 自检 |
| `05-test-report.md` | 13/13 AC 覆盖 / 5 轮测试 / 5 组负向验证 / 9 项回归保护 |
| `06-review.md` | Blind 8 项 / Edge 14 项 / Acceptance 13 条 / P0-P1 零遗留 |
| `07-canary.md` | 单实例灰度 C0-C3 / 阈值表 / 升级判定 |
| `08-archive.md` | 本文件 |
| **`alignment-matrix-017.md`** | **核心交付：逐功能 / 逐页面四态对齐矩阵（9 节）** |
| `audit-A-frontend.md` | 前端页面 / 路由 / 菜单 / 组件挂载（278 行） |
| `audit-B-api-wiring.md` | 四类符号级集合差（363 行） |
| `audit-C-scheduler-data.md` | 定时任务 / 数据层 / schema / 依赖（370 行） |
| `audit-D-new-commits.md` | 5 提交 93 符号逐项判定 |

### 代码产物（精确清单，20 个源码文件）

**新增 8 个**：`backend/data/mass_zone_scanner.go`、`backend/data/mass_backtest.go`、`backend/agent/agent_api_router_test.go`、`internal/handlers/signals_mass_handler.go`、`frontend/src/components/MassZoneScanPanel.vue`、`frontend/src/components/MassBacktestPanel.vue`、`frontend/src/components/useEdgeTriggerDrag.ts`、`frontend/dist/`（重建）

**修改 12 个**：`backend/agent/agent.go`、`backend/agent/agent_api.go`、`backend/data/{eastmoney,sina,tdx}_kline_api.go`、`backend/data/market_signal_scanner.go`、`frontend/src/components/{SignalMonitorPanel,FloatingAgentAssistant,MarketSignalScanPanel,StockLightweightKlineChart,aiRecommendStocksList,kline-analysis}.vue`、`frontend/src/components/kline/time.ts`、`frontend/src/services/wails-bridge.js`、`internal/webserver/server.go`

> 精确清单以 `git status --short` 为准；工作区另有 83 个与本批无关的既有未提交改动，**未纳入、未暂存、未提交**。

## LESSONS 提名与去重结果

| # | 教训 | 去重 | 晋升 |
|---|---|---|---|
| L-13 | **「新增文件整取」是安全的低风险路径**：判据 = 该文件在 Web 侧不存在（无两代分叉）+ 无 Wails runtime 依赖 + 所调用符号本地齐全。本批 1123 行 MASS 后端整取后 `go build` 直接通过，零重写、零依赖升级。此前 012b 的「禁止整取」结论应限定为**同名已存在文件**，不能一刀切 | 与 L-9（012b 两代分叉）不重复，是其反向补充 | ✅ 晋升 |
| L-14 | **审计结论里的「依赖升级必要性」必须实机编译验证**：审计 C 判断 tdx 分页须先升 gotdx，实测本地 gotdx 2026-08-29 已含所需 API；MASS 更是不依赖该路径。若照审计结论升级 `modernc.org/sqlite`，会白白引入全量 DB 回归 | 新 | ✅ 晋升 |
| L-15 | **DevFlow 守卫自身状态跨批次会假 PASS**：`devflow init --mode strict` 不清空历史 `gates/outputs/approvals`，新批次会命中旧批次同名产物显示全过。每批入场必须备份并清零 `state.json`，再用 `phase --status` 复核「0 通过 / 合规 ⛔」 | 与铁律 4 同源，但给出了具体工具级复现与处置 | ✅ 晋升 |
| L-16 | **文本型守卫必须做两轮审查**：① 注释里描述「被修复的旧写法」会造成假 FAIL（本批 `.catch(() => [])` 命中注释）；② 只查字符串是否落在某个文本块 / 变量名是否出现，会被「改前缀但位置不变」「只破坏第一处」绕过。正确做法是剔除注释 + 按语义结构判定（注册行前缀 / 关键语句），并用 replace-all 的负向破坏验证 | 铁律 4 的具象化 | ✅ 晋升 |
| L-17 | **上游新增功能不一定新增页面**：本轮 5 提交零新增路由、零新增菜单，全部塞进已有组件内部页签。只按「文件级 diff / 路由数」核对会得出「全部对齐」的错误结论，必须做「逐组件挂载 + 逐内部页签」判定 | 与铁律 1（能力可达）互补 | ✅ 晋升 |
| L-18 | **Web 的 `EventsOff` 是 no-op**：任何整块移植的上游组件，凡用 `EventsOff` 解绑，都要改为调用 `EventsOn` 返回的 cleanup（016 只修了本组件，本批扩展到 2 个新 Panel） | 与 016 教训重复 | ⏸ 去重：并入既有 LESSONS 条目，不新增 |
| L-19 | **模板校验会把尖括号示例文本判为未替换占位符**：写流程文档时避免复述占位符本身，改用具体路径或自然语言 | 与 L-4 同源 | ⏸ 去重：并入 L-4，不新增条目 |
| L-20 | **`gates --ac` 不带目录参数会统计到旧批次**：缺省取 `.devflow` 根目录，报 `100% (8/8)`；显式指向本批目录才是 `13/13`。分母不对的 100% 是假 PASS | L-15 同族，工具级新增 | ✅ 晋升 |

> **落地复核（收尾时纠正）**：上表初稿只做了「提名与去重」，`.devflow/memory/LESSONS.md` 当时仍停在 L-12。现已实际追加 **L-13~L-17、L-20**，并把 L-18 / L-19 的去重结论显式记录；G8 自检据此重新核对。

## Domain Skills 晋升

| 技能 / 范式 | 内容 | 状态 |
|---|---|---|
| **三层接线模板（增强版）** | 上游 `App.Xxx()` → `data` 层（回调注入）→ handler（`broadcastScanEvent` → SSE）→ `server.go`（`globalAdmin`/`protected`）→ `wails-bridge.js` 同名导出 → 组件。本批首次把「回调注入替代 `runtime.EventsEmit`」固化 | 晋升到项目长期记忆 |
| **新增文件 vs 修改文件移植判据** | 见 L-13 | 晋升 |
| **四层集合差复核脚本** | `C:/tmp/017_guard.py`（53 断言）；建议 v2 提升为仓库内 `scripts/guard_upstream_sync.py` | 提名，v2 落地 |
| **负向验证范式** | 复制源码到同构临时目录 → 人为破坏 → 守卫必须 FAIL；不动真实源码 | 晋升 |

## TEMPORARY 清理记录

| 项 | 处置 |
|---|---|
| `C:/tmp/017_apply.py` / `017_404.py` / `017_guard.py` / `017_negcheck.py` / `017_e2e.js` / `017_e2e2.js` / `017_token.txt` / `017-e2e*.png` | 保留在 `C:/tmp/`（项目临时目录惯例，不入库），供复现；`017_token.txt` 含短期测试 JWT，重启服务后自然失效 |
| `C:/tmp/gs-vite-017/` 与 `C:/tmp/017-neg/case1-5/` | 构建/负向验证临时产物，不入库 |
| `frontend/dist-old-017/` | 保留用于回滚，`.gitignore:118` 已忽略 `dist-old-*/` |
| `go-stock-web-017.exe` | 本批验证用二进制，按项目既有惯例保留（同 012/014/016 的 exe） |
| 测试用户 `u01711188` | 仅存在于本地 `data/stock.db`，未清理（无敏感数据，且清理属删除型操作需独立确认） |
| `.devflow/state.014-backup.json` | 保留，作为门控假 PASS 的证据 |
| 后台运行的 017 Web 进程 | 交付后仍在本机 `127.0.0.1:8080` 运行，用户可自行 `taskkill //PID <pid> //F` 停止 |

> **未清理项均已显式登记**，无静默删除；`.workbuddy/` 目录未做任何删除。

## 状态归档与 G8 自检

- [x] Phase 0→8 全量产物齐备（11 份流程文档 + 4 份审计 + 1 份对齐矩阵）
- [x] 所有产物 `gates --template` 校验通过（见下方复核命令）
- [x] G0/G1/G4/G6/G8 自动门通过；G2/G2.5/G3/G3.5/G5/G7/G7.5 人工门均携带用户确认凭证
- [x] `skips` 为空，无 `--force` 越门
- [x] AC 覆盖率：**显式传本批目录**复核为 13/13 = 100%，无失败用例；不带目录参数会读到旧批次 8/8（见 L-20）
- [x] 负向验证 5/5 检出；守卫自身被审查 2 轮；收尾复跑守卫 53/53、`go build ./web/` 退出码 0、Agent 单测通过
- [x] `alignment-matrix-017.md` §7 完整列出 12 类「还没有同步到」的项与去向
- [x] 工作记忆 `.workbuddy/memory/2026-11-13.md` 已追加本批结论（append-only）
- [x] 项目长期记忆 `.workbuddy/memory/MEMORY.md` 已更新同步前沿 `dbdf8e7` 与 L-13~L-17
- [x] LESSONS L-13~L-17 / L-20 已写入 `.devflow/memory/LESSONS.md`，L-18 / L-19 去重并入
- [x] 提交纪律：按精确清单逐文件 `git add --` 暂存（仅 017 文件），无全量 `git add -A`、无 `git stash`；提交随归档一并执行，提交号记录到当天工作记忆

### 归档后的待办移交（不隐瞒）

| 批次 | 内容 |
|---|---|
| 013 | 25 项 P1 端点接线、16 项假 stub 解桩、快讯数据链路 3 项、P2-01 的 403 噪声收敛 |
| 014 | K 线 5 原语 / 11 指标 / `stock.vue` / `settings.vue` 飞书 / 监控定时 8 项、GAP-03/06 |
| v2 | `go.mod` 12 项升级（独立 DB 回归）、落库方案 B（016/017 扫描结果按用户归属）、把 `017_guard.py` 提升为仓库内守卫脚本 |
| 前端优化 | 11 个 research 子页顶部入口、`skillsPlaza` Tab、K 线标题跟随十字线 6 行 |

---

> **G8 结论**：归档完整，流程合规，交付物齐全 → **G8 PASS**。
