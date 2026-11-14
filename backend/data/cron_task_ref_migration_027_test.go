package data

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 027 批次 F4：定时任务 params 里悬空 aiConfigId 归一的行为级守卫。
//
// 背景：cron_tasks.params 是自由 JSON，aiConfigId 指向 ai_config.id。
// ai_config 行被删除后引用悬空 → 任务每次触发必然失败（Agent 侧按 ID 找不到配置）。
// 实测 cron_tasks.id=1 引用 aiConfigId=173，而 ai_config 中已无 173 行。

// setupCronRefDB027 在临时目录建独立库并临时接管 db.Dao（绝不连生产库）。
func setupCronRefDB027(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "cron027.db")
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := d.AutoMigrate(&AIConfig{}, &models.CronTask{}); err != nil {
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

// seedCronRefConfigs027 写入两条 AI 配置：id=1 共享(user_id=0)、id=2 私有(user_id=1)。
//
// 两者 name 必须不同：ListAIConfigsForUser 会按内容指纹去重
// （私有与共享内容完全相同时只保留私有那条），同名会导致列表只剩一条、
// 归一目标值与预期不符。
func seedCronRefConfigs027(t *testing.T, d *gorm.DB) {
	t.Helper()
	cfgs := []*AIConfig{
		{ID: 1, UserID: 0, Name: "shared-cfg", BaseUrl: "https://shared.example", ApiKey: "k1", ModelName: "m-shared"},
		{ID: 2, UserID: 1, Name: "private-u1", BaseUrl: "https://private.example", ApiKey: "k2", ModelName: "m-private"},
	}
	if err := d.CreateInBatches(cfgs, len(cfgs)).Error; err != nil {
		t.Fatalf("写入 AI 配置失败: %v", err)
	}
}

// readCronParams027 读取某条定时任务的 params 并解析成 map。
func readCronParams027(t *testing.T, d *gorm.DB, id uint) map[string]any {
	t.Helper()
	var task models.CronTask
	if err := d.Where("id = ?", id).First(&task).Error; err != nil {
		t.Fatalf("读取定时任务 %d 失败: %v", id, err)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(task.Params), &raw); err != nil {
		t.Fatalf("解析定时任务 %d 的 params 失败: %v", id, err)
	}
	return raw
}

// TestMigrateCronTaskDanglingAIConfigRefs 悬空引用被归一、有效引用保持不变。
func TestMigrateCronTaskDanglingAIConfigRefs(t *testing.T) {
	d := setupCronRefDB027(t)
	seedCronRefConfigs027(t, d)

	tasks := []*models.CronTask{
		{ID: 1, UserID: 1, Name: "有效-私有", Params: `{"aiConfigId":2,"promptId":7}`},
		{ID: 2, UserID: 1, Name: "悬空-私有用户", Params: `{"aiConfigId":173,"promptId":7}`},
		{ID: 3, UserID: 0, Name: "有效-共享", Params: `{"aiConfigId":1}`},
		{ID: 4, UserID: 0, Name: "悬空-桌面用户", Params: `{"aiConfigId":999}`},
	}
	if err := d.CreateInBatches(tasks, len(tasks)).Error; err != nil {
		t.Fatalf("写入定时任务失败: %v", err)
	}

	fixed, err := MigrateCronTaskDanglingAIConfigRefs()
	if err != nil {
		t.Fatalf("归一失败: %v", err)
	}
	if fixed != 2 {
		t.Fatalf("期望修复 2 条悬空引用，实际修复 %d 条", fixed)
	}

	// 有效引用必须原样保留
	if got := int(readCronParams027(t, d, 1)["aiConfigId"].(float64)); got != 2 {
		t.Errorf("有效私有引用被改动：期望 2，实际 %d", got)
	}
	if got := int(readCronParams027(t, d, 3)["aiConfigId"].(float64)); got != 1 {
		t.Errorf("有效共享引用被改动：期望 1，实际 %d", got)
	}

	// 悬空引用必须被改成「该用户运行时可解析范围内的第一个可用配置 ID」
	got2 := int(readCronParams027(t, d, 2)["aiConfigId"].(float64))
	if got2 != 2 {
		t.Errorf("悬空私有引用归一结果错误：期望 2（用户1 的私有配置），实际 %d", got2)
	}
	got4 := int(readCronParams027(t, d, 4)["aiConfigId"].(float64))
	if got4 != 1 {
		t.Errorf("悬空桌面引用归一结果错误：期望 1（共享配置），实际 %d", got4)
	}

	// 归一后的值必须真的能被运行时口径解析（否则任务仍然跑不起来）
	if _, ok := ResolveAIConfigForUser(1, got2); !ok {
		t.Errorf("归一后的 ID %d 仍无法被 ResolveAIConfigForUser 解析", got2)
	}
	if _, ok := ResolveAIConfigForUser(0, got4); !ok {
		t.Errorf("归一后的 ID %d 仍无法被 ResolveAIConfigForUser 解析", got4)
	}
}

// TestMigrateCronTaskDanglingAIConfigRefsIdempotent 二次执行不再改写（幂等）。
func TestMigrateCronTaskDanglingAIConfigRefsIdempotent(t *testing.T) {
	d := setupCronRefDB027(t)
	seedCronRefConfigs027(t, d)
	tasks := []*models.CronTask{
		{ID: 1, UserID: 1, Name: "悬空-私有用户", Params: `{"aiConfigId":173}`},
		{ID: 2, UserID: 0, Name: "悬空-桌面用户", Params: `{"aiConfigId":999}`},
	}
	if err := d.CreateInBatches(tasks, len(tasks)).Error; err != nil {
		t.Fatalf("写入定时任务失败: %v", err)
	}

	first, err := MigrateCronTaskDanglingAIConfigRefs()
	if err != nil {
		t.Fatalf("首次归一失败: %v", err)
	}
	if first != 2 {
		t.Fatalf("首次归一期望修复 2 条，实际 %d 条", first)
	}
	second, err := MigrateCronTaskDanglingAIConfigRefs()
	if err != nil {
		t.Fatalf("二次归一失败: %v", err)
	}
	if second != 0 {
		t.Errorf("二次归一应无改动，实际又改了 %d 条（不幂等）", second)
	}
}

// TestMigrateCronTaskDanglingAIConfigRefsPreservesOtherFields 未改动的字段必须保持原值。
func TestMigrateCronTaskDanglingAIConfigRefsPreservesOtherFields(t *testing.T) {
	d := setupCronRefDB027(t)
	seedCronRefConfigs027(t, d)
	task := &models.CronTask{
		ID: 1, UserID: 1, Name: "悬空", TaskType: "market_analysis",
		Params: `{"aiConfigId":173,"promptId":27,"sysPromptId":21,"thinking":true,"agentMode":"deepagents"}`,
	}
	if err := d.Create(task).Error; err != nil {
		t.Fatalf("写入定时任务失败: %v", err)
	}
	if _, err := MigrateCronTaskDanglingAIConfigRefs(); err != nil {
		t.Fatalf("归一失败: %v", err)
	}
	raw := readCronParams027(t, d, 1)
	if int(raw["promptId"].(float64)) != 27 {
		t.Errorf("promptId 被改动：期望 27，实际 %v", raw["promptId"])
	}
	if int(raw["sysPromptId"].(float64)) != 21 {
		t.Errorf("sysPromptId 被改动：期望 21，实际 %v", raw["sysPromptId"])
	}
	if raw["thinking"] != true {
		t.Errorf("thinking 被改动：期望 true，实际 %v", raw["thinking"])
	}
	if raw["agentMode"] != "deepagents" {
		t.Errorf("agentMode 被改动：期望 deepagents，实际 %v", raw["agentMode"])
	}
	var got models.CronTask
	if err := d.Where("id = ?", 1).First(&got).Error; err != nil {
		t.Fatalf("读取任务失败: %v", err)
	}
	if got.TaskType != "market_analysis" {
		t.Errorf("task_type 被改动：期望 market_analysis，实际 %s", got.TaskType)
	}
	if got.Name != "悬空" {
		t.Errorf("name 被改动：期望 悬空，实际 %s", got.Name)
	}
}

// TestMigrateCronTaskDanglingAIConfigRefsNoResolvableConfig 该用户无任何可解析配置时
// 保持原值不动（fail-closed：「没有可用配置」是配置问题，不是引用问题）。
//
// 注意前提：共享配置（user_id=0）对**所有**用户都可解析（私有优先 → 共享回落），
// 所以要构造「无可解析配置」，库里必须**一条 user_id=0 的配置都没有**。
// 若库里存在共享配置，用户 9 解析 id=1 是合法的，归一为 1 属于正确行为。
func TestMigrateCronTaskDanglingAIConfigRefsNoResolvableConfig(t *testing.T) {
	d := setupCronRefDB027(t)
	// 只写一条 Web 用户私有配置，不写任何共享配置 → 所有用户都无可解析的 AI 配置
	if err := d.Create(&AIConfig{ID: 2, UserID: 1, Name: "private-u1", BaseUrl: "https://private.example", ApiKey: "k2", ModelName: "m-private"}).Error; err != nil {
		t.Fatalf("写入 AI 配置失败: %v", err)
	}
	task := &models.CronTask{ID: 1, UserID: 9, Name: "无配置用户", Params: `{"aiConfigId":173}`}
	if err := d.Create(task).Error; err != nil {
		t.Fatalf("写入定时任务失败: %v", err)
	}

	fixed, err := MigrateCronTaskDanglingAIConfigRefs()
	if err != nil {
		t.Fatalf("归一失败: %v", err)
	}
	if fixed != 0 {
		t.Errorf("无可解析配置时不应改动任何引用，实际改了 %d 条", fixed)
	}
	if got := int(readCronParams027(t, d, 1)["aiConfigId"].(float64)); got != 173 {
		t.Errorf("无可解析配置时引用被改动：期望保持 173，实际 %d", got)
	}
}

// TestMigrateCronTaskDanglingAIConfigRefsHandlesAIConfigIDKeyAlias 兼容 ai_config_id 键名。
func TestMigrateCronTaskDanglingAIConfigRefsHandlesAIConfigIDKeyAlias(t *testing.T) {
	d := setupCronRefDB027(t)
	seedCronRefConfigs027(t, d)
	task := &models.CronTask{ID: 1, UserID: 1, Name: "别名键", Params: `{"ai_config_id":173,"fund_codes":["sh600000"]}`}
	if err := d.Create(task).Error; err != nil {
		t.Fatalf("写入定时任务失败: %v", err)
	}
	fixed, err := MigrateCronTaskDanglingAIConfigRefs()
	if err != nil {
		t.Fatalf("归一失败: %v", err)
	}
	if fixed != 1 {
		t.Fatalf("期望修复 1 条，实际 %d 条", fixed)
	}
	raw := readCronParams027(t, d, 1)
	if got := int(raw["ai_config_id"].(float64)); got != 2 {
		t.Errorf("别名键归一结果错误：期望 2，实际 %d", got)
	}
	if _, ok := raw["fund_codes"]; !ok {
		t.Errorf("未涉及的字段被丢弃：fund_codes 丢失")
	}
}
