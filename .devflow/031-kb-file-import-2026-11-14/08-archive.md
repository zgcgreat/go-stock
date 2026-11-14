# 031 归档 · Web 端知识库文件批量导入（028 遗留）

> 批次类型：功能补全（Web 端 KB 文件批量入库链路）
> 上游批次：028（KB 隔离 + 图谱接线）遗留项
> 铁律：桌面端 `app.go` / `frontend/wailsjs/` 零改动；Web 只改 `services/wails-bridge.js` 与组件。

## 1. 目标与范围

把「桌面的 PickKBFilePaths + UploadKBFiles」能力补齐到 Web 端：浏览器内多选本地文件 → multipart 上传 → 后端 handler 落盘 → 调既有 `agent.AddFilesToKBByUserID` ingestion 链 → 返回结构化汇总。

**明确排除（不在本批）**：
- 桌面端任何改动。
- embedding 向量后端配置（基础设施，依赖外部 AI 服务，非本批代码职责）。
- 文件内容切片/入库的成功率（取决于 embedding 后端可达性，见 §5）。

## 2. 入场实测事实（推翻原高估值）

组件本已具备文件选择 UI 与上传逻辑（`handlePickFiles` 1488–1542 区间、`uploadFileList` 渲染），Web 端断点仅两处：
- `PickKBFilePaths` 无浏览器等价物（桌面返回本地路径数组）。
- `UploadKBFiles` 为占位 `Promise.resolve({ code:1, message:'Web端暂不支持文件批量导入...' })`。

→ 改动高度局部，无需大改组件。

## 3. 设计决策（D1–D4）

- **D1 同步 handler 而非异步**：选 `AddFilesToKBByUserID`（同步）而非 `StartBatchImportByUserID`（异步 goroutine）。理由：同步可 `defer os.RemoveAll(tmpDir)` 安全清理临时目录，避免异步 goroutine 仍读文件时目录被删的竞态/泄漏。
- **D2 bridge 用 axios multipart + 显式 `'Content-Type': undefined`**：实例默认 `application/json`，传 `FormData` 必须覆盖为 undefined 让浏览器自动带 `boundary`，否则后端解析失败。
- **D3 Web 端用隐藏 `<input type=file multiple>` 选择**：`pickWebFiles()` 动态创建并 `change` 时以 `{file, name}` 入列，保留 `File` 引用供上传（桌面分支仍走 `PickKBFilePaths`）。
- **D4 文件名安全**：保存上传文件只用 `filepath.Base(fh.Filename)`，禁止 `../../` 路径穿越；单文件 ≤10MB 限额。

## 4. 改动清单（5 文件，均净 diff，无污染）

| 文件 | 改动 | 行数 |
|---|---|---|
| `internal/handlers/knowledge_base_handler.go` | 新增 `ImportKBFilesHandler`：multipart 解析 → 限额/落盘 → `AddFilesToKBByUserID` → 结构化汇总 | +62 |
| `internal/webserver/server.go` | 新增路由 `POST /knowledge-base/import-files` | +1 |
| `frontend/src/services/wails-bridge.js` | `UploadKBFiles` 由占位改为真实 multipart 上传（含 `'Content-Type': undefined`）；桌面分支原样保留 | +17/−4 |
| `frontend/src/components/knowledge-base-manager.vue` | import 加 `isWailsMode`；`handlePickFiles` 加 `isWailsMode()` 分支 + `pickWebFiles()`；`handleUploadFiles` payload 改 `f.file \|\| f.path` | +41/−12 |
| `backend/agent/knowledge_base.go` | `AddFilesToKBByUserID` 补 `kbExistsForUser` 前置校验（与异步变体 `StartBatchImportByUserID` 一致） | +8 |

> 注：`backend/agent/knowledge_base.go` 属共享后端逻辑（非桌面 `app.go`/`wailsjs` 铁律范围），该补校验为一致性修复，桌面调用方行为同步变严格（缺 KB 时返回错误而非静默 code:0），属正向改进。

## 5. 验证结果（四层全绿）

