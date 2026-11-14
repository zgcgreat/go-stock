package data

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"go-stock/backend/models"
)

func init() {
	registerToolHandler("GetSignalRecords", handleGetSignalRecords)
	registerToolHandler("GetSignalStats", handleGetSignalStats)
}

// handleGetSignalRecords 处理 GetSignalRecords 工具调用：信号流水分页查询（只读）
func handleGetSignalRecords(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetSignalRecords\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	query, ok := parseSignalRecordQuery(funcArguments)
	if !ok {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "查询参数无效。")
		return nil
	}

	// 032 批次：必须注入归属用户 —— 漏传时 UserID=0，
	// ApplyUserFilter 跳过过滤 → 工具返回**全站**信号流水（含他人监控的标的与命中说明）。
	pageData, err := NewSignalRecordService().GetSignalRecordPage(*query, ctx.UserID)
	if err != nil {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "查询信号记录失败："+err.Error())
		return nil
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, SignalRecordsToMarkdown(pageData))
	return nil
}

// parseSignalRecordQuery 解析信号记录查询参数。纯函数，供两条链路复用与单测。
func parseSignalRecordQuery(funcArguments string) (*models.SignalRecordQuery, bool) {
	args := gjson.Parse(funcArguments)
	query := &models.SignalRecordQuery{
		Keyword:   strings.TrimSpace(args.Get("keyword").String()),
		StartTime: args.Get("startTime").Int(),
		EndTime:   args.Get("endTime").Int(),
		Page:      int(args.Get("page").Int()),
		PageSize:  int(args.Get("pageSize").Int()),
		Source:    strings.TrimSpace(args.Get("source").String()),
		Kind:      strings.TrimSpace(args.Get("kind").String()),
	}
	if query.Page <= 0 {
		query.Page = 1
	}
	if query.PageSize <= 0 {
		query.PageSize = 20
	}
	if query.PageSize > 100 {
		query.PageSize = 100
	}
	return query, true
}

// SignalRecordsToMarkdown 把信号流水分页结果组装成 Markdown。纯函数，供两条链路复用与单测。
func SignalRecordsToMarkdown(pageData *models.SignalRecordPageData) string {
	if pageData == nil || len(pageData.List) == 0 {
		return "未找到符合条件的信号记录。"
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## 信号记录（共 %d 条，第 %d/%d 页）\n\n", pageData.Total, pageData.Page, pageData.TotalPages))
	b.WriteString("| 时间 | 代码 | 名称 | 方向 | 信号族 | 周期 | 价格 | 共振路数 | 说明 |\n|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range pageData.List {
		kind := r.Kind
		if kind == "buy" {
			kind = "买点"
		} else if kind == "sell" {
			kind = "卖点"
		}
		price := "-"
		if r.Price != nil {
			price = fmt.Sprintf("%.3f", *r.Price)
		}
		score := "-"
		if r.Score != nil {
			score = fmt.Sprintf("%.0f", *r.Score)
		}
		b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s | %s | %s |\n",
			time.UnixMilli(r.At).Format("01-02 15:04"), r.Code, r.Name, kind, r.Family, r.Klt, price, score, r.Detail))
	}
	return b.String()
}

// handleGetSignalStats 处理 GetSignalStats 工具调用：信号胜率/收益统计（只读）
func handleGetSignalStats(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：GetSignalStats\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	args := gjson.Parse(funcArguments)
	query := &models.SignalStatQuery{
		StartTime: args.Get("startTime").Int(),
		EndTime:   args.Get("endTime").Int(),
		Source:    strings.TrimSpace(args.Get("source").String()),
	}

	// 032 批次：与 GetSignalRecords 同口径，必须注入归属用户，
	// 否则统计的是全站混合池（他人信号的买卖点被配进本用户的胜率）。
	result, err := NewSignalRecordService().GetSignalStats(*query, ctx.UserID)
	if err != nil {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "查询信号统计失败："+err.Error())
		return nil
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, SignalStatsToMarkdown(result))
	return nil
}

// SignalStatsToMarkdown 把信号胜率统计结果组装成 Markdown。纯函数，供两条链路复用与单测。
func SignalStatsToMarkdown(result *models.SignalStatResult) string {
	if result == nil {
		return "暂无信号统计数据。"
	}
	var b strings.Builder
	b.WriteString("## 信号操作收益统计（买点开仓、卖点平仓逐笔配对）\n\n")
	o := result.Overall
	b.WriteString(fmt.Sprintf("**整体**：已平仓 %d 笔 ｜ 盈利 %d 笔 ｜ 胜率 %.1f%% ｜ 累计收益 %+.2f%% ｜ 持仓中 %d 笔\n",
		o.Trades, o.Wins, o.WinRate*100, o.Return*100, o.Open))
	if len(result.Stocks) > 0 {
		b.WriteString("\n| 代码 | 名称 | 已平仓 | 盈利 | 胜率 | 累计收益 | 持仓中 |\n|---|---|---|---|---|---|---|\n")
		for _, s := range result.Stocks {
			b.WriteString(fmt.Sprintf("| %s | %s | %d | %d | %.1f%% | %+.2f%% | %d |\n",
				s.Code, s.Name, s.Trades, s.Wins, s.WinRate*100, s.Return*100, s.Open))
		}
	}
	return b.String()
}
