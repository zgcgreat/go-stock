# 020 归档：K线 5 原语接线（Measure / TDSequential / Divergence / BuySell / TemaTurn）

- **批次**：020-kline-5-primitives
- **日期**：2026-11-13 → 2026-11-14
- **来源欠账**：017 对齐矩阵 §7 第 3 项「Web K线图 5 原语未接线」（012 复核 0/5）
- **纪律**：**禁止整取上游图表组件** → 本批采用「选择性集成」（只接线，不覆盖 Web 图表组件）

---

## 1. 结论先行

017 §7 #3 已**清零**：Web K线图表 `StockLightweightKlineChart.vue` 现在完整支持上游 5 个覆盖原语，
且 5/5 均在实机（浦发银行 600000 日K）通过截图实证绘制，非「开关存在但无产出」。

| 原语 | 开关 | 实机证据 | 数据依赖 |
|---|---|---|---|
| 神奇九转 TDSequential | 工具栏「九转」 | 主图 1-9 数字标注 | `calc.ts: tdSequentialValues` |
| 背离 Divergence | 工具栏「背离」+ 源切换 R/M/K | 顶/底背离标签 + 虚线连线 | `calc.ts: divergenceValues` |
| 买卖点 BuySell | 工具栏「买卖点」+ 共振阈值 + 提示音 | 红色 B 标注（数据层 3 买点） | `calc.ts: buySellPointsValues` |
| TEMA 斜率转折 | 工具栏「TEMA转折」 | 绿「预」/红「确」箭头 | `calc.ts: temaTurnPointsValues` |
| 测量 Measure | 工具栏「测量」+ 图上点两点 | 红色测量框 + 统计框（-5.25% / K线 64 根） | 本地 `computeMeasureStats` |

---

## 2. 关键前置结论（决定了方案形态）

深度研究后发现 **5 原语并非「整块缺失」，而是「只差接线」**：

- `frontend/src/components/kline/` 下 5 个 primitive 模块 **已存在**
  （`measurePrimitive.js` / `tdSequentialPrimitive.js` / `divergencePrimitive.js` /
  `buySellPrimitive.js` / `temaTurnPrimitive.js`），`create*` 签名与上游**完全一致**。
- `components/kline/calc.ts`（数据计算层）与 `components/kline/alertSound.ts`（预警音层）
  与上游**逐行一致**，4 个 values 函数齐备。
- `BUY_SELL_SCORE_OPTIONS` 已在 `components/kline/constants.ts:30` 导出。
- Web 图表已有 primitive 同步骨架：`syncIndicators()` 调 `syncVolumeProfilePrimitive` /
  `syncMassZonePrimitive`，与上游同构 → 可安全追加 4 个 sync 调用。

→ 因此本批本质是**纯前端接线移植**（低风险、不触碰后端/DB/桌面端）。

---

## 3. 实施内容（唯一源码改动文件）

**`frontend/src/components/StockLightweightKlineChart.vue`**（+XXX 行）

1. **imports**：5 个 `create*Primitive` + `alertSound` 的 5 个函数 + 4 个 calc values 函数。
2. **refs / 实例 / 缓存**：`showMeasure` / `showTDSequential` / `showDivergence` /
   `showBuySell` / `showTemaTurn` + 对应 primitive 实例 + 缓存对象
   （版本号 + 阈值 + KLT 三重失效键）。
3. **`syncIndicators()` 增 4 调用**：TD / Divergence / BuySell / TemaTurn（Measure 由 toggle 驱动）。
4. **5 组 sync 函数体**：移植上游实现并适配 Web 差异（见 §4 适配表）。
5. **本地 `extractOHLCV` 补 `days` 字段**：买卖点需要 `dayKeys` 做日期对齐。
6. **工具栏开关**：VPVR 之后插入「测量 / 九转 / 背离(+R/M/K 源) / 买卖点(+阈值+音) / TEMA转折(+音)」。
7. **Measure 点击注入**：在 Web 既有 `chartClickHandler` / `crosshairMoveHandler` 中注入
   `handleMeasureClick` / `updateMeasurePreview`，**不破坏既有价位线逻辑**。

---

## 4. Web ↔ 上游适配表

| 差异点 | 上游 | Web 现状 | 适配方式 |
|---|---|---|---|
| wave 工具 | 有（Measure 与 wave 互斥） | **无** wave 工具 | 移植时删除 wave 互斥分支 |
| `extractOHLCV` | 返回 `days` | 不返回 | 本地补 `days`（用已导入的 `extractYmdDatePart`） |
| `PERSISTED_INDICATOR_*` 持久化 | 有 | 无 | **刻意不引入**（避免扩大回归面），沿用 Web 现状 |
| TEMA 按钮命名 | 独立 | 已有同名「TEMA」指标按钮 | **改名「TEMA转折」**消歧义（否则点击命中错目标） |

---

## 5. 实机验证（playwright / Chrome / 浦发银行 600000 日K / 8083 实例）

| 检查 | 结果 |
|---|---|
| vite 构建 | ✅ exit 0，主 chunk `index-CdqIAHb4.js` |
| e2e 步骤 | ✅ 7/7（九转/买卖点/TEMA转折/背离 各 on+off） |
| pageerror / ReferenceError | ✅ 0（修复 4 个 calc import 缺失后归零） |
| 九转绘制 | ✅ 1-9 数字实拍 |
| 背离绘制 | ✅ 顶/底背离标签 + 虚线实拍 |
| 买卖点绘制 | ✅ 红色 B 实拍（数据层确认 3 买点 / 0 卖点） |
| TEMA转折绘制 | ✅ 绿「预」/红「确」箭头实拍 |
| Measure 绘制 | ✅ 红色测量框 + 统计框「1 跌势 -5.25% 价差 +0.45 K线 64 根」实拍 |
| 服务端日志 | ✅ K线 200 / auth 201，无 panic |
| 按钮状态断言 | ✅ 开→primary true，关→primary false（Measure/TEMA转折均验） |

---

## 6. 过程中修复的两个真实缺陷

1. **缺 4 个 calc 函数 import** → e2e 首轮抓到 `ReferenceError: buySellPointsValues is not defined`。
   图表原先从 `./kline/calc` 只导入 bundle 类函数，未导入 4 个 values 函数。
2. **TEMA 按钮同名碰撞** → 图表已有「TEMA」指标按钮，新增原语按钮同名导致
   `getByText('TEMA', exact)` 命中错误目标，TEMA 转折**从未被真正切换**。
   改名「TEMA转折」后修复（这是「按钮存在 ≠ 能力可达」的又一实例，与铁律 1 同源）。

---

## 7. 边界与遗留

- 本批**纯前端**：未改后端 / DB / 路由 / bridge / 桌面根包 / `frontend/wailsjs/`。
- 5 原语为**进程内本地计算**（基于已加载 `mergedRawRows`），切换不发网络请求。
- 指标**持久化**未引入（沿用 Web 现状），刷新后开关复位。
- 预警音（买卖点/TEMA 确认音）依赖 `alertSound.ts`，浏览器自动播放策略下首次可能静音。

---

## 8. 提交

- 精确清单提交，未使用 `git add -A`，工作区其余无关改动未纳入。
