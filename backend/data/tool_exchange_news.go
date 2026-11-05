package data

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

func init() {
	registerToolHandler("GetOKXRankings", handleGetOKXRankings)
	registerToolHandler("GetExchangeAnnouncements", handleGetExchangeAnnouncements)
}

// handleGetOKXRankings 处理 GetOKXRankings 工具调用：OKX 永续合约排行榜（公共接口，无需凭证）
func handleGetOKXRankings(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetOKXRankings\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	kind := strings.TrimSpace(gjson.Get(funcArguments, "kind").String())
	limit := int(gjson.Get(funcArguments, "limit").Int())
	items := GetOKXRankings(kind, limit)

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, OKXRankingsToMarkdown(kind, items))
	return nil
}

// OKXRankingsToMarkdown 把 OKX 排行榜组装成 Markdown。纯函数，供两条链路复用与单测。
func OKXRankingsToMarkdown(kind string, items []OKXRankItem) string {
	if len(items) == 0 {
		return "未获取到 OKX 排行数据。kind 支持：gainers（涨幅）/ losers（跌幅）/ volume（成交额）/ funding（资金费率）/ longshort（多空比）。"
	}
	titles := map[string]string{
		"gainers":   "24h 涨幅榜",
		"losers":    "24h 跌幅榜",
		"volume":    "24h 成交额榜",
		"funding":   "资金费率榜",
		"longshort": "多空持仓人数比榜",
	}
	title, ok := titles[kind]
	if !ok {
		title = "排行"
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## OKX USDT 永续 %s（Top %d）\n\n", title, len(items)))
	b.WriteString("| 合约 | 最新价 | 24h涨跌幅 | 24h成交额(万美元) |")
	switch kind {
	case "funding":
		b.WriteString(" 资金费率 | 下次结算 |\n|---|---|---|---|---|---|\n")
	case "longshort":
		b.WriteString(" 多空比 |\n|---|---|---|---|---|\n")
	default:
		b.WriteString("\n|---|---|---|---|\n")
	}
	for _, it := range items {
		b.WriteString(fmt.Sprintf("| %s | %.4f | %+.2f%% | %.0f |", it.InstId, it.Last, it.ChangePct, it.VolUsd/1e4))
		switch kind {
		case "funding":
			b.WriteString(fmt.Sprintf(" %+.4f%% | %s |\n", it.FundingRate, time.UnixMilli(it.NextFundingTs).Format("01-02 15:04")))
		case "longshort":
			b.WriteString(fmt.Sprintf(" %.2f |\n", it.LongShortRatio))
		default:
			b.WriteString("\n")
		}
	}
	return b.String()
}

// handleGetExchangeAnnouncements 处理 GetExchangeAnnouncements 工具调用：币安/OKX 公告
func handleGetExchangeAnnouncements(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetExchangeAnnouncements\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	args := gjson.Parse(funcArguments)
	source := strings.TrimSpace(args.Get("source").String())
	catalog := strings.TrimSpace(args.Get("catalog").String())
	page := int(args.Get("page").Int())
	if page <= 0 {
		page = 1
	}

	list := FetchExchangeAnnouncements(source, catalog, page)
	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, ExchangeAnnouncementsToMarkdown(list))
	return nil
}

// ExchangeAnnouncementsToMarkdown 把交易所公告列表组装成 Markdown。纯函数，供两条链路复用与单测。
func ExchangeAnnouncementsToMarkdown(list []ExchangeAnnouncement) string {
	if len(list) == 0 {
		return "未获取到交易所公告。source 支持：all（默认）/ binance（币安公告）/ binancenews（币安广场）/ okx（OKX 公告）/ okxorbit（OKX 动态）。"
	}
	var b strings.Builder
	b.WriteString("## 交易所公告\n\n")
	for i, a := range list {
		b.WriteString(fmt.Sprintf("### %d. [%s] %s\n", i+1, strings.ToUpper(a.Source), a.Title))
		b.WriteString(fmt.Sprintf("- 发布时间：%s\n", time.UnixMilli(a.PublishedAt).Format("2006-01-02 15:04")))
		if a.Catalog != "" {
			b.WriteString(fmt.Sprintf("- 分类：%s\n", a.Catalog))
		}
		if a.Summary != "" {
			b.WriteString(fmt.Sprintf("- 摘要：%s\n", a.Summary))
		}
		if a.URL != "" {
			b.WriteString(fmt.Sprintf("- 链接：%s\n", a.URL))
		}
		b.WriteString("\n")
	}
	return b.String()
}
