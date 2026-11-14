package agent

// agent_feedback_api.go — Agent 反馈采集与统计 Wails API。
//
// 将用户对 Agent 回答的显式反馈（👍/👎 + 可选原因）入库，作为"懂用户"双向学习的
// 输入（P0）。反馈数据驱动 P1 的用户画像聚合器。
//
// 设计原则：
//   - 与 KnowledgeBaseApi / CronTaskApi 模式一致：薄包装层，业务简单直连 db
//   - 幂等：同一 session+question 已评则更新，避免重复记录
//   - 全部本地 SQLite 存储，不阻断主流程
//
// 用法（app.go 中）：
//
//	agent.NewAgentFeedbackApi().SubmitFeedback(fb)

import (
	"fmt"
	"time"

	"go-stock/backend/db"
	"go-stock/backend/machineid"
	"go-stock/backend/models"
	"gorm.io/gorm"
)

// AgentFeedbackApi 反馈 API（Wails 绑定）
type AgentFeedbackApi struct{}

// NewAgentFeedbackApi 构造反馈 API 实例
func NewAgentFeedbackApi() *AgentFeedbackApi {
	return &AgentFeedbackApi{}
}

// CurrentUserKey 构建当前用户标识（无账号体系约定）。
// 组合 machineID（机器维度）+ sessionID（会话维度），见方案文档 6.1。
func CurrentUserKey(sessionID string) string {
	mid := machineid.GetMachineId()
	if sessionID == "" {
		return "m:" + mid
	}
	return "m:" + mid + ":s:" + sessionID
}

// SubmitFeedback 提交一条反馈（桌面端语义，userID=0）。
// rating: 1=有用/up，-1=没用/down。
func (a *AgentFeedbackApi) SubmitFeedback(fb *models.AgentFeedback) error {
	return a.SubmitFeedbackByUser(fb, 0)
}

// SubmitFeedbackByUser 提交一条反馈（幂等：同 session+question 已评则更新）。
// rating: 1=有用/up，-1=没用/down。
//
// 014 批次 T12/T13：userID>0（Web 端）时由服务端注入归属信息，
// 不采信客户端传入的 UserKey / UserID，避免跨用户伪造与覆盖。
func (a *AgentFeedbackApi) SubmitFeedbackByUser(fb *models.AgentFeedback, userID uint) error {
	if fb == nil {
		return fmt.Errorf("反馈数据不能为空")
	}
	if fb.Rating != 1 && fb.Rating != -1 {
		return fmt.Errorf("rating 必须为 1（有用）或 -1（没用）")
	}
	if userID > 0 {
		// 服务端覆盖：Web 端 user_key 固定为 u:<userID>，不采信前端值
		fb.UserID = userID
		fb.UserKey = fmt.Sprintf("u:%d", userID)
	} else {
		fb.UserID = 0
		if fb.UserKey == "" {
			fb.UserKey = CurrentUserKey(fb.SessionID)
		}
	}
	if fb.FeedbackAt.IsZero() {
		fb.FeedbackAt = time.Now()
	}

	// 幂等更新：同一 session + 同一问题已评则更新 rating/reason
	//
	// 014 批次 T12：原查询缺少 user_key 条件，任意用户提交同 session+question 的反馈
	// 会命中并覆盖他人的反馈行（跨用户写入）。user_key 是反馈的归属维度，必须参与幂等键。
	if fb.SessionID != "" && fb.Question != "" {
		var existing models.AgentFeedback
		err := db.Dao.Where("session_id = ? AND question = ? AND rating != 0 AND user_key = ?",
			fb.SessionID, fb.Question, fb.UserKey).First(&existing).Error
		if err == nil {
			existing.Rating = fb.Rating
			existing.Reason = fb.Reason
			existing.FeedbackAt = time.Now()
			existing.UserID = fb.UserID
			if err := db.Dao.Save(&existing).Error; err != nil {
				return err
			}
			a.triggerCorrectionLearning(existing.Rating, userID)
			return nil
		}
	}
	if err := db.Dao.Create(fb).Error; err != nil {
		return err
	}
	a.triggerCorrectionLearning(fb.Rating, userID)
	return nil
}

