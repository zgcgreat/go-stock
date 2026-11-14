package data

import (
	"path/filepath"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupIsolationDB025 在临时目录建一个**独立**的 SQLite 库并临时接管 db.Dao。
//
// 与 023/024 的 setup 函数隔离（不同函数名），绝不连生产库。
func setupIsolationDB025(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "iso025.db")
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := d.AutoMigrate(&models.Skill{}, &models.MCPServer{}, &models.User{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	db.Dao = d
	sqlDB, err := d.DB()
	if err != nil {
		t.Fatalf("取底层连接失败: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		db.Dao = old
	})
	return d
}

// TestSkillSharedOwnerCreate 覆盖 025 批次 F1：
// skills 是共享型数据，写入时必须强制落 user_id=0，
// 即使调用方传入了伪造的 UserID。
func TestSkillSharedOwnerCreate(t *testing.T) {
	d := setupIsolationDB025(t)

	// 客户端伪造 userId=999 → 必须被强制归零
	skill := &models.Skill{Name: "forged", UserID: 999}
	if err := NewSkillApi().Create(skill); err != nil {
		t.Fatalf("创建技能失败: %v", err)
	}
	if skill.UserID != SkillSharedOwner {
		t.Fatalf("创建后归属应为共享(%d)，实际 %d", SkillSharedOwner, skill.UserID)
	}

	var got models.Skill
	if err := d.Where("name = ?", "forged").First(&got).Error; err != nil {
		t.Fatalf("读取技能失败: %v", err)
	}
	if got.UserID != 0 {
		t.Fatalf("落库归属应为 0，实际 %d", got.UserID)
	}
}

// TestSkillUpdateReownsUserID 覆盖 025 批次 F1：
// Update 必须把归属一并归正（存量非共享行更新后仍是 0）。
func TestSkillUpdateReownsUserID(t *testing.T) {
	d := setupIsolationDB025(t)

	row := models.Skill{Name: "legacy", UserID: 42}
	if err := d.Create(&row).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	upd := &models.Skill{ID: row.ID, Name: "legacy-renamed"}
	if err := NewSkillApi().Update(upd); err != nil {
		t.Fatalf("更新技能失败: %v", err)
	}
	var got models.Skill
	if err := d.Where("id = ?", row.ID).First(&got).Error; err != nil {
		t.Fatalf("读取技能失败: %v", err)
	}
	if got.UserID != 0 {
		t.Fatalf("更新后归属应归正为 0，实际 %d", got.UserID)
	}
	if got.Name != "legacy-renamed" {
		t.Fatalf("名称未更新，实际 %q", got.Name)
	}
}

// TestMCPServerSharedOwnerCreate 覆盖 025 批次 F2：
// mcp_servers 同为共享型，写入强制落 user_id=0。
func TestMCPServerSharedOwnerCreate(t *testing.T) {
	d := setupIsolationDB025(t)

	server := &models.MCPServer{Name: "forged-mcp", URL: "http://x", UserID: 999}
	if err := NewMCPServerApi().Create(server); err != nil {
		t.Fatalf("创建 MCP 失败: %v", err)
	}
	if server.UserID != MCPServerSharedOwner {
		t.Fatalf("创建后归属应为共享(%d)，实际 %d", MCPServerSharedOwner, server.UserID)
	}
	var got models.MCPServer
	if err := d.Where("name = ?", "forged-mcp").First(&got).Error; err != nil {
		t.Fatalf("读取 MCP 失败: %v", err)
	}
	if got.UserID != 0 {
		t.Fatalf("落库归属应为 0，实际 %d", got.UserID)
	}
}

// TestMigrateSharedConfigData 覆盖 025 批次 F1/F2 的存量治理：
//   - 私有行（user_id>0）归正为共享；
//   - NULL 归属行归一为 0（NULL 在 WHERE user_id = ? 下永不匹配 → 对所有用户不可见）；
//   - 内容完全重复的行合并（保留 id 最小的一条）。
func TestMigrateSharedConfigData(t *testing.T) {
	d := setupIsolationDB025(t)

	// 私有行
	if err := d.Create(&models.Skill{ID: 1, Name: "private-skill", UserID: 77}).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	// NULL 归属行（用 SQL 显式写 NULL，绕开 GORM 的零值处理）
	if err := d.Exec("INSERT INTO skills (name, user_id, created_at, updated_at) VALUES (?, NULL, datetime('now'), datetime('now'))", "null-skill").Error; err != nil {
		t.Fatalf("造 NULL 行失败: %v", err)
	}
	// 内容完全相同的两行 → 应合并为一行
	if err := d.Create(&models.Skill{ID: 10, Name: "dup", Description: "d", Category: "c", UserID: 0}).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	if err := d.Create(&models.Skill{ID: 11, Name: "dup", Description: "d", Category: "c", UserID: 0}).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	// 同名但内容不同 → 全部保留
	if err := d.Create(&models.Skill{ID: 20, Name: "same-name", Description: "x", UserID: 0}).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	if err := d.Create(&models.Skill{ID: 21, Name: "same-name", Description: "y", UserID: 0}).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}

	// MCP 侧同样造数据
	if err := d.Create(&models.MCPServer{ID: 1, Name: "mcp-private", URL: "u", UserID: 55}).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}

	report := MigrateSharedConfigData()
	if report.Reowned == 0 {
		t.Fatalf("应有私有行被改归属，实际 %d", report.Reowned)
	}
	if report.NullNormalized == 0 {
		t.Fatalf("应有 NULL 行被归一，实际 %d", report.NullNormalized)
	}
	if report.Collapsed == 0 {
		t.Fatalf("应有重复行被合并，实际 %d", report.Collapsed)
	}

	// 所有 skills 行归属必须是 0（不得残留非 0）
	var nonZero int64
	if err := d.Model(&models.Skill{}).Where("user_id <> 0 OR user_id IS NULL").Count(&nonZero).Error; err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if nonZero != 0 {
		t.Fatalf("归一后仍存在非共享归属的行: %d", nonZero)
	}

	// 同名不同内容的两行都要保留
	var sameName int64
	if err := d.Model(&models.Skill{}).Where("name = ?", "same-name").Count(&sameName).Error; err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if sameName != 2 {
		t.Fatalf("同名但内容不同的行应全部保留，实际剩 %d 行", sameName)
	}

	// 完全重复的应只剩一行
	var dup int64
	if err := d.Model(&models.Skill{}).Where("name = ?", "dup").Count(&dup).Error; err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if dup != 1 {
		t.Fatalf("完全重复的行应合并为 1 行，实际 %d 行", dup)
	}

	// 幂等：二次运行应无改动
	report2 := MigrateSharedConfigData()
	if report2.Reowned != 0 || report2.NullNormalized != 0 || report2.Collapsed != 0 {
		t.Fatalf("迁移非幂等：二次运行改归属=%d NULL归一=%d 合并=%d",
			report2.Reowned, report2.NullNormalized, report2.Collapsed)
	}
}

