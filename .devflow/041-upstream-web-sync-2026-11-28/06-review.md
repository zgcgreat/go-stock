# REVIEW: 041 全量同步

- **Req ID**: `041-upstream-web-sync-2026-11-28`

## 三层对抗审查

### Blind（无预期复现）
- A 用户取关/写大量记忆 → 不触发 B 的 prune（按 Metadata[user] 分组，源码守卫锁死）。
- 无 user 键的 recall 缓存 → 主动丢弃，直连用户维度检索（源码守卫锁死）。
- TDX 采集落库 → 无人开启通知时仍落库（看板不恒空），去重 OnConflict 测试锁死。
- 提示词私有模板 → 保留 loadUserProfileFor(req.UserID)，不退回无参版本（源码守卫锁死）。

### Edge（边界）
- eino 跨版本：实测 v0.9.18 已含 CachedTokens → 剥离 CacheWriteTokens 而非升级（零风险）。
- 三方合并跨全文件冲突 → 改「上游版覆盖 + reapplay 本地偏离」。
- 源码守卫裸子串命中注释（L-74 复现）→ stripGoComments 修复。
- git add 遇 .workbuddy ignored → 新日志用 -f，MEMORY.md 已 tracked 正常 add。

### Acceptance（验收）
- 三项决策（全量/全摘改造/两新功能）均按最激进档执行。
- 桌面根包零改动；wailsjs 禁改（只改 services/wails-bridge.js）。
- 安全上无新增跨用户面：无 user 键缓存全丢弃，prune 按用户分组。

## 遗留 / 去向
- Web LTM 运行时未启用（配置能力已落）：待产品决策后再启用 + 接 vectorstore 分离。
- 上游 vectorstore.go 双库分离未摘（与本地 028 用户分片冲突）。
