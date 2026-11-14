package data

import (
	"path/filepath"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupIsolationDB024 在临时目录建一个**独立**的 SQLite 库并临时接管 db.Dao。
//
// 与 023 的 setupIsolationDB 隔离（不同函数名、同包不同文件），避免互相影响。
// 绝不连生产库：仓库里部分既有测试直接连 ../../data/stock.db，
// 本文件必须与之隔离，否则断言会被生产库历史数据干扰。
func setupIsolationDB024(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "iso024.db")
	// 驱动名：仓库统一注册的是 modernc 的 "sqlite"（不是 "sqlite3"）。
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := d.AutoMigrate(&models.PromptTemplate{}, &models.CustomStrategy{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	db.Dao = d
	// 必须显式关闭底层连接：t.TempDir() 清理时若连接仍持有 db 文件，
	// Windows 上会直接报「文件被另一进程占用」。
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

// seedTemplates024 造 4 条模板，覆盖可见性谱系的全部形态。
func seedTemplates024(d *gorm.DB) {
	rows := []models.PromptTemplate{
		{ID: 1, UserID: 7, Name: "own-private", Content: "私有-7", IsPublic: false},
		{ID: 2, UserID: 0, Name: "platform-preset", Content: "平台预置", IsPublic: false},
		{ID: 3, UserID: 99, Name: "published", Content: "已发布公共", IsPublic: true},
		{ID: 4, UserID: 8, Name: "other-private", Content: "他人私有-8", IsPublic: false},
	}
	if err := d.Create(&rows).Error; err != nil {
		panic(err)
	}
}

// TestApplyPromptTemplateVisibilityScope 覆盖 024 批次 F1 的统一可见性谓词：
// 自己的 + 平台预置(user_id=0) + 别人主动公开的(is_public) 可见；
// 他人私有不可见。
//
// 这是「列表口径」的等价物 —— 024 之前列表用的是
// `user_id = ? OR is_public = ?`，**缺 user_id = 0 分支** →
// 平台预置模板「详情能打开、列表里选不到」。
func TestApplyPromptTemplateVisibilityScope(t *testing.T) {
	d := setupIsolationDB024(t)
	seedTemplates024(d)

	var ids []int
	if err := ApplyPromptTemplateVisibility(d.Model(&models.PromptTemplate{}), 7).
		Order("id ASC").Pluck("id", &ids).Error; err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	got := map[int]bool{}
	for _, id := range ids {
		got[id] = true
	}
	if !got[1] {
		t.Errorf("应可见自己的私有模板(1)，实际可见集=%v", ids)
	}
	if !got[2] {
		t.Errorf("应可见平台预置模板(2, user_id=0)，实际可见集=%v", ids)
	}
	if !got[3] {
		t.Errorf("应可见别人公开的模板(3, is_public)，实际可见集=%v", ids)
	}
	if got[4] {
		t.Errorf("不应可见他人私有模板(4)，实际可见集=%v", ids)
	}
}

// TestApplyPromptTemplateVisibilityDesktopNoFilter 桌面端语义（userID=0）：
// 不过滤，任何模板都可见 —— 不变量 I4。
func TestApplyPromptTemplateVisibilityDesktopNoFilter(t *testing.T) {
	d := setupIsolationDB024(t)
	seedTemplates024(d)

	var count int64
	if err := ApplyPromptTemplateVisibility(d.Model(&models.PromptTemplate{}), 0).
		Count(&count).Error; err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if count != 4 {
		t.Errorf("桌面端应看到全部 4 条，实际 %d", count)
	}
}

// TestResolvePromptTemplateForUserDesktopSeesAll 覆盖 023 引入的**桌面端回归**：
//
// 023 新增 Resolve 时漏了桌面端分支 → userID=0 时只查 user_id=0 与 is_public，
// 桌面端 Agent 选自己的私有模板（uid=1 的 19 个）会解析失败、系统提示词静默变空。
// 024 批次 F1 修正：userID=0 → 按 ID 直取。
func TestResolvePromptTemplateForUserDesktopSeesAll(t *testing.T) {
	d := setupIsolationDB024(t)
	seedTemplates024(d)

	for _, id := range []int{1, 2, 3, 4} {
		if _, ok := ResolvePromptTemplateForUser(0, id); !ok {
			t.Errorf("桌面端应能读到模板 %d", id)
		}
	}
}

// TestResolvePromptTemplateForUserWebIsolation Web 端三级解析：
// 私有优先 → 平台预置 → 已发布公共 → 读不到。
func TestResolvePromptTemplateForUserWebIsolation(t *testing.T) {
	d := setupIsolationDB024(t)
	seedTemplates024(d)

	if _, ok := ResolvePromptTemplateForUser(7, 1); !ok {
		t.Error("用户 7 应能读到自己的私有模板(1)")
	}
	if _, ok := ResolvePromptTemplateForUser(7, 2); !ok {
		t.Error("用户 7 应能读到平台预置模板(2)")
	}
	if _, ok := ResolvePromptTemplateForUser(7, 3); !ok {
		t.Error("用户 7 应能读到已发布公共模板(3)")
	}
	if _, ok := ResolvePromptTemplateForUser(7, 4); ok {
		t.Error("用户 7 不应读到他人私有模板(4)")
	}
}

// TestCustomStrategySharedWriteAndIdempotent 覆盖 024 批次 F3：
//
//   - 写路径一律落 user_id = 0（共享型只存一份）；
//   - 同名二次保存走更新，**不新建副本**（写路径幂等，L-29）。
//
// 这是 023 引入的回归点：023 给 Agent 工具补了 `UserID: agentUserID(ctx)`，
// 把共享数据写成私有副本（读共享 + 写私有）。
func TestCustomStrategySharedWriteAndIdempotent(t *testing.T) {
	d := setupIsolationDB024(t)
	api := NewCustomStrategyApi()

	if r := api.SaveCustomStrategy(models.CustomStrategy{Name: "策略A", Query: "q1"}); r != "添加成功" {
		t.Fatalf("首次保存应成功，实际 %q", r)
	}
	// 模拟 023 的错误注入：调用方传入私有 UserID，落库必须仍是共享。
	if r := api.SaveCustomStrategy(models.CustomStrategy{Name: "策略B", Query: "q2", UserID: 42}); r != "添加成功" {
		t.Fatalf("第二次保存应成功，实际 %q", r)
	}

	var rows []models.CustomStrategy
	if err := d.Find(&rows).Error; err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("应有 2 行，实际 %d", len(rows))
	}
	for _, r := range rows {
		if r.UserID != CustomStrategySharedOwner {
			t.Errorf("共享型数据落库归属应为 0，实际行 %q 的 user_id=%d", r.Name, r.UserID)
		}
	}

	// 幂等：同名再保存一次 → 更新而非新建 → 行数不变
	if r := api.SaveCustomStrategy(models.CustomStrategy{Name: "策略A", Query: "q1-modified"}); r != "更新成功" {
		t.Fatalf("同名再保存应走更新，实际 %q", r)
	}
	var count int64
	if err := d.Model(&models.CustomStrategy{}).Count(&count).Error; err != nil {
		t.Fatalf("计数失败: %v", err)
	}
	if count != 2 {
		t.Errorf("同名保存不应新增副本，行数应仍为 2，实际 %d", count)
	}
}

// TestDeleteCustomStrategyOwnership 删除只允许作用于共享行。
func TestDeleteCustomStrategyOwnership(t *testing.T) {
	d := setupIsolationDB024(t)
	api := NewCustomStrategyApi()

	// 造一行历史私有数据
	if err := d.Create(&models.CustomStrategy{Name: "私有残留", Query: "q", UserID: 42}).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	var priv models.CustomStrategy
	if err := d.Where("user_id = ?", 42).First(&priv).Error; err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if r := api.DeleteCustomStrategy(priv.ID); r == "删除成功" {
		t.Error("私有行不应被删除")
	}
	// 共享行可删
	if err := d.Create(&models.CustomStrategy{Name: "共享", Query: "q", UserID: 0}).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	var shared models.CustomStrategy
	if err := d.Where("user_id = ?", 0).First(&shared).Error; err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if r := api.DeleteCustomStrategy(shared.ID); r != "删除成功" {
		t.Errorf("共享行应可删除，实际 %q", r)
	}
}

// TestMigrateSharedCustomStrategyData 覆盖存量治理：
//
//   - 私有行改归属为共享（**保留全部行**，不丢数据）；
//   - 仅内容完全相同的行才合并；
//   - 幂等：二次运行「改归属 0 行、合并 0 行」。
func TestMigrateSharedCustomStrategyData(t *testing.T) {
	d := setupIsolationDB024(t)

	rows := []models.CustomStrategy{
		{Name: "A", Query: "q1", Description: "d1", SortOrder: 1, UserID: 42},
		{Name: "B", Query: "q2", Description: "d2", SortOrder: 2, UserID: 43},
		{Name: "A", Query: "q1", Description: "d1", SortOrder: 1, UserID: 44}, // 与首行完全重复
		{Name: "A", Query: "q1-different", Description: "d1", SortOrder: 1, UserID: 45}, // 同名不同内容
	}
	if err := d.Create(&rows).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}

	rep := MigrateSharedCustomStrategyData()
	if rep.Reowned != 4 {
		t.Errorf("改归属应为 4 行，实际 %d", rep.Reowned)
	}
	if rep.Collapsed != 1 {
		t.Errorf("合并完全重复应为 1 行，实际 %d", rep.Collapsed)
	}
	var count int64
	if err := d.Model(&models.CustomStrategy{}).Count(&count).Error; err != nil {
		t.Fatalf("计数失败: %v", err)
	}
	if count != 3 {
		t.Errorf("合并后应剩 3 行，实际 %d", count)
	}
	var privLeft int64
	if err := d.Model(&models.CustomStrategy{}).Where("user_id > ?", 0).Count(&privLeft).Error; err != nil {
		t.Fatalf("计数失败: %v", err)
	}
	if privLeft != 0 {
		t.Errorf("不应残留私有行，实际 %d", privLeft)
	}

	// 幂等
	rep2 := MigrateSharedCustomStrategyData()
	if rep2.Reowned != 0 || rep2.Collapsed != 0 {
		t.Errorf("二次运行应无改动，实际改归属 %d / 合并 %d", rep2.Reowned, rep2.Collapsed)
	}
}
