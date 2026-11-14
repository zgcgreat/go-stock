package data

import (
	"sync"
	"testing"
	"time"
)

// 029：节流必须按 source 分键且进程级并发安全。
// 不触碰 DB（本包既有测试有直连生产库的历史，勿效仿）。

func TestShouldFetchNewsPerSource(t *testing.T) {
	ResetNewsFetchThrottle()

	if !ShouldFetchNews("财联社电报") {
		t.Fatal("首次抓源应放行")
	}
	if ShouldFetchNews("财联社电报") {
		t.Fatal("同一 source 在 60s 内应被节流")
	}
	if !ShouldFetchNews("新浪财经") {
		t.Fatal("不同 source 不应互相干扰（不能照抄桌面全局单例）")
	}
	if !ShouldFetchNews("外媒") {
		t.Fatal("外媒应有独立节流键")
	}
	if ShouldFetchNews("新浪财经") {
		t.Fatal("新浪财经第二次应被节流")
	}
}

func TestNewsFetchThrottleInterval(t *testing.T) {
	if NewsFetchThrottleInterval != 60*time.Second {
		t.Fatalf("节流间隔应为 60s，实际 %v", NewsFetchThrottleInterval)
	}
}

func TestShouldFetchNewsConcurrent(t *testing.T) {
	ResetNewsFetchThrottle()
	const n = 50
	var wg sync.WaitGroup
	allowed := make(chan int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ShouldFetchNews("并发源") {
				allowed <- 1
			}
		}()
	}
	wg.Wait()
	close(allowed)
	count := 0
	for range allowed {
		count++
	}
	if count != 1 {
		t.Fatalf("并发下同一 source 应恰好放行 1 次，实际 %d 次", count)
	}
}

func TestResetNewsFetchThrottle(t *testing.T) {
	if !ShouldFetchNews("重置源") {
		t.Fatal("首次应放行")
	}
	if ShouldFetchNews("重置源") {
		t.Fatal("第二次应被节流")
	}
	ResetNewsFetchThrottle()
	if !ShouldFetchNews("重置源") {
		t.Fatal("重置后应重新放行")
	}
}
