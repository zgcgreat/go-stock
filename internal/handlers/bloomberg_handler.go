package handlers

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
	"go-stock/backend/logger"
)

// 037 上游同步：彭博 Bloomberg Markets RSS 市场新闻。
// 桌面端由 app_common.go 的 GetBloombergMarketNews 导出方法暴露；Web 端补 HTTP handler。
// 公开数据（RSS 快讯），无 userID 维度；挂 protected 组，仅要求登录。
func GetBloombergMarketNewsHandler(c *gin.Context) {
	limit := 10
	if raw := c.Query("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 20 {
		limit = 20
	}
	items, err := data.NewBloombergNewsAPI().GetMarketNews()
	if err != nil {
		// 与桌面端一致：出站失败降级空列表，不把瞬时网络错误渲染成面板报错；
		// 039 P2 修复：降级不再静默——记录错误日志便于诊断网络/源故障。
		logger.SugaredLogger.Warnf("获取彭博市场新闻失败，降级返回空列表: %v", err)
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []data.BloombergNewsItem{}})
		return
	}
	if len(items) > limit {
		items = items[:limit]
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": items})
}
