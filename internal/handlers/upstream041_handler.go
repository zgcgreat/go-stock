package handlers

// upstream041_handler.go — 041 上游同步新增的 HTTP handler。
// 覆盖：TDX 异动统计看板×4（共享公开数据）、股东数据（共享公开数据）、
// 长期记忆保留策略配置×2（全局配置，Web 端 LTM 运行时未启用）。

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
	tdxapi "go-stock/backend/data/tdx"
)

// wiringOK/wiringBad 定义在 legacy_api_wiring_handler.go（同包复用）。

// GetTdxUnusualDashboardHandler GET /tdx/unusual/dashboard?days=10&hotTopN=30
func GetTdxUnusualDashboardHandler(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "10"))
	topN, _ := strconv.Atoi(c.DefaultQuery("hotTopN", "30"))
	wiringOK(c, data.GetTdxUnusualDashboard(days, topN))
}

// GetTdxUnusualTypeLeadersHandler GET /tdx/unusual/type-leaders?days=10&topN=5
func GetTdxUnusualTypeLeadersHandler(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "10"))
	topN, _ := strconv.Atoi(c.DefaultQuery("topN", "5"))
	wiringOK(c, data.QueryTdxUnusualTypeLeaders(days, topN))
}

// GetTdxUnusualTypeOptionsHandler GET /tdx/unusual/type-options
func GetTdxUnusualTypeOptionsHandler(c *gin.Context) {
	wiringOK(c, data.QueryTdxUnusualTypeOptions())
}

// GetTdxUnusualEventListHandler GET /tdx/unusual/events（服务端分页查询）
func GetTdxUnusualEventListHandler(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	var typeNames []string
	if raw := strings.TrimSpace(c.Query("typeNames")); raw != "" {
		for _, n := range strings.Split(raw, ",") {
			if n = strings.TrimSpace(n); n != "" {
				typeNames = append(typeNames, n)
			}
		}
	}
	wiringOK(c, data.QueryTdxUnusualEventPage(
		page, pageSize,
		strings.TrimSpace(c.Query("stockCode")),
		strings.TrimSpace(c.Query("stockName")),
		typeNames,
		strings.TrimSpace(c.Query("market")),
		strings.TrimSpace(c.Query("startDate")),
		strings.TrimSpace(c.Query("endDate")),
	))
}

// GetTdxUnusualStockProfileHandler GET /tdx/unusual/stock-profile?stockCode=xxx&days=10
// 044 上游新增：单股异动画像（看板点击股票名后的弹窗），公开数据（共享型）。
// 平铺 data 包未提供包装且不可反向导入 tdx 子包（循环依赖），故 handler 直连 tdxapi。
func GetTdxUnusualStockProfileHandler(c *gin.Context) {
	stockCode := strings.TrimSpace(c.Query("stockCode"))
	if stockCode == "" {
		wiringBad(c, "stockCode 参数不能为空")
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "10"))
	wiringOK(c, tdxapi.GetTdxUnusualStockProfile(stockCode, days))
}

// GetStockHolderNumDataHandler GET /stocks/holder-num?stockCode=xxx
// 公开市场数据（共享型）：港股/美股返回 null，A 股返回最新一期股东户数/环比/筹码集中度。
func GetStockHolderNumDataHandler(c *gin.Context) {
	stockCode := strings.TrimSpace(c.Query("stockCode"))
	if stockCode == "" {
		wiringBad(c, "stockCode 参数不能为空")
		return
	}
	if data.IsHKStockCode(stockCode) || data.IsUSStockCode(stockCode) {
		wiringOK(c, nil)
		return
	}
	res := data.NewStockDataApi().GetStockHolderNum(stockCode)
	if res == nil || len(res.Result.Data) == 0 {
		wiringOK(c, nil)
		return
	}
	wiringOK(c, res.Result.Data[0])
}

// GetLtmRetentionHandler GET /settings/long-term-memory-retention
// 全局配置（非用户私有）：Web LTM 运行时未启用，配置先落地供未来启用。
func GetLtmRetentionHandler(c *gin.Context) {
	wiringOK(c, gin.H{
		"maxCount":      data.GetLongTermMemoryMaxCount(),
		"retentionDays": data.GetLongTermMemoryRetentionDays(),
	})
}

// SetLtmRetentionHandler POST /settings/long-term-memory-retention
func SetLtmRetentionHandler(c *gin.Context) {
	var req struct {
		MaxCount      int `json:"maxCount"`
		RetentionDays int `json:"retentionDays"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		wiringBad(c, "参数格式错误: "+err.Error())
		return
	}
	if req.MaxCount < 0 || req.MaxCount > 1000000 {
		wiringBad(c, "maxCount 超出范围（0~1000000）")
		return
	}
	if req.RetentionDays < 0 || req.RetentionDays > 3650 {
		wiringBad(c, "retentionDays 超出范围（0~3650）")
		return
	}
	if err := data.SetLongTermMemoryMaxCount(req.MaxCount); err != nil {
		wiringBad(c, "保存条数上限失败: "+err.Error())
		return
	}
	if err := data.SetLongTermMemoryRetentionDays(req.RetentionDays); err != nil {
		wiringBad(c, "保存保留天数失败: "+err.Error())
		return
	}
	wiringOK(c, gin.H{"success": true})
}
