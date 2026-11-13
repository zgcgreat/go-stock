# 017 批次 · 上游 `dbdf8e7` ↔ Web `dev-web` 前端同步审计（报告 A：前端页面/路由/菜单/组件挂载）

- **审计日期**：2026-11-13
- **审计类型**：只读审计，全程未创建/修改/删除任何源码；上游内容均通过 `git show` / `git diff` / `git grep` 读取
- **基线**：本地 `dev-web` HEAD = `32bbfa0`；上游 `origin/dev` = `dbdf8e7`；上次同步前沿 `4dcfd76`；技术共同祖先 `merge-base` = `c26304f`（`git merge-base HEAD origin/dev`）
- **关键前提**：`c26304f` 早于 `4dcfd76`（`git merge-base --is-ancestor 4dcfd76 c26304f` 返回 NO，`git log 4dcfd76..c26304f` 为空），即两分支从 `c26304f` 起各自演进；`4dcfd76` 是 012 批次的**逻辑同步点**（Web 通过 cherry-pick/手动对齐，非 merge）。因此本报告以 `4dcfd76..dbdf8e7` 判定"本轮新变化"，以 `c26304f` 双向 diff 判定"两代分叉"。
- **历史基线**：`.devflow/012-upstream-web-full-audit-2026-11-05/alignment-matrix.md`（§2.1 19 路由 / §2.3 80 组件 / §6 历史欠账 / §7.3 014 登记）、`.devflow/menu-audit-2026-11-05.md`（§1.1 21 Tab）
- **本轮 5 提交**（`git log --oneline 4dcfd76..dbdf8e7`）：`dbdf8e7` / `fd4db49` / `fdef448` / `3bcf7bb` / `3aa0c20`，合计 35 文件 +4517/-196

---

## ① 结论摘要（数字）

| 指标 | 数值 | 证据 |
|---|---|---|
| 本轮上游前端源码改动文件 | **10**（新增 3 / 修改 7） | `git diff --name-status 4dcfd76 dbdf8e7 -- frontend`（`A` 3：`MassBacktestPanel.vue` / `MassZoneScanPanel.vue` / `useEdgeTriggerDrag.ts`；`M` 7） |
| 本轮上游 `frontend/wailsjs/` 生成物改动 | **3**（`App.d.ts` +12 / `App.js` +24 / `models.ts` +96） | 同上；**Wails 生成物，禁止改动，单独归类见 §8** |
| 本轮新增**路由** | **0** | `git diff --name-only 4dcfd76 dbdf8e7 -- frontend/src/router/router.js` = 空 |
| 本轮新增**菜单项** | **0** | `git diff --name-only 4dcfd76 dbdf8e7 -- frontend/src/App.vue frontend/src/components/layout/WebLayout.vue` = 空；`market.vue` / `researchIndex.vue` / `settings.vue` 亦不在本轮改动全集 |
| 全量 `HEAD..origin/dev -- frontend/src` | **A=4 / D=25 / M=71**（共 100 文件） | `git diff --name-status HEAD origin/dev -- frontend/src`；方向：`D`=本地独有，`A`=上游有本地无 |
| 上游路由 | 19 条（`router.js:23-41`） | `git show origin/dev:frontend/src/router/router.js \| grep -nE "path:"` |
| 本地路由 | 29 条（`router.js:34-62`，其中 10 条 Web 独享） | `frontend/src/router/router.js` |
| Web 一级 Tab | 21 个（`WebLayout.vue:284-304`，含 `about`） | `frontend/src/components/layout/WebLayout.vue` |
| 上游新增组件 Web 侧缺失 | **3 / 3** | 本地 `wc -l` 探测：`MassBacktestPanel.vue` / `MassZoneScanPanel.vue` / `useEdgeTriggerDrag.ts` 均【缺失】 |
| 上游新增 App 方法 | 6 个，Web 前端 + 后端零命中 | `3aa0c20` `app.go` `+func` 6 行；`frontend/src` 与全仓 `*.go` Grep `MassZoneScan\|MassBacktest\|StartMass\|GetMass` 均 0 命中 |
| 上游新增可见组件内页签 | 1 个（`massScan`「MASS预警扫描」）；另有 1 个 `massBacktest` 页签被上游注释隐藏 | `git show origin/dev:.../SignalMonitorPanel.vue:693-694` |
| 两代分叉 / 简单缺失（7 重点文件） | **5 个两代分叉 / 2 个简单缺失** | §5 双向 `--numstat` 表 |
| 012 批次已登记历史欠账 | 6 项已闭环 / 6 项仍成立（014 登记）/ 4 类未复核 | §7 |

**一句话结论**：本轮上游**没有新增任何路由、没有新增任何菜单项**，全部新功能都塞进**已有组件内部的新页签与新交互**；Web 端在"路由 / 菜单 / 页面"层面零缺口（19 路由、21 Tab 全部对齐），真正的缺口集中在 **`SignalMonitorPanel.vue` 的 MASS 预警扫描整块能力**（3 个新组件 + 6 个 App 方法 + Wails 事件通道 + 2 个页签 + 拖拽吸附）以及 **5 个两代分叉文件的功能点增量**。012 批次的 6 项 P0 欠账已全部闭环，014 批次登记的 K 线原语/大文件回迁仍未闭环。

---

## ② 逐路由表（上游 `origin/dev` | Web `dev-web` | 判定 | 证据）

上游路由全集来自 `git show origin/dev:frontend/src/router/router.js | grep -nE "path:|name:|component:|redirect:"`（第 23–41 行，共 19 条）；本地来自 `frontend/src/router/router.js:34-62`。**本轮 5 提交未改任一侧 router.js**，故下表与 012 §2.1 结论一致，属"历史欠账复核：路由维度零回归"。

