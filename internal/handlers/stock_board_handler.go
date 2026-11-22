package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
)

// 037 上游同步：股票代码→行业/概念全量映射（信号面板板块/概念过滤的数据源）。
// 桌面端由 app_common.go 的 GetStockBoardInfoList 导出方法暴露；Web 端补 HTTP handler。
// 公开数据（本地 all_stock_info 表），无 userID 维度；挂 protected 组，仅要求登录。
func GetStockBoardInfoListHandler(c *gin.Context) {
	list := data.NewStockDataApi().GetStockBoardInfoList()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": list})
}
