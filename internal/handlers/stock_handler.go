package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/duke-git/lancet/v2/convertor"
	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/internal/middleware"
)

// GetStockBasics 获取股票基本信息
func GetStockBasics(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	if page <= 0 {
		page = 1
	}

	pageSize, _ := strconv.Atoi(c.Query("pageSize"))
	if pageSize <= 0 {
		pageSize = 20
	}

	offset := (page - 1) * pageSize

	var total int64
	var stockBasics []data.StockBasic

	query := db.Dao.Model(&data.StockBasic{})

	// 添加查询参数过滤
	if code := c.Query("code"); code != "" {
		query = query.Where("ts_code LIKE ? OR symbol LIKE ?", "%"+code+"%", "%"+code+"%")
	}
	if name := c.Query("name"); name != "" {
		query = query.Where("name LIKE ?", "%"+name+"%")
	}
	if industry := c.Query("industry"); industry != "" {
		query = query.Where("industry LIKE ?", "%"+industry+"%")
	}
	if market := c.Query("market"); market != "" {
		query = query.Where("market LIKE ?", "%"+market+"%")
	}

	query.Count(&total)
	err := query.Offset(offset).Limit(pageSize).Find(&stockBasics).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to fetch stock basics",
			"message": "获取股票列表失败",
		})
		return
	}

	totalPages := int(total) / pageSize
	if total%int64(pageSize) > 0 {
		totalPages++
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"list":       stockBasics,
			"total":      total,
			"page":       page,
			"pageSize":   pageSize,
			"totalPages": totalPages,
		},
	})
}

// GetStockByCode 根据股票代码获取股票信息
func GetStockByCode(c *gin.Context) {
	code := c.Param("code")
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Stock code is required",
			"message": "股票代码不能为空",
		})
		return
	}

	var stockBasic data.StockBasic
	result := db.Dao.Where("ts_code = ? OR symbol = ?", code, code).First(&stockBasic)
	if result.Error != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "Stock not found",
			"message": "未找到该股票",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    stockBasic,
	})
}

// GetStockKLine 获取股票K线数据
func GetStockKLine(c *gin.Context) {
	stockCode := c.Param("code")
	if stockCode == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Stock code is required",
			"message": "股票代码不能为空",
		})
		return
	}

	kLineType := c.DefaultQuery("klt", "101") // 默认日K
	// 同时支持 days 和 limit 参数（前端可能用 limit）
	days, _ := strconv.Atoi(c.DefaultQuery("days", ""))
	if days <= 0 {
		days, _ = strconv.Atoi(c.DefaultQuery("limit", "120"))
	}
	if days <= 0 {
		days = 120
	}

	// 复用桌面端逻辑：优先东方财富，失败时自动切换其他数据源
	result := data.FetchKLineWithFallback(stockCode, "", kLineType, days, "")
	kLines := &[]data.KLineData{}
	if result != nil && result.Data != nil {
		kLines = result.Data
	}

	// Web端返回格式与桌面端保持一致：直接返回数组
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    kLines,
	})
}

// GetStockRealTime 获取股票实时行情
func GetStockRealTime(c *gin.Context) {
	// 兼容别名：主参数为 codes，同时接受 code
	codes := c.Query("codes")
	if codes == "" {
		codes = c.Query("code")
	}
	if codes == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Stock codes are required",
			"message": "股票代码不能为空",
		})
		return
	}

	// 获取用户ID（匿名用户 userID=0，只返回行情不填充持仓信息）
	userID, _ := middleware.GetUserIDFromContext(c)

	stockApi := data.NewStockDataApi()
	stocks, _ := stockApi.GetStockCodeRealTimeData(codes)

	// 为每只股票填充关注信息和计算字段（仅限当前用户的持仓数据）
	for i := range *stocks {
		follow := &data.FollowedStock{
			StockCode: (*stocks)[i].Code,
		}
		if userID > 0 {
			// 有登录用户：只查当前用户的持仓信息
			db.Dao.Model(follow).Where("stock_code = ? AND user_id = ?", (*stocks)[i].Code, userID).First(follow)
		}
		// 调用 addStockFollowData 计算涨跌幅、盈亏等字段
		addStockFollowData(*follow, &(*stocks)[i])
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    stocks,
	})
}

// SearchStocks 搜索股票
// 直接复用桌面端 data.StockDataApi.GetStockList 的逻辑，确保 Web 端与桌面端行为一致：
//   - 覆盖 StockBasic / IndexBasic / StockInfoHK / StockInfoUS / AllStockInfo 五张表
//   - 有去重处理
//   - keyword 为空时返回空列表（前端预加载时由 wails-bridge 短路，不到达此处）
func SearchStocks(c *gin.Context) {
	keyword := c.Query("keyword")
	// 允许 keyword 为空，直接复用桌面端逻辑（空关键词返回空列表）
	results := data.NewStockDataApi().GetStockList(keyword)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    results,
	})
}