| # | 上游路由（行号） | Web 路由（行号） | 判定 | 证据 |
|---|---|---|---|---|
| 1 | `/` → `redirect:'/home'`（:23） | `/` → `stockView`, name `stockRoot`（:36）；Web 守卫 `router.js:109-111` 强制 `next({name:'home',replace:true})` | 等价实现（刻意不适用） | `router.js:36,109-111`；012 §2.1 已确认 |
| 2 | `/home`（:24） | `/home`（:38） | 已对齐 | `router.js:38` |
| 3 | `/stock`（:25） | `/stock`（:37） | 已对齐 | `router.js:37` |
| 4 | `/fund`（:26） | `/fund`（:39） | 已对齐 | `router.js:39` |
| 5 | `/settings`（:27） | `/settings`（:40） | 已对齐 | `router.js:40` |
| 6 | `/about`（:28） | `/about`（:41）+ `WebLayout.vue:303` 顶部 Tab「关于」 | 已对齐（012 欠账已闭环） | `router.js:41`；`WebLayout.vue:303`；menu-audit §1.1 列 21 Tab 含 `about` |
| 7 | `/market`（:29） | `/market`（:42） | 已对齐 | `router.js:42` |
| 8 | `/agent`（:30） | `/agent`（:44） | 已对齐 | `router.js:44` |
| 9 | `/research`（:31） | `/research`（:45） | 已对齐 | `router.js:45` |
| 10 | `/cron-tasks`（:32） | `/cron-tasks`（:46） | 已对齐 | `router.js:46` |
| 11 | `/mcp-servers`（:33） | `/mcp-servers`（:47） | 已对齐 | `router.js:47` |
| 12 | `/kline-analysis`（:34） | `/kline-analysis`（:48） | 已对齐 | `router.js:48` |
| 13 | `/contracts`（:35） | `/contracts`（:43） | 已对齐 | `router.js:43` |
| 14 | `/ai-configs`（:36） | `/ai-config-manager`（:51），同为 `ai-config-manager.vue` 组件 | 等价实现 | `router.js:18,51`；012 §2.1 |
| 15 | `/user-profile`（:37） | `/user-profile`（:55） | 已对齐 | `router.js:55` |
| 16 | `/daily-review`（:38） | `/daily-review`（:59） | 已对齐 | `router.js:59` |
| 17 | `/morning-strategy`（:39） | `/morning-strategy`（:60） | 已对齐 | `router.js:60` |
| 18 | `/prompt-backtest`（:40） | `/prompt-backtest`（:61） | 已对齐 | `router.js:61` |
| 19 | `/recommend-backtest-stats`（:41） | `/backtest-stats`（:62），同为 `RecommendBacktestStats.vue` 组件 | 等价实现 | `router.js:30,62`；012 §2.1 |
| — | 上游无 | Web 独享 10 条：`/login`（:34）`/register`（:35）`/user-management`（:49）`/daily-operation-plans`（:50）`/skills-plaza`（:52）`/futures-position`（:53）`/knowledge-base`（:54）`/policy-news`（:56）`/lhb-hot-money`（:57）`/hot-money-seats`（:58） | 刻意不适用（Web JWT 认证 + 页签拆页） | `router.js:34-58`；012 §2.1 |
| — | 上游无 | JWT 守卫 + `isTokenExpired`（`router.js:77-156`） | 刻意不适用（Web 独享） | `router.js:77-156`；012 §2.1 |

**判定**：19 条上游路由 100% 有映射，**本轮零新增路由、零未同步路由**。

---

## ③ 逐菜单 / 入口表

- 上游菜单：`git show origin/dev:frontend/src/App.vue | grep -nE "label:|key:|children:"` → `menuOptions` 定义于 `:206`，一级含 `home(:222)` / `stock(:244,children:246)` / `market(:287,children:289)` / `klineAnalysis(:676)` / `contracts(:692)` / `fund(:713,children:715)` / `reviewStrategy(:765,children:767)` / `agent(:859)` / `research(:883,children:885)` / `settings` / `about` / 桌面系统项 3。**`git diff --stat 4dcfd76 dbdf8e7 -- frontend/src/App.vue` 为空 → 本轮上游零菜单改动**。
- Web 菜单：`WebLayout.vue:284-304` 的 `mainTabs` 共 21 项，带 `group` 分组（行情交易/计划复盘/智能工具/研究分析/系统）；`ROUTE_TAB_MAP` 高亮映射见 `WebLayout.vue:320-357` 一带（menu-audit §1.2）。

| 上游菜单组 | Web 落地 | 判定 | 证据 |
|---|---|---|---|
| 首页（1） | `WebLayout.vue:284` `home` | 已对齐 | `WebLayout.vue:284` |
| 股票自选 + 动态分组 | `WebLayout.vue:285` `stock` | 已对齐 | `WebLayout.vue:285` |
| 市场行情（17 子项） | `WebLayout.vue:286` `market` + `market.vue` 内部页签 | 已对齐 | 012 §2.2；`market.vue:920` 已挂 `BitgetFuturesList`（012 B3 闭环） |
| K线分析（VIP2 入口） | `WebLayout.vue:287` `klineAnalysis` | 已对齐 | `WebLayout.vue:287` |
| 合约行情 | `WebLayout.vue:288` `contracts`（`contractsOnly` + `enableContracts` 门控 `:315`） | 已对齐 | `WebLayout.vue:288,315`；`settings.vue:954-955` 开关（012 B3 闭环） |
| 基金自选（2） | `WebLayout.vue:290` `fund` | 已对齐 | `WebLayout.vue:290` |
| 复盘策略（4） | `WebLayout.vue:289,298-301`（计划 / 复盘 / 晨报 / 回测 / 回测统计 独立 Tab） | 等价实现 | `WebLayout.vue:289,298-301`；012 §2.2 |
| AI 智能体（1） | `WebLayout.vue:291` `agent` | 已对齐 | `WebLayout.vue:291` |
| 研究中心（15 → 13 有效页签） | `WebLayout.vue:292` `research` + `:293` 知识库 / `:294` 画像 升为一级 Tab | 等价实现 | 012 §2.2；menu-audit §1.3(3) |
| 设置（3） | `WebLayout.vue:302` `settings` + `:294` 画像 + `settings.vue` 内联 AI 配置 | 等价实现 | `WebLayout.vue:302`；012 §2.2 |
| **关于（1）** | `WebLayout.vue:303` `about`「关于」 | **已对齐（012 ❌未同步欠账已闭环）** | `WebLayout.vue:303`；012 §2.2 记为 ❌，menu-audit §1.1 已列 21 Tab 含 `about` |
| 桌面系统项 3（全屏/隐藏托盘/退出） | 无 | 刻意不适用（Web 无窗口概念） | 012 §2.2 |
| 全局悬浮组件 | `App.vue:1236` `FloatingAiAssistant` / `:1237` `FloatingAgentAssistant`（`n-watermark` 内，两模式均渲染）；`WebLayout.vue:83` `<SignalMonitorPanel />`、`:126` import | 已对齐 | `App.vue:1236-1237`；`WebLayout.vue:83,126`；012 §2.2 |
| **本轮新入口：`massScan`「MASS预警扫描」页签** | **无**（Web `SignalMonitorPanel.vue:652-657` 仅 4 页签） | **❌ 未同步（组件内页签，非顶部菜单）** | 上游 `SignalMonitorPanel.vue:693`；本地 `SignalMonitorPanel.vue:652-657` |
| **本轮新入口：`massBacktest`「MASS策略回测」** | 无 | **上游自身未开放**（页签被注释隐藏），见 §8 | 上游 `SignalMonitorPanel.vue:694` 注释：`<!-- 隐藏 MASS 策略回测入口（组件保留，需要时恢复此行即可）... -->` |

