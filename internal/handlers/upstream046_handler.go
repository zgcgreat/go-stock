package handlers

// upstream046_handler.go — 046 上游同步：Web 端补齐桌面端新增能力的 REST 入口。
// 覆盖：订单流盘后日报、美股榜单、技能文件编辑、通知测试、OKX 公共行情 WS 订阅。
// 桌面端对应 app_orderflow_service.go / app_market_service.go / app_agent_service_skill.go /
// app_notify_service.go / app_okx.go；Web 端复用同一数据层与 agent 实现，不重复业务逻辑。

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"go-stock/backend/agent"
	"go-stock/backend/data/futures"
	klineapi "go-stock/backend/data/kline"
	"go-stock/backend/data/notify"
	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/backend/models"
)

var orderFlowDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func parseBoardsQuery(c *gin.Context) []string {
	raw := strings.TrimSpace(c.Query("boards"))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// GenerateOrderFlowReportHandler GET /orderflow/daily/report?date=YYYY-MM-DD&boards=a,b
func GenerateOrderFlowReportHandler(c *gin.Context) {
	date := strings.TrimSpace(c.Query("date"))
	if !orderFlowDateRe.MatchString(date) {
		wiringOK(c, nil)
		return
	}
	wiringOK(c, agent.BuildOrderFlowDailyReportForDate(date, parseBoardsQuery(c)))
}

// GetOrderFlowDailyDataHandler GET /orderflow/daily/data?date=YYYY-MM-DD
func GetOrderFlowDailyDataHandler(c *gin.Context) {
	date := strings.TrimSpace(c.Query("date"))
	if !orderFlowDateRe.MatchString(date) {
		wiringOK(c, []models.OrderFlowMarketDaily{})
		return
	}
	rows, err := db.LoadOrderFlowMarketDaily(date)
	if err != nil {
		logger.SugaredLogger.Warnf("GetOrderFlowDailyData(%s) 查询失败: %v", date, err)
		wiringOK(c, []models.OrderFlowMarketDaily{})
		return
	}
	wiringOK(c, rows)
}

// ListOrderFlowDailyDatesWithStatusHandler GET /orderflow/daily/dates
func ListOrderFlowDailyDatesWithStatusHandler(c *gin.Context) {
	set := make(map[string]*models.OrderFlowDateInfo)
	if infos, err := db.ListOrderFlowDataDatesWithStatus(); err == nil {
		for _, it := range infos {
			v := it
			set[v.Date] = &v
		}
	} else {
		logger.SugaredLogger.Debugf("ListOrderFlowDailyDatesWithStatus: duckdb 查询失败（nocgo 或未初始化）: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(db.OrderFlowDataDir(), "reports")); err == nil {
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasPrefix(name, "orderflow-") || !strings.HasSuffix(name, ".md") {
				continue
			}
			d := strings.TrimSuffix(strings.TrimPrefix(name, "orderflow-"), ".md")
			if orderFlowDateRe.MatchString(d) {
				if _, ok := set[d]; !ok {
					set[d] = &models.OrderFlowDateInfo{Date: d, Complete: false}
				}
			}
		}
	}
	out := make([]models.OrderFlowDateInfo, 0, len(set))
	for _, v := range set {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	wiringOK(c, out)
}

// GetOrderFlowDailyJobStatusHandler GET /orderflow/daily/job-status
func GetOrderFlowDailyJobStatusHandler(c *gin.Context) {
	wiringOK(c, agent.GetOrderFlowDailyJobStatus())
}

// RunOrderFlowDailyJobForDateHandler POST /orderflow/daily/run {date, boards}
func RunOrderFlowDailyJobForDateHandler(c *gin.Context) {
	var req struct {
		Date   string   `json:"date"`
		Boards []string `json:"boards"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		wiringBad(c, "参数错误: "+err.Error())
		return
	}
	date := strings.TrimSpace(req.Date)
	if !orderFlowDateRe.MatchString(date) {
		wiringBad(c, "日期格式非法（期望 YYYY-MM-DD）")
		return
	}
	wiringOK(c, agent.StartOrderFlowDailyJob(date, req.Boards))
}

// GetUSStockRankingHandler GET /market/us-stock-ranking?kind=gainer&limit=50
func GetUSStockRankingHandler(c *gin.Context) {
	kind := c.DefaultQuery("kind", "gainer")
	limit := atoiDefault(c.Query("limit"), 50)
	items, err := klineapi.NewYahooFinanceAPI().USMarketRanking(kind, limit)
	if err != nil {
		logger.SugaredLogger.Warnf("GetUSStockRanking %s: %v", kind, err)
		wiringOK(c, []klineapi.YahooRankItem{})
		return
	}
	wiringOK(c, items)
}

// ===== 技能文件编辑（对齐桌面 ListSkillFiles/ReadSkillFile/WriteSkillFile/DeleteSkillFile） =====

type skillFileInfo struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"`
}

func safeSkillFilePath(dirName, filePath string) (string, bool) {
	filePath = strings.ReplaceAll(filePath, "..", "")
	filePath = strings.ReplaceAll(filePath, "\\", "/")
	filePath = strings.TrimPrefix(filePath, "/")
	if strings.TrimSpace(filePath) == "" {
		return "", false
	}
	skillBase := filepath.Join(skillsDir(), dirName)
	fullPath := filepath.Clean(filepath.Join(skillBase, filePath))
	if fullPath == skillBase || !strings.HasPrefix(fullPath, skillBase+string(filepath.Separator)) {
		return "", false
	}
	return fullPath, true
}

// ListSkillFilesHandler GET /skills/filesystem/:dirName/files
func ListSkillFilesHandler(c *gin.Context) {
	dirName := sanitizeSkillDirName(c.Param("dirName"))
	if dirName == "" {
		wiringOK(c, []skillFileInfo{})
		return
	}
	skillPath := filepath.Join(skillsDir(), dirName)
	if _, err := os.Stat(skillPath); err != nil {
		wiringOK(c, []skillFileInfo{})
		return
	}
	result := make([]skillFileInfo, 0)
	_ = filepath.Walk(skillPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		relPath, _ := filepath.Rel(skillPath, path)
		relPath = filepath.ToSlash(relPath)
		if relPath == "." {
			return nil
		}
		result = append(result, skillFileInfo{
			Name:    info.Name(),
			Path:    relPath,
			IsDir:   info.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime().Format("2006-01-02 15:04:05"),
		})
		return nil
	})
	wiringOK(c, result)
}

// ReadSkillFileHandler GET /skills/filesystem/:dirName/file?path=SKILL.md
func ReadSkillFileHandler(c *gin.Context) {
	dirName := sanitizeSkillDirName(c.Param("dirName"))
	if dirName == "" {
		wiringOK(c, "")
		return
	}
	fullPath, ok := safeSkillFilePath(dirName, c.Query("path"))
	if !ok {
		wiringBad(c, "非法文件路径")
		return
	}
	content, err := os.ReadFile(fullPath)
	if err != nil {
		wiringBad(c, "读取失败: "+err.Error())
		return
	}
	wiringOK(c, string(content))
}

// WriteSkillFileHandler PUT /skills/filesystem/:dirName/file {path, content}
func WriteSkillFileHandler(c *gin.Context) {
	dirName := sanitizeSkillDirName(c.Param("dirName"))
	if dirName == "" {
		wiringBad(c, "无效的技能目录名")
		return
	}
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		wiringBad(c, "参数错误: "+err.Error())
		return
	}
	fullPath, ok := safeSkillFilePath(dirName, req.Path)
	if !ok {
		wiringBad(c, "非法文件路径")
		return
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		wiringBad(c, "创建目录失败: "+err.Error())
		return
	}
	if err := os.WriteFile(fullPath, []byte(req.Content), 0o644); err != nil {
		wiringBad(c, "写入失败: "+err.Error())
		return
	}
	wiringOK(c, "保存成功")
}

// DeleteSkillFileHandler DELETE /skills/filesystem/:dirName/file?path=...
func DeleteSkillFileHandler(c *gin.Context) {
	dirName := sanitizeSkillDirName(c.Param("dirName"))
	if dirName == "" {
		wiringBad(c, "无效的技能目录名")
		return
	}
	fullPath, ok := safeSkillFilePath(dirName, c.Query("path"))
	if !ok {
		wiringBad(c, "非法文件路径")
		return
	}
	if err := os.RemoveAll(fullPath); err != nil {
		wiringBad(c, "删除失败: "+err.Error())
		return
	}
	wiringOK(c, "删除成功")
}

// ===== 通知测试（使用设置页当前填写的机器人地址，不读取数据库配置） =====

// TestDingDingNoticeHandler POST /dingding/test {message, dingRobot}
func TestDingDingNoticeHandler(c *gin.Context) {
	var req struct {
		Message   string `json:"message"`
		DingRobot string `json:"dingRobot"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		wiringBad(c, "参数错误: "+err.Error())
		return
	}
	wiringOK(c, notify.NewDingDingAPI().SendDingDingMessageByRobot(req.Message, req.DingRobot))
}

// TestFeishuNoticeHandler POST /feishu/test {message, feishuRobot, feishuSecret}
func TestFeishuNoticeHandler(c *gin.Context) {
	var req struct {
		Message      string `json:"message"`
		FeishuRobot  string `json:"feishuRobot"`
		FeishuSecret string `json:"feishuSecret"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		wiringBad(c, "参数错误: "+err.Error())
		return
	}
	wiringOK(c, notify.NewFeishuAPI().SendFeishuMessageByRobot(req.Message, req.FeishuRobot, req.FeishuSecret))
}

// ===== OKX 公共行情 WS 订阅（事件经 data.EmitEvent → SSE okxMarketPush 下发） =====

// SubscribeOKXMarketHandler POST /okx/ws/subscribe {channel, instId}
func SubscribeOKXMarketHandler(c *gin.Context) {
	var req struct {
		Channel string `json:"channel"`
		InstId  string `json:"instId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		wiringBad(c, "参数错误: "+err.Error())
		return
	}
	futures.SubscribeOKXMarket(req.Channel, req.InstId)
	wiringOK(c, true)
}

// UnsubscribeOKXMarketHandler POST /okx/ws/unsubscribe {channel, instId}
func UnsubscribeOKXMarketHandler(c *gin.Context) {
	var req struct {
		Channel string `json:"channel"`
		InstId  string `json:"instId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		wiringBad(c, "参数错误: "+err.Error())
		return
	}
	futures.UnsubscribeOKXMarket(req.Channel, req.InstId)
	wiringOK(c, true)
}

