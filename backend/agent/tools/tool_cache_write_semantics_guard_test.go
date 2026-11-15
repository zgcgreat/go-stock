package tools

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// 033 批次 Go 守卫：**缓存写语义**的静态 + 函数级断言。
//
// 设计要点（L-70）：守卫必须覆盖**完整失效面**，不能只锁自己实现的那一层。
// 因此除了「名单存在 / 第 0 级判定 / epoch 实现」，还单独锁死：
//   - InvokableRun 真的调用了 bumpPrivateCacheEpoch（实现层有了但调用层没接 = 白做）
//   - 名单与 data_tools_wrapper.go 的写前缀候选做集合差（防新增工具漏配）
//   - 全局工具 key 不受 epoch 影响（032 铁律）

const wrapperSourceFile = "data_tools_wrapper.go"

// registeredToolNames 从 data_tools_wrapper.go 提取所有已注册的工具名。
func registeredToolNames(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(wrapperSourceFile)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", wrapperSourceFile, err)
	}
	re := regexp.MustCompile(`NewDataToolWrapper(?:WithCtx)?\(\s*\n?\s*"([A-Za-z0-9_]+)"`)
	ms := re.FindAllStringSubmatch(string(b), -1)
	if len(ms) < 100 {
		t.Fatalf("G00 提取自检：%s 中提取到 %d 个工具名，明显偏少（正则可能失配）",
			wrapperSourceFile, len(ms))
	}
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m[1])
	}
	return out
}

// writePrefixRe 与 guard_check.py / 00-design.md 用同一套写操作前缀口径。
var writePrefixRe = regexp.MustCompile(`^(Send|Save|Delete|Create|Add|Update|Remove|Set|Follow|Batch|Merge|Reorganize|Place|Cancel|Export|Cleanup|MarkdownToImage|Test|Enable|Import)`)

func writeCandidateNames(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, n := range registeredToolNames(t) {
		if writePrefixRe.MatchString(n) {
			out = append(out, n)
		}
	}
	return out
}

// TestWriteToolListCoversAllRegisteredWriteTools 集合差：
// data_tools_wrapper.go 里所有带写前缀的已注册工具都必须进 writeSideEffectTools。
func TestWriteToolListCoversAllRegisteredWriteTools(t *testing.T) {
	candidates := writeCandidateNames(t)
	if len(candidates) < 20 {
		t.Fatalf("G00 写前缀候选只有 %d 个，提取可能失配", len(candidates))
	}
	var missing []string
	for _, n := range candidates {
		if !isWriteSideEffectTool(n) {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("以下已注册写工具未纳入 writeSideEffectTools（会被组默认 TTL 缓存 → 副作用静默丢失）: %v", missing)
	}
}

// TestWriteToolListNotEmptyAndAllAreRegistered 反向自检：
// 名单不能为空，且不能凭空多出源文件里没有的工具名（防名单漂移/拼错）。
func TestWriteToolListNotEmptyAndAllAreRegistered(t *testing.T) {
	if len(writeSideEffectTools) == 0 {
		t.Fatal("writeSideEffectTools 为空")
	}
	registered := map[string]bool{}
	for _, n := range registeredToolNames(t) {
		registered[n] = true
	}
	for n := range writeSideEffectTools {
		if !registered[n] {
			t.Errorf("writeSideEffectTools 中的 %q 未在 %s 注册（名单漂移）", n, wrapperSourceFile)
		}
	}
}

// TestWriteToolsNeverCached 全部 31 个写工具 TTL 必须为 0，
// 且**不能只是靠精确表/组默认的巧合**（由下一条单独负向锁定）。
func TestWriteToolsNeverCached(t *testing.T) {
	for n := range writeSideEffectTools {
		if got := cacheTTLForTool(n); got != 0 {
			t.Errorf("写工具 %s 的 TTL=%d，必须为 0", n, got)
		}
	}
}

// TestFourPushToolsNeverCached 032 顺带发现的 4 个具体漏配项。
func TestFourPushToolsNeverCached(t *testing.T) {
	for _, n := range []string{"SendDingDingMessage", "SendToDingDing", "SendFeishuMessage", "SendToFeishu"} {
		if got := cacheTTLForTool(n); got != 0 {
			t.Errorf("%s TTL=%d，期望 0（GroupBase 组默认 60s 曾导致消息静默不发送）", n, got)
		}
	}
}

// TestCacheTTLForToolHasWriteGuardFirst 锁死「第 0 级判定」存在于
// cacheTTLForTool 函数体内 —— 防止有人删掉它、只靠精确表补 0 造成复发。
func TestCacheTTLForToolHasWriteGuardFirst(t *testing.T) {
	b, err := os.ReadFile("data_tools_cache.go")
	if err != nil {
		t.Fatalf("读取 data_tools_cache.go 失败: %v", err)
	}
	src := string(b)
	start := strings.Index(src, "func cacheTTLForTool(")
	if start < 0 {
		t.Fatal("未找到 cacheTTLForTool 定义（G00 提取失败必须当失败）")
	}
	end := strings.Index(src[start:], "\n}")
	if end < 0 {
		t.Fatal("cacheTTLForTool 函数体终止符未找到（G00 提取失败必须当失败）")
	}
	body := src[start : start+end]
	// 剥注释后判定，避免注释里提到 isWriteSideEffectTool 造成假 PASS
	lines := strings.Split(body, "\n")
	var code strings.Builder
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "//") {
			continue
		}
		code.WriteString(l)
		code.WriteByte('\n')
	}
	if !strings.Contains(code.String(), "isWriteSideEffectTool(name)") {
		t.Fatal("cacheTTLForTool 函数体内没有第 0 级写工具判定 —— 只靠精确表补 0 会复发")
	}
	guardAt := strings.Index(code.String(), "isWriteSideEffectTool(name)")
	exactAt := strings.Index(code.String(), "cacheTTLByTool[name]")
	if guardAt < 0 || exactAt < 0 || guardAt > exactAt {
		t.Fatal("第 0 级写工具判定必须位于精确表查找之前")
	}
}

