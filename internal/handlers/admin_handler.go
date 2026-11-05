package handlers

import (
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"go-stock/backend/agent"
	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/backend/models"
	"go-stock/internal/middleware"
)

// AdminUserManager 管理管理员相关功能
type AdminUserManager struct{}

// CreateInitialAdmin 创建初始管理员账户
func (m *AdminUserManager) CreateInitialAdmin(username, email, password, displayName string) error {
	// 检查是否已有管理员
	var userCount int64
	db.Dao.Model(&models.User{}).Count(&userCount)

	if userCount > 0 {
		return nil // 如果已有用户则不创建默认管理员
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	newUser := &models.User{
		Username:    username,
		Email:       email,
		Password:    string(hashedPassword),
		DisplayName: displayName,
		IsActive:    true,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	return db.Dao.Create(newUser).Error
}

// UpdateUserStatus 更新用户状态（激活/停用）
func (m *AdminUserManager) UpdateUserStatus(userID uint, isActive bool) error {
	var user models.User
	if err := db.Dao.Where("id = ?", userID).First(&user).Error; err != nil {
		return err
	}

	return db.Dao.Model(&user).Update("is_active", isActive).Error
}

// GetUserList 获取用户列表
func (m *AdminUserManager) GetUserList(page, pageSize int, searchKeyword string, role string) ([]models.User, int64, error) {
	var users []models.User
	var total int64

	query := db.Dao.Model(&models.User{})

	if searchKeyword != "" {
		keyword := "%" + searchKeyword + "%"
		query = query.Where("username LIKE ? OR email LIKE ? OR display_name LIKE ?", keyword, keyword, keyword)
	}

	if role != "" {
		query = query.Where("role = ?", role)
	}

	query.Count(&total)

	err := query.Offset((page - 1) * pageSize).Limit(pageSize).Find(&users).Error
	if err != nil {
		return nil, 0, err
	}

	return users, total, nil
}

// DeleteUser 删除用户
func (m *AdminUserManager) DeleteUser(userID uint) error {
	return db.Dao.Delete(&models.User{}, "id = ?", userID).Error
}

// ResetUserPassword 重置用户密码
func (m *AdminUserManager) ResetUserPassword(userID uint, newPassword string) error {
	var user models.User
	if err := db.Dao.Where("id = ?", userID).First(&user).Error; err != nil {
		return err
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	return db.Dao.Model(&user).Update("password", string(hashedPassword)).Error
}

// AdminEnsureInitialAdmin 确保存在初始管理员账户
// 安全策略：仅当配置了环境变量 GO_STOCK_ADMIN_PASSWORD 时才自动创建初始管理员；
// 绝不写死默认密码，也不向 stdout 泄露凭据。未配置时跳过自动创建，避免空库被 admin/admin123 接管。
func AdminEnsureInitialAdmin() {
	manager := &AdminUserManager{}

	// 检查是否有用户存在
	var userCount int64
	db.Dao.Model(&models.User{}).Count(&userCount)

	// 如果没有用户，则创建一个默认管理员
	if userCount == 0 {
		username := os.Getenv("GO_STOCK_ADMIN_USERNAME")
		if username == "" {
			username = "admin"
		}
		password := os.Getenv("GO_STOCK_ADMIN_PASSWORD")
		if password == "" {
			logger.SugaredLogger.Warnf("未配置 GO_STOCK_ADMIN_PASSWORD，跳过初始管理员自动创建。请设置环境变量后重启，或通过其他方式创建管理员账户。")
			return
		}
		err := manager.CreateInitialAdmin(username, username+"@example.com", password, "系统管理员")
		if err != nil {
			logger.SugaredLogger.Errorf("创建初始管理员账户失败: %v", err)
		} else {
			// 设置 Role 为 admin
			var adminUser models.User
			if err := db.Dao.Where("username = ?", username).First(&adminUser).Error; err == nil {
				db.Dao.Model(&adminUser).Update("role", "admin")
			}
			logger.SugaredLogger.Infof("初始管理员账户已创建：用户名 %s（请尽快登录修改密码）", username)
		}
	} else {
		// 仅统计管理员数量，避免把用户名/ID 打印到 stdout（防信息泄露）
		var adminUserCount int64
		db.Dao.Model(&models.User{}).Where("role IN ?", []string{"admin", "super_admin"}).Count(&adminUserCount)
		if adminUserCount == 0 {
			logger.SugaredLogger.Warnf("系统中存在用户但无管理员，请手动创建或修复管理员角色")
		}
	}
}

// AdminUserList 获取用户列表
func AdminUserList(c *gin.Context) {
	// 权限检查已由中间件 AdminRequired 完成
	page, _ := strconv.Atoi(c.Query("page"))
	if page <= 0 {
		page = 1
	}

	pageSize, _ := strconv.Atoi(c.Query("pageSize"))
	if pageSize <= 0 {
		pageSize = 20
	}

	// 支持 keyword 和 search 参数
	searchKeyword := c.Query("keyword")
	if searchKeyword == "" {
		searchKeyword = c.Query("search")
	}

	role := c.Query("role")

	manager := &AdminUserManager{}
	users, total, err := manager.GetUserList(page, pageSize, searchKeyword, role)
	if err != nil {
		logger.SugaredLogger.Errorf("获取用户列表失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "获取用户列表失败",
			"message": "查询用户列表出现错误",
		})
		return
	}

	totalPages := total / int64(pageSize)
	if total%int64(pageSize) > 0 {
		totalPages++
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"list":       users,
			"total":      total,
			"page":       page,
			"pageSize":   pageSize,
			"totalPages": totalPages,
		},
	})
}

