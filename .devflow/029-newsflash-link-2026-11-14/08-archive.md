# 029 批次归档：快讯链路 3 项接线（013 欠账收口）

> Req-ID：`029-newsflash-link-2026-11-14`
> 方案：`.devflow/029-newsflash-link-2026-11-14/00-design.md`
> 铁律遵守：桌面端零 diff｜共享数据不加 user_id｜精确提交清单

---

## 1. 结论

013 遗留的快讯链路 3 项（60s 抓取节流 / TradingView 外媒后台采集 / 三事件 SSE 广播）**已在 Web 端全部接线闭环**，三项欠账的共同根因是 Web 缺桌面 `app.go` startup 那套「后台 cron 抓取 + 事件推送」的等价实现。桌面端 `app.go` 与 `frontend/wailsjs/` **零 diff**。

## 2. 用户决策（本批口径）

| 决策点 | 结论 |
|---|---|
| Web 后台三源采集节拍 | **60s 统一 + `isTradingTime()` 交易时段门控**（约 14 次/分钟外网请求，为桌面 ~65 次/分钟的 1/5） |
| SSE 广播触发范围 | **所有抓源入口统一广播，仅增量非空时推** |
| 顺带修复边界 | **只修事件订阅泄漏**，不动 HTTP 方法与组件调用契约 |

## 3. 入场实测（取代记忆粗描述）

| # | 桌面端 | Web 端改造前 | 判定 |
|---|---|---|---|
| 1 60s 节流 | `app.go:2818-2844` 全局单例、一次放行三源 | `web_handler.go:48-64` + `GetHotWords?refresh=1` 完全无节流；前端 10s × 3 源 = 18 次/分钟抓源 | 半实现 |
| 2 外媒后台采集 | `app.go:876-887` cron + 采集函数 `market_news_api.go:1011-1112` | 仅 `RefreshTelegraphList` 手动同步 case；`scheduler.go:280-291` / `cron_task_api.go:384-393` 均无 TradingView | 半实现 |
| 3 三事件 SSE | `app.go:855/868/881` `runtime.EventsEmit` | `BroadcastEvent` 3 个调用点全为信号监控类，三个快讯事件零 Web 生产者 | Web 完全缺失 |

**四条关键事实**：三源抓取函数返回的是**本次新入库的增量条目**（去重后 append）→ 桌面 emit 的就是增量；Web SSE 总线已有 `BroadcastEvent` + `parseSSEBlock` 管道；`models.Telegraph` 有 camelCase json tag → 载荷与 `GET /telegraph` 同构、前端零适配；`webserver → handlers` 包依赖方向已存在且 `handlers` 不反向依赖。

## 4. 核心定性

- `telegraph_list`（`models.Telegraph.TableName()` 覆写，`models.go:465-466`）**无 user_id、共享型全局单表**，三源均为全市场公开数据 ⇒ **绝不加 user_id 列、绝不做按用户广播**。
- 节流按 **source 分键 + 进程级全局**，不按用户。⚠️ **不能照抄桌面「全局单例一次放行三源」** —— Web 按 source 单源抓，照抄会导致「点过外媒后 60s 内点财联社被误拦」。
- 节流函数落 `backend/data`，桌面端 `app.go` 零调用 ⇒ 桌面零影响。
- 新增的是 `scheduler.go:Start()` 的**内置 goroutine + ticker**（与 `runHotWordsTask` 同型），**不经过** `SupportedCronTaskTypes` 白名单 / `executeTaskByType` switch ⇒ 未触发双向一致铁律。守卫做了反向断言。

## 5. 代码改动清单

```
新增  backend/data/news_fetch_throttle.go        ShouldFetchNews（按 source 分键 60s）
新增  backend/data/news_fetch_throttle_test.go   节流单测 4 例（含并发恰好放行 1 次）
新增  internal/handlers/news_event.go           BroadcastNewsIncrement（三事件名映射 + 非空才推）
新增  internal/handlers/news_event_test.go      载荷格式 / 增量判空单测 3 例
修改  internal/handlers/web_handler.go          RefreshTelegraphList 三源 + GetHotWords 两源接线
修改  internal/webserver/scheduler.go           Start 注册 runNewsFlashTask；fetchHotWords 接线；
                                                新增 runNewsFlashTask / fetchNewsFlash
修改  frontend/src/components/market.vue        5 个 EventsOn 统一走 onEvent helper + cleanup，
                                                补漏掉的 tradingViewNews 解绑
修改  frontend/src/components/Home.vue          newTelegraph 保存并调用 cleanup
重建  frontend/dist/                           源码与产物同步（182 文件）
```

**接线集合**：4 个抓源入口 / 10 个抓源点，每处形态统一为
`if data.ShouldFetchNews(src) { BroadcastNewsIncrement(src, newsApi.Xxx()) }`。

## 6. 验证总账

