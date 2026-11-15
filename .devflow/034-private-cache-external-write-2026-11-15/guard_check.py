# -*- coding: utf-8 -*-
"""034 静态守卫：私有读工具「外部写入口可见性」收口。

纪律（L-58 / L-66 / L-68 / L-70 / L-72）：
- G00 提取自检：任何提取器返回空/明显偏少都当 FAIL，不允许空串让断言恒真；
- 剥注释后判定，避免注释里提到符号造成假 PASS；
- 完整失效面：锁实现层（硬闸位置）、配置层（精确表无残留）、名单层（集合差）、
  调用层（全局工具 key/TTL 不变）、测试资产层（集成测试覆盖 6 个工具）；
- G10 专门校验**历史批次兼容修复**确实落地 —— L-72 要求改共享实现后
  必须把历史批次的守卫/负向一并纳入终检。
"""
import io
import os
import re
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
CACHE = "backend/agent/tools/data_tools_cache.go"
WRAPPER = "backend/agent/tools/data_tools_wrapper.go"
INTEG = "backend/agent/tools/tool_cache_external_write_integration_test.go"
GUARD = "backend/agent/tools/tool_cache_external_write_guard_test.go"
GUARD032 = "backend/agent/tools/tool_cache_isolation_guard_test.go"
INTEG032 = "backend/agent/tools/tool_cache_user_scope_integration_test.go"
TRIM = "backend/agent/tools/tool_desc_trim_test.go"
NEG032 = ".devflow/032-tool-cache-user-scope-2026-11-14/negative_check.py"
DESIGN = ".devflow/034-private-cache-external-write-2026-11-15/00-design.md"

SIX = [
    "GetFollowedStocks",
    "GetDailyOperationPlanList",
    "GetTradingRecordList",
    "GetTradingRecordStatistics",
    "ListPromptTemplates",
    "GetPromptTemplate",
]

PASS, FAIL = 0, 0


def read(rel):
    with io.open(os.path.join(ROOT, rel), encoding="utf-8") as f:
        return f.read()


def check(cond, name):
    global PASS, FAIL
    if cond:
        PASS += 1
        print("[PASS] " + name)
    else:
        FAIL += 1
        print("[FAIL] " + name)


def strip_comments(text):
    out = []
    for line in text.split("\n"):
        if line.strip().startswith("//"):
            continue
        out.append(line)
    return "\n".join(out)


def func_body(src, signature, terminator="\n}"):
    i = src.find(signature)
    if i < 0:
        return ""
    j = src.find(terminator, i)
    if j < 0:
        return ""
    return src[i:j]


def map_keys(src, decl):
    i = src.find(decl)
    if i < 0:
        return None
    j = src.find("\n}", i)
    if j < 0:
        return None
    return set(re.findall(r'"([A-Za-z0-9_]+)"\s*:', src[i:j]))


def block(src, decl):
    i = src.find(decl)
    if i < 0:
        return ""
    j = src.find("\n}", i)
    if j < 0:
        return ""
    return src[i:j]


print("=" * 70)
print("034 静态守卫：私有工具缓存的外部写入口可见性")
print("=" * 70)

cache = read(CACHE)
wrapper = read(WRAPPER)
integ = read(INTEG)
guard = read(GUARD)
code = strip_comments(cache)

# ---------------- G00 提取非空自检 ----------------
tools = re.findall(
    r'NewDataToolWrapper(?:WithCtx)?\(\s*\n?\s*"([A-Za-z0-9_]+)"', wrapper
)
check(len(tools) >= 150, "G00.1 提取到 %d 个已注册工具（>=150 才算正常）" % len(tools))
check(len(cache) > 5000, "G00.2 data_tools_cache.go 内容非空（len=%d）" % len(cache))
check("func cacheTTLForTool(" in cache, "G00.3 cacheTTLForTool 定义可定位")
check("func buildCacheKey(" in cache, "G00.4 buildCacheKey 定义可定位")
check("func (t *DataToolWrapper) InvokableRun(" in wrapper, "G00.5 InvokableRun 定义可定位")
ttl_body = strip_comments(func_body(cache, "func cacheTTLForTool("))
check(ttl_body != "", "G00.6 cacheTTLForTool 函数体提取非空")
precise = block(cache, "var cacheTTLByTool = map[string]int{")
check(precise != "", "G00.7 精确 TTL 表提取非空")
group_def = block(cache, "var groupDefaultTTL = map[ToolGroup]int{")
check(group_def != "", "G00.8 组默认 TTL 表提取非空")

