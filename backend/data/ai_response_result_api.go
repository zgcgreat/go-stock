package data

import (
	"strings"
	"time"

	"go-stock/backend/db"
	"go-stock/backend/models"

	"github.com/duke-git/lancet/v2/datetime"
	"github.com/duke-git/lancet/v2/strutil"
)

type AIResponseResultService struct{}

func NewAIResponseResultService() *AIResponseResultService {
	return &AIResponseResultService{}
}

// GetAIResponseResultList 分页查询AI响应结果
//
// 023 批次 F4：
//   - 补用户隔离（query.UserID）—— 本方法此前**无任何 user_id 条件**，
//     Agent 工具调用它即可读出全站用户的 AI 分析历史（含完整问答内容）。
//   - 修正筛选条件失效：原实现写的是 `q.Where(...)` / `q.Or(...)` 而**未回写返回值**，
//     GORM 的 Where/Or 返回新对象、原 q 不变 → 所有筛选条件从未生效，
//     Count 与 Find 实际都是全表查询。改为 `q = q.Where(...)` 并用括号显式包裹 OR 链。
func (s *AIResponseResultService) GetAIResponseResultList(query models.AIResponseResultQuery) (*models.AIResponseResultPageData, error) {
	var list []models.AIResponseResult
	var total int64

	q := db.Dao.Model(&models.AIResponseResult{})
	// 用户隔离：桌面端 user_id=0 不过滤，Web 端传入实际 userID。
	q = ApplyUserFilter(q, query.UserID)

	// 构建查询条件（多条件之间为 OR 关系，用括号显式包裹，避免与后续 AND 条件串味）
	var fuzzy []string
	var fuzzyArgs []any
	if query.ChatId != "" {
		fuzzy = append(fuzzy, "chat_id LIKE ?")
		fuzzyArgs = append(fuzzyArgs, "%"+query.ChatId+"%")
	}
	if query.ModelName != "" {
		fuzzy = append(fuzzy, "model_name LIKE ?")
		fuzzyArgs = append(fuzzyArgs, "%"+query.ModelName+"%")
	}
	if query.StockCode != "" {
		fuzzy = append(fuzzy, "stock_code LIKE ?")
		fuzzyArgs = append(fuzzyArgs, "%"+query.StockCode+"%")
	}
	if query.Question != "" {
		fuzzy = append(fuzzy, "question LIKE ?")
		fuzzyArgs = append(fuzzyArgs, "%"+query.Question+"%")
	}
	if len(fuzzy) > 0 {
		q = q.Where("("+strings.Join(fuzzy, " OR ")+")", fuzzyArgs...)
	}
	if query.StartDate != "" && query.EndDate != "" {
		query.StartDate = strutil.ReplaceWithMap(query.StartDate, map[string]string{
			"T": " ",
			"Z": "",
		})
		query.EndDate = strutil.ReplaceWithMap(query.EndDate, map[string]string{
			"T": " ",
			"Z": "",
		})

		startDate, err := time.Parse("2006-01-02 15:04:05", query.StartDate)
		if err != nil {
			startDate, _ = time.Parse("2006-01-02", query.StartDate)
		}

		endDate, err := time.Parse("2006-01-02 15:04:05", query.EndDate)
		if err != nil {
			endDate, _ = time.Parse("2006-01-02", query.EndDate)
		}
		q = q.Where("created_at BETWEEN ? AND ?", datetime.BeginOfDay(startDate), datetime.EndOfDay(endDate))
		//q = q.Where("created_at BETWEEN ? AND ?", query.StartDate, query.EndDate)
	}

	// 计算总数
	err := q.Count(&total).Error
	if err != nil {
		return nil, err
	}

	// 设置默认分页参数
	page := query.Page
	pageSize := query.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 10
	}

	// 执行分页查询
	offset := (page - 1) * pageSize
	err = q.Offset(offset).Limit(pageSize).Order("created_at DESC").Find(&list).Error
	if err != nil {
		return nil, err
	}

	totalPages := int((total + int64(pageSize) - 1) / int64(pageSize))

	return &models.AIResponseResultPageData{
		List:       list,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

// DeleteAIResponseResult 根据ID删除AI响应结果
func (s *AIResponseResultService) DeleteAIResponseResult(id uint) error {

	// 使用软删除
	result := db.Dao.Where("id = ?", id).Delete(&models.AIResponseResult{})

	return result.Error
}

// BatchDeleteAIResponseResult 批量删除AI响应结果
func (s *AIResponseResultService) BatchDeleteAIResponseResult(ids []uint) error {
	// 使用软删除
	result := db.Dao.Where("id IN ?", ids).Delete(&models.AIResponseResult{})

	return result.Error
}
