package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"go-stock/backend/data/assistant"
	stockcode "go-stock/backend/data/code"
	llmapi "go-stock/backend/data/llm"
	newsapi "go-stock/backend/data/news"
	stockapi "go-stock/backend/data/stock"
	toolkit "go-stock/backend/data/toolkit"
	toolsapi "go-stock/backend/data/tools"
	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/backend/models"
	"go-stock/backend/security"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	"github.com/samber/lo"
	"gorm.io/gorm"
)

type CronTaskApi struct{}

func NewCronTaskApi() *CronTaskApi {
	return &CronTaskApi{}
}

func (a *CronTaskApi) Create(task *models.CronTask) error {
	if task == nil {
		return fmt.Errorf("任务不能为空")
	}
	// 014 批次 T10：类型白名单 + 参数引用归属校验
	if err := ValidateCronTaskType(task.TaskType); err != nil {
		return err
	}
	if err := ValidateCronTaskReferences(task.Params, task.UserID); err != nil {
		return err
	}
	// 014 批次 F28（GAP-04 / AC-8）：apiBase 的 SSRF 校验前移到入库之前。
	// 此前只在执行期校验，内网地址可以先入库，直到被调度触发才被拦。
	// 执行期的校验保留，双保险。
	if err := ValidateCronTaskApiBase(task.Params); err != nil {
		return err
	}
	return db.Dao.Create(task).Error
}

func (a *CronTaskApi) Update(task *models.CronTask) error {
	if task == nil || task.ID == 0 {
		return fmt.Errorf("无效的任务ID")
	}

	// 014 批次 T10：类型白名单 + 参数引用归属校验
	if err := ValidateCronTaskType(task.TaskType); err != nil {
		return err
	}
	if err := ValidateCronTaskReferences(task.Params, task.UserID); err != nil {
		return err
	}
	// 014 批次 F28（GAP-04 / AC-8）：apiBase 的 SSRF 校验前移到入库之前，
	// 避免把内网地址写进 params 后再等执行期才拦。执行期的校验保留，双保险。
	if err := ValidateCronTaskApiBase(task.Params); err != nil {
		return err
	}

	updates := map[string]any{
		"name":        task.Name,
		"cron_expr":   task.CronExpr,
		"task_type":   task.TaskType,
		"target":      task.Target,
		"params":      task.Params,
		"enable":      task.Enable,
		"status":      task.Status,
		"description": task.Description,
	}

	q := db.Dao.Model(&models.CronTask{}).Where("id = ?", task.ID)
	// 用户隔离：禁止修改他人创建的任务
	if task.UserID > 0 {
		q = q.Where("user_id = ?", task.UserID)
	}
	result := q.Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	// 014 批次 T10：命中 0 行 = 目标任务不存在或不属于当前用户。
	// 原实现直接返回 nil，handler 会回「更新成功」，属于「静默失败 + 假成功反馈」。
	if result.RowsAffected == 0 {
		return fmt.Errorf("任务不存在或无权修改")
	}
	return nil
}

func (a *CronTaskApi) Delete(id uint, userID uint) error {
	q := db.Dao.Model(&models.CronTask{}).Where("id = ?", id)
	// 用户隔离：禁止删除他人创建的任务
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	return q.Delete(&models.CronTask{}).Error
}

