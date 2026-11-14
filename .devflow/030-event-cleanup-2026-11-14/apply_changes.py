# -*- coding: utf-8 -*-
"""
030 事件订阅泄漏收口 — 实施脚本（带精确断言，失败即中止）

纪律：
- 逐行保留原换行符（CRLF / LF 混合文件不做全文件重写）；
- 每个替换与插入锚点必须恰好命中 1 次；
- 只做「叠加 cleanup」，既有 EventsOff 一条不动；
- 不改 services/wails-bridge.js、wailsjs/**、后端、signalMonitor.ts。
"""
import io
import os
import sys

ROOT = "e:/LLM/go-stock"
SRC = ROOT + "/frontend/src"

HELPER_LINES = [
    "// 030：Web 端 EventsOff 是 no-op（services/wails-bridge.js），",
    "// 必须保存 EventsOn 返回的 cleanup 才能在卸载时真正移除监听；",
    "// 桌面端 Wails 同样返回 cleanup，与既有 EventsOff 并存（重复解绑幂等）。",
    "const eventCleanups = []",
    "function onEvent(name, callback) {",
    "  const cleanup = EventsOn(name, callback)",
    "  if (typeof cleanup === 'function') eventCleanups.push(cleanup)",
    "}",
]
CLEAN_LINES = [
    "  eventCleanups.forEach(fn => fn())",
    "  eventCleanups.length = 0",
]

