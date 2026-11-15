# -*- coding: utf-8 -*-
"""034 负向验证：人为破坏「私有读工具不缓存」的各层，守卫/测试必须变红。

纪律（L-58 / L-67 / L-70 / L-71 / L-72）：
- 每个破坏**必须校验文件内容真的变了**（空破坏 = 假绿）；
- 每个破坏后必须恢复，并校验恢复后的内容与原文件**逐字节相同**；
- 中断原子性：启动前对全部会改的文件做内存快照，SIGTERM/SIGINT/atexit
  无条件写回（033 曾被超时 SIGTERM 打断后留下破坏残留，污染下次基线）；
- 完整失效面：实现层 / 配置层 / 名单层 / 纵深防御层 / 调用层 /
  测试资产层 / **历史批次兼容修复层**（L-72）；
- Windows 下 go test -run 'A|B' 会被 shell 当管道符 → 一律用列表参数、不走 shell。
"""
import atexit
import io
import os
import signal
import subprocess
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
GUARD = ".devflow/034-private-cache-external-write-2026-11-15/guard_check.py"
GUARD032 = ".devflow/032-tool-cache-user-scope-2026-11-14/guard_check.py"
GUARD033 = ".devflow/033-tool-cache-write-semantics-2026-11-15/guard_check.py"
CACHE = "backend/agent/tools/data_tools_cache.go"
WRAPPER = "backend/agent/tools/data_tools_wrapper.go"
INTEG = "backend/agent/tools/tool_cache_external_write_integration_test.go"
GUARD032_GO = "backend/agent/tools/tool_cache_isolation_guard_test.go"
INTEG032_GO = "backend/agent/tools/tool_cache_user_scope_integration_test.go"
TRIM = "backend/agent/tools/tool_desc_trim_test.go"
NEG032 = ".devflow/032-tool-cache-user-scope-2026-11-14/negative_check.py"

# 抗中断保护（L-71）：任何路径退出都把源码恢复成启动时的快照。
TOUCHED = (CACHE, WRAPPER, INTEG, GUARD032_GO, INTEG032_GO, TRIM, NEG032)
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
    def __init__(self, rel, old, new):
        self.rel, self.old, self.new = rel, old, new
        self.original = read(rel)

    def __enter__(self):
        if self.old not in self.original:
            raise RuntimeError("锚点未命中: %s :: %r" % (self.rel, self.old[:70]))
        s2 = self.original.replace(self.old, self.new, 1)
        if s2 == self.original:
            raise RuntimeError("空破坏（内容未变）: %s" % self.rel)
        write(self.rel, s2)
        if read(self.rel) != s2:
            raise RuntimeError("破坏写盘失败: %s" % self.rel)
        return self

    def __exit__(self, *exc):
        write(self.rel, self.original)
        if read(self.rel) != self.original:
            print("[FATAL] 恢复失败: " + self.rel)
            raise RuntimeError("恢复失败: " + self.rel)
        return False


def negative(name, rel, old, new, probes):
    """probes: [(说明, 判定函数)] —— 至少一个必须在破坏后变红（返回 False）。"""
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
    check(guard_ok(), "%s · 恢复后 034 守卫全绿" % name)


print("=" * 70)
print("034 负向验证：私有读工具缓存的外部写入口可见性（12 个破坏用例）")
print("=" * 70)

# ---------------- 基线 ----------------
check(guard_ok(), "基线：034 静态守卫全绿")
check(go_ok("TestExternalWrite|TestPrivateRead|TestPrivateToolsAbsent|"
            "TestPrivateCacheScopeToolsListStable|TestAllUserScopedReadTools|"
            "TestGlobalSharedToolsKeep"), "基线：034 Go 守卫 + 集成测试全绿")
check(guard_ok(GUARD032), "基线：032 静态守卫全绿")
check(guard_ok(GUARD033), "基线：033 静态守卫全绿")

HARD_GUARD = '\tif isPrivateCacheScopedTool(name) {\n\t\treturn 0\n\t}\n'

# N1：删掉私有读硬闸 —— 最核心破坏，运行时应立刻回到陈旧读
negative("N1 删除 cacheTTLForTool 私有读硬闸", CACHE,
         HARD_GUARD, '\t// 034 hard guard removed\n',
         [("034守卫", lambda: guard_ok()),
          ("Go:硬闸位置", lambda: go_ok("TestPrivateReadHardGuardInCacheTTLForTool")),
          ("集成:外部写可见", lambda: go_ok("TestExternalWriteMustBeVisibleToPrivateReadTools/GetFollowedStocks"))])

# N2：硬闸还在但被「精确表提前返回」架空 —— 守卫必须能抓住顺序错乱
negative("N2 精确表查找被提前到硬闸之前", CACHE,
         HARD_GUARD,
         '\tif ttl034, ok034 := cacheTTLByTool[name]; ok034 { return ttl034 }\n' + HARD_GUARD,
         [("034守卫", lambda: guard_ok()),
          ("Go:硬闸位置", lambda: go_ok("TestPrivateReadHardGuardInCacheTTLForTool"))])

