#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""028 批次实机验证：KB 图谱 4 项接线 + 用户隔离（双用户）。

用真实 HTTP 请求打真实服务，不 mock。
覆盖 AC1~AC6：
  AC1 图谱 4 项 handler→路由→bridge→UI 四层齐备（接口层）
  AC2 KB 列表/创建/删除/搜索在 Web 端真实可用（非占位）
  AC3 用户 A 的 KB 与图谱，用户 B 完全不可见（列表不含 / 读失败 / 写失败 / 删无效）
  AC4 桌面端 userID=0 路径与行为零变化（路径断言）
  AC5 向量库/图谱文件按用户物理分离（目录级隔离）
  AC6 向量化状态跨用户不可见

纪律：
  L-26/L-27 外部 ID 必须与运行时可解析范围一致，先校验后落库
  L-33 本机 Python 与 os.path 有确定性互作 → 一律字符串拼路径
"""

import json
import os
import sqlite3
import time
import urllib.error
import urllib.request

BASE = "http://127.0.0.1:8080"
DB = "E:/LLM/go-stock/data/stock.db"
ROOT = "E:/LLM/go-stock"
# RootDir() = <repo>/（存在 memory/ 目录 → hasAgentData 命中）
# UserRootDir(uid) = <RootDir>/users/<uid>
# 向量库目录常量：memoryDirName="memory" / vectorStoreDirName=".vectorstore"
GLOBAL_META = ROOT + "/memory/.vectorstore/.kb_meta.json"

PASS = 0
FAIL = 0
SKIP = 0


def check(name, ok, detail=""):
    global PASS, FAIL
    if ok:
        PASS += 1
        print("[PASS] %s %s" % (name, detail))
    else:
        FAIL += 1
        print("[FAIL] %s %s" % (name, detail))


def note(name, detail=""):
    global SKIP
    SKIP += 1
    print("[SKIP] %s %s" % (name, detail))


def http(method, path, body=None, token=None):
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"Content-Type": "application/json"} if data is not None else {}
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


def register(username, password="Test@123456"):
    st, body = http("POST", "/api/v1/auth/register",
                    {"username": username, "password": password,
                     "email": username + "@kb028.local"})
    if st == 200 and isinstance(body, dict) and body.get("token"):
        return body["token"]
    # 已存在 → 登录
    st, body = http("POST", "/api/v1/auth/login",
                    {"username": username, "password": password})
    if st == 200 and isinstance(body, dict) and body.get("token"):
        return body["token"]
    return None


def user_id_of(username):
    c = sqlite3.connect(DB)
    try:
        cur = c.execute("select id from users where username = ?", (username,))
        row = cur.fetchone()
        return row[0] if row else None
    finally:
        c.close()


def file_exists(path):
    return os.path.isfile(path)


def kb_names(body):
    data = body.get("data") if isinstance(body, dict) else None
    if not isinstance(data, list):
        return []
    return [x.get("name") for x in data if isinstance(x, dict)]


def main():
    ts = str(int(time.time()))
    user_a = "kb028a_" + ts
    user_b = "kb028b_" + ts
    kb_a = "kb028_a_" + ts
    kb_b = "kb028_b_" + ts

    # ── 注册两个用户 ───────────────────────────────────────────────
    tok_a = register(user_a)
    tok_b = register(user_b)
    check("L1 用户 A 注册/登录成功", tok_a is not None, user_a)
    check("L2 用户 B 注册/登录成功", tok_b is not None, user_b)
    if not tok_a or not tok_b:
        return 1

    uid_a = user_id_of(user_a)
    uid_b = user_id_of(user_b)
    check("L3 用户 A/B 的 user_id 可解析", uid_a is not None and uid_b is not None,
          "A=%s B=%s" % (uid_a, uid_b))
    check("L4 两个用户 id 不同", uid_a != uid_b)
    if uid_a is None or uid_b is None:
        return 1

    # ── AC2：KB 列表/创建/删除/搜索真实可用 ───────────────────────
    st, body = http("GET", "/api/v1/knowledge-base/list", token=tok_a)
    check("L5 A 列出知识库（真实接口，非占位）",
          st == 200 and isinstance(body, dict) and body.get("code") == 0
          and isinstance(body.get("data"), list),
          "st=%s code=%s" % (st, body.get("code") if isinstance(body, dict) else "-"))

    st, body = http("POST", "/api/v1/knowledge-base/create",
                    {"name": kb_a, "description": "028 实机验证 KB", "aiConfigId": 0},
                    token=tok_a)
    check("L6 A 创建私有知识库成功",
          st == 200 and isinstance(body, dict) and body.get("code") == 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("GET", "/api/v1/knowledge-base/list", token=tok_a)
    check("L7 A 的列表包含新建 KB", kb_a in kb_names(body), str(kb_names(body)))

    # 新建 KB 不应被标成共享
    shared_flag = False
    for x in (body.get("data") or []):
        if isinstance(x, dict) and x.get("name") == kb_a:
            shared_flag = bool(x.get("isShared"))
    check("L8 私有 KB 未被标记 isShared", shared_flag is False)

    # 写入文档（依赖 embedding 服务，环境不可用时允许失败，但接口必须是真实实现）
    st, body = http("POST", "/api/v1/knowledge-base/add-doc",
                    {"kbName": kb_a,
                     "content": "贵州茅台（600519）2024 年营业收入 1708.99 亿元，同比增长 15.67%。",
                     "source": "kb028-live"},
                    token=tok_a)
    doc_ok = st == 200 and isinstance(body, dict) and body.get("code") == 0
    if doc_ok:
        check("L9 A 向自有 KB 写入文档成功", True)
    else:
        note("L9 A 向自有 KB 写入文档（embedding 不可用，接口已真实执行）",
             "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    # 检索
    st, body = http("POST", "/api/v1/knowledge-base/search",
                    {"kbName": kb_a, "query": "茅台 营业收入", "topK": 3}, token=tok_a)
    check("L10 A 在自有 KB 检索（真实实现）",
          st == 200 and isinstance(body, dict) and body.get("code") == 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    # 文档分页列表
    st, body = http("GET", "/api/v1/knowledge-base/documents-paged?name=%s&page=1&pageSize=10" % kb_a,
                    token=tok_a)
    paged_ok = (st == 200 and isinstance(body, dict) and body.get("code") == 0
                and isinstance(body.get("data"), dict) and "items" in body.get("data"))
    check("L11 A 分页读取自有文档（信封+items/total）", paged_ok,
          ("total=%s" % body.get("data", {}).get("total")) if paged_ok else str(body)[:200])

    # ── AC1：图谱 4 项接口真实可达 ───────────────────────────────
    st, body = http("POST", "/api/v1/knowledge-base/graph/build",
                    {"kbName": kb_a, "aiConfigId": 0}, token=tok_a)
    check("L12 图谱构建接口可达（真实实现）",
          st == 200 and isinstance(body, dict) and body.get("code") == 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    time.sleep(1)
    st, body = http("GET", "/api/v1/knowledge-base/graph/status?name=%s" % kb_a, token=tok_a)
    check("L13 图谱构建状态可查",
          st == 200 and isinstance(body, dict) and body.get("code") == 0
          and body.get("data") is not None,
          "data=%s" % str(body.get("data"))[:160])

    st, body = http("GET", "/api/v1/knowledge-base/graph?name=%s" % kb_a, token=tok_a)
    check("L14 图谱数据可读（未构建时为 null，非错误）",
          st == 200 and isinstance(body, dict) and body.get("code") == 0
          and ("data" in body),
          "data=%s" % str(body.get("data"))[:120])

    # ── AC3：用户 B 对 A 的 KB 完全不可见 ─────────────────────────
    st, body = http("GET", "/api/v1/knowledge-base/list", token=tok_b)
    check("L15 【隔离】B 的列表不含 A 的 KB", kb_a not in kb_names(body),
          "B 列表=%s" % kb_names(body))

    st, body = http("GET", "/api/v1/knowledge-base/info?name=%s" % kb_a, token=tok_b)
    check("L16 【隔离】B 读 A 的 KB 元信息失败",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("GET", "/api/v1/knowledge-base/documents-paged?name=%s&page=1&pageSize=10" % kb_a,
                    token=tok_b)
    check("L17 【隔离】B 读 A 的文档列表失败",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("POST", "/api/v1/knowledge-base/search",
                    {"kbName": kb_a, "query": "茅台", "topK": 3}, token=tok_b)
    check("L18 【隔离】B 在 A 的 KB 检索失败",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("POST", "/api/v1/knowledge-base/add-doc",
                    {"kbName": kb_a, "content": "B 试图写入", "source": "b"}, token=tok_b)
    check("L19 【隔离】B 向 A 的 KB 写入失败",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("POST", "/api/v1/knowledge-base/delete-doc",
                    {"kbName": kb_a, "docId": "whatever"}, token=tok_b)
    check("L20 【隔离】B 删除 A 的文档失败",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("POST", "/api/v1/knowledge-base/delete", {"name": kb_a}, token=tok_b)
    check("L21 【隔离】B 删除 A 的 KB 失败",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("POST", "/api/v1/knowledge-base/graph/build",
                    {"kbName": kb_a, "aiConfigId": 0}, token=tok_b)
    check("L22 【隔离】B 为 A 的 KB 建图谱失败",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("GET", "/api/v1/knowledge-base/graph?name=%s" % kb_a, token=tok_b)
    check("L23 【隔离】B 读 A 的图谱失败",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("GET", "/api/v1/knowledge-base/graph/status?name=%s" % kb_a, token=tok_b)
    check("L24 【隔离】B 读 A 的图谱状态失败（不泄露构建进度）",
          st == 200 and isinstance(body, dict) and body.get("code") == 0
          and body.get("data") is None,
          "data=%s" % str(body.get("data"))[:120])

    # AC6：向量化状态跨用户不可见
    st, body = http("GET", "/api/v1/knowledge-base/vectorizing-statuses", token=tok_b)
    vdata = body.get("data") if isinstance(body, dict) else None
    check("L25 【隔离】B 的向量化状态不含 A 的 KB",
          isinstance(vdata, dict) and kb_a not in vdata,
          "keys=%s" % (list(vdata.keys())[:6] if isinstance(vdata, dict) else vdata))

    st, body = http("GET", "/api/v1/knowledge-base/vectorizing-status?name=%s" % kb_a, token=tok_b)
    check("L26 【隔离】B 读 A 的向量化状态为 null",
          st == 200 and isinstance(body, dict) and body.get("code") == 0
          and body.get("data") is None,
          "data=%s" % str(body.get("data"))[:120])

    # ── 反向隔离：B 自建 KB，A 也不可见 ──────────────────────────
    st, body = http("POST", "/api/v1/knowledge-base/create",
                    {"name": kb_b, "description": "B 的 KB", "aiConfigId": 0}, token=tok_b)
    check("L27 B 创建自有 KB 成功",
          st == 200 and isinstance(body, dict) and body.get("code") == 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("GET", "/api/v1/knowledge-base/list", token=tok_a)
    check("L28 【隔离】A 的列表不含 B 的 KB", kb_b not in kb_names(body),
          "A 列表=%s" % kb_names(body))

    st, body = http("GET", "/api/v1/knowledge-base/info?name=%s" % kb_b, token=tok_a)
    check("L29 【隔离】A 读 B 的 KB 元信息失败",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    # ── 共享 KB 写保护（fail-closed）────────────────────────────────
    st, body = http("POST", "/api/v1/knowledge-base/create",
                    {"name": "A股基础数据", "description": "试图创建共享 KB 副本", "aiConfigId": 0},
                    token=tok_a)
    check("L30 【共享】用户不得创建系统保留名 KB",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("POST", "/api/v1/knowledge-base/delete", {"name": "A股基础数据"}, token=tok_a)
    check("L31 【共享】系统内置共享 KB 不可删除",
          st == 200 and isinstance(body, dict) and body.get("code") != 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    # ── AC5：物理分目录隔离 ───────────────────────────────────────
    # 实际路径由常量决定：memoryDirName="memory" / vectorStoreDirName=".vectorstore"
    # （不是设计文档里写的 vector_store —— 那是文档笔误，代码沿用既有常量）
    def meta_path(uid):
        return ROOT + "/users/" + str(uid) + "/memory/.vectorstore/.kb_meta.json"

    meta_a = meta_path(uid_a)
    meta_b = meta_path(uid_b)
    check("L32 【物理隔离】A 的 KB 元信息落在自己的分片目录", file_exists(meta_a), meta_a)
    check("L33 【物理隔离】B 的 KB 元信息落在自己的分片目录", file_exists(meta_b), meta_b)
    check("L34 【物理隔离】A/B 分片目录不同", meta_a != meta_b)

    # 全局（桌面端 userID=0）分片不应包含 Web 用户的私有 KB
    global_meta_names = []
    if file_exists(GLOBAL_META):
        try:
            with open(GLOBAL_META, encoding="utf-8") as f:
                g = json.load(f)
            global_meta_names = list(g.keys())
        except Exception:
            pass
    check("L35 【物理隔离】全局(userID=0)分片不含 Web 用户私有 KB",
          (kb_a not in global_meta_names) and (kb_b not in global_meta_names),
          "全局分片 KB=%s" % global_meta_names)

    # AC4：桌面端路径零变化 —— Web 用户的 KB 流程不得创建/写入桌面端全局分片
    global_dir = ROOT + "/memory/.vectorstore"
    global_dir_clean = (not os.path.isdir(global_dir)) or \
        (kb_a not in global_meta_names and kb_b not in global_meta_names)
    check("L36 【桌面零影响】桌面端全局分片未被 Web KB 流程写入",
          global_dir_clean,
          ("全局分片目录存在但内容干净" if os.path.isdir(global_dir) else "全局分片目录未被创建"))

    # ── 清理：A 删除自己的 KB ──────────────────────────────────────
    st, body = http("POST", "/api/v1/knowledge-base/delete", {"name": kb_a}, token=tok_a)
    check("L37 A 删除自有 KB 成功",
          st == 200 and isinstance(body, dict) and body.get("code") == 0,
          "msg=%s" % (body.get("message") if isinstance(body, dict) else "-"))

    st, body = http("GET", "/api/v1/knowledge-base/list", token=tok_a)
    check("L38 删除后 A 的列表不再含该 KB", kb_a not in kb_names(body))

    st, body = http("POST", "/api/v1/knowledge-base/delete", {"name": kb_b}, token=tok_b)
    check("L39 B 删除自有 KB 成功",
          st == 200 and isinstance(body, dict) and body.get("code") == 0)

    print("")
    print("=" * 60)
    print("028 实机验证: PASS=%d FAIL=%d SKIP=%d" % (PASS, FAIL, SKIP))
    print("=" * 60)
    return 0 if FAIL == 0 else 1


if __name__ == "__main__":
    import sys
    sys.exit(main())
