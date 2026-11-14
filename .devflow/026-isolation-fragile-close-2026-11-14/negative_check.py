#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""026 批次负向验证脚本。

目的：证明本批守卫**真的能抓住破坏**，而不是恒绿的摆设。

做法：逐个用例把源码改坏（真实替换，且校验内容确实变了），
      然后断言对应的 Go 守卫由绿变红。
      若破坏后守卫仍然绿 → 假 PASS → 判定失败。

纪律（来自 .devflow/memory/LESSONS.md）：
  L-37 破坏必须校验「内容真变了」，否则 replace 静默替换 0 次 = 空破坏 = 假绿
  L-39 负向判定要「期望全集命中」（只要有一个该红的守卫仍绿就判失败）
  L-46 守卫集合用**名字**标识，禁止用下标（新增守卫会让全部下标错位）
  L-47 源码块起点可能在锚点之前，定位必须覆盖两种形态
"""

import io
import os
import subprocess
import sys

ROOT = "E:/LLM/go-stock"

# ── 守卫清单：用名字标识（绝不用下标，见 L-46） ──────────────────────────
GUARDS = [
    {
        "name": "data/隔离守卫",
        "pkg": "./backend/data",
        "run": "TestOldSettings|TestUpdateAiConfigs|TestUpdateMultipleModel|TestWebFeedbackHandlers",
    },
    {
        "name": "data/基金用户隔离守卫",
        "pkg": "./backend/data",
        "run": "TestApplyFollowedFundUserScope|TestFollowedFundDataLayerAllQueriesScoped|TestFollowedFundScopeHelperSemantics",
    },
    {
        "name": "agent/反馈隔离守卫",
        "pkg": "./backend/agent",
        "run": "TestListFeedbackForUser|TestFeedbackStatsForUser|TestFeedbackIsolationVariants",
    },
]

GUARD_BY_NAME = dict((g["name"], g) for g in GUARDS)

# ── 破坏用例 ────────────────────────────────────────────────────────────
CASES = [
    (
        "N1 followed_fund 查询不再经助手包裹",
        ROOT + "/backend/data/fund_data_api.go",
        "\tquery := applyFollowedFundUserScope(db.Dao.Model(&FollowedFund{}), userID)",
        "\tquery := db.Dao.Model(&FollowedFund{})",
        ["data/基金用户隔离守卫"],
    ),
    (
        "N2 助手去掉 userID>0 判定",
        ROOT + "/backend/data/fund_data_api.go",
        "\tif userID > 0 {\n\t\treturn q.Where(\"user_id = ?\", userID)\n\t}\n",
        "",
        ["data/基金用户隔离守卫"],
    ),
    (
        "N3 助手把 userID 换成写死值",
        ROOT + "/backend/data/fund_data_api.go",
        'q.Where("user_id = ?", userID)',
        'q.Where("user_id = ?", 0)',
        ["data/基金用户隔离守卫"],
    ),
    (
        "N4 OldSettings 去掉 UserID 字段",
        ROOT + "/backend/models/models.go",
        '\tUserID                uint   `gorm:"column:user_id;index" json:"userId"`\n',
        "",
        ["data/隔离守卫"],
    ),
    (
        "N5 OldSettings 去掉禁写警示",
        ROOT + "/backend/models/models.go",
        "\t// ⚠️ 禁止用于写入（本结构体仅供迁移读取）—— 详见本类型上方的说明。\n",
        "",
        ["data/隔离守卫"],
    ),
    (
        "N6 ai_config 保存不再回填 CreatedAt",
        ROOT + "/backend/data/settings_api.go",
        "\t\t\tcfg.CreatedAt = old.CreatedAt\n",
        "",
        ["data/隔离守卫"],
    ),
    (
        "N7 桌面迁移读 settings 不再按 user_id=0 过滤",
        ROOT + "/main.go",
        'db.Dao.Model(oldSettings).Where("user_id = ?", 0).First(oldSettings)',
        "db.Dao.Model(oldSettings).First(oldSettings)",
        ["data/隔离守卫"],
    ),
    (
        "N8 桌面迁移读 ai_config 不再按 user_id=0 过滤",
        ROOT + "/main.go",
        'db.Dao.Model(aiConfig).Where("user_id = ?", 0).First(aiConfig)',
        "db.Dao.Model(aiConfig).First(aiConfig)",
        ["data/隔离守卫"],
    ),
    (
        "N9 feedback 统计 handler 改回硬编码空值",
        ROOT + "/internal/handlers/web_handler.go",
        '\tstats, err := agent.NewAgentFeedbackApi().FeedbackStatsForUser(userID)\n'
        '\tif err != nil {\n'
        '\t\tc.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})\n'
        '\t\treturn\n'
        '\t}\n'
        '\tc.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": stats})',
        '\tc.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": map[string]any{"total": 0, "upCount": 0, "downCount": 0, "upRate": 0}})',
        ["data/隔离守卫"],
    ),
    (
        "N10 feedback 列表 handler 改用全表版",
        ROOT + "/internal/handlers/web_handler.go",
        "agent.NewAgentFeedbackApi().ListFeedbackForUser(userID, page, pageSize)",
        "agent.NewAgentFeedbackApi().ListFeedback(page, pageSize)",
        ["data/隔离守卫"],
    ),
    (
        "N11 反馈读路径去掉 user_id 过滤",
        ROOT + "/backend/agent/agent_feedback_api.go",
        '\t\tbase = base.Where("user_id = ?", userID)\n',
        "",
        ["agent/反馈隔离守卫"],
    ),
]


def read(path):
    return io.open(path, encoding="utf-8").read()


def write(path, content):
    io.open(path, "w", encoding="utf-8", newline="").write(content)


def run_go_test(pkg, run_filter):
    """跑指定守卫；返回 (是否通过, 输出)。"""
    cmd = ["go", "test", pkg, "-run", run_filter, "-count=1"]
    try:
        p = subprocess.run(
            cmd,
            cwd=ROOT,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            timeout=900,
        )
    except Exception as e:
        return False, "执行异常: %s" % str(e)
    out = p.stdout.decode("utf-8", "replace")
    return p.returncode == 0, out


def main():
    passed = 0
    failed = 0
    errors = []

    print("=" * 68)
    print("026 批次负向验证 —— 破坏必须让守卫变红")
    print("=" * 68)

    # 前置：确认所有守卫当前都是绿的（否则「破坏后变红」没有意义）
    print("\n[前置] 检查守卫基线（必须全绿）...")
    for g in GUARDS:
        ok, out = run_go_test(g["pkg"], g["run"])
        if not ok:
            print("[基线 FAIL] %s —— 基线就是红的，后续判定无意义" % g["name"])
            print(out[-2000:])
            return 2
        print("  [基线 OK] %s" % g["name"])

    for name, target, old, new, expect_fail in CASES:
        content = read(target)
        if old not in content:
            print("[锚点缺失] %s —— 源码已重构，用例锚点需同步更新" % name)
            failed += 1
            errors.append(name)
            continue

        broken = content.replace(old, new)
        # L-37：破坏必须真的改变内容，否则是「空破坏 = 假绿」
        if broken == content:
            print("[空破坏] %s —— 替换后内容未变化" % name)
            failed += 1
            errors.append(name)
            continue

        try:
            write(target, broken)
            for guard_name in expect_fail:
                g = GUARD_BY_NAME[guard_name]
                ok, out = run_go_test(g["pkg"], g["run"])
                if ok:
                    print("[假 PASS] %s —— 破坏后守卫 %s 仍然绿" % (name, guard_name))
                    failed += 1
                    errors.append(name)
                    break
                else:
                    print("[OK] %s —— 守卫 %s 真实变红" % (name, guard_name))
                    passed += 1
        finally:
            write(target, content)

    print("\n" + "=" * 68)
    print("负向验证结果: %d 通过 / %d 失败" % (passed, failed))
    if errors:
        print("失败用例:")
        for e in errors:
            print("  - %s" % e)
    print("=" * 68)
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