// UpdateUserActiveStatus 更新用户激活状态
func UpdateUserActiveStatus(c *gin.Context) {
	// 权限检查已由中间件 AdminRequired 完成
	var req struct {
		UserID uint `json:"userId" binding:"required"`
		Active bool `json:"active"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "请求数据错误",
			"message": err.Error(),
		})
		return
	}

	// 014 批次 T17：admin 不得停用 super_admin（纵深防御，AdminRequired 只区分「是不是管理员」）
	operatorID, exists := middleware.GetUserIDFromContext(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未找到用户信息", "message": "认证失败"})
		return
	}
	if err := requireAdminOperateTarget(operatorID, req.UserID); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "权限不足", "message": err.Error()})
		return
	}

	manager := &AdminUserManager{}
	err := manager.UpdateUserStatus(req.UserID, req.Active)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "更新用户状态失败",
			"message": "更新用户状态出现错误",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "用户状态更新成功",
	})
}

// CreateUser 创建新用户
func CreateUser(c *gin.Context) {
	// 权限检查已由中间件 AdminRequired 完成
	var req struct {
		Username    string `json:"username" binding:"required,min=3,max=20"`
		Email       string `json:"email" binding:"required,email"`
		Password    string `json:"password" binding:"required,min=6"`
		DisplayName string `json:"display_name,omitempty"`
		IsActive    bool   `json:"is_active"`
		Role        string `json:"role"` // user, vip, admin, super_admin
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "请求数据错误",
			"message": err.Error(),
		})
		return
	}

	// 验证角色值
	validRoles := map[string]bool{"user": true, "vip": true, "admin": true, "super_admin": true}
	if req.Role == "" {
		req.Role = "user" // 默认角色
	} else if !validRoles[req.Role] {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "无效的角色",
			"message": "角色必须是 user, vip, admin 或 super_admin 之一",
		})
		return
	}

	// 014 批次 T17：授予管理员角色只有超管可以做（防 admin 互相提权）
	operatorID, exists := middleware.GetUserIDFromContext(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未找到用户信息", "message": "认证失败"})
		return
	}
	if err := requireRoleChangeAllowed(operatorID, 0, req.Role); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "权限不足", "message": err.Error()})
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "密码加密失败",
			"message": "内部服务器错误",
		})
		return
	}

	// 检查用户名是否已存在
	var existCount int64
	db.Dao.Model(&models.User{}).Where("username = ?", req.Username).Count(&existCount)
	if existCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "用户名已存在",
			"message": "用户名 " + req.Username + " 已被使用，请使用其他用户名",
		})
		return
	}

	// 检查邮箱是否已存在
	db.Dao.Model(&models.User{}).Where("email = ?", req.Email).Count(&existCount)
	if existCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "邮箱已存在",
			"message": "邮箱 " + req.Email + " 已被注册，请使用其他邮箱",
		})
		return
	}

	newUser := &models.User{
		Username:    req.Username,
		Email:       req.Email,
		Password:    string(hashedPassword),
		DisplayName: req.DisplayName,
		IsActive:    req.IsActive,
		Role:        req.Role,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	if err := db.Dao.Create(newUser).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "创建用户失败",
			"message": "用户创建出现错误: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"code":    0,
		"message": "用户创建成功",
		"data": gin.H{
			"id":           newUser.ID,
			"username":     newUser.Username,
			"display_name": newUser.DisplayName,
			"email":        newUser.Email,
			"is_active":    newUser.IsActive,
			"role":         newUser.Role,
			"created_at":   newUser.CreatedAt,
			"updated_at":   newUser.UpdatedAt,
		},
	})
}

// DeleteUserHandler 删除用户
func DeleteUserHandler(c *gin.Context) {
	// 权限检查已由中间件 AdminRequired 完成
	currentUserID, exists := middleware.GetUserIDFromContext(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error":   "未找到用户信息",
			"message": "认证失败",
		})
		return
	}

	userIDStr := c.Param("id")
	userID, err := strconv.ParseUint(userIDStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "请求参数错误",
			"message": "无效的用户ID",
		})
		return
	}

	// 不能删除自己
	if uint(userID) == currentUserID {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "操作不允许",
			"message": "不能删除当前登录的管理员账户",
		})
		return
	}

	// 014 批次 T17（AC-21）：删除用户属 PermUserDelete，只授予 super_admin；
	// 且不得删除 super_admin 账号（除非操作者本人就是超管）。
	if err := requireUserDeleteAllowed(currentUserID, uint(userID)); err != nil {
		c.JSON(http.StatusForbidden, gin.H{
			"error":   "权限不足",
			"message": err.Error(),
		})
		return
	}

	// 014 批次 T17（AC-22）：级联清理该用户的私有数据，不留孤儿行
	deletedRows := cascadeDeleteUserPrivateData(uint(userID))

	manager := &AdminUserManager{}
	err = manager.DeleteUser(uint(userID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "删除用户失败",
			"message": "删除用户出现错误",
		})
		return
	}

	// 清理该用户的文件型数据目录（画像 / 报告归档，014 批次 T14 的按用户分目录）
	if dir := agent.UserRootDir(uint(userID)); dir != "" && dir != "." {
		if err := os.RemoveAll(dir); err != nil {
			logger.SugaredLogger.Warnf("删除用户 %d 的数据目录失败: %v (dir=%s)", userID, err, dir)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "用户删除成功",
		"data": gin.H{
			"deletedPrivateRows": deletedRows,
		},
	})
}

// ResetUserPasswordHandler 重置用户密码
func ResetUserPasswordHandler(c *gin.Context) {
	// 权限检查已由中间件 AdminRequired 完成
	var req struct {
		UserID      uint   `json:"userId" binding:"required"`
		NewPassword string `json:"newPassword" binding:"required,min=6"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "请求数据错误",
			"message": err.Error(),
		})
		return
	}

	// 014 批次 T17（AC-21）：admin 不得重置 super_admin 的密码（等价于接管超管）
	operatorID, exists := middleware.GetUserIDFromContext(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未找到用户信息", "message": "认证失败"})
		return
	}
	if err := requireAdminOperateTarget(operatorID, req.UserID); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "权限不足", "message": err.Error()})
		return
	}

	manager := &AdminUserManager{}
	err := manager.ResetUserPassword(req.UserID, req.NewPassword)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "重置密码失败",
			"message": "重置密码出现错误",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "密码重置成功",
	})
}

