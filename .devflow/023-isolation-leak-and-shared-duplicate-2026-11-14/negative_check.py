#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""023 批次负向验证：人为破坏源码，确认守卫**真实 FAIL**。

022 教训（L-30/L-31/L-32）：
  - 守卫断言必须剥注释后按语义结构判定，否则注释里的旧写法会造成假 PASS；
  - 顺序断言必须用完整调用模式，不能用裸子串；
  - 本机 Python 与 os.path 有确定性互作 → 一律字符串拼路径。

铁律 4「审查守卫自己也要被审查」：本文件就是守卫的有效性证明。
每个用例必须让**指定**的守卫断言变红；若破坏后守卫仍全绿，说明该断言是假 PASS，必须修断言。
"""
import io
import os
import re
import shutil
import subprocess
import sys

ROOT = "E:/LLM/go-stock"
GUARD = ROOT + "/.devflow/023-isolation-leak-and-shared-duplicate-2026-11-14/guard.py"

F_PROMPT_API = ROOT + "/backend/data/prompt_template_api.go"
F_SYSPROMPT_CACHE = ROOT + "/backend/agent/sysprompt_cache.go"
F_AGENT_API = ROOT + "/backend/agent/agent_api.go"
F_TEMPLATE_BT = ROOT + "/backend/agent/template_backtest.go"
F_RECOMMEND_BT = ROOT + "/backend/agent/recommend_backtest.go"
F_RESP_API = ROOT + "/backend/data/ai_response_result_api.go"
F_MODELS = ROOT + "/backend/models/models.go"
F_TOOLS_WRAPPER = ROOT + "/backend/agent/tools/data_tools_wrapper.go"
F_MIGRATION = ROOT + "/backend/data/ai_config_migration.go"


# 换行符处理：仓库内 CRLF / LF 混合（core.autocrlf=true，提交时归一化）。
# read 统一归一为 LF 以便多行锚点匹配；write 按该文件**原始**物理格式写回，
# 避免"跑一次负向验证就把整个文件换行符改掉"的单向污染。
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


def run_guard():
    p = subprocess.run([sys.executable, GUARD], capture_output=True, text=True)
    failed = set(re.findall(r"\[FAIL\] (G\d+)", p.stdout))
    return failed


def replace_in_file(path, old, new, count=-1):
    s = read(path)
    if old not in s:
        raise AssertionError("破坏锚点未找到：%s" % old[:70])
    s2 = s.replace(old, new) if count < 0 else s.replace(old, new, count)
    # ⚠️ 023 自审教训（空破坏）：锚点"存在"不等于"可被连续替换"。
    # 若 old 与 new 的上下文不连续（如中间夹了注释行），replace 会静默替换 0 次 →
    # 破坏根本没发生 → 守卫全绿 → **误判该断言有效**。
    # 必须校验内容确实改变。
    if s2 == s:
        raise AssertionError("替换未生效（空操作）：%s" % old[:70])
    write(path, s2)


def replace_in_func(path, func_name, old, new):
    """只在指定函数体范围内替换，避免误伤同文件其它位置。"""
    s = read(path)
    m = re.search(r"^func\s+[^\n]*\b" + re.escape(func_name) + r"\s*\(", s, re.M)
    if not m:
        raise AssertionError("函数未找到：%s" % func_name)
    nxt = re.search(r"^func\s", s[m.end():], re.M)
    end = m.end() + nxt.start() if nxt else len(s)
    block = s[m.start():end]
    if old not in block:
        raise AssertionError("函数内锚点未找到：%s / %s" % (func_name, old[:60]))
    block2 = block.replace(old, new, 1)
    if block2 == block:
        raise AssertionError("函数内替换未生效（空操作）：%s" % old[:60])
    s = s[:m.start()] + block2 + s[end:]
    write(path, s)

# ---------------------------------------------------------------- 用例定义
# (编号, 说明, 破坏动作, 期望变红的守卫断言)
CASES = []


def case(cid, desc, breaker, expect):
    CASES.append((cid, desc, breaker, expect))


# N1 删掉「私有优先」分支
case("N1", "Resolve 删掉私有优先分支",
     lambda: replace_in_func(F_PROMPT_API, "ResolvePromptTemplateForUser",
                             'if err := db.Dao.Where("id = ? AND user_id = ?", templateID, userID).First(&own).Error; err == nil {',
                             'if err := db.Dao.Where("id = ? AND user_id = ?", templateID, 999999).First(&own).Error; err == nil {'),
     ["G01"])

# N2 把「私有优先」与「共享回落」顺序对调
# ⚠️ 023 自审教训（空破坏）：首版用 `priv + shared` 连续文本做锚点，
# 但两段代码之间夹着注释行 `// 2) 平台预置模板回落（实例级共享）`，
# 连续匹配失败 → replace 静默替换 0 次 → 什么都没破坏 → 守卫全绿，
# 看起来像"断言有效"，实则**从未被检验**。改为按注释标记抓取完整区段再交换。
def _n2():
    s = read(F_PROMPT_API)
    m_priv = re.search(r"\t// 1\) 私有优先\n\tif userID > 0 \{\n.*?\n\t\}\n", s, re.S)
    m_shared = re.search(r"\t// 2\) 平台预置模板回落（实例级共享）\n\tvar shared models\.PromptTemplate\n.*?\n\t\}\n", s, re.S)
    if not m_priv or not m_shared:
        raise AssertionError("N2 锚点未找到")
    priv = m_priv.group(0)
    shared = m_shared.group(0)
    s2 = s.replace(priv, "@@PRIV@@", 1).replace(shared, "@@SHARED@@", 1)
    s2 = s2.replace("@@PRIV@@", shared, 1).replace("@@SHARED@@", priv, 1)
    if s2 == s:
        raise AssertionError("N2 交换未生效")
    write(F_PROMPT_API, s2)


case("N2", "Resolve 私有/共享顺序对调", _n2, ["G04"])

# N3 删掉 is_public 公共回落
case("N3", "Resolve 删掉 is_public 公共回落",
     lambda: replace_in_func(F_PROMPT_API, "ResolvePromptTemplateForUser",
                             'if err := db.Dao.Where("id = ? AND is_public = ?", templateID, true).First(&published).Error; err == nil {',
                             'if err := db.Dao.Where("id = ? AND is_public = ?", templateID, false).First(&published).Error; err == nil {'),
     ["G03"])

# N4 末尾不再拒绝未命中的模板
# ⚠️ 锚点必须唯一：函数**开头** db.Dao==nil 守卫分支里也有一处 return nil, false，
# 直接 replace 会命中第一处（开头）而不是末尾的拒绝逻辑 → 破坏无效。
# 这里锚定「公共回落分支之后、函数右花括号之前」的那一处。
def _n4():
    s = read(F_PROMPT_API)
    anchor = '''	if err := db.Dao.Where("id = ? AND is_public = ?", templateID, true).First(&published).Error; err == nil {
		return &published, true
	}
	return nil, false
}'''
    repl = '''	if err := db.Dao.Where("id = ? AND is_public = ?", templateID, true).First(&published).Error; err == nil {
		return &published, true
	}
	return &models.PromptTemplate{}, true
}'''
    if anchor not in s:
        raise AssertionError("N4 锚点未找到")
    s = s.replace(anchor, repl, 1)
    write(F_PROMPT_API, s)


case("N4", "Resolve 末尾改为放行空模板", _n4, ["G05"])

# N5 缓存键去掉 userID 维度
case("N5", "模板缓存键去掉 userID 维度",
     lambda: replace_in_file(F_SYSPROMPT_CACHE,
                             "type promptTemplateCacheKey struct {\n\tuserID uint\n\tid     int\n}",
                             "type promptTemplateCacheKey struct {\n\tid int\n}"),
     ["G06"])

# N6 缓存取回改回「按 ID 直取」（不再走 Resolve）
case("N6", "缓存取回改回按 ID 直取模板",
     lambda: replace_in_file(F_SYSPROMPT_CACHE,
                             "tmpl, ok := data.ResolvePromptTemplateForUser(userID, id)",
                             "tmpl, ok := data.NewPromptTemplateApi().GetPromptTemplateByIDWithVersion(id)"),
     ["G08"])

# N7 mcpPromptHint 调用点传固定 0（不再传真实 userID）
# 期望集合只能是 G11（调用点）。G10 检查的是 mcpPromptHint **函数定义**
# 是否带 userID 形参 —— N7 没有动定义，G10 不应变红。
case("N7", "agent_api 调用点传固定 0 而非 req.UserID",
     lambda: replace_in_file(F_AGENT_API,
                             "mcpPromptHint(sysPromptOverride, sysPromptId, req.UserID)",
                             "mcpPromptHint(sysPromptOverride, sysPromptId, 0)"),
     ["G11"])

# N8 回测行查询删掉 user_id 条件
case("N8", "loadBacktestRowsByTemplate 删掉 user_id 条件",
     lambda: replace_in_func(F_TEMPLATE_BT, "loadBacktestRowsByTemplate",
                             'q := db.Dao.Model(&models.AiRecommendBacktest{}).Where("user_id = ?", userID)',
                             'q := db.Dao.Model(&models.AiRecommendBacktest{})'),
     ["G15"])

# N9 ListBacktestByTemplate 删掉 user_id 条件
case("N9", "ListBacktestByTemplate 删掉 user_id 条件",
     lambda: replace_in_func(F_TEMPLATE_BT, "ListBacktestByTemplate",
                             'q := db.Dao.Model(&models.AiRecommendBacktest{}).Where("user_id = ?", a.userID)',
                             'q := db.Dao.Model(&models.AiRecommendBacktest{})'),
     ["G17"])

# N10 横截面 Update 删掉 user_id（跨用户写）
case("N10", "横截面 Update 删掉 user_id 条件",
     lambda: replace_in_func(F_RECOMMEND_BT, "recomputeCrossSectionAdj",
                             'Where("user_id = ?", a.userID).\n\t\t\tWhere("recommend_time >= ? AND recommend_time < ?", start, end).',
                             'Where("recommend_time >= ? AND recommend_time < ?", start, end).'),
     ["G20"])

# N11 待回测计数删掉 user_id
case("N11", "countPendingBacktest 删掉 user_id 条件",
     lambda: replace_in_func(F_RECOMMEND_BT, "countPendingBacktest",
                             'Where("user_id = ?", a.userID).\n\t\tSelect("id", "data_time", "created_at")',
                             'Select("id", "data_time", "created_at")'),
     ["G21"])

# N12 UserID 字段改为可被客户端绑定
case("N12", "AIResponseResultQuery.UserID 改为可绑定（可伪造）",
     lambda: replace_in_file(F_MODELS,
                             'UserID    uint   `json:"-" form:"-"`',
                             'UserID    uint   `form:"userId" json:"userId"`'),
     ["G24"])

# N13 推荐元信息注入删掉 UserID
case("N13", "injectRecommendMeta 删掉 rec.UserID 注入",
     lambda: replace_in_file(F_TOOLS_WRAPPER,
                             "rec.UserID = meta.UserID", "_ = meta.UserID"),
     ["G26"])

# N14 SaveCustomStrategy 删掉 UserID 注入
case("N14", "SaveCustomStrategy 删掉 UserID 注入",
     lambda: replace_in_file(F_TOOLS_WRAPPER,
                             "UserID: agentUserID(ctx),", "// UserID 未注入"),
     ["G27"])

# N15 跨 owner 收敛去掉内容相等判据
case("N15", "跨 owner 收敛去掉 aiConfigContentEqual 判据",
     lambda: replace_in_func(F_MIGRATION, "collapseCrossOwnerAICopies",
                             "if !aiConfigContentEqual(c, s) {", "if false {"),
     ["G32"])

# N16 跨 owner 收敛调换「重写引用」与「删行」顺序
def _n16():
    s = read(F_MIGRATION)
    rw = "\t\trewritten += rewriteAIConfigReferences(c.ID, keeper.ID)\n"
    dl = '\t\tres := db.Dao.Unscoped().Where("id = ? AND user_id = ?", c.ID, c.UserID).Delete(&AIConfig{})\n'
    if rw not in s or dl not in s:
        raise AssertionError("N16 锚点未找到")
    s = s.replace(rw + dl, dl + rw, 1)
    write(F_MIGRATION, s)


case("N16", "跨 owner 收敛调换重写与删行顺序", _n16, ["G33"])

# N17 把 chat_memory 加进 NULL 归一清单
case("N17", "chat_memory 被加进 NULL 归一清单",
     lambda: replace_in_file(F_MIGRATION,
                             '"ai_config",          // data.AIConfig',
                             '"chat_memory",\n\t"ai_config",          // data.AIConfig'),
     ["G35"])

# N18 模板名改回全表映射（名称泄露）
case("N18", "TemplateBacktestDetail 改回全表映射取模板名",
     lambda: replace_in_file(F_TEMPLATE_BT,
                             "TemplateName: promptTemplateNameForUser(a.userID, templateId),",
                             "TemplateName: promptTemplateNameMap()[templateId],"),
     ["G38"])

# ---------------------------------------------------------------- 执行

# 全部可能被破坏的文件。**每个用例开始前对它们逐一快照，用例结束后逐一还原**。
#
# 023 自审教训：首版用 `changed_files` 集合做快照，但该集合只在 backup() 里添加，
# 而 backup() 从未被调用 → snapshot 恒为空 → **破坏从不还原、逐例累积**，
# 表现为后续用例的失败集里混着前面用例的断言（实测 N4 期望 G05 变红，
# 实际失败集却是 ['G01']）。验证脚本自身必须被审查。
ALL_FILES = [F_PROMPT_API, F_SYSPROMPT_CACHE, F_AGENT_API, F_TEMPLATE_BT,
             F_RECOMMEND_BT, F_RESP_API, F_MODELS, F_TOOLS_WRAPPER, F_MIGRATION]

passed = 0
for cid, desc, breaker, expect in CASES:
    snapshot = {}
    for p in ALL_FILES:
        snapshot[p] = read(p)
    try:
        breaker()
        # ⚠️ 兜底校验：破坏必须真的改变了源文件。
        # 空破坏（锚点不连续导致 replace 替换 0 次）会让守卫保持全绿，
        # 表现出来是"断言有效"，实则是**从未被检验过** → 假 PASS 的温床。
        changed = [p for p in ALL_FILES if read(p) != snapshot[p]]
        if not changed:
            print("[FAIL] %s %s → 破坏是**空操作**（源文件无任何变化）" % (cid, desc))
            continue
        failed = run_guard()
        hit = [g for g in expect if g in failed]
        # 判定口径：期望断言必须**全部**变红。任一命中即通过会掩盖弱断言
        # （例：N7 期望 G10+G11，若只中 G10 说明 G11 是假 PASS）。
        if len(hit) == len(expect):
            print("[PASS] %s %s → 守卫真实 FAIL：%s" % (cid, desc, ",".join(hit)))
            passed += 1
        else:
            print("[FAIL] %s %s → 守卫**未**变红（期望 %s 全中，实际失败集：%s）"
                  % (cid, desc, ",".join(expect), sorted(failed) or "无"))
    except AssertionError as e:
        print("[FAIL] %s %s → 破坏失败：%s" % (cid, desc, e))
    finally:
        # 还原本用例开始时的快照（无论成败都必须还原）
        for p, content in snapshot.items():
            write(p, content)

# 还原后必须全绿
final_failed = run_guard()
if final_failed:
    print("")
    print("还原后守卫仍失败：%s" % sorted(final_failed))
    sys.exit(1)

print("")
print("负向验证：%d/%d 通过（还原后守卫全绿）" % (passed, len(CASES)))
sys.exit(0 if passed == len(CASES) else 1)
