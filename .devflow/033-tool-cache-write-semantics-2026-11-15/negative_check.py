# -*- coding: utf-8 -*-
"""033 负向验证：人为破坏缓存写语义，守卫/测试必须变红。

纪律（L-58 / L-67 / L-70）：
- 每个破坏**必须校验文件内容真的变了**（空破坏 = 假绿）；
- 每个破坏后必须恢复，并校验恢复后的内容与原文件**逐字节相同**；
- 覆盖完整失效面：实现层（名单 / 第 0 级判定 / epoch / key）+ 调用层（InvokableRun bump）
  + 032 回归（缓存调用点仍传 userID）；
- Windows 下 go test -run 'A|B' 会被 shell 当管道符 → 一律用列表参数、不走 shell。
"""
import atexit
import io
import os
import signal
import subprocess
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
GUARD = ".devflow/033-tool-cache-write-semantics-2026-11-15/guard_check.py"
GUARD032 = ".devflow/032-tool-cache-user-scope-2026-11-14/guard_check.py"
CACHE = "backend/agent/tools/data_tools_cache.go"
WRAPPER = "backend/agent/tools/data_tools_wrapper.go"
INTEG = "backend/agent/tools/tool_cache_write_semantics_integration_test.go"

# 抗中断保护：脚本被 SIGTERM/SIGINT/异常中止时，必须把源码恢复原样。
# 033 首次运行曾因累计 go test 超过 Bash 默认超时被 SIGTERM 打断，
# 当时 Breakage.__exit__ 未执行，两处破坏残留在源码里，导致下次基线全 FAIL。
TOUCHED = (CACHE, WRAPPER, INTEG)
_SNAPSHOT = {}
for _rel in TOUCHED:
    with io.open(os.path.join(ROOT, _rel), encoding="utf-8", newline="") as _f:
        _SNAPSHOT[_rel] = _f.read()


def restore_all():
    for rel, content in _SNAPSHOT.items():
        try:
            with io.open(os.path.join(ROOT, rel), "w", encoding="utf-8", newline="") as f:
                f.write(content)
        except Exception:
            pass


def _on_signal(signum, frame):
    restore_all()
    sys.exit(1)


signal.signal(signal.SIGTERM, _on_signal)
signal.signal(signal.SIGINT, _on_signal)
atexit.register(restore_all)

PASS, FAIL = 0, 0


def path(rel):
    return os.path.join(ROOT, rel)


def read(rel):
    with io.open(path(rel), encoding="utf-8", newline="") as f:
        return f.read()


def write(rel, s):
    with io.open(path(rel), "w", encoding="utf-8", newline="") as f:
        f.write(s)


def check(cond, name):
    global PASS, FAIL
    if cond:
        PASS += 1
        print("[PASS] " + name)
    else:
        FAIL += 1
        print("[FAIL] " + name)


def run(cmd):
    """不走 shell（Windows 下 -run 'A|B' 会被当管道符）。"""
    p = subprocess.run(cmd, cwd=ROOT, stdout=subprocess.PIPE,
                       stderr=subprocess.STDOUT, shell=False)
    return p.returncode, p.stdout.decode("utf-8", "replace")


def guard_ok(script=GUARD):
    rc, _ = run([sys.executable, script])
    return rc == 0


def go_ok(pattern):
    rc, _ = run(["go", "test", "./backend/agent/tools/", "-run", pattern, "-count=1"])
    return rc == 0


class Breakage(object):
    """上下文：进入时破坏文件并校验内容真变了，退出时恢复并逐字节校验。"""

    def __init__(self, rel, old, new):
        self.rel, self.old, self.new = rel, old, new
        self.original = read(rel)

    def __enter__(self):
        if self.old not in self.original:
            raise RuntimeError("锚点未命中: %s :: %r" % (self.rel, self.old[:60]))
        s2 = self.original.replace(self.old, self.new, 1)
        if s2 == self.original:
            raise RuntimeError("空破坏（内容未变）: %s" % self.rel)
        write(self.rel, s2)
        if read(self.rel) != s2:
            raise RuntimeError("破坏写盘失败: %s" % self.rel)
        return self

    def __exit__(self, *exc):
        write(self.rel, self.original)
        ok = read(self.rel) == self.original
        if not ok:
            print("[FATAL] 恢复失败: " + self.rel)
            raise RuntimeError("恢复失败: " + self.rel)
        return False


