package tools

// 044 批次桥接：dev-web 隔离版工具文件引用平铺 data 包的符号（上游已拆子包），提供最小别名/包装。
import (
	"fmt"

	stockdata "go-stock/backend/data"
	"go-stock/backend/data/assistant"
	"go-stock/backend/data/code"
	"go-stock/backend/data/signal"
	"go-stock/backend/data/stock"
	"go-stock/backend/data/toolkit"
	"gorm.io/gorm"
)

type OpenAi = stockdata.OpenAi
type DailyOperationPlanApi = signal.DailyOperationPlanApi
type StockDataApi = stockdata.StockDataApi
type Group = stock.Group

func NewDailyOperationPlanApi() *DailyOperationPlanApi   { return signal.NewDailyOperationPlanApi() }
func NewStockDataApi() *StockDataApi                     { return stockdata.NewStockDataApi() }
func NewStockGroupApi(dao *gorm.DB) *stock.StockGroupApi { return stock.NewStockGroupApi(dao) }
func normalizeStockCode(codeStr string) string           { return code.NormalizeStockCode(codeStr) }

// sendToolCallLog 工具调用日志（沿用 dev-web 行为：向流推送 reasoning_content）。
func sendToolCallLog(ctx *ToolContext, toolName, args string) {
	ctx.Ch <- map[string]any{
		"code": 1, "question": ctx.Question, "chatId": ctx.StreamResponseID, "model": ctx.Model,
		"reasoning_content": fmt.Sprintf("\r\n```\r\n🔧 调用工具：%s\n参数：%s\r\n```\r\n", toolName, args),
	}
}

func NewPromptTemplateApi() *assistant.PromptTemplateApi { return assistant.NewPromptTemplateApi() }
func appendToolMessages(messages *[]map[string]any, currentAIContent, reasoningContent, callID, funcName, funcArgs, toolContent string) {
	toolkit.AppendToolMessages(messages, currentAIContent, reasoningContent, callID, funcName, funcArgs, toolContent)
}

// AiRecommendStocksService 别名（上游迁 stock 子包）
type AiRecommendStocksService = stock.AiRecommendStocksService

func NewAiRecommendStocksService() *AiRecommendStocksService {
	return stock.NewAiRecommendStocksService()
}
