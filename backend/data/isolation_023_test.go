package data

import (
	"path/filepath"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupIsolationDB 在临时目录建一个**独立**的 SQLite 库并临时接管 db.Dao，
// 测试结束恢复原值。
//
// 为什么不复用仓库里既有的测试写法：backend/data 下的部分测试直接连生产库
// （../../data/stock.db），本文件必须与之隔离 —— 否则「跨用户读不到」的断言
// 会被生产库里的历史数据干扰，甚至反过来往生产库写脏数据。
func setupIsolationDB(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "iso023.db")
	// 注意驱动名：仓库统一注册的是 modernc 的 "sqlite"（不是 "sqlite3"），
	// 参见 backend/db/db.go 的 sqliteDSN 与驱动注册。
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := d.AutoMigrate(&models.PromptTemplate{}, &models.AIResponseResult{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	db.Dao = d
	// 必须显式关闭底层连接：t.TempDir() 的清理在测试结束时删除目录，
	// 若连接仍持有 db 文件（Windows 上会直接报「文件被另一进程占用」）。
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

// TestResolvePromptTemplateForUserIsolation 覆盖 023 批次 F3 的三级解析语义：
//
//	1) 私有优先   user_id = userID
//	2) 平台预置   user_id = 0
//	3) 已发布公共 is_public = true
//
// 都不命中 → 读不到（他人私有模板被挡住）。
func TestResolvePromptTemplateForUserIsolation(t *testing.T) {
	d := setupIsolationDB(t)

	seed := []models.PromptTemplate{
		{ID: 1, UserID: 7, Name: "own-private", Content: "私有-7", IsPublic: false},
		{ID: 2, UserID: 0, Name: "platform-preset", Content: "平台预置", IsPublic: false},
		{ID: 3, UserID: 99, Name: "published", Content: "已发布公共", IsPublic: true},
		{ID: 4, UserID: 8, Name: "other-private", Content: "他人私有-8", IsPublic: false},
	}
	for i := range seed {
		if err := d.Create(&seed[i]).Error; err != nil {
			t.Fatalf("插入模板失败: %v", err)
		}
	}

	cases := []struct {
		name       string
		userID     uint
		templateID int
		wantID     int // 期望命中的模板 ID；0 表示期望读不到
	}{
		{"私有优先命中", 7, 1, 1},
		{"平台预置回落", 7, 2, 2},
		{"已发布公共回落", 7, 3, 3},
		{"他人私有读不到", 7, 4, 0},
		{"桌面端读平台预置", 0, 2, 2},
		// 024 批次 F1 修正：桌面端（userID=0）是**单用户**环境，不存在「他人私有」，
		// 应按 ID 直取任何模板。
		//
		// 023 首版此处断言「桌面端读不到他人私有」—— 那把 userID=0 误当成
		// 「什么都不该读到」，导致桌面端 Agent 选自己的私有模板时解析失败、
		// 系统提示词静默变空（023 引入的桌面端回归）。故改为可见。
		{"桌面端读任意模板", 0, 4, 4},
		{"桌面端读自己的私有", 0, 1, 1},
		{"无效模板 ID 读不到", 7, 0, 0},
		{"不存在的 ID 读不到", 7, 999, 0},
	}
	for _, c := range cases {
		tmpl, ok := ResolvePromptTemplateForUser(c.userID, c.templateID)
		if c.wantID == 0 {
			if ok {
				t.Errorf("%s：期望读不到，实际读到了 id=%d name=%s", c.name, tmpl.ID, tmpl.Name)
			}
			continue
		}
		if !ok {
			t.Errorf("%s：期望命中 id=%d，实际读不到", c.name, c.wantID)
			continue
		}
		if tmpl.ID != c.wantID {
			t.Errorf("%s：期望 id=%d，实际 id=%d", c.name, c.wantID, tmpl.ID)
		}
	}
}

// TestGetAIResponseResultListUserIsolation 覆盖 023 批次 F4：
// AI 响应结果列表必须按归属过滤，桌面端（UserID=0）不过滤。
func TestGetAIResponseResultListUserIsolation(t *testing.T) {
	d := setupIsolationDB(t)

	rows := []models.AIResponseResult{
		{UserID: 7, ChatId: "chat-a", Content: "A的响应"},
		{UserID: 8, ChatId: "chat-b", Content: "B的响应"},
	}
	for i := range rows {
		if err := d.Create(&rows[i]).Error; err != nil {
			t.Fatalf("插入 AI 响应失败: %v", err)
		}
	}

	// 用户 7 只能看到自己的
	list, err := NewAIResponseResultService().GetAIResponseResultList(models.AIResponseResultQuery{
		Page: 1, PageSize: 50, UserID: 7,
	})
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list.List) != 1 || list.List[0].UserID != 7 {
		t.Errorf("用户 7 应只看到 1 条自己的记录，实际看到 %d 条（%+v）", len(list.List), list.List)
	}

	// 用户 8 只能看到自己的
	list8, err := NewAIResponseResultService().GetAIResponseResultList(models.AIResponseResultQuery{
		Page: 1, PageSize: 50, UserID: 8,
	})
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(list8.List) != 1 || list8.List[0].UserID != 8 {
		t.Errorf("用户 8 应只看到 1 条自己的记录，实际看到 %d 条（%+v）", len(list8.List), list8.List)
	}

	// 桌面端语义：UserID=0 不过滤
	listAll, err := NewAIResponseResultService().GetAIResponseResultList(models.AIResponseResultQuery{
		Page: 1, PageSize: 50, UserID: 0,
	})
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(listAll.List) != 2 {
		t.Errorf("桌面端应看到全部 2 条，实际 %d 条", len(listAll.List))
	}
}
