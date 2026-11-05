package handlers

import (
	"github.com/gin-gonic/gin"
	"go-stock/backend/models"
	"go-stock/internal/middleware"
)

// 014 批次 T09（AC-7）：MCP 服务器配置里的凭据不得泄露给普通用户。
//
// 为什么用「脱敏」而不是「整条路由挂 AdminRequired」：
//
//	mcp_servers 的 headers / command / args / authConfig / url 都可能携带凭据
//	（Authorization: Bearer xxx、--api-key=xxx、?token=xxx、OAuth 加密配置）。
//	但 skill-manager.vue 的「技能绑定 MCP 服务器」下拉需要 GET /mcp/servers 返回
//	name 与 id；若整条路由挂 AdminRequired，普通用户的技能页会直接 403 而无法绑定。
//
//	01-analysis.md 的 AC-7 明确允许两条路径之一：
//	「返回 403，或响应中不含 headers/command/args/authConfig 字段」。
//	本实现走后者——普通用户仍能拿到服务器清单（名称/描述/类型/启用状态），
//	但拿不到任何凭据字段；管理员仍看到完整配置。
//
//	桌面端（app.go / App.GetMCPServerList）不经过本文件，行为零变化。

// redactMCPServer 清空单个 MCP 服务器配置的凭据字段。
func redactMCPServer(server *models.MCPServer) {
	if server == nil {
		return
	}
	server.Headers = ""    // 可能含 Authorization / API Key
	server.Command = ""    // 可能含可执行路径与内嵌凭据
	server.Args = ""       // 可能含 --api-key / --token
	server.AuthConfig = "" // OAuth 凭证（密文）
	server.URL = ""        // 可能含 ?token= / ?key= 查询参数
	server.TestResult = "" // 自由文本的连通性测试输出，可能回显 URL 与凭据
}

// redactMCPServers 批量脱敏。
func redactMCPServers(servers []models.MCPServer) {
	for i := range servers {
		redactMCPServer(&servers[i])
	}
}

// callerIsAdmin 判断当前请求者是否为管理员。
// 取不到用户或查询出错时按「非管理员」处理（fail-closed）。
func callerIsAdmin(c *gin.Context) bool {
	userID, ok := middleware.GetUserIDFromContext(c)
	if !ok || userID == 0 {
		return false
	}
	isAdmin, err := middleware.IsAdmin(userID)
	if err != nil {
		return false
	}
	return isAdmin
}