func (a *CronTaskApi) GetByID(id uint, userID uint) (*models.CronTask, error) {
	var task models.CronTask
	q := db.Dao.Where("id = ?", id)
	// 用户隔离：禁止查看他人创建的任务详情
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	err := q.First(&task).Error
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (a *CronTaskApi) List(query *models.CronTaskQuery) *models.CronTaskPageResp {
	var tasks []models.CronTask
	var total int64

	dbQuery := db.Dao.Model(&models.CronTask{})

	// 用户隔离：桌面端 user_id=0 不过滤，Web 端传入实际 userID
	if query.UserID > 0 {
		dbQuery = dbQuery.Where("user_id = ?", query.UserID)
	}

	if query.Name != "" {
		dbQuery = dbQuery.Where("name LIKE ?", "%"+query.Name+"%")
	}
	if query.TaskType != "" {
		dbQuery = dbQuery.Where("task_type = ?", query.TaskType)
	}
	if query.Status != "" {
		dbQuery = dbQuery.Where("status = ?", query.Status)
	}
	if query.Enable != nil {
		dbQuery = dbQuery.Where("enable = ?", *query.Enable)
	}

	dbQuery.Count(&total)

	page := query.Page
	pageSize := query.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 10
	}

	err := dbQuery.Offset((page - 1) * pageSize).Limit(pageSize).Order("created_at DESC").Find(&tasks).Error
	if err != nil {
		logger.SugaredLogger.Errorf("查询定时任务列表失败:%s", err.Error())
		return nil
	}

	return &models.CronTaskPageResp{
		Total: int(total),
		Data:  tasks,
	}
}

func (a *CronTaskApi) GetAll() []models.CronTask {
	var tasks []models.CronTask
	db.Dao.Where("enable = ?", true).Order("created_at DESC").Find(&tasks)
	return tasks
}

func (a *CronTaskApi) ExistsByTaskType(taskType string) bool {
	var count int64
	db.Dao.Model(&models.CronTask{}).Where("task_type = ?", taskType).Count(&count)
	return count > 0
}

// ExistsByName 按任务名判断是否存在（用于回测/复盘等定时任务去重创建）。
func (a *CronTaskApi) ExistsByName(name string) bool {
	var count int64
	db.Dao.Model(&models.CronTask{}).Where("name = ?", name).Count(&count)
	return count > 0
}

func (a *CronTaskApi) EnableTask(id uint, enable bool, userID uint) error {
	q := db.Dao.Model(&models.CronTask{}).Where("id = ?", id)
	// 用户隔离：禁止启用/禁用他人创建的任务
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	return q.Updates(map[string]any{
		"enable": enable,
	}).Error
}

func (a *CronTaskApi) UpdateRunInfo(id uint, lastRunAt time.Time, nextRunAt *time.Time, lastRunResult string) error {
	return db.Dao.Model(&models.CronTask{}).Where("id = ?", id).Updates(map[string]any{
		"last_run_at":     lastRunAt,
		"next_run_at":     nextRunAt,
		"run_count":       gorm.Expr("run_count + 1"),
		"last_run_result": lastRunResult,
	}).Error
}

func (a *CronTaskApi) GetTaskTypes() []lo.Tuple2[string, string] {
	return []lo.Tuple2[string, string]{
		{A: "stock_analysis", B: "股票分析"},
		{A: "market_analysis", B: "市场分析"},
		{A: "global_stock_index_cache", B: "全球指数缓存"},
		{A: "stock_change_save", B: "异动数据保存"},
		{A: "prompt_plaza_sync", B: "提示词广场同步"},
		{A: "daily_review", B: "每日复盘"},
		{A: "morning_strategy", B: "盘前策略"},
		{A: "recommend_backtest", B: "推荐回测"},
	}
}

func (a *CronTaskApi) ValidateCronExpr(expr string) error {
	_, err := cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow).Parse(expr)
	return err
}

func (a *CronTaskApi) CalculateNextRunTimes(cronExpr string, count int) []time.Time {
	if count <= 0 {
		return []time.Time{}
	}

	schedule, err := cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow).Parse(cronExpr)
	if err != nil {
		logger.SugaredLogger.Errorf("解析 Cron 表达式失败：%v", err)
		return []time.Time{}
	}

	times := make([]time.Time, 0, count)
	next := time.Now()
	for i := 0; i < count; i++ {
		next = schedule.Next(next)
		times = append(times, next)
	}
	return times
}

