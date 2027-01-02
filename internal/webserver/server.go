package webserver

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"go-stock/internal/handlers"
	"go-stock/internal/middleware"
	"go-stock/internal/migrations"
)

// WebAssets 嵌入的前端静态资源（由 cmd/web/main.go 注入）
// 如果为 nil，则使用磁盘路径 StaticDir
var WebAssets *embed.FS

// StaticDir 静态资源磁盘路径（WebAssets 为空时使用）
var StaticDir = "frontend/dist"

type WebServer struct {
	router *gin.Engine
	port   string
}

func NewWebServer(port string) *WebServer {
	server := &WebServer{port: port}
	gin.SetMode(gin.ReleaseMode)
	server.initRouter()

	// 注册定时任务调度器回调到 handlers（避免 handlers ↔ webserver 循环导入）
	handlers.CronSchedulerHooks.AddCronTask = GetScheduler().AddCronTask
	handlers.CronSchedulerHooks.RemoveCronTask = GetScheduler().RemoveCronTask
	// 046：将 backend/data.EmitEvent 接入 SSE 事件总线（OKX 公共行情推送）
	handlers.SetupWebEventSink()

	return server
}

func (ws *WebServer) initRouter() {
	ws.router = gin.New()

	// 可信代理：默认不信任 X-Forwarded-For（ClientIP 取真实远端地址，避免伪造绕过限流）。
	// 部署在 Nginx / 反代之后时，用 GO_STOCK_TRUSTED_PROXIES 指定代理网段，例如 "10.0.0.0/8,172.16.0.0/12"。
	if raw := os.Getenv("GO_STOCK_TRUSTED_PROXIES"); raw != "" {
		parts := strings.Split(raw, ",")
		trusted := make([]string, 0, len(parts))
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				trusted = append(trusted, p)
			}
		}
		if err := ws.router.SetTrustedProxies(trusted); err != nil {
			log.Printf("Warning: invalid GO_STOCK_TRUSTED_PROXIES: %v", err)
		}
	} else {
		_ = ws.router.SetTrustedProxies(nil)
	}

	ws.router.Use(gin.Logger())
	ws.router.Use(gin.Recovery())

	// 生产环境通过 GO_STOCK_CORS_ORIGINS 配置可信前端源（逗号分隔），禁止使用通配符 + 凭据组合。
	// 白名单为空时跳过 CORS 中间件：默认同源部署（前端由本服务托管）无需 CORS，
	// 且 gin-contrib/cors 在 AllowAllOrigins=false 且 AllowOrigins 为空时会 panic 拒绝启动。
	if corsOrigins := parseCORSOrigins(os.Getenv("GO_STOCK_CORS_ORIGINS")); len(corsOrigins) > 0 {
		ws.router.Use(cors.New(cors.Config{
			AllowOrigins:     corsOrigins,
			AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
			AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", "User-Agent"},
			ExposeHeaders:    []string{"Content-Length"},
			AllowCredentials: true,
			MaxAge:           12 * time.Hour,
		}))
	}

	ws.router.Use(middleware.DatabaseMiddleware(db.Dao))

	ws.router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "time": time.Now()})
	})

	v1 := ws.router.Group("/api/v1")
	{
		// 公开路由：无需认证即可访问
		public := v1.Group("/public")
		{
			public.GET("/health", handlers.HealthCheck)
		}

		auth := v1.Group("/auth")
		{
			auth.POST("/register", middleware.LoginRateLimit(), handlers.Register)
			auth.POST("/login", middleware.LoginRateLimit(), handlers.Login)
			auth.POST("/logout", middleware.AuthRequired(), handlers.Logout)
		}

		// 受保护路由：所有业务接口都需要登录
		protected := v1.Group("/")
		protected.Use(middleware.AuthRequired())
		{
			protected.GET("/user/profile", handlers.GetUserProfile)
			protected.PUT("/user/profile", handlers.UpdateUserProfile)

			protected.GET("/stocks/basic", handlers.GetStockBasics)
			protected.GET("/stocks/realtime", handlers.GetStockRealTime)
			protected.GET("/stocks/price-info", handlers.GetStockPriceInfo)
			// 037 上游同步：股票代码→行业/概念映射（信号面板板块/概念过滤数据源）
			protected.GET("/stocks/board-info", handlers.GetStockBoardInfoListHandler)
			// 045 上游同步：K线订单流/筹码分布 + 关注股票信息（须在 /stocks/:code 通配前注册）
			protected.GET("/stocks/order-flow", handlers.GetStockOrderFlowHandler)
			protected.GET("/stocks/order-flow/price-dist", handlers.GetStockOrderFlowPriceDistHandler)
			// 046 上游同步：订单流盘后日报（只读；执行入口在 globalAdmin）
			protected.GET("/orderflow/daily/report", handlers.GenerateOrderFlowReportHandler)
			protected.GET("/orderflow/daily/data", handlers.GetOrderFlowDailyDataHandler)
			protected.GET("/orderflow/daily/dates", handlers.ListOrderFlowDailyDatesWithStatusHandler)
			protected.GET("/orderflow/daily/job-status", handlers.GetOrderFlowDailyJobStatusHandler)
			protected.GET("/stocks/follow-infos", handlers.GetFollowStockInfosHandler)
			protected.GET("/stocks/:code", handlers.GetStockByCode)
			protected.GET("/stocks/:code/kline", handlers.GetStockKLine)
			protected.GET("/stocks/:code/kline/page", handlers.GetStockKLinePage)
			protected.GET("/stocks/:code/minute", handlers.GetStockRealTimePrice)
			protected.GET("/stocks/search", handlers.SearchStocks)

			protected.POST("/ai/analyze", handlers.AITradeAnalyze)
			protected.POST("/ai/agent-chat", handlers.AgentChat)
			protected.POST("/ai/agent-resume", handlers.ResumeAgentChatHandler) // 043 T06：断点恢复（按 userID 分片）
			protected.GET("/ai/agent-runs", handlers.ListResumableAgentRunsHandler) // 044：列出可恢复运行（按 userID 分片）
			protected.POST("/ai/upload-image", handlers.UploadImageHandler)
			protected.GET("/ai/configs", handlers.GetAIConfigs)
			protected.PUT("/ai/configs", handlers.UpdateAiConfigs)
			protected.GET("/ai/responses", handlers.GetAIResponses)
			protected.DELETE("/ai/responses/:id", handlers.DeleteAIResponse)

			// AI推荐股票
			protected.GET("/ai/recommend-stocks", handlers.GetAIRecommendStocksList)
			protected.GET("/ai/recommend-stocks/today-stats", handlers.GetAIRecommendStocksTodayStatsHandler)
			protected.DELETE("/ai/recommend-stocks/:id", handlers.DeleteAIRecommendStock)
			protected.PUT("/ai/recommend-stocks/alert", handlers.UpdateAIRecommendStockAlert)

			// AI助手会话管理
			protected.GET("/ai/assistant/session", handlers.GetAiAssistantSessionHandler)
			protected.POST("/ai/assistant/session", handlers.SaveAiAssistantSessionHandler)
			protected.GET("/ai/assistant/sessions", handlers.ListAiAssistantSessionsHandler)
			protected.DELETE("/ai/assistant/session/:sessionId", handlers.DeleteAiAssistantSessionHandler)
			// 007 同步：会话重命名/置顶（e30b0e2）
			protected.PUT("/ai/assistant/session/rename", handlers.RenameAiAssistantSessionHandler)
			protected.PUT("/ai/assistant/session/pinned", handlers.SetAiAssistantSessionPinnedHandler)

			protected.GET("/prompts/templates", handlers.GetPromptTemplates)
			protected.POST("/prompts/templates", handlers.CreatePromptTemplate)
			protected.PUT("/prompts/templates/:id", handlers.UpdatePromptTemplate)
			protected.DELETE("/prompts/templates/:id", handlers.DeletePromptTemplate)

			// 提示词广场（本地缓存查询）
			protected.GET("/plaza/prompts", handlers.GetPlazaPrompts)
			protected.GET("/plaza/prompts/:extId", handlers.GetPlazaPromptDetail)
			protected.GET("/plaza/categories", handlers.GetPlazaCategories)
			protected.GET("/plaza/questions", handlers.GetPlazaQuestions)
			protected.GET("/plaza/questions/:extId", handlers.GetPlazaQuestionDetail)
			// 提示词广场同步为全局变更，已收口 globalAdmin（011 批次隔离加固）
			protected.GET("/plaza/sync/status", handlers.GetPlazaSyncStatus)
			// 服务端代理外部广场 API（解决 Web 模式混合内容与 CORS 问题）
			protected.POST("/plaza/proxy", handlers.PlazaProxy)
			// 建立当前用户的广场服务端会话（Token/凭据不出后端，011 批次）
			protected.POST("/plaza/session", handlers.PlazaSessionHandler)
			// 技能广场本地缓存（定时同步进库 + 前端直查，011 批次；refresh 已收口 globalAdmin）
			protected.GET("/plaza/skills", handlers.GetPlazaSkills)
			protected.GET("/plaza/skills/categories", handlers.GetPlazaSkillCategories)
			protected.GET("/plaza/skills/:extId", handlers.GetPlazaSkillDetail)

			protected.GET("/trades", handlers.GetTradeRecords)
			protected.POST("/trades", handlers.CreateTradeRecord)
			protected.PUT("/trades/:id", handlers.UpdateTradeRecord)
			protected.DELETE("/trades/:id", handlers.DeleteTradeRecord)
			protected.POST("/trades/import", handlers.ImportTradingRecordsHandler)
			protected.GET("/trades/template", handlers.ExportTradingRecordTemplateHandler)
			protected.POST("/export/table-xlsx", handlers.ExportTableXLSXHandler)

			// 004 批1：交易时段查询（信号监控引擎 anyMarketOpen 的 Web 数据源）
			protected.GET("/market/trading-time", handlers.GetMarketTradingTimeHandler)

			// 004 批2：信号流水持久化（用户隔离；VIP2 门槛与上游同语义留在客户端）
			protected.POST("/signals/records", handlers.SaveSignalRecordsHandler)
			protected.GET("/signals/records", handlers.GetSignalRecordPageHandler)
			protected.DELETE("/signals/records", handlers.ClearSignalRecordsHandler)
			protected.GET("/signals/stats", handlers.GetSignalStatsHandler)

			// 007 同步：信号自动交易流水 + 扫描间隔热更新（f455797 / 54e0910 / 6c57d67）
			protected.GET("/signals/trades", handlers.GetSignalTradePageHandler)
			protected.GET("/signals/scan-interval", handlers.GetSignalScanIntervalHandler)

			// 011 批次隔离加固：全局性变更仅管理员（节拍影响全站、扫描器为全局单例、
			// 通知走服务端 webhook、合约代理为全局出网配置、广场同步为全局数据源）
			globalAdmin := protected.Group("")
			globalAdmin.Use(middleware.AdminRequired())
			{
				globalAdmin.PUT("/signals/scan-interval", handlers.SetSignalScanIntervalHandler)
				globalAdmin.POST("/signals/market-scan/start", handlers.StartMarketSignalScanHandler)
				globalAdmin.POST("/signals/market-scan/stop", handlers.StopMarketSignalScanHandler)
				// 017 批次：MASS 全市场预警扫描 / 策略回测（进程内全局单例，写操作仅管理员）
				globalAdmin.POST("/signals/mass/zone-scan/start", handlers.StartMassZoneScanHandler)
				globalAdmin.POST("/signals/mass/zone-scan/stop", handlers.StopMassZoneScanHandler)
				globalAdmin.POST("/signals/mass/backtest/start", handlers.StartMassBacktestHandler)
				globalAdmin.POST("/signals/mass/backtest/stop", handlers.StopMassBacktestHandler)
				// 048 上游同步：WaveTrend 极值全市场扫描（同为进程内全局单例，写操作仅管理员）
				globalAdmin.POST("/signals/wave-trend/scan/start", handlers.StartWaveTrendScanHandler)
				globalAdmin.POST("/signals/wave-trend/scan/stop", handlers.StopWaveTrendScanHandler)
				globalAdmin.POST("/signals/notify", handlers.NotifySignalHandler)
				globalAdmin.POST("/contracts/proxy", handlers.SetContractProxyHandler)
				globalAdmin.POST("/plaza/sync", handlers.SyncPlazaData)
				globalAdmin.POST("/plaza/sync/cron-task", handlers.CreatePlazaSyncCronTask)
				globalAdmin.POST("/plaza/skills/refresh", handlers.RefreshPlazaSkills)
				// 014 批次 T09（AC-6）：清空信号交易流水是全站级操作
				// （signal_trade_record 无 user_id 维度，模型层也无法按用户过滤），
				// 普通用户调用会连坐清空全站流水，故必须管理员专属。
				globalAdmin.DELETE("/signals/trades", handlers.ClearSignalTradeRecordsHandler)
				// 046：订单流盘后任务为全站级采集/落库操作，仅管理员可触发
				globalAdmin.POST("/orderflow/daily/run", handlers.RunOrderFlowDailyJobForDateHandler)
			}

			// 010 同步：全市场信号扫描（进度/命中经 SSE 推送）+ 批量实时行情
			protected.GET("/signals/market-scan/status", handlers.GetMarketSignalScanStatusHandler)
			// 017 批次：MASS 扫描/回测进度快照（只读，protected）
			protected.GET("/signals/mass/zone-scan/status", handlers.GetMassZoneScanStatusHandler)
			protected.GET("/signals/mass/backtest/status", handlers.GetMassBacktestStatusHandler)
			protected.GET("/signals/wave-trend/scan/status", handlers.GetWaveTrendScanStatusHandler)
			// 016 方案 C：命中结果进程内回放（切换页签/刷新后重建列表），只读故放 protected
			protected.GET("/signals/market-scan/hits", handlers.GetMarketSignalScanHitsHandler)
			protected.GET("/stocks/realtime-quotes", handlers.GetStocksRealtimeQuotesHandler)

			// 018 批次：历史欠账端点三层接线（设计 .devflow/018-legacy-api-wiring-2026-11-13/00-design.md）
			// 统一挂 protected：读公共行情需登录（避免未认证打外网），写操作在 handler 内按 getUserID(c) 归属。
			// A 类 · 公共行情数据（不按 userID 过滤）
			protected.GET("/market/industry-plates", handlers.GetAllIndustryPlatesHandler)
			protected.GET("/market/industry-detail", handlers.GetIndustryDetailHandler)
			protected.GET("/market/industry-kline", handlers.GetIndustryKLineHandler)
			protected.GET("/market/industry-real-head", handlers.GetIndustryRealHeadHandler)
			protected.GET("/market/lhb-seat-detail", handlers.GetLhbSeatDetailHandler)
			protected.GET("/market/futures-member-rank", handlers.GetFuturesMemberRankHandler)
			protected.GET("/news/policy/key-dept", handlers.GetKeyDeptPolicyNewsHandler)
			protected.GET("/contracts/binance/long-short-ratio", handlers.GetBinanceLongShortRatioHandler)
			protected.GET("/contracts/binance/open-interest-hist", handlers.GetBinanceOpenInterestHistHandler)
			// 041 上游同步：TDX 异动统计看板（公开市场数据）+ 股东数据
			protected.GET("/tdx/unusual/dashboard", handlers.GetTdxUnusualDashboardHandler)
			protected.GET("/tdx/unusual/type-leaders", handlers.GetTdxUnusualTypeLeadersHandler)
			protected.GET("/tdx/unusual/type-options", handlers.GetTdxUnusualTypeOptionsHandler)
			protected.GET("/tdx/unusual/events", handlers.GetTdxUnusualEventListHandler)
			// 044 上游同步：单股异动画像（看板点击股票名弹窗）
			protected.GET("/tdx/unusual/stock-profile", handlers.GetTdxUnusualStockProfileHandler)
			protected.GET("/stocks/holder-num", handlers.GetStockHolderNumDataHandler)
			// 041：长期记忆保留策略（全局配置）
			protected.GET("/settings/long-term-memory-retention", handlers.GetLtmRetentionHandler)
			protected.POST("/settings/long-term-memory-retention", handlers.SetLtmRetentionHandler)
			protected.GET("/tdx/history-minute", handlers.GetHistoryTdxMinuteTimeDataHandler)
			protected.GET("/tdx/history-transactions", handlers.GetHistoryTdxTransactionDataHandler)
			protected.GET("/tdx/symbol-boards", handlers.GetTdxSymbolBelongBoardHandler)
			protected.GET("/tdx/transactions-page", handlers.GetTdxTransactionDataHandler)
			protected.POST("/tdx/refresh-all-transactions", handlers.RefreshAllTdxTransactionDataHandler)
			protected.POST("/tdx/refresh-history-transactions", handlers.RefreshHistoryTdxTransactionDataHandler)
			// B 类 · 用户私有数据（handler 内一律 getUserID(c)，禁止固定传 0）
			protected.GET("/agent/latest-daily-review", handlers.GetLatestDailyReviewHandler)
			protected.GET("/agent/latest-morning-strategy", handlers.GetLatestMorningStrategyHandler)
			protected.GET("/agent/user-profile-snapshot", handlers.GetUserProfileSnapshotHandler)
			protected.POST("/stocks/trading-price", handlers.SetTradingPriceHandler)
			// 021：个股 AI 分析定时（落成 stock_analysis 定时任务 + 调度器同步）
			protected.POST("/stocks/ai-cron", handlers.SetStockAICronHandler)
			protected.POST("/prompts/legacy-add", handlers.AddPromptLegacyHandler)
			protected.POST("/prompts/legacy-del", handlers.DelPromptLegacyHandler)
			// 044 上游同步：模板归因幂等回填（模板列表页「归因回填」按钮）
			protected.POST("/prompts/templates/backfill-attribution", handlers.BackfillTemplateAttributionHandler)
			// C 类 · 现有能力复用 / 确定性移植
			protected.GET("/market/concept-fund-flow/series", handlers.GetConceptFundFlowSeriesHandler)
			protected.GET("/market/concept-fund-flow/top-series", handlers.GetConceptFundFlowTopSeriesHandler)
			protected.GET("/stocks/common-kline", handlers.GetStockCommonKLineHandler)
			protected.GET("/market/latest-trading-day", handlers.GetLatestTradingDayHandler)
			protected.GET("/market/is-trading-day", handlers.IsTradingDayHandler)
			protected.GET("/market/us-stock-ranking", handlers.GetUSStockRankingHandler)

			// 004 批3：SSE 事件总线（signalMonitorTick 节拍的 Web 载体）
			protected.GET("/events/stream", handlers.EventsStreamHandler)

			// 005 批5a：合约行情（币安 USDT-M 永续 / Bitget 美股永续）
			// 桌面端走 app.go 的 Wails 绑定，Web 端在 wails-bridge.js 补 HTTP 回退映射；
			// 代理设置为全局出网配置，POST 已收口 globalAdmin（011 批次隔离加固）
			protected.GET("/contracts/proxy", handlers.GetContractProxyHandler)
			protected.GET("/contracts/binance/symbols", handlers.GetBinanceFuturesSymbolsHandler)
			protected.GET("/contracts/binance/ticker", handlers.GetBinanceFuturesTickerHandler)
			protected.GET("/contracts/binance/premium", handlers.GetBinanceFuturesPremiumHandler)
			protected.GET("/contracts/binance/derivatives", handlers.GetBinanceFuturesDerivativesHandler)
			protected.GET("/contracts/binance/funding-rate", handlers.GetBinanceFundingRateHistoryHandler)
			protected.GET("/contracts/bitget/symbols", handlers.GetBitgetFuturesSymbolsHandler)
			protected.GET("/contracts/bitget/ticker", handlers.GetBitgetFuturesTickerHandler)
			protected.GET("/contracts/bitget/derivatives", handlers.GetBitgetFuturesDerivativesHandler)
			protected.GET("/contracts/okx/derivatives", handlers.GetOKXDerivativesHandler)
			protected.GET("/contracts/bitget/funding-rate", handlers.GetBitgetFundingRateHistoryHandler)

			// 044 上游同步：币安合约交易面板（读行情/持仓/委托对全员开放，
			// 写操作用服务端全局凭据仅管理员可执行——同 OKX 011 隔离加固口径）
			protected.GET("/binance/trading-overview", handlers.GetBinanceTradingOverviewHandler)
			protected.GET("/binance/candles", handlers.GetBinanceCandleListHandler)
			protected.GET("/binance/leverage-map", handlers.GetBinanceLeverageMapHandler)
			protected.GET("/binance/wallet", handlers.GetBinanceWalletHandler)
			protected.GET("/binance/account-config", handlers.GetBinanceAccountConfigHandler)
			protected.GET("/binance/positions", handlers.GetBinancePositionListHandler)
			protected.GET("/binance/orders/open", handlers.GetBinanceOpenOrdersHandler)
			protected.GET("/binance/orders/history", handlers.GetBinanceHistoryOrdersHandler)
			protected.GET("/binance/fills", handlers.GetBinanceFillsHistoryHandler)
			binanceAdmin := protected.Group("")
			binanceAdmin.Use(middleware.AdminRequired())
			{
				binanceAdmin.POST("/binance/orders", handlers.SubmitBinanceOrderHandler)
				binanceAdmin.DELETE("/binance/orders", handlers.RevokeBinanceOrderHandler)
				binanceAdmin.POST("/binance/positions/close", handlers.CloseBinancePositionHandler)
				binanceAdmin.PUT("/binance/leverage", handlers.SetBinanceLeverageHandler)
			}

			// 007 同步：OKX（欧易）交易 + 交易所快讯（桌面端走 app_okx.go Wails 绑定）
			protected.GET("/okx/trading-overview", handlers.GetOKXTradingOverviewHandler)
			protected.GET("/okx/account-config", handlers.GetOKXAccountConfigHandler)
			protected.GET("/exchange/announcements", handlers.GetExchangeAnnouncementsHandler)

			// 011 批次隔离加固：OKX 交易写操作使用服务端全局凭据，仅管理员可执行
			//（读行情/持仓对全员开放——持仓本身即公开市场数据的一部分）
			okxAdmin := protected.Group("")
			okxAdmin.Use(middleware.AdminRequired())
			{
				okxAdmin.PUT("/okx/leverage", handlers.SetOKXLeverageHandler)
				okxAdmin.POST("/okx/orders", handlers.SubmitOKXOrderHandler)
				okxAdmin.DELETE("/okx/orders", handlers.RevokeOKXOrderHandler)
				okxAdmin.POST("/okx/positions/close", handlers.CloseOKXPositionHandler)
			}
			protected.GET("/okx/candles", handlers.GetOKXCandleListHandler)
			protected.GET("/okx/tickers", handlers.GetOKXTickersHandler)
			protected.GET("/okx/instruments", handlers.GetOkxInstrumentsHandler)
			protected.GET("/okx/ticker", handlers.GetOKXTickerHandler)
			protected.GET("/okx/rankings", handlers.GetOKXRankingsHandler)
			protected.POST("/okx/ws/subscribe", handlers.SubscribeOKXMarketHandler)
			protected.POST("/okx/ws/unsubscribe", handlers.UnsubscribeOKXMarketHandler)
			protected.GET("/okx/wallet", handlers.GetOKXWalletHandler)
			protected.GET("/okx/positions", handlers.GetOKXPositionListHandler)
			protected.GET("/okx/positions/tpsl", handlers.GetOKXPositionTPSLHandler)
			protected.GET("/okx/orders/open", handlers.GetOKXOpenOrdersHandler)
			protected.GET("/okx/orders/history", handlers.GetOKXHistoryOrdersHandler)
			protected.GET("/okx/fills", handlers.GetOKXFillsHistoryHandler)
			// OKX 交易写操作已收口 okxAdmin（011 批次隔离加固）

			protected.GET("/settings", handlers.GetUserSettings)
			protected.POST("/settings", handlers.SetUserSetting)
			protected.PUT("/settings/:key", handlers.UpdateUserSetting)
			protected.DELETE("/settings/:key", handlers.DeleteUserSetting)

			// 应用配置（对应 Wails 的 GetConfig / UpdateConfig）
			protected.GET("/config", handlers.GetAppConfig)
			protected.POST("/config", handlers.UpdateAppConfig)
			// 021：配置导出（Web 分支强制脱敏，绝不返回明文密钥）
			protected.GET("/config/export", handlers.ExportConfigHandler)

			protected.POST("/stocks/follow", handlers.FollowStock)
			protected.DELETE("/stocks/unfollow", handlers.UnfollowStock)
			protected.GET("/stocks/follow/list", handlers.GetFollowList)
			protected.POST("/stocks/cost", handlers.SetCostPriceAndVolume)
			protected.POST("/stocks/alarm", handlers.SetAlarmChangePercent)
			protected.POST("/stocks/sort", handlers.SetStockSort)

			protected.GET("/groups", handlers.GetGroupList)
			protected.GET("/groups/all-stocks", handlers.GetAllGroupStocks)
			protected.POST("/groups", handlers.AddGroup)
			protected.PUT("/groups/:id", handlers.UpdateGroup)
			protected.DELETE("/groups/:id", handlers.RemoveGroup)
			protected.PUT("/groups/:id/sort", handlers.UpdateGroupSort)
			protected.GET("/groups/:id/stocks", handlers.GetGroupStockList)
			protected.POST("/groups/initialize-sort", handlers.InitializeGroupSortHandler)
			protected.POST("/groups/:id/stocks", handlers.AddStockGroup)
			protected.DELETE("/groups/:id/stocks", handlers.RemoveStockGroup)

			protected.GET("/funds", handlers.GetFundList)
			protected.GET("/funds/ranking", handlers.GetFundRanking)
			protected.POST("/funds/follow", handlers.FollowFund)
			protected.DELETE("/funds/unfollow", handlers.UnFollowFund)
			protected.GET("/funds/follow/list", handlers.GetFollowedFund)
			protected.GET("/funds/follow/paged", handlers.GetFollowedFundPaged)
			protected.GET("/funds/search", handlers.SearchFundCodesWeb)
			protected.GET("/funds/:code/kline", handlers.GetFundKLineWeb)
			protected.GET("/funds/:code/history", handlers.GetFundHistoryNetValueWeb)
			protected.GET("/funds/:code/holdings", handlers.GetFundTop10HoldingsWeb)

			// 新闻/电报
			protected.GET("/telegraph", handlers.GetTelegraphList)
			protected.GET("/telegraph/refresh", handlers.RefreshTelegraphList)

			// 市场数据
			protected.GET("/market/global-indexes", handlers.GlobalStockIndexes)
			protected.GET("/market/industry-rank", handlers.GetIndustryRank)
			protected.GET("/market/industry-money-rank", handlers.GetIndustryMoneyRankSina)
			protected.GET("/market/money-rank", handlers.GetMoneyRankSina)
			protected.GET("/market/stocks/:code/money-trend", handlers.GetStockMoneyTrendByDay)
			protected.GET("/market/long-tiger", handlers.GetLongTigerRank)
			protected.GET("/market/hot-stock", handlers.GetHotStock)
			protected.GET("/market/hot-event", handlers.GetHotEvent)
			protected.GET("/market/hot-topic", handlers.GetHotTopic)
			protected.GET("/market/uplimit-hot", handlers.GetUplimitHot)
			protected.GET("/market/change-rank", handlers.GetChangeRank)
			protected.GET("/market/bk-constituents", handlers.GetBKConstituentStocks)
			protected.GET("/market/lhb-daily-summary", handlers.GetLhbDailySummary)

			// 037 上游同步：彭博 Markets RSS 市场新闻（公开只读）
			protected.GET("/news/bloomberg", handlers.GetBloombergMarketNewsHandler)

			// 政策新闻（部委政策模块）。列表/部门为全局共享只读数据；重点部门为全局配置，写需管理员。
			protected.GET("/news/policy", handlers.GetPolicyNews)
			protected.GET("/news/policy/stored", handlers.GetStoredPolicyNews)
			protected.GET("/news/policy/all", handlers.GetAllDeptPolicyNews)
			protected.GET("/news/policy/departments", handlers.GetGovDepartments)
			protected.GET("/news/policy/key-departments", handlers.GetKeyDepartments)
			policyAdmin := protected.Group("/news/policy")
			policyAdmin.Use(middleware.AdminRequired())
			policyAdmin.POST("/key-departments", handlers.SaveKeyDepartments)

			// 游资席位名录（全局共享配置：读开放、写/重置/远程刷新需管理员，远程刷新带 SSRF 防护）
			protected.GET("/settings/hot-money-seats", handlers.GetHotMoneySeats)
			hotMoneyAdmin := protected.Group("/settings/hot-money-seats")
			hotMoneyAdmin.Use(middleware.AdminRequired())
			hotMoneyAdmin.POST("", handlers.SaveHotMoneySeats)
			hotMoneyAdmin.POST("/reset", handlers.ResetHotMoneySeats)
			hotMoneyAdmin.POST("/refresh", handlers.RefreshHotMoneySeats)

			// 复盘/晨报（全局共享 AI 生成内容：读开放；生成消耗 AI 额度、删除不可逆 → 需管理员）
			protected.GET("/agent/daily-review", handlers.GetDailyReviewByDateHandler)
			protected.GET("/agent/daily-reviews", handlers.GetDailyReviewListHandler)
			protected.GET("/agent/morning-strategy", handlers.GetMorningStrategyByDateHandler)
			protected.GET("/agent/morning-strategies", handlers.GetMorningStrategyListHandler)
			reviewAdmin := protected.Group("/agent")
			reviewAdmin.Use(middleware.AdminRequired())
			reviewAdmin.POST("/daily-review/generate", handlers.GenerateDailyReviewHandler)
			reviewAdmin.POST("/daily-review/delete", handlers.DeleteDailyReviewHandler)
			reviewAdmin.POST("/morning-strategy/generate", handlers.GenerateMorningStrategyHandler)
			reviewAdmin.POST("/morning-strategy/delete", handlers.DeleteMorningStrategyHandler)

			// 研报/公告
			protected.GET("/research/stock-report", handlers.GetStockResearchReport)
			protected.GET("/research/stock-notice", handlers.GetStockNotice)
			protected.GET("/research/industry-report", handlers.GetIndustryResearchReport)

			// 日历
			protected.GET("/calendar/invest", handlers.GetInvestCalendar)
			protected.GET("/calendar/cls", handlers.GetClsCalendar)

			// 交易统计
			protected.GET("/trades/statistics", handlers.GetTradingRecordStatistics)

			// 股票信息
			protected.GET("/stocks/all-info/list", handlers.GetAllStockInfoList)
			protected.GET("/stocks/all-info/:id", handlers.GetAllStockInfoByIdHandler)
			protected.GET("/stocks/trading-record/:id", handlers.GetTradingRecordByIdHandler)
			protected.GET("/stocks/all", handlers.GetAllStocks)
			protected.GET("/stocks/markets", handlers.GetAllMarkets)
			protected.GET("/stocks/industries", handlers.GetAllIndustries)
			protected.GET("/stocks/concepts", handlers.GetAllConcepts)

			// 概念标签（独立于分组）。全局共享数据：读操作对用户开放，写操作需管理员，防止任意用户篡改他人概念。
			protected.GET("/concepts", handlers.GetConceptList)
			protected.GET("/concepts/stocks/all", handlers.GetAllStockConcepts)
			protected.GET("/concepts/stocks/by-code", handlers.GetStockConceptsByStockCode)
			conceptAdmin := protected.Group("/concepts")
			conceptAdmin.Use(middleware.AdminRequired())
			{
				conceptAdmin.POST("", handlers.AddConcept)
				conceptAdmin.PUT("/:id", handlers.UpdateConcept)
				conceptAdmin.DELETE("/:id", handlers.RemoveConcept)
				conceptAdmin.POST("/stocks", handlers.AddStockConcept)
				conceptAdmin.DELETE("/stocks", handlers.RemoveStockConcept)
			}

			// 每日操作计划
			protected.GET("/daily-operation-plans", handlers.GetDailyOperationPlanList)
			protected.GET("/daily-operation-plans/:id", handlers.GetDailyOperationPlanByID)
			protected.POST("/daily-operation-plans", handlers.SaveDailyOperationPlan)
			protected.DELETE("/daily-operation-plans/:id", handlers.DeleteDailyOperationPlan)
			protected.PUT("/daily-operation-plans/:id/status", handlers.UpdateDailyOperationPlanStatus)
			protected.PUT("/daily-operation-plans/:id/alert", handlers.UpdateDailyOperationPlanAlert)

			// TDX 分时/成交数据
			protected.GET("/tdx/minute", handlers.GetTdxMinuteTimeData)
			protected.GET("/tdx/transactions", handlers.GetAllTdxTransactionData)

			// 技能管理（全局共享配置，写操作需管理员）
			protected.GET("/skills", handlers.GetSkillList)
			protected.GET("/skills/all", handlers.GetAllSkills)
			protected.GET("/skills/filesystem", handlers.ListFilesystemSkillsHandler)
			protected.GET("/skills/filesystem/:dirName/files", handlers.ListSkillFilesHandler)
			protected.GET("/skills/filesystem/:dirName/file", handlers.ReadSkillFileHandler)
			protected.GET("/skills/export", handlers.ExportAllSkills)
			protected.GET("/skills/:id", handlers.GetSkillByID)
			protected.GET("/skills/:id/export", handlers.ExportSkillByID)
			skillAdmin := protected.Group("/skills")
			skillAdmin.Use(middleware.AdminRequired())
			{
				skillAdmin.POST("", handlers.CreateSkill)
				skillAdmin.POST("/import", handlers.ImportSkills)
				skillAdmin.PUT("/:id", handlers.UpdateSkill)
				skillAdmin.DELETE("/:id", handlers.DeleteSkill)
				skillAdmin.POST("/:id/enable", handlers.EnableSkill)

				// 011 批次：文件系统技能管理（对齐桌面 ImportSkillFromBase64/PackSkillToBase64/启停/删除/描述）
				skillAdmin.POST("/filesystem/import", handlers.FsSkillImportHandler)
				skillAdmin.GET("/filesystem/:dirName/pack", handlers.FsSkillPackHandler)
				skillAdmin.POST("/filesystem/:dirName/enable", handlers.FsSkillEnableHandler)
				skillAdmin.POST("/filesystem/:dirName/disable", handlers.FsSkillDisableHandler)
				skillAdmin.DELETE("/filesystem/:dirName", handlers.FsSkillDeleteHandler)
				skillAdmin.PUT("/filesystem/:dirName/description", handlers.FsSkillUpdateDescriptionHandler)
				skillAdmin.PUT("/filesystem/:dirName/file", handlers.WriteSkillFileHandler)
				skillAdmin.DELETE("/filesystem/:dirName/file", handlers.DeleteSkillFileHandler)
			}

			// MCP 服务器管理（全局共享配置，写操作需管理员）
			//
			// 014 批次 T09（AC-7）：读侧不整条挂 AdminRequired——skill-manager.vue 的
			// 「技能绑定 MCP 服务器」下拉需要 name/id，若挂 403 会直接打断普通用户的
			// 技能配置。改为在 handler 层对非管理员脱敏凭据字段（headers/command/args/
			// authConfig/url），见 internal/handlers/mcp_redact.go。
			protected.GET("/mcp/servers", handlers.GetMCPServerList)
			protected.GET("/mcp/servers/:id", handlers.GetMCPServerByID)
			mcpAdmin := protected.Group("/mcp")
			mcpAdmin.Use(middleware.AdminRequired())
			{
				// 工具清单只含工具名/描述/参数 schema，不含凭据；仅 MCP 管理页使用
				mcpAdmin.GET("/servers/:id/tools", handlers.GetMCPToolsByServerID)
				mcpAdmin.GET("/tools", handlers.GetAllMCPTools)
				mcpAdmin.POST("/servers", handlers.CreateMCPServer)
				mcpAdmin.PUT("/servers/:id", handlers.UpdateMCPServer)
				mcpAdmin.DELETE("/servers/:id", handlers.DeleteMCPServer)
				mcpAdmin.POST("/servers/:id/enable", handlers.EnableMCPServer)
				mcpAdmin.POST("/servers/:id/test", handlers.TestMCPServer)
				mcpAdmin.POST("/servers/:id/oauth", handlers.StartMCPOAuthHandler)
			}

			// 定时任务
			protected.GET("/cron-task/types", handlers.GetCronTaskTypes)
			protected.POST("/cron-task", handlers.CreateCronTask)
			protected.GET("/cron-task", handlers.GetCronTaskList)
			protected.GET("/cron-task/:id", handlers.GetCronTaskByID)
			protected.GET("/cron-task/search", handlers.SearchCronTasks)
			protected.GET("/cron-task/validate", handlers.ValidateCronExpr)
			protected.GET("/cron-task/calculate-next-runs", handlers.CalculateNextRunTimes)
			protected.GET("/cron-task/calculate-next-run", handlers.CalculateNextRunTime)
			protected.POST("/cron-task/:id/execute", handlers.ExecuteCronTaskNow)
			protected.PUT("/cron-task/:id", handlers.UpdateCronTask)
			protected.DELETE("/cron-task/:id", handlers.DeleteCronTask)
			protected.POST("/cron-task/:id/enable", handlers.EnableCronTask)

			// 自定义选股策略（公共策略池：读取全员可见，写入仅管理员）
			//
			// 014 批次 T09（AC-10）：写操作原先挂在 protected，普通用户可创建/删除
			// 管理员的策略。此处用**无前缀**的 admin 分组（与 globalAdmin 同形）而不是
			// 复用 /admin 分组，因为复用会把路径改成 /admin/custom-strategies，
			// 与前端 wails-bridge.js 里已固定的 /custom-strategies 契约冲突。
			protected.GET("/custom-strategies", handlers.GetCustomStrategies)
			protected.GET("/custom-strategies/list", handlers.GetCustomStrategyList)
			strategyAdmin := protected.Group("")
			strategyAdmin.Use(middleware.AdminRequired())
			{
				strategyAdmin.POST("/custom-strategies", handlers.SaveCustomStrategy)
				strategyAdmin.DELETE("/custom-strategies/:id", handlers.DeleteCustomStrategy)
			}

			// 分享
			protected.POST("/share/text", handlers.ShareText)
			protected.POST("/share/analysis", handlers.ShareAnalysis)

			// 钉钉
			protected.POST("/dingding/message", handlers.SendDingDingMessage)
			protected.POST("/dingding/test", handlers.TestDingDingNoticeHandler)

			// 飞书消息推送（用户隔离，与桌面端 SendFeishuMessageByType 对齐）
			protected.POST("/feishu/message", handlers.SendFeishuMessage)
			protected.POST("/feishu/test", handlers.TestFeishuNoticeHandler)

			// 赞助
			protected.GET("/sponsor/info", handlers.GetSponsorInfo)
			protected.POST("/sponsor/check", handlers.CheckSponsorCode)

			// 指标选股
			protected.GET("/market/hot-strategy", handlers.GetHotStrategy)
			protected.GET("/stocks/indicator-search", handlers.IndicatorSearchStock)

			// 其他
			protected.GET("/market/em-dict/:code", handlers.GetEMDictCode)
			protected.GET("/market/sentiment", handlers.AnalyzeSentiment)
			protected.GET("/market/hot-words", handlers.GetHotWords)
			protected.GET("/ai/models", handlers.FetchAiModels)
			protected.GET("/ai/model-info", handlers.FetchAiModelInfo)
			protected.POST("/ai/test", handlers.TestAiAPI)
			protected.GET("/trades/check-frequent", handlers.CheckFrequentTrading)

			// 市场统计
			protected.POST("/market/statistic/fetch", handlers.FetchAndSaveMarketStatistic)
			protected.GET("/market/statistic/today", handlers.GetTodayMarketStatistic)
			protected.GET("/market/statistic/recent", handlers.GetRecentDaysMarketStatistic)
			protected.GET("/market/statistic/by-date", handlers.GetMarketStatisticByDate)

			// 市场快讯「市场概览」区块（上游 app.go:4636-4690 的 Web 等价端点）
			protected.GET("/market/index-quotes", handlers.GetIndexQuotes)
			protected.GET("/market/index-tline", handlers.GetIndexTline)
			protected.GET("/market/sector-anchors", handlers.GetSectorAnchors)
			protected.GET("/market/emotion", handlers.GetMarketEmotion)
			protected.GET("/market/global-index-trend", handlers.GetGlobalIndexTrend)
			protected.GET("/market/korea-day-kline", handlers.GetKoreaDayKLine)
			protected.GET("/market/rzrq-trend", handlers.RzrqTrend)

			// 板块资金流向
			protected.POST("/market/bk-fund-flow/fetch", handlers.FetchAndSaveBKFundFlow)
			protected.GET("/market/bk-fund-flow/top", handlers.GetBKFundFlowTopListByDate)
			protected.GET("/market/bk-fund-flow/top-latest", handlers.GetBKFundFlowTopList)
			protected.GET("/market/bk-fund-flow/list", handlers.GetBKFundFlowListByDate)
			protected.GET("/market/bk-fund-flow/history", handlers.GetBKFundFlowList)
			protected.GET("/market/bk-fund-flow/codes", handlers.GetAllBKCodes)

			// 概念资金流向
			protected.GET("/market/concept-fund-flow/codes", handlers.GetAllConceptCodes)
			protected.GET("/market/concept-fund-flow/list", handlers.GetConceptFundFlowListByDate)
			protected.GET("/market/concept-fund-flow/top", handlers.GetConceptFundFlowTopListByDate)
			protected.POST("/market/concept-fund-flow/fetch", handlers.FetchAndSaveConceptFundFlow)

			// 概念板块详情/K线/成分股/实时行情
			protected.GET("/market/concept-detail", handlers.GetConceptDetail)
			protected.GET("/market/concept-kline", handlers.GetConceptKLine)
			protected.GET("/market/concept-realhead", handlers.GetConceptRealHead)
			protected.GET("/market/concept-stocks", handlers.GetConceptStocks)
			protected.GET("/market/concept-plates", handlers.GetAllConceptPlates)
			protected.GET("/market/concept-code-by-name", handlers.FindConceptCodeByName)

			// 每日炒作题材
			protected.GET("/market/concept-events", handlers.GetConceptEventList)

			// 融资融券排名
			protected.GET("/market/rzrq-rank", handlers.GetRzrqRank)

			// 股指期货持仓
			protected.GET("/market/futures-position", handlers.GetFuturesPositionTrend)

			// 知识库（028 批次：真实实现 + 按用户隔离；系统内置共享 KB 只读）
			protected.GET("/knowledge-base/list", handlers.ListKnowledgeBaseList)
			protected.POST("/knowledge-base/create", handlers.CreateKnowledgeBaseHandler)
			protected.POST("/knowledge-base/delete", handlers.DeleteKnowledgeBaseHandler)
			protected.GET("/knowledge-base/info", handlers.GetKnowledgeBaseInfoHandler)
			protected.POST("/knowledge-base/add-doc", handlers.AddKBDocumentHandler)
			protected.POST("/knowledge-base/import-files", handlers.ImportKBFilesHandler)
			protected.POST("/knowledge-base/search", handlers.SearchKnowledgeBaseHandler)
			protected.GET("/knowledge-base/documents", handlers.ListKBDocumentsHandler)
			protected.POST("/knowledge-base/delete-doc", handlers.DeleteKBDocumentHandler)
			protected.GET("/knowledge-base/vectorizing-status", handlers.GetKBVectorizingStatusHandler)
			protected.GET("/knowledge-base/vectorizing-statuses", handlers.GetAllKBVectorizingStatusesHandler)
			protected.POST("/knowledge-base/search-all", handlers.SearchAllKnowledgeHandler)
			protected.GET("/knowledge-base/documents-paged", handlers.ListKBDocumentsPagedHandler)
			// 知识图谱（028 批次：013 遗留的 4 项端点接线）
			protected.GET("/knowledge-base/graph", handlers.GetKBGraphHandler)
			protected.POST("/knowledge-base/graph/build", handlers.BuildKBGraphHandler)
			protected.GET("/knowledge-base/graph/status", handlers.GetKBGraphBuildStatusHandler)
			protected.POST("/knowledge-base/graph/delete", handlers.DeleteKBGraphHandler)
			protected.GET("/knowledge-base/long-term-memory-info", handlers.GetLongTermMemoryInfoHandler)
			protected.POST("/knowledge-base/search-long-term-memory", handlers.SearchLongTermMemoryHandler)
			protected.POST("/knowledge-base/chat-qa", handlers.ChatWithAgentKBQAHandler)
			protected.GET("/settings/long-term-memory-ai-config-id", handlers.GetLongTermMemoryAiConfigIdHandler)
			protected.POST("/settings/long-term-memory-ai-config-id", handlers.SetLongTermMemoryAiConfigIdHandler)

			// 用户画像
			protected.GET("/user-profile", handlers.GetUserProfileHandler)
			protected.POST("/user-profile/save", handlers.SaveUserProfileHandler)
			protected.GET("/user-profile/enabled", handlers.GetUserProfileEnabled)
			protected.POST("/user-profile/enabled", handlers.SetUserProfileEnabled)
			protected.GET("/user-profile/updated-at", handlers.GetUserProfileUpdatedAt)
			protected.POST("/user-profile/relearn", handlers.RelearnUserProfile)
			protected.POST("/user-profile/clear", handlers.ClearUserProfile)
			protected.GET("/user-profile/feedback-stats", handlers.GetAgentFeedbackStats)
			protected.GET("/user-profile/feedback-list", handlers.ListAgentFeedbackPaged)
			protected.POST("/user-profile/feedback", handlers.SubmitAgentFeedbackHandler)
			protected.POST("/user-profile/feedback/clear", handlers.ClearAgentFeedbackHandler)
			protected.DELETE("/user-profile/feedback/:id", handlers.DeleteAgentFeedbackHandler)
			protected.GET("/user-profile/learn-ai-config", handlers.GetProfileLearnAiConfigIdHandler)
			protected.POST("/user-profile/learn-ai-config", handlers.SetProfileLearnAiConfigIdHandler)
			protected.GET("/agent/backtest/template-detail", handlers.GetPromptTemplateBacktestDetailHandler)

			// 提示词回测 + 推荐回测（读开放；创建/执行/删除消耗算力/不可逆 → 需管理员）
			protected.GET("/agent/prompt-backtest/tasks", handlers.GetPromptBacktestTaskListHandler)
			protected.GET("/agent/prompt-backtest/tasks/:id", handlers.GetPromptBacktestTaskDetailHandler)
			protected.GET("/agent/prompt-backtest/picks", handlers.GetPromptBacktestPicksHandler)
			protected.GET("/agent/prompt-backtest/stats", handlers.GetPromptTemplateBacktestStatsHandler)
			protected.GET("/agent/backtest", handlers.ListRecommendBacktestHandler)
			protected.GET("/agent/backtest/by-prompt", handlers.ListRecommendBacktestByPromptHandler)
			protected.GET("/agent/backtest/by-template", handlers.ListRecommendBacktestByTemplateHandler)
			protected.GET("/agent/backtest/by-skill", handlers.ListRecommendBacktestBySkillHandler)
			protected.GET("/agent/backtest/stats", handlers.GetRecommendBacktestStatsHandler)
			backtestAdmin := protected.Group("/agent")
			backtestAdmin.Use(middleware.AdminRequired())
			backtestAdmin.POST("/prompt-backtest/tasks", handlers.CreatePromptBacktestTaskHandler)
			backtestAdmin.POST("/prompt-backtest/tasks/:id/delete", handlers.DeletePromptBacktestTaskHandler)
			backtestAdmin.POST("/backtest/run", handlers.RunRecommendBacktestHandler)

			// 异动监控
			protected.GET("/stock-changes", handlers.GetStockChanges)
			protected.GET("/stock-changes/all", handlers.GetAllStockChangesWithPagingHandler)
			protected.GET("/stock-changes/history", handlers.GetStockChangeHistoryHandler)
			protected.POST("/stock-changes/save", handlers.SaveStockChangesToHistoryHandler)
			protected.GET("/stock-changes/daily-stats", handlers.GetDailyChangeStats)
			protected.GET("/stock-changes/type-stats", handlers.GetChangeTypeDailyStats)
			protected.GET("/stock-changes/dimension-stats", handlers.GetDailyDimensionStatsHandler)
			protected.GET("/stock-changes/type-stats-by-date", handlers.GetTypeStatsByDateHandler)

			// 用户手册
			protected.GET("/manual", handlers.GetUserManual)

			// 用户管理（仅管理员）
			admin := protected.Group("/admin")
			admin.Use(middleware.AdminRequired()) // 应用管理员权限中间件
			{
				admin.GET("/users", handlers.AdminUserList)
				admin.PUT("/users/status", handlers.UpdateUserActiveStatus)
				admin.POST("/users", handlers.CreateUser)
				admin.PUT("/users/:id", handlers.UpdateUserInfoHandler)
				admin.DELETE("/users/:id", handlers.DeleteUserHandler)
				admin.PUT("/users/password", handlers.ResetUserPasswordHandler)
				admin.PUT("/users/:id/role", handlers.UpdateUserRoleHandler)
				admin.PUT("/users/:id/vip", handlers.UpdateUserVipInfoHandler)
			}
		}
	}

	// 静态资源（嵌入 frontend/dist 或磁盘路径）
	if WebAssets != nil {
		distFS, err := fs.Sub(WebAssets, "frontend/dist")
		if err == nil {
			ws.router.NoRoute(func(c *gin.Context) {
				serveSPANoRoute(c, distFS, "")
			})
		} else {
			log.Printf("Warning: could not embed frontend/dist: %v", err)
		}
	} else if StaticDir != "" {
		// 使用磁盘路径
		if _, err := os.Stat(StaticDir); err == nil {
			ws.router.NoRoute(func(c *gin.Context) {
				serveSPANoRoute(c, nil, StaticDir)
			})
		} else {
			log.Printf("Warning: static dir %s not found, frontend will not be served", StaticDir)
		}
	}
}