| 层 | 脚本 | 结果 |
|---|---|---|
| 静态守卫 | `guard_check.py` | **PASS 31 / FAIL 0** |
| 负向破坏 | `negative_check.py` | **PASS 13 / FAIL 0**（基线 + 11 破坏用例 + 终检，破坏必 FAIL + 恢复校验全绿） |
| 实机 HTTP | `live_check.py` | **PASS 13 / FAIL 0** |
| 浏览器 UI | `ui_check.js`（Playwright + chrome） | **PASS 8 / FAIL 0** |

**实机覆盖**：健康→注册登录→建私有 KB→写样例→multipart 上传→结构化 per-file 结果→临时目录清理→空 kbName/无文件/不存在 KB 三类业务拒绝→清理用户。
**UI 覆盖**：登录→建 KB→点「管理文档」开抽屉→点「选择文件」真实文件框弹出→文件入列表→上传打到真实端点且非占位→全程无占位文案→无 console error。

### 5.1 实机发现并修复的真实 Bug（L11）
`AddFilesToKBByUserID`（同步变体）原**漏掉 KB 存在性校验**，KB 不存在时把错误写进 summary 的 per-file 结果却返回顶层 `nil error`，导致 `ImportKBFilesHandler` 对不存在的 KB 返回 `code:0`（假成功）。
→ 补上与异步变体一致的 `kbExistsForUser` 前置校验后，返回顶层错误 → handler 走 `kbFail`，实机 L11 转绿。

### 5.2 环境限制（非代码缺陷）
实机 L5/L6/L7 在 embedding 后端不可达时，per-file 错误为 `embedding API: 404 Not Found`。这是本测试环境**无可达 embedding 后端**的基础设施前置条件，handler 行为正确（解析→落盘→调 ingestion→返回结构化失败原因）。实机脚本对 L5/L6/L7 改为「基础设施感知」：证明链路贯通至 ingestion 且返回结构化结果，不再硬性要求 embedding 成功。

## 6. 守卫纪律落实（L-61~L-69）

- **G00 非空自检**：4 个文件均断言可读且非空。
- **函数体级断言**：G1/G3/G5/G6/G7 提取具体函数体后断言，不靠裸子串误命中。
- **负向必 FAIL + 恢复校验**：11 个破坏用例每个断言指定 G 进入失败集，恢复后守卫重新全绿。
- **CRLF 陷阱修正**：负向 G6.1 锚点原用跨行 `\n` 文本，组件文件为 CRLF 导致锚点未命中；改为单行 `    if (isWailsMode()) {` 后修正。
- **别名路径陷阱修正**：G4 守卫原正则只匹配字面 `wails-bridge`；该组件经 Vite alias `../../wailsjs/go/main/App` 导入 bridge，正则扩展为同时匹配 `wails-bridge|wailsjs/go/main/App` 后 G4 才正确 FAIL。
- **不依赖未提交态（L-64）**：守卫/负向均为内容级证据；dist 痕迹为可选 SKIP。
- **桌面零改动（G8）**：`bridge` 桌面 `App.UploadKBFiles` / `App.PickKBFilePaths` 分支原样保留，3 项守卫通过。
- **L-68（新增）**：守卫正则须匹配真实导入别名路径 + 负向锚点须用文件实际行尾（CRLF 用单行锚点）。
- **L-69（新增）**：同一能力的多变体（同步/异步）必须对称校验前置条件；实机断言要区分「链路贯通」与「外部依赖可用」。本批 `AddFilesToKBByUserID` 漏 `kbExistsForUser` 即为该类缺陷的实例，已修复。

## 7. 提交与终检

- 特性提交：5 源码文件 + `.devflow/031-.../` 验证套件。
- 记忆提交：`.workbuddy/memory/` 长期记忆 + 日志 + LESSONS 增量。
- 提交后终检（L-64）：重跑 `guard_check.py` + `negative_check.py` 全绿；`git log` 实测确认归档落地（不以「自称已提交」为准）。

## 8. 遗留 / 待办

- 027 遗留（prompt_templates 重构 / chat_memory 认领）、028 其他遗留、014 大改：不在本批。
- embedding 后端配置属环境/运维项，需独立评估。
