package data

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"go-stock/backend/models"
)

func init() {
	registerToolHandler("ListCustomStrategies", handleListCustomStrategies)
	registerToolHandler("SaveCustomStrategy", handleSaveCustomStrategy)
	registerToolHandler("DeleteCustomStrategy", handleDeleteCustomStrategy)
}

// handleListCustomStrategies 处理 ListCustomStrategies 工具调用：自定义策略列表（只读）
func handleListCustomStrategies(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：ListCustomStrategies\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	query := &models.CustomStrategyQuery{
		Name:     strings.TrimSpace(gjson.Get(funcArguments, "name").String()),
		Page:     int(gjson.Get(funcArguments, "page").Int()),
		PageSize: int(gjson.Get(funcArguments, "pageSize").Int()),
	}

	list, err := NewCustomStrategyApi().GetCustomStrategyList(query)
	if err != nil {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "查询自定义策略失败："+err.Error())
		return nil
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, CustomStrategiesToMarkdown(list))
	return nil
}

// CustomStrategiesToMarkdown 把自定义策略分页结果组装成 Markdown。纯函数，供两条链路复用与单测。
func CustomStrategiesToMarkdown(list *models.CustomStrategyPageData) string {
	if list == nil || len(list.List) == 0 {
		return "暂无自定义策略。"
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## 自定义策略（共 %d 个，第 %d/%d 页）\n\n", list.Total, list.Page, list.TotalPages))
	b.WriteString("| ID | 名称 | 描述 | 排序 |\n|---|---|---|---|\n")
	for _, s := range list.List {
		desc := strings.ReplaceAll(s.Description, "\n", " ")
		b.WriteString(fmt.Sprintf("| %d | %s | %s | %d |\n", s.ID, s.Name, desc, s.SortOrder))
	}
	b.WriteString("\n（Query 为问财查询语句，篇幅原因此处省略；需要完整语句时逐个查看）\n")
	return b.String()
}

// handleSaveCustomStrategy 处理 SaveCustomStrategy 工具调用：新增/更新自定义策略（写操作）
func handleSaveCustomStrategy(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：SaveCustomStrategy\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	args := gjson.Parse(funcArguments)
	name := strings.TrimSpace(args.Get("name").String())
	query := strings.TrimSpace(args.Get("query").String())
	if name == "" || query == "" {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "请提供策略名称 name 与问财查询语句 query，两者均为必填。")
		return nil
	}

	strategy := models.CustomStrategy{
		Name:        name,
		Query:       query,
		Description: strings.TrimSpace(args.Get("description").String()),
		SortOrder:   int(args.Get("sortOrder").Int()),
		// 024 批次 F3：共享型数据 —— 落库归属固定为共享标记（只存一份）。
		// 与 Agent 新工具（backend/agent/tools/data_tools_wrapper.go）保持一致，
		// 避免同一工具的两个实现行为分裂（旧版落共享、新版落私有）。
		UserID: CustomStrategySharedOwner,
	}
	if id := args.Get("id").Int(); id > 0 {
		strategy.ID = uint(id)
	}

	result := NewCustomStrategyApi().SaveCustomStrategy(strategy)
	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, result)
	return nil
}

// handleDeleteCustomStrategy 处理 DeleteCustomStrategy 工具调用：删除自定义策略（写操作）
func handleDeleteCustomStrategy(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：DeleteCustomStrategy\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	id := gjson.Get(funcArguments, "id").Int()
	if id <= 0 {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "请提供要删除的策略 ID（可先用 ListCustomStrategies 查询）。")
		return nil
	}

	result := NewCustomStrategyApi().DeleteCustomStrategy(uint(id))
	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments, result)
	return nil
}
