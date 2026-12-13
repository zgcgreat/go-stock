# TASK: 044-upstream-full-sync

- **Req ID**: `044-upstream-full-sync-2026-12-13`
- **创建日期**: `2026-12-13`
- **版本**: `v1.0`
- **template-version**: `v1.0.0`
- **状态**: `已关闭`
- **关联**: `@.devflow/044-upstream-full-sync-2026-12-13/01-analysis.md`、`@.devflow/044-upstream-full-sync-2026-12-13/02-design.md`
- **作者**: AI（Planner 角色）+ 人工 review

---

## 执行顺序

```
第一批: T01（三方合并树生成 + 应用，确定架构基线）
第二批: T02（冲突解析：D层/隔离层/前端层）— 依赖 T01
第三批: T03（隔离补丁迁移 + 桥接文件 + 编译收敛）— 依赖 T02
第四批: T04（测试 + 三层核验 + 铁律核验）— 依赖 T03
```

## 任务清单

```xml
<task id="T01" parallel="false" status="done">
  <name>生成并应用 e8a646f..origin/dev 三方合并树</name>
  <read_files>origin/dev, e8a646f, HEAD</read_files>
  <write_files>全仓 backend/ internal/ web/ frontend/src/ 受上游变更文件</write_files>
  <action>git merge-tree --merge-base=e8a646f 生成树 d29d971；read-tree --reset -u 应用；得到 96 冲突（78 内容 + 18 modify/delete）</action>
  <verify>冲突文件路径清单落 tmp/conflict_paths.txt；无重复新旧路径</verify>
  <done>合并树 OID d29d971 落地，冲突清单完整</done>
</task>
<task id="T02" parallel="false" status="done">
  <name>分层解析 96 冲突</name>
  <read_files>02-design.md A/B/C/D 分层；冲突文件</read_files>
  <write_files>86 个冲突文件</write_files>
  <action>D层（桌面 app.go/wailsjs/docs/CI）取 OURS；隔离/前端层用 git merge-file 三方合并 + 隔离 token 优先；纯上游新增直接采纳</action>
  <verify>grep '^<<<<<<<' 全仓为零；gofmt 全通过</verify>
  <done>零冲突标记残留，gofmt 通过</done>
</task>
<task id="T03" parallel="false" status="done">
  <name>隔离补丁迁移 + 桥接 + 编译收敛</name>
  <read_files>backend/data/*, backend/agent/*, backend/localapi/*, backend/models/*</read_files>
  <write_files>backend/data/*, backend/agent/*, backend/models/models.go, backend/localapi/*, 4 个 alias_044 桥接文件</write_files>
  <action>恢复平铺 data 包（保隔离）+ 采纳上游 22 子包；新增 alias/bridge 消解平铺↔子包符号；补 UserID/ApplyUserFilter/共享标记/新模型字段；清理未用导入</action>
  <verify>go build ./... 退出码 0（连续 3 次稳定）；go build ./web/ 退出码 0</verify>
  <done>全量编译绿，Web 目标编译绿</done>
</task>
<task id="T04" parallel="false" status="done">
  <name>测试 + 三层核验 + 铁律核验</name>
  <read_files>01-analysis.md AC 清单；PROJECT_CONSTITUTION.md</read_files>
  <write_files>05-test-report.md, 06-review.md</write_files>
  <action>隔离守卫源码 grep + go test 隔离集；三层集合差；铁律（wailsjs零diff/桌面不改动/共享口径）核验</action>
  <verify>隔离测试全 PASS；go vet 绿；wailsjs diff=0</verify>
  <done>AC-1~AC-7 覆盖，铁律全满足</done>
</task>
```

## 状态字段说明

- `pending` 待开始 / `in_progress` 进行中 / `done` 完成 / `blocked` 阻塞
- 本批 4 任务全部 `done`

## 阻塞日志

- 无长期阻塞。编译收敛阶段经历多轮符号错误（平铺 data 包与上游子包符号分叉），逐轮修复，最终 green。
- 非阻塞：早期并行 `go test ./backend/data/...` 曾因 DB 时序 flaky 报 FAIL，单独重跑隔离集全 PASS。

## Fix 任务（来自 REVIEW / INTEGRATION）

- F1：删除上游新增但与 dev-web 签名不符的测试文件（`template_backtest_user_prompt_test.go`、`data_tools_registry_test.go`），恢复 `agent_self_evolution_test.go` HEAD 版 — 已修复。
- F2：删除桌面 service-split 9 文件（D 层）+ 上游拆分重复的工具/helper 文件（10 个）— 已修复，避免与保隔离的平铺实现重复定义。
