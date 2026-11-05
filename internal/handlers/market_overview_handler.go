package handlers

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
	"go-stock/backend/logger"
	"go-stock/internal/middleware"
)

// 「市场快讯」页市场概览区块的 7 个数据端点。
// 上游桌面端对应 app.go:4636-4690 的 App 方法；底层 backend/data 函数均已在库，
// 本文件补齐 handler 层，与 server.go 路由、wails-bridge.js 导出成对接线。
// 数据源均为公开行情接口，不涉及用户数据，故不做 userID 过滤；
// 仅 NewEastMoneyKLineApi 需要配置（代理/超时），按 Web 惯例取当前用户配置。

func marketOverviewOK(c *gin.Context, payload any) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": payload})
}

func marketOverviewErr(c *gin.Context, api string, err error) {
	logger.SugaredLogger.Errorf("[MarketOverview] %s failed: %v", api, err)
	c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error(), "data": nil})
}

// GetIndexQuotes 获取 A 股主要指数行情（财联社首页）
func GetIndexQuotes(c *gin.Context) {
	res, err := data.NewClsMarketApi().GetIndexQuotes()
	if err != nil {
		marketOverviewErr(c, "GetIndexQuotes", err)
		return
	}
	marketOverviewOK(c, res)
}

// GetIndexTline 获取指数分时数据（date 为空取当日，格式 YYYY-MM-DD 或 YYYYMMDD）
func GetIndexTline(c *gin.Context) {
	res, err := data.NewClsMarketApi().GetIndexTline(c.Query("date"))
	if err != nil {
		marketOverviewErr(c, "GetIndexTline", err)
		return
	}
	marketOverviewOK(c, res)
}

// GetSectorAnchors 获取板块异动时间点（date 为空取当日）
func GetSectorAnchors(c *gin.Context) {
	res, err := data.NewClsMarketApi().GetSectorAnchors(c.Query("date"))
	if err != nil {
		marketOverviewErr(c, "GetSectorAnchors", err)
		return
	}
	marketOverviewOK(c, res)
}

// GetMarketEmotion 获取市场情绪数据（热度/成交额/涨跌家数/涨跌停）
func GetMarketEmotion(c *gin.Context) {
	res, err := data.NewClsMarketApi().GetMarketEmotion()
	if err != nil {
		marketOverviewErr(c, "GetMarketEmotion", err)
		return
	}
	marketOverviewOK(c, res)
}

// GetGlobalIndexTrend 获取海外指数/韩股当日分时走势。
// 与上游 app.go 一致：东财主源为空时切 Naver 分时兜底（KOSPI 指数 Naver 不支持分时）。
func GetGlobalIndexTrend(c *gin.Context) {
	code := c.Query("code")
	userID, _ := middleware.GetUserIDFromContext(c)
	cfg := data.GetSettingConfigByUserID(userID)
	res := data.NewEastMoneyKLineApi(cfg).GetGlobalIndexTrend(code)
	if res == nil || len(res.Items) == 0 {
		if naver := data.GetKoreaMinuteTrend(code); naver != nil && len(naver.Items) > 0 {
			res = naver
		}
	}
	marketOverviewOK(c, res)
}

// GetKoreaDayKLine 获取韩股日K（Naver fchart，默认 250 根）
func GetKoreaDayKLine(c *gin.Context) {
	code := c.Query("code")
	days, err := strconv.Atoi(c.DefaultQuery("days", "250"))
	if err != nil || days <= 0 {
		days = 250
	}
	marketOverviewOK(c, data.GetKoreaDayKLine(code, days))
}

// RzrqTrend 获取融资融券走势（全市场汇总：type/code 均为空）
func RzrqTrend(c *gin.Context) {
	res := data.NewMarketNewsApi().RzrqTrend(c.Query("type"), c.Query("code"))
	marketOverviewOK(c, res)
}