// triggerCorrectionLearning 纠正即学习（参考 Claude Code Auto Memory）：
// 负面反馈（👎）意味着用户在纠正 Agent 的行为/风格，异步触发画像增量学习，
// 让"需规避项/偏好格式"等字段尽快吸收纠正内容。内部有 10 分钟防抖。
//
// 014 批次 T13：画像学习按用户维度执行（userID>0 时只聚合该用户自己的数据）。
func (a *AgentFeedbackApi) triggerCorrectionLearning(rating int, userID uint) {
	if rating != -1 {
		return // 只对"没用"纠正触发；正向反馈留给手动重新学习
	}
	NewUserProfileLearnerWithUser(userID).RelearnAfterCorrection()
}

// FeedbackItem 反馈列表条目（含格式化时间，便于前端展示）
type FeedbackItem struct {
	models.AgentFeedback
	FeedbackAtStr string `json:"feedbackAtStr"`
}

// FeedbackPageData 反馈记录分页结果。
type FeedbackPageData struct {
	List  []FeedbackItem `json:"list"`
	Total int64          `json:"total"`
}

// ListFeedback 分页查询反馈记录。
func (a *AgentFeedbackApi) ListFeedback(page, pageSize int) (FeedbackPageData, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	q := db.Dao.Model(&models.AgentFeedback{})
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return FeedbackPageData{}, err
	}
	var list []models.AgentFeedback
	if err := q.Offset((page - 1) * pageSize).Limit(pageSize).
		Order("feedback_at DESC").Find(&list).Error; err != nil {
		return FeedbackPageData{}, err
	}
	items := make([]FeedbackItem, 0, len(list))
	for _, f := range list {
		items = append(items, FeedbackItem{
			AgentFeedback: f,
			FeedbackAtStr: f.FeedbackAt.Format("2006-01-02 15:04:05"),
		})
	}
	return FeedbackPageData{List: items, Total: total}, nil
}

// ListFeedbackForUser 分页查询反馈记录（Web 端隔离变体，026 批次 F1）。
//
// agent_feedback 是**私有型**数据：question / response 原文入库，
// Web 端读路径必须按 user_id 过滤，否则会泄露全体用户的反馈原文。
// userID == 0 表示桌面端单用户上下文 → 不过滤（与 ListFeedback 等价）。
//
// 写/删/清空的隔离变体见 ClearFeedbackForUser / DeleteFeedbackForUser，
// 四个方法共用同一 user_id 维度，口径一致。
func (a *AgentFeedbackApi) ListFeedbackForUser(userID uint, page, pageSize int) (FeedbackPageData, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}

	base := db.Dao.Model(&models.AgentFeedback{})
	if userID > 0 {
		base = base.Where("user_id = ?", userID)
	}

	// Session(&gorm.Session{}) 克隆 statement：Count 会污染共享条件，
	// 计数与取数必须各自独立，否则分页总数与列表可能对不上。
	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return FeedbackPageData{}, err
	}

	var list []models.AgentFeedback
	if err := base.Session(&gorm.Session{}).
		Offset((page - 1) * pageSize).Limit(pageSize).
		Order("feedback_at DESC").Find(&list).Error; err != nil {
		return FeedbackPageData{}, err
	}

	items := make([]FeedbackItem, 0, len(list))
	for _, f := range list {
		items = append(items, FeedbackItem{
			AgentFeedback: f,
			FeedbackAtStr: f.FeedbackAt.Format("2006-01-02 15:04:05"),
		})
	}
	return FeedbackPageData{List: items, Total: total}, nil
}

