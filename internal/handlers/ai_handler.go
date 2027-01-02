package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samber/lo"

	"go-stock/backend/agent"
	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/backend/models"
	"go-stock/internal/middleware"
)

// AIAnalyzeRequest AI分析请求
type AIAnalyzeRequest struct {
	StockCode   string `json:"stockCode"`
	StockName   string `json:"stockName"`
	Question    string `json:"question"`
	AIConfigID  int    `json:"aiConfigId"`
	SysPromptID *int   `json:"sysPromptId"`
	Thinking    bool   `json:"thinking"`
}

// AITradeAnalyze AI交易分析 - SSE流式返回
func AITradeAnalyze(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var req AIAnalyzeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	// 参数校验：stockCode / stockName / question 至少提供一个。
	// 旧逻辑在三者全空时会用默认问题「请分析当前市场行情」直接调用真实 LLM，
	// 空 body 请求也会触发模型调用并长时间挂起，这里改为 400 拒绝。
	req.StockCode = strings.TrimSpace(req.StockCode)
	req.StockName = strings.TrimSpace(req.StockName)
	req.Question = strings.TrimSpace(req.Question)
	if req.StockCode == "" && req.StockName == "" && req.Question == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "MISSING_FIELDS",
			"message": "请至少提供股票代码、股票名称或问题",
		})
		return
	}

	var questionBuilder strings.Builder
	if req.StockCode != "" {
		questionBuilder.WriteString(fmt.Sprintf("股票代码: %s", req.StockCode))
	}
	if req.StockName != "" {
		questionBuilder.WriteString(fmt.Sprintf(" 股票名称: %s", req.StockName))
	}
	if req.Question != "" {
		questionBuilder.WriteString(fmt.Sprintf("\n问题: %s", req.Question))
	}
	question := questionBuilder.String()

	settingConfig := data.GetSettingConfigByUserID(userID)
	if settingConfig == nil || len(settingConfig.AiConfigs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "AI config not found",
			"message": "请先配置AI模型",
		})
		return
	}

	aiConfigID := req.AIConfigID
	if aiConfigID == 0 {
		aiConfigID = int(settingConfig.AiConfigs[0].ID)
	}

	// 获取真实模型名称
	modelName := ""
	aiConfig, found := lo.Find(settingConfig.AiConfigs, func(item *data.AIConfig) bool {
		return int(item.ID) == aiConfigID
	})
	if found {
		modelName = aiConfig.ModelName
	}

	chatID := fmt.Sprintf("web-%d-%d", userID, time.Now().Unix())

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Streaming not supported"})
		return
	}

	fmt.Fprintf(c.Writer, "event: chat_id\ndata: %s\n\n", chatID)
	flusher.Flush()

	aiAgent := agent.NewStockAiAgentApi()
	// 给流式模型调用加硬超时，避免上游模型无响应时请求无限挂起。
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	msgCh := aiAgent.ChatWithContext(ctx, agent.ChatRequest{
		Question:     question,
		AIConfigID:   aiConfigID,
		SysPromptID:  req.SysPromptID,
		MemoryCount:  10,
		ThinkingMode: req.Thinking,
		// 用户隔离：Web 端按当前登录用户加载其自己的 AI 配置
		UserID: userID,
	})

	var fullContent strings.Builder

	for msg := range msgCh {
		if msg == nil {
			continue
		}
		content := msg.Content
		if content != "" {
			fullContent.WriteString(content)
			fmt.Fprintf(c.Writer, "event: message\ndata: %s\n\n", content)
			flusher.Flush()
		}
	}

	fmt.Fprintf(c.Writer, "event: done\ndata: {\"chatId\":\"%s\"}\n\n", chatID)
	flusher.Flush()

	go func() {
		aiResult := &models.AIResponseResult{
			ChatId:    chatID,
			ModelName: modelName,
			StockCode: req.StockCode,
			StockName: req.StockName,
			Question:  req.Question,
			Content:   fullContent.String(),
			UserID:    userID,
		}
		db.Dao.Create(aiResult)
	}()
}

