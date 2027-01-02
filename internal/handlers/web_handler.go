package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-resty/resty/v2"

	"go-stock/backend/agent"
	"go-stock/backend/data"
	httpclient "go-stock/backend/data/httpclient"
	llmapi "go-stock/backend/data/llm"
	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/backend/models"
	"go-stock/backend/security"
	"go-stock/backend/services"
	"go-stock/internal/middleware"
)

// CronSchedulerHooks 定时任务调度器回调（由 webserver 注册，避免循环导入）
var CronSchedulerHooks struct {
	AddCronTask    func(task *models.CronTask) error
	RemoveCronTask func(taskID uint)
}

// GetTelegraphList 获取新闻电报列表
func GetTelegraphList(c *gin.Context) {
	source := c.DefaultQuery("source", "")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	news := data.NewMarketNewsApi().GetTelegraphList(source)
	if news != nil && limit > 0 && len(*news) > limit {
		*news = (*news)[:limit]
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": news})
}

// RefreshTelegraphList 刷新新闻电报
// 029：抓源前走统一 60s 节流（按 source 分键，与后台采集共用键），
// 并接住「本次新入库的增量条目」广播给 SSE 订阅方；节流未放行仍照常读库返回。
func RefreshTelegraphList(c *gin.Context) {
	source := c.DefaultQuery("source", "")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	newsApi := data.NewMarketNewsApi()
	switch source {
	case "财联社电报":
		if data.ShouldFetchNews(source) {
			BroadcastNewsIncrement(source, newsApi.TelegraphList(30))
		}
	case "新浪财经":
		if data.ShouldFetchNews(source) {
			BroadcastNewsIncrement(source, newsApi.GetSinaNews(30))
		}
	case "外媒":
		if data.ShouldFetchNews(source) {
			BroadcastNewsIncrement(source, newsApi.TradingViewNews())
		}
	}
	news := newsApi.GetTelegraphList(source)
	if news != nil && limit > 0 && len(*news) > limit {
		*news = (*news)[:limit]
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": news})
}

// GlobalStockIndexes 获取全球指数
func GlobalStockIndexes(c *gin.Context) {
	// 直接从API获取最新数据
	apiData := data.NewMarketNewsApi().GlobalStockIndexes(30)
	if apiData == nil {
		apiData = map[string]any{}
	}

	// 返回与桌面端一致的格式
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"msg":     "success",
		"data":    apiData,
		"message": "success",
	})
}

// GetIndustryRank 获取行业排名
func GetIndustryRank(c *gin.Context) {
	sort := c.DefaultQuery("sort", "0")
	cnt, _ := strconv.Atoi(c.DefaultQuery("cnt", "150"))
	res := data.NewMarketNewsApi().GetIndustryRank(sort, cnt)
	// 腾讯API返回 {"code":0,"msg":"ok","data":[{bd_name,...},...]}
	// data 直接就是数组
	if res != nil {
		if items, ok := res["data"].([]any); ok {
			c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": items})
			return
		}
		// 兼容旧格式：data 可能是 map{"item":[...]}
		if dataMap, ok := res["data"].(map[string]any); ok {
			if items, exists := dataMap["item"]; exists {
				c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": items})
				return
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []any{}})
}

// GetIndustryMoneyRankSina 获取行业资金排名
func GetIndustryMoneyRankSina(c *gin.Context) {
	fenlei := c.DefaultQuery("fenlei", "0")
	sort := c.DefaultQuery("sort", "netamount")
	res := data.NewMarketNewsApi().GetIndustryMoneyRankSina(fenlei, sort)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetMoneyRankSina 获取个股资金排名
func GetMoneyRankSina(c *gin.Context) {
	sort := c.DefaultQuery("sort", "netamount")
	res := data.NewMarketNewsApi().GetMoneyRankSina(sort)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetStockMoneyTrendByDay 获取个股资金趋势
func GetStockMoneyTrendByDay(c *gin.Context) {
	stockCode := c.Param("code")
	days, _ := strconv.Atoi(c.DefaultQuery("days", "10"))
	res := data.NewMarketNewsApi().GetStockMoneyTrendByDay(stockCode, days)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetLongTigerRank 获取龙虎榜
func GetLongTigerRank(c *gin.Context) {
	date := c.DefaultQuery("date", time.Now().Format("2006-01-02"))
	ranks := data.NewMarketNewsApi().LongTiger(date)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": ranks})
}

// GetStockResearchReport 获取个股研报
func GetStockResearchReport(c *gin.Context) {
	stockCode := c.DefaultQuery("stockCode", "")
	days, _ := strconv.Atoi(c.DefaultQuery("days", "90"))
	res := data.NewMarketNewsApi().StockResearchReport(stockCode, days)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetStockNotice 获取公司公告
func GetStockNotice(c *gin.Context) {
	stockCode := c.DefaultQuery("stockCode", "")
	res := data.NewMarketNewsApi().StockNotice(stockCode)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetIndustryResearchReport 获取行业研究报告
func GetIndustryResearchReport(c *gin.Context) {
	industryCode := c.DefaultQuery("industryCode", "")
	days, _ := strconv.Atoi(c.DefaultQuery("days", "90"))
	res := data.NewMarketNewsApi().IndustryResearchReport(industryCode, days)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetHotStock 获取热门股票
func GetHotStock(c *gin.Context) {
	marketType := c.DefaultQuery("marketType", "10")
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	res := data.NewMarketNewsApi().XUEQIUHotStock(size, marketType)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetHotEvent 获取热门事件
func GetHotEvent(c *gin.Context) {
	size, _ := strconv.Atoi(c.DefaultQuery("size", "10"))
	res := data.NewMarketNewsApi().HotEvent(size)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetHotTopic 获取热门话题
func GetHotTopic(c *gin.Context) {
	size, _ := strconv.Atoi(c.DefaultQuery("size", "10"))
	res := data.NewMarketNewsApi().HotTopic(size)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetInvestCalendar 获取投资日历
func GetInvestCalendar(c *gin.Context) {
	yearMonth := c.DefaultQuery("yearMonth", "")
	res := data.NewMarketNewsApi().InvestCalendar(yearMonth)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetClsCalendar 获取财经日历
func GetClsCalendar(c *gin.Context) {
	res := data.NewMarketNewsApi().ClsCalendar()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": res})
}

// GetEMDictCode 获取东方财富板块代码
func GetEMDictCode(c *gin.Context) {
	code := c.Param("code")
	cache := data.NewMarketNewsApi()
	_ = cache
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": code})
}

// GetTradingRecordStatistics 获取交易记录统计（用户隔离）
func GetTradingRecordStatistics(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	svc := services.GetTradingService()
	stats, err := svc.GetTradingRecordStatistics(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": -1, "message": "获取统计数据失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    stats,
	})
}

// GetAllStockInfoList 获取所有股票信息列表
func GetAllStockInfoList(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "50"))
	keyword := c.DefaultQuery("keyword", "")

	var total int64
	var stocks []models.AllStockInfo

	query := db.Dao.Model(&models.AllStockInfo{})
	if keyword != "" {
		query = query.Where("name LIKE ? OR code LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	query.Count(&total)

	offset := (page - 1) * pageSize
	query.Offset(offset).Limit(pageSize).Find(&stocks)

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"list":     stocks,
			"total":    total,
			"page":     page,
			"pageSize": pageSize,
		},
	})
}

// GetAllStocks 获取股票列表（技术面筛选）
func GetAllStocks(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "50"))
	keyword := c.DefaultQuery("keyword", "")

	// 解析技术指标筛选条件
	indicators := models.TechnicalIndicators{}
	// 从请求参数解析布尔类型指标
	if c.Query("MACD_GOLDEN_FORK") == "true" {
		indicators.MACDGOLDENFORK = true
	}
	if c.Query("KDJ_GOLDEN_FORK") == "true" {
		indicators.KDJGOLDENFORK = true
	}
	if c.Query("BREAK_THROUGH") == "true" {
		indicators.BREAKTHROUGH = true
	}
	if c.Query("LOW_FUNDS_INFLOW") == "true" {
		indicators.LOWFUNDSINFLOW = true
	}
	if c.Query("HIGH_FUNDS_OUTFLOW") == "true" {
		indicators.HIGHFUNDSOUTFLOW = true
	}
	if c.Query("BREAKUP_MA_5DAYS") == "true" {
		indicators.BREAKUPMA5DAYS = true
	}
	if c.Query("LONG_AVG_ARRAY") == "true" {
		indicators.LONGAVGARRAY = true
	}
	if c.Query("SHORT_AVG_ARRAY") == "true" {
		indicators.SHORTAVGARRAY = true
	}
	if c.Query("UPPER_LARGE_VOLUME") == "true" {
		indicators.UPPERLARGEVOLUME = true
	}
	if c.Query("DOWN_NARROW_VOLUME") == "true" {
		indicators.DOWNNARROWVOLUME = true
	}
	if c.Query("ONE_DAYANG_LINE") == "true" {
		indicators.ONEDAYANGLINE = true
	}
	if c.Query("TWO_DAYANG_LINES") == "true" {
		indicators.TWODAYANGLINES = true
	}
	if c.Query("RISE_SUN") == "true" {
		indicators.RISESUN = true
	}
	if c.Query("POWER_FULGUN") == "true" {
		indicators.POWERFULGUN = true
	}
	if c.Query("RESTORE_JUSTICE") == "true" {
		indicators.RESTOREJUSTICE = true
	}
	if c.Query("DOWN_7DAYS") == "true" {
		indicators.DOWN7DAYS = true
	}
	if c.Query("UPPER_8DAYS") == "true" {
		indicators.UPPER8DAYS = true
	}
	if c.Query("UPPER_9DAYS") == "true" {
		indicators.UPPER9DAYS = true
	}
	if c.Query("UPPER_4DAYS") == "true" {
		indicators.UPPER4DAYS = true
	}
	if c.Query("HEAVEN_RULE") == "true" {
		indicators.HEAVENRULE = true
	}
	if c.Query("UPSIDE_VOLUME") == "true" {
		indicators.UPSIDEVOLUME = true
	}
	if c.Query("BEARISH_ENGULFING") == "true" {
		indicators.BEARISHENGULFING = true
	}
	if c.Query("REVERSING_HAMMER") == "true" {
		indicators.REVERSINGHAMMER = true
	}
	if c.Query("SHOOTING_STAR") == "true" {
		indicators.SHOOTINGSTAR = true
	}
	if c.Query("EVENING_STAR") == "true" {
		indicators.EVENINGSTAR = true
	}
	if c.Query("FIRST_DAWN") == "true" {
		indicators.FIRSTDAWN = true
	}
	if c.Query("PREGNANT") == "true" {
		indicators.PREGNANT = true
	}
	if c.Query("BLACK_CLOUD_TOPS") == "true" {
		indicators.BLACKCLOUDTOPS = true
	}
	if c.Query("MORNING_STAR") == "true" {
		indicators.MORNINGSTAR = true
	}
	if c.Query("NARROW_FINISH") == "true" {
		indicators.NARROWFINISH = true
	}

	// 解析数值类型指标
	if v := c.Query("UPP_DAYS"); v != "" {
		if num, err := strconv.Atoi(v); err == nil {
			indicators.UPP_DAYS = num
		}
	}
	if v := c.Query("CONCERN_RANK_7DAYS"); v != "" {
		if num, err := strconv.Atoi(v); err == nil {
			indicators.CONCERN_RANK_7DAYS = num
		}
	}
	if v := c.Query("UPNDAY"); v != "" {
		if num, err := strconv.Atoi(v); err == nil {
			indicators.UPNDAY = num
		}
	}
	if v := c.Query("DOWNNDAY"); v != "" {
		if num, err := strconv.Atoi(v); err == nil {
			indicators.DOWNNDAY = num
		}
	}

	result := data.NewStockDataApi().GetAllStocks(page, pageSize, keyword, indicators)
	if result == nil {
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"message": "success",
			"data":    gin.H{"result": gin.H{"data": []interface{}{}, "count": 0}},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"result": gin.H{
				"data":        result.Result.Data,
				"count":       result.Result.Count,
				"nextpage":    result.Result.Nextpage,
				"currentpage": result.Result.Currentpage,
			},
		},
	})
}

// GetSponsorInfo 获取 VIP 信息（Web 端）。
// 2026-12-13 修订：Web 端 VIP 控制只由 Web 用户自身决定（users 表 vipLevel/vipEndAt +
// 角色自动映射），不再读取桌面赞助码（EffectiveSponsorVipLevelForUser 是桌面解密逻辑，
// Web 用户与桌面赞助码是两套独立来源，混用会出现「没填赞助码却按赞助码判级」的歧义）。
func GetSponsorInfo(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	level := 0
	active := false

	if userID > 0 {
		var user models.User
		if err := db.Dao.Where("id = ?", userID).First(&user).Error; err == nil {
			if user.IsActive {
				role := middleware.GetUserRole(user)
				// 角色是VIP及以上
				if role == middleware.RoleVIP || role == middleware.RoleAdmin || role == middleware.RoleSuperAdmin {
					active = true
					if role == middleware.RoleVIP && level < 2 {
						level = 2
					} else if role == middleware.RoleAdmin && level < 3 {
						level = 3
					} else if role == middleware.RoleSuperAdmin && level < 4 {
						level = 4
					}
				}
				// 检查用户表中的VIP信息
				if !active && user.VipLevel > 0 && user.VipEndAt != nil && !user.VipEndAt.IsZero() {
					if time.Now().Before(*user.VipEndAt) {
						active = true
						if user.VipLevel > level {
							level = user.VipLevel
						}
					}
				}
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"sponsor":  active,
			"vipLevel": level,
			"active":   active,
		},
	})
}

// CheckSponsorCode 校验赞助码并持久化到当前用户配置（对应桌面端 App.CheckSponsorCode）。
// 请求体 {"sponsorCode": "..."}；校验通过后写入用户 settings，前端据此提示成功/失败。
func CheckSponsorCode(c *gin.Context) {
	var req struct {
		SponsorCode string `json:"sponsorCode"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "赞助码不能为空,请输入正确的赞助码!"})
		return
	}
	sponsorCode := strings.TrimSpace(req.SponsorCode)
	if sponsorCode == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "赞助码不能为空,请输入正确的赞助码!"})
		return
	}
	// 040 批次（上游 4873ca3）：统一入口兼容 v1 AES 与 v2 Ed25519 签名赞助码。
	if _, err := data.DecodeSponsorCode(sponsorCode, data.SponsorDecryptKeyHex); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "赞助码错误，请输入正确的赞助码!"})
		return
	}
	// 校验通过后持久化到当前用户配置
	userID, _ := middleware.GetUserIDFromContext(c)
	config := data.GetSettingConfigByUserID(userID)
	if config != nil && config.SponsorCode != sponsorCode {
		config.SponsorCode = sponsorCode
		if err := data.UpdateConfigByUserID(userID, config); err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "赞助码校验成功，但保存配置失败: " + err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": gin.H{"code": 1, "msg": "赞助码校验成功，感谢您的支持!"}})
}

// GetCronTaskTypes 获取定时任务类型
func GetCronTaskTypes(c *gin.Context) {
	types := agent.NewCronTaskApi().GetTaskTypes()
	result := make([]map[string]string, len(types))
	for i, t := range types {
		result[i] = map[string]string{
			"name":  t.A,
			"label": t.B,
		}
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// CreateCronTask 创建定时任务（用户隔离：自动关联当前用户）
func CreateCronTask(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var task models.CronTask
	if err := c.ShouldBindJSON(&task); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}

	task.UserID = userID

	err := agent.NewCronTaskApi().Create(&task)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "创建失败：" + err.Error()})
		return
	}

	// 同步添加到调度器
	if task.Enable && CronSchedulerHooks.AddCronTask != nil {
		CronSchedulerHooks.AddCronTask(&task)
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "创建成功"})
}

// SearchCronTasks 搜索定时任务（用户隔离）
func SearchCronTasks(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	keyword := c.DefaultQuery("keyword", "")
	tasks := agent.NewCronTaskApi().SearchTasks(keyword, userID)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": tasks})
}

// GetCronTaskList 获取定时任务列表（用户隔离）
func GetCronTaskList(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "10"))
	name := c.DefaultQuery("name", "")
	taskType := c.DefaultQuery("taskType", "")
	status := c.DefaultQuery("status", "")

	query := &models.CronTaskQuery{
		UserID:   userID,
		Page:     page,
		PageSize: pageSize,
		Name:     name,
		TaskType: taskType,
		Status:   status,
	}

	result := agent.NewCronTaskApi().List(query)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetCronTaskByID 获取定时任务详情（用户隔离：禁止查看他人任务）
func GetCronTaskByID(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的任务ID"})
		return
	}

	task, err := agent.NewCronTaskApi().GetByID(uint(id), userID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "任务不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": task})
}

// ExecuteCronTaskNow 立即执行定时任务（用户隔离）
func ExecuteCronTaskNow(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的任务ID"})
		return
	}

	task, err := agent.NewCronTaskApi().GetByID(uint(id), userID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "任务不存在：" + err.Error()})
		return
	}

	go func() {
		// 用 context.Background() 而非 nil：执行器会把 ctx 透传给 AI 调用链
		// （http.NewRequestWithContext 对 nil ctx 会直接报错）。
		err := agent.NewCronTaskApi().ExecuteTask(context.Background(), task)
		if err != nil {
			logger.SugaredLogger.Errorf("执行任务失败：%v %s", err, task.Name)
		}
	}()

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "任务已开始执行"})
}

// UpdateCronTask 更新定时任务（用户隔离：禁止修改他人任务）
func UpdateCronTask(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var task models.CronTask
	if err := c.ShouldBindJSON(&task); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}

	task.UserID = userID

	err := agent.NewCronTaskApi().Update(&task)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "更新失败：" + err.Error()})
		return
	}

	// 同步更新调度器（移除旧 entry，添加新 entry）
	if CronSchedulerHooks.AddCronTask != nil {
		CronSchedulerHooks.AddCronTask(&task)
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "更新成功"})
}

// DeleteCronTask 删除定时任务（用户隔离：禁止删除他人任务）
func DeleteCronTask(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的任务ID"})
		return
	}

	err = agent.NewCronTaskApi().Delete(uint(id), userID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "删除失败：" + err.Error()})
		return
	}

	// 从调度器移除
	if CronSchedulerHooks.RemoveCronTask != nil {
		CronSchedulerHooks.RemoveCronTask(uint(id))
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

// EnableCronTask 启用/暂停定时任务（用户隔离：禁止操作他人任务）
func EnableCronTask(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的任务ID"})
		return
	}

	var req struct {
		Enable bool `json:"enable"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误"})
		return
	}

	err = agent.NewCronTaskApi().EnableTask(uint(id), req.Enable, userID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "操作失败：" + err.Error()})
		return
	}

	// 同步调度器：启用则添加，禁用则移除
	if req.Enable {
		task, _ := agent.NewCronTaskApi().GetByID(uint(id), userID)
		if task != nil && CronSchedulerHooks.AddCronTask != nil {
			CronSchedulerHooks.AddCronTask(task)
		}
	} else {
		if CronSchedulerHooks.RemoveCronTask != nil {
			CronSchedulerHooks.RemoveCronTask(uint(id))
		}
	}

	msg := "已暂停"
	if req.Enable {
		msg = "已启用"
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg})
}

