# ARCHIVE: 041 全量同步

- **Req ID**: `041-upstream-web-sync-2026-11-28`
- **基线**: b20b5af..origin/dev，20 提交（17 功能 + 3 跳过）
- **决策**: 全量同步 / AI 核心全摘改造 / 两个新功能都做

## 知识蒸馏（入 LESSONS）
1. eino 跨版本升级前先查本地基线：v0.9.18 已有 CachedTokens，上游 v0.9.22→23 的升级对 dev-web 是多余的——剥离 CacheWriteTokens 即可零风险摘取统计能力。
2. 上游无 user 键的进程级缓存（recallCacheVal）一律不摘：buildSelfEvolutionPrompt 签名无 userID，无法安全加键 → fail-closed 丢弃，直连用户维度检索。
3. prune 全局按 date 删是隐性 P1：本地按 Metadata[user] 分组改造，A 超限不删 B。
4. 三方合并（git merge-file）在大面积双向偏离时会跨全文件冲突：改用「上游版覆盖 + reapplay 本地偏离」更稳。
5. 源码守卫的裸子串会命中注释（L-74 复现）：必须先 stripGoComments 再匹配。
6. 采集落库要与用户开关解耦：无用户开启通知时仍须落库，否则看板恒空。

## 跳过项
- docs（afe2a8b/d70fbcc）、桌面根包（app.go/main.go/wailsjs）、更新通知/新闻限宽（Web 不复现）、b9d356a（Web 类名不存在）。
- 上游 vectorstore.go 双库分离：与本地 028 用户分片冲突且 Web LTM 禁用，未摘（配置能力已落）。