**判定**：顶部菜单维度本轮零增量、零缺口；唯一新增的用户入口是 `SignalMonitorPanel` 内部的 `massScan` 页签，Web 侧缺失。

---

## ④ 逐组件挂载表（本轮 10 个前端文件 + 新增组件挂载链）

上游挂载点由 `git grep -n -E "MassBacktestPanel|MassZoneScanPanel|useEdgeTriggerDrag" origin/dev -- frontend/src` 得到（6 处引用）。

| 上游组件/文件 | 上游被谁挂载（父组件 / tab / 菜单） | Web 侧对应文件 | 判定 | 证据 |
|---|---|---|---|---|
| `MassZoneScanPanel.vue`（A，619 行） | `SignalMonitorPanel.vue:19` import → `:701` `<MassZoneScanPanel v-else-if="activeTab === 'massScan'" />`；页签 `:693` `<NTabPane name="massScan" tab="MASS预警扫描" />`（可见） | **缺失** | ❌ 未同步（整块移植） | 上游 `:19,693,701`；本地文件 `wc -l` 探测【缺失】 |
| `MassBacktestPanel.vue`（A，619 行） | `SignalMonitorPanel.vue:20` import → `:702` `<MassBacktestPanel v-else-if="activeTab === 'massBacktest'" />`；但页签 `:694` 被注释隐藏 | **缺失** | ❌ 未同步 / 上游自身入口未开放，见 §8 | 上游 `:20,694,702` |
| `useEdgeTriggerDrag.ts`（A，179 行） | ① `FloatingAgentAssistant.vue:529` import、`:1628` `useEdgeTriggerDrag({storageKey:'go-stock.trigger.ai',...})`（AI 助手触发条拖拽吸附）；② `SignalMonitorPanel.vue:21` import、`:261` `useEdgeTriggerDrag({storageKey:'go-stock.trigger.signal',defaultTopOffset:130})`（信号监控触发条拖拽吸附） | **缺失** | ❌ 未同步（增量叠加，可独立移植） | `git grep` 上游 6 处引用；本地【缺失】 |
| `SignalMonitorPanel.vue`（M，上游 1451 行 / 本地 1371 行） | 全局悬浮面板（上游 `App.vue` 挂载；Web `WebLayout.vue:83`） | 存在，与 `4dcfd76` 上游**字节级一致**（`git diff --stat 4dcfd76 HEAD -- 该文件` = 空） | ❌ 简单缺失（上游本轮 +90/-10 未同步） | 双向 numstat：`4dc..HEAD = 0/0`、`4dc..up = 90/10`；本地 `:652-657` 4 页签，上游 `:686-694` 6 页签（含 1 注释） |
| `FloatingAgentAssistant.vue`（M，上游 2890 / 本地 2825 行） | 全局悬浮 AI 助手（`App.vue:1237`） | 存在，Web 自研改动 `4dc..HEAD = 25/19` | ⚠️ 两代分叉（见 §5） | numstat 表；上游 `:529,:1628` 拖拽接入 |
| `MarketSignalScanPanel.vue`（M，上游 489 / 本地 574 行） | `SignalMonitorPanel.vue:700`（`activeTab==='marketScan'`）；Web `:663` | 存在，Web 自研 **016 方案 C 回放 + 016b 轮询兜底**（`4dc..HEAD = 151/12`） | ⚠️ 两代分叉（禁止整取上游） | 本地 `:16` import `GetMarketSignalScanHits`、`:61` `hitsTruncated`、`:193/:221` 回放、`:387` 截断提示；上游 `3aa0c20` 新增 `boards` + `exportExcel` |
| `MassBacktestPanel` / `MassZoneScanPanel` 依赖的 API | `../../wailsjs/go/main/App`：`StartMassZoneScan`/`StopMassZoneScan`/`GetMassZoneScanStatus`/`StartMassBacktest`/`StopMassBacktest`/`GetMassBacktestStatus`；事件 `EventsOn('massZoneScanProgress'|'massZoneScanHit'|...)` | `services/wails-bridge.js` 仅 `:3673-3704` 有 010/016 的 `StartMarketSignalScan`/`StopMarketSignalScan`/`GetMarketSignalScanStatus`/`GetMarketSignalScanHits`，**零 MASS 导出** | ❌ 未同步（需补 6 bridge 导出 + 后端三层 + SSE 通道） | 上游 `MassZoneScanPanel.vue:18-19,123-139,152-161`、`MassBacktestPanel.vue:19-20,135-148,174`；`3aa0c20` `app.go` `+func` 6 个；本地全仓 `*.go` Grep MASS 关键字 0 命中 |
| `StockLightweightKlineChart.vue`（M，上游 7031 / 本地 5383 行） | `SignalMonitorPanel.vue:17`（上游）/ 本地同 | 存在，Web 大幅精简（`4dc..HEAD = 508/2030`） | ⚠️ 两代分叉（见 §5、§6-9） | 本地 `:390` `hasMoreOlder`、`:3516/:3774` `formatEastMoneyEndFromOldest`、`:4912` 提示「按住拖动查看左侧历史时会自动加载更早 K 线」 |
| `aiRecommendStocksList.vue`（M，上游 1430 / 本地 1306 行） | 研究/推荐页面内部页签 | 存在，`4dc..HEAD = 5/2`（近似一致） | ❌ 上游新增功能点未同步（增量叠加，见 §6-7） | 本地 `:755-943` 有 `scanSignals` 但无 8 轮快照/轮次回看 |
| `kline-analysis.vue`（M，上游 699 / 本地 636 行） | `/kline-analysis` 路由页 | 存在，Web 独立实现（`4dc..HEAD = 152/202`） | ⚠️ 两代分叉（等价实现，见 §5） | 本地 `:90` `recentStocks`、`:236/:242` `scopedKey('kline-recent-stocks')` |
| `kline/time.ts`（M，上游 178 / 本地 152 行） | 被 `StockLightweightKlineChart.vue:30-34` import | 存在，与 `4dcfd76` 上游**字节级一致**（`4dc..HEAD = 0/0`） | ❌ 简单缺失（上游 +26 未同步），且 Web 侧存在调用断链，见 §6-9 | 上游 `dbdf8e7` 新增 `formatYmdCompactShanghai`/`formatYmdHmsCompactShanghai`；本地 `kline/time.ts` 全文 152 行无此二函数 |
| `app.go` 新增 6 方法 / `wailsjs` 生成物 | 桌面 Wails 绑定 | Web 用 `utils/wails-bridge.js:1` `export * from '../services/wails-bridge.js'`（Vite alias 转发的桥） | 单独归类，禁止改动生成物，见 §8 | `git diff 4dcfd76 dbdf8e7 -- frontend/wailsjs/go/main/App.js` 新增 6 导出；`App.d.ts` 6 声明；`models.ts` 4 类型 |

