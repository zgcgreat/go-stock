package data

import (
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// 029 批次：快讯抓源节流（013 欠账第 1 项）
//
// 背景：market.vue 每 10s 调 ReFlesh 三源，Web 端 RefreshTelegraphList 每请求
// 直接抓源 → 18 次/分钟外网请求 + SQLite 单写者写库压力。桌面端 app.go:2818-2844
// 已有 60s 节流，但它是「全局单例、一次放行三源」；Web 端按 source 单源抓，
// 照抄会导致「点过外媒后 60s 内点财联社被误拦」，故本实现按 source 分键。
//
// 数据定性：telegraphs 是共享型全局单表（无 user_id），所有用户看到同一份快讯
// ⇒ 节流键是 source + 进程级全局，不按用户。
// 桌面端使用自己的 telegraphShouldRefetch，不调用本函数 ⇒ 桌面端零影响。
// ---------------------------------------------------------------------------

// NewsFetchThrottleInterval 同一新闻源两次抓源的最小间隔。
const NewsFetchThrottleInterval = 60 * time.Second

var (
	newsFetchMu       sync.Mutex
	newsFetchLastTime = make(map[string]time.Time)
)

// ShouldFetchNews 判断某新闻源本次是否允许抓源。
// 返回 false 时调用方应跳过抓源，但仍照常读 DB 返回数据（节流只挡「抓」，不挡「读」）。
func ShouldFetchNews(source string) bool {
	newsFetchMu.Lock()
	defer newsFetchMu.Unlock()

	now := time.Now()
	if last, ok := newsFetchLastTime[source]; ok && now.Sub(last) < NewsFetchThrottleInterval {
		return false
	}
	newsFetchLastTime[source] = now
	return true
}

// ResetNewsFetchThrottle 清空节流状态，仅供测试与验收脚本使用（生产路径不调用）。
func ResetNewsFetchThrottle() {
	newsFetchMu.Lock()
	defer newsFetchMu.Unlock()
	newsFetchLastTime = make(map[string]time.Time)
}
