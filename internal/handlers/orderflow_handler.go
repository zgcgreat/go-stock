// 045 上游同步：K线订单流/筹码分布 Web REST 入口。
// 桌面端走 Wails 绑定（app_stock_service.go）；Web 端经此处理器直连 tdx 数据层，行为同源。
package handlers

import (
	"github.com/gin-gonic/gin"

	"go-stock/backend/db"
	"go-stock/backend/data"
	stockdata "go-stock/backend/data/stock"
	tdxapi "go-stock/backend/data/tdx"
)

// GetStockOrderFlowHandler GET /stocks/order-flow?stockCode=xxx&tradeDate=YYYY-MM-DD
func GetStockOrderFlowHandler(c *gin.Context) {
	// 兼容别名：主参数为 stockCode，同时接受 code（与 /stocks/realtime 的 codes 命名差异做兼容）
	code := c.Query("stockCode")
	if code == "" {
		code = c.Query("code")
	}
	date := c.Query("tradeDate")
	if code == "" {
		wiringBad(c, "stockCode 不能为空")
		return
	}
	res, err := tdxapi.NewTdxKLineApi().GetStockOrderFlow(code, date)
	if err != nil {
		wiringBad(c, err.Error())
		return
	}
	wiringOK(c, res)
}

// GetStockOrderFlowPriceDistHandler GET /stocks/order-flow/price-dist
func GetStockOrderFlowPriceDistHandler(c *gin.Context) {
	code := c.Query("stockCode")
	if code == "" {
		code = c.Query("code")
	}
	date := c.Query("tradeDate")
	if code == "" {
		wiringBad(c, "stockCode 不能为空")
		return
	}
	res, err := tdxapi.NewTdxKLineApi().GetStockOrderFlowPriceDist(code, date)
	if err != nil {
		wiringBad(c, err.Error())
		return
	}
	wiringOK(c, res)
}

// GetFollowStockInfosHandler GET /stocks/follow-infos?groupId=0
func GetFollowStockInfosHandler(c *gin.Context) {
	groupID := atoiDefault(c.Query("groupId"), 0)
	var list []data.StockInfo
	q := db.Dao.Model(&data.FollowedStock{})
	if groupID > 0 {
		// 按分组过滤（分组归属表）
		var codes []string
		db.Dao.Model(&stockdata.GroupStock{}).Where("group_id = ?", groupID).Pluck("stock_code", &codes)
		q = q.Where("code IN ?", codes)
	}
	q.Find(&list)
	wiringOK(c, list)
}