# 每个文件：helper 插入锚点、订阅调用替换、清空代码插入锚点
SPEC = [
    dict(
        file="App.vue",
        helper_after='import Auth from "./utils/auth.js";',
        subs=[
            ('EventsOn("realtime_profit", (data) => {', 'onEvent("realtime_profit", (data) => {'),
            ('EventsOn("telegraph", (data) => {', 'onEvent("telegraph", (data) => {'),
            ('EventsOn("loadingMsg", (data) => {', 'onEvent("loadingMsg", (data) => {'),
        ],
        clean_after='  EventsOff("newsPush")',
        expect_events_on=2,  # helper 1 + newsPush（仅桌面分支，刻意保留）1
    ),
    dict(
        file="components/stock.vue",
        helper_after='import { KLINE_MODAL_CONTENT_STYLE, KLINE_MODAL_STYLE, useKlineModalFit } from "./kline/useKlineModalFit";',
        subs=[
            ('EventsOn("loadingDone", (data) => {', 'onEvent("loadingDone", (data) => {'),
            ('EventsOn("refresh", (data) => {', 'onEvent("refresh", (data) => {'),
            ('EventsOn("showSearch", (data) => {', 'onEvent("showSearch", (data) => {'),
            ('EventsOn("stock_price", (data) => {', 'onEvent("stock_price", (data) => {'),
            ('EventsOn("refreshFollowList", (data) => {', 'onEvent("refreshFollowList", (data) => {'),
            ('EventsOn("newChatStream", async (msg) => {', 'onEvent("newChatStream", async (msg) => {'),
            ('EventsOn("changeTab", async (msg) => {', 'onEvent("changeTab", async (msg) => {'),
            ('EventsOn("updateVersion", async (msg) => {', 'onEvent("updateVersion", async (msg) => {'),
            ('EventsOn("updateNeedAdmin", (msg) => {', 'onEvent("updateNeedAdmin", (msg) => {'),
            ('EventsOn("warnMsg", async (msg) => {', 'onEvent("warnMsg", async (msg) => {'),
        ],
        clean_after='  EventsOff("loadingDone")',
        expect_events_on=1,
    ),
    dict(
        file="components/about.vue",
        helper_after="import { zhCN } from 'date-fns/locale';",
        subs=[
            ('EventsOn("updateVersion",async (msg) => {', 'onEvent("updateVersion",async (msg) => {'),
            ('EventsOn("updateNeedAdmin", (msg) => {', 'onEvent("updateNeedAdmin", (msg) => {'),
        ],
        clean_after='  EventsOff("updateNeedAdmin")',
        expect_events_on=1,
    ),
    dict(
        file="components/DailyReview.vue",
        helper_after="import 'md-editor-v3/lib/preview.css'",
        subs=[
            ('EventsOn("dailyReviewGenerated", onGenerated)', 'onEvent("dailyReviewGenerated", onGenerated)'),
            ('EventsOn("dailyReviewProgress", onProgress)', 'onEvent("dailyReviewProgress", onProgress)'),
        ],
        clean_after='  EventsOff("dailyReviewProgress")',
        expect_events_on=1,
    ),
    dict(
        file="components/fund.vue",
        helper_after='import FundRanking from "./FundRanking.vue";',
        subs=[
            ('EventsOn("changeFundTab", async (msg) => {', 'onEvent("changeFundTab", async (msg) => {'),
        ],
        clean_after='  EventsOff("changeFundTab")',
        expect_events_on=1,
    ),
    dict(
        file="components/agent-chat.vue",
        helper_after="import 'tdesign-vue-next/es/style/index.css';",
        subs=[
            ('EventsOn("agent-message", handleAgentMessage)', 'onEvent("agent-message", handleAgentMessage)'),
        ],
        clean_after='  EventsOff("agent-message", handleAgentMessage)',
        expect_events_on=1,
    ),
    dict(
        file="components/PolicyNewsList.vue",
        helper_after="import {BrowserOpenURL, EventsOn} from '../../wailsjs/runtime/runtime'",
        subs=[
            ('EventsOn("policyNewsUpdated", () => {', 'onEvent("policyNewsUpdated", () => {'),
        ],
        # 该文件原本既无卸载钩子也无 EventsOff → 新增 onBeforeUnmount import 与钩子
        import_fix=("import {computed, onMounted, ref} from 'vue'",
                    "import {computed, onMounted, onBeforeUnmount, ref} from 'vue'"),
        new_hook_before="onMounted(() => {",
        expect_events_on=1,
    ),
    dict(
        file="components/PromptBacktest.vue",
        helper_after="import * as echarts from 'echarts'",
        subs=[
            ("EventsOn('promptBacktestProgress', onProgress)", "onEvent('promptBacktestProgress', onProgress)"),
        ],
        clean_after="  EventsOff('promptBacktestProgress')",
        expect_events_on=1,
    ),
    dict(
        file="components/kline-analysis.vue",
        helper_after="import { pinyin } from 'pinyin-pro'",
        subs=[
            ("EventsOn('klineSelectStock', stockChangeHandler)", "onEvent('klineSelectStock', stockChangeHandler)"),
        ],
        clean_after="onBeforeUnmount(() => {",
        expect_events_on=1,
    ),
    dict(
        file="components/knowledge-base-manager.vue",
        helper_after="// md-editor 主题：跟随应用暗色设置（与 skill-manager 一致）",
        subs=[
            ("EventsOn(KBQA_EVENT, handleKBQAStreamMessage)", "onEvent(KBQA_EVENT, handleKBQAStreamMessage)"),
        ],
        clean_after="  EventsOff(KBQA_EVENT)",
        expect_events_on=1,
    ),
    dict(
        file="components/FloatingAgentAssistant.vue",
        helper_after="import { useAgentStream, AGENT_EVENT, resolveModelLabel } from './agent/useAgentStream'",
        subs=[
            ("EventsOn(AGENT_EVENT, onAgentMessage)", "onEvent(AGENT_EVENT, onAgentMessage)"),
            ("EventsOn('updateSettings', loadAiConfigs)", "onEvent('updateSettings', loadAiConfigs)"),
        ],
        clean_after="  EventsOff('updateSettings')",
        expect_events_on=1,
    ),
    dict(
        file="components/FloatingAiAssistant.vue",
        helper_after="import { scopedKey } from '../utils/auth.js'",
        subs=[
            ("EventsOn(AI_ASSISTANT_EVENT, onSummaryStockNews)", "onEvent(AI_ASSISTANT_EVENT, onSummaryStockNews)"),
            ("EventsOn(PROMPT_TEMPLATES_CHANGED, loadPromptTemplates)", "onEvent(PROMPT_TEMPLATES_CHANGED, loadPromptTemplates)"),
        ],
        clean_after="  hasSummaryEvent = false",
        expect_events_on=1,
    ),
]


