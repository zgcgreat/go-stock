# CANARY: 040 上游同步

- **Req ID**: `040-upstream-web-sync-2026-11-22`

## 灰度口径
- 本地构建产物换盘（dist → dist-old-040 → 新 dist），无生产部署 / CI-CD 不可逆操作。
- 隔离负向测试 + 全量编译 + 前端构建三重门禁通过后才换盘。
- 旧版可回滚（dist-old-040 保留 + git commit 505e843 可 revert）。

## 结论
本地单实例灰度达标，无生产风险。