func (a *CronTaskApi) SearchTasks(keyword string, userID uint) []models.CronTask {
	var tasks []models.CronTask
	query := db.Dao.Model(&models.CronTask{})
	// 用户隔离：Web 端搜索只返回当前用户的任务
	if userID > 0 {
		query = query.Where("user_id = ?", userID)
	}
	if keyword != "" {
		keyword = strings.TrimSpace(keyword)
		query = query.Where("name LIKE ? OR target LIKE ? OR description LIKE ?",
			"%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%")
	}
	query.Order("created_at DESC").Limit(20).Find(&tasks)
	return tasks
}

func (a *CronTaskApi) ExecuteTask(ctx context.Context, task *models.CronTask) error {
	logger.SugaredLogger.Infof("开始执行定时任务：%s (ID: %d)", task.Name, task.ID)

	now := time.Now()
	nextRunAt := a.CalculateNextRunTime(task.CronExpr)

	var runResult string
	err := a.executeTaskByType(ctx, task)
	if err != nil {
		runResult = "失败: " + err.Error()
		logger.SugaredLogger.Errorf("执行定时任务失败：%s, 错误：%v", task.Name, err)
	} else {
		runResult = "成功"
	}

	err2 := a.UpdateRunInfo(task.ID, now, &nextRunAt, runResult)
	if err2 != nil {
		logger.SugaredLogger.Errorf("更新任务运行信息失败：%v", err2)
	}

	return err
}

func (a *CronTaskApi) executeTaskByType(ctx context.Context, task *models.CronTask) error {
	switch task.TaskType {
	case "stock_analysis":
		return a.executeStockAnalysis(ctx, task)
	case "market_analysis":
		return a.executeMarketAnalysis(ctx, task)
	case "global_stock_index_cache":
		return a.executeGlobalStockIndexCache(ctx, task)
	case "fund_analysis":
		return a.executeFundAnalysis(ctx, task)
	case "news_fetch":
		return a.executeNewsFetch(ctx, task)
	case "stock_monitor":
		return a.executeStockMonitor(ctx, task)
	case "stock_change_save":
		return a.executeStockChangeSave(ctx, task)
	case "prompt_plaza_sync":
		return a.executePromptPlazaSync(ctx, task)
	case "daily_review":
		return a.executeDailyReview(ctx, task)
	case "morning_strategy":
		return a.executeMorningStrategy(ctx, task)
	case "recommend_backtest":
		return a.executeRecommendBacktest(ctx, task)
	case "custom":
		return a.executeCustomTask(ctx, task)
	default:
		logger.SugaredLogger.Warnf("未知任务类型：%s", task.TaskType)
		return fmt.Errorf("未知任务类型：%s", task.TaskType)
	}
}

func (a *CronTaskApi) CalculateNextRunTime(cronExpr string) time.Time {
	schedule, err := cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow).Parse(cronExpr)
	if err != nil {
		return time.Now().Add(time.Hour)
	}
	return schedule.Next(time.Now())
}

