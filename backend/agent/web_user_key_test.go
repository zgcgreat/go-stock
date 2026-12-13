package agent

import (
	"strings"
	"testing"
)

// TestWebUserKey Web 用户 key 生成器单测（043 T01）。
// 覆盖：userID>0 分片前缀 / userID==0 桌面回落且字节稳定 / 不同用户 key 不相等。
func TestWebUserKey(t *testing.T) {
	webKey := WebUserKey(42)
	if webKey != "u:42:" {
		t.Fatalf("Web userID=42 期望 u:42:，实际 %q", webKey)
	}
	if !strings.HasPrefix(webKey, "u:") {
		t.Fatalf("Web key 必须以 u: 开头，实际 %q", webKey)
	}

	desktopKey := WebUserKey(0)
	wantDesktop := CurrentUserKey("")
	if desktopKey != wantDesktop {
		t.Fatalf("桌面 userID=0 必须回落到 CurrentUserKey(\"\")=%q，实际 %q", wantDesktop, desktopKey)
	}
	if strings.HasPrefix(desktopKey, "u:") {
		t.Fatalf("桌面 key 不得含 u: 分片前缀，实际 %q", desktopKey)
	}

	if WebUserKey(1) == WebUserKey(2) {
		t.Fatal("不同 Web 用户 key 必须不同")
	}
	if WebUserKey(42) != "u:42:" {
		t.Fatal("WebUserKey 必须确定性（同 userID 同 key）")
	}
}
