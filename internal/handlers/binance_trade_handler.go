package handlers

// binance_trade_handler.go — 币安 USDT-M 合约交易面板的 HTTP handler（044 上游同步补齐）。
// 与 OKX（okx_handler.go）同模式：读行情/持仓/委托走 protected，写操作（下单/撤单/平仓/杠杆）
// 使用服务端全局凭据，仅管理员可执行。环境由前端页签显式指定（simulated=true 走 testnet 模拟盘，
// false 走主网实盘真实资金），两套密钥相互独立。
// 数据层函数与桌面 Wails 绑定（app_binance.go，受 build tag 约束）完全同源。

import (
	"strconv"
	"sync"

	"github.com/gin-gonic/gin"

	"go-stock/backend/data/futures"
)

func binanceBool(c *gin.Context, key string) bool {
	return c.Query(key) == "true"
}

func atoiDefault(s string, def int) int {
	if v, err := strconv.Atoi(s); err == nil && v > 0 {
		return v
	}
	return def
}

// GetBinanceTradingOverviewHandler GET /binance/trading-overview?simulated=
func GetBinanceTradingOverviewHandler(c *gin.Context) {
	simulated := binanceBool(c, "simulated")
	var symbols []futures.BinanceSymbolSpec
	var tickers []futures.BinanceTicker
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); symbols = futures.GetBinanceSymbolSpecsForEnv(simulated) }()
	go func() { defer wg.Done(); tickers = futures.GetBinanceTradeTickersForEnv(simulated) }()
	wg.Wait()
	wiringOK(c, gin.H{"symbols": symbols, "tickers": tickers})
}

// GetBinanceCandleListHandler GET /binance/candles?simulated=&symbol=&bar=&limit=
func GetBinanceCandleListHandler(c *gin.Context) {
	limit := atoiDefault(c.Query("limit"), 200)
	res := futures.GetBinanceCandleListForEnv(binanceBool(c, "simulated"), c.Query("symbol"), c.Query("bar"), limit)
	if res == nil {
		res = []futures.BinanceCandle{}
	}
	wiringOK(c, res)
}

// GetBinanceLeverageMapHandler GET /binance/leverage-map?simulated=
func GetBinanceLeverageMapHandler(c *gin.Context) {
	wiringOK(c, futures.GetBinanceLeverageMapForEnv(binanceBool(c, "simulated")))
}

// GetBinanceWalletHandler GET /binance/wallet?simulated=
func GetBinanceWalletHandler(c *gin.Context) {
	res, err := futures.GetBinanceBalanceForEnv(binanceBool(c, "simulated"))
	if err != nil {
		wiringOK(c, &futures.BinanceBalance{Details: []futures.BinanceBalanceAsset{}})
		return
	}
	wiringOK(c, res)
}

// GetBinanceAccountConfigHandler GET /binance/account-config?simulated=
func GetBinanceAccountConfigHandler(c *gin.Context) {
	res, err := futures.GetBinanceAccountConfigForEnv(binanceBool(c, "simulated"))
	if err != nil {
		wiringOK(c, nil)
		return
	}
	wiringOK(c, res)
}

// GetBinancePositionListHandler GET /binance/positions?simulated=&symbol=
func GetBinancePositionListHandler(c *gin.Context) {
	positions, err := futures.GetBinancePositionListForEnv(binanceBool(c, "simulated"), c.Query("symbol"))
	if err != nil {
		wiringOK(c, []futures.BinancePosition{})
		return
	}
	wiringOK(c, positions)
}

// GetBinanceOpenOrdersHandler GET /binance/orders/open?simulated=
func GetBinanceOpenOrdersHandler(c *gin.Context) {
	orders, err := futures.GetBinanceOpenOrdersForEnv(binanceBool(c, "simulated"))
	if err != nil {
		wiringOK(c, []futures.BinanceOrder{})
		return
	}
	wiringOK(c, orders)
}

// GetBinanceHistoryOrdersHandler GET /binance/orders/history?simulated=
func GetBinanceHistoryOrdersHandler(c *gin.Context) {
	orders, err := futures.GetBinanceHistoryOrdersForEnv(binanceBool(c, "simulated"), "", 100)
	if err != nil {
		wiringOK(c, []futures.BinanceOrder{})
		return
	}
	wiringOK(c, orders)
}

// GetBinanceFillsHistoryHandler GET /binance/fills?simulated=&symbol=&limit=
func GetBinanceFillsHistoryHandler(c *gin.Context) {
	limit := atoiDefault(c.Query("limit"), 50)
	fills, err := futures.GetBinanceUserTradesForEnv(binanceBool(c, "simulated"), c.Query("symbol"), limit)
	if err != nil {
		wiringOK(c, []futures.BinanceTradeFill{})
		return
	}
	wiringOK(c, fills)
}

// SubmitBinanceOrderHandler POST /binance/orders {simulated, orderRequest}
func SubmitBinanceOrderHandler(c *gin.Context) {
	var req struct {
		Simulated    bool                    `json:"simulated"`
		OrderRequest futures.BinanceOrderRequest `json:"orderRequest"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		wiringBad(c, err.Error())
		return
	}
	res, err := futures.SubmitBinanceOrderEnv(req.Simulated, &req.OrderRequest)
	if err != nil {
		wiringOK(c, &futures.BinancePlaceOrderResult{SCode: "1", SMsg: err.Error()})
		return
	}
	wiringOK(c, res)
}

// RevokeBinanceOrderHandler DELETE /binance/orders?simulated=&symbol=&orderId=
func RevokeBinanceOrderHandler(c *gin.Context) {
	res, err := futures.CancelBinanceOrderEnv(binanceBool(c, "simulated"), c.Query("symbol"), c.Query("orderId"))
	if err != nil {
		wiringOK(c, &futures.BinancePlaceOrderResult{SCode: "1", SMsg: err.Error()})
		return
	}
	wiringOK(c, res)
}

// CloseBinancePositionHandler POST /binance/positions/close {simulated, symbol, positionSide, positionAmt}
func CloseBinancePositionHandler(c *gin.Context) {
	var req struct {
		Simulated    bool   `json:"simulated"`
		Symbol       string `json:"symbol" binding:"required"`
		PositionSide string `json:"positionSide"`
		PositionAmt  string `json:"positionAmt" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		wiringBad(c, err.Error())
		return
	}
	res, err := futures.CloseBinancePositionMarketEnv(req.Simulated, req.Symbol, req.PositionSide, req.PositionAmt)
	if err != nil {
		wiringOK(c, &futures.BinancePlaceOrderResult{SCode: "1", SMsg: err.Error()})
		return
	}
	wiringOK(c, res)
}

// SetBinanceLeverageHandler PUT /binance/leverage {simulated, symbol, lever}
func SetBinanceLeverageHandler(c *gin.Context) {
	var req struct {
		Simulated bool   `json:"simulated"`
		Symbol    string `json:"symbol" binding:"required"`
		Lever     string `json:"lever" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		wiringBad(c, err.Error())
		return
	}
	res, err := futures.SetBinanceLeverageEnv(req.Simulated, req.Symbol, req.Lever)
	if err != nil {
		wiringBad(c, err.Error())
		return
	}
	wiringOK(c, res)
}