### 4.1 新增组件挂载条件判定（任务方法 4）

| 条件 | 结论 | 证据 |
|---|---|---|
| Web 侧父组件是否存在 | **是**。`SignalMonitorPanel.vue` 挂在 `WebLayout.vue:83`（`:126` import），Web 模式实际渲染；`FloatingAgentAssistant` 挂在 `App.vue:1237`，两模式均渲染 | `WebLayout.vue:83,126`；`App.vue:1236-1237` |
| 父组件是否具备 `NTabs`/`NTabPane`/`activeTab` 页签机制 | **是（结构具备）**。本地 `SignalMonitorPanel.vue:34` `activeTab`、`:652` `<NTabs>`、`:653-657` 4 个 `<NTabPane>`、`:663` `<MarketSignalScanPanel v-if="activeTab === 'marketScan'" />` | `SignalMonitorPanel.vue:34,652-657,663` |
| 父组件是否具备拖拽触发条结构 | **是（结构具备）**。本地 `SignalMonitorPanel.vue:640` 有 `NButton`/触发条区域；`FloatingAgentAssistant.vue` 有 `edge-trigger` CSS 类 | `SignalMonitorPanel.vue:640`；上游 `3aa0c20` diff 显示两组件均已有 `.edge-trigger`，只是新增 class/style/pointerdown |
| Web 侧是否具备功能可达条件 | **否（功能不具备）**：缺 3 个子组件文件、缺 6 个 bridge 导出、缺后端 `StartMass*` 等 6 方法/handler/路由/底层 `mass_backtest.go`+`mass_zone_scanner.go`、缺 `massZoneScanProgress`/`massZoneScanHit` 等 Wails 事件在 Web 端的 SSE 等价通道 | 本地 `frontend/src` 与全仓 `*.go` Grep `MassZoneScan\|MassBacktest\|StartMass\|GetMass` 均 0 命中；`services/wails-bridge.js:3673-3704` 仅 010/016 扫描导出 |

**结论**：新组件在 Web 端**结构上可挂载（增量叠加页签即可）**，但**功能上完全不具备条件**，需整块移植「前端 3 文件 + bridge 6 导出 + 后端三层 + SSE 事件通道」。

---

## ⑤ 两代分叉清单（7 个重点文件）

判定方法：`git diff --numstat c26304f HEAD -- <file>` 与 `git diff --numstat c26304f origin/dev -- <file>` 并列（技术分叉点双向），再用 `git diff --numstat 4dcfd76 HEAD -- <file>`（Web 相对 012 同步点的自研改动）与 `git diff --numstat 4dcfd76 origin/dev -- <file>`（上游本轮改动）交叉校验。格式 `+行/-行`。

| 文件 | `c26304f..HEAD`（Web） | `c26304f..origin/dev`（上游） | `4dc..HEAD`（Web 自研） | `4dc..up`（上游本轮） | 判定 | 建议 |
|---|---|---|---|---|---|---|
| `FloatingAgentAssistant.vue` | 992/1176 | 1028/1147 | **25/19** | 74/3 | **两代分叉**（Web 小幅自研 + 上游新增拖拽） | **增量叠加**：仅移植 `useEdgeTriggerDrag.ts` + 上游 `3aa0c20` 对该组件的 class/style/pointerdown 改动（约 74 行），保留 Web 25/19 自研；禁止整块覆盖 |
| `MarketSignalScanPanel.vue` | 574/0 | 489/0 | **151/12** | 57/3 | **两代分叉**（最典型） | **增量叠加**：只取上游 `boards` 板块细分 + `exportExcel`（`ExportTableToXLSX`）两段；**禁止整取上游**（会丢 Web 016 方案 C 命中回放 `GetMarketSignalScanHits`、幂等 `mergeHits`、016b `pollStatus` 轮询兜底、`hitsTruncated` 截断提示） |
| `SignalMonitorPanel.vue` | 551/212 | 633/214 | **0/0** | 90/10 | **简单缺失**（Web 与 `4dcfd76` 字节级一致，未自研） | **整块移植/增量叠加均可**：由于 Web 零自研，可直接对齐上游本轮 diff（+90/-10）；但需连同 3 个新组件 + 6 bridge + 后端一起，否则页签点击空白 |
| `StockLightweightKlineChart.vue` | 636/1928 | 545/189 | **508/2030** | 177/51 | **两代分叉（最严重）**：Web 主动精简 2030 行并自研 508 行 | **刻意不适用整块移植 + 定向增量叠加**：① Web 已有 `hasMoreOlder`/`formatEastMoneyEndFromOldest` 加载更早历史，禁止整取上游（会丢 Web `DRAWING_TOOLS`、`volumeProfile`/`wave`/`massZone` 3 原语与精简后指标）；② 仅需补 `kline/time.ts` 的 2 个函数（+26 行）并修 Web 组件 import 断链（见 §6-9）；③ 上游新增 `QUICK_INDEXES`/`effectiveCode` 快捷指数体系需单独评估叠加 |
| `aiRecommendStocksList.vue` | 388/27 | 512/27 | **5/2** | 161/34 | **近似一致 + 上游新增**（Web 仅 5/2 偏离，非实质分叉） | **增量叠加**：移植上游 fd4db49 的 8 轮快照/历史轮次回看；注意 Web 用 `sk()`/`scopedKey()` 命名空间隔离（`aiRecommendStocksList.vue:787,796`），localStorage key 需适配，不可直接套用上游裸 key |
| `kline-analysis.vue` | 374/17 | 476/56 | **152/202** | 15/2 | **两代分叉（等价实现，012 已确认）** | **刻意不适用整块移植**：Web 独立实现拼音首字母搜索/繁简转换/最近搜索（012 §2.4）。上游新增「默认标的还原最近访问第一条」Web 已有等价 `recentStocks`（`:90`）+ `scopedKey('kline-recent-stocks')`（`:236,:242`），仅默认选中逻辑（`:85` 恒上证指数）不同 → 可选增量叠加 |
| `kline/time.ts` | 0/0 | 26/0 | **0/0** | 26/0 | **简单缺失**（Web 与 `4dcfd76` 完全一致） | **增量叠加（优先）**：这是纯新增工具函数、无分叉，直接移植 +26 行即可，且能同时修复 Web 侧现存断链（见 §6-9） |

### 5.1 Web 侧 `StockLightweightKlineChart.vue` 现存断链（本轮审计新发现，只记录不修改）

