# 028 批次设计：知识库图谱 4 项接线 + KB 私有隔离化

> 批次：028-kb-graph-isolation-2026-11-14
> 前置：027 已闭环（`6941a97`）。本批由「013 欠账实测核实」触发。

---

## 0. 触发背景：实测推翻了记忆中的欠账数字

027 归档时记录「013 — 24 项端点级三层接线欠账 + 16 业务型假 stub」。028 入场先做**实测核实**（不信文档），结论：

| 012 §3.4 登记项 | 012 记录 | 028 实测 |
|---|---|---|
| P1 端点级真实缺口 | 31 项 | **28/32 已在 017~021 批次补齐**（server+bridge+前端三层齐备） |
| 真正剩余 | — | **知识库图谱 4 项**（`BuildKBGraph`/`GetKBGraph`/`GetKBGraphBuildStatus`/`DeleteKBGraph`） |
| 业务型假 stub | 16 项 | **11 项已修**；仍假 5 项且**前端零消费方** |

> ⚠️ 012 §3.4 表格实列 32 个能力名（分组行首数字合计 32，非标题的 31），本批按 32 计。

**5 项残留假 stub 判定**：`AddAllStockInfo` / `BatchDeleteAllStockInfo` / `CheckStockBaseInfo` / `DeleteAllStockInfo` / `DeleteStockChangeHistory`
- 桌面语义：`data.NewStockDataApi()` 增删 `AllStockInfo`；`data.NewStockChangeHistoryService().DeleteOldData(days)` 清历史；`CheckStockBaseInfo` 拉全量 `stock_basic.json` 并用 TDX 增量校准。
- Web 端 `StockBasic` 表**无 user_id**（共享型，股票基础信息天然全局）。
- **前端仅 bridge 死导出，`grep frontend/src/` 无任何组件调用** → 属桌面专用管理操作，Web 端无 UI 入口。
- **本批判定：不接**。理由见 §5。

---

## 1. 现状实测（图谱 4 项）

### 1.1 底层已就绪
`backend/agent/knowledge_graph.go`：
```
140: func BuildKBGraph(kbName string, aiConfigID uint) error
179: func GetKBGraph(kbName string) (*KBGraph, error)
200: func GetKBGraphBuildStatus(kbName string) *KBGraphBuildStatus
211: func DeleteKBGraph(kbName string) error
```
`backend/agent/knowledge_base.go` 亦有 `KnowledgeBaseApi` 的同名 4 个方法（`:244/:249/:254/:259`），二者共用同一实现。

### 1.2 Web 端三层全缺
- `internal/handlers/`：**无任何 KBGraph handler**（`grep -rn "KBGraph" internal/handlers/` = 0 命中）
- `internal/webserver/server.go`：**无 KBGraph 路由**
- `frontend/src/services/wails-bridge.js`：**无 KBGraph 导出**
- 前端消费位：**无**（`knowledge-base-manager.vue` 零 `Graph` 引用）

### 1.3 KB 整体在 Web 端为「暂未启用」占位
`internal/handlers/web_handler.go:2144-2219` 共 19 个 KB handler，其中 8 处显式 `code:1 "知识库功能需要 chromem-go 向量数据库支持，Web端暂未启用"`，`ListKnowledgeBases` 直接返回空数组。

**但前端有完整消费方**：
- `frontend/src/components/knowledge-base-manager.vue`（`:760` import、`:1163` 调用 `ListKnowledgeBases()`）
- 路由 `frontend/src/router/router.js:22/:54`
- 菜单 `frontend/src/components/layout/WebLayout.vue:293`

→ **用户在 UI 上点得到知识库，点了就是「暂未启用」**。这不是「不存在」，是「存在但空壳」。

### 1.4 技术可行性
- `github.com/philippgille/chromem-go v0.7.0` **已在 go.mod:46**
- `initLongTermMemoryStore()` 用 `chromem.NewPersistentDB(storePath, false)`，目录不存在时自动创建
- → **「暂未启用」是未接线，不是技术阻碍**

