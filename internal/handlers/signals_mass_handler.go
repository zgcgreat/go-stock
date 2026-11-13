package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
)

// 017 批次：上游 3aa0c20 新增的 MASS 全市场预警扫描 / 策略回测能力 Web 化。
//
// 设计要点（见 .devflow/017-upstream-web-sync-2026-11-13/02-design.md）：
//   - 上游 app.go 的 6 个 App 方法只是把 data.Mass*Callbacks 接到 runtime.EventsEmit；
//     Web 侧不移植 app.go，改为在 handler 层把同样的回调接到 broadcastScanEvent（SSE）。
//   - 严禁在后台回调里使用 wails runtime.*（v2 在 ctx 非法时会 os.Exit(1)）。
//   - 扫描器/回测器是进程内全局单例，故 start/stop 端点挂在 globalAdmin；
//     只读 status 挂 protected（对齐 010 market-scan 的权限分级）。
//   - 进度/命中属公共行情数据，按项目铁律不按 userID 过滤；SSE 全局广播的
//     多用户可见性与 016 既有边界一致，已登记为已知限制。

// StartMassZoneScanHandler POST /signals/mass/zone-scan/start
// body: MassZoneScanRequest。进度/命中经 SSE 事件 massZoneScanProgress / massZoneScanHit 推送。
func StartMassZoneScanHandler(c *gin.Context) {
	var req data.MassZoneScanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": -1, "message": "请求格式错误: " + err.Error()})
		return
	}
	err := data.StartMassZoneScan(req, data.MassZoneScanCallbacks{
		OnProgress: func(p data.MassZoneScanProgress) {
			broadcastScanEvent("massZoneScanProgress", p)
		},
		OnHit: func(h data.MassZoneHit) {
			broadcastScanEvent("massZoneScanHit", h)
		},
	})
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"code": -1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": ""})
}

// StopMassZoneScanHandler POST /signals/mass/zone-scan/stop
func StopMassZoneScanHandler(c *gin.Context) {
	data.StopMassZoneScan()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": ""})
}

// GetMassZoneScanStatusHandler GET /signals/mass/zone-scan/status
func GetMassZoneScanStatusHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": data.GetMassZoneScanStatus()})
}

// StartMassBacktestHandler POST /signals/mass/backtest/start
// body: MassBacktestRequest。进度/事件/结果经 SSE 事件
// massBacktestProgress / massBacktestEvent / massBacktestResult 推送。
func StartMassBacktestHandler(c *gin.Context) {
	var req data.MassBacktestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": -1, "message": "请求格式错误: " + err.Error()})
		return
	}
	err := data.StartMassBacktest(req, data.MassBacktestCallbacks{
		OnProgress: func(p data.MassBacktestProgress) {
			broadcastScanEvent("massBacktestProgress", p)
		},
		OnEvent: func(e data.MassBacktestEvent) {
			broadcastScanEvent("massBacktestEvent", e)
		},
		OnResult: func(r data.MassBacktestResult) {
			broadcastScanEvent("massBacktestResult", r)
		},
	})
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"code": -1, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": ""})
}

// StopMassBacktestHandler POST /signals/mass/backtest/stop
func StopMassBacktestHandler(c *gin.Context) {
	data.StopMassBacktest()
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": ""})
}

// GetMassBacktestStatusHandler GET /signals/mass/backtest/status
func GetMassBacktestStatusHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": data.GetMassBacktestStatus()})
}
