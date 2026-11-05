// isolation-verify —— go-stock Web 端「用户隔离」越权用例验证器。
//
// 用法：
//
//	go run ./tools/isolation-verify/ --report C:/tmp/iv.json
//	go run -tags baseline ./tools/isolation-verify/ --report C:/tmp/iv-baseline.json
//	go run ./tools/isolation-verify/ --db D:/path/stock.db --only IV-06,IV-07 --keep
//
// 设计约束（这三条决定了本工具的写法，改动前请先读）：
//
//  1. 黑盒优先。用例只通过 HTTP 接口与数据库查询做断言，**不引用修复批次新增的
//     内部符号**（如 data.ApplyUserFilter / agent.UserRootDir）。这样同一份用例代码
//     既能跑「修复后」也能跑「修复前」，两份报告可以逐条对比——否则用例会跟着
//     实现一起漂移，失去「能不能抓住这个洞」的判别力。
//     少数确实依赖新符号的用例（IV-22 / IV-23）放在 cases_new.go，并用
//     `-tags baseline` 编译期替换成 SKIP（见 cases_baseline.go）。
//
//  2. 完全隔离。生产库复制到临时目录；Web 服务用 httptest 起在随机端口；
//     GO_STOCK_ROOT_DIR 指向临时目录（Agent 根目录 + 日志目录），不污染真实数据。
//
//  3. 不泄露生产密钥。报告里只出现「哨兵值」（本工具自己写进临时库的假密钥）
//     与布尔结论；绝不打印生产库里读到的任何真实密钥明文。
//
// 退出码：0 = 全部 PASS（SKIP 不算失败）；非 0 = 存在 FAIL。
package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"go-stock/internal/webserver"
)

// ---------------------------------------------------------------------------
// 用例模型
// ---------------------------------------------------------------------------

// Status 取值。
const (
	StatusPass = "PASS"
	StatusFail = "FAIL"
	StatusSkip = "SKIP"
)

// Case 单条越权用例。
type Case struct {
	ID    string
	AC    string
	Title string
	// Run 返回 (断言详情, 错误)。错误非 nil 即判定 FAIL。
	Run func(e *env) (string, error)
}

// Result 单条用例的执行结果。
type Result struct {
	ID      string  `json:"id"`
	AC      string  `json:"ac"`
	Title   string  `json:"title"`
	Status  string  `json:"status"`
	Detail  string  `json:"detail"`
	Error   string  `json:"error,omitempty"`
	Elapsed float64 `json:"elapsedMs"`
}

// Report 汇总报告。
type Report struct {
	GeneratedAt string   `json:"generatedAt"`
	SourceDB    string   `json:"sourceDb"`
	TempDB      string   `json:"tempDb"`
	BaseURL     string   `json:"baseUrl"`
	BuildTag    string   `json:"buildTag"`
	Total       int      `json:"total"`
	Passed      int      `json:"passed"`
	Failed      int      `json:"failed"`
	Skipped     int      `json:"skipped"`
	Cases       []Result `json:"cases"`
}

// env 用例运行期环境。
type env struct {
	baseURL string
	client  *http.Client
	tmpDir  string
	dbPath  string
	rootDir string

	tokens map[string]string // 角色键 -> JWT
	ids    map[string]uint   // 角色键 -> 用户 ID
}

// 角色键。
const (
	roleAttacker = "attacker" // 攻击者：普通用户
	roleVictim   = "victim"   // 受害者：普通用户
	roleAdmin    = "admin"    // 管理员
	roleSuper    = "super"    // 超级管理员
	roleFresh    = "fresh"    // 全新注册、无任何私有数据的用户
)