func (a *CronTaskApi) executeStockAnalysis(ctx context.Context, task *models.CronTask) error {
	logger.SugaredLogger.Infof("执行股票分析任务：%s", task.Name)
	var params struct {
		PromptId    int    `json:"promptId"`
		AiConfigId  int    `json:"aiConfigId"`
		SysPromptId int    `json:"sysPromptId"`
		Thinking    bool   `json:"thinking"`
		StockCode   string `json:"stockCode"`
		StockName   string `json:"stockName"`
		AgentMode   string `json:"agentMode"`
	}
	if task.Params != "" {
		err := json.Unmarshal([]byte(task.Params), &params)
		if err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}

	prompt := fmt.Sprintf("分析总结市场资讯，针对%s[%s]，找出潜在投资机会", params.StockName, params.StockCode)
	// 023 批次 F3：改走「私有优先 → 共享回落」口径，与 cron_task_guard.go 的归属校验
	// （UserID == userID || UserID == 0 || IsPublic）**完全一致**。
	// 原实现 GetUserPromptTemplateByID 只匹配 user_id = task.UserID，
	// 于是「平台预置模板 / 已公开发布模板」守卫放行、执行期却读不到 → 定时任务静默以空提示词运行。
	prompt = resolveCronPromptTemplate(task.UserID, params.PromptId)
	var tools []stockdata.Tool
	tools = stockdata.Tools(tools)
	// 014 批次 F12：带上任务归属用户，老 SSE 工具链据此过滤私有数据。
	msgs := stockdata.NewDeepSeekOpenAi(ctx, params.AiConfigId, task.UserID).NewChatStream(params.StockName, stockdata.ConvertTushareCodeToStockCode(params.StockCode), prompt, &params.SysPromptId, tools, params.Thinking)
	content := &strings.Builder{}
	for msg := range msgs {
		if v, ok := msg["content"].(string); ok {
			content.WriteString(v)
		}
	}
	logger.SugaredLogger.Infof("content:%s", content.String())
	llmapi.NewDeepSeekOpenAi(ctx, params.AiConfigId).SaveAIResponseResult(params.StockCode, params.StockName, content.String(), "", prompt)
	return nil
}

func (a *CronTaskApi) executeFundAnalysis(ctx context.Context, task *models.CronTask) error {
	var params struct {
		FundCodes  []string `json:"fund_codes"`
		AiConfigId int      `json:"ai_config_id"`
	}

	if task.Params != "" {
		err := json.Unmarshal([]byte(task.Params), &params)
		if err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}

	for _, fundCode := range params.FundCodes {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			logger.SugaredLogger.Infof("分析基金：%s", fundCode)
		}
	}

	return nil
}

func (a *CronTaskApi) executeNewsFetch(ctx context.Context, task *models.CronTask) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		newsapi.NewMarketNewsApi().TelegraphList(30)
		logger.SugaredLogger.Info("新闻抓取完成")
		return nil
	}
}

func (a *CronTaskApi) executeStockMonitor(ctx context.Context, task *models.CronTask) error {
	var params struct {
		StockCodes      []string `json:"stock_codes"`
		PriceThreshold  float64  `json:"price_threshold"`
		ChangeThreshold float64  `json:"change_threshold"`
	}

	if task.Params != "" {
		err := json.Unmarshal([]byte(task.Params), &params)
		if err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}

	for _, stockCode := range params.StockCodes {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			logger.SugaredLogger.Infof("监控股票：%s", stockCode)
		}
	}

	return nil
}

func (a *CronTaskApi) executeCustomTask(ctx context.Context, task *models.CronTask) error {
	logger.SugaredLogger.Infof("执行自定义任务：%s", task.Name)
	return nil
}

