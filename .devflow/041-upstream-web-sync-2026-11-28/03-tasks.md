# 03 TASKS: 041 全量同步

- **Req ID**: `041-upstream-web-sync-2026-11-28`

## Wave 链（串行，关键路径 AI 核心隔离改造）

### W1 data 基础（Task #15）
- TDX 模型 `TdxUnusualEvent` + 迁移 + 落库服务 `tdx_unusual_stats.go`
- 股东数据复用 `GetStockHolderNum`（数据源已在同包）
- f54f94d 工具描述/常驻/TTL（不动 InvokableRun）
- 2993f63 builtin_models.go 元数据
- 北交所代码识别（3 行）

### W2 AI 核心（Task #16）
- eino 升级 + 单独编译验证
- 提示词两段式（agent_api.go 手工叠加，保留 userID 传参）
- recall 缓存隔离改造（键加 user 或丢弃）
- LTM 向量库分离 + prune 按 Metadata[user] 分组
- 保留策略 settings API

### W3 三层接线（Task #17）
- handler：TDX 统计×4 / 股东 / LTM 保留策略
- route：server.go + 迁移注册
- bridge：wails-bridge.js export

### W4 前端（Task #18）
- TdxUnusualStatsPanel.vue + WebLayout 入口
- stock.vue 股东数据块
- 资金流向图 + K线 VPVR + 设置页 + 关于页 + 页签滚动

### W5 验证交付（Task #19）
- go build / go test / 隔离负向 / vite build / 集合差 / dist / 提交 / 归档

## 每 Wave 出口门禁
go build 对应包通过；失败即停并回退该子项。
