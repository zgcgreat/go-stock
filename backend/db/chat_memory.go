package db

import (
	"go-stock/backend/models"
	"time"
)

type ChatMemory struct {
	ID uint `gorm:"primarykey" json:"id"`
	// UserID 用户隔离：桌面语义为 0，Web 端由服务端按登录用户注入（014 批次 T13）。
	// 此前 chat_memory 只有 session_id，而 Web 端 sessionId 由前端传入，
	// 导致「用他人 sessionId 发起对话」即可读到对方的对话历史。
	UserID    uint      `gorm:"column:user_id;index" json:"userId"`
	SessionID string    `gorm:"index;size:64" json:"sessionId"`
	Role      string    `gorm:"size:20" json:"role"`
	Content   string    `gorm:"type:text" json:"content"`
	CreatedAt time.Time `json:"createdAt"`
}

func (ChatMemory) TableName() string {
	return "chat_memory"
}

func (c *ChatMemory) Save() error {
	return Dao.Create(c).Error
}

func GetChatMemoryList(sessionID string, limit int) ([]ChatMemory, error) {
	var memories []ChatMemory
	err := Dao.Where("session_id = ?", sessionID).
		Order("created_at DESC").
		Limit(limit).
		Find(&memories).Error
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(memories)-1; i < j; i, j = i+1, j-1 {
		memories[i], memories[j] = memories[j], memories[i]
	}
	return memories, nil
}

func GetRecentChatMemory(sessionID string, limit int) ([]ChatMemory, error) {
	return GetRecentChatMemoryByUser(sessionID, 0, limit)
}

// GetRecentChatMemoryByUser 按用户读取对话历史（014 批次 T13）。
// userID=0 表示桌面端语义（不过滤）。
func GetRecentChatMemoryByUser(sessionID string, userID uint, limit int) ([]ChatMemory, error) {
	var memories []ChatMemory
	q := Dao.Model(&ChatMemory{})
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	var err error
	if sessionID == "" {
		err = q.Order("created_at DESC").
			Limit(limit).
			Find(&memories).Error
	} else {
		err = q.Where("session_id = ?", sessionID).
			Order("created_at DESC").
			Limit(limit).
			Find(&memories).Error
	}
	for i, j := 0, len(memories)-1; i < j; i, j = i+1, j-1 {
		memories[i], memories[j] = memories[j], memories[i]
	}
	return memories, err
}

func ClearChatMemory(sessionID string) error {
	return ClearChatMemoryByUser(sessionID, 0)
}

// ClearChatMemoryByUser 按用户清空对话历史（014 批次 T13）。
func ClearChatMemoryByUser(sessionID string, userID uint) error {
	q := Dao.Where("session_id = ?", sessionID)
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	return q.Delete(&ChatMemory{}).Error
}

func AutoMigrate() {
	Dao.AutoMigrate(&ChatMemory{})
	Dao.AutoMigrate(&models.StockChangeHistory{})
	Dao.AutoMigrate(&models.MarketStatistic{})
	Dao.AutoMigrate(&models.StockTransactionCache{})
	Dao.AutoMigrate(&models.StockTransactionCacheMeta{})
	Dao.AutoMigrate(&models.StockOrderFlowCache{})
	Dao.AutoMigrate(&models.StockOrderFlowCacheMeta{})
	Dao.AutoMigrate(&models.StockOrderFlowPriceDist{})
	Dao.AutoMigrate(&models.StockOrderFlowPriceDistMeta{})
	Dao.AutoMigrate(&models.AgentFeedback{})
	Dao.AutoMigrate(&models.AiRecommendBacktest{})
	Dao.AutoMigrate(&models.PromptBacktestTask{})
	Dao.AutoMigrate(&models.PromptBacktestPick{})
	Dao.AutoMigrate(&models.PolicyNews{})
	Dao.AutoMigrate(&models.SignalTradeRecord{})
	Dao.AutoMigrate(&models.TdxUnusualEvent{}) // 041 批次：TDX 异动事件落库
}
