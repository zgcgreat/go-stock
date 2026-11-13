package handlers

// 018 批次：历史欠账「端点级真缺口 + 业务型假 stub」的三层接线。
// 设计见 .devflow/018-legacy-api-wiring-2026-11-13/00-design.md
//
// 约束：
//   - 不移植桌面根包 app.go / app_common.go；只复用 backend/data|agent 已有能力。
//   - 公共行情数据不按 userID 过滤（项目铁律）；用户私有数据一律 getUserID(c)，
//     禁止照抄桌面端固定传 0 的调用（铁律 3：签名带 userID ≠ 调用方真传了）。
//   - 不采信 body 里的 userId；不新增 DB 表/列、不改 go.mod。
//   - 刻意不接线的 17 项见设计 §1.2（跨用户全表删除 / 无 user_id 过滤 / 异步任务归属等）。

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"go-stock/backend/agent"
	"go-stock/backend/data"
	"go-stock/backend/models"
)

func wiringOK(c *gin.Context, payload interface{}) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": payload})
}

func wiringBad(c *gin.Context, msg string) {
	c.JSON(http.StatusBadRequest, gin.H{"code": -1, "message": msg})
}

func wiringInt(c *gin.Context, key string, def int) int {
	v, err := strconv.Atoi(c.DefaultQuery(key, ""))
	if err != nil || v == 0 && c.Query(key) == "" {
		return def
	}
	return v
}

func shanghaiLocation() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}

// ---------------------------------------------------------------------------
// A 类 · 公共行情数据（15 项）
// ---------------------------------------------------------------------------

// GetAllIndustryPlatesHandler GET /market/industry-plates
func GetAllIndustryPlatesHandler(c *gin.Context) {
	wiringOK(c, data.NewMarketNewsApi().GetAllIndustryPlates())
}

// GetIndustryDetailHandler GET /market/industry-detail?code=
func GetIndustryDetailHandler(c *gin.Context) {
	code := strings.TrimSpace(c.Query("code"))
	if code == "" {
		wiringBad(c, "code 参数不能为空")
		return
	}
	wiringOK(c, data.NewMarketNewsApi().IndustryDetail(code))
}

// GetIndustryKLineHandler GET /market/industry-kline?code=
func GetIndustryKLineHandler(c *gin.Context) {
	code := strings.TrimSpace(c.Query("code"))
	if code == "" {
		wiringBad(c, "code 参数不能为空")
		return
	}
	wiringOK(c, data.NewMarketNewsApi().IndustryKLine(code))
}

// GetIndustryRealHeadHandler GET /market/industry-real-head?code=
func GetIndustryRealHeadHandler(c *gin.Context) {
	code := strings.TrimSpace(c.Query("code"))
	if code == "" {
		wiringBad(c, "code 参数不能为空")
		return
	}
	wiringOK(c, data.NewMarketNewsApi().IndustryRealHead(code))
}

// GetLhbSeatDetailHandler GET /market/lhb-seat-detail?stockCode=&date=
func GetLhbSeatDetailHandler(c *gin.Context) {
	stockCode := strings.TrimSpace(c.Query("stockCode"))
	date := strings.TrimSpace(c.Query("date"))
	if stockCode == "" || date == "" {
		wiringBad(c, "stockCode 和 date 参数不能为空")
		return
	}
	wiringOK(c, data.NewLhbSeatApi().GetLhbSeatDetail(stockCode, date))
}

// GetFuturesMemberRankHandler GET /market/futures-member-rank?variety=&tradeDate=
func GetFuturesMemberRankHandler(c *gin.Context) {
	wiringOK(c, data.NewFuturesPositionApi().GetFuturesMemberRank(
		strings.TrimSpace(c.Query("variety")), strings.TrimSpace(c.Query("tradeDate"))))
}

// GetKeyDeptPolicyNewsHandler GET /news/policy/key-dept?limit=
func GetKeyDeptPolicyNewsHandler(c *gin.Context) {
	wiringOK(c, data.NewPolicyNewsApi().GetKeyDeptPolicyNews(wiringInt(c, "limit", 20)))
}

// GetBinanceLongShortRatioHandler GET /contracts/binance/long-short-ratio
func GetBinanceLongShortRatioHandler(c *gin.Context) {
	symbol := strings.TrimSpace(c.Query("symbol"))
	if symbol == "" {
		wiringBad(c, "symbol 参数不能为空")
		return
	}
	period := c.DefaultQuery("period", "1d")
	limit := wiringInt(c, "limit", 30)
	api := data.NewBinanceFuturesApi()
	switch c.Query("ratioType") {
	case "topPosition", "top":
		wiringOK(c, api.GetTopLongShortPositionRatio(symbol, period, limit))
	case "taker":
		wiringOK(c, api.GetTakerLongShortRatio(symbol, period, limit))
	default:
		wiringOK(c, api.GetLongShortAccountRatio(symbol, period, limit))
	}
}