// 哨兵密钥：写进临时库里的假密钥。断言响应中**不得**出现这些字符串。
var globalSecretSentinels = map[string]string{
	"tushare_token":           "IV_SENTINEL_TUSHARE_TOKEN_0001",
	"em_api_key":              "IV_SENTINEL_EM_API_KEY_0002",
	"okx_api_key":             "IV_SENTINEL_OKX_API_KEY_0003",
	"okx_secret_key":          "IV_SENTINEL_OKX_SECRET_KEY_0004",
	"okx_passphrase":          "IV_SENTINEL_OKX_PASSPHRASE_0005",
	"okx_live_api_key":        "IV_SENTINEL_OKX_LIVE_API_KEY_0006",
	"okx_live_secret_key":     "IV_SENTINEL_OKX_LIVE_SECRET_KEY_0007",
	"okx_live_passphrase":     "IV_SENTINEL_OKX_LIVE_PASSPHRASE_0008",
	"feishu_secret":           "IV_SENTINEL_FEISHU_SECRET_0009",
	"feishu_app_secret":       "IV_SENTINEL_FEISHU_APP_SECRET_0010",
	"deepseek_search_api_key": "IV_SENTINEL_DEEPSEEK_SEARCH_KEY_0011",
	"iwencai_api_key":         "IV_SENTINEL_IWENCAI_API_KEY_0012",
	"ding_robot":              "IV_SENTINEL_DING_ROBOT_0013",
	"feishu_robot":            "IV_SENTINEL_FEISHU_ROBOT_0014",
}

// sensitiveJSONNames 与 backend/data 的敏感字段名单一一对应（json 名）。
// 断言：Web 响应里只允许出现 <name>Configured，不允许出现 <name>。
var sensitiveJSONNames = []string{
	"deepSeekSearchApiKey", "dingRobot", "emApiKey", "feishuAppSecret",
	"feishuRobot", "feishuSecret", "iwencaiApiKey", "okxApiKey",
	"okxLiveApiKey", "okxLivePassphrase", "okxLiveSecretKey", "okxPassphrase",
	"okxSecretKey", "tushareToken",
}

// mcpTokenSentinel MCP 配置里的假 Bearer token。
const mcpTokenSentinel = "IV_SENTINEL_MCP_BEARER_TOKEN_0020"

// ownOKXLiveAPIKey 攻击者自己配置的实盘 Key（与全局的不同，用于验证「留空=不修改」）。
const ownOKXLiveAPIKey = "IV_OWN_OKX_LIVE_API_KEY_0031"

// fixedAESKey 固定加密密钥，必须恰好 32 字节（AES-256）。
// 长度一旦不对，修复前版本的 getKey() 不做归一化 → aes.NewCipher 报错 →
// 依赖加密参数的用例会「假通过」（断言看到的其实是失败路径）。
const fixedAESKey = "IV_AES_KEY_0123456789abcdef01234"

// checkAESKeyLength 校验密钥长度是 AES 合法值。
func checkAESKeyLength(key string) error {
	switch len(key) {
	case 16, 24, 32:
		return nil
	default:
		return fmt.Errorf("长度 %d 不是 AES 合法值（需 16/24/32）", len(key))
	}
}

// ---------------------------------------------------------------------------
// main
// ---------------------------------------------------------------------------

func main() {
	var (
		dbPath   = flag.String("db", "", "生产库路径（默认 <cwd>/data/stock.db）；不存在则用空库")
		report   = flag.String("report", "", "JSON 报告输出路径")
		textOut  = flag.String("text", "", "文本报告输出路径（默认打印到 stdout）")
		only     = flag.String("only", "", "只跑指定用例，逗号分隔，如 IV-06,IV-07")
		keep     = flag.Bool("keep", false, "保留临时目录（调试用）")
		buildTag = flag.String("tag", buildTagName(), "本次运行的构建标签，写入报告用于区分基线/修复后")
	)
	flag.Parse()

	os.Exit(run(*dbPath, *report, *textOut, *only, *keep, *buildTag))
}

// buildTagName 返回编译期构建标签（baseline / default）。
func buildTagName() string {
	if baselineBuild {
		return "baseline"
	}
	return "default"
}

// allCases 返回全部用例：核心黑盒用例 + 依赖新符号的用例。
func allCases() []Case {
	cases := append([]Case{}, coreCases()...)
	cases = append(cases, newSymbolCases()...)
	sort.Slice(cases, func(i, j int) bool { return cases[i].ID < cases[j].ID })
	return cases
}

