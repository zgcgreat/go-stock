package data

import (
	"go-stock/backend/db"
	"go-stock/backend/models"
)

// 角色字面量（与 models.User.Role 的取值一致）。
//
// 025 批次 F6：Agent 工具层需要判断「当前调用者是不是管理员」，
// 但 backend 层此前没有角色判定能力（只有 internal/middleware 有，
// 而 internal/middleware 不能被 backend/agent/tools 反向依赖 —— 会形成
// internal → backend/agent → backend/agent/tools → internal 的环）。
const (
	// UserRoleAdmin 管理员。
	UserRoleAdmin = "admin"
	// UserRoleSuperAdmin 超级管理员。
	UserRoleSuperAdmin = "super_admin"
)

// IsUserAdmin 判断某用户是否为管理员（admin / super_admin）。
//
// userID == 0 表示桌面端单用户上下文（无账号体系）→ 返回 true，
// 保持桌面端「本地即管理员」的既有行为，不阻断桌面端的 Agent 工具。
//
// 查询失败一律返回 false（fail-closed）：宁可让管理员的工具被拦，
// 也不可让普通用户的越权写通过。
func IsUserAdmin(userID uint) bool {
	if userID == 0 {
		// 桌面端单用户语义：无账号体系，本地用户即最高权限。
		return true
	}
	if db.Dao == nil {
		return false
	}
	var user models.User
	if err := db.Dao.Select("id", "role").Where("id = ?", userID).First(&user).Error; err != nil {
		return false
	}
	return user.Role == UserRoleAdmin || user.Role == UserRoleSuperAdmin
}