def fail(msg):
    print("FATAL: " + msg)
    sys.exit(1)


def main():
    total_subs = 0
    for spec in SPEC:
        path = SRC + "/" + spec["file"]
        if not os.path.isfile(path):
            fail("missing file: " + path)
        raw = io.open(path, "r", encoding="utf-8", newline="").read()

        crlf = raw.count("\r\n")
        nl = "\r\n" if crlf > (raw.count("\n") - crlf) else "\n"

        # 前置：不能有同名的既有标识符，避免覆盖
        for token in ("eventCleanups", "function onEvent("):
            if token in raw:
                fail("%s already contains %s (refusing to overwrite)" % (spec["file"], token))

        # 1) import 修正（PolicyNewsList 专用）
        if spec.get("import_fix"):
            old, new = spec["import_fix"]
            if raw.count(old) != 1:
                fail("%s import_fix anchor count=%d" % (spec["file"], raw.count(old)))
            raw = raw.replace(old, new, 1)

        # 2) 订阅调用替换（每个恰好 1 次）
        for old, new in spec["subs"]:
            cnt = raw.count(old)
            if cnt != 1:
                fail("%s sub anchor count=%d for %s" % (spec["file"], cnt, old[:60]))
            raw = raw.replace(old, new, 1)
            total_subs += 1

        # 3) 插入 helper（在 setup 顶层的 import 之后）
        anchor = spec["helper_after"]
        if raw.count(anchor) != 1:
            fail("%s helper anchor count=%d" % (spec["file"], raw.count(anchor)))
        helper = nl.join(HELPER_LINES)
        raw = raw.replace(anchor, anchor + nl + helper, 1)

        # 4) 插入清空代码（落进正确的卸载钩子函数体）
        clean = nl.join(CLEAN_LINES)
        if spec.get("new_hook_before"):
            hook_anchor = spec["new_hook_before"]
            if raw.count(hook_anchor) != 1:
                fail("%s new_hook anchor count=%d" % (spec["file"], raw.count(hook_anchor)))
            hook = nl.join([
                "onBeforeUnmount(() => {",
                CLEAN_LINES[0],
                CLEAN_LINES[1],
                "})",
                "",
            ])
            raw = raw.replace(hook_anchor, hook + hook_anchor, 1)
        else:
            ca = spec["clean_after"]
            if raw.count(ca) != 1:
                fail("%s clean anchor count=%d" % (spec["file"], raw.count(ca)))
            raw = raw.replace(ca, ca + nl + clean, 1)

        # 后置断言
        n_on = raw.count("EventsOn(")
        if n_on != spec["expect_events_on"]:
            fail("%s EventsOn( count=%d expected=%d" % (spec["file"], n_on, spec["expect_events_on"]))
        if raw.count("onEvent(") != len(spec["subs"]) + 1:  # helper 定义里 1 次 + 调用
            fail("%s onEvent( count mismatch" % spec["file"])
        if raw.count("eventCleanups") < 4:
            fail("%s eventCleanups insufficient" % spec["file"])
        if "eventCleanups.forEach(fn => fn())" not in raw:
            fail("%s cleanup invocation missing" % spec["file"])

        io.open(path, "w", encoding="utf-8", newline="").write(raw)
        print("OK  %-42s subs=%2d  nl=%-6s EventsOn(=%d" %
              (spec["file"], len(spec["subs"]), "CRLF" if nl == "\r\n" else "LF", n_on))

    print("TOTAL subscriptions rewired: %d" % total_subs)


if __name__ == "__main__":
    main()
