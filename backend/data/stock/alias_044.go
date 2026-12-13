package stock

// 044 批次：上游 stock 子包引用的类型/函数仍在 flat data 包（dev-web 隔离版本），此处做别名桥接。
import (
	stockdata "go-stock/backend/data"
	"go-stock/backend/data/sponsor"
)

type FollowedStock = stockdata.FollowedStock
type TradingRecord = stockdata.TradingRecord
type TradingRecordItem = stockdata.TradingRecordItem
type StockBoardInfo = stockdata.StockBoardInfo
type StockBasic = stockdata.StockBasic
type TradingRecordListQuery = stockdata.TradingRecordListQuery
type TradingRecordPageData = stockdata.TradingRecordPageData
type TradingRecordStatistics = stockdata.TradingRecordStatistics
type TradingRecordImportResult = stockdata.TradingRecordImportResult

func EffectiveSponsorVipLevel() (int, bool) { return sponsor.EffectiveSponsorVipLevel() }
