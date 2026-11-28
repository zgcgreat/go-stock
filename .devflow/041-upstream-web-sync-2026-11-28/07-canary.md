# CANARY: 041 全量同步

- **Req ID**: `041-upstream-web-sync-2026-11-28`

## 灰度口径
- 本地构建产物换盘（dist → dist-old-041 → 新 dist），无生产部署 / CI-CD 不可逆操作。
- 全量编译 + 隔离负向 + 三层集合差 + 前端构建四重门禁通过后才换盘。
- 旧版可回滚（dist-old-041 保留 + git commit 9ad0fc7 可 revert）。
- 新增 tdx_unusual_events 表由 AutoMigrate 自动创建，SQLite 兼容，无破坏性 schema 变更。

## 结论
本地单实例灰度达标，无生产风险。
