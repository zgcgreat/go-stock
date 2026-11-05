package agent

// user_profile_isolation_test.go — 014 批次 T13 的隔离回归测试。
//
// AC-17：为用户 B 生成的复盘 / 盘前 / 画像素材，不得包含用户 A 的交易明细
//        与其它行为数据（自选股 / 分组 / AI 推荐 / 对话历史 / 反馈）。
//
// 覆盖 6 处读取点：
//   1. FollowedStock（关注列表）
//   2. Group（股票分组）
//   3. TradingRecord（交易记录）
//   4. ChatMemory（对话历史）
//   5. AiRecommendStocks（AI 推荐）
//   6. AgentFeedback（显式反馈）
//
// 同时校验「过滤不是全空」：用户 B 必须能读到自己的数据；
// 以及桌面端语义（userID=0）不被破坏（不过滤）。

import (
	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"strings"
	"testing"
	"time"
)

func TestUserProfileGatherIsolatesByUser(t *testing.T) {
	origDao := db.Dao
	defer func() {
		// 先关闭临时库连接再恢复全局，否则 t.TempDir() 清理时文件仍被占用（Windows 下会失败）
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	tmp := t.TempDir() + "/profile-isolation.db"
	db.Init(tmp)

	if err := db.Dao.AutoMigrate(
		&data.FollowedStock{},
		&data.Group{},
		&data.TradingRecord{},
		&db.ChatMemory{},
		&models.AiRecommendStocks{},
		&models.AgentFeedback{},
	); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	const userA, userB = uint(1), uint(2)
	now := time.Now()

	// 用户 A（受害者）的私有数据
	mustCreateRow(t, &data.FollowedStock{UserID: userA, StockCode: "sh600519", Name: "A的股票", Sort: 1, Time: now})
	mustCreateRow(t, &data.Group{UserID: userA, Name: "A的分组", Sort: 1})
	mustCreateRow(t, &data.TradingRecord{UserID: userA, StockCode: "sh600519", StockName: "A的交易标的", Direction: "买入", Price: 10, Volume: 100, TradingTime: now})
	mustCreateRow(t, &models.AiRecommendStocks{UserID: userA, StockCode: "sh600519", StockName: "A的推荐", Rating: "买入", DataTime: &now})
	mustCreateRow(t, &db.ChatMemory{UserID: userA, SessionID: "sess-a", Role: "user", Content: "A的私有提问", CreatedAt: now})
	mustCreateRow(t, &models.AgentFeedback{UserID: userA, UserKey: "u:1", Question: "A的私有反馈", Rating: -1, FeedbackAt: now})

	// 用户 B（攻击者）自己的数据
	mustCreateRow(t, &data.FollowedStock{UserID: userB, StockCode: "sz000001", Name: "B的股票", Sort: 1, Time: now})
	mustCreateRow(t, &data.TradingRecord{UserID: userB, StockCode: "sz000001", StockName: "B的交易标的", Direction: "买入", Price: 20, Volume: 200, TradingTime: now})
	mustCreateRow(t, &db.ChatMemory{UserID: userB, SessionID: "sess-b", Role: "user", Content: "B的提问", CreatedAt: now})

	// ---- AC-17：为 B 生成的画像素材不得含 A 的数据 ----
	text := NewUserProfileLearnerWithUser(userB).gatherProfileData().text
	for _, secret := range []string{
		"A的股票", "A的分组", "A的交易标的", "A的推荐", "A的私有提问", "A的私有反馈",
	} {
		if strings.Contains(text, secret) {
			t.Errorf("AC-17 未满足：用户 B 的画像素材泄露了用户 A 的内容 %q\n---\n%s", secret, text)
		}
	}

	// ---- 反向校验：过滤不是「全空」，B 必须读得到自己的数据 ----
	for _, own := range []string{"B的交易标的", "B的提问", "B的股票"} {
		if !strings.Contains(text, own) {
			t.Errorf("过滤过度：用户 B 的画像素材里没有自己的数据 %q\n---\n%s", own, text)
		}
	}

	// ---- 桌面端语义（userID=0）不被破坏：不过滤 ----
	textAll := NewUserProfileLearner().gatherProfileData().text
	for _, both := range []string{"A的交易标的", "B的交易标的"} {
		if !strings.Contains(textAll, both) {
			t.Errorf("桌面端语义被破坏：userID=0 应看到全部用户的交易记录，缺少 %q\n---\n%s", both, textAll)
		}
	}
}

// TestUserProfilePathsArePerUser 验证 014 批次 T14：
// 不同用户的画像文件路径互不相同，且桌面端路径与改造前一致。
func TestUserProfilePathsArePerUser(t *testing.T) {
	origDao := db.Dao
	defer func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	tmp := t.TempDir() + "/profile-paths.db"
	db.Init(tmp)

	desktop, desktopFallback := userProfilePaths(0)
	if desktop == "" {
		t.Fatal("桌面端画像路径为空")
	}
	if desktopFallback != "" {
		t.Errorf("桌面端不应有回退路径，实际 %q", desktopFallback)
	}

	p1, f1 := userProfilePaths(1)
	p2, f2 := userProfilePaths(2)
	if p1 == p2 {
		t.Errorf("两个用户的画像路径相同：%q", p1)
	}
	if p1 == desktop || p2 == desktop {
		t.Errorf("用户画像路径与桌面端路径冲突：desktop=%q p1=%q p2=%q", desktop, p1, p2)
	}
	if f1 == "" || f2 == "" {
		t.Error("Web 端应保留公共目录回退路径（迁移前历史数据不丢）")
	}
	if f1 != f2 || f1 != desktop {
		t.Errorf("回退路径应统一指向公共目录：desktop=%q f1=%q f2=%q", desktop, f1, f2)
	}
}

func mustCreateRow(t *testing.T, row interface{}) {
	t.Helper()
	if err := db.Dao.Create(row).Error; err != nil {
		t.Fatalf("写入测试数据失败: %v", err)
	}
}
