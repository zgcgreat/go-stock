package handlers

// 039 批次（037 欠账收口）：通达信异动监控 Web 端推送调度器。
//
// 桌面端对应 app_tdx_unusual_monitor.go（30s cron + runtime.EventsEmit "newsPush"），
// Web 端由本调度器等价实现：30s ticker + data.IsTradingTime 门控 + 按用户 SSE 定点广播。
// 前端 App.vue 已订阅 newsPush（EventsOn 经 wails-bridge Web 分支自动走 SSE），零前端改动。
//
// 隔离口径：「是否开启异动通知」是用户私有偏好（settings.tdx_unusual_notify 按用户存储），
// 异动数据本身是公开市场数据——因此扫描游标全局共享一份（游标/基线与用户无关），
// 广播只发给开启开关用户的 SSE 连接，未开启用户不收到任何 newsPush。

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/logger"

	"github.com/bensema/gotdx/proto"
	"github.com/bensema/gotdx/types"
)

const (
	tdxUnusualPageSize = 600
	tdxUnusualMaxPages = 20
	tdxUnusualPreview  = 8
)

// tdxUnusualCST 东八区固定时区：交易时段判定与日期游标均按 A 股本地时间。
var tdxUnusualCST = time.FixedZone("CST", 8*60*60)

type unusualCursor struct {
	next        uint32
	initialized bool
}

type tdxUnusualMonitor struct {
	mu                sync.Mutex
	generation        atomic.Uint64
	appliedGeneration uint64
	date              string
	markets           map[uint8]*unusualCursor
}

type unusualFetcher func(market uint8, start, count uint32) ([]proto.UnusualData, error)

func (m *tdxUnusualMonitor) reset() {
	m.generation.Add(1)
}

// collect runs with m.mu held; the first complete scan establishes a baseline.
func (m *tdxUnusualMonitor) collect(date string, fetch unusualFetcher) ([]proto.UnusualData, []error) {
	generation := m.generation.Load()
	if m.date != date || m.appliedGeneration != generation {
		m.date = date
		m.appliedGeneration = generation
		m.markets = make(map[uint8]*unusualCursor)
	}
	var fresh []proto.UnusualData
	var errs []error
	// 041 上游同步：加入北交所（MarketBJ）异动采集。
	for _, market := range []uint8{uint8(types.MarketSH), uint8(types.MarketSZ), uint8(types.MarketBJ)} {
		state := m.markets[market]
		if state == nil {
			state = &unusualCursor{}
			m.markets[market] = state
		}
		for page := 0; page < tdxUnusualMaxPages; page++ {
			items, err := fetch(market, state.next, tdxUnusualPageSize)
			if err != nil {
				errs = append(errs, fmt.Errorf("market=%d offset=%d: %w", market, state.next, err))
				break
			}
			if state.initialized {
				for _, item := range items {
					if isTdxAShare(market, item.Code) && item.Market == uint16(market) &&
						item.Desc != "" && item.Time != "" {
						fresh = append(fresh, item)
					}
				}
			}
			state.next += uint32(len(items))
			if len(items) < tdxUnusualPageSize {
				state.initialized = true
				break
			}
			if page == tdxUnusualMaxPages-1 {
				errs = append(errs, fmt.Errorf("market=%d 异动分页达到本轮上限，后续继续读取", market))
			}
		}
	}
	return fresh, errs
}

func isTdxAShare(market uint8, code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return false
		}
	}
	if market == uint8(types.MarketSH) {
		return strings.HasPrefix(code, "600") || strings.HasPrefix(code, "601") ||
			strings.HasPrefix(code, "603") || strings.HasPrefix(code, "605") ||
			strings.HasPrefix(code, "688") || strings.HasPrefix(code, "689")
	}
	if market == uint8(types.MarketSZ) {
		return strings.HasPrefix(code, "000") || strings.HasPrefix(code, "001") ||
			strings.HasPrefix(code, "002") || strings.HasPrefix(code, "003") ||
			strings.HasPrefix(code, "300") || strings.HasPrefix(code, "301")
	}
	// 041 上游同步：北交所（43/82/83/87/88/92 开头）。
	if market == uint8(types.MarketBJ) {
		return strings.HasPrefix(code, "43") || strings.HasPrefix(code, "82") ||
			strings.HasPrefix(code, "83") || strings.HasPrefix(code, "87") ||
			strings.HasPrefix(code, "88") || strings.HasPrefix(code, "92")
	}
	return false
}

