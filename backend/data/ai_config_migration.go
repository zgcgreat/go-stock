package data

// 本文件是 022 批次「私有才隔离 / 共享只存一份」的**存量数据治理**。
//
// 治理两件事：
//
//  1. **NULL user_id 归一**：
//     桌面时代（用户隔离落地之前）写入的行没有 user_id，列值为 NULL。
//     SQLite 下 `user_id = 0` **匹配不到 NULL**，于是这些行既不属于任何用户、
//     也读不出来 —— 全局 AI 配置就是这么"消失"的（021 遗留②）。
//     对语义上就是「桌面 / 全局」的行，归一到 user_id = 0 即恢复可见。
//
//  2. **重复 AI 配置收敛**：
//     014 批次把共享 AI 配置复制进每个用户，导致同一份配置在库里堆成 N 份
//     （实测 user_id=1 名下 80 行，11 个配置各重复 8 次）。
//     收敛到每组一份，并把所有引用重写到保留行（避免悬空引用）。
//
// ## 明确不做的事
//
//	**不归一 chat_memory 的 NULL 行**。
//	chat_memory 是「对话历史」，属于用户私有数据；那批 NULL 行是 Web 端早期
//	漏写 user_id 造成的**归属缺失**，不是桌面时代的全局数据。若把它们归到 0，
//	等于把用户的私有对话历史变成全局数据 —— 桌面语义（userID=0 不过滤）下
//	任何实例都能读到，属于**越权**。宁可保持 NULL（读不到 = 不可见），
//	也不制造越权面。
//
// 迁移幂等：重复执行不报错、不重复改动。
// 桌面端（main.go）与 Web 端（internal/migrations）两侧启动都必须执行，
// 保证共用同一个 stock.db 的两侧 schema/数据状态一致。

import (
	"encoding/json"
	"fmt"
	"strings"

	"go-stock/backend/db"
	"go-stock/backend/logger"
)

// SharedDataMigrationReport 存量治理结果。
type SharedDataMigrationReport struct {
	// NormalizedRows 归一到 user_id=0 的行数。
	NormalizedRows int64
	// DedupedRows 删除的重复行数。
	DedupedRows int64
	// RewrittenRefs 重写到保留行的引用数。
	RewrittenRefs int64
	// CollapsedCrossOwner 收敛掉的「共享配置私有复制品」行数（023 批次 F9）。
	CollapsedCrossOwner int64
}

// Summary 返回一行可读摘要。
func (r *SharedDataMigrationReport) Summary() string {
	if r == nil {
		return ""
	}
	return fmt.Sprintf("共享/私有边界治理：归一 %d 行、收敛重复 %d 行（其中跨 owner 复制品 %d 行）、重写引用 %d 处",
		r.NormalizedRows, r.DedupedRows, r.CollapsedCrossOwner, r.RewrittenRefs)
}

// sharedDataNullUserIDTables 需要把 `user_id IS NULL` 归一为 0 的表。
//
// 判定标准（两条同时满足）：
//
//	① 语义上就是「桌面 / 实例级全局」的数据；
//	② 不含任何用户私有内容。
//
// **chat_memory 刻意不在此列**（用户私有，漏写归属，归 0 即越权）。
var sharedDataNullUserIDTables = []string{
	"ai_config",          // data.AIConfig —— 实例级 AI 配置，所有用户都能看到的那一份
	"daily_reviews",      // models.DailyReview —— 桌面时代复盘
	"morning_strategies", // models.MorningStrategy —— 桌面时代盘前策略
}

// MigrateSharedAIConfigData 执行 022 批次的存量数据治理（幂等）。
//
// 调用时机：桌面 main.go 与 Web internal/migrations 各自启动时都调用一次。
func MigrateSharedAIConfigData() *SharedDataMigrationReport {
	report := &SharedDataMigrationReport{}
	if db.Dao == nil {
		logger.SugaredLogger.Warn("migrate shared ai config data skipped: db not initialized")
		return report
	}
	report.NormalizedRows = normalizeNullUserIDs(sharedDataNullUserIDTables)
	// 023 批次 F9：先做零值归一（不改变读取语义，只让相等判断可用），
	// 再收敛同 owner 重复，最后收敛跨 owner 的「共享配置复制品」。
	normalizedZeroValues := normalizeAIConfigZeroValues()
	deduped, rewritten := dedupeAIConfigs()
	collapsed, collapsedRefs := collapseCrossOwnerAICopies()
	report.DedupedRows = deduped + collapsed
	report.CollapsedCrossOwner = collapsed
	report.RewrittenRefs = rewritten + collapsedRefs
	report.NormalizedRows += normalizedZeroValues
	if report.NormalizedRows > 0 || report.DedupedRows > 0 || report.RewrittenRefs > 0 {
		logger.SugaredLogger.Infof("migrate shared ai config data: %s", report.Summary())
	}
	return report
}

