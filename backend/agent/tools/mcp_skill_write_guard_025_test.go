package tools

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 025 批次 F6：Agent 工具层的共享型配置写操作门控守卫。
//
// 背景
// ----
// mcp_servers / skills 是**全局共享配置**（Web 路由注释明写，
// 写操作全部挂 AdminRequired，见 internal/webserver/server.go:442/468）。
// 但 Agent 工具层此前没有任何管理员门控：
//   - /api/v1/ai/agent-chat 全体登录用户可访问；
//   - backend/agent/agent.go:943 装配了 GetMCPServerTools()；
//   - 其中 Create/Update/Delete/Enable/TestMCPServer 都是写工具。
// 结果：普通用户通过 AI 对话即可改写全局 MCP 配置（含 headers 凭据），
// 绕过 AdminRequired —— 这是 025 批次审计确认的**真实越权写**（D-2）。
//
// 本守卫把该约束固化为机器判据：
//   1. 所有写类 MCP/Skill 工具必须用 NewDataToolWrapperWithCtx 构造（能拿到 ctx）；
//   2. 这些工具的 handler 体里必须出现 mcpWriteGuard 门控调用；
//   3. mcpWriteGuard 必须以 data.IsUserAdmin 判定，且 fail-closed。
//
// 另附行为级测试：普通用户被拒、管理员放行、桌面端(userID=0)放行。

// mustGuardTools 是「共享型配置写操作、必须走 ctx + 管理员门控」的工具名清单。
//
// 判定依据：这些工具会写 mcp_servers / skills 表，
// 而这两张表的 Web 写路由挂 AdminRequired → 工具层必须同口径。
var mustGuardTools = []string{
	"CreateMCPServer",
	"UpdateMCPServer",
	"DeleteMCPServer",
	"EnableMCPServer",
	"TestMCPServer",
	"CreateSkill",
	"UpdateSkill",
	"DeleteSkill",
	"EnableSkill",
}

const mcpSkillToolFile = "mcp_skill_tools.go"

// TestSharedConfigWriteToolsUseCtxGuard 静态守卫：写工具必须 ctx 化且带门控。
func TestSharedConfigWriteToolsUseCtxGuard(t *testing.T) {
	b, err := os.ReadFile(mcpSkillToolFile)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", mcpSkillToolFile, err)
	}
	src := string(b)

	for _, toolName := range mustGuardTools {
		idx := strings.Index(src, `"`+toolName+`"`)
		if idx < 0 {
			t.Fatalf("未找到工具 %s（源码可能已重构，请同步更新守卫清单）", toolName)
		}
		// 注册块的**起点**在工具名之前（形如 `tools = append(tools, NewDataToolWrapperWithCtx(`），
		// 所以必须向前找最近的构造器调用，不能从工具名往后找 —— 后者永远找不到构造器。
		start := strings.LastIndex(src[:idx], "tools = append(tools, NewDataToolWrapper")
		if start < 0 {
			t.Fatalf("工具 %s 的注册块起点未找到", toolName)
		}
		// 块尾：下一个 "\n\t))"
		end := strings.Index(src[idx:], "\n\t))")
		if end < 0 {
			t.Fatalf("工具 %s 的注册块未闭合", toolName)
		}
		block := src[start : idx+end]

		if !strings.Contains(block, "NewDataToolWrapperWithCtx") {
			t.Errorf("工具 %s 未使用 NewDataToolWrapperWithCtx —— 拿不到 ctx，无法做管理员门控", toolName)
		}
		if !strings.Contains(block, "mcpWriteGuard") {
			t.Errorf("工具 %s 的 handler 体里缺少 mcpWriteGuard 门控 —— 普通用户可越权写共享配置", toolName)
		}
	}
}

// TestMcpWriteGuardUsesAdminCheck 静态守卫：门控必须真的做管理员判定且 fail-closed。
func TestMcpWriteGuardUsesAdminCheck(t *testing.T) {
	b, err := os.ReadFile(mcpSkillToolFile)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", mcpSkillToolFile, err)
	}
	src := string(b)

	idx := strings.Index(src, "func mcpWriteGuard(")
	if idx < 0 {
		t.Fatalf("未找到 mcpWriteGuard 函数")
	}
	end := strings.Index(src[idx:], "\n}")
	if end < 0 {
		t.Fatalf("mcpWriteGuard 函数体未闭合")
	}
	body := src[idx : idx+end]

	if !strings.Contains(body, "data.IsUserAdmin") {
		t.Errorf("mcpWriteGuard 未调用 data.IsUserAdmin —— 门控形同虚设")
	}
	if !strings.Contains(body, "agentUserID") {
		t.Errorf("mcpWriteGuard 未从 ctx 取 agentUserID —— 无法判定当前调用者")
	}
	// fail-closed：IsUserAdmin 失败时必须拒绝。data.IsUserAdmin 内部对查询失败返回 false，
	// 门控侧用「!IsUserAdmin → 拒绝」的形式即可，此处断言必须是否定式判定。
	if !strings.Contains(body, "!data.IsUserAdmin") {
		t.Errorf("mcpWriteGuard 的判定必须是否定式（!data.IsUserAdmin 时拒绝）—— fail-closed")
	}
}