// GetAIResponses 获取AI分析结果列表
func GetAIResponses(c *gin.Context) {
	// 获取用户ID
	userID, _ := middleware.GetUserIDFromContext(c)

	page, _ := strconv.Atoi(c.Query("page"))
	if page <= 0 {
		page = 1
	}

	pageSize, _ := strconv.Atoi(c.Query("pageSize"))
	if pageSize <= 0 {
		pageSize = 20
	}

	offset := (page - 1) * pageSize

	var total int64
	var aiResponses []models.AIResponseResult

	query := db.Dao.Model(&models.AIResponseResult{}).Where("user_id = ?", userID)

	if chatId := c.Query("chatId"); chatId != "" {
		query = query.Where("chat_id LIKE ?", "%"+chatId+"%")
	}
	if stockCode := c.Query("stockCode"); stockCode != "" {
		query = query.Where("stock_code LIKE ?", "%"+stockCode+"%")
	}
	if stockName := c.Query("stockName"); stockName != "" {
		query = query.Where("stock_name LIKE ?", "%"+stockName+"%")
	}
	if question := c.Query("question"); question != "" {
		query = query.Where("question LIKE ?", "%"+question+"%")
	}
	if modelName := c.Query("modelName"); modelName != "" {
		query = query.Where("model_name LIKE ?", "%"+modelName+"%")
	}
	if startDate := c.Query("startDate"); startDate != "" {
		query = query.Where("created_at >= ?", startDate)
	}
	if endDate := c.Query("endDate"); endDate != "" {
		// endDate 加一天，用 < 比较，确保包含 endDate 当天全部时间
		endDateParsed, err := time.Parse("2006-01-02", endDate)
		if err == nil {
			nextDay := endDateParsed.AddDate(0, 0, 1).Format("2006-01-02")
			query = query.Where("created_at < ?", nextDay)
		} else {
			query = query.Where("created_at <= ?", endDate+" 23:59:59")
		}
	}

	query.Count(&total)
	err := query.Offset(offset).Limit(pageSize).Order("created_at DESC").Find(&aiResponses).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to fetch AI responses",
			"message": "获取AI分析结果失败",
		})
		return
	}

	totalPages := int(total) / pageSize
	if total%int64(pageSize) > 0 {
		totalPages++
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"list":       aiResponses,
			"total":      total,
			"page":       page,
			"pageSize":   pageSize,
			"totalPages": totalPages,
		},
	})
}

// DeleteAIResponse 删除AI分析结果（用户隔离：禁止删除他人记录）
func DeleteAIResponse(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid ID format",
			"message": "无效的ID格式",
		})
		return
	}

	// 用户隔离：必须验证记录属于当前用户
	var aiResponse models.AIResponseResult
	result := db.Dao.Where("id = ? AND user_id = ?", uint(id), userID).First(&aiResponse)
	if result.Error != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "AI response not found",
			"message": "未找到对应的AI分析结果",
		})
		return
	}

	if err := db.Dao.Delete(&aiResponse).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to delete AI response",
			"message": "删除AI分析结果失败",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "AI response deleted successfully",
	})
}

// GetAIConfigs 获取AI配置列表（public接口，返回当前用户的AI配置）
// 支持可选认证：登录用户获取自己的配置，未登录用户获取默认配置
func GetAIConfigs(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	// 022 批次：走 data.ListAIConfigsForUser（私有 + 共享回落），
	// 不受 openAiEnable 开关门控 —— 开关管的是「是否发起 AI 调用」，
	// 不是「用户能否管理自己的 AI 配置」；被门控会造成「保存设置清空 AI 配置」。
	aiConfigs := data.ListAIConfigsForUser(userID)
	if aiConfigs == nil {
		aiConfigs = make([]*data.AIConfig, 0)
	}

	// 014 批次 T07（D1）：AI 配置同样经白名单投影——apiKey / extraHeaders 不出响应体，
	// 只输出 <字段名>Configured 布尔位。
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    data.ToPublicAIConfigs(aiConfigs),
	})
}

