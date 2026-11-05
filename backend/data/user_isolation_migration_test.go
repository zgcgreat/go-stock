package data

import (
	"go-stock/backend/db"
	"testing"
)

// TestUserIsolationSchemaMigration 验证 014 批次 T08 的用户隔离 schema 迁移：
//
//	AC-15：8 张表具备 user_id 列；
//	AC-16：daily_reviews / morning_strategies 的唯一索引由「单列日期」重建为
//	        「(user_id, 日期)」，同一天不同用户可共存。
//
// 测试在临时库上构造「旧版 schema」（无 user_id 列 + 单列 UNIQUE 索引），
// 执行迁移后逐项断言，并额外验证重复执行迁移的幂等性。
func TestUserIsolationSchemaMigration(t *testing.T) {
	origDao := db.Dao
	defer func() {
		// 先关闭临时库连接再恢复全局，否则 t.TempDir() 清理时文件仍被占用（Windows 下会失败）
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	tmp := t.TempDir() + "/isolation.db"
	db.Init(tmp)

	// 构造旧版 schema：daily_reviews / morning_strategies 无 user_id 且 review_date/strategy_date 单列唯一
	mustExec(t, `CREATE TABLE daily_reviews (
		id integer PRIMARY KEY AUTOINCREMENT,
		review_date text,
		status text DEFAULT 'pending',
		content text
	)`)
	mustExec(t, `CREATE UNIQUE INDEX idx_daily_reviews_review_date ON daily_reviews(review_date)`)
	mustExec(t, `CREATE TABLE morning_strategies (
		id integer PRIMARY KEY AUTOINCREMENT,
		strategy_date text,
		status text DEFAULT 'pending',
		content text
	)`)
	mustExec(t, `CREATE UNIQUE INDEX idx_morning_strategies_strategy_date ON morning_strategies(strategy_date)`)
	mustExec(t, `CREATE TABLE skills (
		id integer PRIMARY KEY AUTOINCREMENT,
		name text,
		content text
	)`)
	// 存量数据：迁移后全部归入 user_id=0（桌面语义），数据不得丢失
	mustExec(t, `INSERT INTO daily_reviews (review_date, status, content) VALUES ('2026-10-08','success','A'),('2026-10-30','success','B')`)
	mustExec(t, `INSERT INTO morning_strategies (strategy_date, status, content) VALUES ('2026-10-08','success','A'),('2026-11-02','success','B')`)

	// 迁移前：确认旧索引确实存在（否则本用例验证不到重建逻辑）
	if !indexExists(t, "idx_daily_reviews_review_date") {
		t.Fatal("前置条件不满足：旧单列索引 idx_daily_reviews_review_date 未建立")
	}

	MigrateUserIsolationSchema()

	// AC-15：user_id 列已补齐
	for _, table := range isolationUserIDTables {
		if !tableExists(t, table) {
			continue // 表不存在时迁移跳过（表由 AutoMigrate 负责建）
		}
		if !columnExists(t, table, "user_id") {
			t.Errorf("AC-15 未满足：表 %s 缺少 user_id 列", table)
		}
	}
	if !columnExists(t, "daily_reviews", "user_id") {
		t.Error("AC-15 未满足：daily_reviews 缺少 user_id 列")
	}
	if !columnExists(t, "morning_strategies", "user_id") {
		t.Error("AC-15 未满足：morning_strategies 缺少 user_id 列")
	}
	if !columnExists(t, "skills", "user_id") {
		t.Error("AC-15 未满足：skills 缺少 user_id 列")
	}

	// AC-16：旧单列唯一索引已删除
	if indexExists(t, "idx_daily_reviews_review_date") {
		t.Error("AC-16 未满足：旧单列索引 idx_daily_reviews_review_date 未被删除")
	}
	if indexExists(t, "idx_morning_strategies_strategy_date") {
		t.Error("AC-16 未满足：旧单列索引 idx_morning_strategies_strategy_date 未被删除")
	}

	// AC-16：复合唯一索引已建立且列组合正确
	assertIndexColumns(t, "idx_daily_review_unique", []string{"user_id", "review_date"})
	assertIndexColumns(t, "idx_morning_strategy_unique", []string{"user_id", "strategy_date"})

	// 数据不丢：存量 2 行仍在，且已归入 user_id=0
	var dailyRows int64
	mustRow(t, "SELECT COUNT(*) FROM daily_reviews", &dailyRows)
	if dailyRows != 2 {
		t.Errorf("存量数据丢失：daily_reviews 应有 2 行，实际 %d 行", dailyRows)
	}
	var orphan int64
	mustRow(t, "SELECT COUNT(*) FROM daily_reviews WHERE user_id IS NULL", &orphan)
	if orphan != 0 {
		t.Errorf("存量数据未回填 user_id：daily_reviews 有 %d 行 user_id IS NULL", orphan)
	}

	// AC-16 核心语义：同一天、不同用户可共存（旧单列唯一索引下第二条会被拒）
	mustExec(t, `INSERT INTO daily_reviews (review_date, status, content, user_id) VALUES ('2026-10-08','success','user-B',2)`)
	mustExec(t, `INSERT INTO morning_strategies (strategy_date, status, content, user_id) VALUES ('2026-10-08','success','user-B',2)`)

	// 同一用户同一天仍然唯一
	if err := db.Dao.Exec(`INSERT INTO daily_reviews (review_date, status, content, user_id) VALUES ('2026-10-08','success','dup',0)`).Error; err == nil {
		t.Error("AC-16 未满足：同一用户同一天的复盘应被唯一约束拒绝")
	}

	// 幂等：重复执行迁移不报错，且索引不重复创建
	MigrateUserIsolationSchema()
	MigrateUserIsolationSchema()
	assertIndexColumns(t, "idx_daily_review_unique", []string{"user_id", "review_date"})
	assertIndexColumns(t, "idx_morning_strategy_unique", []string{"user_id", "strategy_date"})
}

func mustExec(t *testing.T, sql string) {
	t.Helper()
	if err := db.Dao.Exec(sql).Error; err != nil {
		t.Fatalf("执行 SQL 失败: %s\n%s", err.Error(), sql)
	}
}

func mustRow(t *testing.T, sql string, dest interface{}) {
	t.Helper()
	if err := db.Dao.Raw(sql).Scan(dest).Error; err != nil {
		t.Fatalf("查询失败: %s\n%s", err.Error(), sql)
	}
}

func tableExists(t *testing.T, table string) bool {
	t.Helper()
	var count int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&count).Error; err != nil {
		t.Fatalf("查询表失败: %s", err.Error())
	}
	return count > 0
}

func columnExists(t *testing.T, table, column string) bool {
	t.Helper()
	var count int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?", table, column).Scan(&count).Error; err != nil {
		t.Fatalf("查询列失败: %s", err.Error())
	}
	return count > 0
}

func indexExists(t *testing.T, index string) bool {
	t.Helper()
	var count int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?", index).Scan(&count).Error; err != nil {
		t.Fatalf("查询索引失败: %s", err.Error())
	}
	return count > 0
}

func assertIndexColumns(t *testing.T, index string, want []string) {
	t.Helper()
	if !indexExists(t, index) {
		t.Errorf("索引 %s 未建立", index)
		return
	}
	var cols []string
	if err := db.Dao.Raw("SELECT name FROM pragma_index_info(?) ORDER BY seqno", index).Scan(&cols).Error; err != nil {
		t.Fatalf("查询索引列失败: %s", err.Error())
	}
	if len(cols) != len(want) {
		t.Errorf("索引 %s 列组合错误：期望 %v，实际 %v", index, want, cols)
		return
	}
	for i := range want {
		if cols[i] != want[i] {
			t.Errorf("索引 %s 列组合错误：期望 %v，实际 %v", index, want, cols)
			return
		}
	}
}
