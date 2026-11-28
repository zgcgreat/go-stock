# 042 三层审查

- **Req ID**: `042-upstream-web-sync-2026-11-28`

## 1. Blind Review（盲审：只看 diff，找问题）

| 项 | 发现 | 判定 |
|---|---|---|
| import 一致性 | 初次加 `compress/gzip`/`encoding/gob`（上游单库版持久化用），本地不用 → 立即移除避免未使用 import 编译失败 | ✅ 已修 |
| CRLF 污染 | `agent_api.go`/`long_term_memory.go` 出现 LF→CRLF 警告 | ✅ 去 CR 后 gofmt 全绿，未跑 `gofmt -w` 避免大 diff |
| 假绿测试 | `TestPromptIsolation041` 名不存在显示 `[no tests to run]` | ✅ 已识别并用真实测试名重跑 6/6 PASS |

## 2. Edge Review（边界审查）

| 边界 | 分析 |
|---|---|
| AI 配置代理关闭但全局开启 | 上游新语义：恒直连。符合"单项优先"决策（D1 全量同步） |
| AI 配置代理开启但未填地址 | 上游新语义：直连不回退全局。合理（避免误走代理） |
| 国内域名判定 | 22 例覆盖（含 localhost/私有 IP/无点主机名/.cn 后缀），`TestIsDomesticHost` PASS |
| LTM Web 运行时禁用 | Web handler 501，配置能力已落 → 本次 embedding 精修对未来启用无害（D2 精修同步） |
| 图片下载三方差异 | 本地原恒直连丧失海外图床代理能力 → 采用上游分流版能力最完整（D3） |

## 3. Acceptance Review（验收审查）

| AC | 验收标准 | 状态 |
|---|---|---|
| AC1 | 7 文件同步到位，3 精修文件隔离代码不动 | ✅ 三锚点 grep 通过 |
| AC2 | 全量编译通过 | ✅ BUILD_EXIT=0 |
| AC3 | 上游新增测试通过 | ✅ 代理+域名测试 PASS |
| AC4 | 041/014 历史隔离负向脚本不退化 | ✅ 6 个隔离测试真实 PASS |
| AC5 | 零前端改动，dist 无需重建 | ✅ 7 文件均在 backend/ |

## 结论

三层审查全部通过，无 P0/P1 缺陷。可进入灰度/归档。
