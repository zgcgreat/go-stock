package data

import (
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormLogger "gorm.io/gorm/logger"
)

// TestDisableUnfollowedStockAlerts_UserIsolation 040 批次隔离负向测试。
// 上游 e0cacce 的取关联动无 userID，A 取关会误关所有用户该股预警；
// 本测试锁死：带 userID 时只关当前用户的预警，其他用户不受影响。
func TestDisableUnfollowedStockAlerts_UserIsolation(t *testing.T) {
	tmpDir := t.TempDir()
	tmpDao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: tmpDir + "/unfollow_iso_040.db"}), &gorm.Config{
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

	if err := db.Dao.AutoMigrate(&models.AiRecommendStocks{}, &models.DailyOperationPlan{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}

	const code = "600519.SH"
	// 用户 A / B / 桌面(0) 各建一条启用预警的记录
	seed := []uint{7, 8, 0}
	for _, uid := range seed {
		if err := db.Dao.Create(&models.AiRecommendStocks{
			UserID: uid, StockCode: code, EnableAlert: true,
		}).Error; err != nil {
			t.Fatalf("seed AiRecommend userID=%d 失败: %v", uid, err)
		}
		if err := db.Dao.Create(&models.DailyOperationPlan{
			UserID: uid, StockCode: code, EnableAlert: true,
		}).Error; err != nil {
			t.Fatalf("seed DailyPlan userID=%d 失败: %v", uid, err)
		}
	}

	// 用户 A(7) 取关 → 只应关 A 的预警
	DisableUnfollowedStockAlerts(code, 7)

	assertAlert := func(table string, uid uint, want bool) {
		t.Helper()
		var count int64
		q := db.Dao.Table(table).Where("stock_code = ? AND user_id = ? AND enable_alert = ?", code, uid, true)
		if err := q.Count(&count).Error; err != nil {
			t.Fatalf("count %s userID=%d 失败: %v", table, uid, err)
		}
		got := count > 0
		if got != want {
			t.Fatalf("%s userID=%d enable_alert 存在=%v, want=%v", table, uid, got, want)
		}
	}

	// A 的预警被关闭
	assertAlert("ai_recommend_stocks", 7, false)
	assertAlert("daily_operation_plan", 7, false)
	// B 与桌面用户不受影响
	assertAlert("ai_recommend_stocks", 8, true)
	assertAlert("daily_operation_plan", 8, true)
	assertAlert("ai_recommend_stocks", 0, true)
	assertAlert("daily_operation_plan", 0, true)
}

// TestStockCodeVariants 验证代码变体覆盖跨表匹配口径（来自上游 e0cacce）。
func TestStockCodeVariants(t *testing.T) {
	cases := []struct {
		code string
		want []string
	}{
		{"sh600519", []string{"sh600519", "600519", "600519.SH", "600519.sh"}},
		{"600519.SH", []string{"600519.SH", "sh600519", "600519"}},
		// 上游口径：normalizeStockCode 把 us/gb_ 统一为 gb_，故 stockCodeVariants 的 us 分支
		// 实际不触发，gb_aapl 只产出 gb_ 两种变体（照搬上游，不擅自扩展匹配面）。
		{"gb_aapl", []string{"gb_aapl", "GB_AAPL"}},
	}
	for _, c := range cases {
		got := stockCodeVariants(c.code)
		set := make(map[string]bool, len(got))
		for _, v := range got {
			set[v] = true
		}
		for _, w := range c.want {
			if !set[w] {
				t.Fatalf("stockCodeVariants(%q) 缺少变体 %q, got=%v", c.code, w, got)
			}
		}
	}
}
