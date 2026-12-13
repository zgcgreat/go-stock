// 本包提供提示词模板 / 技能 / AI 助手会话 / AI 响应结果 CRUD，仅依赖 db/models，不依赖 data 包，供 tools、llm、agent、app 层直接引用。
package assistant

import (
	"fmt"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"strings"
)

type SkillApi struct{}

// SkillSharedOwner 技能表的共享归属标记。
//
// 025 批次 F1 定性纠正：skills 是**共享型数据**，不是私有型。
// 依据（三处独立证据，非推测）：
//  1. 路由注释明写「技能管理（全局共享配置，写操作需管理员）」—— internal/webserver/server.go:435；
//  2. Web 写操作全部挂 AdminRequired，只有管理员能改（server.go:442-449）；
//  3. Agent 运行时按「全局技能池」消费：backend/agent/agent.go:857/1458/1491 的
//     GetEnabledSkills() 不带任何用户过滤，直接进入 buildSkillPrompt /
//     activeSkillMCPServerIDs —— 若按 user_id 过滤，多用户下技能会「凭空消失」。
//
// 共享型的正确落库值是 user_id=0（物理只存一份，全员可见）。
// 与 custom_strategies 同型（见 custom_strategy_api.go 的 CustomStrategySharedOwner）。
const SkillSharedOwner = 0

func NewSkillApi() *SkillApi {
	return &SkillApi{}
}

// Create 创建技能（共享型：强制落 user_id=0）。
//
// 025 批次 F1：此前 Create 直接 db.Dao.Create(skill)，UserID 取自入参。
// Web handler 的 ShouldBindJSON 会绑定模型上的 json:"userId" 字段 —— 客户端可以
// 伪造归属，把行写成 user_id=999 这类「无主行」，破坏共享型「只存一份」的不变量。
// 这里强制覆盖为共享归属，与写路径的其它入口（Agent 工具）保持同一口径。
func (a *SkillApi) Create(skill *models.Skill) error {
	if skill == nil {
		return fmt.Errorf("技能数据不能为空")
	}
	skill.UserID = SkillSharedOwner
	return db.Dao.Create(skill).Error
}

func (a *SkillApi) Update(skill *models.Skill) error {
	if skill == nil || skill.ID == 0 {
		return fmt.Errorf("无效的技能ID")
	}

	updates := map[string]any{
		"name":             skill.Name,
		"description":      skill.Description,
		"category":         skill.Category,
		"system_prompt":    skill.SystemPrompt,
		"examples":         skill.Examples,
		"trigger_keywords": skill.TriggerKeywords,
		"mcp_server_ids":   skill.MCPServerIDs,
		"enable":           skill.Enable,
		"sort_order":       skill.SortOrder,
		// 025 批次 F1：共享型数据的归属恒为 0，更新时一并归正，
		// 修掉「历史行归属非 0 → 更新后仍是非 0 无主行」的口径漂移。
		"user_id": SkillSharedOwner,
	}

	return db.Dao.Model(&models.Skill{}).Where("id = ?", skill.ID).Updates(updates).Error
}

func (a *SkillApi) Delete(id uint) error {
	return db.Dao.Delete(&models.Skill{}, id).Error
}

func (a *SkillApi) GetByID(id uint) (*models.Skill, error) {
	var skill models.Skill
	err := db.Dao.First(&skill, id).Error
	if err != nil {
		return nil, err
	}
	return &skill, nil
}

func (a *SkillApi) List(query *models.SkillQuery) *models.SkillPageResp {
	var skills []models.Skill
	var total int64

	q := db.Dao.Model(&models.Skill{})

	if query.Name != "" {
		q = q.Where("name LIKE ?", "%"+query.Name+"%")
	}
	if query.Category != "" {
		q = q.Where("category = ?", query.Category)
	}
	if query.Enable != nil {
		q = q.Where("enable = ?", *query.Enable)
	}

	q.Count(&total)

	offset := (query.Page - 1) * query.PageSize
	q.Order("sort_order ASC, created_at DESC").Offset(offset).Limit(query.PageSize).Find(&skills)

	return &models.SkillPageResp{
		Total: int(total),
		Data:  skills,
	}
}

func (a *SkillApi) GetAll() []models.Skill {
	var skills []models.Skill
	db.Dao.Where("enable = ?", true).Order("sort_order ASC, created_at DESC").Find(&skills)
	return skills
}

func (a *SkillApi) EnableSkill(id uint, enable bool) error {
	return db.Dao.Model(&models.Skill{}).Where("id = ?", id).Update("enable", enable).Error
}

func (a *SkillApi) GetEnabledSkills() []models.Skill {
	var skills []models.Skill
	db.Dao.Where("enable = ?", true).Order("sort_order ASC, created_at DESC").Find(&skills)
	return skills
}

func (a *SkillApi) GetMCPServerIDs(skill *models.Skill) []uint {
	if skill.MCPServerIDs == "" {
		return nil
	}
	parts := strings.Split(skill.MCPServerIDs, ",")
	var ids []uint
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		var id uint
		fmt.Sscanf(p, "%d", &id)
		if id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

// GetAllEnabledAndDisabled 获取全部技能（含已禁用），用于导出
func (a *SkillApi) GetAllEnabledAndDisabled() []models.Skill {
	var skills []models.Skill
	db.Dao.Order("sort_order ASC, created_at DESC").Find(&skills)
	return skills
}

// ImportSkills 批量导入技能，按 name 去重（已存在则跳过）
func (a *SkillApi) ImportSkills(skills []models.Skill) (created int, skipped int, err error) {
	for _, s := range skills {
		s.Name = strings.TrimSpace(s.Name)
		if s.Name == "" {
			skipped++
			continue
		}
		// 检查是否已存在同名技能
		var count int64
		db.Dao.Model(&models.Skill{}).Where("name = ?", s.Name).Count(&count)
		if count > 0 {
			skipped++
			continue
		}
		// 清零 ID，让 GORM 自动生成
		s.ID = 0
		if err := db.Dao.Create(&s).Error; err != nil {
			return created, skipped, err
		}
		created++
	}
	return created, skipped, nil
}
