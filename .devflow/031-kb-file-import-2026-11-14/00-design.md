# 031 Web 端知识库文件批量导入

> 批次类型：028 遗留收口（Web 与桌面功能块移植）｜模式：Agent（直接实施）
> 前置：028 已把 KB CRUD / 文档 / 图谱 19+4 项 handler 真实接线；本批只补「文件批量导入」这一条 Web 断点。

## 1. 范围与边界

- **仅打通 Web 端「上传文件（支持多选）」tab 的文件选择 → 上传 → 入库链路。**
- **桌面端零改动**：bridge `UploadKBFiles` / `PickKBFilePaths` 的桌面分支、`window.go.main.App.*`、`App.go`、`frontend/wailsjs/` 全部不动。
- **复用现有 ingestion**：`agent.AddFilesToKBByUserID(userID, kbName, filePaths)`（同步返回汇总）/ `agent.StartBatchImportByUserID`（异步），两者均已带 `userID` 变体，内部用 `kbOwnerUserID` / `kbExistsForUser` 正确处理共享 KB 归属（028 已验证）。

## 2. 入场实测（取代记忆估算）

| # | 实测事实 | 证据 |
|---|---|---|
| 1 | bridge `UploadKBFiles` Web 分支是占位报错 | `wails-bridge.js:1225-1228`：`return Promise.resolve({ code: 1, message: 'Web端暂不支持文件批量导入，请使用「手动录入」添加文本' })` |
| 2 | 组件 `handlePickFiles` Web 下走 `PickKBFilePaths()`，其 Web 分支返回 `{code:1,...}`（无 `.length` → 静默 nothing），且浏览器无原生文件对话框 | `knowledge-base-manager.vue:1503,1271` |
| 3 | 组件 `handleUploadFiles` 把 `uploadFileList.map(f=>f.path)` 传 `UploadKBFiles`；桌面走 `App.UploadKBFiles`，Web 走占位 | `knowledge-base-manager.vue:1527-1542` |
| 4 | 模板「上传文件」tab 已有「选择文件」「批量入库」按钮 + 已选列表 + 进度区，**无需改 HTML** | `knowledge-base-manager.vue:703-740` |
| 5 | 后端**无**文件导入端点（`server.go:584-603` 无 import-files）；ingestion 链 `AddFilesToKBByUserID` 同步返回 `*KBBatchImportSummary` | `knowledge_base.go:893` |
| 6 | 组件已按 userID 范式用 `vectorizingStatuses` 轮询进度；`startVectorizingPoll()` 在上传后调用 | `knowledge-base-manager.vue:1493-1497,1538` |
| 7 | `isWailsMode()` 已在 bridge 导出（`wails-bridge.js:7`） | 可直接 import 复用 |

**结论**：Web 端断点 = ① `PickKBFilePaths` 无浏览器文件选择；② `UploadKBFiles` 无真实上传。组件 UI/轮询骨架已就绪，改动高度局部。

## 3. 关键设计决策（推荐口径）

### D1. 后端 handler 采用**同步** `AddFilesToKBByUserID`，而非异步 `StartBatchImportByUserID`
- 同步处理完即返回汇总，`defer os.RemoveAll(tmpDir)` 安全清理上传临时目录——
  **避免「异步 goroutine 仍在读临时文件时目录被删」的竞态与临时目录泄漏**（L 级教训：异步 + 外部生命周期资源 = 隐性 bug）。
- 匹配现有 `AddKBDocumentHandler` 同步范式，可端到端验证（live_check 直接拿到 summary）。
- 组件 `startVectorizingPoll()` 不受影响：同步时向量化状态在返回前已 `finishKBVectorizing`，轮询立即看到完成态 + 结果表。
- 取舍：超大文件会延长 HTTP 响应；当前范围 ≤10MB 文本，可接受。若日后需「关抽屉后台继续」，单列批次配合临时目录生命周期管理（不在本批）。

### D2. bridge `UploadKBFiles` Web 分支改 multipart POST
- 入参 `files` 在 Web 下为 `File` 对象数组（来自组件 `f.file`）；桌面下为路径字符串数组（原样）。
- Web：构造 `FormData`（`kbName` + 每个 `files` 项），`POST /knowledge-base/import-files`，headers 带 `getAuthHeaders()` + `Content-Type: multipart/form-data`，响应经 `kbData()` 解包。
- 桌面分支**原样保留**。

