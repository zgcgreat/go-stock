package webserver

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/robfig/cron/v3"

	"go-stock/backend/agent"
	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/backend/models"
	"go-stock/internal/handlers"
)

type Scheduler struct {
	mu         sync.Mutex
	isRunning  bool
	stopChan   chan struct{}
	cron       *cron.Cron
	cronEntrys map[uint]cron.EntryID // key: CronTask.ID
}

var (
	scheduler     *Scheduler
	schedulerOnce sync.Once
)

func GetScheduler() *Scheduler {
	schedulerOnce.Do(func() {
		c := cron.New(cron.WithSeconds(), cron.WithChain(cron.Recover(cron.DefaultLogger)))
		scheduler = &Scheduler{
			stopChan:   make(chan struct{}),
			cron:       c,
			cronEntrys: make(map[uint]cron.EntryID),
		}
	})
	return scheduler
}

func (s *Scheduler) Start() {
	s.mu.Lock()
	if s.isRunning {
		s.mu.Unlock()
		return
	}
	s.isRunning = true
	s.stopChan = make(chan struct{})
	s.mu.Unlock()

	// 启动时检查股票基础数据是否为空，若为空则触发初始化（一次性）
	go s.initStockDataIfEmpty()

	go s.runMarketStatisticTask()
	go s.runBKFundFlowTask()
	go s.runConceptFundFlowTask()
	go s.runHotWordsTask()
	go s.runPolicyNewsTask()
	// [029] 快讯三源后台采集（013 欠账第 2/3 项的 Web 等价实现）
	go s.runNewsFlashTask()

	// 007 同步：OKX 持仓止盈止损监控守护（幂等；开关/阈值在设置页，关闭时循环空转）
	data.StartOKXTPSLMonitor()

	// [012] 补齐上游桌面端默认定时任务种子（仅新库，老库零行为变化）
	s.seedDefaultCronTasks()

	// 启动用户自定义定时任务调度器
	s.initCronTasks()
	s.cron.Start()

	log.Println("[Scheduler] Web定时任务调度器已启动")
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.isRunning {
		return
	}

	// 停止 cron 调度器
	if s.cron != nil {
		s.cron.Stop()
	}

	close(s.stopChan)
	s.isRunning = false
	log.Println("[Scheduler] Web定时任务调度器已停止")
}

// initCronTasks 从数据库加载所有启用的用户定时任务并注册到 cron 调度器
func (s *Scheduler) initCronTasks() {
	cronApi := agent.NewCronTaskApi()
	tasks := cronApi.GetAll() // 只返回 enable=true 的任务
	for _, t := range tasks {
		taskCopy := t
		entryID, err := s.cron.AddFunc(taskCopy.CronExpr, func() {
			err := agent.NewCronTaskApi().ExecuteTask(context.Background(), &taskCopy)
			if err != nil {
				logger.SugaredLogger.Errorf("[Scheduler] 执行定时任务失败：%v (%s)", err, taskCopy.Name)
			}
		})
		if err != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 注册定时任务失败：%v (%s cron=%s)", err, taskCopy.Name, taskCopy.CronExpr)
			continue
		}
		s.cronEntrys[taskCopy.ID] = entryID
		logger.SugaredLogger.Infof("[Scheduler] 注册定时任务: %s (cron=%s entryID=%d)", taskCopy.Name, taskCopy.CronExpr, entryID)
	}
}

// AddCronTask 动态添加定时任务到调度器（创建/启用任务时调用）
func (s *Scheduler) AddCronTask(task *models.CronTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 如果已有旧的 entry，先移除
	if oldID, exists := s.cronEntrys[task.ID]; exists {
		s.cron.Remove(oldID)
		delete(s.cronEntrys, task.ID)
	}

	if !task.Enable {
		// 任务已禁用，只移除不添加
		logger.SugaredLogger.Infof("[Scheduler] 任务已禁用，移除调度: %s (ID=%d)", task.Name, task.ID)
		return nil
	}

	entryID, err := s.cron.AddFunc(task.CronExpr, func() {
		err := agent.NewCronTaskApi().ExecuteTask(context.Background(), task)
		if err != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 执行定时任务失败：%v (%s)", err, task.Name)
		}
	})
	if err != nil {
		return err
	}
	s.cronEntrys[task.ID] = entryID
	logger.SugaredLogger.Infof("[Scheduler] 添加定时任务: %s (cron=%s entryID=%d)", task.Name, task.CronExpr, entryID)
	return nil
}

