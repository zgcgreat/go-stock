package agent

import (
	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"net"
	"strconv"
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
