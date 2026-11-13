# REVIEW: 017-upstream-web-sync-2026-11-13 — 三层对抗审查

- **Req ID**: 017-upstream-web-sync-2026-11-13
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/017-upstream-web-sync-2026-11-13/05-test-report.md`、`07-canary.md`

---

<!-- 必填段落清单
1. 审查范围与方法
2. Blind Hunter 发现
3. Edge Case Hunter 发现
4. Acceptance Auditor 核验
5. 严重度汇总与决策
6. 结论与 G7 建议
-->

## 审查范围与方法

- **范围**：本批 20 个精确改动文件（见 `04-wave-logs.md` Wave 总览）+ 4 份审计报告 + `alignment-matrix-017.md` + 5-8 阶段产物。
- **方法**：三线并行对抗审查 ——
  1. **Blind Hunter**：不看设计文档，只读 `git diff` 与运行产物，找「改坏了什么 / 漏了什么」；
  2. **Edge Case Hunter**：专攻边界（权限、卸载、断流、TDZ、多用户、桌面/Web 双分支、空值）；
  3. **Acceptance Auditor**：逐条把 13 个 AC 与 `05-test-report.md` 映射表对齐，验证证据链。
- **额外**：按项目铁律 4，对审查工具本身做负向验证（守卫正向 53/53 + 人为破坏 5/5 检出）。
- **排除**：工作区 83 个与本批无关的既有未提交改动（不审、不改、不提交）。

## Blind Hunter 发现

| # | 发现 | 严重度 | 处置 |
|---|---|---|---|
| B-01 | `devflow init --mode strict` 后 `state.json` 仍残留 014 批次 12 个已通过门控与 11 个产物记录 → 017 批次会**假 PASS** | 🔴 P0 | ✅ 已修：备份 `state.014-backup.json` 后清空 gates/outputs/approvals/skips，`phase --status` 复核 0 通过 |
| B-02 | 上游 `Mass*Panel.vue` 用 `EventsOff` 解绑，而 Web 的 `EventsOff` 是 no-op → 切页签监听泄漏 | 🔴 P0 | ✅ 已修：两组件改用 `EventsOn` 返回的 `massEventCleanups` cleanup，桌面保留 `EventsOff` 双保险 |
| B-03 | 上游 `useEdgeTriggerDrag.ts` / 信号缓存用裸 localStorage 键 → Web 多用户串数据 | 🟠 P1 | ✅ 已修：4 处调用全部 `scopedKey()` / `sk()` |
| B-04 | Web `StockLightweightKlineChart.vue:3524/3529` 调用 `formatYmd*` 但 time.ts 无定义、import 也无 → 「加载更早历史」抛 ReferenceError（**既有缺陷，非本批引入**） | 🟠 P1 | ✅ 本批顺带修复（T03），列为高价值增量 |
| B-05 | 7 条 bridge 函数请求 server.go 未注册路由并 `.catch(()=>[])` 静默吞错 → 故障不可观测 | 🟠 P1 | ✅ 已改为 `unsupportedWebApi()` no-op + `console.warn` |
| B-06 | 审计 C 判断「移植 tdx 分页须先升 gotdx」，若照做会引入 `modernc.org/sqlite` 跨版本回归 | 🟠 P1 | ✅ 实测纠偏：MASS 后端依赖符号本地齐全，`go build` 直接通过，go.mod 零改动 |
| B-07 | 守卫首轮把注释里描述旧写法的 `.catch(() => [])` 当成真实代码 → 假 FAIL | 🟡 P2 | ✅ 守卫剔除注释行后再判定 |
| B-08 | 负向验证 N1/N2 首轮守卫漏检（只查文本块 / 只查变量名） | 🟡 P2 | ✅ 守卫改为按端点注册行前缀 + 检查 cleanup 关键语句；5/5 检出 |

## Edge Case Hunter 发现

| # | 边界 | 结论 | 证据 / 处置 |
|---|---|---|---|
| E-01 | 非 admin 触发 MASS 写端点 | 403，不越权 | curl 3/3 403；守卫按注册行前缀判定；负向 N1 |
| E-02 | 重复 `Start*` 并行调用 | 单例返回 error → handler 409 | `data.StartMassZoneScan` / `StartMassBacktest` 的 `s.running` 检查 |
| E-03 | 组件卸载后 SSE 事件到达 | cleanup 已移除监听，不会回调已销毁组件 | `massEventCleanups.splice(0).forEach(...)` |
| E-04 | 面板重新挂载 / 页面刷新 | `onMounted` 立即拉 status 接上进度 | 两个 Panel 的 `Get*Status().then(onProgress)` |
| E-05 | SSE 断流 | 沿用 016b 正交轮询兜底；本批未改事件总线 | 02-design §3 状态机 |
| E-06 | `kline-analysis.vue` 顶部 `defaultSelection` 调用 `toEastMoneyCode` | 该函数为 `function` 声明（hoisted），无 TDZ | `kline-analysis.vue:113` |
| E-07 | `useEdgeTriggerDrag` 的 `defaultTopOffset` / `defaultSide` 两组件不同 | 信号面板 130px 偏移、AI 助手 0.5 居中，各自独立 storageKey | 两组件传参加 `scopedKey` 后不冲突 |
| E-08 | 桌面 Wails 分支缺失 6 个 App 方法 | 可选链安全降级，不抛错 | `wails-bridge.js` 6 个导出的 Wails 分支 |
| E-09 | `market_signal_scanner.go` 新增 `boards` 与 016 ring buffer 合并 | ring buffer / `GetMarketSignalScanHits` / `hitBuf` 全部保留 | 守卫 2 断言 |
| E-10 | `isAShareStock` / `boardOf` 与 tdx 新增函数重名 | Agent E 新增 6 函数，本地原有 `GetMACKLineDataBefore` / `klineCutoffKey` 未动，8 函数各 1 份 | 编译通过 |
| E-11 | K 线 `effectiveCode()` Web 适配 | 恒取 `props.code`（Web 无快捷指数 refs），不引入死引用 | T05 三方比对结论 |
| E-12 | 空 `req` / 非法 JSON | `ShouldBindJSON` → 400；`Boards` 非法值被白名单过滤 | handler + scanner 过滤逻辑 |
| E-13 | localStorage 解析异常 | `defaultSelection` try/catch 回退上证指数 | `kline-analysis.vue` |
| E-14 | JWT 重启后失效（未设 `GO_STOCK_JWT_SECRET`） | 已知行为，实机每次重新注册取 token | 项目约定，非缺陷 |

## Acceptance Auditor 核验

| AC | 证据链 | 判定 |
|---|---|---|
| AC-1 | `017_guard.py` 24 个四层断言 + `go build` 0 + 实机 6 端点 | ✅ |
| AC-2 | 守卫 6 个权限断言 + curl 3×403 + 负向 N1 | ✅ |
| AC-3 | playwright `massTab=true` / `massPanelRendered=true` / status 200 / 0 pageerror | ✅ |
| AC-4 | 3 个新增前端文件存在 + 两组件 `scopedKey` 断言 + 页签/触发条定点替换 | ✅ |
| AC-5 | 3 个 `*_kline_api.go` diff + 6 新函数 + sina 兜底保留 + 编译 0 | ✅ |
| AC-6 | 守卫 4 断言 + `formatYmd*` 定义/import + K 线页实机 + 负向 N3 | ✅ |
| AC-7 | 12/12 单测 + `go build` | ✅ |
| AC-8 | 7 hunk + `scopedKey` 6 处 + vite build | ✅ |
| AC-9 | 守卫 9 断言 + 7/7 grep + 负向 N4 | ✅ |
| AC-10 | `alignment-matrix-017.md` 9 节四态清单 + 抽样 10 项二次实测 | ✅ |
| AC-11 | `git status` 清单：无桌面根包、无 `frontend/wailsjs/`、无 stash | ✅ |
| AC-12 | 回归保护 9 项（016/016b/014/012b/sina）全绿 | ✅ |
| AC-13 | go build 0 / vite build 0 / dist chunk / playwright 0 error | ✅ |

**覆盖率 13/13 = 100%，无 ❌ 用例。**

### 未闭环项是否已被诚实披露

| 项 | 是否写入矩阵 §7 | 是否给出去向 |
|---|---|---|
| 25 项 P1 端点缺口 | ✅ | 013 批次 |
| 16 项业务型假 stub | ✅ | 013 批次 |
| 014 组件级大改 / 监控定时 8 项 | ✅ | 014 / v2 |
| 快讯数据链路 3 项 | ✅ | 013 批次 |
| go.mod 12 项升级 | ✅ | v2 独立批次 |
| MASS SSE 全局广播边界 / 跨重启持久化 | ✅ | 落库方案 B |
| 标题跟随十字线 6 行 / 11 个 research 子页入口 | ✅ | v2 / 前端优化 |
| 既有 403 console 噪声（P2-01） | ✅（05-test-report §5） | 013 批次 |

## 严重度汇总与决策

| 严重度 | 发现数 | 已修 | 遗留 |
|---|---|---|---|
| 🔴 P0 | 2 | 2 | 0 |
| 🟠 P1 | 4 | 4 | 0 |
| 🟡 P2 | 2 | 2 | 0 |
| 已知既有问题（非本批） | 2 | 0（如实登记） | 2（013 / 方案 B） |

**决策**：P0/P1 全部闭环，无 Critical 遗留；2 项已知既有问题均已显式登记去向，**不隐瞒、不冒充本批修复**。用户「不引入新问题」的硬要求通过负向验证与回归保护 9 项确认。

## 结论与 G7 建议

- **G7 建议：PASS**。三层对抗审查共 8 项 Blind 发现 + 14 项 Edge 边界 + 13 条 AC 核验，P0/P1 零遗留。
- 未接受任何 Critical 发现而不修复的情形，无需用户额外确认。
- 灰度放行条件见 `07-canary.md`：构建全绿、实机 0 pageerror、负向 5/5、回归 9 项全绿。

---

> G7 人工门凭证：用户 2026-11-13 确认「全量审计+同步(推荐) / 全链路三层接线(推荐) / Strict(推荐)」，并长期要求「不引入新问题或破坏功能」；本页 P0/P1 全闭环即为该要求的验收证据。