// GetBinanceOpenInterestHistHandler GET /contracts/binance/open-interest-hist
func GetBinanceOpenInterestHistHandler(c *gin.Context) {
	symbol := strings.TrimSpace(c.Query("symbol"))
	if symbol == "" {
		wiringBad(c, "symbol 参数不能为空")
		return
	}
	wiringOK(c, data.NewBinanceFuturesApi().GetOpenInterestHist(
		symbol, c.DefaultQuery("period", "1d"), wiringInt(c, "limit", 30)))
}

// GetHistoryTdxMinuteTimeDataHandler GET /tdx/history-minute
func GetHistoryTdxMinuteTimeDataHandler(c *gin.Context) {
	stockCode := strings.TrimSpace(c.Query("stockCode"))
	tradeDate := strings.TrimSpace(c.Query("tradeDate"))
	if stockCode == "" || tradeDate == "" {
		wiringBad(c, "stockCode 和 tradeDate 参数不能为空")
		return
	}
	wiringOK(c, data.NewTdxKLineApi().GetHistoryMinuteTimeDataAuto(stockCode, tradeDate))
}

// GetHistoryTdxTransactionDataHandler GET /tdx/history-transactions
func GetHistoryTdxTransactionDataHandler(c *gin.Context) {
	stockCode := strings.TrimSpace(c.Query("stockCode"))
	tradeDate := strings.TrimSpace(c.Query("tradeDate"))
	if stockCode == "" || tradeDate == "" {
		wiringBad(c, "stockCode 和 tradeDate 参数不能为空")
		return
	}
	wiringOK(c, data.NewTdxKLineApi().GetHistoryTransactionDataAuto(stockCode, tradeDate, false))
}

// GetTdxSymbolBelongBoardHandler GET /tdx/symbol-boards
func GetTdxSymbolBelongBoardHandler(c *gin.Context) {
	stockCode := strings.TrimSpace(c.Query("stockCode"))
	if stockCode == "" {
		wiringBad(c, "stockCode 参数不能为空")
		return
	}
	wiringOK(c, data.NewTdxKLineApi().GetMACSymbolBelongBoard(stockCode))
}

// GetTdxTransactionDataHandler GET /tdx/transactions-page
func GetTdxTransactionDataHandler(c *gin.Context) {
	stockCode := strings.TrimSpace(c.Query("stockCode"))
	if stockCode == "" {
		wiringBad(c, "stockCode 参数不能为空")
		return
	}
	start, _ := strconv.ParseUint(c.DefaultQuery("start", "0"), 10, 32)
	count, _ := strconv.ParseUint(c.DefaultQuery("count", "100"), 10, 32)
	wiringOK(c, data.NewTdxKLineApi().GetTransactionDataAuto(stockCode, uint32(start), uint32(count)))
}

// RefreshAllTdxTransactionDataHandler POST /tdx/refresh-all-transactions
func RefreshAllTdxTransactionDataHandler(c *gin.Context) {
	var req struct {
		StockCode string `json:"stockCode"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.StockCode) == "" {
		wiringBad(c, "请求格式错误或 stockCode 为空")
		return
	}
	wiringOK(c, data.NewTdxKLineApi().GetAllTransactionDataAuto(req.StockCode, true))
}

// RefreshHistoryTdxTransactionDataHandler POST /tdx/refresh-history-transactions
func RefreshHistoryTdxTransactionDataHandler(c *gin.Context) {
	var req struct {
		StockCode string `json:"stockCode"`
		TradeDate string `json:"tradeDate"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.StockCode) == "" || strings.TrimSpace(req.TradeDate) == "" {
		wiringBad(c, "请求格式错误或 stockCode/tradeDate 为空")
		return
	}
	wiringOK(c, data.NewTdxKLineApi().GetHistoryTransactionDataAuto(req.StockCode, req.TradeDate, true))
}

// ---------------------------------------------------------------------------
// B 类 · 用户私有数据（6 项，必须 getUserID(c)）
// ---------------------------------------------------------------------------

// GetLatestDailyReviewHandler GET /agent/latest-daily-review
func GetLatestDailyReviewHandler(c *gin.Context) {
	wiringOK(c, agent.NewDailyReviewApi().GetLatestDailyReview(getUserID(c)))
}

// GetLatestMorningStrategyHandler GET /agent/latest-morning-strategy
func GetLatestMorningStrategyHandler(c *gin.Context) {
	wiringOK(c, agent.NewMorningStrategyApi().GetLatestMorningStrategy(getUserID(c)))
}

// GetUserProfileSnapshotHandler GET /agent/user-profile-snapshot
// 注意：不能调用无参 GetUserProfileSnapshot()（内部固定 userID=0）。
func GetUserProfileSnapshotHandler(c *gin.Context) {
	wiringOK(c, agent.NewUserProfileApi().GetUserProfileSnapshotByUserID(getUserID(c)))
}