func run(dbSrc, reportPath, textPath, only string, keep bool, tag string) int {
	selected := map[string]bool{}
	for _, id := range strings.Split(only, ",") {
		id = strings.TrimSpace(id)
		if id != "" {
			selected[strings.ToUpper(id)] = true
		}
	}

	tmpDir, err := os.MkdirTemp("", "go-stock-isolation-verify-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "创建临时目录失败: %v\n", err)
		return 2
	}
	if !keep {
		defer func() { _ = os.RemoveAll(tmpDir) }()
	} else {
		fmt.Printf("[isolation-verify] 临时目录保留在: %s\n", tmpDir)
	}

	// Agent 根目录 + 日志目录都指向临时目录，绝不污染真实数据目录。
	rootDir := filepath.Join(tmpDir, "agent-root")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "创建 Agent 根目录失败: %v\n", err)
		return 2
	}
	_ = os.Setenv("GO_STOCK_ROOT_DIR", rootDir)
	// 固定 JWT / 加密密钥，保证「修复前 / 修复后」两份报告可比。
	_ = os.Setenv("GO_STOCK_JWT_SECRET", "IV_FIXED_JWT_SECRET_0123456789abcdef")
	// AES 密钥长度必须落在 16/24/32 之一。修复前的 getKey() 不做归一化，
	// 长度不对会让 aes.NewCipher 直接报错 → IV-08 这类需要加密参数的用例会「假通过」。
	if err := checkAESKeyLength(fixedAESKey); err != nil {
		fmt.Fprintf(os.Stderr, "固定 AES 密钥长度非法: %v\n", err)
		return 2
	}
	_ = os.Setenv("GO_STOCK_SECRET_KEY", fixedAESKey)
	// 关闭 gin 请求日志刷屏。
	gin.DefaultWriter = io.Discard
	gin.DefaultErrorWriter = io.Discard
	gin.SetMode(gin.ReleaseMode)

	// 复制生产库到临时目录作为隔离 DB。
	tempDB := filepath.Join(tmpDir, "stock.db")
	srcPath := dbSrc
	if srcPath == "" {
		srcPath = filepath.Join("data", "stock.db")
	}
	if _, statErr := os.Stat(srcPath); statErr == nil {
		if err := copyDatabase(srcPath, tempDB); err != nil {
			fmt.Fprintf(os.Stderr, "复制生产库失败(%s): %v\n", srcPath, err)
			return 2
		}
		fmt.Printf("[isolation-verify] 已复制生产库 %s -> %s\n", srcPath, tempDB)
	} else {
		fmt.Printf("[isolation-verify] 未找到生产库 %s，改用空库（迁移会自动建表）\n", srcPath)
	}

	// 初始化数据库 + 执行全部迁移（与 web/main.go 的启动顺序一致）。
	db.Init(tempDB)
	webserver.MigrateAllTables()
	// 静态资源目录置空：本工具只测 API，不需要前端。
	webserver.StaticDir = ""

	// 起真实 Web server（随机端口）。
	ws := webserver.NewWebServer("0")
	srv := httptest.NewServer(ws.GetRouter())
	defer srv.Close()

	e := &env{
		baseURL: srv.URL,
		client:  &http.Client{Timeout: 30 * time.Second},
		tmpDir:  tmpDir,
		dbPath:  tempDB,
		rootDir: rootDir,
		tokens:  map[string]string{},
		ids:     map[string]uint{},
	}

	if err := e.setupUsers(); err != nil {
		fmt.Fprintf(os.Stderr, "准备测试用户失败: %v\n", err)
		return 2
	}
	if err := e.seedGlobalData(); err != nil {
		fmt.Fprintf(os.Stderr, "播种跨用户数据失败: %v\n", err)
		return 2
	}

	all := allCases()
	rep := Report{
		GeneratedAt: time.Now().Format(time.RFC3339),
		SourceDB:    srcPath,
		TempDB:      tempDB,
		BaseURL:     srv.URL,
		BuildTag:    tag,
	}

	for _, c := range all {
		if len(selected) > 0 && !selected[strings.ToUpper(c.ID)] {
			continue
		}
		start := time.Now()
		res := Result{ID: c.ID, AC: c.AC, Title: c.Title, Status: StatusPass}
		func() {
			defer func() {
				if r := recover(); r != nil {
					res.Status = StatusFail
					res.Error = fmt.Sprintf("用例 panic: %v", r)
				}
			}()
			detail, err := c.Run(e)
			if err != nil {
				var sk *skipError
				if errors.As(err, &sk) {
					res.Status = StatusSkip
					res.Error = sk.Error()
				} else {
					res.Status = StatusFail
					res.Error = err.Error()
				}
			}
			res.Detail = detail
		}()
		res.Elapsed = float64(time.Since(start).Microseconds()) / 1000
		rep.Cases = append(rep.Cases, res)
		switch res.Status {
		case StatusPass:
			rep.Passed++
		case StatusFail:
			rep.Failed++
		case StatusSkip:
			rep.Skipped++
		}
		icon := "PASS"
		if res.Status == StatusFail {
			icon = "FAIL"
		} else if res.Status == StatusSkip {
			icon = "SKIP"
		}
		fmt.Printf("[%s] %-6s %-6s %s\n", icon, res.ID, res.AC, res.Title)
		if res.Status == StatusFail {
			fmt.Printf("       └─ 失败原因: %s\n", res.Error)
		} else if res.Detail != "" {
			fmt.Printf("       └─ %s\n", res.Detail)
		}
	}
	rep.Total = len(rep.Cases)

	if reportPath != "" {
		if err := writeJSONReport(reportPath, rep); err != nil {
			fmt.Fprintf(os.Stderr, "写 JSON 报告失败: %v\n", err)
			return 2
		}
		fmt.Printf("[isolation-verify] JSON 报告: %s\n", reportPath)
	}
	text := renderTextReport(rep)
	if textPath != "" {
		if err := os.WriteFile(textPath, []byte(text), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "写文本报告失败: %v\n", err)
			return 2
		}
		fmt.Printf("[isolation-verify] 文本报告: %s\n", textPath)
	} else {
		fmt.Print(text)
	}

	fmt.Printf("\n汇总: 总计 %d，通过 %d，失败 %d，跳过 %d\n", rep.Total, rep.Passed, rep.Failed, rep.Skipped)
	if rep.Failed > 0 {
		return 1
	}
	return 0
}

