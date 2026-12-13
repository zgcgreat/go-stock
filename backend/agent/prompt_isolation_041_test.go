package agent

// prompt_isolation_041_test.go — 041 批次隔离负向测试。
// 锁死两条核心安全断言：
//  1. 提示词组装保留 loadUserProfileFor(req.UserID)（不退回无参版本）
//  2. prune 按 Metadata["user"] 分组（A 用户超限不删 B 用户的记忆）

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readFileForGuard 读取 agent 包内源码文件用于源码级守卫。
func readFileForGuard(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(".", name))
	if err != nil {
		t.Fatalf("读取守卫源文件 %s 失败: %v", name, err)
	}
	return string(b)
}

// TestStaticSysPromptPrefixByteStable 验证静态前缀 byte 级稳定（provider 前缀缓存前提）。
func TestStaticSysPromptPrefixByteStable(t *testing.T) {
	a := assembleStaticSysPromptPrefix("persona", false, false, false)
	b := assembleStaticSysPromptPrefix("persona", false, false, false)
	if a != b {
		t.Fatal("相同参数下静态前缀必须 byte 相同")
	}
	// 私有模板内容进入前缀属于「该模板自身稳定」，不是跨用户串味：
	// 只要同一模板两次调用 byte 一致即可。
	private := assembleStaticSysPromptPrefix("private-template-user-42", false, false, false)
	if private == a {
		t.Fatal("不同策略提示词应产出不同前缀（否则私有模板被错误丢弃）")
	}
}

// TestPromptAssemblyUsesUserScopedProfile 源码级守卫：agent_api.go 组装段必须调用
// loadUserProfileFor(req.UserID)，不得退回无参 loadUserProfile()。
func TestPromptAssemblyUsesUserScopedProfile(t *testing.T) {
	src := stripGoComments(readFileForGuard(t, "agent_api.go"))
	idx := strings.Index(src, "runtimeSections +=")
	if idx < 0 {
		t.Fatal("未找到 runtimeSections 组装段")
	}
	segment := src[idx : idx+600]
	if !strings.Contains(segment, "loadUserProfileFor(req.UserID)") {
		t.Fatal("运行时后缀必须按 userID 加载用户偏好：loadUserProfileFor(req.UserID)")
	}
	if strings.Contains(segment, "loadUserProfile()") {
		t.Fatal("禁止退回无参 loadUserProfile()（会丢 Web 用户隔离）")
	}
}

// TestRecallCacheNotUsed 源码级守卫：自进化层不得引入无 user 键的 recall 缓存。
func TestRecallCacheNotUsed(t *testing.T) {
	src := stripGoComments(readFileForGuard(t, "agent_self_evolution.go"))
	for _, forbidden := range []string{
		"recallCacheVal",
		"loadLastSessionRecallCached",
	} {
		if strings.Contains(src, forbidden) {
			t.Fatalf("禁止引入无 user 键的召回缓存符号：%s（L-70 跨用户串味）", forbidden)
		}
	}
	if !strings.Contains(src, "loadLastSessionRecall(rootDir, question, userID)") {
		t.Fatal("recall 必须直连 loadLastSessionRecall(rootDir, question, userID)（043 T04：按 userID 分片检索）")
	}
	// 043 T04 增强：recall 的 SearchRelevant 必须用 WebUserKey(userID)，
	// 禁止退回 machineID 级 CurrentUserKey("")（多用户 Web 串味）。
	if strings.Contains(src, "SearchRelevant(ctx, question, recallMaxQuestions, CurrentUserKey(\"\"))") {
		t.Fatal("recall 禁止使用 CurrentUserKey(\"\")（无 userID，跨用户串味）")
	}
	if !strings.Contains(src, "SearchRelevant(ctx, question, recallMaxQuestions, WebUserKey(userID))") {
		t.Fatal("recall 必须使用 WebUserKey(userID)（043 T04 用户维度分片）")
	}
}

// stripGoComments 去除 Go 行注释与块注释，避免源码守卫的裸子串误命中注释（L-74）。
func stripGoComments(src string) string {
	lines := strings.Split(src, "\n")
	var out []string
	inBlock := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if inBlock {
			if strings.Contains(trimmed, "*/") {
				inBlock = false
			}
			continue
		}
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		if strings.HasPrefix(trimmed, "/*") && !strings.Contains(trimmed, "*/") {
			inBlock = true
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// TestPruneGroupsByUser 源码级守卫：prune 必须按 Metadata["user"] 分组，
// 且不得使用上游的全局 coll.Count() 作为唯一删除依据。
func TestPruneGroupsByUser(t *testing.T) {
	src := readFileForGuard(t, "ltm_retention.go")
	if !strings.Contains(src, `byUser[d.user]`) {
		t.Fatal("prune 必须按 user 维度分组：byUser[d.user]")
	}
	if !strings.Contains(src, `doc.Metadata["user"]`) {
		t.Fatal("文档解码必须读取 Metadata[user]")
	}
	// 上游致命模式：全局按 date 排序后无差别删除。守卫：删除决策必须在 byUser 循环内。
	byUserIdx := strings.Index(src, "for _, group := range byUser")
	if byUserIdx < 0 {
		t.Fatal("未找到按用户分组循环")
	}
	delIdx := strings.Index(src, "groupDel[d.id] = true")
	if delIdx < byUserIdx {
		t.Fatal("删除决策必须发生在按用户分组循环之后")
	}
}
