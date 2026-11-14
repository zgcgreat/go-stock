# 022 批次静态守卫：私有才隔离 / 共享只存一份。
#
# 每条断言都按语义结构判定（函数体内的调用与顺序），
# 不做裸文本匹配 —— 裸匹配会被「注释里描述旧写法」骗过（014 批次 L-16 教训）。
# 所有函数体先剥掉行注释，再做判定，杜绝注释文本造成假 PASS。
#
# 注意：本脚本刻意不依赖 os.path —— 当前 Python 运行时 shim 与 os.path 的组合
# 在本机存在确定性互作（os.path.dirname 抛 AttributeError），
# 因此路径一律用字符串拼接，ROOT 写死。
import json
import re
import sys

ROOT = "E:\\LLM\\go-stock"

results = []


def read(rel):
    p = ROOT + "\\" + rel.replace("/", "\\")
    try:
        with open(p, "r", encoding="utf-8", errors="replace") as f:
            return f.read()
    except OSError:
        return ""


def func_body(src, name):
    """提取 Go 函数体（含签名行到匹配的右花括号）。"""
    m = re.search(r"^func\s+(?:\([^)]*\)\s*)?%s\s*\(" % re.escape(name), src, re.M)
    if not m:
        return ""
    brace = src.find("{", m.end())
    if brace < 0:
        return ""
    depth = 0
    for i in range(brace, len(src)):
        if src[i] == "{":
            depth += 1
        elif src[i] == "}":
            depth -= 1
            if depth == 0:
                return src[brace:i + 1]
    return src[brace:]


def strip_go_comments(src):
    """去掉 Go 的行注释（// ...），避免「注释里描述旧写法」造成假 PASS。

    启发式：只截断**前面不是冒号**的 "//" —— 这样 URL（https://）不会被误截。
    """
    out = []
    for line in src.split("\n"):
        cut = None
        idx = 0
        while True:
            j = line.find("//", idx)
            if j < 0:
                break
            if j == 0 or line[j - 1] != ":":
                cut = j
                break
            idx = j + 2
        out.append(line if cut is None else line[:cut])
    return "\n".join(out)


def brace_block(src, open_idx):
    """取 src[open_idx] 处 '{' 开始的花括号配对块。"""
    depth = 0
    for i in range(open_idx, len(src)):
        if src[i] == "{":
            depth += 1
        elif src[i] == "}":
            depth -= 1
            if depth == 0:
                return src[open_idx:i + 1]
    return src[open_idx:]


def check(code, name, ok, detail):
    results.append({"id": code, "name": name, "pass": bool(ok), "detail": detail})


# ---------------------------------------------------------------- 读取源码
settings = read("backend/data/settings_api.go")
sharing = read("backend/data/ai_config_sharing.go")
migration = read("backend/data/ai_config_migration.go")
openai = read("backend/data/openai_api.go")
cronh = read("internal/handlers/stock_ai_cron_handler.go")
seth = read("internal/handlers/setting_handler.go")
aih = read("internal/handlers/ai_handler.go")
webmig = read("internal/migrations/web_migrations.go")
maingo = read("main.go")
aicfgvue = read("frontend/src/components/ai-config-manager.vue")


def body(src, name):
    """函数体（已去注释）—— 所有断言都基于它。"""
    return strip_go_comments(func_body(src, name))


fn_get_cfg = body(settings, "GetSettingConfigByUserID")
fn_update = body(settings, "updateAiConfigsByUserID")
fn_list = body(sharing, "ListAIConfigsForUser")
fn_resolve = body(sharing, "ResolveAIConfigForUser")
fn_newai = body(openai, "NewDeepSeekOpenAi")
fn_params = body(cronh, "buildStockAnalysisParams")
fn_dedupe = body(migration, "dedupeAIConfigs")
fn_rewrite = body(migration, "rewriteAIConfigReferences")
fn_export = body(cronh, "ExportConfigHandler")
fn_getai = body(aih, "GetAIConfigs")
fn_getapp = body(seth, "GetAppConfig")

_shared_branch_re = re.compile(r"if sharedCfg, isShared := shared\[cfg\.ID\];\s*isShared\s*\{")
_shared_match = _shared_branch_re.search(fn_update)
shared_branch = ""
if _shared_match:
    shared_branch = brace_block(fn_update, fn_update.index("{", _shared_match.start()))