// ---------------------------------------------------------------------------
// 报告输出
// ---------------------------------------------------------------------------

func writeJSONReport(path string, rep Report) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	buf, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, buf, 0o644)
}

func renderTextReport(rep Report) string {
	var sb strings.Builder
	sb.WriteString("================================================================\n")
	sb.WriteString(" go-stock Web 端用户隔离 · 越权用例验证报告\n")
	sb.WriteString("================================================================\n")
	fmt.Fprintf(&sb, "生成时间 : %s\n", rep.GeneratedAt)
	fmt.Fprintf(&sb, "构建标签 : %s\n", rep.BuildTag)
	fmt.Fprintf(&sb, "源库     : %s\n", rep.SourceDB)
	fmt.Fprintf(&sb, "隔离库   : %s\n", rep.TempDB)
	fmt.Fprintf(&sb, "服务地址 : %s\n", rep.BaseURL)
	fmt.Fprintf(&sb, "汇总     : 总计 %d / 通过 %d / 失败 %d / 跳过 %d\n",
		rep.Total, rep.Passed, rep.Failed, rep.Skipped)
	sb.WriteString("----------------------------------------------------------------\n")
	for _, c := range rep.Cases {
		fmt.Fprintf(&sb, "[%-4s] %-6s %-6s %s\n", c.Status, c.ID, c.AC, c.Title)
		if c.Detail != "" {
			fmt.Fprintf(&sb, "       断言: %s\n", c.Detail)
		}
		if c.Error != "" {
			fmt.Fprintf(&sb, "       失败: %s\n", c.Error)
		}
	}
	sb.WriteString("================================================================\n")
	return sb.String()
}

// ---------------------------------------------------------------------------
// 数据库复制
// ---------------------------------------------------------------------------

