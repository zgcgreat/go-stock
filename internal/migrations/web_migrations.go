package migrations

import (
	"fmt"
	"log"
	"strings"

	"go-stock/backend/data"
	"go-stock/backend/db"
)

// ApplyWebCompatibilityMigrations applies SQLite column patches required by the Web edition.
// Keep these Web-specific compatibility patches outside webserver route registration to reduce
// conflicts when syncing upstream server.go changes.
//
// 014 批次 F23（EDGE-14）：返回错误，Web 端据此决定是否拒绝启动。
// 用户隔离 schema 迁移若出现「隔离失效级失败」（目标表没能补上 user_id 列），
// 该表的跨用户过滤在运行时是不成立的 —— 服务照常启动等于对外宣称隔离有效而实际越权。
// 因此这里把该类失败向上传递，由 web/main.go 做 fail-closed（拒绝启动）。
func ApplyWebCompatibilityMigrations() error {
	migrateUserIDColumns([]string{
		"settings",              // data.Settings
		"ai_config",             // data.AIConfig
		"followed_stock",        // data.FollowedStock
		"trading_records",       // data.TradingRecord
		"cron_tasks",            // models.CronTask
		"ai_assistant_sessions", // models.AiAssistantSession
		"ai_recommend_stocks",   // models.AiRecommendStocks
		"followed_fund",         // data.FollowedFund
		"stock_groups",          // data.Group
		"group_stock_info",      // data.GroupStock
		"ai_response_result",    // models.AIResponseResult
		"daily_operation_plan",  // models.DailyOperationPlan
	})

	migrateSettingsMissingColumns()
	migrateAIConfigMissingColumns()

	// 004 批2：signal_record 用户隔离（补列 + 唯一索引重建，桌面/WEB 同一实现）
	data.MigrateSignalRecordSchema()

	// 014 批 T08：用户隔离 schema 迁移（8 张表补 user_id 列 + daily_reviews/morning_strategies
	// 单列日期唯一索引重建为 (user_id, 日期) 复合唯一索引）。
	// 实现在 backend/data，桌面 main.go 同步调用，保证共用同一 stock.db 的两侧 schema 一致。
	report := data.MigrateUserIsolationSchema()
	for _, d := range report.Degraded {
		log.Printf("[WARN] 用户隔离迁移功能降级：%s", d)
	}

	// 022 批次：共享/私有边界的存量治理（NULL user_id 归一 + 重复 AI 配置收敛）。
	// 桌面 main.go 同步调用，保证共用同一 stock.db 的两侧数据状态一致。
	sharedReport := data.MigrateSharedAIConfigData()
	if summary := sharedReport.Summary(); summary != "" {
		log.Printf("[INFO] %s", summary)
	}

	// 024 批次：custom_strategies 是共享型数据（读路径全开），存量私有行归并为共享行。
	// 桌面 main.go 同步调用，保证共用同一 stock.db 的两侧数据状态一致。
	customStrategyReport := data.MigrateSharedCustomStrategyData()
	if summary := customStrategyReport.Summary(); summary != "" {
		log.Printf("[INFO] %s", summary)
	}

	// 025 批次：skills / mcp_servers 定性纠正为共享型，存量归属归正。
	// 桌面 main.go 同步调用，保证共用同一 stock.db 的两侧数据状态一致。
	sharedConfigReport := data.MigrateSharedConfigData()
	if summary := sharedConfigReport.Summary(); summary != "" {
		log.Printf("[INFO] %s", summary)
	}

	// 027 批次 F4：定时任务 params 里悬空的 aiConfigId 归一
	//（实测 cron_tasks.id=1 引用 aiConfigId=173，该配置已不存在 → 任务每次触发必然失败）。
	// 桌面 main.go 同步调用，保证共用同一 stock.db 的两侧数据状态一致。
	if fixed, err := data.MigrateCronTaskDanglingAIConfigRefs(); err != nil {
		log.Printf("[WARN] 定时任务悬空 AI 配置引用归一失败: %v", err)
	} else if fixed > 0 {
		log.Printf("[INFO] 定时任务悬空 AI 配置引用归一：修复 %d 条", fixed)
	}

	migrateFollowedFundLegacyFields()

	if report.HasFatal() {
		return fmt.Errorf("用户隔离 schema 迁移失败（%d 项隔离失效）：%s；"+
			"为避免「隔离声明存在、实际越权」，Web 端拒绝启动。请检查数据库文件权限/占用后重启",
			len(report.Fatal), strings.Join(report.Fatal, "; "))
	}
	return nil
}