- Web 组件 `:3516` 定义 `formatEastMoneyEndFromOldest()`，`:3774` 在加载更早历史逻辑中调用它；
- 该函数 `:3524` 调用 `formatYmdCompactShanghai(noon - 86400000)`、`:3529` 调用 `formatYmdHmsCompactShanghai((sec - back) * 1000)`；
- 但 `StockLightweightKlineChart.vue:30-34` 的 `from './kline/time'` import 列表**不含**这两个函数，且本地 `kline/time.ts`（152 行，= `4dcfd76` 版）**未定义**它们；全仓 `frontend/src` Grep `formatYmdCompactShanghai|formatYmdHmsCompactShanghai` 仅命中上述 2 处调用、0 处定义/import。
- 即 Web 侧"加载更早历史"交互在日K/分钟K 分支存在未定义函数引用。**上游 `dbdf8e7` 恰好把这两个函数补进 `kline/time.ts`（+26 行）并在组件 import 中补上**（`git show dbdf8e7 -- ... | grep '^+  formatYmd'`）。故本项建议为「增量叠加 +26 行并修 Web import」，一次动作同时闭环上游同步与 Web 既有断链。

---

## ⑥ 本轮 5 提交新增前端功能点逐项判定

| 提交 | # | 功能点 | 上游证据 | Web 侧证据 | 判定 |
|---|---|---|---|---|---|
| `3aa0c20` | 1 | **MASS 区间扫描面板**（`MassZoneScanPanel.vue` 619 行）+ `massScan` 可见页签 | `SignalMonitorPanel.vue:19,693,701`；组件 `:18-19` 依赖 `StartMassZoneScan`/`StopMassZoneScan`/`GetMassZoneScanStatus` + `EventsOn('massZoneScanProgress'|'massZoneScanHit')`；请求含 `boards`/`klt`/`trendChecks`/`minZoneBars`/`maxZoneBars` | 组件缺失；`SignalMonitorPanel.vue:652-657` 无 `massScan` 页签；`services/wails-bridge.js` 零 MASS 导出；全仓 `*.go` 零 MASS | **❌ 未同步（整块移植）** |
| `3aa0c20` | 2 | **MASS 策略回测面板**（`MassBacktestPanel.vue` 619 行） | `SignalMonitorPanel.vue:20,702`；但 `:694` 页签被注释隐藏「隐藏 MASS 策略回测入口（组件保留，需要时恢复此行即可）」；请求含 `lookbackBars`/`sampleLimit`/`boards` | 组件缺失 | **❌ 未同步；且上游自身入口未开放（见 §8）** |
| `3aa0c20` | 3 | **边缘触发条拖拽吸附**（`useEdgeTriggerDrag.ts` 179 行）：拖离边缘变悬浮圆球、松手吸附左/右、位置持久化、拖动后抑制 click | `FloatingAgentAssistant.vue:529,1628`（key `go-stock.trigger.ai`）；`SignalMonitorPanel.vue:21,261`（key `go-stock.trigger.signal`, `defaultTopOffset:130`）；`3aa0c20` 两组件 diff 新增 `.edge-trigger-floating`/`.edge-trigger-dragging`/`.edge-trigger-dock-left` CSS 与 `onTriggerClick` | 文件缺失；两父组件存在但无 `@pointerdown`/`triggerStyle`/`triggerMoved` | **❌ 未同步（增量叠加，可独立移植，无后端依赖）** |
| `3aa0c20` | 4 | **SignalMonitorPanel `isScanTab` 体系**（把 massScan/massBacktest 纳入"无监控实例"页签组，联动 watch/关闭刷新/「立即扫描」按钮显隐） | 上游 `:39` `isScanTab`、`:372` `watch(activeTab)`、`:580`/`:640` 等处 `!isScanTab` 替换原 `!== 'marketScan'` | 本地 `:38` 仅 `isOkxTab`、`:344-346`、`:552`、`:640` 仍是 `activeTab !== 'marketScan'` 旧逻辑 | **❌ 未同步（随 #1/#2 增量叠加）** |
| `3aa0c20` | 5 | **全市场扫描板块细分 `boards`**（主板/创业板/科创板/北交所，空=全部） | `MarketSignalScanPanel.vue` 新增 `boards`/`boardOptions`、`:NSelect multiple`、请求 `boards: boards.value`；后端 `backend/data/market_signal_scanner.go` +16（新增 `Boards` 字段 + `boardOf` 过滤 + 剔除基金/ETF/债券 `isAShareStock`） | 本地 `MarketSignalScanPanel.vue:346` 有"周期"选择但 Grep `boards` 0 命中；后端全仓 `*.go` 零 `Boards` | **❌ 未同步（增量叠加到 Web 016 版）** |
| `3aa0c20` | 6 | **全市场扫描命中导出 Excel**（`ExportTableToXLSX`） | `MarketSignalScanPanel.vue` 新增 `import ExportTableToXLSX`、`exportExcel()`、`<NButton>导出Excel` | 本地 `services/wails-bridge.js:2359-2363` **已有** `ExportTableToXLSX` 导出（且被 `allStockList.vue:343`、`SelectStock.vue:272` 使用）；仅 `MarketSignalScanPanel.vue:16` import 列表与 `exportExcel()` UI/按钮缺失 | **⚠️ 部分未同步（底层已具备，增量叠加 UI 即可，无后端依赖）** |
| `3aa0c20` | 7 | **后端 6 个 App 方法 + 4 类型 + Wails 事件通道** | `3aa0c20` `app.go` `+func`：`StartMassZoneScan`/`StopMassZoneScan`/`GetMassZoneScanStatus`/`StartMassBacktest`/`StopMassBacktest`/`GetMassBacktestStatus`；`runtime.EventsEmit("massZoneScanProgress"|"massZoneScanHit"|...)`；`backend/data/mass_backtest.go`(632) / `mass_zone_scanner.go`(491) 新增 | 全仓 `*.go` Grep `MassZoneScan\|MassBacktest\|StartMass\|GetMass` **0 命中**；`services/wails-bridge.js:3673-3704` 仅 010/016 四个扫描导出 | **❌ 未同步（后端三层 + SSE 等价通道，前端可达性的前置）** |
| `3aa0c20` | 8 | `frontend/wailsjs/` 生成物 +12/+24/+96（6 导出 / 6 声明 / `MassBacktestProgress`·`MassBacktestRequest`·`MassZoneScanProgress`·`MassZoneScanRequest` 4 类型） | `git diff 4dcfd76 dbdf8e7 -- frontend/wailsjs/go/main/App.js\|App.d.ts\|models.ts` | Web 侧 `utils/wails-bridge.js:1` re-export `services/wails-bridge.js`；`git diff --stat 4dcfd76 HEAD -- frontend/wailsjs` = `App.d.ts -114 / App.js -228`（历史分叉，Web 刻意未跟进生成物） | **刻意不适用（生成物禁止改动，见 §8）**；但 6 方法需在 `services/wails-bridge.js` 补导出 |
| `fdef448` | 9 | Agent 流式输出路由 + DeepAgents 自动升级规则 | `git show --stat fdef448 -- frontend` = 空；改动全在 `backend/agent/agent_api.go`(+244) 等 | 前端零改动 | **前端无同步项**（后端能力差异不在本报告 A 范围） |
| `3bcf7bb` | 10 | 2026.11 新功能说明文档 + README 更新日志 | `git show --stat 3bcf7bb -- frontend` = 空 | 前端零改动 | **前端无同步项**（纯文档） |
| `fd4db49` | 11 | **买卖点信号 8 轮快照缓存 + 历史轮次回看**（`aiRecommendStocksList.vue` +161/-34）：`SIGNAL_CACHE_KEY`/`SIGNAL_CACHE_MAX_SCANS=8`、`signalSnapshotsRef`/`signalViewIndexRef`、`viewSignalSnapshot`/`persistSignalCache`/`loadSignalCache`/`clearSignalCache`、轮次下拉、定时扫描不打断回看 | `git show fd4db49 -- .../aiRecommendStocksList.vue` 新增行；`signalPaneHeight` 表格高度自适应 `updateSignalPaneHeight()` | 本地 `:755-943` 有 `scanSignals`/`signalRowsRef`/`signalKltRef`/定时扫描（`SIGNAL_AUTO_KEY` 经 `sk()` 命名空间 `:787,:796`），但 Grep `signalSnapshot\|轮次\|scan-cache\|SIGNAL_CACHE` **0 命中** | **❌ 未同步（增量叠加）**。注：Web `016` 的「全市场扫描结果进程内回放」（`services/wails-bridge.js:3698` `GetMarketSignalScanHits`，服务端单轮环形缓冲）是**另一组件 `MarketSignalScanPanel`** 的能力，与本项「客户端 8 轮历史轮次回看」不构成等价 |
| `fd4db49` | 12 | K 线图标题行价格/涨跌幅**跟随十字线**（`hoverRawRow ?? defaultLatestRawRow`） | `git show fd4db49 -- .../StockLightweightKlineChart.vue`：`hoverRawRow.value ?? defaultLatestRawRow.value` | 本地 `StockLightweightKlineChart.vue:2486,4097` 已有 `hoverRawRow.value ?? defaultLatestRawRow.value`；`:2493` `showLatestTag` | **✅ Web 已等价实现（无需同步）** |
| `dbdf8e7` | 13 | **K 线历史分页边界修复 + 2 个上海时区时间函数**（`kline/time.ts` +26：`formatYmdCompactShanghai` / `formatYmdHmsCompactShanghai`） | `git show dbdf8e7 -- .../kline/time.ts`；`StockLightweightKlineChart.vue` diff `+ formatYmdCompactShanghai, formatYmdHmsCompactShanghai` import | 本地 `kline/time.ts` 152 行无此二函数（`4dc..HEAD = 0/0`）；但 Web 组件 `:3524/:3529` 已调用且 `:30-34` 未 import（§5.1 断链） | **❌ 未同步（增量叠加，优先修 Web 断链）** |
| `dbdf8e7` | 14 | **K 线图快捷指数 + `effectiveCode` 体系**（`QUICK_INDEXES`/`quickIndexCode`/`onQuickIndexSelect`/`toEastMoneyCode`/`resolveFirstFollowedStock`，把 `props.code` 全面改为 `effectiveCode()`） | `git show dbdf8e7 -- .../StockLightweightKlineChart.vue` 新增行 | 本地 Grep `QUICK_INDEXES\|quickIndex\|effectiveCode` **0 命中** | **❌ 未同步（两代分叉，需评估后增量叠加，勿整取组件）** |
| `dbdf8e7` | 15 | **`kline-analysis.vue` 默认标的还原「最近访问」第一条**（`localStorage 'kline-recent-stocks'` → `toEastMoneyCode(first.code)`，回退上证指数） | `git show dbdf8e7 -- .../kline-analysis.vue` 新增 `defaultSelection` IIFE | 本地 `:90` `recentStocks`、`:236/:242` `scopedKey('kline-recent-stocks')`、`:472-475` 最近股票标签；默认 `:85` `selectedName = '上证指数'` | **⚠️ 等价实现（Web 已有最近访问列表），仅默认选中逻辑差异 → 可选增量叠加** |
| `dbdf8e7` | 16 | 「加载更早历史」交互优化 + `hasMoreOlder` 状态位置调整 | `git show dbdf8e7 -- .../StockLightweightKlineChart.vue` 中 `hasMoreOlder.value = true` / `lastOlderHistoryEndTried` 迁移 | 本地 `:390` `hasMoreOlder`、`:3718-3827` 加载逻辑、`:4912`「按住拖动查看左侧历史时会自动加载更早 K 线」 | **✅ Web 已等价实现（两代分叉），仅缺 #13 的 2 个函数** |