// FeedbackStats 反馈聚合统计（前端"Agent 对我的了解"页展示）。
type FeedbackStats struct {
	Total     int `json:"total"`     // 总反馈数
	UpCount   int `json:"upCount"`   // 有用数
	DownCount int `json:"downCount"` // 没用数
	// UpRate 采纳率（%）保留一位小数
	UpRate float64 `json:"upRate"`
}

// FeedbackStats 返回反馈统计。
func (a *AgentFeedbackApi) FeedbackStats() (*FeedbackStats, error) {
	var total, up int64
	db.Dao.Model(&models.AgentFeedback{}).Count(&total)
	db.Dao.Model(&models.AgentFeedback{}).Where("rating = ?", 1).Count(&up)
	down := total - up
	rate := 0.0
	if total > 0 {
		rate = float64(up) / float64(total) * 100
	}
	return &FeedbackStats{
		Total:     int(total),
		UpCount:   int(up),
		DownCount: int(down),
		UpRate:    rate,
	}, nil
}

// FeedbackStatsForUser 反馈统计（Web 端隔离变体，026 批次 F1）。
//
// 与 ListFeedbackForUser 同口径：userID == 0 桌面端不过滤，userID > 0 按 user_id 过滤。
// 注意：**不能**直接复用全表版 FeedbackStats —— 那是桌面端 Wails 绑定
// （app.go:4245/4250），Web 端调用会统计到全体用户的反馈。
func (a *AgentFeedbackApi) FeedbackStatsForUser(userID uint) (*FeedbackStats, error) {
	base := db.Dao.Model(&models.AgentFeedback{})
	if userID > 0 {
		base = base.Where("user_id = ?", userID)
	}

	var total, up int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, err
	}
	if err := base.Session(&gorm.Session{}).Where("rating = ?", 1).Count(&up).Error; err != nil {
		return nil, err
	}
	down := total - up
	rate := 0.0
	if total > 0 {
		rate = float64(up) / float64(total) * 100
	}
	return &FeedbackStats{
		Total:     int(total),
		UpCount:   int(up),
		DownCount: int(down),
		UpRate:    rate,
	}, nil
}

// DeleteFeedback 删除单条反馈。
func (a *AgentFeedbackApi) DeleteFeedback(id uint) error {
	return db.Dao.Where("id = ?", id).Delete(&models.AgentFeedback{}).Error
}

// ClearFeedback 清空所有反馈。
func (a *AgentFeedbackApi) ClearFeedback() error {
	return db.Dao.Where("1 = 1").Delete(&models.AgentFeedback{}).Error
}

// ClearFeedbackForUser 仅清空当前用户的反馈（Web 隔离变体，替代跨用户全表 ClearFeedback）。
// 替代 018 §1.2 #1：桌面 ClearFeedback 是 Where("1=1").Delete() 全表删除，Web 暴露会清空所有人反馈。
func (a *AgentFeedbackApi) ClearFeedbackForUser(userID uint) error {
	if userID == 0 {
		// 桌面端语义：仍按全表处理（与 ClearFeedback 等价），避免行为差异。
		return a.ClearFeedback()
	}
	return db.Dao.Model(&models.AgentFeedback{}).Where("user_id = ?", userID).Delete(&models.AgentFeedback{}).Error
}

// DeleteFeedbackForUser 仅删除属于当前用户的单条反馈（Web 隔离变体，替代越权 DeleteFeedback(id)）。
// 替代 018 §1.2 #2：桌面 DeleteFeedback(id) 不校验 user_id，任意登录用户可删他人反馈。
func (a *AgentFeedbackApi) DeleteFeedbackForUser(id, userID uint) error {
	if userID == 0 {
		return a.DeleteFeedback(id)
	}
	return db.Dao.Model(&models.AgentFeedback{}).Where("user_id = ?", userID).Where("id = ?", id).Delete(&models.AgentFeedback{}).Error
}