// ShareText 分享文本
func ShareText(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": "分享成功"})
}

// ShareAnalysis 分享分析
func ShareAnalysis(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": "分享成功"})
}

// SendDingDingMessage 发送钉钉消息（Web端用户隔离，读取当前用户配置）
func SendDingDingMessage(c *gin.Context) {
	var req struct {
		Message   string `json:"message"`
		StockCode string `json:"stockCode"`
		Title     string `json:"title"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	title := req.Title
	if title == "" {
		title = req.StockCode
	}
	msg := req.Message
	if msg == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": "消息为空，跳过发送"})
		return
	}
	// 读取当前用户的钉钉配置，而非全局默认配置
	userID, _ := middleware.GetUserIDFromContext(c)
	cfg := data.GetSettingConfigByUserID(userID)
	if cfg == nil || cfg.Settings == nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "用户配置不存在"})
		return
	}
	result := data.NewDingDingAPI().SendToDingDingWithConfig(title, msg, cfg.DingPushEnable, cfg.DingRobot)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// SendFeishuMessage 发送飞书消息（Web端用户隔离，读取当前用户配置）
func SendFeishuMessage(c *gin.Context) {
	var req struct {
		Message   string `json:"message"`
		StockCode string `json:"stockCode"`
		MsgType   int    `json:"msgType"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	msg := req.Message
	if msg == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": "消息为空，跳过发送"})
		return
	}
	userID, _ := middleware.GetUserIDFromContext(c)
	cfg := data.GetSettingConfigByUserID(userID)
	if cfg == nil || cfg.Settings == nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "用户配置不存在"})
		return
	}
	result := data.NewFeishuAPI().SendFeishuMessageWithConfig(msg, cfg.FeishuPushEnable, cfg.FeishuRobot)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// CheckFrequentTrading 检查频繁交易
//
// 014 批次 T11：改走 backend/services 的带用户过滤实现（CheckFrequentTradingWithUser），
// 不再调用 data 层无过滤版本——原实现会让 Web 端把「全站」的交易记录算进单个用户的检查里。
//
// 同时修正响应结构：原实现把 (bool, string) 元组直接塞进 data，JSON 序列化成数组，
// 而前端（TradingRecordManager.vue）按桌面端契约读取 {canTrade, msg}，
// 导致 Web 端该检查恒为「放行」（res.canTrade === undefined 分支），形同虚设。
func CheckFrequentTrading(c *gin.Context) {
	stockCode := c.Query("stockCode")
	if stockCode == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": false})
		return
	}
	userID, _ := middleware.GetUserIDFromContext(c)
	canTrade, msg := services.GetTradingService().CheckFrequentTradingWithUser(stockCode, userID)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": gin.H{
		"canTrade": canTrade,
		"msg":      msg,
	}})
}

// isSSRFBlockedHost 判断域名/IP 是否指向内网或保留地址（解析真实 IP 后校验，防 DNS 重绑定）。
//
// 014 批次 T02：实现已迁至 backend/security（供 backend/agent 的定时任务复用），
// 此处保留同名薄包装，plaza_handler.go / web_handler.go 的既有调用点零改动。
func isSSRFBlockedHost(host string) bool {
	return security.IsSSRFBlockedHost(host)
}

