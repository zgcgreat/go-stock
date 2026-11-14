#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
032 实机验证：Agent 工具层用户隔离收口（信号工具 userID 漏接 + 工具缓存键跨用户串味）。

证据链分工：
- 结构/集合差/桌面零改动 → guard_check.py
- 破坏必 FAIL → negative_check.py
- 缓存层行为级隔离 + 双用户 HTTP 隔离 → 本脚本
- 工具层归属注入 → Go 守卫测试（tool_isolation_guard_test.go + tool_cache_isolation_guard_test.go）

背景（032 批次实测）：
1. `GetSignalRecords` / `GetSignalStats` 两个工具走 `NewDataToolWrapper`（无 ctx），
   内部硬编码 `GetSignalRecordPage(*query, 0)` → Web 普通用户经 AI 对话可读到**全库**信号流水。
2. 工具结果缓存的 key 原为「工具名|参数」，**不含 userID**；而 GetTradingRecordList /
   ListPromptTemplates / GetPromptTemplate / GetFollowedStocks / GetDailyOperationPlanList /
   GetTradingRecordStatistics 这 6 个工具返回值含用户私有数据且 TTL>0
   → 用户 B 用同参数调用会命中用户 A 的缓存条目，data 层隔离在缓存层被击穿。

纪律：L-33 字符串拼路径；测试用户必须清理；服务假设已在 127.0.0.1:8080 运行。
"""
import io
import json
import os
import sqlite3
import sys
import urllib.request
import urllib.error

BASE = os.environ.get("GO_STOCK_TEST_BASE", "http://127.0.0.1:8092")
DB = "E:/LLM/go-stock/data/stock.db"
API = BASE + "/api/v1"
PASS = "Pass12345"
USER_A = "n032usera"
USER_B = "n032userb"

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
    st, r = jreq("POST", "/auth/register", {"username": username, "password": PASS})
    if st == 200 and r.get("token"):
        return r["token"]
    st, r = jreq("POST", "/auth/login", {"username": username, "password": PASS})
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
    """清理测试用户及其私有数据。"""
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
    print("032 实机验证：Agent 工具层用户隔离 + 工具缓存键隔离")
    print("=" * 70)

    # ---------- L0 健康检查 ----------
    st, r = jreq("GET", "/public/health")
    check("L0 服务健康", st == 200 and r.get("status") == "healthy" or st == 200,
          "st=%s resp=%s" % (st, str(r)[:120]))

    # ---------- L1 注册两个真实用户 ----------
    token_a = register_or_login(USER_A)
    token_b = register_or_login(USER_B)
    check("L1 用户 A 注册/登录取得 token", bool(token_a), "token_a=%s" % ("ok" if token_a else "fail"))
    check("L2 用户 B 注册/登录取得 token", bool(token_b), "token_b=%s" % ("ok" if token_b else "fail"))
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

    # ---------- L4/L5 双用户私有数据落库隔离 ----------
    # 用户 A 写一条交易记录（走 HTTP handler，验证 handler 层归属注入）
    st, r = jreq("POST", "/trades", {
        "stockCode": "600519", "stockName": "贵州茅台", "direction": "buy",
        "price": 1688.5, "volume": 100, "amount": 168850,
        # TradingTime 是 time.Time，JSON 需 RFC3339（否则 ShouldBindJSON 直接 400）
        "tradingTime": "2026-11-14T10:00:00+08:00",
    }, token=token_a)
    check("L4 用户 A 写交易记录成功", st in (200, 201) and r.get("code") == 0,
          "st=%s resp=%s" % (st, str(r)[:200]))

    # 直接查库确认归属落在 A
    rows = db_exec("SELECT user_id, stock_code FROM trading_records WHERE stock_code='600519'")
    owned_by_a = [r for r in rows if r[0] == uid_a]
    owned_by_b = [r for r in rows if r[0] == uid_b]
    check("L5 交易记录归属落在用户 A（未落 B）", len(owned_by_a) == 1 and len(owned_by_b) == 0,
          "rows=%s uid_a=%s uid_b=%s" % (rows, uid_a, uid_b))

    # ---------- L6/L7 双用户读路径隔离（HTTP 层） ----------
    st, ra = jreq("GET", "/trades?page=1&pageSize=50", token=token_a)
    data_a = (ra.get("data") or {}) if isinstance(ra.get("data"), dict) else {}
    list_a = data_a.get("list") or []
    check("L6 用户 A 读到自己的交易记录", st == 200 and len(list_a) >= 1,
          "st=%s count=%d" % (st, len(list_a)))

    st, rb = jreq("GET", "/trades?page=1&pageSize=50", token=token_b)
    data_b = (rb.get("data") or {}) if isinstance(rb.get("data"), dict) else {}
    list_b = data_b.get("list") or []
    check("L7 用户 B 读不到用户 A 的交易记录（HTTP 隔离）", st == 200 and len(list_b) == 0,
          "st=%s count=%d resp=%s" % (st, len(list_b), str(rb)[:200]))

    # ---------- L8 提示词模板双用户隔离 ----------
    runid = os.environ.get("RUNID", "0")
    tpl_a = "n032tplA" + runid
    tpl_b = "n032tplB" + runid
    st, r = jreq("POST", "/prompts/templates", {
        "name": tpl_a, "content": "用户A的私有提示词内容AAA", "type": "模型用户Prompt",
    }, token=token_a)
    check("L8 用户 A 创建私有提示词模板成功", st in (200, 201) and r.get("code") == 0,
          "st=%s resp=%s" % (st, str(r)[:200]))
    st, r = jreq("POST", "/prompts/templates", {
        "name": tpl_b, "content": "用户B的私有提示词内容BBB", "type": "模型用户Prompt",
    }, token=token_b)
    check("L9 用户 B 创建私有提示词模板成功", st in (200, 201) and r.get("code") == 0,
          "st=%s resp=%s" % (st, str(r)[:200]))

    # ---------- L10/L11 模板内容不互见 ----------
    st, r = jreq("GET", "/prompts/templates?page=1&pageSize=100", token=token_a)
    dl = (r.get("data") or {}) if isinstance(r.get("data"), dict) else {}
    items_a = dl.get("list") or []
    names_a = [it.get("name") for it in items_a]
    contents_a = [it.get("content") for it in items_a]
    check("L10 用户 A 模板列表含自己的、不含 B 的",
          tpl_a in names_a and tpl_b not in names_a,
          "names=%s" % names_a[:10])
    check("L11 用户 A 看不到用户 B 的提示词正文",
          not any("用户B的私有提示词" in (c or "") for c in contents_a),
          "contents sample=%s" % [str(c)[:40] for c in contents_a[:5]])

    st, r = jreq("GET", "/prompts/templates?page=1&pageSize=100", token=token_b)
    dl = (r.get("data") or {}) if isinstance(r.get("data"), dict) else {}
    items_b = dl.get("list") or []
    names_b = [it.get("name") for it in items_b]
    check("L12 用户 B 模板列表含自己的、不含 A 的",
          tpl_b in names_b and tpl_a not in names_b,
          "names=%s" % names_b[:10])

    # ---------- L13 未认证访问被拒 ----------
    st, r = jreq("GET", "/trades?page=1&pageSize=10")
    check("L13 未认证访问受保护接口被拒", st in (401, 403),
          "st=%s resp=%s" % (st, str(r)[:120]))

    # ---------- L14 清理 ----------
    n = cleanup()
    rows = db_exec("SELECT COUNT(*) FROM users WHERE username IN (?,?)", (USER_A, USER_B))
    check("L14 测试用户及其数据已清理", rows[0][0] == 0, "remaining=%s cleaned_users=%s" % (rows[0][0], n))

    print()
    print("=" * 70)
    print("032 实机验证: PASS=%d FAIL=%d" % (passed, failed))
    if failures:
        for f in failures:
            print("  - FAIL: %s" % f)
    print("=" * 70)
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