# ---------------- G1 实现层：硬闸存在且优先 ----------------
guard_at = ttl_body.find("isPrivateCacheScopedTool(name)")
exact_at = ttl_body.find("cacheTTLByTool[name]")
group_at = ttl_body.find("groupDefaultTTL[group]")
check(guard_at >= 0, "G1.1 cacheTTLForTool 函数体内含私有读硬闸（剥注释）")
check(exact_at >= 0 and group_at >= 0, "G1.2 精确表与组默认查找仍在（未被误删）")
check(guard_at >= 0 and exact_at >= 0 and guard_at < exact_at,
      "G1.3 私有读硬闸位于精确表查找之前")
check(guard_at >= 0 and group_at >= 0 and guard_at < group_at,
      "G1.4 私有读硬闸位于组默认查找之前（否则 GetFollowedStocks 会漏）")
write_at = ttl_body.find("isWriteSideEffectTool(name)")
check(write_at >= 0 and write_at < exact_at,
      "G1.5 033 写工具硬闸仍在且早于精确表（034 不得破坏）")
check("func isPrivateCacheScopedTool(" in code, "G1.6 isPrivateCacheScopedTool 存在")
check("func isWriteSideEffectTool(" in code, "G1.7 isWriteSideEffectTool 存在")

# ---------------- G2 配置层：精确表无残留 ----------------
for name in SIX:
    check(re.search(r'"%s"\s*:\s*\d+' % name, precise) is None,
          "G2 精确表不含 %s 的 TTL 行" % name)

# ---------------- G3 名单层：集合差 ----------------
pkeys = map_keys(cache, "var privateCacheScopeTools = map[string]bool{")
check(pkeys is not None, "G3.1 privateCacheScopeTools 可提取")
pkeys = pkeys or set()
check(len(pkeys) == 6, "G3.2 名单恰为 6 个（实际 %d）" % len(pkeys))
missing = sorted(set(SIX) - pkeys)
extra = sorted(pkeys - set(SIX))
check(not missing, "G3.3 名单无缺失（缺: %s）" % (missing or "无"))
check(not extra, "G3.4 名单无凭空多出的工具（多: %s）" % (extra or "无"))
# 名单必须同时被 cacheTTLForTool 与 buildCacheKey 使用（单一事实来源）
check("isPrivateCacheScopedTool(name)" in ttl_body, "G3.5 TTL 硬闸复用 032 名单（非另建一份）")
key_body = strip_comments(func_body(cache, "func buildCacheKey("))
check(key_body != "", "G3.6 buildCacheKey 函数体提取非空（G00）")
check("isPrivateCacheScopedTool(toolName)" in key_body,
      "G3.7 buildCacheKey 仍以同一名单做隔离门控（纵深防御）")
check("privateCacheEpochFor(userID)" in key_body,
      "G3.8 033 epoch 分支仍在（纵深防御，034 未删）")

# ---------------- G4 测试资产层：集成测试覆盖完整失效面 ----------------
check(os.path.exists(os.path.join(ROOT, INTEG)), "G4.1 034 集成测试文件存在")
check(len(integ) > 2000, "G4.2 集成测试内容非空（len=%d）" % len(integ))
for name in SIX:
    check(('"%s"' % name) in integ, "G4.3 集成测试覆盖 %s" % name)
for tname in ("TestExternalWriteMustBeVisibleToPrivateReadTools",
              "TestExternalWriteDoesNotBreakUserIsolation",
              "TestExternalWriteGlobalToolStillCached"):
    check(("func " + tname + "(") in integ, "G4.4 集成测试含 %s" % tname)
check("source = \"V2\"" in integ,
      "G4.5 集成测试确有「外部写入」（直接改数据源、不经过 InvokableRun）")
check("func TestExternalWrite" in integ and "cache hit" not in integ,
      "G4.6 集成测试注释不冒充缓存命中证据")

# ---------------- G5 Go 守卫资产层 ----------------
check(os.path.exists(os.path.join(ROOT, GUARD)), "G5.1 034 Go 守卫文件存在")
for tname in ("TestPrivateReadToolsAllHaveZeroTTL",
              "TestPrivateReadHardGuardInCacheTTLForTool",
              "TestPrivateToolsAbsentFromPreciseTTLTable",
              "TestPrivateCacheScopeToolsListStable",
              "TestAllUserScopedReadToolsAreCovered",
              "TestGlobalSharedToolsKeepTTLAndKey",
              "TestExternalWriteIntegrationTestCoversAllSixTools"):
    check(("func " + tname + "(") in guard, "G5.2 Go 守卫含 %s" % tname)
check("G00" in guard and "len(defs) < 100" in guard,
      "G5.3 Go 守卫自身带提取非空自检（G00）")
