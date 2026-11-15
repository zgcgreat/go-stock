# -*- coding: utf-8 -*-
"""033 静态守卫：工具结果缓存的「写语义」完整收口。

纪律（L-58 / L-66 / L-68 / L-70）：
- G00 提取自检：任何提取器返回空/明显偏少都必须当 FAIL，不能让断言恒真；
- 集合差：从 data_tools_wrapper.go 提取写前缀候选，要求全部在名单内；
- 完整失效面：既锁实现层（名单 / 第 0 级判定 / epoch / key 拼接），
  也锁**调用层**（InvokableRun 真的 bump），避免 L-70 的「守卫假绿」复发；
- 剥注释后判定，避免注释里提到符号造成假 PASS。
"""
import io
import os
import re
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
CACHE = "backend/agent/tools/data_tools_cache.go"
WRAPPER = "backend/agent/tools/data_tools_wrapper.go"
INTEG = "backend/agent/tools/tool_cache_write_semantics_integration_test.go"
GUARD = "backend/agent/tools/tool_cache_write_semantics_guard_test.go"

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
    """逐行去掉以 // 开头的整行注释（保留行内代码），用于弱断言防逃逸。"""
    out = []
    for line in text.split("\n"):
        if line.strip().startswith("//"):
            continue
        out.append(line)
    return "\n".join(out)


def func_body(src, signature, terminator="\n}"):
    """提取函数体；提取失败返回 ''（调用方必须当 FAIL，见 G00）。"""
    i = src.find(signature)
    if i < 0:
        return ""
    j = src.find(terminator, i)
    if j < 0:
        return ""
    return src[i:j]


def map_keys(src, decl):
    """提取 `var xxx = map[string]bool{...}` 或 map[string]int 的键集合。"""
    i = src.find(decl)
    if i < 0:
        return None
    j = src.find("\n}", i)
    if j < 0:
        return None
    return set(re.findall(r'"([A-Za-z0-9_]+)"\s*:', src[i:j]))


WRITE_PREFIX = re.compile(
    r"^(Send|Save|Delete|Create|Add|Update|Remove|Set|Follow|Batch|Merge|"
    r"Reorganize|Place|Cancel|Export|Cleanup|MarkdownToImage|Test|Enable|Import)"
)


def registered_tools(src):
    return re.findall(
        r'NewDataToolWrapper(?:WithCtx)?\(\s*\n?\s*"([A-Za-z0-9_]+)"', src
    )


print("=" * 70)
print("033 静态守卫：缓存写语义")
print("=" * 70)

cache = read(CACHE)
wrapper = read(WRAPPER)
integ = read(INTEG)
guard = read(GUARD)
cache_code = strip_comments(cache)

# ---------------- G00 提取自检 ----------------
tools = registered_tools(wrapper)
check(len(tools) >= 150, "G00.1 提取到 %d 个已注册工具（>=150 才算正常）" % len(tools))
write_candidates = sorted({n for n in tools if WRITE_PREFIX.match(n)})
check(len(write_candidates) >= 25, "G00.2 提取到 %d 个写前缀候选（>=25 才算正常）" % len(write_candidates))
check("func cacheTTLForTool(" in cache, "G00.3 cacheTTLForTool 定义可定位")
check("func (t *DataToolWrapper) InvokableRun(" in wrapper, "G00.4 InvokableRun 定义可定位")
check("func buildCacheKey(" in cache, "G00.5 buildCacheKey 定义可定位")

# ---------------- G1 写工具名单（集合差） ----------------
wkeys = map_keys(cache, "var writeSideEffectTools = map[string]bool{")
check(wkeys is not None and len(wkeys) > 0, "G1.1 writeSideEffectTools 非空且可提取")
wkeys = wkeys or set()
missing = [n for n in write_candidates if n not in wkeys]
check(len(missing) == 0, "G1.2 源文件写前缀候选全部在名单内（漏: %s）" % (missing or "无"))
extra = sorted(n for n in wkeys if n not in tools)
check(len(extra) == 0, "G1.3 名单无凭空多出的工具（漂移: %s）" % (extra or "无"))
check("func isWriteSideEffectTool(" in cache_code, "G1.4 isWriteSideEffectTool 存在（剥注释）")

# ---------------- G2 第 0 级判定（硬闸） ----------------
ttl_body = strip_comments(func_body(cache, "func cacheTTLForTool("))
check(ttl_body != "", "G2.0 cacheTTLForTool 函数体提取非空（G00）")
check("isWriteSideEffectTool(name)" in ttl_body, "G2.1 cacheTTLForTool 函数体内有写工具判定（剥注释）")
g_at = ttl_body.find("isWriteSideEffectTool(name)")
e_at = ttl_body.find("cacheTTLByTool[name]")
check(g_at >= 0 and e_at >= 0 and g_at < e_at, "G2.2 第 0 级判定位于精确表查找之前")
check("groupDefaultTTL[group]" in ttl_body, "G2.3 组默认查找仍在（未被误删）")

# 4 个推送工具显式补 0（双保险 + 可读性）
for n in ("SendDingDingMessage", "SendToDingDing", "SendFeishuMessage", "SendToFeishu"):
    check(re.search(r'"%s"\s*:\s*0' % n, cache_code) is not None,
          "G2.4 精确表显式配置 %s:0" % n)

# ---------------- G3 epoch 实现 ----------------
check("var privateCacheEpoch" in cache_code or "privateCacheEpoch   =" in cache_code,
      "G3.1 epoch map 存在")
