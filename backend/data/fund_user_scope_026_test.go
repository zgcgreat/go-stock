package data

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go-stock/backend/db"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 026 批次 F2：followed_fund 是私有型数据，data 层读路径必须带 user_id 维度。
//
// 背景
// ----
// followed_fund（关注基金）每行属于一个用户。data 层的
// GetFollowedFund() / GetFollowedFundPaged() 之前是**全表读**：
//   - backend/data/fund_data_api.go:490  db.Dao.Preload("FundBasic").Find(&funds)
//   - backend/data/fund_data_api.go:855  db.Dao.Model(&FollowedFund{}) ...
// Web handler 绕开这两个方法自行直查 db 并加了 user_id 条件（fund_handler.go:205/339），
// 所以**当前不越权**；但 data 层方法是**公开 API** —— 未来任何新调用点直接调用
// GetFollowedFund() 就会泄露全体用户的关注列表（谁关注了哪些基金）。
//
// 修法：两个方法加 userID 参数，统一经 applyFollowedFundUserScope 追加 user_id 条件；
// userID == 0 = 桌面端单用户上下文 → 不过滤（行为与改前完全一致）。
//
// 本文件提供两级验证：
//   1. 行为级：applyFollowedFundUserScope 生成的 SQL 在 userID>0 时含 user_id 条件；
//   2. 结构级：两个方法的函数体内**每一个 db.Dao 查询起点**都必须被助手包裹
//     （db.Dao. 出现次数 == applyFollowedFundUserScope 出现次数）。

// setupFundScopeDB026 在临时目录建独立库并临时接管 db.Dao（绝不连生产库）。
func setupFundScopeDB026(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "fund026.db")
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := d.AutoMigrate(&FollowedFund{}, &FundBasic{}); err != nil {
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

// TestApplyFollowedFundUserScope 行为级：userID>0 时查询结果只含该用户的行；
// userID==0（桌面端）时不加任何过滤（保持改前行为）。
//
// 用真实查询而非 SQL 字符串断言 —— 字符串断言受 GORM 版本/DryRun 影响，
// 行为断言直接对应「会不会泄露」。
func TestApplyFollowedFundUserScope(t *testing.T) {
	d := setupFundScopeDB026(t)

	rows := []*FollowedFund{
		{UserID: 11, Code: "A0001", Name: "Alice 的基金"},
		{UserID: 22, Code: "B0002", Name: "Bob 的基金"},
	}
	for _, r := range rows {
		if err := d.Create(r).Error; err != nil {
			t.Fatalf("造数据失败: %v", err)
		}
	}

	// Web 用户 11：只能看到自己的行
	var alice []FollowedFund
	if err := applyFollowedFundUserScope(d.Model(&FollowedFund{}), 11).Find(&alice).Error; err != nil {
		t.Fatalf("userID=11 查询失败: %v", err)
	}
	if len(alice) != 1 {
		t.Fatalf("userID=11 应只看到 1 行，实际 %d 行", len(alice))
	}
	if alice[0].UserID != 11 || alice[0].Code != "A0001" {
		t.Errorf("userID=11 查到了别人的行：user_id=%d code=%s", alice[0].UserID, alice[0].Code)
	}

	// 桌面端 userID=0：不过滤（与改前行为一致）
	var all []FollowedFund
	if err := applyFollowedFundUserScope(d.Model(&FollowedFund{}), 0).Find(&all).Error; err != nil {
		t.Fatalf("userID=0 查询失败: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("userID=0（桌面端）应不过滤，应看到 2 行，实际 %d 行", len(all))
	}
}

// extractFundFuncBody026 从源码里截取指定函数的完整文本（到下一个顶层 func 为止）。
//
// 注意（L-42）：提取失败必须 t.Fatalf，绝不能返回空串让断言恒真。
func extractFundFuncBody026(t *testing.T, src, header string) string {
	t.Helper()
	lines := strings.Split(src, "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), header) {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("未找到函数 %q —— 源码可能已重构，请同步更新守卫", header)
	}
	body := make([]string, 0, 40)
	for i := start; i < len(lines); i++ {
		l := lines[i]
		if i > start && strings.HasPrefix(l, "func ") {
			break
		}
		body = append(body, l)
	}
	out := strings.Join(body, "\n")
	if len(strings.TrimSpace(out)) < 20 {
		t.Fatalf("函数 %q 的提取结果过短（%d 字符），疑似提取失败", header, len(out))
	}
	return out
}

// TestFollowedFundDataLayerAllQueriesScoped 结构级：
// GetFollowedFund / GetFollowedFundPaged 体内每一个 db.Dao 查询起点都必须被
// applyFollowedFundUserScope 包裹（db.Dao. 次数 == helper 次数）。
//
// 反例（必须 FAIL）：把 `applyFollowedFundUserScope(db.Dao.Model(&FollowedFund{}), userID)`
// 改回裸 `db.Dao.Model(&FollowedFund{})` → 计数不等 → 红。
func TestFollowedFundDataLayerAllQueriesScoped(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("fund_data_api.go"))
	if err != nil {
		t.Fatalf("读取 fund_data_api.go 失败: %v", err)
	}
	src := string(b)

	cases := []struct {
		header string
		name   string
	}{
		{"func (f *FundApi) GetFollowedFund(userID uint) []FollowedFund {", "GetFollowedFund"},
		{"func (f *FundApi) GetFollowedFundPaged(pageIndex, pageSize int, keyword string, userID uint) *FollowedFundPagedResult {", "GetFollowedFundPaged"},
	}

	for _, c := range cases {
		body := extractFundFuncBody026(t, src, c.header)

		if !strings.Contains(body, "userID uint") {
			t.Errorf("%s 的签名里没有 userID 参数 —— 调用方无法表达用户维度", c.name)
		}
		if !strings.Contains(body, "applyFollowedFundUserScope") {
			t.Errorf("%s 的函数体里没有 applyFollowedFundUserScope —— 查询未按 user_id 过滤", c.name)
			continue
		}

		daoCount := strings.Count(body, "db.Dao.")
		helperCount := strings.Count(body, "applyFollowedFundUserScope")
		if daoCount != helperCount {
			t.Errorf("%s 体内 db.Dao. 出现 %d 次、applyFollowedFundUserScope 出现 %d 次 —— "+
				"存在未被助手包裹的查询起点（裸查询 = 未来新调用点会泄露他人关注列表）",
				c.name, daoCount, helperCount)
		}
	}
}

// TestFollowedFundScopeHelperSemantics 结构级：
// applyFollowedFundUserScope 本体必须是「userID>0 才加条件」，
// 且 user_id 条件绑定的是传入的 userID 参数（不是写死的值）。
func TestFollowedFundScopeHelperSemantics(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("fund_data_api.go"))
	if err != nil {
		t.Fatalf("读取 fund_data_api.go 失败: %v", err)
	}
	src := string(b)
	body := extractFundFuncBody026(t, src,
		"func applyFollowedFundUserScope(q *gorm.DB, userID uint) *gorm.DB {")

	if !strings.Contains(body, "if userID > 0") {
		t.Errorf("助手缺少「if userID > 0」判定 —— 桌面端会被误过滤（或 Web 端漏过滤）")
	}
	if !strings.Contains(body, `Where("user_id = ?", userID)`) {
		t.Errorf("助手未按传入的 userID 绑定 user_id 条件: %s", body)
	}
}
