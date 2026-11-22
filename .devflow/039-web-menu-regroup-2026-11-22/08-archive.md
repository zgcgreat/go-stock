# 039 — Phase 8 归档（Lean，含 039b）

## 批次结论（039d 定稿）
Web 端菜单分组定稿：
- 首页（独立）
- 行情交易：自选/行情/K线/合约/基金
- 复盘策略（原「计划复盘」更名）：计划/复盘/晨报/回测/回测统计
- 研究分析：研究/知识库
- 智能工具：信号监控/画像
- 系统：设置/关于/用户管理(admin)/游资(admin)
- 下线的一级菜单项：政策、龙虎（= 行情页内 tab 重复入口，内容保留在行情页内）

## 关键决策
- ADR-1 只改 mainTabs.group + GROUP_ORDER，路由/可见性/事件零改动。
- ADR-3 「计划复盘」→「复盘策略」（用户口径，回测纳入）。
- ADR-4 画像→智能工具（user-profile.vue 实读=AI 偏好学习注入 Agent，非研究）。
- ADR-5 行情交易组只保留市场数据+交易品种，资讯文本(政策)与后台维护(游资名录)不混入。
- ADR-6 系统组=配置与管理（设置/关于/用户管理/游资名录）。
- ADR-7 删除重复入口「政策」「龙虎」而非为其造分组；路由与页面保留，URL 直达可用（实测渲染完整）。
- ADR-8 游资保留为一级菜单并归系统（删则 HotMoneySeatsManager 在 Web 无宿主→功能不可达）。
- 依据=逐页实读组件语义（PromptBacktest/RecommendBacktestStats/user-profile/PolicyNewsList 等），非凭菜单名猜测。

## 验证证据
- 静态守卫 PASS 25/25 + 三轮人为破坏 FAIL 负向验证（含「行情组混入资讯/配置项」负向）。
- playwright 实测 5173（chrome channel）：菜单结构与设计一致，截图 C:/tmp/check039.png。
- dist 重建 2m20s 并换盘（备份 dist-old-039）。

## LESSONS（已入库项目记忆）
- L-A 菜单分组不能凭标签名判断归属，必须实读页面组件真实功能再定组（回测=策略验证、画像=AI 偏好学习，与直觉命名相反）。
- L-B **先问「它是不是别处的重复入口」，再谈归属分组**——本次连续三轮都在给重复入口（政策/龙虎=行情页内同组件 tab）找分组，被用户三次纠正后才定位根因；查证手段=源码 grep 同一组件 + 运行时枚举行情页 tab + git 追溯引入 commit。

## 范围与影响
- 改动文件：frontend/src/components/layout/WebLayout.vue（group 字段 9 处 + GROUP_ORDER 1 处 + 注释）。
- 桌面端零改动（铁律）。035 信号监控菜单、038 AI 菜单下线均未回退。
- 磁盘 dist 已更新（新 index.html hash：index-mJ2HgX6Q.js）；8080(main.exe) 未触碰，5173 dev server 未触碰。