---

## 2. 核心问题：KB 隔离模型缺失

### 2.1 现状：完全无隔离
| 维度 | 现状 | 证据 |
|---|---|---|
| 元信息存储 | 进程内**单例** map + 单个 JSON 文件 | `kbMetaOnce`/`kbMetaMu`/`kbMetaPath`/`kbMetaInMemory`（`knowledge_base.go:105-111`）|
| 元信息路径 | 全局 | `filepath.Join(rootDir, memoryDirName, vectorStoreDirName, kbMetaFileName)`（`:231`）|
| 向量库 | 全局单例 | `longTermMemoryDB`/`longTermMemoryColl`（`long_term_memory.go:92-93`）|
| collection 名 | 无用户前缀 | `kbCollectionName(name) = kbNamePrefix + name`（`:274`）|
| 图谱文件路径 | 全局 | `kbGraphFilePath` → `deepAgentRootDir()`（`knowledge_graph.go:231`）|
| 列表接口 | 返回全量 | `ListKnowledgeBases()` 遍历 `kbMetaInMemory` 无过滤（`:419-425`）|
| KB/图谱/长期记忆中的 userID | **零命中** | `grep -n "userID\|UserID\|user_id" backend/agent/knowledge_graph.go backend/agent/knowledge_base.go` = 0 |

### 2.2 引用面（改造工作量）
`kbMeta*` 单例符号共 **98 处引用**，跨 3 文件：
```
74  backend/agent/knowledge_base.go
 9  backend/agent/knowledge_graph.go
15  backend/agent/stock_basic_info_kb.go
```

### 2.3 桌面端一致性
`git show origin/dev:backend/agent/knowledge_graph.go` → `kbGraphFilePath` 与本地**完全一致**（同样用 `deepAgentRootDir()`）。上游桌面端是单用户，天然无隔离需求。
→ **隔离改造只影响 Web 端，桌面端必须零影响**。

---

## 3. 用户决策（已确认）

**知识库（含用户上传文档）在 Web 多用户下按用户私有隔离。**

推论：KB 元信息、向量 collection、图谱文件三者都必须按用户分离。

### 3.1 但存在一类例外：系统内置共享 KB

**实测发现**（`backend/agent/stock_basic_info_kb.go`）：
```go
const StockBasicInfoKBName = "A股基础数据"   // :26
```
- 用途：**公司基础资料、季度财务、机构预测**等**公共市场数据**的向量化库
- 由后台 `MaybeVectorizeStockData`（`:83` goroutine）自动写入，**用户不参与**
- `ensureStockBasicInfoKB()`（`:172`）自动创建
- 前端**零引用**（`grep "A股基础数据" frontend/src/` = 0）

**若强制私有化 → 每个 Web 用户一份"A股基础数据"KB**：
- 重复向量化同一批公共数据 → **embedding 成本 ×N**（真金白银）
- 语义也不对：这是公共市场数据，本就应所有人共享

→ **必须区分两类 KB**：

| KB 类别 | 归属 | 存储 | 用户可见性 |
|---|---|---|---|
| **系统内置共享型**（当前仅 `A股基础数据`） | `userID=0` 全局 | 全局目录（桌面端主路径） | 所有用户可见（只读） |
| **用户自建型**（用户通过 UI 创建） | `userID=用户` | `UserRootDir(userID)/memory/vector_store/` | 仅本人可见 |

**判定规则**：`StockBasicInfoKBName` 这类**系统常量 KB 名**走共享路径；其余用户自建 KB 走私有路径。
实现上以「KB 名是否在系统内置白名单」判定，而非硬编码 userID。

> ⚠️ 这与铁律「共享型 → `user_id=0` 物理只存一份，用户只读引用」完全一致。

### 3.2 共享 KB 的可见性（用户已确认）

**共享 KB 在所有用户的列表中可见，但只读。**