// normalizeNullUserIDs 把指定表的 user_id NULL 行归一为 0。
func normalizeNullUserIDs(tables []string) int64 {
	var total int64
	for _, table := range tables {
		if !sqliteTableExists(table) || !sqliteColumnExists(table, "user_id") {
			continue
		}
		res := db.Dao.Exec(fmt.Sprintf("UPDATE %s SET user_id = 0 WHERE user_id IS NULL", table))
		if res.Error != nil {
			logger.SugaredLogger.Errorf("migrate shared data: normalize %s.user_id failed: %s", table, res.Error.Error())
			continue
		}
		if res.RowsAffected > 0 {
			logger.SugaredLogger.Infof("Migrated: normalized %d rows in %s (user_id NULL -> 0)", res.RowsAffected, table)
		}
		total += res.RowsAffected
	}
	return total
}

// dedupeAIConfigs 把内容完全相同的 AI 配置收敛成一份。
//
// 分组键：user_id + 内容指纹（见 aiConfigFingerprint）。
//   - 同组内保留**一行**：优先取存活的行（其中主键最小）；整组都是软删行时
//     取主键最小的那行，保证引用它的外键 ID 仍然可达。
//   - 其余行删除前，先把指向它们的引用重写到保留行；
//   - 跨用户的同内容行**在本函数内不合并**：本函数只管「同一 owner 内的重复」。
//     跨 owner 的收敛由 collapseCrossOwnerAICopies 负责，且那里的判据严格得多
//     （要求 api_key / extra_headers 与共享行逐字符相同）——
//     绝不能无条件跨 user_id 合并：用户可能有自己不同的 key（反例见该函数注释）。
//
// 软删残留（014 时代「软删全部 + 重建」留下的行）一并纳入收敛范围：
// 它们对 GORM 查询不可见，是纯垃圾，却持续占空间并干扰审计
// （实测本机库 ai_config 89 行里 70 行是这类残留）。
//
// 返回：删除的行数、重写的引用数。
func dedupeAIConfigs() (deleted int64, rewritten int64) {
	if !sqliteTableExists("ai_config") {
		return 0, 0
	}
	// Unscoped：把软删残留也加载进来，否则 GORM 默认过滤 deleted_at，
	// 会让「重复」根本看不见（010 的教训：默认查询看不见 ≠ 不存在）。
	var all []*AIConfig
	if err := db.Dao.Unscoped().Model(&AIConfig{}).Order("id asc").Find(&all).Error; err != nil {
		logger.SugaredLogger.Errorf("migrate shared data: load ai_config failed: %s", err.Error())
		return 0, 0
	}

	// 分组：key = user_id \x00 指纹
	groups := make(map[string][]*AIConfig)
	order := make([]string, 0, len(all))
	for _, c := range all {
		key := fmt.Sprintf("%d\x00%s", c.UserID, aiConfigFingerprint(c))
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], c)
	}

	for _, key := range order {
		items := groups[key]
		if len(items) < 2 {
			continue
		}
		// keeper：优先存活行（主键最小）；整组皆软删时取主键最小者，保持 ID 可达。
		keep := items[0]
		for _, it := range items {
			if !it.DeletedAt.Valid {
				keep = it
				break
			}
		}
		for _, dup := range items {
			if dup.ID == keep.ID {
				continue
			}
			rewritten += rewriteAIConfigReferences(dup.ID, keep.ID)
			res := db.Dao.Unscoped().Where("id = ? AND user_id = ?", dup.ID, keep.UserID).Delete(&AIConfig{})
			if res.Error != nil {
				logger.SugaredLogger.Errorf("migrate shared data: delete duplicate ai_config %d failed: %s", dup.ID, res.Error.Error())
				continue
			}
			deleted += res.RowsAffected
		}
		logger.SugaredLogger.Warnf("Migrated: collapsed %d duplicate ai_config rows into id=%d (user_id=%d)",
			len(items)-1, keep.ID, keep.UserID)
	}
	return deleted, rewritten
}

