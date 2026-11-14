package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"go-stock/backend/agent"
	"go-stock/backend/data"
	"go-stock/backend/logger"
	"go-stock/backend/models"
)

// stockAnalysisTaskType 个股 AI 分析定时任务的类型。
//
// 与 backend/agent/cron_task_guard.go 的 SupportedCronTaskTypes 白名单、
// cron_task_api.go 的 executeTaskByType switch 分支三处必须保持一致
// （「白名单 ↔ 执行器」双向一致铁律）。
const stockAnalysisTaskType = "stock_analysis"

// ExportConfigHandler 导出配置（Web 分支强制脱敏）。
//
// 桌面端 app.ExportConfig 直接把整个 SettingConfig MarshalIndent 成 JSON，
// 其中包含 tushareToken / iwencaiApiKey / emApiKey / 各 AI 配置 apiKey 等**明文密钥**。
// Web 端是多用户环境，照搬会泄露密钥，因此只导出
// data.ToPublicSettingConfig 的脱敏投影：机密字段仅保留 <字段名>Configured 布尔位。
//
// 响应仍是字符串（与桌面端一致），settings.vue 的 message.info(res) 无需改动。
func ExportConfigHandler(c *gin.Context) {
	userID := getUserID(c)
	if userID == 0 {
		c.JSON(http.StatusForbidden, gin.H{"code": -1, "message": "未识别用户，拒绝导出"})
		return
	}

	cfg := data.GetSettingConfigByUserID(userID)
	// 必须走脱敏投影，禁止直接 Marshal cfg（会带出明文密钥）。
	publicCfg := data.ToPublicSettingConfig(cfg)
	// 022 批次：AI 配置列表与「配置导出」语义一致 —— 导出的是用户能看到的全部
	// AI 配置（私有 + 共享回落），共享配置以真实 ID 呈现（只存一份，不是复制品）。
	publicCfg["aiConfigs"] = data.ToPublicAIConfigs(data.ListAIConfigsForUser(userID))

	buf, err := json.MarshalIndent(publicCfg, "", "    ")
	if err != nil {
		logger.SugaredLogger.Errorf("导出配置序列化失败 userID=%d: %v", userID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": -1, "message": "导出失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": string(buf)})
}

// SetStockAICronHandler 设置（/ 关闭）个股的 AI 分析定时任务（用户隔离）。
//
// 桌面语义（app.go SetStockAICron）：写 FollowedStock.cron 字段 + 重建**内存** cron 条目。
// Web 端 scheduler 由 cron_tasks 表驱动（cronEntrys 按 CronTask.ID），没有「按股票代码的内存条目」，
// 但 backend/agent 已有 task_type=stock_analysis 的执行器（带 task.UserID 隔离），
// 因此把同一意图落成一条 stock_analysis 的 CronTask：
//   - FollowedStock.cron 仍然写入（前端回填读的就是这个字段，与桌面一致）；
//   - 同步 upsert CronTask（Target=股票代码，user_id=当前用户），由 scheduler 动态注册；
//     Web 重启后 initCronTasks 会从表里自动恢复调度；
//   - cron 传空 = 关闭该股票的定时分析（停用任务 + 摘除调度条目）。
//
// 铁律：userID 只来自认证上下文，不采信请求体。
func SetStockAICronHandler(c *gin.Context) {
	userID := getUserID(c)
	if userID == 0 {
		c.JSON(http.StatusForbidden, gin.H{"code": -1, "message": "未识别用户，拒绝操作"})
		return
	}

	var req struct {
		Code string `json:"code"`
		Cron string `json:"cron"`
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": -1, "message": "参数错误: " + err.Error()})
		return
	}

	code := strings.TrimSpace(req.Code)
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": -1, "message": "股票代码不能为空"})
		return
	}
	cronExpr := strings.TrimSpace(req.Cron)

	cronApi := agent.NewCronTaskApi()
	if cronExpr != "" {
		// 与桌面同为 6 位含秒格式（两边 cron.New 都带 WithSeconds()），此处用同一 parser 校验。
		if err := cronApi.ValidateCronExpr(cronExpr); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": -1, "message": "cron 表达式非法: " + err.Error()})
			return
		}
	}

	// 2) 股票名称 / 规范代码：优先用请求参数，其次查关注股表（同样按 userID 隔离）
	name := strings.TrimSpace(req.Name)
	canonicalCode := code
	if follow := data.NewStockDataApi().GetFollowedStockByStockCode(code, userID); follow.StockCode != "" {
		canonicalCode = follow.StockCode
		if name == "" {
			name = follow.Name
		}
	}
	if name == "" {
		// 关注股里没有名字（未关注该股）→ 用股票基础信息表兜底
		name = data.GetStockBasicNameByCode(canonicalCode)
	}

	// 3) 先组装任务参数（内含 AI 配置可用性校验）。
	//    必须**先校验再落库**：否则「没有可用 AI 配置」时会出现
	//    「关注股 cron 已写入、但没有任何定时任务」的不一致状态。
	params, err := buildStockAnalysisParams(userID, canonicalCode, name)
	if err != nil {
		// 业务前置条件不足（未配置 AI 服务）→ 明确提示，而不是 500。
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error()})
		return
	}

	// 4) 关注股 cron 字段（data 层已按 userID 隔离，不采信 body）
	data.NewStockDataApi().SetStockAICron(cronExpr, code, userID)

	// 5) upsert CronTask
	task, err := upsertStockAICronTask(cronApi, userID, canonicalCode, name, cronExpr, params)
	if err != nil {
		logger.SugaredLogger.Errorf("设置个股 AI 定时失败 userID=%d code=%s: %v", userID, code, err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": -1, "message": "设置失败: " + err.Error()})
		return
	}

	// 4) 调度器同步（与 webserver 的 scheduler 通过函数指针解耦，避免循环导入）
	taskID := uint(0)
	enabled := false
	if task != nil {
		taskID = task.ID
		enabled = task.Enable
		if cronExpr == "" {
			// 关闭：停用任务 + 摘除调度条目
			if err := cronApi.EnableTask(task.ID, false, userID); err != nil {
				logger.SugaredLogger.Errorf("停用个股 AI 定时任务失败 taskID=%d: %v", task.ID, err)
			}
			if CronSchedulerHooks.RemoveCronTask != nil {
				CronSchedulerHooks.RemoveCronTask(task.ID)
			}
		} else {
			if CronSchedulerHooks.AddCronTask != nil {
				if err := CronSchedulerHooks.AddCronTask(task); err != nil {
					logger.SugaredLogger.Errorf("注册个股 AI 定时任务失败 taskID=%d: %v", task.ID, err)
				}
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": gin.H{
		"taskId":  taskID,
		"enabled": enabled,
		"cron":    cronExpr,
	}})
}

