package handlers

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/internal/middleware"
)

func FollowStock(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var followReq struct {
		StockCode string `json:"stockCode" binding:"required"`
		Name      string `json:"name"`
	}

	if err := c.ShouldBindJSON(&followReq); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"details": err.Error(),
		})
		return
	}

	// 检查当前用户是否已关注
	var existingFollow data.FollowedStock
	result := db.Dao.Where("stock_code = ? AND user_id = ?", followReq.StockCode, userID).First(&existingFollow)
	if result.Error == nil {
		c.JSON(http.StatusConflict, gin.H{
			"error":   "Stock already followed",
			"message": "股票已关注",
		})
		return
	}

	newFollow := &data.FollowedStock{
		StockCode: followReq.StockCode,
		Name:      followReq.Name,
		UserID:    userID,
	}

	if err := db.Dao.Create(newFollow).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to follow stock",
			"message": "关注股票失败",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "关注成功",
		"data":    newFollow,
	})
}

func UnfollowStock(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var stockCode string

	// First, try getting stockCode from JSON body
	var unfollowReq struct {
		StockCode string `json:"stockCode"`
	}

	jsonErr := c.ShouldBindJSON(&unfollowReq)
	if jsonErr == nil && unfollowReq.StockCode != "" {
		stockCode = unfollowReq.StockCode
	} else {
		// Fallback to getting stockCode from URL path parameter
		stockCode = c.Param("code")
		if stockCode == "" {
			// Also check if it's sent as a form/query parameter
			stockCode = c.Query("stockCode")
		}
	}

	if stockCode == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Missing stock code",
			"message": "股票代码不能为空",
		})
		return
	}

	// 检查当前用户是否关注了该股票
	var existingFollow data.FollowedStock
	result := db.Dao.Where("stock_code = ? AND user_id = ?", stockCode, userID).First(&existingFollow)
	if result.Error != nil {
		fmt.Printf("UnfollowStock: userID=%d, stockCode=%s, error=%v\n", userID, stockCode, result.Error)
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "Stock not found in follow list",
			"message": "未关注该股票",
		})
		return
	}

	// 只删除当前用户关注的记录
	if err := db.Dao.Where("stock_code = ? AND user_id = ?", stockCode, userID).Delete(&data.FollowedStock{}).Error; err != nil {
		fmt.Printf("UnfollowStock delete error: %v\n", err)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to unfollow stock",
			"message": "取消关注股票失败: " + err.Error(),
		})
		return
	}

	// 040 批次（上游 e0cacce）：联动关闭该股票在 AI 推荐/操作计划中的预警。
	// 关键：传 userID，只关当前用户的预警，避免 A 取关误关 B 的预警（上游无此参数）。
	data.DisableUnfollowedStockAlerts(stockCode, userID)

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "取消关注成功",
	})
}

func GetFollowList(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	// 获取groupId参数,默认为0(全部)
	groupId, _ := strconv.Atoi(c.Query("groupId"))

	var followedStocks []data.FollowedStock

	if groupId == 0 {
		// 获取当前用户所有关注的股票
		err := db.Dao.Where("user_id = ?", userID).Model(&data.FollowedStock{}).Order("sort ASC, time DESC").Find(&followedStocks).Error
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error":   "Failed to fetch follow list",
				"message": "获取关注列表失败",
			})
			return
		}
	} else {
		// 根据分组ID获取该分组下的股票（仅当前用户的分组）
		groupApi := data.NewStockGroupApi(db.Dao)
		// 014 批次 F13：分组归属查询限定当前用户，
		// 否则可用他人的 groupId 读到其分组内的自选股。
		groupStocks := groupApi.GetGroupStockByGroupId(groupId, userID)
		if len(groupStocks) == 0 {
			c.JSON(http.StatusOK, gin.H{
				"code":    0,
				"message": "success",
				"data":    []data.FollowedStock{},
			})
			return
		}

		// 提取股票代码列表
		stockCodes := make([]string, 0, len(groupStocks))
		for _, gs := range groupStocks {
			stockCodes = append(stockCodes, gs.StockCode)
		}

		// 查询这些股票的详细信息（仅当前用户关注的）
		err := db.Dao.Model(&data.FollowedStock{}).
			Where("stock_code IN ? AND user_id = ?", stockCodes, userID).
			Order("sort ASC, time DESC").
			Find(&followedStocks).Error
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error":   "Failed to fetch follow list",
				"message": "获取关注列表失败",
			})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    followedStocks,
	})
}

