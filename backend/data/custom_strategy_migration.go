package data

import (
	"fmt"

	"go-stock/backend/db"
	"go-stock/backend/models"
)

// CustomStrategyMigrationReport 自定义策略共享化迁移报告。
type CustomStrategyMigrationReport struct {
	// Reowned 归属由私有(user_id>0)改为共享(user_id=0)的行数。
	Reowned int64
	// Collapsed 内容完全重复而被合并掉的行数。
	Collapsed int64
}

// Summary 迁移报告摘要（供日志输出）。
func (r CustomStrategyMigrationReport) Summary() string {
	return fmt.Sprintf("自定义策略共享化：改归属 %d 行，合并重复 %d 行", r.Reowned, r.Collapsed)
}

// MigrateSharedCustomStrategyData 把 custom_strategies 的存量私有行归并为共享行。
//
// 024 批次 F3：修复「读共享 + 写私有」造成的副本 ——
//   - 读路径 GetCustomStrategyList / GetAllCustomStrategies 不带 user_id 条件（所有用户可见）；
//   - 写路径却按调用方用户落库 → 同一逻辑策略被逐用户复制成 N 份，且副本对所有用户可见。
//
// 判据（**保守**，宁可留冗余不可丢数据）：
//   - 改归属：user_id > 0 的行一律改成 user_id = 0，**保留全部行**；
//   - 合并重复：**仅当** (name, query, description, sort_order) 逐字符完全相同
//     才删多余行，保留 id 最小的一行。
//     同名但内容不同的行**全部保留** —— 它们是不同策略，只是重名。
//
// 幂等：二次运行「改归属 0 行、合并 0 行」。
func MigrateSharedCustomStrategyData() *CustomStrategyMigrationReport {
	report := &CustomStrategyMigrationReport{}
	if db.Dao == nil {
		return report
	}

	// 1) 改归属：私有行 → 共享行（不删任何行）
	if res := db.Dao.Model(&models.CustomStrategy{}).
		Where("user_id > ?", 0).
		Update("user_id", uint(CustomStrategySharedOwner)); res.Error != nil {
		return report
	} else {
		report.Reowned = res.RowsAffected
	}

	// 2) 合并完全重复的共享行
	type dupKey struct {
		name        string
		query       string
		description string
		sortOrder   int
	}
	var rows []models.CustomStrategy
	if err := db.Dao.Model(&models.CustomStrategy{}).
		Where("user_id = ?", CustomStrategySharedOwner).
		Order("id ASC").Find(&rows).Error; err != nil {
		return report
	}
	seen := make(map[dupKey]uint, len(rows))
	var dupIDs []uint
	for _, r := range rows {
		k := dupKey{r.Name, r.Query, r.Description, r.SortOrder}
		if _, ok := seen[k]; ok {
			dupIDs = append(dupIDs, r.ID)
			continue
		}
		seen[k] = r.ID
	}
	if len(dupIDs) > 0 {
		if res := db.Dao.Where("id IN ?", dupIDs).Delete(&models.CustomStrategy{}).Error; res == nil {
			report.Collapsed = int64(len(dupIDs))
		}
	}
	return report
}
