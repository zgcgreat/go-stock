package data

import (
	"fmt"
	"testing"

	"go-stock/backend/db"
)

// TestIsolationUniqueIndexRepairedAfterDegradation 回归 EDGE-05：
//
// 现象：唯一索引建不出来时迁移会降级为**普通索引**，而幂等判断只比对列集合、
// 不检查 unique 标志 → 后续每次启动都判定「已就绪」→ 唯一约束永久失效。
//
// 本用例构造「存量有重复行」的场景（唯一索引必然建不出来），
// 断言迁移后：
//  1. 重复行被清理（同一 (user_id, 日期) 只保留最新一条）；
//  2. 索引最终是**唯一索引**（不是降级后的普通索引）；
//  3. 二次迁移仍然保持唯一索引（幂等，且能修复历史降级残留）。
func TestIsolationUniqueIndexRepairedAfterDegradation(t *testing.T) {
	origDao := db.Dao
	defer func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	tmp := t.TempDir() + "/degrade.db"
	db.Init(tmp)

	// 旧版 schema：无 user_id 列、无唯一索引
	mustExec(t, `CREATE TABLE daily_reviews (
		id integer PRIMARY KEY AUTOINCREMENT,
		review_date text,
		status text DEFAULT 'pending',
		content text
	)`)
	mustExec(t, `CREATE TABLE morning_strategies (
		id integer PRIMARY KEY AUTOINCREMENT,
		strategy_date text,
		status text DEFAULT 'pending',
		content text
	)`)

	// 存量重复行：同一日期两行（迁移后都归入 user_id=0 → (0, 日期) 重复）
	mustExec(t, `INSERT INTO daily_reviews (review_date, status, content) VALUES
		('2026-01-01','success','旧'),('2026-01-01','success','新'),('2026-01-02','success','唯一')`)

	// 第一次迁移：应去重 + 建出唯一索引
	MigrateUserIsolationSchema()

	if !indexExists(t, "idx_daily_review_unique") {
		t.Fatal("迁移后 idx_daily_review_unique 索引不存在")
	}
	if !indexIsUnique(t, "idx_daily_review_unique") {
		t.Errorf("迁移后 idx_daily_review_unique 不是唯一索引（降级未修复）：unique 约束仍然失效")
	}

	// 重复行应被清理：'2026-01-01' 只剩 1 行，且保留最新一条
	var cnt int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM daily_reviews WHERE review_date = ?", "2026-01-01").Scan(&cnt).Error; err != nil {
		t.Fatalf("统计去重后行数失败: %v", err)
	}
	if cnt != 1 {
		t.Errorf("迁移后 '2026-01-01' 应只剩 1 行，实际 %d 行（重复行未清理）", cnt)
	}
	var content string
	if err := db.Dao.Raw("SELECT content FROM daily_reviews WHERE review_date = ?", "2026-01-01").Scan(&content).Error; err != nil {
		t.Fatalf("读取保留行失败: %v", err)
	}
	if content != "新" {
		t.Errorf("去重应保留最新一行（id 最大），实际保留的是 %q", content)
	}
	// 不重复的日期不得被误删
	var total int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM daily_reviews").Scan(&total).Error; err != nil {
		t.Fatalf("统计总行数失败: %v", err)
	}
	if total != 2 {
		t.Errorf("去重后总行数应为 2（'2026-01-01' 1 行 + '2026-01-02' 1 行），实际 %d", total)
	}

	// 唯一约束此刻应真正生效
	if err := db.Dao.Exec("INSERT INTO daily_reviews (review_date, status, content) VALUES ('2026-01-01','success','重复')").Error; err == nil {
		t.Errorf("唯一索引生效时，同 (user_id, 日期) 重复插入应当失败，但成功了")
	}

	// 二次迁移：幂等，且索引仍为唯一
	MigrateUserIsolationSchema()
	if !indexIsUnique(t, "idx_daily_review_unique") {
		t.Errorf("二次迁移后索引退化为非唯一，幂等性被破坏")
	}
}

// TestIsolationDegradedIndexRepairedOnNextRun 覆盖「历史降级残留」的修复：
//
// 模拟旧版本留下的普通索引（列正确但 unique=0），
// 断言下一次迁移会把它重建为唯一索引（EDGE-05 的核心诉求）。
func TestIsolationDegradedIndexRepairedOnNextRun(t *testing.T) {
	origDao := db.Dao
	defer func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	tmp := t.TempDir() + "/degraded.db"
	db.Init(tmp)

	mustExec(t, `CREATE TABLE daily_reviews (
		id integer PRIMARY KEY AUTOINCREMENT,
		user_id integer DEFAULT 0,
		review_date text,
		status text DEFAULT 'pending',
		content text
	)`)
	// 降级残留：列正确，但不是唯一索引
	mustExec(t, `CREATE INDEX idx_daily_review_unique ON daily_reviews(user_id, review_date)`)
	mustExec(t, `INSERT INTO daily_reviews (user_id, review_date, status, content) VALUES
		(0,'2026-01-01','success','A'),(1,'2026-01-01','success','B')`)

	if indexIsUnique(t, "idx_daily_review_unique") {
		t.Fatal("前置条件不满足：初始索引本应是普通索引")
	}

	MigrateUserIsolationSchema()

	if !indexIsUnique(t, "idx_daily_review_unique") {
		t.Errorf("迁移未把降级残留的普通索引重建为唯一索引（EDGE-05 未闭环）")
	}
	// 不同用户同日期必须都能留下
	var cnt int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM daily_reviews").Scan(&cnt).Error; err != nil {
		t.Fatalf("统计行数失败: %v", err)
	}
	if cnt != 2 {
		t.Errorf("不同用户的同日数据不应被清理，实际剩余 %d 行", cnt)
	}
}

// indexIsUnique 判断索引是否为唯一索引。
func indexIsUnique(t *testing.T, indexName string) bool {
	t.Helper()
	var rows []struct {
		Name   string
		Unique int
	}
	tables := []string{"daily_reviews", "morning_strategies"}
	for _, table := range tables {
		if err := db.Dao.Raw(fmt.Sprintf("SELECT name, \"unique\" FROM pragma_index_list('%s')", table)).Scan(&rows).Error; err != nil {
			continue
		}
		for _, r := range rows {
			if r.Name == indexName {
				return r.Unique == 1
			}
		}
	}
	return false
}
