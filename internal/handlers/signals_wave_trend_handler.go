package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
	signalapi "go-stock/backend/data/signal"
)

// 048 上游同步：WaveTrend(10,21,4) 极值全市场扫描的 Web 端接线。
//
// 口径与 017 批次 MASS 全市场扫描（signals_mass_handler.go）一致：
//   - 扫描器是进程内全局单例（状态/取消/结果都是单份），start/stop 挂 globalAdmin；
//   - 只读 status 挂 protected；
//   - 上游 app_monitor_service.go 用 runtime.EventsEmit 推送，Web 侧改为
//     broadcastScanEvent（SSE），严禁在后台回调里碰 wails runtime；
//   - 命中数据为公共行情数据，按项目铁律不按 userID 过滤。

// StartWaveTrendScanHandler POST /signals/wave-trend/scan/start
// body: WaveTrendScanRequest。进度/命中经 SSE 事件 waveTrendScanProgress / waveTrendScanHit 推送。
func StartWaveTrendScanHandler(c *gin.Context) {
	var req data.WaveTrendScanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": -1, "message": "请求格式错误: " + err.Error()})
		return
	}
	err := signalapi.StartWaveTrendScan(req, signalapi.WaveTrendScanCallbacks{
		OnProgress: func(p data.WaveTrendScanProgress) {
			broadcastScanEvent("waveTrendScanProgress", p)
		},
		OnHit: func(h signalapi.WaveTrendHit) {
			broadcastScanEvent("waveTrendScanHit", h)
		},
	})
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"code": -1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": ""})
}

// StopWaveTrendScanHandler POST /signals/wave-trend/scan/stop
func StopWaveTrendScanHandler(c *gin.Context) {
	signalapi.StopWaveTrendScan()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": ""})
}

// GetWaveTrendScanStatusHandler GET /signals/wave-trend/scan/status
func GetWaveTrendScanStatusHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": signalapi.GetWaveTrendScanStatus()})
}
