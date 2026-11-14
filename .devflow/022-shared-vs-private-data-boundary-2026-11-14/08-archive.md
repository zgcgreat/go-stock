# 022 归档：用户隔离边界修正 —— 私有才隔离，共享只存一份

- 批次：022-shared-vs-private-data-boundary-2026-11-14
- 触发：用户指示「**只有用户私有数据才做隔离，所有用户都能看到的数据就只存一份**」
- 状态：已完成（功能实现 + 验证全绿），提交哈希见 `git log` 提交信息 `feat(web): 022 ...`

---

## 1. 本批做了什么

把「共享 vs 私有」的边界从**隐含在复制逻辑里**改成**显式的数据模型语义**：

| 维度 | 改造前 | 改造后 |
|---|---|---|
| 读路径 | 新用户拿共享配置的 **ID=0 内存副本**；有私有配置的用户**看不到**共享配置 | `ListAIConfigsForUser` = **私有 + 共享回落**，共享配置以**真实 ID** 返回 |
| 写路径 | 保存设置时，ID 不在本用户集合内的配置一律 `Create` → **每保存一次复制一份共享配置** | 共享行**只读**：未变则跳过（幂等），有变更则落**私有覆盖行**；删除只作用于私有行 |
| 运行时解析 | `NewDeepSeekOpenAi` 固定查 `user_id=0` → 用户私有配置**永远解析不到** | `ResolveAIConfigForUser`：**私有优先 → 共享回落**（唯一口径） |
| 存量数据 | `user_id IS NULL` 的共享配置查不到；70 行软删残留堆积 | NULL 归一 + 软删残留收敛 + **引用重写** |

**021 遗留①（私有配置运行时不可解析）与遗留②（NULL 导致全局配置查不到）均已关闭。**

---

## 2. 改动文件（10 个源码 + 4 个批次产物）

| 文件 | 改动 |
|---|---|
| `backend/data/ai_config_sharing.go` | **新**：`ListAIConfigsForUser` / `ResolveAIConfigForUser` / `SharedAIConfigsByID` / `aiConfigContentEqual` / `aiConfigFingerprint` |
| `backend/data/ai_config_migration.go` | **新**：`MigrateSharedAIConfigData`（NULL 归一 + 重复收敛 + 引用重写） |
| `backend/data/settings_api.go` | `GetSettingConfigByUserID` 去掉共享复制分支；`updateAiConfigsByUserID` 加共享行保护；新增 `saveAIConfigOverride` |
| `backend/data/openai_api.go` | `NewDeepSeekOpenAi` 按 uid 解析（私有优先 → 共享回落），Web 端设置项改用用户私有配置 |
| `internal/handlers/stock_ai_cron_handler.go` | `buildStockAnalysisParams` 与运行时同口径（私有优先 → 共享回落）；`ExportConfigHandler` 用未门控列表 |
| `internal/handlers/setting_handler.go` | `GetAppConfig` 的 AI 配置列表不受 `openAiEnable` 门控（防保存清空） |
| `internal/handlers/ai_handler.go` | `GetAIConfigs` 走 `ListAIConfigsForUser` |
| `internal/migrations/web_migrations.go` | 调用新迁移 |
| `main.go` | 调用新迁移（桌面侧，与 Web 共用同一 stock.db） |
| `frontend/src/components/ai-config-manager.vue` | 新增「归属」列（共享/我的），共享行的编辑/删除**禁用**，复制可用；页面说明补充共享语义 |

批次产物：`.devflow/022-shared-vs-private-data-boundary-2026-11-14/{00-design.md, 08-archive.md, guard.py, negative_check.py}`

---

## 3. 验证结果

| 项 | 结果 |
|---|---|
| `go build ./web/` | exit 0 |
| `go build .`（桌面根包，main.go 改动后） | exit 0 |
| `gofmt -l` / `go vet` | 0 问题 |
| vite build | exit 0，主 chunk `index-Dcoi068W.js` |
| **静态守卫** | **20/20 PASS** |
| **负向验证** | **7/7 真实 FAIL**（7 处人为破坏全部被守卫击中） |
| **实机（8084，双用户）** | **17/17 断言 PASS** |
| **Playwright UI** | ROWS=9、归属列=「共享」、编辑/删除 `disabled=true`、复制可用、**pageerror 0** |
| 存量迁移 | `ai_config` **89 → 24 行**（19 存活 + 5 行不可见残渣），**引用重写 2 处**，无悬空引用 |