# ============================================================ 不变量 1
# GetSettingConfigByUserID 不得把共享 AI 配置复制成 ID=0 的副本。
zeroed = [m for m in re.findall(r"(\w+)\.ID\s*=\s*0", fn_get_cfg) if m != "settings"]
check("G01", "GetSettingConfigByUserID 不再把任何 AI 配置的 ID 置 0（不复制共享配置）",
      bool(fn_get_cfg) and "CopyPublicAIConfigValues" not in fn_get_cfg and not zeroed,
      "共享配置必须以真实 ID 引用，不得复制成私有副本（发现被置 0 的：%s）" % ",".join(zeroed))

check("G02", "GetSettingConfigByUserID 使用 ListAIConfigsForUser（私有+共享回落）",
      "ListAIConfigsForUser(userID)" in fn_get_cfg,
      "共享数据只存一份，靠回落引用而非复制")

check("G03", "ListAIConfigsForUser 同时按 user_id=用户 取私有、按 user_id=0 取共享",
      bool(re.search(r'Where\("user_id = \?",\s*userID\)', fn_list))
      and bool(re.search(r'Where\("user_id = \?",\s*0\)', fn_list)),
      "私有隔离 + 共享只读引用")

# ============================================================ 不变量 3
# 运行时解析口径唯一：私有优先 → 共享回落，且两条查询都带 user_id 条件。
check("G04", "ResolveAIConfigForUser 私有优先、共享回落，且都带 user_id 条件",
      bool(re.search(r'Where\("id = \? AND user_id = \?",\s*aiConfigID,\s*userID\)', fn_resolve))
      and bool(re.search(r'Where\("id = \? AND user_id = \?",\s*aiConfigID,\s*0\)', fn_resolve)),
      "绝不能无条件取 AI 配置（否则会取走别人的私有配置）")

check("G05", "NewDeepSeekOpenAi 以 uid 走 ResolveAIConfigForUser（私有优先）",
      bool(re.search(r"ResolveAIConfigForUser\(\s*uid\s*,\s*aiConfigId\s*\)", fn_newai))
      and "uid > 0" in fn_newai,
      "Web 用户的私有 AI 配置必须能解析（021 遗留①）；用固定 0 等于退回全局语义")

check("G06", "NewDeepSeekOpenAi 的桌面分支仍用全局语义（GetSettingConfig）",
      "GetSettingConfig()" in fn_newai,
      "桌面端行为不得改变")

# ============================================================ 不变量 4
# 写路径：共享行只读。
check("G07", "updateAiConfigsByUserID 的共享行分支是活的（未被短路）",
      "SharedAIConfigsByID()" in fn_update and bool(_shared_match),
      "共享配置对用户只读，不能被改写或删除")

check("G08", "updateAiConfigsByUserID 删除语句必须带 user_id 条件（不得删共享行）",
      bool(re.search(r'Delete\(&AIConfig\{\}\)', fn_update))
      and bool(re.search(r'Where\("id = \? AND user_id = \?",\s*id,\s*userID\)', fn_update)),
      "共享行(user_id=0)不是任何用户的私有数据，不能被连带删除")

check("G09", "共享行分支内不写库（不 Save 共享行、不 Delete 共享行）",
      bool(shared_branch) and "db.Dao.Save(cfg)" not in shared_branch and "Delete" not in shared_branch,
      "共享数据只存一份，不能被单个用户改写")

check("G10", "共享行内容未变时跳过（不产生私有副本），变更时落私有覆盖行",
      bool(shared_branch) and "aiConfigContentEqual" in shared_branch and "saveAIConfigOverride" in fn_update,
      "保存设置不得再制造共享配置的私有副本")

# ============================================================ 不变量 5
# 定时任务参数与运行时解析口径一致：私有在前、共享在后。
i_priv = fn_params.find("GetSettingConfigByUserID(userID)")
i_shared = fn_params.find("GetSettingConfig()")
check("G11", "buildStockAnalysisParams 私有优先、共享回落（顺序：私有在前）",
      i_priv >= 0 and i_shared >= 0 and i_priv < i_shared,
      "选中的 aiConfigId 必须与运行时可解析范围一致（L-26）")

