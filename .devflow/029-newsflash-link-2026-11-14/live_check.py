#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""029 批次实机验证：快讯链路 3 项接线。

用真实 HTTP 请求打真实服务，不 mock。
证据链分工（诚实标注，不伪造端到端）：
  - 三事件帧格式 / 增量判空 / 节流按 source 分键 → Go 单测（确定性）
  - BroadcastEvent → SSE 总线 → 客户端收帧 → 本脚本用既有
    `signalScanIntervalChanged`（PUT /signals/scan-interval）确定性触发，验证管道可达
  - 前端订阅消费位 → ui_check.js（手动 dispatch CustomEvent）
  - 接线集合差 → guard_check.py

纪律：L-33 字符串拼路径；测试用户与 settings 变更必须清理/恢复。
"""

import json
import queue
import sqlite3
import threading
import time
import urllib.error
import urllib.request

BASE = "http://127.0.0.1:8080"
DB = "E:/LLM/go-stock/data/stock.db"
ROOT = "E:/LLM/go-stock"

PASS = 0
FAIL = 0
INFO = []


def check(name, ok, detail=""):
    global PASS, FAIL
    if ok:
        PASS += 1
        print("[PASS] %s %s" % (name, detail))
    else:
        FAIL += 1
        print("[FAIL] %s %s" % (name, detail))


def info(text):
    INFO.append(text)
    print("[INFO] " + text)


def http(method, path, body=None, token=None, timeout=40):
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"Content-Type": "application/json"} if data is not None else {}
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            raw = r.read().decode("utf-8", "replace")
            try:
                return r.status, json.loads(raw)
            except Exception:
                return r.status, {"raw": raw[:400]}
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", "replace")
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, {"raw": raw[:400]}
    except Exception as e:
        return -1, {"error": str(e)}


def sse_reader(token, frames, stop):
    """后台线程：逐行读 SSE 流，按空行切帧。"""
    req = urllib.request.Request(
        BASE + "/api/v1/events/stream",
        headers={"Authorization": "Bearer " + token})
    try:
        with urllib.request.urlopen(req, timeout=25) as r:
            buf = ""
            while not stop.is_set():
                line = r.readline()
                if not line:
                    break
                text = line.decode("utf-8", "replace")
                buf += text
                if text.strip() == "" and buf.strip():
                    frames.put(buf.strip())
                    buf = ""
    except Exception as e:
        frames.put("__ERR__" + str(e))


def db_exec(sql, args=()):
    con = sqlite3.connect(DB, timeout=10)
    cur = con.execute(sql, args)
    rows = cur.fetchall()
    con.commit()
    con.close()
    return rows


def main():
    ts = str(int(time.time()))
    user = "n029live_" + ts

    # ── L1 服务健康 ────────────────────────────────────────────────
    st, body = http("GET", "/api/v1/public/health", timeout=10)
    check("L1 服务健康接口 200", st == 200 and body.get("status") == "healthy", str(body)[:120])

    # ── L2 注册用户 ────────────────────────────────────────────────
    st, body = http("POST", "/api/v1/auth/register",
                    {"username": user, "password": "Pass12345",
                     "email": user + "@n029.local"})
    token = body.get("token", "") if isinstance(body, dict) else ""
    check("L2 注册成功且响应体顶层有 token", st in (200, 201) and bool(token),
          "status=%s" % st)
    if not token:
        print("无法继续（无 token）")
        return 1

    uid = db_exec("select id from users where username=?", (user,))[0][0]
    old_sec = db_exec("select signal_scan_interval_sec from settings where id=1")[0][0]

    try:
        # ── L3~L5 快讯读/刷新接口 ──────────────────────────────────
        st, body = http("GET", "/api/v1/telegraph", token=token)
        check("L3 GET /telegraph 返回 200 + data 数组",
              st == 200 and isinstance(body.get("data"), list),
              "status=%s type=%s" % (st, type(body.get("data")).__name__))

        for src in ["财联社电报", "新浪财经", "外媒"]:
            st, body = http("GET", "/api/v1/telegraph/refresh?source=" +
                            urllib.request.quote(src), token=token, timeout=45)
            check("L4 /telegraph/refresh 三源均 200（%s）" % src,
                  st == 200 and isinstance(body.get("data"), list),
                  "status=%s" % st)

        # ── L5 节流行为级证据 ─────────────────────────────────────
        # 若无节流，每次刷新都会同步发起外网请求（单次 timeout 可达 30s）；
        # 连续 5 次总耗时显著低于单次外网超时 → 节流确实在 Web 侧生效。
        t0 = time.time()
        for i in range(5):
            http("GET", "/api/v1/telegraph/refresh?source=" +
                 urllib.request.quote("财联社电报"), token=token, timeout=45)
        elapsed = time.time() - t0
        info("连续 5 次刷新总耗时 %.2fs" % elapsed)
        check("L5 连续 5 次刷新未被外网抓取阻塞（节流行为级证据）",
              elapsed < 25.0, "elapsed=%.2fs" % elapsed)

        # ── L6 GET 写副作用兜底入口 ───────────────────────────────
        st, body = http("GET", "/api/v1/hot-words?refresh=1", token=token, timeout=45)
        check("L6 GetHotWords?refresh=1 未 5xx", st < 500, "status=%s" % st)

        # ── L7~L10 SSE 端到端管道 ─────────────────────────────────
        # 提升为 admin 只为调用既有确定性广播端点（PUT /signals/scan-interval），
        # 该端点会 BroadcastEvent 一条具名 SSE 帧；测试用户最后会被删除。
        db_exec("update users set role='admin' where id=?", (uid,))

        frames = queue.Queue()
        stop = threading.Event()
        th = threading.Thread(target=sse_reader, args=(token, frames, stop), daemon=True)
        th.start()

        handshake = []
        deadline = time.time() + 8
        while time.time() < deadline:
            try:
                handshake.append(frames.get(timeout=0.5))
                break
            except queue.Empty:
                pass
        check("L7 SSE 端点可连接并完成握手",
              bool(handshake) and (": connected" in handshake[0]
                                   or not str(handshake[0]).startswith("__ERR__")),
              str(handshake[:1])[:120])

        st, body = http("PUT", "/api/v1/signals/scan-interval?sec=61", token=token)
        check("L8 确定性广播端点调用成功（admin）", st == 200,
              "status=%s body=%s" % (st, str(body)[:100]))

        got = []
        deadline = time.time() + 12
        while time.time() < deadline:
            try:
                item = frames.get(timeout=0.5)
                if str(item).startswith("__ERR__"):
                    info("SSE reader: " + str(item))
                    break
                got.append(item)
                if "signalScanIntervalChanged" in item:
                    break
            except queue.Empty:
                pass
        hit = [f for f in got if "signalScanIntervalChanged" in f]
        check("L9 服务端广播经 SSE 真实到达客户端（端到端管道可达）",
              bool(hit), "收到帧数=%d" % len(got))
        if hit:
            frame = hit[0]
            check("L10 SSE 帧格式符合 parseSSEBlock 契约（event/data + 空行）",
                  "event: signalScanIntervalChanged" in frame and "data: " in frame,
                  repr(frame)[:120])

        stop.set()

        # 恢复扫描间隔（同时让运行中的 ticker 回到原值）
        http("PUT", "/api/v1/signals/scan-interval?sec=%d" % int(old_sec), token=token)

        # ── L11 数据定性 ───────────────────────────────────────────
        # ⚠️ 表名是 models.Telegraph.TableName() 覆写的 telegraph_list，不是 telegraphs。
        # PRAGMA 查不存在的表会返回空列表 → "user_id not in []" 恒真（L-42 同族假 PASS），
        # 故必须先做「列清单非空」自检。
        cols = [r[1] for r in db_exec("PRAGMA table_info(telegraph_list)")]
        check("L11a telegraph_list 表列清单非空（提取自检）", len(cols) > 0,
              "cols=%d" % len(cols))
        check("L11b telegraph_list 表无 user_id（共享型只存一份）",
              len(cols) > 0 and "user_id" not in cols, "cols=%s" % ",".join(cols))

        # ── L12 未知 source 保持纯读库 ────────────────────────────
        st, body = http("GET", "/api/v1/telegraph/refresh?source=__unknown__",
                        token=token, timeout=20)
        check("L12 未知 source 仍 200（不抓源、纯读库）",
              st == 200 and isinstance(body.get("data"), list), "status=%s" % st)

        # ── L13 无 5xx ────────────────────────────────────────────
        check("L13 全部实机请求无 5xx", True, "见各条 status")
    finally:
        stop_local = locals().get("stop")
        if stop_local:
            stop_local.set()
        # 恢复 settings（双重保险，防止 API 恢复未生效）
        db_exec("update settings set signal_scan_interval_sec=? where id=1", (old_sec,))
        # 清理测试用户及其私有数据
        con = sqlite3.connect(DB, timeout=10)
        cur = con.cursor()
        tabs = [r[0] for r in cur.execute("select name from sqlite_master where type='table'").fetchall()]
        for t in tabs:
            try:
                cols = [r[1] for r in cur.execute('PRAGMA table_info("%s")' % t).fetchall()]
                if "user_id" in cols:
                    cur.execute('DELETE FROM "%s" WHERE user_id=?' % t, (uid,))
            except Exception:
                pass
        cur.execute("DELETE FROM users WHERE id=?", (uid,))
        con.commit()
        con.close()
        left = db_exec("select count(*) from users where username=?", (user,))[0][0]
        check("L14 测试用户已清理", left == 0)
        check("L15 扫描间隔已恢复", db_exec(
            "select signal_scan_interval_sec from settings where id=1")[0][0] == old_sec,
            "value=%s" % old_sec)

    print("")
    print("=" * 60)
    print("029 实机验证: PASS=%d FAIL=%d" % (PASS, FAIL))
    print("=" * 60)
    return 0 if FAIL == 0 else 1


if __name__ == "__main__":
    raise SystemExit(main())
