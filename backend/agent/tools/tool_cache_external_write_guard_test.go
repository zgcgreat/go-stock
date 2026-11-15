package tools

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// 034 批次：私有读工具「不缓存」的 Go 守卫。
//
// 覆盖完整失效面（L-70）：
//   - 实现层：cacheTTLForTool 里是否有硬闸、是否早于精确表与组默认
//   - 配置层：精确表不得残留 6 个私有工具的 TTL 行（避免「配了却不生效」）
//   - 名单层：名单恰为 6 个且与源文件集合差一致（防漂移 / 防新增工具漏配）
//   - 调用层：全局共享工具的 TTL 与 key 格式不能被一并改掉
//   - 测试资产层：外部写入集成测试必须覆盖全部 6 个工具
//
// 所有源码提取都带 G00 非空自检 —— 提取失败当失败，不允许「空串→断言恒真」。

const cacheSourceFile = "data_tools_cache.go"

func readCacheSource(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(cacheSourceFile)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", cacheSourceFile, err)
	}
	if len(b) < 1000 {
		t.Fatalf("%s 内容异常短（len=%d），G00 提取非空自检失败", cacheSourceFile, len(b))
	}
	return string(b)
}

// toolBodyOf 从源码里提取指定函数的函数体（到下一个 \n} 为止）。
// 提取失败返回 "" —— 调用方必须把它当失败处理。
func toolBodyOf(src, signature string) string {
	start := strings.Index(src, signature)
	if start < 0 {
		return ""
	}
	end := strings.Index(src[start:], "\n}")
	if end < 0 {
		return ""
	}
	return src[start : start+end]
}

// stripGoComments 剥掉整行注释，避免注释里提到函数名造成假 PASS。
func stripGoComments(src string) string {
	var b strings.Builder
	for _, l := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "//") {
			continue
		}
		b.WriteString(l)
		b.WriteByte('\n')
	}
	return b.String()
}

// externalWriteSixTools 是 032 定性、034 收口的 6 个私有读工具。
var externalWriteSixTools = []string{
	"GetFollowedStocks",
	"GetDailyOperationPlanList",
	"GetTradingRecordList",
	"GetTradingRecordStatistics",
	"ListPromptTemplates",
	"GetPromptTemplate",
}

// TestPrivateReadToolsAllHaveZeroTTL 6 个私有读工具必须 TTL=0。
// ⚠️ GetFollowedStocks 的 TTL 原本来自 GroupBase 组默认 60s，
// 只改精确表是漏的 —— 本用例直接调 cacheTTLForTool，覆盖三级查找的最终结果。
func TestPrivateReadToolsAllHaveZeroTTL(t *testing.T) {
	for _, name := range externalWriteSixTools {
		if got := cacheTTLForTool(name); got != 0 {
			t.Errorf("私有读工具 %s 的 TTL=%d，034 起必须为 0；外部写入口不可枚举，"+
				"缓存会读到陈旧值", name, got)
		}
	}
}

// TestPrivateReadHardGuardInCacheTTLForTool 锁死实现层：
// 硬闸必须存在于 cacheTTLForTool 函数体内，且位于精确表与组默认查找之前。
// 防止有人「只把精确表 6 行删掉」就以为修好了 —— 组默认工具会立刻复发。
func TestPrivateReadHardGuardInCacheTTLForTool(t *testing.T) {
	body := stripGoComments(toolBodyOf(readCacheSource(t), "func cacheTTLForTool("))
	if body == "" {
		t.Fatal("cacheTTLForTool 函数体提取失败（G00 非空自检）")
	}
	guardAt := strings.Index(body, "isPrivateCacheScopedTool(name)")
	exactAt := strings.Index(body, "cacheTTLByTool[name]")
	groupAt := strings.Index(body, "groupDefaultTTL[group]")
	if guardAt < 0 {
		t.Fatal("cacheTTLForTool 内没有私有工具硬闸 —— 只删精确表 6 行会漏掉组默认工具")
	}
	if exactAt < 0 || guardAt > exactAt {
		t.Errorf("私有工具硬闸必须位于精确表查找之前（guard=%d exact=%d）", guardAt, exactAt)
	}
	if groupAt < 0 || guardAt > groupAt {
		t.Errorf("私有工具硬闸必须位于组默认查找之前（guard=%d group=%d）", guardAt, groupAt)
	}
	// 033 写工具硬闸不能被挤掉或排到后面
	writeAt := strings.Index(body, "isWriteSideEffectTool(name)")
	if writeAt < 0 || writeAt > exactAt {
		t.Errorf("033 写工具硬闸仍在且早于精确表（write=%d exact=%d）", writeAt, exactAt)
	}
}

