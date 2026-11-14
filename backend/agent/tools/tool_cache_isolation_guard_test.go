package tools

import (
	"os"
	"strings"
	"testing"
)

// 032 批次：Agent 工具**结果缓存**的用户隔离守卫。
//
// 背景
// ----
// 014 批次 F14 的守卫（tool_isolation_guard_test.go）保证了「工具的数据层查询按 userID 隔离」，
// 但**没有覆盖缓存层**：工具结果缓存的 key 原本是「工具名|参数JSON」，**不含 userID**。
//
// 于是出现这一类漏洞：
//   - 工具本身正确：data 层走 ApplyUserFilter，只返回本用户数据；
//   - 但用户 A 调用过一次后，结果进了缓存；
//   - 用户 B 用**同样的参数**再调一次 → **命中 A 的缓存条目** → 直接拿到 A 的私有数据。
//
// 实测受影响的 6 个工具（TTL>0 且返回值含用户私有数据）：
//   GetFollowedStocks / GetDailyOperationPlanList / GetTradingRecordList /
//   GetTradingRecordStatistics / ListPromptTemplates / GetPromptTemplate
//
// 修法：这些工具的缓存 key 额外插入 userID 隔离段（privateCacheScopeTools +
// buildCacheKey），全局共享工具**不加**该段（否则公共数据按用户各存一份，内存 ×N）。
//
// 本守卫固化两条不变量：
//   1. mustPassUserIDTools 里凡是 TTL>0（会进缓存）的工具，**必须**在 privateCacheScopeTools 里；
//   2. privateCacheScopeTools 里的每个工具，其 handler **必须**引用 agentUserID(ctx)。
//
// 这样今后新增私有工具、或把某个私有工具的 TTL 从 0 调成 >0，都会被测试直接拦下。

// TestPrivateCachedToolsMustScopeUserIDInCacheKey 不变量 1：
// 「按 userID 隔离的工具」中，只要 TTL>0（会进缓存），就必须在缓存隔离名单里。
func TestPrivateCachedToolsMustScopeUserIDInCacheKey(t *testing.T) {
	for _, name := range mustPassUserIDTools {
		if cacheTTLForTool(name) <= 0 {
			continue // 不缓存 → 无跨用户串味风险，无需隔离
		}
		if !isPrivateCacheScopedTool(name) {
			t.Errorf("工具 %s 返回用户私有数据且 TTL=%d（会进缓存），但未列入 privateCacheScopeTools"+
				" → 缓存 key 不含 userID，用户 B 会命中用户 A 的缓存结果（跨用户串味）",
				name, cacheTTLForTool(name))
		}
	}
}

// TestPrivateCacheScopedToolsMustReferenceUserID 不变量 2：
// 缓存隔离名单里的工具，handler 必须真正使用 agentUserID(ctx) 取归属。
func TestPrivateCacheScopedToolsMustReferenceUserID(t *testing.T) {
	src := readToolSource(t)
	for name := range privateCacheScopeTools {
		block, _, ok := toolBlock(src, name)
		if !ok {
			t.Errorf("缓存隔离名单中的工具 %s 未找到定义块（工具被重命名/删除？需同步名单）", name)
			continue
		}
		if !strings.Contains(block, "agentUserID(ctx)") {
			t.Errorf("缓存隔离名单中的工具 %s 的 handler 未引用 agentUserID(ctx) → "+
				"数据层可能未按用户隔离，缓存隔离也无从谈起", name)
		}
	}
}

// TestPrivateCacheScopeToolsAreCached 不变量 3（名单自身的一致性）：
// 名单里的工具必须真的 TTL>0。若某工具已改回不缓存，应从名单移除，
// 避免名单与实际配置漂移（漂移会让守卫失去判别力）。
func TestPrivateCacheScopeToolsAreCached(t *testing.T) {
	for name := range privateCacheScopeTools {
		if cacheTTLForTool(name) <= 0 {
			t.Errorf("privateCacheScopeTools 中的 %s 当前 TTL=%d（不缓存），"+
				"应从名单移除，避免名单与实际配置漂移", name, cacheTTLForTool(name))
		}
	}
}

// TestCacheKeySeparatesUsers 行为级断言：
// 同一工具、同一参数、不同用户 → 缓存 key 必须不同，且读写不互相命中。
// 同时验证全局共享工具的 key **不**因用户而变（避免公共数据按用户各存一份，内存 ×N）。
func TestCacheKeySeparatesUsers(t *testing.T) {
	const privateTool = "GetTradingRecordList"
	const sharedTool = "GetStockInfo"
	args := `{"page":1}`

	keyA := buildCacheKey(privateTool, 1, args)
	keyB := buildCacheKey(privateTool, 2, args)
	if keyA == keyB {
		t.Fatalf("私有工具 %s 的缓存 key 未按用户区分：A=%q B=%q", privateTool, keyA, keyB)
	}

	sharedA := buildCacheKey(sharedTool, 1, args)
	sharedB := buildCacheKey(sharedTool, 2, args)
	if sharedA != sharedB {
		t.Errorf("全局共享工具 %s 的缓存 key 不应因用户而变（会造成公共数据按用户各存一份）：%q vs %q",
			sharedTool, sharedA, sharedB)
	}

	// 桌面端 userID=0 必须是独立且稳定的段
	desktop := buildCacheKey(privateTool, 0, args)
	if desktop == keyA || desktop == keyB {
		t.Errorf("桌面端 userID=0 的缓存 key 与 Web 用户冲突：%q", desktop)
	}
	if buildCacheKey(privateTool, 0, args) != desktop {
		t.Errorf("桌面端缓存 key 不稳定")
	}
}

