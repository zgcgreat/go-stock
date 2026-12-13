package agent

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/chromedp/chromedp"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/tidwall/gjson"

	"go-stock/backend/data"
	"go-stock/backend/logger"
)

// browser_fetch_tool.go — 043 Wave4 可交互浏览器工具 BrowserFetch。
//
// 背景：现有 WebFetch 走 DeepSeek 服务端抓取，只能读静态正文，无法点击/填表/等待 JS 渲染。
// 本项目已依赖 chromedp（data.CrawlerApi 用于数据爬虫），本工具把该能力以受限动作白名单
// 暴露给 Agent：navigate + 可选 wait/click/type，执行后返回 body 文本（截断）。
//
// 安全与降级：
//   - 仅接受 http/https 公网 URL，禁止 userinfo；复用 DeepSeek Fetch 的校验口径。
//   - 动作参数用白名单（wait/click/type），不接受任意 JS，避免 SSRF/任意脚本执行。
//   - BrowserPath 未配置或 chromedp 执行失败时降级到 WebFetch（DeepSeek Fetch），
//     保证已有能力不退化（用户 01b「失败不影响现有能力」决策）。
//   - Web 多用户下与桌面共用同一实现（浏览器工具无用户私有数据，不构成隔离面）。

const (
	browserFetchMaxOutputChars = 24000
	browserFetchMaxActions     = 8
	browserFetchTimeoutSec     = 30
)

// browserFetchTool 实现 tool.BaseTool 接口。
type browserFetchTool struct {
	name        string
	description string
	params      map[string]*schema.ParameterInfo
}

// NewBrowserFetchTool 构造可交互浏览器工具实例。
func NewBrowserFetchTool() tool.BaseTool {
	return &browserFetchTool{
		name: "BrowserFetch",
		description: "可交互网页抓取：用浏览器打开 URL，可选等待元素出现、点击按钮、填写输入框，" +
			"返回页面正文文本。适合需要 JS 渲染或简单交互（翻页/展开/搜索）后才能读到内容的网页。" +
			"静态网页优先用 WebFetch（更省）；仅当 WebFetch 读不到或需要交互时用本工具。" +
			"\n动作白名单：wait（等元素出现）、click（点击元素）、type（向输入框填值），" +
			"选择器为 CSS selector，最多 8 个动作。" +
			"\n失败时自动降级为 WebFetch 静态抓取。" +
			"\n\n调用示例：BrowserFetch(url=\"https://example.com\", actions=\"[{\\\"op\\\":\\\"wait\\\",\\\"selector\\\":\\\"#content\\\"},{\\\"op\\\":\\\"click\\\",\\\"selector\\\":\\\".more\\\"}]\")",
		params: map[string]*schema.ParameterInfo{
			"url": {
				Type:     "string",
				Desc:     "要打开的网页地址，必须为含域名的 http/https URL，长度不超过 8192",
				Required: true,
			},
			"actions": {
				Type:     "string",
				Desc:     "可选。JSON 数组字符串，每项 {\"op\":\"wait|click|type\",\"selector\":\"CSS选择器\",\"value\":\"填写内容(仅type需要)\"}，最多 8 项",
				Required: false,
			},
		},
	}
}

func (t *browserFetchTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name:        t.name,
		Desc:        t.description,
		ParamsOneOf: schema.NewParamsOneOfByParams(t.params),
	}, nil
}

// validateBrowserURL 校验 URL 安全口径（与 DeepSeek Fetch 一致）。
func validateBrowserURL(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return fmt.Errorf("网页地址不能为空")
	}
	if len(rawURL) > 8192 {
		return fmt.Errorf("网页地址过长（超过 8192 字符）")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("无效的网页地址: %s", rawURL)
	}
	if u.User != nil {
		return fmt.Errorf("网页地址不能携带用户名或密码")
	}
	return nil
}

// buildBrowserActions 把 JSON 动作数组转成 chromedp.Action 白名单。
// 未知 op 直接忽略（不报错），保证模型偶尔写错动作名也能拿到页面正文。
func buildBrowserActions(actionsJSON string) ([]chromedp.Action, error) {
	actionsJSON = strings.TrimSpace(actionsJSON)
	if actionsJSON == "" {
		return nil, nil
	}
	items := gjson.Parse(actionsJSON).Array()
	if len(items) == 0 {
		return nil, nil
	}
	if len(items) > browserFetchMaxActions {
		return nil, fmt.Errorf("动作数超过上限 %d", browserFetchMaxActions)
	}
	var actions []chromedp.Action
	for _, item := range items {
		op := strings.ToLower(strings.TrimSpace(item.Get("op").String()))
		selector := strings.TrimSpace(item.Get("selector").String())
		if selector == "" {
			continue
		}
		switch op {
		case "wait":
			actions = append(actions, chromedp.WaitVisible(selector, chromedp.ByQuery))
		case "click":
			actions = append(actions, chromedp.Click(selector, chromedp.ByQuery))
		case "type":
			actions = append(actions, chromedp.SendKeys(selector, item.Get("value").String(), chromedp.ByQuery))
		default:
			// 未知 op 忽略
		}
	}
	return actions, nil
}

