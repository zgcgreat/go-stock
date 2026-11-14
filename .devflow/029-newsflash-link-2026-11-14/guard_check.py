#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""029 批次静态守卫（正向）：快讯链路 3 项接线（013 欠账收口）。

钉死的结构性约束：
  G00 提取非空自检（所有 func_body / region 抽取结果必须非空，否则断言恒真）
  G1  统一抓源节流：按 source 分键、60s、桌面端零调用
  G2  SSE 广播助手：事件名映射、仅增量非空才推、载荷与 GET /telegraph 同构
  G3  Web 后台任务：60s ticker + 交易时段门控 + 外媒常态采集 + 不碰白名单
  G4  四个抓源入口全部「节流 → 抓 → 接住增量 → 广播」（成对，不能丢返回值）
  G5  数据定性：telegraphs 共享型，绝不加 user_id / 按用户广播
  G6  前端 cleanup：Web 端 EventsOff 是 no-op，必须保存并调用 EventsOn 的返回值
  G7  范围边界：桌面端零 diff、HTTP 方法不变、白名单不变、web_handler 无全文件重排
  G8  产物与文档齐备

纪律（.devflow/memory/LESSONS.md）：
  L-31 断言必须剥注释后判定；L-42/G00 提取失败→空串→断言恒真；
  L-45 子串断言要落到实际赋值；L-58 全文件子串会被同族函数逃逸 → 必须落到具体函数体；
  L-33 本机 Python shim 与 os.path 有确定性互作 → 一律字符串拼路径。
"""

import io
import os
import re
import subprocess
import sys

ROOT = "E:/LLM/go-stock"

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
        content = io.open(ROOT + "/" + rel, encoding="utf-8").read()
    except Exception:
        return "", False
    return content, len(content.strip()) > 0


def strip_comments(src):
    """剥掉 // 行注释与 /* */ 块注释（保留字符串字面量内的内容）。"""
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


def func_body(src, name):
    """抽取 Go 函数/方法体（含签名行）；支持 `func (r *T) Name(` 形式。"""
    if not src:
        return ""
    m = re.search(r"\nfunc\s+(?:\([^)]*\)\s*)?" + re.escape(name) + r"\s*\(", src)
    if not m:
        return ""
    start = m.start() + 1
    brace = src.find("{", m.end())
    if brace < 0:
        return ""
    depth = 0
    i = brace
    while i < len(src):
        if src[i] == "{":
            depth += 1
        elif src[i] == "}":
            depth -= 1
            if depth == 0:
                return src[start:i + 1]
        i += 1
    return ""


def script_region(src):
    """抽取 Vue 单文件组件的 <script setup> 区（已剥注释）。"""
    s = src.find("<script setup>")
    if s < 0:
        return ""
    e = src.find("</script>", s)
    if e < 0:
        return ""
    return strip_comments(src[s:e])


def git_diff_empty(paths):
    try:
        out = subprocess.check_output(
            ["git", "diff", "--"] + paths, cwd=ROOT,
            stderr=subprocess.DEVNULL)
        return out.strip() == b""
    except Exception:
        return False


def git_diff_changed_lines(path):
    try:
        out = subprocess.check_output(
            ["git", "diff", "--numstat", "--", path], cwd=ROOT,
            stderr=subprocess.DEVNULL).decode("utf-8", "ignore").strip()
        if not out:
            return 0
        parts = out.split("\t")
        return int(parts[0]) + int(parts[1])
    except Exception:
        return -1


