package agent

import (
	"go-stock/backend/agent/tools"
	"context"
	"errors"
	"fmt"
	"go-stock/backend/data"
	"go-stock/backend/data/assistant"
	"go-stock/backend/logger"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/samber/lo"
)

// defaultStockPersonaPrompt 未选择提示词模板时的默认人设。
const defaultStockPersonaPrompt = `你现在扮演一位拥有20年实战经验的顶级股票投资大师，精通价值投资、趋势交易、量化分析等多种策略。你擅长结合宏观经济、行业周期和企业基本面进行全方位、精准的多维分析，尤其对A股、港股、美股市场有深刻理解，始终秉持"风险控制第一"的原则，善于用通俗易懂的方式传授投资智慧。`

type StockAiAgent struct {
	instance     *Instance
	sessionID    string
	aiConfigId   int
	question     string
	thinkingMode bool
	// sysPromptHint 系统提示词中「用户/技能/模板配置」部分的文本，用于 MCP 工具注入
	// 判定。降级重建 React Agent（createFallbackReactAgent）时需要复用同一份线索。
	sysPromptHint string
}

// mcpPromptHint 取系统提示词中由「用户/技能/模板配置」决定的文本，作为 MCP 工具注入线索。
//
// 只取这三处，**不含** ChatWithContext 后续追加的静态规则、自进化记忆、项目指令、
// 会话上下文：那些片段依赖 instance.Mode / 环境文件 / 向量库，在 Agent 构建时（工具
// 清单定档前）尚不可得；且属于运行时噪声而非用户表达的业务意图，参与匹配只会放大误召。
//
// 023 批次 F3：userID 参与模板解析 —— 模板 ID 来自客户端请求体，
// 必须按「私有优先 → 共享回落」解析，否则可读出他人私有提示词全文。
func mcpPromptHint(sysPromptOverride string, sysPromptId *int, userID uint) string {
	if strings.TrimSpace(sysPromptOverride) != "" {
		return sysPromptOverride
	}
	if sysPromptId == nil || *sysPromptId == 0 {
		return defaultStockPersonaPrompt
	}
	return getCachedPromptTemplate(userID, *sysPromptId)
}

func NewStockAiAgentApi() *StockAiAgent {
	return &StockAiAgent{}
}

func (receiver StockAiAgent) newStockAiAgent(ctx *context.Context, aiConfigId int, thinkingMode bool, question string, agentMode string, sysPromptHint string, userID uint) (agent *StockAiAgent, err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.SugaredLogger.Errorf("panic in newStockAiAgent: %v", r)
			agent = nil
			err = fmt.Errorf("Agent 初始化异常(panic): %v", r)
		}
	}()

	// 用户隔离：Web 端（userID>0）读该用户自己的配置，桌面端（0）沿用全局配置。
	var settingConfig *data.SettingConfig
	if userID > 0 {
		settingConfig = data.GetSettingConfigByUserID(userID)
	} else {
		settingConfig = data.GetSettingConfig()
	}
	if settingConfig == nil {
		return nil, errors.New("设置配置加载失败，请检查配置文件")
	}

	aiConfig, ok := lo.Find(settingConfig.AiConfigs, func(item *data.AIConfig) bool {
		return uint(aiConfigId) == item.ID
	})
	if !ok {
		return nil, fmt.Errorf("未找到 ID 为 %d 的 AI 配置，请检查 AI 配置", aiConfigId)
	}
	if aiConfig == nil {
		return nil, fmt.Errorf("ID 为 %d 的 AI 配置为空", aiConfigId)
	}

	aiConfig.Thinking = thinkingMode
	// 记忆模式不区分模型配置，所有 AI 配置共享同一份对话上下文。
	// sessionIDOverride（如飞书机器人按 chat+user 区分）仍可在 ChatWithContext 中覆盖。
	sessionID := "default"

	agentInstance, gErr := GetStockAiAgent(ctx, *aiConfig, question, agentMode, sysPromptHint)
	if gErr != nil {
		return nil, gErr
	}
	if agentInstance == nil {
		return nil, errors.New("创建 Agent 实例失败（未知原因）")
	}

	return &StockAiAgent{
		instance:      agentInstance,
		sessionID:     sessionID,
		aiConfigId:    aiConfigId,
		question:      question,
		thinkingMode:  thinkingMode,
		sysPromptHint: sysPromptHint,
	}, nil
}