// ssrfRejectMessage 对目标主机做三态 SSRF 判定，放行时返回空串，拒绝时返回给用户的中文提示。
//
// 014 批次 F26（EDGE-13）：原实现一律提示「不允许访问内网地址」，
// 但真实原因可能是「域名解析不了」（DNS 故障 / 域名下线 / .invalid 保留域）——
// 两者是性质完全不同的事件（安全事件 vs 运维事件），混为一谈会让排查无从下手。
func ssrfRejectMessage(host string) string {
	verdict := security.CheckSSRFHost(host)
	if verdict.Allowed {
		return ""
	}
	if verdict.IsUnresolvable() {
		return "目标域名无法解析（DNS 故障或域名不存在）：" + host
	}
	return "不允许访问内网地址"
}

// isPrivateIP 判断 IP 是否属于内网/保留/环回等不可公网访问的地址段。
// 014 批次 T02：实现已迁至 backend/security，此处保留同名薄包装。
func isPrivateIP(ip net.IP) bool {
	return security.IsPrivateIP(ip)
}

// ===== AI 模型服务「配置页探测」端点（048 上游同步）=====
//
// 上游 AgentService 的 FetchAiModels / FetchAiModelInfo / TestAiAPI 在 048 同步中扩展了
// 自定义 Header（extraHeaders）与该配置自身的 HTTP 代理（httpProxyEnabled / httpProxy）；
// Web 端不引入 Wails 绑定，故在 handler 层按同一口径实现，前端经 wails-bridge.js 映射到
// GET /ai/models 、GET /ai/model-info 、POST /ai/test 。
//
// 与桌面端的差异（Web 端必须保留）：
//   - baseUrl 走 SSRF 校验（桌面端是本机用户输入，Web 端是多用户远程输入）；
//   - 响应沿用既有 AiModelInfo JSON 结构，避免影响旧调用方。

// resolveWebAIConfigProxy 解析配置页测试/拉取模型时应使用的代理地址。
// 与对话请求一致：仅当该 AI 配置开启 HTTP 代理且填写了地址时走代理，不回退全局爬虫代理。
func resolveWebAIConfigProxy(httpProxyEnabled bool, httpProxy string) string {
	if !httpProxyEnabled {
		return ""
	}
	return strings.TrimSpace(httpProxy)
}

// isWebProxyURL 校验代理地址格式，避免把畸形值塞进 http.Transport。
func isWebProxyURL(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
		return true
	}
	return false
}

func newWebAIConfigFetchClient(baseUrl string, httpProxyEnabled bool, httpProxy string) *resty.Client {
	client := httpclient.CreateProxiedHTTPClient(30*time.Second, resolveWebAIConfigProxy(httpProxyEnabled, httpProxy))
	client.SetBaseURL(baseUrl)
	client.SetRedirectPolicy(resty.NoRedirectPolicy()) // 禁止跟随 302，防止绕过 SSRF 校验
	return client
}

// validateWebAIProbeTarget 统一校验 baseUrl / 代理设置；通过时返回空串。
func validateWebAIProbeTarget(baseUrl string, proxyEnabled bool, proxy string) string {
	parsedURL, err := url.Parse(baseUrl)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		return "baseUrl 必须是 http 或 https 协议"
	}
	// 阻止访问内网地址（解析真实 IP 后校验，覆盖全部保留段，防 DNS 重绑定）
	if isSSRFBlockedHost(parsedURL.Hostname()) {
		return "不允许访问内网地址"
	}
	if proxyEnabled && strings.TrimSpace(proxy) == "" {
		return "已启用 HTTP 代理，请填写代理地址"
	}
	if !isWebProxyURL(proxy) {
		return "HTTP 代理地址格式不正确"
	}
	return ""
}

// fetchWebAiModels 拉取 /models 列表（OpenAI 兼容接口）。
func fetchWebAiModels(baseUrl, apiKey, extraHeaders string, httpProxyEnabled bool, httpProxy string) ([]string, error) {
	type modelItem struct {
		ID string `json:"id"`
	}
	var respData struct {
		Data []modelItem `json:"data"`
	}
	client := newWebAIConfigFetchClient(baseUrl, httpProxyEnabled, httpProxy)
	req := client.R().
		SetHeader("Authorization", "Bearer "+apiKey).
		SetHeader("Content-Type", "application/json").
		SetResult(&respData)
	if extra := llmapi.BuildExtraHeaders(extraHeaders, ""); len(extra) > 0 {
		req = req.SetHeaders(extra)
	}
	resp, err := req.Get("/models")
	if err != nil {
		logger.SugaredLogger.Errorf("FetchAiModels error: %v", err)
		return []string{}, err
	}
	if resp.IsError() {
		logger.SugaredLogger.Errorf("FetchAiModels http error: %s", resp.Status())
		return []string{}, fmt.Errorf("HTTP %s", resp.Status())
	}
	modelsList := make([]string, 0, len(respData.Data))
	for _, m := range respData.Data {
		if strings.TrimSpace(m.ID) != "" {
			modelsList = append(modelsList, m.ID)
		}
	}
	return modelsList, nil
}

// FetchAiModels 获取AI模型列表
// GET /ai/models?baseUrl=&apiKey=&extraHeaders=&httpProxyEnabled=&httpProxy=
func FetchAiModels(c *gin.Context) {
	baseUrl := strings.TrimSpace(c.Query("baseUrl"))
	apiKey := strings.TrimSpace(c.Query("apiKey"))
	extraHeaders := c.Query("extraHeaders")
	proxyEnabled := c.Query("httpProxyEnabled") == "true" || c.Query("httpProxyEnabled") == "1"
	proxy := strings.TrimSpace(c.Query("httpProxy"))

	if baseUrl == "" || apiKey == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []string{}})
		return
	}
	if msg := validateWebAIProbeTarget(baseUrl, proxyEnabled, proxy); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": msg})
		return
	}

	modelsList, err := fetchWebAiModels(baseUrl, apiKey, extraHeaders, proxyEnabled, proxy)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []string{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": modelsList})
}

