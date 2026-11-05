package agent

import (
	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestValidatePlazaApiBase 验证 014 批次 T10（AC-8）：定时任务的 apiBase 必须过 SSRF 校验。
//
// 内网地址必须被拒绝且不发起任何请求；公网地址放行；
// 协议非 http/https、缺主机名、非法 URL 一律拒绝。
func TestValidatePlazaApiBase(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1:1918/api",
		"http://localhost:1918/api",
		"http://10.0.0.5/api",
		"http://192.168.1.10:8080/api",
		"http://172.16.0.1/api",
		"http://169.254.169.254/latest/meta-data/", // 云元数据
		"http://[::1]:1918/api",
	}
	for _, base := range blocked {
		if err := ValidatePlazaApiBase(base); err == nil {
			t.Errorf("内网地址未被拦截：%s", base)
		}
	}

	bad := []string{
		"file:///etc/passwd",
		"ftp://example.com/api",
		"not-a-url",
	}
	for _, base := range bad {
		if err := ValidatePlazaApiBase(base); err == nil {
			t.Errorf("非法地址未被拦截：%s", base)
		}
	}

	// 空值 → 回落到默认地址（默认地址是公网域名，应放行；
	// 若 DNS 不可解析则 IsSSRFBlockedHost 会按可疑拒绝，此处只断言「不放行内网」语义）
	if err := ValidatePlazaApiBase(""); err != nil {
		t.Logf("默认地址校验未通过（可能为 DNS 不可达）：%v", err)
	}
}

// TestValidatePlazaApiBaseNoRequestIssued 验证 SSRF 拦截发生时没有发起任何网络连接。
//
// 用本地监听器充当「内网服务」：校验通过就说明地址可达；校验拦截时
// 监听器的连接计数必须保持为 0。
func TestValidatePlazaApiBaseNoRequestIssued(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("无法监听本地端口：%v", err)
	}
	defer ln.Close()

	connCount := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			connCount++
			_ = conn.Close()
		}
	}()

	base := "http://" + ln.Addr().String() + "/api"
	if err := ValidatePlazaApiBase(base); err == nil {
		t.Fatal("本地监听地址未被 SSRF 校验拦截")
	}
	// 校验是纯判定，不应发起连接；给监听器一个调度窗口确认确实没有连接进来
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
	}
	if connCount != 0 {
		t.Errorf("SSRF 校验过程中发起了 %d 次连接，期望 0 次", connCount)
	}
}

// TestValidateCronTaskType 验证任务类型白名单。
func TestValidateCronTaskType(t *testing.T) {
	for _, tt := range SupportedCronTaskTypes {
		if err := ValidateCronTaskType(tt); err != nil {
			t.Errorf("合法任务类型被拒绝：%s（%v）", tt, err)
		}
	}
	for _, tt := range []string{"", "unknown_task", "stock_analysis; DROP TABLE cron_tasks"} {
		if err := ValidateCronTaskType(tt); err == nil {
			t.Errorf("非法任务类型未被拒绝：%q", tt)
		}
	}
}

