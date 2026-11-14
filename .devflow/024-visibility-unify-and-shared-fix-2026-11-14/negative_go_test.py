#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""024 批次 Go 测试的负向验证：人为破坏源码，确认 Go 测试**真实 FAIL**。

与 negative_check.py（守卫负向）互补：
  - negative_check.py 证明**静态守卫**有效；
  - 本脚本证明**运行时测试**有效。

本脚本尤其重要，因为它抓出了守卫查不出的缺陷：
谓词写了 2 个占位符却传了 3 个参数 → SQL 变成 `is_public = 7`。
静态断言（字符串模式完全正确）查不出参数错位，只有运行测试能抓。
"""
import io
import re
import subprocess
import sys

ROOT = "E:/LLM/go-stock"

F_PROMPT_API = ROOT + "/backend/data/prompt_template_api.go"
F_CUSTOM_API = ROOT + "/backend/data/custom_strategy_api.go"
F_CUSTOM_MIG = ROOT + "/backend/data/custom_strategy_migration.go"
F_TEMPLATE_BT = ROOT + "/backend/agent/template_backtest.go"

_EOL = {}


def read(path):
    with io.open(path, "r", encoding="utf-8", newline="") as f:
        raw = f.read()
    if path not in _EOL:
        _EOL[path] = "\r\n" if "\r\n" in raw else "\n"
    return raw.replace("\r\n", "\n")


def write(path, s):
    eol = _EOL.get(path, "\n")
    if eol == "\r\n":
        s = s.replace("\r\n", "\n").replace("\n", "\r\n")
    with io.open(path, "w", encoding="utf-8", newline="") as f:
        f.write(s)


def replace_in_file(path, old, new, count=-1):
    s = read(path)
    if old not in s:
        raise AssertionError("破坏锚点未找到：%s" % old[:70])
    s2 = s.replace(old, new) if count < 0 else s.replace(old, new, count)
    if s2 == s:
        raise AssertionError("替换未生效（空操作）：%s" % old[:70])
    write(path, s2)


def run_tests(pkg, pattern):
    p = subprocess.run(
        ["go", "test", pkg, "-run", pattern, "-count=1"],
        capture_output=True, text=True, cwd=ROOT)
    return (p.returncode != 0)


CASES = []


def case(cid, desc, breaker, pkg, pattern, expect_fail=True):
    CASES.append((cid, desc, breaker, pkg, pattern, expect_fail))


# T1 谓词参数错位（多传一个 userID）→ 可见性范围测试必须失败
case("T1", "谓词占位符/参数数量错位",
     lambda: replace_in_file(F_PROMPT_API,
                             'return q.Where("(user_id = ? OR user_id = 0 OR is_public = ?)", userID, true)',
                             'return q.Where("(user_id = ? OR user_id = 0 OR is_public = ?)", userID, userID, true)'),
     "./backend/data/", "TestApplyPromptTemplateVisibilityScope")

# T2 去掉 Resolve 的桌面端分支 → 桌面端可见性测试必须失败
case("T2", "Resolve 去掉桌面端不过滤分支",
     lambda: replace_in_file(F_PROMPT_API,
                             "if userID == 0 {\n\t\tvar desktop models.PromptTemplate",
                             "if userID == 987654321 {\n\t\tvar desktop models.PromptTemplate"),
     "./backend/data/", "TestResolvePromptTemplateForUserDesktopSeesAll")

# T3 写路径落调用方 UserID → 共享型写入测试必须失败
case("T3", "自定义策略落库改回调用方 UserID",
     lambda: replace_in_file(F_CUSTOM_API,
                             "UserID:      owner,",
                             "UserID:      strategy.UserID,"),
     "./backend/data/", "TestCustomStrategySharedWriteAndIdempotent")

# T4 去掉写路径幂等查重 → 幂等测试必须失败
case("T4", "自定义策略写路径去掉幂等查重",
     lambda: replace_in_file(F_CUSTOM_API,
                             'Where("user_id = ? AND name = ?", owner, strategy.Name).',
                             'Where("user_id = ? AND name = ?", owner, strategy.Name+"__never__").'),
     "./backend/data/", "TestCustomStrategySharedWriteAndIdempotent")

# T5 迁移不改归属 → 迁移测试必须失败
case("T5", "自定义策略迁移不改归属",
     lambda: replace_in_file(F_CUSTOM_MIG,
                             'Where("user_id > ?", 0).',
                             'Where("user_id > ?", 999999).'),
     "./backend/data/", "TestMigrateSharedCustomStrategyData")

# T6 反查不限定可见集合 → 反查维度测试必须失败
case("T6", "模板反查改回全表",
     lambda: replace_in_file(F_TEMPLATE_BT,
                             "for _, t := range loadPromptTemplatesCached(userID) {",
                             "for _, t := range loadPromptTemplatesCached(0) {"),
     "./backend/agent/", "TestMatchPromptTemplateIDUserDimension")

# T7 缓存不分桶（所有用户共用 0 号桶）→ 缓存分桶测试必须失败
# ⚠️ 首版只给类型名加了个注释 —— 行为未变，测试当然不会失败。
#    破坏必须**真的改变运行时行为**：读与写都指向固定的 0 号桶。
def _t7():
    replace_in_file(F_TEMPLATE_BT,
                    "entry := promptTemplateListCache.entries[userID]",
                    "entry := promptTemplateListCache.entries[0]")
    replace_in_file(F_TEMPLATE_BT,
                    "promptTemplateListCache.entries[userID] = promptTemplateListCacheEntry{",
                    "promptTemplateListCache.entries[0] = promptTemplateListCacheEntry{")


case("T7", "模板列表缓存不分桶（共用 0 号桶）",
     _t7,
     "./backend/agent/", "TestPromptTemplateListCacheUserBuckets")

ALL_FILES = [F_PROMPT_API, F_CUSTOM_API, F_CUSTOM_MIG, F_TEMPLATE_BT]

passed = 0
for cid, desc, breaker, pkg, pattern, expect_fail in CASES:
    snapshot = {}
    for p in ALL_FILES:
        snapshot[p] = read(p)
    try:
        breaker()
        changed = [p for p in ALL_FILES if read(p) != snapshot[p]]
        if not changed:
            print("[FAIL] %s %s → 破坏是**空操作**" % (cid, desc))
            continue
        failed = run_tests(pkg, pattern)
        if failed == expect_fail:
            print("[PASS] %s %s → Go 测试真实 FAIL" % (cid, desc))
            passed += 1
        else:
            print("[FAIL] %s %s → Go 测试**未**按预期失败（是否=%s）" % (cid, desc, failed))
    except AssertionError as e:
        print("[FAIL] %s %s → 破坏失败：%s" % (cid, desc, e))
    finally:
        for p, content in snapshot.items():
            write(p, content)

# 还原后测试必须全绿
bad = []
for pkg, pattern in [("./backend/data/", "TestApplyPromptTemplateVisibility|TestResolvePromptTemplateForUser|TestCustomStrategyShared|TestDeleteCustomStrategyOwnership|TestMigrateSharedCustomStrategyData"),
                     ("./backend/agent/", "TestMatchPromptTemplateIDUserDimension|TestPromptTemplateNameMapUserDimension|TestPromptTemplateListCacheUserBuckets")]:
    if run_tests(pkg, pattern):
        bad.append(pkg)
if bad:
    print("")
    print("还原后测试仍失败：%s" % bad)
    sys.exit(1)

print("")
print("Go 测试负向验证：%d/%d 通过（还原后全绿）" % (passed, len(CASES)))
sys.exit(0 if passed == len(CASES) else 1)
