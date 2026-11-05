package handlers

// admin_guard_test.go — 014 批次 T17 的管理员越权 / 提权防护测试。
//
// AC-21：普通用户无法提权或操作他人账号（admin 不得授予管理员角色、
//        不得操作 / 删除 super_admin、不得自我提权）；
// AC-22：删用户不留私有数据孤儿行（级联清理）。

import (
	"go-stock/backend/db"
	"go-stock/backend/models"
	"testing"
)

func TestAdminGuardPrivilegeEscalation(t *testing.T) {
	origDao := db.Dao
	defer func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	tmp := t.TempDir() + "/admin-guard.db"
	db.Init(tmp)
	if err := db.Dao.AutoMigrate(&models.User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	mk := func(username, role string) uint {
		u := &models.User{Username: username, Email: username + "@test.local", Password: "x", Role: role, IsActive: true}
		if err := db.Dao.Create(u).Error; err != nil {
			t.Fatalf("创建用户失败: %v", err)
		}
		return u.ID
	}
	superAdmin := mk("root", "super_admin")
	admin := mk("boss", "admin")
	normal := mk("joe", "user")

	// 目标可操作性：admin 可以操作普通用户；不能操作 super_admin
	if err := requireAdminOperateTarget(admin, normal); err != nil {
		t.Errorf("AC-21 未满足：admin 操作普通用户被拒：%v", err)
	}
	if err := requireAdminOperateTarget(admin, superAdmin); err == nil {
		t.Error("AC-21 未满足：admin 操作 super_admin 未被拒绝")
	}
	if err := requireAdminOperateTarget(superAdmin, superAdmin); err != nil {
		t.Errorf("AC-21 未满足：super_admin 操作另一个 super_admin 被拒：%v", err)
	}
	// 普通用户不是管理员
	if err := requireAdminOperateTarget(normal, normal); err == nil {
		t.Error("AC-21 未满足：普通用户被当作管理员")
	}

	// 角色变更：admin 不得授予管理员角色；不得自我提权
	if err := requireRoleChangeAllowed(admin, normal, "super_admin"); err == nil {
		t.Error("AC-21 未满足：admin 授予 super_admin 未被拒绝")
	}
	if err := requireRoleChangeAllowed(admin, normal, "admin"); err == nil {
		t.Error("AC-21 未满足：admin 授予 admin 未被拒绝")
	}
	if err := requireRoleChangeAllowed(admin, admin, "super_admin"); err == nil {
		t.Error("AC-21 未满足：admin 自我提权未被拒绝")
	}
	if err := requireRoleChangeAllowed(admin, admin, "admin"); err == nil {
		t.Error("AC-21 未满足：admin 自我提权（同级）未被拒绝")
	}
	if err := requireRoleChangeAllowed(superAdmin, normal, "super_admin"); err != nil {
		t.Errorf("AC-21 未满足：super_admin 授予 super_admin 被拒：%v", err)
	}
	// 降级 / 普通角色不受限
	if err := requireRoleChangeAllowed(admin, normal, "user"); err != nil {
		t.Errorf("AC-21 未满足：admin 降级普通用户被拒：%v", err)
	}
	if err := requireRoleChangeAllowed(admin, admin, "user"); err != nil {
		t.Errorf("AC-21 未满足：管理员自降权被拒：%v", err)
	}

	// 删除权限：PermUserDelete 只授予 super_admin
	if err := requireUserDeleteAllowed(admin, normal); err == nil {
		t.Error("AC-21 未满足：admin 删除用户未被拒绝")
	}
	if err := requireUserDeleteAllowed(superAdmin, normal); err != nil {
		t.Errorf("AC-21 未满足：super_admin 删除用户被拒：%v", err)
	}
	if err := requireUserDeleteAllowed(superAdmin, superAdmin); err != nil {
		t.Errorf("AC-21 未满足：super_admin 删除另一个 super_admin 被拒：%v", err)
	}
}

func TestCascadeDeleteUserPrivateData(t *testing.T) {
	origDao := db.Dao
	defer func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	tmp := t.TempDir() + "/admin-cascade.db"
	db.Init(tmp)
	if err := db.Dao.AutoMigrate(&models.User{}, &models.PromptTemplate{}, &models.DailyReview{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	const victim, other = uint(7), uint(8)

	// 受害者的私有数据
	for _, pt := range []models.PromptTemplate{
		{UserID: victim, Name: "受害者模板A"},
		{UserID: victim, Name: "受害者模板B"},
	} {
		if err := db.Dao.Create(&pt).Error; err != nil {
			t.Fatalf("写入模板失败: %v", err)
		}
	}
	rev := models.DailyReview{UserID: victim, ReviewDate: "2026-11-05", Status: "success"}
	if err := db.Dao.Create(&rev).Error; err != nil {
		t.Fatalf("写入复盘失败: %v", err)
	}
	// 其它用户的数据（必须保留）
	keep := models.PromptTemplate{UserID: other, Name: "他人模板"}
	if err := db.Dao.Create(&keep).Error; err != nil {
		t.Fatalf("写入模板失败: %v", err)
	}

	rows := cascadeDeleteUserPrivateData(victim)
	if rows < 3 {
		t.Errorf("AC-22 未满足：级联清理行数应 >=3，实际 %d", rows)
	}

	var leftTemplates, leftReviews int64
	db.Dao.Model(&models.PromptTemplate{}).Where("user_id = ?", victim).Count(&leftTemplates)
	db.Dao.Model(&models.DailyReview{}).Where("user_id = ?", victim).Count(&leftReviews)
	if leftTemplates != 0 || leftReviews != 0 {
		t.Errorf("AC-22 未满足：受害者仍有孤儿数据（模板=%d 复盘=%d）", leftTemplates, leftReviews)
	}

	var kept int64
	db.Dao.Model(&models.PromptTemplate{}).Where("user_id = ?", other).Count(&kept)
	if kept != 1 {
		t.Errorf("AC-22 未满足：级联清理误删他人数据，剩余 %d 行（期望 1）", kept)
	}
}
