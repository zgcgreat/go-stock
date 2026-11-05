// fix-user-isolation —— go-stock Web 端「用户隔离」存量数据清洗命令。
//
// 用法：
//
//	go run ./tools/fix-user-isolation/ --db data/stock.db              # dry-run（默认，零写入）
//	go run ./tools/fix-user-isolation/ --db data/stock.db --apply      # 先备份再清洗
//	go run ./tools/fix-user-isolation/ --db data/stock.db --json       # 以 JSON 输出变更清单
//
// 语义（对应 014 批次 AC-25 / AC-26 / AC-27）：
//
//  1. 默认 dry-run：只打印将要执行的变更清单（表名 / 影响行数 / 字段名 / 前后值掩码），
//     **不写库**。dry-run 连接开启 SQLite 的 query_only pragma，任何写操作都会被数据库拒绝。
//  2. --apply：先把库文件复制为 stock.db.YYYYMMDD-HHMMSS.bak，再在**单个事务**内执行：
//     ① 清空用户行中「与全局行逐字节相同」的密钥字段（用户自己配的、不同于全局的保留）；
//     ② 把 ai_config 中 user_id IS NULL 的行归位到 user_id=0（不删行）；
//     ③ 打印「归属无法自动判定、需人工确认」的清单（如 signal_trade_record 历史行）。
//  3. 幂等：重复执行结果一致（第二次起无待办变更）。
//  4. **禁止**在服务启动路径中自动调用本命令——清洗是需要人工确认的一次性动作。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"go-stock/backend/data"
)

func main() {
	var (
		dbPath = flag.String("db", "data/stock.db", "SQLite 数据库路径")
		apply  = flag.Bool("apply", false, "真正执行清洗（默认 dry-run，零写入）")
		asJSON = flag.Bool("json", false, "以 JSON 输出变更清单")
		noBack = flag.Bool("no-backup", false, "apply 时跳过备份（不推荐，仅测试用）")
	)
	flag.Parse()

	if err := run(*dbPath, *apply, *asJSON, *noBack); err != nil {
		fmt.Fprintf(os.Stderr, "执行失败: %v\n", err)
		os.Exit(1)
	}
}

func run(dbPath string, apply, asJSON, noBackup bool) error {
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return fmt.Errorf("解析数据库路径失败: %w", err)
	}
	if _, err := os.Stat(abs); err != nil {
		return fmt.Errorf("数据库文件不存在: %s", abs)
	}

	conn, err := openDB(abs, !apply)
	if err != nil {
		return err
	}
	defer func() {
		if sqlDB, dbErr := conn.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	}()

	plan, err := data.PlanUserIsolationCleanup(conn)
	if err != nil {
		return err
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"db":           abs,
			"mode":         modeName(apply),
			"plan":         plan,
			"totalChanges": plan.Total(),
		})
	} else {
		printPlan(plan, apply)
	}

	if !apply {
		fmt.Println("\n[dry-run] 未做任何写入。加 --apply 才会真正清洗（会先自动备份）。")
		return nil
	}

	// --- apply：先备份 ---
	backup := ""
	if !noBackup {
		backup = fmt.Sprintf("%s.%s.bak", abs, time.Now().Format("20060102-150405"))
		if err := copyFile(abs, backup); err != nil {
			return fmt.Errorf("备份数据库失败: %w", err)
		}
		fmt.Printf("\n[backup] 已备份数据库到: %s\n", backup)
	}

	if err := data.ApplyUserIsolationCleanup(conn, plan); err != nil {
		return fmt.Errorf("执行清洗失败（已回滚）: %w", err)
	}

	// 幂等复核：再算一次计划，应当没有待办变更
	after, err := data.PlanUserIsolationCleanup(conn)
	if err != nil {
		return fmt.Errorf("清洗后复核失败: %w", err)
	}
	if after.Total() != 0 {
		return fmt.Errorf("清洗后仍有 %d 项待办变更，幂等性不成立", after.Total())
	}
	fmt.Printf("[done] 清洗完成，共 %d 项变更；复核后无残留待办（幂等成立）。\n", plan.Total())
	return nil
}

func modeName(apply bool) string {
	if apply {
		return "apply"
	}
	return "dry-run"
}

// openDB 打开数据库。dry-run 时开启 query_only，任何写操作都会被 SQLite 拒绝。
func openDB(path string, readOnly bool) (*gorm.DB, error) {
	dsn := path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	if readOnly {
		dsn += "&_pragma=query_only(1)"
	}
	conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: dsn}), &gorm.Config{
		Logger:                                   gormlogger.Default.LogMode(gormlogger.Silent),
		DisableForeignKeyConstraintWhenMigrating: true,
		SkipDefaultTransaction:                   true,
	})
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	return conn, nil
}

// printPlan 打印变更清单。
func printPlan(plan *data.CleanupPlan, apply bool) {
	fmt.Printf("================ 存量清洗清单（%s）================\n", modeName(apply))
	fmt.Printf("① 密钥扩散副本（与全局行逐字节相同 → 清空）：%d 项\n", len(plan.SecretResets))
	for _, c := range plan.SecretResets {
		fmt.Printf("   - 表=%-9s user_id=%-4d 字段=%-24s %s → %s  (%s)\n",
			c.Table, c.UserID, c.Column, c.BeforeMask, orDash(c.AfterMask), c.Note)
	}
	fmt.Printf("② 孤儿 AI 配置（user_id IS NULL → 归位到 0）：%d 项\n", len(plan.AIConfigRelocations))
	for _, c := range plan.AIConfigRelocations {
		fmt.Printf("   - 表=%-9s %s → %s  (%s)\n", c.Table, c.BeforeMask, c.AfterMask, c.Note)
	}
	fmt.Printf("③ 需人工确认（不自动处理）：%d 项\n", len(plan.ManualReview))
	for _, c := range plan.ManualReview {
		fmt.Printf("   - 表=%-9s %s  (%s)\n", c.Table, c.BeforeMask, c.Note)
	}
	fmt.Printf("====================================================\n")
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(空)"
	}
	return s
}

// copyFile 复制文件（备份用）。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	buf := make([]byte, 1<<20)
	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
		}
		if rerr != nil {
			if rerr.Error() == "EOF" {
				return nil
			}
			return rerr
		}
	}
}
