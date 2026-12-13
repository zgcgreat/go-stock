package toolkit

import "strings"

// ToolContext 封装一次工具调用时需要用到的上下文
type ToolContext struct {
	Question             string
	Messages             *[]map[string]any
	CurrentAIContent     *strings.Builder
	ReasoningContentText *strings.Builder
	CurrentCallID        string
	FuncName             string
	Ch                   chan map[string]any
	StreamResponseID     string
	Model                string
	Source               string
	SystemPrompt         string
	// UserID Web 端用户隔离（044：dev-web 工具写路径据此过滤）；桌面端 0。
	UserID uint
}
