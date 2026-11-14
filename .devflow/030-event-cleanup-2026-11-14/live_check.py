#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""030 批次实机验证：事件订阅泄漏收口（纯前端改动）。

用真实 HTTP 请求打真实服务，不 mock。证据链分工（诚实标注）：
  - 12 文件 / 27 处订阅 ⊆ cleanup 收集点、既有 EventsOff 保留、排除项零改动 → guard_check.py
  - 人为破坏必须变红 → negative_check.py
  - 路由往返的监听器净增（行为级） → ui_check.js
  - 本脚本：服务健康 / dist 产物真实上线 / SSE 端点可达 / 关键接口无回归 / 无 5xx

纪律：L-33 字符串拼路径；测试用户必须清理；L-61 提取结果必须非空自检。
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

# 030 重建后的主 chunk（由 guard G8.1 实测得到）
EXPECTED_CHUNK = "index-DwXuSUQl.js"
OLD_CHUNK = "index-BOc8q3k2.js"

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


def http(method, path, body=None, token=None, timeout=30):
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
                return r.status, {"raw": raw}
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", "replace")
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, {"raw": raw[:400]}
    except Exception as e:
        return -1, {"error": str(e)}


def sse_reader(token, frames, stop):
    req = urllib.request.Request(
        BASE + "/api/v1/events/stream",
        headers={"Authorization": "Bearer " + token})
    try:
        with urllib.request.urlopen(req, timeout=20) as r:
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
    user = "n030live_" + ts

    st, body = http("GET", "/api/v1/public/health", timeout=10)
    check("L1 服务健康接口 200", st == 200 and body.get("status") == "healthy",
          str(body)[:120])

    st, body = http("POST", "/api/v1/auth/register",
                    {"username": user, "password": "Pass12345",
                     "email": user + "@n030.local"})
    token = body.get("token", "") if isinstance(body, dict) else ""
    check("L2 注册成功且响应体顶层有 token", st in (200, 201) and bool(token),
          "status=%s" % st)
    if not token:
        return 1

    rows = db_exec("select id from users where username=?", (user,))
    uid = rows[0][0] if rows else None
    check("L2b 测试用户 ID 提取非空（L-61 自检）", uid is not None, "uid=%s" % uid)
    if uid is None:
        return 1

    stop = threading.Event()
    try:
        # ── L3~L5：dist 产物真的上线了（不是只改了源码） ──────────
        st, body = http("GET", "/")
        html = body.get("raw", "") if isinstance(body, dict) else ""
        check("L3 首页 HTML 可读且非空（提取自检）", st == 200 and len(html) > 100,
              "status=%s len=%d" % (st, len(html)))
        check("L4 首页引用 030 重建后的主 chunk %s" % EXPECTED_CHUNK,
              len(html) > 100 and EXPECTED_CHUNK in html,
              "found=%s" % (EXPECTED_CHUNK in html))
        check("L4b 首页不再引用旧 chunk %s" % OLD_CHUNK,
              len(html) > 100 and OLD_CHUNK not in html)

        st2, body2 = http("GET", "/assets/" + EXPECTED_CHUNK, timeout=30)
        raw_js = body2.get("raw", "") if isinstance(body2, dict) else ""
        check("L5 新主 chunk 可经 HTTP 取到且非空", st2 == 200 and len(raw_js) > 100000,
              "status=%s len=%d" % (st2, len(raw_js)))
        check("L5b 新主 chunk 含本批关键事件名（压缩后仍保留）",
              len(raw_js) > 0 and "policyNewsUpdated" in raw_js
              and "klineSelectStock" in raw_js,
              "policyNewsUpdated=%s klineSelectStock=%s" %
              ("policyNewsUpdated" in raw_js, "klineSelectStock" in raw_js))

        # ── L6~L7：SSE 端点可达（bridge 的 EventsOn 会拉起该总线） ──
        frames = queue.Queue()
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
        check("L6 SSE /events/stream 可连接并完成握手",
              bool(handshake) and not str(handshake[0]).startswith("__ERR__"),
              str(handshake[:1])[:120])

        # ── L8~L10：关键接口无回归（本批零后端改动） ──────────────
        st3, body3 = http("GET", "/api/v1/telegraph", token=token)
        check("L7 GET /telegraph 仍 200 + data 数组（无回归）",
              st3 == 200 and isinstance(body3.get("data"), list),
              "status=%s" % st3)
        st4, body4 = http("GET", "/api/v1/knowledge-base/list", token=token)
        check("L8 知识库列表接口未 5xx（028 接线无回归）", st4 < 500,
              "status=%s" % st4)
        st5, body5 = http("GET", "/api/v1/hot-words", token=token)
        check("L9 热词接口未 5xx（029 抓源节流无回归）", st5 < 500,
              "status=%s" % st5)
        check("L10 全部实机请求无 5xx",
              all(s < 500 for s in (st, st2, st3, st4, st5)),
              "statuses=%s" % [st, st2, st3, st4, st5])
    finally:
        stop.set()
        # 清理测试用户及其私有数据（与 029 同口径）
        con = sqlite3.connect(DB, timeout=10)
        cur = con.cursor()
        tabs = [r[0] for r in cur.execute(
            "select name from sqlite_master where type='table'").fetchall()]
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
        check("L11 测试用户已清理", left == 0)

    print("")
    print("=" * 62)
    print("030 实机验证: PASS=%d FAIL=%d" % (PASS, FAIL))
    print("=" * 62)
    return 0 if FAIL == 0 else 1


if __name__ == "__main__":
    raise SystemExit(main())
