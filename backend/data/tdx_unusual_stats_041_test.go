package data

// tdx_unusual_stats_041_test.go — 041 批次 TDX 异动落库测试。
// 验证共享型公开市场数据的落库与去重（OnConflict DoNothing）。

import (
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSaveTdxUnusualEventsDedup(t *testing.T) {
	// 临时库隔离（项目惯例：sqlite 驱动名 + 显式 Close）
	tmpDir := t.TempDir()
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: tmpDir + "/tdx_test.db"}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := d.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sqlDB.Close() }()
	oldDao := db.Dao
	db.Dao = d
	defer func() { db.Dao = oldDao }()
	if err := db.Dao.AutoMigrate(&models.TdxUnusualEvent{}); err != nil {
		t.Fatal(err)
	}

	items := []TdxUnusualEventInput{
		{ChangeTime: "09:30:00", Market: 1, StockCode: "600519", TypeName: "大单托盘", Value: "1000"},
		{ChangeTime: "09:31:00", Market: 0, StockCode: "000001", TypeName: "快速反弹", Value: "500"},
	}
	// 落两次，验证唯一索引去重（date 取当日，两次相同）
	SaveTdxUnusualEvents(items)
	SaveTdxUnusualEvents(items)

	var count int64
	if err := db.Dao.Model(&models.TdxUnusualEvent{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != int64(len(items)) {
		t.Fatalf("OnConflict 去重失败：期望 %d 条，实际 %d 条", len(items), count)
	}

	var first models.TdxUnusualEvent
	if err := db.Dao.Where("stock_code = ?", "600519").First(&first).Error; err != nil {
		t.Fatal(err)
	}
	if first.ChangeDate == "" || first.StockName != "" {
		t.Fatalf("落库字段异常：date=%q name=%q", first.ChangeDate, first.StockName)
	}
}
