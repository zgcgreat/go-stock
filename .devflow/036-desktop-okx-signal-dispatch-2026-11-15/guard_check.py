# -*- coding: utf-8 -*-
"""036 静态守卫：桌面端 OKX 信号自动交易派发路径与 Web 端对称。

纪律（L-58 / L-65 / L-69 / L-73）：
- G00 提取自检：提取器返回空/过短一律 FAIL，不许空串让断言恒真；
- 剥注释后判定，避免注释里提到符号造成假 PASS；
- 守卫自身不依赖「相对 HEAD 有 diff」才能通过（clone 到干净机器、提交后仍可跑）；
- 锁实现层（news 消费 / 派发条件 / 异步）、对称层（Web handler）、
  破例边界层（其它桌面函数不变 + 明确不碰的文件无 036 改动）、测试资产层。
"""
import io
import os
import re
import subprocess
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
DESKTOP = "app_signal_monitor.go"
WEB = "internal/handlers/signal_handler.go"
TEST = "app_signal_monitor_dispatch_test.go"
DESIGN = ".devflow/036-desktop-okx-signal-dispatch-2026-11-15/00-design.md"
FORBIDDEN = ("app.go", "frontend/wailsjs/go/main/App.js", "internal/handlers/signal_handler.go")

PASS, FAIL = 0, 0


def read(rel):
    with io.open(os.path.join(ROOT, rel), encoding="utf-8") as f:
        return f.read().replace("\r\n", "\n")


def check(cond, name):
    global PASS, FAIL
    if cond:
        PASS += 1
        print("[PASS] " + name)
    else:
        FAIL += 1
        print("[FAIL] " + name)


def strip_go_comments(src):
    out = []
    for line in src.split("\n"):
        i = line.find("//")
        if i >= 0:
            line = line[:i]
        out.append(line)
    return "\n".join(out)


def go_func_body(src, pattern):
    m = re.search(pattern, src, re.S)
    return m.group(1) if m else ""


def git_numstat(path):
    """提交前锁小范围；提交后/无 git 时为 0，不误红。"""
    try:
        out = subprocess.check_output(
            ["git", "diff", "--numstat", "HEAD", "--", path],
            cwd=ROOT, stderr=subprocess.DEVNULL)
        s = out.decode("utf-8", "ignore").strip()
        if not s:
            return (0, 0)
        parts = s.split()
        return (int(parts[0]), int(parts[1]))
    except Exception:
        return (0, 0)


desktop_src = read(DESKTOP)
web_src = read(WEB)
test_src = read(TEST)
design_src = read(DESIGN)
desktop_code = strip_go_comments(desktop_src)
web_code = strip_go_comments(web_src)
# G5 也必须剥注释：测试文件的说明注释里会出现 t.TempDir() 等符号，
# 用原文判定会让「测试资产存在」断言恒真（036 负向 N6 实测抓到，L-58 变体）。
test_code = strip_go_comments(test_src)

d_body = go_func_body(desktop_code, r"func \(a \*App\) SaveSignalRecords\([^)]*\) string \{(.*?)\n\}")
w_body = go_func_body(web_code, r"func SaveSignalRecordsHandler\(c \*gin\.Context\) \{(.*?)\n\}")

# --- G00 提取自检（L-58：空提取 = 假绿） ---
check(len(desktop_src) > 2000, "G00 desktop source size ok (%d)" % len(desktop_src))
check(len(web_src) > 3000, "G00 web source size ok (%d)" % len(web_src))
check(len(d_body) > 150, "G00 desktop SaveSignalRecords body extracted (%d)" % len(d_body))
check(len(w_body) > 200, "G00 web SaveSignalRecordsHandler body extracted (%d)" % len(w_body))
check(len(test_code) > 500, "G00 test asset code (comments stripped) extracted (%d)" % len(test_code))

# --- G1 桌面不再丢弃 news ---
check("_, err" not in d_body, "G1 desktop does NOT discard news via blank identifier")
check(re.search(r"news\s*,\s*err\s*:=\s*data\.NewSignalRecordService\(\)\.SaveSignalRecords\(items,\s*0\)", d_body) is not None,
      "G1 desktop consumes news with desktop userID 0")

# --- G2 两端对称 ---
check(re.search(r"if\s+len\(news\)\s*>\s*0\s*\{", d_body) is not None, "G2 desktop gates dispatch on len(news)>0")
check(re.search(r"go\s+dispatchOKXSignalTrades\(news\)", d_body) is not None, "G2 desktop dispatches asynchronously")
check(re.search(r"news\s*,\s*err\s*:=\s*data\.NewSignalRecordService\(\)\.SaveSignalRecords\(items,\s*getUserID\(c\)\)", w_body) is not None,
      "G2 web consumes news with login user")
check(re.search(r"if\s+len\(news\)\s*>\s*0\s*\{", w_body) is not None, "G2 web gates dispatch on len(news)>0")
check(re.search(r"go\s+data\.DispatchOKXSignalTrades\(news\)", w_body) is not None, "G2 web dispatches asynchronously")

# --- G3 派发变量指向真实实现，且生产代码只用一次 ---
check(re.search(r"var\s+dispatchOKXSignalTrades\s*=\s*data\.DispatchOKXSignalTrades", desktop_code) is not None,
      "G3 dispatch var points to data.DispatchOKXSignalTrades")
check(desktop_code.count("dispatchOKXSignalTrades") == 2,
      "G3 dispatch var appears exactly twice in desktop code (decl + call), got %d" % desktop_code.count("dispatchOKXSignalTrades"))
check("data.DispatchOKXSignalTrades(news)" not in desktop_code,
      "G3 desktop does NOT bypass the injectable dispatch var")

# --- G4 破例边界：其它桌面函数原样 + 明确不碰的文件无 036 改动 ---
other_funcs = {
    "signalMonitorTick": 'runtime.EventsEmit(a.ctx, "signalMonitorTick")',
    "NotifySignal": '"newsPush"',
    "GetSignalRecordPage": "GetSignalRecordPage(query, 0)",
    "ClearSignalRecords": 'ClearSignalRecords("", 0)',
    "GetSignalStats": "GetSignalStats(query, 0)",
}
for fn, token in other_funcs.items():
    check(token in desktop_code, "G4 untouched desktop function: " + fn)
for rel in FORBIDDEN:
    check("036" not in read(rel), "G4 no 036 changes in " + rel)
added, deleted = git_numstat(DESKTOP)
check(added <= 20 and deleted <= 8,
      "G4 desktop diff within small-scope budget (+%d/-%d)" % (added, deleted))

# --- G5 测试资产（确定性证据，L-73） ---
test_tokens = [
    "t.TempDir()",
    "db.Init(",
    "AutoMigrate(&models.SignalRecord{})",
    "MigrateSignalRecordSchema()",
    "dispatchOKXSignalTrades = func",
    "DROP TABLE signal_record",
    "waitDispatch036(t, calls, true)",
    "waitDispatch036(t, calls, false)",
]
for token in test_tokens:
    check(token in test_code, "G5 test asset (comments stripped): " + token)

# --- G6 设计与证据口径 ---
check("破例边界" in design_src and "证据口径" in design_src, "G6 design doc scopes exception and evidence")

print("")
print("TOTAL: %d PASS / %d FAIL" % (PASS, FAIL))
sys.exit(0 if FAIL == 0 else 1)