// SetTradingPriceHandler POST /stocks/trading-price
func SetTradingPriceHandler(c *gin.Context) {
	var req struct {
		StockCode       string  `json:"stockCode"`
		EntryPrice      float64 `json:"entryPrice"`
		TakeProfitPrice float64 `json:"takeProfitPrice"`
		StopLossPrice   float64 `json:"stopLossPrice"`
		CostPrice       float64 `json:"costPrice"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.StockCode) == "" {
		wiringBad(c, "请求格式错误或 stockCode 为空")
		return
	}
	msg := data.NewStockDataApi().SetTradingPrice(
		req.EntryPrice, req.TakeProfitPrice, req.StopLossPrice, req.CostPrice,
		req.StockCode, getUserID(c))
	wiringOK(c, msg)
}

// AddPromptLegacyHandler POST /prompts/legacy-add
func AddPromptLegacyHandler(c *gin.Context) {
	var prompt models.Prompt
	if err := c.ShouldBindJSON(&prompt); err != nil {
		wiringBad(c, "请求格式错误: "+err.Error())
		return
	}
	template := models.PromptTemplate{
		ID:      prompt.ID,
		Name:    prompt.Name,
		Content: prompt.Content,
		Type:    prompt.Type,
	}
	// 不采信 body 中的 userId，统一由认证上下文注入。
	wiringOK(c, data.NewPromptTemplateApi().AddPrompt(template, getUserID(c)))
}

// DelPromptLegacyHandler POST /prompts/legacy-del
func DelPromptLegacyHandler(c *gin.Context) {
	var req struct {
		ID uint `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ID == 0 {
		wiringBad(c, "请求格式错误或 id 为空")
		return
	}
	wiringOK(c, data.NewPromptTemplateApi().DelPrompt(req.ID, getUserID(c)))
}

// ---------------------------------------------------------------------------
// C 类 · 现有能力复用 / 确定性移植（5 项）
// ---------------------------------------------------------------------------

// GetConceptFundFlowSeriesHandler GET /market/concept-fund-flow/series
// 上游 GetConceptFundFlowList(code, limit) 是时间序列；与现有 ...ByDate(code,date) 语义不同，故另开端点。
func GetConceptFundFlowSeriesHandler(c *gin.Context) {
	code := strings.TrimSpace(c.Query("code"))
	if code == "" {
		wiringBad(c, "code 参数不能为空")
		return
	}
	wiringOK(c, data.NewConceptFundFlowApi().GetConceptFundFlowList(code, wiringInt(c, "limit", 30)))
}

// GetConceptFundFlowTopSeriesHandler GET /market/concept-fund-flow/top-series
func GetConceptFundFlowTopSeriesHandler(c *gin.Context) {
	wiringOK(c, data.NewConceptFundFlowApi().GetConceptFundFlowTopList(wiringInt(c, "topN", 20)))
}

// GetStockCommonKLineHandler GET /stocks/common-kline
func GetStockCommonKLineHandler(c *gin.Context) {
	stockCode := strings.TrimSpace(c.Query("stockCode"))
	if stockCode == "" {
		wiringBad(c, "stockCode 参数不能为空")
		return
	}
	days, _ := strconv.ParseInt(c.DefaultQuery("days", "365"), 10, 64)
	wiringOK(c, data.NewStockDataApi().GetCommonKLineData(stockCode, "day", days))
}

// GetLatestTradingDayHandler GET /market/latest-trading-day
// 移植 app_common.go 逻辑；交易日判定复用 data.IsTradingDay（含节假日缓存），不引入桌面根包。
func GetLatestTradingDayHandler(c *gin.Context) {
	now := time.Now().In(shanghaiLocation())
	if data.IsTradingDay(now) {
		hour, minute, _ := now.Clock()
		if hour < 15 || (hour == 15 && minute == 0) {
			wiringOK(c, now.AddDate(0, 0, -1).Format("2006-01-02"))
			return
		}
		wiringOK(c, now.Format("2006-01-02"))
		return
	}
	for i := 1; i <= 7; i++ {
		d := now.AddDate(0, 0, -i)
		if data.IsTradingDay(d) {
			wiringOK(c, d.Format("2006-01-02"))
			return
		}
	}
	wiringOK(c, now.Format("2006-01-02"))
}

// IsTradingDayHandler GET /market/is-trading-day?date=
func IsTradingDayHandler(c *gin.Context) {
	date := strings.TrimSpace(c.Query("date"))
	if date == "" {
		wiringOK(c, false)
		return
	}
	t, err := time.ParseInLocation("2006-01-02", date, shanghaiLocation())
	if err != nil {
		wiringOK(c, false)
		return
	}
	wiringOK(c, data.IsTradingDay(t))
}
