package data

import (
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormLogger "gorm.io/gorm/logger"
)

// 038 修复 P1-1：同一根 K 线重复上报时，ScoreMode/Score 变更必须同步落库。
// 037 原逻辑只更新 envs，用户从 score 切到 any/all 后 DB 里仍是旧模式，
// 导致前端回显与任何 DB 口径的自动交易门槛沿用旧值。
func TestSaveSignalRecordsSyncScoreModeOnDedup(t *testing.T) {
	tmpDir := t.TempDir()
	tmpDao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: tmpDir + "/dedup_test.db"}), &gorm.Config{
		Logger: gormLogger.Default.LogMode(gormLogger.Silent),
	})
	if err != nil {
		t.Fatalf("打开临时库失败: %v", err)
	}
	mainDao := db.Dao
	db.Dao = tmpDao
	defer func() {
		db.Dao = mainDao
		if sqlDB, err := tmpDao.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}()
	if err := db.Dao.AutoMigrate(&models.SignalRecord{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}
	// SaveSignalRecords 的 ON CONFLICT 目标是六列复合唯一索引；AutoMigrate 按 GORM tag 建的
	// 是五列同名索引，须走线上同款迁移 DROP 后重建（IF NOT EXISTS 会跳过已存在的五列版本）。
	MigrateSignalRecordSchema()

	svc := NewSignalRecordService()
	score := 5.0
	first := models.SignalRecord{
		Code: "sh600000", Klt: "101", Family: "buysell", Kind: "buy",
		BarTime: 1700000000, Score: &score, ScoreMode: "score", Envs: "sim",
	}
	if _, err := svc.SaveSignalRecords([]models.SignalRecord{first}, 7); err != nil {
		t.Fatalf("首次落库失败: %v", err)
	}

	// 同 key 重复上报，模式改 any、分数改 1（any 命中普遍 1~2 路）
	anyScore := 1.0
	again := first
	again.Score = &anyScore
	again.ScoreMode = "any"
	news2, err := svc.SaveSignalRecords([]models.SignalRecord{again}, 7)
	if err != nil {
		t.Fatalf("重复上报失败: %v", err)
	}
	if len(news2) != 0 {
		t.Fatalf("envs 无新增应不进 news（避免重复派发下单）, got %d", len(news2))
	}

	var got models.SignalRecord
	if err := db.Dao.Where("user_id = ? AND code = ?", 7, "sh600000").First(&got).Error; err != nil {
		t.Fatalf("查询落库记录失败: %v", err)
	}
	if got.ScoreMode != "any" {
		t.Fatalf("ScoreMode 未同步: got %q want %q", got.ScoreMode, "any")
	}
	if got.Score == nil || *got.Score != 1.0 {
		t.Fatalf("Score 未同步: got %v want 1.0", got.Score)
	}
	if got.Envs != "sim" {
		t.Fatalf("envs 不应被破坏: got %q", got.Envs)
	}
}

// 反向保护：ScoreMode 未变、Score 同值时不应产生 UPDATE（由 ptrFloatEq 保证按值比较）。
func TestSaveSignalRecordsNoFalseUpdateOnSameValues(t *testing.T) {
	a, b := 6.0, 6.0
	x, y := &a, &b
	if !ptrFloatEq(x, y) {
		t.Fatal("同值不同地址应相等（否则每轮重复上报都会误写库）")
	}
}