// copyDatabase 把源库复制为一份独立快照。
//
// 首选 SQLite 的 `VACUUM INTO`：它能读穿 WAL 产出一致快照，且不与源库的写事务互斥。
// 失败时退回「主文件 + wal + shm 三件套」的文件级复制。
func copyDatabase(src, dst string) error {
	dsn := "file:" + filepath.ToSlash(src) + "?_pragma=busy_timeout(15000)"
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fallbackCopy(src, dst)
	}
	defer func() { _ = sqlDB.Close() }()
	if err := sqlDB.Ping(); err != nil {
		return fallbackCopy(src, dst)
	}
	stmt := "VACUUM INTO '" + strings.ReplaceAll(filepath.ToSlash(dst), "'", "''") + "'"
	if _, err := sqlDB.Exec(stmt); err == nil {
		return nil
	}
	return fallbackCopy(src, dst)
}

// fallbackCopy 文件级复制（含 WAL / SHM 边车文件）。
func fallbackCopy(src, dst string) error {
	if err := copyIfExists(src, dst); err != nil {
		return err
	}
	if err := copyIfExists(src+"-wal", dst+"-wal"); err != nil {
		return err
	}
	if err := copyIfExists(src+"-shm", dst+"-shm"); err != nil {
		return err
	}
	return nil
}

func copyIfExists(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	_, err = io.Copy(out, in)
	return err
}

// ---------------------------------------------------------------------------
// 环境准备
// ---------------------------------------------------------------------------

// setupUsers 创建测试用户并登录取 token。
func (e *env) setupUsers() error {
	specs := []struct {
		key      string
		username string
		password string
		role     string
	}{
		{roleAttacker, "iv_attacker", "Iv#Passw0rd2026", "user"},
		{roleVictim, "iv_victim", "Iv#Passw0rd2026", "user"},
		{roleAdmin, "iv_admin", "Iv#Passw0rd2026", "admin"},
		{roleSuper, "iv_super", "Iv#Passw0rd2026", "super_admin"},
		{roleFresh, "iv_fresh", "Iv#Passw0rd2026", "user"},
	}
	for _, s := range specs {
		hash, err := bcrypt.GenerateFromPassword([]byte(s.password), bcrypt.MinCost)
		if err != nil {
			return fmt.Errorf("生成密码哈希失败: %w", err)
		}
		u := &models.User{
			Username:    s.username,
			Email:       s.username + "@isolation-verify.local",
			Password:    string(hash),
			DisplayName: s.username,
			Role:        s.role,
			IsActive:    true,
		}
		if err := db.Dao.Create(u).Error; err != nil {
			return fmt.Errorf("创建用户 %s 失败: %w", s.username, err)
		}
		e.ids[s.key] = u.ID

		token, err := e.login(s.username, s.password)
		if err != nil {
			return fmt.Errorf("登录 %s 失败: %w", s.username, err)
		}
		e.tokens[s.key] = token
	}
	return nil
}

// login 走真实登录接口拿 token。
func (e *env) login(username, password string) (string, error) {
	status, body, err := e.do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": username,
		"password": password,
	})
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("登录返回 %d: %s", status, truncate(string(body), 200))
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return "", fmt.Errorf("解析登录响应失败: %w", err)
	}
	token, _ := obj["token"].(string)
	if token == "" {
		return "", fmt.Errorf("登录响应里没有 token: %s", truncate(string(body), 200))
	}
	return token, nil
}