func SetCostPriceAndVolume(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var costReq struct {
		StockCode string  `json:"stockCode" binding:"required"`
		CostPrice float64 `json:"costPrice"`
		Volume    int64   `json:"volume"`
	}

	if err := c.ShouldBindJSON(&costReq); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"details": err.Error(),
		})
		return
	}

	// 必须验证股票属于当前用户，防止越权修改
	var follow data.FollowedStock
	result := db.Dao.Where("stock_code = ? AND user_id = ?", costReq.StockCode, userID).First(&follow)
	if result.Error != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "Stock not followed",
			"message": "请先关注该股票",
		})
		return
	}

	// 014 批次 F30（GAP-01）：FollowedStock **没有主键字段**（只有 user_id + stock_code
	// 两个索引列），GORM 在 `Model(&follow)` 且未带任何 Where 条件时会拒绝执行 ——
	// 报 "WHERE conditions required"。此前此处**丢弃了 error**，接口仍返回 200，
	// 但成本价/持仓量从未落库（用户表现为"设了没反应"）。
	//
	// 改为显式 Where 定位（stock_code + user_id，归属校验已在上面做过），
	// 并把 error / RowsAffected 回传，避免再次出现"静默失败"。
	if err := db.Dao.Model(&data.FollowedStock{}).
		Where("stock_code = ? AND user_id = ?", costReq.StockCode, userID).
		Updates(map[string]interface{}{
			"cost_price": costReq.CostPrice,
			"volume":     costReq.Volume,
		}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to update cost info",
			"message": "更新成本信息失败",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "Cost info updated successfully",
	})
}

func SetAlarmChangePercent(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var alarmReq struct {
		StockCode          string  `json:"stockCode" binding:"required"`
		AlarmChangePercent float64 `json:"alarmChangePercent"`
	}

	if err := c.ShouldBindJSON(&alarmReq); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"details": err.Error(),
		})
		return
	}

	// 必须验证股票属于当前用户，防止越权修改
	var follow data.FollowedStock
	result := db.Dao.Where("stock_code = ? AND user_id = ?", alarmReq.StockCode, userID).First(&follow)
	if result.Error != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "Stock not followed",
			"message": "请先关注该股票",
		})
		return
	}

	// 014 批次 F30（GAP-01）：与上面的成本价写入同源问题 ——
	// `Model(&follow).Update(...)` 在 FollowedStock **没有主键字段** 时
	// 会被 GORM 拒绝（"WHERE conditions required"），且此前 error 被丢弃，
	// 接口返回 200 但报警位从未落库（实机复现：设 3.5 读回仍是 0）。
	// 改为显式 Where 定位 + 回传 error。
	if err := db.Dao.Model(&data.FollowedStock{}).
		Where("stock_code = ? AND user_id = ?", alarmReq.StockCode, userID).
		Update("alarm_change_percent", alarmReq.AlarmChangePercent).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to update alarm setting",
			"message": "更新报警设置失败",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "Alarm setting updated successfully",
	})
}

func SetStockSort(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var sortReq struct {
		StockCode string `json:"stockCode" binding:"required"`
		Sort      int64  `json:"sort"`
	}

	if err := c.ShouldBindJSON(&sortReq); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"details": err.Error(),
		})
		return
	}

	// 必须验证股票属于当前用户，防止越权修改
	result := db.Dao.Model(&data.FollowedStock{}).
		Where("stock_code = ? AND user_id = ?", sortReq.StockCode, userID).
		Update("sort", sortReq.Sort)
	if result.Error != nil || result.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "Stock not followed",
			"message": "请先关注该股票",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "Stock sort order updated successfully",
	})
}