// TestAiAPI 测试模型服务接口连通性：POST /ai/test
// body: {baseUrl, apiKey, extraHeaders, httpProxyEnabled, httpProxy}
func TestAiAPI(c *gin.Context) {
	var req struct {
		BaseURL          string `json:"baseUrl"`
		APIKey           string `json:"apiKey"`
		ExtraHeaders     string `json:"extraHeaders"`
		HTTPProxyEnabled bool   `json:"httpProxyEnabled"`
		HTTPProxy        string `json:"httpProxy"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "请求格式错误: " + err.Error()})
		return
	}
	baseUrl := strings.TrimSpace(req.BaseURL)
	apiKey := strings.TrimSpace(req.APIKey)
	proxy := strings.TrimSpace(req.HTTPProxy)

	if baseUrl == "" || apiKey == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": "请先填写接口地址和 apiKey"})
		return
	}
	if msg := validateWebAIProbeTarget(baseUrl, req.HTTPProxyEnabled, proxy); msg != "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": "测试失败：" + msg})
		return
	}

	proxyHint := "直连"
	if proxyURL := resolveWebAIConfigProxy(req.HTTPProxyEnabled, proxy); proxyURL != "" {
		proxyHint = "代理 " + proxyURL
	}
	modelsList, err := fetchWebAiModels(baseUrl, apiKey, req.ExtraHeaders, req.HTTPProxyEnabled, proxy)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success",
			"data": fmt.Sprintf("测试失败（%s）：%v", proxyHint, err)})
		return
	}
	if len(modelsList) == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success",
			"data": fmt.Sprintf("接口已连通（%s），但未返回可用模型", proxyHint)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success",
		"data": fmt.Sprintf("测试成功（%s）：获取到 %d 个模型", proxyHint, len(modelsList))})
}

// AiModelInfo 模型信息（ContextWindow 与桌面端 AiModelInfo 对齐）
type AiModelInfo struct {
	ModelName     string `json:"modelName"`
	MaxTokens     int    `json:"maxTokens"`
	ContextWindow int    `json:"contextWindow"`
	Source        string `json:"source"`
}

// FetchAiModelInfo 获取单个AI模型的上下文窗口与最大输出Token
// GET /ai/model-info?baseUrl=&apiKey=&modelName=&extraHeaders=&httpProxyEnabled=&httpProxy=
func FetchAiModelInfo(c *gin.Context) {
	baseUrl := strings.TrimSpace(c.Query("baseUrl"))
	apiKey := strings.TrimSpace(c.Query("apiKey"))
	modelName := strings.TrimSpace(c.Query("modelName"))
	extraHeaders := c.Query("extraHeaders")
	proxyEnabled := c.Query("httpProxyEnabled") == "true" || c.Query("httpProxyEnabled") == "1"
	proxy := strings.TrimSpace(c.Query("httpProxy"))

	info := &AiModelInfo{ModelName: modelName}

	if apiKey != "" && baseUrl != "" && modelName != "" && validateWebAIProbeTarget(baseUrl, proxyEnabled, proxy) == "" {
		type modelDetail struct {
			ID             string `json:"id"`
			MaxContextLen  int    `json:"max_context_length"`
			ContextLength  int    `json:"context_length"`
			MaxOutputTok   int    `json:"max_output_tokens"`
			MaxTokensField int    `json:"max_tokens"`
		}
		var detail modelDetail

		client := newWebAIConfigFetchClient(baseUrl, proxyEnabled, proxy)
		req := client.R().
			SetHeader("Authorization", "Bearer "+apiKey).
			SetHeader("Content-Type", "application/json").
			SetResult(&detail)
		if extra := llmapi.BuildExtraHeaders(extraHeaders, ""); len(extra) > 0 {
			req = req.SetHeaders(extra)
		}
		resp, err := req.Get("/models/" + modelName)
		if err == nil && !resp.IsError() && detail.ID != "" {
			// 上下文窗口：优先 max_context_length，其次 context_length
			if detail.MaxContextLen > 0 {
				info.ContextWindow = detail.MaxContextLen
				info.Source = "api"
			} else if detail.ContextLength > 0 {
				info.ContextWindow = detail.ContextLength
				info.Source = "api"
			}
			// 输出上限：优先 max_output_tokens，其次 max_tokens
			if detail.MaxOutputTok > 0 {
				info.MaxTokens = detail.MaxOutputTok
				info.Source = "api"
			} else if detail.MaxTokensField > 0 {
				info.MaxTokens = detail.MaxTokensField
				info.Source = "api"
			}
		}
	}

	// 兜底：内置模型表补全未获取到的字段（与桌面端 agent.GetBuiltinModel* 同口径）
	if info.ContextWindow == 0 {
		if cw := agent.GetBuiltinModelContextWindow(modelName); cw > 0 {
			info.ContextWindow = cw
			if info.Source == "" {
				info.Source = "builtin"
			}
		}
	}
	if info.MaxTokens == 0 {
		if mo := agent.GetBuiltinModelMaxOutput(modelName); mo > 0 {
			info.MaxTokens = mo
			if info.Source == "" {
				info.Source = "builtin"
			}
		} else if maxTokens := getWebBuiltinModelMaxTokens(modelName); maxTokens > 0 {
			info.MaxTokens = maxTokens
			info.Source = "builtin"
		}
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": info})
}

// getWebBuiltinModelMaxTokens 内置模型最大Token对照表（与桌面端 getBuiltinModelMaxTokens 一致）
func getWebBuiltinModelMaxTokens(modelName string) int {
	modelTokenMap := map[string]int{
		"deepseek-chat":        65536,
		"deepseek-reasoner":    65536,
		"deepseek-coder":       16384,
		"deepseek-v3":          65536,
		"deepseek-r1":          65536,
		"gpt-4o":               16384,
		"gpt-4o-mini":          16384,
		"gpt-4o-2024-05-13":    4096,
		"gpt-4-turbo":          4096,
		"gpt-4-turbo-preview":  4096,
		"gpt-4":                8192,
		"gpt-4-32k":            32768,
		"gpt-3.5-turbo":        4096,
		"gpt-3.5-turbo-16k":    16384,
		"gpt-4.1":              32768,
		"gpt-4.1-mini":         32768,
		"gpt-4.1-nano":         32768,
		"o1":                   100000,
		"o1-mini":              65536,
		"o1-preview":           32768,
		"o3-mini":              100000,
		"o4-mini":              100000,
		"claude-3-5-sonnet":    8192,
		"claude-3-5-haiku":     8192,
		"claude-3-opus":        4096,
		"claude-3-sonnet":      4096,
		"claude-3-haiku":       4096,
		"glm-4":                8192,
		"glm-4-plus":           4096,
		"glm-4-air":            4096,
		"glm-4-flash":          4096,
		"glm-4-long":           4096,
		"chatglm-turbo":        4096,
		"moonshot-v1-8k":       8192,
		"moonshot-v1-32k":      32768,
		"moonshot-v1-128k":     131072,
		"qwen-turbo":           8192,
		"qwen-plus":            131072,
		"qwen-max":             8192,
		"qwen-long":            65536,
		"qwen2.5-72b-instruct": 32768,
		"hunyuan-lite":         4096,
		"hunyuan-standard":     4096,
		"hunyuan-pro":          4096,
		"hunyuan-turbo":        4096,
		"spark-lite":           4096,
		"spark-pro":            4096,
		"spark-max":            4096,
		"spark-4.0-ultra":      4096,
		"yi-light":             16384,
		"yi-large":             16384,
		"yi-medium":            16384,
		"yi-spark":             16384,
		"yi-vision":            16384,
		"abab6.5-chat":         8192,
		"abab6.5s-chat":        8192,
		"abab5.5-chat":         4096,
		"baichuan2-turbo":      4096,
		"baichuan2-53b":        4096,
		"ernie-4.0":            4096,
		"ernie-3.5":            4096,
		"ernie-speed":          4096,
		"ernie-lite":           4096,
	}

	if maxTokens, ok := modelTokenMap[modelName]; ok {
		return maxTokens
	}

	for prefix, maxTokens := range map[string]int{
		"deepseek":      65536,
		"gpt-4o":        16384,
		"gpt-4-turbo":   4096,
		"gpt-4-":        8192,
		"gpt-3.5":       4096,
		"gpt-4.1":       32768,
		"o1-":           65536,
		"o3-":           100000,
		"o4-":           100000,
		"claude-3":      8192,
		"glm-4":         8192,
		"chatglm":       4096,
		"moonshot-v1":   8192,
		"qwen-":         8192,
		"qwen2":         32768,
		"hunyuan-":      4096,
		"spark-":        4096,
		"yi-":           16384,
		"abab":          8192,
		"baichuan":      4096,
		"ernie-":        4096,
		"llama-3":       8192,
		"llama3":        8192,
		"mistral-":      8192,
		"mixtral-":      32768,
		"codestral-":    32768,
		"gemini-1.5":    8192,
		"gemini-2":      8192,
		"command-r":     4096,
		"Qwen/Qwen":     32768,
		"deepseek-ai/":  65536,
		"meta-llama/":   8192,
		"mistralai/":    32768,
		"Pro/deepseek-": 65536,
		"Pro/qwen-":     32768,
	} {
		if strings.HasPrefix(modelName, prefix) {
			return maxTokens
		}
	}

	return 0
}

// GetHotStrategy 获取热门选股策略（从东方财富接口）
func GetHotStrategy(c *gin.Context) {
	res := data.NewSearchStockApi("").HotStrategy()
	c.JSON(http.StatusOK, res)
}

// FetchAndSaveMarketStatistic 获取并保存市场统计数据
func FetchAndSaveMarketStatistic(c *gin.Context) {
	err := data.NewMarketStatisticApi().FetchAndSave()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    -1,
			"message": "获取市场统计数据失败: " + err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "获取成功",
	})
}

// GetTodayMarketStatistic 获取今日市场统计数据
func GetTodayMarketStatistic(c *gin.Context) {
	stats := data.NewMarketStatisticApi().GetTodayData()
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    stats,
	})
}

// GetRecentDaysMarketStatistic 获取最近N天市场统计数据
func GetRecentDaysMarketStatistic(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	if days <= 0 {
		days = 7
	}
	stats := data.NewMarketStatisticApi().GetRecentDaysData(days)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    stats,
	})
}

// GetMarketStatisticByDate 按日期获取市场统计数据
func GetMarketStatisticByDate(c *gin.Context) {
	date := c.Query("date")
	if date == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    -1,
			"message": "日期参数不能为空",
		})
		return
	}
	stats := data.NewMarketStatisticApi().GetByDate(date)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    stats,
	})
}

// FetchAndSaveBKFundFlow 获取并保存板块资金流向数据
func FetchAndSaveBKFundFlow(c *gin.Context) {
	count, err := data.NewBKFundFlowApi().FetchAndSave()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    -1,
			"message": "获取板块资金流向失败: " + err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "获取成功",
		"data": gin.H{
			"count": count,
		},
	})
}

// GetBKFundFlowTopListByDate 获取指定日期最新快照的板块资金排名
func GetBKFundFlowTopListByDate(c *gin.Context) {
	date := c.Query("date")
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	topN, _ := strconv.Atoi(c.DefaultQuery("topN", "20"))
	list := data.NewBKFundFlowApi().GetBKFundFlowTopListByDate(date, topN)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    list,
	})
}

// GetBKFundFlowListByDate 获取某个板块指定日期的资金流向历史数据
func GetBKFundFlowListByDate(c *gin.Context) {
	code := c.Query("code")
	date := c.Query("date")
	if code == "" || date == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    -1,
			"message": "code 和 date 参数不能为空",
		})
		return
	}
	points := data.NewBKFundFlowApi().GetBKFundFlowListByDate(code, date)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    points,
	})
}

// GetAllBKCodes 获取所有板块代码和名称
func GetAllBKCodes(c *gin.Context) {
	codes := data.NewBKFundFlowApi().GetAllBKCodes()
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    codes,
	})
}

// GetBKFundFlowList 获取板块资金流向历史数据（折线图用）
func GetBKFundFlowList(c *gin.Context) {
	code := c.Query("code")
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    -1,
			"message": "code 参数不能为空",
		})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "240"))
	points := data.NewBKFundFlowApi().GetBKFundFlowList(code, limit)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    points,
	})
}

// GetBKFundFlowTopList 获取最新板块资金排名
func GetBKFundFlowTopList(c *gin.Context) {
	topN, _ := strconv.Atoi(c.DefaultQuery("topN", "20"))
	list := data.NewBKFundFlowApi().GetBKFundFlowTopList(topN)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    list,
	})
}

// GetAllConceptCodes 获取所有概念代码和名称
func GetAllConceptCodes(c *gin.Context) {
	codes := data.NewConceptFundFlowApi().GetAllConceptCodes()
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    codes,
	})
}

// FetchAndSaveConceptFundFlow 手动触发概念资金流向数据采集
func FetchAndSaveConceptFundFlow(c *gin.Context) {
	count, err := data.NewConceptFundFlowApi().FetchAndSave()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    -1,
			"message": "获取概念资金流向失败: " + err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "获取成功",
		"data": gin.H{
			"count": count,
		},
	})
}

// GetConceptFundFlowListByDate 获取某个概念指定日期的资金流向历史数据
func GetConceptFundFlowListByDate(c *gin.Context) {
	code := c.Query("code")
	date := c.Query("date")
	if code == "" || date == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    -1,
			"message": "code 和 date 参数不能为空",
		})
		return
	}
	points := data.NewConceptFundFlowApi().GetConceptFundFlowListByDate(code, date)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    points,
	})
}

// GetConceptFundFlowTopListByDate 获取指定日期最新快照的概念资金排名
func GetConceptFundFlowTopListByDate(c *gin.Context) {
	date := c.Query("date")
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	topN, _ := strconv.Atoi(c.DefaultQuery("topN", "20"))
	list := data.NewConceptFundFlowApi().GetConceptFundFlowTopListByDate(date, topN)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    list,
	})
}

// IndicatorSearchStock 指标选股（从东方财富接口）
func IndicatorSearchStock(c *gin.Context) {
	keyword := c.Query("keyword")
	if keyword == "" {
		c.JSON(http.StatusOK, gin.H{
			"code":    -1,
			"message": "搜索关键词不能为空",
		})
		return
	}
	res := data.NewSearchStockApi(keyword).SearchStock(5000)
	c.JSON(http.StatusOK, res)
}

// AnalyzeSentiment 分析情感
func AnalyzeSentiment(c *gin.Context) {
	text := c.DefaultQuery("text", "")
	result := data.AnalyzeSentiment(text)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"score":       result.Score,
			"category":    result.Category,
			"description": result.Description,
		},
	})
}

// GetHotWords 获取最近24小时热词
// 先确保数据库有最近24小时新闻，再分析（与桌面端用户手动刷新流程一致）
func GetHotWords(c *gin.Context) {
	// 先检查 DB 中是否已有 24h 内新闻
	var newsCount int64
	db.Dao.Model(&models.Telegraph{}).Where("created_at>?", time.Now().Add(-24*time.Hour)).Count(&newsCount)
	if newsCount == 0 && c.Query("refresh") == "1" {
		// 仅在显式 ?refresh=1 时主动爬取，避免 GET 请求产生对外请求/写副作用
		logger.SugaredLogger.Info("[GetHotWords] DB无24h新闻且要求刷新，开始爬取...")
		newsApi := data.NewMarketNewsApi()
		// 029：与后台采集共用节流键，并把新增条目广播给 SSE 订阅方。
		if data.ShouldFetchNews("财联社电报") {
			BroadcastNewsIncrement("财联社电报", newsApi.TelegraphList(30))
		}
		if data.ShouldFetchNews("新浪财经") {
			BroadcastNewsIncrement("新浪财经", newsApi.GetSinaNews(30))
		}
		db.Dao.Model(&models.Telegraph{}).Where("created_at>?", time.Now().Add(-24*time.Hour)).Count(&newsCount)
		logger.SugaredLogger.Infof("[GetHotWords] 爬取完成，当前24h新闻: %d条", newsCount)
	}
	result, frequencies := data.NewsAnalyze("", false)
	logger.SugaredLogger.Infof("[GetHotWords] DB中24h新闻: %d条, Score: %.2f, 词频数: %d",
		newsCount, result.Score, len(frequencies))
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"msg":  "success",
		"data": map[string]any{
			"result":      result,
			"frequencies": frequencies,
		},
	})
}

// GetStockChanges 获取股票异动数据（实时）
func GetStockChanges(c *gin.Context) {
	changeTypesStr := c.Query("changeTypes")
	var changeTypes []int
	if changeTypesStr != "" {
		for _, s := range strings.Split(changeTypesStr, ",") {
			if v, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
				changeTypes = append(changeTypes, v)
			}
		}
	}

	pageIndex, _ := strconv.Atoi(c.DefaultQuery("pageIndex", "0"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "50"))

	result := data.NewStockChangesApi().GetStockChanges(changeTypes, pageIndex, pageSize)
	if result == nil {
		c.JSON(http.StatusOK, gin.H{
			"code":       0,
			"message":    "success",
			"data":       []any{},
			"totalCount": 0,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":       0,
		"message":    "success",
		"data":       result.Data,
		"totalCount": result.TotalCount,
	})
}

// GetAllStockChangesWithPaging 获取全部异动数据（带分页）
func GetAllStockChangesWithPagingHandler(c *gin.Context) {
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "500"))

	result := data.NewStockChangesApi().GetAllStockChangesWithPaging(pageSize)
	if result == nil {
		c.JSON(http.StatusOK, gin.H{
			"code":       0,
			"message":    "success",
			"data":       []any{},
			"totalCount": 0,
		})
		return
	}

	// 保存到历史（仅当显式 ?save=1 时执行，避免 GET 请求产生写副作用）
	if c.Query("save") == "1" {
		historyService := data.NewStockChangeHistoryService()
		_, _ = historyService.SaveStockChangesWithDedup(result.Data)
	}

	c.JSON(http.StatusOK, gin.H{
		"code":       0,
		"message":    "success",
		"data":       result.Data,
		"totalCount": result.TotalCount,
	})
}

// SaveStockChangesToHistoryHandler 保存异动数据到历史
func SaveStockChangesToHistoryHandler(c *gin.Context) {
	// 使用 GetAllStockChangesWithPaging 获取所有类型的异动数据
	result := data.NewStockChangesApi().GetAllStockChangesWithPaging(500)
	if result == nil || len(result.Data) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"message": "没有获取到异动数据",
		})
		return
	}

	err := data.NewStockChangeHistoryService().SaveStockChanges(result.Data)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"message": "保存失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("成功保存 %d 条异动数据", len(result.Data)),
	})
}

// GetStockChangeHistoryHandler 获取异动历史数据
func GetStockChangeHistoryHandler(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "50"))
	stockCode := c.Query("stockCode")
	stockName := c.Query("stockName")
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")

	changeTypesStr := c.Query("changeTypes")
	var changeTypes []int
	if changeTypesStr != "" {
		for _, s := range strings.Split(changeTypesStr, ",") {
			if v, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
				changeTypes = append(changeTypes, v)
			}
		}
	}

	query := models.StockChangeHistoryQuery{
		Page:        page,
		PageSize:    pageSize,
		StockCode:   stockCode,
		StockName:   stockName,
		StartDate:   startDate,
		EndDate:     endDate,
		ChangeTypes: changeTypes,
	}

	result, err := data.NewStockChangeHistoryService().GetHistoryList(query)
	if err != nil || result == nil {
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"message": "success",
			"data": gin.H{
				"list":       []any{},
				"total":      0,
				"page":       page,
				"pageSize":   pageSize,
				"totalPages": 0,
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"list":       result.List,
			"total":      result.Total,
			"page":       result.Page,
			"pageSize":   result.PageSize,
			"totalPages": result.TotalPages,
		},
	})
}

// ValidateCronExpr 验证 Cron 表达式
func ValidateCronExpr(c *gin.Context) {
	expr := c.DefaultQuery("expr", "")
	if expr == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "Cron 表达式无效：表达式不能为空", "valid": false})
		return
	}

	err := agent.NewCronTaskApi().ValidateCronExpr(expr)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "Cron 表达式无效：" + err.Error(), "valid": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "Cron 表达式有效", "valid": true})
}

// CalculateNextRunTimes 计算未来 N 次执行时间
func CalculateNextRunTimes(c *gin.Context) {
	expr := c.DefaultQuery("expr", "")
	if expr == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []string{}})
		return
	}
	count, _ := strconv.Atoi(c.DefaultQuery("count", "5"))
	if count <= 0 {
		count = 5
	}
	times := agent.NewCronTaskApi().CalculateNextRunTimes(expr, count)
	// 将 time.Time 转为字符串
	result := make([]string, 0, len(times))
	for _, t := range times {
		result = append(result, t.Format("2006-01-02 15:04:05"))
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// CalculateNextRunTime 计算下次执行时间
func CalculateNextRunTime(c *gin.Context) {
	expr := c.DefaultQuery("expr", "")
	if expr == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": ""})
		return
	}
	next := agent.NewCronTaskApi().CalculateNextRunTime(expr)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": next.Format("2006-01-02 15:04:05")})
}

// GetUplimitHot 获取涨停梯队数据（与桌面端 GetUplimitHot 一致）
func GetUplimitHot(c *gin.Context) {
	date := c.DefaultQuery("date", "")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit <= 0 {
		limit = 20
	}
	result := data.NewMarketNewsApi().GetUplimitHot(date, limit)
	// 桌面端返回格式: {"code": xxx, "message": "xxx", "data": {...}}
	// 前端期望 code=20000 表示成功
	c.JSON(http.StatusOK, result)
}

// GetChangeRank 获取异动排行（股票/行业/概念异动次数）
func GetChangeRank(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "1"))
	topN, _ := strconv.Atoi(c.DefaultQuery("topN", "20"))
	if days <= 0 {
		days = 1
	}
	if topN <= 0 {
		topN = 20
	}

	result, err := data.NewStockChangeHistoryService().GetChangeRank(days, topN)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"message": "success",
			"data": gin.H{
				"topStocks":     []data.ChangeRankItem{},
				"topIndustries": []data.ChangeRankItem{},
				"topConcepts":   []data.ChangeRankItem{},
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    result,
	})
}

// GetDailyChangeStats 获取每日异动统计
func GetDailyChangeStats(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days <= 0 {
		days = 30
	}

	result, err := data.NewStockChangeHistoryService().GetDailyChangeStats(days)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []data.DailyChangeStats{}})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetChangeTypeDailyStats 获取按异动类型的每日统计
func GetChangeTypeDailyStats(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days <= 0 {
		days = 30
	}

	result, err := data.NewStockChangeHistoryService().GetChangeTypeDailyStats(days)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []data.ChangeTypeDailyStats{}})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetAllMarkets 获取所有市场
func GetAllMarkets(c *gin.Context) {
	markets, err := data.NewStockDataApi().GetAllMarkets()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []string{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": markets})
}

// GetAllIndustries 获取所有行业
func GetAllIndustries(c *gin.Context) {
	industries, err := data.NewStockDataApi().GetAllIndustries()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []string{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": industries})
}

// GetAllConcepts 获取所有概念
func GetAllConcepts(c *gin.Context) {
	concepts, err := data.NewStockDataApi().GetAllConcepts()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []string{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": concepts})
}

// GetAllSkills 获取所有技能
func GetAllSkills(c *gin.Context) {
	skills := data.NewSkillApi().GetAll()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": skills})
}

// GetSkillList 获取技能列表
func GetSkillList(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "10"))
	name := c.Query("name")
	category := c.Query("category")

	query := &models.SkillQuery{
		Page:     page,
		PageSize: pageSize,
		Name:     name,
		Category: category,
	}
	if enable := c.Query("enable"); enable != "" {
		parsed, err := strconv.ParseBool(enable)
		if err == nil {
			query.Enable = &parsed
		}
	}

	result := data.NewSkillApi().List(query)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetSkillByID 根据ID获取技能
func GetSkillByID(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的技能ID"})
		return
	}

	skill, err := data.NewSkillApi().GetByID(uint(id))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能不存在", "data": nil})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": skill})
}

// CreateSkill 创建技能
func CreateSkill(c *gin.Context) {
	var skill models.Skill
	if err := c.ShouldBindJSON(&skill); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	if err := data.NewSkillApi().Create(&skill); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "创建技能失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "创建成功", "data": skill})
}

// UpdateSkill 更新技能
func UpdateSkill(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的技能ID"})
		return
	}
	var skill models.Skill
	if err := c.ShouldBindJSON(&skill); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	skill.ID = uint(id)
	if err := data.NewSkillApi().Update(&skill); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "更新技能失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "更新成功"})
}

// DeleteSkill 删除技能
func DeleteSkill(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的技能ID"})
		return
	}
	if err := data.NewSkillApi().Delete(uint(id)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "删除技能失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

// EnableSkill 启用或禁用技能
func EnableSkill(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的技能ID"})
		return
	}
	var req struct {
		Enable bool `json:"enable"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	if err := data.NewSkillApi().EnableSkill(uint(id), req.Enable); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "操作失败: " + err.Error()})
		return
	}
	enableMsg := "已禁用"
	if req.Enable {
		enableMsg = "已启用"
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": enableMsg})
}

