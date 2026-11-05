//go:build baseline

// cases_baseline.go —— 「修复前基线」构建下的用例占位。
//
// 跑基线时（-tags baseline），修复批次新增的导出符号不存在，
// cases_new.go 被编译期排除；这里给出等价的 SKIP 说明，保证：
//   - 同一份用例清单在基线与修复后**逐条可比**；
//   - 基线报告里这两条明确标注「符号在修复后才引入，无法在基线上验证」，
//     而不是悄悄消失（悄悄消失会让覆盖率统计失真）。
package main

// baselineBuild 标记当前是基线构建。
const baselineBuild = true

// newSymbolCases 返回基线构建下的占位用例。
func newSymbolCases() []Case {
	return []Case{
		{
			ID:    "IV-22",
			AC:    "AC-25",
			Title: "清洗命令默认 dry-run 且零写入",
			Run: func(e *env) (string, error) {
				return "", errSkip("清洗核心（data.PlanUserIsolationCleanup）是 014 批次新增符号，基线版本不存在，无法在基线上验证")
			},
		},
		{
			ID:    "IV-23",
			AC:    "AC-28",
			Title: "文件型存储按 userID 分目录并隔离",
			Run: func(e *env) (string, error) {
				return "", errSkip("按 userID 分目录（agent.UserRootDir）是 014 批次新增符号，基线版本不存在，无法在基线上验证")
			},
		},
	}
}
