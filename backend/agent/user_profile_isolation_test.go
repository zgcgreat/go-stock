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
	"path/filepath"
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
//
// 014 批次 F14 修正（EDGE-02）：Web 用户**不再回退**公共目录。
// 旧设计「主路径未命中则回退公共目录」看似能保住迁移前历史画像，
// 但公共目录是所有 Web 用户共享的同一份文件 —— 回退等于让任意用户
// 读到他人画像。公共目录即 UserRootDir(0)（桌面端主路径），
// 桌面端历史画像天然不丢，无需靠 Web 回退来「兜底」。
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
	// 桌面端主路径必须就是公共目录本身，否则「桌面端历史画像不丢」的前提不成立。
	if desktop != filepath.Join(RootDir(), "memory", "user_profile.md") {
		t.Errorf("桌面端主路径应等于公共目录路径，实际 desktop=%q 期望=%q",
			desktop, filepath.Join(RootDir(), "memory", "user_profile.md"))
	}

	p1, f1 := userProfilePaths(1)
	p2, f2 := userProfilePaths(2)
	if p1 == p2 {
		t.Errorf("两个用户的画像路径相同：%q", p1)
	}
	if p1 == desktop || p2 == desktop {
		t.Errorf("用户画像路径与桌面端路径冲突：desktop=%q p1=%q p2=%q", desktop, p1, p2)
	}
	// F14：Web 用户不得回退到公共目录（共享文件 → 跨用户可读）。
	if f1 != "" || f2 != "" {
		t.Errorf("Web 用户不应有公共目录回退路径（跨用户可读，见 EDGE-02）：f1=%q f2=%q", f1, f2)
	}

	// 禁用标记同样不得回退：公共目录的标记会让所有 Web 用户的画像被禁用。
	d1, df1 := userProfileDisabledPaths(1)
	d2, df2 := userProfileDisabledPaths(2)
	if df1 != "" || df2 != "" {
		t.Errorf("Web 用户禁用标记不应有公共目录回退路径：df1=%q df2=%q", df1, df2)
	}
	if d1 == d2 {
		t.Errorf("两个用户的禁用标记路径相同：%q", d1)
	}
	if d1 == desktop {
		t.Errorf("用户禁用标记路径与桌面端路径冲突：%q", d1)
	}
}

func mustCreateRow(t *testing.T, row interface{}) {
	t.Helper()
	if err := db.Dao.Create(row).Error; err != nil {
		t.Fatalf("写入测试数据失败: %v", err)
	}
}
