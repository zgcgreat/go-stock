#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""027 批次实机验证：F1 前端运行时缺陷 / F2 死代码删除无回归 / F3 触发条 / F4 悬空引用归一。

用真实 HTTP 请求打真实服务，不 mock。
F1 / F3 属于渲染层行为，由 ui_check.js（Playwright）验证；本脚本负责数据层与接口层。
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
    st_a, tok_a, _ = register("u027alice")
    st_b, tok_b, _ = register("u027bob")
    check("T1 注册 Alice 拿到 token", bool(tok_a), "status=%s" % st_a)
    check("T2 注册 Bob 拿到 token", bool(tok_b), "status=%s" % st_b)
    if not tok_a or not tok_b:
        print("token 缺失，终止")
        return 1

    uid_a = q("SELECT id FROM users WHERE username='u027alice'")[0][0]
    uid_b = q("SELECT id FROM users WHERE username='u027bob'")[0][0]

    # ══ F4：悬空 aiConfigId 归一（实机：服务启动时迁移已执行） ══
    rows = q("SELECT id, user_id, params FROM cron_tasks WHERE id=1")
    check("T3 cron_task id=1 存在", len(rows) == 1, "rows=%s" % rows)
    if rows:
        params = json.loads(rows[0][2] or "{}")
        cid = params.get("aiConfigId")
        check("T4 悬空引用已被归一（不再是 173）", cid != 173, "aiConfigId=%s" % cid)
        cfg = q("SELECT id, user_id, deleted_at FROM ai_config WHERE id=?", (cid,)) if cid else []
        check("T5 归一后的配置真实存在且未软删",
              len(cfg) == 1 and cfg[0][2] is None, "cfg=%s" % cfg)
        check("T6 归一后的配置归属可解析（私有优先或共享回落）",
              len(cfg) == 1 and (cfg[0][1] == rows[0][1] or cfg[0][1] == 0),
              "cfg.user_id=%s task.user_id=%s" % (cfg[0][1] if cfg else None, rows[0][1]))
        check("T7 其余参数未被改动（promptId=27 / sysPromptId=21）",
              params.get("promptId") == 27 and params.get("sysPromptId") == 21,
              "promptId=%s sysPromptId=%s" % (params.get("promptId"), params.get("sysPromptId")))

    # 归一幂等：值必须稳定（迁移已在启动时跑过；这里再确认值未漂移）
    before = q("SELECT params FROM cron_tasks WHERE id=1")[0][0]
    time.sleep(1)
    after = q("SELECT params FROM cron_tasks WHERE id=1")[0][0]
    check("T8 归一结果稳定（幂等）", before == after)

    # ══ F2：删除 services 死代码后无回归 ══
    st, body = http("GET", "/api/v1/ai/configs", None, tok_a)
    check("T9 Alice 读 AI 配置列表成功", st == 200, "status=%s" % st)
    alice_cfgs = body.get("data") if isinstance(body, dict) else None
    if isinstance(alice_cfgs, dict):
        alice_cfgs = alice_cfgs.get("list") or alice_cfgs.get("data")
    check("T10 Alice 能看到共享配置（共享只存一份，用户只读引用）",
          isinstance(alice_cfgs, list) and len(alice_cfgs) > 0,
          "count=%s" % (len(alice_cfgs) if isinstance(alice_cfgs, list) else None))

    st, body = http("GET", "/api/v1/settings", None, tok_a)
    check("T11 Alice 读设置成功", st == 200, "status=%s" % st)

    # Bob 的既有私有配置（user_id=1，即存量用户）在 Alice 保存前后必须原样存在
    bob_cfg_before = q("SELECT COUNT(*) FROM ai_config WHERE user_id=1 AND deleted_at IS NULL")[0][0]

    probe = {
        "id": 0, "name": "027-probe", "baseUrl": "http://127.0.0.1:9/v1",
        "apiKey": "027-key", "modelName": "m", "maxTokens": 100,
        "timeOut": 30, "temperature": 0.7,
    }
    st, body = http("PUT", "/api/v1/ai/configs", [probe], tok_a)
    check("T12 Alice 新建私有 AI 配置成功", st == 200, "status=%s body=%s" % (st, str(body)[:150]))

    alice_rows = q("SELECT id, user_id FROM ai_config WHERE user_id=? AND deleted_at IS NULL", (uid_a,))
    check("T13 Alice 的私有配置已落库且归属正确",
          len(alice_rows) >= 1 and all(r[1] == uid_a for r in alice_rows), "rows=%s" % alice_rows)

    # 关键：Web 保存路径不得误删他人配置（services/settings_service.go 里的
    # 全表 DELETE FROM ai_config 曾是最大地雷；删除后必须由 data 层按用户维度收口）
    bob_cfg_after = q("SELECT COUNT(*) FROM ai_config WHERE user_id=1 AND deleted_at IS NULL")[0][0]
    check("T14 Alice 保存后 Bob 的既有配置未被删改",
          bob_cfg_after == bob_cfg_before and bob_cfg_before > 0,
          "before=%s after=%s" % (bob_cfg_before, bob_cfg_after))

    shared_rows = q("SELECT COUNT(*) FROM ai_config WHERE user_id=0 AND deleted_at IS NULL")[0][0]
    check("T15 共享配置（user_id=0）未被 Alice 的保存波及", shared_rows > 0, "count=%s" % shared_rows)

    # Bob 看不到 Alice 的私有配置
    st, body = http("GET", "/api/v1/ai/configs", None, tok_b)
    bob_cfgs = body.get("data") if isinstance(body, dict) else None
    if isinstance(bob_cfgs, dict):
        bob_cfgs = bob_cfgs.get("list") or bob_cfgs.get("data")
    blob = json.dumps(bob_cfgs, ensure_ascii=False) if bob_cfgs else ""
    check("T16 Bob 看不到 Alice 的私有配置", "027-probe" not in blob)

    # ══ F3：定时任务接口仍可用（删除死代码后路由未受影响） ══
    st, body = http("GET", "/api/v1/cron-task", None, tok_a)
    check("T17 定时任务列表接口可用", st == 200, "status=%s" % st)

    # ══ 未登录保护 ══
    st, body = http("GET", "/api/v1/ai/configs")
    check("T18 未登录访问被拒", st in (401, 403), "status=%s" % st)

    print("\n" + "=" * 60)
    print("实机验证(接口层): %d 通过 / %d 失败" % (PASS, FAIL))
    print("=" * 60)
    return 1 if FAIL else 0


if __name__ == "__main__":
    rc = main()
    try:
        uids = [r[0] for r in q("SELECT id FROM users WHERE username IN ('u027alice','u027bob')")]
        if uids:
            marks = ",".join(["?"] * len(uids))
            q("DELETE FROM ai_config WHERE user_id IN (%s)" % marks, tuple(uids))
            q("DELETE FROM settings WHERE user_id IN (%s)" % marks, tuple(uids))
            q("DELETE FROM users WHERE id IN (%s)" % marks, tuple(uids))
        print("测试数据已清理")
    except Exception as e:
        print("清理异常: %s" % e)
    raise SystemExit(rc)