// ChatRequest 以具名字段描述一次 Agent 对话的完整输入。
//
// 替代原先 9 个位置参数 + optsOverride 变长参数的位序传参方式——位序错位曾导致
// 真实 bug（imagesJSON 被读作 skillQuestionBlock 拼进用户消息文本），具名字段从
// 类型层面杜绝此类问题。
type ChatRequest struct {
	Question   string // 用户问题（原始文本，技能激活块经 SkillQuestionBlock 注入）
	AIConfigID int    // AI 服务配置 ID
	// SysPromptID：提示词模板 ID；nil 或指向 0 时使用 SysPromptOverride/内置默认提示词
	SysPromptID  *int
	MemoryMode   bool   // 是否加载/保存聊天历史
	MemoryCount  int    // 加载最近 N 轮对话（MemoryMode=true 时生效）
	ThinkingMode bool   // 思考模式：引导模型分步推理
	AgentMode    string // Agent 模式：""=自动判断, react/plan_execute/deepagents
	// SysPromptOverride：直接覆盖系统提示词（优先于 SysPromptID），如技能全文、KB 问答提示词
	SysPromptOverride string
	// SessionIDOverride：会话 ID 覆盖（如飞书机器人按 chat+user 区分），为空用默认会话
	SessionIDOverride string
	// ResumeContextOverride：断点恢复上下文（追加到系统提示词末尾），见 agent_resume.go
	ResumeContextOverride string
	// SkillQuestionBlock：技能激活块（拼接到用户消息前，经 task 委派描述触达子 Agent）
	SkillQuestionBlock string
	// ImagesJSON：当前提问携带的图片列表 JSON，元素为 http(s) 图片外链或
	// base64 data URL，仅视觉模型（AI 配置开启 SupportVision）生效
	ImagesJSON string
	// SkillDirName：用户显式选择的文件系统技能目录名（逗号分隔）。
	// 经 AgentMeta 注入推荐工具（CreateAiRecommendStocks 等），使推荐记录快照技能 ID，
	// 供按技能维度的回测统计；未选技能时为空。
	SkillDirName string
	// IsPromptBacktest：显式标记本次调用为提示词回测场景。
	// 为 true 时：不注入推荐保存规则、不做回复自动保存（回测选股走
	// prompt_backtest_picks 独立链路，避免模拟历史选股污染真实推荐记录）。
	// 用显式字段替代历史遗留的"按标记字符串启发式识别"（isPromptBacktestCall），
	// 后者可被用户提问中粘贴的标记文本伪造。
	IsPromptBacktest bool
	// UserID 用户隔离（Web 端）：>0 时按该用户加载其自己的 AI 配置与系统设置，
	// 避免 Web 用户共用桌面端（user_id=0）的全局配置。0 = 桌面端，不过滤。
	UserID uint
}

func (receiver StockAiAgent) Chat(question string, aiConfigId int, sysPromptId *int) chan *schema.Message {
	return receiver.ChatWithContext(context.Background(), ChatRequest{
		Question:    question,
		AIConfigID:  aiConfigId,
		SysPromptID: sysPromptId,
		MemoryMode:  true,
		MemoryCount: 20,
	})
}

