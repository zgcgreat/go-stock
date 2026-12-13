package data

import (
	"os"
	"testing"
)

// web_runtime_test.go — 043 Wave4 Web 运行时标识测试。
// 锁定 SetWebRuntime / IsWebRuntime 语义：Web 入口显式 true，桌面默认 false。
// Phase6 Y1：不做环境变量兜底，桌面残留 GO_STOCK_WEB_PORT 不得被误判为 Web。

func TestWebRuntimeFlag043(t *testing.T) {
	// 保存并恢复现场，避免污染其他测试
	oldFlag := webRuntime
	oldPort := os.Getenv("GO_STOCK_WEB_PORT")
	defer func() {
		appCtxMu.Lock()
		webRuntime = oldFlag
		appCtxMu.Unlock()
		_ = os.Setenv("GO_STOCK_WEB_PORT", oldPort)
	}()

	// 1. 显式 setter
	SetWebRuntime(true)
	if !IsWebRuntime() {
		t.Fatal("SetWebRuntime(true) 后 IsWebRuntime 必须为 true")
	}
	SetWebRuntime(false)
	if IsWebRuntime() {
		t.Fatal("SetWebRuntime(false) 后 IsWebRuntime 必须为 false（桌面）")
	}

	// 2. Phase6 Y1：即使桌面进程残留 GO_STOCK_WEB_PORT，也不得误判为 Web
	_ = os.Setenv("GO_STOCK_WEB_PORT", "8080")
	if IsWebRuntime() {
		t.Fatal("桌面残留 GO_STOCK_WEB_PORT 不得被误判为 Web（桌面零影响铁律）")
	}
	_ = os.Unsetenv("GO_STOCK_WEB_PORT")
}
