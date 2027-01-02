// cmd/web/main.go - go-stock Web 服务器独立启动入口
//
// 编译方法（在项目根目录执行）：
//   go build -o go-stock-web.exe ./web
//
// 运行方法（前端 dist 需要在当前目录或 GO_STOCK_STATIC_DIR 指定目录）：
//   GO_STOCK_WEB_PORT=8080 ./go-stock-web.exe

package main

import (
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/internal/handlers"
	"go-stock/internal/webserver"
)

// BuildKey 赞助码解密密钥（hex），编译时通过 -ldflags "-X main.BuildKey=<hex>" 注入，
// 与桌面端 main.go 保持一致；未注入时读取环境变量 GO_STOCK_SPONSOR_KEY，
// 两者皆空则 v1 赞助码校验 fail-closed（不设仓库内置密钥），v2 签名码不受影响。
var BuildKey string

func main() {
	if BuildKey == "" {
		BuildKey = strings.TrimSpace(os.Getenv("GO_STOCK_SPONSOR_KEY"))
	}
	if BuildKey == "" {
		log.Printf("[WARN] 未注入 BuildKey 且未设置 GO_STOCK_SPONSOR_KEY，v1 赞助码校验不可用（v2 签名码仍可校验）")
	}
	data.SponsorDecryptKeyHex = BuildKey
	// Web 服务器运行时标识：DeepAgents shell 默认只读等收紧策略据此启用。
	data.SetWebRuntime(true)

	port := os.Getenv("GO_STOCK_WEB_PORT")
	if port == "" {
		port = "8080"
	}

	// 数据库初始化
	dbPath := os.Getenv("GO_STOCK_DB_PATH")
	db.Init(dbPath)

	// 初始化情感分析
	data.InitAnalyzeSentiment()

	// 数据库迁移
	//
	// 014 批次 F23（EDGE-14）：迁移失败必须 fail-closed —— 拒绝启动。
	// 用户隔离 schema 迁移若出现隔离失效级失败（目标表缺 user_id 列），
	// 该表的跨用户过滤在运行时不成立；继续启动会让服务「看起来隔离正常、实际可越权」。
	if err := webserver.MigrateAllTables(); err != nil {
		log.Fatalf("数据库迁移失败，服务拒绝启动: %v", err)
	}

	// 确保初始管理员账户存在
	handlers.AdminEnsureInitialAdmin()

	// 设置静态资源目录（磁盘路径，默认 frontend/dist）
	if staticDir := os.Getenv("GO_STOCK_STATIC_DIR"); staticDir != "" {
		webserver.StaticDir = staticDir
	}
	// WebAssets 为 nil，将使用 StaticDir 磁盘路径

	// 启动 Web 服务器
	server := webserver.NewWebServer(port)
	log.Printf("go-stock Web server starting on http://0.0.0.0:%s", port)

	// 启动定时任务调度器（市场统计、热词采集等）
	scheduler := webserver.GetScheduler()
	scheduler.Start()

	// 优雅关闭
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-quit
		log.Println("Shutting down server...")
		scheduler.Stop()
		// os.Exit(0) 会跳过 defer：退出前先合并 WAL 并关闭数据库（对齐上游 cdf4a07 桌面端修复），
		// 否则强杀后遗留的巨型 WAL 会让下次启动在 db.Init 全量恢复时长时间无响应
		db.Close(20 * time.Second)
		_ = logger.SugaredLogger.Sync()
		os.Exit(0)
	}()

	if err := server.Start(); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}