// RemoveCronTask 从调度器移除定时任务（删除/禁用任务时调用）
func (s *Scheduler) RemoveCronTask(taskID uint) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if entryID, exists := s.cronEntrys[taskID]; exists {
		s.cron.Remove(entryID)
		delete(s.cronEntrys, taskID)
		logger.SugaredLogger.Infof("[Scheduler] 移除定时任务调度 (ID=%d entryID=%d)", taskID, entryID)
	}
}

func (s *Scheduler) runMarketStatisticTask() {
	s.fetchMarketStatistic()

	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			log.Println("[Scheduler] 市场统计数据采集任务已停止")
			return
		case <-ticker.C:
			if isTradingTime() {
				s.fetchMarketStatistic()
			}
		}
	}
}

func (s *Scheduler) fetchMarketStatistic() {
	defer func() {
		if r := recover(); r != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 获取市场统计数据失败: %v", r)
		}
	}()

	err := data.NewMarketStatisticApi().FetchAndSave()
	if err != nil {
		logger.SugaredLogger.Errorf("[Scheduler] 获取市场统计数据失败: %v", err)
		return
	}
	logger.SugaredLogger.Debugf("[Scheduler] 市场统计数据采集成功")
}

func (s *Scheduler) runBKFundFlowTask() {
	s.fetchBKFundFlow()

	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			log.Println("[Scheduler] 板块资金流向采集任务已停止")
			return
		case <-ticker.C:
			if isTradingTime() {
				s.fetchBKFundFlow()
			}
		}
	}
}

func (s *Scheduler) fetchBKFundFlow() {
	defer func() {
		if r := recover(); r != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 获取板块资金流向失败: %v", r)
		}
	}()

	count, err := data.NewBKFundFlowApi().FetchAndSave()
	if err != nil {
		logger.SugaredLogger.Errorf("[Scheduler] 获取板块资金流向失败: %v", err)
		return
	}
	logger.SugaredLogger.Debugf("[Scheduler] 板块资金流向采集成功，保存 %d 条", count)
}

func (s *Scheduler) runConceptFundFlowTask() {
	s.fetchConceptFundFlow()

	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			log.Println("[Scheduler] 概念资金流向采集任务已停止")
			return
		case <-ticker.C:
			if isTradingTime() {
				s.fetchConceptFundFlow()
			}
		}
	}
}

func (s *Scheduler) fetchConceptFundFlow() {
	defer func() {
		if r := recover(); r != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 获取概念资金流向失败: %v", r)
		}
	}()

	count, err := data.NewConceptFundFlowApi().FetchAndSave()
	if err != nil {
		logger.SugaredLogger.Errorf("[Scheduler] 获取概念资金流向失败: %v", err)
		return
	}
	logger.SugaredLogger.Debugf("[Scheduler] 概念资金流向采集成功，保存 %d 条", count)
}

func (s *Scheduler) runHotWordsTask() {
	s.fetchHotWords()

	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			log.Println("[Scheduler] 热词采集任务已停止")
			return
		case <-ticker.C:
			if isTradingTime() {
				s.fetchHotWords()
			}
		}
	}
}

func (s *Scheduler) fetchHotWords() {
	defer func() {
		if r := recover(); r != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 获取热词失败: %v", r)
		}
	}()

	newsApi := data.NewMarketNewsApi()
	// 029：保留 30min 抓取不删除（避免行为回归），但与 60s 后台任务共用同一组节流键，
	// 重复请求被节流自然吸收；新增条目统一广播给 SSE 订阅方。
	if data.ShouldFetchNews("财联社电报") {
		handlers.BroadcastNewsIncrement("财联社电报", newsApi.TelegraphList(30))
	}
	if data.ShouldFetchNews("新浪财经") {
		handlers.BroadcastNewsIncrement("新浪财经", newsApi.GetSinaNews(30))
	}
	logger.SugaredLogger.Debugf("[Scheduler] 热词采集成功")
}

// [029] runNewsFlashTask 快讯三源后台采集（013 欠账第 2/3 项的 Web 等价实现）。
//
// 桌面端 app.go:849-887 用三条 @every {interval+10}s cron 采集并 runtime.EventsEmit；
// Web 端此处用 60s 单 ticker + 交易时段门控（用户确认口径），三源共用 ShouldFetchNews
// 节流键，因此同一 source 全局最多 1 次/60s 抓源，外网请求约 14 次/分钟。
//
// ⚠️ 这是 webserver 内置 goroutine（与 runHotWordsTask 同型），
// 不经过 SupportedCronTaskTypes 白名单 / executeTaskByType switch。
func (s *Scheduler) runNewsFlashTask() {
	s.fetchNewsFlash()

	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			log.Println("[Scheduler] 快讯三源采集任务已停止")
			return
		case <-ticker.C:
			if isTradingTime() {
				s.fetchNewsFlash()
			}
		}
	}
}