// normalizeAIConfigZeroValues 把 ai_config 的可空列的 NULL 归一为「零值表示」。
//
// 023 批次 F9（前置步骤）。为什么需要：
//
//	SQLite 同一列可以同时存在 NULL 与 ''（空串）两种「空」的表示，
//	它们在 GORM 读出来时都是零值（"" / 0），但**逐字符比较时不相等**。
//	本机库实测：共享行 id=4（embedding_model=NULL）与它的私有副本 id=375
//	（embedding_model=''）因此永远无法被判为「同一条配置」。
//
// 归一的是「表示方式」，不是「内容」：
//   - embedding_model: NULL → 空串（GORM 读 NULL 本来就是空串）
//   - extra_headers:   NULL → 空串（同上）
//   - context_window:  NULL → 0  （GORM 读 NULL 本来就是 0）
//
// 因此**不改变任何读取语义**，只是让内容相等判断可用。
//
// 返回受影响的行数。
func normalizeAIConfigZeroValues() int64 {
	if !sqliteTableExists("ai_config") {
		return 0
	}
	total := int64(0)
	for _, spec := range []struct {
		column string
		zero   string
	}{
		{"embedding_model", "''"},
		{"extra_headers", "''"},
		{"context_window", "0"},
	} {
		res := db.Dao.Exec(
			"UPDATE ai_config SET " + spec.column + " = " + spec.zero + " WHERE " + spec.column + " IS NULL")
		if res.Error != nil {
			logger.SugaredLogger.Errorf("migrate shared data: normalize ai_config.%s failed: %s",
				spec.column, res.Error.Error())
			continue
		}
		total += res.RowsAffected
	}
	if total > 0 {
		logger.SugaredLogger.Infof("Migrated: normalized %d ai_config rows (NULL -> zero value)", total)
	}
	return total
}

// collapseCrossOwnerAICopies 把「共享配置的私有复制品」收敛回共享行。
//
// 023 批次 F9。这是 dedupeAIConfigs 的补充：
// dedupeAIConfigs 的分组键含 user_id，**跨 owner 的重复不合并**。
// 当时的理由是「私有配置与共享配置是两份不同的东西」——
// 但这在本库不成立：实测 3 对「私有副本」与共享行的 **api_key 逐字符相同**、
// created_at 时间值完全相同（仅 SQLite 日期格式不同），
// 且差异只在 context_window / extra_headers / embedding_model 的 NULL-vs-零值表示。
// 即：它们是**同一行被复制出来的复制品**，正是「共享数据被复制成 N 份」的残留形态。
//
// 收敛判据（三条**全部**满足才收敛，宁可留冗余、不可误删用户私有配置）：
//  1. 私有行的 api_key 与某条共享行**逐字符相同**；
//  2. 私有行的 extra_headers 与该共享行**逐字符相同**；
//  3. 两者的非机密内容实质相同（aiConfigContentEqual 的 13 个字段）。
//
// 反例（必须保留）：user_id=1 的 id=373 `deepseek` 与 id=303 同 key 但 thinking 不同
// —— 用户**有意**改过 thinking，属独立配置，判据 3 不满足 → 保留。
//
// 顺序：先重写引用（rewriteAIConfigReferences），后删行 —— 顺序不可颠倒。
// 返回：删除的行数、重写的引用数。
func collapseCrossOwnerAICopies() (deleted int64, rewritten int64) {
	if !sqliteTableExists("ai_config") {
		return 0, 0
	}
	var all []*AIConfig
	if err := db.Dao.Unscoped().Model(&AIConfig{}).Order("id asc").Find(&all).Error; err != nil {
		logger.SugaredLogger.Errorf("migrate shared data: load ai_config for cross-owner collapse failed: %s", err.Error())
		return 0, 0
	}

	// 共享行索引：key = api_key \x00 extra_headers（逐字符）
	sharedByCred := make(map[string][]*AIConfig)
	for _, c := range all {
		if c == nil || c.UserID != 0 {
			continue
		}
		key := c.ApiKey + "\x00" + c.ExtraHeaders
		sharedByCred[key] = append(sharedByCred[key], c)
	}
	if len(sharedByCred) == 0 {
		return 0, 0
	}

	for _, c := range all {
		if c == nil || c.UserID == 0 {
			continue // 共享行本身不参与
		}
		candidates := sharedByCred[c.ApiKey+"\x00"+c.ExtraHeaders]
		if len(candidates) == 0 {
			continue // 判据 1/2 不满足 → 用户的自有凭据，必须保留
		}
		var keeper *AIConfig
		for _, s := range candidates {
			if s == nil {
				continue
			}
			if !aiConfigContentEqual(c, s) {
				continue // 判据 3 不满足 → 用户改过参数，属独立配置，必须保留
			}
			if s.DeletedAt.Valid && !c.DeletedAt.Valid {
				continue // 共享行是软删残留而私有行存活 → 不收敛到不可见行
			}
			keeper = s
			break
		}
		if keeper == nil {
			continue
		}
		// 先重写引用，后删行（顺序不可颠倒）。
		rewritten += rewriteAIConfigReferences(c.ID, keeper.ID)
		res := db.Dao.Unscoped().Where("id = ? AND user_id = ?", c.ID, c.UserID).Delete(&AIConfig{})
		if res.Error != nil {
			logger.SugaredLogger.Errorf("migrate shared data: collapse cross-owner ai_config %d failed: %s",
				c.ID, res.Error.Error())
			continue
		}
		deleted += res.RowsAffected
		logger.SugaredLogger.Warnf(
			"Migrated: collapsed cross-owner ai_config copy id=%d (user_id=%d) into shared id=%d",
			c.ID, c.UserID, keeper.ID)
	}
	return deleted, rewritten
}