// spaRoutePaths 前端 hash 路由的已知页面路径。
// 前端使用 createWebHashHistory（/#/home 等），直接访问 /stock 这类路径式深链时
// 重定向到 /#/stock，避免落到首页。
var spaRoutePaths = map[string]bool{
	"/home": true, "/stock": true, "/fund": true, "/settings": true, "/about": true,
	"/market": true, "/agent": true, "/research": true, "/cron-tasks": true,
	"/mcp-servers": true, "/kline-analysis": true, "/contracts": true, "/ai-configs": true,
	"/user-profile": true, "/daily-review": true, "/morning-strategy": true,
	"/prompt-backtest": true, "/recommend-backtest-stats": true, "/orderflow-daily": true,
	"/daily-operation-plans": true, "/knowledge-base": true, "/backtest-stats": true,
	"/user-management": true, "/hot-money-seats": true, "/login": true,
}

// serveSPANoRoute 统一处理未匹配路由：
//   - /api 前缀未匹配 → 404 JSON（绝不回退 index.html，避免客户端把不存在的接口误判为成功）
//   - OPTIONS 预检 → 204（未配置 CORS 白名单时同源部署不需要跨域，也不应回退 HTML）
//   - 已知前端路由的路径式访问 → 302 重定向到 /#<path>
//   - 其余静态资源 → 文件存在则返回，否则回退 index.html（SPA）
func serveSPANoRoute(c *gin.Context, distFS fs.FS, staticDir string) {
	p := c.Request.URL.Path
	// CORS 预检：未配置 CORS 白名单时同源部署不需要跨域，直接 204 结束，避免回退 HTML
	if c.Request.Method == http.MethodOptions {
		c.Status(http.StatusNoContent)
		return
	}
	if p == "/api" || strings.HasPrefix(p, "/api/") {
		c.JSON(http.StatusNotFound, gin.H{"error": "NOT_FOUND", "message": "接口不存在"})
		return
	}
	if spaRoutePaths[p] {
		c.Redirect(http.StatusFound, "/#"+p)
		return
	}
	rel := strings.TrimPrefix(p, "/")
	if rel == "" {
		rel = "index.html"
	}
	// 防路径穿越：拒绝包含 .. 的路径
	if strings.Contains(rel, "..") {
		c.Status(http.StatusNotFound)
		return
	}
	if distFS != nil {
		if f, err := distFS.Open(rel); err == nil {
			_ = f.Close()
			c.FileFromFS(rel, http.FS(distFS))
			return
		}
		c.FileFromFS("index.html", http.FS(distFS))
		return
	}
	if staticDir != "" {
		diskPath := staticDir + "/" + rel
		if info, err := os.Stat(diskPath); err == nil && !info.IsDir() {
			c.File(diskPath)
			return
		}
		c.File(staticDir + "/index.html")
	}
}

