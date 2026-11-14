package data

import (
	"fmt"

	"go-stock/backend/db"
	"go-stock/backend/models"
)

// SharedConfigMigrationReport 共享型配置归一迁移报告。
type SharedConfigMigrationReport struct {
	// Reowned 归属由私有(user_id>0)或 NULL 归正为共享(user_id=0)的行数。
	Reowned int64
	// NullNormalized 归属为 NULL 被归正为共享(user_id=0)的行数。
	NullNormalized int64
	// Collapsed 内容完全重复而被合并掉的行数。
	Collapsed int64
}

// Summary 迁移报告摘要（供日志输出）。
func (r SharedConfigMigrationReport) Summary() string {
	return fmt.Sprintf("共享型配置归一：改归属 %d 行，NULL 归一 %d 行，合并重复 %d 行",
		r.Reowned, r.NullNormalized, r.Collapsed)
}

// MigrateSharedConfigData 把 skills / mcp_servers 的存量归属归正为共享型（user_id=0）。
//
// 025 批次 F1/F2：这两张表是**共享型数据**（全局共享配置，写操作需管理员），
// 但历史上有两条路径会写出「非共享归属」的行：
//
//  1. **客户端伪造**：Web handler 的 ShouldBindJSON 直接绑定模型上的 json:"userId"，
//     客户端可提交 userId=999 → 落库成无主行。已通过改 json tag 为 "-" 阻断新写入
//     （见 models.Skill / models.MCPServer），本迁移负责收拾存量。
//  2. **NULL 归属**：user_id 列是后加的，早期行该列为 NULL。
//
// 判据（**保守**，宁可留冗余不可丢数据）：
//   - 改归属：user_id > 0 的行一律改成 user_id = 0，**保留全部行**；
//   - NULL 归一：user_id IS NULL 的行归正为 user_id = 0（NULL 在
//     `WHERE user_id = ?` 下永远不匹配 → 这些行对所有用户不可见）；
//   - 合并重复：**仅当**内容逐字段完全相同才删多余行，保留 id 最小的一行。
//     同名但内容不同的行**全部保留** —— 它们是不同配置，只是重名。
//
// 幂等：二次运行「改归属 0 行、NULL 归一 0 行、合并 0 行」。
func MigrateSharedConfigData() *SharedConfigMigrationReport {
	report := &SharedConfigMigrationReport{}
	if db.Dao == nil {
		return report
	}

	// 1) skills：归属归正 + NULL 归一
	report.Reowned += reownSharedRows(&models.Skill{}, SkillSharedOwner)
	report.NullNormalized += normalizeNullUserID(&models.Skill{}, SkillSharedOwner)
	report.Collapsed += collapseDuplicateSkills()

	// 2) mcp_servers：归属归正 + NULL 归一
	report.Reowned += reownSharedRows(&models.MCPServer{}, MCPServerSharedOwner)
	report.NullNormalized += normalizeNullUserID(&models.MCPServer{}, MCPServerSharedOwner)
	report.Collapsed += collapseDuplicateMCPServers()

	return report
}

// reownSharedRows 把 model 的 user_id > 0 行改为 sharedOwner，返回影响行数。
func reownSharedRows(model any, sharedOwner uint) int64 {
	res := db.Dao.Model(model).
		Where("user_id > ?", 0).
		Update("user_id", sharedOwner)
	if res.Error != nil {
		return 0
	}
	return res.RowsAffected
}

// normalizeNullUserID 把 model 的 user_id IS NULL 行归正为 sharedOwner，返回影响行数。
//
// 用 SQL 层的 IS NULL 判断（GORM 的 Where("user_id = ?", 0) 不匹配 NULL），
// 归一后才真正满足共享型「只存一份」的语义。
func normalizeNullUserID(model any, sharedOwner uint) int64 {
	res := db.Dao.Model(model).
		Where("user_id IS NULL").
		Update("user_id", sharedOwner)
	if res.Error != nil {
		return 0
	}
	return res.RowsAffected
}

// collapseDuplicateSkills 合并内容完全相同的技能行，返回删除行数。
func collapseDuplicateSkills() int64 {
	type dupKey struct {
		name            string
		description     string
		category        string
		systemPrompt    string
		examples        string
		triggerKeywords string
		mcpServerIDs    string
	}
	var rows []models.Skill
	if err := db.Dao.Model(&models.Skill{}).
		Where("user_id = ?", SkillSharedOwner).
		Order("id ASC").Find(&rows).Error; err != nil {
		return 0
	}
	seen := make(map[dupKey]uint, len(rows))
	var dupIDs []uint
	for _, r := range rows {
		k := dupKey{r.Name, r.Description, r.Category, r.SystemPrompt, r.Examples, r.TriggerKeywords, r.MCPServerIDs}
		if _, ok := seen[k]; ok {
			dupIDs = append(dupIDs, r.ID)
			continue
		}
		seen[k] = r.ID
	}
	if len(dupIDs) == 0 {
		return 0
	}
	if err := db.Dao.Where("id IN ?", dupIDs).Delete(&models.Skill{}).Error; err != nil {
		return 0
	}
	return int64(len(dupIDs))
}

// collapseDuplicateMCPServers 合并内容完全相同的 MCP 服务器行，返回删除行数。
func collapseDuplicateMCPServers() int64 {
	type dupKey struct {
		name        string
		description string
		url         string
		serverType  string
		headers     string
		command     string
		args        string
		authType    string
	}
	var rows []models.MCPServer
	if err := db.Dao.Model(&models.MCPServer{}).
		Where("user_id = ?", MCPServerSharedOwner).
		Order("id ASC").Find(&rows).Error; err != nil {
		return 0
	}
	seen := make(map[dupKey]uint, len(rows))
	var dupIDs []uint
	for _, r := range rows {
		k := dupKey{r.Name, r.Description, r.URL, r.Type, r.Headers, r.Command, r.Args, r.AuthType}
		if _, ok := seen[k]; ok {
			dupIDs = append(dupIDs, r.ID)
			continue
		}
		seen[k] = r.ID
	}
	if len(dupIDs) == 0 {
		return 0
	}
	if err := db.Dao.Where("id IN ?", dupIDs).Delete(&models.MCPServer{}).Error; err != nil {
		return 0
	}
	return int64(len(dupIDs))
}
