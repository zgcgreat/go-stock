package data


// 通达信（tdx）域经由 Wails 绑定暴露给前端、或被 data 包内留存代码引用的数据类型。
// Wails 按类型所在包生成前端 TS 命名空间（见 frontend/wailsjs/go/models.ts 的 namespace data），
// 这些类型必须留在 data 包；通达信行情 / ICFQS / 异动统计逻辑已拆至 backend/data/tdx，通过 data.TdxXxx 等引用。
//
// 以下声明均自原 tdx_kline_api.go / tdx_unusual_stats.go 原样迁入（保持原有顺序）：
//   - Wails 绑定类型（models.ts 的 namespace data）：TdxFinanceInfo / TdxXDXRItem / TdxCompanyInfoSection /
//     TdxCompanyInfoBundle / TdxMinuteTimeData / TdxMinuteTimeDataBundle / TdxUnusualDashboard / TdxUnusualEventPage；
//   - App 绑定方法签名引用的类型：TdxCallAuctionData / TdxTransactionData / TdxCompanyCategory / MACBelongBoardItem；
//   - data 留存代码引用的类型：TdxStockBasic（买卖点扫描 / MASS 预警 / 策略回测）、MACCapitalFlowData（工具处理函数）。

// MACBelongBoardItem 股票所属板块信息
// MACCapitalFlowData 通达信MAC资金流向数据（个股，单位：元）
// TdxStockBasic 通达信返回的股票基础信息（代码+名称+昨收+小数位+量单位）
// isAShareStock / boardOf 是 TdxStockBasic 的板块判定，调用方（买卖点扫描 / MASS 预警扫描 / 策略回测）
// 全部留在 data 包，故随 TdxStockBasic 一并留在 data（原样迁入自 tdx_kline_api.go）。

// isAShareStock 判断通达信标的是否为 A 股个股（代码前缀白名单）。
// 供买卖点扫描 / MASS 预警扫描 / 策略回测的标的池过滤：
// GetAllStockList 里场内基金（ETF/LOF）由 IsOnExchangeFund 放行，
// 这里按代码前缀统一剔除基金、债券（可转债/国债/公司债）、B 股等非个股标的。
type StockOrderFlowMinute struct {
	Time          string  `json:"time"`          // "HH:MM"
	BuyVol        int64   `json:"buyVol"`        // 该分钟主动买成交量
	SellVol       int64   `json:"sellVol"`       // 该分钟主动卖成交量
	Delta         int64   `json:"delta"`         // 分钟 Delta = 主动买量 − 主动卖量
	CumDelta      int64   `json:"cumDelta"`      // 截至该分钟的 Delta 累积值
	Amount        float64 `json:"amount"`        // 该分钟总成交额（元）
	TickCount     int     `json:"tickCount"`     // 该分钟成交笔数（供动态大单阈值统计）
	BigBuyCount   int     `json:"bigBuyCount"`   // 该分钟大单主动买笔数（单笔成交额≥当日大单阈值）
	BigSellCount  int     `json:"bigSellCount"`  // 该分钟大单主动卖笔数
	BigBuyAmount  float64 `json:"bigBuyAmount"`  // 该分钟大单主动买成交额（元）
	BigSellAmount float64 `json:"bigSellAmount"` // 该分钟大单主动卖成交额（元）
}

// StockOrderFlowResult 订单流聚合结果：分钟 Delta 序列 + 累积 Delta + 大单统计汇总。
type StockOrderFlowResult struct {
	Code          string                 `json:"code"`          // 股票代码（入参原样）
	Name          string                 `json:"name"`          // 股票名称（前端已知时自行展示，后端暂不填充）
	TradeDate     string                 `json:"tradeDate"`     // "YYYY-MM-DD"
	BuyTotal      int64                  `json:"buyTotal"`      // 主动买总成交量
	SellTotal     int64                  `json:"sellTotal"`     // 主动卖总成交量
	BigBuyTotal   int64                  `json:"bigBuyTotal"`   // 大单主动买总笔数
	BigSellTotal  int64                  `json:"bigSellTotal"`  // 大单主动卖总笔数
	BigBuyAmount  float64                `json:"bigBuyAmount"`  // 大单主动买总成交额（元）
	BigSellAmount float64                `json:"bigSellAmount"` // 大单主动卖总成交额（元）
	Minutes       []StockOrderFlowMinute `json:"minutes"`       // 分钟聚合序列（从早到晚）
}

// StockOrderFlowPriceLevel 单价位档成交分布（筹码分布数据源）。
type StockOrderFlowPriceLevel struct {
	Price     float64 `json:"price"`     // 成交价（元，A股 0.01 精度）
	BuyVol    int64   `json:"buyVol"`    // 该价位主动买成交量（股）
	SellVol   int64   `json:"sellVol"`   // 该价位主动卖成交量（股）
	Amount    float64 `json:"amount"`    // 该价位总成交额（元）
	TickCount int     `json:"tickCount"` // 该价位成交笔数
}

// StockOrderFlowPriceDistResult 单交易日价位档分布结果（按价格升序）。
type StockOrderFlowPriceDistResult struct {
	Code         string                    `json:"code"`         // 股票代码（入参原样）
	TradeDate    string                    `json:"tradeDate"`    // "YYYY-MM-DD"
	BuyTotalVol  int64                     `json:"buyTotalVol"`  // 主动买总成交量（股）
	SellTotalVol int64                     `json:"sellTotalVol"` // 主动卖总成交量（股）
	TotalAmount  float64                   `json:"totalAmount"`  // 总成交额（元）
	Levels       []StockOrderFlowPriceLevel `json:"levels"`      // 价位档序列（价格升序）
}

// TdxUnusualDashboard 实时看板/统计分析汇总结果。
// TdxUnusualEventPage 异动明细服务端分页结果。
// TdxUnusualStockProfile 单只股票的近 N 日异动画像（看板点击股票名后的弹窗数据）。
//
// 与看板整体口径保持一致：利好/利空/中性仍按 TdxUnusualTrend 的关键词判定，
// 保证「个股多空」与「大盘多空」可加总对齐，不出现两套算法各说各话。
// TdxUnusualStockType 个股异动类型分布项。
// TdxUnusualStockDay 个股逐日多空趋势项。