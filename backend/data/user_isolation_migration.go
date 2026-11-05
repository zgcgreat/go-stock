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
//   - 失败分级上报（014 批次 F23 / EDGE-14）：
//     「缺 user_id 列」= 隔离失效级失败（Fatal），「唯一索引降级」= 功能降级（Degraded）；
//   - 只用 SQLite 已有的 pragma / sqlite_master 语法，不引入 SQLite 专有的新语法（STATIC-04）。
//
// EDGE-14 的分级理由：
//
//	原实现所有失败都只记日志然后继续启动 —— 服务照常提供，但**某张表根本没有 user_id 列**，
//	读写时按 user_id 过滤会静默失效（查到全站数据）。这是「隔离声明存在、隔离实际不成立」，
//	比启动失败危险得多：运维看到服务正常、日志只有一行 ERROR，却完全不知道越权已经发生。
//
//	因此：
//	  - Fatal（缺 user_id 列）→ Web 端拒绝启动（fail-closed），桌面端只记日志（userID=0 语义不依赖隔离）；
//	  - Degraded（唯一索引降级）→ 仅告警：唯一约束失效只影响「同用户同日一条」的业务约束，
//	    **不影响跨用户越权**，不值得为此拒绝启动。
type IsolationMigrationReport struct {
	// Fatal 隔离失效级失败：目标表未能补上 user_id 列，该表的跨用户过滤不成立。
	Fatal []string
	// Degraded 功能降级级失败：唯一索引未能建成（已降级为普通索引），不影响跨用户越权判定。
	Degraded []string
}

// HasFatal 判断是否存在隔离失效级失败。
func (r *IsolationMigrationReport) HasFatal() bool {
	return r != nil && len(r.Fatal) > 0
}

// Summary 返回人类可读的一行摘要（无失败时返回空串）。
func (r *IsolationMigrationReport) Summary() string {
	if r == nil || (len(r.Fatal) == 0 && len(r.Degraded) == 0) {
		return ""
	}
	return fmt.Sprintf("隔离迁移：隔离失效 %d 项、功能降级 %d 项", len(r.Fatal), len(r.Degraded))
}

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
	"ai_recommend_backtest", // models.AiRecommendBacktest（014 批次 F16：回测结果含提示词快照）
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
//
// 014 批次 F23（EDGE-14）：返回迁移报告，把「缺 user_id 列」（隔离失效）与
// 「唯一索引降级」（功能降级）区分开，供 Web 端决定是否 fail-closed 拒绝启动。
//
// 桌面端（main.go）忽略返回值即可 —— 桌面端 userID=0 语义不依赖隔离，保持零影响。
func MigrateUserIsolationSchema() *IsolationMigrationReport {
	report := &IsolationMigrationReport{}
	if db.Dao == nil {
		logger.SugaredLogger.Warn("migrate user isolation schema skipped: db not initialized")
		return report
	}
	for _, table := range isolationUserIDTables {
		if err := ensureUserIDColumn(table); err != nil {
			report.Fatal = append(report.Fatal, fmt.Sprintf("补 %s.user_id 列失败: %v", table, err))
		}
	}
	for _, spec := range isolationCompositeUniqueIndexes {
		if degraded, err := rebuildCompositeUniqueIndex(spec.Table, spec.DateColumn, spec.IndexName); err != nil {
			report.Degraded = append(report.Degraded,
				fmt.Sprintf("重建 %s(%s, %s) 唯一索引失败: %v", spec.Table, spec.IndexName, spec.DateColumn, err))
		} else if degraded {
			report.Degraded = append(report.Degraded,
				fmt.Sprintf("%s(%s, %s) 唯一索引已降级为普通索引", spec.Table, spec.IndexName, spec.DateColumn))
		}
	}
	for _, f := range report.Fatal {
		logger.SugaredLogger.Errorf("migrate isolation: [隔离失效] %s", f)
	}
	for _, d := range report.Degraded {
		logger.SugaredLogger.Warnf("migrate isolation: [功能降级] %s", d)
	}
	return report
}