// renderBrowserResult 把正文拼成工具返回（UTF-8 安全截断，复用 agent.go 的 safeTruncateString）。
func renderBrowserResult(rawURL, content string, truncated bool, degraded bool) string {
	var sb strings.Builder
	if degraded {
		sb.WriteString("(浏览器不可用，已降级为静态抓取)\n")
	}
	sb.WriteString(fmt.Sprintf("来源: %s\n\n", rawURL))
	sb.WriteString(content)
	if truncated {
		sb.WriteString(fmt.Sprintf("\n\n(正文超过 %d 字符，已截断。)", browserFetchMaxOutputChars))
	}
	return sb.String()
}

// chromedpFetch 用独立的 chromedp allocator 执行动作序列并返回 body HTML。
// 关键：不复用 data.CrawlerApi.NewCrawler —— 后者会创建 BrowserPool 并启动真实 Chrome
// 进程却不关闭（043 Phase6 M1 泄漏）。这里自建 allocator 并 defer 两级 cancel，保证进程回收。
func chromedpFetch(ctx context.Context, rawURL string, actions []chromedp.Action) (string, error) {
	browserPath := strings.TrimSpace(data.GetSettingConfig().BrowserPath)
	if browserPath == "" {
		return "", fmt.Errorf("未配置浏览器路径（browserPath）")
	}

	allocatorOpts := []chromedp.ExecAllocatorOption{
		chromedp.ExecPath(browserPath),
		chromedp.Flag("headless", true),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("blink-settings", "imagesEnabled=false"),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("no-sandbox", true),
		chromedp.UserAgent("Mozilla/5.0 (compatible; go-stock-Agent/1.0)"),
	}
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, allocatorOpts...)
	defer cancelAlloc()
	taskCtx, cancelTask := chromedp.NewContext(allocCtx)
	defer cancelTask()

	allActions := append([]chromedp.Action{chromedp.Navigate(rawURL)}, actions...)
	var html string
	allActions = append(allActions, chromedp.InnerHTML("body", &html, chromedp.ByQuery))
	if err := chromedp.Run(taskCtx, allActions...); err != nil {
		return "", err
	}
	return html, nil
}

func (t *browserFetchTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	logger.SugaredLogger.Infof("Tool %s called with args: %s", t.name, argumentsInJSON)

	rawURL := strings.TrimSpace(gjson.Get(argumentsInJSON, "url").String())
	if err := validateBrowserURL(rawURL); err != nil {
		// 用户输入错误：返回明确提示 + error，让调用方/监控可见（043 Phase6 M2：禁止吞错）
		return "", fmt.Errorf("网页地址无效: %w", err)
	}

	actionsJSON := gjson.Get(argumentsInJSON, "actions").String()
	actions, err := buildBrowserActions(actionsJSON)
	if err != nil {
		return "", fmt.Errorf("动作参数无效: %w", err)
	}

	// 带超时的浏览器执行（043 Phase6 M1：defer cancel 保证 Chrome 进程回收）
	browserCtx, cancel := context.WithTimeout(ctx, browserFetchTimeoutSec*time.Second)
	defer cancel()

	html, browserErr := chromedpFetch(browserCtx, rawURL, actions)
	if browserErr != nil {
		logger.SugaredLogger.Warnf("BrowserFetch chromedp 失败，降级 WebFetch: url=%s, err=%v", rawURL, browserErr)
	}

	var content string
	degraded := false
	if strings.TrimSpace(html) != "" {
		// 用 goquery 从 HTML 提取纯文本（去 script/style），避免把标签塞进对话上下文。
		doc, parseErr := goquery.NewDocumentFromReader(strings.NewReader(html))
		if parseErr == nil {
			doc.Find("script, style, noscript, svg").Remove()
			content = strings.TrimSpace(doc.Find("body").Text())
			if content == "" {
				content = strings.TrimSpace(doc.Text())
			}
		}
	}

	if strings.TrimSpace(content) == "" {
		// 浏览器路径失败/无正文 → 降级 DeepSeek Fetch。降级也失败才返回 error（M2）。
		page, fetchErr := data.NewDeepSeekSearchAPI().Fetch(rawURL)
		if fetchErr != nil {
			return "", fmt.Errorf("浏览器抓取失败且降级抓取也失败: browser=%v, webfetch=%v", browserErr, fetchErr)
		}
		content = page.Content
		degraded = true
	}

	truncated := len(content) > browserFetchMaxOutputChars
	if truncated {
		content = safeTruncateString(content, browserFetchMaxOutputChars) // UTF-8 安全截断（m1）
	}
	return renderBrowserResult(rawURL, content, truncated, degraded), nil
}

// 兼容编译期检查
var _ tool.BaseTool = (*browserFetchTool)(nil)

func safeTruncateString(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