// TestIsUserAdmin 覆盖 025 批次 F6 的角色判定：
//   - userID=0（桌面端）→ true（本地即管理员，不阻断桌面端）；
//   - admin / super_admin → true；
//   - 普通用户 / vip → false；
//   - 不存在的用户 → false（fail-closed）。
func TestIsUserAdmin(t *testing.T) {
	d := setupIsolationDB025(t)

	rows := []models.User{
		{ID: 1, Username: "admin1", Email: "admin1@test.local", Role: "admin"},
		{ID: 2, Username: "super1", Email: "super1@test.local", Role: "super_admin"},
		{ID: 3, Username: "normal", Email: "normal@test.local", Role: "user"},
		{ID: 4, Username: "vip1", Email: "vip1@test.local", Role: "vip"},
	}
	for i := range rows {
		if err := d.Create(&rows[i]).Error; err != nil {
			t.Fatalf("造用户失败: %v", err)
		}
	}

	cases := []struct {
		name   string
		userID uint
		want   bool
	}{
		{"桌面端单用户", 0, true},
		{"管理员", 1, true},
		{"超级管理员", 2, true},
		{"普通用户", 3, false},
		{"VIP用户", 4, false},
		{"不存在的用户", 999, false},
	}
	for _, c := range cases {
		if got := IsUserAdmin(c.userID); got != c.want {
			t.Fatalf("%s(userID=%d): 期望 %v，实际 %v", c.name, c.userID, c.want, got)
		}
	}
}
