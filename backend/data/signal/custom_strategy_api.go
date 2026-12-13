package signal

import (
	"go-stock/backend/db"
	"go-stock/backend/models"
)

// CustomStrategySharedOwner 自定义策略的**共享归属标记**。
//
// 024 批次 F3：本表是**共享型数据**，正确落库值是 user_id = 0，物理只存一份。
//
// 判定依据链（每一步都可证伪）：
//  1. 读路径 GetCustomStrategyList / GetAllCustomStrategies **不带任何 user_id 条件**
//     → 所有用户都能看到；
//  2. Web handler 注释明写「CustomStrategy 目前为公共数据，不做用户隔离」；
//  3. 022 铁律（用户明确下达）：**所有用户都能看到的数据就只存一份**；
//  4. ⇒ 写路径必须落 user_id = 0。
//
// 023 批次 F8 曾给 Agent 工具补上 `UserID: agentUserID(ctx)`，那是在**未判定数据性质**
// 的前提下把「漏了归属注入」当成 bug 修 —— 结果反而把共享数据写成了私有副本：
// **读共享 + 写私有 = 每次保存复制一份**（L-29 同型问题），且副本对所有用户可见。
// 本批次把写路径拉回共享语义。
const CustomStrategySharedOwner = 0

type CustomStrategyApi struct{}

func NewCustomStrategyApi() *CustomStrategyApi {
	return &CustomStrategyApi{}
}

func (a *CustomStrategyApi) GetCustomStrategyList(query *models.CustomStrategyQuery) (*models.CustomStrategyPageData, error) {
	var list []models.CustomStrategy
	var total int64

	q := db.Dao.Model(&models.CustomStrategy{})

	if query.Name != "" {
		q = q.Where("name LIKE ?", "%"+query.Name+"%")
	}

	err := q.Count(&total).Error
	if err != nil {
		return nil, err
	}

	page := query.Page
	pageSize := query.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}

	offset := (page - 1) * pageSize
	err = q.Offset(offset).Limit(pageSize).Order("sort_order ASC, created_at DESC").Find(&list).Error
	if err != nil {
		return nil, err
	}

	totalPages := int((total + int64(pageSize) - 1) / int64(pageSize))

	return &models.CustomStrategyPageData{
		List:       list,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

func (a *CustomStrategyApi) GetAllCustomStrategies() *[]models.CustomStrategy {
	var list []models.CustomStrategy
	db.Dao.Model(&models.CustomStrategy{}).Order("sort_order ASC, created_at DESC").Find(&list)
	return &list
}

// SaveCustomStrategy 新增 / 更新自定义策略。
//
// 024 批次 F3：共享型数据语义 ——
//   - 落库归属一律为 CustomStrategySharedOwner(0)，**忽略调用方传入的 UserID**
//     （否则共享数据被写成私有副本）；
//   - 新建时按 (owner, name) 查重：同名共享行已存在 → **更新它**而不是新建副本
//     （写路径幂等，L-29）；
//   - 更新既有行时**不改写其归属**。
func (a *CustomStrategyApi) SaveCustomStrategy(strategy models.CustomStrategy) string {
	owner := uint(CustomStrategySharedOwner)

	if strategy.ID == 0 {
		// 幂等：同名共享行已存在 → 走更新，绝不新建副本。
		var existing models.CustomStrategy
		if err := db.Dao.Model(&models.CustomStrategy{}).
			Where("user_id = ? AND name = ?", owner, strategy.Name).
			First(&existing).Error; err == nil {
			return updateCustomStrategyRow(existing.ID, strategy)
		}
		err := db.Dao.Model(&models.CustomStrategy{}).Create(&models.CustomStrategy{
			Name:        strategy.Name,
			Query:       strategy.Query,
			Description: strategy.Description,
			SortOrder:   strategy.SortOrder,
			UserID:      owner,
		}).Error
		if err != nil {
			return "添加失败"
		}
		return "添加成功"
	}
	var existing models.CustomStrategy
	db.Dao.Model(&models.CustomStrategy{}).Where("id=?", strategy.ID).First(&existing)
	if existing.ID == 0 {
		return "策略不存在"
	}
	return updateCustomStrategyRow(existing.ID, strategy)
}

// updateCustomStrategyRow 更新一条已存在的策略行（不改写其归属）。
func updateCustomStrategyRow(id uint, strategy models.CustomStrategy) string {
	err := db.Dao.Model(&models.CustomStrategy{}).Where("id=?", id).Updates(map[string]any{
		"name":        strategy.Name,
		"query":       strategy.Query,
		"description": strategy.Description,
		"sort_order":  strategy.SortOrder,
	}).Error
	if err != nil {
		return "更新失败"
	}
	return "更新成功"
}

// DeleteCustomStrategy 删除自定义策略。
//
// 024 批次 F3：共享型数据 —— 只允许删除**共享行**。
// 迁移前的历史私有行（user_id > 0）一律拒绝，避免「A 删掉 B 的策略」这类越权。
// 路由层已挂 AdminRequired（strategyAdmin 分组），data 层再校验一次归属。
func (a *CustomStrategyApi) DeleteCustomStrategy(id uint) string {
	var strategy models.CustomStrategy
	db.Dao.Model(&models.CustomStrategy{}).Where("id=?", id).First(&strategy)
	if strategy.ID == 0 {
		return "策略不存在"
	}
	if strategy.UserID != CustomStrategySharedOwner {
		return "无权删除该策略"
	}
	err := db.Dao.Model(&models.CustomStrategy{}).Delete(&strategy).Error
	if err != nil {
		return "删除失败"
	}
	return "删除成功"
}
