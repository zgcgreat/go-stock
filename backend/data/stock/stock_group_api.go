package stock

import (
	stockdata "go-stock/backend/data"
	stockcode "go-stock/backend/data/code"
	"go-stock/backend/db"
	"gorm.io/gorm"
)

// @Author spark
// @Date 2025/4/3 11:18
// @Desc
// -----------------------------------------------------------------------------------
type Group struct {
	gorm.Model
	UserID uint   `json:"userId" gorm:"index"`
	Name   string `json:"name" gorm:"index"`
	Sort   int    `json:"sort"`
	Desc   string `json:"desc"`
}

func (Group) TableName() string {
	return "stock_groups"
}

type GroupStock struct {
	gorm.Model
	UserID    uint   `json:"userId" gorm:"index"`
	StockCode string `json:"stockCode" gorm:"index"`
	StockName string `json:"stockName"`
	GroupID   uint   `json:"groupId" gorm:"index"`
	Sort      int    `json:"sort"`
	GroupInfo Group  `json:"groupInfo" gorm:"foreignKey:GroupID;references:ID"`
}

func (GroupStock) TableName() string {
	return "group_stock_info"
}

type StockGroupApi struct {
	dao *gorm.DB
}

func NewStockGroupApi(dao *gorm.DB) *StockGroupApi {
	return &StockGroupApi{dao: db.Dao}
}

// AddGroup 新增分组。
// 014 批次 T05：UserID 由服务端注入；sort 冲突检查与顺延都限定在本用户范围内。
func (receiver StockGroupApi) AddGroup(group Group, userID uint) bool {
	group.UserID = userID
	// 检查是否已存在相同sort的组（按用户隔离：不同用户的 sort 序号互不影响）
	var existingGroup Group
	err := stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}).Where("sort = ?", group.Sort), userID).First(&existingGroup).Error

	// 如果存在相同sort的组，则将该组及之后的所有组向后移动一位
	if err == nil {
		// 处理sort冲突：将相同sort值及之后的所有组向后移动一位
		stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}).Where("sort >= ?", group.Sort), userID).Update("sort", gorm.Expr("sort + ?", 1))
	}

	// 创建新组
	err = receiver.dao.Create(&group).Error
	return err == nil
}

// GetGroupList 分组列表。
// 014 批次 F04：userID>0 时只返回本用户的分组（变参：桌面端不传=不过滤）。
func (receiver StockGroupApi) GetGroupList(userID ...uint) []Group {
	var groups []Group
	q := stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}), stockdata.FirstUserID(userID))
	q.Order("sort ASC").Find(&groups)
	return groups
}

// UpdateGroupSort 调整分组排序。
// 014 批次 T05：所有读写条件按用户隔离。
func (receiver StockGroupApi) UpdateGroupSort(id int, newSort int, userID uint) bool {
	// First, get the current group to check if it exists（限本用户）
	var currentGroup Group
	if err := stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}), userID).First(&currentGroup, id).Error; err != nil {
		return false
	}

	// If the new sort is the same as current, no need to update
	if currentGroup.Sort == newSort {
		return true
	}

	// Get all groups ordered by sort
	var allGroups []stockdata.Group
	receiver.dao.Order("sort ASC").Find(&allGroups)

	// Adjust sort numbers to make space for the new sort value
	if newSort > currentGroup.Sort {
		// Moving down: decrease sort of groups between old and new position
		stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}).Where("sort > ? AND sort <= ? AND id != ?", currentGroup.Sort, newSort, id), userID).Update("sort", gorm.Expr("sort - ?", 1))
	} else {
		// Moving up: increase sort of groups between new and old position
		stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}).Where("sort >= ? AND sort < ? AND id != ?", newSort, currentGroup.Sort, id), userID).Update("sort", gorm.Expr("sort + ?", 1))
	}

	// Update the target group's sort
	err := stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}).Where("id = ?", id), userID).Update("sort", newSort).Error
	return err == nil
}

// InitializeGroupSort initializes sort order for all groups based on created time
func (receiver StockGroupApi) InitializeGroupSort() bool {
	// Get all groups ordered by created time
	var groups []stockdata.Group
	err := receiver.dao.Order("created_at ASC").Find(&groups).Error
	if err != nil {
		return false
	}

	// Update each group with new sort value based on their position
	for i, group := range groups {
		newSort := i + 1
		err := receiver.dao.Model(&stockdata.Group{}).Where("id = ?", group.ID).Update("sort", newSort).Error
		if err != nil {
			return false
		}
	}
	return true
}