// UpdateAiConfigs 更新 AI 模型服务配置（仅 AI 配置，不影响其他设置项）
func UpdateAiConfigs(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var aiConfigs []*data.AIConfig
	if err := c.ShouldBindJSON(&aiConfigs); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	if err := data.UpdateAiConfigsByUserID(userID, aiConfigs); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "保存成功",
	})
}

// AgentChat Agent模式聊天 - SSE流式（与桌面端 app_common.go ChatWithAgent 保持一致）
//
// 007 同步对齐上游多会话协议：
//   - 请求体新增 skillDirName（文件系统技能目录，逗号分隔多选），替代旧的 skillIds 拼提示词方案；
//     选中技能时忽略 sysPromptId（技能全文经 SysPromptOverride 覆盖系统提示词）。
//   - 每条 SSE 消息载荷带 sessionId，供前端按会话路由（多会话并行的关键）；
//   - 结束哨兵为 data: {"content":"agent-DONE","sessionId":...}（与桌面 Wails emit 同格式）。
func AgentChat(c *gin.Context) {
	var req struct {
		Question     string   `json:"question" binding:"required"`
		AIConfigID   int      `json:"aiConfigId"`
		SysPromptID  *int     `json:"sysPromptId"`
		SessionID    string   `json:"sessionId"`
		MemoryCount  int      `json:"memoryCount"`
		Thinking     bool     `json:"thinking"`
		AgentMode    string   `json:"agentMode"`
		SkillDirName string   `json:"skillDirName"`
		Images       []string `json:"images"` // 视觉理解：http(s) 外链或 base64 data URL，仅视觉模型生效
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	// 用户隔离：登录用户获取自己的配置，未登录用户获取默认配置（user_id=0）
	userID, _ := middleware.GetUserIDFromContext(c)
	settingConfig := data.GetSettingConfigByUserID(userID)
	if settingConfig == nil || len(settingConfig.AiConfigs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "AI config not found",
			"message": "请先配置AI模型",
		})
		return
	}

	aiConfigID := req.AIConfigID
	if aiConfigID == 0 {
		aiConfigID = int(settingConfig.AiConfigs[0].ID)
	}

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Streaming not supported"})
		return
	}

	// 使用 ChatWithContext（与桌面端一致，支持 context 取消和 thinking 模式）
	aiAgent := agent.NewStockAiAgentApi()
	memoryMode := req.SessionID != ""
	memoryCount := req.MemoryCount
	if memoryCount <= 0 {
		memoryCount = 10
	}

	// 视觉理解：图片列表序列化为 imagesJSON（ChatWithContext ImagesJSON），
	// 元素为 http(s) 外链或 base64 data URL，仅 SupportVision 模型生效。
	imagesJSON := ""
	if len(req.Images) > 0 {
		if b, err := json.Marshal(req.Images); err == nil {
			imagesJSON = string(b)
		}
	}

	// 技能选择（与桌面 buildSkillContext 同语义，见 skill_handler.go）：用户选定文件系统技能目录后，
	// 技能全文覆盖系统提示词（SysPromptOverride），激活块拼入用户消息，
	// 并将 SysPromptID 置空以彻底忽略用户选择的系统提示词。
	effectiveSysPromptId := req.SysPromptID
	skillPromptOverride := ""
	skillQuestionBlock := ""
	if strings.TrimSpace(req.SkillDirName) != "" {
		skillPromptOverride, skillQuestionBlock = buildSkillContext(req.SkillDirName)
		if skillPromptOverride == "" {
			logger.SugaredLogger.Warnf("AgentChat: 技能 %q 全部加载失败，回退到默认系统提示词", req.SkillDirName)
		} else {
			effectiveSysPromptId = nil
		}
	}

	msgCh := aiAgent.ChatWithContext(ctx, agent.ChatRequest{
		Question:           req.Question,
		AIConfigID:         aiConfigID,
		SysPromptID:        effectiveSysPromptId,
		MemoryMode:         memoryMode,
		MemoryCount:        memoryCount,
		ThinkingMode:       req.Thinking,
		AgentMode:          req.AgentMode,
		SysPromptOverride:  skillPromptOverride,
		SessionIDOverride:  req.SessionID,
		SkillQuestionBlock: skillQuestionBlock,
		SkillDirName:       req.SkillDirName,
		ImagesJSON:         imagesJSON,
		// 用户隔离：Web 端按当前登录用户加载其自己的 AI 配置
		UserID: userID,
	})

	for msg := range msgCh {
		if msg == nil {
			continue
		}

		// 创建符合前端期望的消息对象；sessionId 附加到每条载荷（前端按会话路由）
		responseData := make(map[string]interface{})
		responseData["role"] = "assistant"
		responseData["sessionId"] = req.SessionID

		// 同时发送 reasoning_content 和 content（与桌面端 Wails emit 保持一致）
		if msg.ReasoningContent != "" {
			responseData["reasoning_content"] = msg.ReasoningContent
		}
		if msg.Content != "" {
			responseData["content"] = msg.Content
		}

		// 检查是否有工具调用
		if len(msg.ToolCalls) > 0 {
			var toolCalls []map[string]interface{}
			for _, tc := range msg.ToolCalls {
				toolCall := map[string]interface{}{
					"id":   tc.ID,
					"type": tc.Type,
					"function": map[string]interface{}{
						"name":      tc.Function.Name,
						"arguments": tc.Function.Arguments,
					},
				}
				toolCalls = append(toolCalls, toolCall)
			}
			responseData["tool_calls"] = toolCalls
		}

		// 发送消息给客户端（与桌面端格式一致：data: {...}\n\n，无 event 行）
		raw, _ := json.Marshal(responseData)
		_, _ = c.Writer.Write([]byte("data: " + string(raw) + "\n\n"))
		flusher.Flush()
	}

	// 发送完成哨兵（与桌面端 Wails emit 同格式：content=agent-DONE + sessionId）
	donePayload := map[string]interface{}{
		"role":      "assistant",
		"content":   "agent-DONE",
		"sessionId": req.SessionID,
	}
	rawDone, _ := json.Marshal(donePayload)
	_, _ = c.Writer.Write([]byte("data: " + string(rawDone) + "\n\n"))
	flusher.Flush()
}

