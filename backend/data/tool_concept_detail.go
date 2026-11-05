package data

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"go-stock/backend/models"
)

func init() {
	registerToolHandler("GetConceptPlates", handleGetConceptPlates)
	registerToolHandler("GetConceptIndustryDetail", handleGetConceptIndustryDetail)
	registerToolHandler("GetConceptIndustryKLine", handleGetConceptIndustryKLine)
}

// ResolvePlateCode 解析概念/行业标识：优先按代码，传了名称则查板块字典匹配（精确优先，其次包含）。
// 返回板块代码与名称；ok=false 表示未找到。
func ResolvePlateCode(plateType, code, name string) (string, string, bool) {
	api := NewMarketNewsApi()
	code = strings.TrimSpace(code)
	name = strings.TrimSpace(name)
	if code != "" {
		return code, name, true
	}
	if name == "" {
		return "", "", false
	}
	if strings.EqualFold(plateType, "industry") {
		for _, p := range api.GetAllIndustryPlates() {
			if p.Name == name {
				return p.Code, p.Name, true
			}
		}
		for _, p := range api.GetAllIndustryPlates() {
			if strings.Contains(p.Name, name) {
				return p.Code, p.Name, true
			}
		}
		return "", "", false
	}
	if c := api.FindConceptCodeByName(name); c != "" {
		return c, name, true
	}
	for _, p := range api.GetAllConceptPlates() {
		if strings.Contains(p.Name, name) {
			return p.Code, p.Name, true
		}
	}
	return "", "", false
}

// handleGetConceptPlates 处理 GetConceptPlates 工具调用：同花顺概念/行业板块字典
func handleGetConceptPlates(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetConceptPlates\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	plateType := gjson.Get(funcArguments, "type").String()
	keyword := strings.TrimSpace(gjson.Get(funcArguments, "keyword").String())

	var plates []ConceptPlate
	if strings.EqualFold(plateType, "industry") {
		for _, p := range NewMarketNewsApi().GetAllIndustryPlates() {
			plates = append(plates, ConceptPlate{Code: p.Code, Name: p.Name})
		}
	} else {
		plates = NewMarketNewsApi().GetAllConceptPlates()
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, ConceptPlatesToMarkdown(plateType, plates, keyword))
	return nil
}

// ConceptPlatesToMarkdown 把板块字典按关键字过滤后组装成 Markdown。纯函数，供两条链路复用与单测。
func ConceptPlatesToMarkdown(plateType string, plates []ConceptPlate, keyword string) string {
	label := "概念板块"
	if strings.EqualFold(plateType, "industry") {
		label = "行业板块"
	}
	var filtered []ConceptPlate
	for _, p := range plates {
		if keyword == "" || strings.Contains(p.Name, keyword) || strings.Contains(p.Code, keyword) {
			filtered = append(filtered, p)
		}
	}
	if len(filtered) == 0 {
		return fmt.Sprintf("未找到匹配「%s」的%s。", keyword, label)
	}
	const maxRows = 80
	truncated := len(filtered) > maxRows
	if truncated {
		filtered = filtered[:maxRows]
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## %s列表（同花顺，共 %d 个）\n\n", label, len(filtered)))
	b.WriteString("| 代码 | 名称 |\n|---|---|\n")
	for _, p := range filtered {
		b.WriteString(fmt.Sprintf("| %s | %s |\n", p.Code, p.Name))
	}
	if truncated {
		b.WriteString(fmt.Sprintf("\n（仅展示前 %d 个，可用 keyword 参数缩小范围）\n", maxRows))
	}
	return b.String()
}

// handleGetConceptIndustryDetail 处理 GetConceptIndustryDetail 工具调用：概念/行业详情 + 实时行情
func handleGetConceptIndustryDetail(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetConceptIndustryDetail\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	args := gjson.Parse(funcArguments)
	plateType := args.Get("type").String()
	code, name, ok := ResolvePlateCode(plateType, args.Get("code").String(), args.Get("name").String())
	if !ok {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments,
			"请提供板块代码 code 或名称 name（可先用 GetConceptPlates 查询板块字典）。")
		return nil
	}

	api := NewMarketNewsApi()
	var md string
	if strings.EqualFold(plateType, "industry") {
		md = ConceptDetailToMarkdown("行业", name, code, api.IndustryDetail(code), api.IndustryRealHead(code))
	} else {
		md = ConceptDetailToMarkdown("概念", name, code, api.ConceptDetail(code), api.ConceptRealHead(code))
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, md)
	return nil
}

