package data

// user_isolation_cleanup.go —— 014 批次 T21「存量清洗」的核心逻辑。
//
// 放在 backend/data 而不是 tools/fix-user-isolation 里，是为了让
//   - 命令行工具（tools/fix-user-isolation）只做「参数解析 + 备份 + 打印」；
//   - 自动化验证器（tools/isolation-verify 的 IV-22）能直接调用同一份逻辑，
//     断言「dry-run 零写入」与「apply 幂等」；
// 两侧共用一份实现，避免「测的和跑的不是一个东西」。
//
// 三条硬约束（对应 AC-25/26/27）：
//  1. 默认 dry-run：PlanUserIsolationCleanup 只读不写；
//  2. apply 前必须备份（由命令层负责，本文件只负责事务内的变更）；
//  3. 幂等：同一份库反复执行，第二次开始没有待办变更。

import (
	"fmt"
	"reflect"
	"strings"

	"go-stock/backend/db"

	"gorm.io/gorm"
)

// valueToString 把字段值转成字符串（用于比较密钥是否逐字节相同）。
func valueToString(v reflect.Value) string {
	if !v.IsValid() {
		return ""
	}
	if v.Kind() == reflect.String {
		return v.String()
	}
	return fmt.Sprintf("%v", v.Interface())
}

// CleanupChange 描述一处将要发生（或已经发生）的变更。
type CleanupChange struct {
	Table      string `json:"table"`
	UserID     uint   `json:"userId,omitempty"`
	Column     string `json:"column,omitempty"`
	BeforeMask string `json:"beforeMasked"`
	AfterMask  string `json:"afterMasked"`
	Action     string `json:"action"`
	Note       string `json:"note,omitempty"`

	// rawBefore 保存未掩码的旧值，仅供 ApplyUserIsolationCleanup 生成带条件的
	// UPDATE 使用（保证「只清理确实等于旧值的行」，也不会被序列化到报告里）。
	rawBefore string
}

// CleanupPlan 清洗计划。
type CleanupPlan struct {
	// SecretResets：用户行中「与全局行逐字节相同」的密钥字段将被清空。
	SecretResets []CleanupChange `json:"secretResets"`
	// AIConfigRelocations：user_id IS NULL 的 ai_config 行将被归位到 user_id=0。
	AIConfigRelocations []CleanupChange `json:"aiConfigRelocations"`
	// ManualReview：归属无法自动判定、需人工确认的清单。
	ManualReview []CleanupChange `json:"manualReview"`
}

// Total 返回计划中的变更总数。
func (p *CleanupPlan) Total() int {
	if p == nil {
		return 0
	}
	return len(p.SecretResets) + len(p.AIConfigRelocations)
}

// maskSecret 掩码敏感值：保留首尾各 2 位，中间用 * 填充。
// 目的是让清洗清单可以安全地打印给人看，而不会二次泄露密钥。
func maskSecret(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	r := []rune(v)
	if len(r) <= 4 {
		return strings.Repeat("*", len(r))
	}
	return string(r[:2]) + strings.Repeat("*", len(r)-4) + string(r[len(r)-2:])
}

// resolveConn 允许调用方传入自己的连接；为 nil 时回退到全局 db.Dao。
func resolveConn(conn *gorm.DB) *gorm.DB {
	if conn != nil {
		return conn
	}
	return db.Dao
}

