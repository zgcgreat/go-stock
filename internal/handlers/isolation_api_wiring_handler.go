package handlers

// 019 批次：018 §1.2 刻意不接线的 17 项中，安全子集（带用户隔离变体）的三层接线。
// 设计见 .devflow/019-isolation-variant-wiring-2026-11-13/00-design.md
//
// 约束：
//   - 公共主数据（AllStockInfo）只读，挂 protected 避免未认证拉外网。
//   - 用户私有数据一律 getUserID(c)，不采信 body（铁律 3）。

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"go-stock/backend/agent"
	"go-stock/backend/data"
	"go-stock/backend/db"
)

// GetAllStockInfoByIdHandler GET /stocks/all-info/:id
// AllStockInfo 为全局主数据（无 user_id），属公共只读；仍挂 protected 避免未认证拉外网。
func GetAllStockInfoByIdHandler(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		wiringBad(c, "id 参数无效")
		return
	}
	info, err := data.NewStockDataApi().GetAllStockInfoById(uint(id))
	if err != nil {
		wiringBad(c, "查询失败: "+err.Error())
		return
	}
	wiringOK(c, info)
}

// GetTradingRecordByIdHandler GET /stocks/trading-record/:id （用户隔离）
func GetTradingRecordByIdHandler(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		wiringBad(c, "id 参数无效")
		return
	}
	rec, err := data.NewStockDataApi().GetTradingRecordByIdForUser(uint(id), getUserID(c))
	if err != nil {
		wiringBad(c, "查询失败: "+err.Error())
		return
	}
	wiringOK(c, rec)
}

// InitializeGroupSortHandler POST /groups/initialize-sort （用户隔离）
func InitializeGroupSortHandler(c *gin.Context) {
	ok := data.NewStockGroupApi(db.Dao).InitializeGroupSortForUser(getUserID(c))
	wiringOK(c, ok)
}

// ClearAgentFeedbackHandler POST /user-profile/feedback/clear （用户隔离）
func ClearAgentFeedbackHandler(c *gin.Context) {
	if err := agent.NewAgentFeedbackApi().ClearFeedbackForUser(getUserID(c)); err != nil {
		wiringBad(c, "清空失败: "+err.Error())
		return
	}
	wiringOK(c, true)
}

// DeleteAgentFeedbackHandler DELETE /user-profile/feedback/:id （用户隔离 + 归属校验）
func DeleteAgentFeedbackHandler(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		wiringBad(c, "id 参数无效")
		return
	}
	if err := agent.NewAgentFeedbackApi().DeleteFeedbackForUser(uint(id), getUserID(c)); err != nil {
		wiringBad(c, "删除失败: "+err.Error())
		return
	}
	wiringOK(c, true)
}

// GetPromptTemplateBacktestStatsHandler GET /agent/prompt-backtest/stats （用户隔离）
func GetPromptTemplateBacktestStatsHandler(c *gin.Context) {
	periodDays, _ := strconv.Atoi(c.DefaultQuery("periodDays", "0"))
	stats, err := agent.NewRecommendBacktestApi().TemplateBacktestStatsForUser(periodDays, getUserID(c))
	if err != nil {
		wiringBad(c, "查询失败: "+err.Error())
		return
	}
	wiringOK(c, stats)
}