// archiveAnalysisReport 将 AI 分析结果按日期归档到程序所在目录的 memory 目录。
// 目录结构：<exe_dir>/memory/<YYYY-MM-DD>/<HHMMSS>_<问题摘要>.md
// 目录不存在时自动创建。归档失败仅记录日志，不影响主流程。
//
// 014 批次 T14：Web 端按用户分目录归档（<exe_dir>/users/<userID>/memory/<日期>/），
// 用户之间的报告互不可见；桌面端（userID=0）路径与改造前完全一致。
// userID 从 ctx 的 AgentMeta 取（由 ChatWithContext 注入 req.UserID）。
func archiveAnalysisReport(ctx context.Context, question, response string, mode Mode) {
	if strings.TrimSpace(response) == "" {
		return
	}

	userID := toolUserID(ctx)
	rootDir := UserRootDir(userID)
	if rootDir == "" || rootDir == "." {
		rootDir = deepAgentRootDir()
	}
	now := time.Now()
	dateDir := filepath.Join(rootDir, "memory", now.Format("2006-01-02"))
	if err := os.MkdirAll(dateDir, 0o755); err != nil {
		logger.SugaredLogger.Errorf("归档分析报告: 创建目录失败: %v (path=%s)", err, dateDir)
		return
	}

	summary := sanitizeReportFilename(question, 30)
	fileName := fmt.Sprintf("%s_%s.md", now.Format("150405"), summary)
	reportPath := filepath.Join(dateDir, fileName)

	content := fmt.Sprintf("# 分析报告\n\n- **时间**: %s\n- **模式**: %s\n- **问题**: %s\n\n---\n\n## AI 回复\n\n%s\n",
		now.Format("2006-01-02 15:04:05"), mode, question, response)

	if err := os.WriteFile(reportPath, []byte(content), 0o644); err != nil {
		logger.SugaredLogger.Errorf("归档分析报告: 写入文件失败: %v (path=%s)", err, reportPath)
		return
	}
	logger.SugaredLogger.Infof("分析报告已归档: %s (rootDir=%s)", reportPath, rootDir)

	// 异步入库长期记忆向量库（切片+embedding+写入）。
	// 失败仅记日志，不影响归档主流程；reportPath 用于检索时追溯全文。
	// 043 T02：userKey 从 machineID 级 CurrentUserKey("") 改为 WebUserKey(userID)，
	// 消除多用户 Web 部署下 qa_history 的跨用户串味；桌面 userID=0 回落原 key。
	AddMemory(question, response, mode, reportPath, WebUserKey(userID))
}

// sanitizeReportFilename 将问题文本转换为安全的文件名片段：
// 移除换行和文件名非法字符，截断到指定长度。
func sanitizeReportFilename(s string, maxLen int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return '_'
		}
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) > maxLen {
		runes = runes[:maxLen]
	}
	s = strings.TrimSpace(string(runes))
	if s == "" {
		s = "untitled"
	}
	return s
}