// TestValidateCronTaskReferences 验证任务参数引用的归属校验。
func TestValidateCronTaskReferences(t *testing.T) {
	origDao := db.Dao
	defer func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	db.Init(t.TempDir() + "/cron_guard.db")

	// 注意：本仓库使用的 GORM v1.31.2 中 AutoMigrate 返回 error（不是 *DB），
	// 不能写成 .AutoMigrate(...).Error —— 那是接口上的 Error() 方法值。
	if err := db.Dao.AutoMigrate(&models.PromptTemplate{}, &data.AIConfig{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	// 用户 1 的私有资源
	mine := models.PromptTemplate{UserID: 1, Name: "我的模板", Content: "c", Type: "t"}
	if err := db.Dao.Create(&mine).Error; err != nil {
		t.Fatalf("插入模板失败: %v", err)
	}
	mineCfg := data.AIConfig{UserID: 1, Name: "我的模型", BaseUrl: "https://x", ApiKey: "k"}
	if err := db.Dao.Create(&mineCfg).Error; err != nil {
		t.Fatalf("插入 AI 配置失败: %v", err)
	}
	// 用户 2 的私有资源
	other := models.PromptTemplate{UserID: 2, Name: "他人模板", Content: "c", Type: "t"}
	if err := db.Dao.Create(&other).Error; err != nil {
		t.Fatalf("插入模板失败: %v", err)
	}
	otherCfg := data.AIConfig{UserID: 2, Name: "他人模型", BaseUrl: "https://y", ApiKey: "k"}
	if err := db.Dao.Create(&otherCfg).Error; err != nil {
		t.Fatalf("插入 AI 配置失败: %v", err)
	}
	// 全局资源（user_id=0）
	global := models.PromptTemplate{UserID: 0, Name: "公共模板", Content: "c", Type: "t"}
	if err := db.Dao.Create(&global).Error; err != nil {
		t.Fatalf("插入模板失败: %v", err)
	}

	// 引用自己的资源 → 放行
	if err := ValidateCronTaskReferences(`{"promptId":`+itoa(mine.ID)+`,"aiConfigId":`+itoa(int(mineCfg.ID))+`}`, 1); err != nil {
		t.Errorf("引用本人资源被拒：%v", err)
	}
	// 引用全局资源 → 放行
	if err := ValidateCronTaskReferences(`{"promptId":`+itoa(global.ID)+`}`, 1); err != nil {
		t.Errorf("引用全局资源被拒：%v", err)
	}
	// 引用他人资源 → 拒绝
	if err := ValidateCronTaskReferences(`{"promptId":`+itoa(other.ID)+`}`, 1); err == nil {
		t.Error("引用他人提示词模板未被拒绝")
	}
	if err := ValidateCronTaskReferences(`{"aiConfigId":`+itoa(int(otherCfg.ID))+`}`, 1); err == nil {
		t.Error("引用他人 AI 配置未被拒绝")
	}
	// 桌面端（userID=0）不校验
	if err := ValidateCronTaskReferences(`{"promptId":`+itoa(other.ID)+`}`, 0); err != nil {
		t.Errorf("桌面端被误判越权：%v", err)
	}
	// 参数非法 JSON → 报错
	if err := ValidateCronTaskReferences(`{not json`, 1); err == nil {
		t.Error("非法 JSON 未被拒绝")
	}
}

func itoa(i int) string {
	return strconv.Itoa(i)
}

// TestCronTaskTypeDispatchMatchesWhitelist 固化「类型白名单 ⟺ 执行器分支」不变量。
//
// 缺陷复盘：daily_review / morning_strategy / recommend_backtest 三种任务
// 既被桌面端 app.go 与 Web scheduler 注册进 cron_tasks，又在 014 批次的类型白名单里
// 登记（可创建），但 executeTaskByType 漏了对应分支 ——
// 结果是任务能被创建、能按时触发，却在每次执行时报「未知任务类型」而全部失败。
//
// 本测试用 AST 解析 cron_task_api.go，抽取 executeTaskByType 的 switch 分支，
// 与 SupportedCronTaskTypes 双向比对：任一侧漏项都会失败。
func TestCronTaskTypeDispatchMatchesWhitelist(t *testing.T) {
	dispatched := parseCronTaskDispatchTypes(t)

	for _, tt := range SupportedCronTaskTypes {
		if !dispatched[tt] {
			t.Errorf("任务类型 %q 在白名单中可创建，但 executeTaskByType 没有对应分支（触发后必然报「未知任务类型」）", tt)
		}
	}
	for tt := range dispatched {
		if !contains(SupportedCronTaskTypes, tt) {
			t.Errorf("executeTaskByType 有分支 %q，但它不在类型白名单中（无法被创建，等于死代码）", tt)
		}
	}
}

// TestGetTaskTypesWithinWhitelist 验证 UI 暴露的任务类型都在白名单内，
// 避免用户在下拉框里选到一个创建时会被拒绝的类型。
func TestGetTaskTypesWithinWhitelist(t *testing.T) {
	for _, tt := range NewCronTaskApi().GetTaskTypes() {
		if err := ValidateCronTaskType(tt.A); err != nil {
			t.Errorf("UI 暴露的任务类型 %q（%s）不在白名单内：%v", tt.A, tt.B, err)
		}
	}
}

// parseCronTaskDispatchTypes 解析 cron_task_api.go，抽取 executeTaskByType 中
// switch 的全部 case 分支类型名。
func parseCronTaskDispatchTypes(t *testing.T) map[string]bool {
	t.Helper()

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "cron_task_api.go", nil, 0)
	if err != nil {
		t.Fatalf("解析 cron_task_api.go 失败：%v", err)
	}

	types := map[string]bool{}
	found := false
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "executeTaskByType" {
			continue
		}
		found = true
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			sw, ok := n.(*ast.SwitchStmt)
			if !ok {
				return true
			}
			for _, stmt := range sw.Body.List {
				cc, ok := stmt.(*ast.CaseClause)
				if !ok {
					continue
				}
				for _, expr := range cc.List {
					lit, ok := expr.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					types[strings.Trim(lit.Value, `"`)] = true
				}
			}
			return false
		})
	}
	if !found {
		t.Fatal("未找到 executeTaskByType 函数，源码结构可能已变更")
	}
	if len(types) == 0 {
		t.Fatal("executeTaskByType 未解析到任何 case 分支")
	}
	return types
}

func contains(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}