// UploadImageHandler 视觉理解图片上云：把 base64 图片（data URL 或纯 base64）托管到
// 免费图床（img.scdn.io）换取外链。桌面端走 Wails 绑定 UploadImageToImageBed，
// Web 端经此端点（AI 对话添加本地图时先换外链，失败由前端回退 base64 直传）。
func UploadImageHandler(c *gin.Context) {
	var req struct {
		Base64Data string `json:"base64Data" binding:"required"`
		FileName   string `json:"fileName"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    -1,
			"message": "参数错误: " + err.Error(),
		})
		return
	}
	url, err := data.UploadImageToImageBed(req.Base64Data, req.FileName)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"code":    -1,
			"message": "图床上传失败: " + err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{"url": url},
	})
}

// GetAIRecommendStocksList 获取AI推荐股票列表（用户隔离）
func GetAIRecommendStocksList(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	page, _ := strconv.Atoi(c.Query("page"))
	if page <= 0 {
		page = 1
	}

	pageSize, _ := strconv.Atoi(c.Query("pageSize"))
	if pageSize <= 0 {
		pageSize = 20
	}

	query := &models.AiRecommendStocksQuery{
		UserID:      userID,
		Page:        page,
		PageSize:    pageSize,
		ModelName:   c.Query("modelName"),
		StockName:   c.Query("stockName"),
		StockCode:   c.Query("stockCode"),
		BkName:      c.Query("bkName"),
		StartDate:   c.Query("startDate"),
		EndDate:     c.Query("endDate"),
		EnableAlert: nil,
	}

	// 处理 enableAlert 参数
	if enableAlertStr := c.Query("enableAlert"); enableAlertStr != "" {
		if enableAlertStr == "true" {
			enableAlert := true
			query.EnableAlert = &enableAlert
		} else if enableAlertStr == "false" {
			enableAlert := false
			query.EnableAlert = &enableAlert
		}
	}

	pageData, err := data.NewAiRecommendStocksService().GetAiRecommendStocksList(query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to fetch AI recommend stocks",
			"message": "获取AI推荐股票失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"list":       pageData.List,
			"total":      pageData.Total,
			"page":       pageData.Page,
			"pageSize":   pageData.PageSize,
			"totalPages": pageData.TotalPages,
		},
	})
}

// DeleteAIRecommendStock 删除AI推荐股票记录（用户隔离）
func DeleteAIRecommendStock(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid ID format",
			"message": "无效的ID格式",
		})
		return
	}

	err = data.NewAiRecommendStocksService().DeleteAiRecommendStocks(uint(id), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to delete AI recommend stock",
			"message": "删除失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "删除成功",
	})
}

// UpdateAIRecommendStockAlert 更新AI推荐股票预警状态（用户隔离）
func UpdateAIRecommendStockAlert(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var req struct {
		ID          uint `json:"id" binding:"required"`
		EnableAlert bool `json:"enableAlert"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	err := data.NewAiRecommendStocksService().UpdateAiRecommendStocksAlert(req.ID, userID, req.EnableAlert)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to update alert status",
			"message": "更新预警状态失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "更新成功",
	})
}

