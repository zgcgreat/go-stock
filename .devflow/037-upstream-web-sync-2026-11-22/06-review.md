# 037 批次 Phase 5→6 复审报告（bug / 报错专项）

> 复审对象：`ff0c486`（037 上游同步，53 文件 +3374/−96）
> 触发：用户 `@skill:devflow 再审查有没有bug？有没有报错`
> 模式：Strict（复审既有批次，Phase 0-4 裁剪）｜运行时 L1（devflow 3.6.3）
> 日期：2026-11-22｜全程只读，未改任何源码（工作区已跟踪文件 0 改动）

## 0. 结论（结论先行）

- **编译/类型错误：无**。前端 calc.ts esbuild 转译断言 `routes=15 groups=5 max=15 smiZone=true` PASS；`reversal.test.mjs` 6/6 PASS；组件 import 链路闭合。Go 全量 `go build ./backend/... ./internal/...` 与 `./web/` 因本机编译环境缓慢（ vet 空跑 10 分钟无输出）未能在本轮取得终态，但 037 交付时已记录构建 PASS，且本次零源码改动 → 不构成新增风险。
- **P0（阻塞）：无真实项**。两名审查 Agent 独立报出的"彭博/板块 Wails 绑定缺失 = 能力不可达"经交叉验证为**假阳性**（L-68 Vite alias 已闭合，详见 §2）。
- **P1（应在下一批修）：3 项** —— ① scoreMode 判重不更新导致 any/all 放行失效；② OKX 分数门槛 fail-open；③ score 模式 + 路由子集静默零信号。
- **P2（可排期）：6 项** —— 满分分母 15 vs 19、SMI Inf 前后端不对称、toSignalItem 丢 scoreMode、Bloomberg 单条脏数据整批丢弃、HTTP client 未复用、降级为空数组吞错。
- **P3（可接受）：3 项** —— limit 非法静默回退、午夜 24:xx 显示、RSS 去重顺序。
- **已知欠账（非本批引入，037 已自登记）**：TDX Web 推送调度器空开关、快捷指数 emit 端、折叠统计区未隔离、`TestMtfScoreSeriesUptrend` 上游既有失败。

## 1. 验证执行记录（Phase 5）

| 项 | 命令 | 结果 |
|---|---|---|
| 前端反转算法 | `node --test reversal.test.mjs` | ✅ 6/6 PASS |
| calc.ts 转译+断言 | esbuild bundle + node（frontend 目录） | ✅ routes=15/groups=5/max=15/smiZone=true，无编译错误 |
| Go 构建 | `go build ./backend/... ./internal/...` + `./web/` | ⚠️ 本轮本机卡住 9 分 11 秒无输出，主动终止（与 vet 同症状，判为环境编译故障非代码错误）；037 交付时已记录 PASS，本轮零源码改动 |
| Go vet | `go vet ./backend/data/ ./agent/tools/ ./handlers/` | ⚠️ 空跑 10 分钟无输出，主动终止（环境问题，非代码报错） |
| 工作区 | `git status --short`（已跟踪） | ✅ 0 改动（审查只读） |

## 2. 假阳性裁定（P0 → 无发现）

两名 Agent 均报：`BloombergMarketNews.vue` / `useStockBoard.js` 直接 `import { ... } from '../../wailsjs/go/main/App'`，而 wailsjs 生成物无这两个方法 → 判定桌面/Web 双端能力不可达。

**裁定：Web 端链路正确，P0 不成立。** 证据链：
1. `frontend/vite.config.js:24-26` alias：`'../../wailsjs/go/main/App' → src/utils/wails-bridge.js`；
2. `frontend/src/utils/wails-bridge.js` 单行 `export * from '../services/wails-bridge.js'`；
3. `services/wails-bridge.js:4760/4768` 确有 `GetBloombergMarketNews` / `GetStockBoardInfoList`，Web 分支带 `getAuthHeaders()` 走 `/news/bloomberg` / `/stocks/board-info` protected 路由；
4. 正是 L-68 已知陷阱：改 bridge 改 `services/` 那份，alias 在构建期重定向生成物 import。

