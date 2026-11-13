# CANARY: 017-upstream-web-sync-2026-11-13

- **Req ID**: 017-upstream-web-sync-2026-11-13
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/017-upstream-web-sync-2026-11-13/06-review.md`、`08-archive.md`

---

<!-- 必填段落清单
1. 灰度方案
2. 阈值表
3. 各阶段健康指标实测
4. 回滚/异常事件记录
5. 升级判定与全量发布结论
-->

## 灰度方案

本批为**本地 Web 分支的自托管功能同步**，无生产多实例灰度环境；按项目既有做法采用「单实例本地灰度」：

| 阶段 | 范围 | 观察内容 |
|---|---|---|
| C0 静态 | 不启动服务 | 守卫 53 断言、四层集合差、负向验证、模板校验 |
| C1 构建 | 本地编译 | `go build ./web/`、`vite build`、单测 |
| C2 单实例 | `127.0.0.1:8080` 本地进程 | 首页 / 登录 / 6 端点 / 信号面板 / MASS 页签 / K 线页 |
| C3 回归 | 同实例 | 016 hits / 016b 轮询 / 014 隔离 / 012b 快讯 / sina 兜底 |

发布形态：`go-stock-web-017.exe` + 重建后的 `frontend/dist`；未做云端发布、未做生产部署（本批无上线动作）。

## 阈值表

| 指标 | 阈值 | 实测 | 判定 |
|---|---|---|---|
| `go build ./web/` | EXIT=0 | 0 | ✅ |
| `vite build` | EXIT=0 | 0（1m8s） | ✅ |
| Agent 路由单测 | 全 PASS | 12/12 | ✅ |
| 静态守卫 | 0 FAIL | 53/53 PASS | ✅ |
| 负向验证 | 5/5 破坏被检出 | 5/5 | ✅ |
| AC 覆盖率 | ≥90% | 13/13 = 100% | ✅ |
| 浏览器 `pageerror` | 0 | 0 | ✅ |
| 浏览器 console error | 0 | 0（隔离既有 403 噪声后） | ✅ |
| 非 admin 写端点 | 403 | 3/3 403 | ✅ |
| 只读端点 | 200 | 4/4 200 | ✅ |
| MASS 页签 status 请求 | 200 | 200 | ✅ |
| P0/P1 审查遗留 | 0 | 0 | ✅ |
| 回归保护项 | 全绿 | 9/9 | ✅ |
| 桌面根包 / `wailsjs` 改动 | 0 | 0 | ✅ |
| 新依赖 / schema 变更 | 0 | 0 | ✅ |

## 各阶段健康指标实测

### C0 · 静态

```
devflow gates --template 00/01/01b/02/02a/03 → 全部 PASS
python C:/tmp/017_guard.py e:/LLM/go-stock → CHECKED=53 PASS=53 FAIL=0
python C:/tmp/017_negcheck.py → POSITIVE PASS；N1~N5 全部 exit!=0 → ALL PASS
```

### C1 · 构建

```
go build -o go-stock-web-017.exe ./web/       → BUILD_EXIT=0（14s）
go build ./backend/data                      → EXIT=0
go test ./backend/agent -run TestReactTurnRouter -count=1 → 12/12 PASS
node vite/bin/vite.js build --outDir C:/tmp/gs-vite-017 --emptyOutDir false → VITE_EXIT=0（1m8s）
```

仅既有的 `chunk >1500kB` 体积警告，**非新增回归**。

### C2 · 单实例实机

```
GET  /                                   → 200，assets/index-7jU09_pj.js
POST /api/v1/auth/register               → 200，token 顶层返回（259 字符）
GET  /api/v1/signals/mass/zone-scan/status     → 200
GET  /api/v1/signals/mass/backtest/status      → 200
GET  /api/v1/signals/market-scan/status        → 200
GET  /api/v1/signals/market-scan/hits          → 200
POST /api/v1/signals/mass/zone-scan/start      → 403（非 admin）
POST /api/v1/signals/mass/backtest/start       → 403（非 admin）
POST /api/v1/signals/market-scan/start         → 403（非 admin，对照组）
```

playwright（`channel:'chrome'`，`domcontentloaded`，`addInitScript` 注入 token，`page.route` 模拟 admin 过 VIP2）：

```json
{
  "home": true,
  "signalPanel": true,
  "massTab": true,
  "massPanelRendered": true,
  "massStatusCalls": ["200 /api/v1/signals/mass/zone-scan/status"],
  "forbidden": [],
  "errors": []
}
```

截图：`C:/tmp/017-e2e2.png`。

### C3 · 回归

016 `/hits` 200、`GetMarketSignalScanHits`/`hitBuf`/`pollStatus` 保留、014 `scopedKey` 4 组件、012b `MarketOverview.vue` 未动、sina 海外指数兜底保留、定时任务 12↔12 双向差 0 —— **9/9 全绿**。

## 回滚/异常事件记录

| # | 事件 | 影响 | 处置 |
|---|---|---|---|
| R-01 | 首次 `go build` 前台超时 SIGTERM | 无源码影响 | 改后台运行，14s 完成 |
| R-02 | 守卫首轮假 FAIL（注释文本命中） | 阻断验证 | 修正守卫，未动源码 |
| R-03 | 负向 N1/N2 首轮漏检 | 验证不可信 | 加强守卫 + 破坏改 replace-all，重跑 5/5 |
| R-04 | E2E 首轮 2 条 403 console | 既有问题暴露（`PUT /signals/scan-interval`） | 隔离噪声 + 登记 P2-01 到 013 批次，**未掩盖** |
| R-05 | `devflow init` 门控假 PASS | 流程可信度 | 备份 `state.014-backup.json` + 清零 |
| R-06 | dist 交换 | 旧版可回滚 | `frontend/dist-old-017/` 保留，`.gitignore:118` 已忽略 |

**回滚路径**：单文件用 `git checkout -- 尖括号精确路径写法`；整体回滚用本批提交前状态（禁止 `git stash`）；dist 回滚用 `mv dist-old-017 dist`。本灰度阶段**未触发回滚**。

## 升级判定与全量发布结论

- 所有阈值全部达标，P0/P1 零遗留，回归 9/9 全绿 → **判定：可升级 / 可交付**。
- 本批「全量发布」语义 = 提交到 `dev-web` 分支并交付给用户本地使用；**未做云端发布、未做生产部署**（用户未要求上线，且无 CI/CD 触发）。
- 明确不带入发布的已知边界：MASS 进度 SSE 全局广播（管理员之间可见）、MASS 结果不跨重启持久化、25 项 P1 端点缺口与 16 项假 stub 等历史欠账（见 `alignment-matrix-017.md` §7）。
- 后续批次入口：013（端点接线 + 假 stub + 403 噪声）、014（组件级大改 + 监控定时）、v2（go.mod 升级 + 落库方案 B）。

---

> G7.5 人工门凭证：用户 2026-11-13 确认 Strict 模式与「不引入新问题」；本灰度为本地单实例，无生产部署/CI-CD 不可逆操作，阈值全部达标。