// TestCacheReadWriteIsolatedByUser 行为级断言（缓存层真隔离）：
// 用户 A 写入缓存后，用户 B 用同参数读取**必须拿不到**。
func TestCacheReadWriteIsolatedByUser(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()

	const toolName = "GetTradingRecordList"
	const argsJSON = `{"page":1}`

	setCachedToolResult(toolName, 1, argsJSON, "用户A的私有交易记录")

	if got, ok := getCachedToolResult(toolName, 1, argsJSON); !ok || got != "用户A的私有交易记录" {
		t.Fatalf("用户 A 未命中自己的缓存条目：ok=%v got=%q", ok, got)
	}
	if got, ok := getCachedToolResult(toolName, 2, argsJSON); ok {
		t.Errorf("用户 B 命中了用户 A 的缓存条目（跨用户串味）：got=%q", got)
	}
	if got, ok := getCachedToolResult(toolName, 0, argsJSON); ok {
		t.Errorf("桌面端（userID=0）命中了用户 A 的缓存条目：got=%q", got)
	}
}

// TestCacheKeyContainsUserSegment 断言私有工具的 key 里确实带上了用户段，
// 且段内容与用户 ID 对应（防止有人改回裸数字格式后与参数 JSON 混淆）。
func TestCacheKeyContainsUserSegment(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()

	const toolName = "ListPromptTemplates"
	const argsJSON = `{"name":"x"}`

	setCachedToolResult(toolName, 42, argsJSON, "用户42的提示词")
	key := buildCacheKey(toolName, 42, argsJSON)
	if !strings.Contains(key, "u:42") {
		t.Errorf("私有工具缓存 key 未包含用户段：%q", key)
	}
	if _, ok := getCachedToolResult(toolName, 43, argsJSON); ok {
		t.Errorf("用户 43 命中了用户 42 的缓存条目")
	}
}

// TestBuildCacheKeyGlobalToolUnchanged 保证全局共享工具的 key 格式与 032 之前完全一致
// （"<工具名>|<参数>"），避免历史缓存条目失效导致命中率骤降。
func TestBuildCacheKeyGlobalToolUnchanged(t *testing.T) {
	key := buildCacheKey("GetStockInfo", 0, `{"stockCode":"600519"}`)
	want := `GetStockInfo|{"stockCode":"600519"}`
	if key != want {
		t.Errorf("全局工具缓存 key 格式发生变化：got=%q want=%q", key, want)
	}
}

// TestPrivateCacheScopeToolsTableNotEmpty 防止名单被误清空（空名单会让守卫恒真）。
func TestPrivateCacheScopeToolsTableNotEmpty(t *testing.T) {
	if len(privateCacheScopeTools) == 0 {
		t.Fatalf("privateCacheScopeTools 为空 —— 缓存隔离名单被误清空，守卫将失去判别力")
	}
}

// TestCacheCallSitesPassUserID 断言缓存读写调用点**必须**传 agentUserID(ctx)。
//
// 032 批次负向验证实测：只改 buildCacheKey（加隔离段）还不够 ——
// 若调用点硬编码 userID=0，所有用户的 key 都会退化成同一段，隔离照样被击穿，
// 而上面几条基于函数的断言**仍然全绿**（假绿）。
// 因此必须单独锁死调用点。
func TestCacheCallSitesPassUserID(t *testing.T) {
	b, err := os.ReadFile(toolSourceFile)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", toolSourceFile, err)
	}
	src := string(b)

	for _, call := range []string{"getCachedToolResult(", "setCachedToolResult("} {
		idx := 0
		found := 0
		for {
			i := strings.Index(src[idx:], call)
			if i < 0 {
				break
			}
			i += idx
			idx = i + len(call)
			// 跳过函数定义处（定义在 data_tools_cache.go，不在本文件，
			// 但防御性处理同名出现）
			start := strings.Index(src[:i], "\n")
			_ = start
			lineEnd := strings.Index(src[i:], "\n")
			if lineEnd < 0 {
				lineEnd = len(src) - i
			}
			line := src[i : i+lineEnd]
			// 调用点必须含 agentUserID(ctx)
			if !strings.Contains(line, "agentUserID(ctx)") {
				t.Errorf("缓存调用点未传 agentUserID(ctx) → 隔离失效：%s", strings.TrimSpace(line))
			}
			found++
		}
		if found == 0 {
			t.Errorf("未找到缓存调用点 %s（函数被重命名？守卫需同步）", call)
		}
	}
}

// 防止 os 导入被误删（本文件依赖 readToolSource 所在包的 os 使用）——
// 该断言用编译期保证：若上方 import 变化，本文件会编译失败。
var _ = os.Getenv
