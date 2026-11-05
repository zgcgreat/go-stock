package data

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"go-stock/backend/models"
)

func init() {
	registerToolHandler("AnalyzeNewsSentiment", handleAnalyzeNewsSentiment)
}

// handleAnalyzeNewsSentiment 处理 AnalyzeNewsSentiment 工具调用：内置词表舆情情绪分析（只读，不落库）
func handleAnalyzeNewsSentiment(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：AnalyzeNewsSentiment\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	text := strings.TrimSpace(gjson.Get(funcArguments, "text").String())
	if text == "" {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "请提供要分析的文本 text（如新闻正文、快讯内容）。")
		return nil
	}

	result, words := NewsAnalyze(text, false)
	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, SentimentToMarkdown(result, words))
	return nil
}

// SentimentToMarkdown 把情绪分析结果与加权高频词组装成 Markdown。纯函数，供两条链路复用与单测。
func SentimentToMarkdown(result models.SentimentResult, words []models.WordFreqWithWeight) string {
	category := "未知"
	switch result.Category {
	case Positive:
		category = "正面"
	case Negative:
		category = "负面"
	case Neutral:
		category = "中性"
	}

	var b strings.Builder
	b.WriteString("## 舆情情绪分析（内置词表）\n\n")
	b.WriteString(fmt.Sprintf("- 情绪得分：%.2f\n", result.Score))
	b.WriteString(fmt.Sprintf("- 情绪类别：%s\n", category))
	b.WriteString(fmt.Sprintf("- 正面词 %d 个 ｜ 负面词 %d 个\n", result.PositiveCount, result.NegativeCount))
	if result.Description != "" {
		b.WriteString(fmt.Sprintf("- 情绪描述：%s\n", result.Description))
	}
	if len(words) > 0 {
		const maxWords = 15
		if len(words) > maxWords {
			words = words[:maxWords]
		}
		b.WriteString("\n| 词 | 频次 | 权重 | 得分 |\n|---|---|---|---|\n")
		for _, w := range words {
			b.WriteString(fmt.Sprintf("| %s | %d | %.2f | %.2f |\n", w.Word, w.Frequency, w.Weight, w.Score))
		}
	}
	b.WriteString("\n（注：本结果基于内置情绪词表统计，仅供辅助参考；综合判断请结合上下文自行分析。）\n")
	return b.String()
}
