# ANALYSIS: 045-upstream-sync

- **Req ID**: `045-upstream-sync-2026-12-19`
- **template-version**: `v1.0.0`
- **关联**: `@.devflow/045-upstream-sync-2026-12-19/00-strategy.md`、`@.devflow/memory/CONTEXT.md`

---

## 5 Whys 根因分析

**起点**：「继续同步上游更新到 web 端」+ 用户确认「沿用 044 口径（先检查点 + 全量跟随架构 + 保留隔离与 VIP 改造）」
**根因**：044 刚完成 67 提交同步后，上游又推进 60 提交/第二轮架构演进；dev-web 的分叉（不 merge、隔离补丁在平铺层）使每轮同步都要重新处理 import 路径与补丁迁移，架构越晚对齐成本越高。

1. **为什么能力差距又扩大？** → 上游 60 提交含 K线订单流/筹码、AI 分析面板、弹幕聊天室/公告、资金流向图等大中型功能，Web 端尚无。
2. **为什么没实时跟进？** → 上游同步是批次式人工分层（A/B/C/D），非自动 merge；044 批次刚于 12-13 完成。
3. **为什么人工成本高？** → 上游第二轮架构重构（Wails 9 域绑定、app.go 拆 9 域服务、前端巨型文件拆 composables）改变 import 路径，与 Web 隔离补丁（平铺 data 包）交织。
4. **为什么必须跟随架构而不是只搬功能？** → 044 教训（L-81）：并存桥接只能过渡；再跳过架构会形成第三次双分叉，后续成本不可逆。
5. **为什么现在做？** → 用户明确要求继续同步，且已确认沿用 044 口径。→ **结论：3-way 全量同步 + 域服务架构跟随 + 隔离/VIP/布局修复增量保留。**

## 用户故事

- **US-1**（P0）：作为 Web 端用户，我想用上 K线订单流/筹码分布、AI 分析面板、板块 tag、资金流向图等新能力，以便与桌面端体验对齐。
- **US-2**（P0）：作为多用户系统维护者，我想让上游第二轮架构重构（域绑定/域服务/composables 拆分）在 Web 端落地，以便后续同步不再重复桥接。
- **US-3**（P0）：作为维护者，我想让 022~044 用户隔离 + Web VIP 用户等级改造（d92c98e）在迁移后仍成立，以便同步不引入跨用户串味或 VIP 判定回退。
- **US-4**（P0）：作为维护者，我想让 044 修复的前端高度链（575b207）不被上游样式覆盖，以便行情页不再空白。
- **US-5**（P1）：作为维护者，我想让弹幕聊天室/公告频道在 Web 有可达路径（或明确登记不适用），以便能力集合差闭合。
- **US-6**（P1）：作为维护者，我想让桌面端零行为改动、wailsjs 生成物禁改，以便不破坏桌面构建。

## 验收准则（AC）

### AC-1 · 全量同步范围落地
- **Given** 上游 `b79d582..origin/dev` 共 60 提交 / 304 文件 / +49,694−33,491 行
- **When** 按 A/B/C/D 分层完成 3-way 同步（merge-base=`b79d582`）
- **Then** 每个文件落入四层之一且有逐文件处理记录，无「既未同步也无跳过理由」的孤儿文件
- **验证方式**: `04-wave-logs.md` 逐文件清单 + `git diff --stat`

### AC-2 · 编译门全绿
- **Given** 域服务拆分与 wailsjs 域命名空间 import 改变符号路径
- **When** 执行全量编译
- **Then** `go build ./...` 退出码 0，`go vet ./...` 无新增错误
- **验证方式**: 命令行实测（`BUILD_EXIT=0`）

### AC-3 · 隔离/VIP/布局增量不回退
- **Given** 022~044 隔离补丁 + d92c98e Web VIP 只认 users 表 + 575b207 高度链修复
- **When** 迁移到新域服务/前端结构
- **Then** 隔离守卫仍成立；Web VIP 判定未回退到桌面赞助码；行情页 pane 高度 >0 且快讯可见
- **验证方式**: 隔离测试 + `/sponsor/info` 实测 + playwright 截图（L-84 视觉验证）

### AC-4 · 四层能力集合差闭合
- **Given** 上游新增 handler / 路由 / bridge 方法 / 组件
- **When** 完成 Web 接线
- **Then** handlers→server→bridge→组件 集合差为 0，或登记为 Web 不适用（外部 WS、节日特效等）
- **验证方式**: 符号级集合差脚本 + `06-review.md`