// ensureUserIDColumn 确保表存在且具备 user_id 列。
// 表不存在时跳过（表本身由 GORM AutoMigrate 负责创建），不做破坏性操作。
func ensureUserIDColumn(table string) error {
	if !sqliteTableExists(table) {
		return nil
	}
	if sqliteColumnExists(table, "user_id") {
		return nil
	}
	if err := db.Dao.Exec("ALTER TABLE " + table + " ADD COLUMN user_id INTEGER DEFAULT 0").Error; err != nil {
		logger.SugaredLogger.Errorf("migrate isolation: add user_id to %s failed: %s", table, err.Error())
		return err
	}
	logger.SugaredLogger.Infof("Migrated: added user_id column to %s", table)
	return nil
}

// rebuildCompositeUniqueIndex 把单列日期唯一索引重建为 (user_id, 日期列) 复合唯一索引。
//
// 返回值：degraded 表示「唯一索引没建成、已降级为普通索引」；err 表示操作彻底失败。
//
// 关键点：旧索引是 UNIQUE(review_date)，意味着「同一天全库只能有一条复盘」——
// 用户 B 当天生成复盘时会撞 UNIQUE 约束而写入失败，这本身就是隔离缺陷。
// 重建后语义变为「同一用户同一天一条」，不同用户可共存。
func rebuildCompositeUniqueIndex(table, dateColumn, indexName string) (degraded bool, err error) {
	if !sqliteTableExists(table) {
		return false, nil
	}
	if !sqliteColumnExists(table, "user_id") || !sqliteColumnExists(table, dateColumn) {
		return false, nil
	}

	// 1) DROP 旧的单列唯一索引（列集合恰好等于日期列）
	for _, legacy := range findLegacySingleColumnUniqueIndexes(table, dateColumn) {
		if derr := db.Dao.Exec("DROP INDEX " + legacy).Error; derr != nil {
			logger.SugaredLogger.Errorf("migrate isolation: drop legacy index %s failed: %s", legacy, derr.Error())
			return false, derr
		}
		logger.SugaredLogger.Infof("Migrated: dropped legacy unique index %s (single column %s)", legacy, dateColumn)
	}

	// 2) 目标索引已存在且「列正确 + 是唯一索引」→ 无需重建
	//
	// 014 批次 F19（EDGE-05）：原实现只比对列集合，不检查 unique 标志。
	// 降级建的普通索引列集合完全正确 → 每次启动都判定「无需重建」→
	// 唯一约束永久失效，且降级是静默的（仅 WARN）。
	// 现在必须同时满足「列正确」与「唯一」才跳过。
	if cols := sqliteIndexColumns(indexName); len(cols) > 0 {
		if len(cols) == 2 && cols[0] == "user_id" && cols[1] == dateColumn && sqliteIndexIsUnique(indexName) {
			return false, nil
		}
		// 列正确但**不是唯一索引**（此前降级留下的普通索引）→ 删掉重建
		if len(cols) == 2 && cols[0] == "user_id" && cols[1] == dateColumn {
			logger.SugaredLogger.Warnf("migrate isolation: index %s on %s exists but is NOT unique, rebuilding", indexName, table)
		}
		// 存在但列不对（例如被别处建成了别的组合）→ 先删再建
		if derr := db.Dao.Exec("DROP INDEX " + indexName).Error; derr != nil {
			logger.SugaredLogger.Errorf("migrate isolation: drop stale index %s failed: %s", derr.Error())
			return false, derr
		}
	}

	// 3) 建复合唯一索引。
	//
	// 014 批次 F19（EDGE-19 同源）：存量数据若已存在 (user_id, 日期) 重复行，
	// 建唯一索引必然失败 → 降级为普通索引 → 唯一约束永久失效（EDGE-05）。
	// 因此先清理重复行：同一 (user_id, 日期) 只保留 id 最大的一条（即最新一次），
	// 其余删除。这些表的业务语义本就是「同用户同日期唯一」，
	// 重复行是历史脏数据，保留最新的一条即可。
	if removed := dedupeIsolationRows(table, dateColumn); removed > 0 {
		logger.SugaredLogger.Warnf("migrate isolation: removed %d duplicate rows on %s(user_id, %s) to allow unique index",
			removed, table, dateColumn)
	}

	createSQL := fmt.Sprintf("CREATE UNIQUE INDEX IF NOT EXISTS %s ON %s(user_id, %s)", indexName, table, dateColumn)
	if err := db.Dao.Exec(createSQL).Error; err != nil {
		logger.SugaredLogger.Warnf("migrate isolation: create unique index %s on %s(user_id, %s) failed (%s), fallback to non-unique index",
			indexName, table, dateColumn, err.Error())
		fallbackSQL := fmt.Sprintf("CREATE INDEX IF NOT EXISTS %s ON %s(user_id, %s)", indexName, table, dateColumn)
		if ferr := db.Dao.Exec(fallbackSQL).Error; ferr != nil {
			logger.SugaredLogger.Errorf("migrate isolation: create fallback index %s failed: %s", indexName, ferr.Error())
			return false, ferr
		}
		// 降级为普通索引：唯一约束失效，但跨用户过滤仍由 user_id 列保证 → 仅功能降级。
		return true, nil
	}
	logger.SugaredLogger.Infof("Migrated: created composite unique index %s on %s(user_id, %s)", indexName, table, dateColumn)
	return false, nil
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

// sqliteIndexIsUnique 判断指定索引是否为唯一索引。
//
// 014 批次 F19（EDGE-05）：幂等判断必须同时看「列集合」与「唯一标志」，
// 否则降级建的普通索引会被误判为「已就绪」，导致唯一约束永久失效。
func sqliteIndexIsUnique(indexName string) bool {
	var rows []struct {
		Name   string
		Unique int
	}
	// pragma_index_list 需要表名，而索引名需反查所属表；
	// SQLite 的 pragma_index_list 不接受索引名，故遍历所有带 user_id 的表。
	for _, table := range isolationUserIDTables {
		if err := db.Dao.Raw("SELECT name, \"unique\" FROM pragma_index_list(?)", table).Scan(&rows).Error; err != nil {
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

// dedupeIsolationRows 清理 (user_id, 日期列) 重复的行，返回删除行数。
//
// 014 批次 F19（EDGE-05）：唯一索引建不出来的唯一原因是存量重复行。
// 保留 id 最大（最新）的一行，删除其余 —— 这与「同用户同日唯一」的
// 业务语义一致，且是让唯一约束真正生效的前提。
//
// 只对本次要建复合唯一索引的表调用，不触碰其它表。
func dedupeIsolationRows(table, dateColumn string) int64 {
	if !sqliteTableExists(table) || !sqliteColumnExists(table, "user_id") || !sqliteColumnExists(table, dateColumn) {
		return 0
	}
	// 找出有重复的 (user_id, 日期) 组
	var dupGroups []struct {
		UserID  uint
		DateCol string
		KeepID  uint
	}
	sql := fmt.Sprintf(`SELECT user_id, %s AS date_col, MAX(id) AS keep_id
		FROM %s GROUP BY user_id, %s HAVING COUNT(*) > 1`, dateColumn, table, dateColumn)
	if err := db.Dao.Raw(sql).Scan(&dupGroups).Error; err != nil {
		logger.SugaredLogger.Errorf("migrate isolation: scan duplicate groups on %s failed: %s", table, err.Error())
		return 0
	}
	var removed int64
	for _, g := range dupGroups {
		del := fmt.Sprintf("DELETE FROM %s WHERE user_id = ? AND %s = ? AND id <> ?", table, dateColumn)
		res := db.Dao.Exec(del, g.UserID, g.DateCol, g.KeepID)
		if res.Error != nil {
			logger.SugaredLogger.Errorf("migrate isolation: dedupe %s failed: %s", table, res.Error.Error())
			continue
		}
		removed += res.RowsAffected
	}
	return removed
}
