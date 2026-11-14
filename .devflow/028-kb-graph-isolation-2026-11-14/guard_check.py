#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""028 批次静态守卫（正向）。

目的：把「知识库图谱 4 项接线 + KB 私有隔离化」的**结构性约束**钉死，
防止后续改动悄悄回退（尤其是回退成「读按用户、写仍写全局」的分叉口径）。

守卫清单：
  G00 提取非空自检（所有 region/func_body 抽取结果必须非空，否则断言恒真）
  G1  存储层按用户分片（kbMetaStores / UserRootDir 路径 / 全局单例已删除）
  G2  *ByUserID 变体齐备 + 旧签名保持 userID=0 薄包装（桌面端零影响）
  G3  图谱 4 项四层齐备（handler → 路由 → bridge → 组件消费位）
  G4  共享 KB 写保护 fail-closed（数据层拦截，不靠前端禁用按钮）
  G5  向量化状态按用户分片（kbStatusKey 带 userID）
  G6  分片解析单一来源（resolveKBShardFor：私有优先 → 共享回落）
  G7  前端 bridge 契约（统一解包 + 业务错误抛异常 + AI 服务形状归一）
  G8  前端组件层（图谱页签 + 共享只读交互）

纪律（来自 .devflow/memory/LESSONS.md）：
  L-31 断言必须剥注释后按语义结构判定（否则注释里残留旧写法 → 假 PASS）
  L-32 子串定位会误命中（Delete 是 DeletedAt 的子串）→ 用完整调用模式
  L-36 同函数内多处相同子串 → count >= N + 按语义分段定位
  L-42 提取失败 → 空串 → 断言恒真 → 必须带提取非空自检（G00）
  L-45 子串包含断言会被「更长但同前缀的串」逃逸 → 断言落到实际赋值/取值上
  L-33 本机 Python 运行时与 os.path 有确定性互作 → 一律字符串拼路径
"""

import io
import re
import sys

ROOT = "E:/LLM/go-stock"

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


def read(rel):
    path = ROOT + "/" + rel
    try:
        content = io.open(path, encoding="utf-8").read()
    except Exception:
        return "", False
    return content, len(content.strip()) > 0


def strip_comments(src):
    """剥掉 // 行注释与 /* */ 块注释（保留字符串字面量内的内容）。"""
    if not src:
        return ""
    out = []
    i = 0
    n = len(src)
    in_str = False
    quote = ""
    while i < n:
        ch = src[i]
        if in_str:
            out.append(ch)
            if ch == "\\" and i + 1 < n:
                out.append(src[i + 1])
                i += 2
                continue
            if ch == quote:
                in_str = False
            i += 1
            continue
        if ch in ('"', "'", "`"):
            in_str = True
            quote = ch
            out.append(ch)
            i += 1
            continue
        if ch == "/" and i + 1 < n and src[i + 1] == "/":
            while i < n and src[i] != "\n":
                i += 1
            continue
        if ch == "/" and i + 1 < n and src[i + 1] == "*":
            i += 2
            while i + 1 < n and not (src[i] == "*" and src[i + 1] == "/"):
                i += 1
            i += 2
            continue
        out.append(ch)
        i += 1
    return "".join(out)


def region(src, start_marker, end_marker=None, limit=4000):
    """抽取 start_marker 起到 end_marker 止的片段（均已剥注释）。找不到返回 ""。"""
    if not src:
        return ""
    s = src.find(start_marker)
    if s < 0:
        return ""
    if end_marker:
        e = src.find(end_marker, s + len(start_marker))
        if e < 0:
            return ""
        return src[s:e][:limit]
    return src[s:s + limit]


def func_body(src, name):
    """抽取 Go 函数体（含签名行）。找不到返回 ""。"""
    if not src:
        return ""
    m = re.search(r"\nfunc\s+" + re.escape(name) + r"\s*\(", src)
    if not m:
        return ""
    start = m.start() + 1
    brace = src.find("{", m.end())
    if brace < 0:
        return ""
    depth = 0
    i = brace
    while i < len(src):
        if src[i] == "{":
            depth += 1
        elif src[i] == "}":
            depth -= 1
            if depth == 0:
                return src[start:i + 1]
        i += 1
    return src[start:]