// InitializeGroupSortForUser 仅重排当前用户的分组排序（Web 隔离变体）。
// 替代 018 §1.2 #9：桌面 InitializeGroupSort() 无 userID，会重置所有用户的分组排序。
func (receiver StockGroupApi) InitializeGroupSortForUser(userID uint) bool {
	var groups []Group
	err := stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}), userID).Order("created_at ASC").Find(&groups).Error
	if err != nil {
		return false
	}
	for i, group := range groups {
		newSort := i + 1
		if err := stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}), userID).Where("id = ?", group.ID).Update("sort", newSort).Error; err != nil {
			return false
		}
	}
	return true
}

// GetGroupStockByGroupId 分组内的股票归属。
// 014 批次 F04：userID>0 时只返回本用户的归属记录，
// 否则可用别人的 groupId 探测到其分组内的自选股（BLIND-10）。
func (receiver StockGroupApi) GetGroupStockByGroupId(groupId int, userID ...uint) []GroupStock {
	var stockGroup []GroupStock
	q := stockdata.ApplyUserFilter(receiver.dao.Model(&GroupStock{}), stockdata.FirstUserID(userID))
	q.Preload("GroupInfo").Where("group_id = ?", groupId).Find(&stockGroup)
	return stockGroup
}

// GetAllGroupStocks 一次返回全部分组-股票归属记录（预加载 GroupInfo）。
// 用于前端在「全部」标签页表格中渲染每只股票所属的分组，避免 N+1 查询。
// GetAllGroupStocks 一次返回全部分组-股票归属记录（预加载 GroupInfo）。
// 014 批次 F04：userID>0 时只返回本用户的归属记录。
func (receiver StockGroupApi) GetAllGroupStocks(userID ...uint) []GroupStock {
	var stockGroup []GroupStock
	q := stockdata.ApplyUserFilter(receiver.dao.Model(&GroupStock{}), stockdata.FirstUserID(userID))
	q.Preload("GroupInfo").Find(&stockGroup)
	return stockGroup
}

// AddStockGroup 把股票加入分组。
// 014 批次 T05：UserID 由服务端注入；查重条件带 user_id，避免命中其它用户的同组同股票行。
func (receiver StockGroupApi) AddStockGroup(groupId int, stockCode string, userID uint) bool {
	stockCode = stockcode.NormalizeStockCode(stockCode)
	// 先按用户查重（限本用户），查不到再创建
	var existing GroupStock
	lookup := stockdata.ApplyUserFilter(receiver.dao.Model(&GroupStock{}).Where("group_id = ? and stock_code = ?", groupId, stockCode), userID).First(&existing)
	if lookup.Error == nil {
		return true
	}
	err := receiver.dao.Create(&GroupStock{
		UserID:    userID,
		GroupID:   uint(groupId),
		StockCode: stockCode,
	}).Error
	return err == nil
}

// RemoveStockGroup 从分组移除股票。
// 014 批次 T05：删除条件按用户隔离。
func (receiver StockGroupApi) RemoveStockGroup(code string, name string, id int, userID uint) bool {
	code = stockcode.NormalizeStockCode(code)
	err := stockdata.ApplyUserFilter(receiver.dao.Model(&GroupStock{}).Where("group_id = ? and stock_code = ?", id, code), userID).Delete(&GroupStock{}).Error
	return err == nil
}

// RemoveGroup 删除分组。
// 014 批次 T05：删除条件按用户隔离——只删本用户的分组行与归属行。
func (receiver StockGroupApi) RemoveGroup(id int, userID uint) bool {
	err := stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}).Where("id = ?", id), userID).Delete(&Group{}).Error
	err = stockdata.ApplyUserFilter(receiver.dao.Model(&GroupStock{}).Where("group_id = ?", id), userID).Delete(&GroupStock{}).Error
	return err == nil

}

// UpdateGroup 仅更新分组名称，sort 保持不变
// UpdateGroup 重命名分组。
// 014 批次 T05：更新条件按用户隔离。
func (receiver StockGroupApi) UpdateGroup(id int, name string, userID uint) bool {
	if name == "" {
		return false
	}
	err := stockdata.ApplyUserFilter(receiver.dao.Model(&Group{}).Where("id = ?", id), userID).Update("name", name).Error
	return err == nil
}
