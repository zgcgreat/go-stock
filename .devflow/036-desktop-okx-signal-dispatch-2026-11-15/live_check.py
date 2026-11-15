# -*- coding: utf-8 -*-
"""036 Web 实机回归：确认本批未影响 Web 侧信号落库/派发前置链路。

隔离服务（GO_STOCK_WEB_PORT + 独立 DB），不碰 8080 / 5173 / 生产 data/stock.db。
桌面 Wails 运行时无法在 CI 确定性拉起，本脚本只证明 Web 路径无回归，
不作为「桌面端真机跑通 OKX 下单」的证据（确定性证据由 Go 集成测试提供）。
"""
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

BASE = os.environ.get("LIVE_BASE", "http://127.0.0.1:8097")
USER = "n036probe_" + str(int(time.time()))
PW = "Test@12345"
CODE = "ok:BTC-USDT-SWAP"

PASS, FAIL = 0, 0


def check(cond, name, extra=""):
    global PASS, FAIL
    if cond:
        PASS += 1
        print("[PASS] " + name)
    else:
        FAIL += 1
        print("[FAIL] " + name + (" | " + str(extra)[:220] if extra else ""))


def req(method, path, body=None, token=None):
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    r = urllib.request.Request(BASE + path, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(r, timeout=20) as resp:
            raw = resp.read().decode("utf-8", "ignore")
            try:
                return resp.status, json.loads(raw)
            except Exception:
                return resp.status, raw
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", "ignore")
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, raw
    except Exception as e:
        return -1, str(e)


def field(row, *names):
    for n in names:
        if isinstance(row, dict) and n in row:
            return row[n]
    return None


def main():
    status, reg = req("POST", "/api/v1/auth/register", {"username": USER, "password": PW})
    token = reg.get("token") if isinstance(reg, dict) else None
    check(status in (200, 201) and bool(token), "L1 register returns top-level token", (status, reg))

    signal = {
        "code": CODE, "klt": "101", "family": "buysell", "kind": "buy",
        "time": 1735689600, "name": "BTC 永续", "envs": "sim", "at": int(time.time() * 1000),
    }
    status, saved = req("POST", "/api/v1/signals/records", [signal], token)
    check(status == 200 and isinstance(saved, dict) and saved.get("code") == 0,
          "L2 POST /signals/records succeeds", (status, saved))

    status, page = req("GET", "/api/v1/signals/records?page=1&pageSize=20", None, token)
    data = page.get("data") if isinstance(page, dict) else None
    rows = (data or {}).get("list", []) if isinstance(data, dict) else []
    check(status == 200 and len(rows) == 1, "L3 GET shows exactly 1 record", (status, page))
    check(len(rows) == 1 and field(rows[0], "code", "Code") == CODE, "L4 record code matches", rows[:1])
    check(len(rows) == 1 and field(rows[0], "user_id", "UserID") is None,
          "L5 user_id not exposed (json:-)", rows[:1])

    # 幂等：同一信号重复上报，Web handler 的 news 为空分支仍应成功且不新增行
    status, saved2 = req("POST", "/api/v1/signals/records", [signal], token)
    check(status == 200 and isinstance(saved2, dict) and saved2.get("code") == 0,
          "L6 duplicate report succeeds", (status, saved2))
    status, page2 = req("GET", "/api/v1/signals/records?page=1&pageSize=20", None, token)
    data2 = page2.get("data") if isinstance(page2, dict) else None
    rows2 = (data2 or {}).get("list", []) if isinstance(data2, dict) else []
    check(len(rows2) == 1, "L7 duplicate report does not create a 2nd row", (status, page2))

    status, unauth = req("POST", "/api/v1/signals/records", [signal], None)
    check(status == 401, "L8 unauthenticated write is 401", (status, unauth))

    status, cleared = req("DELETE", "/api/v1/signals/records?source=crypto", None, token)
    check(status == 200, "L9 clear endpoint ok", (status, cleared))

    print("")
    print("TOTAL: %d PASS / %d FAIL" % (PASS, FAIL))
    return 0 if FAIL == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