// handleGetConceptIndustryKLine 处理 GetConceptIndustryKLine 工具调用：概念/行业日K
func handleGetConceptIndustryKLine(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetConceptIndustryKLine\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	args := gjson.Parse(funcArguments)
	plateType := args.Get("type").String()
	code, name, ok := ResolvePlateCode(plateType, args.Get("code").String(), args.Get("name").String())
	if !ok {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments,
			"请提供板块代码 code 或名称 name（可先用 GetConceptPlates 查询板块字典）。")
		return nil
	}
	bars := int(args.Get("bars").Int())
	if bars <= 0 {
		bars = 60
	}

	api := NewMarketNewsApi()
	var kline *models.ConceptKLineData
	if strings.EqualFold(plateType, "industry") {
		kline = api.IndustryKLine(code)
	} else {
		kline = api.ConceptKLine(code)
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, ConceptKLineToMarkdown(name, code, kline, bars))
	return nil
}

// ConceptDetailToMarkdown 把概念/行业详情与实时行情组装成 Markdown。纯函数，供两条链路复用与单测。
func ConceptDetailToMarkdown(label, name, code string, detail *models.ConceptDetailInfo, head *models.ConceptMarket) string {
	if detail == nil {
		return fmt.Sprintf("未找到%s「%s」（代码 %s）的详情数据。", label, name, code)
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## %s详情：%s（%s）\n\n", label, detail.Name, code))
	if def := strings.TrimSpace(detail.Definition); def != "" {
		b.WriteString(fmt.Sprintf("### 定义\n\n%s\n\n", def))
	}
	m := detail.Market
	if head != nil {
		m = *head
	}
	b.WriteString("### 实时行情\n\n")
	b.WriteString("| 今开 | 昨收 | 最高 | 最低 | 涨跌幅 | 涨跌排名 | 上涨/下跌 | 成交额 | 净流入 |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|\n")
	b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s | %s | %s |\n",
		m.Open, m.PreClose, m.High, m.Low, m.ChangePercent, m.ChangeRank, m.UpDownCount, m.DealAmount, m.NetInflow))

	if len(detail.Stocks) > 0 {
		const maxStocks = 20
		stocks := detail.Stocks
		truncated := len(stocks) > maxStocks
		if truncated {
			stocks = stocks[:maxStocks]
		}
		b.WriteString("\n### 成分股（按默认排序前 20）\n\n")
		b.WriteString("| 代码 | 名称 | 最新价 | 涨跌幅 | 换手率 | 量比 | 成交额 |\n|---|---|---|---|---|---|---|\n")
		for _, s := range stocks {
			b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s |\n",
				s.Code, s.Name, s.Price, s.ChangePercent, s.Turnover, s.VolumeRatio, s.DealAmount))
		}
		if truncated {
			b.WriteString("\n（成分股较多，仅展示前 20 只）\n")
		}
	}
	return b.String()
}

// ConceptKLineToMarkdown 把概念/行业日K组装成 Markdown，取最近 bars 根。纯函数，供两条链路复用与单测。
func ConceptKLineToMarkdown(name, code string, kline *models.ConceptKLineData, bars int) string {
	if kline == nil || len(kline.KLines) == 0 {
		return fmt.Sprintf("未找到「%s」（代码 %s）的日K数据。", name, code)
	}
	if bars <= 0 {
		bars = 60
	}
	items := kline.KLines
	if len(items) > bars {
		items = items[len(items)-bars:]
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## %s日K（%s，同花顺）\n\n", name, code))
	b.WriteString("| 日期 | 开盘 | 收盘 | 最高 | 最低 | 成交量 |\n|---|---|---|---|---|---|\n")
	for _, k := range items {
		b.WriteString(fmt.Sprintf("| %s | %.2f | %.2f | %.2f | %.2f | %.0f |\n",
			k.Date, k.Open, k.Close, k.High, k.Low, k.Volume))
	}
	return b.String()
}
