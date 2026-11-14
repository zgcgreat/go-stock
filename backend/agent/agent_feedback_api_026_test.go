package agent

import (
	"path/filepath"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupFeedbackDB026 在临时目录建一个**独立**的 SQLite 库并临时接管 db.Dao。
//
// 与 025 的 setupIsolationDB025（data 包）隔离（不同包，不同函数名），绝不连生产库。
func setupFeedbackDB026(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "feedback026.db")
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := d.AutoMigrate(&models.AgentFeedback{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	db.Dao = d
	sqlDB, err := d.DB()
	if err != nil {
		t.Fatalf("取底层连接失败: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		db.Dao = old
	})
	return d
}

// seedFeedback026 造两个用户的反馈数据（Alice=user 11，Bob=user 22）。
func seedFeedback026(t *testing.T, d *gorm.DB) {
	t.Helper()
	rows := []*models.AgentFeedback{
		{UserID: 11, UserKey: "u:11", SessionID: "s-alice", Question: "alice-q1", Response: "alice-r1", Rating: 1},
		{UserID: 11, UserKey: "u:11", SessionID: "s-alice", Question: "alice-q2", Response: "alice-r2", Rating: -1},
		{UserID: 22, UserKey: "u:22", SessionID: "s-bob", Question: "bob-q1", Response: "bob-r1", Rating: 1},
	}
	for _, r := range rows {
		if err := d.Create(r).Error; err != nil {
			t.Fatalf("造反馈数据失败: %v", err)
		}
	}
}

// TestListFeedbackForUserIsolates 覆盖 026 批次 F1：
// ListFeedbackForUser(userID>0) 必须只返回该用户自己的反馈，绝不返回他人原文。
func TestListFeedbackForUserIsolates(t *testing.T) {
	d := setupFeedbackDB026(t)
	seedFeedback026(t, d)

	api := NewAgentFeedbackApi()

	alice, err := api.ListFeedbackForUser(11, 1, 20)
	if err != nil {
		t.Fatalf("Alice 读列表失败: %v", err)
	}
	if alice.Total != 2 {
		t.Errorf("Alice 的反馈总数应为 2，实际 %d", alice.Total)
	}
	if len(alice.List) != 2 {
		t.Errorf("Alice 的反馈条数应为 2，实际 %d", len(alice.List))
	}
	for _, item := range alice.List {
		if item.UserID != 11 {
			t.Errorf("Alice 的列表里混入了他人反馈（user_id=%d）", item.UserID)
		}
		if item.Question == "bob-q1" || item.Response == "bob-r1" {
			t.Errorf("Alice 的列表里出现了 Bob 的反馈原文：question=%q response=%q",
				item.Question, item.Response)
		}
	}

	bob, err := api.ListFeedbackForUser(22, 1, 20)
	if err != nil {
		t.Fatalf("Bob 读列表失败: %v", err)
	}
	if bob.Total != 1 || len(bob.List) != 1 {
		t.Errorf("Bob 应只看到自己 1 条反馈，实际 total=%d len=%d", bob.Total, len(bob.List))
	}
	if len(bob.List) == 1 && bob.List[0].Question != "bob-q1" {
		t.Errorf("Bob 的列表内容不对：%q", bob.List[0].Question)
	}
}

// TestListFeedbackForUserDesktopNotFiltered 覆盖 026 批次 F1：
// userID == 0 是桌面端单用户上下文 → 不过滤（与全表版 ListFeedback 等价）。
func TestListFeedbackForUserDesktopNotFiltered(t *testing.T) {
	d := setupFeedbackDB026(t)
	seedFeedback026(t, d)

	api := NewAgentFeedbackApi()

	desktop, err := api.ListFeedbackForUser(0, 1, 20)
	if err != nil {
		t.Fatalf("桌面端读列表失败: %v", err)
	}
	if desktop.Total != 3 {
		t.Errorf("桌面端（userID=0）应看到全部 3 条，实际 %d", desktop.Total)
	}
}

// TestFeedbackStatsForUserIsolates 覆盖 026 批次 F1：
// FeedbackStatsForUser(userID>0) 必须只统计该用户自己的反馈。
func TestFeedbackStatsForUserIsolates(t *testing.T) {
	d := setupFeedbackDB026(t)
	seedFeedback026(t, d)

	api := NewAgentFeedbackApi()

	alice, err := api.FeedbackStatsForUser(11)
	if err != nil {
		t.Fatalf("Alice 读统计失败: %v", err)
	}
	if alice.Total != 2 {
		t.Errorf("Alice 总数应为 2，实际 %d", alice.Total)
	}
	if alice.UpCount != 1 || alice.DownCount != 1 {
		t.Errorf("Alice 好评/差评应为 1/1，实际 %d/%d", alice.UpCount, alice.DownCount)
	}
	if alice.UpRate != 50 {
		t.Errorf("Alice 采纳率应为 50，实际 %v", alice.UpRate)
	}

	bob, err := api.FeedbackStatsForUser(22)
	if err != nil {
		t.Fatalf("Bob 读统计失败: %v", err)
	}
	if bob.Total != 1 || bob.UpCount != 1 {
		t.Errorf("Bob 应只有 1 条好评，实际 total=%d up=%d", bob.Total, bob.UpCount)
	}
}

// TestFeedbackStatsForUserDesktopNotFiltered 覆盖 026 批次 F1：
// userID == 0 桌面端不过滤。
func TestFeedbackStatsForUserDesktopNotFiltered(t *testing.T) {
	d := setupFeedbackDB026(t)
	seedFeedback026(t, d)

	stats, err := NewAgentFeedbackApi().FeedbackStatsForUser(0)
	if err != nil {
		t.Fatalf("桌面端读统计失败: %v", err)
	}
	if stats.Total != 3 {
		t.Errorf("桌面端（userID=0）应统计到全部 3 条，实际 %d", stats.Total)
	}
}

// TestFeedbackIsolationVariantsShareSameScope 覆盖 026 批次 F1：
// 读（List/Stats）与写删清（Submit/Delete/Clear）的隔离变体必须共用同一 user_id 维度。
//
// 020/023 的教训：口径不一致 = 读到了但删不掉，或删得掉但读不到。
func TestFeedbackIsolationVariantsShareSameScope(t *testing.T) {
	d := setupFeedbackDB026(t)
	seedFeedback026(t, d)

	api := NewAgentFeedbackApi()

	// Alice 提交一条新反馈
	if err := api.SubmitFeedbackByUser(&models.AgentFeedback{
		SessionID: "s-alice", Question: "alice-q3", Response: "alice-r3", Rating: 1,
	}, 11); err != nil {
		t.Fatalf("Alice 提交反馈失败: %v", err)
	}

	// Alice 的统计应增加到 3
	stats, err := api.FeedbackStatsForUser(11)
	if err != nil {
		t.Fatalf("Alice 读统计失败: %v", err)
	}
	if stats.Total != 3 {
		t.Errorf("Alice 提交后统计应为 3，实际 %d", stats.Total)
	}

	// Alice 清空 → 只清自己的
	if err := api.ClearFeedbackForUser(11); err != nil {
		t.Fatalf("Alice 清空失败: %v", err)
	}
	var aliceLeft, bobLeft int64
	d.Model(&models.AgentFeedback{}).Where("user_id = ?", 11).Count(&aliceLeft)
	d.Model(&models.AgentFeedback{}).Where("user_id = ?", 22).Count(&bobLeft)
	if aliceLeft != 0 {
		t.Errorf("Alice 清空后应剩 0 条，实际 %d", aliceLeft)
	}
	if bobLeft != 1 {
		t.Errorf("Alice 清空不应影响 Bob，Bob 应剩 1 条，实际 %d", bobLeft)
	}
}
