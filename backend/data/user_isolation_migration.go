package data

import (
	"fmt"
	"go-stock/backend/db"
	"go-stock/backend/logger"
	"strings"
)

// 014 批次 T08：用户隔离 schema 迁移（桌面 / WEB 两侧启动都必须执行）。
//
// 为什么放在 backend/data 而不是 internal/migrations：
//
//	internal/migrations/web_migrations.go 是 Web 专属兼容补丁文件，而桌面端与 Web 端
//	共用同一个 stock.db 文件。daily_reviews / morning_strategies 的唯一索引重建
//	（单列日期索引 → (user_id, 日期) 复合索引）属于 schema 语义变更，若只在 Web 侧执行，
//	桌面端单独启动时会遗留旧的单列唯一索引，两个实例交替启动会让索引状态随启动顺序漂移。
//	本文件与 data.MigrateSignalRecordSchema 保持同一模式：桌面 main.go 与 Web
//	internal/webserver 都调用它，保证同一份库在任何启动路径下得到相同 schema。
//
// 迁移特性：
//   - 幂等：重复执行不报错，已存在的列/索引不会被重复创建；
//   - 失败不阻断启动：任何一步出错只记日志，服务照常启动（避免迁移异常导致 Web 端起不来）；
//   - 只用 SQLite 已有的 pragma / sqlite_master 语法，不引入 SQLite 专有的新语法（STATIC-04）。

// isolationUserIDTables 需要补 user_id 列的表清单（014 批次 T04 已在模型层加了 UserID 字段）。
// 顺序与 03-tasks.md T08 一致。
var isolationUserIDTables = []string{
	"daily_reviews",         // models.DailyReview
	"morning_strategies",    // models.MorningStrategy
	"prompt_backtest_tasks", // models.PromptBacktestTask
	"prompt_backtest_picks", // models.PromptBacktestPick
	"skills",                // models.Skill
	"custom_strategies",     // models.CustomStrategy
	"mcp_servers",           // models.MCPServer
	"signal_trade_record",   // models.SignalTradeRecord
	"chat_memory",           // db.ChatMemory（014 批次 T13：对话历史按用户隔离）
	"agent_feedback",        // models.AgentFeedback（014 批次 T12：反馈按用户归属）
}

// isolationCompositeUniqueIndexes 需要把「单列唯一索引」重建为「(user_id, 日期列) 复合唯一索引」的表。
//
// 旧索引由 GORM 的无名 uniqueIndex 自动命名（形如 idx_daily_reviews_review_date），
// 实际名称在不同库上可能不一致，因此迁移不硬编码旧索引名，而是动态发现「唯一且列集合
// 恰好等于日期列」的索引并 DROP。
var isolationCompositeUniqueIndexes = []struct {
	Table      string
	DateColumn string
	IndexName  string
}{
	{Table: "daily_reviews", DateColumn: "review_date", IndexName: "idx_daily_review_unique"},
	{Table: "morning_strategies", DateColumn: "strategy_date", IndexName: "idx_morning_strategy_unique"},
}

// MigrateUserIsolationSchema 执行 014 批次 T08 的用户隔离 schema 迁移。
func MigrateUserIsolationSchema() {
	if db.Dao == nil {
		logger.SugaredLogger.Warn("migrate user isolation schema skipped: db not initialized")
		return
	}
	for _, table := range isolationUserIDTables {
		ensureUserIDColumn(table)
	}
	for _, spec := range isolationCompositeUniqueIndexes {
		rebuildCompositeUniqueIndex(spec.Table, spec.DateColumn, spec.IndexName)
	}
}

// ensureUserIDColumn 确保表存在且具备 user_id 列。
// 表不存在时跳过（表本身由 GORM AutoMigrate 负责创建），不做破坏性操作。
func ensureUserIDColumn(table string) {
	if !sqliteTableExists(table) {
		return
	}
	if sqliteColumnExists(table, "user_id") {
		return
	}
	if err := db.Dao.Exec("ALTER TABLE " + table + " ADD COLUMN user_id INTEGER DEFAULT 0").Error; err != nil {
		logger.SugaredLogger.Errorf("migrate isolation: add user_id to %s failed: %s", table, err.Error())
		return
	}
	logger.SugaredLogger.Infof("Migrated: added user_id column to %s", table)
}