// UpdateUserInfoHandler 更新用户信息
func UpdateUserInfoHandler(c *gin.Context) {
	userIDStr := c.Param("id")
	userID, err := strconv.ParseUint(userIDStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "无效的用户ID",
		})
		return
	}

	var req struct {
		Username    string `json:"username"`
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
		IsActive    *bool  `json:"is_active"` // 指针：仅在显式传参时更新，避免只改资料就误禁用用户
		Role        string `json:"role"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "请求数据错误: " + err.Error(),
		})
		return
	}

	// 检查用户名是否已被其他用户使用
	if req.Username != "" {
		var count int64
		db.Dao.Model(&models.User{}).Where("username = ? AND id != ?", req.Username, userID).Count(&count)
		if count > 0 {
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    1,
				"message": "用户名已存在",
			})
			return
		}
	}

	// 检查邮箱是否已被其他用户使用
	if req.Email != "" {
		var count int64
		db.Dao.Model(&models.User{}).Where("email = ? AND id != ?", req.Email, userID).Count(&count)
		if count > 0 {
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    1,
				"message": "邮箱已存在",
			})
			return
		}
	}

	// 验证角色
	validRoles := map[string]bool{"user": true, "vip": true, "admin": true, "super_admin": true}
	if req.Role != "" && !validRoles[req.Role] {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "无效的角色",
		})
		return
	}

	// 014 批次 T17（AC-21）：角色变更权限校验
	//   - 修改自己的角色：禁止升权（自我提权）；
	//   - 授予 admin / super_admin：只有 super_admin 可以。
	operatorID, exists := middleware.GetUserIDFromContext(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"code": 1, "message": "认证失败"})
		return
	}
	if err := requireAdminOperateTarget(operatorID, uint(userID)); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"code": 1, "message": err.Error()})
		return
	}
	if err := requireRoleChangeAllowed(operatorID, uint(userID), req.Role); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"code": 1, "message": err.Error()})
		return
	}

	updates := map[string]interface{}{}
	if req.Username != "" {
		updates["username"] = req.Username
	}
	if req.Email != "" {
		updates["email"] = req.Email
	}
	if req.DisplayName != "" {
		updates["display_name"] = req.DisplayName
	}
	if req.IsActive != nil {
		updates["is_active"] = *req.IsActive
	}
	if req.Role != "" {
		updates["role"] = req.Role
	}

	err = db.Dao.Model(&models.User{}).Where("id = ?", userID).Updates(updates).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "更新用户信息失败",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "用户信息更新成功",
	})
}

// UpdateUserRoleHandler 更新用户角色
func UpdateUserRoleHandler(c *gin.Context) {
	// 权限检查已由中间件 AdminRequired 完成
	userIDStr := c.Param("id")
	userID, err := strconv.ParseUint(userIDStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "请求参数错误",
			"message": "无效的用户ID",
		})
		return
	}

	var req struct {
		Role string `json:"role" binding:"required,oneof=user vip admin super_admin"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "请求数据错误",
			"message": "角色必须是 user, vip, admin 或 super_admin 之一",
		})
		return
	}

	// 014 批次 T17（AC-21）：角色变更权限校验（防自我提权 / admin 互相提权）
	operatorID, exists := middleware.GetUserIDFromContext(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未找到用户信息", "message": "认证失败"})
		return
	}
	if err := requireAdminOperateTarget(operatorID, uint(userID)); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "权限不足", "message": err.Error()})
		return
	}
	if err := requireRoleChangeAllowed(operatorID, uint(userID), req.Role); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "权限不足", "message": err.Error()})
		return
	}

	// 更新用户角色
	err = db.Dao.Model(&models.User{}).Where("id = ?", userID).Update("role", req.Role).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "更新角色失败",
			"message": "更新用户角色出现错误",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "角色更新成功",
		"data": gin.H{
			"userId": userID,
			"role":   req.Role,
		},
	})
}

