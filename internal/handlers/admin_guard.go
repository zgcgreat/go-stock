package handlers

// admin_guard.go — 014 批次 T17 的管理员越权 / 提权防护。
//
// 013 审计确认的现状：admin 分组的所有路由都由 AdminRequired 兜住，
// 普通用户拿不到入口。但「进了 admin 分组」不等于「可以对任意目标为所欲为」，
// 存在两类纵深防御缺口：
//
//	1. 自我提权：UpdateUserInfoHandler / UpdateUserRoleHandler 直接接受 role 字段，
//	   admin 可以把任意账号（含自己）改成 super_admin；CreateUser 同样可指定角色。
//	2. 越级操作：admin 可以停用 / 删除 / 重置 super_admin 的密码 → 等价于接管超管。
//
// 本文件提供两个判定函数，语义参考 internal/middleware/role.go 的 rolePermissions：
//   - admin：可读、可写（改资料 / 改普通角色 / 停用 / 重置密码），但**不能删用户**
//     （PermUserDelete 只授予 super_admin），也**不能碰 super_admin**；
//   - super_admin：全部允许。
//
// 注意（AC-21）：本批次不启用 PermissionRequired 中间件（D23），
// 改为在 handler 内显式判定，失败返回 403。

import (
	"fmt"
	"regexp"
	"strings"

	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/backend/models"
	"go-stock/internal/middleware"
)

// adminRoleOf 查询指定用户的角色。
func adminRoleOf(userID uint) (middleware.Role, error) {
	var user models.User
	if err := db.Dao.Where("id = ?", userID).First(&user).Error; err != nil {
		return "", err
	}
	return middleware.GetUserRole(user), nil
}

// requireAdminOperateTarget 校验操作者是否有权对目标用户执行管理操作。
//
// 返回非 nil error 时，调用方应返回 403。
func requireAdminOperateTarget(operatorID, targetID uint) error {
	operatorRole, err := adminRoleOf(operatorID)
	if err != nil {
		return fmt.Errorf("查询操作者角色失败: %w", err)
	}
	if operatorRole != middleware.RoleAdmin && operatorRole != middleware.RoleSuperAdmin {
		return fmt.Errorf("权限不足：需要管理员权限")
	}
	targetRole, err := adminRoleOf(targetID)
	if err != nil {
		return fmt.Errorf("查询目标用户失败: %w", err)
	}
	if targetRole == middleware.RoleSuperAdmin && operatorRole != middleware.RoleSuperAdmin {
		return fmt.Errorf("权限不足：只有超级管理员可以操作超级管理员账号")
	}
	return nil
}

// requireRoleChangeAllowed 校验角色变更是否被允许（防提权）。
//
//   - 授予 admin / super_admin：只有 super_admin 可以（admin 之间不得互相提权）；
//   - 修改自己的角色：禁止升权（自我提权），允许自降权。
//
// newRole 为空表示本次请求不涉及角色变更，直接放行。
func requireRoleChangeAllowed(operatorID, targetID uint, newRole string) error {
	newRole = strings.TrimSpace(newRole)
	if newRole == "" {
		return nil
	}
	switch newRole {
	case string(middleware.RoleAdmin), string(middleware.RoleSuperAdmin):
	default:
		// user / vip 不涉及提权
		return nil
	}
	if operatorID == targetID {
		return fmt.Errorf("不允许提升自己的角色")
	}
	operatorRole, err := adminRoleOf(operatorID)
	if err != nil {
		return fmt.Errorf("查询操作者角色失败: %w", err)
	}
	if operatorRole != middleware.RoleSuperAdmin {
		return fmt.Errorf("权限不足：只有超级管理员可以授予管理员角色")
	}
	return nil
}

// requireUserDeleteAllowed 校验删除权限。
//
// rolePermissions 中 PermUserDelete 只授予 super_admin，因此普通 admin
// 不能删除用户（含删除另一个 admin）。
func requireUserDeleteAllowed(operatorID, targetID uint) error {
	operatorRole, err := adminRoleOf(operatorID)
	if err != nil {
		return fmt.Errorf("查询操作者角色失败: %w", err)
	}
	if operatorRole != middleware.RoleSuperAdmin {
		return fmt.Errorf("权限不足：只有超级管理员可以删除用户")
	}
	return requireAdminOperateTarget(operatorID, targetID)
}

// safeIdentifier 正则：表名只允许字母、数字与下划线，杜绝 SQL 拼接注入。
var safeIdentifier = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// userScopedTablesForCleanup 返回该库中所有带 user_id 列的表（私有数据表）。
//
// 采用「运行时发现」而非硬编码清单：查询 sqlite_master 找出全部带 user_id 列的表，
// 这样 T08 迁移新加的 chat_memory / agent_feedback / daily_reviews 等表会自动纳入，
// 不会因为漏登记而在删用户后留下孤儿行（AC-22）。
func userScopedTablesForCleanup() []string {
	var tables []string
	err := db.Dao.Raw(
		"SELECT m.name FROM sqlite_master m WHERE m.type='table' " +
			"AND EXISTS (SELECT 1 FROM pragma_table_info(m.name) p WHERE p.name='user_id') " +
			"ORDER BY m.name").Scan(&tables).Error
	if err != nil {
		logger.SugaredLogger.Warnf("枚举用户私有数据表失败: %v", err)
		return nil
	}
	return tables
}

// cascadeDeleteUserPrivateData 级联清理某用户的私有数据（不留孤儿行）。
//
// 返回被删除的行数。逐表独立失败：单表失败只记日志，不阻断其余表的清理。
func cascadeDeleteUserPrivateData(userID uint) int64 {
	var total int64
	for _, table := range userScopedTablesForCleanup() {
		if table == "users" || !safeIdentifier.MatchString(table) {
			continue
		}
		result := db.Dao.Exec(fmt.Sprintf("DELETE FROM `%s` WHERE user_id = ?", table), userID)
		if result.Error != nil {
			logger.SugaredLogger.Warnf("级联清理表 %s 失败: %v", table, result.Error)
			continue
		}
		if result.RowsAffected > 0 {
			logger.SugaredLogger.Infof("级联清理用户 %d 的私有数据：表=%s 行数=%d", userID, table, result.RowsAffected)
		}
		total += result.RowsAffected
	}
	return total
}
