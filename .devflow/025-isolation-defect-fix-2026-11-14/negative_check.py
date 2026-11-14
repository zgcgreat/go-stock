#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""025 批次负向验证：人为破坏源码，守卫必须**真实变红**。

承接 024 的教训（L-37「空破坏 → 断言恒真 → 假 PASS」）：
本脚本的每个用例都必须做到：
  1. **破坏确实改变了文件内容**（内容必须真的不同，否则判为用例设计错误）；
  2. 破坏后对应的 Go 测试/守卫**必须失败**；
  3. 破坏后**还原文件**（finally 保证，异常也还原）。

用法：python .devflow/025-isolation-defect-fix-2026-11-14/negative_check.py
"""
import io
import os
import shutil
import subprocess
import sys
import tempfile

ROOT = "E:/LLM/go-stock"
BATCH = ROOT + "/.devflow/025-isolation-defect-fix-2026-11-14"

# 待验证的守卫（Go test 目标）与其源码文件。
GUARDS = [
    {
        "name": "data/隔离守卫",
        "file": ROOT + "/backend/data/isolation_025_test.go",
        "pkg": "./backend/data",
        "run": "TestSkillSharedOwnerCreate|TestSkillUpdateReownsUserID|TestMCPServerSharedOwnerCreate|TestMigrateSharedConfigData|TestIsUserAdmin",
    },
    {
        "name": "data/OKX流水用户隔离守卫",
        "file": ROOT + "/backend/data/okx_user_scope_025_test.go",
        "pkg": "./backend/data",
        "run": "TestOkxSignalEntriesTodayUserScoped|TestOkxTPSLOwnerUserIDReverseLookup|TestOkxTPSLCloseRecordCarriesUserID|TestOkxUserScopeStaticGuard",
    },
    {
        "name": "tools/共享写门控守卫",
        "file": ROOT + "/backend/agent/tools/mcp_skill_write_guard_025_test.go",
        "pkg": "./backend/agent/tools",
        "run": "TestSharedConfigWriteToolsUseCtxGuard|TestMcpWriteGuardUsesAdminCheck|TestMcpWriteGuardBehavior|TestSkillMCPServerModelUserIDNotBindable",
    },
]

# 被破坏的目标源码。
TARGETS = [
    ROOT + "/backend/data/skill_api.go",
    ROOT + "/backend/data/mcp_server_api.go",
    ROOT + "/backend/models/models.go",
    ROOT + "/backend/agent/tools/mcp_skill_tools.go",
    ROOT + "/backend/data/shared_config_migration.go",
    ROOT + "/backend/data/okx_tpsl_monitor.go",
    ROOT + "/backend/data/okx_signal_regime.go",
]

# 破坏用例：(用例名, 目标文件, 旧串, 新串, 期望失败的守卫索引集合)
# 期望失败：守卫下标列表（对应 GUARDS）。None 表示该破坏不应被任何守卫捕获。
CASES = [
    (
        "N1 skills 创建不再强制归零",
        ROOT + "/backend/data/skill_api.go",
        "\tskill.UserID = SkillSharedOwner\n\treturn db.Dao.Create(skill).Error",
        "\treturn db.Dao.Create(skill).Error",
        ["data/隔离守卫"],
    ),
    (
        "N2 skills 更新不再归正归属",
        ROOT + "/backend/data/skill_api.go",
        '\t\t"user_id": SkillSharedOwner,\n',
        "",
        ["data/隔离守卫"],
    ),
    (
        "N3 mcp 创建不再强制归零",
        ROOT + "/backend/data/mcp_server_api.go",
        "\tserver.UserID = MCPServerSharedOwner\n\treturn db.Dao.Create(server).Error",
        "\treturn db.Dao.Create(server).Error",
        ["data/隔离守卫"],
    ),
    (
        "N4 Skill 模型 UserID 改回可绑定",
        ROOT + "/backend/models/models.go",
        '\tUserID          uint      `json:"-" gorm:"column:user_id;index"`',
        '\tUserID          uint      `json:"userId" gorm:"column:user_id;index"`',
        ["tools/共享写门控守卫"],
    ),
    (
        "N5 MCPServer 模型 UserID 改回可绑定",
        ROOT + "/backend/models/models.go",
        '\tUserID      uint      `json:"-" gorm:"column:user_id;index"`',
        '\tUserID      uint      `json:"userId" gorm:"column:user_id;index"`',
        ["tools/共享写门控守卫"],
    ),
    (
        "N6 移除 MCP 写工具的管理员门控",
        ROOT + "/backend/agent/tools/mcp_skill_tools.go",
        '\t\t\tif msg, err := mcpWriteGuard(ctx, "创建MCP服务器"); err != nil {\n'
        "\t\t\t\treturn \"\", err\n"
        '\t\t\t} else if msg != "" {\n'
        "\t\t\t\treturn msg, nil\n"
        "\t\t\t}\n",
        "",
        ["tools/共享写门控守卫"],
    ),
    (
        "N7 移除 Skill 写工具的管理员门控",
        ROOT + "/backend/agent/tools/mcp_skill_tools.go",
        '\t\t\tif msg, err := mcpWriteGuard(ctx, "删除技能"); err != nil {\n'
        "\t\t\t\treturn \"\", err\n"
        '\t\t\t} else if msg != "" {\n'
        "\t\t\t\treturn msg, nil\n"
        "\t\t\t}\n",
        "",
        ["tools/共享写门控守卫"],
    ),
    (
        "N8 MCP 写工具改回无 ctx 构造器",
        ROOT + "/backend/agent/tools/mcp_skill_tools.go",
        'tools = append(tools, NewDataToolWrapperWithCtx(\n\t\t"DeleteMCPServer",',
        'tools = append(tools, NewDataToolWrapper(\n\t\t"DeleteMCPServer",',
        ["tools/共享写门控守卫"],
    ),
    (
        "N9 门控改为不做管理员判定",
        ROOT + "/backend/agent/tools/mcp_skill_tools.go",
        "if !data.IsUserAdmin(userID) {",
        "if false {",
        ["tools/共享写门控守卫"],
    ),
    (
        "N10 迁移不再归一 NULL 归属",
        ROOT + "/backend/data/shared_config_migration.go",
        '\t\tWhere("user_id IS NULL").\n\t\tUpdate("user_id", sharedOwner)',
        '\t\tWhere("user_id = ?", -1).\n\t\tUpdate("user_id", sharedOwner)',
        ["data/隔离守卫"],
    ),
    (
        "N11 每日开仓额度去掉 user_id 过滤",
        ROOT + "/backend/data/okx_signal_regime.go",
        '\tif userID > 0 {\n\t\tq = q.Where("user_id = ?", userID)\n\t}\n',
        "",
        ["data/OKX流水用户隔离守卫"],
    ),
    (
        "N12 TP/SL 平仓流水不再带归属",
        ROOT + "/backend/data/okx_tpsl_monitor.go",
        "\t\tUserID:     userID,\n",
        "",
        ["data/OKX流水用户隔离守卫"],
    ),
    (
        "N13 归属反查改查错误的族",
        ROOT + "/backend/data/okx_tpsl_monitor.go",
        'instId, okxTradeEnvLabel(simulated), "buysell", "success").',
        'instId, okxTradeEnvLabel(simulated), "tpsl", "success").',
        ["data/OKX流水用户隔离守卫"],
    ),
    (
        "N14 每日开仓额度的调用点不再传 userID",
        ROOT + "/backend/data/okx_signal_trade.go",
        "okxSignalEntriesToday(simulated, instId, userID)",
        "okxSignalEntriesToday(simulated, instId, 0)",
        ["data/OKX流水用户隔离守卫"],
    ),
]


def read(path):
    with io.open(path, "r", encoding="utf-8") as f:
        return f.read()


def write(path, content):
    with io.open(path, "w", encoding="utf-8", newline="") as f:
        f.write(content)


def run_go_test(pkg, run_filter):
    """跑 Go 测试，返回 (是否通过, 输出尾部)。"""
    proc = subprocess.Popen(
        ["go", "test", pkg, "-run", run_filter, "-count=1"],
        cwd=ROOT,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
    )
    out, _ = proc.communicate()
    text = out.decode("utf-8", errors="replace")
    return proc.returncode == 0, text


def main():
    # 备份所有将被破坏的文件
    backups = {}
    tmpdir = tempfile.mkdtemp(prefix="neg025_")
    for t in TARGETS:
        if not os.path.exists(t):
            print("目标文件不存在: %s" % t)
            return 2
        dst = os.path.join(tmpdir, t.replace(":", "_").replace("/", "_"))
        shutil.copy2(t, dst)
        backups[t] = dst

    passed = 0
    failed = 0
    errors = []

    try:
        # 基线：未破坏时所有守卫必须全绿
        for gi, g in enumerate(GUARDS):
            ok, out = run_go_test(g["pkg"], g["run"])
            if not ok:
                print("[基线失败] %s 在未破坏时就红了 —— 守卫本身有问题" % g["name"])
                print(out[-2500:])
                return 3
        print("[基线] %d 个守卫全绿" % len(GUARDS))
        print("")

        for name, target, old, new, expect_fail in CASES:
            content = read(target)
            if old not in content:
                print("[用例错误] %s：锚点未命中（源码已变更？）" % name)
                failed += 1
                errors.append(name)
                continue

            broken = content.replace(old, new, 1)
            if broken == content:
                # 替换后内容没变 → 破坏无效 → 假 PASS 风险
                print("[用例错误] %s：破坏后内容未改变（无效破坏）" % name)
                failed += 1
                errors.append(name)
                continue

            try:
                write(target, broken)
                # 被破坏的守卫必须红（按**名字**查找，不用下标 —— 下标会因新增守卫而偏移）
                expect_names = set(expect_fail)
                found = False
                for gi, g in enumerate(GUARDS):
                    ok, out = run_go_test(g["pkg"], g["run"])
                    should_fail = g["name"] in expect_names
                    if should_fail and ok:
                        print("[假 PASS] %s：破坏后守卫 %s 仍然绿" % (name, g["name"]))
                        failed += 1
                        errors.append(name)
                        found = True
                        break
                    if not should_fail and not ok:
                        print("[误报] %s：破坏后守卫 %s 意外变红" % (name, g["name"]))
                        print(out[-1500:])
                        failed += 1
                        errors.append(name)
                        found = True
                        break
                if not found:
                    print("[OK] %s —— 破坏真实变红" % name)
                    passed += 1
            finally:
                write(target, content)

        # 还原后必须恢复全绿
        for gi, g in enumerate(GUARDS):
            ok, out = run_go_test(g["pkg"], g["run"])
            if not ok:
                print("[还原失败] %s 还原后仍红" % g["name"])
                print(out[-2500:])
                failed += 1
                errors.append("restore-" + g["name"])
    finally:
        for t, dst in backups.items():
            shutil.copy2(dst, t)
        shutil.rmtree(tmpdir, ignore_errors=True)

    print("")
    print("=" * 60)
    print("负向验证: %d/%d 真实变红" % (passed, passed + failed))
    if errors:
        print("问题用例: %s" % ", ".join(errors))
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
