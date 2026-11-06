package data

/**
 * 016 方案 C：全市场扫描命中结果环形缓冲的单测。
 *
 * 只测进程内缓冲语义，不启动真实扫描（StartMarketSignalScan 会拉 TDX 行情），
 * 因此用 beginBatch/appendHit 这两个生产路径上的方法直接驱动全局单例。
 * 测试之间不并行，避免共享单例互相干扰。
 */
import (
	"encoding/json"
	"fmt"
	"testing"
)

func resetMarketScanBufferForTest(t *testing.T) *marketSignalScanner {
	t.Helper()
	s := marketSignalScannerInst
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = false
	s.cancel = nil
	s.progress = MarketSignalScanProgress{}
	s.hitBuf = make([]MarketSignalHit, marketScanHitBufferLimit)
	s.hitHead = 0
	s.hitCount = 0
	s.hitTotal = 0
	return s
}

func testHit(i int) MarketSignalHit {
	return MarketSignalHit{
		Code: fmt.Sprintf("C%05d", i),
		Kind: "buy",
		Time: int64(1000 + i),
		Name: fmt.Sprintf("stock-%d", i),
	}
}

func TestMarketScanHitBufferReplayInOrder(t *testing.T) {
	s := resetMarketScanBufferForTest(t)
	s.beginBatch()
	wantBatch := s.progress.BatchID
	if wantBatch == "" {
		t.Fatal("beginBatch 未生成批次 ID")
	}
	for i := 0; i < 3; i++ {
		s.appendHit(testHit(i))
	}

	got := GetMarketSignalScanHits()
	if got.BatchID != wantBatch {
		t.Fatalf("回放批次不一致: got=%q want=%q", got.BatchID, wantBatch)
	}
	if got.StartedAt != s.progress.StartedAt {
		t.Fatalf("回放 startedAt 不一致: got=%d want=%d", got.StartedAt, s.progress.StartedAt)
	}
	if len(got.Hits) != 3 {
		t.Fatalf("回放条数错误: got=%d want=3", len(got.Hits))
	}
	for i, h := range got.Hits {
		if h.Code != testHit(i).Code || h.Time != testHit(i).Time {
			t.Fatalf("第 %d 条命中保序失败: %+v", i, h)
		}
	}
	if got.Truncated || got.Total != 3 {
		t.Fatalf("未溢出时 truncated/total 错误: truncated=%v total=%d", got.Truncated, got.Total)
	}
	if GetMarketSignalScanStatus().Hits != 3 {
		t.Fatalf("progress.Hits 未与缓冲同步: got=%d want=3", GetMarketSignalScanStatus().Hits)
	}
}

func TestMarketScanHitBufferNewBatchClears(t *testing.T) {
	s := resetMarketScanBufferForTest(t)
	s.beginBatch()
	firstBatch := s.progress.BatchID
	s.appendHit(testHit(1))
	if len(GetMarketSignalScanHits().Hits) != 1 {
		t.Fatal("前置条件失败：首批次未写入命中")
	}

	s.mu.Lock()
	s.beginBatch()
	s.mu.Unlock()

	got := GetMarketSignalScanHits()
	if got.BatchID == firstBatch || got.BatchID == "" {
		t.Fatalf("新批次 ID 未刷新: got=%q first=%q", got.BatchID, firstBatch)
	}
	if len(got.Hits) != 0 || got.Total != 0 || got.Truncated {
		t.Fatalf("新批次未清空缓冲: hits=%d total=%d truncated=%v", len(got.Hits), got.Total, got.Truncated)
	}
	if GetMarketSignalScanStatus().Hits != 0 {
		t.Fatal("新批次未清零 progress.Hits")
	}
}

func TestMarketScanHitBufferOverflowKeepsNewest(t *testing.T) {
	s := resetMarketScanBufferForTest(t)
	s.beginBatch()
	n := marketScanHitBufferLimit + 7
	for i := 0; i < n; i++ {
		s.appendHit(testHit(i))
	}

	got := GetMarketSignalScanHits()
	if len(got.Hits) != marketScanHitBufferLimit {
		t.Fatalf("溢出后应保留上限条数: got=%d want=%d", len(got.Hits), marketScanHitBufferLimit)
	}
	if !got.Truncated {
		t.Fatal("溢出后 truncated 必须为 true")
	}
	if got.Total != n {
		t.Fatalf("total 应统计累计命中: got=%d want=%d", got.Total, n)
	}
	if got.Hits[0].Code != testHit(7).Code {
		t.Fatalf("最旧一条应为第 7 条: got=%s want=%s", got.Hits[0].Code, testHit(7).Code)
	}
	wantLast := testHit(n - 1).Code
	if got.Hits[len(got.Hits)-1].Code != wantLast {
		t.Fatalf("最新一条应为最后写入: got=%s want=%s", got.Hits[len(got.Hits)-1].Code, wantLast)
	}
}

func TestMarketScanHitBufferReturnsIndependentCopy(t *testing.T) {
	s := resetMarketScanBufferForTest(t)
	s.beginBatch()
	s.appendHit(testHit(0))

	got := GetMarketSignalScanHits()
	got.Hits[0].Code = "MUTATED"
	got.Hits[0].Name = "MUTATED"

	again := GetMarketSignalScanHits()
	if again.Hits[0].Code != testHit(0).Code || again.Hits[0].Name != testHit(0).Name {
		t.Fatalf("返回值未与内部缓冲隔离: %+v", again.Hits[0])
	}
}

func TestMarketScanHitBufferJSONContract(t *testing.T) {
	s := resetMarketScanBufferForTest(t)
	s.beginBatch()
	s.appendHit(testHit(0))

	b, err := json.Marshal(GetMarketSignalScanHits())
	if err != nil {
		t.Fatalf("快照序列化失败: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("快照反序列化失败: %v", err)
	}
	// 前端 hydrateHits 依赖这些字段名；改名会让回放静默失效（016 铁律：能力可达而非文件同步）
	for _, k := range []string{"batchId", "startedAt", "hits", "truncated", "total"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("快照缺少字段 %q: %s", k, b)
		}
	}
	var hits []MarketSignalHit
	if err := json.Unmarshal(m["hits"], &hits); err != nil {
		t.Fatalf("hits 必须是数组: %v", err)
	}
	if len(hits) != 1 || hits[0].Code != testHit(0).Code {
		t.Fatalf("hits 内容错误: %+v", hits)
	}
}

func TestMarketScanHitBufferEmptySnapshotShape(t *testing.T) {
	s := resetMarketScanBufferForTest(t)
	s.beginBatch()
	got := GetMarketSignalScanHits()
	if got.Hits == nil || len(got.Hits) != 0 {
		t.Fatalf("空快照 hits 应为非 nil 空数组，避免 JSON 序列化成 null: %+v", got.Hits)
	}
	if got.Truncated || got.Total != 0 {
		t.Fatalf("空快照标记错误: truncated=%v total=%d", got.Truncated, got.Total)
	}
}