// seedGlobalData 播种「跨用户」的全局数据：
//   - 全局 settings 行（user_id=0）写入哨兵密钥；
//   - 攻击者的 settings 行同样写入哨兵密钥（模拟历史扩散的脏数据）；
//   - 全局 ai_config 行（user_id=0）写入哨兵 apiKey；
//   - 管理员的 signal_trade_record / mcp_servers / custom_strategies 行。
func (e *env) seedGlobalData() error {
	// 1) 全局 settings 行
	globalCols := map[string]string{"open_ai_enable": "1"}
	for k, v := range globalSecretSentinels {
		globalCols[k] = v
	}
	if err := e.writeSettingsRow(0, globalCols); err != nil {
		return fmt.Errorf("写全局 settings 行失败: %w", err)
	}
	// 2) 攻击者的 settings 行（历史扩散形态：与全局逐字节相同的哨兵密钥）
	//    例外：okx_live_api_key 换成用户自己的 Key，用于验证「留空=不修改」能保住它。
	attackerCols := map[string]string{"open_ai_enable": "1"}
	for k, v := range globalSecretSentinels {
		attackerCols[k] = v
	}
	attackerCols["okx_live_api_key"] = ownOKXLiveAPIKey
	if err := e.writeSettingsRow(e.ids[roleAttacker], attackerCols); err != nil {
		return fmt.Errorf("写攻击者 settings 行失败: %w", err)
	}
	// 4) 全局 ai_config 行（哨兵 apiKey）
	if err := db.Dao.Exec(
		"DELETE FROM ai_config WHERE user_id = 0 AND name = ?", "iv-global-model").Error; err != nil {
		return err
	}
	if err := e.insertRow("ai_config", map[string]string{
		"created_at": "datetime('now')", "updated_at": "datetime('now')",
		"user_id": "0", "name": "iv-global-model", "base_url": "https://api.example.invalid/v1",
		"api_key": "IV_SENTINEL_AI_API_KEY_0021", "model_name": "gpt-4o-mini", "model_type": "chat",
		"max_tokens": "4096", "temperature": "0.7", "time_out": "300",
	}); err != nil {
		return fmt.Errorf("写全局 ai_config 行失败: %w", err)
	}
	// 5) 攻击者自己的 ai_config 行（哨兵 apiKey + extraHeaders）
	if err := db.Dao.Exec(
		"DELETE FROM ai_config WHERE user_id = ? AND name = ?", e.ids[roleAttacker], "iv-attacker-model").Error; err != nil {
		return err
	}
	if err := e.insertRow("ai_config", map[string]string{
		"created_at": "datetime('now')", "updated_at": "datetime('now')",
		"user_id": fmt.Sprintf("%d", e.ids[roleAttacker]), "name": "iv-attacker-model",
		"base_url": "https://api.example.invalid/v1", "api_key": "IV_SENTINEL_ATTACKER_AI_KEY_0022",
		"model_name": "gpt-4o-mini", "model_type": "chat", "max_tokens": "4096",
		"temperature": "0.7", "time_out": "300",
		"extra_headers": `{"Authorization":"Bearer IV_SENTINEL_EXTRA_HEADER_0023"}`,
	}); err != nil {
		return fmt.Errorf("写攻击者 ai_config 行失败: %w", err)
	}
	// 6) 管理员的信号流水
	if err := db.Dao.Exec("DELETE FROM signal_trade_record WHERE code = ?", "IVADMIN").Error; err != nil {
		return err
	}
	for i := 0; i < 2; i++ {
		if err := e.insertRow("signal_trade_record", map[string]string{
			"user_id": "0", "code": "IVADMIN", "inst_id": fmt.Sprintf("IV-ADMIN-USDT-SWAP-%d", i),
			"inst_type": "SWAP", "family": "buysell", "kind": "buy", "name": "IV_ADMIN_COIN",
			"side": "buy", "status": "success", "env": "模拟盘",
			"at": fmt.Sprintf("%d", time.Now().UnixMilli()), "created_at": "datetime('now')",
		}); err != nil {
			return fmt.Errorf("写管理员信号流水失败: %w", err)
		}
	}
	// 7) 管理员的 MCP 服务器配置（含 Bearer token）
	if err := db.Dao.Exec("DELETE FROM mcp_servers WHERE name = ?", "iv-admin-mcp").Error; err != nil {
		return err
	}
	if err := e.insertRow("mcp_servers", map[string]string{
		"created_at": "datetime('now')", "updated_at": "datetime('now')",
		"user_id": "0", "name": "iv-admin-mcp", "description": "管理员私有 MCP",
		"url":     "https://mcp.example.invalid/sse?token=" + mcpTokenSentinel,
		"type":    "streamable-http",
		"headers": `{"Authorization":"Bearer ` + mcpTokenSentinel + `"}`,
		"command": "/usr/local/bin/secret-mcp", "args": "--api-key=" + mcpTokenSentinel,
		"enable": "1", "status": "stopped", "auth_type": "none",
	}); err != nil {
		return fmt.Errorf("写 MCP 配置失败: %w", err)
	}
	// 8) 管理员的自定义策略
	if err := db.Dao.Exec("DELETE FROM custom_strategies WHERE name = ?", "iv-admin-strategy").Error; err != nil {
		return err
	}
	if err := e.insertRow("custom_strategies", map[string]string{
		"created_at": "datetime('now')", "updated_at": "datetime('now')",
		"user_id": "0", "name": "iv-admin-strategy", "query": "IV_ADMIN_SECRET_QUERY",
		"description": "管理员私有策略", "sort_order": "0",
	}); err != nil {
		return fmt.Errorf("写自定义策略失败: %w", err)
	}
	return nil
}