// upsertStockAICronTask 查找 / 创建 / 更新该用户下针对该股票的 stock_analysis 任务。
//
// 唯一键：(user_id, task_type=stock_analysis, target=股票代码)。
// 若用户在「定时任务」页也为该股建过 stock_analysis 任务，则以关注股这里设置的 cron 为准
// （同一意图只保留一条，避免同一只股票被分析两次）。
func upsertStockAICronTask(cronApi *agent.CronTaskApi, userID uint, code, name, cronExpr, params string) (*models.CronTask, error) {
	if existing := findStockAICronTask(cronApi, userID, code); existing != nil {
		existing.CronExpr = cronExpr
		existing.Params = params
		existing.Target = code
		existing.Name = stockAICronTaskName(code, name)
		existing.Enable = cronExpr != ""
		existing.Status = "active"
		if err := cronApi.Update(existing); err != nil {
			return nil, err
		}
		return existing, nil
	}

	// 没有已存在的任务：cron 为空表示「本来就没有定时」，无需新建一条空任务。
	if cronExpr == "" {
		return nil, nil
	}

	task := &models.CronTask{
		UserID:      userID,
		Name:        stockAICronTaskName(code, name),
		CronExpr:    cronExpr,
		TaskType:    stockAnalysisTaskType,
		Target:      code,
		Params:      params,
		Enable:      true,
		Status:      "active",
		Description: fmt.Sprintf("%s 自动 AI 分析", name),
	}
	// Create 内部已做：任务类型白名单 + 参数引用归属校验 + ApiBase SSRF 校验。
	if err := cronApi.Create(task); err != nil {
		return nil, err
	}
	return task, nil
}

