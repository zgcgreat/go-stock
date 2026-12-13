package data

import (
	"context"
	"fmt"

	"github.com/samber/lo"
)

// @Author spark
// @Date 2025/1/16 13:19
// @Desc
// -----------------------------------------------------------------------------------
type OpenAi struct {
	ContextWindow    int `json:"context_window"` // 044: 模型上下文窗口
	ctx              context.Context
	BaseUrl          string  `json:"base_url"`
	ApiKey           string  `json:"api_key"`
	Model            string  `json:"model"`
	MaxTokens        int     `json:"max_tokens"`
	Temperature      float64 `json:"temperature"`
	Prompt           string  `json:"prompt"`
	TimeOut          int     `json:"time_out"`
	QuestionTemplate string  `json:"question_template"`
	CrawlTimeOut     int64   `json:"crawl_time_out"`
	KDays            int64   `json:"kDays"`
	BrowserPath      string  `json:"browser_path"`
	HttpProxy        string  `json:"httpProxy"`
	HttpProxyEnabled bool    `json:"httpProxyEnabled"`
	ExtraHeaders     string  `json:"extra_headers"`
	// SupportVision 模型是否支持视觉理解（图片输入）。仅视觉模型可将图片作为 image_url 内容块发送。
	SupportVision bool `json:"support_vision"`
	// ConfigName 用户自定义 AI 配置名（如"四维共振策略"），与真实模型名 Model 分开记录，
	// 避免配置名混入模型维度统计。
	ConfigName string `json:"config_name"`
	ChatSource string `json:"-"`
	// UserID 用户隔离：本次对话的归属用户（Web 端 >0；桌面端/服务端级任务 0）。
	// 014 批次 F12：老 SSE 工具链（openai_tools.go → tool_registry.go 的 ToolHandler）
	// 通过本字段拿到归属，使工具层的私有数据查询按用户过滤。
	// 不放在 ctx 里是因为这条链路没有 context.Context 透传。
	UserID uint `json:"-"`
}

func (o *OpenAi) Ctx() context.Context     { return o.ctx }
func (o *OpenAi) GetBaseURL() string       { return o.BaseUrl }
func (o *OpenAi) GetAPIKey() string        { return o.ApiKey }
func (o *OpenAi) GetModel() string         { return o.Model }
func (o *OpenAi) GetMaxTokens() int        { return o.MaxTokens }
func (o *OpenAi) GetTemperature() float64  { return o.Temperature }
func (o *OpenAi) GetTimeout() int          { return o.TimeOut }
func (o *OpenAi) IsHttpProxyEnabled() bool { return o.HttpProxyEnabled }
func (o *OpenAi) GetHttpProxy() string     { return o.HttpProxy }

func (o OpenAi) String() string {
	return fmt.Sprintf("OpenAi{BaseUrl: %s, Model: %s, MaxTokens: %d, Temperature: %.2f, Prompt: %s, TimeOut: %d, QuestionTemplate: %s, CrawlTimeOut: %d, KDays: %d, BrowserPath: %s, ApiKey: [MASKED]}",
		o.BaseUrl, o.Model, o.MaxTokens, o.Temperature, o.Prompt, o.TimeOut, o.QuestionTemplate, o.CrawlTimeOut, o.KDays, o.BrowserPath)
}

// NewDeepSeekOpenAi 构造对话实例。
// 014 批次 F12：userID 变参 —— 传入时，工具链的私有数据查询按该用户过滤。
// 不传（桌面端、服务端级飞书机器人）时保持 0 = 不过滤。
//
// 022 批次（私有才隔离 / 共享只存一份）：
//
// 原实现固定用 GetSettingConfig() 取配置，而该函数**只加载 user_id=0 的全局配置**，
// 于是 Web 用户的**私有** AI 配置在定时任务 / Agent 链路永远解析不到
// （021 遗留①）。现在按「私有优先 → 共享回落」解析：
//
//	userID > 0 ：AI 配置走 ResolveAIConfigForUser（先查该用户的私有行，
//	              查不到再回落共享行）；设置项（prompt / questionTemplate 等）
//	              走 GetSettingConfigByUserID，用**该用户自己的**设置。
//	userID == 0：桌面端 / 服务端级任务，行为与改造前完全一致（全局语义）。
func NewDeepSeekOpenAi(ctx context.Context, aiConfigId int, userID ...uint) *OpenAi {
	uid := firstUserID(userID)

	var settingConfig *SettingConfig
	var aiConfig *AIConfig

	if uid > 0 {
		// Web 端：设置项用用户私有配置，AI 配置按私有优先 → 共享回落解析。
		settingConfig = GetSettingConfigByUserID(uid)
		if found, ok := ResolveAIConfigForUser(uid, aiConfigId); ok {
			aiConfig = found
		}
	} else {
		// 桌面端：全局语义，行为保持不变。
		settingConfig = GetSettingConfig()
		if found, ok := lo.Find(settingConfig.AiConfigs, func(item *AIConfig) bool {
			return uint(aiConfigId) == item.ID
		}); ok {
			aiConfig = found
		}
	}
	if aiConfig == nil {
		aiConfig = &AIConfig{}
	}
	if settingConfig == nil {
		settingConfig = &SettingConfig{}
	}

	if settingConfig.OpenAiEnable {
		if aiConfig.TimeOut <= 0 {
			aiConfig.TimeOut = 60 * 5
		}
		if settingConfig.CrawlTimeOut <= 0 {
			settingConfig.CrawlTimeOut = 60
		}
		if settingConfig.KDays < 30 {
			settingConfig.KDays = 60
		}
	}
	o := &OpenAi{
		ctx:              ctx,
		BaseUrl:          aiConfig.BaseUrl,
		ApiKey:           aiConfig.ApiKey,
		Model:            aiConfig.ModelName,
		ConfigName:       aiConfig.Name,
		MaxTokens:        aiConfig.MaxTokens,
		Temperature:      aiConfig.Temperature,
		TimeOut:          aiConfig.TimeOut,
		HttpProxy:        aiConfig.HttpProxy,
		HttpProxyEnabled: aiConfig.HttpProxyEnabled,
		ExtraHeaders:     aiConfig.ExtraHeaders,
		SupportVision:    aiConfig.SupportVision,
		Prompt:           settingConfig.Prompt,
		QuestionTemplate: settingConfig.QuestionTemplate,
		CrawlTimeOut:     settingConfig.CrawlTimeOut,
		KDays:            settingConfig.KDays,
		BrowserPath:      settingConfig.BrowserPath,
		UserID:           uid,
	}
	return o
}
