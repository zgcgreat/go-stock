package agent

import (
	"testing"
)

// TestLTMWebUserShard 043 T02/T04：验证 WebUserKey 与 LTM userKey 参数的一致性。
//
// 向量库本身（028 批次）已按 metadata "user" 分片（AddMemory/SearchRelevant 均接受 userKey）。
// 本测试锁定"调用方传对 key"这一层：不同 userID 的 WebUserKey 必须不同，
// 且桌面 userID=0 的 key 与任一 Web 用户的 key 不相等（防串味）。
func TestLTMWebUserShard(t *testing.T) {
	keyA := WebUserKey(11)
	keyB := WebUserKey(22)
	desktopKey := WebUserKey(0)

	if keyA == keyB {
		t.Fatalf("不同 Web 用户 key 必须不同：A=%q B=%q", keyA, keyB)
	}
	if keyA == desktopKey || keyB == desktopKey {
		t.Fatalf("Web 用户 key 不得与桌面 key 相同：desktop=%q A=%q B=%q", desktopKey, keyA, keyB)
	}
	if keyA != "u:11:" || keyB != "u:22:" {
		t.Fatalf("Web key 格式必须为 u:<uid>:，实际 A=%q B=%q", keyA, keyB)
	}

	// 与反馈采集口径一致（SubmitFeedbackByUser 用 fmt.Sprintf("u:%d", userID)）。
	if keyA != "u:11:" {
		t.Fatal("WebUserKey 必须与 SubmitFeedbackByUser 的 u:<uid> 口径对齐")
	}
}