// PlanUserIsolationCleanup 计算存量清洗计划，**只读不写**。
//
// 清洗语义：
//  1. 用户行中「与全局行（user_id=0）逐字节相同」的密钥字段 → 清空。
//     用户自己配的、不同于全局的密钥**保留**（那是用户的私有配置，不是扩散副本）。
//  2. ai_config 中 user_id IS NULL 的行 → 归位到 user_id=0（不删行，
//     管理员的真实付费配置必须保住）。
//  3. signal_trade_record 等历史流水无法自动判定归属 → 只出清单，不动数据。
func PlanUserIsolationCleanup(conn *gorm.DB) (*CleanupPlan, error) {
	c := resolveConn(conn)
	if c == nil {
		return nil, fmt.Errorf("数据库未初始化")
	}
	plan := &CleanupPlan{
		SecretResets:        []CleanupChange{},
		AIConfigRelocations: []CleanupChange{},
		ManualReview:        []CleanupChange{},
	}

	// --- 1) 密钥扩散副本 ---
	var globalRow Settings
	globalFound := false
	if err := c.Model(&Settings{}).Where("user_id = ?", 0).First(&globalRow).Error; err == nil {
		globalFound = true
	}
	globalValues := map[string]string{}
	if globalFound {
		fields := jsonFieldValues(reflect.ValueOf(&globalRow).Elem())
		for jsonName, column := range sensitiveSettingColumns {
			if v, ok := fields[jsonName]; ok {
				globalValues[column] = valueToString(v)
			}
		}
	}

	var userRows []Settings
	if err := c.Model(&Settings{}).Where("user_id > 0").Find(&userRows).Error; err != nil {
		return nil, fmt.Errorf("读取用户配置行失败: %w", err)
	}
	for i := range userRows {
		row := userRows[i]
		fields := jsonFieldValues(reflect.ValueOf(&row).Elem())
		for jsonName, column := range sensitiveSettingColumns {
			v, ok := fields[jsonName]
			if !ok {
				continue
			}
			cur := valueToString(v)
			if strings.TrimSpace(cur) == "" {
				continue // 本来就没配，无需处理
			}
			gv, ok := globalValues[column]
			if !ok || strings.TrimSpace(gv) == "" {
				continue // 全局行没配这个字段，无法判定是「扩散副本」
			}
			if cur != gv {
				continue // 用户自己配的，保留
			}
			plan.SecretResets = append(plan.SecretResets, CleanupChange{
				Table:      "settings",
				UserID:     row.UserID,
				Column:     column,
				BeforeMask: maskSecret(cur),
				AfterMask:  "",
				Action:     "clear",
				Note:       "与全局行逐字节相同，判定为历史扩散副本",
				rawBefore:  cur,
			})
		}
	}

	// --- 2) ai_config 孤儿行归位 ---
	type orphanRow struct {
		ID   uint
		Name string
	}
	var orphans []orphanRow
	if err := c.Raw("SELECT id, name FROM ai_config WHERE user_id IS NULL ORDER BY id").Scan(&orphans).Error; err != nil {
		return nil, fmt.Errorf("读取孤儿 AI 配置失败: %w", err)
	}
	for _, o := range orphans {
		plan.AIConfigRelocations = append(plan.AIConfigRelocations, CleanupChange{
			Table:      "ai_config",
			Column:     "user_id",
			BeforeMask: "NULL",
			AfterMask:  "0",
			Action:     "relocate",
			Note:       fmt.Sprintf("AI 配置 #%d (%s) 归位到全局", o.ID, o.Name),
		})
	}

	// --- 3) 需人工确认的清单 ---
	var legacySignals int64
	if err := c.Raw("SELECT COUNT(*) FROM signal_trade_record WHERE user_id = 0").Row().Scan(&legacySignals); err == nil && legacySignals > 0 {
		plan.ManualReview = append(plan.ManualReview, CleanupChange{
			Table:      "signal_trade_record",
			Column:     "user_id",
			BeforeMask: "0",
			AfterMask:  "0",
			Action:     "manual",
			Note:       fmt.Sprintf("%d 行历史信号流水归属 user_id=0，无法自动判定实际用户，需人工确认", legacySignals),
		})
	}
	var orphanSettings int64
	if err := c.Raw("SELECT COUNT(*) FROM settings WHERE user_id IS NULL").Row().Scan(&orphanSettings); err == nil && orphanSettings > 0 {
		plan.ManualReview = append(plan.ManualReview, CleanupChange{
			Table:      "settings",
			Column:     "user_id",
			BeforeMask: "NULL",
			AfterMask:  "0",
			Action:     "manual",
			Note:       fmt.Sprintf("%d 行 settings 归属为空，需人工确认", orphanSettings),
		})
	}

	return plan, nil
}

// ApplyUserIsolationCleanup 按计划执行清洗（单事务内完成）。
//
// 幂等性：每条 UPDATE 都带「旧值」条件，重复执行时因为值已变而命中 0 行，
// 因此第二次执行不会有任何实际写入。
func ApplyUserIsolationCleanup(conn *gorm.DB, plan *CleanupPlan) error {
	c := resolveConn(conn)
	if c == nil {
		return fmt.Errorf("数据库未初始化")
	}
	if plan == nil {
		return fmt.Errorf("清洗计划为空")
	}
	return c.Transaction(func(tx *gorm.DB) error {
		for _, ch := range plan.SecretResets {
			if ch.Column == "" {
				continue
			}
			// 用「旧值」做条件，避免误改已被用户改过的行；同时天然幂等：
			// 第二次执行时值已变为 ''，条件不再命中。
			res := tx.Exec(fmt.Sprintf("UPDATE settings SET `%s` = '' WHERE user_id = ? AND `%s` = ?",
				ch.Column, ch.Column), ch.UserID, ch.rawBefore)
			if res.Error != nil {
				return fmt.Errorf("清理 settings.%s 失败: %w", ch.Column, res.Error)
			}
		}
		if len(plan.AIConfigRelocations) > 0 {
			res := tx.Exec("UPDATE ai_config SET user_id = 0 WHERE user_id IS NULL")
			if res.Error != nil {
				return fmt.Errorf("归位 ai_config 失败: %w", res.Error)
			}
		}
		return nil
	})
}

// PlanAndApply 一步到位：先算计划再执行（供不想分两步的调用方使用）。
func PlanAndApply(conn *gorm.DB) (*CleanupPlan, error) {
	plan, err := PlanUserIsolationCleanup(conn)
	if err != nil {
		return nil, err
	}
	if err := ApplyUserIsolationCleanup(conn, plan); err != nil {
		return nil, err
	}
	return plan, nil
}
