#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""028 批次负向验证脚本。

目的：证明本批守卫**真的能抓住破坏**，而不是恒绿的摆设。

做法：逐个用例把源码改坏（真实替换，且校验内容确实变了），
      然后断言对应守卫由绿变红。
      若破坏后守卫仍然绿 → 假 PASS → 判定失败。

纪律（来自 .devflow/memory/LESSONS.md）：
  L-37 破坏必须校验「内容真变了」，否则 replace 静默替换 0 次 = 空破坏 = 假绿
  L-39 负向判定要「期望全集命中」（只要有一个该红的守卫仍绿就判失败）
  L-46 守卫集合用**名字**标识，禁止用下标（新增守卫会让全部下标错位）
  L-53 读写文件必须显式 close（否则缓冲不落盘 → 破坏没生效 → 假 PASS）
  L-33 本机 Python 与 os.path 有确定性互作 → 一律字符串拼路径
"""

import hashlib
import io
import re
import subprocess
import sys

ROOT = "E:/LLM/go-stock"
BATCH = ROOT + "/.devflow/028-kb-graph-isolation-2026-11-14"
GUARD_PATH = BATCH + "/guard_check.py"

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
    """读文件（显式 close，见 L-53）。"""
    with io.open(ROOT + "/" + rel, encoding="utf-8", newline="") as f:
        return f.read()


def write(rel, content):
    """写文件（显式 close，见 L-53）。"""
    with io.open(ROOT + "/" + rel, "w", encoding="utf-8", newline="") as f:
        f.write(content)


def sha(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def run_guard():
    """跑正向守卫，返回 (失败守卫名集合, 全部输出)。"""
    p = subprocess.run([sys.executable, GUARD_PATH], capture_output=True, text=True)
    out = (p.stdout or "") + (p.stderr or "")
    failed = set()
    for line in out.splitlines():
        m = re.match(r"\[FAIL\]\s+(\S+)", line.strip())
        if m:
            failed.add(m.group(1))
    return failed, out


# ── 破坏用例定义 ──────────────────────────────────────────────────────
# (用例名, 文件, 锚点文本, 替换文本, 期望变红的守卫名集合)
CASES = [
    (
        "N1 摘掉共享回落：读路径不再能解析到共享分片",
        "backend/agent/knowledge_base_store.go",
        """	// 共享回落（仅系统内置共享 KB）
	if IsSystemSharedKBName(kbName) {
		if st := kbStoreForUserID(0); st != nil {
			st.init(0)
			st.mu.RLock()
			info, ok := st.inMemory[kbName]
			st.mu.RUnlock()
			if ok && info != nil {
				return &kbShardRef{Store: st, OwnerUserID: 0, Info: info}, true
			}
		}
	}
""",
        "",
        {"G6.1"},
    ),
    (
        "N2 摘掉共享 KB 删除保护",
        "backend/agent/knowledge_base.go",
        """	// ⚠️ 共享 KB 写保护：fail-closed，拒绝删除
	if IsSystemSharedKBName(name) {
		return fmt.Errorf("知识库 %q 是系统内置共享知识库，不可删除", name)
	}
""",
        "",
        {"G4.1"},
    ),
    (
        "N3 collection 名去掉用户前缀（跨用户撞名）",
        "backend/agent/knowledge_base.go",
        '	return fmt.Sprintf("%su%d_%s", kbNamePrefix, userID, name)',
        '	return kbNamePrefix + name',
        {"G1.7"},
    ),
    (
        "N4 KB 元信息路径退回全局（不分片）",
        "backend/agent/knowledge_base_store.go",
        """func kbMetaPathForUserID(userID uint) string {
	root := UserRootDir(userID)""",
        """func kbMetaPathForUserID(userID uint) string {
	root := RootDir()""",
        {"G1.2"},
    ),
    (
        "N5 向量化状态 key 去掉 userID 前缀",
        "backend/agent/knowledge_base_store.go",
        '	return fmt.Sprintf("u%d:%s", userID, kbName)',
        '	return kbName',
        {"G5.1"},
    ),
    (
        "N6 用户可创建系统保留名 KB（写出第二份副本）",
        "backend/agent/knowledge_base.go",
        """	// ⚠️ 系统内置共享 KB 名由系统维护，用户不得创建（避免写出第二份副本）
	if IsSystemSharedKBName(name) {
		return nil, fmt.Errorf("知识库 %q 是系统内置保留名称，请换一个名称", name)
	}
""",
        "",
        {"G4.4"},
    ),
    (
        "N7 handler 改用全局状态（跨用户泄露进度）",
        "internal/handlers/knowledge_base_handler.go",
        "agent.GetAllKBVectorizingStatusesByUserID(userID)",
        "agent.GetAllKBVectorizingStatuses()",
        {"G5.5"},
    ),
    (
        "N8 删除图谱构建路由（四层断链）",
        "internal/webserver/server.go",
        '			protected.POST("/knowledge-base/graph/build", handlers.BuildKBGraphHandler)\n',
        "",
        {"G3.2"},
    ),
    (
        "N9 bridge 不解包信封（组件拿到对象而非数组）",
        "frontend/src/services/wails-bridge.js",
        "    if (body.code !== 0) {",
        "    if (false) {",
        {"G7.3"},
    ),
    (
        "N10 组件去掉图谱消费位",
        "frontend/src/components/knowledge-base-manager.vue",
        "await BuildKBGraph(graphKBName.value, graphAiConfigId.value)",
        "/* removed */",
        {"G3.4"},
    ),
]


def main():
    baseline_failed, _ = run_guard()
    check("N0 基线：正向守卫全绿（破坏前）", not baseline_failed,
          ("基线已红: " + ",".join(sorted(baseline_failed))) if baseline_failed else "")

    for name, rel, old, new, expect in CASES:
        original = read(rel)
        backup = original
        # ── 破坏：必须校验「内容真变了」（L-37）────────────────────
        if old not in original:
            check(name, False, "锚点未命中 → 无法验证（空破坏=假绿）")
            continue
        broken = original.replace(old, new, 1)
        if broken == original:
            check(name, False, "替换后内容未变化 → 空破坏")
            continue
        write(rel, broken)
        on_disk = read(rel)
        if sha(on_disk) == sha(original):
            check(name, False, "破坏未落盘 → 空破坏")
            write(rel, backup)
            continue
        try:
            failed, out = run_guard()
            missing = [g for g in expect if g not in failed]
            if missing:
                check(name, False,
                      "期望变红的守卫仍绿: " + ",".join(missing) +
                      "（假 PASS）")
            else:
                check(name, True, "破坏后如期变红: " + ",".join(sorted(expect)))
        finally:
            # ── 恢复：必须校验恢复后与原始完全一致 ────────────────
            write(rel, backup)
            restored = read(rel)
            if sha(restored) != sha(original):
                check(name + "(恢复校验)", False, "文件未正确恢复！")
            else:
                check(name + "(恢复校验)", True, "已还原")

    # ── 收尾：守卫必须重新全绿 ─────────────────────────────────────
    final_failed, out = run_guard()
    check("N11 收尾：破坏全部还原后守卫重新全绿", not final_failed,
          ("仍红: " + ",".join(sorted(final_failed))) if final_failed else "")

    print("")
    print("=" * 60)
    print("028 负向验证: PASS=%d FAIL=%d" % (PASS, FAIL))
    print("=" * 60)
    return 0 if FAIL == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
