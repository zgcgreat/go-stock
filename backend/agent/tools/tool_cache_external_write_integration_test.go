package tools

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/schema"
)

// 034 批次：**外部写入口**的缓存可见性集成测试（真实走 InvokableRun 链路）。
//
// 背景（033 已知限制）：033 的 epoch 只在 InvokableRun 里写工具成功时 bump，
// 但生产环境的私有数据至少还有三套写入口完全不经过 InvokableRun：
//   1. Web HTTP handler → backend/services → backend/data（9+ 个 handler，多层转发）
//   2. backend/data/tool_*.go 的 OpenAI 直连工具链（openai_tools.go:870 注册调用）
//   3. 定时任务 / 后台 goroutine / 跨进程实例 / 运维直改 DB
// 这些写入口都无法通知进程内的 privateCacheEpoch，因此 60s（提示词 300s）内
// Agent 的私有读工具会命中旧缓存，返回陈旧数据。
//
// 这里用注入式同名 wrapper 复现：handler 读一个可变变量模拟「数据库当前值」，
// 直接修改该变量模拟「外部入口写库」（不经过 InvokableRun）。
// 修复前测试应全部变红 —— 这是确定性证据，不是理论推演。

func newExternalSourceReadTool(name string, source *string, calls *int) *DataToolWrapper {
	return NewDataToolWrapper(
		name,
		"034 测试用私有读工具",
		map[string]*schema.ParameterInfo{},
		func(args string) (string, error) {
			*calls++
			return *source, nil
		},
	)
}

// externalWritePrivateTools 覆盖 032 定性的全部 6 个私有读工具。
// ⚠️ GetFollowedStocks 的 TTL 来自 GroupBase 组默认（60s），不在精确表里 ——
// 只改精确表是漏的，守卫必须同时锁住「组默认也不会让它进缓存」。
var externalWritePrivateTools = []string{
	"GetFollowedStocks",
	"GetDailyOperationPlanList",
	"GetTradingRecordList",
	"GetTradingRecordStatistics",
	"ListPromptTemplates",
	"GetPromptTemplate",
}

// TestExternalWriteMustBeVisibleToPrivateReadTools 修复前：
// 外部入口写库后，6 个私有读工具全部命中旧缓存 → 返回 V1（陈旧）。
func TestExternalWriteMustBeVisibleToPrivateReadTools(t *testing.T) {
	for _, name := range externalWritePrivateTools {
		name := name
		t.Run(name, func(t *testing.T) {
			resetToolResultCache()
			defer resetToolResultCache()

			source := "V1"
			calls := 0
			tool := newExternalSourceReadTool(name, &source, &calls)
			ctx := WithAgentMeta(context.Background(), AgentMeta{UserID: 7})
			args := `{"page":1}`

			before, err := tool.InvokableRun(ctx, args)
			if err != nil {
				t.Fatalf("写前读取失败: %v", err)
			}
			if before != "V1" {
				t.Fatalf("写前应读到 V1，实际=%q", before)
			}

			// 模拟 Web UI / data 工具链 / 定时任务 / 其它进程写库：
			// 只改数据源，不经过 InvokableRun，因此 epoch 不会 bump。
			source = "V2"

			after, err := tool.InvokableRun(ctx, args)
			if err != nil {
				t.Fatalf("外部写入后读取失败: %v", err)
			}
			if after != "V2" {
				t.Fatalf("外部写入后私有读工具仍返回陈旧缓存 %q（期望 V2）；"+
					"说明缓存无法感知非 InvokableRun 的写入口", after)
			}
			if calls != 2 {
				t.Fatalf("外部写入后应重新执行 handler，实际共执行 %d 次", calls)
			}
		})
	}
}

// TestExternalWriteDoesNotBreakUserIsolation 基线（032 边界）：
// 外部写入后重新执行 handler 仍按 ctx 的 userID 取数，不能因为不缓存而串味。
func TestExternalWriteDoesNotBreakUserIsolation(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()

	calls := 0
	tool := NewDataToolWrapperWithCtx(
		"GetTradingRecordList",
		"034 测试用私有读工具（带 ctx）",
		map[string]*schema.ParameterInfo{},
		func(ctx context.Context, args string) (string, error) {
			calls++
			return "uid=" + uintToStr(agentUserID(ctx)), nil
		},
	)
	args := `{"page":1}`
	a := WithAgentMeta(context.Background(), AgentMeta{UserID: 3})
	b := WithAgentMeta(context.Background(), AgentMeta{UserID: 4})

	r1, _ := tool.InvokableRun(a, args)
	r2, _ := tool.InvokableRun(b, args)
	r3, _ := tool.InvokableRun(a, args)
	if r1 != "uid=3" || r2 != "uid=4" || r3 != "uid=3" {
		t.Fatalf("用户隔离被破坏: %q / %q / %q", r1, r2, r3)
	}
	if calls != 3 {
		t.Fatalf("不缓存后每次都应真正执行 handler，实际 %d 次", calls)
	}
}

// TestExternalWriteGlobalToolStillCached 基线（032 铁律）：
// 全局共享工具仍应跨调用复用缓存，不能被 034 一并关掉。
func TestExternalWriteGlobalToolStillCached(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()

	calls := 0
	tool := NewDataToolWrapper(
		"GetStockOrgBasicInfo", // TTL=3600，全局共享
		"034 测试用全局工具",
		map[string]*schema.ParameterInfo{},
		func(args string) (string, error) {
			calls++
			return "F10固定内容", nil
		},
	)
	ctx := WithAgentMeta(context.Background(), AgentMeta{UserID: 7})
	args := `{"code":"600519"}`
	if _, err := tool.InvokableRun(ctx, args); err != nil {
		t.Fatalf("首次调用失败: %v", err)
	}
	if _, err := tool.InvokableRun(ctx, args); err != nil {
		t.Fatalf("二次调用失败: %v", err)
	}
	if calls != 1 {
		t.Fatalf("全局共享工具应仍命中缓存（handler 1 次），实际 %d 次", calls)
	}
}

func uintToStr(v uint) string {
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