func (ws *WebServer) Start() error {
	log.Printf("Starting web server on port %s", ws.port)
	// 014 批次 F21（EDGE-09）：启动吊销令牌黑名单的周期清扫协程，
	// 防止「吊销后再未被访问」的条目永久驻留内存（反复登出可致黑名单无界增长）。
	middleware.StartRevokedTokenJanitor()
	// 039 欠账收口：通达信异动推送调度器（30s ticker，按开启开关的用户定点 SSE 广播）；
	// 进程级幂等单例，db.Dao 已在 main 中初始化完毕后才会走到这里。
	handlers.StartTdxUnusualMonitor()
	return ws.router.Run(":" + ws.port)
}

func (ws *WebServer) GetRouter() *gin.Engine {
	return ws.router
}

// MigrateAllTables 执行所有数据库表迁移
//
// 014 批次 F23（EDGE-14）：返回错误。Web 端在「用户隔离 schema 迁移出现隔离失效级失败」时
// 必须拒绝启动（fail-closed）—— 缺 user_id 列意味着该表的跨用户过滤在运行时根本不成立，
// 服务照常启动等于对外宣称隔离有效而实际可越权。
func MigrateAllTables() error {
	db.Dao.AutoMigrate(
		&data.Group{},
		&data.GroupStock{},
		&data.FollowedStock{},
		&data.StockBasic{},
		&data.Concept{},
		&data.ConceptStock{},
		&data.StockInfo{},
		&data.Settings{},
		&data.AIConfig{},
		&data.TradingRecord{},
		&data.IndexBasic{},
		&data.FundBasic{},
		&data.FollowedFund{},
		&models.DailyOperationPlan{},
		&models.PromptTemplate{},
		&models.AiAssistantSession{},
		&models.AIResponseResult{},
		&models.Tags{},
		&models.Telegraph{},
		&models.TelegraphTags{},
		&models.StockInfoHK{},
		&models.StockInfoUS{},
		&models.GlobalStockIndex{},
		&models.LongTigerRankData{},
		&models.BKDict{},
		&models.AiRecommendStocks{},
		&models.AllStockInfo{},
		&models.CronTask{},
		&models.VersionInfo{},
		&models.StockChangeHistory{},
		&models.MarketStatistic{},
		&models.BKFundFlow{},
		&models.ConceptFundFlow{},
		&models.PlazaPrompt{},
		&models.PlazaSkill{},
		&models.PlazaQuestion{},
		&models.CustomStrategy{},
		&models.MCPServer{},
		&models.MCPServerTool{},
		&models.Skill{},
		&handlers.UserSetting{},
		&models.User{},
		&models.SignalRecord{},    // 004 批2：Web 新库此前不建信号表
		&models.MorningStrategy{}, // 盘前策略表：Web 此前未建表，手动生成/查询会报 no such table
		&models.DailyReview{},     // 复盘报告表：Web 此前未建表，手动生成/查询会报 no such table
		&models.TdxUnusualEvent{}, // 041 批次：TDX 异动事件（共享型公开市场数据）
	)

	// Web 端 SQLite 兼容迁移：用户隔离列与历史 settings 缺列补丁。
	if err := migrations.ApplyWebCompatibilityMigrations(); err != nil {
		return err
	}
	return nil
}

// parseCORSOrigins 将逗号分隔的源字符串解析为去空白后的列表。
// 未配置时返回空列表（仅允许同源访问，跨域前端需显式配置 GO_STOCK_CORS_ORIGINS）。
func parseCORSOrigins(raw string) []string {
	if raw == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