### D3. 组件 Web 文件选择走隐藏 `<input type=file multiple>`
- `handlePickFiles`：导入 `isWailsMode`；`if (isWailsMode())` 走原 `PickKBFilePaths()` 路径逻辑，**else** 走新增 `pickWebFiles()`（动态创建 input，`change` 时把每个 `File` 以 `{file, name}` push 进 `uploadFileList`，去重按 `f.file` 引用）。
- `handleUploadFiles`：`const payload = uploadFileList.value.map(f => f.file || f.path)`（web 取 File、桌面取 path），其余不变。bridge 按 `isWailsMode()` 解释 payload 含义。
- 不动模板 HTML（按钮已绑好）。

### D4. 文件名安全
- 保存临时文件只用 `filepath.Base(fh.Filename)`，杜绝 `../../` 路径穿越写到任意目录。
- 可选：`if fh.Size > 10<<20 { kbFail }` 前置拦截（对齐模板提示 ≤10MB）。

## 4. 改动清单（预期）

| 文件 | 改动 |
|---|---|
| `internal/handlers/knowledge_base_handler.go` | 新增 `ImportKBFilesHandler`（multipart → 存临时目录 → `agent.AddFilesToKBByUserID` 同步 → 清理），复用 `kbUserID`/`kbFail` |
| `internal/webserver/server.go` | `protected.POST("/knowledge-base/import-files", handlers.ImportKBFilesHandler)` |
| `frontend/src/services/wails-bridge.js` | `UploadKBFiles` Web 分支：移除占位，改 FormData POST `/knowledge-base/import-files`；桌面分支不变 |
| `frontend/src/components/knowledge-base-manager.vue` | import 加 `isWailsMode`；`handlePickFiles` 加 Web 分支 `pickWebFiles()`；`handleUploadFiles` payload 改 `f.file \|\| f.path` |
| `frontend/dist/` | 重建并交换（绕删除保护） |

**排除**：桌面 `App.UploadKBFiles` / `PickKBFilePaths` 桌面分支、`App.go`、`wailsjs/`、其它遗留项。

## 5. 验收标准（AC）

- **AC1** Web 选文件后 `uploadFileList` 出现对应文件（含 `file` 引用），去重生效。
- **AC2** 上传后后端真正入库：`documents` 列表增长、向量库有切片；**不再**返回「暂不支持」占位。
- **AC3** 桌面端行为完全不变（PickKBFilePaths / App.UploadKBFiles 原样，无关本批）。
- **AC4** 共享 KB（`A股基础数据`，`isShared`）Web 上传落 `userID=0` 分片、列表只读不报错（ingestion 链内部已处理）。
- **AC5** bridge `UploadKBFiles` 不再含「暂不支持文件批量导入」文案；组件 `handlePickFiles` 含 Web 文件输入分支。
- **AC6** 上传临时目录在导入完成后被清理（无泄漏）。
- **AC7** 守卫 / 负向 / 实机 / UI 四层全绿。

## 6. 验证策略（遵循 L-61~L-67）

- **guard_check.py**：集合差（handler 存在 + 路由注册 + bridge Web 分支是 POST 且不含占位文案 + 组件含 `isWailsMode`/`pickWebFiles`/`f.file`）；内容级证据，不依赖 git diff。
- **negative_check.py**：16+ 破坏用例（删 multipart 解析 / 改路由 / 恢复 bridge 占位 / 删组件 web 分支 / 改 `f.file` 为 `f.path`）必须让指定守卫 FAIL，并做恢复校验；提交后重跑（L-64）。
- **live_check.py**：起服务，`curl -F` 上传 .txt，断言返回 summary 且 `documents` 列表增长、向量状态完成、临时目录 `os.RemoveAll` 生效（可查进程无该目录或 db 文档数增加）。
- **ui_check.js**：Playwright 在「上传文件」tab 用 `setInputFiles` 上传，断言「入库成功」提示与文档列表增长、路由往返无控制台报错（按本批边界分组统计，避免全站稀释，L-62）。

## 7. 风险

- 文件类型：ingestion 解析支持 `.txt/.md`（模板提示）；`.pdf` 等看后端解析能力，超出范围不强制。
- 大文件：同步 handler 对超大文件延长响应；当前 ≤10MB 文本可接受。
- 临时目录：必须 `defer RemoveAll`；若改用异步需配合生命周期管理（不在本批）。

## 8. 排除项（登记，不本批做）

- 桌面端 `CreateKnowledgeBase` 丢 embedding 配置（桌面专项）。
- KB 图谱其余、qa_history 业务语义、chat_memory 归属认领（027 遗留）。
- 不改 bridge 按名批量解绑、不触碰 `App.go` / `wailsjs/`。
