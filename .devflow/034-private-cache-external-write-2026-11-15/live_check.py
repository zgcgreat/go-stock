#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""034 实机验证：私有读工具不缓存后的**进程级回归**。

证据链分工（延续 033 口径，不夸大证据）：
- 集合差 / 实现层 / 配置层 / 名单层 / 桌面零 diff → guard_check.py
- 破坏必 FAIL（含历史批次兼容层 L-72） → negative_check.py
- **Agent 工具缓存的行为级确定性证据** → Go 集成测试
  （tool_cache_external_write_integration_test.go，真实走 InvokableRun；
   工具调用由 LLM 决策，HTTP 层无法确定性触发指定工具，故不以「发中文碰运气」当证据）
- 本脚本：真实 Web 进程可启动 + 双用户隔离回归 + **外部写入口实证**
  （Web UI 写 / 跨进程直改 DB 写后 HTTP 立即可见）+ 清理

纪律：字符串拼路径；测试用户必须清理；8080 可能被用户自己的服务占用 →
本脚本走 8094，不主动 kill 任何进程。
"""
import io
import json
import os
import sqlite3
import sys
import urllib.request
import urllib.error

BASE = os.environ.get("GO_STOCK_TEST_BASE", "http://127.0.0.1:8094")
DB = "E:/LLM/go-stock/data/stock.db"
API = BASE + "/api/v1"
PASSWD = "Pass12345"
USER_A = "n034usera"
USER_B = "n034userb"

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
    ids = []
    try:
        cur = conn.execute("SELECT id FROM users WHERE username IN (?,?,?)",
                           (USER_A, USER_B, "n034probe"))
        ids = [r[0] for r in cur.fetchall()]
        for uid in ids:
            for tbl in ("trading_records", "daily_operation_plan", "prompt_templates",
                        "followed_stock", "signal_record", "ai_response_result"):
                try:
                    conn.execute("DELETE FROM %s WHERE user_id = ?" % tbl, (uid,))
                except Exception:
                    pass
            try:
                conn.execute("DELETE FROM settings WHERE user_id = ?", (uid,))
            except Exception:
                pass
        conn.execute("DELETE FROM users WHERE username IN (?,?,?)",
                     (USER_A, USER_B, "n034probe"))
        conn.commit()
    finally:
        conn.close()
    return len(ids)


def field(row, *names):
    """Web 服务的交易记录 JSON 用 PascalCase（ID/Price/StockCode），
    兼顾小写以容忍将来序列化口径变化 —— 字段名不应让实机断言假绿/假红。"""
    for n in names:
        if isinstance(row, dict) and row.get(n) is not None:
            return row[n]
    return None


def main():
    print("=" * 70)
    print("034 实机验证：进程级回归（工具层确定性证据见 Go 集成测试）")
    print("=" * 70)

    # ---------- L0 服务健康 ----------
    st, r = jreq("GET", "/public/health")
    check("L0 Web 服务健康（034 改动后进程可启动）", st == 200,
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
    trade_body = {
        "stockCode": "600519", "stockName": "贵州茅台", "direction": "buy",
        "price": 1688.5, "volume": 100, "amount": 168850,
        "tradingTime": "2026-11-15T10:00:00+08:00",
    }
    st, r = jreq("POST", "/trades", trade_body, token=token_a)
    check("L4 用户 A 写交易记录成功（Web UI 写入口实证）",
          st in (200, 201) and r.get("code") == 0, "st=%s resp=%s" % (st, str(r)[:200]))
    rows = db_exec("SELECT user_id, price FROM trading_records WHERE stock_code='600519'")
    check("L5 交易记录归属落在 A、未落 B",
          sum(1 for x in rows if x[0] == uid_a) >= 1 and all(x[0] != uid_b for x in rows),
          "rows=%s uid_a=%s uid_b=%s" % (rows, uid_a, uid_b))
    st, ra = jreq("GET", "/trades?page=1&pageSize=50", token=token_a)
    la = ((ra.get("data") or {}) if isinstance(ra.get("data"), dict) else {}).get("list") or []
    check("L6 用户 A 读到自己的交易记录（写后立即可见）", st == 200 and len(la) >= 1,
          "st=%s count=%d" % (st, len(la)))
    st, rb = jreq("GET", "/trades?page=1&pageSize=50", token=token_b)
    lb = ((rb.get("data") or {}) if isinstance(rb.get("data"), dict) else {}).get("list") or []
    check("L7 用户 B 读不到用户 A 的交易记录（032 隔离回归）", st == 200 and len(lb) == 0,
          "st=%s count=%d" % (st, len(lb)))

    # ---------- L8-L9 Web UI 更新写后立即可见 ----------
    trade_id = None
    for x in la:
        if field(x, "StockCode", "stockCode") == "600519":
            trade_id = field(x, "ID", "id")
            break
    if trade_id is None:
        r0 = db_exec("SELECT id FROM trading_records WHERE user_id=? AND stock_code='600519' LIMIT 1", (uid_a,))
        trade_id = r0[0][0] if r0 else None
    check("L8 定位到 A 的交易记录 ID", trade_id is not None, "id=%s list=%s" % (trade_id, str(la)[:200]))
    if trade_id is not None:
        upd = dict(trade_body)
        upd["id"] = trade_id
        upd["price"] = 1777.25
        st, r = jreq("PUT", "/trades/%s" % trade_id, upd, token=token_a)
        check("L9 Web UI 更新交易记录成功", st == 200 and r.get("code") == 0,
              "st=%s resp=%s" % (st, str(r)[:200]))
        st, r = jreq("GET", "/trades?page=1&pageSize=50", token=token_a)
        la2 = ((r.get("data") or {}) if isinstance(r.get("data"), dict) else {}).get("list") or []
        prices = [field(x, "Price", "price") for x in la2]
        check("L10 更新后 HTTP 读立即可见（Web 写入口无陈旧缓存）",
              any(p is not None and abs(float(p) - 1777.25) < 0.01 for p in prices),
              "prices=%s" % prices[:6])

    # ---------- L11 跨进程 / 运维写入口实证：直接改 DB ----------
    # 这条证明「不经过 InvokableRun 的写入口」真实存在：034 的 Go 集成测试
    # 正是用注入式数据源模拟它，而进程内 epoch 永远感知不到。
    db_exec("UPDATE trading_records SET price = 1888.75 WHERE user_id=? AND stock_code='600519'", (uid_a,))
    st, r = jreq("GET", "/trades?page=1&pageSize=50", token=token_a)
    la3 = ((r.get("data") or {}) if isinstance(r.get("data"), dict) else {}).get("list") or []
    prices3 = [field(x, "Price", "price") for x in la3]
    check("L11 直改 DB（外部写入口）后 HTTP 读立即可见",
          any(p is not None and abs(float(p) - 1888.75) < 0.01 for p in prices3),
          "prices=%s" % prices3[:6])
    st, r = jreq("GET", "/trades?page=1&pageSize=50", token=token_b)
    lb3 = ((r.get("data") or {}) if isinstance(r.get("data"), dict) else {}).get("list") or []
    check("L12 外部写入后用户 B 仍读不到 A 的数据", st == 200 and len(lb3) == 0,
          "st=%s count=%d" % (st, len(lb3)))

    # ---------- L13-L15 提示词双用户隔离（300s TTL 原最长的私有工具） ----------
    runid = os.environ.get("RUNID", "0")
    tpl_a = "n034tplA" + runid
    tpl_b = "n034tplB" + runid
    st, r = jreq("POST", "/prompts/templates", {
        "name": tpl_a, "content": "用户A的私有提示词AAA", "type": "模型用户Prompt",
    }, token=token_a)
    check("L13 用户 A 创建私有提示词成功", st in (200, 201) and r.get("code") == 0,
          "st=%s resp=%s" % (st, str(r)[:200]))
    st, r = jreq("GET", "/prompts/templates?page=1&pageSize=100", token=token_a)
    items_a = ((r.get("data") or {}) if isinstance(r.get("data"), dict) else {}).get("list") or []
    names_a = [x.get("name") for x in items_a]
    check("L14 用户 A 写后立即可见（HTTP 链路）", tpl_a in names_a, "names=%s" % names_a[:10])
    st, r = jreq("POST", "/prompts/templates", {
        "name": tpl_b, "content": "用户B的私有提示词BBB", "type": "模型用户Prompt",
    }, token=token_b)
    check("L15 用户 B 创建私有提示词成功", st in (200, 201) and r.get("code") == 0,
          "st=%s resp=%s" % (st, str(r)[:200]))
    st, r = jreq("GET", "/prompts/templates?page=1&pageSize=100", token=token_a)
    items_a2 = ((r.get("data") or {}) if isinstance(r.get("data"), dict) else {}).get("list") or []
    names_a2 = [x.get("name") for x in items_a2]
    contents_a2 = [x.get("content") or "" for x in items_a2]
    check("L16 用户 A 模板列表含自己的、不含 B 的",
          tpl_a in names_a2 and tpl_b not in names_a2, "names=%s" % names_a2[:10])
    check("L17 用户 A 看不到 B 的提示词正文",
          not any("用户B的私有提示词BBB" in c for c in contents_a2))

    # ---------- L18 未认证 ----------
    st, r = jreq("GET", "/trades?page=1&pageSize=10")
    check("L18 未认证访问受保护接口被拒", st in (401, 403),
          "st=%s resp=%s" % (st, str(r)[:120]))

    # ---------- L19 清理 ----------
    n = cleanup()
    rows = db_exec("SELECT COUNT(*) FROM users WHERE username IN (?,?,?)",
                   (USER_A, USER_B, "n034probe"))
    check("L19 测试用户及其数据已清理", rows[0][0] == 0,
          "remaining=%s cleaned_users=%s" % (rows[0][0], n))

    print()
    print("=" * 70)
    print("034 实机验证: PASS=%d FAIL=%d" % (passed, failed))
    if failures:
        for f in failures:
            print("  - FAIL: %s" % f)
    print("=" * 70)
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
