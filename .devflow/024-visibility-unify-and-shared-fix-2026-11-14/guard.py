#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""024 批次静态守卫：可见性口径统一 + 共享型数据定性纠正。

继承 023 的教训（L-35 ~ L-41），本脚本在框架层做了三处加固：

  L-35 「函数体含签名行」→ 提供 body_nosig()，顺序断言**只允许**用分支内部的
        语义锚点定位，绝不拿形参名/函数名当位置锚点；
  L-36 「同一函数内多处相同子串」→ 凡是出现多次的断言，同时要求
        出现次数 >= N，且按语义分段定位；
  L-38 「rfind 命中函数开头」→ 判「某语句在某锚点之后」一律用 find(sub, start)，
        不用 rfind；
  L-37 「空破坏」→ 本文件每条断言都必须在 negative_check.py 里有对应的破坏用例，
        否则视为无效断言。

每条断言都必须能被 negative_check.py 的人为破坏击中。
"""
import io
import re
import sys

ROOT = "E:/LLM/go-stock"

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
F_USER_FILTER = ROOT + "/backend/data/user_filter.go"
F_MAIN = ROOT + "/main.go"
F_WEB_MIG = ROOT + "/internal/migrations/web_migrations.go"

results = []

# 提取物登记表：记录每次 body()/region() 的结果，供 G00 自检。
# 024 教训：提取失败 → 空串 → 「空串不含某模式」恒真 → **假 PASS**。
# G00 要求所有关键提取非空，否则整份守卫的结论都不可信。
EXTRACTED = []


def _record(label, snippet):
    EXTRACTED.append((label, snippet))
    return snippet


def read(path):
    with io.open(path, "r", encoding="utf-8") as f:
        return f.read()


def strip_go_comments(src):
    """剥离 Go 行注释与块注释。

    启发式：行注释只截断**前面不是冒号**的 "//" —— 这样 URL（https://）不会被误截。
    块注释按 /* */ 配对剔除。
    """
    src = re.sub(r"/\*.*?\*/", lambda m: "\n" * m.group(0).count("\n"), src, flags=re.S)
    out = []
    for line in src.split("\n"):
        idx = -1
        i = 0
        while True:
            j = line.find("//", i)
            if j < 0:
                break
            if j > 0 and line[j - 1] == ":":
                i = j + 2
                continue
            idx = j
            break
        out.append(line if idx < 0 else line[:idx])
    return "\n".join(out)


def body(src, name):
    """提取指定函数的函数体（从 func 声明到下一个顶层 func 或 EOF）。"""
    m = re.search(r"^func\s+[^\n]*\b" + re.escape(name) + r"\s*\(", src, re.M)
    if not m:
        return _record("body:" + name, "")
    start = m.start()
    nxt = re.search(r"^func\s", src[m.end():], re.M)
    end = m.end() + nxt.start() if nxt else len(src)
    return _record("body:" + name, src[start:end])


def region(src, anchor, terminator="\n\ttools = append("):
    """按**字符串锚点**提取代码区域。

    024 教训：Agent 工具是通过 `NewDataToolWrapperWithCtx("工具名", ...)` 注册的
    **匿名函数**，工具名是字符串字面量而非函数名 → body() 提取必然为空串，
    而「空串不含某模式」的断言恒真 → 假 PASS。
    故对这类位置改用字符串锚点定位。
    """
    i = src.find(anchor)
    if i < 0:
        return _record("region:" + anchor, "")
    j = src.find(terminator, i)
    snippet = src[i:j] if j > 0 else src[i:]
    return _record("region:" + anchor, snippet)


def body_nosig(src, name):
    """提取函数体并**去掉首行（func 声明行）**。

    L-35：函数体含签名行时，用形参名（如 userID）定位顺序会**恒真** ——
    签名里的形参位置最靠前，无论分支怎么对调断言都成立。
    顺序断言必须用 body_nosig + 语义锚点。
    """
    b = body(src, name)
    if not b:
        return ""
    lines = b.split("\n")
    # 去掉 func 声明行（可能跨多行签名，取到第一个以 { 结尾的行为止）
    idx = 0
    for i, ln in enumerate(lines):
        idx = i
        if ln.rstrip().endswith("{"):
            break
    return "\n".join(lines[idx + 1:])


def check(gid, desc, ok, detail=""):
    results.append((gid, desc, bool(ok), detail))


def load(path):
    return strip_go_comments(read(path))


# ---------------------------------------------------------------- F1 可见性谓词

src_api = load(F_PROMPT_API)
src_handler = load(F_PROMPT_HANDLER)
src_guard = load(F_CRON_GUARD)

# G01 唯一谓词存在，且谓词含三个分支
vis = body(src_api, "ApplyPromptTemplateVisibility")
check("G01", "ApplyPromptTemplateVisibility 存在且含 私有/user_id=0/is_public 三分支",
      "user_id = ? OR user_id = 0 OR is_public = ?" in vis,
      "谓词缺失：%r" % vis[:200])

# G02 桌面端不过滤（userID == 0 → 裸返回 q，不加任何 Where）
# ⚠️ 弱断言教训：不能用 `"return q" in vis` —— `return q.Where(...)` 同样含该子串，
# 破坏后断言仍成立 → 假 PASS。必须要求 return q 之后**直接换行**（无链式调用）。
check("G02", "ApplyPromptTemplateVisibility 在 userID==0 时不过滤（桌面端语义）",
      re.search(r"if\s+userID\s*==\s*0\s*\{\s*\n\s*return q\s*\n", vis) is not None,
      "缺少桌面端裸返回 q 的分支")

# G03 列表 handler 走统一谓词，且**不再**有裸的三分支写法
f_list = body(src_handler, "GetPromptTemplates")
check("G03", "handlers.GetPromptTemplates 使用统一谓词",
      "data.ApplyPromptTemplateVisibility" in f_list,
      "列表未走统一谓词")
check("G04", "handlers.GetPromptTemplates 不再出现裸的 user_id OR is_public 写法",
      "user_id = ? OR is_public = ?" not in f_list,
      "列表仍残留裸写法")

# G05 data 层 GetPromptTemplates 的 4 处分支全部用统一谓词
f_get = body(src_api, "GetPromptTemplates")
check("G05", "data.GetPromptTemplates 的 4 个查询分支全部用统一谓词",
      f_get.count("ApplyPromptTemplateVisibility(") >= 4
      and "ApplyUserFilter(db.Dao.Model(&models.PromptTemplate{})" not in f_get,
      "统一谓词出现 %d 次 / 旧写法 %d 次"
      % (f_get.count("ApplyPromptTemplateVisibility("),
         f_get.count("ApplyUserFilter(db.Dao.Model(&models.PromptTemplate{})")))

# G06 data 层分页查询走统一谓词
f_page = body(src_api, "GetPromptTemplateList")
check("G06", "data.GetPromptTemplateList 使用统一谓词",
      "ApplyPromptTemplateVisibility(q, query.UserID)" in f_page,
      "分页查询未走统一谓词")

# G07 cron 守卫改用逐条判定助手，不再自带三元判断
f_guard = body(src_guard, "checkPromptTemplateOwnership")
check("G07", "cron 守卫使用 data.PromptTemplateVisibleTo",
      "data.PromptTemplateVisibleTo(template, userID)" in f_guard,
      "守卫未改用统一判定")
check("G08", "cron 守卫不再自带 UserID==userID||UserID==0||IsPublic 三元判断",
      "template.UserID == userID || template.UserID == 0 || template.IsPublic" not in f_guard,
      "守卫仍残留三元判断")

# G09 逐条判定助手与谓词同语义
vis_to = body(src_api, "PromptTemplateVisibleTo")
check("G09", "PromptTemplateVisibleTo 与谓词同语义（含桌面端恒可见）",
      "if userID == 0 {" in vis_to
      and "t.UserID == userID" in vis_to
      and "t.UserID == 0" in vis_to
      and "t.IsPublic" in vis_to,
      "判定助手语义不全：%r" % vis_to[:200])

# G10 Resolve 必须有桌面端不过滤分支（023 引入的桌面端回归的修复点）
f_res = body_nosig(src_api, "ResolvePromptTemplateForUser")
check("G10", "Resolve 在 userID==0 时按 ID 直取（桌面端不过滤）",
      "if userID == 0 {" in f_res and 'Where("id = ?", templateID)' in f_res,
      "缺少桌面端直取分支")

# G11 Resolve 三级顺序：用**分支内部的语义锚点**定位（L-35 的关键修正）
i_priv = f_res.find('Where("id = ? AND user_id = ?", templateID, userID)')
i_zero = f_res.find('Where("id = ? AND user_id = ?", templateID, 0)')
i_pub = f_res.find('Where("id = ? AND is_public = ?", templateID, true)')
check("G11", "Resolve 三级顺序为 私有 → 平台预置 → 公共（语义锚点定位）",
      -1 < i_priv < i_zero < i_pub,
      "锚点位置 %d/%d/%d" % (i_priv, i_zero, i_pub))

# G12 Resolve 末尾拒绝未命中的模板（用 find 带起点，不用 rfind —— L-38）
i_notfound = f_res.find("return nil, false", i_pub if i_pub > 0 else 0)
check("G12", "Resolve 在公共回落之后拒绝未命中的模板",
      i_pub > 0 and i_notfound > i_pub,
      "未在公共回落分支之后拒绝未命中的模板")

# ---------------------------------------------------------------- F2 回测引用

src_bt_api = load(F_BT_API)
src_bt_engine = load(F_BT_ENGINE)

# G13 共用解析函数存在，且走可见性解析
f_resolve_bt = body(src_bt_api, "resolveBacktestTemplates")
check("G13", "resolveBacktestTemplates 存在且走 ResolvePromptTemplateForUser",
      "data.ResolvePromptTemplateForUser(userID, id)" in f_resolve_bt,
      "解析函数未走可见性解析：%r" % f_resolve_bt[:200])

# G14 解析不到即拒绝（整体失败，不静默跳过）
check("G14", "resolveBacktestTemplates 对解析不到的 ID 整体拒绝",
      "return nil, fmt.Errorf" in f_resolve_bt,
      "解析失败未整体拒绝")

# G15 创建侧不再有全表 id IN 读
f_create = body(src_bt_api, "CreatePromptBacktestTask")
check("G15", "回测创建侧不再有裸 Where(\"id IN ?\") 全表读",
      'Where("id IN ?"' not in f_create,
      "创建侧仍有全表读")
check("G16", "回测创建侧改用 resolveBacktestTemplates(a.userID, ids)",
      "resolveBacktestTemplates(a.userID, ids)" in f_create,
      "创建侧未按归属解析")

# G17 引擎侧改用按归属解析，并对存量任务二次校验
f_run = body(src_bt_engine, "runPromptBacktestTask")
check("G17", "回测引擎侧改用 resolveBacktestTemplates(task.UserID, tmplIds)",
      "resolveBacktestTemplates(task.UserID, tmplIds)" in f_run,
      "引擎侧未按归属解析")
check("G18", "引擎侧解析失败 → 任务标记失败（不得继续使用他人模板内容）",
      "finishTaskFailed" in f_run and "resolveBacktestTemplates" in f_run
      and "提示词模板校验失败" in f_run,
      "引擎侧缺少失败分支")

# G19 全仓不得再有针对 prompt_templates 的裸 id IN 读
all_src = "\n".join([
    src_api, src_bt_api, src_bt_engine, src_guard,
    load(F_TEMPLATE_BT), load(F_RECOMMEND_BT),
])
bare_idin = []
for m in re.finditer(r"models\.PromptTemplate\{\}[^\n]*", all_src):
    if 'Where("id IN ?"' in m.group(0):
        bare_idin.append(m.group(0)[:90])
check("G19", "全仓无针对 prompt_templates 的裸 id IN 全表读",
      len(bare_idin) == 0,
      "仍有 %d 处：%s" % (len(bare_idin), bare_idin[:2]))

# ---------------------------------------------------------------- F3 custom_strategies

src_custom = load(F_CUSTOM_API)
src_custom_mig = load(F_CUSTOM_MIG)

# G20 共享归属常量存在且为 0
check("G20", "CustomStrategySharedOwner 常量存在且值为 0",
      "CustomStrategySharedOwner = 0" in src_custom,
      "共享归属常量缺失")

# G21 写路径落共享归属，**不**使用调用方传入的 UserID
f_save = body(src_custom, "SaveCustomStrategy")
check("G21", "SaveCustomStrategy 落库使用共享归属常量",
      "UserID:      owner" in f_save or "UserID: owner" in f_save,
      "落库未使用共享归属")
check("G22", "SaveCustomStrategy 不再落调用方传入的 UserID",
      "UserID:      strategy.UserID" not in f_save
      and "UserID: strategy.UserID" not in f_save,
      "仍在落调用方 UserID")

# G23 写路径幂等：按 (owner, name) 查重后走更新
check("G23", "SaveCustomStrategy 新建时按 (归属, 名称) 查重 → 更新而非新建副本",
      "Where(\"user_id = ? AND name = ?\", owner, strategy.Name)" in f_save
      and "updateCustomStrategyRow(existing.ID, strategy)" in f_save,
      "写路径不幂等")

# G24 删除校验归属（只允许删共享行）
f_del = body(src_custom, "DeleteCustomStrategy")
check("G24", "DeleteCustomStrategy 校验归属，只允许删除共享行",
      "strategy.UserID != CustomStrategySharedOwner" in f_del,
      "删除未校验归属")

# G25 Web handler 不再注入登录用户
f_wh = body(load(F_WEB_HANDLER), "SaveCustomStrategy")
check("G25", "Web handler 落库使用共享归属常量（不再注入登录用户）",
      "data.CustomStrategySharedOwner" in f_wh,
      "Web handler 仍注入用户归属")
# G26 Web handler 的归属赋值目标**必须**是共享归属常量
# ⚠️ 弱断言教训：只查 `"strategy.UserID = userID" not in f_wh` 会被
# `strategy.UserID = 999999` 这类逃逸绕过 → 假 PASS。
# 改为「抓取实际的赋值目标，要求它是共享常量」。
_m = re.search(r"strategy\.UserID\s*=\s*([^;\n]+)", f_wh)
check("G26", "Web handler 的归属赋值目标必须是共享归属常量",
      _m is not None and "CustomStrategySharedOwner" in _m.group(1),
      "实际赋值目标：%r" % (_m.group(1) if _m else None))

# G27 Agent 新工具使用共享归属常量，且不再有 agentUserID 注入
# 锚点：工具名是字符串字面量（匿名函数注册），必须用 region() 而非 body()
f_tool = region(load(F_TOOLS_WRAPPER), '"SaveCustomStrategy"')
check("G27", "Agent 新工具使用共享归属常量",
      "data.CustomStrategySharedOwner" in f_tool,
      "Agent 新工具未用共享归属（提取片段 %d 字符）" % len(f_tool))
check("G28", "Agent 新工具不再注入 agentUserID(ctx)",
      "UserID: agentUserID(ctx)" not in f_tool,
      "Agent 新工具仍注入 agentUserID")

# G29 旧工具与新工具统一
f_old = body(load(F_OLD_TOOL), "handleSaveCustomStrategy")
check("G29", "Agent 旧工具与新工具统一（都用共享归属常量）",
      "UserID: CustomStrategySharedOwner" in f_old,
      "旧工具未对齐")

# G30 存量迁移：存在 + 两侧入口都调用
check("G30", "存量迁移函数存在",
      "func MigrateSharedCustomStrategyData()" in src_custom_mig,
      "迁移函数缺失")
check("G31", "迁移在桌面 main.go 与 Web web_migrations.go 两侧都调用",
      "data.MigrateSharedCustomStrategyData()" in load(F_MAIN)
      and "data.MigrateSharedCustomStrategyData()" in load(F_WEB_MIG),
      "迁移未在两侧入口挂载")

# G32 迁移改归属 + 合并重复，且合并判据严格（内容逐字符相同）
f_mig = body(src_custom_mig, "MigrateSharedCustomStrategyData")
check("G32", "迁移把私有行改归属为共享（保留全部行，不删数据）",
      'Where("user_id > ?", 0)' in f_mig and "Update(\"user_id\"" in f_mig,
      "迁移未改归属")
check("G33", "迁移的合并判据为内容完全相同（name+query+description+sort_order）",
      "dupKey{" in f_mig and "r.Name, r.Query, r.Description, r.SortOrder" in f_mig,
      "合并判据不严格")

# ---------------------------------------------------------------- F4 反查用户维度

src_tbt = load(F_TEMPLATE_BT)
src_rbt = load(F_RECOMMEND_BT)

# G34 缓存按 userID 分桶
f_cache = body(src_tbt, "loadPromptTemplatesCached")
check("G34", "loadPromptTemplatesCached 带 userID 形参",
      "loadPromptTemplatesCached(userID uint)" in f_cache,
      "缓存未带 userID 形参")
check("G35", "提示词模板列表缓存按 userID 分桶（键含用户维度）",
      "entries map[uint]promptTemplateListCacheEntry" in src_tbt
      or "map[uint]promptTemplateListCacheEntry" in src_tbt,
      "缓存未按 userID 分桶")

# G36 缓存加载走可见性谓词
check("G36", "loadPromptTemplatesCached 走统一可见性谓词",
      "data.ApplyPromptTemplateVisibility" in f_cache,
      "缓存加载未走可见性谓词")

# G37 反查与名称映射都带 userID
f_match = body(src_tbt, "matchPromptTemplateID")
f_nmap = body(src_tbt, "promptTemplateNameMap")
check("G37", "matchPromptTemplateID 带 userID 形参且按可见集合反查",
      "matchPromptTemplateID(systemPrompt string, userID uint)" in f_match
      and "loadPromptTemplatesCached(userID)" in f_match,
      "反查未限定可见集合")
check("G38", "promptTemplateNameMap 带 userID 形参",
      "promptTemplateNameMap(userID uint)" in f_nmap
      and "loadPromptTemplatesCached(userID)" in f_nmap,
      "名称映射未限定可见集合")

# G39 统计聚合把 userID 传下去
f_stats = body(src_tbt, "computeTemplateStats")
check("G39", "computeTemplateStats 带 userID 且传给名称映射与反查",
      "computeTemplateStats(rows []models.AiRecommendBacktest, withCurve bool, userID uint)" in f_stats
      and "promptTemplateNameMap(userID)" in f_stats
      and "matchPromptTemplateID(r.SystemPrompt, userID)" in f_stats,
      "统计聚合未传递 userID")

# G40 调用点全部传了 userID（不得残留无参调用）
check("G40", "全仓无 loadPromptTemplatesCached()/matchPromptTemplateID(x)/promptTemplateNameMap() 的无参调用",
      not re.search(r"loadPromptTemplatesCached\(\s*\)", src_tbt)
      and not re.search(r"matchPromptTemplateID\([^,()]+\)", src_tbt + src_rbt)
      and not re.search(r"promptTemplateNameMap\(\s*\)", src_tbt + src_rbt),
      "仍有无 userID 的调用")

# G41 回测任务详情的名称映射也要按可见范围
f_task_detail = body(src_bt_api, "GetPromptBacktestTaskDetail")
check("G41", "回测任务详情的名称映射按可见范围取",
      "promptTemplateNameMap(a.userID)" in f_task_detail,
      "任务详情名称映射未限定可见范围")

# ---------------------------------------------------------------- F5 过滤收敛

src_signal = load(F_SIGNAL_API)
check("G42", "applySignalUserFilter 已删除",
      "func applySignalUserFilter(" not in src_signal,
      "重复实现仍存在")
check("G43", "signal_record 的 3 处过滤统一走 ApplyUserFilter",
      src_signal.count("ApplyUserFilter(") >= 3,
      "ApplyUserFilter 出现 %d 次" % src_signal.count("ApplyUserFilter("))

# ---------------------------------------------------------------- 桌面端不变

# G44 桌面端语义：谓词、Resolve、缓存三条路径在 userID==0 时都不加条件
check("G44", "桌面端语义：谓词 / Resolve / 缓存三条路径在 userID==0 时均不加条件",
      re.search(r"if\s+userID\s*==\s*0\s*\{\s*\n\s*return q\s*\n", vis) is not None
      and "if userID == 0 {" in f_res
      and 'Where("id = ?", templateID)' in f_res
      and "ApplyPromptTemplateVisibility(db.Dao.Model(&models.PromptTemplate{}), userID)" in f_cache,
      "桌面端语义未在三条路径上保持")

# ---------------------------------------------------------------- G00 提取自检

# G00 必须最先被读者看到：若提取环节失败，后面所有断言都可能是假 PASS。
empty_extracts = [label for label, snip in EXTRACTED if not snip.strip()]
check("G00", "所有代码片段提取成功（非空）—— 否则后续断言可能是假 PASS",
      len(empty_extracts) == 0,
      "提取为空：%s" % ",".join(empty_extracts))

# G45 谓词的占位符数量必须与参数数量**一一对应**
#
# 024 实测教训：首版谓词写了 2 个 ? 却传了 3 个参数（多传一个 userID），
# 运行时 SQL 变成 `is_public = 7` → 公开模板对所有用户都不可见。
# **守卫的文本断言查不出参数错位**（字符串模式完全正确），只有 Go 单元测试能抓到。
# 故本条断言专门校验「? 个数 == 参数个数」。
_m = re.search(r'return q\.Where\("([^"]*)",\s*([^)]*)\)', vis)
if _m:
    _n_ph = _m.group(1).count("?")
    _args = [a.strip() for a in _m.group(2).split(",") if a.strip()]
    _ok = (_n_ph == len(_args))
    _detail = "占位符 %d 个 / 参数 %d 个：%s" % (_n_ph, len(_args), _m.group(2).strip())
else:
    _ok = False
    _detail = "未找到谓词返回语句"
check("G45", "可见性谓词的占位符数量与参数数量一一对应",
      _ok, _detail)

# ---------------------------------------------------------------- 输出

def main():
    failed = []
    for gid, desc, ok, detail in results:
        print("[%s] %s %s%s" % ("PASS" if ok else "FAIL", gid, desc,
                                ("  ← " + detail) if (not ok and detail) else ""))
        if not ok:
            failed.append(gid)
    print("")
    print("守卫：%d/%d 通过" % (len(results) - len(failed), len(results)))
    if failed:
        print("失败项：%s" % ",".join(failed))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
