package handlers

import (
	"encoding/json"
	"fmt"

	"go-stock/backend/logger"
	"go-stock/backend/models"
)

// ---------------------------------------------------------------------------
// 029 批次：快讯三事件 SSE 广播（013 欠账第 3 项）
//
// 桌面端 app.go:855/868/881 用 runtime.EventsEmit 广播
//   newTelegraph / newSinaNews / tradingViewNews
// 前端 market.vue:269/277/285 与 Home.vue:39 已订阅这三个名字，Web 端缺的只是生产者。
//
// 载荷 = json.Marshal(*[]models.Telegraph)，与 GET /telegraph 的 data 完全同构
// （同一模型、同一 encoder），前端 news-list 消费方零改动。
// 三源抓取函数返回的是「本次新入库的增量条目」而非全量，故仅在增量非空时广播，
// 避免空数组刷屏与前端 pop×0/unshift 空操作。
// ---------------------------------------------------------------------------

// newsEventNames 新闻源 → SSE 事件名（与桌面端 runtime.EventsEmit 的名字严格一致）。
var newsEventNames = map[string]string{
	"财联社电报": "newTelegraph",
	"新浪财经":   "newSinaNews",
	"外媒":       "tradingViewNews",
}

// BroadcastNewsIncrement 把本次抓源的新增条目广播给所有在线 SSE 连接。
// source 未知或增量为 nil/空时直接返回（不产生任何广播）。
func BroadcastNewsIncrement(source string, news *[]models.Telegraph) {
	if news == nil || len(*news) == 0 {
		return
	}
	name, ok := newsEventNames[source]
	if !ok {
		return
	}
	payload, err := json.Marshal(news)
	if err != nil {
		logger.SugaredLogger.Errorf("[NewsEvent] 快讯增量序列化失败: source=%s err=%v", source, err)
		return
	}
	BroadcastEvent(fmt.Sprintf("event: %s\ndata: %s\n\n", name, payload))
}