// GetStockRealTimePrice 获取股票实时价格数据
func GetStockRealTimePrice(c *gin.Context) {
	// 兼容别名：主参数为 codes，同时接受 code
	codes := c.Query("codes")
	if codes == "" {
		codes = c.Query("code")
	}
	if codes == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Stock codes are required",
			"message": "股票代码不能为空",
		})
		return
	}

	stockApi := data.NewStockDataApi()
	results := make(map[string]interface{})

	// 解析多个股票代码
	codeList := strings.Split(codes, ",")
	for _, code := range codeList {
		code = strings.TrimSpace(code)
		if code != "" {
			minuteData, date := stockApi.GetStockMinutePriceData(code)
			results[code] = gin.H{
				"minuteData": minuteData,
				"date":       date,
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    results,
	})
}

// GetStockKLinePage 分页获取股票K线数据（加载更多历史数据）
func GetStockKLinePage(c *gin.Context) {
	stockCode := c.Param("code")
	if stockCode == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "股票代码不能为空",
		})
		return
	}

	kLineType := c.DefaultQuery("klt", "101")
	days, _ := strconv.Atoi(c.DefaultQuery("limit", "120"))
	if days <= 0 {
		days = 120
	}
	end := c.DefaultQuery("end", "")

	result := data.FetchKLineWithFallback(stockCode, "", kLineType, days, end)
	kLines := &[]data.KLineData{}
	if result != nil && result.Data != nil {
		kLines = result.Data
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    kLines,
	})
}

// addStockFollowData 已提取到 data.AddStockFollowData，此处为薄转发
func addStockFollowData(follow data.FollowedStock, stockData *data.StockInfo) {
	data.AddStockFollowData(follow, stockData)
}

// GetStockPriceInfo 获取单只股票实时价格（与 Wails 端 GetStockRealTimePrice 返回结构一致）
func GetStockPriceInfo(c *gin.Context) {
	stockCode := c.Query("stockCode")
	if stockCode == "" {
		stockCode = c.Param("code")
	}
	if stockCode == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "缺少股票代码",
		})
		return
	}

	stockDatas, err := data.NewStockDataApi().GetStockCodeRealTimeData(stockCode)
	if err != nil || stockDatas == nil || len(*stockDatas) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"code":    -1,
			"message": "获取股票价格失败",
			"price":   0,
		})
		return
	}
	stock := (*stockDatas)[0]
	price, _ := convertor.ToFloat(stock.Price)
	if price == 0 {
		price, _ = convertor.ToFloat(stock.A1P)
	}
	if price == 0 {
		price, _ = convertor.ToFloat(stock.B1P)
	}
	if price == 0 {
		price, _ = convertor.ToFloat(stock.PreClose)
	}
	preClose, _ := convertor.ToFloat(stock.PreClose)
	changePercent := 0.0
	if preClose > 0 {
		changePercent = (price - preClose) / preClose * 100
	}
	c.JSON(http.StatusOK, gin.H{
		"code":          0,
		"message":       "success",
		"price":         price,
		"name":          stock.Name,
		"preClose":      preClose,
		"changePercent": changePercent,
	})
}

// StockRealtimeQuote 轻量实时行情：只带列表展示所需的最新价、昨收与当日涨跌幅。
// 桌面等价：app.go GetStocksRealtimeQuotes（010 批次同步）。
type StockRealtimeQuote struct {
	Code          string  `json:"code"`
	Price         float64 `json:"price"`
	PreClose      float64 `json:"preClose"`
	ChangePercent float64 `json:"changePercent"`
}

// GetStocksRealtimeQuotesHandler GET /stocks/realtime-quotes?codes=sh600519,sz000001
// 批量取标的最新行情（自动去重；查不到的代码不出现在结果里）。
// 供「信号流水/涨停梯队/买卖点信号」等前端列表展示最新价与当日涨跌幅使用。
func GetStocksRealtimeQuotesHandler(c *gin.Context) {
	quotes := make([]StockRealtimeQuote, 0)
	raw := strings.TrimSpace(c.Query("codes"))
	if raw == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": quotes})
		return
	}
	// 去重保序，避免同一代码在列表里重复请求
	seen := make(map[string]bool)
	codes := make([]string, 0, 16)
	for _, s := range strings.Split(raw, ",") {
		code := strings.TrimSpace(s)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		codes = append(codes, code)
	}
	if len(codes) == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": quotes})
		return
	}
	infos, err := data.NewStockDataApi().GetStockCodeRealTimeData(codes...)
	if err != nil || infos == nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": quotes})
		return
	}
	for _, info := range *infos {
		price, _ := convertor.ToFloat(info.Price)
		// 停牌/无成交时回退卖一/买一报价
		if price == 0 {
			price, _ = convertor.ToFloat(info.A1P)
		}
		if price == 0 {
			price, _ = convertor.ToFloat(info.B1P)
		}
		if price <= 0 {
			continue
		}
		preClose, _ := convertor.ToFloat(info.PreClose)
		changePercent := 0.0
		if preClose > 0 {
			changePercent = (price - preClose) / preClose * 100
		}
		quotes = append(quotes, StockRealtimeQuote{
			Code:          info.Code,
			Price:         price,
			PreClose:      preClose,
			ChangePercent: changePercent,
		})
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": quotes})
}