// rebuildCompositeUniqueIndex 把单列日期唯一索引重建为 (user_id, 日期列) 复合唯一索引。
//
// 关键点：旧索引是 UNIQUE(review_date)，意味着「同一天全库只能有一条复盘」——
// 用户 B 当天生成复盘时会撞 UNIQUE 约束而写入失败，这本身就是隔离缺陷。
// 重建后语义变为「同一用户同一天一条」，不同用户可共存。
func rebuildCompositeUniqueIndex(table, dateColumn, indexName string) {
	if !sqliteTableExists(table) {
		return
	}
	if !sqliteColumnExists(table, "user_id") || !sqliteColumnExists(table, dateColumn) {
		return
	}

	// 1) DROP 旧的单列唯一索引（列集合恰好等于日期列）
	for _, legacy := range findLegacySingleColumnUniqueIndexes(table, dateColumn) {
		if err := db.Dao.Exec("DROP INDEX " + legacy).Error; err != nil {
			logger.SugaredLogger.Errorf("migrate isolation: drop legacy index %s failed: %s", legacy, err.Error())
			return
		}
		logger.SugaredLogger.Infof("Migrated: dropped legacy unique index %s (single column %s)", legacy, dateColumn)
	}

	// 2) 目标索引已存在且列正确 → 无需重建
	if cols := sqliteIndexColumns(indexName); len(cols) > 0 {
		if len(cols) == 2 && cols[0] == "user_id" && cols[1] == dateColumn {
			return
		}
		// 存在但列不对（例如被别处建成了别的组合）→ 先删再建
		if err := db.Dao.Exec("DROP INDEX " + indexName).Error; err != nil {
			logger.SugaredLogger.Errorf("migrate isolation: drop stale index %s failed: %s", indexName, err.Error())
			return
		}
	}

	// 3) 建复合唯一索引。存量数据若已存在 (user_id, 日期) 重复行则建索引会失败，
	//    此时降级为普通索引并记警告，保证服务可启动、查询仍有索引可用。
	createSQL := fmt.Sprintf("CREATE UNIQUE INDEX IF NOT EXISTS %s ON %s(user_id, %s)", indexName, table, dateColumn)
	if err := db.Dao.Exec(createSQL).Error; err != nil {
		logger.SugaredLogger.Warnf("migrate isolation: create unique index %s on %s(user_id, %s) failed (%s), fallback to non-unique index",
			indexName, table, dateColumn, err.Error())
		fallbackSQL := fmt.Sprintf("CREATE INDEX IF NOT EXISTS %s ON %s(user_id, %s)", indexName, table, dateColumn)
		if ferr := db.Dao.Exec(fallbackSQL).Error; ferr != nil {
			logger.SugaredLogger.Errorf("migrate isolation: create fallback index %s failed: %s", indexName, ferr.Error())
			return
		}
		return
	}
	logger.SugaredLogger.Infof("Migrated: created composite unique index %s on %s(user_id, %s)", indexName, table, dateColumn)
}

// findLegacySingleColumnUniqueIndexes 找出表上「唯一且列集合恰好等于目标列」的索引。
// sqlite_autoindex_* 是表级 UNIQUE 约束生成的隐式索引，不可直接 DROP，故跳过。
func findLegacySingleColumnUniqueIndexes(table, targetColumn string) []string {
	var rows []struct {
		Name   string
		Unique int
	}
	if err := db.Dao.Raw("SELECT name, \"unique\" FROM pragma_index_list(?)", table).Scan(&rows).Error; err != nil {
		logger.SugaredLogger.Errorf("migrate isolation: list indexes of %s failed: %s", table, err.Error())
		return nil
	}
	var legacy []string
	for _, row := range rows {
		if row.Unique == 0 || strings.HasPrefix(row.Name, "sqlite_autoindex_") {
			continue
		}
		cols := sqliteIndexColumns(row.Name)
		if len(cols) == 1 && cols[0] == targetColumn {
			legacy = append(legacy, row.Name)
		}
	}
	return legacy
}

// sqliteIndexColumns 返回索引的列名列表（按 seqno 排序）；索引不存在返回 nil。
func sqliteIndexColumns(indexName string) []string {
	var cols []string
	if err := db.Dao.Raw("SELECT name FROM pragma_index_info(?) ORDER BY seqno", indexName).Scan(&cols).Error; err != nil {
		return nil
	}
	return cols
}

// sqliteTableExists 判断表是否存在。
func sqliteTableExists(table string) bool {
	var count int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&count).Error; err != nil {
		return false
	}
	return count > 0
}

// sqliteColumnExists 判断表是否具备指定列。
func sqliteColumnExists(table, column string) bool {
	var count int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?", table, column).Scan(&count).Error; err != nil {
		return false
	}
	return count > 0
}