func (s *Scheduler) fetchNewsFlash() {
	defer func() {
		if r := recover(); r != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 快讯三源采集失败: %v", r)
		}
	}()

	newsApi := data.NewMarketNewsApi()
	if data.ShouldFetchNews("财联社电报") {
		handlers.BroadcastNewsIncrement("财联社电报", newsApi.TelegraphList(30))
	}
	if data.ShouldFetchNews("新浪财经") {
		handlers.BroadcastNewsIncrement("新浪财经", newsApi.GetSinaNews(30))
	}
	// 013 欠账核心：外媒此前在 Web 端只有手动刷新入口，无后台常态采集源。
	if data.ShouldFetchNews("外媒") {
		handlers.BroadcastNewsIncrement("外媒", newsApi.TradingViewNews())
	}
}

// [012] runPolicyNewsTask 政策新闻定时入库（上游桌面端 app.go @every 5m 的 Web 等价实现）。
// GetAllDeptPolicyNews 内部按 URL 去重持久化并带 5 分钟缓存，5 分钟节拍与之匹配。
func (s *Scheduler) runPolicyNewsTask() {
	s.fetchPolicyNews()

	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			log.Println("[Scheduler] 政策新闻采集任务已停止")
			return
		case <-ticker.C:
			s.fetchPolicyNews()
		}
	}
}

func (s *Scheduler) fetchPolicyNews() {
	defer func() {
		if r := recover(); r != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 获取政策新闻失败: %v", r)
		}
	}()

	news := data.NewPolicyNewsApi().GetAllDeptPolicyNews(100)
	if news == nil {
		return
	}
	logger.SugaredLogger.Debugf("[Scheduler] 政策新闻采集成功，%d 条", len(*news))
}

// [012] seedDefaultCronTasks 补建上游桌面端 InitCronTasks 的默认任务。
// 保守策略：cron_tasks 表非空（既有部署）时整体跳过，避免突然新增 AI 调用类任务；
// 仅新库首次启动时创建，口径与桌面端一致（1 异动保存 + 复盘 + 盘前 + 5 个持有期回测）。
func (s *Scheduler) seedDefaultCronTasks() {
	var count int64
	if err := db.Dao.Model(&models.CronTask{}).Count(&count).Error; err != nil {
		logger.SugaredLogger.Errorf("[Scheduler] 检查默认定时任务失败: %v", err)
		return
	}
	if count > 0 {
		return
	}

	type seedTask struct {
		name, cronExpr, taskType, params, description string
	}
	seeds := []seedTask{
		{
			name:        "异动数据保存",
			cronExpr:    "0 */1 * * * *",
			taskType:    "stock_change_save",
			description: "每分钟自动保存A股异动数据（火箭发射、快速反弹、大笔买入、封涨停板等），交易时间外自动跳过",
		},
		{
			name:        "每日复盘",
			cronExpr:    "0 0 18 * * 1-5",
			taskType:    "daily_review",
			params:      `{"aiConfigId":0,"sysPromptId":0,"thinking":false,"agentMode":"","includeLhb":true,"pushFeishu":false,"pushDingDing":false}`,
			description: "收盘后自动生成当日复盘报告（市场统计+交易记录+龙虎榜），aiConfigId=0 时使用第一个AI配置",
		},
		{
			name:        "盘前策略",
			cronExpr:    "0 0 9 * * 1-5",
			taskType:    "morning_strategy",
			params:      `{"aiConfigId":0,"sysPromptId":0,"thinking":false,"agentMode":"","pushFeishu":false,"pushDingDing":false}`,
			description: "盘前自动生成当日策略（基于昨日复盘+隔夜外围+龙虎榜+自选股）",
		},
	}

	// 推荐回测按 3/5/10/20/30 交易日错开 10 分钟，避免回测串行锁让后到的任务被跳过。
	periods := []int{3, 5, 10, 20, 30}
	cronExprs := []string{"0 30 18 * * 1-5", "0 40 18 * * 1-5", "0 50 18 * * 1-5", "0 0 19 * * 1-5", "0 10 19 * * 1-5"}
	for i, days := range periods {
		seeds = append(seeds, seedTask{
			name:        fmt.Sprintf("推荐回测(%d日)", days),
			cronExpr:    cronExprs[i],
			taskType:    "recommend_backtest",
			params:      fmt.Sprintf(`{"periodDays":%d}`, days),
			description: fmt.Sprintf("收盘后自动核算 AI 历史推荐在推荐日之后 %d 个交易日的持有期收益及相对沪深300超额收益", days),
		})
	}

	cronApi := agent.NewCronTaskApi()
	for _, it := range seeds {
		if cronApi.ExistsByName(it.name) {
			continue
		}
		task := &models.CronTask{
			Name:        it.name,
			CronExpr:    it.cronExpr,
			TaskType:    it.taskType,
			Params:      it.params,
			Enable:      true,
			Status:      "active",
			Description: it.description,
		}
		if err := cronApi.Create(task); err != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 创建默认定时任务失败：%v (%s)", err, it.name)
			continue
		}
		logger.SugaredLogger.Infof("[Scheduler] 已创建默认定时任务：%s", it.name)
	}
}

