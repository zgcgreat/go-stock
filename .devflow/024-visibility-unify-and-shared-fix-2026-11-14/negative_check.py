#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""024 批次负向验证：人为破坏源码，确认守卫**真实 FAIL**。

继承 023 的全部教训：
  L-37 空破坏 → 每个破坏动作都校验「源文件确实变了」；
  L-38 锚点唯一 → 判「末尾语义」的锚点锚定到唯一形式；
  L-39 期望全集 → 期望的守卫断言必须**全部**变红；
  L-41 同函数内多处相同子串 → 破坏点选在**具体某处**（带上下文）。

024 新增教训（本次实践得出）：
  L-42 「提取失败 → 空串 → 断言恒真」= 假 PASS 的另一条路径。
        Agent 工具是**匿名函数注册**，工具名是字符串字面量而非函数名，
        用 `body(src, "工具名")` 提取必然得到空串；而「空串不含某模式」恒真。
        → 守卫改用 region() 按字符串锚点定位，并加 G00 提取非空自检。

铁律 4「审查守卫自己也要被审查」：本文件就是守卫的有效性证明。
"""
import io
import re
import subprocess
import sys

ROOT = "E:/LLM/go-stock"
GUARD = ROOT + "/.devflow/024-visibility-unify-and-shared-fix-2026-11-14/guard.py"

F_PROMPT_API = ROOT + "/backend/data/prompt_template_api.go"
F_PROMPT_HANDLER = ROOT + "/internal/handlers/prompt_handler.go"
F_CRON_GUARD = ROOT + "/backend/agent/cron_task_guard.go"
F_BT_API = ROOT + "/backend/agent/prompt_backtest_api.go"
F_BT_ENGINE = ROOT + "/backend/agent/prompt_backtest_engine.go"
F_CUSTOM_API = ROOT + "/backend/data/custom_strategy_api.go"
F_CUSTOM_MIG = ROOT + "/backend/data/custom_strategy_migration.go"
F_WEB_HANDLER = ROOT + "/internal/handlers/web_handler.go"
F_TOOLS_WRAPPER = ROOT + "/backend/agent/tools/data_tools_wrapper.go"
F_OLD_TOOL = ROOT + "/backend/data/tool_custom_strategy.go"
F_TEMPLATE_BT = ROOT + "/backend/agent/template_backtest.go"
F_RECOMMEND_BT = ROOT + "/backend/agent/recommend_backtest.go"
F_SIGNAL_API = ROOT + "/backend/data/signal_record_api.go"
F_WEB_MIG = ROOT + "/internal/migrations/web_migrations.go"

# 换行符处理：仓库内 CRLF / LF 混合（core.autocrlf=true，提交时归一化）。
# read 统一归一为 LF 以便多行锚点匹配；write 按该文件**原始**物理格式写回。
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
    return set(re.findall(r"\[FAIL\] (G\d+)", p.stdout))


def replace_in_file(path, old, new, count=-1):
    s = read(path)
    if old not in s:
        raise AssertionError("破坏锚点未找到：%s" % old[:70])
    s2 = s.replace(old, new) if count < 0 else s.replace(old, new, count)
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
    write(path, s[:m.start()] + block2 + s[end:])


# ---------------------------------------------------------------- 用例定义
CASES = []


def case(cid, desc, breaker, expect):
    CASES.append((cid, desc, breaker, expect))


# ---------------- F1 可见性谓词

# N1 谓词去掉 user_id=0 分支（平台预置不可见）
# 注：锚点里的参数形态随 bug 修复而变（首版多传一个 userID → 运行时 is_public=7，
#     已被 Go 单元测试抓出并修正为 2 参数）—— 负向脚本必须跟着代码演进，否则锚点失效。
case("N1", "可见性谓词去掉 user_id=0 分支",
     lambda: replace_in_func(F_PROMPT_API, "ApplyPromptTemplateVisibility",
                             'return q.Where("(user_id = ? OR user_id = 0 OR is_public = ?)", userID, true)',
                             'return q.Where("(user_id = ? OR is_public = ?)", userID, true)'),
     ["G01"])

# N36 谓词占位符与参数数量错位（G45 专属）
case("N36", "可见性谓词占位符与参数数量错位",
     lambda: replace_in_func(F_PROMPT_API, "ApplyPromptTemplateVisibility",
                             'return q.Where("(user_id = ? OR user_id = 0 OR is_public = ?)", userID, true)',
                             'return q.Where("(user_id = ? OR user_id = 0 OR is_public = ?)", userID, userID, true)'),
     ["G45"])

# N2 桌面端不再不过滤
case("N2", "统一谓词在桌面端也加条件",
     lambda: replace_in_func(F_PROMPT_API, "ApplyPromptTemplateVisibility",
                             "if userID == 0 {\n\t\treturn q\n\t}",
                             "if userID == 0 {\n\t\treturn q.Where(\"1 = 0\")\n\t}"),
     ["G02"])

# N3 列表改回裸写法
case("N3", "Web 列表改回裸 user_id OR is_public 写法",
     lambda: replace_in_file(F_PROMPT_HANDLER,
                             "query = data.ApplyPromptTemplateVisibility(query, userID)",
                             'query = query.Where("user_id = ? OR is_public = ?", userID, true)'),
     ["G03", "G04"])

# N4 data 层某个分支改回 ApplyUserFilter
case("N4", "data.GetPromptTemplates 某分支改回 ApplyUserFilter",
     lambda: replace_in_file(F_PROMPT_API,
                             'ApplyPromptTemplateVisibility(db.Dao.Model(&models.PromptTemplate{}), uid).Where("name LIKE ? and type=?", "%"+name+"%", promptType).Find(&result)',
                             'ApplyUserFilter(db.Dao.Model(&models.PromptTemplate{}), uid).Where("name LIKE ? and type=?", "%"+name+"%", promptType).Find(&result)'),
     ["G05"])

# N5 分页查询改回 ApplyUserFilter
case("N5", "data.GetPromptTemplateList 改回 ApplyUserFilter",
     lambda: replace_in_file(F_PROMPT_API,
                             "q = ApplyPromptTemplateVisibility(q, query.UserID)",
                             "q = ApplyUserFilter(q, query.UserID)"),
     ["G06"])

# N6 cron 守卫改回自带三元判断
case("N6", "cron 守卫改回自带三元判断",
     lambda: replace_in_file(F_CRON_GUARD,
                             "if data.PromptTemplateVisibleTo(template, userID) {",
                             "if template.UserID == userID || template.UserID == 0 || template.IsPublic {"),
     ["G07", "G08"])

# N7 逐条判定助手漏掉 is_public
case("N7", "PromptTemplateVisibleTo 漏掉 is_public 分支",
     lambda: replace_in_func(F_PROMPT_API, "PromptTemplateVisibleTo",
                             "return t.UserID == userID || t.UserID == 0 || t.IsPublic",
                             "return t.UserID == userID || t.UserID == 0"),
     ["G09"])

# N8 Resolve 失去桌面端不过滤分支
case("N8", "Resolve 去掉桌面端不过滤分支",
     lambda: replace_in_file(F_PROMPT_API,
                             "if userID == 0 {\n\t\tvar desktop models.PromptTemplate",
                             "if userID == 987654321 {\n\t\tvar desktop models.PromptTemplate"),
     ["G10"])

# N9 Resolve 私有/平台预置顺序对调（按整块文本抓取再交换）
# ⚠️ 注意：negative_check 的 read() **不剥注释**，故锚点里可以带注释行；
#    guard 侧是剥注释后判定的，注释错位不影响判定。
def _n9():
    s = read(F_PROMPT_API)
    priv = '''	// 1) 私有优先
	if userID > 0 {
		var own models.PromptTemplate
		if err := db.Dao.Where("id = ? AND user_id = ?", templateID, userID).First(&own).Error; err == nil {
			return &own, true
		}
	}
'''
    zero = '''	// 2) 平台预置模板回落（实例级共享）
	var shared models.PromptTemplate
	if err := db.Dao.Where("id = ? AND user_id = ?", templateID, 0).First(&shared).Error; err == nil {
		return &shared, true
	}
'''
    if priv not in s or zero not in s:
        raise AssertionError("N9 锚点未找到")
    s2 = s.replace(priv, "@@P@@", 1).replace(zero, "@@Z@@", 1)
    s2 = s2.replace("@@P@@", zero, 1).replace("@@Z@@", priv, 1)
    if s2 == s:
        raise AssertionError("N9 交换未生效")
    write(F_PROMPT_API, s2)


case("N9", "Resolve 私有/平台预置顺序对调", _n9, ["G11"])

# N10 Resolve 末尾改为放行空模板（锚定唯一形式）
case("N10", "Resolve 末尾改为放行空模板",
     lambda: replace_in_file(F_PROMPT_API,
                             'if err := db.Dao.Where("id = ? AND is_public = ?", templateID, true).First(&published).Error; err == nil {\n\t\treturn &published, true\n\t}\n\treturn nil, false\n}',
                             'if err := db.Dao.Where("id = ? AND is_public = ?", templateID, true).First(&published).Error; err == nil {\n\t\treturn &published, true\n\t}\n\treturn &models.PromptTemplate{}, true\n}'),
     ["G12"])

# ---------------- F2 回测引用

# N11 解析函数改回按 ID 直取
case("N11", "回测模板解析改回按 ID 直取",
     lambda: replace_in_func(F_BT_API, "resolveBacktestTemplates",
                             "t, ok := data.ResolvePromptTemplateForUser(userID, id)",
                             "t, ok := data.NewPromptTemplateApi().GetPromptTemplateByIDWithVersion(id)"),
     ["G13"])

# N12 解析不到时静默跳过
case("N12", "回测模板解析不到时静默跳过",
     lambda: replace_in_func(F_BT_API, "resolveBacktestTemplates",
                             'if !ok {\n\t\t\treturn nil, fmt.Errorf("提示词模板不存在或无权访问：%d", id)\n\t\t}',
                             "if !ok {\n\t\t\tcontinue\n\t\t}"),
     ["G14"])

# N13 创建侧加回裸 id IN 全表读
case("N13", "回测创建侧加回裸 id IN 全表读",
     lambda: replace_in_file(F_BT_API,
                             "tmpls, err := resolveBacktestTemplates(a.userID, ids)",
                             "tmpls, err := resolveBacktestTemplates(a.userID, ids)\n\tvar cntX int64\n\tdb.Dao.Model(&models.PromptTemplate{}).Where(\"id IN ?\", ids).Count(&cntX)"),
     ["G15", "G19"])

# N14 创建侧不按归属解析
case("N14", "回测创建侧不按归属解析（传 0）",
     lambda: replace_in_file(F_BT_API,
                             "resolveBacktestTemplates(a.userID, ids)",
                             "resolveBacktestTemplates(0, ids)"),
     ["G16"])

# N15 引擎侧不按归属解析
case("N15", "回测引擎侧不按归属解析（传 0）",
     lambda: replace_in_file(F_BT_ENGINE,
                             "resolveBacktestTemplates(task.UserID, tmplIds)",
                             "resolveBacktestTemplates(0, tmplIds)"),
     ["G17"])

# N16 引擎侧解析失败不标记失败
case("N16", "回测引擎侧解析失败不标记任务失败",
     lambda: replace_in_file(F_BT_ENGINE,
                             'return finishTaskFailed(&task, start, "提示词模板校验失败："+err.Error())',
                             '_ = err'),
     ["G18"])

# ---------------- F3 custom_strategies

# N17 落库改回调用方 UserID
case("N17", "SaveCustomStrategy 落库改回调用方 UserID",
     lambda: replace_in_func(F_CUSTOM_API, "SaveCustomStrategy",
                             "UserID:      owner,",
                             "UserID:      strategy.UserID,"),
     ["G21", "G22"])

# N18 去掉写路径幂等查重
case("N18", "SaveCustomStrategy 去掉写路径幂等查重",
     lambda: replace_in_func(F_CUSTOM_API, "SaveCustomStrategy",
                             'Where("user_id = ? AND name = ?", owner, strategy.Name).',
                             'Where("user_id = ? AND name = ?", owner, strategy.Name+"__never_match__").'),
     ["G23"])

# N19 删除不校验归属
case("N19", "DeleteCustomStrategy 不校验归属",
     lambda: replace_in_func(F_CUSTOM_API, "DeleteCustomStrategy",
                             'if strategy.UserID != CustomStrategySharedOwner {\n\t\treturn "无权删除该策略"\n\t}',
                             ""),
     ["G24"])

# N20 Web handler 改回注入登录用户（恢复 014 批次 T09 的原写法）
case("N20", "Web handler 改回注入登录用户归属",
     lambda: replace_in_file(F_WEB_HANDLER,
                             "strategy.UserID = data.CustomStrategySharedOwner",
                             "userID, _ := middleware.GetUserIDFromContext(c)\n\tstrategy.UserID = userID"),
     ["G25", "G26"])

# N21 Agent 新工具改回注入 agentUserID
case("N21", "Agent 新工具改回注入 agentUserID(ctx)",
     lambda: replace_in_file(F_TOOLS_WRAPPER,
                             "UserID: data.CustomStrategySharedOwner,",
                             "UserID: agentUserID(ctx),"),
     ["G27", "G28"])

# N22 Agent 旧工具不再对齐共享归属
case("N22", "Agent 旧工具与新工具行为分裂（不写归属）",
     lambda: replace_in_file(F_OLD_TOOL,
                             "UserID: CustomStrategySharedOwner,",
                             ""),
     ["G29"])

# N23 迁移只在桌面侧调用
case("N23", "迁移未在 Web 侧挂载",
     lambda: replace_in_file(F_WEB_MIG,
                             "data.MigrateSharedCustomStrategyData()",
                             ""),
     ["G31"])

# N24 迁移不改归属
case("N24", "迁移不改归属（私有行不归并）",
     lambda: replace_in_func(F_CUSTOM_MIG, "MigrateSharedCustomStrategyData",
                             'Where("user_id > ?", 0).',
                             'Where("user_id > ?", 999999).'),
     ["G32"])

# N25 合并判据放宽（只按名称去重）
case("N25", "迁移的合并判据放宽为只按名称",
     lambda: replace_in_file(F_CUSTOM_MIG,
                             "dupKey{r.Name, r.Query, r.Description, r.SortOrder}",
                             'dupKey{r.Name, "", "", 0}'),
     ["G33"])

# ---------------- F4 反查用户维度

# N26 缓存失去用户维度
case("N26", "模板列表缓存失去 userID 维度",
     lambda: replace_in_file(F_TEMPLATE_BT,
                             "func loadPromptTemplatesCached(userID uint) []models.PromptTemplate {",
                             "func loadPromptTemplatesCached() []models.PromptTemplate {"),
     ["G34"])

# N27 缓存加载不走可见性谓词
case("N27", "模板列表缓存加载不走可见性谓词",
     lambda: replace_in_file(F_TEMPLATE_BT,
                             "q := data.ApplyPromptTemplateVisibility(db.Dao.Model(&models.PromptTemplate{}), userID)",
                             "q := db.Dao.Model(&models.PromptTemplate{})"),
     ["G36"])

# N28 反查不限定可见集合
case("N28", "matchPromptTemplateID 不限定可见集合",
     lambda: replace_in_func(F_TEMPLATE_BT, "matchPromptTemplateID",
                             "for _, t := range loadPromptTemplatesCached(userID) {",
                             "for _, t := range loadPromptTemplatesCached(0) {"),
     ["G37"])

# N29 名称映射不限定可见集合
case("N29", "promptTemplateNameMap 不限定可见集合",
     lambda: replace_in_func(F_TEMPLATE_BT, "promptTemplateNameMap",
                             "for _, t := range loadPromptTemplatesCached(userID) {",
                             "for _, t := range loadPromptTemplatesCached(0) {"),
     ["G38"])

# N30 统计聚合不传递 userID
case("N30", "computeTemplateStats 不传递 userID",
     lambda: replace_in_file(F_TEMPLATE_BT,
                             "nameMap := promptTemplateNameMap(userID)",
                             "nameMap := promptTemplateNameMap(0)"),
     ["G39"])

# N31 出现无 userID 的调用
case("N31", "出现无 userID 的名称映射调用",
     lambda: replace_in_file(F_TEMPLATE_BT,
                             "nameMap := promptTemplateNameMap(userID)",
                             "nameMap := promptTemplateNameMap()"),
     ["G39", "G40"])

# N32 回测任务详情的名称映射不限可见范围
case("N32", "回测任务详情名称映射不限可见范围",
     lambda: replace_in_file(F_BT_API,
                             "promptTemplateNameMap(a.userID)",
                             "promptTemplateNameMap(0)"),
     ["G41"])

# ---------------- F5 过滤收敛

# N33 恢复 applySignalUserFilter 重复实现
case("N33", "恢复 applySignalUserFilter 重复实现",
     lambda: replace_in_file(F_SIGNAL_API,
                             "// 024 批次 F5：删除本文件私有的 applySignalUserFilter，统一改用 user_filter.go 的",
                             "func applySignalUserFilter(q *gorm.DB, userID uint) *gorm.DB {\n\tif userID > 0 {\n\t\treturn q.Where(\"user_id = ?\", userID)\n\t}\n\treturn q\n}\n\n// 024 批次 F5：删除本文件私有的 applySignalUserFilter，统一改用 user_filter.go 的"),
     ["G42"])

# N34 signal_record 少一处统一过滤
case("N34", "signal_record 有一处未走统一过滤助手",
     lambda: replace_in_file(F_SIGNAL_API,
                             "query = ApplyUserFilter(query, userID)",
                             "query = query"),
     ["G43"])

# N35 谓词函数改名 → 提取自检必须报空
case("N35", "可见性谓词函数被改名（守卫提取自检必须捕获）",
     lambda: replace_in_file(F_PROMPT_API,
                             "func ApplyPromptTemplateVisibility(q *gorm.DB, userID uint) *gorm.DB {",
                             "func ApplyPromptTemplateVisibilityRenamed(q *gorm.DB, userID uint) *gorm.DB {"),
     ["G00"])

# ---------------------------------------------------------------- 执行

# 全部可能被破坏的文件。**每个用例开始前逐一快照，结束后逐一还原**。
# 023 自审教训：首版用 changed_files 集合做快照而 backup() 从未被调用 →
# snapshot 恒为空 → 破坏从不还原、逐例累积。验证脚本自身必须被审查。
ALL_FILES = [F_PROMPT_API, F_PROMPT_HANDLER, F_CRON_GUARD, F_BT_API,
             F_BT_ENGINE, F_CUSTOM_API, F_CUSTOM_MIG, F_WEB_HANDLER,
             F_TOOLS_WRAPPER, F_OLD_TOOL, F_TEMPLATE_BT, F_RECOMMEND_BT,
             F_SIGNAL_API, F_WEB_MIG]

passed = 0
for cid, desc, breaker, expect in CASES:
    snapshot = {}
    for p in ALL_FILES:
        snapshot[p] = read(p)
    try:
        breaker()
        # 兜底：破坏必须真的改变了源文件（空破坏 → 守卫保持全绿 → 假 PASS 温床）
        changed = [p for p in ALL_FILES if read(p) != snapshot[p]]
        if not changed:
            print("[FAIL] %s %s → 破坏是**空操作**（源文件无任何变化）" % (cid, desc))
            continue
        failed = run_guard()
        hit = [g for g in expect if g in failed]
        # 期望断言必须**全部**变红
        if len(hit) == len(expect):
            print("[PASS] %s %s → 守卫真实 FAIL：%s" % (cid, desc, ",".join(hit)))
            passed += 1
        else:
            print("[FAIL] %s %s → 守卫**未**变红（期望 %s 全中，实际失败集：%s）"
                  % (cid, desc, ",".join(expect), sorted(failed) or "无"))
    except AssertionError as e:
        print("[FAIL] %s %s → 破坏失败：%s" % (cid, desc, e))
    finally:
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
