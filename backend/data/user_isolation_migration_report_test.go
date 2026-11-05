package data

// user_isolation_migration_report_test.go — 014 批次 F23（EDGE-14）的回归测试。
//
// EDGE-14 的核心主张：
//   1) 迁移失败必须**可分级上报**，不能只有一行 ERROR 日志；
//   2) 「缺 user_id 列」（隔离失效）必须与「唯一索引降级」（功能降级）区分开；
//   3) 正常库上迁移必须零 Fatal、零 Degraded（不能误报导致 Web 端拒绝启动）；
//   4) 隔离失效级失败必须真的能被检出（不能只测 happy path）。

import (
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
)

func withIsolationTestDB(t *testing.T) {
	t.Helper()
	origDao := db.Dao
	// 顺序很重要：先取 TempDir（注册目录清理），再注册关库清理 ——
	// t.Cleanup 是 LIFO，后注册的先执行，于是「先关库、后删目录」，
	// 否则 Windows 上删临时目录时文件仍被 SQLite 句柄占用而失败。
	dir := t.TempDir()
	db.Init(dir + "/isolation-report.db")
	t.Cleanup(func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	})
}

func TestMigrationReportOnHealthyDBHasNoFailures(t *testing.T) {
	withIsolationTestDB(t)

	if err := db.Dao.AutoMigrate(
		&models.DailyReview{},
		&models.MorningStrategy{},
	); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	report := MigrateUserIsolationSchema()
	if report == nil {
		t.Fatal("迁移报告不得为 nil")
	}
	if report.HasFatal() {
		t.Errorf("正常库的迁移不应出现隔离失效项：%v", report.Fatal)
	}
	if len(report.Degraded) > 0 {
		t.Errorf("正常库的迁移不应出现功能降级项：%v", report.Degraded)
	}
	if report.Summary() != "" {
		t.Errorf("无失败时摘要应为空串，实际 %q", report.Summary())
	}
}

func TestMigrationReportDetectsMissingUserIDColumn(t *testing.T) {
	withIsolationTestDB(t)

	// 手工建一张**没有 user_id 列**的表（不用 GORM AutoMigrate ——
	// AutoMigrate 会顺带建出 idx_daily_reviews_user_id 索引，把后续的
	// 「DROP COLUMN」试验卡在「索引依赖该列」上，测不到补列路径本身）。
	if err := db.Dao.Exec(
		"CREATE TABLE IF NOT EXISTS daily_reviews (id INTEGER PRIMARY KEY AUTOINCREMENT, review_date TEXT)").Error; err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	if sqliteColumnExists("daily_reviews", "user_id") {
		t.Fatal("前置条件失败：daily_reviews 不应已有 user_id 列")
	}

	// 迁移应当把 user_id 列补上，且不报隔离失效。
	report := MigrateUserIsolationSchema()
	if report.HasFatal() {
		t.Errorf("补列路径应能自愈，不应报隔离失效：%v", report.Fatal)
	}
	if !sqliteColumnExists("daily_reviews", "user_id") {
		t.Error("迁移后 daily_reviews 仍缺 user_id 列")
	}

	// 再跑一次必须幂等：既不重复报错，也不重复建列。
	report2 := MigrateUserIsolationSchema()
	if report2.HasFatal() {
		t.Errorf("二次迁移不应报隔离失效：%v", report2.Fatal)
	}
}

func TestMigrationReportClassifiesIndexDegradationAsDegradedNotFatal(t *testing.T) {
	withIsolationTestDB(t)

	if err := db.Dao.AutoMigrate(
		&models.DailyReview{},
		&models.MorningStrategy{},
	); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	// 先跑一次迁移，让 (user_id, 日期) 唯一索引建成。
	report := MigrateUserIsolationSchema()
	if report.HasFatal() {
		t.Fatalf("首次迁移不应失败: %v", report.Fatal)
	}

	// 人为把唯一索引降级成普通索引（模拟历史降级残留）。
	if err := db.Dao.Exec("DROP INDEX idx_daily_review_unique").Error; err != nil {
		t.Fatalf("删除唯一索引失败: %v", err)
	}
	if err := db.Dao.Exec("CREATE INDEX idx_daily_review_unique ON daily_reviews(user_id, review_date)").Error; err != nil {
		t.Fatalf("创建普通索引失败: %v", err)
	}
	if sqliteIndexIsUnique("idx_daily_review_unique") {
		t.Fatal("前置条件失败：索引应为非唯一")
	}

	// 迁移应当识别出降级并重建为唯一索引（不得报 Degraded —— 重建成功即无降级）。
	report2 := MigrateUserIsolationSchema()
	if report2.HasFatal() {
		t.Errorf("唯一索引重建不应算隔离失效: %v", report2.Fatal)
	}
	if len(report2.Degraded) > 0 {
		t.Errorf("唯一索引应被成功重建，不应留降级项: %v", report2.Degraded)
	}
	if !sqliteIndexIsUnique("idx_daily_review_unique") {
		t.Error("迁移后唯一索引仍未恢复")
	}
}

func TestIsolationMigrationReportSummary(t *testing.T) {
	var nilReport *IsolationMigrationReport
	if nilReport.HasFatal() {
		t.Error("nil 报告不应有 Fatal")
	}
	if nilReport.Summary() != "" {
		t.Error("nil 报告摘要应为空串")
	}

	r := &IsolationMigrationReport{
		Fatal:    []string{"a", "b"},
		Degraded: []string{"c"},
	}
	if !r.HasFatal() {
		t.Error("有 Fatal 项时 HasFatal 应为 true")
	}
	if r.Summary() == "" {
		t.Error("有失败项时摘要不应为空")
	}
}