// ImportSkills 批量导入技能（JSON 文件上传或 JSON body）
func ImportSkills(c *gin.Context) {
	var skills []models.Skill

	// 优先尝试读取上传文件（限制请求体大小，防止大文件内存耗尽 DoS）
	const maxImportBytes = 10 << 20 // 10MB
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxImportBytes)
	file, _, err := c.Request.FormFile("file")
	if err == nil {
		defer file.Close()
		fileData, err := io.ReadAll(file)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "读取文件失败: " + err.Error()})
			return
		}
		if err := json.Unmarshal(fileData, &skills); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "JSON 格式错误: " + err.Error()})
			return
		}
	} else {
		// 回退到 JSON body
		if err := c.ShouldBindJSON(&skills); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
			return
		}
	}

	if len(skills) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "导入数据为空"})
		return
	}

	created, skipped, err := data.NewSkillApi().ImportSkills(skills)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "导入失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("导入完成：成功 %d 个，跳过（已存在） %d 个", created, skipped),
		"data": gin.H{
			"created": created,
			"skipped": skipped,
		},
	})
}

// ExportAllSkills 导出全部技能为 JSON
func ExportAllSkills(c *gin.Context) {
	skills := data.NewSkillApi().GetAllEnabledAndDisabled()
	if len(skills) == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "无技能数据", "data": []models.Skill{}})
		return
	}
	exportData, err := json.MarshalIndent(skills, "", "  ")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "导出失败: " + err.Error()})
		return
	}
	filename := fmt.Sprintf("skills-export-%s.json", time.Now().Format("2006-01-02-150405"))
	c.Header("Content-Disposition", "attachment; filename="+filename)
	c.Data(http.StatusOK, "application/json", exportData)
}

// ExportSkillByID 导出单个技能为 JSON
func ExportSkillByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的技能ID"})
		return
	}
	skill, err := data.NewSkillApi().GetByID(uint(id))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 1, "message": "技能不存在"})
		return
	}
	exportData, err := json.MarshalIndent(skill, "", "  ")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "导出失败: " + err.Error()})
		return
	}
	filename := fmt.Sprintf("skill-%s-%s.json", skill.Name, time.Now().Format("20060102-150405"))
	c.Header("Content-Disposition", "attachment; filename="+filename)
	c.Data(http.StatusOK, "application/json", exportData)
}