### AC-5 · wailsjs 域 import alias 可达（新增风险 R1）
- **Given** 上游 `06628be`/`b441562` 迁移 151+ import 到 `wailsjs/go/<domain>` 域命名空间
- **When** Vite 构建
- **Then** 所有域 import 经 alias 解析到 bridge，无 "not exported"/模块解析失败；bridge 补齐缺失导出
- **验证方式**: 全量符号差扫描 + `vite build` 退出码 0

### AC-6 · 前端真实构建门（L-83）
- **Given** 本批前端改动 135 vue + 42 js + 25 ts
- **When** 执行 vite build
- **Then** 零编译错误并产出 dist（产物 hash 更新）
- **验证方式**: `node node_modules/vite/bin/vite.js build --outDir dist-build-045`

### AC-7 · 数据库与迁移安全（新增风险 R2）
- **Given** 上游新增 K线订单流明细缓存表与 gotdx 升级
- **When** Web 启动迁移
- **Then** 既有库可原地打开、新表创建成功、无锁冲突
- **验证方式**: Web 冷启动 + sqlite3 表清单核对

### AC-8 · 桌面端与生成物零改动
- **Given** 铁律要求桌面零改动、wailsjs 禁改
- **When** 同步 app.go 域拆分
- **Then** 桌面专用入口行为不变、`frontend/wailsjs/` 零 diff
- **验证方式**: `git diff --name-only -- frontend/wailsjs/` 为空 + 桌面入口审查

### AC-9 · VIP 赞助码服务端同步过滤（新增风险 R3）
- **Given** 上游 `df332f6` 启动时同步赞助码到广场服务端
- **When** Web 端接入
- **Then** Web VIP 判定仍只认 users 表，广场同步行为不成为 Web VIP 来源
- **验证方式**: `vipStatus.js`/`GetSponsorInfo` 源码审查 + `/sponsor/info` 冒烟

---

## 范围切分

### v1（本次必做）

- 60 提交全量 3-way 同步（架构层 + 功能层 + 前端层 + Web 接线层）
- 隔离补丁迁移到域服务结构；Web VIP/布局修复保留
- 编译/vite/隔离/集合差/视觉冒烟全过
- wailsjs 域 import alias 可达性验证

### v2（下一轮）

- 弹幕聊天室外部 WS 服务（需服务端可达，本批只落代码与 REST 代理）
- 圣诞特效视觉验收（12/24-26 节日窗口外）
- 前端依赖升级（md-editor-v3 v7 等，044 已登记推迟）

### out（永远不做）

- 桌面端行为改动
- `frontend/wailsjs/` 生成物手改
- 用户可见数据脱离 `user_id=0` 共享口径
- Web VIP 回退到桌面赞助码判定

## 非功能性需求

- **构建**：go build/vet 全绿；vite build 真实通过（L-83 强制）
- **安全**：角色唯一源 user_role.go；写类工具 fail-closed；ADMIN 路由不降级
- **视觉**：关键页面（行情/设置/首页）必须截图级验证（L-84）
- **可追溯**：逐文件处理记录 + 决策留痕 + LESSONS 沉淀

## 依赖与假设

- 上游 origin/dev 可访问（`5354b33` 已 fetch）
- GitNexus 1.6.12 已安装并建索引（后台进行中）
- Node 22 + chrome channel playwright 可用（044 已验证）
- 检查点 `23e91f9` 已固化，state 备份 `state.044-backup.json`

## 术语表

- **3-way 同步**：以 `b79d582` 为 merge-base 的 `git merge-tree --merge-base` + `git merge-file` 冲突解决法（L-80）
- **A/B/C/D 分层**：A=纯新增、B=Web 已有镜像、C=冲突需合并、D=Web 专用不改的上游改动
- **四层集合差**：handlers→server→bridge→组件 的符号可达性检查（纪律 1）
- **域绑定**：上游 Wails 按业务域拆分的 9 个服务对象（agent/stock/market/trade/...）
- **视觉验证**：以截图/getBoundingClientRect 判定用户可见性，不依赖 innerText（L-84）

## 需求完整性检查

- ✅ 用户故事 6 条覆盖 P0/P1
- ✅ AC 9 条均为独立段落 + Given/When/Then（G6 覆盖率基准）
- ✅ 术语表 5 项（≥3）
- ✅ 范围 v1/v2/out 三层齐全
- ✅ 新增风险 R1/R2/R3 均有对应 AC（AC-5/7/9）
