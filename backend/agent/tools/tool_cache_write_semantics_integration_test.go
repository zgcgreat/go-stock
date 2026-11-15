package tools

import (
	"context"
	"strconv"
	"testing"

	"github.com/cloudwego/eino/schema"
)

// 033 批次：**缓存层写语义**的集成测试（真实走 InvokableRun 链路）。
//
// 为什么需要这层测试：静态守卫只能证明「配置表里写了某个 TTL」，
// 不能证明「运行时写操作真的每次都执行、写之后读缓存真的失效」。
// 这里用注入式 handler 构造与真实工具**同名**的 DataToolWrapper，
// 使 cacheTTLForTool / privateCacheScopeTools 命中真实配置，
// 同时不触发真实副作用（不真的发钉钉/飞书消息、不真的写库）。
//
// 三个断言分别锁住：
//  1. 写工具不能被缓存（相邻两次同参数调用必须都执行 handler）
//  2. 写工具成功后，用户私有读工具的陈旧缓存必须失效
//  3. 全局共享工具的缓存不因写操作而失效（032 的 key 不变铁律不能被破坏）

func newCountingWriteTool(name string, calls *int) *DataToolWrapper {
	return NewDataToolWrapper(
		name,
		"033 测试用写工具",
		map[string]*schema.ParameterInfo{},
		func(args string) (string, error) {
			*calls++
			return "sent#" + strconv.Itoa(*calls), nil
		},
	)
}

func newFakePrivateReadTool(name string, value *string, calls *int) *DataToolWrapper {
	return NewDataToolWrapper(
		name,
		"033 测试用私有读工具",
		map[string]*schema.ParameterInfo{},
		func(args string) (string, error) {
			*calls++
			return *value, nil
		},
	)
}

// TestWriteToolMustNeverBeCached 修复前：SendDingDingMessage 继承 GroupBase:60，
// 第二次同参数调用直接命中缓存 → handler 只执行 1 次 → 消息静默不发送。
func TestWriteToolMustNeverBeCached(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()

	calls := 0
	tl := newCountingWriteTool("SendDingDingMessage", &calls)
	ctx := WithAgentMeta(context.Background(), AgentMeta{UserID: 7})
	args := `{"message":"同一条消息"}`

	r1, err := tl.InvokableRun(ctx, args)
	if err != nil {
		t.Fatalf("第一次调用失败: %v", err)
	}
	r2, err := tl.InvokableRun(ctx, args)
	if err != nil {
		t.Fatalf("第二次调用失败: %v", err)
	}
	if calls != 2 {
		t.Fatalf("写工具相邻两次同参数调用都必须真正执行 handler，实际执行 %d 次（缓存命中会让副作用丢失）", calls)
	}
	if r2 == r1 {
		t.Fatalf("两次调用都执行了 handler，但返回值相同 %q —— 请检查计数器实现", r1)
	}
}

// TestWriteMustInvalidatePrivateReadCache 修复前：写工具执行后私有读缓存仍是旧值，
// 最长 300s（ListPromptTemplates）内 Agent 读到陈旧数据。
func TestWriteMustInvalidatePrivateReadCache(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()

	value := "模板列表V1"
	readCalls, writeCalls := 0, 0
	read := newFakePrivateReadTool("ListPromptTemplates", &value, &readCalls)
	ctx := WithAgentMeta(context.Background(), AgentMeta{UserID: 7})
	args := `{"type":"all"}`

	before, err := read.InvokableRun(ctx, args)
	if err != nil {
		t.Fatalf("写前读取失败: %v", err)
	}
	if before != "模板列表V1" {
		t.Fatalf("写前应读到 V1，实际=%q", before)
	}

	// 模拟写工具：改数据源 + 成功返回
	write := NewDataToolWrapper(
		"SavePromptTemplate",
		"033 测试用写工具（保存模板）",
		map[string]*schema.ParameterInfo{},
		func(args string) (string, error) {
			writeCalls++
			value = "模板列表V2"
			return "保存成功", nil
		},
	)
	if _, err := write.InvokableRun(ctx, `{"name":"x"}`); err != nil {
		t.Fatalf("写工具调用失败: %v", err)
	}
	if writeCalls != 1 {
		t.Fatalf("写工具应执行 1 次，实际 %d 次", writeCalls)
	}

	after, err := read.InvokableRun(ctx, args)
	if err != nil {
		t.Fatalf("写后读取失败: %v", err)
	}
	if after != "模板列表V2" {
		t.Fatalf("写操作后私有读工具仍返回陈旧缓存 %q（期望重新执行 handler 拿到 V2）", after)
	}
	if readCalls != 2 {
		t.Fatalf("写后读工具应重新执行 handler，实际共执行 %d 次", readCalls)
	}
}

// TestWriteDoesNotInvalidateGlobalSharedToolCache 写操作不能把全局共享工具的
// 缓存一起清掉（032 铁律：全局工具 key 格式不变、公共数据仍跨用户复用）。
func TestWriteDoesNotInvalidateGlobalSharedToolCache(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()

	globalCalls := 0
	global := NewDataToolWrapper(
		"GetStockOrgBasicInfo", // TTL=3600，全局共享
		"033 测试用全局工具",
		map[string]*schema.ParameterInfo{},
		func(args string) (string, error) {
			globalCalls++
			return "F10固定内容", nil
		},
	)
	ctx := WithAgentMeta(context.Background(), AgentMeta{UserID: 7})
	args := `{"code":"600519"}`

	if _, err := global.InvokableRun(ctx, args); err != nil {
		t.Fatalf("全局工具首次调用失败: %v", err)
	}
	writeCalls := 0
	write := NewDataToolWrapper(
		"SavePromptTemplate",
		"033 测试用写工具",
		map[string]*schema.ParameterInfo{},
		func(args string) (string, error) {
			writeCalls++
			return "ok", nil
		},
	)
	if _, err := write.InvokableRun(ctx, `{"name":"x"}`); err != nil {
		t.Fatalf("写工具调用失败: %v", err)
	}
	if _, err := global.InvokableRun(ctx, args); err != nil {
		t.Fatalf("全局工具二次调用失败: %v", err)
	}
	if globalCalls != 1 {
		t.Fatalf("写操作不应使全局共享工具缓存失效，期望 handler 执行 1 次，实际 %d 次", globalCalls)
	}
}