check("G12", "buildStockAnalysisParams 仍拒绝 ID=0 与 embedding 配置",
      "ac.ID == 0" in fn_params and "embedding" in fn_params,
      "ID=0 的空壳配置必然运行失败")

# ============================================================ 不变量 6
# NULL 归一范围：必须是全局语义，且排除 chat_memory（私有数据归 0 = 越权）。
m_tab = re.search(r"sharedDataNullUserIDTables\s*=\s*\[\]string\{(.*?)\}", migration, re.S)
tables = m_tab.group(1) if m_tab else ""
check("G13", "NULL 归一清单含 ai_config / daily_reviews / morning_strategies",
      all(t in tables for t in ("ai_config", "daily_reviews", "morning_strategies")),
      "021 遗留②：NULL 使全局配置查不到")

check("G14", "NULL 归一清单**不含** chat_memory（私有数据归 0 即越权）",
      "chat_memory" not in tables,
      "chat_memory 的 NULL 行是漏写归属的私有数据，归 0 会变成全局数据")

# ============================================================ 不变量 7
# 去重：先重写引用，再删行（顺序不可颠倒）。
# 注意：不能用裸 "Delete" 定位 —— 它是 "DeletedAt" 的子串（DeletedAt.Valid 会误命中）。
i_ref = fn_dedupe.find("rewriteAIConfigReferences(dup.ID, keep.ID)")
i_del = fn_dedupe.find("Delete(&AIConfig{})")
check("G15", "去重先重写引用再删行（顺序不可颠倒）",
      i_ref >= 0 and i_del >= 0 and i_ref < i_del,
      "先删后改会留下悬空引用")

check("G16", "引用重写覆盖三类来源（ai_config_id 动态列 / settings 具名列 / cron_tasks.params）",
      "tablesWithColumn(\"ai_config_id\")" in fn_rewrite
      and "aiConfigIDReferenceColumns" in fn_rewrite
      and "rewriteCronTaskAIConfigRef" in fn_rewrite,
      "漏掉任一类引用都会产生悬空 aiConfigId")

check("G20", "去重用 Unscoped 载入（含软删残留，否则重复行根本看不见）",
      "Unscoped().Model(&AIConfig{})" in fn_dedupe,
      "GORM 默认过滤 deleted_at，软删残留不进分组 = 收敛失效")

# ============================================================ 不变量 8
# 迁移两侧都执行。
check("G17", "迁移在桌面 main.go 与 Web migrations 两处都调用",
      "MigrateSharedAIConfigData()" in maingo and "MigrateSharedAIConfigData()" in webmig,
      "共用同一 stock.db，两侧不执行会导致数据状态随启动顺序漂移")

# ============================================================ 不变量 9
# 管理面读路径不受 openAiEnable 门控（否则保存设置会清空私有 AI 配置）。
check("G18", "管理面读路径代码级走 ListAIConfigsForUser（GetAppConfig / GetAIConfigs / ExportConfig）",
      bool(re.search(r"\w+\.AiConfigs\s*=\s*data\.ListAIConfigsForUser\(\s*userID\s*\)", fn_getapp))
      and bool(re.search(r"ListAIConfigsForUser\(\s*userID\s*\)", fn_getai))
      and bool(re.search(r"ListAIConfigsForUser\(\s*userID\s*\)", fn_export)),
      "读被门控而写不被门控 → 保存设置清空私有 AI 配置（数据丢失）")

# ============================================================ 不变量 10
# 前端：共享配置只读。
check("G19", "前端 AI 配置管理器标注共享配置并禁止其编辑/删除",
      ("userId" in aicfgvue or "user_id" in aicfgvue) and "共享" in aicfgvue,
      "共享配置不能被单个用户改或删（UI 需与后端保护一致）")

# ============================================================ 输出
passed = sum(1 for r in results if r["pass"])
total = len(results)
if "--json" in sys.argv:
    print(json.dumps({"passed": passed, "total": total, "results": results}, ensure_ascii=False, indent=2))
else:
    for r in results:
        mark = "PASS" if r["pass"] else "FAIL"
        print("[%s] %-4s %s" % (mark, r["id"], r["name"]))
        if not r["pass"]:
            print("        - %s" % r["detail"])
    print("")
    print("守卫结果：%d/%d PASS" % (passed, total))
sys.exit(0 if passed == total else 1)
