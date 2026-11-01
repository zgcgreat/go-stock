package handlers

// plaza_session.go — 011 批次：广场服务端会话。
// Token 与派生凭据只存在于服务端内存（按 Web 用户隔离），前端只持有
// 「会话已建立」状态与用户展示信息（昵称/VIP），不再接触真实凭据与 Token。
// 派生规则与前端时代一致（web_<username> / gs_<userId>_<username>），外部广场账号沿用。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/backend/models"
	"go-stock/internal/middleware"
)

type plazaSession struct {
	Token string
	User  json.RawMessage // 外部广场 /user/me 的展示信息（昵称/VIP）
	Base  string          // 会话建立时使用的外部地址
}

var (
	plazaSessionMu     sync.Mutex
	plazaSessionTokens = map[uint]*plazaSession{} // userID -> 会话
)

// plazaCredentials 服务端派生广场凭据（与原前端派生规则一致，外部账号不变）。
func plazaCredentials(user *models.User) (string, string) {
	return "web_" + user.Username, fmt.Sprintf("gs_%d_%s", user.ID, user.Username)
}

// plazaSessionInvalidate 会话失效（外部 401）后由代理触发自愈。
func plazaSessionInvalidate(userID uint) {
	plazaSessionMu.Lock()
	defer plazaSessionMu.Unlock()
	delete(plazaSessionTokens, userID)
}

// plazaSessionGet 取（必要时建立）该用户的广场会话。
// 串行化避免并发首登在广场侧触发重复注册冲突；登录 404/密码不符时尝试注册一次。
func plazaSessionGet(user *models.User) (*plazaSession, error) {
	plazaSessionMu.Lock()
	defer plazaSessionMu.Unlock()
	if s := plazaSessionTokens[user.ID]; s != nil && s.Token != "" {
		return s, nil
	}

	username, password := plazaCredentials(user)
	var lastErr error
	for _, base := range data.PromptPlazaApiBases("") {
		svc := data.NewPlazaSyncService(base)
		// 线路抖动下首连可能停顿失败（拨号 5s 快速失败），重试 3 次；注册仅在首次尝试
		// 失败后补一发（覆盖「账号不存在」），已有账号的注册报错视为正常路径
		var token string
		for attempt := 0; attempt < 3 && token == ""; attempt++ {
			if attempt > 0 {
				time.Sleep(time.Duration(400*attempt) * time.Millisecond)
			}
			if err := svc.Login(username, password); err == nil {
				token = svc.Token()
				break
			} else {
				lastErr = err
			}
			if attempt == 0 {
				if err := svc.Register(username, password, user.Username); err == nil {
					token = svc.Token()
					break
				} else {
					lastErr = err
				}
			}
		}
		if token == "" {
			continue
		}
		s := &plazaSession{Token: token, Base: base}
		if me, err := svc.GetRaw("/user/me", url.Values{}); err == nil {
			s.User = me
		}
		plazaSessionTokens[user.ID] = s
		logger.SugaredLogger.Infof("广场会话已建立(Web): userID=%d base=%s", user.ID, base)
		return s, nil
	}
	return nil, lastErr
}

// plazaUserFromContext 加载当前登录 Web 用户（会话凭据派生需要 username）。
func plazaUserFromContext(c *gin.Context) (*models.User, bool) {
	uid, ok := middleware.GetUserIDFromContext(c)
	if !ok || uid == 0 {
		return nil, false
	}
	var user models.User
	if err := db.Dao.First(&user, uid).Error; err != nil {
		return nil, false
	}
	return &user, true
}

// PlazaSessionHandler POST /plaza/session
// 建立/刷新当前用户的广场会话。返回用户展示信息（昵称/VIP）；Token 不出后端。
func PlazaSessionHandler(c *gin.Context) {
	user, ok := plazaUserFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"code": 1, "message": "未登录"})
		return
	}
	s, err := plazaSessionGet(user)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "广场会话建立失败: " + err.Error()})
		return
	}
	userPayload := json.RawMessage("{}")
	if s.User != nil {
		userPayload = s.User
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": gin.H{"user": userPayload}})
}
