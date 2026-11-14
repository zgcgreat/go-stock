#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""029 批次负向验证：证明守卫真的能抓住破坏，而不是恒绿的摆设。

做法：逐个用例把源码改坏（真实替换 + 校验内容确实变了），再断言对应守卫由绿变红。
      破坏后仍绿 = 假 PASS = 判定失败。

纪律（.devflow/memory/LESSONS.md）：
  L-37 破坏必须校验「内容真变了」，replace 静默 0 次 = 空破坏 = 假绿
  L-39 负向判定要「期望全集命中」
  L-46 守卫集合用名字标识，禁止用下标
  L-53 读写文件显式 close
  L-58 全文件子串断言会被同族函数逃逸 → 本批 G1.3/G6.10 已在设计阶段收紧
  L-33 本机 Python 与 os.path 有确定性互作 → 一律字符串拼路径
"""

import hashlib
import io
import re
import subprocess
import sys

ROOT = "E:/LLM/go-stock"
BATCH = ROOT + "/.devflow/029-newsflash-link-2026-11-14"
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
    with io.open(ROOT + "/" + rel, encoding="utf-8", newline="") as f:
        return f.read()


def write(rel, content):
    with io.open(ROOT + "/" + rel, "w", encoding="utf-8", newline="") as f:
        f.write(content)


def sha(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def run_guard():
    p = subprocess.run([sys.executable, GUARD_PATH], capture_output=True, text=True)
    out = (p.stdout or "") + (p.stderr or "")
    failed = set()
    for line in out.splitlines():
        m = re.match(r"\[FAIL\]\s+(\S+)", line.strip())
        if m:
            failed.add(m.group(1))
    return failed, out


# (用例名, 文件, 锚点, 替换, 期望变红的守卫名集合)
CASES = [
    (
        "N1 节流间隔 60s 被改小",
        "backend/data/news_fetch_throttle.go",
        "const NewsFetchThrottleInterval = 60 * time.Second",
        "const NewsFetchThrottleInterval = 10 * time.Second",
        {"G1.1"},
    ),
    (
        "N2 节流退化成全局单例键（不再按 source 分键）",
        "backend/data/news_fetch_throttle.go",
        "if last, ok := newsFetchLastTime[source]; ok && now.Sub(last) < NewsFetchThrottleInterval {",
        'if last, ok := newsFetchLastTime["global"]; ok && now.Sub(last) < NewsFetchThrottleInterval {',
        {"G1.3"},
    ),
    (
        "N3 事件名映射被改错",
        "internal/handlers/news_event.go",
        '"财联社电报": "newTelegraph",',
        '"财联社电报": "newTelegraphX",',
        {"G2.2", "G6.10"},
    ),
    (
        "N4 去掉空增量判空（会推空数组刷屏）",
        "internal/handlers/news_event.go",
        "if news == nil || len(*news) == 0 {",
        "if false {",
        {"G2.3"},
    ),
    (
        "N5 SSE 帧丢掉 event 行（前端收不到具名事件）",
        "internal/handlers/news_event.go",
        'BroadcastEvent(fmt.Sprintf("event: %s\\ndata: %s\\n\\n", name, payload))',
        'BroadcastEvent(fmt.Sprintf("data: %s\\n\\n", payload))',
        {"G2.5"},
    ),
    (
        "N6 后台任务未注册（外媒永远不采集）",
        "internal/webserver/scheduler.go",
        "\tgo s.runNewsFlashTask()",
        "",
        {"G3.1"},
    ),
    (
        "N7 ticker 被改成 300s（交易时段节拍走样）",
        "internal/webserver/scheduler.go",
        "ticker := time.NewTicker(60 * time.Second)",
        "ticker := time.NewTicker(300 * time.Second)",
        {"G3.2"},
    ),
    (
        "N8 外媒后台采集被删（013 核心欠账回退）",
        "internal/webserver/scheduler.go",
        '\tif data.ShouldFetchNews("外媒") {\n\t\thandlers.BroadcastNewsIncrement("外媒", newsApi.TradingViewNews())\n\t}',
        "",
        {"G3.5", "G3.6", "G4.3"},
    ),
    (
        "N9 手动刷新丢掉抓源返回值（不广播增量）",
        "internal/handlers/web_handler.go",
        '\tcase "外媒":\n\t\tif data.ShouldFetchNews(source) {\n\t\t\tBroadcastNewsIncrement(source, newsApi.TradingViewNews())\n\t\t}',
        '\tcase "外媒":\n\t\tif data.ShouldFetchNews(source) {\n\t\t\tnewsApi.TradingViewNews()\n\t\t}',
        {"G4.1", "G4.5"},
    ),
    (
        "N10 给共享型 Telegraph 加 user_id（制造副本）",
        "backend/models/models.go",
        "type Telegraph struct {",
        'type Telegraph struct {\n\tUserID uint `json:"userId"`',
        {"G5.2"},
    ),
    (
        "N11 前端卸载不再调用 cleanup（Web 监听泄漏）",
        "frontend/src/components/market.vue",
        "  eventCleanups.forEach(fn => fn())",
        "  // cleanup removed",
        {"G6.5"},
    ),
    (
        "N12 一个订阅退回裸 EventsOn（绕过 cleanup helper）",
        "frontend/src/components/market.vue",
        'onEvent("tradingViewNews", (data) => {',
        'EventsOn("tradingViewNews", (data) => {',
        {"G6.3", "G6.4"},
    ),
    (
        "N13 Home.vue 不调用 cleanup",
        "frontend/src/components/Home.vue",
        "  if (typeof newsEventCleanup === 'function') newsEventCleanup()",
        "  // cleanup removed",
        {"G6.9"},
    ),
    (
        "N14 桌面端 app.go 误调用 Web 节流（桌面零影响被破坏）",
        "app.go",
        "func NewApp() *App {",
        'func NewApp() *App {\n\t_ = data.ShouldFetchNews("x")',
        {"G1.7", "G7.1"},
    ),
]


def main():
    baseline, out = run_guard()
    check("N0 基线：负向验证开始前守卫必须全绿", not baseline,
          ("基线已红: " + ",".join(sorted(baseline))) if baseline else "")

    for name, rel, anchor, repl, expect in CASES:
        original = read(rel)
        if anchor not in original:
            check(name, False, "锚点未命中（破坏脚本失效）")
            continue
        broken = original.replace(anchor, repl, 1)
        if sha(broken) == sha(original):
            check(name, False, "空破坏（内容未变）")
            continue
        try:
            write(rel, broken)
            # 校验破坏真的落盘（L-37 / L-53）
            on_disk = read(rel)
            if sha(on_disk) != sha(broken):
                check(name, False, "破坏未落盘")
                continue
            failed, _ = run_guard()
            missing = expect - failed
            if missing:
                check(name, False,
                      "破坏后仍绿(假PASS): " + ",".join(sorted(missing)))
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
    check("N15 收尾：全部还原后守卫重新全绿", not final_failed,
          ("仍红: " + ",".join(sorted(final_failed))) if final_failed else "")

    print("")
    print("=" * 60)
    print("029 负向验证: PASS=%d FAIL=%d" % (PASS, FAIL))
    print("=" * 60)
    return 0 if FAIL == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