// migrateFollowedFundLegacyFields 回填 followed_fund 的 legacy 字段（code/name）。
// FundBasic 关联（foreignKey:Code）与前端组件均依赖 code/name，
// 早期 Web 端只写 fund_code/fund_name 导致关联失败、页面空白。
func migrateFollowedFundLegacyFields() {
	result := db.Dao.Exec("UPDATE followed_fund SET code = fund_code, name = fund_name WHERE code = '' AND fund_code <> ''")
	if result.Error != nil {
		log.Printf("Migrate followed_fund legacy fields failed: %v", result.Error)
		return
	}
	if result.RowsAffected > 0 {
		log.Printf("Migrated: Backfilled %d followed_fund rows (code/name <- fund_code/fund_name)", result.RowsAffected)
	}
}

func migrateUserIDColumns(tableNames []string) {
	for _, tableName := range tableNames {
		migrateUserIDColumn(tableName)
	}
}

// migrateUserIDColumn ensures that a table has a user_id column.
func migrateUserIDColumn(tableName string) {
	var count int64
	db.Dao.Raw("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?", tableName, "user_id").Scan(&count)
	if count == 0 {
		db.Dao.Exec("ALTER TABLE " + tableName + " ADD COLUMN user_id INTEGER DEFAULT 0")
		log.Printf("Migrated: Added user_id column to %s", tableName)
	}
}

// migrateSettingsMissingColumns ensures that settings includes fields added after initial Web deployment.
// GORM AutoMigrate may not add columns reliably on SQLite in older deployed databases.
func migrateSettingsMissingColumns() {
	tableName := "settings"
	columns := map[string]string{
		"update_channel":            "VARCHAR(20) DEFAULT ''",
		"prompt_plaza_api_base":     "VARCHAR(255) DEFAULT ''",
		"browser_pool_size":         "INTEGER DEFAULT 0",
		"enable_push_news":          "INTEGER DEFAULT 0",
		"enable_only_push_red_news": "INTEGER DEFAULT 0",
		"qgqp_b_id":                 "VARCHAR(100) DEFAULT ''",
		"iwencai_api_key":           "VARCHAR(255) DEFAULT ''",
		"em_api_key":                "VARCHAR(255) DEFAULT ''",
		"window_width":              "INTEGER DEFAULT 0",
		"window_height":             "INTEGER DEFAULT 0",
		"http_proxy":                "TEXT DEFAULT ''",
		"http_proxy_enabled":        "INTEGER DEFAULT 0",
		"enable_agent":                 "INTEGER DEFAULT 0",
		"long_term_memory_ai_config_id": "INTEGER DEFAULT 0",
		"profile_learn_ai_config_id":    "INTEGER DEFAULT 0",
	}

	migrateMissingColumns(tableName, columns)
}

// migrateAIConfigMissingColumns ensures ai_config includes fields added after early deployments.
func migrateAIConfigMissingColumns() {
	tableName := "ai_config"
	columns := map[string]string{
		"user_id":            "INTEGER DEFAULT 0",
		"http_proxy":         "TEXT DEFAULT ''",
		"http_proxy_enabled": "INTEGER DEFAULT 0",
		"session_id":         "VARCHAR(64) DEFAULT ''",
		"thinking":           "INTEGER DEFAULT 0",
	}

	migrateMissingColumns(tableName, columns)
}

func migrateMissingColumns(tableName string, columns map[string]string) {
	for colName, colType := range columns {
		var count int64
		db.Dao.Raw("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?", tableName, colName).Scan(&count)
		if count == 0 {
			sql := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", tableName, colName, colType)
			db.Dao.Exec(sql)
			log.Printf("Migrated: Added column %s to %s", colName, tableName)
		}
	}
}