func (a *CronTaskApi) executeMarketAnalysis(ctx context.Context, task *models.CronTask) error {
	logger.SugaredLogger.Infof("执行市场分析任务：%s", task.Name)
	var params struct {
		PromptId    int    `json:"promptId"`
		AiConfigId  int    `json:"aiConfigId"`
		SysPromptId int    `json:"sysPromptId"`
		Thinking    bool   `json:"thinking"`
		AgentMode   string `json:"agentMode"`
	}
	if task.Params != "" {
		err := json.Unmarshal([]byte(task.Params), &params)
		if err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}

	prompt := "分析总结市场资讯，找出潜在投资机会"
	// 023 批次 F3：改走「私有优先 → 共享回落」口径，与 cron_task_guard.go 的归属校验
	// （UserID == userID || UserID == 0 || IsPublic）**完全一致**。
	// 原实现 GetUserPromptTemplateByID 只匹配 user_id = task.UserID，
	// 于是「平台预置模板 / 已公开发布模板」守卫放行、执行期却读不到 → 定时任务静默以空提示词运行。
	prompt = resolveCronPromptTemplate(task.UserID, params.PromptId)
	content := &strings.Builder{}

	ch := NewStockAiAgentApi().ChatWithContext(ctx, ChatRequest{
		Question:    prompt,
		AIConfigID:  params.AiConfigId,
		SysPromptID: &params.SysPromptId,
		AgentMode:   params.AgentMode,
		// 014 批次 T10（AC-9）：携带任务归属用户，Agent 侧按该用户加载
		// 自己的 AI 配置与系统设置，避免 Web 用户共用桌面端全局配置。
		UserID: task.UserID,
	})
	for msg := range ch {
		if msg == nil {
			continue
		}
		// 只消费最终报告正文（Content）：ReasoningContent 携带的是 [STEP] 步骤/工具调用预告
		// 等中间过程，不落库，与每日复盘口径一致
		if msg.Content != "" {
			content.WriteString(msg.Content)
		}
	}
	logger.SugaredLogger.Infof("content:%s", content.String())
	llmapi.NewDeepSeekOpenAi(ctx, params.AiConfigId).SaveAIResponseResult("市场分析", "市场分析", content.String(), "", prompt)
	return nil
}

// reportTaskParams 每日复盘/盘前策略任务共用参数
type reportTaskParams struct {
	AiConfigId   int    `json:"aiConfigId"`
	SysPromptId  int    `json:"sysPromptId"`
	Thinking     bool   `json:"thinking"`
	AgentMode    string `json:"agentMode"`
	IncludeLhb   bool   `json:"includeLhb"`
	PushFeishu   bool   `json:"pushFeishu"`
	PushDingDing bool   `json:"pushDingDing"`
}

// executeDailyReview 执行每日复盘任务：收盘后生成当日复盘报告。
//
// 014 批次：报告归属任务所属用户（task.UserID；桌面端为 0 = 不过滤，
// Web 端为创建该任务的用户），避免 Web 多用户下报告串号。
func (a *CronTaskApi) executeDailyReview(ctx context.Context, task *models.CronTask) error {
	logger.SugaredLogger.Infof("执行每日复盘任务：%s", task.Name)
	var params reportTaskParams
	if task.Params != "" {
		if err := json.Unmarshal([]byte(task.Params), &params); err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}
	review, err := NewDailyReviewApi().GenerateDailyReview(ctx, task.UserID, "", FirstAiConfigId(params.AiConfigId, task.UserID),
		params.SysPromptId, params.Thinking, params.AgentMode, "cron")
	if err != nil {
		return err
	}
	if review == nil {
		return nil // 非交易日跳过
	}
	if params.PushFeishu || params.PushDingDing {
		pushReportExternal("每日复盘 "+review.ReviewDate, review.Content, params.PushFeishu, params.PushDingDing)
	}
	return nil
}

// executeMorningStrategy 执行盘前策略任务：开盘前生成当日盘前策略。
// 归属语义同 executeDailyReview（按 task.UserID 收敛）。
func (a *CronTaskApi) executeMorningStrategy(ctx context.Context, task *models.CronTask) error {
	logger.SugaredLogger.Infof("执行盘前策略任务：%s", task.Name)
	var params reportTaskParams
	if task.Params != "" {
		if err := json.Unmarshal([]byte(task.Params), &params); err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}
	strategy, err := NewMorningStrategyApi().GenerateMorningStrategy(ctx, task.UserID, "", FirstAiConfigId(params.AiConfigId, task.UserID),
		params.SysPromptId, params.Thinking, params.AgentMode, "cron")
	if err != nil {
		return err
	}
	if strategy == nil {
		return nil // 长假期间跳过
	}
	if params.PushFeishu || params.PushDingDing {
		pushReportExternal("盘前策略 "+strategy.StrategyDate, strategy.Content, params.PushFeishu, params.PushDingDing)
	}
	return nil
}