// GetAiAssistantSessionHandler 获取AI助手会话消息列表（用户隔离）
func GetAiAssistantSessionHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	sessionId := c.Query("sessionId")
	resp, err := data.GetAiAssistantSession(sessionId, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to get AI assistant session",
			"message": "获取会话失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    resp,
	})
}

// SaveAiAssistantSessionHandler 保存AI助手会话消息（用户隔离）
func SaveAiAssistantSessionHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var req struct {
		SessionId string                      `json:"sessionId" binding:"required"`
		Messages  []models.AiAssistantMessage `json:"messages" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	err := data.SaveAiAssistantSession(req.SessionId, userID, req.Messages)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to save AI assistant session",
			"message": "保存会话失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "保存成功",
	})
}

// ListAiAssistantSessionsHandler 列出AI助手所有会话
// 支持 keyword（模糊搜索会话正文）与 limit（返回条数，默认 10）查询参数
func ListAiAssistantSessionsHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	keyword := c.Query("keyword")
	limit, _ := strconv.Atoi(c.Query("limit"))
	list, err := data.ListAiAssistantSessions(userID, keyword, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "获取会话列表失败: " + err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    list,
	})
}

// DeleteAiAssistantSessionHandler 删除AI助手会话
func DeleteAiAssistantSessionHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	sessionId := c.Param("sessionId")
	if sessionId == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "sessionId不能为空",
		})
		return
	}
	err := data.DeleteAiAssistantSession(sessionId, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "删除会话失败: " + err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "删除成功",
	})
}

// RenameAiAssistantSessionHandler 重命名AI助手会话（设置自定义标题；空标题回退正文派生标题）
func RenameAiAssistantSessionHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	var req struct {
		SessionId string `json:"sessionId" binding:"required"`
		Title     string `json:"title"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}
	if err := data.RenameAiAssistantSession(req.SessionId, req.Title, userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "重命名会话失败: " + err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "重命名成功",
	})
}

