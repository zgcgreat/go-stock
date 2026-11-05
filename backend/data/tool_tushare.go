package data

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

func init() {
	registerToolHandler("QueryTushareDaily", handleQueryTushareDaily)
}

// handleQueryTushareDaily 处理 QueryTushareDaily 工具调用：Tushare 日线行情（需配置 tushareToken）
func handleQueryTushareDaily(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：QueryTushareDaily\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	args := gjson.Parse(funcArguments)
	tsCode := strings.TrimSpace(args.Get("tsCode").String())
	if tsCode == "" {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "请提供 tsCode（如 000001.SZ、600000.SH、00700.HK）。")
		return nil
	}

	csv := NewTushareApi(GetSettingConfig()).GetDaily(tsCode,
		strings.TrimSpace(args.Get("startDate").String()),
		strings.TrimSpace(args.Get("endDate").String()), 30)
	if csv == "" {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments,
			"查询失败：请确认已在设置中配置 tushareToken，且 tsCode/日期区间有效。")
		return nil
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, TushareDailyToMarkdown(tsCode, csv))
	return nil
}

// TushareDailyToMarkdown 把 Tushare 返回的 CSV（首行为字段名）转成 Markdown 表格，超过 60 行截断。纯函数，供两条链路复用与单测。
func TushareDailyToMarkdown(tsCode, csv string) string {
	lines := strings.Split(strings.TrimSpace(csv), "\n")
	if len(lines) < 2 {
		return "Tushare 返回数据为空。"
	}
	header := strings.Split(lines[0], ",")
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## Tushare 日线行情（%s）\n\n", tsCode))
	b.WriteString("| " + strings.Join(header, " | ") + " |\n")
	b.WriteString("|" + strings.Repeat("---|", len(header)) + "\n")
	rows := lines[1:]
	const maxRows = 60
	truncated := false
	if len(rows) > maxRows {
		rows = rows[:maxRows]
		truncated = true
	}
	for _, line := range rows {
		cols := strings.Split(line, ",")
		b.WriteString("| " + strings.Join(cols, " | ") + " |\n")
	}
	if truncated {
		b.WriteString(fmt.Sprintf("\n（仅展示前 %d 行，可用更窄的日期区间查询更多数据）\n", maxRows))
	}
	return b.String()
}