def negative(name, rel, old, new, probes):
    """probes: [(说明, 期望在破坏后变红的判定函数)] —— 至少一个必须变红。"""
    try:
        with Breakage(rel, old, new):
            results = []
            for desc, fn in probes:
                try:
                    results.append((desc, fn()))
                except Exception as e:
                    results.append((desc, "ERR:" + str(e)))
            red = [d for d, ok in results if ok is False]
            check(len(red) > 0, "%s 破坏后应有判定变红（变红: %s）" % (name, red or "无 → 假绿!"))
    except Exception as e:
        check(False, "%s 破坏/恢复异常: %s" % (name, e))
        return
    ok_restore = guard_ok()
    check(ok_restore, "%s · 恢复后守卫全绿" % name)


print("=" * 70)
print("033 负向验证：缓存写语义（11 个破坏用例）")
print("=" * 70)

# 基线
check(guard_ok(), "基线：033 静态守卫全绿")
check(go_ok("TestWriteToolMustNeverBeCached|TestWriteMustInvalidatePrivateReadCache|"
            "TestWriteDoesNotInvalidateGlobalSharedToolCache|TestWriteToolList|"
            "TestCacheTTLForToolHasWriteGuardFirst|TestInvokableRunBumps|"
            "TestGlobalCacheKeyUnaffectedByEpoch|TestEpochIsMonotonicPerUser"),
      "基线：033 Go 守卫 + 集成测试全绿")
check(guard_ok(GUARD032), "基线：032 静态守卫全绿（回归基线）")

PUSH_LINES = '''	"SendDingDingMessage": true,
	"SendToDingDing":      true,
	"SendFeishuMessage":   true,
	"SendToFeishu":        true,
'''
TTL_GUARD = '''	if isWriteSideEffectTool(name) {
		return 0
	}
'''
BUMP_BLOCK = '''		if isWriteSideEffectTool(t.name) {
			bumpPrivateCacheEpoch(agentUserID(ctx))
		}
'''
KEY_EPOCH = '''		epoch := strconv.FormatUint(privateCacheEpochFor(userID), 10)
		scope = userScopeSegment(userID) + "@" + epoch + "|"
'''
RESET_EPOCH = '''	privateCacheEpochMu.Lock()
	privateCacheEpoch = make(map[uint]uint64)
	privateCacheEpochMu.Unlock()
'''
BUMP_BODY = '''	privateCacheEpochMu.Lock()
	privateCacheEpoch[userID]++
	privateCacheEpochMu.Unlock()
'''

# N1：名单删掉 4 个推送工具 —— 这是 032 顺带发现的原始漏配形态
negative("N1 名单移除 4 个推送工具", CACHE,
         PUSH_LINES, "",
         [("033守卫", lambda: guard_ok()),
          ("Go名单集合差", lambda: go_ok("TestWriteToolListCoversAllRegisteredWriteTools")),
          ("集成:写工具不缓存", lambda: go_ok("TestWriteToolMustNeverBeCached"))])

# N2：删掉第 0 级硬闸（精确表仍补了 0 → 运行时暂不退化，但防复发能力没了）
negative("N2 删除 cacheTTLForTool 第 0 级判定", CACHE,
         TTL_GUARD, "\t// 033 hard guard removed\n",
         [("033守卫", lambda: guard_ok()),
          ("Go第0级判定", lambda: go_ok("TestCacheTTLForToolHasWriteGuardFirst"))])

# N3：调用层删掉 bump —— L-70「守卫须覆盖完整失效面」的正面检验
negative("N3 InvokableRun 移除写后 bump", WRAPPER,
         BUMP_BLOCK, "",
         [("033守卫", lambda: guard_ok()),
          ("Go调用层", lambda: go_ok("TestInvokableRunBumpsEpochOnWrite")),
          ("集成:写后失效", lambda: go_ok("TestWriteMustInvalidatePrivateReadCache"))])

