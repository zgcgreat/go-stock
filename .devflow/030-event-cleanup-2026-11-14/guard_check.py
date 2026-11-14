#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""030 批次静态守卫（正向）：事件订阅泄漏收口。

钉死的结构性约束：
  G00 提取非空自检（所有文件 / 钩子函数体抽取必须非空，否则断言恒真）
  G1  12 文件各有 cleanup helper（eventCleanups / onEvent / typeof 判空）
  G2  集合差：27 处订阅全部走 onEvent，事件名清单逐个对账（漏接即红）
  G3  EventsOn( 残留只允许 helper 内 1 处；App.vue 额外 +1（newsPush 刻意保留）
  G4  cleanup 调用必须落在**正确的卸载钩子函数体**内（stock.vue 双钩子专测）
  G5  既有 EventsOff 一条不少（桌面端有效，逐文件清单）
  G6  特殊形态：PolicyNewsList 新钩子 / kline-analysis 无凭空 EventsOff /
      FloatingAiAssistant 懒注册 / agent-chat 第二参 / App.vue newsPush 未收编
  G7  排除项内容级证据（桥接层 no-op / alias 链 / signalMonitor 幂等单例 /
      已修 7 文件与桌面端零 030 痕迹）—— 不依赖 git diff（L-64）
  G8  dist 产物证据（主 chunk 比 dist-old-030 大且 "function" 字面量 +12）
  G9  文档齐备

纪律（.devflow/memory/LESSONS.md）：
  L-61 元数据/抽取空结果会让断言恒真 → G00 自检
  L-58 全文件子串会被同族函数逃逸 → G4 落到具体钩子函数体
  L-54 行为级断言须证明路径被走过 → G4.1 验钩子含 EventsOff 清单
  L-62 断言口径必须等于改动边界 → G2 只统计本批 27 个事件名
  L-64 守卫不可依赖未提交状态 → 全篇内容级证据，提交后仍可运行
  L-33 本机 Python shim 与 os.path 有确定性互作 → 一律字符串拼路径
"""

import io
import os
import re
import sys
import glob

ROOT = "E:/LLM/go-stock"
BATCH = ".devflow/030-event-cleanup-2026-11-14"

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
    try:
        with io.open(ROOT + "/" + rel, "r", encoding="utf-8", newline="") as f:
            s = f.read()
        return s, len(s.strip()) > 0
    except Exception:
        return "", False


def strip_comments(src):
    """剥掉 // 行注释与 /* */ 块注释（保留字符串字面量）。"""
    if not src:
        return ""
    out = []
    i = 0
    n = len(src)
    in_str = False
    quote = ""
    while i < n:
        ch = src[i]
        if in_str:
            out.append(ch)
            if ch == "\\" and i + 1 < n:
                out.append(src[i + 1])
                i += 2
                continue
            if ch == quote:
                in_str = False
            i += 1
            continue
        if ch in ('"', "'", "`"):
            in_str = True
            quote = ch
            out.append(ch)
            i += 1
            continue
        if ch == "/" and i + 1 < n and src[i + 1] == "/":
            while i < n and src[i] != "\n":
                i += 1
            continue
        if ch == "/" and i + 1 < n and src[i + 1] == "*":
            i += 2
            while i + 1 < n and not (src[i] == "*" and src[i + 1] == "/"):
                i += 1
            i += 2
            continue
        out.append(ch)
        i += 1
    return "".join(out)


def hook_bodies(src, hook_name):
    """抽取所有 `hook_name(() => { ... })` 的函数体（括号配对，跳过字符串/注释）。"""
    src = strip_comments(src)
    bodies = []
    pat = re.escape(hook_name) + r"\s*\(\s*\(\s*\)\s*=>\s*\{"
    for m in re.finditer(pat, src):
        brace = m.end() - 1
        depth = 0
        i = brace
        while i < len(src):
            ch = src[i]
            if ch in ('"', "'", "`"):
                q = ch
                i += 1
                while i < len(src):
                    if src[i] == "\\":
                        i += 2
                        continue
                    if src[i] == q:
                        break
                    i += 1
            elif ch == "{":
                depth += 1
            elif ch == "}":
                depth -= 1
                if depth == 0:
                    bodies.append(src[brace + 1:i])
                    break
            i += 1
    return bodies


def all_unmount_bodies(src):
    return hook_bodies(src, "onBeforeUnmount") + hook_bodies(src, "onUnmounted")


# 12 文件 / 27 订阅，事件名清单逐一对账
SPEC = [
    ("App.vue", ["realtime_profit", "telegraph", "loadingMsg"],
     ["realtime_profit", "loadingMsg", "telegraph", "newsPush"], 2),
    ("components/stock.vue",
     ["loadingDone", "refresh", "showSearch", "stock_price", "refreshFollowList",
      "newChatStream", "changeTab", "updateVersion", "updateNeedAdmin", "warnMsg"],
     ["refresh", "showSearch", "stock_price", "refreshFollowList", "newChatStream",
      "changeTab", "updateVersion", "updateNeedAdmin", "warnMsg", "loadingDone"], 1),
    ("components/about.vue", ["updateVersion", "updateNeedAdmin"],
     ["updateVersion", "updateNeedAdmin"], 1),
    ("components/DailyReview.vue", ["dailyReviewGenerated", "dailyReviewProgress"],
     ["dailyReviewGenerated", "dailyReviewProgress"], 1),
    ("components/fund.vue", ["changeFundTab"], ["changeFundTab"], 1),
    ("components/agent-chat.vue", ["agent-message"], ["agent-message"], 1),
    ("components/PolicyNewsList.vue", ["policyNewsUpdated"], [], 1),
    ("components/PromptBacktest.vue", ["promptBacktestProgress"], ["promptBacktestProgress"], 1),
    ("components/kline-analysis.vue", ["klineSelectStock"], [], 1),
    ("components/knowledge-base-manager.vue", ["KBQA_EVENT"], ["KBQA_EVENT"], 1),
    ("components/FloatingAgentAssistant.vue", ["AGENT_EVENT", "updateSettings"],
     ["AGENT_EVENT", "updateSettings"], 1),
    ("components/FloatingAiAssistant.vue", ["AI_ASSISTANT_EVENT", "PROMPT_TEMPLATES_CHANGED"],
     ["AI_ASSISTANT_EVENT", "PROMPT_TEMPLATES_CHANGED"], 1),
]

# 既有 EventsOff 的完整调用形态（含 agent-chat 的第二参）
EVENTOFF_FORMS = {
    "components/agent-chat.vue": 'EventsOff("agent-message", handleAgentMessage)',
}


def main():
    files = {}
    # ── G00 提取非空自检 ────────────────────────────────────────────
    ok = True
    for rel, _, _, _ in SPEC:
        s, good = read("frontend/src/" + rel)
        files[rel] = s
        if not good:
            ok = False
    check("G00.1 12 个目标文件全部可读且非空", ok,
          "%d 文件" % len(files))
    hooks_ok = all(len(all_unmount_bodies(files[r])) > 0 for r, _, _, _ in SPEC)
    check("G00.2 每个文件都能抽到卸载钩子函数体（提取非空自检）", hooks_ok,
          "" if hooks_ok else "某文件抽取为空 → 后续断言会恒真")

    total_subs = 0
    for rel, subs, offs, expect_on in SPEC:
        s = files[rel]
        clean = strip_comments(s)
        tag = rel.split("/")[-1]

        # ── G1 helper 四要素 ────────────────────────────────────────
        helper = ("const eventCleanups = []" in clean
                  and "function onEvent(name, callback)" in clean
                  and "EventsOn(name, callback)" in clean
                  and "typeof cleanup === 'function'" in clean)
        check("G1 %s 具备 cleanup helper 四要素" % tag, helper)

        # ── G2 集合差：订阅点全部走 onEvent ─────────────────────────
        calls = re.findall(r"(?<!function )\bonEvent\(\s*(?:'([^']+)'|\"([^\"]+)\"|([A-Za-z_$][\w$]*))", clean)
        got = [a or b or c for a, b, c in calls]
        want = sorted(subs)
        check("G2 %s 订阅点全部收编（%d 处）" % (tag, len(want)),
              sorted(got) == want, "got=%s" % (sorted(got),))
        total_subs += len(want)

        # ── G3 EventsOn( 残留 ──────────────────────────────────────
        n_on = clean.count("EventsOn(")
        check("G3 %s 裸 EventsOn 残留=%d（期望 %d）" % (tag, n_on, expect_on),
              n_on == expect_on)

        # ── G4 cleanup 落在正确的卸载钩子函数体 ─────────────────────
        bodies = all_unmount_bodies(s)
        hit = [b for b in bodies if "eventCleanups.forEach(fn => fn())" in b
               and "eventCleanups.length = 0" in b]
        check("G4 %s cleanup 调用在某个卸载钩子函数体内" % tag, len(hit) == 1,
              "命中钩子数=%d" % len(hit))
        if rel == "components/stock.vue":
            # L-54：证明路径被走过 —— 含 cleanup 的钩子必须同时是那个清 10 个 EventsOff 的钩子
            right = bool(hit) and "EventsOff(\"loadingDone\")" in hit[0] and hit[0].count("EventsOff(") == 10
            check("G4.1 stock.vue cleanup 落在第二个 onBeforeUnmount（清 10 个 EventsOff 的那个）",
                  right, "钩子内 EventsOff 数=%d" % (hit[0].count("EventsOff(") if hit else -1))
            check("G4.2 stock.vue 第一个 onBeforeUnmount（仅 unwatch）不含 cleanup",
                  len(bodies) >= 2 and "eventCleanups" not in bodies[0],
                  "卸载钩子数=%d" % len(bodies))

        # ── G5 既有 EventsOff 一条不少 ──────────────────────────────
        if offs:
            n_off = clean.count("EventsOff(")
            check("G5 %s 既有 EventsOff 保留 %d 条" % (tag, len(offs)),
                  n_off == len(offs), "actual=%d" % n_off)
            # 提取 EventsOff 的**第一参数**集合：兼容带第二参的桌面写法
            # （agent-chat.vue: EventsOff("agent-message", handleAgentMessage)）
            off_calls = re.findall(
                r"EventsOff\(\s*(?:'([^']*)'|\"([^\"]*)\"|([A-Za-z_$][\w$]*))", clean)
            off_first = [a or b or c for a, b, c in off_calls]
            missing = [e for e in offs if e not in off_first]
            check("G5b %s EventsOff 事件名清单完整" % tag, not missing,
                  "missing=%s got=%s" % (missing, off_first))
        else:
            check("G5 %s 未凭空新增 EventsOff（原为 0）" % tag,
                  "EventsOff(" not in clean)

        # ── G6 特殊形态 ────────────────────────────────────────────
        if rel == "components/agent-chat.vue":
            check("G6.1 agent-chat EventsOff 第二参 handleAgentMessage 原样保留",
                  EVENTOFF_FORMS[rel] in clean)
        if rel == "App.vue":
            check("G6.2 App.vue newsPush 仍是裸 EventsOn（仅桌面分支，未收编）",
                  'EventsOn("newsPush"' in clean and 'onEvent("newsPush"' not in clean)
        if rel == "components/PolicyNewsList.vue":
            check("G6.3 PolicyNewsList 新增 onBeforeUnmount import 与钩子",
                  "onBeforeUnmount" in clean
                  and any("eventCleanups.forEach" in b for b in bodies))
        if rel == "components/FloatingAiAssistant.vue":
            lazy = "onEvent(AI_ASSISTANT_EVENT, onSummaryStockNews)" in clean
            same = bool(hit) and "hasSummaryEvent = false" in hit[0]
            check("G6.4 FloatingAiAssistant 懒注册走 onEvent 且与标志复位同钩子",
                  lazy and same)
        if rel == "components/kline-analysis.vue":
            check("G6.5 kline-analysis 只加 cleanup、未新增 EventsOff",
                  "EventsOff(" not in clean)

    check("G2.total 本批收编订阅总数=27", total_subs == 27, "actual=%d" % total_subs)

    # ── G7 排除项：内容级证据（提交后仍可运行） ─────────────────────
    bridge, _ = read("frontend/src/services/wails-bridge.js")
    bclean = strip_comments(bridge)
    check("G7.1 bridge 的 EventsOff 仍是 Web no-op（未做按名批量解绑）",
          "export function EventsOff(eventName) {" in bridge
          and "return window.runtime.EventsOff(eventName);" in bridge)
    check("G7.2 bridge 的 EventsOn 仍返回 cleanup",
          "return () => window.removeEventListener('web-event-' + eventName, handler);" in bridge)
    utils, _ = read("frontend/src/utils/wails-bridge.js")
    check("G7.3 utils/wails-bridge.js 仍是单行转发",
          utils.strip() == "export * from '../services/wails-bridge.js'")

    vite, _ = read("frontend/vite.config.js")
    alias_pairs = ["'../wailsjs/runtime'", "'../../wailsjs/runtime'",
                   "'../../../wailsjs/runtime'", "'../../wailsjs/runtime/runtime'"]
    check("G7.4 Vite alias 链覆盖 wailsjs/runtime 全部相对深度",
          all(a in vite for a in alias_pairs))

    sig, _ = read("frontend/src/components/kline/signalMonitor.ts")
    check("G7.5 signalMonitor.ts 幂等单例未被改动（if started return 在注册前）",
          "if (started) return" in sig and "eventCleanups" not in sig
          and "// 030：" not in sig)
    body_start = sig.find("export async function startSignalMonitors()")
    reg = sig.find("EventsOn('signalScanIntervalChanged'", body_start)
    check("G7.6 signalMonitor.ts 幂等判断确实位于注册之前（行为级）",
          body_start > 0 and reg > body_start
          and "if (started) return" in sig[body_start:reg])

    already_fixed = ["market.vue", "Home.vue", "MassBacktestPanel.vue",
                     "MarketSignalScanPanel.vue", "MassZoneScanPanel.vue",
                     "MorningStrategy.vue", "researchIndex.vue"]
    # ⚠️ 029 的 market.vue 本就有同款 onEvent helper（那是既有正确范式），
    # 不能用「是否存在 helper」判断 030 是否越界 → 只按本批独有注释标记判定。
    no030 = True
    dirty = []
    for f in already_fixed:
        s, _ = read("frontend/src/components/" + f)
        if "// 030：" in s:
            no030 = False
            dirty.append(f)
    check("G7.7 029 已修 7 文件零 030 痕迹（内容级，非 git diff）", no030,
          "" if no030 else "dirty=%s" % dirty)

    wailsjs_runtime, _ = read("frontend/wailsjs/runtime/runtime.js")
    check("G7.8 wailsjs 生成物零 030 痕迹",
          "// 030：" not in wailsjs_runtime and "eventCleanups" not in wailsjs_runtime)
    appgo, _ = read("app.go")
    check("G7.9 桌面端 app.go 零 030 痕迹", "// 030：" not in appgo and "eventCleanups" not in appgo)
    wh, _ = read("internal/handlers/web_handler.go")
    check("G7.10 web_handler.go 零 030 痕迹（未改 HTTP 方法契约）",
          "// 030：" not in wh and "eventCleanups" not in wh)

    # ── G8 dist 产物证据 ───────────────────────────────────────────
    # ⚠️ L-64 同类隐患：dist/ 与 dist-old-030/ 都被 .gitignore 排除、不进版本库，
    # 若守卫依赖本地旧目录做基线，换台机器/清理目录后就会恒 FAIL。
    # ⇒ 把 029 产物基线固化为常量（030 入场实测值），守卫完全自包含。
    BASELINE_NAME = "index-BOc8q3k2.js"   # 029 主 chunk
    BASELINE_LEN = 7006672                # 029 主 chunk 字节数
    BASELINE_FN = 335                     # 029 主 chunk 的 "function" 字面量计数
    HELPER_COUNT = 12                     # 030 新增 helper 数（每个 1 个 typeof 判空）

    def main_chunk(d):
        for f in glob.glob(ROOT + "/frontend/" + d + "/assets/*.js"):
            with io.open(f, encoding="utf-8", errors="ignore") as fh:
                s = fh.read()
            if "policyNewsUpdated" in s:
                return os.path.basename(f), len(s), s.count('"function"')
        return "", 0, 0

    new_name, new_len, new_fn = main_chunk("dist")
    check("G8.1 dist 主 chunk 已重建（chunk 名变化 + 体积增长，对比固化基线）",
          bool(new_name) and new_name != BASELINE_NAME and new_len > BASELINE_LEN,
          "%s %d B <- 基线 %s %d B" % (new_name, new_len, BASELINE_NAME, BASELINE_LEN))
    check("G8.2 dist 产物含 12 个新增 typeof 判空（\"function\" 字面量 +12）",
          new_fn - BASELINE_FN == HELPER_COUNT,
          "基线=%d 当前=%d delta=%d" % (BASELINE_FN, new_fn, new_fn - BASELINE_FN))
    check("G8.3 dist 产物仍含关键事件名（未被误删）",
          bool(new_name) and _chunk_has_events("dist"),
          "policyNewsUpdated / klineSelectStock / newTelegraph")

    # ── G9 文档齐备 ───────────────────────────────────────────────
    docs = ["00-design.md", "apply_changes.py", "guard_check.py",
            "negative_check.py", "live_check.py", "ui_check.js"]
    present = all(os.path.isfile(ROOT + "/" + BATCH + "/" + d) for d in docs)
    check("G9 030 批次设计与验证脚本齐备", present,
          "%d/%d" % (sum(os.path.isfile(ROOT + "/" + BATCH + "/" + d) for d in docs), len(docs)))

    print("")
    print("=" * 62)
    print("030 静态守卫: PASS=%d FAIL=%d" % (PASS, FAIL))
    print("=" * 62)
    return 0 if FAIL == 0 else 1


def _chunk_has_events(d):
    for f in glob.glob(ROOT + "/frontend/" + d + "/assets/*.js"):
        with io.open(f, encoding="utf-8", errors="ignore") as fh:
            s = fh.read()
        if ("policyNewsUpdated" in s and "klineSelectStock" in s
                and "newTelegraph" in s):
            return True
    return False


if __name__ == "__main__":
    sys.exit(main())
