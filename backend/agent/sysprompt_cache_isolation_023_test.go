package agent

import (
	"path/filepath"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupCacheIsolationDB 建独立临时库并临时接管 db.Dao（不碰生产库）。
func setupCacheIsolationDB(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "cache023.db")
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

// TestPromptTemplateCacheUserDimension 覆盖 023 批次 F3 的缓存维度隔离。
//
// 场景：模板 id=4 属于用户 8（私有）。
//   - 用户 8 请求 → 命中「私有优先」，拿到内容（进缓存）
//   - 用户 7 随后请求同一 id → **必须**读不到
//
// 若缓存键不含 userID，用户 7 会命中用户 8 的缓存条目 → 缓存串味成越权。
// 这是引入「私有优先 → 共享回落」解析后新增的风险面（此前按 ID 直取、所有人同结果）。
func TestPromptTemplateCacheUserDimension(t *testing.T) {
	d := setupCacheIsolationDB(t)

	tmpl := models.PromptTemplate{
		ID: 4, UserID: 8, Name: "owner-private", Content: "用户8的私有提示词全文", IsPublic: false,
	}
	if err := d.Create(&tmpl).Error; err != nil {
		t.Fatalf("插入模板失败: %v", err)
	}

	// 清缓存，避免受其它测试影响
	InvalidateAllPromptTemplateCache()

	// 1) 属主先请求 → 拿到内容并进缓存
	content, version := getCachedPromptTemplateWithVersion(8, 4)
	if content != "用户8的私有提示词全文" {
		t.Fatalf("属主应读到自己的模板，实际=%q", content)
	}
	if version != tmpl.Version {
		t.Errorf("版本号应为 %d，实际 %d", tmpl.Version, version)
	}

	// 2) 他人随后请求同一 ID → 必须读不到（不能命中属主的缓存条目）
	other, otherVersion := getCachedPromptTemplateWithVersion(7, 4)
	if other != "" {
		t.Errorf("用户7 应读不到用户8的私有模板，实际读到了 %q（缓存串味成越权）", other)
	}
	if otherVersion != 0 {
		t.Errorf("用户7 的版本号应为 0，实际 %d", otherVersion)
	}

	// 3) 属主再次请求 → 仍能命中自己的缓存条目
	again, _ := getCachedPromptTemplateWithVersion(8, 4)
	if again != "用户8的私有提示词全文" {
		t.Errorf("属主再次请求应命中缓存，实际=%q", again)
	}

	// 4) 带 tokens 的变体同样必须按 userID 隔离
	tokensContent, _ := getCachedPromptTemplateWithTokens(7, 4)
	if tokensContent != "" {
		t.Errorf("带 tokens 的变体同样应按 userID 隔离，实际读到了 %q", tokensContent)
	}
}

// TestPromptTemplateCacheInvalidateCrossUser 覆盖缓存失效按 id 跨 userID 清理：
// 模板更新后，所有 userID 维度下的该 id 条目都必须失效。
func TestPromptTemplateCacheInvalidateCrossUser(t *testing.T) {
	setupCacheIsolationDB(t)
	InvalidateAllPromptTemplateCache()

	// 直接塞两条不同 userID 维度的同 id 缓存条目
	promptTemplateCacheMu.Lock()
	promptTemplateCache[promptTemplateCacheKey{userID: 8, id: 4}] = promptTemplateEntry{content: "x"}
	promptTemplateCache[promptTemplateCacheKey{userID: 9, id: 4}] = promptTemplateEntry{content: "y"}
	promptTemplateCache[promptTemplateCacheKey{userID: 10, id: 5}] = promptTemplateEntry{content: "z"}
	promptTemplateCacheMu.Unlock()

	InvalidatePromptTemplateCache(4)

	promptTemplateCacheMu.RLock()
	defer promptTemplateCacheMu.RUnlock()
	if _, ok := promptTemplateCache[promptTemplateCacheKey{userID: 8, id: 4}]; ok {
		t.Error("userID=8 的 id=4 缓存条目应被清理")
	}
	if _, ok := promptTemplateCache[promptTemplateCacheKey{userID: 9, id: 4}]; ok {
		t.Error("userID=9 的 id=4 缓存条目应被清理")
	}
	if _, ok := promptTemplateCache[promptTemplateCacheKey{userID: 10, id: 5}]; !ok {
		t.Error("id=5 的缓存条目不应被清理")
	}
}
