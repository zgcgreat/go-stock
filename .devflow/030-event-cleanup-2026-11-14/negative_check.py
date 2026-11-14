#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""030 批次负向验证：证明静态守卫真的能抓住破坏，而不是恒绿的摆设。

做法：逐个用例把源码/产物改坏（真实替换 + 校验内容确实变了），再断言对应守卫由绿变红。
      破坏后仍绿 = 假 PASS = 判定失败。每个用例 finally 恢复并校验哈希一致。

纪律（.devflow/memory/LESSONS.md）：
  L-37 破坏必须校验「内容真变了」，replace 静默 0 次 = 空破坏 = 假绿
  L-39 负向判定要「期望全集命中」
  L-46 守卫集合用名字标识，禁止用下标
  L-53 负向脚本不得污染工作区 → try/finally + 恢复哈希校验 + 收尾全绿
  L-58 全文件子串会被同族函数逃逸 → 用例专门测「cleanup 移到错误钩子」
  L-64 守卫不依赖未提交状态 → 负向脚本同样可在本批提交后重跑
  L-33 本机 Python shim 与 os.path 有确定性互作 → 一律字符串拼路径
"""

import hashlib
import io
import re
import subprocess
import sys

ROOT = "E:/LLM/go-stock"
BATCH = ROOT + "/.devflow/030-event-cleanup-2026-11-14"
GUARD_PATH = BATCH + "/guard_check.py"

PASS = 0
FAIL = 0


def check(name, ok, detail=""):
    global PASS, FAIL
    if ok:
        PASS += 1
        print("[PASS] %s %s" % (name, detail))
    else:
        FAIL += 1
        print("[FAIL] %s %s" % (name, detail))


def read(rel):
    with io.open(ROOT + "/" + rel, "r", encoding="utf-8", newline="") as f:
        return f.read()


def write(rel, content):
    with io.open(ROOT + "/" + rel, "w", encoding="utf-8", newline="") as f:
        f.write(content)


def sha(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def run_guard():
    p = subprocess.run([sys.executable, GUARD_PATH], capture_output=True, text=True)
    out = (p.stdout or "") + (p.stderr or "")
    # 守卫名称含空格与动态计数 → 保留整行，用「前缀匹配」判定（L-39 期望全集命中）
    failed = []
    for line in out.splitlines():
        m = re.match(r"\[FAIL\]\s+(.+)$", line.strip())
        if m:
            failed.append(m.group(1))
    return failed, out


def missing_from(failed, expect):
    return {e for e in expect if not any(f.startswith(e) for f in failed)}


C = "frontend/src/components/"


# (用例名, 文件, 锚点, 替换, 期望变红的守卫名集合)
CASES = [
    (
        "N1 App.vue 删掉 cleanup 调用",
        "frontend/src/App.vue",
        "  eventCleanups.forEach(fn => fn())\r\n  eventCleanups.length = 0",
        "  eventCleanups.length = 0",
        {"G4 App.vue cleanup 调用在某个卸载钩子函数体内"},
    ),
    (
        "N2 stock.vue 删掉 cleanup 调用（10 订阅大户）",
        C + "stock.vue",
        "  eventCleanups.forEach(fn => fn())\r\n  eventCleanups.length = 0",
        "  eventCleanups.length = 0",
        {"G4 stock.vue cleanup 调用在某个卸载钩子函数体内",
         "G4.1 stock.vue cleanup 落在第二个 onBeforeUnmount（清 10 个 EventsOff 的那个）"},
    ),
    (
        "N3 stock.vue 把 cleanup 移到第一个 onBeforeUnmount（L-54 行为级逃逸）",
        C + "stock.vue",
        "onBeforeUnmount(() => {\r\n  unwatch();\r\n});",
        "onBeforeUnmount(() => {\r\n  unwatch();\r\n  eventCleanups.forEach(fn => fn())\r\n  eventCleanups.length = 0\r\n});",
        {"G4.1 stock.vue cleanup 落在第二个 onBeforeUnmount（清 10 个 EventsOff 的那个）",
         "G4.2 stock.vue 第一个 onBeforeUnmount（仅 unwatch）不含 cleanup"},
    ),
    (
        "N4 stock.vue 漏接一个订阅（changeTab 改回裸 EventsOn）",
        C + "stock.vue",
        'onEvent("changeTab", async (msg) => {',
        'EventsOn("changeTab", async (msg) => {',
        {"G2 stock.vue 订阅点全部收编（10 处）", "G3 stock.vue 裸 EventsOn 残留"},
    ),
    (
        "N5 stock.vue 删掉一条既有 EventsOff（桌面端行为被破坏）",
        C + "stock.vue",
        '  EventsOff("warnMsg")\r\n',
        "",
        {"G5 stock.vue 既有 EventsOff 保留 10 条",
         "G5b stock.vue EventsOff 事件名清单完整"},
    ),
    (
        "N6 fund.vue 删掉 helper 的 typeof 判空",
        C + "fund.vue",
        "  if (typeof cleanup === 'function') eventCleanups.push(cleanup)",
        "  // 判空被移除",
        {"G1 fund.vue 具备 cleanup helper 四要素"},
    ),
    (
        "N7 agent-chat.vue 改掉 EventsOff 第二参（既有桌面写法被破坏）",
        C + "agent-chat.vue",
        'EventsOff("agent-message", handleAgentMessage)',
        'EventsOff("agent-message")',
        {"G6.1 agent-chat EventsOff 第二参 handleAgentMessage 原样保留"},
    ),
    (
        "N8 App.vue 把 newsPush 也收编（越界改桌面分支）",
        "frontend/src/App.vue",
        'EventsOn("newsPush", (data) => {',
        'onEvent("newsPush", (data) => {',
        {"G6.2 App.vue newsPush 仍是裸 EventsOn（仅桌面分支，未收编）",
         "G3 App.vue 裸 EventsOn 残留"},
    ),
    (
        "N9 PolicyNewsList.vue 删掉新增卸载钩子",
        C + "PolicyNewsList.vue",
        "onBeforeUnmount(() => {\r\n  eventCleanups.forEach(fn => fn())\r\n  eventCleanups.length = 0\r\n})\r\n",
        "",
        {"G4 PolicyNewsList.vue cleanup 调用在某个卸载钩子函数体内",
         "G6.3 PolicyNewsList 新增 onBeforeUnmount import 与钩子"},
    ),
    (
        "N10 FloatingAiAssistant.vue 懒注册改回裸 EventsOn",
        C + "FloatingAiAssistant.vue",
        "onEvent(AI_ASSISTANT_EVENT, onSummaryStockNews)",
        "EventsOn(AI_ASSISTANT_EVENT, onSummaryStockNews)",
        {"G2 FloatingAiAssistant.vue 订阅点全部收编（2 处）",
         "G6.4 FloatingAiAssistant 懒注册走 onEvent 且与标志复位同钩子"},
    ),
    (
        "N11 kline-analysis.vue 凭空新增一个 no-op EventsOff",
        C + "kline-analysis.vue",
        "  eventCleanups.forEach(fn => fn())",
        "  EventsOff('klineSelectStock')\r\n  eventCleanups.forEach(fn => fn())",
        {"G5 kline-analysis.vue 未凭空新增 EventsOff（原为 0）",
         "G6.5 kline-analysis 只加 cleanup、未新增 EventsOff"},
    ),
    (
        "N12 bridge 改成按事件名批量解绑（L-63 禁区）",
        "frontend/src/services/wails-bridge.js",
        "export function EventsOff(eventName) {",
        "export function EventsOff(eventName, callback) { // 030：越界改动",
        {"G7.1 bridge 的 EventsOff 仍是 Web no-op（未做按名批量解绑）"},
    ),
    (
        "N13 signalMonitor.ts 幂等单例被误改（越界）",
        C + "kline/signalMonitor.ts",
        "  if (started) return",
        "  // 030：幂等被移除\r\n  if (false) return",
        {"G7.5 signalMonitor.ts 幂等单例未被改动（if started return 在注册前）",
         "G7.6 signalMonitor.ts 幂等判断确实位于注册之前（行为级）"},
    ),
    (
        "N14 029 已修 market.vue 被 030 越界改动",
        C + "market.vue",
        "const eventCleanups = []",
        "// 030：越界改动\r\nconst eventCleanups = []",
        {"G7.7 029 已修 7 文件零 030 痕迹（内容级，非 git diff）"},
    ),
    (
        "N15 桌面端 app.go 被 030 越界改动",
        "app.go",
        "package main",
        "package main\n\n// 030：越界改动",
        {"G7.9 桌面端 app.go 零 030 痕迹"},
    ),
    (
        "N16 dist 产物回滚到旧 chunk（源码改了但没重建 dist）",
        "__DIST_ROLLBACK__",
        "", "",
        {"G8.1 dist 主 chunk 已重建（chunk 名变化 + 体积增长，对比固化基线）",
         "G8.2 dist 产物含 12 个新增 typeof 判空（\"function\" 字面量 +12）"},
    ),
]


def main():
    baseline, out = run_guard()
    check("N0 基线：负向验证开始前守卫必须全绿", not baseline,
          ("基线已红: " + ",".join(sorted(baseline))) if baseline else "")

    for name, rel, anchor, repl, expect in CASES:
        if rel == "__DIST_ROLLBACK__":
            # 产物回滚：把新主 chunk 内容替换为 029 基线特征（不依赖 dist-old-030 目录，
            # 与守卫 G8 一样自包含）。构造含 335 个 "function" 字面量的旧特征内容。
            import glob
            import os
            import shutil
            newf = [f for f in glob.glob(ROOT + "/frontend/dist/assets/*.js")
                    if "policyNewsUpdated" in io.open(f, encoding="utf-8", errors="ignore").read()]
            if not newf:
                check(name, False, "新主 chunk 未定位到")
                continue
            backup = newf[0] + ".n16bak"
            old_like = ("// 029 baseline chunk\n" +
                        '"function"\n' * 335 +
                        "policyNewsUpdated klineSelectStock newTelegraph\n")
            try:
                shutil.copyfile(newf[0], backup)
                with io.open(newf[0], "w", encoding="utf-8") as fh:
                    fh.write(old_like)
                failed, _ = run_guard()
                missing = missing_from(failed, expect)
                check(name, not missing,
                      "破坏后仍绿(假PASS): " + ",".join(sorted(missing)) if missing
                      else "如期变红: " + ",".join(sorted(expect)))
            finally:
                shutil.copyfile(backup, newf[0])
                os.remove(backup)
                restored = io.open(newf[0], encoding="utf-8", errors="ignore").read()
                check(name + "(恢复校验)", '"function"' in restored and "policyNewsUpdated" in restored,
                      "已还原")
            continue

        original = read(rel)
        if anchor and anchor not in original:
            check(name, False, "锚点未命中（破坏脚本失效）: " + anchor[:50])
            continue
        broken = original.replace(anchor, repl, 1) if anchor else original
        if sha(broken) == sha(original):
            check(name, False, "空破坏（内容未变）")
            continue
        try:
            write(rel, broken)
            on_disk = read(rel)
            if sha(on_disk) != sha(broken):
                check(name, False, "破坏未落盘")
                continue
            failed, _ = run_guard()
            missing = missing_from(failed, expect)
            if missing:
                check(name, False, "破坏后仍绿(假PASS): " + ",".join(sorted(missing)))
            else:
                check(name, True, "如期变红: " + ",".join(sorted(expect)))
        finally:
            write(rel, original)
            restored = read(rel)
            if sha(restored) != sha(original):
                check(name + "(恢复校验)", False, "文件未正确恢复！")
            else:
                check(name + "(恢复校验)", True, "已还原")

    final_failed, _ = run_guard()
    check("N17 收尾：全部还原后守卫重新全绿", not final_failed,
          ("仍红: " + ",".join(sorted(final_failed))) if final_failed else "")

    print("")
    print("=" * 62)
    print("030 负向验证: PASS=%d FAIL=%d" % (PASS, FAIL))
    print("=" * 62)
    return 0 if FAIL == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