// tableColumns 返回该表实际存在的列集合。
//
// 用途：播种数据时按实际列裁剪。修复前 some 表根本没有 user_id 列
// （signal_trade_record / mcp_servers / custom_strategies …），
// 若直接按「修复后」的列去 INSERT，播种阶段就会整体失败——
// 而这些「缺列」恰恰是要被用例抓出来的问题，不能在播种阶段就崩掉。
func (e *env) tableColumns(table string) (map[string]bool, error) {
	type colRow struct {
		Name string
	}
	var cols []colRow
	if err := db.Dao.Raw("SELECT name FROM pragma_table_info(?)", table).Scan(&cols).Error; err != nil {
		return nil, fmt.Errorf("读取表 %s 的列失败: %w", table, err)
	}
	set := make(map[string]bool, len(cols))
	for _, c := range cols {
		set[c.Name] = true
	}
	return set, nil
}

// insertRow 往指定表插一行，只写该表真实存在的列（缺失列自动跳过）。
//
// 时间戳列（created_at / updated_at）不在这里用 datetime('now') 写：
// 那样存进去的是 TEXT，驱动回读时不会转成 time.Time，GORM 扫描直接报
// "unsupported Scan, storing driver.Value type string into type *time.Time"，
// 整条读链路静默失败——最坏的情况是用例因为「读不到数据」而假通过。
// 改由 fillNullTimestamps 用 GORM 绑 time.Time 回填，驱动会写成可回读的格式。
func (e *env) insertRow(table string, cols map[string]string) error {
	existing, err := e.tableColumns(table)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(cols))
	for k := range cols {
		if existing[k] && k != "created_at" && k != "updated_at" {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return fmt.Errorf("表 %s 没有一个可写的列", table)
	}
	placeholders := make([]string, 0, len(names))
	args := make([]any, 0, len(names))
	for _, n := range names {
		placeholders = append(placeholders, "?")
		args = append(args, cols[n])
	}
	sqlText := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", table,
		strings.Join(names, ", "), strings.Join(placeholders, ", "))
	if err := db.Dao.Exec(sqlText, args...).Error; err != nil {
		return err
	}
	return e.fillNullTimestamps(table)
}

// fillNullTimestamps 用 GORM 绑定 time.Time 回填空时间戳。
func (e *env) fillNullTimestamps(table string) error {
	existing, err := e.tableColumns(table)
	if err != nil {
		return err
	}
	now := time.Now()
	sets := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if existing["created_at"] {
		sets = append(sets, "created_at = ?")
		args = append(args, now)
	}
	if existing["updated_at"] {
		sets = append(sets, "updated_at = ?")
		args = append(args, now)
	}
	if len(sets) == 0 {
		return nil
	}
	where := ""
	if existing["created_at"] {
		where = " WHERE created_at IS NULL"
	}
	return db.Dao.Exec("UPDATE "+table+" SET "+strings.Join(sets, ", ")+where, args...).Error
}