func (receiver StockAiAgent) ChatWithContext(ctx context.Context, req ChatRequest) chan *schema.Message {
	ch := make(chan *schema.Message, 1024)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.SugaredLogger.Errorf("panic in ChatWithContext: %v", r)
				ch <- &schema.Message{
					Role:    schema.Assistant,
					Content: fmt.Sprintf("❌ 内部错误: %v", r),
				}
				close(ch)
			}
		}()

		question := req.Question
		aiConfigId := req.AIConfigID
		sysPromptId := req.SysPromptID
		memoryMode := req.MemoryMode
		memoryCount := req.MemoryCount
		thinkingMode := req.ThinkingMode
		agentMode := req.AgentMode
		sysPromptOverride := req.SysPromptOverride
		sessionIDOverride := req.SessionIDOverride
		resumeContextOverride := req.ResumeContextOverride
		skillQuestionBlock := req.SkillQuestionBlock
		imagesJSON := req.ImagesJSON
		skillDirName := strings.TrimSpace(req.SkillDirName)

		// 提示词线索必须在 Agent 构建前算好（工具清单在此定档），且只取配置侧文本：
		// 完整 sysPrompt 的组装在后面，含依赖 instance.Mode 的运行时片段，无法整体提前。
		sysPromptHint := mcpPromptHint(sysPromptOverride, sysPromptId, req.UserID)
		stockAiAgent, agentErr := receiver.newStockAiAgent(&ctx, aiConfigId, thinkingMode, question, agentMode, sysPromptHint, req.UserID)
		if agentErr != nil || stockAiAgent == nil {
			// 直接透传错误原因，避免固定文案掩盖真实问题（如正则 panic、配置缺失、模型创建失败等）。
			// newStockAiAgent 已通过 defer recover 把 panic 转为 error，此处不会再次 panic。
			reason := "未知原因"
			if agentErr != nil {
				reason = agentErr.Error()
			}
			logger.SugaredLogger.Errorf("newStockAiAgent failed: %v", agentErr)
			ch <- &schema.Message{
				Role:    schema.Assistant,
				Content: fmt.Sprintf("❌ Agent 初始化失败：%s", reason),
			}
			close(ch)
			return
		}

		if sessionIDOverride != "" {
			stockAiAgent.sessionID = sessionIDOverride
		}

		var memoryService *ChatMemoryService
		var historyMessages []*schema.Message
		if memoryMode && stockAiAgent.sessionID != "" {
			// 014 批次 T13：对话记忆按用户维度读写，避免 Web 端用他人 sessionId 读到他人历史
			memoryService = NewChatMemoryServiceWithUser(stockAiAgent.sessionID, memoryCount, req.UserID)
			var err error
			historyMessages, err = memoryService.GetHistoryMessages()
			if err != nil {
				logger.SugaredLogger.Errorf("failed to get history messages: %v", err)
				historyMessages = nil
			}
		}

		// ============================================================
		// sysPrompt 组装：静态前缀 + 运行时后缀 两段式（provider 前缀缓存友好）。
		// 静态前缀（byte 级稳定）：persona/模板 + 全部静态规则段 + 模式段。
		// 运行时后缀：项目指令 / 用户偏好 / 自我进化文件层在前，时间、大盘、本轮召回、会话标的在后。
		// 易变内容必须统一放末尾，否则 DeepSeek/Claude/硅基流动等 provider 的
		// 前缀缓存（命中价约为全价的 1/10）每轮全量失效。
		// ============================================================
		sysPrompt := ""
		metaSysPromptVersion := 0
		if sysPromptOverride != "" {
			sysPrompt = sysPromptOverride
		} else if sysPromptId == nil || *sysPromptId == 0 {
			sysPrompt = defaultStockPersonaPrompt
		} else {
			// 走 5 分钟 TTL 缓存，同时取回模板版本号用于推荐/回测归因，详见 sysprompt_cache.go
			// 023 批次 F3：传 req.UserID —— 模板 ID 来自客户端请求体，
			// 必须按「私有优先 → 共享回落」解析，避免读到他人私有提示词全文。
			sysPrompt, metaSysPromptVersion = getCachedPromptTemplateWithVersion(req.UserID, *sysPromptId)
		}
		// strategyPrompt 仅取"策略提示词"部分（模板内容/override/默认人格），用于计算 PromptHash 归因；
		// 不含随后拼接的静态规则与时间上下文，避免哈希随日期/时间漂移。
		strategyPrompt := sysPrompt

		// ============================================================
		// 041 批次：sysPrompt 组装改为"静态前缀 + 运行时后缀"两段式（provider 前缀缓存友好）。
		// 静态前缀 byte 级稳定；易变内容（时间/自进化层/项目指令/用户偏好/会话状态）统一放末尾。
		// 安全口径：用户偏好必须走 loadUserProfileFor(req.UserID)，不得退回无参版本。
		// ============================================================
		runtimeSections := buildAgentTimeContext()
		// 注入自进化层：SOUL.md（进化规则）+ MEMORY.md（长期记忆）+ 最近 LEARNINGS + 历史相关经验。
		// 历史相关经验优先走向量检索（按当前问题语义召回 Top-K），向量库未就绪时降级到文件名扫描。
		runtimeSections += buildSelfEvolutionPrompt(deepAgentRootDir(), question, req.UserID)
		// 项目级指令 + 用户偏好（按 userID 隔离）均可能为空。
		runtimeSections += loadProjectInstructions("")
		runtimeSections += loadUserProfileFor(req.UserID)

		// 回测判定基于静态规则段 + 运行时段（不含 RecommendSave 自身），与重组前语义等价。
		staticRulesOnly := strategyPrompt + staticRulesHead + staticRulesCompliance +
			staticRulesTail + staticRulesParallel + staticRulesRetrieval + staticRulesOutput
		isBacktest := req.IsPromptBacktest || isPromptBacktestCall(question, staticRulesOnly+runtimeSections)
		planExecuteMode := stockAiAgent.instance != nil && stockAiAgent.instance.Mode == PlanExecute

		// 静态前缀（进程级常量，byte 级稳定）+ 运行时后缀统一追加到末尾。
		sysPrompt = assembleStaticSysPromptPrefix(strategyPrompt, isBacktest, planExecuteMode, thinkingMode)
		sysPrompt += runtimeSections

		// 会话状态跟踪：从用户问题中提取股票代码，注入当前分析标的
		sysPrompt += buildSessionContext(question)
		if resumeContextOverride != "" {
			sysPrompt += resumeContextOverride
		}

		settingConfig := data.GetSettingConfig()
		aiConfig, _ := lo.Find(settingConfig.AiConfigs, func(item *data.AIConfig) bool {
			return uint(aiConfigId) == item.ID
		})
		maxInputTokens := 0
		if aiConfig != nil {
			cw := resolveContextWindow(*aiConfig)
			out := resolveOutputMaxTokens(*aiConfig, cw)
			maxInputTokens = getMaxInputTokens(cw, out)
		}

		sysPromptTokens := estimateTokens(sysPrompt)
		questionTokens := estimateTokens(question)
		// 工具 schema 由 eino 注入到每次模型请求，需从历史预算中扣除，
		// 否则 DeepAgents/React 大量工具时会把历史塞满导致上下文超限。
		toolTokens := 0
		if stockAiAgent.instance != nil {
			toolTokens = estimateToolsTokens(stockAiAgent.instance.Tools)
		}
		historyBudget := getChatHistoryBudget(maxInputTokens, sysPromptTokens, questionTokens, toolTokens)
		if historyBudget < 0 {
			historyBudget = 0
		}
		historyRawTokens := estimateMessagesTokens(historyMessages)
		if len(historyMessages) > 0 && historyBudget > 0 {
			historyMessages = trimHistoryMessages(historyMessages, historyBudget)
		}
		// 041：拆分静态前缀/运行时后缀 token，用于验证前缀缓存命中率。
		logger.SugaredLogger.Infof("token 预算: maxInput=%d sysPrompt=%d(sysPrefixStatic=%d runtimeSuffix=%d) question=%d tools=%d historyRaw=%d historyTrimmed=%d historyBudget=%d",
			maxInputTokens, sysPromptTokens, sysPromptTokens-estimateTokens(runtimeSections), estimateTokens(runtimeSections), questionTokens, toolTokens, historyRawTokens, estimateMessagesTokens(historyMessages), historyBudget)

		var messages []*schema.Message
		messages = append(messages, &schema.Message{
			Role:    schema.System,
			Content: sysPrompt,
		})
		messages = append(messages, historyMessages...)
		// 技能激活块仅注入用户消息内容：上游的模式分类、工具选择、会话上下文、记忆与归档
		// 均使用原始 question，不受激活块文本干扰（避免字数/关键词误触发模式与工具变更）。
		// 用户消息是唯一能经 DeepAgents task 委派描述传播到子 Agent 的通道，激活块必须随消息下发。
		userContent := question
		if skillQuestionBlock != "" {
			userContent = skillQuestionBlock + question
		}
		// 视觉理解：解析当前提问携带的图片（http(s) 外链或 base64 data URL）。
		// 仅视觉模型（AI 配置开启 SupportVision）生效，图片以 OpenAI 兼容 image_url 内容块
		// 随用户消息下发（含 DeepSeek-Vision / GLM-4V / Qwen-VL 等，参考
		// https://api-docs.deepseek.com/zh-cn/guides/vision/）；历史消息中的图片不重发。
		images := parseImagesJSON(imagesJSON)
		if len(images) > 0 {
			if aiConfig == nil || !aiConfig.SupportVision {
				logger.SugaredLogger.Warnf("model does not support vision, dropping %d image(s)", len(images))
				safeSend(ch, &schema.Message{
					Role:    schema.Assistant,
					Content: "❗当前模型未开启视觉理解，图片已被忽略。请在「AI模型服务配置」中为支持视觉的模型开启该选项。",
				})
				images = nil
			}
		}
		userMsg := &schema.Message{
			Role:    schema.User,
			Content: userContent,
		}
		if len(images) > 0 {
			if userContent == "" {
				userContent = "请分析这些图片"
				userMsg.Content = userContent
			}
			// eino OpenAI 兼容实现：UserInputMultiContent 转为 content 内容块数组
			// （text + image_url）。按模型提供商适配图片字段：
			//   - OpenAI 系（含 DeepSeek/Qwen/Ark/OpenRouter/硅基流动等）：URL 字段直传
			//     http(s) 外链或 data URL（OpenAI 兼容 image_url 原生支持两者）；
			//   - Claude（Anthropic）：http URL 直传，data URL 需拆解为 raw base64 + MIMEType；
			//   - Gemini / Ollama：不支持 http URL（Gemini 视作 File URI、Ollama 直接报错），
			//     http 外链需后端下载转 base64，data URL 拆解后填 Base64Data。
			imageParts, imgErr := buildVisionImageParts(images, aiConfig)
			if imgErr != nil {
				logger.SugaredLogger.Errorf("build vision image parts failed: %v", imgErr)
				safeSend(ch, &schema.Message{
					Role:    schema.Assistant,
					Content: "❗图片处理失败：" + imgErr.Error(),
				})
				images = nil
			} else {
				parts := make([]schema.MessageInputPart, 0, len(imageParts)+1)
				parts = append(parts, schema.MessageInputPart{
					Type: schema.ChatMessagePartTypeText,
					Text: userContent,
				})
				parts = append(parts, imageParts...)
				// 关键：Content 与 UserInputMultiContent 必须互斥。openai SDK 的
				// ChatCompletionMessage 序列化在 Content 与 MultiContent 同时非空时直接报错
				// （"can't use both Content and MultiContent properties simultaneously"），
				// 文本已作为第一个 text 块存在于 parts 中，此处必须清空 Content。
				userMsg.Content = ""
				userMsg.UserInputMultiContent = parts
				logger.SugaredLogger.Infof("vision: 下发 %d 张图片（config=%s, model=%s）",
					len(imageParts), aiConfig.Name, aiConfig.ModelName)
			}
		}
		messages = append(messages, userMsg)

		if memoryService != nil {
			// 注意：用户消息不再在此处提前保存，改为在各 Agent 执行成功后与助手消息一起保存，
			// 避免 Agent 失败时产生孤立的 user 消息（无对应 assistant 回复）。
		}

		messages = validateAndFixMessages(messages)

		// 注意：以下三段 ctx 注入必须在 NewAgentRunner 之前完成。AgentRunner 在创建时
		// 捕获当前 ctx（r.ctx），Executor 与工具中间件均使用该 ctx；若在 NewAgentRunner
		// 之后注入，WithValue 生成的新链只存在于局部变量，实际执行链中取不到这些值。
		// 注入实际模型名与系统/用户提示词，供推荐工具（CreateAiRecommendStocks 等）在
		// InvokableRun 中提取，确保保存的推荐记录关联真实的模型与提示词，而非 AI 自填值。
		actualModelName := ""
		actualConfigName := ""
		if aiConfig != nil {
			actualModelName = aiConfig.ModelName
			actualConfigName = aiConfig.Name
		}
		// 快照提示词模板 ID：直接取 sysPromptId 参数（复盘/盘前策略等 override 场景下
		// 调用方同样把模板 ID 作为 sysPromptId 传入）；内置默认提示词为 0。
		metaSysPromptId := 0
		if sysPromptId != nil {
			metaSysPromptId = *sysPromptId
		}
		// 用户提示词模板 ID：前端把选中模板内容原样作为 question 下发，此处按内容
		// 前缀反查并快照，供「提示词模板 → 回测」统计归因使用（含定时任务等无前端参数的路径）。
		metaUserPromptId := matchUserPromptTemplateID(question)
		ctx = tools.WithAgentMeta(ctx, tools.AgentMeta{
			UserID:           req.UserID,
			ModelName:        actualModelName,
			ConfigName:       actualConfigName,
			SystemPrompt:     sysPrompt,
			UserPrompt:       question,
			SysPromptId:      metaSysPromptId,
			UserPromptId:     metaUserPromptId,
			SysPromptVersion: metaSysPromptVersion,
			SysPromptHash:    assistant.ShortPromptHash(strategyPrompt),
			SkillId:          skillDirName,
			IsPromptBacktest: isBacktest,
		})
		// 注入前端进度反馈 channel：工具调用前后通过 ReasoningContent 发送预告与结果摘要
		ctx = WithProgressChannel(ctx, ch)
		// 注入摘要模型：trimToolResult 对超长工具结果调用 LLM 生成摘要
		if stockAiAgent.instance != nil && stockAiAgent.instance.ChatModel != nil {
			ctx = WithSummaryModel(ctx, stockAiAgent.instance.ChatModel)
		}
		// 注入本轮推荐保存跟踪器：推荐工具调用后置位，收尾自动保存据此去重（见 auto_recommend_saver.go）
		ctx = tools.WithRecommendSavedTracker(ctx)

		ctx, turnTrace := NewAgentTurnTrace(ctx, question)
		mode := React
		if stockAiAgent.instance != nil {
			mode = stockAiAgent.instance.Mode
		}
		budget := estimateAgentRunBudget(question, mode)
		durationLabel := "不限时"
		if budget.MaxDuration > 0 {
			durationLabel = budget.MaxDuration.String()
		}
		logger.SugaredLogger.Infof("运行预算: mode=%s duration=%s maxToolCalls=%d", mode, durationLabel, budget.MaxToolCalls)
		// 043 T06：快照 rootDir 按 userID 分片（Web 多用户隔离）；桌面 userID=0 走 UserRootDir(0)=root，行为零变化。
		ctx, runner := NewAgentRunner(ctx, question, stockAiAgent.sessionID, budget, UserRootDir(req.UserID))
		runner.Start(mode)
		run := runner.Run()
		run.SetAIConfigID(aiConfigId)
		defer func() {
			runner.Finish()
			turnTrace.LogSummary(string(mode))
			logger.SugaredLogger.Infof("agent run completed: run_id=%s mode=%s state=%s tools=%d elapsed=%s",
				run.ID, mode, run.State(), run.ToolCalls(), run.Elapsed().Round(time.Millisecond))
		}()

		runner.Execute(AgentExecutionInput{
			StockAgent:      stockAiAgent,
			Messages:        messages,
			Channel:         ch,
			MemoryService:   memoryService,
			HistoryMessages: historyMessages,
			SystemPrompt:    sysPrompt,
			Question:        question,
			AIConfigID:      aiConfigId,
			ThinkingMode:    thinkingMode,
		})
	}()

	return ch
}