| 操作 | 共享 KB | 用户私有 KB |
|---|---|---|
| 列表可见 | ✅ | ✅（仅本人） |
| 读取 / 搜索 | ✅ | ✅（仅本人） |
| 建图谱 | ✅（图谱文件也共享） | ✅（私有） |
| 删除 | ❌ 拒绝 | ✅（仅本人） |
| 改 embedding 配置 | ❌ 拒绝 | ✅（仅本人） |

实现要点：
- `ListKnowledgeBasesByUserID(userID)` → 返回 **私有 KB + 共享 KB**（共享的标记为只读）
- `KnowledgeBaseInfo` 增字段 `IsShared bool`（json: `isShared`），前端据此禁用删除按钮
- 删除/改配置路径需加**归属校验**：共享 KB 的写操作直接拒绝（fail-closed）
- ⚠️ 与 025 批次 Agent 工具层门控同构：路由层放行 ≠ 工具层放行

---

## 4. 设计方案

### 4.1 核心思路：沿用 014 批次「用户画像」的文件型隔离先例

`backend/agent/user_profile_learner.go:79` 已建立先例：
```go
primary = filepath.Join(UserRootDir(userID), "memory", "user_profile.md")
```
- `UserRootDir(0)` = `RootDir()`（桌面端主路径，**历史数据零影响**）
- `UserRootDir(userID>0)` = `RootDir()/users/<userID>/`

→ **KB 走同一范式**：`UserRootDir(userID)/memory/vector_store/`。

### 4.2 存储层改造

#### D1. `kbMeta` 单例 → 按用户分片
```
现状：kbMetaInMemory map[string]*KnowledgeBaseInfo  + 单一 kbMetaPath
改为：kbMetaStores map[uint]*kbMetaStore   // key = userID
      kbMetaStore{ once, mu, path, inMemory }
```
- `userID=0` → `RootDir()/memory/vector_store/.kb_meta.json`（**桌面端路径不变**）
- `userID>0` → `RootDir()/users/<uid>/memory/vector_store/.kb_meta.json`

#### D2. 向量库按用户分片
- `longTermMemoryDB` 单例 → `map[uint]*chromem.DB`
- `kbCollectionName(userID, name)` → `kbNamePrefix + name`（userID=0 保持不变）/ userID>0 加前缀避免 collection 撞名
- ⚠️ **长期记忆 `qa_history` collection 同理需隔离**（它在同一向量库内）

#### D3. 图谱文件按用户分片
`kbGraphFilePath(userID, kbName)` → `UserRootDir(userID)/memory/vector_store/<prefix><kbName><suffix>`

#### D4. API 签名加 userID 维度
**关键约束：桌面端零影响。** 桌面端所有调用点 `userID=0`。

方案：**新增 `*ByUserID` 变体，旧签名保留为 `userID=0` 的薄包装**。
```
// 旧（桌面端，零影响）
func ListKnowledgeBases() []*KnowledgeBaseInfo { return ListKnowledgeBasesByUserID(0) }

// 新（Web 端）
func ListKnowledgeBasesByUserID(userID uint) []*KnowledgeBaseInfo
```
这与 022~025 批次确立的 `ResolveAIConfigForUser` / `GetSettingConfigByUserID` 范式完全一致。

### 4.3 三层接线（图谱 4 项）

```
internal/handlers/knowledge_graph_handler.go
  → BuildKBGraphHandler / GetKBGraphHandler / GetKBGraphBuildStatusHandler / DeleteKBGraphHandler
    （薄转发 + gin.H 包装）

internal/webserver/server.go
  → protected.GET("/knowledge-base/graph",        handlers.GetKBGraphHandler)
  → protected.POST("/knowledge-base/graph/build", handlers.BuildKBGraphHandler)
  → protected.GET("/knowledge-base/graph/status", handlers.GetKBGraphBuildStatusHandler)
  → protected.POST("/knowledge-base/graph/delete",handlers.DeleteKBGraphHandler)

frontend/src/services/wails-bridge.js
  → export function BuildKBGraph(kbName, aiConfigId) { Web: api.post(...); 桌面: window.go.main.App.BuildKBGraph(...) }
  → GetKBGraph / GetKBGraphBuildStatus / DeleteKBGraph 同构
```