def js_func(src, name):
    """抽取 JS/TS 的 export function 名(...) { ... } 片段。"""
    if not src:
        return ""
    m = re.search(r"export\s+function\s+" + re.escape(name) + r"\s*\(", src)
    if not m:
        return ""
    brace = src.find("{", m.end())
    if brace < 0:
        return ""
    depth = 0
    i = brace
    while i < len(src):
        if src[i] == "{":
            depth += 1
        elif src[i] == "}":
            depth -= 1
            if depth == 0:
                return src[m.start():i + 1]
        i += 1
    return src[m.start():]


def main():
    # ── 载入并剥注释 ──────────────────────────────────────────────────
    store_raw, _ = read("backend/agent/knowledge_base_store.go")
    kb_raw, _ = read("backend/agent/knowledge_base.go")
    graph_raw, _ = read("backend/agent/knowledge_graph.go")
    unified_raw, _ = read("backend/agent/knowledge_base_unified.go")
    stock_raw, _ = read("backend/agent/stock_basic_info_kb.go")
    handler_raw, _ = read("internal/handlers/knowledge_base_handler.go")
    server_raw, _ = read("internal/webserver/server.go")
    bridge_raw, _ = read("frontend/src/services/wails-bridge.js")
    comp_raw, _ = read("frontend/src/components/knowledge-base-manager.vue")
    agent_raw, _ = read("backend/agent/agent.go")

    store = strip_comments(store_raw)
    kb = strip_comments(kb_raw)
    graph = strip_comments(graph_raw)
    unified = strip_comments(unified_raw)
    stock = strip_comments(stock_raw)
    handler = strip_comments(handler_raw)
    server = strip_comments(server_raw)
    bridge = strip_comments(bridge_raw)
    comp = strip_comments(comp_raw)
    agent = strip_comments(agent_raw)

    # ── G00 提取非空自检（L-42）──────────────────────────────────────
    check("G00.1 store 文件可读且非空", len(store.strip()) > 0)
    check("G00.2 knowledge_base.go 可读且非空", len(kb.strip()) > 0)
    check("G00.3 knowledge_graph.go 可读且非空", len(graph.strip()) > 0)
    check("G00.4 handler 文件可读且非空", len(handler.strip()) > 0)
    check("G00.5 bridge 文件可读且非空", len(bridge.strip()) > 0)
    check("G00.6 组件文件可读且非空", len(comp.strip()) > 0)

    # ── G1 存储层按用户分片 ─────────────────────────────────────────
    check("G1.1 kbMetaStores 按 userID 分片注册表存在",
          "kbMetaStores" in store and "map[uint]*kbMetaStore" in store)
    # ⚠️ 必须落到**函数体**内判定：同文件里 kbVectorStoreDirForUserID 也调用
    # UserRootDir(userID)，用全文件子串会被同族调用逃逸 → 假 PASS（L-36/L-45 同族）。
    meta_path_body = func_body(store, "kbMetaPathForUserID")
    vec_dir_body = func_body(store, "kbVectorStoreDirForUserID")
    check("G1.2 kbMetaPathForUserID 走 UserRootDir",
          bool(meta_path_body) and "UserRootDir(userID)" in meta_path_body)
    check("G1.3 kbVectorStoreDirForUserID 走 UserRootDir",
          bool(vec_dir_body) and "UserRootDir(userID)" in vec_dir_body)
    # 旧全局单例必须消失（保留会让「读按用户、写仍写全局」分叉口径复发）
    check("G1.4 旧全局单例 kbMetaInMemory 已删除",
          not re.search(r"\bvar\s+kbMetaInMemory\b", kb) and "kbMetaInMemory map[string]" not in kb)
    check("G1.5 旧全局单例 kbMetaOnce 已删除",
          not re.search(r"\bvar\s+kbMetaOnce\b", kb))
    check("G1.6 向量库实例按 userID 分片",
          "kbVectorStores" in store and "map[uint]*kbVectorStore" in store)
    check("G1.7 collection 名按用户加前缀",
          "func kbCollectionNameForUser" in kb and "u%d_" in kb)

    # ── G2 *ByUserID 变体 + 旧签名薄包装 ────────────────────────────
    variants = [
        ("ListKnowledgeBasesByUserID", kb),
        ("GetKnowledgeBaseByUserID", kb),
        ("CreateKnowledgeBaseByUserID", kb),
        ("DeleteKnowledgeBaseByUserID", kb),
        ("AddDocumentToKBByUserID", kb),
        ("SearchKnowledgeBaseByUserID", kb),
        ("ListDocumentsInKBByUserID", kb),
        ("ListDocumentsInKBPagedByUserID", kb),
        ("DeleteDocumentFromKBByUserID", kb),
        ("GetKBVectorizingStatusByUserID", kb),
        ("GetAllKBVectorizingStatusesByUserID", kb),
        ("BuildKBGraphByUserID", graph),
        ("GetKBGraphByUserID", graph),
        ("GetKBGraphBuildStatusByUserID", graph),
        ("DeleteKBGraphByUserID", graph),
        ("SearchAllKnowledgeByUserID", unified),
    ]
    missing = [n for n, src in variants if ("func " + n + "(") not in src]
    check("G2.1 16 个 *ByUserID 变体齐备", not missing, ("缺: " + ",".join(missing)) if missing else "")

    # 旧签名必须是 userID=0 薄包装（桌面端零影响）
    # ⚠️ 断言必须落到实际调用形态：`X(0)` 与 `X(0, ...)` 都合法 → 用正则 `\(0[,\)]`；
    # 写成固定 `(0)` 或 `(0,` 都会被另一种真实形态逃逸（L-45 同族）。
    wrappers = [
        ("ListKnowledgeBases", "ListKnowledgeBasesByUserID"),
        ("GetKnowledgeBase", "GetKnowledgeBaseByUserID"),
        ("CreateKnowledgeBase", "CreateKnowledgeBaseByUserID"),
        ("DeleteKnowledgeBase", "DeleteKnowledgeBaseByUserID"),
        ("AddDocumentToKB", "AddDocumentToKBByUserID"),
        ("SearchKnowledgeBase", "SearchKnowledgeBaseByUserID"),
        ("ListDocumentsInKB", "ListDocumentsInKBByUserID"),
        ("ListDocumentsInKBPaged", "ListDocumentsInKBPagedByUserID"),
        ("DeleteDocumentFromKB", "DeleteDocumentFromKBByUserID"),
        ("GetKBVectorizingStatus", "GetKBVectorizingStatusByUserID"),
        ("GetAllKBVectorizingStatuses", "GetAllKBVectorizingStatusesByUserID"),
    ]
    bad = []
    for fname, target in wrappers:
        body = func_body(kb, fname)
        if not body:
            bad.append(fname + "(缺函数)")
            continue
        # 允许 `X(0)` / `X(0, a)` / `X(ctx, 0, a)` 三种真实形态
        pat = re.escape(target) + r"\([^)]*?\b0\b[^)]*\)"
        if re.search(pat, body) is None:
            bad.append(fname + "(未转发 userID=0)")
    check("G2.2 11 个旧签名保持 userID=0 薄包装", not bad, ("异常: " + ",".join(bad)) if bad else "")

    graph_wrappers = [
        ("BuildKBGraph", "BuildKBGraphByUserID(0"),
        ("GetKBGraph", "GetKBGraphByUserID(0"),
        ("GetKBGraphBuildStatus", "GetKBGraphBuildStatusByUserID(0"),
        ("DeleteKBGraph", "DeleteKBGraphByUserID(0"),
    ]
    bad = []
    for fname, call in graph_wrappers:
        body = func_body(graph, fname)
        if not body:
            bad.append(fname + "(缺函数)")
        elif call not in body:
            bad.append(fname + "(未转发 userID=0)")
    check("G2.3 图谱 4 个旧签名保持 userID=0 薄包装", not bad, ("异常: " + ",".join(bad)) if bad else "")

    # 桌面端零影响：UserRootDir(0) 必须等于 RootDir()
    uroot = func_body(agent, "UserRootDir")
    check("G2.4 UserRootDir 函数体可提取", len(uroot) > 0)
    # ⚠️ 语义判定：函数体必须同时含「取 RootDir()」与「userID==0 时原样返回」；
    # 不能用「RootDir() 出现在 userID==0 之后」的位置假设（实现里顺序相反）。
    check("G2.5 UserRootDir(0) 返回 RootDir()（桌面端路径不变）",
          bool(uroot)
          and "RootDir()" in uroot
          and re.search(r"userID\s*==\s*0", uroot) is not None
          and re.search(r"if\s+userID\s*==\s*0\s*\{\s*return\s+\w+", uroot) is not None)

    # ── G3 图谱 4 项四层齐备 ────────────────────────────────────────
    handlers = ["BuildKBGraphHandler", "GetKBGraphHandler",
                "GetKBGraphBuildStatusHandler", "DeleteKBGraphHandler"]
    missing = [h for h in handlers if ("func " + h + "(") not in handler]
    check("G3.1 4 个图谱 handler 存在", not missing, ("缺: " + ",".join(missing)) if missing else "")

    routes = [
        'protected.GET("/knowledge-base/graph"',
        'protected.POST("/knowledge-base/graph/build"',
        'protected.GET("/knowledge-base/graph/status"',
        'protected.POST("/knowledge-base/graph/delete"',
    ]
    missing = [r for r in routes if r not in server]
    check("G3.2 4 条图谱路由存在", not missing, ("缺: " + ",".join(missing)) if missing else "")

    bridge_fns = ["BuildKBGraph", "GetKBGraph", "GetKBGraphBuildStatus", "DeleteKBGraph"]
    missing = [f for f in bridge_fns if js_func(bridge, f) == ""]
    check("G3.3 4 个图谱 bridge 导出存在", not missing, ("缺: " + ",".join(missing)) if missing else "")

    # 组件消费位：必须真正调用（不是只 import）
    comp_calls = ["BuildKBGraph(", "GetKBGraph(", "GetKBGraphBuildStatus(", "DeleteKBGraph("]
    missing = [c for c in comp_calls if c not in comp]
    check("G3.4 组件存在图谱消费位（4 个调用）", not missing, ("缺: " + ",".join(missing)) if missing else "")
    check("G3.5 组件含图谱页签", 'name="graph"' in comp and "知识图谱" in comp)
    check("G3.6 组件使用 ECharts 渲染图谱", "echarts.init(" in comp)

    # ── G4 共享 KB 写保护 fail-closed ───────────────────────────────
    del_body = func_body(kb, "DeleteKnowledgeBaseByUserID")
    check("G4.1 删除 KB 对共享型 fail-closed",
          bool(del_body) and "IsSystemSharedKBName" in del_body and "不可删除" in del_body)

    add_body = func_body(kb, "AddDocumentToKBByUserID")
    check("G4.2 写入文档对共享型 fail-closed",
          bool(add_body) and "resolveKBShardFor" in add_body and "不可写入" in add_body)

    deldoc_body = func_body(kb, "DeleteDocumentFromKBByUserID")
    check("G4.3 删除文档对共享型 fail-closed",
          bool(deldoc_body) and "resolveKBShardFor" in deldoc_body and "不可删除文档" in deldoc_body)

    create_body = func_body(kb, "CreateKnowledgeBaseByUserID")
    check("G4.4 用户不得创建系统保留名 KB",
          bool(create_body) and "IsSystemSharedKBName" in create_body and "保留名称" in create_body)

    # 共享判定必须靠白名单而非硬编码 userID
    check("G4.5 共享型判定基于系统内置白名单",
          "systemSharedKBNames" in store and "func IsSystemSharedKBName" in store)
    check("G4.6 系统内置 KB 走共享分片（userID=0）",
          "kbOwnerUserID" in store and "IsSystemSharedKBName(kbName)" in store)

    # ── G5 向量化状态按用户分片 ─────────────────────────────────────
    # ⚠️ 「函数定义」与「格式串」在同一行才成立 —— 实现里 Sprintf 在下一行，
    # 必须拆成两条独立断言，不能用 `.*` 跨行匹配（正则默认不跨行）。
    check("G5.1 kbStatusKey 带 userID 前缀",
          "func kbStatusKey" in store and "u%d:%s" in store
          and re.search(r"func\s+kbStatusKey\s*\(\s*userID\s+uint", store) is not None)
    check("G5.2 向量化状态 map 按分片 key 存储",
          "kbVectorizingStatuses[kbStatusKey(" in kb)
    check("G5.3 状态读取做可见性校验",
          "func GetKBVectorizingStatusByUserID" in kb and "kbExistsForUser" in
          func_body(kb, "GetKBVectorizingStatusByUserID"))
    all_body = func_body(kb, "GetAllKBVectorizingStatusesByUserID")
    check("G5.4 全量状态只列可见 KB",
          bool(all_body) and "ListKnowledgeBasesByUserID" in all_body)
    check("G5.5 handler 使用按用户的状态变体",
          "GetAllKBVectorizingStatusesByUserID" in handler and
          "GetKBVectorizingStatusByUserID" in handler)

    # ── G6 分片解析单一来源 ─────────────────────────────────────────
    # ⚠️ 断言必须落在 resolveKBShardFor 的**函数体**内：
    # 同文件里 kbOwnerUserID 也调用了 IsSystemSharedKBName(kbName)，
    # 用全文件子串判定会被「别处的同族调用」逃逸 → 假 PASS（L-36 同族）。
    resolve_body = func_body(store, "resolveKBShardFor")
    check("G6.1 resolveKBShardFor 存在且实现私有优先→共享回落",
          bool(resolve_body)
          and "IsSystemSharedKBName(kbName)" in resolve_body
          and "kbStoreForUserID(0)" in resolve_body)
    for fn in ("ListDocumentsInKBByUserID", "ListDocumentsInKBPagedByUserID",
               "SearchKnowledgeBaseByUserID"):
        b = func_body(kb, fn)
        check("G6.2 读路径 %s 走统一分片解析" % fn,
              bool(b) and "resolveKBShardFor" in b)
    check("G6.3 图谱入口先做归属校验",
          "kbExistsForUser" in func_body(graph, "BuildKBGraphByUserID") and
          "kbExistsForUser" in func_body(graph, "GetKBGraphByUserID"))
    check("G6.4 图谱状态 key 带 userID 前缀",
          "func kbGraphStatusKey" in graph and "u%d:%s" in graph)

    # ── G7 前端 bridge 契约 ─────────────────────────────────────────
    check("G7.1 bridge 统一解包函数存在", "function kbData(" in bridge)
    kbdata_body = region(bridge, "function kbData(", "\n}")
    check("G7.2 kbData 提取非空", len(kbdata_body.strip()) > 0)
    check("G7.3 kbData 对 code!=0 抛异常",
          bool(kbdata_body) and "throw new Error" in kbdata_body and "code !== 0" in kbdata_body)
    check("G7.4 KB 列表经 kbData 解包", "kbData(r.data)" in bridge)
    check("G7.5 AI 服务形状归一（id/ID 兼容）",
          "cfg.id ?? cfg.ID" in bridge)
    check("G7.6 建库请求带 aiConfigId 与 embeddingModel",
          "aiConfigId: aiConfigID" in bridge and "embeddingModel" in bridge)
    # 关键：不得再出现「直接把信封当数据返回」的旧写法
    # ⚠️ 必须匹配完整端点名（含右引号），否则 /knowledge-base/search-long-term-memory
    # 会被 /knowledge-base/search 前缀误命中（L-32 同族：子串误命中）
    kb_endpoints = [
        "/knowledge-base/list", "/knowledge-base/create", "/knowledge-base/delete",
        "/knowledge-base/add-doc", "/knowledge-base/search'", "/knowledge-base/documents'",
        "/knowledge-base/documents-paged", "/knowledge-base/delete-doc",
        "/knowledge-base/vectorizing-status", "/knowledge-base/vectorizing-statuses",
        "/knowledge-base/search-all", "/knowledge-base/info",
    ]
    stale = []
    for ep in kb_endpoints:
        for m in re.finditer(re.escape(ep), bridge):
            tail = bridge[m.end():m.end() + 80]
            if ".then(r => r.data)" in tail:
                stale.append(ep)
                break
    check("G7.7 KB 端点不再直接返回信封", not stale, ("残留: " + ",".join(stale)) if stale else "")

    # ── G8 组件层共享只读交互 ───────────────────────────────────────
    check("G8.1 组件处理 isShared 标记", "isShared" in comp)
    check("G8.2 共享 KB 禁用删除按钮", "row.isShared" in comp and "disabled: true" in comp)
    check("G8.3 共享 KB 抽屉内只读提示", "currentKB.isShared" in comp)
    check("G8.4 共享 KB 隐藏添加文档入口", 'v-if="!currentKB.isShared"' in comp)
    check("G8.5 图谱状态轮询存在", "setInterval" in comp and "GetKBGraphBuildStatus" in comp)
    check("G8.6 图谱实例在卸载时释放", "graphChart.dispose()" in comp)

    print("")
    print("=" * 60)
    print("028 静态守卫: PASS=%d FAIL=%d" % (PASS, FAIL))
    print("=" * 60)
    return 0 if FAIL == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
