package data

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"go-stock/backend/models"
)

func init() {
	registerToolHandler("GetReutersNews", handleGetReutersNews)
}

// handleGetReutersNews 处理 GetReutersNews 工具调用：路透社全球新闻
func handleGetReutersNews(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetReutersNews\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	limit := int(gjson.Get(funcArguments, "limit").Int())
	if limit <= 0 {
		limit = 10
	}

	news := NewMarketNewsApi().ReutersNew()
	if news == nil || news.StatusCode != 200 || len(news.Result.Articles) == 0 {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "获取路透社新闻失败，请稍后重试。")
		return nil
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, ReutersNewsToMarkdown(news, limit))
	return nil
}

// ReutersNewsToMarkdown 把路透新闻组装成 Markdown，最多取 limit 条。纯函数，供两条链路复用与单测。
func ReutersNewsToMarkdown(news *models.ReutersNews, limit int) string {
	if limit <= 0 {
		limit = 10
	}
	var b strings.Builder
	b.WriteString("## 路透社全球新闻\n\n")
	count := 0
	for _, a := range news.Result.Articles {
		if count >= limit {
			break
		}
		count++
		title := strings.TrimSpace(a.Title)
		if title == "" {
			title = strings.TrimSpace(a.BasicHeadline)
		}
		b.WriteString(fmt.Sprintf("### %d. %s\n", count, title))
		if !a.PublishedTime.IsZero() {
			b.WriteString(fmt.Sprintf("- 发布时间：%s\n", a.PublishedTime.Format(time.DateTime)))
		}
		if a.Source.Name != "" {
			b.WriteString(fmt.Sprintf("- 来源：%s\n", a.Source.Name))
		}
		if desc := strings.TrimSpace(a.Description); desc != "" {
			b.WriteString(fmt.Sprintf("- 摘要：%s\n", desc))
		}
		b.WriteString("\n")
	}
	if count == 0 {
		return "暂无路透社新闻。"
	}
	return b.String()
}