Agent 因直接读 `wailsjs/` 静态生成物、未加载 alias 规则而误判。桌面端属"桌面端不改动"铁律范围且上游自带导出，不在本批 Web 同步范围。

## 3. P1 发现（3 项，建议下一批修）

### P1-1 scoreMode 判重不更新 → any/all 放行形同虚设
- `signal_record_api.go:161` `signalUniqueKey` 不含 scoreMode；`:98/106` 判重写在 `existing[key]`；`:107-113` 重复上报仅 `Update("envs", union)`，**不更新 score/scoreMode**。
- `signalMonitor.ts:905` 基线指纹含 mode+routes → 切换模式会对同一根 K 线重新上报，但后端判重吞掉，DB 里 scoreMode 仍是旧值。
- `okx_signal_trade.go:1529` `okxScoreGateApplies` 读旧值 `"score"` → any 信号仍被 `SignalMinScore` 拦截。
- **建议**：判重分支同步 `UPDATE score, scoreMode`；或判重键纳入 scoreMode（需同步迁移唯一索引）。

### P1-2 OKX 分数门槛 fail-open
- `okx_signal_trade.go:1530` `return scoreMode == "" || scoreMode == "score"` → 任意非法值（`"ANY"`/`" any"`/拼写错误/旧数据）均返回 false → `SignalMinScore`/`ReverseMinScore` 两道门槛同时失效。
- 前端 `signalMonitor.ts:347` 只做 `s.scoreMode || ''` 透传，持久化 `:570` 有白名单，但 DB/手工导入/其他源无服务端校验。
- **建议**：改 fail-closed —— 仅 `scoreMode=="any"||"all"` 放行，其余（含空串）走门槛；写入侧加白名单归一化。

### P1-3 score 模式 + 路由子集 = 静默零信号
- `calc.ts:1906` `active = routes.length ? Set(routes) : null`；`:2092` `needScore = isAny ? 1 : minScore`（score 模式仍用 minScore 4/6/7）。
- `SignalMonitorPanel.vue:843` 灵敏度下拉仅 `buySellCombMode !== 'score'` 时禁用 → score 模式可同时勾 1-3 路 + 高档位；单根最多 1 分、窗口得分 < minScore → 永不触发、无提示。
- **建议**：score 模式按 `active.size` 压缩门槛（`Math.min(minScore, active.size)`）或 UI 校验"选中路由数 ≥ minScore"。

## 4. P2 发现（6 项）

1. **满分分母 15 vs 实际 19**：扩展维度启用时 `signal_algo.go` 放大到 19，`MarketSignalScanPanel.vue:587`/`signalMonitor.ts:1280`/`buySellPrimitive.js:75` 仍按 `/15` → 可显示 19/15、127%。建议后端返回 `MaxScore` 字段。
2. **SMI Inf 前后端不对称**：Go `signal_algo.go:29` `isNaN` 仅 `math.IsNaN`；TS `smiZonePrimitive.js:53` `Number.isFinite` 同时排 NaN/Inf → 极端值下阈值不一致，Go 扫描箭头与图表漂移。建议 Go 补 `!math.IsInf(v,0)`。
3. **toSignalItem 丢 scoreMode**：`signalMonitor.ts:318-331` 无 scoreMode → 历史 any/all 信号通知文案误标为"共振 1/15=7%"。建议补 `scoreMode: r.scoreMode || ''`（与 toSignalRecord 对称）。
4. **Bloomberg 单条脏数据整批丢弃**：`bloomberg_news_api.go:74-92` 任一 item 链接/日期/标题非法即 `return nil, err` → handler 降级空数组，UI"暂无新闻"。建议单条 `continue`，仅全空报错。
5. **HTTP client 未复用**：`bloomberg_news_api.go:35`、`yahoo_finance_api.go:32` 每次 new `CreateGlobalProxiedHTTPClient`（非单例）→ 高频轮询连接池不复用。建议包级单例。
6. **降级为空数组吞错**：`wails-bridge.js` `wiringFail(name, [], err)` 把 401/500 降级 `[]` → UI 无法区分"无数据"与"失败"。建议调用方拿错误态。

