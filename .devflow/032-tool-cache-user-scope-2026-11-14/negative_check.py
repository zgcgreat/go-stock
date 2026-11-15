#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
032 负向验证：守卫不是假绿 —— 每条破坏都必须让指定守卫 FAIL。

纪律：
- 每个破坏用例都记录：破坏前基线（守卫全绿）→ 应用破坏 → 期望守卫 FAIL → 恢复 → 守卫重新全绿
- 校验「内容真变了」（防空破坏假绿，L-58）
- 破坏夹具自包含，不依赖外部目录（L-65）
- 033 批次改了 buildCacheKey（加 epoch）并重新 gofmt，导致本脚本 4 个固定文本锚点过期。
  现支持 `re:` 前缀正则锚点：对「if 块内部实现演进」「gofmt 对齐空格变化」不再失效（L-66/L-68）。
"""
import io
import os
import re
import shutil
import subprocess
import sys

ROOT = "e:/LLM/go-stock"
BATCH = ROOT + "/.devflow/032-tool-cache-user-scope-2026-11-14"
GUARD = BATCH + "/guard_check.py"
GO_TEST = "go test ./backend/agent/tools/ -run '%s' -count=1"

TARGETS = {
    "wrapper": ROOT + "/backend/agent/tools/data_tools_wrapper.go",
    "cache": ROOT + "/backend/agent/tools/data_tools_cache.go",
    "data_tool": ROOT + "/backend/data/tool_signal_record.go",
    "models": ROOT + "/backend/models/signal_record.go",
    "data_api": ROOT + "/backend/data/signal_record_api.go",
}

passed = 0
failed = 0
failures = []


def report(name, ok, detail=""):
    global passed, failed
    if ok:
        passed += 1
        print("[PASS] %s" % name)
    else:
        failed += 1
        failures.append(name)
        print("[FAIL] %s   %s" % (name, detail))


def read(p):
    with io.open(p, encoding="utf-8") as f:
        return f.read()


def write(p, s):
    with io.open(p, "w", encoding="utf-8", newline="") as f:
        f.write(s)


def run_guard():
    r = subprocess.run([sys.executable, GUARD], capture_output=True, text=True,
                       cwd=ROOT, encoding="utf-8", errors="replace")
    out = r.stdout or ""
    m = [l for l in out.splitlines() if "静态守卫: PASS=" in l]
    summary = m[-1] if m else "NO SUMMARY"
    fails = [l for l in out.splitlines() if l.startswith("[FAIL]")]
    return summary, fails


def run_go_test(pattern):
    # ⚠️ 不用 shell=True：Windows cmd 会把 `-run 'A|B'` 的 | 当管道符。
    # 用列表参数传参（不走 shell），| 原样交给 go test 的正则引擎。
    r = subprocess.run(["go", "test", "./backend/agent/tools/", "-run", pattern, "-count=1"],
                       capture_output=True, text=True,
                       cwd=ROOT, encoding="utf-8", errors="replace")
    out = (r.stdout or "") + (r.stderr or "")
    if "no tests to run" in out:
        return True, "NO TESTS RAN (pattern 无效): %s\n%s" % (pattern, out[-400:])
    return ("FAIL" in (r.stdout or "")), out


def apply_break(key, old, new):
    """应用破坏，返回 True 表示内容真变了。

    old 以 "re:" 开头时按正则替换（count=1）；用 lambda 返回 new，
    避免 new 里的反斜杠被 re.sub 当组引用解释。
    """
    p = TARGETS[key]
    s = read(p)
    if old.startswith("re:"):
        s2, n = re.subn(old[3:], lambda m: new, s, count=1)
        if n == 0 or s2 == s:
            return False
    else:
        if old not in s:
            return False
        s2 = s.replace(old, new, 1)
        if s2 == s:
            return False
    write(p, s2)
    return True


def restore(key, backup):
    write(TARGETS[key], backup)


def case(name, key, old, new, expect_guard_fail=True, go_pattern=None):
    """一个负向用例：破坏 → 期望守卫 FAIL → 恢复 → 期望全绿。"""
    global passed, failed
    backup = read(TARGETS[key])
    changed = apply_break(key, old, new)
    if not changed:
        report(name, False, "破坏锚点未命中或内容未变（空破坏）→ 该用例无效")
        restore(key, backup)
        return

    if go_pattern:
        go_failed, log = run_go_test(go_pattern)
        if expect_guard_fail:
            report(name, go_failed, "Go 守卫未变红:\n%s" % log[-600:])
        else:
            report(name, not go_failed, "Go 守卫意外变红:\n%s" % log[-600:])
        restore(key, backup)
        return

    summary, fails = run_guard()
    got_fail = len(fails) > 0
    if expect_guard_fail:
        report(name, got_fail, "守卫未变红（假绿）summary=%s" % summary)
    else:
        report(name, not got_fail, "守卫意外变红 summary=%s fails=%s" % (summary, fails[:3]))

    restore(key, backup)
    # 恢复校验：重跑必须全绿
    summary2, fails2 = run_guard()
    report(name + " · 恢复后守卫全绿", len(fails2) == 0,
           "summary=%s fails=%s" % (summary2, fails2[:3]))


def main():
    print("=" * 70)
    print("032 负向验证：守卫不是假绿")
    print("=" * 70)

    # ---------- 基线 ----------
    summary, fails = run_guard()
    report("基线：静态守卫全绿", len(fails) == 0, "summary=%s fails=%s" % (summary, fails[:3]))
    go_failed, log = run_go_test("CacheKey|PrivateCache|CacheReadWrite|CacheCallSites")
    report("基线：Go 缓存守卫全绿", not go_failed, log[-400:])

    # ---------- N1：信号工具改回无 ctx 版本 ----------
    case("N1 信号工具改回无 ctx 构造（应变红）",
         "wrapper",
         'tools = append(tools, NewDataToolWrapperWithCtx(\n\t\t"GetSignalRecords"',
         'tools = append(tools, NewDataToolWrapper(\n\t\t"GetSignalRecords"')

    # ---------- N2：信号工具硬编码 userID=0 ----------
    case("N2 信号工具硬编码 userID=0（应变红）",
         "wrapper",
         "GetSignalRecordPage(*query, agentUserID(ctx))",
         "GetSignalRecordPage(*query, 0)")

    # ---------- N3：data 层信号工具硬编码 0 ----------
    case("N3 data 层信号工具硬编码 userID=0（应变红）",
         "data_tool",
         "GetSignalRecordPage(*query, ctx.UserID)",
         "GetSignalRecordPage(*query, 0)")

    # ---------- N4：缓存键去掉用户隔离段 ----------
    case("N4 缓存键去掉用户隔离段（应变红）",
         "cache",
         r're:\tscope := ""\n\tif isPrivateCacheScopedTool\(toolName\) \{\n(?:\t\t.*\n)*?\t\}',
         "\tscope := \"\"\n\t_ = isPrivateCacheScopedTool(toolName)")

    # ---------- N5：缓存调用点硬编码 0 ----------
    case("N5 缓存读调用点硬编码 userID=0（Go 守卫应变红）",
         "wrapper",
         "getCachedToolResult(t.name, agentUserID(ctx), argumentsInJSON)",
         "getCachedToolResult(t.name, 0, argumentsInJSON)",
         go_pattern="CacheCallSites|CacheKey|PrivateCache|CacheReadWrite")

    # ---------- N6：私有工具移出隔离名单 ----------
    case("N6 私有工具移出隔离名单（应变红）",
         "cache",
         # 034 批次：名单注释被改写（TTL 说明移到名单头），锚点不能再写死行尾注释。
         # 用「可选行尾注释」容忍实现演进，仍是精确锁定这一行而非裸子串。
         r're:\t"GetTradingRecordList":\s+true,(?: [^\n]*)?\n',
         '')

    # ---------- N7：全局工具也被加了用户段（内存 ×N，行为退化） ----------
    case("N7 全局工具也被加用户段（应变红）",
         "cache",
         r're:\tif isPrivateCacheScopedTool\(toolName\) \{\n(?:\t\t.*\n)*?\t\}',
         "\tscope = userScopeSegment(userID) + \"@0|\"\n")

    # ---------- N8：At 字段注释回退（原注释是错的） ----------
    case("N8 At 字段错误注释回退（应变红）",
         "models",
         "既不用于排序也不用于未读角标",
         "用于排序与未读角标")

    # ---------- N9：删除表语义声明 ----------
    case("N9 删除表语义声明（应变红）",
         "models",
         "用户监控实例流水",
         "信号流水表")

    # ---------- N10：桌面端绑定被改动（零 diff 守卫） ----------
    desk = ROOT + "/app_signal_monitor.go"
    if os.path.exists(desk):
        backup = read(desk)
        s2 = backup + "\n// 032 桌面端零改动探针\n"
        write(desk, s2)
        summary, fails = run_guard()
        report("N10 桌面端绑定改动（应变红）", len(fails) > 0,
               "守卫未变红（假绿）summary=%s" % summary)
        write(desk, backup)
        summary2, fails2 = run_guard()
        report("N10 · 恢复后守卫全绿", len(fails2) == 0,
               "summary=%s" % summary2)
    else:
        report("N10 桌面端绑定改动（文件不存在，跳过）", False, desk)

    # ---------- N11：集成测试的负向（运行时真陈旧读） ----------
    # 静态守卫只能证明「代码写了 agentUserID(ctx)」；这一条证明运行时确有缺陷。
    #
    # ⚠️ 034 批次口径变更：私有读工具自 034 起一律不缓存
    # （外部写入口不可枚举，见 data_tools_cache.go 的 privateCacheScopeTools 注释），
    # 因此原「移除 buildCacheKey 隔离段 → 032 集成测试变红」已不可达：
    # 私有工具根本不进缓存，改 key 构造不影响运行时。
    # 本用例改为破坏 **034 的私有读硬闸**：删掉 cacheTTLForTool 里的
    # isPrivateCacheScopedTool 判定后，GetFollowedStocks 回落到 GroupBase
    # 组默认 60s → 外部写入后命中旧缓存 → 034 集成测试变红。
    # 这同时守住 033 的教训：只改精确表会漏掉组默认 TTL 的工具。
    backup_c = read(TARGETS["cache"])
    guard_re = r'\tif isPrivateCacheScopedTool\(name\) \{\n\t\treturn 0\n\t\}\n'
    broken_c, n = re.subn(guard_re, "\t// 034 hard guard removed\n", backup_c, count=1)
    if n > 0 and broken_c != backup_c:
        write(TARGETS["cache"], broken_c)
        go_failed, log = run_go_test("TestExternalWriteMustBeVisibleToPrivateReadTools/GetFollowedStocks")
        report("N11 移除 034 私有读硬闸后集成测试变红（运行时真陈旧读）", go_failed,
               "集成测试未变红:\n%s" % log[-500:])
        write(TARGETS["cache"], backup_c)
        go_failed2, log2 = run_go_test("TestExternalWrite|InvokableRun")
        report("N11 · 恢复后集成测试全绿", not go_failed2, log2[-300:])
    else:
        report("N11 移除 034 私有读硬闸后集成测试变红", False, "锚点未命中（缓存实现已变？）")

    # ---------- 收尾：全量 Go 守卫重跑 ----------
    go_failed, log = run_go_test(".")
    report("收尾：Go 守卫全量通过", not go_failed, log[-600:])
    summary, fails = run_guard()
    report("收尾：静态守卫全绿", len(fails) == 0, "summary=%s fails=%s" % (summary, fails[:3]))

    print()
    print("=" * 70)
    print("032 负向验证: PASS=%d FAIL=%d" % (passed, failed))
    if failures:
        for f in failures:
            print("  - FAIL: %s" % f)
    print("=" * 70)
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
