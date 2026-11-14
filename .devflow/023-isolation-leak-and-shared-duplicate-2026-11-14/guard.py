#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""023 批次静态守卫：隔离越权修复 + 共享副本收敛。

设计要点（继承 022 的教训）：
  L-30 断言必须**剥注释**后按语义结构判定，否则注释里的旧写法会造成假 PASS；
  L-31 顺序断言必须用完整调用模式，不能用裸子串（Delete 是 DeletedAt 的子串）；
  L-32 本机 Python 运行时与 os.path 有确定性互作 → 一律字符串拼路径。

每条断言都必须能被 negative_check.py 的人为破坏击中，否则视为无效断言。
"""
import io
import re
import sys

ROOT = "E:/LLM/go-stock"

F_DATA_SHARING = ROOT + "/backend/data/ai_config_sharing.go"
F_DATA_MIGRATION = ROOT + "/backend/data/ai_config_migration.go"
F_PROMPT_API = ROOT + "/backend/data/prompt_template_api.go"
F_RESP_API = ROOT + "/backend/data/ai_response_result_api.go"
F_ETF_TOOL = ROOT + "/backend/data/tool_search_etf_stock.go"
F_SYSPROMPT_CACHE = ROOT + "/backend/agent/sysprompt_cache.go"
F_AGENT_API = ROOT + "/backend/agent/agent_api.go"
F_CRON_API = ROOT + "/backend/agent/cron_task_api.go"
F_RECOMMEND_BT = ROOT + "/backend/agent/recommend_backtest.go"
F_TEMPLATE_BT = ROOT + "/backend/agent/template_backtest.go"
F_AUTO_SAVER = ROOT + "/backend/agent/auto_recommend_saver.go"
F_TOOLS_WRAPPER = ROOT + "/backend/agent/tools/data_tools_wrapper.go"
F_MODELS = ROOT + "/backend/models/models.go"

results = []


def read(path):
    with io.open(path, "r", encoding="utf-8") as f:
        return f.read()


def strip_go_comments(src):
    """剥离 Go 行注释与块注释。

    启发式：行注释只截断**前面不是冒号**的 "//" —— 这样 URL（https://）不会被误截。
    块注释按 /* */ 配对剔除。
    """
    # 先剔除块注释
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
        return ""
    start = m.start()
    nxt = re.search(r"^func\s", src[m.end():], re.M)
    end = m.end() + nxt.start() if nxt else len(src)
    return src[start:end]


def check(gid, desc, ok, detail=""):
    results.append((gid, desc, bool(ok), detail))


def load(path):
    return strip_go_comments(read(path))


# ---------------------------------------------------------------- 语义层 F3

src_prompt = load(F_PROMPT_API)
fn_resolve = body(src_prompt, "ResolvePromptTemplateForUser")
check("G01", "ResolvePromptTemplateForUser 存在且含「私有优先」分支",
      'Where("id = ? AND user_id = ?", templateID, userID)' in fn_resolve,
      "私有分支缺少 user_id 条件")
check("G02", "Resolve 含平台预置回落（user_id = 0）",
      'Where("id = ? AND user_id = ?", templateID, 0)' in fn_resolve,
      "缺少共享回落分支")
check("G03", "Resolve 含已发布公共模板回落（is_public）",
      'Where("id = ? AND is_public = ?", templateID, true)' in fn_resolve,
      "缺少 is_public 回落分支")
# 顺序：私有 → 共享 → 公开
#
# ⚠️ 023 自审教训（守卫假 PASS）：不能用 fn_resolve.find("userID") 定位私有分支 ——
# body() 提取的片段**包含函数签名行**，签名里的形参 userID 位置最靠前，
# 无论三个分支怎么对调，find("userID") 永远小于另外两个 → 顺序断言恒成立（假 PASS）。
# 必须用**分支内部的查询锚点**定位：私有分支 Where(...templateID, userID)。
i_priv = fn_resolve.find('Where("id = ? AND user_id = ?", templateID, userID)')
i_zero = fn_resolve.find('Where("id = ? AND user_id = ?", templateID, 0)')
i_pub = fn_resolve.find('Where("id = ? AND is_public = ?", templateID, true)')
check("G04", "Resolve 三级顺序为 私有优先 → 共享回落 → 公共回落",
      -1 < i_priv < i_zero < i_pub,
      "顺序应为 userID < userID=0 < is_public，实际 %d/%d/%d" % (i_priv, i_zero, i_pub))
# 末尾必须拒绝未命中的模板：return nil, false 必须出现在公共回落分支之后。
# 注意：不能断言函数体以 "return nil, false" 结尾 —— 函数体末尾是右花括号。
# ⚠️ 也不能用 rfind("return nil, false")：函数开头 db.Dao==nil 的守卫分支里
# 也有一处 return nil, false，会把"末尾拒绝"误判为"开头就拒绝"。
# 这里锚定**公共回落分支之后**的那一次拒绝。
i_notfound = fn_resolve.find("return nil, false", i_pub)
check("G05", "Resolve 末尾拒绝未命中的模板（不放行他人私有模板）",
      i_notfound > i_pub,
      "未在公共回落分支之后拒绝未命中的模板")

# ---------------------------------------------------------------- 缓存维度

src_cache = load(F_SYSPROMPT_CACHE)
check("G06", "提示词模板缓存键含 userID 维度（防缓存串味成越权）",
      re.search(r"type\s+promptTemplateCacheKey\s+struct\s*\{[^}]*userID", src_cache) is not None,
      "缓存键缺少 userID 字段")
check("G07", "缓存声明为 map[promptTemplateCacheKey]",
      "map[promptTemplateCacheKey]promptTemplateEntry" in src_cache,
      "缓存 map 的键类型仍是裸模板 ID")
fb_wrap = body(src_cache, "getCachedPromptTemplate")
check("G08", "getCachedPromptTemplate 带 userID 并透传给带版本变体",
      "userID uint" in fb_wrap and "getCachedPromptTemplateWithVersion(userID" in fb_wrap,
      "getCachedPromptTemplate 未透传 userID")
for fn in ("getCachedPromptTemplateWithVersion", "getCachedPromptTemplateWithTokens"):
    fb = body(src_cache, fn)
    check("G08", "%s 走 Resolve 口径且带 userID" % fn,
          "userID uint" in fb and "ResolvePromptTemplateForUser" in fb,
          "%s 未改走 Resolve" % fn)
fb_inv = body(src_cache, "InvalidatePromptTemplateCache")
check("G09", "缓存失效按 id 清空所有 userID 维度条目",
      "k.id == id" in fb_inv and "delete(promptTemplateCache, k)" in fb_inv,
      "失效未按 id 跨 userID 清理")

# ---------------------------------------------------------------- Agent 链路

src_agent = load(F_AGENT_API)
fb_hint = body(src_agent, "mcpPromptHint")
check("G10", "mcpPromptHint 带 userID 参数并透传",
      "userID uint" in fb_hint and "getCachedPromptTemplate(userID" in fb_hint,
      "mcpPromptHint 未透传 userID")
check("G11", "agent_api 调用点传 req.UserID",
      "mcpPromptHint(sysPromptOverride, sysPromptId, req.UserID)" in src_agent
      and "getCachedPromptTemplateWithVersion(req.UserID, *sysPromptId)" in src_agent,
      "调用点未传 req.UserID")

src_cron = load(F_CRON_API)
fb_cron = body(src_cron, "resolveCronPromptTemplate")
check("G12", "定时任务模板解析走 Resolve（与守卫口径一致）",
      "ResolvePromptTemplateForUser" in fb_cron,
      "resolveCronPromptTemplate 未走 Resolve")
check("G13", "定时任务不再用 GetUserPromptTemplateByID（口径分裂源）",
      "GetUserPromptTemplateByID" not in src_cron,
      "cron_task_api.go 仍调用 GetUserPromptTemplateByID")

# ---------------------------------------------------------------- 回测隔离

src_tbt = load(F_TEMPLATE_BT)
fb_rows = body(src_tbt, "loadBacktestRowsByTemplate")
check("G14", "loadBacktestRowsByTemplate 带 userID 形参",
      "userID uint" in fb_rows,
      "缺少 userID 形参")
check("G15", "loadBacktestRowsByTemplate 查询带 user_id 条件",
      'Where("user_id = ?", userID)' in fb_rows,
      "回测行查询缺少 user_id 条件")
check("G16", "回测模板解析按归属（不用他人私有模板做前缀反查）",
      "resolveTemplateContentForUser" in fb_rows,
      "仍按 id 直取模板内容")
for fn in ("ListBacktestByTemplate", "ListBacktestBySkill"):
    fb = body(src_tbt, fn)
    check("G17", "%s 查询带 user_id 条件" % fn,
          'Where("user_id = ?", a.userID)' in fb,
          "%s 缺少 user_id 条件" % fn)
fb_detail = body(src_tbt, "TemplateBacktestDetail")
check("G18", "TemplateBacktestDetail 用 a.userID 调包级函数",
      "loadBacktestRowsByTemplate(a.userID," in fb_detail,
      "未传 a.userID")

src_rbt = load(F_RECOMMEND_BT)
fb_stats = body(src_rbt, "BacktestStats")
check("G19", "BacktestStats 查询带 user_id 条件",
      'Where("user_id = ?", a.userID)' in fb_stats,
      "BacktestStats 缺少 user_id 条件")
fb_recomp = body(src_rbt, "recomputeCrossSectionAdj")
# 写侧必须与读侧同源：Update 之前必须出现 user_id 条件
i_q = fb_recomp.find('Where("user_id = ?", a.userID)')
i_upd = fb_recomp.find('Update("adj_return_pct"')
check("G20", "横截面 Update 补 user_id（写与读同源，防跨用户写）",
      -1 < i_q < i_upd and fb_recomp.count('Where("user_id = ?", a.userID)') >= 2,
      "Update 未带 user_id 条件")
fb_pending = body(src_rbt, "countPendingBacktest")
# ⚠️ 023 自审教训（守卫假 PASS）：该函数内有**两处**完全相同的
# Where("user_id = ?", a.userID)（已回测集合侧 + 推荐记录侧）。
# 只用 `in` 判定时，破坏其中任意一处另一处仍能命中 → 断言恒成立（假 PASS）。
# 必须：① 出现次数 ≥2；② 「推荐记录」查询段之后必须带 user_id。
i_rec_model = fb_pending.find("Model(&models.AiRecommendStocks{})")
i_rec_user = fb_pending.find('Where("user_id = ?", a.userID)', i_rec_model)
check("G21", "待回测计数带 user_id（与已回测集合同口径）",
      fb_pending.count('Where("user_id = ?", a.userID)') >= 2
      and -1 < i_rec_model < i_rec_user,
      "countPendingBacktest 的推荐记录查询缺少 user_id 条件")

# ---------------------------------------------------------------- Agent 工具

src_resp = load(F_RESP_API)
fb_resp = body(src_resp, "GetAIResponseResultList")
check("G22", "GetAIResponseResultList 用 ApplyUserFilter 隔离",
      "ApplyUserFilter" in fb_resp,
      "AI 响应列表未按用户过滤")
check("G23", "AI 响应列表筛选条件正确回写（q = q.Where）",
      fb_resp.count("q = q.Where(") >= 1 and "q.Where(\"chat_id LIKE" not in fb_resp.replace("q = q.Where(", ""),
      "仍存在未回写返回值的 q.Where/q.Or")

src_models = load(F_MODELS)
m = re.search(r"type\s+AIResponseResultQuery\s+struct\s*\{([^}]*)\}", src_models, re.S)
check("G24", "AIResponseResultQuery.UserID 存在且禁止客户端绑定",
      m is not None and re.search(r'UserID\s+uint\s+`json:"-"\s+form:"-"`', m.group(1)) is not None,
      "UserID 字段缺失或未用 json:\"-\" form:\"-\" 防伪造")

src_tools = load(F_TOOLS_WRAPPER)
for tool in ("AiRecommendStocks", "GetAIAnalysisHistory"):
    idx = src_tools.find('"%s"' % tool)
    blk = src_tools[idx:idx + 4000] if idx >= 0 else ""
    nxt = src_tools.find('NewDataToolWrapper', idx + 10) if idx >= 0 else -1
    blk = blk[:nxt] if nxt > 0 else blk
    check("G25", "%s 工具注入 agentUserID(ctx)" % tool,
          "agentUserID(ctx)" in blk,
          "%s 未注入归属用户" % tool)
fb_inject = body(src_tools, "injectRecommendMeta")
check("G26", "injectRecommendMeta 注入 rec.UserID",
      "rec.UserID = meta.UserID" in fb_inject,
      "推荐元信息注入缺少 UserID")
idx_sc = src_tools.find('"SaveCustomStrategy"')
blk_sc = src_tools[idx_sc:idx_sc + 4000] if idx_sc >= 0 else ""
check("G27", "SaveCustomStrategy 工具注入归属用户",
      "agentUserID(ctx)" in blk_sc and "UserID:" in blk_sc,
      "SaveCustomStrategy 未注入 UserID")

src_saver = load(F_AUTO_SAVER)
fb_saver = body(src_saver, "autoSaveRecommendRecords")
check("G28", "自动推荐兜底保存注入 rec.UserID",
      "rec.UserID = meta.UserID" in fb_saver,
      "autoSaveRecommendRecords 未注入 UserID")

src_etf = load(F_ETF_TOOL)
check("G29", "旧版 Agent 工具注入 ctx.UserID",
      "UserID:" in src_etf and "ctx.UserID" in src_etf,
      "tool_search_etf_stock.go 未注入归属")

# ---------------------------------------------------------------- 共享副本收敛

src_mig = load(F_DATA_MIGRATION)
fb_norm = body(src_mig, "normalizeAIConfigZeroValues")
check("G30", "零值归一覆盖 embedding_model / extra_headers / context_window",
      all(c in fb_norm for c in ("embedding_model", "extra_headers", "context_window")),
      "零值归一列不全")
fb_collapse = body(src_mig, "collapseCrossOwnerAICopies")
check("G31", "跨 owner 收敛要求 api_key 与 extra_headers 逐字符相同",
      re.search(r"c\.ApiKey\s*\+\s*\"\\x00\"\s*\+\s*c\.ExtraHeaders", fb_collapse) is not None
      and "c.ApiKey+\"\\x00\"+c.ExtraHeaders" in fb_collapse,
      "凭据判据缺失")
check("G32", "跨 owner 收敛要求非机密内容实质相同（aiConfigContentEqual）",
      "aiConfigContentEqual" in fb_collapse,
      "缺少 aiConfigContentEqual 判据")
i_rewrite = fb_collapse.find("rewriteAIConfigReferences(")
i_delete = fb_collapse.find("Delete(&AIConfig{})")
check("G33", "跨 owner 收敛先重写引用后删行（顺序不可颠倒）",
      -1 < i_rewrite < i_delete,
      "顺序错误：rewrite=%d delete=%d" % (i_rewrite, i_delete))
check("G34", "跨 owner 收敛只针对私有行（共享行不参与）",
      "c.UserID == 0" in fb_collapse,
      "未排除共享行")
check("G35", "chat_memory 仍不在 NULL 归一清单（越权防护）",
      "chat_memory" not in src_mig.split("sharedDataNullUserIDTables")[1].split("}")[0],
      "chat_memory 被误加入 NULL 归一清单")
fb_main = body(src_mig, "MigrateSharedAIConfigData")
check("G36", "迁移主流程调用了跨 owner 收敛",
      "collapseCrossOwnerAICopies()" in fb_main,
      "主流程未调用 collapseCrossOwnerAICopies")

# ---------------------------------------------------------------- 名称泄露（同口径）

# 023 批次实机验证新发现：TemplateBacktestDetail 的「无匹配行」分支原先用
# 全表映射 promptTemplateNameMap()[templateId] 取名 —— 数据行已按 user_id 过滤，
# 名称却未过滤；templateId 来自客户端 query ⇒ 传他人私有模板 ID 即可拿到其名称。
# 必须与数据侧同口径：按归属解析（私有优先 → 平台预置 → 已发布公共）。
fb_name = body(src_tbt, "promptTemplateNameForUser")
check("G37", "模板名称按归属解析（与数据过滤同口径，防名称泄露）",
      "ResolvePromptTemplateForUser" in fb_name and 'return ""' in fb_name,
      "promptTemplateNameForUser 未走归属解析")
fb_detail2 = body(src_tbt, "TemplateBacktestDetail")
check("G38", "TemplateBacktestDetail 不用全表映射取模板名",
      "promptTemplateNameForUser(a.userID, templateId)" in fb_detail2
      and "promptTemplateNameMap()[templateId]" not in fb_detail2,
      "仍用全表 promptTemplateNameMap 取名（名称泄露）")

# ---------------------------------------------------------------- 汇总

passed = sum(1 for r in results if r[2])
for gid, desc, ok, detail in results:
    print("[%s] %s %s%s" % ("PASS" if ok else "FAIL", gid, desc,
                             "" if ok else "  <<< " + detail))
print("")
print("守卫结果：%d/%d PASS" % (passed, len(results)))
sys.exit(0 if passed == len(results) else 1)