// SetAiAssistantSessionPinnedHandler 设置AI助手会话置顶标记
func SetAiAssistantSessionPinnedHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	var req struct {
		SessionId string `json:"sessionId" binding:"required"`
		Pinned    bool   `json:"pinned"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}
	if err := data.SetAiAssistantSessionPinned(req.SessionId, req.Pinned, userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "设置置顶失败: " + err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "设置成功",
	})
}

// 辅助函数：序列化事件数据
func marshalEvent(data map[string]interface{}) string {
	bytes, _ := json.Marshal(data)
	return string(bytes)
}

// ResumeAgentChatHandler 从 Agent 运行快照恢复对话（043 T06）。
// SSE 输出格式与 AgentChat 完全一致（data: {...}\n\n，无 event 行，agent-DONE 哨兵），
// 前端可直接复用现有 ChatWithAgent 的流解析，只换请求 URL。
//
// 隔离：快照 rootDir 按 UserRootDir(userID) 分片（保存端与恢复端对称），
// 跨用户 runID 加载失败（Load 找不到文件）；恢复轮 ChatRequest.UserID=userID 保证工具/缓存隔离。
// ListResumableAgentRunsHandler 列出当前用户可恢复的 Agent 运行（按 userID 分片）。
// 只返回轻量快照元信息（ID/问题/会话/状态/时间），不含工具结果原始数据。
func ListResumableAgentRunsHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	root := agent.UserRootDir(userID)
	runs, err := agent.NewAgentRunCheckpointStore(root).ListIncomplete()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "获取可恢复任务失败: " + err.Error(), "data": []interface{}{}})
		return
	}
	items := make([]gin.H, 0, len(runs))
	for _, r := range runs {
		items = append(items, gin.H{
			"runId":     r.ID,
			"sessionId": r.SessionID,
			"question":  r.Question,
			"mode":      string(r.Mode),
			"state":     string(r.State),
			"startedAt": r.StartedAt,
			"updatedAt": r.UpdatedAt,
			"toolCalls": r.ToolCalls,
		})
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": items})
}

func ResumeAgentChatHandler(c *gin.Context) {
	var req struct {
		RunID       string `json:"runId" binding:"required"`
		AIConfigID  int    `json:"aiConfigId"`
		SysPromptID *int   `json:"sysPromptId"`
		SessionID   string `json:"sessionId"`
		MemoryCount int    `json:"memoryCount"`
		Thinking    bool   `json:"thinking"`
		AgentMode   string `json:"agentMode"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request data", "message": "请求参数错误: " + err.Error()})
		return
	}

	userID, _ := middleware.GetUserIDFromContext(c)
	settingConfig := data.GetSettingConfigByUserID(userID)
	if settingConfig == nil || len(settingConfig.AiConfigs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "AI config not found", "message": "请先配置AI模型"})
		return
	}
	aiConfigID := req.AIConfigID
	if aiConfigID == 0 {
		aiConfigID = int(settingConfig.AiConfigs[0].ID)
	}
	memoryCount := req.MemoryCount
	if memoryCount <= 0 {
		memoryCount = 10
	}

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Streaming not supported"})
		return
	}

	aiAgent := agent.NewStockAiAgentApi()
	msgCh := aiAgent.ResumeAgentRun(ctx, req.RunID, aiConfigID, req.SysPromptID, true, memoryCount, req.Thinking, req.AgentMode, userID)

	for msg := range msgCh {
		if msg == nil {
			continue
		}
		responseData := map[string]interface{}{"role": "assistant", "sessionId": req.SessionID}
		if msg.ReasoningContent != "" {
			responseData["reasoning_content"] = msg.ReasoningContent
		}
		if msg.Content != "" {
			responseData["content"] = msg.Content
		}
		if len(msg.ToolCalls) > 0 {
			var toolCalls []map[string]interface{}
			for _, tc := range msg.ToolCalls {
				toolCalls = append(toolCalls, map[string]interface{}{
					"id": tc.ID, "type": tc.Type,
					"function": map[string]interface{}{"name": tc.Function.Name, "arguments": tc.Function.Arguments},
				})
			}
			responseData["tool_calls"] = toolCalls
		}
		_, _ = c.Writer.Write([]byte("data: " + marshalEvent(responseData) + "\n\n"))
		flusher.Flush()
	}
	donePayload := map[string]interface{}{"role": "assistant", "content": "agent-DONE", "sessionId": req.SessionID}
	_, _ = c.Writer.Write([]byte("data: " + marshalEvent(donePayload) + "\n\n"))
	flusher.Flush()
}