// GetMCPServerList 获取 MCP 服务器列表
func GetMCPServerList(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "10"))
	query := &models.MCPServerQuery{
		Page:     page,
		PageSize: pageSize,
		Name:     c.Query("name"),
		Status:   c.Query("status"),
	}
	if enable := c.Query("enable"); enable != "" {
		parsed, err := strconv.ParseBool(enable)
		if err == nil {
			query.Enable = &parsed
		}
	}
	result := data.NewMCPServerApi().List(query)
	if result == nil {
		result = &models.MCPServerPageResp{Total: 0, Data: []models.MCPServer{}}
	}
	// 014 批次 T09（AC-7）：非管理员看到的清单不含任何凭据字段
	if !callerIsAdmin(c) {
		redactMCPServers(result.Data)
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetMCPServerByID 根据 ID 获取 MCP 服务器
func GetMCPServerByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的服务器ID"})
		return
	}
	server, err := data.NewMCPServerApi().GetByID(uint(id))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "服务器不存在", "data": nil})
		return
	}
	// 014 批次 T09（AC-7）：非管理员不得读取 headers/command/args/authConfig/url
	if !callerIsAdmin(c) {
		redactMCPServer(server)
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": server})
}

// CreateMCPServer 创建 MCP 服务器
func CreateMCPServer(c *gin.Context) {
	var server models.MCPServer
	if err := c.ShouldBindJSON(&server); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	if err := data.NewMCPServerApi().Create(&server); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "创建服务器失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "创建成功", "data": server})
}

// UpdateMCPServer 更新 MCP 服务器
func UpdateMCPServer(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的服务器ID"})
		return
	}
	var server models.MCPServer
	if err := c.ShouldBindJSON(&server); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	server.ID = uint(id)
	if err := data.NewMCPServerApi().Update(&server); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "更新服务器失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "更新成功"})
}

// DeleteMCPServer 删除 MCP 服务器
func DeleteMCPServer(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的服务器ID"})
		return
	}
	if err := data.NewMCPServerApi().Delete(uint(id)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "删除服务器失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除成功"})
}

// EnableMCPServer 启用或禁用 MCP 服务器
func EnableMCPServer(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的服务器ID"})
		return
	}
	var req struct {
		Enable bool `json:"enable"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	if err := data.NewMCPServerApi().EnableServer(uint(id), req.Enable); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "操作失败: " + err.Error()})
		return
	}
	message := "已禁用"
	if req.Enable {
		message = "已启用"
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": message})
}

// TestMCPServer 测试 MCP 服务器连接
func TestMCPServer(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的服务器ID"})
		return
	}
	result, err := data.NewMCPServerApi().TestConnection(uint(id))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": err.Error(), "data": result})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": result, "data": result})
}

// GetMCPToolsByServerID 获取指定 MCP 服务器工具
func GetMCPToolsByServerID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的服务器ID"})
		return
	}
	tools := data.NewMCPServerApi().GetToolsByServerID(uint(id))
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": tools})
}

// GetAllMCPTools 获取所有 MCP 工具
func GetAllMCPTools(c *gin.Context) {
	tools := data.NewMCPServerApi().GetAllTools()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": tools})
}

// ==================== 自定义选股策略 ====================

// GetCustomStrategies 获取所有自定义策略（简化接口）
func GetCustomStrategies(c *gin.Context) {
	strategies := data.NewCustomStrategyApi().GetAllCustomStrategies()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": strategies})
}

// GetCustomStrategyList 分页获取自定义策略
func GetCustomStrategyList(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	name := c.DefaultQuery("name", "")

	query := &models.CustomStrategyQuery{
		Page:     page,
		PageSize: pageSize,
		Name:     name,
	}

	result, err := data.NewCustomStrategyApi().GetCustomStrategyList(query)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "查询失败: " + err.Error()})
		return
	}

	_ = userID // CustomStrategy 目前为公共数据，不做用户隔离
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// SaveCustomStrategy 创建或更新自定义策略
//
// 024 批次 F3：本表是**共享型数据**（读路径不带任何 user_id 条件，所有用户可见），
// 按 022 铁律「所有用户都能看到的数据就只存一份」，落库归属固定为共享标记。
//
// 原 014 批次 T09 的「服务端注入归属」对本表**不适用** —— 那是按私有型数据设计的；
// 在共享型表上注入用户 ID 会造成「读共享 + 写私有 = 每次保存复制一份」的副本问题
// （L-29），且副本对所有用户可见。请求体里的 userId 一律忽略。
func SaveCustomStrategy(c *gin.Context) {
	var strategy models.CustomStrategy
	if err := c.ShouldBindJSON(&strategy); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	strategy.UserID = data.CustomStrategySharedOwner

	result := data.NewCustomStrategyApi().SaveCustomStrategy(strategy)
	if result == "添加成功" || result == "更新成功" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": result})
	} else {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": result})
	}
}

// DeleteCustomStrategy 删除自定义策略
func DeleteCustomStrategy(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的策略ID"})
		return
	}

	result := data.NewCustomStrategyApi().DeleteCustomStrategy(uint(id))
	if result == "删除成功" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": result})
	} else {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": result})
	}
}

// GetConceptDetail 获取概念板块详情
func GetConceptDetail(c *gin.Context) {
	conceptCode := c.Query("conceptCode")
	if conceptCode == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "conceptCode 参数不能为空"})
		return
	}
	result := data.NewMarketNewsApi().ConceptDetail(conceptCode)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetConceptKLine 获取概念板块K线
func GetConceptKLine(c *gin.Context) {
	plateCode := c.Query("plateCode")
	if plateCode == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "plateCode 参数不能为空"})
		return
	}
	result := data.NewMarketNewsApi().ConceptKLine(plateCode)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetConceptRealHead 获取概念板块实时行情
func GetConceptRealHead(c *gin.Context) {
	plateCode := c.Query("plateCode")
	if plateCode == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "plateCode 参数不能为空"})
		return
	}
	result := data.NewMarketNewsApi().ConceptRealHead(plateCode)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetConceptStocks 获取概念板块成分股
func GetConceptStocks(c *gin.Context) {
	conceptCode := c.Query("conceptCode")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if conceptCode == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "conceptCode 参数不能为空"})
		return
	}
	result := data.NewMarketNewsApi().ConceptStocks(conceptCode, page)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// FindConceptCodeByName 通过名称查找概念代码
func FindConceptCodeByName(c *gin.Context) {
	name := c.Query("name")
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "name 参数不能为空"})
		return
	}
	result := data.NewMarketNewsApi().FindConceptCodeByName(name)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetAllConceptPlates 获取所有概念板块
func GetAllConceptPlates(c *gin.Context) {
	result := data.NewMarketNewsApi().GetAllConceptPlates()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetConceptEventList 获取每日炒作题材事件列表
func GetConceptEventList(c *gin.Context) {
	date := c.DefaultQuery("date", "")
	result := data.NewMarketNewsApi().ConceptEventList(date)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetRzrqRank 获取融资融券排名
func GetRzrqRank(c *gin.Context) {
	rzrqType := c.DefaultQuery("type", "hyList")
	sortKey := c.DefaultQuery("sortKey", "jmr")
	sortType := c.DefaultQuery("sortType", "desc")
	date := c.DefaultQuery("date", "")
	length, _ := strconv.Atoi(c.DefaultQuery("length", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	result := data.NewMarketNewsApi().RzrqRank(rzrqType, sortKey, sortType, date, length, offset)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetFuturesPositionTrend 获取股指期货持仓趋势
func GetFuturesPositionTrend(c *gin.Context) {
	variety := c.DefaultQuery("variety", "IF")
	contract := c.DefaultQuery("contract", "")
	days, _ := strconv.Atoi(c.DefaultQuery("days", "60"))

	result := data.NewFuturesPositionApi().GetFuturesPositionTrend(variety, contract, days)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// ========== 知识库 Handler ==========
// 028 批次：知识库与知识图谱的 Web 端实现已迁移到 knowledge_base_handler.go。
// 原此处 19 个「Web端暂未启用」占位实现已删除（chromem-go v0.7.0 早已在 go.mod 中，
// 「暂未启用」是未接线而非技术阻碍；前端 knowledge-base-manager.vue 有完整消费方）。

// ========== 长期记忆补充 Stub ==========
// 028 批次：知识库部分已真实化（见 knowledge_base_handler.go）。
// 长期记忆（qa_history）本批**只做存储隔离**（向量库按 userID 分片），
// 业务语义（记忆跨会话继承规则）不变，故此处仍返回 stub 形状。

// GetLongTermMemoryAiConfigIdHandler 返回绑定配置 ID（前端读裸数值）。
// 043 T03：向量 embedding 配置是全局设置（非用户私有），沿用 KnowledgeBaseApi 的真实值。
func GetLongTermMemoryAiConfigIdHandler(c *gin.Context) {
	c.JSON(http.StatusOK, agent.NewKnowledgeBaseApi().GetLongTermMemoryAiConfigId())
}

// SetLongTermMemoryAiConfigIdHandler 设置绑定配置 ID。
// 043 T03：embedding 配置是全局的，Web 端仅管理员可改（fail-closed），普通用户拒绝。
func SetLongTermMemoryAiConfigIdHandler(c *gin.Context) {
	userID, exists := middleware.GetUserIDFromContext(c)
	// 043 Phase6 Y3/M3：IsUserAdmin(0)=true 是桌面单用户语义，Web 不可沿用。
	// 必须拒绝「取不到 userID」与「userID=0」两种 fail-open 边界，避免伪造/历史 token 改全局配置。
	if !exists || userID == 0 || !data.IsUserAdmin(userID) {
		c.JSON(http.StatusForbidden, gin.H{"code": -1, "message": "仅管理员可修改全局向量服务配置"})
		return
	}
	var body struct {
		ID int `json:"id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "参数错误"})
		return
	}
	if err := agent.NewKnowledgeBaseApi().SetLongTermMemoryAiConfigId(body.ID); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

// GetLongTermMemoryInfoHandler 长期记忆信息（前端读 ready/docCount/aiConfigId 裸对象）。
// 043 T03：向量库全局就绪；docCount 为全局切片数（元信息，不含问答内容，不泄露隐私）。
func GetLongTermMemoryInfoHandler(c *gin.Context) {
	info := agent.NewKnowledgeBaseApi().GetLongTermMemoryInfo()
	if info == nil {
		c.JSON(http.StatusOK, gin.H{"ready": false, "docCount": 0})
		return
	}
	c.JSON(http.StatusOK, info)
}

// SearchLongTermMemoryHandler 长期记忆检索（前端直接当数组消费）。
// 043 T03：userKey 从 machineID 级改为 WebUserKey(userID)，严格按用户分片；
// 桌面 userID=0 回落原 machineID 口径。只读检索，无需 admin 门控。
func SearchLongTermMemoryHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	var body struct {
		Query string `json:"query"`
		TopK  int    `json:"topK"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Query) == "" {
		c.JSON(http.StatusOK, []interface{}{})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	recalls := agent.SearchRelevant(ctx, body.Query, body.TopK, agent.WebUserKey(userID))
	if recalls == nil {
		recalls = []agent.MemoryRecall{}
	}
	c.JSON(http.StatusOK, recalls)
}

// ChatWithAgentKBQAHandler 知识库问答（043 T07 真实化）。
// 复用 knowledge_base_handler.go 已真实化的检索（kbUserID 隔离），不新建检索逻辑。
func ChatWithAgentKBQAHandler(c *gin.Context) {
	userID := kbUserID(c)
	var body struct {
		Query string `json:"query"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Query) == "" {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "查询不能为空"})
		return
	}
	// 复用已真实化的统一知识检索（按 userID 隔离私有 KB + 共享 KB）。
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	results, err := agent.SearchAllKnowledgeByUserID(ctx, userID, body.Query, 5)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": results})
}

// ========== 用户画像 Handler ==========
// Web端用户画像：agent 自动学习模块未启用，画像文本持久化到 user_settings 表（按用户隔离）