// setupGuardDB025 建独立测试库并接管 db.Dao。
func setupGuardDB025(t *testing.T) *gorm.DB {
	t.Helper()
	old := db.Dao
	path := filepath.Join(t.TempDir(), "guard025.db")
	d, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := d.AutoMigrate(&models.User{}, &models.MCPServer{}, &models.Skill{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	db.Dao = d
	sqlDB, err := d.DB()
	if err != nil {
		t.Fatalf("取底层连接失败: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		db.Dao = old
	})
	return d
}

// TestMcpWriteGuardBehavior 行为级验证：普通用户被拒、管理员放行、桌面端放行。
func TestMcpWriteGuardBehavior(t *testing.T) {
	d := setupGuardDB025(t)

	users := []models.User{
		{ID: 1, Username: "admin1", Email: "a1@t.local", Role: "admin"},
		{ID: 2, Username: "normal", Email: "n1@t.local", Role: "user"},
	}
	for i := range users {
		if err := d.Create(&users[i]).Error; err != nil {
			t.Fatalf("造用户失败: %v", err)
		}
	}

	// 普通用户 → 必须被拒（返回提示文本，非空）
	ctxNormal := WithAgentMeta(context.Background(), AgentMeta{UserID: 2})
	msg, err := mcpWriteGuard(ctxNormal, "创建MCP服务器")
	if err != nil {
		t.Fatalf("门控不应返回 error: %v", err)
	}
	if msg == "" {
		t.Fatalf("普通用户应被拒绝写共享配置，但门控放行了")
	}
	if !strings.Contains(msg, "管理员") {
		t.Errorf("拒绝提示应说明需管理员权限，实际: %q", msg)
	}

	// 管理员 → 放行（msg 为空）
	ctxAdmin := WithAgentMeta(context.Background(), AgentMeta{UserID: 1})
	msg, err = mcpWriteGuard(ctxAdmin, "创建MCP服务器")
	if err != nil {
		t.Fatalf("门控不应返回 error: %v", err)
	}
	if msg != "" {
		t.Fatalf("管理员应放行，实际被拒: %q", msg)
	}

	// 桌面端（userID=0）→ 放行
	ctxDesktop := WithAgentMeta(context.Background(), AgentMeta{UserID: 0})
	msg, err = mcpWriteGuard(ctxDesktop, "创建MCP服务器")
	if err != nil {
		t.Fatalf("门控不应返回 error: %v", err)
	}
	if msg != "" {
		t.Fatalf("桌面端应放行，实际被拒: %q", msg)
	}

	// 无 AgentMeta 的 ctx（AgentMeta 缺失）→ 按桌面语义放行，但不崩
	msg, err = mcpWriteGuard(context.Background(), "创建MCP服务器")
	if err != nil {
		t.Fatalf("门控不应返回 error: %v", err)
	}
	_ = msg
}

// TestSkillMCPServerModelUserIDNotBindable 静态守卫：
// models.Skill / models.MCPServer 的 UserID 字段 json tag 必须是 "-",
// 阻断客户端伪造归属（ShouldBindJSON 会绑定可导出的字段）。
func TestSkillMCPServerModelUserIDNotBindable(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "models", "models.go"))
	if err != nil {
		t.Fatalf("读取 models.go 失败: %v", err)
	}
	src := string(b)

	// 定位 Skill / MCPServer 两个结构体，各自检查其 UserID 字段的 json tag。
	structRe := regexp.MustCompile(`type (Skill|MCPServer) struct \{(?s:.*?)\n\}`)
	// 反引号（结构体 tag）用拼接方式构造，避免在正则字面量里出现裸反引号。
	backtick := string(rune(96))
	uidRe := regexp.MustCompile(`UserID\s+uint\s+` + backtick + `([^` + backtick + `]+)` + backtick)
	for _, m := range structRe.FindAllStringSubmatch(src, -1) {
		structName := m[1]
		body := m[0]
		uid := uidRe.FindStringSubmatch(body)
		if uid == nil {
			t.Errorf("%s 结构体未找到 UserID 字段的 gorm/json 标签", structName)
			continue
		}
		tag := uid[1]
		if !strings.Contains(tag, `json:"-"`) {
			t.Errorf("%s.UserID 的 json tag 应为 \"-\"（阻断客户端伪造归属），实际 %q", structName, tag)
		}
	}
}
