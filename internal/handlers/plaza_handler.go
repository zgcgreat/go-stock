package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-resty/resty/v2"

	"go-stock/backend/agent"
	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/backend/models"
	"go-stock/backend/security"
	"go-stock/internal/middleware"
)

// GetPlazaPrompts 获取提示词广场本地缓存列表
func GetPlazaPrompts(c *gin.Context) {
	query := &models.PlazaPromptQuery{
		Page:     parseIntWithDefault(c.Query("page"), 1),
		PageSize: parseIntWithDefault(c.Query("pageSize"), 12),
		Category: c.Query("category"),
		Keyword:  c.Query("keyword"),
		Sort:     c.Query("sort"),
		VipOnly:  c.Query("vipOnly"),
	}

	if query.Sort == "" {
		query.Sort = "latest"
	}

	list, total, err := data.GetPlazaPrompts(query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "获取提示词列表失败: " + err.Error(),
		})
		return
	}

	pageSize := query.PageSize
	totalPages := int(total) / pageSize
	if int(total)%pageSize > 0 {
		totalPages++
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"list":       list,
			"total":      total,
			"page":       query.Page,
			"pageSize":   pageSize,
			"totalPages": totalPages,
		},
	})
}

// GetPlazaPromptDetail 获取提示词广场详情
func GetPlazaPromptDetail(c *gin.Context) {
	extIDStr := c.Param("extId")
	extID, err := strconv.ParseUint(extIDStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "无效的ID",
		})
		return
	}

	prompt, err := data.GetPlazaPromptByExtID(uint(extID))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"code":    1,
			"message": "提示词不存在",
		})
		return
	}

	// 服务端 VIP 校验：VIP 专属内容对非 VIP 用户不返回正文（前端遮罩仅作 UX，不能作为安全边界）
	if (prompt.VipOnly || prompt.NeedVip) && !isCurrentUserVip(c) {
		prompt.Content = "" // 拦截：不向非 VIP 泄露正文
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    prompt,
	})
}

// isCurrentUserVip 根据当前登录用户本地 VIP 等级与有效期判断是否为有效 VIP。
// Web 端以本地用户 VIP 信息为准（与前端 isLocalVip 逻辑一致）。
func isCurrentUserVip(c *gin.Context) bool {
	userID, exists := middleware.GetUserIDFromContext(c)
	if !exists || userID == 0 {
		return false
	}
	var user models.User
	if err := db.Dao.Where("id = ?", userID).First(&user).Error; err != nil {
		return false
	}
	// 管理员视同 VIP（与前端 isLocalVip 保持一致）
	if user.Role == "admin" || user.Role == "super_admin" {
		return true
	}
	if user.VipLevel <= 0 {
		return false
	}
	if user.VipEndAt != nil && !user.VipEndAt.IsZero() && user.VipEndAt.Before(time.Now()) {
		return false
	}
	return true
}

// GetPlazaCategories 获取提示词分类列表
func GetPlazaCategories(c *gin.Context) {
	categories := data.GetPlazaCategories()
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    categories,
	})
}

// GetPlazaQuestions 获取问答广场本地缓存列表
func GetPlazaQuestions(c *gin.Context) {
	query := &models.PlazaQuestionQuery{
		Page:     parseIntWithDefault(c.Query("page"), 1),
		PageSize: parseIntWithDefault(c.Query("pageSize"), 15),
		Keyword:  c.Query("keyword"),
		Resolved: c.Query("resolved"),
	}

	list, total, err := data.GetPlazaQuestions(query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "获取问答列表失败: " + err.Error(),
		})
		return
	}

	pageSize := query.PageSize
	totalPages := int(total) / pageSize
	if int(total)%pageSize > 0 {
		totalPages++
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"list":       list,
			"total":      total,
			"page":       query.Page,
			"pageSize":   pageSize,
			"totalPages": totalPages,
		},
	})
}