check("privateCacheEpochMu sync.RWMutex" in cache_code, "G3.2 并发保护使用 sync.RWMutex")
check("func bumpPrivateCacheEpoch(" in cache_code, "G3.3 bumpPrivateCacheEpoch 存在")
check("func privateCacheEpochFor(" in cache_code, "G3.4 privateCacheEpochFor 存在")
bump_body = strip_comments(func_body(cache, "func bumpPrivateCacheEpoch("))
check("privateCacheEpoch[userID]++" in bump_body, "G3.5 bump 使该用户 epoch 单调递增")
check("Lock()" in bump_body and "Unlock()" in bump_body, "G3.6 bump 使用写锁")
get_body = strip_comments(func_body(cache, "func privateCacheEpochFor("))
check("RLock()" in get_body and "RUnlock()" in get_body, "G3.7 epoch 读取使用读锁")
reset_body = strip_comments(func_body(cache, "func resetToolResultCache("))
check("privateCacheEpoch = make(map[uint]uint64)" in reset_body,
      "G3.8 resetToolResultCache 同步清 epoch map（测试隔离）")

# ---------------- G4 key 拼接：私有加 epoch，全局不变 ----------------
key_body = strip_comments(func_body(cache, "func buildCacheKey("))
check(key_body != "", "G4.0 buildCacheKey 函数体提取非空（G00）")
check("privateCacheEpochFor(userID)" in key_body, "G4.1 私有分支读取用户 epoch")
check('userScopeSegment(userID) + "@"' in key_body, "G4.2 私有分支把 epoch 拼进用户段")
check("isPrivateCacheScopedTool(toolName)" in key_body, "G4.3 仍以私有工具名单做门控（032 语义）")
# 全局分支不得引用 epoch：epoch 相关代码只能出现在 if 块内部
if_pos = key_body.find("if isPrivateCacheScopedTool(toolName)")
check(if_pos >= 0, "G4.4 私有分支 if 可定位")
outside = key_body[:if_pos] + key_body[key_body.find("}\n\tif args", if_pos):] if "}\n\tif args" in key_body[if_pos:] else key_body[:if_pos]
check("privateCacheEpochFor" not in outside, "G4.5 全局分支不引用 epoch（032 key 格式不变）")

# ---------------- G5 调用层：InvokableRun 真的 bump（L-70 完整失效面） ----------------
run_body = func_body(wrapper, "func (t *DataToolWrapper) InvokableRun(")
check(run_body != "", "G5.0 InvokableRun 函数体提取非空（G00）")
check("bumpPrivateCacheEpoch(agentUserID(ctx))" in run_body,
      "G5.1 InvokableRun 写成功后调用 bumpPrivateCacheEpoch(agentUserID(ctx))")
check("isWriteSideEffectTool(t.name)" in run_body,
      "G5.2 bump 由写工具名单门控（不是无条件清缓存）")
check("if err == nil" in run_body, "G5.3 bump 位于成功路径（err==nil）内")
check(run_body.count("getCachedToolResult(t.name, agentUserID(ctx), argumentsInJSON)") == 1,
      "G5.4 032 缓存读调用点未被改动")
check(run_body.count("setCachedToolResult(t.name, agentUserID(ctx), argumentsInJSON, result)") == 1,
      "G5.5 032 缓存写调用点未被改动")

# ---------------- G6 测试资产存在且断言覆盖完整失效面 ----------------
check(os.path.exists(os.path.join(ROOT, INTEG)), "G6.1 集成测试文件存在")
check(os.path.exists(os.path.join(ROOT, GUARD)), "G6.2 Go 守卫文件存在")
for t in ("TestWriteToolMustNeverBeCached",
          "TestWriteMustInvalidatePrivateReadCache",
          "TestWriteDoesNotInvalidateGlobalSharedToolCache"):
    check("func " + t + "(" in integ, "G6.3 集成测试含 %s" % t)
for t in ("TestWriteToolListCoversAllRegisteredWriteTools",
          "TestCacheTTLForToolHasWriteGuardFirst",
          "TestInvokableRunBumpsEpochOnWrite",
          "TestGlobalCacheKeyUnaffectedByEpoch"):
    check("func " + t + "(" in guard, "G6.4 Go 守卫含 %s" % t)
check("G00" in guard and ("len(ms) < 100" in guard or "len(candidates) < 20" in guard),
      "G6.5 Go 守卫自身带提取非空自检（G00）")

# ---------------- G7 032 回归：隔离段与全局格式 ----------------
check("userScopeSegment" in cache_code, "G7.1 032 用户段函数仍在")
pkeys = map_keys(cache, "var privateCacheScopeTools = map[string]bool{")
check(pkeys is not None and len(pkeys) == 6, "G7.2 032 私有工具名单仍为 6 个")
check("func userScopeSegment(" in cache_code, "G7.3 032 userScopeSegment 仍在")

# ---------------- G8 桌面端零 diff ----------------
for f in ("app.go", "app_signal_monitor.go"):
    p = os.path.join(ROOT, f)
    if os.path.exists(p):
        s = read(f)
        check("033" not in s, "G8.1 %s 无 033 批次改动" % f)
check("033" not in read("frontend/wailsjs/go/main/App.js") if os.path.exists(
    os.path.join(ROOT, "frontend/wailsjs/go/main/App.js")) else True,
    "G8.2 frontend/wailsjs 生成物无 033 改动")

# ---------------- G9 文档 ----------------
design = os.path.join(ROOT, ".devflow/033-tool-cache-write-semantics-2026-11-15/00-design.md")
check(os.path.exists(design), "G9.1 00-design.md 存在")
if os.path.exists(design):
    d = read(".devflow/033-tool-cache-write-semantics-2026-11-15/00-design.md")
    check("已知限制" in d or "本批不做" in d, "G9.2 设计文档如实写明跨进程写入的已知限制")

print("=" * 70)
print("033 静态守卫: PASS=%d FAIL=%d" % (PASS, FAIL))
print("=" * 70)
sys.exit(0 if FAIL == 0 else 1)
