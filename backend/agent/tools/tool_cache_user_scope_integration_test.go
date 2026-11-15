package tools

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/schema"
)

// 032 批次：**缓存层**跨用户串味的集成测试（真实走 InvokableRun 链路）。
//
// 为什么需要这层测试：
// 静态守卫只能证明「代码里写了 agentUserID(ctx)」，不能证明「运行时真的按用户隔离」。
// 本测试构造两个**不同 userID 的 ctx**，调用同一个私有工具两次，
// 断言第二次（另一个用户）拿到的是自己的数据，而不是第一个用户的缓存结果。
//
// ⚠️ 工具实现是进程级单例（staticToolsOnce），因此这里用**注入式 handler** 构造
// 一个临时的 DataToolWrapper，模拟「私有工具」的读写路径 ——
// 这样既能验证 InvokableRun 的缓存读写逻辑，又不依赖真实数据库。

// newFakePrivateTool 构造一个模拟「用户私有工具」的 wrapper：
// 返回值里带上调用者的 userID，用于观察缓存是否串味。
func newFakePrivateTool(calls *int) *DataToolWrapper {
	return NewDataToolWrapperWithCtx(
		"GetTradingRecordList", // 用真实私有工具名，确保命中 privateCacheScopeTools
		"测试用私有工具",
		map[string]*schema.ParameterInfo{},
		func(ctx context.Context, args string) (string, error) {
			(*calls)++
			return "uid=" + itoa(agentUserID(ctx)), nil
		},
	)
}

func itoa(v uint) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// TestInvokableRunCacheDoesNotLeakAcrossUsers 核心断言：
// 用户 1 调用私有工具 → 用户 2 用**同参数**调用 → 必须执行 handler
// 并拿到自己的结果（不能命中用户 1 的缓存条目 / 不能跨用户串味）。
//
// ⚠️ 034 批次语义更新：私有读工具自 034 起**一律不缓存**（外部写入口不可枚举，
// 见 data_tools_cache.go 名单注释），因此「用户 1 二次调用应命中自己的缓存」
// 这条实现细节断言已改为「每次都重新执行 handler 且结果仍按用户正确」。
// **核心隔离断言 `r2 == "uid=2"` 与 `r1b == "uid=1"` 原样保留**，没有放宽。
func TestInvokableRunCacheDoesNotLeakAcrossUsers(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()

	calls := 0
	tl := newFakePrivateTool(&calls)
	args := `{"page":1}`

	ctx1 := WithAgentMeta(context.Background(), AgentMeta{UserID: 1})
	ctx2 := WithAgentMeta(context.Background(), AgentMeta{UserID: 2})

	r1, err := tl.InvokableRun(ctx1, args)
	if err != nil {
		t.Fatalf("用户 1 调用失败: %v", err)
	}
	if r1 != "uid=1" {
		t.Fatalf("用户 1 应拿到自己的结果，实际=%q", r1)
	}

	// 用户 2 用完全相同的参数调用
	r2, err := tl.InvokableRun(ctx2, args)
	if err != nil {
		t.Fatalf("用户 2 调用失败: %v", err)
	}
	if r2 != "uid=2" {
		t.Fatalf("用户 2 命中了他人缓存（跨用户串味）：实际=%q，期望=%q", r2, "uid=2")
	}
	if calls != 2 {
		t.Errorf("用户 2 应重新执行 handler（未命中缓存），实际 handler 调用次数=%d", calls)
	}

	// 用户 1 再调用一次 → 结果必须仍是自己的（034 起不缓存，handler 每次都执行）
	r1b, err := tl.InvokableRun(ctx1, args)
	if err != nil {
		t.Fatalf("用户 1 二次调用失败: %v", err)
	}
	if r1b != "uid=1" {
		t.Errorf("用户 1 二次调用结果错误：%q", r1b)
	}
	if calls != 3 {
		t.Errorf("034 起私有工具不缓存，3 次调用都应真正执行 handler，实际=%d", calls)
	}
}

// TestInvokableRunGlobalToolCacheShared 断言全局共享工具的缓存**仍然跨用户复用**
// （本批修复不得让公共行情缓存命中率崩塌）。
func TestInvokableRunGlobalToolCacheShared(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()

	calls := 0
	// 用一个全局共享工具名（不在 privateCacheScopeTools 里）
	tl := NewDataToolWrapperWithCtx(
		"GetStockInfo",
		"测试用全局工具",
		map[string]*schema.ParameterInfo{},
		func(ctx context.Context, args string) (string, error) {
			calls++
			return "public", nil
		},
	)
	args := `{"stockCode":"600519"}`

	ctx1 := WithAgentMeta(context.Background(), AgentMeta{UserID: 1})
	ctx2 := WithAgentMeta(context.Background(), AgentMeta{UserID: 2})

	if _, err := tl.InvokableRun(ctx1, args); err != nil {
		t.Fatalf("用户 1 调用失败: %v", err)
	}
	if _, err := tl.InvokableRun(ctx2, args); err != nil {
		t.Fatalf("用户 2 调用失败: %v", err)
	}
	if calls != 1 {
		t.Errorf("全局共享工具的缓存应跨用户复用，handler 调用次数应为 1，实际=%d", calls)
	}
}

// TestInvokableRunDesktopSharesCache 断言桌面端（userID=0）的单用户语义不变：
// 同一会话多次调用结果稳定且都归属 uid=0。
// ⚠️ 034 批次：私有工具不缓存后，「应命中缓存（handler 1 次）」改为
// 「每次都执行 handler 且结果稳定」—— 核心语义（单用户域、结果正确）不变。
func TestInvokableRunDesktopSharesCache(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()

	calls := 0
	tl := newFakePrivateTool(&calls)
	args := `{"page":1}`

	ctx0 := WithAgentMeta(context.Background(), AgentMeta{UserID: 0})
	r1, _ := tl.InvokableRun(ctx0, args)
	r2, _ := tl.InvokableRun(ctx0, args)
	if r1 != "uid=0" || r2 != "uid=0" {
		t.Fatalf("桌面端结果异常：%q / %q", r1, r2)
	}
	if calls != 2 {
		t.Errorf("034 起私有工具不缓存，2 次调用都应执行 handler，实际=%d", calls)
	}
}
