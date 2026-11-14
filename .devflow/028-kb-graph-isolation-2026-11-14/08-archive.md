# 028 批次归档：知识库图谱 4 项接线 + KB 私有隔离化

> 批次：028-kb-graph-isolation-2026-11-14
> 前置：027 已闭环（`6941a97` + `41e7adc`）
> 状态：✅ 已闭环（静态守卫 54/54 · 负向 22/22 · 实机 38/38 · UI 16/16）

---

## 1. 触发背景：实测推翻了记忆中的欠账数字

027 归档记录「013 — 24 项端点级三层接线欠账 + 16 项业务型假 stub」。028 入场先**实测核实**（不信文档）：

| 012 §3.4 登记项 | 012 记录 | 028 实测 |
|---|---|---|
| P1 端点级真实缺口 | 31 项 | **28/32 已在 017~021 批次补齐**（server + bridge + 前端三层齐备） |
| 真正剩余 | — | **知识库图谱 4 项**（`BuildKBGraph` / `GetKBGraph` / `GetKBGraphBuildStatus` / `DeleteKBGraph`） |
| 业务型假 stub | 16 项 | **11 项已修**；仍假 5 项且**前端零消费方** |

> ⚠️ 012 §3.4 表格实列 32 个能力名（分组行首数字合计 32，非标题的 31），本批按 32 计。

**5 项残留假 stub 判定**：`AddAllStockInfo` / `BatchDeleteAllStockInfo` / `CheckStockBaseInfo` / `DeleteAllStockInfo` / `DeleteStockChangeHistory`
- 桌面语义 = 拉全量 `stock_basic.json` + TDX 增量校准 + 清理历史；
- Web 端 `stock_basic` 是**共享型**（无 `user_id`，股票基础信息天然全局），不存在隔离语义；
- **前端零消费方**（`grep frontend/src/` 除 bridge 外 0 命中）→ 属桌面专用管理操作。
- **本批判定：不接**。bridge 内以显式注释块标注「桌面专用 · Web 不接」，
  **保留导出而非删除**（删除会一并削掉桌面端经 bridge 的调用路径，与「桌面端不改动」铁律冲突）。

---

## 2. 实施内容

### 2.1 存储层分片（新增 `backend/agent/knowledge_base_store.go`）

沿用 014 批次「用户画像」的文件型隔离先例：

```
UserRootDir(0)          = <RootDir>/                      （桌面端主路径，零影响）
UserRootDir(userID > 0) = <RootDir>/users/<userID>/       （Web 端按用户独立目录）
```

| 组件 | 改造前 | 改造后 |
|---|---|---|
| KB 元信息 | 进程内单例 map + 单一 JSON | `kbMetaStores map[uint]*kbMetaStore`（按 userID 分片） |
| 向量库 | 全局单例 | `kbVectorStores map[uint]*kbVectorStore` |
| collection 名 | `kb_<name>` | `kb_<name>`（userID=0）/ `kb_u<uid>_<name>`（userID>0） |
| 图谱文件 | 全局目录 | `UserRootDir(uid)/memory/.vectorstore/.kb_graph_<name>.json` |
| 图谱状态 key | `kbName` | `u<uid>:<kbName>` |
| 向量化状态 key | `kbName` | `u<uid>:<kbName>`（**本批新发现并修复**） |

**共享型判定不靠硬编码 userID，而靠系统内置 KB 名白名单**：
```go
var systemSharedKBNames = map[string]bool{ StockBasicInfoKBName: true }
func kbOwnerUserID(userID uint, kbName string) uint  // 共享 → 0；私有 → userID
```
理由：`A股基础数据` 由后台 `MaybeVectorizeStockData` 自动维护**公共市场数据**，
强制私有化会导致每个用户重复向量化同一批数据（**embedding 成本 ×N**）且语义错误。

### 2.2 可见性口径统一（私有优先 → 共享回落）

新增 **唯一口径来源** `resolveKBShardFor(userID, kbName)`：
```
① 先查 userID 自己的分片（私有 KB）
② 未命中且属系统内置共享 KB → 回落 userID=0 分片
```
读路径（`ListDocumentsInKBByUserID` / `ListDocumentsInKBPagedByUserID` / `SearchKnowledgeBaseByUserID`）与
写路径（`AddDocumentToKBByUserID` / `DeleteDocumentFromKBByUserID`）**全部改走该解析**。

