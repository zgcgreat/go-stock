#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
031 负向验证：破坏实现 → 对应守卫必须 FAIL；恢复后守卫必须重新全绿。

每个用例：
1. 从原始内容还原目标文件（保证用例间互相独立、无累积破坏）
2. 施加单个破坏
3. 跑 guard_check.py，断言指定 G 编号进入失败集（破坏后仍绿 = 假 PASS，记为 FAIL）
4. 还原目标文件，断言 guard 重新全绿（恢复校验）

纪律（L-61~L-64）：
- 用「破坏后仍绿」反向证明守卫不是假绿；
- 恢复校验证明破坏可逆、守卫稳定；
- 提交后本脚本会再跑一次（L-64）。
"""
import io
import os
import re
import sys
import subprocess

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
GUARD = os.path.join(ROOT, ".devflow/031-kb-file-import-2026-11-14/guard_check.py")

# 目标文件原始内容备份（一次读取，后续均从备份还原）
FILES = {
    "handler": os.path.join(ROOT, "internal/handlers/knowledge_base_handler.go"),
    "server": os.path.join(ROOT, "internal/webserver/server.go"),
    "bridge": os.path.join(ROOT, "frontend/src/services/wails-bridge.js"),
    "component": os.path.join(ROOT, "frontend/src/components/knowledge-base-manager.vue"),
}
ORIG = {}
for k, p in FILES.items():
    with io.open(p, encoding="utf-8", newline="") as fh:
        ORIG[k] = fh.read()


def restore(key):
    with io.open(FILES[key], "w", encoding="utf-8", newline="") as fh:
        fh.write(ORIG[key])


def break_(key, old, new):
    s = ORIG[key]
    if old not in s:
        raise RuntimeError("破坏锚点未命中（可能已被修/文本变化）: %s :: %r" % (key, old[:60]))
    s2 = s.replace(old, new, 1)
    with io.open(FILES[key], "w", encoding="utf-8", newline="") as fh:
        fh.write(s2)


def run_guard():
    p = subprocess.run([sys.executable, GUARD], capture_output=True, text=True)
    out = (p.stdout or "") + (p.stderr or "")
    failed = set()
    for line in out.splitlines():
        m = re.match(r"\[FAIL\]\s+(\S+)", line.strip())
        if m:
            failed.add(m.group(1))
    return failed, out


def missing_from(failed, expect):
    return [g for g in expect if g not in failed]


passed = 0
failed = 0


def check(name, ok, detail=""):
    global passed, failed
    if ok:
        passed += 1
        print("[PASS] %s" % name)
    else:
        failed += 1
        print("[FAIL] %s   %s" % (name, detail))


# 基线：原始状态守卫应全绿
base_failed, _ = run_guard()
check("基线：原始实现守卫全绿", not base_failed, "基线失败: " + ", ".join(sorted(base_failed)))

# 用例表：(说明, 文件key, old, new, 期望失败 G)
CASES = [
    ("handler 删除 ingestion 调用（G1.4）", "handler",
     "summary, err := agent.AddFilesToKBByUserID(userID, kbName, paths)",
     "// 031-negative: 破坏 ingestion 调用",
     ["G1.4"]),
    ("handler 删除临时目录清理（G1.5）", "handler",
     "defer os.RemoveAll(tmpDir)",
     "// 031-negative: 破坏清理",
     ["G1.5"]),
    ("server 删除路由注册（G2）", "server",
     'protected.POST("/knowledge-base/import-files", handlers.ImportKBFilesHandler)',
     '// 031-negative: 破坏路由',
     ["G2"]),
    ("bridge Content-Type 未置 undefined（G3.4）", "bridge",
     "'Content-Type': undefined",
     "'Content-Type': 'multipart/form-data'",
     ["G3.4"]),
    ("bridge 端点路径改错（G3.3）", "bridge",
     "'/knowledge-base/import-files'",
     "'/knowledge-base/import-files-XXX'",
     ["G3.3"]),
    ("component 删除 isWailsMode 导入（G4）", "component",
     "  UploadKBFiles, isWailsMode, AddKBDocument, SearchKnowledgeBase,",
     "  UploadKBFiles, AddKBDocument, SearchKnowledgeBase,",
     ["G4"]),
    ("component 改名 pickWebFiles（G5.1）", "component",
     "function pickWebFiles()",
     "function pickWebFiles_BROKEN()",
     ["G5.1"]),
    ("component handlePickFiles 桌面分支永假（G6.1）", "component",
     "    if (isWailsMode()) {",
     "    if (false) {",
     ["G6.1"]),
    ("component 上传 payload 退回 f.path（G7.1）", "component",
     "uploadFileList.value.map(f => f.file || f.path)",
     "uploadFileList.value.map(f => f.path)",
     ["G7.1"]),
    ("bridge 桌面分支改坏 App.UploadKBFiles（G8.1）", "bridge",
     "return window.go.main.App.UploadKBFiles(name, files);",
     "return window.go.main.App.UploadKBFilesXXX(name, files);",
     ["G8.1"]),
    ("bridge PickKBFilePaths 桌面分支改坏（G8.2）", "bridge",
     "return window.go.main.App.PickKBFilePaths();",
     "return window.go.main.App.PickKBFilePathsXXX();",
     ["G8.2"]),
]

for desc, key, old, new, expect in CASES:
    restore(key)
    break_(key, old, new)
    failed_set, _ = run_guard()
    missing = missing_from(failed_set, expect)
    if not missing:
        # 恢复校验
        restore(key)
        after, _ = run_guard()
        ok = not after
        check("N %s → 如期 FAIL %s；恢复后全绿" % (desc, ",".join(expect)),
              ok, "恢复后仍失败: " + ", ".join(sorted(after)))
    else:
        restore(key)
        check("N %s → 如期 FAIL %s" % (desc, ",".join(expect)),
              False, "破坏后仍绿(假PASS): " + ", ".join(missing))

# 终检：全部还原后守卫重新全绿
for k in FILES:
    restore(k)
final, _ = run_guard()
check("终检：全部还原后守卫重新全绿", not final, "终检失败: " + ", ".join(sorted(final)))

print("")
print("==============================================================")
print("031 负向验证: PASS=%d FAIL=%d" % (passed, failed))
print("==============================================================")
if failed:
    sys.exit(1)
