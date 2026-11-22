# 039 — Phase 5 测试报告（Lean，含 039b/039c/039d）

## 静态守卫 `guard_check.py` — PASS 22/22
- 20 个菜单项 group/label 逐项断言 ✅（含 039b 后的最终归属）
- 负向1：复盘策略组固定 5 成员（计划/复盘/晨报/回测/回测统计）✅
- 负向2：研究分析组固定 研究/知识库 ✅
- 负向3：智能工具组固定 信号监控/画像 ✅
- 负向4：桌面端 App.vue 无本批次标记 ✅

## 守卫负向验证（人为破坏必须 FAIL，六条纪律第 4 条）
- 破坏 fund group → GUARD FAIL(2) ✅
- 破坏 userProfile group → GUARD FAIL(3) ✅
- 恢复后复跑 → PASS ✅

## 浏览器实测（playwright + chrome channel，5173 dev server）
- 新注册普通用户 u03917…，`/#/home` 实取 n-menu 结构：
  - (独立项) 首页(active)
  - 行情交易：自选/行情/K线/合约/政策/龙虎
  - 复盘策略：计划/复盘/晨报/回测/回测统计
  - 研究分析：研究/知识库
  - 智能工具：信号监控/画像
  - 系统：设置/关于
- 与设计一致 ✅。基金未显示=新用户 enableFund 未开启（fundOnly 既有逻辑）；游资未显示=adminOnly（普通用户），均为既有可见性行为非本批缺陷。
- 截图：`C:/tmp/check039.png` 侧边栏分组渲染正常，无排版异常。
- 控制台仅 1 条资源 404（与本批无关的静态资源），无页面错误。

## 遗留
- dist 重建中（后台任务 4qyl9o），完成后按既定流程换盘 `mv dist dist-old-039 && cp -r C:/tmp/dist-039 dist`。

## 039c 追加验证
- 静态守卫升级至 25 项断言（20 项 group/label + 5 项组成员负向）→ PASS 25/25。
- 新增负向「行情交易组不得混入资讯/配置项」：人为把 policyNews 塞回行情交易 → GUARD FAIL(3)（group 断言 + 研究分析组成员异常 + 行情组混入告警）→ 恢复 PASS ✅（证明负向非恒真）。
- 浏览器实测（5173 playwright，普通用户）：行情交易=自选/行情/K线/合约/龙虎；复盘策略=计划/复盘/晨报/回测/回测统计；研究分析=研究/知识库/政策；智能工具=信号监控/画像；系统=设置/关于（用户管理/游资因 adminOnly 对普通用户隐藏，基金因 enableFund 未开启隐藏，均既有逻辑）。
- dist 重建 7m22s 并换盘（备份 dist-old-039c）。

## 039d 追加验证
### 静态守卫 24/24 PASS
- 18 项 group/label 断言 + 6 项组成员/重复入口负向。
- 新增负向「policyNews / lhbHotMoney 是行情页内 tab 的重复入口，不得作为一级菜单项」→ 人为把 lhbHotMoney 塞回侧栏 → GUARD FAIL(2)（行情组成员异常 + 重复入口告警）→ 恢复 PASS ✅。

### 重复入口事实核验（源码级）
- `market.vue:614-616`：`<n-tab-pane name="政策新闻"><PolicyNewsList/></n-tab-pane>` ← 与菜单 /policy-news 同组件。
- `market.vue:910-912`：`<n-tab-pane name="游资动向"><LhbHotMoneyDaily /></n-tab-pane>` ← 与菜单 /lhb-hot-money 同组件。
- `market.vue:907-909`：`<n-tab-pane name="龙虎榜"><LongTigerRankList /></n-tab-pane>`（行情页内第三份龙虎内容）。
- 桌面端 `App.vue` 一级菜单仅「市场行情」，无 policyNews/lhbHotMoney/hotMoneySeats。

### 运行时（playwright，5173）
- 行情页实际 tab 列表含：政策新闻 / 龙虎榜 / 游资动向（23 个 tab 全量枚举）。
- 点击「政策新闻」→ 部门面板(全部部门) ✓ + 关键词搜索历史政策 ✓；点击「游资动向」→ 龙虎榜席位明细 ✓；点击「龙虎榜」→ 榜单 ✓。
- 删除菜单项后：
  - 侧栏 16 项（首页/自选/行情/K线/合约/计划/复盘/晨报/回测/回测统计/研究/知识库/信号监控/画像/设置/关于），hasPolicy=false、hasLhb=false ✅
  - 功能零丢失：`/#/policy-news` 直达 → 部门面板 ✓；`/#/lhb-hot-money` 直达 → 席位明细 ✓
- 截图：C:/tmp/check039d.png（侧栏）、C:/tmp/check039_market_policy.png、C:/tmp/check039_market_lhb.png（行情页内 tab 渲染）。

### 构建
- dist 重建 11m04s 并换盘（备份 dist-old-039d）。
