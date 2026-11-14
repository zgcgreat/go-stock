#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""027 批次静态守卫（正向）。

目的：把本批 4 项修复的**结构性约束**钉死，防止后续改动悄悄回退。

守卫清单：
  G1  前端模型展示名解析单一来源（F1）
  G2  services 包死代码不得复活 / 全表 DELETE 不得进 services（F2）
  G3  两个 Agent 浮窗触发条不得重叠（F3）
  G4  悬空 aiConfigId 归一迁移必须双端接线（F4）

纪律（来自 .devflow/memory/LESSONS.md）：
  L-31 断言必须剥注释后按语义结构判定（否则注释里残留旧写法 → 假 PASS）
  L-32 子串定位会误命中（Delete 是 DeletedAt 的子串）→ 用完整调用模式
  L-35 body() 提取的函数体含签名行 → 用分支内部的语义锚点判顺序
  L-36 同函数内多处相同子串 → count >= N + 分段定位
  L-42 提取失败 → 空串 → 断言恒真 → 必须带提取非空自检（G00）
  L-45 子串包含断言会被「更长但同前缀的串」逃逸 → 断言落到实际赋值/取值上
  L-33 本机 Python 运行时与 os.path 有确定性互作 → 一律字符串拼路径
"""

import io
import re
import sys

ROOT = "E:/LLM/go-stock"

# ── 工具 ────────────────────────────────────────────────────────────────

def read(rel):
    """读文件；返回 (内容, 是否非空)。"""
    path = ROOT + "/" + rel
    try:
        content = io.open(path, encoding="utf-8").read()
    except Exception as e:
        return "", False
    return content, len(content.strip()) > 0


def strip_comments(src):
    """剥掉行注释与块注释。

    为什么必须剥：L-31 —— 注释里残留旧写法（例如 useAgentStream.js 里
    写着「实机抛 ReferenceError: modelLabelForConfig is not defined」这段说明），
    不剥注释就判定「裸调用 modelLabelForConfig 仍存在」→ 假 FAIL。
    反过来，不剥注释也可能掩盖真实调用 → 断言必须**剥完再判**。
    """
    if not src:
        return ""
    out = []
    i = 0
    n = len(src)
    while i < n:
        two = src[i:i + 2]
        if two == "//":
            j = src.find("\n", i)
            if j == -1:
                break
            i = j
            continue
        if two == "/*":
            j = src.find("*/", i + 2)
            if j == -1:
                break
            i = j + 2
            out.append(" ")
            continue
        out.append(src[i])
        i += 1
    return "".join(out)


def strip_js_comments(src):
    """剥 JS/Vue 的行注释与块注释（保留字符串内容，够用即可）。"""
    return strip_comments(src)


def extract_css_block(src, selector):
    """提取 CSS 规则块：selector { ... }（取第一个匹配的选择器定义）。"""
    pattern = re.compile(re.escape(selector) + r"\s*\{")
    m = pattern.search(src)
    if not m:
        return ""
    start = m.end()
    depth = 1
    i = start
    while i < len(src) and depth > 0:
        if src[i] == "{":
            depth += 1
        elif src[i] == "}":
            depth -= 1
        i += 1
    return src[start:i - 1] if depth == 0 else src[start:]


def extract_call_args(src, func_name):
    """提取 func_name( 的调用参数串（第一个匹配）。"""
    idx = src.find(func_name + "(")
    if idx == -1:
        return ""
    start = idx + len(func_name) + 1
    depth = 1
    i = start
    while i < len(src) and depth > 0:
        if src[i] == "(":
            depth += 1
        elif src[i] == ")":
            depth -= 1
        i += 1
    return src[start:i - 1] if depth == 0 else src[start:]


# ── 守卫定义 ────────────────────────────────────────────────────────────

GUARDS = []


def guard(name):
    def deco(fn):
        GUARDS.append((name, fn))
        return fn
    return deco


@guard("G1 前端模型展示名单一来源")
def g1():
    checks = []
    # --- useAgentStream.js：必须导出 resolveModelLabel ---
    src, ok = read("frontend/src/components/agent/useAgentStream.js")
    if not ok:
        return False, ["useAgentStream.js 读取失败或为空（提取非空自检失败）"]
    body = strip_js_comments(src)
    if "export function resolveModelLabel(" not in body:
        checks.append("useAgentStream.js 未导出 resolveModelLabel")
    # 裸调用 modelLabelForConfig( 必须消失（它是未定义的局部函数名）
    if re.search(r"(?<![\w.])modelLabelForConfig\s*\(", body):
        checks.append("useAgentStream.js 仍存在裸调用 modelLabelForConfig(")
    # 内部调用必须走 resolveModelLabel(aiConfigOptions, ...)
    if "resolveModelLabel(aiConfigOptions," not in body:
        checks.append("useAgentStream.js 内部调用未走 resolveModelLabel(aiConfigOptions, ...)")

    # --- FloatingAgentAssistant.vue：必须 import 并使用 ---
    v, ok = read("frontend/src/components/FloatingAgentAssistant.vue")
    if not ok:
        return False, ["FloatingAgentAssistant.vue 读取失败或为空（提取非空自检失败）"]
    vbody = strip_js_comments(v)
    if not re.search(r"import\s*\{[^}]*\bresolveModelLabel\b[^}]*\}\s*from\s*['\"]\./agent/useAgentStream['\"]", vbody):
        checks.append("FloatingAgentAssistant.vue 未从 ./agent/useAgentStream 导入 resolveModelLabel")
    if re.search(r"(?<![\w.])modelLabelForConfig\s*\(", vbody):
        checks.append("FloatingAgentAssistant.vue 仍存在裸调用 modelLabelForConfig(")
    if "resolveModelLabel(aiConfigOptions, val)" not in vbody:
        checks.append("FloatingAgentAssistant.vue 的 watch 未调用 resolveModelLabel(aiConfigOptions, val)")
    return (len(checks) == 0), checks


@guard("G2 services 死代码不得复活")
def g2():
    checks = []
    for rel in ("backend/services/settings_service.go", "backend/services/config_service.go"):
        _, ok = read(rel)
        if ok:
            checks.append("%s 复活（含全表 ai_config 读写地雷）" % rel)
    # services 包内任何文件都不得出现全表 DELETE FROM ai_config
    import os
    svc_files = []
    for dp, dn, fn in os.walk(ROOT + "/backend/services"):
        for f in fn:
            if f.endswith(".go"):
                svc_files.append(dp[len(ROOT) + 1:] + "/" + f)
    if len(svc_files) == 0:
        checks.append("backend/services 目录为空或不可读（提取非空自检失败）")
    for rel in svc_files:
        src, ok = read(rel)
        if not ok:
            continue
        body = strip_comments(src)
        if "DELETE FROM ai_config" in body:
            checks.append("%s 含全表 DELETE FROM ai_config" % rel)

    # 全仓不得有人调用 GetSettingsService / GetConfigService
    # （用 os.walk 遍历而非 git ls-files —— 后者不含未跟踪的新文件）
    for base in ("backend", "internal"):
        for dp, dn, fn in os.walk(ROOT + "/" + base):
            for f in fn:
                if not f.endswith(".go"):
                    continue
                rel = dp[len(ROOT) + 1:] + "/" + f
                src, ok = read(rel)
                if not ok:
                    continue
                body = strip_comments(src)
                for sym in ("GetSettingsService", "GetConfigService"):
                    # 先剔除「定义处」，否则 `func GetSettingsService() *...` 会被误判成调用
                    cleaned = re.sub(r"func\s+" + sym + r"\s*\(", "func __DEF__(", body)
                    if re.search(r"(?<![\w.])" + sym + r"\s*\(", cleaned):
                        checks.append("%s 出现 %s 调用（死代码不得复活）" % (rel, sym))
    return (len(checks) == 0), checks


@guard("G3 两个 Agent 浮窗触发条不得重叠")
def g3():
    checks = []
    old_src, ok = read("frontend/src/components/FloatingAiAssistant.vue")
    if not ok:
        return False, ["FloatingAiAssistant.vue 读取失败或为空（提取非空自检失败）"]
    old_css = extract_css_block(strip_js_comments(old_src), ".edge-trigger")
    if not old_css:
        return False, ["未能提取 FloatingAiAssistant.vue 的 .edge-trigger 规则（提取非空自检失败）"]
    if "top: calc(50% - 130px)" not in old_css:
        checks.append("AI 资讯助手触发条未上移到 calc(50% - 130px)（会与 Agent 助手重叠）")

    new_src, ok = read("frontend/src/components/FloatingAgentAssistant.vue")
    if not ok:
        return False, ["FloatingAgentAssistant.vue 读取失败或为空（提取非空自检失败）"]
    args = extract_call_args(strip_js_comments(new_src), "useEdgeTriggerDrag")
    if not args:
        return False, ["未能提取 useEdgeTriggerDrag 调用参数（提取非空自检失败）"]
    if "defaultTopRatio: 0.5" not in args:
        checks.append("Agent 助手触发条 defaultTopRatio 不是 0.5")
    if "defaultTopOffset" in args:
        checks.append("Agent 助手触发条被加了 defaultTopOffset（会与信号监控条重叠）")

    sig_src, ok = read("frontend/src/components/SignalMonitorPanel.vue")
    if not ok:
        return False, ["SignalMonitorPanel.vue 读取失败或为空（提取非空自检失败）"]
    sig_args = extract_call_args(strip_js_comments(sig_src), "useEdgeTriggerDrag")
    if "defaultTopOffset: 130" not in sig_args:
        checks.append("信号监控触发条 defaultTopOffset 不是 130（三档错开被破坏）")
    return (len(checks) == 0), checks


@guard("G4 悬空引用归一迁移双端接线")
def g4():
    checks = []
    mig, ok = read("backend/data/cron_task_ref_migration.go")
    if not ok:
        return False, ["cron_task_ref_migration.go 读取失败或为空（提取非空自检失败）"]
    mbody = strip_comments(mig)
    if "func MigrateCronTaskDanglingAIConfigRefs(" not in mbody:
        checks.append("迁移入口 MigrateCronTaskDanglingAIConfigRefs 缺失")
    if "ResolveAIConfigForUser(task.UserID," not in mbody:
        checks.append("迁移未按运行时口径 ResolveAIConfigForUser(task.UserID, ...) 判定悬空")
    if "firstResolvableAIConfigID(task.UserID)" not in mbody:
        checks.append("迁移未归一到该用户可解析的首个配置 ID")

    for rel in ("main.go", "internal/migrations/web_migrations.go"):
        src, ok = read(rel)
        if not ok:
            return False, ["%s 读取失败或为空（提取非空自检失败）" % rel]
        if "data.MigrateCronTaskDanglingAIConfigRefs()" not in strip_comments(src):
            checks.append("%s 未调用 data.MigrateCronTaskDanglingAIConfigRefs()" % rel)
    return (len(checks) == 0), checks


def main():
    print("=" * 68)
    print("027 批次静态守卫（正向）")
    print("=" * 68)
    failed = 0
    for name, fn in GUARDS:
        try:
            ok, checks = fn()
        except Exception as e:
            ok, checks = False, ["守卫执行异常: %s" % str(e)]
        if ok:
            print("  [PASS] %s" % name)
        else:
            failed += 1
            print("  [FAIL] %s" % name)
            for c in checks:
                print("         - %s" % c)
    print("=" * 68)
    print("静态守卫结果: %d 通过 / %d 失败" % (len(GUARDS) - failed, failed))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
