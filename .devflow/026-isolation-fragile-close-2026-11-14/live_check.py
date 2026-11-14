#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""026 批次实机验证：agent_feedback 读路径接线 + 跨用户隔离 + ai_config created_at 保护。

用真实 HTTP 请求打真实服务，不 mock。
"""
import io
import json
import sqlite3
import time
import urllib.error
import urllib.request

BASE = "http://127.0.0.1:8080"
DB = "E:/LLM/go-stock/data/stock.db"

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


def http(method, path, body=None, token=None):
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"Content-Type": "application/json"} if data else {}
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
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
        return 0, {"error": str(e)}


def q(sql, args=()):
    c = sqlite3.connect(DB)
    try:
        cur = c.execute(sql, args)
        rows = cur.fetchall()
        c.commit()
        return rows
    finally:
        c.close()


def register(username, password="Pass12345"):
    st, body = http("POST", "/api/v1/auth/register", {"username": username, "password": password})
    token = body.get("token") if isinstance(body, dict) else None
    if not token:
        st, body = http("POST", "/api/v1/auth/login", {"username": username, "password": password})
        token = body.get("token") if isinstance(body, dict) else None
    return st, token, body


def main():
    # ── 准备两个用户 ────────────────────────────────────────────────
    st_a, tok_a, _ = register("u026alice")
    st_b, tok_b, _ = register("u026bob")
    check("注册 Alice 拿到 token", bool(tok_a), "status=%s" % st_a)
    check("注册 Bob 拿到 token", bool(tok_b), "status=%s" % st_b)
    if not tok_a or not tok_b:
        print("token 缺失，终止")
        return 1

    uid_a = q("SELECT id FROM users WHERE username='u026alice'")[0][0]
    uid_b = q("SELECT id FROM users WHERE username='u026bob'")[0][0]
    q("DELETE FROM agent_feedback WHERE user_id IN (?, ?)", (uid_a, uid_b))

    # ── T1: 改前读路径返回空；改后必须能读到自己的反馈 ─────────────
    st, body = http("POST", "/api/v1/user-profile/feedback", {
        "sessionId": "s026-alice", "question": "alice-question-026",
        "response": "alice-response-026", "rating": 1, "mode": "react",
    }, tok_a)
    check("T1 Alice 提交反馈成功", st == 200, "status=%s body=%s" % (st, str(body)[:120]))

    st, body = http("POST", "/api/v1/user-profile/feedback", {
        "sessionId": "s026-bob", "question": "bob-question-026",
        "response": "bob-response-026", "rating": -1, "mode": "react",
    }, tok_b)
    check("T2 Bob 提交反馈成功", st == 200, "status=%s" % st)

    rows = q("SELECT user_id, question FROM agent_feedback WHERE user_id IN (?, ?)",
             (uid_a, uid_b))
    check("T3 两条反馈已落库且归属正确", len(rows) == 2 and rows[0][0] == uid_a and rows[1][0] == uid_b,
          "rows=%s" % rows)

    # ── T4: 反馈列表读路径（改前恒为空） ─────────────────────────
    st, body = http("GET", "/api/v1/user-profile/feedback-list?page=1&pageSize=20", None, tok_a)
    data = body.get("data") if isinstance(body, dict) else None
    lst = data.get("list") if isinstance(data, dict) else None
    check("T4 Alice 读列表返回自己的 1 条", st == 200 and isinstance(lst, list) and len(lst) == 1,
          "status=%s total=%s len=%s" % (st, (data or {}).get("total"), len(lst) if isinstance(lst, list) else None))
    if isinstance(lst, list) and len(lst) == 1:
        check("T5 Alice 列表内容是她的反馈", lst[0].get("question") == "alice-question-026",
              "question=%s" % lst[0].get("question"))

    # ── T6: Bob 只能看到自己的 ───────────────────────────────────
    st, body = http("GET", "/api/v1/user-profile/feedback-list?page=1&pageSize=20", None, tok_b)
    data = body.get("data") if isinstance(body, dict) else None
    lst = data.get("list") if isinstance(data, dict) else None
    check("T6 Bob 读列表只返回自己的 1 条", st == 200 and isinstance(lst, list) and len(lst) == 1,
          "status=%s len=%s" % (st, len(lst) if isinstance(lst, list) else None))
    if isinstance(lst, list) and len(lst):
        blob = json.dumps(lst, ensure_ascii=False)
        check("T7 Bob 列表不含 Alice 的反馈原文", "alice-question-026" not in blob and "alice-response-026" not in blob)
        check("T8 Bob 列表含自己的反馈原文", "bob-question-026" in blob)

    # ── T9: 统计读路径（改前恒为 0） ─────────────────────────────
    st, body = http("GET", "/api/v1/user-profile/feedback-stats", None, tok_a)
    data = body.get("data") if isinstance(body, dict) else None
    check("T9 Alice 统计 total=1 up=1", st == 200 and isinstance(data, dict)
          and data.get("total") == 1 and data.get("upCount") == 1,
          "status=%s data=%s" % (st, data))

    st, body = http("GET", "/api/v1/user-profile/feedback-stats", None, tok_b)
    data = body.get("data") if isinstance(body, dict) else None
    check("T10 Bob 统计 total=1 down=1（不含 Alice 的好评）", st == 200 and isinstance(data, dict)
          and data.get("total") == 1 and data.get("downCount") == 1,
          "status=%s data=%s" % (st, data))

    # ── T11: 删除隔离（既有用例回归） ─────────────────────────────
    # 注意：AgentFeedback 内嵌 gorm.Model → Delete 是**软删**，
    # 行仍在表里但 deleted_at 非空。断言必须看 deleted_at（L-30 软删残留陷阱）。
    alice_ids = [r[0] for r in q("SELECT id FROM agent_feedback WHERE user_id=?", (uid_a,))]
    if alice_ids:
        aid = alice_ids[0]
        st, _ = http("DELETE", "/api/v1/user-profile/feedback/%d" % aid, None, tok_b)
        alive = q("SELECT COUNT(*) FROM agent_feedback WHERE id=? AND deleted_at IS NULL", (aid,))[0][0]
        check("T11 Bob 删不掉 Alice 的反馈", alive == 1, "存活=%d status=%s" % (alive, st))
        st, _ = http("DELETE", "/api/v1/user-profile/feedback/%d" % aid, None, tok_a)
        alive = q("SELECT COUNT(*) FROM agent_feedback WHERE id=? AND deleted_at IS NULL", (aid,))[0][0]
        check("T12 Alice 能删自己的反馈（软删后 deleted_at 非空）", alive == 0, "存活=%d" % alive)

    # ── T13: ai_config 保存不得抹零 created_at ────────────────────
    # 真实保存路径：PUT /api/v1/ai/configs，body 为 config 数组。
    st, body = http("GET", "/api/v1/ai/configs", None, tok_a)
    check("T13 GET /ai/configs 成功", st == 200, "status=%s" % st)

    probe_cfg = {
        "id": 0, "name": "026-probe", "baseUrl": "http://127.0.0.1:9/v1",
        "apiKey": "026-key", "modelName": "m", "maxTokens": 100,
        "timeOut": 30, "temperature": 0.7,
    }
    st, body = http("PUT", "/api/v1/ai/configs", [probe_cfg], tok_a)
    check("T13b Alice 新建私有 AI 配置成功", st == 200, "status=%s body=%s" % (st, str(body)[:150]))

    cfg_rows = q("SELECT id, created_at FROM ai_config WHERE user_id=?", (uid_a,))
    check("T13c Alice 的私有 AI 配置已落库", len(cfg_rows) >= 1, "rows=%s" % cfg_rows)

    if cfg_rows:
        cid = cfg_rows[0][0]
        orig_created = cfg_rows[0][1]
        # 二次保存：**不带 createdAt**（模拟客户端不回传库侧元信息）
        payload_cfg = {
            "id": cid, "name": "026-probe-renamed", "baseUrl": "http://127.0.0.1:9/v1",
            "apiKey": "026-key", "modelName": "m", "maxTokens": 100,
            "timeOut": 30, "temperature": 0.7,
        }
        st, body = http("PUT", "/api/v1/ai/configs", [payload_cfg], tok_a)
        new_created = q("SELECT created_at FROM ai_config WHERE id=?", (cid,))[0][0]
        check("T14 保存后 created_at 未被抹零", str(new_created) not in ("", "None", "0")
              and "0001" not in str(new_created) and str(new_created) == str(orig_created),
              "orig=%s new=%s status=%s" % (orig_created, new_created, st))
        renamed = q("SELECT name FROM ai_config WHERE id=?", (cid,))[0][0]
        check("T15 业务字段确实更新了", renamed == "026-probe-renamed", "name=%s" % renamed)

    # ── T16: 未登录不可读 ─────────────────────────────────────────
    st, body = http("GET", "/api/v1/user-profile/feedback-list")
    check("T16 未登录访问被拒", st in (401, 403), "status=%s" % st)

    print("\n" + "=" * 60)
    print("实机验证: %d 通过 / %d 失败" % (PASS, FAIL))
    print("=" * 60)
    return 1 if FAIL else 0


if __name__ == "__main__":
    rc = main()
    # 清理测试数据
    try:
        uids = [r[0] for r in q("SELECT id FROM users WHERE username IN ('u026alice','u026bob')")]
        if uids:
            marks = ",".join(["?"] * len(uids))
            q("DELETE FROM agent_feedback WHERE user_id IN (%s)" % marks, tuple(uids))
            q("DELETE FROM ai_config WHERE user_id IN (%s)" % marks, tuple(uids))
            q("DELETE FROM settings WHERE user_id IN (%s)" % marks, tuple(uids))
            q("DELETE FROM users WHERE id IN (%s)" % marks, tuple(uids))
        print("测试数据已清理")
    except Exception as e:
        print("清理异常: %s" % e)
    raise SystemExit(rc)