const (
	user_profile_text_key       = "user_profile_text"
	user_profile_enabled_key    = "user_profile_enabled"
	user_profile_updated_at_key = "user_profile_updated_at"
)

func readUserProfileValue(userID uint, key string) (string, error) {
	var s UserSetting
	if err := db.Dao.Where("user_id = ? AND `key` = ?", userID, key).First(&s).Error; err != nil {
		return "", err
	}
	return s.Value, nil
}

func writeUserProfileValue(userID uint, key string, value string) error {
	if _, err := readUserProfileValue(userID, key); err == nil {
		if err := db.Dao.Model(&UserSetting{}).Where("user_id = ? AND `key` = ?", userID, key).Update("value", value).Error; err != nil {
			return err
		}
		return nil
	}
	s := UserSetting{UserID: userID, Type: "profile", Key: key, Value: value}
	if result := db.Dao.Where(UserSetting{UserID: userID, Key: key}).FirstOrCreate(&s); result.Error != nil {
		return result.Error
	}
	return nil
}

// GetUserProfileHandler 获取用户画像文本（Web端持久化存储）
func GetUserProfileHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	v, err := readUserProfileValue(userID, user_profile_text_key)
	if err != nil || v == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": nil})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": v})
}

// SaveUserProfileHandler 保存用户画像文本（Web端持久化存储）
func SaveUserProfileHandler(c *gin.Context) {
	var body struct {
		Profile string `json:"profile"`
	}
	raw, _ := io.ReadAll(c.Request.Body)
	if err := json.Unmarshal(raw, &body); err != nil || strings.TrimSpace(body.Profile) == "" {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "画像内容为空"})
		return
	}
	userID, _ := middleware.GetUserIDFromContext(c)
	now := time.Now().Format("2006-01-02 15:04:05")
	if err := writeUserProfileValue(userID, user_profile_text_key, body.Profile); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "保存失败: " + err.Error()})
		return
	}
	_ = writeUserProfileValue(userID, user_profile_updated_at_key, now)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

func GetUserProfileEnabled(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	v, err := readUserProfileValue(userID, user_profile_enabled_key)
	if err != nil || v == "false" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": true})
}

func SetUserProfileEnabled(c *gin.Context) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	userID, _ := middleware.GetUserIDFromContext(c)
	if err := writeUserProfileValue(userID, user_profile_enabled_key, fmt.Sprintf("%t", req.Enabled)); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "设置失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

func GetUserProfileUpdatedAt(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	v, err := readUserProfileValue(userID, user_profile_updated_at_key)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": ""})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": v})
}

// RelearnUserProfile 重新学习用户画像（Web端：agent 模块未启用，返回当前已存储的画像文本）
func RelearnUserProfile(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	v, err := readUserProfileValue(userID, user_profile_text_key)
	if err != nil || v == "" {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "暂无可重学的画像数据，请先保存用户画像"})
		return
	}
	if err := writeUserProfileValue(userID, user_profile_updated_at_key, time.Now().Format("2006-01-02 15:04:05")); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "更新时间写入失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, v)
}

// ClearUserProfile 清空用户画像（Web端）
func ClearUserProfile(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	if err := db.Dao.Where("user_id = ? AND `key` IN ?", userID, []string{user_profile_text_key, user_profile_updated_at_key}).Delete(&UserSetting{}).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "清空失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

// GetAgentFeedbackStats 反馈统计（Web 端隔离读路径，026 批次 F1）
//
// 026 批次之前这里是**硬编码空统计**，注释称「agent 反馈未落库」—— 但写路径
// SubmitAgentFeedbackHandler 一直正常落库（服务端注入 user_id），因此该注释与事实矛盾：
// 用户提交反馈后，「Agent 对我的了解」页永远显示 0 条，提交是**假成功**。
//
// 现在接 data 层隔离变体 FeedbackStatsForUser：按当前登录用户的 user_id 过滤，
// **不能**直接复用桌面端的全表版 FeedbackStats（app.go:4250 的 Wails 绑定），
// 否则会统计到全体用户的反馈。
func GetAgentFeedbackStats(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	stats, err := agent.NewAgentFeedbackApi().FeedbackStatsForUser(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": stats})
}

// ListAgentFeedbackPaged 反馈列表（Web 端隔离读路径，026 批次 F1）
//
// 同 GetAgentFeedbackStats：接线前是硬编码空列表。
// agent_feedback 的 question / response 是**用户原文**，属私有型数据 → 读路径必须按 user_id 过滤。
func ListAgentFeedbackPaged(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	userID, _ := middleware.GetUserIDFromContext(c)
	data, err := agent.NewAgentFeedbackApi().ListFeedbackForUser(userID, page, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": data})
}

// GetUserManual 获取用户手册（Web端：读取 docs/go-stock使用手册.md，兼容多种工作目录）
func GetUserManual(c *gin.Context) {
	rel := filepath.Join("docs", "go-stock使用手册.md")
	candidates := []string{rel}
	if wd, err := os.Getwd(); err == nil {
		// Web 服务器可能在项目根目录或 frontend/dist 下启动，两种布局都兼容
		candidates = append(candidates, filepath.Join(wd, "..", rel), filepath.Join(wd, "../../docs/go-stock使用手册.md"))
	}
	for _, p := range candidates {
		content, err := os.ReadFile(p)
		if err == nil && len(content) > 0 {
			c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": string(content)})
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"code": 1, "message": "用户手册文件未找到"})
}

// GetDailyDimensionStatsHandler 按维度(股票/行业/概念/异动类型)的每日异动趋势（Web端对齐桌面端 GetDailyDimensionStats）
func GetDailyDimensionStatsHandler(c *gin.Context) {
	dimension := c.Query("dimension")
	name := c.Query("name")
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days <= 0 {
		days = 30
	}
	result, err := data.NewStockChangeHistoryService().GetDailyDimensionStats(dimension, name, days)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []data.DailyDimensionStats{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetTypeStatsByDateHandler 指定日期按异动类型的统计（Web端对齐桌面端 GetTypeStatsByDate）
func GetTypeStatsByDateHandler(c *gin.Context) {
	date := c.Query("date")
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	result, err := data.NewStockChangeHistoryService().GetTypeStatsByDate(date)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": []data.TypeCountStats{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// ============ B-merge 解锁：板块成分股 / 政策新闻 / 龙虎榜游资（对齐桌面端 App 方法） ============

// GetBKConstituentStocks 板块/概念成分股点查（对齐桌面端 GetBKConstituentStocks）
func GetBKConstituentStocks(c *gin.Context) {
	bkCode := c.Query("bkCode")
	if bkCode == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "bkCode is required"})
		return
	}
	stocks := data.NewBKConstituentsApi().GetBKConstituentStocks(bkCode)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": stocks})
}

// GetPolicyNews 获取指定部门发布的最新政策新闻（实时抓取）
func GetPolicyNews(c *gin.Context) {
	department := c.Query("department")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	news := data.NewPolicyNewsApi().GetPolicyNews(department, limit)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": news})
}

// GetStoredPolicyNews 从数据库读取已持久化的政策新闻（分页）
func GetStoredPolicyNews(c *gin.Context) {
	department := c.Query("department")
	keyword := c.Query("keyword")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	news := data.NewPolicyNewsApi().GetStoredPolicyNews(department, keyword, page, pageSize)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": news})
}

// GetAllDeptPolicyNews 聚合全部部门最新政策新闻
func GetAllDeptPolicyNews(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	news := data.NewPolicyNewsApi().GetAllDeptPolicyNews(limit)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": news})
}

// GetGovDepartments 获取部委部门列表
func GetGovDepartments(c *gin.Context) {
	depts := data.NewPolicyNewsApi().GetGovDepartments()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": depts})
}

// GetKeyDepartments 获取重点部门列表（全局共享配置，读开放）
func GetKeyDepartments(c *gin.Context) {
	depts := data.NewPolicyNewsApi().GetKeyDepartments()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": depts})
}

// SaveKeyDepartments 保存重点部门列表（全局共享配置，写需管理员）
func SaveKeyDepartments(c *gin.Context) {
	var req struct {
		Departments []string `json:"departments"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
		return
	}
	msg := data.NewPolicyNewsApi().SaveKeyDepartments(req.Departments)
	if msg != "" {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": msg})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

// GetLhbDailySummary 指定日期龙虎榜汇总（对齐桌面端 GetLhbDailySummary）
func GetLhbDailySummary(c *gin.Context) {
	date := c.Query("date")
	summary := data.NewLhbSeatApi().GetLhbDailySummary(date)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": summary})
}

// GetHotMoneySeats 读取游资席位名录（全局共享配置，读开放）
func GetHotMoneySeats(c *gin.Context) {
	f := data.GetHotMoneySeats()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": f})
}

// SaveHotMoneySeats 保存游资席位名录（全局共享配置，写需管理员）
func SaveHotMoneySeats(c *gin.Context) {
	var f data.HotMoneySeatFile
	if err := c.ShouldBindJSON(&f); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
		return
	}
	if err := data.SaveHotMoneySeats(&f); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

// ResetHotMoneySeats 重置游资席位名录为内置数据（需管理员）
func ResetHotMoneySeats(c *gin.Context) {
	if err := data.ResetHotMoneySeats(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

// RefreshHotMoneySeats 从远程 URL 刷新游资席位名录（需管理员；SSRF 防护）
func RefreshHotMoneySeats(c *gin.Context) {
	var req struct {
		URL string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
		return
	}
	u, err := url.Parse(req.URL)
	if err != nil || u.Host == "" || isSSRFBlockedHost(u.Hostname()) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "URL 不允许或非法"})
		return
	}
	if err := data.RefreshHotMoneySeats(req.URL); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

// ============ B-merge 解锁：复盘/晨报（全局共享 AI 生成内容，读开放；生成/删除需管理员） ============

// GetDailyReviewByDateHandler 按日期查询复盘报告（对齐桌面端 GetDailyReviewByDate）
//
// 014 批次 T13：按当前登录用户过滤（此前读全表，任何用户可看他人复盘）。
func GetDailyReviewByDateHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	date := c.Query("date")
	report := agent.NewDailyReviewApi().GetDailyReviewByDate(userID, date)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": report})
}

// GetDailyReviewListHandler 分页查询历史复盘报告（对齐桌面端 GetDailyReviewList）
func GetDailyReviewListHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "10"))
	result := agent.NewDailyReviewApi().GetDailyReviewList(userID, page, pageSize)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// DeleteDailyReviewHandler 删除复盘报告（需管理员；响应语义对齐桌面端：返回结果字符串）
func DeleteDailyReviewHandler(c *gin.Context) {
	var req struct {
		ID uint `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ID == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除失败：参数错误"})
		return
	}
	userID, _ := middleware.GetUserIDFromContext(c)
	msg := "删除成功"
	if err := agent.NewDailyReviewApi().DeleteDailyReview(userID, req.ID); err != nil {
		msg = fmt.Sprintf("删除失败：%v", err)
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg})
}

// GenerateDailyReviewHandler 手动生成复盘报告（需管理员，后台异步执行；前端轮询按日查询）
func GenerateDailyReviewHandler(c *gin.Context) {
	var req struct {
		Date        string `json:"date"`
		AiConfigId  int    `json:"aiConfigId"`
		SysPromptId int    `json:"sysPromptId"`
		AgentMode   string `json:"agentMode"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Date == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误"})
		return
	}
	userID, _ := middleware.GetUserIDFromContext(c)
	go func() {
		_, err := agent.NewDailyReviewApi().GenerateDailyReview(context.Background(), userID, req.Date,
			agent.FirstAiConfigId(req.AiConfigId, userID), req.SysPromptId, false, req.AgentMode, "manual")
		if err != nil {
			logger.SugaredLogger.Errorf("Web 手动生成复盘报告失败：%v", err)
		}
	}()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "复盘报告生成中，完成后将自动展示"})
}

// GetMorningStrategyByDateHandler 按日期查询盘前策略（对齐桌面端 GetMorningStrategyByDate）
func GetMorningStrategyByDateHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	date := c.Query("date")
	result := agent.NewMorningStrategyApi().GetMorningStrategyByDate(userID, date)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetMorningStrategyListHandler 分页查询历史盘前策略（对齐桌面端 GetMorningStrategyList）
func GetMorningStrategyListHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "10"))
	result := agent.NewMorningStrategyApi().GetMorningStrategyList(userID, page, pageSize)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// DeleteMorningStrategyHandler 删除盘前策略（需管理员；响应语义对齐桌面端）
func DeleteMorningStrategyHandler(c *gin.Context) {
	var req struct {
		ID uint `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ID == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "删除失败：参数错误"})
		return
	}
	userID, _ := middleware.GetUserIDFromContext(c)
	msg := "删除成功"
	if err := agent.NewMorningStrategyApi().DeleteMorningStrategy(userID, req.ID); err != nil {
		msg = fmt.Sprintf("删除失败：%v", err)
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg})
}

