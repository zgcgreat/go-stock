package main

import (
	"path/filepath"
	"testing"
	"time"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/models"
)

// TestSaveSignalRecordsDispatchesOKX 036：桌面端「信号落库 → OKX 自动交易派发」的确定性证据。
//
// 纪律：
// - 用 t.TempDir() 独立 SQLite，绝不碰 ./data/stock.db（app_test.go 里的既有用例会碰，故本测试
//   必须用精确 -run 单独跑，不要 go test ./... 全量）；
// - 不并行：测试会临时替换包级派发变量；
// - spy 替换的是派发入口本身，不触发真实 OKX 下单，也不需要打开自动交易开关。
func TestSaveSignalRecordsDispatchesOKX(t *testing.T) {
	origDao := db.Dao
	origDispatch := dispatchOKXSignalTrades
	defer func() {
		dispatchOKXSignalTrades = origDispatch
		if sqlDB, err := db.Dao.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = origDao
	}()

	db.Init(filepath.ToSlash(filepath.Join(t.TempDir(), "signal_dispatch_036.db")))
	// db.AutoMigrate() 不含 SignalRecord（见 backend/db/chat_memory.go），需显式建表。
	// GORM v1.31.x 的 AutoMigrate 返回 error，不是 *DB。
	if err := db.Dao.AutoMigrate(&models.SignalRecord{}); err != nil {
		t.Fatalf("建 signal_record 表失败: %v", err)
	}
	data.MigrateSignalRecordSchema()

	calls := make(chan []models.SignalRecord, 8)
	dispatchOKXSignalTrades = func(recs []models.SignalRecord) {
		calls <- append([]models.SignalRecord(nil), recs...)
	}

	app := &App{}
	rec := models.SignalRecord{
		Code:    "ok:BTC-USDT-SWAP",
		Klt:     "101",
		Family:  "buysell",
		Kind:    "buy",
		BarTime: 1735689600,
		Name:    "BTC 永续",
		Envs:    "sim",
		At:      time.Now().UnixMilli(),
	}

	// A：首次上报 → 落库返回 news → 必须派发，且 UserID 被注入为桌面语义 0。
	if got := app.SaveSignalRecords([]models.SignalRecord{rec}); got != "" {
		t.Fatalf("A 落库应返回空串，实际 %q", got)
	}
	dispatched := waitDispatch036(t, calls, true)
	if len(dispatched) != 1 {
		t.Fatalf("A 派发记录数应为 1，实际 %d", len(dispatched))
	}
	if dispatched[0].Code != rec.Code || dispatched[0].BarTime != rec.BarTime || dispatched[0].UserID != 0 {
		t.Fatalf("A 派发内容错误: %+v", dispatched[0])
	}

	// B：完全重复上报（同唯一键 + 同环境）→ news 为空 → 不派发，避免重复下单。
	if got := app.SaveSignalRecords([]models.SignalRecord{rec}); got != "" {
		t.Fatalf("B 落库应返回空串，实际 %q", got)
	}
	waitDispatch036(t, calls, false)

	// C：落库失败（表被删）→ 返回错误串且不派发；落库失败不影响返回值语义。
	if err := db.Dao.Exec("DROP TABLE signal_record").Error; err != nil {
		t.Fatalf("C 准备失败: %v", err)
	}
	if got := app.SaveSignalRecords([]models.SignalRecord{rec}); got == "" {
		t.Fatal("C 落库失败应返回错误信息")
	}
	waitDispatch036(t, calls, false)
}

// waitDispatch036 等待异步派发；want=false 时确认窗口内没有任何调用。
func waitDispatch036(t *testing.T, ch chan []models.SignalRecord, want bool) []models.SignalRecord {
	t.Helper()
	if !want {
		select {
		case recs := <-ch:
			t.Fatalf("不应派发，却收到 %d 条: %+v", len(recs), recs)
		case <-time.After(400 * time.Millisecond):
			return nil
		}
	}
	select {
	case recs := <-ch:
		return recs
	case <-time.After(3 * time.Second):
		t.Fatal("3s 内未收到派发调用")
		return nil
	}
}
