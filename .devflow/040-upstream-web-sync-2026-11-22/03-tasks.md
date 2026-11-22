# TASKS: 040 上游同步 — Wave 任务链

- **Req ID**: `040-upstream-web-sync-2026-11-22`
- **template-version**: `v1.0.0`
- **创建日期**: `2026-11-22`

---

## Wave 计划（严格串行，因后波依赖前波产物）

- **W1 data 层**：v2 验签三函数与常量 + stockCodeVariants（userID 改造评估）；resolveSponsorVipStatus 切 DecodeSponsorCode。AC-2。
- **W2 handler 层**：web_handler.go 切统一验签入口；stock_follow_handler.go 补两段带 userID 的 enable_alert=false。AC-2。
- **W3 前端**：stock.vue clearable ×7 + 安全数值转换；settings.vue 参数绑定挑取。AC-1/AC-3。
- **W4 验证门禁**：go build / go test 定向 / vite build / 三层集合差 / 032-034 隔离负向。AC-4。
- **W5 交付归档**：dist 重建 + 精确提交 + 安全欠账登记 + Phase 8 归档。AC-5/AC-6。

## 依赖关系
W1 → W2 → W3 → W4 → W5（线性；W1/W2 可局部并行但同一包，按序稳妥）。

## 关键路径
data 验签挂载点（R2）→ handler userID 传递（R1）→ 验证门禁（R4）。
