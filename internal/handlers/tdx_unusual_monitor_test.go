package handlers

// 039 批次：通达信异动 Web 推送调度器测试。
// 覆盖：A 股代码识别、通知文案截断、按用户 SSE 定点广播、开关用户查询（临时库）。

import (
	"strings"
	"testing"

	"github.com/bensema/gotdx/proto"
	"github.com/bensema/gotdx/types"

	"go-stock/backend/data"
	"go-stock/backend/db"
)

func TestIsTdxAShare(t *testing.T) {
	cases := []struct {
		market uint8
		code   string
		want   bool
	}{
		{uint8(types.MarketSH), "600519", true},
		{uint8(types.MarketSH), "688981", true},
		{uint8(types.MarketSH), "000001", false}, // 平安银行属深市
		{uint8(types.MarketSZ), "000001", true},
		{uint8(types.MarketSZ), "300750", true},
		{uint8(types.MarketSZ), "600519", false},
		{uint8(types.MarketSH), "60051", false},   // 位数不足
		{uint8(types.MarketSH), "60051A", false},  // 非数字
		{uint8(types.MarketSH), "930599", false},  // 中证指数非个股
		{uint8(types.MarketSH), "100DJIA", false}, // 海外指数
	}
	for _, tt := range cases {
		if got := isTdxAShare(tt.market, tt.code); got != tt.want {
			t.Errorf("isTdxAShare(market=%d, code=%s) = %v, want %v", tt.market, tt.code, got, tt.want)
		}
	}
}

func TestTdxUnusualNotificationTruncates(t *testing.T) {
	items := make([]proto.UnusualData, 0, tdxUnusualPreview+2)
	for i := 0; i < tdxUnusualPreview+2; i++ {
		items = append(items, proto.UnusualData{
			Time: "10:30:00", Code: "600519", Desc: "急速拉升", Value: "1.23%",
		})
	}
	text := tdxUnusualNotification(items)
	if got := strings.Count(text, "600519"); got != tdxUnusualPreview {
		t.Fatalf("expected %d preview entries, got %d: %s", tdxUnusualPreview, got, text)
	}
	if !strings.Contains(text, "另有 2 条异动") {
		t.Fatalf("missing overflow hint: %s", text)
	}
}

func TestTdxUnusualNotificationEmptyValue(t *testing.T) {
	text := tdxUnusualNotification([]proto.UnusualData{{Time: "10:30:00", Code: "000001", Desc: "有大买盘"}})
	want := "10:30:00 000001 有大买盘"
	if strings.TrimSpace(text) != want {
		t.Fatalf("expected %q, got %q", want, text)
	}
}

func TestBroadcastEventToUserIsolation(t *testing.T) {
	chA := make(chan string, 1)
	chB := make(chan string, 1)
	eventBusMu.Lock()
	eventBusClientUsers[chA] = 101
	eventBusClientUsers[chB] = 202
	eventBusMu.Unlock()
	defer func() {
		eventBusMu.Lock()
		delete(eventBusClientUsers, chA)
		delete(eventBusClientUsers, chB)
		eventBusMu.Unlock()
	}()

	BroadcastEventToUser(101, "event: newsPush\ndata: {}\n\n")
	select {
	case msg := <-chA:
		if !strings.Contains(msg, "newsPush") {
			t.Fatalf("unexpected payload: %s", msg)
		}
	default:
		t.Fatal("user 101 connection should receive the message")
	}
	select {
	case msg := <-chB:
		t.Fatalf("user 202 must NOT receive user-101 push, got: %s", msg)
	default:
		// 正确：未开启用户零投递
	}
}

func TestTdxUnusualCollectBaseline(t *testing.T) {
	// 基线扫描（首次 initialized=false）不产生 fresh；第二轮起才开始收集。
	m := &tdxUnusualMonitor{}
	page := make([]proto.UnusualData, tdxUnusualPageSize) // 满页 → 继续翻页
	fetch := func(market uint8, start, count uint32) ([]proto.UnusualData, error) {
		return page, nil
	}
	fresh, errs := m.collect("2026-11-22", fetch)
	if len(fresh) != 0 {
		t.Fatalf("baseline scan must not emit fresh items, got %d", len(fresh))
	}
	if len(errs) == 0 {
		t.Fatal("full paging must hit max-pages warning")
	}
	if !strings.Contains(errs[0].Error(), "分页达到本轮上限") {
		t.Fatalf("unexpected error: %v", errs[0])
	}
}

func TestEnabledTdxUnusualUsers(t *testing.T) {
	// 临时独立库：两个用户，仅一个开启开关。
	// Windows 下 SQLite 文件被占用会让 t.TempDir 清理失败，必须显式 Close 并恢复全局 Dao。
	origDao := db.Dao
	defer func() {
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()
	db.Init(t.TempDir() + "/tdx-unusual-users.db")
	if err := db.Dao.AutoMigrate(&data.Settings{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	rows := []data.Settings{
		{UserID: 11, TdxUnusualNotify: true},
		{UserID: 22, TdxUnusualNotify: false},
	}
	for i := range rows {
		if err := db.Dao.Create(&rows[i]).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	uids := enabledTdxUnusualUsers()
	if len(uids) != 1 || uids[0] != 11 {
		t.Fatalf("expected [11], got %v", uids)
	}
}
