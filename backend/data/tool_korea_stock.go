package data

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

func init() {
	registerToolHandler("GetKoreaStockKLine", handleGetKoreaStockKLine)
	registerToolHandler("GetKoreaStockTrend", handleGetKoreaStockTrend)
}

// handleGetKoreaStockKLine 处理 GetKoreaStockKLine 工具调用：韩股/韩国指数日K（Naver fchart）
func handleGetKoreaStockKLine(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetKoreaStockKLine\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	stockCode := strings.TrimSpace(gjson.Get(funcArguments, "stockCode").String())
	days := int(gjson.Get(funcArguments, "days").Int())
	if days <= 0 {
		days = 30
	}
	if days > 250 {
		days = 250
	}

	list := GetKoreaDayKLine(stockCode, days)
	if list == nil || len(*list) == 0 {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments,
			"获取韩股日K数据失败。stockCode 形如 \"100.KS11\"（韩国KOSPI）、\"177.005930\"（三星电子）、\"177.000660\"（SK海力士）。")
		return nil
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, KoreaKLineToMarkdown(stockCode, *list))
	return nil
}

// KoreaKLineToMarkdown 把韩股日K列表组装成 Markdown 表格。纯函数，供两条链路复用与单测。
func KoreaKLineToMarkdown(stockCode string, list []KLineData) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## 韩股日K（%s，Naver）\n\n", stockCode))
	b.WriteString("| 日期 | 开盘 | 收盘 | 最高 | 最低 | 涨跌幅 | 成交量 |\n|---|---|---|---|---|---|---|\n")
	for _, k := range list {
		b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s |\n",
			k.Day, k.Open, k.Close, k.High, k.Low, k.ChangePercent, k.Volume))
	}
	return b.String()
}

// handleGetKoreaStockTrend 处理 GetKoreaStockTrend 工具调用：韩股当日分时走势
func handleGetKoreaStockTrend(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetKoreaStockTrend\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	stockCode := strings.TrimSpace(gjson.Get(funcArguments, "stockCode").String())
	res := GetKoreaMinuteTrend(stockCode)
	if res == nil || len(res.Items) == 0 {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments,
			"获取韩股分时数据失败。注意 Naver 分时不支持 KOSPI 指数（\"100.KS11\"），韩股个股（如 \"177.005930\"）可用。")
		return nil
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, KoreaTrendToMarkdown(res))
	return nil
}

// KoreaTrendToMarkdown 把韩股分时走势组装成 Markdown，点数过多时等距抽样。纯函数，供两条链路复用与单测。
func KoreaTrendToMarkdown(res *GlobalIndexTrendResult) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## 韩股分时（%s %s，Naver）\n\n", res.Code, res.Name))
	b.WriteString(fmt.Sprintf("- 数据日期：%s ｜ 昨收：%.2f\n", res.Date, res.PreClose))

	items := res.Items
	if len(items) == 0 {
		b.WriteString("\n暂无分时数据。")
		return b.String()
	}
	step := 1
	if len(items) > 30 {
		step = (len(items) + 29) / 30
	}
	b.WriteString("\n| 时间 | 最新价 | 均价 | 较昨收 |\n|---|---|---|---|\n")
	for i := 0; i < len(items); i += step {
		it := items[i]
		pct := 0.0
		if res.PreClose > 0 {
			pct = (it.Price - res.PreClose) / res.PreClose * 100
		}
		b.WriteString(fmt.Sprintf("| %s | %.2f | %.2f | %+.2f%% |\n", it.Time, it.Price, it.AvgPrice, pct))
	}
	return b.String()
}
