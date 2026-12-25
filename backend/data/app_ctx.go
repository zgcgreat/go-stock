package data

import (
	"context"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// @Author spark
// @Date 2026/7/11
// @Desc 全局 Wails 应用上下文，供 AI 工具 handler（Path A 的 OpenAi.ctx 和 Path B 的 eino wrapper）
//       在修改分组/概念后向前端推送 stockDataChanged 事件，触发前端刷新 codeToConceptNames / codeToGroupNames 缓存。
//       app_windows.go / app_linux.go / app_darwin.go 在 startup 中调用 SetAppCtx(ctx) 设置。
// -----------------------------------------------------------------------------------

var (
	appCtx   context.Context
	appCtxMu sync.RWMutex

	// webRuntime Web 服务器运行时标识（Web 入口显式设置；桌面端为 false）。
	// 用于 DeepAgents shell 默认只读等「仅 Web 多用户环境需要」的收紧策略。
	webRuntime bool

	// eventSink Web 模式事件出口（由 webserver 注入，转发到 SSE 事件总线）。
	// 桌面端 appCtx 非空时仍走 Wails runtime.EventsEmit，不经过此出口。
	eventSink func(event string, payload any)
)

// SetWebRuntime 由 web/main.go 在启动时调用，标识当前进程为 Web 服务器。
// 桌面端不调用，保持 false，避免影响桌面既有行为。
func SetWebRuntime(v bool) {
	appCtxMu.Lock()
	webRuntime = v
	appCtxMu.Unlock()
}

// IsWebRuntime 判断是否运行在 Web 服务器进程。
// 043 Phase6 Y1：只用显式 setter 判定，不做环境变量兜底——
// 桌面进程若残留 GO_STOCK_WEB_PORT 环境变量会被误判为 Web，导致 shell 静默只读，
// 违反「桌面零影响」铁律。Web 入口 web/main.go 已显式调用 SetWebRuntime(true)。
func IsWebRuntime() bool {
	appCtxMu.RLock()
	v := webRuntime
	appCtxMu.RUnlock()
	return v
}

// SetAppCtx 设置全局 Wails 应用上下文（app startup 时调用）
func SetAppCtx(ctx context.Context) {
	appCtxMu.Lock()
	appCtx = ctx
	appCtxMu.Unlock()
}

// EmitStockDataChanged 向前端推送「股票数据已变更」事件，触发前端刷新分组/概念缓存。
// 安全调用：ctx 缺失或不携带 wails events 句柄时静默跳过（Web 端、测试环境、启动早期）。
// 异步 emit 避免阻塞工具 handler。
func EmitStockDataChanged() {
	appCtxMu.RLock()
	ctx := appCtx
	appCtxMu.RUnlock()
	SafeEventsEmit(ctx, "stockDataChanged", "")
}

// SetEventSink 设置 Web 模式事件出口（由 webserver 启动时注入，转发到 SSE 事件总线）。
func SetEventSink(fn func(event string, payload any)) {
	appCtxMu.Lock()
	eventSink = fn
	appCtxMu.Unlock()
}

// EmitEvent 向前端推送通用 Wails 事件（同步 emit 保证推送顺序，如行情逐笔推送）。
// 桌面端走 Wails runtime；Web 端 appCtx 为空时转发到 eventSink（SSE）；两者都未设置时静默跳过。
func EmitEvent(event string, payload any) {
	appCtxMu.RLock()
	ctx := appCtx
	sink := eventSink
	appCtxMu.RUnlock()
	if ctx != nil {
		runtime.EventsEmit(ctx, event, payload)
		return
	}
	if sink != nil {
		sink(event, payload)
	}
}
