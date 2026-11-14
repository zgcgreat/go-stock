package agent

import (
	"path/filepath"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupListCacheIsolationDB024 建独立临时库并临时接管 db.Dao（不碰生产库）。
func setupListCacheIsolationDB024(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "listcache024.db")
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := d.AutoMigrate(&models.PromptTemplate{}); err != nil {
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

// resetListCache024 清空模板列表缓存（缓存键按 userID 分桶，需整桶清）。
func resetListCache024() {
	promptTemplateListCache.Lock()
	promptTemplateListCache.entries = nil
	promptTemplateListCache.Unlock()
}

// TestMatchPromptTemplateIDUserDimension 覆盖 024 批次 F4：
//
// 反查模板 ID 的范围必须是**该用户可见**的模板，不能是全表。
//
// 场景（两个越权/功能性后果同时被覆盖）：
//  1. 越权：用户 7 的提示词前缀若与用户 8 的私有模板内容相同，
//     全表反查会命中用户 8 的私有模板 ID → 泄露他人私有模板 ID；
//  2. 功能性 bug：若用户 A 与用户 B 有**内容相同**的模板，遍历顺序决定命中谁
//     → A 的回测行被归因到 B 的模板 ID，而统计查询带 user_id 过滤
//     → A 自己的回测统计凭空消失。
func TestMatchPromptTemplateIDUserDimension(t *testing.T) {
	d := setupListCacheIsolationDB024(t)
	resetListCache024()
	t.Cleanup(resetListCache024)

	rows := []models.PromptTemplate{
		{ID: 10, UserID: 7, Name: "own", Content: "共享前缀内容", IsPublic: false},
		{ID: 20, UserID: 8, Name: "other", Content: "共享前缀内容", IsPublic: false},
	}
	for i := range rows {
		if err := d.Create(&rows[i]).Error; err != nil {
			t.Fatalf("插入模板失败: %v", err)
		}
	}

	// 用户 7 反查 → 只能命中自己的模板 10，绝不能命中他人私有的 20
	if id := matchPromptTemplateID("共享前缀内容 后缀", 7); id != 10 {
		t.Errorf("用户 7 反查应命中自己的模板 10，实际 %d（命中他人私有模板即为越权）", id)
	}
	// 用户 8 反查 → 只能命中自己的模板 20
	if id := matchPromptTemplateID("共享前缀内容 后缀", 8); id != 20 {
		t.Errorf("用户 8 反查应命中自己的模板 20，实际 %d", id)
	}
	// 用户 9（无任何模板）→ 反查不到
	if id := matchPromptTemplateID("共享前缀内容 后缀", 9); id != 0 {
		t.Errorf("用户 9 不应反查到任何模板，实际 %d", id)
	}
}

// TestPromptTemplateNameMapUserDimension 名称映射同样限定可见范围。
func TestPromptTemplateNameMapUserDimension(t *testing.T) {
	d := setupListCacheIsolationDB024(t)
	resetListCache024()
	t.Cleanup(resetListCache024)

	rows := []models.PromptTemplate{
		{ID: 10, UserID: 7, Name: "own-name", Content: "c10"},
		{ID: 20, UserID: 8, Name: "other-name", Content: "c20"},
	}
	for i := range rows {
		if err := d.Create(&rows[i]).Error; err != nil {
			t.Fatalf("插入模板失败: %v", err)
		}
	}

	m7 := promptTemplateNameMap(7)
	if m7[10] != "own-name" {
		t.Errorf("用户 7 的名称映射应含自己的模板 10，实际 %v", m7)
	}
	if _, leaked := m7[20]; leaked {
		t.Errorf("用户 7 的名称映射泄露了他人私有模板 20：%v", m7)
	}

	m8 := promptTemplateNameMap(8)
	if m8[20] != "other-name" {
		t.Errorf("用户 8 的名称映射应含自己的模板 20，实际 %v", m8)
	}
	if _, leaked := m8[10]; leaked {
		t.Errorf("用户 8 的名称映射泄露了他人私有模板 10：%v", m8)
	}
}

// TestPromptTemplateListCacheUserBuckets 缓存按 userID 分桶：
// 用户 7 读过之后，用户 8 的读取不能命中用户 7 的缓存条目。
func TestPromptTemplateListCacheUserBuckets(t *testing.T) {
	d := setupListCacheIsolationDB024(t)
	resetListCache024()
	t.Cleanup(resetListCache024)

	if err := d.Create(&models.PromptTemplate{
		ID: 10, UserID: 7, Name: "own", Content: "c10",
	}).Error; err != nil {
		t.Fatalf("插入模板失败: %v", err)
	}

	// 用户 7 先读 → 缓存命中自己的一条
	if got := len(loadPromptTemplatesCached(7)); got != 1 {
		t.Fatalf("用户 7 应看到 1 条，实际 %d", got)
	}
	// 用户 8 随后读 → **不能**命中用户 7 的缓存条目
	if got := len(loadPromptTemplatesCached(8)); got != 0 {
		t.Errorf("用户 8 应看到 0 条，实际 %d（命中了他人缓存 = 串味）", got)
	}
	// 桌面端（userID=0）不过滤 → 看到全部
	if got := len(loadPromptTemplatesCached(0)); got != 1 {
		t.Errorf("桌面端应看到全部 1 条，实际 %d", got)
	}
}