> ⚠️ 改造前存在**读路径口径不一致**：共享 KB 在列表里可见，但文档列表/检索只查本人分片 → 读不到内容。本批统一。

### 2.3 共享 KB 只读（fail-closed）

| 操作 | 共享 KB | 用户私有 KB |
|---|---|---|
| 列表可见 | ✅ | ✅（仅本人） |
| 读 / 检索 | ✅ | ✅（仅本人） |
| 建图谱 | ✅（图谱也共享） | ✅（私有） |
| 写文档 / 删文档 | ❌ 数据层拒绝 | ✅ |
| 删除 KB | ❌ 数据层拒绝 | ✅ |
| 改 embedding 配置 | ❌（创建时绑定，不可改） | ✅ |

**拒绝发生在数据层**（不是只靠前端禁用按钮）—— 025 教训：路由层放行 ≠ 数据层拦住。
另：`CreateKnowledgeBaseByUserID` 拒绝创建系统保留名（避免写出第二份副本）。

### 2.4 图谱 4 项四层接线（013 欠账）

| 层 | 内容 |
|---|---|
| 存储层 | `BuildKBGraphByUserID` / `GetKBGraphByUserID` / `GetKBGraphBuildStatusByUserID` / `DeleteKBGraphByUserID`；旧签名保留为 `userID=0` 薄包装 |
| Handler | `internal/handlers/knowledge_base_handler.go`（**新增**，19 个 KB handler 全部真实化 + 图谱 4 项） |
| 路由 | `internal/webserver/server.go`：4 条新路由 `/knowledge-base/graph{,/build,/status,/delete}` |
| Bridge | `frontend/src/services/wails-bridge.js`：4 个新导出 |
| UI | `frontend/src/components/knowledge-base-manager.vue`：**新增「知识图谱」页签**（构建 / 状态轮询 / ECharts 力导向图 / 删除图谱） |

### 2.5 前端接线修复（本批新发现）

| 问题 | 现象 | 修法 |
|---|---|---|
| bridge 直接返回信封 | 组件拿到 `{code,message,data}` 而非数组 → `.filter`/`.map` 崩溃 | 新增 `kbData()` 统一解包 + `code!=0` 转异常 |
| 字段名不一致 | handler 收 `kbName`/`content`，bridge 发 `name`/`text` → 参数全丢 | bridge 按 handler 契约重发（`kbName`/`content`/`source`） |
| AI 服务形状不一致 | 桌面 `KBAIServiceOption{id}` vs Web `AIConfig{ID}`（无 json tag → 大写） | bridge 归一 `cfg.id ?? cfg.ID` |
| 建库丢参 | 组件传 4 参，bridge 只转发 2 参 → **embedding 配置被丢** | Web 分支补齐 `aiConfigId` + `embeddingModel` |

> ⚠️ 桌面端 `CreateKnowledgeBase` 的 4 参转发**刻意不改**（铁律：桌面端不改动），
> 该桌面侧缺陷（建库时丢弃用户选择的向量服务）已登记为遗留项。

---

## 3. 验证结果

| 验证 | 脚本 | 结果 |
|---|---|---|
| 静态守卫（正向） | `guard_check.py` | **54/54 PASS** |
| 负向验证 | `negative_check.py` | **22/22 PASS**（10 破坏用例 + 10 恢复校验 + 基线 + 收尾） |
| 实机 API（双用户） | `live_check.py` | **38/38 PASS**（1 SKIP：embedding 供应商 404，环境限制） |
| 实机 UI（Playwright） | `ui_check.js` | **16/16 PASS** |

### 3.1 实机验证覆盖（AC1~AC6）

- **AC2** KB 列表/创建/删除/搜索/分页文档真实可用（非占位）
- **AC3** 用户 B 对 A 的 KB：列表不含 / 读元信息失败 / 读文档失败 / 检索失败 / 写失败 / 删文档失败 / 删 KB 失败 / 建图谱失败 / 读图谱失败 / 读图谱状态为 null —— **10 项全隔离**
- **AC4** 桌面端全局分片（`userID=0`）未被 Web 流程写入
- **AC5** A/B 的 `.kb_meta.json` 落在各自 `users/<uid>/memory/.vectorstore/` 目录（物理分离）
- **AC6** 向量化状态跨用户不可见
- **UI 闭环** 点击「构建图谱」→ `POST /knowledge-base/graph/build` → **200**

