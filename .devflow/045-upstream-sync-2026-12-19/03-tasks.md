# TASKS: 045-upstream-sync（DAG / Wave）

- **Req ID**: `045-upstream-sync-2026-12-19`
- **执行顺序**: W0（架构层）→ W1（Go 功能/隔离补丁）→ W2（Web 接线）→ W3（前端）→ W4（视觉/交付）

---

## 执行顺序

```
W0 ──> W1 ──> W2 ──> W3 ──> W4
 (依赖: W1 依赖 W0 的包路径；W2 依赖 W1 的 Go 符号；W3 依赖 W2 的 bridge 导出；W4 依赖全量)
```

## 任务清单

### Wave 0 — Go 架构层（域服务拆分 / 包路径）

- **T-001** [P0] 以 `b79d582` 为 merge-base 执行 3-way merge（`git merge-tree --write-tree` + `git merge-file` 冲突解决），锁定 105 冲突分类（92 content / 13 modify-delete）。依赖：无。AC：AC-1。
- **T-002** [P0] 裁决 Go 侧冲突：保护项（隔离 `user_filter`/`data_tools_*`、Web VIP `sponsor_vip`、布局无关 Go 文件）优先 ours；纯架构/功能优先 theirs。依赖：T-001。AC：AC-1/3。
- **T-003** [P0] 域服务拆分落地（app.go → 9 域服务 + 子文件）；桌面专用入口行为审查。依赖：T-002。AC：AC-2/8。
- **T-004** [P0] Wave 0 编译门：`go build ./...` + `go vet ./...`。依赖：T-003。AC：AC-2。

### Wave 1 — Go 功能层 / 隔离补丁

- **T-005** [P1] 带 K线订单流/筹码分布（明细缓存表 + 动态大单阈值 + gotdx 升级）与 AI 工具扩展；Web Migrate 支持新表。依赖：T-004。AC：AC-7。
- **T-006** [P0] 隔离补丁迁移到新包结构核验：`ApplyUserFilter`/`data_tools_cache`/`data_tools_wrapper`/`mcp_redact`/`admin_guard`；负向测试。依赖：T-004。AC：AC-3。
- **T-007** [P0] Web VIP 口径保护：`sponsor_vip.go` 冲突裁决保留 d92c98e（users 表判定），过滤 df332f6 赞助码同步成为 VIP 来源。依赖：T-004。AC：AC-9。
- **T-008** [P0] Wave 1 编译门 + 隔离测试。依赖：T-005/006/007。AC：AC-2/3。

### Wave 2 — Web 接线层

- **T-009** [P1] 四层集合差（handlers→server→bridge→组件）脚本扫描新增符号；补齐 REST 路由与 bridge 导出（含新功能可达）。依赖：T-008。AC：AC-4。
- **T-010** [P1] 新功能 Web 可达性：K线订单流/筹码、AI 面板、公告/弹幕（不可达登记 v2）；权限档按读 protected/写 AdminRequired。依赖：T-009。AC：AC-4。
- **T-011** [P0] Wave 2 编译门。依赖：T-010。AC：AC-2。

### Wave 3 — 前端层

- **T-012** [P0] 前端同批合并；域命名空间 import（`wailsjs/go/<domain>`）alias 解析验证；集合差补 bridge 导出。依赖：T-011。AC：AC-5。
- **T-013** [P0] 保护项核验：044 高度链（WebAppShell 全局 scrollbar / market-page-card / pane overflow）不被上游样式覆盖；菜单口径不变。依赖：T-012。AC：AC-3。
- **T-014** [P0] 真实 `vite build`（dist-build-045），零错误。依赖：T-013。AC：AC-6。

### Wave 4 — 视觉 / 交付

- **T-015** [P0] playwright(chrome) 截图冒烟：行情快讯/政策新闻（L-84）、首页、设置；JS 错误检查（新功能 WS 不可达为噪音可登记）。依赖：T-014。AC：AC-3。
- **T-016** [P0] Web VIP /sponsor/info 实测（0→inactive、置 2→active）。依赖：T-014。AC：AC-9。
- **T-017** [P0] dist 换装 + go-stock-web-045.exe 重建 + 冷启动 DB 迁移验证。依赖：T-015/016。AC：AC-7。
- **T-018** [P0] 精确清单提交（git add -- 逐文件；禁 -A/stash）+ 产物归档。依赖：T-017。AC：AC-1。

## 状态字段说明

`[ ]` 未开始 / `[~]` 进行中 / `[x]` 完成 / `[-]` 阻塞（记入阻塞日志）。

## 阻塞日志

- GitNexus 索引重建被 safe-delete 钩子拦截（428 文件批量删除超阈值）→ 已降级为符号差脚本，不阻塞（R5 已登记）。

## Fix 任务（来自 REVIEW / INTEGRATION）

（待 Phase 6 三层审查后填写）
