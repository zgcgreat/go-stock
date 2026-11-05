package data

import (
	"go-stock/backend/db"
	"os"
	"testing"
)

// TestUserIsolationMigrationOnRealDbCopy 在生产库副本上跑一次 014 批次 T08 的真实迁移，
// 验证存量数据不丢、索引重建成功。仅在设置了 GO_STOCK_T08_COPY 环境变量时执行。
func TestUserIsolationMigrationOnRealDbCopy(t *testing.T) {
	copyPath := os.Getenv("GO_STOCK_T08_COPY")
	if copyPath == "" {
		t.Skip("未设置 GO_STOCK_T08_COPY，跳过生产库副本迁移演练")
	}
	origDao := db.Dao
	defer func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	db.Init(copyPath)

	before := map[string]int64{}
	for _, tb := range []string{"daily_reviews", "morning_strategies", "skills", "custom_strategies", "mcp_servers", "signal_trade_record", "prompt_backtest_tasks", "prompt_backtest_picks"} {
		var n int64
		if err := db.Dao.Raw("SELECT COUNT(*) FROM " + tb).Scan(&n).Error; err != nil {
			t.Fatalf("统计 %s 失败: %s", tb, err.Error())
		}
		before[tb] = n
	}

	MigrateUserIsolationSchema()
	MigrateUserIsolationSchema() // 幂等复跑

	for tb, n := range before {
		var after int64
		if err := db.Dao.Raw("SELECT COUNT(*) FROM " + tb).Scan(&after).Error; err != nil {
			t.Fatalf("统计 %s 失败: %s", tb, err.Error())
		}
		if after != n {
			t.Errorf("表 %s 行数变化：迁移前 %d，迁移后 %d", tb, n, after)
		}
	}

	for _, spec := range isolationCompositeUniqueIndexes {
		var cols []string
		if err := db.Dao.Raw("SELECT name FROM pragma_index_info(?) ORDER BY seqno", spec.IndexName).Scan(&cols).Error; err != nil {
			t.Fatalf("查询索引 %s 失败: %s", spec.IndexName, err.Error())
		}
		if len(cols) != 2 || cols[0] != "user_id" || cols[1] != spec.DateColumn {
			t.Errorf("索引 %s 列组合错误：%v", spec.IndexName, cols)
		}
	}
	t.Logf("生产库副本迁移完成，行数保持不变：%v", before)
}