// writeSettingsRow 写入（或覆盖）某个用户的 settings 行，只设置指定列。
//
// 语义是「更新或插入」而不是「删了重建」——删了重建会抹掉其它列，
// 让后续用例的前置条件（例如用户自己的实盘 Key）莫名其妙消失。
func (e *env) writeSettingsRow(userID uint, cols map[string]string) error {
	existing, err := e.tableColumns("settings")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(cols))
	for k := range cols {
		// 时间戳列统一交给 fillNullTimestamps 回填（原因见 insertRow 的注释）
		if existing[k] && k != "created_at" && k != "updated_at" {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	var n int64
	if err := db.Dao.Raw("SELECT COUNT(*) FROM settings WHERE user_id = ?", userID).Row().Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		if len(names) == 0 {
			return nil
		}
		sets := make([]string, 0, len(names))
		args := make([]any, 0, len(names)+1)
		for _, name := range names {
			sets = append(sets, "`"+name+"` = ?")
			args = append(args, cols[name])
		}
		args = append(args, userID)
		return db.Dao.Exec("UPDATE settings SET "+strings.Join(sets, ", ")+" WHERE user_id = ?", args...).Error
	}
	if len(names) == 0 {
		return db.Dao.Exec(
			"INSERT INTO settings (user_id) VALUES (?)", userID).Error
	}
	placeholders := make([]string, 0, len(names)+1)
	args := make([]any, 0, len(names)+1)
	for _, name := range names {
		placeholders = append(placeholders, "?")
		args = append(args, cols[name])
	}
	placeholders = append(placeholders, "?")
	args = append(args, userID)
	sqlText := "INSERT INTO settings (" + strings.Join(names, ", ") + ", user_id) VALUES (" +
		strings.Join(placeholders, ", ") + ")"
	if err := db.Dao.Exec(sqlText, args...).Error; err != nil {
		return err
	}
	return e.fillNullTimestamps("settings")
}

// ---------------------------------------------------------------------------
// HTTP 助手
// ---------------------------------------------------------------------------

func (e *env) do(method, path, token string, payload any) (int, []byte, error) {
	var reader io.Reader
	if payload != nil {
		buf, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(buf)
	}
	req, err := http.NewRequest(method, e.baseURL+path, reader)
	if err != nil {
		return 0, nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

// getJSON 取 JSON 对象（解包 {code,message,data} 的 data 层）。
func (e *env) getJSON(path, token string) (int, map[string]any, error) {
	status, body, err := e.do(http.MethodGet, path, token, nil)
	if err != nil {
		return status, nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return status, nil, fmt.Errorf("响应不是 JSON 对象(%d): %s", status, truncate(string(body), 200))
	}
	if data, ok := obj["data"]; ok {
		if m, ok := data.(map[string]any); ok {
			return status, m, nil
		}
	}
	return status, obj, nil
}

// ---------------------------------------------------------------------------
// 数据库助手
// ---------------------------------------------------------------------------

func (e *env) scalarInt(sqlText string, args ...any) (int64, error) {
	var v int64
	err := db.Dao.Raw(sqlText, args...).Row().Scan(&v)
	return v, err
}

func (e *env) scalarString(sqlText string, args ...any) (string, error) {
	var v string
	err := db.Dao.Raw(sqlText, args...).Row().Scan(&v)
	return v, err
}

// tableHasColumn 判断表是否含某列（基线对比时用来区分「列不存在」与「值不对」）。
func (e *env) tableHasColumn(table, column string) bool {
	var n int64
	err := db.Dao.Raw("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?", table, column).Row().Scan(&n)
	return err == nil && n > 0
}

// ---------------------------------------------------------------------------
// 通用小工具
// ---------------------------------------------------------------------------

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// toUint 把 JSON 里的数字转成 uint。
func toUint(v any) uint {
	switch t := v.(type) {
	case float64:
		return uint(t)
	case int:
		return uint(t)
	case int64:
		return uint(t)
	case uint:
		return t
	case json.Number:
		n, _ := t.Int64()
		return uint(n)
	}
	return 0
}

// containsAllString 报告响应里是否出现过哨兵（返回命中的字段名）。
func findSentinel(text string, table map[string]string) []string {
	var hits []string
	for col, val := range table {
		if strings.Contains(text, val) {
			hits = append(hits, col)
		}
	}
	sort.Strings(hits)
	return hits
}