**本轮功能点汇总（16 项）**：❌ 未同步 9 项（#1–#5、#7、#11、#13、#14）、⚠️ 部分未同步 / 等价可选叠加 3 项（#6 底层已具备只缺 UI、#15、#16）、✅ Web 已等价实现 1 项（#12）、刻意不适用 1 项（#8）、前端零改动 2 项（#9、#10）。

---

## ⑦ 历史欠账复核（是否仍未闭环）

### 7.1 012 批次 §7.1「本批修复」10 项 → **6 项已闭环**（前端可验证部分）

| 欠账 | 012 状态 | 本轮复核 | 判定 | 证据 |
|---|---|---|---|---|
| `/about` 一级菜单入口 | ❌ 未同步（§2.2、§7.1-8） | `WebLayout.vue:303` `{ key:'about', label:'关于', route:{name:'about'} }` | **已闭环** | `WebLayout.vue:303`；menu-audit §1.1 21 Tab 含 `about` |
| 美股合约页签 → `BitgetFuturesList` 挂载（零引用） | ❌ 未同步（§2.3、§7.1-5） | `market.vue:50` import、`:920` `<BitgetFuturesList :dark-theme="darkTheme"/>` | **已闭环** | `market.vue:50,920` |
| Polymarket 决议 5 档数据 | ❌ 未同步（§2.4、§7.1-6） | `market.vue:76-111` 5 个美联储 10 月决议档（降息50+/降息25/维持/加息25/加息50+）+ `:112-118` NVIDIA 1 档 | **已闭环** | `market.vue:77-111` |
| `enableContracts` 设置开关 | ❌ 未同步（断链，§2.4、§7.1-7） | `settings.vue:954-955` `<n-form-item label="合约行情：">` + `<n-switch v-model:value="formValue.enableContracts"/>`；`:162,441,615,786` 全链路 | **已闭环** | `settings.vue:954-955` |
| 政策新闻 5min 定时入库 + 默认 CronTask 幂等 seed | ❌ P0（§4.3、§7.1-9/10） | `git log --oneline` 有 `ff9f296 feat(web): 012 批次 B4 — 政策新闻 5min 定时入库 + 新库默认 CronTask 幂等种子`；`d0fee3d fix(cron): 补齐 每日复盘/盘前策略/推荐回测 三类定时任务执行器` | **已闭环（提交级证据）** | `git log --oneline HEAD` 中 `ff9f296`/`d0fee3d` |
| 012b `AnalyzeMartket.vue` 两代分叉（方案 A 增量叠加） | ✅ 已闭环（§7.3） | `MarketOverview.vue` 存在并挂在 `AnalyzeMartket.vue:1959`、`:2087`；`market.vue:581` 与 `Home.vue:75` 挂 `AnalyzeMartket` | **仍闭环** | `AnalyzeMartket.vue:19,1959,2087`；`Home.vue:7,75`；`market.vue:581` |
| 9 个 bridge 断链 / 2 个悬空路由 / 5 个假 stub | 012 B2 计划修 | 本轮未逐一复验（非本次前端页面/路由/菜单审计范围） | 未复核 | 012 §3.2/§3.3/§3.6 |

