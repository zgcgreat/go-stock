package data

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 026 批次 F3/F4/F5/F6：隔离结构脆弱点的行为级与结构级验证。
//
//   F3 models.OldSettings 缺 UserID 字段（同表不同结构 → 误写会留 NULL 无主行）
//   F4 ai_config 的 db.Dao.Save(cfg) 全列覆盖 → 实测会抹零 created_at
//   F5 updateMultipleModel 读 settings / ai_config 不带 user_id → 潜在密钥越权
//   F6 web_handler 的 feedback 读路径接线（不再硬编码空值，且只读当前用户）

// setupIsolationDB026 在临时目录建独立库并临时接管 db.Dao（绝不连生产库）。
//
// ⚠️ 只 AutoMigrate(&models.OldSettings{}, &AIConfig{})，**不**包含 &Settings{}：
// GORM 的 AutoMigrate 遇到同表多模型时，后一个模型的结构会接管建表结果，
// 先建模型的独有列（open_ai_api_key / tushare_token 等）会被丢弃 ——
// 实测确认（026 批次排查过程）。生产库不受影响：它由历次迁移累积而成。
func setupIsolationDB026(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "iso026.db")
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := d.AutoMigrate(&models.OldSettings{}, &AIConfig{}); err != nil {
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

// readRepoFile026 读取仓库内文件（相对当前包目录）。
func readRepoFile026(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(rel))
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", rel, err)
	}
	return string(b)
}