check("agentUserID(ctx)" in guard,
      "G5.4 Go 守卫做「源文件私有读候选 → 名单」集合差（非纯枚举）")

# ---------------- G6 调用层：032 铁律不被破坏 ----------------
check('"GetStockOrgBasicInfo":      3600' in precise or
      re.search(r'"GetStockOrgBasicInfo"\s*:\s*3600', precise) is not None,
      "G6.1 全局共享工具 GetStockOrgBasicInfo TTL 仍为 3600")
check(re.search(r'GroupBase:\s+60', group_def) is not None,
      "G6.2 GroupBase 组默认仍为 60s（全局共享工具不受影响）")
check("scope := \"\"" in key_body and "userScopeSegment(userID)" in key_body,
      "G6.3 buildCacheKey 仍以用户段做隔离（032 语义）")
run_body = func_body(wrapper, "func (t *DataToolWrapper) InvokableRun(")
check(run_body != "", "G6.4 InvokableRun 函数体提取非空（G00）")
check("getCachedToolResult(t.name, agentUserID(ctx), argumentsInJSON)" in run_body,
      "G6.5 032 缓存读调用点未被改动")
check("setCachedToolResult(t.name, agentUserID(ctx), argumentsInJSON, result)" in run_body,
      "G6.6 032 缓存写调用点未被改动")
check("bumpPrivateCacheEpoch(agentUserID(ctx))" in run_body,
      "G6.7 033 写后 bump 仍在")

# ---------------- G7 纵深防御：032/033 关键符号仍在 ----------------
for sym in ("userScopeSegment", "bumpPrivateCacheEpoch", "privateCacheEpochFor",
            "resetToolResultCache", "writeSideEffectTools"):
    check(("func " + sym + "(") in code or ("var " + sym) in code,
          "G7 纵深防御符号 %s 仍在" % sym)

# ---------------- G8 桌面端零改动 ----------------
for f in ("app.go", "app_signal_monitor.go"):
    p = os.path.join(ROOT, f)
    if os.path.exists(p):
        check("034" not in read(f), "G8.1 %s 无 034 批次改动" % f)
appjs = "frontend/wailsjs/go/main/App.js"
if os.path.exists(os.path.join(ROOT, appjs)):
    check("034" not in read(appjs), "G8.2 frontend/wailsjs 生成物无 034 改动")
else:
    check(True, "G8.2 frontend/wailsjs 生成物不存在（跳过）")

# ---------------- G9 文档 ----------------
check(os.path.exists(os.path.join(ROOT, DESIGN)), "G9.1 00-design.md 存在")
check("方案" in read(DESIGN) and "D4" in read(DESIGN),
      "G9.2 设计文档含方案对比与跨批次兼容决策")

# ---------------- G10 历史批次兼容修复（L-72） ----------------
g032 = read(GUARD032)
check("func TestPrivateCacheScopeToolsAreNotCached(" in g032 and
      "034 起必须为 0" in g032,
      "G10.1 032 Go 守卫已改为「私有工具 TTL=0」语义（含断言文本，防回退）")
check("func TestCacheReadWriteIsolatedByUser(" in g032 and
      "toolResultCache.Set" in g032,
      "G10.2 032 缓存隔离运行时证据仍保留（直测 key + 缓存实例）")
i032 = read(INTEG032)
check("calls != 3" in i032 and "calls != 2" in i032,
      "G10.3 032 集成测试已适配「私有工具不缓存」且核心隔离断言保留")
check('r2 != "uid=2"' in i032, "G10.4 032 核心隔离断言 r2==uid=2 仍在（未放宽）")
trim = read(TRIM)
check("034私有数据硬闸不缓存" in trim and "034私有数据硬闸压过组默认" in trim,
      "G10.5 tool_desc_trim_test 已锁 034 新 TTL 语义（含组默认工具）")
neg = read(NEG032)
check("034 hard guard removed" in neg and
      "TestExternalWriteMustBeVisibleToPrivateReadTools" in neg,
      "G10.6 032 负向 N11 已改破坏目标（运行时真陈旧读）")
check(r"(?: [^\n]*)?" in neg,
      "G10.7 032 负向 N6 锚点已容忍行尾注释演进")
check("re:" in neg and "re.subn" in neg,
      "G10.8 032 负向脚本仍支持正则锚点（L-68/L-72 修法未被回退）")

print()
print("=" * 70)
print("034 静态守卫: PASS=%d FAIL=%d" % (PASS, FAIL))
print("=" * 70)
sys.exit(0 if FAIL == 0 else 1)
