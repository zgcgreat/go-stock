# -*- coding: utf-8 -*-
"""036 负向验证：人为破坏桌面端派发链路的各层，守卫必须变红。

纪律（L-58 / L-67 / L-71 / L-72 / L-73）：
- 每个破坏前校验锚点命中、破坏后校验文件真的变了（空破坏 = 假绿）；
- 每个破坏后恢复，并校验文件逐字节还原（原始 CRLF 也不能丢）；
- 中断原子性：启动前对全部会改的文件做 bytes 快照，SIGTERM/SIGINT/atexit 无条件写回；
- 完整失效面：news 消费层 / 派发条件层 / 异步层 / 注入点层 / 测试资产层 /
  Web 对称层 / 绕过变量层；
- 守卫自身也要被审查：破坏后守卫必须 FAIL，恢复后必须 PASS。
"""
import atexit
import io
import os
import signal
import subprocess
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
GUARD = os.path.join(ROOT, ".devflow", "036-desktop-okx-signal-dispatch-2026-11-15", "guard_check.py")
DESKTOP = "app_signal_monitor.go"
WEB = "internal/handlers/signal_handler.go"
TEST = "app_signal_monitor_dispatch_test.go"

TOUCHED = (DESKTOP, WEB, TEST)
_SNAPSHOT = {}


def raw_read(rel):
    with open(os.path.join(ROOT, rel), "rb") as f:
        return f.read()


def raw_write(rel, data):
    with open(os.path.join(ROOT, rel), "wb") as f:
        f.write(data)


for _rel in TOUCHED:
    _SNAPSHOT[_rel] = raw_read(_rel)


def restore_all():
    for rel, data in _SNAPSHOT.items():
        try:
            if raw_read(rel) != data:
                raw_write(rel, data)
        except Exception:
            try:
                raw_write(rel, data)
            except Exception:
                pass


def _on_signal(_signum, _frame):
    restore_all()
    sys.exit(1)


atexit.register(restore_all)
signal.signal(signal.SIGTERM, _on_signal)
signal.signal(signal.SIGINT, _on_signal)


def run_guard():
    p = subprocess.run([sys.executable, GUARD], cwd=ROOT,
                       stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    out = p.stdout.decode("utf-8", "ignore")
    lines = [ln for ln in out.splitlines() if ln.startswith("TOTAL:")]
    return p.returncode, (lines[-1] if lines else out[-200:])


def mutate(rel, old, new):
    if old == new:
        raise RuntimeError("empty mutation definition")
    text = _SNAPSHOT[rel].decode("utf-8").replace("\r\n", "\n")
    if old not in text:
        raise RuntimeError("anchor NOT FOUND in %s: %r" % (rel, old[:80]))
    changed = text.replace(old, new, 1)
    if changed == text:
        raise RuntimeError("mutation did not change content (empty breakage)")
    raw_write(rel, changed.encode("utf-8"))
    after = raw_read(rel).decode("utf-8").replace("\r\n", "\n")
    if after == text:
        raise RuntimeError("file unchanged after write (empty breakage)")


CASES = [
    ("N1 派发条件被绕过", DESKTOP,
     "\tif len(news) > 0 {\n\t\tgo dispatchOKXSignalTrades(news)\n\t}",
     "\tif false {\n\t\tgo dispatchOKXSignalTrades(news)\n\t}"),
    ("N2 news 重新被 _ 丢弃", DESKTOP,
     "\tnews, err := data.NewSignalRecordService().SaveSignalRecords(items, 0)",
     "\t_, err := data.NewSignalRecordService().SaveSignalRecords(items, 0)"),
    ("N3 派发失去异步语义", DESKTOP,
     "\t\tgo dispatchOKXSignalTrades(news)",
     "\t\tdispatchOKXSignalTrades(news)"),
    ("N4 派发变量被换成空实现", DESKTOP,
     "var dispatchOKXSignalTrades = data.DispatchOKXSignalTrades",
     "var dispatchOKXSignalTrades = func([]models.SignalRecord) {}"),
    ("N5 绕过可注入派发变量", DESKTOP,
     "\t\tgo dispatchOKXSignalTrades(news)",
     "\t\tgo data.DispatchOKXSignalTrades(news)"),
    ("N6 测试资产丢失独立库", TEST,
     'db.Init(filepath.ToSlash(filepath.Join(t.TempDir(), "signal_dispatch_036.db")))',
     'db.Init(filepath.ToSlash(filepath.Join(os.TempDir(), "signal_dispatch_036.db")))'),
    ("N7 Web 对称侧派发被删", WEB,
     "\t\tgo data.DispatchOKXSignalTrades(news)",
     "\t\t_ = news"),
]

PASS, FAIL = 0, 0
for name, rel, old, new in CASES:
    restore_all()
    try:
        mutate(rel, old, new)
    except Exception as e:
        print("[FAIL] %s -> breakage setup: %s" % (name, e))
        FAIL += 1
        continue
    rc, tail = run_guard()
    caught = rc != 0
    restore_all()
    intact = all(raw_read(r) == _SNAPSHOT[r] for r in TOUCHED)
    rc2, tail2 = run_guard()
    recovered = rc2 == 0
    ok = caught and intact and recovered
    if ok:
        PASS += 1
        print("[PASS] %s -> guard FAIL(%s), restored byte-identical, guard PASS(%s)" % (name, tail, tail2))
    else:
        FAIL += 1
        print("[FAIL] %s -> caught=%s intact=%s recovered=%s | break=%s restore=%s"
              % (name, caught, intact, recovered, tail, tail2))

restore_all()
print("")
print("TOTAL: %d PASS / %d FAIL" % (PASS, FAIL))
sys.exit(0 if FAIL == 0 else 1)