func tdxUnusualNotification(items []proto.UnusualData) string {
	var parts []string
	for i, item := range items {
		if i >= tdxUnusualPreview {
			break
		}
		detail := fmt.Sprintf("%s %s %s", item.Time, item.Code, item.Desc)
		if item.Value != "" {
			detail += " " + item.Value
		}
		parts = append(parts, detail)
	}
	text := strings.Join(parts, "；")
	if len(items) > tdxUnusualPreview {
		text += fmt.Sprintf("；另有 %d 条异动", len(items)-tdxUnusualPreview)
	}
	return text
}

// tdxUnusualMon 进程级共享监控状态（异动为公开市场数据，游标全局一份）。
var tdxUnusualMon tdxUnusualMonitor

var tdxUnusualStarted atomic.Bool

// StartTdxUnusualMonitor 启动异动轮询循环（server.Start 调用，进程级幂等单例）。
func StartTdxUnusualMonitor() {
	if !tdxUnusualStarted.CompareAndSwap(false, true) {
		return
	}
	go tdxUnusualPollLoop()
}

// tdxUnusualPollLoop 30s 节拍轮询（对齐桌面端 cron "@every 30s"）。
func tdxUnusualPollLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		pollTdxUnusual()
	}
}

// enabledTdxUnusualUsers 当前开启异动通知的用户列表（settings 按用户隔离）。
func enabledTdxUnusualUsers() []uint {
	var uids []uint
	if err := db.Dao.Model(&data.Settings{}).
		Where("tdx_unusual_notify = ?", true).
		Pluck("user_id", &uids).Error; err != nil {
		logger.SugaredLogger.Errorf("读取通达信异动通知设置失败: %v", err)
		return nil
	}
	return uids
}

func pollTdxUnusual() {
	m := &tdxUnusualMon
	if !m.mu.TryLock() {
		return
	}
	defer m.mu.Unlock()
	now := time.Now().In(tdxUnusualCST)
	if !data.IsTradingTime(now) {
		return
	}
	// 041：采集与落库不依赖"是否有人开启通知"——看板需要持续数据源。
	// 推送仍按用户开关（见下方 uids 复查）。
	uids := enabledTdxUnusualUsers()
	generation := m.generation.Load()
	items, errs := m.collect(now.Format("2006-01-02"), data.NewTdxKLineApi().GetStockUnusual)
	for _, err := range errs {
		logger.SugaredLogger.Warnf("通达信异动通知: %v", err)
	}
	if len(items) == 0 || generation != m.generation.Load() {
		return
	}
	// 041：异动事件落库（公开市场数据，供统计看板/AI 工具回查）；与用户开关无关。
	inputs := make([]data.TdxUnusualEventInput, 0, len(items))
	for _, item := range items {
		inputs = append(inputs, data.TdxUnusualEventInput{
			ChangeTime: item.Time,
			Market:     int(item.Market),
			StockCode:  item.Code,
			TypeName:   item.Desc,
			Value:      item.Value,
		})
	}
	data.SaveTdxUnusualEvents(inputs)
	if len(uids) == 0 {
		return // 无人开启通知：已完成落库，跳过推送
	}
	payload, err := json.Marshal(map[string]any{
		"time":    fmt.Sprintf("通达信异动（%d条）", len(items)),
		"isRed":   false,
		"source":  "通达信",
		"content": tdxUnusualNotification(items),
	})
	if err != nil {
		logger.SugaredLogger.Errorf("通达信异动通知载荷序列化失败: %v", err)
		return
	}
	msg := fmt.Sprintf("event: newsPush\ndata: %s\n\n", payload)
	for _, uid := range uids {
		// 广播前复查开关：抓取耗时窗口内用户可能已关闭，避免打扰。
		var n int64
		if err := db.Dao.Model(&data.Settings{}).
			Where("user_id = ? AND tdx_unusual_notify = ?", uid, true).
			Count(&n).Error; err != nil || n == 0 {
			continue
		}
		BroadcastEventToUser(uid, msg)
	}
}