| 验证 | 结果 | 证据 |
|---|---|---|
| `go build ./...` + `go vet`（3 包） | ✅ | 无循环依赖 |
| Go 单测（`-run` 精确） | **7/7** | 节流按 source / 并发 / 间隔 / 重置；事件名 / SSE 帧格式 / 空增量不广播 |
| 静态守卫 `guard_check.py` | **58/58** | G00 提取自检 + 函数体级断言（L-58）+ 集合差 + 桌面零 diff |
| 负向验证 `negative_check.py` | **30/30** | 14 个破坏用例 + 14 恢复校验 + 基线 + 收尾，全部如期变红 |
| 实机 `live_check.py` | **18/18** | 三源 refresh 200、5 次连刷 0.15s（节流行为级证据）、SSE 握手 + 具名帧端到端可达、共享表无 user_id |
| UI `ui_check.js` | **10/10** | 三事件 dispatch 均被前端消费并插入数据；本批 5 个监听卸载全部 cleanup；二次往返差值 0 |
| 浏览器截图 | ✅ | `C:/tmp/n029-market.png`，三栏新闻正常渲染、布局无回归 |

**端到端证据链**（诚实标注，未伪造）：三事件帧格式/增量判空由 Go 单测确定性覆盖 → `BroadcastEvent → SSE → 客户端收帧` 用既有 `signalScanIntervalChanged` 端点实测可达 → 前端消费位由 UI dispatch 实测 → 接线集合差由守卫钉死。

## 7. 实机偏差与处置

1. **L11 假 PASS（已修）**：初版用 `PRAGMA table_info(telegraphs)`，真实表名是 `telegraph_list`，PRAGMA 对不存在的表返回 **0 列** → `"user_id" not in []` 恒真。已拆成 `L11a 列清单非空自检` + `L11b 无 user_id`，重跑 18/18。新增教训 **L-61**。
2. **UI U5/U6 首版假 FAIL（已修）**：用「全站 `web-event-*` add/remove 差值」验证 cleanup，被 App.vue / knowledge-base-manager.vue 等约 20 个既有订阅点稀释 → 误判。改为**按事件名分组、只统计本批 5 个事件**，10/10。新增教训 **L-62**。
3. **守卫自检收紧（设计阶段）**：G1.3 裸子串会被同函数赋值行逃逸、G6.10 名义比对前后端却只查了前端 → 均改为落到具体语句 / 真比对后端映射值，负向 N2/N3 验证有效。

## 8. 本批新增教训（详见 `.devflow/memory/LESSONS.md`）

- **L-61** 元数据查询返回空 → 「字段不存在」型断言恒真（L-42 的 DB 变体）。
- **L-62** UI 行为断言必须精确度量**本批改动边界**，不能用全站指标当替身。
- **L-63** 不能靠「让 `EventsOff` 按事件名批量解绑」修全站泄漏 —— 同名事件多订阅方（App.vue 与 Home.vue 都订阅 `newTelegraph`），按名字 remove 会误杀仍存活的组件；正确口径是 `EventsOn` 返回的、精确到单个 handler 的 cleanup。

## 9. 范围边界 / 排除项（明确未做）

| 项 | 理由 |
|---|---|
| 桌面 `app.go` / `frontend/wailsjs/` | 铁律，零 diff 已由守卫 + `git diff` 双重验证 |
| `telegraph_list` 加 user_id / 按用户广播 | 共享型数据，加了即制造副本 |
| `/telegraph/refresh` 改 POST | 用户确认「只修订阅泄漏」，改方法需同步动 bridge + 组件调用方 |
| `SupportedCronTaskTypes` / `executeTaskByType` | 内置 goroutine 不走该链路 |
| 012 已闭环的 `MarketOverview.vue` / 9 个行情 API | 不在本批范围 |
| 其余约 20 个 `EventsOn` 订阅点的 Web 泄漏 | 见 §10 遗留 |

## 10. 遗留登记（本批发现，未修）

- **全站事件订阅泄漏**：`App.vue`(4) / `stock.vue`(10) / `knowledge-base-manager.vue:2119` / `fund.vue` / `about.vue` / `PolicyNewsList.vue` 等约 20 个 `EventsOn` 调用点仍依赖 Web 端 no-op 的 `EventsOff`，随路由往返会累积 `CustomEvent` 监听（UI 实测每次进入 knowledge-base 净增 1）。**本批只修快讯三事件涉及的 `market.vue` / `Home.vue`**。建议单列批次逐个补 cleanup（**不要**改 bridge 让 EventsOff 按名字批量解绑，见 L-63）。
- `GET /telegraph/refresh` 带写副作用（口径不一致），本批按用户决策未改。
- 028 遗留（Web 文件批量导入 / 桌面端 embedding 配置 / `qa_history` 业务语义）、027 遗留（`prompt_templates` 语义重构等）、014 组件级大改 —— 均不在本批。

## 11. 提交与产物

| 产物 | 路径 |
|---|---|
| 方案设计 | `.../00-design.md` |
| 静态守卫 | `.../guard_check.py` |
| 负向验证 | `.../negative_check.py` |
| 实机验证 | `.../live_check.py` |
| UI 验证 | `.../ui_check.js` |
| 归档 | `.../08-archive.md` |

**提交**：待回填（提交后由 `08-archive.md` 与 MEMORY.md 记录哈希，用 `git log` 实测确认）。