// extractFuncBody026 从源码截取指定函数的完整文本（到下一个顶层 func 为止）。
//
// L-42：提取失败必须 Fatalf，绝不能返回空串让后续断言恒真。
func extractFuncBody026(t *testing.T, src, header string) string {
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

// ────────────────────────────────────────────────────────────────────
// F3 · OldSettings 必须与 settings 表结构对齐（含 user_id）
// ────────────────────────────────────────────────────────────────────

// TestOldSettingsHasUserIDField 覆盖 026 批次 F3：
// OldSettings 与 data.Settings 同表，缺 UserID 字段会让任何误写留下 NULL 无主行。
func TestOldSettingsHasUserIDField(t *testing.T) {
	// OldSettings 已从 models.go 拆分到 models_platform.go（平台/隔离相关模型），
	// 两个文件都查一遍，避免模型再次搬迁时守卫误报。
	src := readRepoFile026(t, filepath.Join("..", "models", "models.go"))
	if !strings.Contains(src, "type OldSettings struct {") {
		src = readRepoFile026(t, filepath.Join("..", "models", "models_platform.go"))
	}
	body := extractFuncBody026(t, src, "type OldSettings struct {")

	if !strings.Contains(body, "UserID") {
		t.Errorf("OldSettings 缺 UserID 字段 —— 与 settings 表结构不对齐，误写会留 NULL 无主行")
	}
	if !strings.Contains(body, "column:user_id") {
		t.Errorf("OldSettings.UserID 缺 gorm column:user_id 映射: %s", body)
	}
	// 必须带「仅供迁移读取」的警示注释，防止后来者误用于写入
	if !strings.Contains(body, "禁止用于写入") {
		t.Errorf("OldSettings 缺少「禁止用于写入」的警示注释")
	}
}

// TestOldSettingsTableAlignedWithSettings 行为级：
// OldSettings 能读出 settings 表的 user_id 列（补齐 UserID 字段的意义所在）。
//
// 注意：不能用 data.Settings 模型参与建表（同表多模型 AutoMigrate 会互相覆盖结构），
// 因此这里直接用 OldSettings 写入/读回，验证 user_id 归属可被正确映射。
func TestOldSettingsTableAlignedWithSettings(t *testing.T) {
	d := setupIsolationDB026(t)

	// 写入一行 user_id=7
	if err := d.Create(&models.OldSettings{UserID: 7, OpenAiEnable: true}).Error; err != nil {
		t.Fatalf("写 OldSettings 失败: %v", err)
	}

	// 读回，user_id 必须被正确映射
	var old models.OldSettings
	if err := d.Model(&models.OldSettings{}).Where("user_id = ?", 7).First(&old).Error; err != nil {
		t.Fatalf("OldSettings 读取失败: %v", err)
	}
	if old.UserID != 7 {
		t.Errorf("OldSettings 读出的 UserID 应为 7，实际 %d", old.UserID)
	}
	if !old.OpenAiEnable {
		t.Errorf("OldSettings 读出的 OpenAiEnable 应为 true")
	}
}

// ────────────────────────────────────────────────────────────────────
// F4 · ai_config 的 Save 全列覆盖不得抹零 created_at
// ────────────────────────────────────────────────────────────────────

// TestUpdateAiConfigsPreservesCreatedAt 覆盖 026 批次 F4：
//
// 实测事实：GORM Save 对已有主键行执行全列 UPDATE，请求体反序列化出的
// cfg.CreatedAt 是零值 → 直接落库 → created_at 变成 0001-01-01。
// 改前之所以没暴露，是因为脱敏投影的公开字段白名单恰好含 "CreatedAt"，
// 前端整体回传才带上 —— 正确性依赖前端行为，不是后端保证。
//
// 修法：Save 前从库中旧行回填 CreatedAt / DeletedAt。
func TestUpdateAiConfigsPreservesCreatedAt(t *testing.T) {
	d := setupIsolationDB026(t)

	orig := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	row := &AIConfig{UserID: 11, Name: "cfg", ApiKey: "k", ModelName: "m", MaxTokens: 100}
	if err := d.Create(row).Error; err != nil {
		t.Fatalf("造 AI 配置失败: %v", err)
	}
	if err := d.Model(&AIConfig{}).Where("id = ?", row.ID).
		Update("created_at", orig).Error; err != nil {
		t.Fatalf("设置 created_at 失败: %v", err)
	}

	// 模拟请求体反序列化：只有业务字段，**没有** CreatedAt（客户端不传库侧元信息）
	incoming := []*AIConfig{{
		ID: row.ID, Name: "cfg2", ApiKey: "k2", ModelName: "m2", MaxTokens: 200,
	}}
	if err := updateAiConfigsByUserID(11, incoming); err != nil {
		t.Fatalf("保存 AI 配置失败: %v", err)
	}

	var after AIConfig
	if err := d.Where("id = ?", row.ID).First(&after).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if after.CreatedAt.Year() == 1 {
		t.Errorf("created_at 被抹成零值 %v —— Save 全列覆盖且未回填库侧元信息", after.CreatedAt)
	}
	if !after.CreatedAt.Equal(orig) {
		t.Errorf("created_at 应保持原值 %v，实际 %v", orig, after.CreatedAt)
	}
	// 业务字段必须真的更新了（不能因为回填而把整行冻结）
	if after.Name != "cfg2" || after.MaxTokens != 200 {
		t.Errorf("业务字段未更新：name=%q maxTokens=%d", after.Name, after.MaxTokens)
	}
}

// TestUpdateAiConfigsRejectsForeignUserID 覆盖 026 批次 F4 附带确认：
// 保存路径不得把他人配置行当成自己的行覆盖（越权写防护仍在）。
func TestUpdateAiConfigsRejectsForeignUserID(t *testing.T) {
	d := setupIsolationDB026(t)

	other := &AIConfig{UserID: 22, Name: "bob-cfg", ApiKey: "bobkey", ModelName: "m"}
	if err := d.Create(other).Error; err != nil {
		t.Fatalf("造 AI 配置失败: %v", err)
	}

	// Alice(user=11) 试图保存时携带 Bob 的行 ID
	incoming := []*AIConfig{{ID: other.ID, Name: "hijack", ApiKey: "x", ModelName: "m"}}
	if err := updateAiConfigsByUserID(11, incoming); err != nil {
		t.Fatalf("保存失败: %v", err)
	}

	var after AIConfig
	if err := d.Where("id = ?", other.ID).First(&after).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if after.Name == "hijack" {
		t.Errorf("Alice 的保存覆盖了 Bob 的配置行 —— 越权写")
	}
	if after.UserID != 22 {
		t.Errorf("Bob 配置行的归属被改写：user_id=%d", after.UserID)
	}
}

// ────────────────────────────────────────────────────────────────────
// F5 · updateMultipleModel 必须只读 user_id=0 的行
// ────────────────────────────────────────────────────────────────────

// TestUpdateMultipleModelReadsOnlyGlobalRows 覆盖 026 批次 F5：
//
// settings 表是多用户的（每用户一行）。First() 按主键升序取首行，不保证是 user_id=0 那行。
// 若首行是某 Web 用户的私有行，下面的拷贝会把**该用户的 OpenAI 密钥**复制成一条
// user_id=0 的全局共享 ai_config → 所有用户的 AI 请求都回落到它 → 密钥被全体间接使用。
//
// 修法：两处 First 都必须带 Where("user_id = ?", 0)。
func TestUpdateMultipleModelReadsOnlyGlobalRows(t *testing.T) {
	src := readRepoFile026(t, filepath.Join("..", "..", "main.go"))
	body := extractFuncBody026(t, src, "func updateMultipleModel() {")

	daoCount := strings.Count(body, "db.Dao.")
	scopeCount := strings.Count(body, `Where("user_id = ?", 0)`)
	if daoCount < 2 {
		t.Fatalf("updateMultipleModel 体内 db.Dao. 出现 %d 次，预期至少 2 次（settings + ai_config 两次查询）", daoCount)
	}
	if scopeCount != 2 {
		t.Errorf("updateMultipleModel 体内带 user_id=0 过滤的查询有 %d 处，预期 2 处 —— "+
			"缺失的过滤会让 Web 用户的私有 settings/ai_config 首行被当成全局配置读走", scopeCount)
	}
	// 断言读取动作确实带了过滤，而不是过滤写在别处
	if !strings.Contains(body, `db.Dao.Model(oldSettings).Where("user_id = ?", 0).First(oldSettings)`) {
		t.Errorf("settings 读取未按 user_id=0 过滤")
	}
	if !strings.Contains(body, `db.Dao.Model(aiConfig).Where("user_id = ?", 0).First(aiConfig)`) {
		t.Errorf("ai_config 读取未按 user_id=0 过滤")
	}
}

// TestUpdateMultipleModelDoesNotLeakWebUserKey 行为级（结构等价验证）：
// 模拟「首行是 Web 用户的私有 settings」场景，确认过滤条件下不会取到它。
//
// 这里直接验证过滤语义（user_id=0），不执行 updateMultipleModel 本身
// （该函数会写 ai_config，且其调用点在 main.go 中处于注释状态）。
func TestUpdateMultipleModelDoesNotLeakWebUserKey(t *testing.T) {
	d := setupIsolationDB026(t)

	// 造两行：id=1 属 Web 用户 22（且排在前面），id=2 属全局 0
	if err := d.Create(&models.OldSettings{UserID: 22, OpenAiEnable: true, OpenAiApiKey: "web-user-secret"}).Error; err != nil {
		t.Fatalf("造 Web 用户 settings 失败: %v", err)
	}
	if err := d.Create(&models.OldSettings{UserID: 0, OpenAiEnable: true, OpenAiApiKey: "global-secret"}).Error; err != nil {
		t.Fatalf("造全局 settings 失败: %v", err)
	}

	// 带 user_id=0 过滤 → 必须取到全局那行，而非排序靠前的 Web 用户行
	var picked models.OldSettings
	if err := d.Model(&models.OldSettings{}).Where("user_id = ?", 0).First(&picked).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if picked.UserID != 0 {
		t.Errorf("过滤后取到了 user_id=%d 的行，应为 0", picked.UserID)
	}
	if picked.OpenAiApiKey == "web-user-secret" {
		t.Errorf("取到了 Web 用户的密钥 —— 密钥提升为全局共享配置的路径未被阻断")
	}

	// 反证：不带过滤时会取到排序靠前的那行（证明过滤确实是阻断点）
	var unfiltered models.OldSettings
	if err := d.Model(&models.OldSettings{}).First(&unfiltered).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if unfiltered.UserID == 0 {
		t.Errorf("反证失效：未过滤时本应取到排序靠前的 Web 用户行，实际取到 user_id=0")
	}
}

// ────────────────────────────────────────────────────────────────────
// F6 · Web handler 的 feedback 读路径接线
// ────────────────────────────────────────────────────────────────────

// TestWebFeedbackHandlersWiredToUserScope 覆盖 026 批次 F6：
// web_handler 的两个 feedback 读 handler 必须调用隔离变体，
// 且不得再返回硬编码空值。
func TestWebFeedbackHandlersWiredToUserScope(t *testing.T) {
	src := readRepoFile026(t, filepath.Join("..", "..", "internal", "handlers", "web_handler.go"))

	stats := extractFuncBody026(t, src, "func GetAgentFeedbackStats(c *gin.Context) {")
	list := extractFuncBody026(t, src, "func ListAgentFeedbackPaged(c *gin.Context) {")

	if !strings.Contains(stats, "FeedbackStatsForUser") {
		t.Errorf("GetAgentFeedbackStats 未调用 FeedbackStatsForUser —— 读路径仍断着")
	}
	if !strings.Contains(list, "ListFeedbackForUser") {
		t.Errorf("ListAgentFeedbackPaged 未调用 ListFeedbackForUser —— 读路径仍断着")
	}
	// 必须取当前登录用户的 userID
	for name, body := range map[string]string{"GetAgentFeedbackStats": stats, "ListAgentFeedbackPaged": list} {
		if !strings.Contains(body, "GetUserIDFromContext") {
			t.Errorf("%s 未从上下文取 userID —— 无法按用户过滤", name)
		}
	}
	// 不得再出现硬编码空返回
	if strings.Contains(stats, `"total": 0`) || strings.Contains(list, `"total": 0`) {
		t.Errorf("feedback 读 handler 仍返回硬编码空值（提交反馈是假成功）")
	}
}

// TestWebFeedbackHandlersDoNotUseGlobalList 覆盖 026 批次 F6：
// Web 读路径不得调用桌面端的全表版（会泄露全体用户反馈原文）。
func TestWebFeedbackHandlersDoNotUseGlobalList(t *testing.T) {
	src := readRepoFile026(t, filepath.Join("..", "..", "internal", "handlers", "web_handler.go"))
	stats := extractFuncBody026(t, src, "func GetAgentFeedbackStats(c *gin.Context) {")
	list := extractFuncBody026(t, src, "func ListAgentFeedbackPaged(c *gin.Context) {")

	for name, body := range map[string]string{"GetAgentFeedbackStats": stats, "ListAgentFeedbackPaged": list} {
		if strings.Contains(body, ".FeedbackStats()") || strings.Contains(body, ".ListFeedback(") {
			t.Errorf("%s 调用了桌面端全表版 feedback 读取 —— 会泄露全体用户反馈原文", name)
		}
	}
}
