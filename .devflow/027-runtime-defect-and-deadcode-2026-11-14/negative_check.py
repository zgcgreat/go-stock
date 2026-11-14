#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""027 批次负向验证脚本。

目的：证明本批守卫**真的能抓住破坏**，而不是恒绿的摆设。

做法：逐个用例把源码改坏（真实替换，且校验内容确实变了），
      然后断言对应的守卫由绿变红。
      若破坏后守卫仍然绿 → 假 PASS → 判定失败。

纪律（来自 .devflow/memory/LESSONS.md）：
  L-37 破坏必须校验「内容真变了」，否则 replace 静默替换 0 次 = 空破坏 = 假绿
  L-39 负向判定要「期望全集命中」（只要有一个该红的守卫仍绿就判失败）
  L-46 守卫集合用**名字**标识，禁止用下标（新增守卫会让全部下标错位）
  L-33 本机 Python 与 os.path 有确定性互作 → 一律字符串拼路径
"""

import importlib.util
import io
import os
import subprocess
import sys

ROOT = "E:/LLM/go-stock"
BATCH = ROOT + "/.devflow/027-runtime-defect-and-deadcode-2026-11-14"
GUARD_PATH = BATCH + "/guard_check.py"

# ── 加载正向守卫（按名字索引，见 L-46） ───────────────────────────────
_spec = importlib.util.spec_from_file_location("guard_check_027", GUARD_PATH)
_mod = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(_mod)  # __name__ != "__main__" → 不会自动跑 main()
GUARD_BY_NAME = dict(_mod.GUARDS)

# Go 行为级守卫（027 新增的 F-4 测试）
GO_GUARD = {
    "name": "data/悬空引用归一守卫",
    "pkg": "./backend/data",
    "run": "TestMigrateCronTaskDanglingAIConfigRefs",
}


def read(rel):
    """读文件。

    ⚠️ 必须显式关闭（L-53）：`io.open(...).read()` 不关句柄时，依赖 GC 才关闭；
    在 Windows 上若中途抛异常，traceback 会持有引用 → 句柄迟迟不释放 →
    后续 write 覆盖同一文件时可能读到旧内容。
    """
    with io.open(ROOT + "/" + rel, encoding="utf-8") as f:
        return f.read()


def write(rel, content):
    """写文件。

    ⚠️ 必须显式关闭（L-53，027 实测踩中）：`io.open(path,"w").write(content)`
    走的是 8KB 缓冲，**不 close 就不落盘** —— 于是：
      ① 破坏后的内容可能根本没写进磁盘 → 守卫读到的是旧内容 → 假 PASS；
      ② 恢复时的写回同样悬在缓冲区 → 脚本结束后才 flush，
         此时若中途有别的用例读了同一文件，读到的仍是破坏版 → **工作区被污染**。
    本批实测：负向脚本跑完后，组件文件停留在「破坏版」，
    后续 dist 重建直接构建出带 ReferenceError 的产物 → 实机验证结论被反转。
    """
    with io.open(ROOT + "/" + rel, "w", encoding="utf-8", newline="") as f:
        f.write(content)


def file_exists(rel):
    """判断文件是否存在（**不改动文件**）。

    ⚠️ L-53（本批实测踩中）：本函数早期版本叫 exists()，但实现是「尝试删除并返回是否删成功」。
    命名与语义相反 → 恢复校验里一句 `if not exists(target)` 直接把**源文件删了**。
    教训：辅助函数的名字必须与语义**一字不差**，禁止用 exists/del 之类含糊词。
    """
    try:
        io.open(ROOT + "/" + rel, encoding="utf-8").close()
        return True
    except OSError:
        return False


def remove_file(rel):
    """删除文件（若存在）。返回是否真的删掉了。"""
    try:
        os.remove(ROOT + "/" + rel)
        return True
    except OSError:
        return False


# ── 破坏用例 ────────────────────────────────────────────────────────────
# (用例名, 目标文件, 旧文本, 新文本, 期望变红的守卫名集合)
CASES = [
    (
        "N1 组件改回调用未定义的 modelLabelForConfig",
        "frontend/src/components/FloatingAgentAssistant.vue",
        "resolveModelLabel(aiConfigOptions, val)",
        "modelLabelForConfig(val)",
        ["G1 前端模型展示名单一来源"],
    ),
    (
        "N2 useAgentStream 不再导出 resolveModelLabel",
        "frontend/src/components/agent/useAgentStream.js",
        "export function resolveModelLabel(",
        "function __LOCAL_ONLY__(",
        ["G1 前端模型展示名单一来源"],
    ),
    (
        "N4 旧浮窗触发条改回与 Agent 助手重叠的位置",
        "frontend/src/components/FloatingAiAssistant.vue",
        "top: calc(50% - 130px)",
        "top: 50%",
        ["G3 两个 Agent 浮窗触发条不得重叠"],
    ),
    (
        "N5 Agent 助手触发条被加上 offset（与信号监控条重叠）",
        "frontend/src/components/FloatingAgentAssistant.vue",
        "useEdgeTriggerDrag({ storageKey: sk('go-stock.trigger.ai'), defaultSide: 'right', defaultTopRatio: 0.5 })",
        "useEdgeTriggerDrag({ storageKey: sk('go-stock.trigger.ai'), defaultSide: 'right', defaultTopRatio: 0.5, defaultTopOffset: 130 })",
        ["G3 两个 Agent 浮窗触发条不得重叠"],
    ),
    (
        "N6 桌面端不再调用悬空引用归一迁移",
        "main.go",
        "data.MigrateCronTaskDanglingAIConfigRefs()",
        "func() {}()",
        ["G4 悬空引用归一迁移双端接线"],
    ),
    (
        "N7 迁移改用写死的 userID=0 判定归属",
        "backend/data/cron_task_ref_migration.go",
        "ResolveAIConfigForUser(task.UserID, id)",
        "ResolveAIConfigForUser(0, id)",
        ["G4 悬空引用归一迁移双端接线"],
    ),
]

# 特殊用例：删除文件 / 重建文件（需要额外的恢复动作）
FILE_CASES = [
    (
        "N3 services 死代码复活（含全表 DELETE FROM ai_config）",
        "backend/services/settings_service.go",
        "package services\n\nimport (\n\t\"go-stock/backend/data\"\n\t\"go-stock/backend/db\"\n)\n\n// 复活的地雷：全表删除所有用户的 AI 配置\nfunc reviveSettingsService() error {\n\treturn db.Dao.Exec(\"DELETE FROM ai_config\").Error\n}\n\nvar _ = data.AIConfig{}\n",
        ["G2 services 死代码不得复活"],
    ),
]


def run_guard(name):
    """单独跑一个静态守卫，返回 (是否通过, 失败明细)。"""
    fn = GUARD_BY_NAME[name]
    try:
        ok, checks = fn()
    except Exception as e:
        return False, ["守卫执行异常: %s" % str(e)]
    return ok, checks


def run_go_guard():
    cmd = ["go", "test", GO_GUARD["pkg"], "-run", GO_GUARD["run"], "-count=1"]
    try:
        p = subprocess.run(cmd, cwd=ROOT, stdout=subprocess.PIPE,
                           stderr=subprocess.STDOUT, timeout=900)
    except Exception as e:
        return False, "执行异常: %s" % str(e)
    out = p.stdout.decode("utf-8", "replace")
    return p.returncode == 0, out


def main():
    passed = 0
    failed = 0
    errors = []

    print("=" * 68)
    print("027 批次负向验证 —— 破坏必须让守卫变红")
    print("=" * 68)

    # 前置：确认所有守卫当前都是绿的
    print("\n[前置] 检查守卫基线（必须全绿）...")
    # 记录工作区基线，供跑完后的恢复校验使用（L-53）
    baseline = {}
    for name, target, old, new, expect_fail in CASES:
        baseline[target] = read(target)
    for name, target, content_new, expect_fail in FILE_CASES:
        baseline[target] = None  # 重建型用例：跑完应不存在
    for name in list(GUARD_BY_NAME.keys()):
        ok, detail = run_guard(name)
        if not ok:
            print("[基线 FAIL] %s —— 基线就是红的，后续判定无意义" % name)
            for d in detail:
                print("         - %s" % d)
            return 2
        print("  [基线 OK] %s" % name)
    ok, out = run_go_guard()
    if not ok:
        print("[基线 FAIL] %s —— 基线就是红的" % GO_GUARD["name"])
        print(out[-2000:])
        return 2
    print("  [基线 OK] %s" % GO_GUARD["name"])

    # ── 文本替换型用例 ──
    for name, target, old, new, expect_fail in CASES:
        content = read(target)
        if old not in content:
            print("[锚点缺失] %s —— 源码已重构，用例锚点需同步更新" % name)
            failed += 1
            errors.append(name)
            continue
        broken = content.replace(old, new)
        # L-37：破坏必须真的改变内容
        if broken == content:
            print("[空破坏] %s —— 替换后内容未变化" % name)
            failed += 1
            errors.append(name)
            continue
        try:
            write(target, broken)
            for gname in expect_fail:
                ok, detail = run_guard(gname)
                if ok:
                    print("[假 PASS] %s —— 守卫 %s 仍然绿" % (name, gname))
                    failed += 1
                    errors.append(name)
                else:
                    print("[OK] %s —— 守卫 %s 真实变红" % (name, gname))
                    passed += 1
        finally:
            write(target, content)

    # ── 文件重建型用例 ──
    for name, target, content_new, expect_fail in FILE_CASES:
        if file_exists(target):
            print("[前置异常] %s —— 文件已存在，无法执行重建用例" % name)
            failed += 1
            errors.append(name)
            continue
        try:
            write(target, content_new)
            for gname in expect_fail:
                ok, detail = run_guard(gname)
                if ok:
                    print("[假 PASS] %s —— 守卫 %s 仍然绿" % (name, gname))
                    failed += 1
                    errors.append(name)
                else:
                    print("[OK] %s —— 守卫 %s 真实变红" % (name, gname))
                    passed += 1
        finally:
            remove_file(target)  # 删除复活的文件

    # ── Go 行为级守卫负向 ──
    go_case = (
        "N8 迁移把归一目标写死为 0（任务仍跑不起来）",
        "backend/data/cron_task_ref_migration.go",
        "target := firstResolvableAIConfigID(task.UserID)",
        "target := 0",
    )
    name, target, old, new = go_case
    content = read(target)
    if old not in content:
        print("[锚点缺失] %s" % name)
        failed += 1
        errors.append(name)
    else:
        broken = content.replace(old, new)
        if broken == content:
            print("[空破坏] %s" % name)
            failed += 1
            errors.append(name)
        else:
            try:
                write(target, broken)
                ok, out = run_go_guard()
                if ok:
                    print("[假 PASS] %s —— Go 守卫 %s 仍然绿" % (name, GO_GUARD["name"]))
                    failed += 1
                    errors.append(name)
                else:
                    print("[OK] %s —— Go 守卫 %s 真实变红" % (name, GO_GUARD["name"]))
                    passed += 1
            finally:
                write(target, content)

    # ── 恢复校验（L-53）：负向脚本自身不得污染工作区 ──────────────
    print("\n[恢复校验] 检查所有被破坏的文件是否已还原...")
    dirty = []
    for target, original in baseline.items():
        if original is None:
            # 文件重建型用例：跑完后该文件不应存在
            if file_exists(target):
                dirty.append("%s (重建型用例未清理)" % target)
            continue
        if not file_exists(target):
            dirty.append("%s (文件丢失)" % target)
            continue
        if read(target) != original:
            dirty.append("%s (内容未还原)" % target)
    if dirty:
        print("[FAIL] 工作区被负向脚本污染: %s" % dirty)
        failed += 1
        errors.append("工作区污染")
    else:
        print("  [OK] 所有目标文件已还原（工作区干净）")

    print("\n" + "=" * 68)
    print("负向验证结果: %d 通过 / %d 失败" % (passed, failed))
    if errors:
        print("失败用例:")
        for e in errors:
            print("  - %s" % e)
    print("=" * 68)
    return 1 if failed else 0

if __name__ == "__main__":
    sys.exit(main())
