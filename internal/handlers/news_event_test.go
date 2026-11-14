package handlers

import (
	"encoding/json"
	"strings"
	"testing"

	"go-stock/backend/models"
)

// 029：广播助手必须产出与前端 parseSSEBlock / news-list.vue 对齐的 SSE 帧。

func registerTestClient(t *testing.T) chan string {
	t.Helper()
	ch := make(chan string, 4)
	eventBusMu.Lock()
	eventBusClients[ch] = struct{}{}
	eventBusMu.Unlock()
	t.Cleanup(func() {
		eventBusMu.Lock()
		delete(eventBusClients, ch)
		eventBusMu.Unlock()
	})
	return ch
}

func TestNewsEventNamesMatchDesktop(t *testing.T) {
	want := map[string]string{
		"财联社电报": "newTelegraph",
		"新浪财经":   "newSinaNews",
		"外媒":       "tradingViewNews",
	}
	for src, name := range want {
		if newsEventNames[src] != name {
			t.Fatalf("source=%s 事件名应为 %s，实际 %s", src, name, newsEventNames[src])
		}
	}
	if len(newsEventNames) != len(want) {
		t.Fatalf("事件映射数量应为 %d，实际 %d", len(want), len(newsEventNames))
	}
}

func TestBroadcastNewsIncrementPayload(t *testing.T) {
	ch := registerTestClient(t)
	news := []models.Telegraph{{Title: "测试标题", Content: "测试内容", Source: "财联社电报"}}
	BroadcastNewsIncrement("财联社电报", &news)

	select {
	case msg := <-ch:
		if !strings.HasPrefix(msg, "event: newTelegraph\ndata: ") {
			t.Fatalf("SSE 帧缺少具名事件行: %q", msg)
		}
		if !strings.HasSuffix(msg, "\n\n") {
			t.Fatalf("SSE 帧缺少结束空行: %q", msg)
		}
		raw := strings.TrimSuffix(strings.TrimPrefix(msg, "event: newTelegraph\ndata: "), "\n\n")
		var decoded []map[string]any
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
			t.Fatalf("data 不是合法 JSON: %v / %q", err, raw)
		}
		if len(decoded) != 1 || decoded[0]["title"] != "测试标题" {
			t.Fatalf("载荷字段不是 camelCase（与 GET /telegraph 不同构）: %v", decoded)
		}
	default:
		t.Fatal("增量非空时应产生广播")
	}
}

func TestBroadcastNewsIncrementSkipsEmpty(t *testing.T) {
	ch := registerTestClient(t)
	BroadcastNewsIncrement("财联社电报", nil)
	empty := []models.Telegraph{}
	BroadcastNewsIncrement("财联社电报", &empty)
	BroadcastNewsIncrement("未知源", &[]models.Telegraph{{Title: "x"}})
	select {
	case msg := <-ch:
		t.Fatalf("空增量 / 未知源不应广播，实际收到: %q", msg)
	default:
	}
}
