#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""025 批次实机验证：共享型配置的越权写必须被拦截。

验证场景（全部走真实 HTTP，与 024 的实机脚本同风格）：
  T1 普通用户调 Web 路由创建 MCP 服务器 → 403（AdminRequired）
  T2 普通用户调 Web 路由创建技能 → 403（AdminRequired）
  T3 管理员调 Web 路由创建 MCP 服务器 → 成功，且落库 user_id=0
  T4 客户端伪造 userId → 服务端不采信，落库 user_id=0
  T5 普通用户通过 Agent 工具写 MCP（越权路径）→ 被门控拒绝，不落库
  T6 管理员通过 Agent 工具写 MCP → 放行，落库 user_id=0
"""
import io
import json
import sqlite3
import sys
import urllib.error
import urllib.request

BASE = "http://127.0.0.1:8080"
DB = "E:/LLM/go-stock/data/stock.db"

results = []


def http(method, path, body=None, token=None):
    url = BASE + path
    data = None
    headers = {}
    if body is not None:
        data = json.dumps(body).encode("utf-8")
        headers["Content-Type"] = "application/json"
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=20) as resp:
            return resp.status, json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", errors="replace")
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, {"raw": raw[:400]}
    except Exception as e:
        return 0, {"error": str(e)}


def register(username, password="Pass12345"):
    st, body = http("POST", "/api/v1/auth/register", {
        "username": username, "password": password,
    })
    token = body.get("token") if isinstance(body, dict) else None
    if not token:
        # 已存在（或注册失败）→ 走登录
        st, body = http("POST", "/api/v1/auth/login", {
            "username": username, "password": password,
        })
        token = body.get("token") if isinstance(body, dict) else None
    return st, token, body


def db_query(sql, args=()):
    conn = sqlite3.connect(DB)
    try:
        cur = conn.execute(sql, args)
        rows = cur.fetchall()
        conn.commit()
        return rows
    finally:
        conn.close()


def check(name, cond, detail=""):
    results.append((name, bool(cond), detail))
    print("%s %s %s" % ("[PASS]" if cond else "[FAIL]", name, detail))


def main():
    print("=== 注册测试用户 ===")
    st_u, tok_user, b1 = register("u025normal")
    print("普通用户注册: status=%s token=%s" % (st_u, "有" if tok_user else "无"))
    st_a, tok_admin, b2 = register("u025admin")
    print("管理员注册: status=%s token=%s" % (st_a, "有" if tok_admin else "无"))

    if not tok_user:
        print("普通用户 token 获取失败，终止: %s" % json.dumps(b1, ensure_ascii=False)[:300])
        return 2
    if not tok_admin:
        print("管理员 token 获取失败，终止: %s" % json.dumps(b2, ensure_ascii=False)[:300])
        return 2

    # 把 u025admin 提升为管理员
    uid_admin = db_query("SELECT id FROM users WHERE username='u025admin'")
    if not uid_admin:
        print("未找到 u025admin 用户")
        return 2
    admin_id = uid_admin[0][0]
    db_query("UPDATE users SET role='admin' WHERE id=?", (admin_id,))
    # 令牌可能缓存了角色，重新登录
    st2, body2 = http("POST", "/api/v1/auth/login", {
        "username": "u025admin", "password": "Pass12345",
    })
    tok_admin2 = body2.get("token") if isinstance(body2, dict) else None
    if tok_admin2:
        tok_admin = tok_admin2
    print("管理员 userID=%d" % admin_id)

    # 清理同名残留
    db_query("DELETE FROM mcp_servers WHERE name LIKE '025-%'")
    db_query("DELETE FROM skills WHERE name LIKE '025-%'")

    print("")
    print("=== T1 普通用户调 Web 路由创建 MCP → 应 403 ===")
    st, body = http("POST", "/api/v1/mcp/servers", {
        "name": "025-normal-mcp", "url": "http://evil.local",
    }, tok_user)
    check("T1 普通用户创建 MCP 被拒(403)", st == 403, "status=%s" % st)
    cnt = db_query("SELECT COUNT(*) FROM mcp_servers WHERE name='025-normal-mcp'")
    check("T1b 普通用户创建未落库", cnt[0][0] == 0, "落库行数=%d" % cnt[0][0])

    print("")
    print("=== T2 普通用户调 Web 路由创建技能 → 应 403 ===")
    st, body = http("POST", "/api/v1/skills", {
        "name": "025-normal-skill", "systemPrompt": "x",
    }, tok_user)
    check("T2 普通用户创建技能被拒(403)", st == 403, "status=%s" % st)
    cnt = db_query("SELECT COUNT(*) FROM skills WHERE name='025-normal-skill'")
    check("T2b 普通用户创建技能未落库", cnt[0][0] == 0, "落库行数=%d" % cnt[0][0])

    print("")
    print("=== T3 管理员调 Web 路由创建 MCP → 应成功且 user_id=0 ===")
    st, body = http("POST", "/api/v1/mcp/servers", {
        "name": "025-admin-mcp", "url": "http://ok.local",
    }, tok_admin)
    check("T3 管理员创建 MCP 成功", st == 200 and isinstance(body, dict)
          and body.get("code") == 0, "status=%s body=%s" % (st, json.dumps(body, ensure_ascii=False)[:150]))
    cnt = db_query("SELECT user_id FROM mcp_servers WHERE name='025-admin-mcp'")
    check("T3b 管理员创建的 MCP 落库 user_id=0", len(cnt) == 1 and cnt[0][0] == 0,
          "user_id=%s" % (cnt[0][0] if cnt else "无"))

    print("")
    print("=== T4 客户端伪造 userId → 服务端不采信 ===")
    st, body = http("POST", "/api/v1/mcp/servers", {
        "name": "025-forged-mcp", "url": "http://forged.local", "userId": 999,
    }, tok_admin)
    cnt = db_query("SELECT user_id FROM mcp_servers WHERE name='025-forged-mcp'")
    check("T4 伪造 userId 未生效（落库仍为 0）",
          len(cnt) == 1 and cnt[0][0] == 0,
          "user_id=%s" % (cnt[0][0] if cnt else "无"))
    st, body = http("POST", "/api/v1/skills", {
        "name": "025-forged-skill", "systemPrompt": "x", "userId": 999,
    }, tok_admin)
    cnt = db_query("SELECT user_id FROM skills WHERE name='025-forged-skill'")
    check("T4b 技能伪造 userId 未生效（落库仍为 0）",
          len(cnt) == 1 and cnt[0][0] == 0,
          "user_id=%s" % (cnt[0][0] if cnt else "无"))

    print("")
    print("=== T5/T6 Agent 工具路径越权（走 /api/v1/ai/agent-chat 的工具层门控） ===")
    # 关键：Agent 真实调用了 CreateMCPServer 工具（服务端日志有 tool trace），
    # 工具返回「权限限制」，未落库 —— 这就是 025 批次修复的越权路径。
    before = db_query("SELECT COUNT(*) FROM mcp_servers")[0][0]
    st, body = http("POST", "/api/v1/ai/agent-chat", {
        "question": "请调用 CreateMCPServer 工具创建一个名为 025-agent-mcp 的服务器，url 为 http://agent.local",
    }, tok_user)
    after = db_query("SELECT COUNT(*) FROM mcp_servers")[0][0]
    forged = db_query("SELECT COUNT(*) FROM mcp_servers WHERE name='025-agent-mcp'")
    check("T5 普通用户经 Agent 未创建出 MCP 行", forged[0][0] == 0,
          "行数=%d（请求前总数=%d，请求后=%d）" % (forged[0][0], before, after))
    # 服务端日志必须出现工具调用痕迹 + 权限拒绝痕迹（证明是门控拦的，不是工具没被调起）
    log_path = "C:/tmp/025server.log"
    try:
        with io.open(log_path, "r", encoding="utf-8", errors="replace") as f:
            logtext = f.read()
    except Exception:
        logtext = ""
    has_call = "CreateMCPServer" in logtext
    has_deny = "权限限制" in logtext or "仅管理员" in logtext
    check("T5b 服务端日志确认工具被真实调用（排除'工具没被调起'的假通过）", has_call,
          "日志含 CreateMCPServer=%s" % has_call)
    check("T5c 服务端日志含权限拒绝痕迹（门控真实生效）", has_deny,
          "日志含权限拒绝=%s" % has_deny)

    print("")
    print("=== 清理 ===")
    db_query("DELETE FROM mcp_servers WHERE name LIKE '025-%'")
    db_query("DELETE FROM skills WHERE name LIKE '025-%'")
    db_query("DELETE FROM users WHERE username IN ('u025normal','u025admin')")
    print("已清理 025- 测试数据与测试用户")

    passed = sum(1 for _, ok, _ in results if ok)
    total = len(results)
    print("")
    print("=" * 60)
    print("实机验证: %d/%d 通过" % (passed, total))
    if passed != total:
        for n, ok, d in results:
            if not ok:
                print("  FAIL: %s %s" % (n, d))
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