### 7.2 012 §6 / §7.3「登记 013 / 014」→ **仍未闭环**

| 欠账 | 现状 | 判定 | 证据 |
|---|---|---|---|
| **K 线图 5 个绘图原语**（Measure / TDSequential / Divergence / BuySell / TemaTurn） | Web `StockLightweightKlineChart.vue` 仅 `createVolumeProfilePrimitive`(:1625) / `createWavePrimitive`(:27 import) / `createMassZonePrimitive`(:1657) 共 3 个；上游 8 个 | **0/5 已修，仍成立** | 本地 `:26-28,1625,1657`；012 §6 |
| **K 线图 11 个指标开关** | `grep -cE "const show[A-Z]"` = **Web 52 / 上游 4dcfd76 63 / 上游 dbdf8e7 63**（差 11，且上游本轮未改该数量） | **仍成立** | `git show 4dcfd76:.../StockLightweightKlineChart.vue \| grep -cE "const show[A-Z]"` = 63；`git show origin/dev:...` = 63；本地 = 52 |
| 011 指标侧边栏按钮重排 / `overlay` 体系 | 与 5 原语同根因（012 §6 记「仍成立」） | **仍成立** | 012 §6；本轮上游未改该块 |
| `stock.vue` 约 1100 行（成交明细 / TDX 分时 / 概念管理 / 自动刷新） | 本轮上游未改 `stock.vue`（不在 `4dcfd76..dbdf8e7` 改动全集）；Web 侧仍为精简版（全量 name-status 中 `stock.vue` = M） | **仍成立（014 登记）** | `git diff --name-only 4dcfd76 dbdf8e7 -- frontend` 无 `stock.vue`；012 §7.3 |
| `settings.vue` 飞书应用机器人整块 | 本轮上游未改 `settings.vue`；Web 侧仍缺（012 §2.4） | **仍成立（014 登记）** | `git diff --name-only 4dcfd76 dbdf8e7 -- frontend` 无 `settings.vue`；012 §2.4/§7.3 |
| `ai-config-manager.vue` 自定义 Header / CodeBuddy 预置 / 模型类型 | 本轮上游未改该文件；Web 侧仍缺（012 §2.4） | **仍成立（014 登记）** | 同上；012 §2.4/§7.3 |
| 历史数据清理定时 + 监控类 4 项 | 后端/调度类，不在本报告 A 范围 | **未复核（沿用 012 §7.3 状态）** | 012 §7.3 |
| **快讯数据链路 3 项**（60s 抓取节流 / TradingView 外媒后台采集 / 三事件 SSE 广播） | 012b §7.3 记「⏳ 仍未闭环，方案 A 不含，转 013 批次」；本轮 5 提交前端均未涉及 `AnalyzeMartket.vue`/`web_handler.go`/`scheduler.go` | **未复核（沿用 012b 登记状态，本轮无变化）** | 012 §7.3 末行；`git diff --name-status 4dcfd76 dbdf8e7 -- frontend` 无相关文件 |
| 009/010 D 类跳过（桌面根包、`wailsjs` 生成物、`App.vue` 桌面菜单 / RestartApp / `isCustomBuild`） | 本轮上游 `App.vue` 零改动；`wailsjs` 生成物仍标 `DO NOT EDIT` 语义 | **仍适用** | `git diff --stat 4dcfd76 dbdf8e7 -- frontend/src/App.vue` = 空；012 §6/§7.4 |
| Web/桌面 cron 双注册（概念资金流向事故） | 012 §6 记「已修，但每批需复核」 | **本轮未复验（前端审计范围外）** | 012 §6 |

### 7.3 menu-audit 2026-11-05 已知隐患

| 隐患 | 复核 | 判定 |
|---|---|---|
| `mainTabs` 无重复 key/route、映射无悬空 | `WebLayout.vue:284-304` 21 项 key 唯一；`router.js:34-62` 一一对应 | **结构干净，仍成立** |
| `activeMainTab` 混入桌面子菜单 key 死分支（menu-audit §1.3-1） | 本轮 Web 侧 `WebLayout.vue` 未被上游改动，本地亦无新提交触及该逻辑（`git log --oneline HEAD -- frontend/src/components/layout/WebLayout.vue` 最近为 014 前） | **沿用登记，未复核** |
| `skillsPlaza` 无顶部 Tab、研究子类无独立入口 | `WebLayout.vue:284-304` 无 `skillsPlaza`；`router.js:52` 有路由 | **仍成立（覆盖缺口，非 bug）** |

---

## ⑧ 刻意不适用清单

严格沿用 012 §7.4，并按本轮新增事实补充。**以下不计入"未同步"缺口**。

### 8.1 `D` 行 = 本地独有 25 文件（`git diff --name-status HEAD origin/dev -- frontend/src` 的 `D` 行）