// executeRecommendBacktest 执行推荐回测任务：对已满持有期（periodDays 个交易日）且
// 尚未回测的 AI 推荐记录核算个股收益、沪深300 基准收益与超额收益，写入
// ai_recommend_backtest 供「推荐回测统计」页面展示。走 RunBacktestFull 入口：
// 不限条数（受时间预算约束）、并发时排队而非跳过，确保全部历史推荐最终被覆盖；
// 已回测记录自动跳过，因此定时与手动重复执行都不会产生重复数据。
func (a *CronTaskApi) executeRecommendBacktest(ctx context.Context, task *models.CronTask) error {
	logger.SugaredLogger.Infof("执行推荐回测任务：%s", task.Name)
	var params struct {
		PeriodDays int `json:"periodDays"`
	}
	if task.Params != "" {
		if err := json.Unmarshal([]byte(task.Params), &params); err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}
	if params.PeriodDays <= 0 {
		params.PeriodDays = 5 // 与「推荐回测统计」页面默认持有期一致
	}
	result, err := NewRecommendBacktestApi().RunBacktestFull(params.PeriodDays)
	if err != nil {
		return err
	}
	logger.SugaredLogger.Infof("推荐回测任务完成：%s", result)
	return nil
}

func (a *CronTaskApi) executeGlobalStockIndexCache(ctx context.Context, task *models.CronTask) error {
	logger.SugaredLogger.Infof("执行全球指数缓存任务：%s", task.Name)
	var params struct {
		CrawlTimeOut uint `json:"crawlTimeOut"`
	}
	if task.Params != "" {
		err := json.Unmarshal([]byte(task.Params), &params)
		if err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}
	if params.CrawlTimeOut == 0 {
		params.CrawlTimeOut = 30
	}
	return newsapi.NewMarketNewsApi().CacheGlobalStockIndexes(params.CrawlTimeOut)
}

func (a *CronTaskApi) executeStockChangeSave(ctx context.Context, task *models.CronTask) error {
	logger.SugaredLogger.Infof("执行异动数据保存任务：%s", task.Name)

	if !isTradingTime() {
		logger.SugaredLogger.Info("当前不在A股交易时间，跳过异动数据保存")
		return nil
	}

	var params struct {
		ChangeTypes []int `json:"changeTypes"`
		DeleteDays  int   `json:"deleteDays"`
	}

	if task.Params != "" {
		err := json.Unmarshal([]byte(task.Params), &params)
		if err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}

	if len(params.ChangeTypes) == 0 {
		params.ChangeTypes = []int{
			8201, 8202, 8193, 4, 32, 64, 8207, 8209, 8211, 8213, 8215,
			8204, 8203, 8194, 8, 16, 128, 8208, 8210, 8212, 8214, 8216,
		}
	}

	api := stockapi.NewStockChangesApi()
	result := api.GetStockChanges(params.ChangeTypes, 0, 500)
	if result == nil || len(result.Data) == 0 {
		logger.SugaredLogger.Info("没有获取到异动数据")
		return nil
	}

	savedCount, err := stockapi.NewStockChangeHistoryService().SaveStockChangesWithDedup(result.Data)
	if err != nil {
		logger.SugaredLogger.Errorf("保存异动数据失败：%v", err)
		return err
	}

	logger.SugaredLogger.Infof("成功保存 %d 条异动数据（去重后）", savedCount)

	if params.DeleteDays > 0 {
		err = stockapi.NewStockChangeHistoryService().DeleteOldData(params.DeleteDays)
		if err != nil {
			logger.SugaredLogger.Warnf("删除旧数据失败：%v", err)
		} else {
			logger.SugaredLogger.Infof("已删除 %d 天前的历史数据", params.DeleteDays)
		}
	}

	return nil
}

