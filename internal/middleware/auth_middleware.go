package middleware

import (
	"crypto/rand"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"go-stock/backend/db"
	"go-stock/backend/models"
)

// jwtSecret 存储 JWT 签名密钥。
// 生产环境必须通过环境变量 GO_STOCK_JWT_SECRET 配置固定密钥；
// 未配置时回退为每次启动随机生成（重启后已签发 token 失效，仅用于本地开发）。
var jwtSecret []byte

func init() {
	if secret := os.Getenv("GO_STOCK_JWT_SECRET"); secret != "" {
		jwtSecret = []byte(secret)
		return
	}
	log.Println("[WARN] GO_STOCK_JWT_SECRET 未设置，使用随机临时密钥（重启后已签发 token 将失效）。生产部署请配置固定密钥。")
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// 极端兜底（不安全，仅防止 panic）
		b = []byte(time.Now().Format("20060102150405.000000000"))
	}
	jwtSecret = b
}

// ---------------------------------------------------------------------------
// 令牌吊销（登出/改密后使旧 token 失效）
// 轻量级内存黑名单：存储 jti -> 过期时间；过期后自动清理。
// 多实例部署建议替换为共享存储（Redis），当前单实例场景足够。
// ---------------------------------------------------------------------------
var revokedTokens sync.Map // map[jti]string(过期时间RFC3339)

// RevokeToken 将指定 jti 的 token 加入黑名单，直到其原始过期时间。
func RevokeToken(jti string, expiresAt time.Time) {
	if jti == "" {
		return
	}
	revokedTokens.Store(jti, expiresAt)
}

// IsTokenRevoked 判断 token 是否已吊销（已过期且仍缓存的也会返回 false 以避免无限增长）。
func IsTokenRevoked(jti string) bool {
	if jti == "" {
		return false
	}
	v, ok := revokedTokens.Load(jti)
	if !ok {
		return false
	}
	exp, ok := v.(time.Time)
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		revokedTokens.Delete(jti)
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// 吊销黑名单周期清扫（014 批次 F21 / EDGE-09）
// ---------------------------------------------------------------------------

// revokedTokenJanitorInterval 黑名单清扫周期。
const revokedTokenJanitorInterval = 10 * time.Minute

var revokedJanitorOnce sync.Once

// StartRevokedTokenJanitor 启动吊销黑名单的周期清扫协程（进程内只启动一次）。
//
// 014 批次 F21（EDGE-09）：此前黑名单条目只在「该 jti 被再次访问时」惰性删除
// （IsTokenRevoked 里的 Delete）。一个吊销后再也没被使用的条目会**永久驻留内存** ——
// 攻击者反复登录/登出即可让黑名单无界增长（每轮登出一个新 jti），
// 在长期运行的服务上构成内存耗尽型 DoS 放大器。
//
// 周期清扫把所有「已过原有效期」的条目一次性清掉：
// 条目过期后本就没有安全意义（JWT 自身也过期），保留只是纯浪费。
//
// 说明：条目值类型异常（既非 time.Time）时也一并删除 —— 该条目无法被正确判定过期，
// 留着只会永久占用内存且语义不明。
func StartRevokedTokenJanitor() {
	revokedJanitorOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(revokedTokenJanitorInterval)
			defer ticker.Stop()
			for range ticker.C {
				removed := sweepRevokedTokens()
				if removed > 0 {
					log.Printf("[INFO] 吊销令牌黑名单清扫：移除 %d 条已过期条目", removed)
				}
			}
		}()
	})
}

// sweepRevokedTokens 清理所有已过期（或类型异常）的吊销条目，返回清理条数。
func sweepRevokedTokens() int {
	now := time.Now()
	removed := 0
	revokedTokens.Range(func(key, value any) bool {
		exp, ok := value.(time.Time)
		if !ok || now.After(exp) {
			revokedTokens.Delete(key)
			removed++
		}
		return true
	})
	return removed
}

// generateJTI 生成随机 jti，避免 token 重放与吊销混淆。
func generateJTI() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return time.Now().Format("20060102150405.000000000")
	}
	const hexChars = "0123456789abcdef"
	out := make([]byte, 32)
	for i := 0; i < 32; i++ {
		out[i] = hexChars[b[i%16]&0x0f]
	}
	return string(out)
}

type Claims struct {
	UserID   uint   `json:"user_id"`
	Username string `json:"username"`
	jwt.RegisteredClaims
}

func GenerateToken(user *models.User) (string, error) {
	expirationTime := time.Now().Add(24 * time.Hour)
	claims := &Claims{
		UserID:   user.ID,
		Username: user.Username,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expirationTime),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "go-stock-api",
			ID:        generateJTI(),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtSecret)
}

func ParseToken(tokenString string) (*Claims, error) {
	claims := &Claims{}

	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
		return jwtSecret, nil
	})

	if err != nil {
		return nil, err
	}

	if !token.Valid {
		return nil, errors.New("invalid token")
	}

	// 校验吊销黑名单
	if IsTokenRevoked(claims.ID) {
		return nil, errors.New("token has been revoked")
	}

	return claims, nil
}

func AuthRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Authorization header required",
				"message": "请先登录",
			})
			c.Abort()
			return
		}

		tokenString := ""
		if strings.HasPrefix(authHeader, "Bearer ") {
			tokenString = strings.TrimPrefix(authHeader, "Bearer ")
		} else {
			tokenString = authHeader
		}

		claims, err := ParseToken(tokenString)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Invalid token",
				"message": "无效的认证令牌",
			})
			c.Abort()
			return
		}

		// 014 批次 F20（EDGE-06）：校验用户仍然「存在且启用」。
		//
		// JWT 无状态，签发后不会自动失效 —— 管理员停用（is_active=false）
		// 或删除用户后，该用户的旧 token 在 24h 有效期内仍可访问：
		//   · 停用形同虚设（被停用账号照常读写自己的数据、调用 AI）；
		//   · 删除后残留访问（旧 token 可在被删 userID 下重建「幽灵数据」）。
		//
		// 这里做一次主键查询（SQLite 单行查询成本极低），
		// 换取「停用/删除立即生效」这一安全语义。
		//
		// 桌面端语义（userID=0）不查库，保持零影响。
		if claims.UserID > 0 {
			var u models.User
			if err := db.Dao.Where("id = ?", claims.UserID).First(&u).Error; err != nil {
				c.JSON(http.StatusUnauthorized, gin.H{
					"error":   "User not found",
					"message": "账号不存在或已被删除，请重新登录",
				})
				c.Abort()
				return
			}
			if !u.IsActive {
				c.JSON(http.StatusUnauthorized, gin.H{
					"error":   "User inactive",
					"message": "账号已被停用，请联系管理员",
				})
				c.Abort()
				return
			}
		}

		c.Set("user_id", claims.UserID)
		c.Set("username", claims.Username)

		c.Next()
	}
}

// AuthOptional 是可选认证中间件，用于 Web 模式。
// 有 token 时解析用户信息；无 token 时使用匿名用户（ID=0），不拦截请求。
func AuthOptional() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.Set("user_id", uint(0))
			c.Set("username", "anonymous")
			c.Next()
			return
		}

		tokenString := ""
		if strings.HasPrefix(authHeader, "Bearer ") {
			tokenString = strings.TrimPrefix(authHeader, "Bearer ")
		} else {
			tokenString = authHeader
		}

		claims, err := ParseToken(tokenString)
		if err != nil {
			// token 无效时降级为匿名用户，不拦截
			c.Set("user_id", uint(0))
			c.Set("username", "anonymous")
			c.Next()
			return
		}

		c.Set("user_id", claims.UserID)
		c.Set("username", claims.Username)

		c.Next()
	}
}

func GetUserIDFromContext(c *gin.Context) (uint, bool) {
	userID, exists := c.Get("user_id")
	if !exists {
		return 0, false
	}

	// 014 批次 F22（EDGE-12）：负数一律拒绝，绝不做 uint 转换。
	//
	// Go 规范里「超出 uint 表示范围的浮点/整数转 uint」是**未定义行为**，
	// 在 amd64 上会环绕成巨大的正数（如 -1 → 18446744073709551615），
	// 该值恰好不等于 0，会绕过「userID>0 才过滤」的判断并命中一条不存在的用户行。
	//
	// 现状：context 里的 user_id 只有两个来源 —— AuthRequired / AuthOptional 写入的
	// claims.UserID（uint），因此下面 float64 / int 分支实际不可达；这里仍然显式拒绝，
	// 是为了让「将来若新增 JSON 解析写入 context 的路径」不会变成绕过口。
	if id, ok := userID.(float64); ok {
		if id < 0 {
			return 0, false
		}
		return uint(id), true
	}

	if id, ok := userID.(uint); ok {
		return id, true
	}

	if id, ok := userID.(int); ok {
		if id < 0 {
			return 0, false
		}
		return uint(id), true
	}

	return 0, false
}

func GetUsernameFromContext(c *gin.Context) (string, bool) {
	username, exists := c.Get("username")
	if !exists {
		return "", false
	}

	if name, ok := username.(string); ok {
		return name, true
	}

	return "", false
}

// GetUserIDFromHTTPContext 从标准库 *http.Request 的 Authorization 头解析用户ID。
// 供非 gin 的 net/http 处理器（如桌面端 Wails 桥接的 Handle* 系列）使用。
func GetUserIDFromHTTPContext(r *http.Request) (uint, bool) {
	auth := r.Header.Get("Authorization")
	tokenStr := ""
	if strings.HasPrefix(auth, "Bearer ") {
		tokenStr = strings.TrimPrefix(auth, "Bearer ")
	} else if auth != "" {
		tokenStr = auth
	}
	if tokenStr == "" {
		return 0, false
	}
	claims, err := ParseToken(tokenStr)
	if err != nil {
		return 0, false
	}
	return claims.UserID, true
}
