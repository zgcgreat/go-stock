package agent

import (
	"strings"
	"testing"
)

// sandbox_readonly_043_guard_test.go — 043 Wave4 沙箱只读决策守卫。
// 锁定「Web 运行时默认只读 + env 逃生阀 + 桌面端维持原行为」，
// 防止后续改动把 Web 端 shell 恢复成默认可写（多用户越权风险）。

func TestSandboxReadonly043Guard(t *testing.T) {
	src := stripGoComments043(readSrc043(t, "agent.go"))

	// Web 运行时判定必须参与只读决策
	if !strings.Contains(src, "if data.IsWebRuntime() {") {
		t.Fatal("shell 只读判定必须区分 Web 运行时（Web 默认只读）")
	}
	// 只读能力锚点：WithReadOnly 必须被调用
	if !strings.Contains(src, "streamingShell = streamingShell.WithReadOnly()") {
		t.Fatal("必须调用 WithReadOnly() 启用只读 shell")
	}
	// 逃生阀：Web 下 GO_STOCK_SHELL_READONLY=0/false 可关闭
	if !strings.Contains(src, `readonlyEnv != "0"`) {
		t.Fatal("Web 只读必须保留 GO_STOCK_SHELL_READONLY=0 逃生阀")
	}
}
