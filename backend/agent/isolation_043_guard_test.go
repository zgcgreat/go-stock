package agent

import (
	"os"
	"strings"
	"testing"
)

// isolation_043_guard_test.go — 043 Wave1 隔离改造源码守卫。
//
// 防止后续改动退化以下成果（L-72/L-74）：
//   - LTM 入库/召回/检索按 WebUserKey(userID) 分片，禁止退回 CurrentUserKey("")
//   - 自进化链路带 userID 参数
//   - 快照保存端/恢复端 rootDir 按 UserRootDir(userID) 分片，桌面 userID=0 行为不变
//
// 守卫自身必须可被负向破坏（人为把 WebUserKey 改回 CurrentUserKey 必须 FAIL）。

func readSrc043(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("读取源码失败 %s: %v", name, err)
	}
	return string(b)
}

// stripGoComments043 去注释，避免裸子串误命中注释（L-74）。
func stripGoComments043(src string) string {
	var out []string
	inBlock := false
	for _, line := range strings.Split(src, "\n") {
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
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		if strings.HasPrefix(trimmed, "/*") {
			inBlock = !strings.Contains(trimmed, "*/")
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// TestIsolation043LTMUserKey 锁定 LTM 入库/召回的 userKey 分片。
func TestIsolation043LTMUserKey(t *testing.T) {
	apiSrc := stripGoComments043(readSrc043(t, "agent_api.go"))
	if !strings.Contains(apiSrc, "AddMemory(question, response, mode, reportPath, WebUserKey(userID))") {
		t.Fatal("LTM 入库必须用 WebUserKey(userID)（043 T02），禁止 machineID 级 key")
	}
	if strings.Contains(apiSrc, "AddMemory(question, response, mode, reportPath, CurrentUserKey(\"\"))") {
		t.Fatal("LTM 入库禁止退回 CurrentUserKey(\"\")（跨用户串味）")
	}
	if !strings.Contains(apiSrc, "NewAgentRunner(ctx, question, stockAiAgent.sessionID, budget, UserRootDir(req.UserID))") {
		t.Fatal("快照保存端 rootDir 必须按 UserRootDir(req.UserID) 分片（043 T06）")
	}

	evoSrc := stripGoComments043(readSrc043(t, "agent_self_evolution.go"))
	if !strings.Contains(evoSrc, "func buildSelfEvolutionPrompt(rootDir, question string, userID uint)") {
		t.Fatal("buildSelfEvolutionPrompt 必须带 userID 参数（043 T04）")
	}
	if !strings.Contains(evoSrc, "func loadLastSessionRecall(rootDir, question string, userID uint)") {
		t.Fatal("loadLastSessionRecall 必须带 userID 参数（043 T04）")
	}
}

// TestIsolation043ResumeUserScope 锁定恢复端的 userID 隔离与桌面零影响。
func TestIsolation043ResumeUserScope(t *testing.T) {
	resumeSrc := stripGoComments043(readSrc043(t, "agent_resume.go"))
	if !strings.Contains(resumeSrc, "NewAgentRunCheckpointStore(UserRootDir(userID))") {
		t.Fatal("恢复端快照目录必须按 UserRootDir(userID) 分片（043 T06）")
	}
	if strings.Contains(resumeSrc, "NewAgentRunCheckpointStore(deepAgentRootDir())") {
		t.Fatal("恢复端禁止用全局 deepAgentRootDir()（跨用户加载快照）")
	}
	if !strings.Contains(resumeSrc, "UserID:                userID") {
		t.Fatal("恢复轮 ChatRequest 必须注入 userID，保证工具/缓存隔离")
	}

	// 桌面零影响：UserRootDir(0) 必须返回 RootDir()（非 users/<uid> 子目录）。
	root := RootDir()
	if got := UserRootDir(0); got != root {
		t.Fatalf("桌面 userID=0 必须返回 RootDir()=%q，实际 %q", root, got)
	}
	if got := UserRootDir(7); !strings.HasSuffix(got, "/7") && !strings.HasSuffix(got, "\\7") {
		t.Fatalf("Web userID=7 应在 users/7 分片，实际 %q", got)
	}
}