// TestPrivateToolsAbsentFromPreciseTTLTable 配置层：
// 精确表不得再给 6 个私有工具配 TTL —— 那是「配了却不生效」的误导性配置，
// 且会让后来者以为硬闸不存在、直接把 TTL 调回去。
func TestPrivateToolsAbsentFromPreciseTTLTable(t *testing.T) {
	src := readCacheSource(t)
	start := strings.Index(src, "var cacheTTLByTool = map[string]int{")
	if start < 0 {
		t.Fatal("cacheTTLByTool 定义未找到（G00）")
	}
	end := strings.Index(src[start:], "\n}")
	if end < 0 {
		t.Fatal("cacheTTLByTool 块终止符未找到（G00）")
	}
	block := src[start : start+end]
	for _, name := range externalWriteSixTools {
		if regexp.MustCompile(`"` + name + `"\s*:\s*\d+`).MatchString(block) {
			t.Errorf("精确表仍含 %s 的 TTL 配置 —— 034 起统一由硬闸判定为 0，请移除", name)
		}
	}
}

// TestPrivateCacheScopeToolsListStable 名单层：名单恰为 6 个，
// 且与本文件声明的集合一致（两份独立来源互相校验，防单边漂移）。
func TestPrivateCacheScopeToolsListStable(t *testing.T) {
	if len(privateCacheScopeTools) != len(externalWriteSixTools) {
		t.Fatalf("privateCacheScopeTools 数量=%d，期望 %d（名单漂移）",
			len(privateCacheScopeTools), len(externalWriteSixTools))
	}
	for _, name := range externalWriteSixTools {
		if !privateCacheScopeTools[name] {
			t.Errorf("私有工具 %s 不在 privateCacheScopeTools 名单内", name)
		}
	}
}

