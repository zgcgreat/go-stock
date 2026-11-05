package data

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

func init() {
	registerToolHandler("GetMarketEmotion", handleGetMarketEmotion)
	registerToolHandler("GetClsIndexTline", handleGetClsIndexTline)
	registerToolHandler("GetSectorAnchors", handleGetSectorAnchors)
}

// handleGetMarketEmotion 处理 GetMarketEmotion 工具调用：财联社市场情绪 + 主要指数速览
func handleGetMarketEmotion(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetMarketEmotion\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	emotion, err := NewClsMarketApi().GetMarketEmotion()
	if err != nil || emotion == nil {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "获取市场情绪数据失败，请稍后重试。")
		return nil
	}
	quotes, _ := NewClsMarketApi().GetIndexQuotes()

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, MarketEmotionToMarkdown(emotion, quotes))
	return nil
}

// MarketEmotionToMarkdown 把市场情绪与指数行情组装成 Markdown。纯函数，供两条链路复用与单测。
func MarketEmotionToMarkdown(em *MarketEmotion, quotes []IndexQuoteItem) string {
	var b strings.Builder
	b.WriteString("## 市场情绪速览（财联社）\n\n")
	b.WriteString("| 指标 | 数值 |\n|---|---|\n")
	b.WriteString(fmt.Sprintf("| 市场热度 | %s |\n", em.MarketDegree))
	b.WriteString(fmt.Sprintf("| 两市成交额 | %s |\n", em.ShszBalance))
	b.WriteString(fmt.Sprintf("| 成交额变化 | %s |\n", em.ShszBalanceChange))
	b.WriteString(fmt.Sprintf("| 上涨比例 | %s（%s家） |\n", em.UpRatio, em.UpRatioNum))
	b.WriteString(fmt.Sprintf("| 获利率 | %s |\n", em.ProfitRatio))
	b.WriteString(fmt.Sprintf("| 开板率 | %s |\n", em.UpOpenRatio))
	b.WriteString(fmt.Sprintf("| 涨停表现 | %s |\n", em.Performance))

	dis := em.UpDownDis
	b.WriteString("\n### 涨跌分布\n\n")
	b.WriteString(fmt.Sprintf("上涨 %d ｜ 下跌 %d ｜ 平盘 %d ｜ 涨停 %d ｜ 跌停 %d ｜ 停牌 %d\n",
		dis.RiseNum, dis.FallNum, dis.FlatNum, dis.UpNum, dis.DownNum, dis.SuspendNum))

	lub := em.LimitUpBoard
	if len(lub.Row1) > 0 {
		b.WriteString("\n### 连板梯队\n\n")
		b.WriteString("| " + strings.Join(lub.Row1, " | ") + " |\n")
		b.WriteString("|" + strings.Repeat("---|", len(lub.Row1)) + "\n")
		if len(lub.Row2) > 0 {
			b.WriteString("| " + strings.Join(lub.Row2, " | ") + " |\n")
		}
		if len(lub.Row3) > 0 {
			b.WriteString("| " + strings.Join(lub.Row3, " | ") + " |\n")
		}
	}

	if len(quotes) > 0 {
		b.WriteString("\n### 主要指数\n\n")
		b.WriteString("| 指数 | 最新价 | 涨跌幅 | 涨跌点数 |\n|---|---|---|---|\n")
		for _, q := range quotes {
			b.WriteString(fmt.Sprintf("| %s | %.2f | %.2f%% | %+.2f |\n", q.SecuName, q.LastPx, q.Change*100, q.ChangePx))
		}
	}
	return b.String()
}

// handleGetClsIndexTline 处理 GetClsIndexTline 工具调用：指数分时与两市成交额
func handleGetClsIndexTline(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetClsIndexTline\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	date := strings.TrimSpace(gjson.Get(funcArguments, "date").String())
	res, err := NewClsMarketApi().GetIndexTline(date)
	if err != nil || res == nil {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "获取指数分时数据失败，请稍后重试。")
		return nil
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, IndexTlineToMarkdown(res))
	return nil
}

// IndexTlineToMarkdown 把指数分时结果组装成 Markdown。分时点过多时按等距抽样控制篇幅。
func IndexTlineToMarkdown(res *IndexTlineResult) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## 指数分时（%s，财联社）\n\n", res.Date))
	b.WriteString(fmt.Sprintf("- 两市成交额：%.0f 亿\n", res.TotalBalance/1e8))
	b.WriteString(fmt.Sprintf("- 较上一交易日：%+.0f 亿（%+.2f%%）\n", res.BalanceChange/1e8, res.BalanceChangePct))

	items := res.Items
	if len(items) == 0 {
		b.WriteString("\n暂无分时数据。")
		return b.String()
	}
	step := 1
	if len(items) > 30 {
		step = (len(items) + 29) / 30
	}
	b.WriteString("\n| 时间 | 最新价 | 涨跌幅 | 成交额(亿) |\n|---|---|---|---|\n")
	for i := 0; i < len(items); i += step {
		it := items[i]
		b.WriteString(fmt.Sprintf("| %04d | %.2f | %+.2f%% | %.1f |\n",
			it.Minute, it.LastPx, it.Change, it.BusinessBalance/1e8))
	}
	return b.String()
}

// handleGetSectorAnchors 处理 GetSectorAnchors 工具调用：板块异动时间点
func handleGetSectorAnchors(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetSectorAnchors\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	date := strings.TrimSpace(gjson.Get(funcArguments, "date").String())
	list, err := NewClsMarketApi().GetSectorAnchors(date)
	if err != nil {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "获取板块异动数据失败，请稍后重试。")
		return nil
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, SectorAnchorsToMarkdown(list))
	return nil
}

// SectorAnchorsToMarkdown 把板块异动列表组装成 Markdown。纯函数，供两条链路复用与单测。
func SectorAnchorsToMarkdown(list []SectorAnchor) string {
	if len(list) == 0 {
		return "暂无板块异动数据。"
	}
	var b strings.Builder
	b.WriteString("## 板块异动时间点（财联社）\n\n")
	b.WriteString("| 时间 | 板块 | 方向 |\n|---|---|---|\n")
	for _, a := range list {
		dir := "上涨"
		if a.Float == "down" {
			dir = "下跌"
		}
		b.WriteString(fmt.Sprintf("| %s | %s | %s |\n", a.CTime, a.SymbolName, dir))
	}
	return b.String()
}