// 形如 settings.feishu_bot_ai_config_id。
var aiConfigIDReferenceColumns = []struct {
	Table string
	Col   string
}{
	{"settings", "feishu_bot_ai_config_id"},
	{"settings", "long_term_memory_ai_config_id"},
	{"settings", "profile_learn_ai_config_id"},
}

// rewriteAIConfigReferences 把所有指向 oldID 的 AI 配置引用改写到 newID。
//
// 覆盖三类引用源：
//  1. 任意表中名为 ai_config_id 的列（followed_stock / daily_reviews /
//     morning_strategies / prompt_backtest_tasks …，动态扫描，避免漏表）；
//  2. settings 里的三个具名列；
//  3. cron_tasks.params 里的 JSON 字段 aiConfigId。
func rewriteAIConfigReferences(oldID, newID uint) int64 {
	if oldID == 0 || newID == 0 || oldID == newID {
		return 0
	}
	var count int64

	// 1) 动态扫描 ai_config_id 列
	for _, table := range tablesWithColumn("ai_config_id") {
		sql := fmt.Sprintf("UPDATE %s SET ai_config_id = ? WHERE ai_config_id = ?", table)
		res := db.Dao.Exec(sql, newID, oldID)
		if res.Error != nil {
			logger.SugaredLogger.Errorf("migrate shared data: rewrite %s.ai_config_id failed: %s", table, res.Error.Error())
			continue
		}
		count += res.RowsAffected
	}

	// 2) settings 的具名列
	for _, ref := range aiConfigIDReferenceColumns {
		if !sqliteTableExists(ref.Table) || !sqliteColumnExists(ref.Table, ref.Col) {
			continue
		}
		sql := fmt.Sprintf("UPDATE %s SET %s = ? WHERE %s = ?", ref.Table, ref.Col, ref.Col)
		res := db.Dao.Exec(sql, newID, oldID)
		if res.Error != nil {
			logger.SugaredLogger.Errorf("migrate shared data: rewrite %s.%s failed: %s", ref.Table, ref.Col, res.Error.Error())
			continue
		}
		count += res.RowsAffected
	}

	// 3) cron_tasks.params 里的 JSON aiConfigId
	count += rewriteCronTaskAIConfigRef(oldID, newID)

	return count
}

// tablesWithColumn 返回所有具备指定列名的表（排除 sqlite 内部表）。
func tablesWithColumn(column string) []string {
	var names []string
	db.Dao.Raw("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&names)
	out := make([]string, 0, len(names))
	for _, name := range names {
		if sqliteColumnExists(name, column) {
			out = append(out, name)
		}
	}
	return out
}

// rewriteCronTaskAIConfigRef 重写 cron_tasks.params JSON 里的 aiConfigId。
func rewriteCronTaskAIConfigRef(oldID, newID uint) int64 {
	if !sqliteTableExists("cron_tasks") || !sqliteColumnExists("cron_tasks", "params") {
		return 0
	}
	var rows []struct {
		ID     uint
		Params string
	}
	if err := db.Dao.Table("cron_tasks").Select("id, params").Where("params LIKE ?", "%aiConfigId%").Find(&rows).Error; err != nil {
		return 0
	}
	var count int64
	for _, r := range rows {
		trimmed := strings.TrimSpace(r.Params)
		if trimmed == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(trimmed), &m); err != nil {
			continue
		}
		raw, ok := m["aiConfigId"]
		if !ok {
			continue
		}
		num, ok := raw.(float64)
		if !ok || uint(num) != oldID {
			continue
		}
		m["aiConfigId"] = newID
		buf, err := json.Marshal(m)
		if err != nil {
			continue
		}
		if res := db.Dao.Table("cron_tasks").Where("id = ?", r.ID).Update("params", string(buf)); res.Error == nil {
			count += res.RowsAffected
		}
	}
	return count
}