# N3：精确表重新给 6 个工具配 TTL（配置漂移，硬闸仍会压过，但配置层必须拦）
negative("N3 精确表重新加回私有工具 TTL 行", CACHE,
         '\t"SearchFund":      300,',
         '\t"GetTradingRecordList":       60,\n'
         '\t"ListPromptTemplates":        300,\n'
         '\t"SearchFund":       300,',
         [("034守卫", lambda: guard_ok()),
          ("Go:配置层", lambda: go_ok("TestPrivateToolsAbsentFromPreciseTTLTable"))])

# N4：名单移除一项 —— 032/033/034 三批守卫都应变红
negative("N4 私有工具名单移除 GetTradingRecordList", CACHE,
         '\t"GetTradingRecordList":       true,\n', '',
         [("034守卫", lambda: guard_ok()),
          ("032守卫", lambda: guard_ok(GUARD032)),
          ("033守卫", lambda: guard_ok(GUARD033))])

# N5：名单凭空多一项（防漂移的另一侧）
negative("N5 私有工具名单多出幽灵工具", CACHE,
         '\t"GetPromptTemplate":          true,\n',
         '\t"GetPromptTemplate":          true,\n\t"GhostPrivateTool034":        true,\n',
         [("034守卫", lambda: guard_ok()),
          ("Go:名单稳定", lambda: go_ok("TestPrivateCacheScopeToolsListStable"))])

# N6：纵深防御层 —— 033 epoch 分支被改成硬编码 0
negative("N6 buildCacheKey 的 epoch 改成硬编码 userID=0", CACHE,
         'epoch := strconv.FormatUint(privateCacheEpochFor(userID), 10)',
         'epoch := strconv.FormatUint(privateCacheEpochFor(0), 10)',
         [("033守卫", lambda: guard_ok(GUARD033)),
          ("034守卫", lambda: guard_ok())])

# N7：纵深防御层 —— 032 用户隔离段被去掉
negative("N7 buildCacheKey 去掉用户隔离段", CACHE,
         'scope = userScopeSegment(userID) + "@" + epoch + "|"',
         'scope = "" + epoch + "|"',
         [("032守卫", lambda: guard_ok(GUARD032))])

# N8：全局共享工具也被加用户段（032 铁律：公共数据不能按用户各存一份）
negative("N8 全局共享工具 key 被加用户段", CACHE,
         '\tscope := ""\n',
         '\tscope := userScopeSegment(userID) + "|"\n',
         [("034守卫", lambda: guard_ok()),
          ("Go:全局key", lambda: go_ok("TestGlobalSharedToolsKeepTTLAndKey"))])

# N9：测试资产层 —— 034 集成测试少覆盖一个工具
negative("N9 034 集成测试删掉 GetPromptTemplate 覆盖", INTEG,
         '\t"GetPromptTemplate",\n', '',
         [("034守卫", lambda: guard_ok()),
          ("Go:测试资产", lambda: go_ok("TestExternalWriteIntegrationTestCoversAllSixTools"))])

# N10：历史批次兼容修复层（L-72）—— 032 Go 守卫断言文本被回退
negative("N10 032 Go 守卫断言文本回退为旧语义", GUARD032_GO,
         '034 起必须为 0', '032 必须为可缓存',
         [("034守卫", lambda: guard_ok())])

# N11：历史批次兼容修复层 —— TTL 表驱动用例被改回 60（go test 应红）
negative("N11 tool_desc_trim_test 的 034 用例 TTL 改回 60", TRIM,
         '{"034私有数据硬闸不缓存", "GetTradingRecordList", 0},',
         '{"034私有数据硬闸不缓存", "GetTradingRecordList", 60},',
         [("Go:TTL表驱动", lambda: go_ok("TestCacheTTLForToolPrecise"))])

# N12：历史批次兼容修复层 —— 032 负向 N11 破坏目标被回退
negative("N12 032 负向 N11 破坏目标回退", NEG032,
         '034 hard guard removed', '032 scope removed',
         [("034守卫", lambda: guard_ok())])

# ---------------- 收尾 ----------------
check(go_ok("."), "收尾：Go 守卫与集成测试全量通过")
check(guard_ok(), "收尾：034 静态守卫全绿")
check(guard_ok(GUARD032), "收尾：032 静态守卫全绿")
check(guard_ok(GUARD033), "收尾：033 静态守卫全绿")
byte_ok = all(read(rel) == _SNAPSHOT[rel] for rel in TOUCHED)
check(byte_ok, "收尾：全部被改文件与启动快照逐字节一致（无破坏残留）")

print()
print("=" * 70)
print("034 负向验证: PASS=%d FAIL=%d" % (PASS, FAIL))
print("=" * 70)
sys.exit(0 if FAIL == 0 else 1)