// initStockDataIfEmpty 检查股票基础数据是否为空，若为空则触发初始化（一次性）
func (s *Scheduler) initStockDataIfEmpty() {
	defer func() {
		if r := recover(); r != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 股票数据初始化失败: %v", r)
		}
	}()

	// 检查 StockBasic 和 AllStockInfo 是否为空
	var count int64
	db.Dao.Model(&models.AllStockInfo{}).Count(&count)
	if count > 0 {
		log.Println("[Scheduler] 股票基础数据已存在，跳过初始化")
		return
	}

	log.Println("[Scheduler] 检测到股票基础数据为空，开始初始化...")

	// 1. 从东方财富爬取全量 A 股信息写入 AllStockInfo（无需 Token）
	syncAllStockInfo()

	// 2. 从远程 JSON 拉取 StockBasic（无需 Token）
	fetchStockBasic()

	// 3. 重新计数确认
	db.Dao.Model(&models.AllStockInfo{}).Count(&count)
	log.Printf("[Scheduler] 股票数据初始化完成，AllStockInfo 共 %d 条", count)
}

// syncAllStockInfo 从东方财富爬取全量 A 股信息（复用 app.go 逻辑）
func syncAllStockInfo() {
	db.Dao.Unscoped().Model(&models.AllStockInfo{}).Where("1=1").Delete(&models.AllStockInfo{})
	for page := 1; page <= 2; page++ {
		res := data.NewStockDataApi().GetAllStocks(page, 3000, "", models.TechnicalIndicators{})
		if res == nil || len(res.Result.Data) == 0 {
			continue
		}
		var datas []models.AllStockInfo
		for _, d := range res.Result.Data {
			datas = append(datas, d.ToAllStockInfo())
		}
		if err := db.Dao.CreateInBatches(&datas, 1000).Error; err != nil {
			logger.SugaredLogger.Errorf("[Scheduler] 同步 AllStockInfo page=%d 失败: %v", page, err)
		}
	}
}

// fetchStockBasic 从远程 JSON 拉取 StockBasic（复用 app.go CheckStockBaseInfo 逻辑）
func fetchStockBasic() {
	stockBasics := &[]data.StockBasic{}
	_, err := resty.New().R().
		SetHeader("user", "go-stock").
		SetResult(stockBasics).
		Get("http://8.134.249.145:18080/go-stock/stock_basic.json")
	if err != nil {
		logger.SugaredLogger.Errorf("[Scheduler] 拉取 stock_basic.json 失败: %v", err)
		return
	}
	if len(*stockBasics) == 0 {
		logger.SugaredLogger.Warn("[Scheduler] stock_basic.json 返回为空")
		return
	}
	if err := db.Dao.Exec("DELETE FROM stock_basics").Error; err != nil {
		logger.SugaredLogger.Errorf("[Scheduler] 清空 stock_basics 失败: %v", err)
	}
	if err := db.Dao.CreateInBatches(stockBasics, 400).Error; err != nil {
		logger.SugaredLogger.Errorf("[Scheduler] 写入 stock_basics 失败: %v", err)
	}
	log.Printf("[Scheduler] StockBasic 写入 %d 条", len(*stockBasics))
}

// isTradingTime 判断当前是否 A 股交易时段（004 批1：收敛到 data 包统一实现，
// 含法定节假日校验；原副本仅有周末+固定时间窗，且与桌面口径存在 12:57-13:00 差异）。
func isTradingTime() bool {
	return data.IsTradingTime(time.Now())
}