// TestInvokableRunBumpsEpochOnWrite 锁死**调用层**：
// 实现层有 bumpPrivateCacheEpoch 但 InvokableRun 不调 = 写后失效不会发生。
// 这是 L-70「守卫须覆盖完整失效面」的直接应用。
func TestInvokableRunBumpsEpochOnWrite(t *testing.T) {
	b, err := os.ReadFile(wrapperSourceFile)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", wrapperSourceFile, err)
	}
	src := string(b)
	start := strings.Index(src, "func (t *DataToolWrapper) InvokableRun(")
	if start < 0 {
		t.Fatal("G00：未找到 InvokableRun 定义")
	}
	end := strings.Index(src[start:], "\n}")
	if end < 0 {
		t.Fatal("G00：InvokableRun 函数体终止符未找到")
	}
	body := src[start : start+end]
	if !strings.Contains(body, "bumpPrivateCacheEpoch(agentUserID(ctx))") {
		t.Fatal("InvokableRun 未在写工具成功后 bumpPrivateCacheEpoch(agentUserID(ctx)) —— 实现层形同虚设")
	}
	if !strings.Contains(body, "isWriteSideEffectTool(t.name)") {
		t.Fatal("InvokableRun 未用 isWriteSideEffectTool 门控（不能无条件 bump，否则读操作也会清缓存）")
	}
}

// TestEpochIsMonotonicPerUser epoch 必须单调递增，且按用户隔离。
func TestEpochIsMonotonicPerUser(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()
	if privateCacheEpochFor(1) != 0 || privateCacheEpochFor(2) != 0 {
		t.Fatal("reset 后 epoch 应归 0")
	}
	bumpPrivateCacheEpoch(1)
	bumpPrivateCacheEpoch(1)
	if got := privateCacheEpochFor(1); got != 2 {
		t.Fatalf("用户 1 epoch 应为 2，实际 %d", got)
	}
	if got := privateCacheEpochFor(2); got != 0 {
		t.Fatalf("用户 1 写操作不应影响用户 2 的 epoch，实际 %d", got)
	}
	if got := privateCacheEpochFor(0); got != 0 {
		t.Fatalf("桌面 userID=0 应独立，实际 %d", got)
	}
}

// TestPrivateCacheKeyChangesWithEpoch 私有工具 key 必须随 epoch 变化。
func TestPrivateCacheKeyChangesWithEpoch(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()
	name, uid, args := "ListPromptTemplates", uint(3), `{"type":"all"}`
	k1 := buildCacheKey(name, uid, args)
	if !strings.Contains(k1, "u:3@") {
		t.Fatalf("私有工具 key 应含用户段与 epoch，实际=%q", k1)
	}
	bumpPrivateCacheEpoch(uid)
	k2 := buildCacheKey(name, uid, args)
	if k2 == k1 {
		t.Fatalf("epoch 变化后私有工具 key 必须变化，实际=%q", k1)
	}
	// 另一个用户不受影响（032 隔离边界）
	k3 := buildCacheKey(name, 4, args)
	if strings.Contains(k3, "u:3@") {
		t.Fatalf("用户 4 的 key 不应含用户 3 的段：%q", k3)
	}
}

// TestGlobalCacheKeyUnaffectedByEpoch 全局共享工具 key 格式自 032 起保持不变，
// epoch 变化也不能改变它（否则公共数据按用户各存一份、写操作打掉全站缓存）。
func TestGlobalCacheKeyUnaffectedByEpoch(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()
	name, args := "GetStockOrgBasicInfo", `{"code":"600519"}`
	k1 := buildCacheKey(name, 0, args)
	bumpPrivateCacheEpoch(0)
	bumpPrivateCacheEpoch(9)
	k2 := buildCacheKey(name, 0, args)
	if k1 != k2 {
		t.Fatalf("全局工具 key 不得受 epoch 影响：%q → %q", k1, k2)
	}
	if k1 != "GetStockOrgBasicInfo|"+args {
		t.Fatalf("全局工具 key 格式应自 032 起保持不变，实际=%q", k1)
	}
}

// TestPrivateCacheKeySeparatesUsersAfterEpoch 加了 epoch 后 032 的跨用户隔离仍成立。
func TestPrivateCacheKeySeparatesUsersAfterEpoch(t *testing.T) {
	resetToolResultCache()
	defer resetToolResultCache()
	args := `{"page":1}`
	a := buildCacheKey("GetTradingRecordList", 1, args)
	bumpPrivateCacheEpoch(1)
	c := buildCacheKey("GetTradingRecordList", 2, args)
	if a == c {
		t.Fatalf("不同用户的私有 key 必须不同：%q", a)
	}
}