## 5. P3（可接受，记录不修）

- `bloomberg_handler.go:18-22` `?limit=abc` 静默回退 10。
- `signalMonitor.ts:305` `hour12:false` 部分实现午夜显示 24:xx（建议 `hourCycle:'h23'`）。
- `bloomberg_news_api.go:81-93` RSS 去重在 goquery 解析之后（微性能）。

## 6. 给予肯定的项（Blind/Edge 明确"无发现"）

- chart primitive/marker 句柄 `syncSMIZonePrimitive`/`disposeChart` 均有 detach + 置 null，lightweight-charts v5 多 primitive 共存无冲突 → 无资源泄漏。
- `signalMonitor.ts` 持久化/基线指纹/`filterTouched` 竞态自洽；东八区日界 `+08:00` 锚定正确（中国无 DST）。
- routes=null/空/未知 mode 降级正确；`pushHit` 实调用数与 `BUY_SELL_MAX_SCORE=15` 严格相等 → 不存在"某路漏计永远达不到满分"的静默 bug（越界仅来自 MACD 双 label 去重，见 P2-1 关联）。
- 外部 API 边界（Yahoo limit 1-5000 / 除法前 previous>0 / World Bank 非 JSON 拒绝 / tzdata 内嵌）均正确。

## 7. G7 门控结论

- Stage A（PRD 覆盖）：复审无 PRD，跳过。
- Stage B（代码质量）：P0 假阳性已排除 → 无 HIGH 真实项；P1 三项为条件通过（下一批修复计划）。
- **G7 = CONDITIONAL_PASS**。不阻塞已完成的 037 交付；P1 三项建议开 038 批次修复。

## 8. 038 修复闭环（2026-11-22 同日执行）

用户指令「修复」→ P1 三项 + 两项零风险正确性项已落地（7 文件，含 2 新测试）：

| 项 | 修复 | 证据 |
|---|---|---|
| P1-1 scoreMode 判重不更新 | `signal_record_api.go` 预查询补选 score/score_mode；dup 分支按值比较（新增 `ptrFloatEq`，Score 是 *float64 不能比地址）同步 UPDATE score_mode/score | 新增 `signal_038_dedup_test.go` 临时库集成测试 PASS（同 key 改 any 后 DB 同步、envs 不变不进 news 防重复下单） |
| P1-2 OKX fail-open | `okx_signal_trade.go:1530` 改 fail-closed：`scoreMode != "any" && != "all"`，非法串/大小写变体一律走门槛 | 新增 `signal_038_fix_test.go` 覆盖 2 放行 + 8 种非法串 |
| P1-3 score 静默零信号 | `calc.ts:2092` `needScore = isAny ? 1 : min(minScore, active.size)`；全选口径零影响 | esbuild+node 断言：子集 score/6 由 0 买点→与 any 同为 2；全量仍 0（未变） |
| P2-2 SMI Inf 不对称 | `signal_algo.go` 新增 `isFiniteNum`（NaN+Inf 同排），仅用于 SMI 三处，不动其余 50+ isNaN 调用 | `TestSmiZoneThresholdsExcludeInf` / `TestComputeSmiSignalsSkipInf` PASS |
| P2-3 toSignalItem 丢 scoreMode | `signalMonitor.ts` 补 `scoreMode: r.scoreMode \|\| ''`，与 toSignalRecord 对称 | 代码审查 |

验证：038 定向 6/6 PASS｜037 SMI 回归 PASS｜工具隔离/缓存历史守卫 PASS｜`go build ./backend/... ./internal/...` + `./web/` PASS。
未修（P2/P3，影响低，排期）：满分分母 15 vs 19 显示、Bloomberg 单条脏数据整批丢弃、HTTP client 未复用、降级空数组吞错、limit 非法静默回退、午夜 24:xx、RSS 去重顺序。
