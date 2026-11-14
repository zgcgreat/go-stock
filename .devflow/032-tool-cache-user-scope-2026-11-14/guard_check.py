#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
032 静态守卫：Agent 工具层用户隔离收口。

纪律（L-61~L-69）：
- G00 提取非空自检（防「提取失败→空串→断言恒真」）
- 函数体级断言（防裸子串被同族函数逃逸，L-58）
- 断言落到具体函数体，不落到全文件
- 桌面端零改动
"""
import io
import os
import re
import sys

ROOT = "e:/LLM/go-stock"

FILES = {
    "wrapper": ROOT + "/backend/agent/tools/data_tools_wrapper.go",
    "cache": ROOT + "/backend/agent/tools/data_tools_cache.go",
    "data_tool": ROOT + "/backend/data/tool_signal_record.go",
    "models": ROOT + "/backend/models/signal_record.go",
    "data_api": ROOT + "/backend/data/signal_record_api.go",
    "guard_test": ROOT + "/backend/agent/tools/tool_cache_isolation_guard_test.go",
    "iso_guard": ROOT + "/backend/agent/tools/tool_isolation_guard_test.go",
}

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


def read(path):
    with io.open(path, encoding="utf-8") as f:
        return f.read()


def block_of(src, header, terminator="\n\t))"):
    """从 header 开始到 terminator 的源码块（函数体级提取）。

    ⚠️ terminator 必须与目标文件的实际格式匹配：
    data_tools_wrapper.go 的工具注册块以 "\n\t))" 结束，
    data_tools_cache.go 的普通函数以 "\n}" 结束。
    terminator 不匹配时返回 None —— 调用方必须把 None 当失败处理（不得当成空块通过）。
    """
    i = src.find(header)
    if i < 0:
        return None
    j = src.find(terminator, i)
    if j < 0:
        return None
    return src[i:j]


def func_block(src, header):
    """提取 Go 顶层函数/变量声明块（以行首 "}" 结束）。"""
    return block_of(src, header, "\n}")


def main():
    print("=" * 70)
    print("032 静态守卫：Agent 工具层用户隔离")
    print("=" * 70)

    # ---------- G00 提取非空自检 ----------
    srcs = {}
    ok = True
    for key, path in FILES.items():
        try:
            s = read(path)
        except Exception as e:
            check("G00.%s 文件可读" % key, False, "%s: %s" % (path, e))
            ok = False
            continue
        if len(s.strip()) < 100:
            check("G00.%s 内容非空" % key, False, "len=%d" % len(s.strip()))
            ok = False
            continue
        srcs[key] = s
    check("G00 全部源文件可读且非空", ok and len(srcs) == len(FILES),
          "loaded=%d/%d" % (len(srcs), len(FILES)))
    if len(srcs) < len(FILES):
        print("源文件缺失，终止")
        return 1

    w = srcs["wrapper"]
    c = srcs["cache"]
    d = srcs["data_tool"]
    m = srcs["models"]
    da = srcs["data_api"]
    gt = srcs["guard_test"]
    iso = srcs["iso_guard"]

    # ---------- G1 信号工具必须用 WithCtx 构造 ----------
    blk = block_of(w, 'tools = append(tools, NewDataToolWrapperWithCtx(\n\t\t"GetSignalRecords"')
    check("G1.1 GetSignalRecords 用 WithCtx 构造", blk is not None and "GetSignalRecords" in blk,
          "未找到 WithCtx 版注册块")
    if blk:
        check("G1.2 GetSignalRecords handler 收 ctx",
              "func(ctx context.Context, args string)" in blk,
              "未找到 ctx 形参")
        check("G1.3 GetSignalRecords 传 agentUserID(ctx)",
              "agentUserID(ctx)" in blk and "GetSignalRecordPage(*query, agentUserID(ctx))" in blk,
              "未按用户隔离")

    blk2 = block_of(w, 'tools = append(tools, NewDataToolWrapperWithCtx(\n\t\t"GetSignalStats"')
    check("G1.4 GetSignalStats 用 WithCtx 构造", blk2 is not None and "GetSignalStats" in blk2,
          "未找到 WithCtx 版注册块")
    if blk2:
        check("G1.5 GetSignalStats handler 收 ctx",
              "func(ctx context.Context, args string)" in blk2, "未找到 ctx 形参")
        check("G1.6 GetSignalStats 传 agentUserID(ctx)",
              "agentUserID(ctx)" in blk2 and "GetSignalStats(*query, agentUserID(ctx))" in blk2,
              "未按用户隔离")

    # ---------- G2 信号工具不得残留无 ctx 版本 ----------
    check("G2.1 wrapper 中无 GetSignalRecords 的无 ctx 注册",
          not re.search(r'NewDataToolWrapper\(\s*\n\s*"GetSignalRecords"', w),
          "仍存在无 ctx 版本")
    check("G2.2 wrapper 中无 GetSignalStats 的无 ctx 注册",
          not re.search(r'NewDataToolWrapper\(\s*\n\s*"GetSignalStats"', w),
          "仍存在无 ctx 版本")
    check("G2.3 信号工具块内不再有硬编码 userID=0",
          "GetSignalRecordPage(*query, 0)" not in w and "GetSignalStats(*query, 0)" not in w,
          "仍硬编码 0")

    # ---------- G3 data 层同族漏接 ----------
    d1 = func_block(d, "func handleGetSignalRecords(")
    check("G3.1 data 层 GetSignalRecords 传 ctx.UserID",
          d1 is not None and "GetSignalRecordPage(*query, ctx.UserID)" in d1,
          "未使用 ctx.UserID")
    d2 = func_block(d, "func handleGetSignalStats(")
    check("G3.2 data 层 GetSignalStats 传 ctx.UserID",
          d2 is not None and "GetSignalStats(*query, ctx.UserID)" in d2,
          "未使用 ctx.UserID")
    check("G3.3 data 层信号工具不再硬编码 userID=0",
          "GetSignalRecordPage(*query, 0)" not in d and "GetSignalStats(*query, 0)" not in d,
          "仍硬编码 0")

    # ---------- G4 缓存键必须含 userID ----------
    bk = func_block(c, "func buildCacheKey(")
    check("G4.1 buildCacheKey 签名含 userID",
          bk is not None and re.search(r"func buildCacheKey\(toolName string, userID uint,", bk) is not None,
          "签名未含 userID")
    check("G4.2 buildCacheKey 调用 isPrivateCacheScopedTool",
          bk is not None and "isPrivateCacheScopedTool(toolName)" in bk, "未按私有性分流")
    check("G4.3 buildCacheKey 使用 userScopeSegment(userID)",
          bk is not None and "userScopeSegment(userID)" in bk, "未插入用户段")

    us = func_block(c, "func userScopeSegment(")
    check("G4.4 userScopeSegment 对 userID=0 用独立段",
          us is not None and "u:shared" in us, "桌面端未使用独立命名空间")
    check("G4.5 userScopeSegment 对 userID>0 用 u:<id>",
          us is not None and '"u:" + strconv.FormatUint' in us, "未按用户 id 分段")

    gr = func_block(c, "func getCachedToolResult(")
    check("G4.6 getCachedToolResult 签名含 userID",
          gr is not None and "func getCachedToolResult(toolName string, userID uint," in gr, "签名未含 userID")
    sr = func_block(c, "func setCachedToolResult(")
    check("G4.7 setCachedToolResult 签名含 userID",
          sr is not None and "func setCachedToolResult(toolName string, userID uint," in sr, "签名未含 userID")

    # ---------- G5 调用点必须传 agentUserID ----------
    inv = block_of(w, "func (t *DataToolWrapper) InvokableRun(", "\n}")
    check("G5.1 InvokableRun 读缓存传 agentUserID(ctx)",
          inv is not None and "getCachedToolResult(t.name, agentUserID(ctx), argumentsInJSON)" in inv,
          "读调用点未传归属")
    check("G5.2 InvokableRun 写缓存传 agentUserID(ctx)",
          inv is not None and "setCachedToolResult(t.name, agentUserID(ctx), argumentsInJSON, result)" in inv,
          "写调用点未传归属")

    # ---------- G6 私有缓存工具名单 ----------
    pc = func_block(c, "var privateCacheScopeTools = map[string]bool{")
    expected = ["GetFollowedStocks", "GetDailyOperationPlanList", "GetTradingRecordList",
                "GetTradingRecordStatistics", "ListPromptTemplates", "GetPromptTemplate"]
    check("G6.1 privateCacheScopeTools 存在", pc is not None, "名单缺失")
    if pc:
        missing = [t for t in expected if '"%s"' % t not in pc]
        check("G6.2 私有工具名单完整（6 个）", not missing, "missing=%s" % missing)
    check("G6.3 isPrivateCacheScopedTool 存在",
          "func isPrivateCacheScopedTool(" in c, "辅助函数缺失")

    # ---------- G7 守卫测试文件存在且含关键断言 ----------
    check("G7.1 缓存隔离守卫测试文件存在", len(gt) > 500, "len=%d" % len(gt))
    for tname in ["TestPrivateCachedToolsMustScopeUserIDInCacheKey",
                  "TestPrivateCacheScopedToolsMustReferenceUserID",
                  "TestCacheReadWriteIsolatedByUser",
                  "TestCacheCallSitesPassUserID",
                  "TestBuildCacheKeyGlobalToolUnchanged"]:
        check("G7.2 守卫含 %s" % tname, tname in gt, "缺失")
    check("G7.3 014 批次隔离守卫仍在", "mustPassUserIDTools" in iso, "既有守卫被破坏")

    # ---------- G8 signal_record 口径澄清 ----------
    check("G8.1 models 注释声明「用户监控实例流水」",
          "用户监控实例流水" in m, "未声明表语义")
    check("G8.2 models 注释订正 At 字段（原注释错误）",
          "既不用于排序也不用于未读角标" in m, "At 注释未订正")
    check("G8.3 models 注释记录 minScore 因果链",
          "minScore" in m, "未记录 per-user 判定依据")
    check("G8.4 data 层注释同步表语义",
          "用户监控实例流水" in da, "data 层注释未同步")

    # ---------- G9 桌面端零改动 ----------
    try:
        st = os.popen('cd "%s" && git diff --stat -- app.go frontend/wailsjs/ app_signal_monitor.go' % ROOT).read()
    except Exception:
        st = ""
    check("G9.1 桌面端绑定零改动", ("app.go" not in st and "wailsjs" not in st
          and "app_signal_monitor.go" not in st), "diff=%s" % st.strip()[:200])
    print()
    print("=" * 70)
    print("032 静态守卫: PASS=%d FAIL=%d" % (passed, failed))
    if failures:
        for f in failures:
            print("  - FAIL: %s" % f)
    print("=" * 70)
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
