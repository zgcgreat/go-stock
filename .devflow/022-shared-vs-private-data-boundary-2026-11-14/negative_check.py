#!/usr/bin/env python3
# -*- coding: utf-8 -*-
# 022 批次负向验证：人为破坏 6 处不变量，守卫必须**真实 FAIL**。
#
# 014 批次 L-16/L-20 教训：守卫可能假 PASS（命中描述字符串而非目标）。
# 因此每个用例都做「破坏 → 跑守卫 → 断言指定条目 FAIL → 还原」的闭环，
# 且还原用文件级 copy2 备份（**禁止 git checkout**，工作区有未提交的批次改动）。
#
# 注意：不依赖 os.path（见 guard.py 顶部说明）。
import os
import shutil
import subprocess
import sys

ROOT = "E:\\LLM\\go-stock"
BATCH = ROOT + "\\.devflow\\022-shared-vs-private-data-boundary-2026-11-14"
GUARD = BATCH + "\\guard.py"


def guard_result():
    """跑守卫，返回 {id: pass} 与退出码。"""
    proc = subprocess.run([sys.executable, GUARD, "--json"], capture_output=True, text=True, encoding="utf-8")
    import json
    data = json.loads(proc.stdout)
    return {r["id"]: r["pass"] for r in data["results"]}, proc.returncode


def replace_in(rel, old, new, count=1):
    p = ROOT + "\\" + rel.replace("/", "\\")
    src = open(p, encoding="utf-8").read()
    if old not in src:
        raise SystemExit("负向用例致命错误：目标片段不存在于 %s\n  %s" % (rel, old[:120]))
    open(p, "w", encoding="utf-8", newline="").write(src.replace(old, new, count))


CASES = []


def case(name, expect_fail_ids, rel, old, new):
    CASES.append((name, expect_fail_ids, rel, old, new))


# N1：拆掉写路径的共享行保护（共享行变成可改可删）
case("N1 拆掉 updateAiConfigsByUserID 的共享行保护",
     ["G07", "G09", "G10"],
     "backend/data/settings_api.go",
     "if sharedCfg, isShared := shared[cfg.ID]; isShared {",
     "if sharedCfg, isShared := shared[cfg.ID]; false && isShared {")

# N2：运行时解析退回「只查全局」（021 遗留①复发）
case("N2 NewDeepSeekOpenAi 退回只查全局配置",
     ["G05"],
     "backend/data/openai_api.go",
     "if found, ok := ResolveAIConfigForUser(uid, aiConfigId); ok {",
     "if found, ok := ResolveAIConfigForUser(0, aiConfigId); ok {")

# N3：把 chat_memory（私有数据）加进 NULL 归一清单 → 制造越权面
case("N3 把 chat_memory 加进 NULL 归一清单",
     ["G14"],
     "backend/data/ai_config_migration.go",
     '"ai_config",          // data.AIConfig —— 实例级 AI 配置，所有用户都能看到的那一份',
     '"ai_config",\n\t"chat_memory", // 故意破坏：私有数据归 0 即越权')

# N4：调换「重写引用」与「删行」的顺序 → 悬空引用
case("N4 调换去重里重写引用与删行的顺序",
     ["G15"],
     "backend/data/ai_config_migration.go",
     """			rewritten += rewriteAIConfigReferences(dup.ID, keep.ID)
			res := db.Dao.Unscoped().Where("id = ? AND user_id = ?", dup.ID, keep.UserID).Delete(&AIConfig{})""",
     """			res := db.Dao.Unscoped().Where("id = ? AND user_id = ?", dup.ID, keep.UserID).Delete(&AIConfig{})
			rewritten += rewriteAIConfigReferences(dup.ID, keep.ID)""")

# N5：把读路径改回「复制共享配置成 ID=0 副本」
case("N5 GetSettingConfigByUserID 回到复制共享配置的旧写法",
     ["G01"],
     "backend/data/settings_api.go",
     "aiConfigs = ListAIConfigsForUser(userID)",
     """aiConfigs = ListAIConfigsForUser(userID)
		for _, cfg := range SharedAIConfigsByID() {
			cp := *cfg
			cp.ID = 0
			cp.UserID = userID
			aiConfigs = append(aiConfigs, &cp)
		}""")

# N6：调换定时任务参数的私有/共享顺序（与运行时口径分裂）
case("N6 buildStockAnalysisParams 顺序对调（私有/共享倒置）",
     ["G11"],
     "internal/handlers/stock_ai_cron_handler.go",
     """	// 1) 用户私有配置优先（列表内私有在前、共享在后）
	for _, ac := range data.GetSettingConfigByUserID(userID).AiConfigs {""",
     """	// 1) 用户私有配置优先（列表内私有在前、共享在后）
	for _, ac := range data.GetSettingConfig().AiConfigs {""")

# N7：管理面读路径退回受 openAiEnable 门控 → 保存设置会清空私有 AI 配置
case("N7 GetAppConfig 退回受 openAiEnable 门控",
     ["G18"],
     "internal/handlers/setting_handler.go",
     "config.AiConfigs = data.ListAIConfigsForUser(userID)",
     "config.AiConfigs = nil")

failed = 0
for name, expect_fail, rel, old, new in CASES:
    p = ROOT + "\\" + rel.replace("/", "\\")
    backup = p + ".negbak"
    shutil.copy2(p, backup)
    try:
        replace_in(rel, old, new)
        res, code = guard_result()
        broken = [k for k, v in res.items() if not v]
        ok = True
        for eid in expect_fail:
            if eid not in broken:
                print("[FAIL] %s → 期望 %s FAIL，实际未 FAIL（守卫生效假阴性）" % (name, eid))
                ok = False
        if code == 0:
            print("[FAIL] %s → 守卫整体仍返回 0（应为非 0）" % name)
            ok = False
        if ok:
            print("[PASS] %s → 守卫真实 FAIL：%s" % (name, ",".join(broken)))
        else:
            failed += 1
    finally:
        shutil.move(backup, p)

print("")
print("负向验证：%d/%d 通过" % (len(CASES) - failed, len(CASES)))
sys.exit(0 if failed == 0 else 1)