实机关键断言（节选）：
- A 与 B 看到**同一份**共享配置（IDs 完全一致：1,2,4,5,6,7,8,9,10）
- 共享配置带**真实主键**（不再是 ID=0 的空壳）→ 选中也真的能用
- 响应只出 `apiKeyConfigured` 布尔位，**apiKey 明文不出响应体**
- B **看不到** A 的私有配置（隔离）
- **连续 3 次保存设置，`ai_config` 行数不增长**（before=25 after=25）→ 复制机制已消除
- A 的定时任务 `aiConfigId=385`（A 的私有配置）；B 的定时任务 `aiConfigId=1`（共享配置，**不引用 A 的私有**）

---

## 4. 沉淀的教训

- ⚠️ **L-29｜「只存一份」的判据必须落在写路径幂等上**。只改读路径（回落）不够：写路径若把「不在本用户集合里的 ID」一律当新建，保存一次就复制一份。**读路径与写路径必须同一口径**。
- ⚠️ **L-30｜软删残留让"重复"在 ORM 视角里完全不可见**。GORM 默认过滤 `deleted_at`，所以 SQL 直查看到「89 行、80 行重复」，GORM 侧却只有 19 行干净的存活数据。**统计重复必须 Unscoped**，否则收敛逻辑看起来"生效了"其实一行没动。
- ⚠️ **L-31｜守卫断言必须剥注释后判定**。本轮负向验证实测：4/7 用例因注释里残留旧写法文本而假 PASS（G07/G05/G01/G18 全部中招）。加入 `strip_go_comments` 后 7/7 真实 FAIL。
- ⚠️ **L-32｜子串定位会误命中**。`Delete` 是 `DeletedAt` 的子串 → 顺序断言必须用完整调用模式 `Delete(&AIConfig{})`，不能用裸 `Delete`。
- ⚠️ **L-33｜本机 Python 运行时 shim 与 `os.path` 组合存在确定性互作**（`os.path.dirname` 抛 `AttributeError: module 'os' has no attribute 'dirname'`）。表现为：同一表达式在 `-c` 模式正常、在脚本里稳定失败。**本仓脚本一律用字符串拼路径，不依赖 os.path**。
- ⚠️ **L-34｜读被功能开关门控、写不被门控 = 保存即清空私有数据**。`openAiEnable=false` 的用户读回来的 `aiConfigs` 为空 → 保存设置时 `updateAiConfigsByUserID` 收到空列表 → 该用户的私有 AI 配置被整体删除。**管理面读路径必须与写路径同口径**（本批已用 `ListAIConfigsForUser` 统一）。

---

## 5. 边界与遗留

- **不跨用户合并同内容行**：私有配置与共享配置即便内容一致也各自保留（私有那份带用户自己的凭据，合并会抹掉用户私有数据）。
- **5 行不可见残渣**：014 时代软删残留中「无存活等价物」的一组各留 1 行 keeper，保证外键 ID 可达、不产生新悬空引用；对 GORM 查询不可见，不影响功能。
- **迁移在桌面 / Web 两侧都执行**（共用同一 stock.db），否则数据状态随启动顺序漂移。
- **`chat_memory` 的 NULL 行刻意不归一**：那是 Web 早期漏写 `user_id` 的**用户私有**对话历史，归 0 会变成全局数据（桌面语义不过滤 → 越权）。宁可保持不可见，也不制造越权面。
- **跨重启/多实例**：共享配置是库内单份，无实例级同步问题；但进程内缓存（如 Agent 工具链的 AI 配置快照）本批未涉及。
- **桌面端**：`NewDeepSeekOpenAi` 的 `userID==0` 分支行为**完全不变**（仍走 `GetSettingConfig()` 全局语义）。

---

## 6. 后续建议

- 013（24 项端点级三层接线欠账 + 16 业务型假 stub）、014（组件级大改）仍未推进。
- 本批确立的分类原则（私有才隔离 / 共享只存一份）应作为后续新增表的**准入判据**：新增表前先判定性质，共享类一律不加 `user_id`。