// GetPlazaQuestionDetail 获取问答广场详情
func GetPlazaQuestionDetail(c *gin.Context) {
	extIDStr := c.Param("extId")
	extID, err := strconv.ParseUint(extIDStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "无效的ID",
		})
		return
	}

	question, err := data.GetPlazaQuestionByExtID(uint(extID))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"code":    1,
			"message": "问题不存在",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    question,
	})
}

// SyncPlazaData 手动触发提示词广场数据同步
// 凭据通过 JSON body 传递，避免落入 URL/访问日志。
func SyncPlazaData(c *gin.Context) {
	var req struct {
		ApiBase  string `json:"apiBase"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	c.ShouldBindJSON(&req)
	// 向后兼容：body 解析失败时回退 query（不推荐，凭据会进入访问日志）
	if req.ApiBase == "" {
		req.ApiBase = c.Query("apiBase")
	}
	if req.Username == "" {
		req.Username = c.Query("username")
	}
	if req.Password == "" {
		req.Password = c.Query("password")
	}

	if req.Username == "" || req.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "username 和 password 参数不能为空",
		})
		return
	}

	// SSRF 防护：apiBase 由客户端传入，需校验目标不是内网/保留地址
	if req.ApiBase != "" {
		parsedBase, err := url.Parse(req.ApiBase)
		if err != nil || (parsedBase.Scheme != "http" && parsedBase.Scheme != "https") {
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    1,
				"message": "apiBase 必须是 http 或 https 协议",
			})
			return
		}
		// 014 批次 F26（EDGE-13）：三态判定，区分「解析到内网」与「域名解析不了」。
		if msg := ssrfRejectMessage(parsedBase.Hostname()); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    1,
				"message": msg,
			})
			return
		}
	}

	sync := data.NewPlazaSyncService(req.ApiBase)

	// 登录
	if err := sync.Login(req.Username, req.Password); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "登录提示词广场失败: " + err.Error(),
		})
		return
	}

	// 同步提示词
	promptCount, err := sync.SyncPrompts()
	promptMsg := ""
	if err != nil {
		promptMsg = "提示词同步失败: " + err.Error()
	} else {
		promptMsg = "提示词同步成功，共 " + strconv.Itoa(promptCount) + " 条"
	}

	// 同步问答
	questionCount, err := sync.SyncQuestions()
	questionMsg := ""
	if err != nil {
		questionMsg = "问答同步失败: " + err.Error()
	} else {
		questionMsg = "问答同步成功，共 " + strconv.Itoa(questionCount) + " 条"
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"promptCount":   promptCount,
			"questionCount": questionCount,
			"promptMsg":     promptMsg,
			"questionMsg":   questionMsg,
		},
	})
}

// CreatePlazaSyncCronTask 快捷创建提示词广场同步定时任务
func CreatePlazaSyncCronTask(c *gin.Context) {
	var req struct {
		CronExpr string `json:"cronExpr"` // 定时表达式，默认每天凌晨2点
		Username string `json:"username"`
		Password string `json:"password"`
	}
	c.ShouldBindJSON(&req)

	if req.Username == "" || req.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "username 和 password 不能为空",
		})
		return
	}

	if req.CronExpr == "" {
		req.CronExpr = "0 0 2 * * *" // 默认每天凌晨2点执行
	}

	// 凭据加密后落库，避免明文密码写入 cron_tasks.params
	encPassword, err := security.EncryptString(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "凭据加密失败: " + err.Error(),
		})
		return
	}

	// 检查是否已存在
	cronApi := agent.NewCronTaskApi()
	if cronApi.ExistsByTaskType("prompt_plaza_sync") {
		c.JSON(http.StatusConflict, gin.H{
			"code":    1,
			"message": "提示词广场同步任务已存在",
		})
		return
	}

	// 归属当前用户，避免创建 user_id=0 的全局任务被他人看到/抢占
	userID, _ := middleware.GetUserIDFromContext(c)

	task := &models.CronTask{
		Name:        "提示词广场数据同步",
		CronExpr:    req.CronExpr,
		TaskType:    "prompt_plaza_sync",
		Target:      "plaza",
		UserID:      userID,
		Params:      fmt.Sprintf(`{"username":"%s","password":"%s"}`, req.Username, encPassword),
		Enable:      true,
		Status:      "active",
		Description: "定时同步提示词广场和问答广场数据到本地数据库",
	}

	if err := cronApi.Create(task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "创建同步任务失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "创建成功",
		"data":    task,
	})
}

// GetPlazaSyncStatus 获取提示词广场同步状态
func GetPlazaSyncStatus(c *gin.Context) {
	lastSyncTime := data.GetLastPlazaSyncTime()

	var promptCount int64
	db.Dao.Model(&models.PlazaPrompt{}).Count(&promptCount)

	var questionCount int64
	db.Dao.Model(&models.PlazaQuestion{}).Count(&questionCount)

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"lastSyncTime":  lastSyncTime,
			"promptCount":   promptCount,
			"questionCount": questionCount,
		},
	})
}

// sanitizePlazaProxyPath 归一化并校验广场代理的相对路径（014 批次 T18，014 批次 F24 强化）。
//
// 规则：
//   - 空串 → "/"（根路径）；
//   - 反斜杠先统一成正斜杠，避免 Windows 风格变体绕过；
//   - **循环解码直到稳定**（上限 5 轮），每轮都做段校验 —— 单轮解码挡不住双重编码；
//   - 任何一段以 ".." 开头一律拒绝（不只是段等于 ".."），
//     因为 `..;`（Tomcat/Spring 语义）、`..%00`（NUL 截断）等变体在上游会被当作 `..` 处理；
//   - 拒绝含 NUL（\x00）、分号（;）的段 —— 前者会在部分 C 库被截断，后者是路径参数分隔符；
//   - 归一化结果必须以 "/" 开头，且不含 ".." 前缀残留。
//
// 014 批次 F24（EDGE-08）：原实现只解码一轮、只拒绝「段等于 ..」，实测 12 种变体被放行，
// 其中 6 种归一化结果仍含 `..` 前缀（`/..%252f`、`/..;`、`/..%00`、`/..／` 等）。
// 当时靠第二道防线 `pathWithinBase` 才没穿出去 —— 但那只保证「发出去的字符串」安全，
// **不保证「上游解码后的路径」安全**：若上游广场服务（或其前置 Nginx/CDN）会做二次 URL 解码，
// `/api/..%252f` 在上游看到的就是 `/api/../`，可跳出 base 前缀。
// 本次把校验做在解码收敛之后，让发出去的路径本身就不含穿越语义。
func sanitizePlazaProxyPath(raw string) (string, bool) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "/", true
	}
	p = strings.ReplaceAll(p, "\\", "/")

	// 1) 在**解码副本**上做多轮收敛校验。
	//
	// 输出仍保留原始编码态（不改变发给上游的字节），但校验看到的是「上游最终会看到的语义」。
	//
	// 每轮都对**当前**副本做段校验，而不是等解码结束后才校验 ——
	// 否则 `..%252f` 第一轮解码成 `..%2f`（不含 `..` 段）会被放过。
	decoded := p
	for i := 0; i < 5; i++ {
		if !plazaProxyPathSegmentsSafe(decoded, false) {
			return "", false
		}
		next, err := url.PathUnescape(decoded)
		if err != nil || next == decoded {
			// 解码失败（非法转义）或已收敛 → 以当前形态为准
			break
		}
		decoded = next
	}
	// 收敛后再做一次严格段校验（含 '%' 残留检查）：
	// 此时若仍有 '%'，说明存在无法解码的转义序列，其语义无法判定 → 拒绝。
	if !plazaProxyPathSegmentsSafe(decoded, true) {
		return "", false
	}

	// 2) 归一化（保留原始编码态，避免改变发给上游的字节）。
	cleaned := path.Clean("/" + strings.TrimPrefix(p, "/"))
	if !strings.HasPrefix(cleaned, "/") {
		return "", false
	}
	// 3) 归一化结果本身也不允许残留穿越语义（path.Clean 不会处理 "..;" 这类）。
	if !plazaProxyPathSegmentsSafe(cleaned, false) {
		return "", false
	}
	return cleaned, true
}

// plazaProxyPathSegmentsSafe 判断路径的每一段是否安全。
//
// 拒绝条件：
//   - 段以 ".." 开头（含 ".." / "..;" / "..%00" / "..%2f" 等全部变体）；
//   - 段含 NUL（\x00）—— 部分上游会截断字符串，使 "..%00" 变成 ".."；
//   - 段含分号（;）—— Tomcat/Spring 把它当路径参数分隔符，"..;" 会被还原成 ".."；
//   - strict 为 true 时，段含残留的 '%' 也拒绝 —— 说明解码未收敛（非法转义残留），
//     无法判定其真实语义。
//
// 注意：解码**之前**不能检查 '%'（合法的 %20 等必然含 %），只在收敛后检查。
func plazaProxyPathSegmentsSafe(p string, strict bool) bool {
	for _, seg := range strings.Split(strings.ReplaceAll(p, "\\", "/"), "/") {
		if seg == "" {
			continue
		}
		if strings.HasPrefix(seg, "..") {
			return false
		}
		if strings.ContainsAny(seg, "\x00;") {
			return false
		}
		if strict && strings.Contains(seg, "%") {
			return false
		}
	}
	return true
}

// pathWithinBase 判断目标路径是否仍在 base 路径前缀之内。
// base 路径为空或为根（形如 https://host）时不限制。
func pathWithinBase(target, basePath string) bool {
	basePath = path.Clean("/" + strings.TrimPrefix(basePath, "/"))
	if basePath == "/" {
		return true
	}
	return target == basePath || strings.HasPrefix(target, basePath+"/")
}

// PlazaProxy 服务端代理提示词/技能广场的外部 API 请求。
// Web 模式下浏览器直连外部 HTTP 会被混合内容拦截且存在 CORS 问题，
// 这里由服务端转发，请求始终同源。目标地址需通过内网/保留地址校验（SSRF 防护）。
func PlazaProxy(c *gin.Context) {
	var req struct {
		Method  string         `json:"method"`
		ApiBase string         `json:"apiBase"`
		Path    string         `json:"path"`
		Query   map[string]any `json:"query"`
		Body    string         `json:"body"`
		Token   string         `json:"token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}

	method := strings.ToUpper(req.Method)
	if method != "GET" && method != "POST" && method != "PUT" && method != "DELETE" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "不支持的请求方法"})
		return
	}

	// 014 批次 T18：路径穿越防护（**刻意排在 apiBase 解析与 SSRF 主机校验之前**）
	//
	// req.Path 由前端传入，若直接拼接就可能用 `..` 跳出 base 的路径前缀，
	// 代理到广场服务的未授权端点（如 /admin/*）。这里做三件事：
	//   1. 归一化前先拒绝任何含 `..` 段的路径（不做"清理后再放行"，
	//      避免 `....//` 之类的编码变体绕过）；
	//   2. path.Clean 归一化，保证最终路径以 `/` 开头且不含 `.` / `..` 段；
	//   3. 拼接后再解析一次完整 URL，确认主机未被拼接结果改写，
	//      且最终路径仍落在 base 的路径前缀之内（第 3 步在下方，需要 base）。
	//
	// 为什么前移：路径穿越是**纯输入校验**，与目标主机无关。若排在 SSRF 主机
	// 检查之后，当 apiBase 主机 DNS 不可达时（IsSSRFBlockedHost 把解析失败
	// 按可疑处理返回 true），请求会先命中"不允许访问内网地址"，真正的路径
	// 穿越请求被一个语义无关的拒绝码吞掉，既掩盖了问题，也让"路径穿越已被
	// 拒绝"这件事无法被独立验证。前移后，任何 `..` 路径都稳定以 400 +
	// 明确的 path 理由被拒绝。
	cleanPath, ok := sanitizePlazaProxyPath(req.Path)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "path 不合法：不允许包含 .. 路径穿越片段"})
		return
	}

	base := strings.TrimSpace(req.ApiBase)
	if base == "" {
		// 空串 = 使用后端配置的广场地址（默认反代优先 + fallbacks 兜底）：
		// skillPlaza/promptPlaza 的 apiBase 由 GetConfig 下发，用户未配置时不应 400
		if bases := data.PromptPlazaApiBases(""); len(bases) > 0 {
			base = bases[0]
		}
	}
	if base == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "apiBase 不能为空"})
		return
	}
	parsedBase, err := url.Parse(base)
	if err != nil || (parsedBase.Scheme != "http" && parsedBase.Scheme != "https") {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "apiBase 必须是 http 或 https 协议"})
		return
	}
	// SSRF 防护：禁止代理到内网/保留地址
	// 014 批次 F26（EDGE-13）：三态判定，区分「解析到内网」与「域名解析不了」。
	if msg := ssrfRejectMessage(parsedBase.Hostname()); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": msg})
		return
	}

	// 014 批次 T18：路径穿越防护已完成（第 1/2 步在方法校验之后立刻执行），
	// 此处继续第 3 步：拼接结果复核 + base 路径前缀约束。

	target := base
	if !strings.HasPrefix(cleanPath, "/") {
		target += "/"
	}
	target += cleanPath

	// 拼接结果复核：主机必须与 base 一致，路径必须仍在 base 前缀内
	targetURL, err := url.Parse(target)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "目标地址不合法"})
		return
	}
	if targetURL.Hostname() != parsedBase.Hostname() {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "不允许访问外部主机"})
		return
	}
	if msg := ssrfRejectMessage(targetURL.Hostname()); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": msg})
		return
	}
	if !pathWithinBase(targetURL.Path, parsedBase.Path) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "path 超出允许的广场根路径"})
		return
	}

	// 广场线路实测存在「空闲后首个连接长时间停顿，紧接着毫秒级成功」的抖动，且停顿点漂移：
	// 2026-10-31 实测先是 TCP dial 8s 超时，随后又是 TLS handshake timeout——
	// 对「HTTP 请求必然未发出」的阶段失败（dial / TLS 握手）所有方法都自动重试；
	// 已发出但未收到响应的仅幂等方法（GET/DELETE）重试，避免评论类 POST 被重复提交；
	// 已收到响应的（含 4xx/5xx）原样透传不重试。
	client := resty.New()
	client.SetTimeout(12 * time.Second) // 单次尝试上限；线路抖动时靠重试恢复，总时长不拖过 ~30s
	// resty v2 无 SetTLSHandshakeTimeout：克隆默认 transport 单独调握手超时（默认 10s）
	if tr, ok := http.DefaultTransport.(*http.Transport); ok {
		cp := tr.Clone()
		cp.TLSHandshakeTimeout = 8 * time.Second
		client.SetTransport(cp)
	}
	client.SetRetryCount(2)
	client.SetRetryWaitTime(300 * time.Millisecond)
	client.SetRetryMaxWaitTime(1 * time.Second)
	client.AddRetryCondition(func(r *resty.Response, err error) bool {
		if err == nil {
			return false
		}
		// 已收到 HTTP 响应：透传，不重试
		if r.RawResponse != nil && r.StatusCode() != 0 {
			return false
		}
		errMsg := err.Error()
		// TLS 握手阶段失败：HTTP 请求未发出，所有方法安全
		if strings.Contains(errMsg, "TLS handshake") || strings.Contains(errMsg, "handshake timeout") {
			return true
		}
		// TCP dial 阶段失败：连接从未建立，所有方法安全
		var opErr *net.OpError
		if errors.As(err, &opErr) && opErr.Op == "dial" {
			return true
		}
		// 已发出但未响应（读超时/连接重置等）：仅幂等方法重试
		return method == "GET" || method == "DELETE"
	})
	client.SetRedirectPolicy(resty.NoRedirectPolicy()) // 禁止跟随 302，防止绕过 SSRF 校验
	// 014 批次 F15：拨号时解析 + 校验 + 固定 IP，消除「校验与建连两次解析」的
	// DNS rebinding 窗口（EDGE-04）。
	client.SetTransport(security.NewPinnedSSRFTransport())

	// Token 由服务端会话注入（011 批次）：前端不再持有/传递凭据与 Token（req.Token 字段保留但作废）
	user, ok := plazaUserFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"code": 1, "message": "未登录"})
		return
	}
	session, err := plazaSessionGet(user)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "广场会话建立失败: " + err.Error()})
		return
	}
	request := client.R().SetHeader("Content-Type", "application/json")
	// 014 批次 F15（EDGE-03）：服务端广场会话 Token **只转发给可信广场主机**。
	// req.ApiBase 完全由请求体控制，此前无条件转发 Authorization，
	// 等于把服务端凭据送到用户指定的任意主机。
	trusted := plazaTrustedProxyHosts(user.ID)
	if trusted[strings.ToLower(parsedBase.Hostname())] {
		request.SetHeader("Authorization", "Bearer "+session.Token)
	} else {
		logger.SugaredLogger.Warnf("广场代理目标主机 %s 不在可信列表，已剥离会话 Token", parsedBase.Hostname())
	}
	for k, v := range req.Query {
		// 值宽容任意 JSON 标量（前端会传 page:1 等数字），统一转字符串
		request.SetQueryParam(k, fmt.Sprint(v))
	}
	if req.Body != "" {
		request.SetBody(req.Body)
	}

	resp, err := request.Execute(method, target)
	// 外部 401（Token 过期/被顶下线）→ 服务端自愈：作废会话重新登录后重试一次
	//（401 表示外部未处理该请求，重试安全）。判断依据：HTTP 401 或业务码 401。
	if err == nil && (resp.StatusCode() == http.StatusUnauthorized || isExternalCode401(resp.Body())) {
		plazaSessionInvalidate(user.ID)
		if s2, e2 := plazaSessionGet(user); e2 == nil && trusted[strings.ToLower(parsedBase.Hostname())] {
			request.SetHeader("Authorization", "Bearer "+s2.Token)
			resp, err = request.Execute(method, target)
		}
	}
	// 统一 200 信封：外部服务的成败只以业务码表达，绝不透传 HTTP 状态——
	// 透传外部 401 会被前端 axios 拦截器误判为「本站登录失效」，踢出整个 Web 会话（2026-11-01 实测）
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "广场服务请求失败: " + err.Error()})
		return
	}
	var probe map[string]any
	if jsonErr := json.Unmarshal(resp.Body(), &probe); jsonErr != nil || probe == nil {
		// 外部返回非 JSON（反代错误页/HTML 等）：包装成业务错误
		msg := strings.TrimSpace(string(resp.Body()))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": fmt.Sprintf("广场服务返回异常 (HTTP %d): %s", resp.StatusCode(), msg)})
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", resp.Body())
}

