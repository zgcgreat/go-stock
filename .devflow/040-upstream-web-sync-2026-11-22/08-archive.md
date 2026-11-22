# ARCHIVE: 040 上游同步

- **Req ID**: `040-upstream-web-sync-2026-11-22`
- **提交**: 505e843（17 文件 +802/-42）
- **决策**: V1 对齐不开放 / W1 带 userID 同步 / X1 登记欠账

## 知识蒸馏（入 LESSONS）
1. 改共享实现先确认本地结构偏离点：上游 EffectiveSponsorVipStatus 内联解密，dev-web 已抽 resolveSponsorVipStatus 供 ForUser，挂错点会让 Web 隔离链路拿不到 v2（L-72 的变体）。
2. 上游无 userID 的联动逻辑一律不能直接 checkout：A 取关关掉 B 预警是隐性 P1，隔离负向测试必须锁死（本批 unfollow_alert_isolation_040_test.go）。
3. 文档提交在 Web 二开按 037 先例跳过（桌面语义无 Web 部署内容）。
4. 变体分析诚实记录上游死代码（stockCodeVariants us 分支）：照搬不等于盲从，测试期望按真实行为。

## 产物清单
sync-analysis / 00 / 01 / 01b / 02 / 02a / 03 / 04 / 05 / 06 / 07 / 08 + 代码测试 8 文件 + 记忆 2 文件。