### 4.4 前端 UI
`knowledge-base-manager.vue` **无图谱消费位** → 需新增图谱视图（构建按钮 + 状态轮询 + 图谱渲染）。
**渲染方案待定**：图谱是 `nodes[]/edges[]`，需要力导向图。可选 ECharts graph / vue-force-graph。
→ 依赖 `frontend/package.json` 现有依赖，**不新增依赖**为原则（若现有无图谱库则用 ECharts graph series）。

### 4.5 KB 已有 19 个占位 handler 真实化
用户已确认 KB 私有化 → 现有 19 个 handler 应从「暂未启用」改为真实调用 `*ByUserID` 变体。
- `ListKnowledgeBases` → `ListKnowledgeBasesByUserID(userID)`
- 其余同理

---

## 5. 本批不做（明确排除）

| 项 | 排除理由 |
|---|---|
| 5 项股票基础信息假 stub | **前端零消费方**（仅 bridge 死导出），属桌面专用管理操作；`StockBasic` 共享型无 user_id。接线无用户价值。**改为：删除 bridge 死导出 + 在 bridge 注释标注「桌面专用」**，让「Web 不支持」显式化。|
| `chat_memory` 71 行 NULL 归属认领 | 需产品决策（027 已排除） |
| `prompt_templates` is_public 语义重构 | 需产品决策（027 已排除） |
| `signal_record` 拆分 | 需产品决策（027 已排除） |
| 长期记忆 `qa_history` 的**业务语义**（记忆跨会话继承规则） | 本批只做**存储隔离**（防跨用户可见），不改变记忆的业务逻辑 |

---

## 6. 验收标准（AC）

| # | AC | 验证方式 |
|---|---|---|
| AC1 | 图谱 4 项 handler→路由→bridge→UI 四层齐备 | 静态守卫 + 实机 API |
| AC2 | KB 列表/创建/删除/搜索在 Web 端**真实可用**（非占位） | 实机 API 返回真实数据 |
| AC3 | 用户 A 的 KB 与图谱，**用户 B 完全不可见**（列表不含、读 404、删无效） | **双用户实机隔离验证** |
| AC4 | 桌面端 `userID=0` 路径与行为**零变化** | 路径断言 + 桌面端符号级比对 |
| AC5 | 向量库/图谱文件按用户物理分离（目录级隔离） | 文件系统断言 |
| AC6 | 长期记忆 `qa_history` 跨用户不可见 | 双用户实机 |
| AC7 | 负向验证：破坏隔离必须 FAIL | 负向脚本 |

---

## 7. 风险与前置

| 风险 | 缓解 |
|---|---|
| `kbMeta` 单例 → 多分片是**大范围改动**（98 处引用） | 全部经 `*ByUserID` 变体收敛；旧签名保留为 userID=0 包装；桌面端调用点不动 |
| `stock_basic_info_kb.go` 用 `StockBasicInfoKBName` 常量 KB | 需判定该 KB 是共享型还是私有型（见 §8 待确认项） |
| chromem 向量库多实例的 embedding 函数 | `getKBEmbedFuncFor` 已按 KB 的 AIConfigID 解析，多 DB 实例各自初始化 |
| 前端图谱渲染依赖 | 优先用现有 ECharts；不新增依赖 |
| 既有 Web 端「暂未启用」可能是有意为之 | 012 审计已判定为「Web 未启用」是缺口而非刻意；用户已确认私有化 |

## 8. 待确认项（实施中可能需要再问）
1. `StockBasicInfoKBName`（股票基础信息 KB）是否共享型？——它是系统自动维护的全局 KB，若强制私有会导致每个用户一份股票基础信息 KB（浪费且语义不对）。
2. 图谱构建是 LLM 批量抽取（`extractEntitiesWithLLM`），耗时较长 → 前端需异步状态轮询，不能同步等待。