// findStockAICronTask 在该用户的 stock_analysis 任务里找 Target 匹配的任务。
func findStockAICronTask(cronApi *agent.CronTaskApi, userID uint, code string) *models.CronTask {
	page := cronApi.List(&models.CronTaskQuery{
		UserID:   userID,
		TaskType: stockAnalysisTaskType,
		Page:     1,
		PageSize: 200,
	})
	if page == nil {
		return nil
	}
	want := stockCronTargetKey(code)
	for i := range page.Data {
		if stockCronTargetKey(page.Data[i].Target) == want {
			t := page.Data[i]
			return &t
		}
	}
	return nil
}

// buildStockAnalysisParams 组装 stock_analysis 任务参数。
//
// 022 批次：aiConfigId 的选取口径必须与**运行时可解析范围完全一致**
// （021 批次 L-26 教训）。
//
// 运行时解析 = data.NewDeepSeekOpenAi(ctx, id, userID) → data.ResolveAIConfigForUser：
// **私有优先 → 共享回落**。因此这里也按同一顺序取：
//
//  1. 用户私有配置：GetSettingConfigByUserID(userID) 的列表按 ListAIConfigsForUser
//     排序，私有在前、共享在后 —— 私有配置优先被选中；
//  2. 共享配置回落：data.GetSettingConfig() 是实例级（user_id=0）的那一份。
//
// 注意两点：
//   - ID=0 的行没有真实主键，不能作为 aiConfigId（任务执行时拿到空配置必然失败）；
//   - embedding 类型是向量模型，不能用于对话分析。
//
// 找不到任何可用配置时返回错误：**不创建注定失败的任务**。
func buildStockAnalysisParams(userID uint, code, name string) (string, error) {
	aiConfigID := 0
	thinking := false

	// 1) 用户私有配置优先（列表内私有在前、共享在后）
	for _, ac := range data.GetSettingConfigByUserID(userID).AiConfigs {
		if ac == nil || ac.ID == 0 || ac.ModelType == "embedding" {
			continue
		}
		aiConfigID = int(ac.ID)
		thinking = ac.Thinking
		break
	}

	// 2) 共享配置回落（实例级的那一份，所有用户都能看到）
	if aiConfigID == 0 {
		for _, ac := range data.GetSettingConfig().AiConfigs {
			if ac == nil || ac.ID == 0 || ac.ModelType == "embedding" {
				continue
			}
			aiConfigID = int(ac.ID)
			thinking = ac.Thinking
			break
		}
	}

	if aiConfigID == 0 {
		return "", fmt.Errorf("未找到可用的 AI 配置，请先在设置中配置 AI 服务")
	}

	params := map[string]any{
		"promptId":    0,
		"aiConfigId":  aiConfigID,
		"sysPromptId": 0,
		"thinking":    thinking,
		"stockCode":   code,
		"stockName":   name,
		"agentMode":   "",
	}
	buf, err := json.Marshal(params)
	if err != nil {
		return "", err
	}
	return string(buf), nil
}

// stockAICronTaskName 生成可读的任务名。
func stockAICronTaskName(code, name string) string {
	if name == "" {
		name = code
	}
	return "个股AI分析-" + code + "-" + name
}

// stockCronTargetKey 归一化股票代码用于任务匹配：
// 前缀格式（sh600000）与后缀格式（600000.SH）视为同一标的；
// 纯数字按首位数字推断市场（与 data.normalizeStockCode 一致）。
func stockCronTargetKey(code string) string {
	s := strings.ToLower(strings.TrimSpace(code))
	if s == "" {
		return ""
	}
	if strings.Contains(s, ".") {
		sp := strings.SplitN(s, ".", 2)
		if len(sp) == 2 {
			return sp[1] + sp[0]
		}
	}
	switch s[0:1] {
	case "6":
		return "sh" + s
	case "0", "3":
		return "sz" + s
	case "4", "8":
		return "bj" + s
	}
	return s
}