// isExternalCode401 判断外部返回体（{code,message,data} 信封）的业务码是否 401。
func isExternalCode401(body []byte) bool {
	var probe struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return false
	}
	return probe.Code == 401
}

// parseIntWithDefault 安全解析整数
func parseIntWithDefault(s string, defaultVal int) int {
	val, err := strconv.Atoi(s)
	if err != nil || val <= 0 {
		return defaultVal
	}
	return val
}

// ===================== 技能广场本地缓存（011 批次：定时同步进库 + 前端直查） =====================

// syncPlazaSkillsFor 用当前登录用户的广场服务端会话同步技能数据到本地表。返回同步条数。
func syncPlazaSkillsFor(c *gin.Context) (int, error) {
	user, ok := plazaUserFromContext(c)
	if !ok {
		return 0, fmt.Errorf("未登录")
	}
	s, err := plazaSessionGet(user)
	if err != nil {
		return 0, fmt.Errorf("广场会话建立失败: %w", err)
	}
	svc := data.NewPlazaSyncService(s.Base)
	svc.SetToken(s.Token)
	return svc.SyncSkills()
}

// GetPlazaSkills GET /plaza/skills —— 技能广场本地缓存列表（分页/关键词/排序）。
// 表为空时用当前用户会话自动引导一次同步，随后前端直查数据库。
func GetPlazaSkills(c *gin.Context) {
	var total int64
	db.Dao.Model(&models.PlazaSkill{}).Count(&total)
	if total == 0 {
		if _, err := syncPlazaSkillsFor(c); err != nil {
			logger.SugaredLogger.Warnf("技能广场首次同步失败: %v", err)
		}
	}
	query := &models.PlazaSkillQuery{
		Page:     parseIntWithDefault(c.Query("page"), 1),
		PageSize: parseIntWithDefault(c.Query("pageSize"), 12),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Sort:     c.Query("sort"),
	}
	list, total, err := data.GetPlazaSkills(query)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "查询技能列表失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": gin.H{
		"list":     list,
		"total":    total,
		"page":     query.Page,
		"pageSize": query.PageSize,
	}})
}