### 3.2 负向验证发现的真实守卫弱点

**N4 用例抓出 G1.2 是假 PASS**：原断言用全文件子串 `"UserRootDir(userID)" in store`，
而同文件的 `kbVectorStoreDirForUserID` 也调用了同名函数 → 破坏 `kbMetaPathForUserID` 仍判绿。
已收紧为**函数体级**判定（`func_body` 提取 + 断言）。

> 这正是 L-36/L-45「同族调用逃逸」的又一实例：**子串定位必须落到具体函数体**。

---

## 4. 本批不做 / 遗留

| 项 | 状态 | 说明 |
|---|---|---|
| Web 端**文件批量导入** | ❌ 未接 | 桌面走原生文件选择器 + 本地路径；Web 需 multipart 上传端点 + 浏览器文件选择改造。本批仅把占位提示改清楚（引导用「手动录入」），**登记为遗留** |
| 桌面端 `CreateKnowledgeBase` 丢 embedding 配置 | ❌ 未修 | 铁律「桌面端不改动」，留待桌面端专项批次 |
| 5 项股票基础信息假 stub | ✅ 已定性 | 桌面专用，前端零消费方，不接 |
| 长期记忆 `qa_history` 业务语义 | ❌ 未动 | 本批只做**存储隔离**（防跨用户可见），不改记忆业务逻辑 |
| `chat_memory` / `prompt_templates` / `signal_record` | ❌ 未动 | 需产品决策（027 已排除） |

---

## 5. 提交与产物

**提交**：`b65653c`（`dev-web` 分支，21 个文件，+3635/-429；已用 `git log` 实测确认）。

| 产物 | 路径 |
|---|---|
| 方案设计 | `.devflow/028-kb-graph-isolation-2026-11-14/00-design.md` |
| 静态守卫 | `.../guard_check.py` |
| 负向验证 | `.../negative_check.py` |
| 实机验证 | `.../live_check.py` |
| UI 验证 | `.../ui_check.js` |
| 归档 | `.../08-archive.md` |

**本批代码改动**：
```
新增  backend/agent/knowledge_base_store.go
新增  internal/handlers/knowledge_base_handler.go
修改  backend/agent/knowledge_base.go            （分片 + 口径统一 + 状态分片）
修改  backend/agent/knowledge_graph.go           （图谱 4 项 userID 化）
修改  backend/agent/knowledge_base_unified.go    （统一检索 userID 化）
修改  backend/agent/stock_basic_info_kb.go       （系统共享 KB 固定走 userID=0）
修改  internal/handlers/web_handler.go           （删 19 个占位 stub）
修改  internal/webserver/server.go              （15 条 KB 路由真实化 + 4 条图谱路由）
修改  frontend/src/services/wails-bridge.js      （11 个 KB 函数重写 + 4 个图谱导出）
修改  frontend/src/components/knowledge-base-manager.vue（图谱页签 + 共享只读交互）
修改  main.go                                    （027 遗留：logger 编译错误修复）
修改  .gitignore                                 （/memory/ + /users/ 运行时目录忽略）
```

---

## 6. 本批新增教训

- **L-56 存储型数据隔离要看「内存态副产物」**：只分片落盘的元信息不够，
  同批的**内存 map**（向量化状态）也必须带 userID 前缀，否则跨用户泄露进度。
- **L-57 列表可见 ≠ 内容可读**：共享数据「列表里出现」与「读得到内容」是两条独立路径，
  必须逐条走同一份分片解析（`resolveKBShardFor`），否则出现「看得见、点不开」。
- **L-58 守卫的全文件子串断言会被同族函数逃逸**：断言必须落到**具体函数体**；
  负向验证是唯一能暴露这类假 PASS 的手段。
- **L-59 前端「信封 vs 裸数据」是隐式契约**：后端统一 `{code,message,data}` 后，
  bridge 必须显式解包，否则组件拿到信封对象 → `.filter/.map` 静默失效。
- **L-60 桌面/双端共用同一个 bridge 文件**：Vite alias `../../wailsjs/go/main/App`
  实际指向 `src/utils/wails-bridge.js` → `export * from '../services/wails-bridge.js'`；
  改错文件 = 改了空气。动手前先确认 alias 链。