// UpdateUserVipInfoHandler 更新用户VIP信息
func UpdateUserVipInfoHandler(c *gin.Context) {
	userIDStr := c.Param("id")
	userID, err := strconv.ParseUint(userIDStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "无效的用户ID",
		})
		return
	}

	var req struct {
		VipLevel   int    `json:"vip_level"`
		VipStartAt string `json:"vip_start_at"`
		VipEndAt   string `json:"vip_end_at"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    1,
			"message": "请求数据错误: " + err.Error(),
		})
		return
	}

	updates := map[string]interface{}{
		"vip_level": req.VipLevel,
	}

	if req.VipStartAt != "" {
		var t time.Time
		// 尝试解析时间戳（毫秒）
		if ts, err := strconv.ParseInt(req.VipStartAt, 10, 64); err == nil {
			t = time.UnixMilli(ts)
		} else {
			t, _ = time.Parse("2006-01-02 15:04:05", req.VipStartAt)
			if t.IsZero() {
				t, _ = time.Parse("2006-01-02T15:04:05", req.VipStartAt)
			}
		}
		if !t.IsZero() {
			updates["vip_start_at"] = t
		}
	}

	if req.VipEndAt != "" {
		var t time.Time
		// 尝试解析时间戳（毫秒）
		if ts, err := strconv.ParseInt(req.VipEndAt, 10, 64); err == nil {
			t = time.UnixMilli(ts)
		} else {
			t, _ = time.Parse("2006-01-02 15:04:05", req.VipEndAt)
			if t.IsZero() {
				t, _ = time.Parse("2006-01-02T15:04:05", req.VipEndAt)
			}
		}
		if !t.IsZero() {
			updates["vip_end_at"] = t
		}
	}

	err = db.Dao.Model(&models.User{}).Where("id = ?", userID).Updates(updates).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": "更新VIP信息失败",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "VIP信息更新成功",
	})
}