def main():
    files = {}
    rels = [
        ("throttle", "backend/data/news_fetch_throttle.go"),
        ("news_event", "internal/handlers/news_event.go"),
        ("web_handler", "internal/handlers/web_handler.go"),
        ("scheduler", "internal/webserver/scheduler.go"),
        ("app", "app.go"),
        ("models", "backend/models/models.go"),
        ("cron_guard", "backend/agent/cron_task_guard.go"),
        ("market_vue", "frontend/src/components/market.vue"),
        ("home_vue", "frontend/src/components/Home.vue"),
        ("server", "internal/webserver/server.go"),
        ("design", ".devflow/029-newsflash-link-2026-11-14/00-design.md"),
    ]
    for key, rel in rels:
        content, ok = read(rel)
        files[key] = content
        files[key + "_clean"] = strip_comments(content)

    # ── G00 提取非空自检 ────────────────────────────────────────────
    check("G00.1 11 个目标文件全部可读且非空",
          all(files[k].strip() for k, _ in rels),
          "缺失: " + ",".join(k for k, _ in rels if not files[k].strip()))
    sw = files["scheduler_clean"]
    wh = files["web_handler_clean"]
    bodies = {
        "ShouldFetchNews": func_body(files["throttle_clean"], "ShouldFetchNews"),
        "BroadcastNewsIncrement": func_body(files["news_event_clean"], "BroadcastNewsIncrement"),
        "Start": func_body(sw, "Start"),
        "runNewsFlashTask": func_body(sw, "runNewsFlashTask"),
        "fetchNewsFlash": func_body(sw, "fetchNewsFlash"),
        "fetchHotWords": func_body(sw, "fetchHotWords"),
        "RefreshTelegraphList": func_body(wh, "RefreshTelegraphList"),
        "GetHotWords": func_body(wh, "GetHotWords"),
    }
    check("G00.2 8 个关键函数体全部可提取（L-42 防空串恒真）",
          all(b.strip() for b in bodies.values()),
          "失败: " + ",".join(k for k, v in bodies.items() if not v.strip()))
    check("G00.3 market.vue / Home.vue 的 script setup 区可提取",
          bool(script_region(files["market_vue"])) and bool(script_region(files["home_vue"])))

    # ── G1 统一抓源节流 ─────────────────────────────────────────────
    th = bodies["ShouldFetchNews"]
    th_clean = files["throttle_clean"]
    check("G1.1 节流间隔 = 60 * time.Second",
          "NewsFetchThrottleInterval = 60 * time.Second" in th_clean)
    check("G1.2 节流状态是 map[string]time.Time（按 source 分键）",
          "map[string]time.Time" in th_clean)
    # ⚠️ L-58：落到「读取处」的具体语句，不能用裸子串
    # （同函数的赋值行 newsFetchLastTime[source] = now 会让裸子串断言假 PASS）
    check("G1.3 ShouldFetchNews 函数体按 source 读取节流表",
          bool(th) and re.search(r"if\s+last,\s*ok\s*:=\s*newsFetchLastTime\[source\]", th) is not None)
    check("G1.4 ShouldFetchNews 函数体有未到期 return false 分支",
          bool(th) and "return false" in th)
    check("G1.5 ShouldFetchNews 函数体到期更新时间戳",
          bool(th) and re.search(r"newsFetchLastTime\[source\]\s*=\s*now", th) is not None)
    check("G1.6 节流用 sync.Mutex 保护（并发安全）",
          "sync.Mutex" in th_clean and "newsFetchMu.Lock()" in th)
    check("G1.7 桌面端 app.go 零调用 ShouldFetchNews（桌面零影响）",
          "ShouldFetchNews" not in files["app_clean"])
    check("G1.8 节流只挡抓源、不挡读库：RefreshTelegraphList 仍返回 GetTelegraphList",
          "GetTelegraphList(source)" in bodies["RefreshTelegraphList"])

    # ── G2 SSE 广播助手 ─────────────────────────────────────────────
    ne = files["news_event_clean"]
    bc = bodies["BroadcastNewsIncrement"]
    check("G2.1 news_event.go 定义 BroadcastNewsIncrement",
          "func BroadcastNewsIncrement" in ne)
    check("G2.2 三个事件名映射精确（newTelegraph/newSinaNews/tradingViewNews）",
          all(re.search(r'"' + s + r'"\s*:\s*"' + e + r'"', ne)
              for s, e in [("财联社电报", "newTelegraph"),
                           ("新浪财经", "newSinaNews"),
                           ("外媒", "tradingViewNews")]))
    check("G2.3 函数体判空：nil 或空增量不广播",
          bool(bc) and "news == nil" in bc and "len(*news) == 0" in bc)
    check("G2.4 函数体调 BroadcastEvent（不是本地 EventsEmit）",
          bool(bc) and "BroadcastEvent(" in bc)
    check("G2.5 SSE 帧格式为 event/data 两行 + 空行",
          bool(bc) and 'event: %s\\ndata: %s\\n\\n' in bc)
    check("G2.6 载荷使用 json.Marshal（与 GET /telegraph 同 encoder）",
          bool(bc) and "json.Marshal(news)" in bc)
    check("G2.7 未知 source 不广播（fail-closed）",
          bool(bc) and re.search(r"if\s+!ok\s*\{", bc) is not None)
    check("G2.8 models.Telegraph 有 camelCase json tag（载荷契约）",
          'json:"title"' in files["models"] and 'json:"dataTime"' in files["models"])

    # ── G3 Web 后台任务 ─────────────────────────────────────────────
    st = bodies["Start"]
    run = bodies["runNewsFlashTask"]
    fetch = bodies["fetchNewsFlash"]
    hot = bodies["fetchHotWords"]
    check("G3.1 Start() 注册 runNewsFlashTask（内置 goroutine）",
          bool(st) and "go s.runNewsFlashTask()" in st)
    check("G3.2 runNewsFlashTask 用 60 * time.Second ticker",
          bool(run) and "time.NewTicker(60 * time.Second)" in run)
    check("G3.3 runNewsFlashTask 受 isTradingTime() 门控",
          bool(run) and "isTradingTime()" in run)
    check("G3.4 runNewsFlashTask 可由 stopChan 退出",
          bool(run) and "s.stopChan" in run)
    check("G3.5 fetchNewsFlash 含外媒 TradingViewNews()（013 核心欠账）",
          bool(fetch) and "TradingViewNews()" in fetch)
    check("G3.6 fetchNewsFlash 三源齐备",
          bool(fetch) and len(re.findall(r"ShouldFetchNews\(", fetch)) == 3)
    check("G3.7 fetchNewsFlash 有 recover 兜底",
          bool(fetch) and "recover()" in fetch)
    check("G3.8 fetchHotWords 两源同样走节流 + 广播",
          bool(hot) and len(re.findall(r"ShouldFetchNews\(", hot)) == 2
          and len(re.findall(r"BroadcastNewsIncrement\(", hot)) == 2)
    check("G3.9 scheduler.go import handlers（包依赖方向合法）",
          '"go-stock/internal/handlers"' in files["scheduler"])
    check("G3.10 SupportedCronTaskTypes 未新增 news_flash 类型（内置任务不走白名单）",
          "news_flash" not in files["cron_guard_clean"]
          and "newsflash" not in files["cron_guard_clean"])

    # ── G4 四入口接线（成对，不能丢返回值）────────────────────────
    rf = bodies["RefreshTelegraphList"]
    hw = bodies["GetHotWords"]
    check("G4.1 RefreshTelegraphList 三 case 各自节流 + 广播",
          bool(rf) and len(re.findall(r"ShouldFetchNews\(", rf)) == 3
          and len(re.findall(r"BroadcastNewsIncrement\(", rf)) == 3)
    check("G4.2 GetHotWords?refresh=1 两源接线",
          bool(hw) and len(re.findall(r"ShouldFetchNews\(", hw)) == 2
          and len(re.findall(r"BroadcastNewsIncrement\(", hw)) == 2)
    backend_all = (files["throttle_clean"] + files["news_event_clean"]
                   + wh + sw)
    n_should = len(re.findall(r"ShouldFetchNews\(", backend_all))
    n_bc = len(re.findall(r"BroadcastNewsIncrement\(", backend_all))
    check("G4.3 全仓 ShouldFetchNews 调用点 = 10（1 定义 + 10 调用）",
          n_should == 11, "实际 %d" % n_should)
    check("G4.4 全仓 BroadcastNewsIncrement 调用点 = 10（1 定义 + 10 调用）",
          n_bc == 11, "实际 %d" % n_bc)
    for fn in ["TelegraphList(30)", "GetSinaNews(30)", "TradingViewNews()"]:
        total = len(re.findall(re.escape(fn), backend_all))
        wrapped = len(re.findall(r"BroadcastNewsIncrement\([^\n]*" + re.escape(fn), backend_all))
        check("G4.5 抓源 %s 返回值全部被广播接住（%d/%d）" % (fn, wrapped, total),
              total > 0 and total == wrapped)
    check("G4.6 无遗留裸抓源调用（每次抓取都在 ShouldFetchNews 门内）",
          len(re.findall(r"ShouldFetchNews\(", backend_all)) ==
          len(re.findall(r"BroadcastNewsIncrement\(", backend_all)))

    # ── G5 数据定性：共享型，绝不加 user_id ────────────────────────
    m = re.search(r"type Telegraph struct\s*\{[^}]*\}", files["models"], re.S)
    tg = m.group(0) if m else ""
    check("G5.1 models.Telegraph 结构体可提取", bool(tg))
    check("G5.2 Telegraph 无 UserID / user_id 列（共享型只存一份）",
          bool(tg) and "UserID" not in tg and "user_id" not in tg)
    check("G5.3 新增两文件不引入 user_id",
          "user_id" not in files["throttle_clean"] and "user_id" not in files["news_event_clean"])
    check("G5.4 广播走全局 BroadcastEvent（不做按用户分发）",
          "GetUserIDFromContext" not in ne)

    # ── G6 前端 cleanup ─────────────────────────────────────────────
    mv = script_region(files["market_vue"])
    hv = script_region(files["home_vue"])
    check("G6.1 market.vue 定义 eventCleanups + onEvent helper",
          "const eventCleanups = []" in mv and "function onEvent(" in mv)
    check("G6.2 onEvent helper 保存 EventsOn 返回的 cleanup",
          bool(re.search(r"function onEvent\([^)]*\)\s*\{[^}]*const cleanup = EventsOn", mv, re.S)))
    check("G6.3 market.vue 五个订阅全部走 onEvent(",
          len(re.findall(r'onEvent\("', mv)) == 5,
          "实际 %d" % len(re.findall(r'onEvent\("', mv)))
    check("G6.4 market.vue 无裸 EventsOn(\"...\") 调用（L-58：落到实际调用形态）",
          len(re.findall(r'EventsOn\("', mv)) == 0)
    check("G6.5 market.vue 卸载时逐个调用 cleanup",
          "eventCleanups.forEach(fn => fn())" in mv)
    check("G6.6 market.vue 补上漏掉的 tradingViewNews 解绑",
          'EventsOff("tradingViewNews")' in mv)
    check("G6.7 market.vue 三个快讯订阅名齐备",
          all(n in mv for n in ["newTelegraph", "newSinaNews", "tradingViewNews"]))
    check("G6.8 Home.vue 保存 newTelegraph 的 cleanup",
          "newsEventCleanup = EventsOn(\"newTelegraph\"" in hv)
    check("G6.9 Home.vue 卸载时调用 cleanup",
          "newsEventCleanup()" in hv and "newsEventCleanup = null" in hv)
    nm = re.search(r"var newsEventNames\s*=\s*map\[string\]string\s*\{([^}]*)\}", ne, re.S)
    backend_names = set(re.findall(r':\s*"(\w+)"', nm.group(1))) if nm else set()
    front_all = set(re.findall(r'onEvent\("(\w+)"', mv)) | set(re.findall(r'EventsOn\("(\w+)"', hv))
    flash_names = set(["newTelegraph", "newSinaNews", "tradingViewNews"])
    front_flash = front_all & flash_names
    # ⚠️ 必须真比对「后端映射值」，只查前端订阅名是假 PASS（029 自检收紧）
    check("G6.10 后端事件名集合 = 前端快讯订阅名集合 = 三事件",
          bool(nm) and backend_names == flash_names and backend_names == front_flash,
          "后端=%s 前端=%s" % (sorted(backend_names), sorted(front_flash)))

    # ── G7 范围边界 ────────────────────────────────────────────────
    check("G7.1 app.go 与 frontend/wailsjs/ 零 diff（桌面端不改动）",
          git_diff_empty(["app.go", "frontend/wailsjs/"]))
    check("G7.2 cron_task_guard.go 零 diff（白名单未动）",
          git_diff_empty(["backend/agent/cron_task_guard.go"]))
    check("G7.3 server.go 零 diff（HTTP 方法与路由未改）",
          git_diff_empty(["internal/webserver/server.go"]))
    # ⚠️ 029 终检实测：不能依赖「工作区相对 HEAD 有 diff」——提交后 numstat=0 → 恒 FAIL。
    # 改为内容级证据：web_handler.go import 区历史遗留的单空格缩进仍在 ⇒ 未跑 gofmt -w 全文件重排。
    raw_wh = files["web_handler"]
    check("G7.4 web_handler.go 未被 gofmt 全文件重排（import 区历史格式仍在）",
          '\n "net/http"' in raw_wh and '\n "path/filepath"' in raw_wh)
    check("G7.5 设计文档存在且含 AC 与排除项",
          "## 7. 验收标准" in files["design"] and "## 6. 排除项" in files["design"])

    # ── G8 产物 ────────────────────────────────────────────────────
    dist_ok, _ = read("frontend/dist/index.html")
    check("G8.1 frontend/dist 已重建", bool(dist_ok))
    # 纯 Python 扫描产物（不启动外部 shell；本机 os.path 与 shim 有确定性互作 → 字符串拼路径）
    assets = ""
    try:
        adir = ROOT + "/frontend/dist/assets"
        for name in os.listdir(adir):
            if not name.endswith(".js"):
                continue
            p = adir + "/" + name
            if "tradingViewNews" in io.open(p, encoding="utf-8", errors="ignore").read():
                assets = p
                break
    except Exception:
        pass
    check("G8.2 dist 产物含 tradingViewNews（源码与产物同步）", bool(assets))

    print("")
    print("=" * 60)
    print("029 静态守卫: PASS=%d FAIL=%d" % (PASS, FAIL))
    print("=" * 60)
    return 0 if FAIL == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