func isTradingTime() bool {
	now := time.Now()
	weekday := now.Weekday()
	if weekday == time.Saturday || weekday == time.Sunday {
		return false
	}

	hour, minute := now.Hour(), now.Minute()
	currentTime := hour*100 + minute

	morningStart := 915
	morningEnd := 1130
	afternoonStart := 1300
	afternoonEnd := 1500

	isMorning := currentTime >= morningStart && currentTime <= morningEnd
	isAfternoon := currentTime >= afternoonStart && currentTime <= afternoonEnd

	return isMorning || isAfternoon
}

func (a *CronTaskApi) executePromptPlazaSync(ctx context.Context, task *models.CronTask) error {
	logger.SugaredLogger.Infof("执行提示词广场同步任务：%s", task.Name)

	// 014 批次 F28（GAP-04 / AC-8）：与创建/更新期共用同一份参数结构，
	// 保证「入库前校验的字段」与「执行期实际使用的字段」严格一致。
	var params cronPlazaSyncParams
	if task.Params != "" {
		if err := json.Unmarshal([]byte(task.Params), &params); err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}

	// 密码为加密存储，执行时解密
	if params.Password != "" {
		decrypted, err := security.DecryptString(params.Password)
		if err != nil {
			logger.SugaredLogger.Errorf("提示词广场同步凭据解密失败：%v", err)
			return fmt.Errorf("凭据解密失败: %w", err)
		}
		params.Password = decrypted
	}

	// 不再内置默认账号密码：未配置凭据则直接报错，避免硬编码凭据泄露
	if params.Username == "" || params.Password == "" {
		return fmt.Errorf("提示词广场同步任务缺少 username 或 password 配置")
	}

	// 014 批次 T10（AC-8）：SSRF 防护。params.apiBase 由用户自由填写，
	// 此前是 Web 端唯一未过内网地址校验的「用户可填 URL」入口——
	// 实机监听器已确认可命中内网地址。校验放在构造服务与发起任何请求之前。
	if err := ValidatePlazaApiBase(params.ApiBase); err != nil {
		logger.SugaredLogger.Errorf("提示词广场同步地址校验失败：%v", err)
		return err
	}

	sync := stockdata.NewPlazaSyncService(params.ApiBase)

	// 1. 登录
	if err := sync.Login(params.Username, params.Password); err != nil {
		return fmt.Errorf("登录提示词广场失败: %w", err)
	}

	// 2. 同步提示词
	promptCount, err := sync.SyncPrompts()
	if err != nil {
		logger.SugaredLogger.Errorf("同步提示词失败：%v", err)
		// 不直接返回，继续同步问答
	}

	// 3. 同步问答
	questionCount, err := sync.SyncQuestions()
	if err != nil {
		logger.SugaredLogger.Errorf("同步问答失败：%v", err)
	}

	// 4. 同步技能（011 批次：技能广场本地缓存）
	skillCount, err := sync.SyncSkills()
	if err != nil {
		logger.SugaredLogger.Errorf("同步技能失败：%v", err)
	}

	logger.SugaredLogger.Infof("提示词广场同步完成：提示词 %d 条，问答 %d 条，技能 %d 条", promptCount, questionCount, skillCount)
	return nil
}

// resolveCronPromptTemplate 按「私有优先 → 共享回落」取定时任务引用的提示词模板内容。
//
// 023 批次 F3：与 cron_task_guard.go 的 checkPromptTemplateOwnership 归属校验同口径。
// 三个分支合起来与守卫完全对应：
//   - 私有优先：用户自己的模板；
//   - 平台预置回落：user_id = 0 的实例级共享模板；
//   - 已发布公共模板回落：is_public = true。
//
// 找不到时返回空串（与原 GetUserPromptTemplateByID 的行为一致）。
func resolveCronPromptTemplate(userID uint, promptID int) string {
	if promptID <= 0 {
		return ""
	}
	tmpl, ok := stockdata.ResolvePromptTemplateForUser(userID, promptID)
	if !ok {
		return ""
	}
	return tmpl.Content
}
