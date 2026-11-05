package data

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"go-stock/backend/models"
)

func init() {
	registerToolHandler("GetMarketStatistic", handleGetMarketStatistic)
}

// handleGetMarketStatistic 处理 GetMarketStatistic 工具调用：两市涨跌家数统计（本地库，每5分钟自动采集）
func handleGetMarketStatistic(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetMarketStatistic\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	api := NewMarketStatisticApi()
	date := strings.TrimSpace(gjson.Get(funcArguments, "date").String())
	days := int(gjson.Get(funcArguments, "days").Int())

	var list []models.MarketStatistic
	switch {
	case date != "":
		list = api.GetByDate(date)
	case days > 0:
		list = api.GetRecentDaysData(days)
	default:
		list = api.GetTodayData()
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, MarketStatisticToMarkdown(list))
	return nil
}

// MarketStatisticToMarkdown 把两市统计快照列表组装成 Markdown。纯函数，供两条链路复用与单测。
func MarketStatisticToMarkdown(list []models.MarketStatistic) string {
	if len(list) == 0 {
		return "暂无两市统计数据（数据由系统每 5 分钟自动采集，交易时段内才有当日数据）。"
	}
	var b strings.Builder
	b.WriteString("## 两市涨跌统计\n\n")
	b.WriteString("| 时间 | 上涨 | 下跌 | 涨跌比 | 情绪 | 涨停 | 跌停 | 涨跌停比 | 沪上涨 | 沪下跌 | 深上涨 | 深下跌 |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, s := range list {
		b.WriteString(fmt.Sprintf("| %s %s | %d | %d | %.2f | %s | %d | %d | %.2f | %d | %d | %d | %d |\n",
			s.DataDate, s.DataTime, s.UpCount, s.DownCount, s.UpRatio, s.SentimentDesc,
			s.LimitUp, s.LimitDown, s.LimitRatio,
			s.ShUpCount, s.ShDownCount, s.SzUpCount, s.SzDownCount))
	}
	return b.String()
}