// TestAllUserScopedReadToolsAreCovered 集合差（本批最重要的防复发守卫）：
// 从 data_tools_wrapper.go 提取「handler 引用 agentUserID(ctx) 且非写工具」的
// 全部工具名 —— 这些就是「读用户私有数据」的候选。断言它们要么 TTL=0，
// 要么已在 privateCacheScopeTools 名单里（否则将来误配 TTL 会直接跨用户串味）。
//
// 034 入场实测：这类工具共 11 个，其中 6 个被名单覆盖且已不缓存，
// 另 5 个（GetSignalRecords / GetSignalStats / GetStockGroups /
// AiRecommendStocks / GetAIAnalysisHistory）TTL 本就为 0。
func TestAllUserScopedReadToolsAreCovered(t *testing.T) {
	b, err := os.ReadFile(wrapperSourceFileForGuard)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", wrapperSourceFileForGuard, err)
	}
	src := string(b)
	if len(src) < 100000 {
		t.Fatalf("%s 内容异常短（len=%d），G00 提取非空自检失败", wrapperSourceFileForGuard, len(src))
	}
	lines := strings.Split(src, "\n")
	type def struct {
		line int
		name string
	}
	var defs []def
	for i, l := range lines {
		if !strings.Contains(l, "NewDataToolWrapper") {
			continue
		}
		for j := i + 1; j <= i+2 && j < len(lines); j++ {
			if m := regexp.MustCompile(`"([A-Za-z0-9_]+)"`).FindStringSubmatch(lines[j]); m != nil {
				defs = append(defs, def{j, m[1]})
				break
			}
		}
	}
	if len(defs) < 100 {
		t.Fatalf("工具定义提取数=%d（<100），G00 提取非空自检失败 —— 不能让空集合把本守卫变成恒真", len(defs))
	}
	candidates := 0
	for idx, d := range defs {
		end := len(lines)
		if idx+1 < len(defs) {
			end = defs[idx+1].line
		}
		body := strings.Join(lines[d.line:end], "\n")
		if !strings.Contains(body, "agentUserID(ctx)") || isWriteSideEffectTool(d.name) {
			continue
		}
		candidates++
		ttl := cacheTTLForTool(d.name)
		inList := isPrivateCacheScopedTool(d.name)
		if ttl > 0 && !inList {
			t.Errorf("工具 %s 的 handler 按 userID 取数（私有数据），TTL=%d 却不在 "+
				"privateCacheScopeTools 名单内 → 缓存会跨用户串味", d.name, ttl)
		}
		if ttl != 0 {
			t.Errorf("工具 %s 读用户私有数据，034 起必须 TTL=0，实际 %d", d.name, ttl)
		}
	}
	if candidates < 10 {
		t.Fatalf("私有读候选工具仅 %d 个（<10），提取或实现可能已变，G00 非空自检失败", candidates)
	}
}

// TestGlobalSharedToolsKeepTTLAndKey 调用层基线（032 铁律）：
// 034 不得把全局共享工具的缓存一起关掉，key 也不得因用户/epoch 变化。
func TestGlobalSharedToolsKeepTTLAndKey(t *testing.T) {
	for name, want := range map[string]int{
		"GetStockOrgBasicInfo": 3600,
		"GetStockInfo":         30,
		"FilterStocks":         300,
	} {
		if got := cacheTTLForTool(name); got != want {
			t.Errorf("全局共享工具 %s 的 TTL=%d，期望 %d（034 不应改动）", name, got, want)
		}
	}
	const args = `{"code":"600519"}`
	if buildCacheKey("GetStockInfo", 1, args) != buildCacheKey("GetStockInfo", 2, args) {
		t.Error("全局共享工具的 key 不应因用户而变（032 铁律）")
	}
	bumpPrivateCacheEpoch(3)
	defer resetToolResultCache()
	if buildCacheKey("GetStockInfo", 3, args) != "GetStockInfo|"+args {
		t.Errorf("全局共享工具 key 格式被改动：%q", buildCacheKey("GetStockInfo", 3, args))
	}
}

// TestExternalWriteIntegrationTestCoversAllSixTools 测试资产层：
// 外部写入的运行时证据必须覆盖全部 6 个工具，不能只测一两个就宣布收口。
func TestExternalWriteIntegrationTestCoversAllSixTools(t *testing.T) {
	b, err := os.ReadFile("tool_cache_external_write_integration_test.go")
	if err != nil {
		t.Fatalf("读取 034 集成测试失败: %v", err)
	}
	src := string(b)
	if len(src) < 1000 {
		t.Fatalf("034 集成测试内容异常短（len=%d），G00 非空自检失败", len(src))
	}
	for _, name := range externalWriteSixTools {
		if !strings.Contains(src, `"`+name+`"`) {
			t.Errorf("034 集成测试未覆盖 %s", name)
		}
	}
	for _, tname := range []string{
		"TestExternalWriteMustBeVisibleToPrivateReadTools",
		"TestExternalWriteDoesNotBreakUserIsolation",
		"TestExternalWriteGlobalToolStillCached",
	} {
		if !strings.Contains(src, "func "+tname+"(") {
			t.Errorf("034 集成测试缺少 %s", tname)
		}
	}
}

const wrapperSourceFileForGuard = "data_tools_wrapper.go"
