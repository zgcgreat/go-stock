# 020 批次 · K线 5 原语接线（选择性集成，非整取组件）

> 日期：2026-11-13 ｜ 基线：`HEAD=e826dd0` ｜ 上游 `origin/dev=dbdf8e7`
> 前置：017 §7 #3（K线 5 原语 / 11 指标开关 / 侧边栏重排）。本批只做 **5 原语**，11 指标开关与侧边栏重排不在本批。

## 0. 结论先行

Web 的 `frontend/src/components/kline/` 下 **5 个原语模块已存在**（`measure/tdSequential/divergence/buySell/temaTurnPrimitive.js`，此前批次已移植），且 `calc.ts`(728/947/1861/2183) 与 `alertSound.ts`(33/67/72/107/120) **与上游逐行一致**。Web 图表组件**完全未引用/未接线**这 5 个原语（grep 0 命中）。因此本批是**纯接线移植**，符合「禁止整取上游图表组件」纪律，风险可控。

## 1. 依赖核对（Web 已具备）

| 依赖 | 状态 |
|---|---|
| `create*Primitive` 5 个模块 | ✅ 磁盘已存在 `components/kline/` |
| `calc.ts`: `tdSequentialValues`/`divergenceValues`/`buySellPointsValues`/`temaTurnPointsValues` | ✅ 逐行一致 |
| `alertSound.ts`: `primeAlertAudio`/`playBuySellAlertTone`/`playTemaConfirmAlertTone`/`claimAlertToneOnce`/`alertAudioState` | ✅ 逐行一致 |
| `calc.ts` 包:`rsiBundle`/`macdBundle`/`kdjBundle` | ✅ 存在 |
| `BUY_SELL_SCORE_OPTIONS` | ✅ `constants.ts:30` 已导出（补到 imports） |
| 图表内部:`chart`/`candleSeries`/`mergedRawRows`/`mergedRawRowsVersion`/`extractOHLCV`(本地)/`activeKlt`/`DAILY_LIKE_KLT`/`effectiveCode`/`message` | ✅ Web 已有 |
| `subscribeClick`(3942)/`subscribeCrosshairMove`(3924) | ✅ Web 已有（Measure 点击注入点） |

## 2. 与上游的偏差（必须适配，非整取）

1. **Web 无 wave 工具**：上游 `toggleMeasure` 含 `showWave`/`clearAllWave`/`detachWaveKeydown` 互斥分支 → Web 删除该分支（Web 根本没有这些符号）。
2. **本地 `extractOHLCV` 缺 `days`**：上游 `getBuySellData` 解构 `days` 作 `dayKeys` 传入 `buySellPointsValues`。Web 本地 `extractOHLCV`(540) 返回 `{times,opens,closes,highs,lows,vols,amplitudes}`，**无 days** → 补 `days: extractYmdDatePart(r.day)`（与上游 `bars.ts:36` 一致）。
3. **Web 无指标持久化**（`PERSISTED_INDICATOR_*` 数组不存在）→ 本批**不新增持久化**，沿用 Web 现状（每次进入默认关），与 Web 其他指标一致，避免扩大回归面。
4. **工具栏落点**：上游「测量/波浪/价位线」在独立绘图工具条；Web 无该条 → 5 个新开关统一加进**指标工具条**（VPVR 按钮之后，同为 primitive 切换风格），用 `title` 属性而非 `indicatorTips`（不改动 `tips.ts`）。

## 3. 改动清单（单文件 `StockLightweightKlineChart.vue`）

- imports：加 `createMeasurePrimitive`/`createTDSequentialPrimitive`/`createDivergencePrimitive`/`createBuySellPrimitive`/`createTemaTurnPrimitive` + `alertSound` 5 函数；`constants` 导入补 `BUY_SELL_SCORE_OPTIONS`。
- refs（showChip 前）：`showMeasure`/`measureP1`/`measureShapes`/`measurePrimitive`/`measureKeydownHandler`；`showTDSequential`；`showDivergence`/`divergenceSource`；`showBuySell`/`buySellAlertSound`/`buySellMinScore`/`buySellScoreLabel`；`showTemaTurn`/`temaTurnAlertSound`；实例变量+缓存（tdSequential/divergence/buySell/temaTurn 各 primitive/cache/alertState）。
- `syncIndicators()`：增 `syncTDSequentialPrimitive()`/`syncDivergencePrimitive()`/`syncBuySellPrimitive()`/`syncTemaTurnPrimitive()`。
- 函数体：移植 5 组 sync/get/ensure 函数（TDSequential/Divergence/BuySell/TemaTurn 各一组；Measure 的 `toggleMeasure`(去 wave)/`clearMeasure`/`clearAllMeasure`/`undoLastMeasureShape`/`handleMeasureClick`/`updateMeasurePreview`/`computeMeasureStats`/`attachMeasureKeydown`/`detachMeasureKeydown`/`ensureMeasurePrimitive`）。
- 工具栏 toggle consts：`toggleTDSequential`/`toggleDivergence`/`toggleBuySell`(+`toggleBuySellAlertSound`)/`toggleTemaTurn`(+`toggleTemaTurnAlertSound`)/`cycleBuySellScore`/`setDivergenceSource`/`toggleMeasure`。
- 模板：VPVR 之后加 5 组按钮（测量/九转/背离+源/买卖点+阈值+音/ TEMA+音）。
- `chartClickHandler`：Measure 分支 `if (showMeasure.value) { handleMeasureClick(param); return }`。
- `crosshairMoveHandler`：Measure 预览 `if (showMeasure.value) { updateMeasurePreview(param); return }`。

## 4. 验证

- `node node_modules/vite/bin/vite.js build` 0 错（主 chunk 新 hash）。
- playwright：启动 019 实例→打开个股 K 线→逐一点击 5 个开关，截图确认无 console error、primitive 可见（九转数字/背离连线/买卖箭头/TEMA 标记/测量框）。

## 5. 刻意不做（本批边界）

- 11 指标开关（52→63）、侧边栏重排：单独批次。
- 指标持久化：Web 现状无，不补。
- wave 工具：不在 5 原语内。
