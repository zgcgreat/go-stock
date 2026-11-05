package agent

// review_isolation_test.go — 014 批次 T13 的复盘 / 盘前报告隔离回归测试。
//
// AC-17（复盘 / 盘前部分）：用户 B 不得读到、删掉用户 A 的复盘 / 盘前报告；
//        同一用户同一天只有一条（唯一性由 user_id + 日期复合索引保证）。

import (
	"go-stock/backend/db"
	"go-stock/backend/models"
	"testing"
)

func TestReviewAndStrategyIsolationByUser(t *testing.T) {
	origDao := db.Dao
	defer func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	tmp := t.TempDir() + "/review-isolation.db"
	db.Init(tmp)

	if err := db.Dao.AutoMigrate(&models.DailyReview{}, &models.MorningStrategy{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	const userA, userB = uint(1), uint(2)
	const date = "2026-11-05"

	mustCreateRow(t, &models.DailyReview{UserID: userA, ReviewDate: date, Status: "success", Content: "A的复盘"})
	mustCreateRow(t, &models.DailyReview{UserID: userB, ReviewDate: date, Status: "success", Content: "B的复盘"})
	mustCreateRow(t, &models.MorningStrategy{UserID: userA, StrategyDate: date, Status: "success", Content: "A的盘前"})
	mustCreateRow(t, &models.MorningStrategy{UserID: userB, StrategyDate: date, Status: "success", Content: "B的盘前"})

	reviewApi := NewDailyReviewApi()
	strategyApi := NewMorningStrategyApi()

	// 按日期取：各自只拿到自己的
	gotReview := reviewApi.GetDailyReviewByDate(userB, date)
	if gotReview == nil || gotReview.Content != "B的复盘" {
		t.Fatalf("AC-17 未满足：用户 B 取到的复盘不是自己的：%+v", gotReview)
	}
	gotStrategy := strategyApi.GetMorningStrategyByDate(userB, date)
	if gotStrategy == nil || gotStrategy.Content != "B的盘前" {
		t.Fatalf("AC-17 未满足：用户 B 取到的盘前不是自己的：%+v", gotStrategy)
	}
	// 列表：各自只看到自己的一条（列表按设计不带全文，用 user_id 判定归属）
	list := reviewApi.GetDailyReviewList(userB, 1, 20)
	if list == nil || list.Total != 1 {
		t.Fatalf("AC-17 未满足：用户 B 的复盘列表条数应为 1，实际 %+v", list)
	}
	if list.List[0].UserID != userB {
		t.Fatalf("AC-17 未满足：用户 B 的复盘列表混入了他人数据：user_id=%d", list.List[0].UserID)
	}
	sList := strategyApi.GetMorningStrategyList(userB, 1, 20)
	if sList == nil || sList.Total != 1 {
		t.Fatalf("AC-17 未满足：用户 B 的盘前列表条数应为 1，实际 %+v", sList)
	}
	if sList.List[0].UserID != userB {
		t.Fatalf("AC-17 未满足：用户 B 的盘前列表混入了他人数据：user_id=%d", sList.List[0].UserID)
	}

	// 删除：用户 B 不能删掉用户 A 的报告
	aReview := reviewApi.GetDailyReviewByDate(userA, date)
	if aReview == nil || aReview.ID == 0 {
		t.Fatal("前置条件不满足：用户 A 的复盘未读到")
	}
	if err := reviewApi.DeleteDailyReview(userB, aReview.ID); err == nil {
		t.Error("AC-17 未满足：用户 B 删除用户 A 的复盘未被拒绝")
	}
	stillThere := reviewApi.GetDailyReviewByDate(userA, date)
	if stillThere == nil || stillThere.ID != aReview.ID {
		t.Error("AC-17 未满足：用户 A 的复盘被用户 B 删除了")
	}

	// 最新一条：各自最新是自己的
	latest := reviewApi.GetLatestDailyReview(userB)
	if latest == nil || latest.Content != "B的复盘" {
		t.Fatalf("AC-17 未满足：用户 B 的最新复盘不是自己的：%+v", latest)
	}
}