# N4：私有 key 去掉 epoch
negative("N4 buildCacheKey 私有分支去掉 epoch", CACHE,
         KEY_EPOCH, '\t\tscope = userScopeSegment(userID) + "|"\n',
         [("033守卫", lambda: guard_ok()),
          ("集成:写后失效", lambda: go_ok("TestWriteMustInvalidatePrivateReadCache")),
          ("Go:key随epoch变化", lambda: go_ok("TestPrivateCacheKeyChangesWithEpoch"))])

# N5：全局工具也被加上 epoch（破坏 032 key 不变铁律）
negative("N5 全局工具 key 也拼 epoch", CACHE,
         '''	scope := ""
	if isPrivateCacheScopedTool(toolName) {''',
         '''	scope := strconv.FormatUint(privateCacheEpochFor(userID), 10) + "|"
	if isPrivateCacheScopedTool(toolName) {''',
         [("033守卫", lambda: guard_ok()),
          ("Go:全局key不变", lambda: go_ok("TestGlobalCacheKeyUnaffectedByEpoch")),
          ("集成:全局缓存不受写影响", lambda: go_ok("TestWriteDoesNotInvalidateGlobalSharedToolCache"))])

# N6：名单漂移（凭空多出一个未注册工具）
negative("N6 名单加入未注册的幽灵工具", CACHE,
         '\t"ExportTableToXLSX": true,\n',
         '\t"ExportTableToXLSX": true,\n\t"GhostWriteTool033": true,\n',
         [("033守卫", lambda: guard_ok()),
          ("Go:名单无漂移", lambda: go_ok("TestWriteToolListNotEmptyAndAllAreRegistered"))])

# N7：reset 不清 epoch（测试间串扰）
negative("N7 resetToolResultCache 不清 epoch", CACHE,
         RESET_EPOCH, "",
         [("033守卫", lambda: guard_ok())])

# N8：bump 不再按用户分代（全局化 → 破坏 032 隔离边界）
negative("N8 bump 改成全局单键（不按用户分代）", CACHE,
         BUMP_BODY, '''	privateCacheEpochMu.Lock()
	privateCacheEpoch[0]++
	privateCacheEpochMu.Unlock()
''',
         [("033守卫", lambda: guard_ok()),
          ("Go:epoch按用户单调", lambda: go_ok("TestEpochIsMonotonicPerUser"))])

# N9：bump 调用点硬编码 userID=0（Web 用户写操作失效桌面域）
negative("N9 bump 调用点硬编码 0", WRAPPER,
         "bumpPrivateCacheEpoch(agentUserID(ctx))",
         "bumpPrivateCacheEpoch(0)",
         [("033守卫", lambda: guard_ok()),
          ("Go:调用层", lambda: go_ok("TestInvokableRunBumpsEpochOnWrite"))])

# N10：032 的缓存读调用点硬编码 0 —— 回归守卫必须仍能抓住
negative("N10 032 缓存读调用点硬编码 0", WRAPPER,
         "getCachedToolResult(t.name, agentUserID(ctx), argumentsInJSON)",
         "getCachedToolResult(t.name, 0, argumentsInJSON)",
         [("032守卫", lambda: guard_ok(GUARD032)),
          ("032Go调用点守卫", lambda: go_ok("TestCacheCallSitesPassUserID"))])

# N11：集成测试被删一条（守卫资产自身完整性）
negative("N11 集成测试移除 TestWriteToolMustNeverBeCached", INTEG,
         "func TestWriteToolMustNeverBeCached(t *testing.T) {",
         "func TestWriteToolMustNeverBeCached_REMOVED(t *testing.T) {",
         [("033守卫", lambda: guard_ok())])

# 收尾
check(guard_ok(), "收尾：033 静态守卫全绿")
check(guard_ok(GUARD032), "收尾：032 静态守卫全绿")
check(go_ok("TestWrite|TestCacheTTLForTool|TestInvokableRunBumps|TestEpoch|"
            "TestPrivateCacheKey|TestGlobalCacheKey|TestFourPush|TestCache|"
            "TestPrivateCachedTools|TestPrivateCacheScopedTools|TestBuildCacheKey"),
      "收尾：033 + 032 Go 守卫与集成测试全量通过")

print("=" * 70)
print("033 负向验证: PASS=%d FAIL=%d" % (PASS, FAIL))
print("=" * 70)
sys.exit(0 if FAIL == 0 else 1)