// GetPlazaSkillDetail GET /plaza/skills/:extId —— 技能详情（本地表）。
func GetPlazaSkillDetail(c *gin.Context) {
	extID, _ := strconv.ParseUint(c.Param("extId"), 10, 64)
	if extID == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "无效的技能 ID"})
		return
	}
	skill, err := data.GetPlazaSkillByExtID(uint(extID))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能不存在（可能尚未同步，请刷新列表重试）"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": skill})
}

// RefreshPlazaSkills POST /plaza/skills/refresh —— 手动刷新本地缓存（用当前用户会话同步）。
func RefreshPlazaSkills(c *gin.Context) {
	count, err := syncPlazaSkillsFor(c)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "同步失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": fmt.Sprintf("同步成功，共 %d 条技能", count)})
}

// GetPlazaSkillCategories GET /plaza/skills/categories —— 本地表分类清单（随同步更新）。
func GetPlazaSkillCategories(c *gin.Context) {
	var categories []string
	db.Dao.Model(&models.PlazaSkill{}).Distinct("category").Where("category != ''").Pluck("category", &categories)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": categories})
}

// plazaTrustedProxyHosts 返回「允许接收服务端广场会话 Token」的主机名集合（小写）。
//
// 014 批次 F15（EDGE-03）：广场会话 Token 是服务端持有的凭据，
// 代理目标主机由请求体控制，无条件转发会把凭据送到任意第三方。
//
// 可信集合 =
//
//	① 服务端已知的广场服务地址（默认地址 + 官方 fallback）；
//	② 该用户自己配置的自建广场地址（私有部署场景，仍需用户本人配置）。
//
// 目标主机不在集合内时，请求照常发出（不转发凭据），不泄露服务端会话。
func plazaTrustedProxyHosts(userID uint) map[string]bool {
	hosts := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			hosts[strings.ToLower(u.Hostname())] = true
			return
		}
		if u, err := url.Parse("https://" + raw); err == nil && u.Hostname() != "" {
			hosts[strings.ToLower(u.Hostname())] = true
		}
	}
	for _, b := range data.PromptPlazaApiBases("") {
		add(b)
	}
	// 用户自建广场地址（私有部署）
	if cfg := data.GetSettingConfigByUserID(userID); cfg != nil && cfg.Settings != nil {
		add(cfg.PromptPlazaApiBase)
	}
	return hosts
}