| 类别 | 文件 |
|---|---|
| Web 独有布局（6） | `components/layout/DesktopMenu.vue`、`MobileDrawerMenu.vue`、`MobileTabBar.vue`、`TelegraphMarquee.vue`、`WebAppShell.vue`、`WebLayout.vue` |
| Web 认证 / 用户（4） | `components/Login.vue`、`Register.vue`、`UserManager.vue`、`utils/auth.js` |
| Web 独享页签拆页组件（5） | `components/HotMoneySeatsPage.vue`、`MarketStatistic.vue`、`MessageMetadata.vue`、`SkillManagerPage.vue`、`skill-fs-manager.vue` |
| 012b 方案 A 产物（1） | `components/MarketOverview.vue`（Web 增量叠加，禁止回退为整取上游 `AnalyzeMartket.vue`） |
| Web 运行时 / 桥接 / 工具（9） | `composables/useResponsive.js`、`composables/useTelegraph.js`、`services/api.js`、`services/wails-bridge.js`、`utils/codeBlockEnhancer.js`、`utils/typewriterEffect.js`、`utils/wails-bridge.js`、`utils/websocket.js`、`App.vue.bak` |

> `frontend/src/utils/wails-bridge.js:1` = `export * from '../services/wails-bridge.js'`，是 Vite alias 把 `wailsjs/*` 指向 Web bridge 的转发层，非缺口。

### 8.2 `A` 行 = 上游有本地无 4 文件

| 文件 | 归类 |
|---|---|
| `MassBacktestPanel.vue`、`MassZoneScanPanel.vue`、`useEdgeTriggerDrag.ts` | **本轮真实缺口**（见 §4/§6），不在刻意不适用之列 |
| `agent-chat_bk.vue` | **刻意不适用**：012 §2.3 已确认「上游自身亦无 import 的备份文件」；且不在 `4dcfd76..dbdf8e7` 改动全集（`git diff --name-status 4dcfd76 dbdf8e7 -- frontend` 无此文件） |

### 8.3 `frontend/wailsjs/` 生成物（**禁止改动，单独归类**）

- 本轮差异：`frontend/wailsjs/go/main/App.d.ts`(M)、`App.js`(M)、`models.ts`(M)，新增 6 个 App 绑定 / 6 个声明 / 4 个类型（证据：`git diff 4dcfd76 dbdf8e7 -- frontend/wailsjs/go/main/App.js` 显示 `GetMassBacktestStatus`/`GetMassZoneScanStatus`/`StartMassBacktest`/`StartMassZoneScan`/`StopMassBacktest`/`StopMassZoneScan`）。
- 历史分叉：`git diff --stat 4dcfd76 HEAD -- frontend/wailsjs` = `App.d.ts -114 / App.js -228`（Web 侧刻意未跟进桌面生成物，012 §7.4 已登记）。
- **处置**：不改动、不移植这 3 个文件；6 个方法应在 `frontend/src/services/wails-bridge.js` 以 Web 分支（真实 HTTP）+ 桌面分支的形式补导出（三层接线模板见 012 §7.2）。

### 8.4 其它刻意不适用

| 项 | 理由 | 证据 |
|---|---|---|
| 桌面根包 15 个 go 文件 / `App.vue` 桌面菜单 / `RestartApp` / `isCustomBuild` 门控 | Web 构建范围不含；本轮上游 `App.vue` 零改动 | `git diff --stat 4dcfd76 dbdf8e7 -- frontend/src/App.vue` = 空；012 §7.4 |
| 桌面系统项 3（全屏/隐藏托盘/退出） | Web 无窗口概念 | 012 §2.2 |
| 广场账号区块（登录/注册/绑定邮箱）、赞助码 VIP（`v-if="!isWebMode"`） | Web JWT 服务端会话 / `!isWebMode` 已覆盖 | 012 §2.4/§7.4 |
| 飞书机器人启停、Skill 文件级 CRUD、`VacuumDatabase` 等 8 桌面专用方法 + 24 个未导出 Go 方法 | Wails 不生成绑定 / 桌面专用 | 012 §3.7/§7.4 |
| Web 独享 10 路由 + JWT 守卫 | 见 §2 | `router.js:34-58,77-156` |
| **`massBacktest`「MASS策略回测」入口** | **上游自身注释隐藏，用户不可达**：`<!-- 隐藏 MASS 策略回测入口（组件保留，需要时恢复此行即可）：<NTabPane name="massBacktest" tab="MASS策略回测" /> -->`；故 Web 侧"缺入口"不构成相对上游的用户可达性缺口，但 `MassBacktestPanel.vue` 组件本身仍属 §6-2 未同步 | `git show origin/dev:.../SignalMonitorPanel.vue:694` |
| `kline-analysis.vue` 整块对齐 / `StockLightweightKlineChart.vue` 整块对齐 / `MarketSignalScanPanel.vue` 整块对齐 | 两代分叉，Web 有不可丢弃的自研能力（拼音搜索 / `DRAWING_TOOLS`/3 原语 / 016 回放弃），见 §5 | §5 双向 numstat 表 |

---

## 附录：本轮使用的关键 git 命令（可复现）

```
git branch --show-current                                   # dev-web
git rev-parse HEAD                                          # 32bbfa0
git rev-parse origin/dev                                    # dbdf8e7
git merge-base HEAD origin/dev                              # c26304f
git log --oneline 4dcfd76..dbdf8e7                         # 5 提交
git diff --name-status HEAD origin/dev -- frontend/src      # A4 / D25 / M71
git diff --name-status 4dcfd76 dbdf8e7 -- frontend         # 10 src + 3 wailsjs
git diff --name-only 4dcfd76 dbdf8e7 -- frontend/src/router/router.js frontend/src/App.vue frontend/src/components/layout/WebLayout.vue   # 空
git grep -n -E "MassBacktestPanel|MassZoneScanPanel|useEdgeTriggerDrag" origin/dev -- frontend/src
git show origin/dev:frontend/src/router/router.js | grep -nE "path:|name:|component:"
git show origin/dev:frontend/src/components/SignalMonitorPanel.vue | grep -nE "NTabPane|activeTab|massScan|massBacktest"
git diff --numstat c26304f HEAD -- <file>                   # Web 侧演进
git diff --numstat c26304f origin/dev -- <file>            # 上游侧演进
git diff --numstat 4dcfd76 HEAD -- <file>                  # Web 相对 012 同步点
git diff --numstat 4dcfd76 origin/dev -- <file>            # 上游本轮
git show 3aa0c20 -- app.go | grep -E "^\+func "            # 6 个 MASS 方法
git diff 4dcfd76 dbdf8e7 -- frontend/wailsjs/go/main/App.js
git diff --stat 4dcfd76 HEAD -- frontend/wailsjs           # -339 行历史分叉
```

**只读声明**：本次审计仅执行 `git show` / `git diff` / `git grep` / `git log` / `wc -l` / `grep -c` 及 `Read` / `Grep` 工具读取，未修改任何源码文件；唯一写入为本报告文件 `audit-A-frontend.md`。
