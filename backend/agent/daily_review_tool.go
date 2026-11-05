package agent

// daily_review_tool.go — 将每日复盘报告查询暴露为 Agent 可调用的工具。
//
// 放在 agent 包的原因：daily_review_api.go 在本包，data 层 handler 反向引用会
// 造成 data→agent import 环，故仿照知识库工具做成 agent 自有工具（仅 Agent 链路）。
//
// 只读工具：查询复盘报告（按日期/最新/分页列表），不暴露生成与删除
// （生成走 cron/前端手动触发，删除是管理操作）。

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/tidwall/gjson"

	"go-stock/backend/agent/tools"
	"go-stock/backend/logger"
	"go-stock/backend/models"
)

// dailyReviewTool 实现 tool.BaseTool 接口。
type dailyReviewTool struct {
	name        string
	description string
	params      map[string]*schema.ParameterInfo
}

// NewGetDailyReviewTool 构造每日复盘查询工具实例。
func NewGetDailyReviewTool() tool.BaseTool {
	return &dailyReviewTool{
		name: "GetDailyReview",
		description: "查询每日复盘报告。系统每个交易日晚间自动生成市场复盘（含当日行情、资金、交易记录与龙虎榜素材的 AI 分析）" +
			"，也支持手动触发。支持三种查询方式：指定日期查单篇（date）；不传参数查最新一篇（默认）；list=true 时分页列出历史报告摘要。" +
			"当用户问「复盘」「今日复盘」「昨天的复盘报告」「历史复盘」等问题时使用。",
		params: map[string]*schema.ParameterInfo{
			"date": {
				Type:     "string",
				Desc:     "可选，报告日期 YYYY-MM-DD（ReviewDate）。与 list 二选一；都不传返回最新一篇",
				Required: false,
			},
			"list": {
				Type:     "boolean",
				Desc:     "可选，true=分页列出历史报告（返回日期+状态+摘要），此时忽略 date",
				Required: false,
			},
			"page": {
				Type:     "integer",
				Desc:     "可选，list=true 时的页码，默认 1",
				Required: false,
			},
			"pageSize": {
				Type:     "integer",
				Desc:     "可选，list=true 时的每页条数，默认 10",
				Required: false,
			},
		},
	}
}

// Info 返回工具元信息。
func (t *dailyReviewTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name:        t.name,
		Desc:        t.description,
		ParamsOneOf: schema.NewParamsOneOfByParams(t.params),
	}, nil
}

// InvokableRun 执行复盘报告查询。
func (t *dailyReviewTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	logger.SugaredLogger.Infof("Tool %s called with args: %s", t.name, argumentsInJSON)

	args := gjson.Parse(argumentsInJSON)

	if args.Get("list").Bool() {
		page := int(args.Get("page").Int())
		pageSize := int(args.Get("pageSize").Int())
		if page <= 0 {
			page = 1
		}
		if pageSize <= 0 {
			pageSize = 10
		}
		list := NewDailyReviewApi().GetDailyReviewList(toolUserID(ctx), page, pageSize)
		if list == nil || len(list.List) == 0 {
			return "暂无历史复盘报告。", nil
		}
		var b strings.Builder
		b.WriteString(fmt.Sprintf("## 复盘报告列表（共 %d 篇，第 %d/%d 页）\n\n", list.Total, list.Page, list.TotalPages))
		b.WriteString("| 日期 | 状态 | 摘要 |\n|---|---|---|\n")
		for _, r := range list.List {
			summary := strings.ReplaceAll(r.Summary, "\n", " ")
			b.WriteString(fmt.Sprintf("| %s | %s | %s |\n", r.ReviewDate, r.Status, summary))
		}
		return b.String(), nil
	}

	date := strings.TrimSpace(args.Get("date").String())
	api := NewDailyReviewApi()
	uid := toolUserID(ctx)
	var review *models.DailyReview
	if date == "" {
		review = api.GetLatestDailyReview(uid)
	} else {
		review = api.GetDailyReviewByDate(uid, date)
	}
	if review == nil {
		return "未找到复盘报告。报告由系统每个交易日晚间自动生成，也可在前端手动触发。", nil
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("## 每日复盘报告（%s）\n\n", review.ReviewDate))
	b.WriteString(fmt.Sprintf("- 状态：%s ｜ 触发方式：%s ｜ 生成耗时：%dms\n\n", review.Status, review.TriggerType, review.DurationMs))
	if strings.TrimSpace(review.Summary) != "" {
		b.WriteString("### 摘要\n\n" + review.Summary + "\n\n")
	}
	if strings.TrimSpace(review.ErrorMessage) != "" {
		b.WriteString("### 错误信息\n\n" + review.ErrorMessage + "\n")
	}
	if strings.TrimSpace(review.Content) != "" {
		b.WriteString("### 正文\n\n" + review.Content + "\n")
	}
	return b.String(), nil
}

// toolUserID 从执行上下文取当前用户 ID（014 批次 T13）。
// 取不到时按 0（桌面端语义，不过滤）处理。
func toolUserID(ctx context.Context) uint {
	if ctx == nil {
		return 0
	}
	if meta, ok := tools.AgentMetaFromCtx(ctx); ok {
		return meta.UserID
	}
	return 0
}
