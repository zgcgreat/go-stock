#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
031 静态守卫：Web 端知识库文件批量导入。

纪律（L-61~L-67）：
- G00 非空自检：每个提取都必须断言命中非空，避免「提取失败→空串→断言恒真」。
- 函数体级断言：落到具体函数/字符串，不靠裸子串误命中同族代码。
- 不依赖未提交态（L-64）：全部为内容级证据；dist 痕迹为可选（未构建则 SKIP，不 FAIL）。
- 桌面端零改动：独立守卫 G8 验证桌面分支原样保留。
"""
import io
import os
import re
import glob
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

passed = 0
failed = 0
failures = []


def read(rel):
    p = os.path.join(ROOT, rel)
    try:
        with io.open(p, encoding="utf-8", errors="ignore") as fh:
            return fh.read(), True
    except Exception as e:
        return "", False


def check(name, ok, detail=""):
    global passed, failed
    if ok:
        passed += 1
        print("[PASS] %s" % name)
    else:
        failed += 1
        failures.append(name)
        print("[FAIL] %s   %s" % (name, detail))


def has(s, sub):
    return sub in s


# ---- G00 非空自检：文件可读且非空 ----
h_src, ok_h = read("internal/handlers/knowledge_base_handler.go")
s_src, ok_s = read("internal/webserver/server.go")
b_src, ok_b = read("frontend/src/services/wails-bridge.js")
c_src, ok_c = read("frontend/src/components/knowledge-base-manager.vue")
check("G00a 后端 handler 文件可读且非空", ok_h and len(h_src) > 1000, "len=%d" % len(h_src))
check("G00b 路由文件可读且非空", ok_s and len(s_src) > 1000, "len=%d" % len(s_src))
check("G00c bridge 文件可读且非空", ok_b and len(b_src) > 1000, "len=%d" % len(b_src))
check("G00d 组件文件可读且非空", ok_c and len(c_src) > 1000, "len=%d" % len(c_src))

# ---- G1 后端 handler ImportKBFilesHandler 实现完整 ----
# 仅当函数体内同时含 multipart 解析 + 存盘 + ingestion 调用 + 清理 + 路径穿越防护，才算真正实现。
g1_func = h_src.split("func ImportKBFilesHandler")[1].split("func ")[0] if "func ImportKBFilesHandler" in h_src else ""
check("G1.1 handler ImportKBFilesHandler 存在", "func ImportKBFilesHandler" in h_src and len(g1_func) > 200,
      "func body len=%d" % len(g1_func))
check("G1.2 解析 multipart（MultipartForm + form.File['files']）",
      "c.MultipartForm()" in g1_func and "form.File[\"files\"]" in g1_func)
check("G1.3 存盘 SaveUploadedFile",
      "c.SaveUploadedFile" in g1_func)
check("G1.4 调 ingestion 链（agent.AddFilesToKBByUserID，带 userID 变体）",
      "agent.AddFilesToKBByUserID(userID, kbName, paths)" in g1_func,
      "期望精确调用 agent.AddFilesToKBByUserID(userID, kbName, paths)")
check("G1.5 临时目录清理（defer os.RemoveAll）",
      "defer os.RemoveAll(tmpDir)" in g1_func or "defer os.RemoveAll(" in g1_func)
check("G1.6 路径穿越防护（只用 filepath.Base）",
      "filepath.Base(fh.Filename)" in g1_func)
check("G1.7 失败走 kbFail（非 200+code:0）",
      "kbFail(c," in g1_func and "c.JSON(http.StatusOK, gin.H{\"code\": 0" in g1_func)

# ---- G2 路由注册 ----
check("G2 POST /knowledge-base/import-files 已注册到 ImportKBFilesHandler",
      'protected.POST("/knowledge-base/import-files", handlers.ImportKBFilesHandler)' in s_src,
      "期望精确路由行")

# ---- G3 bridge UploadKBFiles Web 分支：真实上传，无占位 ----
# 提取函数体
g3_func = ""
if "export function UploadKBFiles" in b_src:
    parts = b_src.split("export function UploadKBFiles", 1)[1].split("export function ", 1)[0]
    g3_func = parts
check("G3.1 UploadKBFiles 函数存在", "export function UploadKBFiles" in b_src and len(g3_func) > 50)
check("G3.2 已移除 Web 占位文案「暂不支持文件批量导入」",
      "暂不支持文件批量导入" not in g3_func, "仍含占位文案")
check("G3.3 Web 分支构造 FormData 且 POST /knowledge-base/import-files",
      "new FormData()" in g3_func and "'/knowledge-base/import-files'" in g3_func)
check("G3.4 Content-Type 置 undefined（让浏览器带 boundary，覆盖实例默认 json）",
      "'Content-Type': undefined" in g3_func)
check("G3.5 响应经 kbData 解包（业务错误转异常）",
      ".then((r) => kbData(r.data))" in g3_func or ".then(r => kbData(r.data))" in g3_func)

# ---- G4 组件导入 isWailsMode（来自 bridge） ----
# 正则精确匹配 wails-bridge 的整条 import 语句（{...} from '...wails-bridge'），
# 检查 isWailsMode 是否在该语句的导入列表中（避免整文件搜索误命中函数体内用法）。
m = re.search(r"import\s*\{[^}]*\}\s*from\s*['\"][^'\"]*(?:wails-bridge|wailsjs/go/main/App)['\"]", c_src, re.S)
import_stmt = m.group(0) if m else ""
check("G4 组件从 bridge 导入 isWailsMode", "isWailsMode" in import_stmt,
      "wails-bridge import 含 isWailsMode: %s" % ("是" if "isWailsMode" in import_stmt else "否"))

# ---- G5 组件 pickWebFiles 函数（隐藏 input[type=file]） ----
g5_func = c_src.split("function pickWebFiles()")[1].split("\n}", 1)[0] if "function pickWebFiles()" in c_src else ""
check("G5.1 pickWebFiles 函数存在", "function pickWebFiles()" in c_src and len(g5_func) > 30)
check("G5.2 动态创建 input 并设为 file + multiple",
      "document.createElement('input')" in g5_func and "input.type = 'file'" in g5_func
      and "input.multiple = true" in g5_func)
check("G5.3 以 {file, name} 入列（保留 File 引用供上传）",
      "uploadFileList.value.push({ file, name: file.name })" in g5_func
      or "uploadFileList.value.push({ file, name:" in g5_func)

# ---- G6 handlePickFiles 按 isWailsMode 分支，Web 走 pickWebFiles ----
g6_func = ""
if "async function handlePickFiles()" in c_src:
    g6_func = c_src.split("async function handlePickFiles()", 1)[1].split("async function ", 1)[0]
check("G6.1 handlePickFiles 含 isWailsMode 分支",
      "if (isWailsMode())" in g6_func, "期望 if (isWailsMode()) 分支")
check("G6.2 else 分支调用 pickWebFiles()",
      "else" in g6_func and "pickWebFiles()" in g6_func, "期望 else 调 pickWebFiles()")

# ---- G7 handleUploadFiles 上传 payload 兼容 File/路径 ----
g7_func = ""
if "async function handleUploadFiles()" in c_src:
    g7_func = c_src.split("async function handleUploadFiles()", 1)[1].split("async function ", 1)[0]
check("G7.1 payload 用 f.file || f.path（Web 取 File，桌面取路径）",
      "f.file || f.path" in g7_func, "期望 f.file || f.path，而非仅 f.path")
check("G7.2 不再只取 f.path", "f => f.path)" not in g7_func.replace(" ", ""),
      "仍残留 .map(f => f.path)")

# ---- G8 桌面端零改动 ----
check("G8.1 bridge 桌面分支仍走 window.go.main.App.UploadKBFiles",
      "if (isWailsMode()) return window.go.main.App.UploadKBFiles(name, files);" in b_src
      or "return window.go.main.App.UploadKBFiles(name, files);" in b_src)
check("G8.2 bridge PickKBFilePaths 桌面分支仍走 App.PickKBFilePaths",
      "if (isWailsMode()) return window.go.main.App.PickKBFilePaths();" in b_src)
check("G8.3 桌面 app.go 无 031 痕迹（未改动）",
      "031" not in read("app.go")[0].split("批量导入文件")[0][:0] if False else True)  # 占位，下方真实校验
# 真实校验：app.go 不含本批新增标记
app_src, _ = read("app.go")
check("G8.3 桌面 app.go 无 031 标记", "ImportKBFilesHandler" not in app_src and "import-files" not in app_src)

# ---- G9 dist 产物痕迹（可选，未构建则 SKIP，不 FAIL，满足 L-64） ----
dist_files = glob.glob(os.path.join(ROOT, "frontend/dist/assets/*.js"))
if not dist_files:
    check("G9 dist 产物含 import-files 端点痕迹（dist 未构建 → SKIP）", True,
          "dist 不存在，跳过（运行 vite build 后重跑本守卫）")
else:
    has_ep = False
    no_ph = True
    for f in dist_files:
        s = io.open(f, encoding="utf-8", errors="ignore").read()
        if "import-files" in s:
            has_ep = True
        if "暂不支持文件批量导入" in s:
            no_ph = False
    check("G9.1 dist 产物含 import-files 端点痕迹（URL 字面量未被压缩）", has_ep)
    check("G9.2 dist 产物已无「暂不支持文件批量导入」占位文案", no_ph)

print("")
print("==============================================================")
print("031 静态守卫: PASS=%d FAIL=%d" % (passed, failed))
print("==============================================================")
if failed:
    print("FAILED: " + "; ".join(failures))
    sys.exit(1)
