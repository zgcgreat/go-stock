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

// 025 批次 F4/F5：OKX 信号交易流水的用户隔离守卫。
//
// 背景
// ----
// signal_trade_record 是**用户私有**数据（Web 端按 user_id 过滤，
// 见 okx_signal_trade.go GetSignalTradePage）。但此前有两处漏改：
//
//	D-3a okxTPSLCloseRecord 构造止盈止损平仓流水时**不设 UserID** → 落 user_id=0
//	     → Web 用户永远看不到自己的平仓流水（读路径过滤 user_id = ?）。
//	     修复：新增 okxTPSLOwnerUserID 从开仓流水反查归属，
//	           平仓记录带上该 userID。
//
//	D-3b okxSignalEntriesToday（单日开仓上限）**不带 user_id 条件**
//	     → A 用户开仓会占满 B 用户的每日额度，把 B 的信号全部拦掉。
//	     修复：补 userID 参数与 user_id 条件，与同文件的 okxSwapCountToday 口径一致。
//
// 本守卫把这两条约束固化为机器判据（静态 + 行为双层）。

// setupOkxIsolationDB025 建独立测试库并接管 db.Dao。
func setupOkxIsolationDB025(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "okx025.db")
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := d.AutoMigrate(&models.SignalTradeRecord{}); err != nil {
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

// TestOkxSignalEntriesTodayUserScoped 行为验证（D-3b）：
// 单日开仓笔数必须按用户隔离 —— A 的开仓不计入 B 的额度。
func TestOkxSignalEntriesTodayUserScoped(t *testing.T) {
	d := setupOkxIsolationDB025(t)

	// A 用户（user_id=7）在该合约今日成功开仓 2 笔
	now := timeNowMillisForTest()
	for i := 0; i < 2; i++ {
		row := models.SignalTradeRecord{
			UserID: 7, Code: "ok:BTC-USDT", InstId: "BTC-USDT-SWAP",
			Family: "buysell", Status: "success", Env: "模拟盘", At: now,
		}
		if err := d.Create(&row).Error; err != nil {
			t.Fatalf("造数失败: %v", err)
		}
	}

	// A 用户看到 2 笔
	if got := okxSignalEntriesToday(true, "BTC-USDT-SWAP", 7); got != 2 {
		t.Fatalf("用户 7 的当日开仓笔数应为 2，实际 %d", got)
	}
	// B 用户（user_id=8）应为 0 —— A 的开仓不能占满 B 的额度
	if got := okxSignalEntriesToday(true, "BTC-USDT-SWAP", 8); got != 0 {
		t.Fatalf("用户 8 的当日开仓笔数应为 0（A 的开仓不应计入），实际 %d", got)
	}
	// 桌面语义（userID=0）→ 不过滤，看到全部
	if got := okxSignalEntriesToday(true, "BTC-USDT-SWAP", 0); got != 2 {
		t.Fatalf("桌面端应看到全部 2 笔，实际 %d", got)
	}
}

// TestOkxTPSLOwnerUserIDReverseLookup 行为验证（D-3a）：
// 归属反查必须从开仓流水取到正确的 user_id。
func TestOkxTPSLOwnerUserIDReverseLookup(t *testing.T) {
	d := setupOkxIsolationDB025(t)

	now := timeNowMillisForTest()
	// 先落一笔 user_id=5 的成功开仓
	if err := d.Create(&models.SignalTradeRecord{
		UserID: 5, Code: "ok:ETH-USDT", InstId: "ETH-USDT-SWAP",
		Family: "buysell", Status: "success", Env: "模拟盘", At: now,
	}).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	// 再落一笔 user_id=9 的、At 更晚的开仓 → 反查应取最新那笔
	if err := d.Create(&models.SignalTradeRecord{
		UserID: 9, Code: "ok:ETH-USDT", InstId: "ETH-USDT-SWAP",
		Family: "buysell", Status: "success", Env: "模拟盘", At: now + 1000,
	}).Error; err != nil {
		t.Fatalf("造数失败: %v", err)
	}

	if got := okxTPSLOwnerUserID(true, "ETH-USDT-SWAP"); got != 9 {
		t.Fatalf("应反查到最近开仓的归属 9，实际 %d", got)
	}
	// 查不到（无开仓背书）→ 0（桌面语义）
	if got := okxTPSLOwnerUserID(true, "NOT-EXIST-SWAP"); got != 0 {
		t.Fatalf("无开仓背书时应返回 0，实际 %d", got)
	}
}

// TestOkxTPSLCloseRecordCarriesUserID 行为验证（D-3a）：
// 平仓流水必须带上归属 —— 否则 Web 用户看不到自己的止盈止损记录。
func TestOkxTPSLCloseRecordCarriesUserID(t *testing.T) {
	setupOkxIsolationDB025(t)

	pos := OKXPosition{InstId: "BTC-USDT-SWAP", PosSide: "long", Pos: "2", MarkPx: "60000"}
	rec := okxTPSLCloseRecord(true, pos, "止盈", 12.5, 10.0, 42)
	if rec.UserID != 42 {
		t.Fatalf("平仓流水归属应为 42，实际 %d", rec.UserID)
	}
	if rec.Family != "tpsl" {
		t.Fatalf("family 应为 tpsl，实际 %q", rec.Family)
	}
}

// TestOkxUserScopeStaticGuard 静态守卫：两处修复点必须在源码里保持。
func TestOkxUserScopeStaticGuard(t *testing.T) {
	regime := readSourceForTest(t, "okx_signal_regime.go")
	tpsl := readSourceForTest(t, "okx_tpsl_monitor.go")
	trade := readSourceForTest(t, "okx_signal_trade.go")

	// D-3b：okxSignalEntriesToday 必须带 userID 参数且条件里有 user_id
	fnStart := strings.Index(regime, "func okxSignalEntriesToday(")
	if fnStart < 0 {
		t.Fatalf("未找到 okxSignalEntriesToday")
	}
	fnEnd := strings.Index(regime[fnStart:], "\n}")
	if fnEnd < 0 {
		t.Fatalf("okxSignalEntriesToday 函数体未闭合")
	}
	fnBody := regime[fnStart : fnStart+fnEnd]

	if !strings.Contains(fnBody, "userID uint") {
		t.Errorf("okxSignalEntriesToday 必须带 userID 参数（单日开仓上限是本用户额度）")
	}
	if !strings.Contains(fnBody, `Where("user_id = ?", userID)`) {
		t.Errorf("okxSignalEntriesToday 必须按 user_id 过滤，否则 A 用户占满 B 用户额度")
	}

	// 调用点必须传 userID
	if !strings.Contains(trade, "okxSignalEntriesToday(simulated, instId, userID)") {
		t.Errorf("okxSignalEntriesToday 的调用点必须传 userID")
	}

	// D-3a：okxTPSLCloseRecord 必须带 userID 参数且落进记录
	closeStart := strings.Index(tpsl, "func okxTPSLCloseRecord(")
	if closeStart < 0 {
		t.Fatalf("未找到 okxTPSLCloseRecord")
	}
	closeEnd := strings.Index(tpsl[closeStart:], "\n}")
	if closeEnd < 0 {
		t.Fatalf("okxTPSLCloseRecord 函数体未闭合")
	}
	closeBody := tpsl[closeStart : closeStart+closeEnd]

	if !strings.Contains(closeBody, "userID uint") {
		t.Errorf("okxTPSLCloseRecord 必须带 userID 参数")
	}
	if !strings.Contains(closeBody, "UserID:     userID") {
		t.Errorf("okxTPSLCloseRecord 必须把 userID 落进流水记录")
	}

	// 调用点必须反查归属
	if !strings.Contains(tpsl, "okxTPSLOwnerUserID(simulated, p.InstId)") {
		t.Errorf("okxTPSLCloseRecord 的调用点必须用 okxTPSLOwnerUserID 反查归属")
	}
	// 反查函数必须存在且查的是开仓流水
	if !strings.Contains(tpsl, "func okxTPSLOwnerUserID(") {
		t.Fatalf("未找到 okxTPSLOwnerUserID")
	}
	ownerStart := strings.Index(tpsl, "func okxTPSLOwnerUserID(")
	ownerEnd := strings.Index(tpsl[ownerStart:], "\n}")
	ownerBody := tpsl[ownerStart : ownerStart+ownerEnd]
	if !strings.Contains(ownerBody, `"buysell"`) {
		t.Errorf("okxTPSLOwnerUserID 必须从开仓流水（family=buysell）反查归属")
	}
}

func readSourceForTest(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", name, err)
	}
	return string(b)
}

func timeNowMillisForTest() int64 {
	return time.Now().UnixMilli()
}