// GenerateMorningStrategyHandler 手动生成盘前策略（需管理员，后台异步执行）
func GenerateMorningStrategyHandler(c *gin.Context) {
	var req struct {
		Date        string `json:"date"`
		AiConfigId  int    `json:"aiConfigId"`
		SysPromptId int    `json:"sysPromptId"`
		AgentMode   string `json:"agentMode"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Date == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误"})
		return
	}
	userID, _ := middleware.GetUserIDFromContext(c)
	go func() {
		_, err := agent.NewMorningStrategyApi().GenerateMorningStrategy(context.Background(), userID, req.Date,
			agent.FirstAiConfigId(req.AiConfigId, userID), req.SysPromptId, false, req.AgentMode, "manual")
		if err != nil {
			logger.SugaredLogger.Errorf("Web 手动生成盘前策略失败：%v", err)
		}
	}()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "盘前策略生成中，完成后将自动展示"})
}

// ============ B-merge 解锁：画像学习模型 / agent 反馈 / 提示词回测详情 / MCP OAuth ============

// GetProfileLearnAiConfigIdHandler 画像学习模型 ID（对齐桌面端 GetProfileLearnAiConfigId，全局设置语义）
func GetProfileLearnAiConfigIdHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": agent.NewUserProfileApi().GetProfileLearnAiConfigIdByUserID(userID)})
}

// SetProfileLearnAiConfigIdHandler 设置画像学习模型（0=恢复自动模式；按登录用户隔离，
// 用户设置行不存在时自动创建，全新库不再 500）
func SetProfileLearnAiConfigIdHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	var req struct {
		AiConfigId int `json:"aiConfigId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
		return
	}
	if err := agent.NewUserProfileApi().SetProfileLearnAiConfigIdByUserID(userID, req.AiConfigId); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

// GetAIRecommendStocksTodayStatsHandler 推荐股池统计（对齐桌面 GetAiRecommendStocksTodayStats：
// 截止 date 近 days 天的推荐股池按股票聚合；Web 端按登录用户隔离）
func GetAIRecommendStocksTodayStatsHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	days, _ := strconv.Atoi(c.DefaultQuery("days", "1"))
	if days <= 0 {
		days = 1
	}
	result, err := data.NewAiRecommendStocksService().GetAiRecommendStocksTodayStats(c.Query("date"), days, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// SubmitAgentFeedbackHandler 提交 AI 回答反馈（登录用户皆可，反馈是功能本身）
//
// 014 批次 T12：user_key 改由服务端按登录用户注入。
// 原实现直接采信请求体的 userKey（客户端可任意伪造），且未传时回落到
// CurrentUserKey（machineID + sessionID）——Web 端所有用户跑在同一台服务器上，
// machineID 相同，user_key 会跨用户撞车，叠加「幂等查询缺 user_key 条件」
// 就会互相覆盖反馈。现在 Web 端固定为 u:<userID>，桌面端保持 CurrentUserKey 不变。
func SubmitAgentFeedbackHandler(c *gin.Context) {
	var fb models.AgentFeedback
	if err := c.ShouldBindJSON(&fb); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
		return
	}
	userID, _ := middleware.GetUserIDFromContext(c)
	// 归属信息（user_id / user_key）由服务端按登录用户注入，不采信前端值。
	if err := agent.NewAgentFeedbackApi().SubmitFeedbackByUser(&fb, userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

// GetPromptTemplateBacktestDetailHandler 提示词模板回测详情（对齐桌面端 GetPromptTemplateBacktestDetail）
func GetPromptTemplateBacktestDetailHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	templateId, _ := strconv.Atoi(c.Query("templateId"))
	periodDays, _ := strconv.Atoi(c.DefaultQuery("periodDays", "0"))
	stat, err := agent.NewRecommendBacktestApi(userID).TemplateBacktestDetail(templateId, periodDays)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": stat})
}

// StartMCPOAuthHandler 发起 MCP OAuth 授权（需管理员；Web 端不拉起服务端浏览器，
// 返回 authUrl 由前端 window.open 完成跳转）
func StartMCPOAuthHandler(c *gin.Context) {
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id64 == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误"})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	authURL, err := data.NewMCPServerApi().StartOAuth(ctx, uint(id64))
	if err != nil {
		logger.SugaredLogger.Errorf("Web 启动MCP OAuth授权失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "授权启动失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": gin.H{"authUrl": authURL}})
}

// ============ B-merge 解锁：提示词回测 + 推荐回测（读开放；创建/执行/删除需管理员） ============

// CreatePromptBacktestTaskHandler 创建提示词回测任务（需管理员；任务创建后引擎异步执行）
func CreatePromptBacktestTaskHandler(c *gin.Context) {
	// 014 批次 F17：提示词回测按当前用户隔离。
	userID, _ := middleware.GetUserIDFromContext(c)
	var params agent.PromptBacktestCreateParams
	if err := c.ShouldBindJSON(&params); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
		return
	}
	task, err := agent.NewPromptBacktestApi(userID).CreatePromptBacktestTask(context.Background(), params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": task})
}

// DeletePromptBacktestTaskHandler 删除提示词回测任务（需管理员）
func DeletePromptBacktestTaskHandler(c *gin.Context) {
	// 014 批次 F17：提示词回测按当前用户隔离。
	userID, _ := middleware.GetUserIDFromContext(c)
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id64 == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误"})
		return
	}
	if err := agent.NewPromptBacktestApi(userID).DeletePromptBacktestTask(uint(id64)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success"})
}

// GetPromptBacktestTaskListHandler 提示词回测任务列表
func GetPromptBacktestTaskListHandler(c *gin.Context) {
	// 014 批次 F17：提示词回测按当前用户隔离。
	userID, _ := middleware.GetUserIDFromContext(c)
	tasks, err := agent.NewPromptBacktestApi(userID).GetPromptBacktestTaskList()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": tasks})
}

// GetPromptBacktestTaskDetailHandler 提示词回测任务详情（含模板聚合统计）
func GetPromptBacktestTaskDetailHandler(c *gin.Context) {
	// 014 批次 F17：提示词回测按当前用户隔离。
	userID, _ := middleware.GetUserIDFromContext(c)
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id64 == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误"})
		return
	}
	detail, err := agent.NewPromptBacktestApi(userID).GetPromptBacktestTaskDetail(uint(id64))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": detail})
}

// GetPromptBacktestPicksHandler 提示词回测选股明细（分页）
func GetPromptBacktestPicksHandler(c *gin.Context) {
	// 014 批次 F17：提示词回测按当前用户隔离。
	userID, _ := middleware.GetUserIDFromContext(c)
	taskId, _ := strconv.ParseUint(c.Query("taskId"), 10, 64)
	templateId, _ := strconv.Atoi(c.DefaultQuery("templateId", "0"))
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	picks, err := agent.NewPromptBacktestApi(userID).GetPromptBacktestPicks(uint(taskId), templateId, page, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": picks})
}

// RunRecommendBacktestHandler 执行 AI 推荐效果回测（需管理员；异步执行——回放耗时可能超过 HTTP 超时，
// 完成后自动入库，前端刷新即可见；引擎内置并发锁防重复）
func RunRecommendBacktestHandler(c *gin.Context) {
	// 014 批次 F16：回测按当前用户隔离（候选源、写入、读取一致）。
	userID, _ := middleware.GetUserIDFromContext(c)
	var req struct {
		PeriodDays int `json:"periodDays"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
		return
	}
	go func() {
		if _, err := agent.NewRecommendBacktestApi(userID).RunBacktest(req.PeriodDays); err != nil {
			logger.SugaredLogger.Errorf("Web 执行推荐回测失败：%v", err)
		}
	}()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "回测已在后台启动，完成后自动入库，稍后刷新即可查看"})
}

// ListRecommendBacktestHandler 分页查询回测结果
func ListRecommendBacktestHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	periodDays, _ := strconv.Atoi(c.DefaultQuery("periodDays", "0"))
	result, err := agent.NewRecommendBacktestApi(userID).ListBacktest(page, pageSize, periodDays)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// ListRecommendBacktestByPromptHandler 按提示词文本过滤分页查询回测结果
func ListRecommendBacktestByPromptHandler(c *gin.Context) {
	// 014 批次 F16：回测结果按当前用户隔离。
	userID, _ := middleware.GetUserIDFromContext(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	periodDays, _ := strconv.Atoi(c.DefaultQuery("periodDays", "0"))
	result, err := agent.NewRecommendBacktestApi(userID).ListBacktestByPrompt(page, pageSize, c.Query("prompt"), c.Query("promptType"), periodDays)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// ListRecommendBacktestByTemplateHandler 按模板 ID 过滤分页查询回测结果
func ListRecommendBacktestByTemplateHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	templateId, _ := strconv.Atoi(c.DefaultQuery("templateId", "0"))
	periodDays, _ := strconv.Atoi(c.DefaultQuery("periodDays", "0"))
	result, err := agent.NewRecommendBacktestApi(userID).ListBacktestByTemplate(page, pageSize, templateId, periodDays)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// ListRecommendBacktestBySkillHandler 按技能 ID 过滤分页查询回测结果
func ListRecommendBacktestBySkillHandler(c *gin.Context) {
	// 014 批次 F16：回测结果按当前用户隔离。
	userID, _ := middleware.GetUserIDFromContext(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	periodDays, _ := strconv.Atoi(c.DefaultQuery("periodDays", "0"))
	result, err := agent.NewRecommendBacktestApi(userID).ListBacktestBySkill(page, pageSize, c.Query("skillId"), periodDays)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": result})
}

// GetRecommendBacktestStatsHandler 回测聚合统计
func GetRecommendBacktestStatsHandler(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	periodDays, _ := strconv.Atoi(c.DefaultQuery("periodDays", "0"))
	stats, err := agent.NewRecommendBacktestApi(userID).BacktestStats(periodDays)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": stats})
}
