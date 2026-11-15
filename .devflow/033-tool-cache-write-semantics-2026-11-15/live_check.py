#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""033 实机验证：缓存写语义收口后的**进程级回归**。

证据链分工（口径见 00-design.md §6，不夸大证据）：
- 集合差 / 实现层 / 桌面零 diff → guard_check.py
- 破坏必 FAIL（含调用层 L-70） → negative_check.py
- **Agent 工具缓存的行为级确定性证据** → Go 集成测试
  （tool_cache_write_semantics_integration_test.go，真实走 InvokableRun；
   工具调用由 LLM 决策，HTTP 层无法确定性触发指定工具，故不以「发中文碰运气」当证据）
- 本脚本：真实 Web 进程可启动 + 032 隔离回归 + 提示词写后 HTTP 立即可见 + 清理

纪律：字符串拼路径（L-33）；测试用户必须清理；8080 可能被用户自己的服务占用 →
本脚本走 8093，不主动 kill 任何进程。
"""
import io
import json
import os
import sqlite3
import sys
import urllib.request
import urllib.error

BASE = os.environ.get("GO_STOCK_TEST_BASE", "http://127.0.0.1:8093")
DB = "E:/LLM/go-stock/data/stock.db"
API = BASE + "/api/v1"
PASSWD = "Pass12345"
USER_A = "n033usera"
USER_B = "n033userb"

passed = 0
failed = 0
failures = []


def check(name, ok, detail=""):
    global passed, failed
    if ok:
        passed += 1
        print("[PASS] %s" % name)
    else:
        failed += 1
        failures.append(name)
        print("[FAIL] %s   %s" % (name, detail))


def jreq(method, path, body=None, token=None):
    url = API + path
    data = None
    headers = {}
    if token:
        headers["Authorization"] = "Bearer " + token
    if body is not None:
        data = json.dumps(body).encode("utf-8")
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=20) as r:
            return r.getcode(), json.loads(r.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        try:
            return e.code, json.loads(e.read().decode("utf-8"))
        except Exception:
            return e.code, {}
    except Exception as e:
        return 0, {"error": str(e)}


def register_or_login(username):
    st, r = jreq("POST", "/auth/register", {"username": username, "password": PASSWD})
    if st == 200 and r.get("token"):
        return r["token"]
    st, r = jreq("POST", "/auth/login", {"username": username, "password": PASSWD})
    if st == 200 and r.get("token"):
        return r["token"]
    return None


def db_exec(sql, params=()):
    conn = sqlite3.connect(DB)
    try:
        cur = conn.execute(sql, params)
        rows = cur.fetchall()
        conn.commit()
        return rows
    finally:
        conn.close()


def cleanup():
    conn = sqlite3.connect(DB)
    try:
        cur = conn.execute("SELECT id FROM users WHERE username IN (?,?)", (USER_A, USER_B))
        ids = [r[0] for r in cur.fetchall()]
        for uid in ids:
            for tbl in ("trading_records", "daily_operation_plan", "prompt_templates",
                        "signal_record", "ai_response_result"):
                try:
                    conn.execute("DELETE FROM %s WHERE user_id = ?" % tbl, (uid,))
                except Exception:
                    pass
            try:
                conn.execute("DELETE FROM settings WHERE user_id = ?", (uid,))
            except Exception:
                pass
        conn.execute("DELETE FROM users WHERE username IN (?,?)", (USER_A, USER_B))
        conn.commit()
    finally:
        conn.close()
    return len(ids)


def main():
    print("=" * 70)
    print("033 实机验证：进程级回归（工具层确定性证据见 Go 集成测试）")
    print("=" * 70)

    # ---------- L0 服务健康 ----------
    st, r = jreq("GET", "/public/health")
    check("L0 Web 服务健康（033 改动后进程可启动）", st == 200,
          "st=%s resp=%s" % (st, str(r)[:120]))

    # ---------- L1-L3 双用户 ----------
    token_a = register_or_login(USER_A)
    token_b = register_or_login(USER_B)
    check("L1 用户 A 注册/登录取得 token", bool(token_a))
    check("L2 用户 B 注册/登录取得 token", bool(token_b))
    if not token_a or not token_b:
        print("无法建立双用户，终止")
        cleanup()
        return 1
    rows = db_exec("SELECT id, username FROM users WHERE username IN (?,?)", (USER_A, USER_B))
    uid_a = uid_b = None
    for uid, uname in rows:
        if uname == USER_A:
            uid_a = uid
        elif uname == USER_B:
            uid_b = uid
    check("L3 双用户在库中可区分", uid_a is not None and uid_b is not None and uid_a != uid_b,
          "uid_a=%s uid_b=%s" % (uid_a, uid_b))

    # ---------- L4-L7 032 回归：交易记录双用户隔离 ----------
    st, r = jreq("POST", "/trades", {
        "stockCode": "600519", "stockName": "贵州茅台", "direction": "buy",
        "price": 1688.5, "volume": 100, "amount": 168850,
        "tradingTime": "2026-11-15T10:00:00+08:00",
    }, token=token_a)
    check("L4 用户 A 写交易记录成功", st in (200, 201) and r.get("code") == 0,
          "st=%s resp=%s" % (st, str(r)[:200]))
    rows = db_exec("SELECT user_id FROM trading_records WHERE stock_code='600519'")
    check("L5 交易记录归属落在 A、未落 B",
          sum(1 for x in rows if x[0] == uid_a) >= 1 and all(x[0] != uid_b for x in rows),
          "rows=%s uid_a=%s uid_b=%s" % (rows, uid_a, uid_b))
    st, ra = jreq("GET", "/trades?page=1&pageSize=50", token=token_a)
    la = ((ra.get("data") or {}) if isinstance(ra.get("data"), dict) else {}).get("list") or []
    check("L6 用户 A 读到自己的交易记录", st == 200 and len(la) >= 1,
          "st=%s count=%d" % (st, len(la)))
    st, rb = jreq("GET", "/trades?page=1&pageSize=50", token=token_b)
    lb = ((rb.get("data") or {}) if isinstance(rb.get("data"), dict) else {}).get("list") or []
    check("L7 用户 B 读不到用户 A 的交易记录（032 隔离回归）", st == 200 and len(lb) == 0,
          "st=%s count=%d" % (st, len(lb)))

    # ---------- L8-L11 提示词写后立即可见 + 双用户隔离 ----------
    # 注：这是 HTTP 层证据，证明 033 未污染 Web 读写链路；
    # Agent 工具缓存的写后失效由 Go 集成测试证明（见文件头口径说明）。
    runid = os.environ.get("RUNID", "0")
    tpl_a = "n033tplA" + runid
    tpl_b = "n033tplB" + runid
    st, r = jreq("POST", "/prompts/templates", {
        "name": tpl_a, "content": "用户A的私有提示词AAA", "type": "模型用户Prompt",
    }, token=token_a)
    check("L8 用户 A 创建私有提示词成功", st in (200, 201) and r.get("code") == 0,
          "st=%s resp=%s" % (st, str(r)[:200]))
    st, r = jreq("GET", "/prompts/templates?page=1&pageSize=100", token=token_a)
    items = ((r.get("data") or {}) if isinstance(r.get("data"), dict) else {}).get("list") or []
    check("L9 写后立即可见（HTTP 链路无陈旧缓存）", tpl_a in [x.get("name") for x in items],
          "names=%s" % [x.get("name") for x in items][:10])

    st, r = jreq("POST", "/prompts/templates", {
        "name": tpl_b, "content": "用户B的私有提示词BBB", "type": "模型用户Prompt",
    }, token=token_b)
    check("L10 用户 B 创建私有提示词成功", st in (200, 201) and r.get("code") == 0,
          "st=%s resp=%s" % (st, str(r)[:200]))
    st, r = jreq("GET", "/prompts/templates?page=1&pageSize=100", token=token_a)
    items_a = ((r.get("data") or {}) if isinstance(r.get("data"), dict) else {}).get("list") or []
    names_a = [x.get("name") for x in items_a]
    contents_a = [x.get("content") or "" for x in items_a]
    check("L11 用户 A 模板列表含自己的、不含 B 的", tpl_a in names_a and tpl_b not in names_a,
          "names=%s" % names_a[:10])
    check("L12 用户 A 看不到 B 的提示词正文",
          not any("用户B的私有提示词BBB" in c for c in contents_a))
    st, r = jreq("GET", "/prompts/templates?page=1&pageSize=100", token=token_b)
    items_b = ((r.get("data") or {}) if isinstance(r.get("data"), dict) else {}).get("list") or []
    names_b = [x.get("name") for x in items_b]
    check("L13 用户 B 模板列表含自己的、不含 A 的", tpl_b in names_b and tpl_a not in names_b,
          "names=%s" % names_b[:10])

    # ---------- L14 未认证 ----------
    st, r = jreq("GET", "/trades?page=1&pageSize=10")
    check("L14 未认证访问受保护接口被拒", st in (401, 403),
          "st=%s resp=%s" % (st, str(r)[:120]))

    # ---------- L15 清理 ----------
    n = cleanup()
    rows = db_exec("SELECT COUNT(*) FROM users WHERE username IN (?,?)", (USER_A, USER_B))
    check("L15 测试用户及其数据已清理", rows[0][0] == 0,
          "remaining=%s cleaned_users=%s" % (rows[0][0], n))

    print()
    print("=" * 70)
    print("033 实机验证: PASS=%d FAIL=%d" % (passed, failed))
    if failures:
        for f in failures:
            print("  - FAIL: %s" % f)
    print("=" * 70)
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