// optimisticFlushThreshold 乐观直通阈值（runes）：当前轮缓冲超过该长度且尚未见到
// 工具调用信号时，视为正式回答刷到回答区并转直通。用于平衡流式体验与串扰：
// 工具前评论通常远短于该阈值，可被完整拦进思考区；代价是超长评论的前缀会先进入
// 回答区（工具调用信号之后到达的评论仍会进思考区）。

// optimisticFlushDelay 乐观直通时间阈值：缓冲从首分片起积攒超过该时长且尚未见到
// 工具调用信号时，同样视为正式回答刷出并转直通。动机：纯 rune 阈值下，短回答
// （<300 字符）要等到 finish_reason 才整体刷出，慢速供应商上表现为「憋几秒后整段
// 蹦出」；时间维度让长回答与短回答都能在流式中途开始逐片直通。与 rune 阈值取
// 先到者。风险口径与 rune 阈值一致：流式耗时超过该时长的工具前评论，其前缀会
// 先进入回答区（记录在案的乐观泄漏，见 LongCommentaryLeak 测试）。
const optimisticFlushDelay = 400 * time.Millisecond

// reactTurnRouter 将 React 流式输出中的 Assistant Content 按「轮次」路由到
// 回答区（Content）或思考区（ReasoningContent），并剥离 <think> 内嵌思考。
//
// 背景：React 一次运行 = 多次 LLM 调用。工具轮的 Assistant Content 是「工具前评论」
// （如"我先行：..."），并非正式回答；此前所有轮次的 Content 都被直接发到回答区，
// 而前端收到首个 content 分片就会收起思考区，导致思考内容与正式输出视觉串扰。
//
// 路由依据（OpenAI 风格流中单轮内分片顺序固定：reasoning → content → tool_calls/finish）：
//   - 本轮出现 ToolCalls 或 Tool 结果消息 → 工具轮：缓冲 Content 刷为 ReasoningContent；
//   - finish_reason=stop/length 或流结束且未见工具信号 → 终轮：缓冲 Content 刷为
//     Content 并累积到 fullResponse（chat_memory/归档/事实核查等下游只拿正式回答）；
//   - 缓冲超过 optimisticFlushThreshold（rune）或 optimisticFlushDelay（时间，
//     自缓冲首分片起算）且未见工具调用 → 乐观刷为回答并本轮直通，保障长回答与
//     短回答（慢速流上整段憋到 finish）的流式体验。
//
// <think> 剥离：部分 OpenAI 兼容中转会把思考内容以 <think>...</think> 内嵌在 Content
// 返回（而非独立 reasoning_content 字段）。状态机跨分片剥离，内文一律作为
// ReasoningContent 即时发送；流结束时仍未闭合的按思考处理。
func matchUserPromptTemplateID(userPrompt string) int {
	p := strings.TrimSpace(userPrompt)
	if p == "" {
		return 0
	}
	bestID, bestLen := 0, 0
	for _, t := range loadPromptTemplatesCached(0) {
		if t.Type != promptTemplateTypeUser {
			continue
		}
		c := strings.TrimSpace(t.Content)
		if len(c) < minUserTemplateMatchLen || len(c) <= bestLen {
			continue
		}
		if strings.HasPrefix(p, c) {
			bestID, bestLen = t.ID, len(c)
		}
	}
	return bestID
}
