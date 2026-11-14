package handlers

// 028 批次：知识库（KB）与知识图谱的 Web 端 Handler。
//
// 背景
// ----
// 改造前 Web 端 19 个 KB handler 全是「暂未启用」占位：
//   - ListKnowledgeBases → 返回空数组
//   - 其余 → code:1 "知识库功能需要 chromem-go 向量数据库支持，Web端暂未启用"
//
// 但前端 `knowledge-base-manager.vue` 有完整消费方（列表 / 创建 / 删除 / 搜索 / 文档管理），
// 路由与菜单均已挂载 → **用户在 UI 上点得到知识库，点了就是「暂未启用」**。
//
// 实测 chromem-go v0.7.0 已在 go.mod 中，「暂未启用」是**未接线**而非技术阻碍。
//
// 隔离口径（028 批次，用户已确认）
// ------------------------------
//   · **用户自建 KB = 私有**：按 userID 物理分离，仅本人可见可写。
//   · **系统内置共享 KB = 共享**：当前仅 "A股基础数据"（公共市场资料），
//     物理只存一份（userID=0 分片），所有用户列表可见但**只读**。
//   · 桌面端 userID=0 → 原全局路径，行为零变化。
//
// ⚠️ 所有 handler 必须用 middleware.GetUserIDFromContext 取 userID，
// **禁止**用全表查询（022~025 教训：读路径必须与写路径同口径）。

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"go-stock/backend/agent"
	"go-stock/internal/middleware"
)

// kbUserID 从上下文取当前用户 ID
//
// ⚠️ 取不到时返回 0（= 桌面端/共享分片）。这在受保护路由下不会发生
// （AuthRequired 一定写入 user_id），但为 fail-safe 语义：拿不到用户身份时
// 只能访问共享分片，不能访问任何私有数据。
func kbUserID(c *gin.Context) uint {
	userID, _ := middleware.GetUserIDFromContext(c)
	return userID
}

// kbFail 返回业务失败响应（与项目约定一致：HTTP 200 + code:-1/1）
func kbFail(c *gin.Context, message string) {
	c.JSON(http.StatusOK, gin.H{"code": -1, "message": message})
}

// ========== 知识库 CRUD ==========

// ListKnowledgeBaseList 列出当前用户可见的知识库
//
// 返回：私有 KB（仅本人）+ 系统内置共享 KB（只读，标记 isShared）
func ListKnowledgeBaseList(c *gin.Context) {
	userID := kbUserID(c)
	list := agent.ListKnowledgeBasesByUserID(userID)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": list})
}

// CreateKnowledgeBaseHandler 创建知识库（用户私有）
func CreateKnowledgeBaseHandler(c *gin.Context) {
	userID := kbUserID(c)

	var body struct {
		Name           string `json:"name"`
		Description    string `json:"description"`
		AIConfigID     uint   `json:"aiConfigId"`
		EmbeddingModel string `json:"embeddingModel"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		kbFail(c, "参数解析失败: "+err.Error())
		return
	}

	info, err := agent.CreateKnowledgeBaseByUserID(userID, body.Name, body.Description, body.AIConfigID, body.EmbeddingModel)
	if err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": info})
}

// DeleteKnowledgeBaseHandler 删除知识库
//
// ⚠️ 共享 KB（系统内置）写保护：后端 fail-closed 拒绝删除，
// 不能只靠前端禁用按钮（025 教训：路由层放行 ≠ 数据层拦住）。
func DeleteKnowledgeBaseHandler(c *gin.Context) {
	userID := kbUserID(c)

	var body struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		kbFail(c, "参数解析失败: "+err.Error())
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		kbFail(c, "知识库名称不能为空")
		return
	}

	if err := agent.DeleteKnowledgeBaseByUserID(userID, body.Name); err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": nil})
}

// GetKnowledgeBaseInfoHandler 获取知识库元信息
func GetKnowledgeBaseInfoHandler(c *gin.Context) {
	userID := kbUserID(c)
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		kbFail(c, "知识库名称不能为空")
		return
	}
	info := agent.GetKnowledgeBaseByUserID(userID, name)
	if info == nil {
		kbFail(c, "知识库不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": info})
}

// SearchAllKnowledgeHandler 跨所有可见知识库 + 长期记忆统一检索
func SearchAllKnowledgeHandler(c *gin.Context) {
	userID := kbUserID(c)

	var body struct {
		Query string `json:"query"`
		TopK  int    `json:"topK"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		kbFail(c, "参数解析失败: "+err.Error())
		return
	}

	hits, err := agent.SearchAllKnowledgeByUserID(context.Background(), userID, body.Query, body.TopK)
	if err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": hits})
}

// ========== 文档管理 ==========

// AddKBDocumentHandler 向知识库添加文档
func AddKBDocumentHandler(c *gin.Context) {
	userID := kbUserID(c)

	var body struct {
		KBName   string            `json:"kbName"`
		Content  string            `json:"content"`
		Source   string            `json:"source"`
		Metadata map[string]string `json:"metadata"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		kbFail(c, "参数解析失败: "+err.Error())
		return
	}

	docIDs, err := agent.AddDocumentToKBByUserID(userID, body.KBName, body.Content, body.Source, body.Metadata)
	if err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": docIDs})
}

// ImportKBFilesHandler Web 端知识库文件批量导入（multipart 上传）。
//
// ⚠️ 031 批次：补齐 Web 端「上传文件」tab 的真实上传链路。
// 桌面端走 window.go.main.App.UploadKBFiles（本地路径数组），本 handler 仅服务浏览器端 multipart 上传。
//
// 流程：接收 kbName + files[] → 存到临时目录（仅用 base name 防路径穿越）→
// 同步调用 agent.AddFilesToKBByUserID（处理完返回汇总）→ defer 清理临时目录。
// 选同步而非 StartBatchImportByUserID 异步：避免「异步 goroutine 仍在读临时文件时目录被删」的竞态/泄漏。
func ImportKBFilesHandler(c *gin.Context) {
	userID := kbUserID(c)

	kbName := strings.TrimSpace(c.PostForm("kbName"))
	if kbName == "" {
		kbFail(c, "知识库名称不能为空")
		return
	}

	form, err := c.MultipartForm()
	if err != nil {
		kbFail(c, "解析上传文件失败: "+err.Error())
		return
	}
	files := form.File["files"]
	if len(files) == 0 {
		kbFail(c, "未接收到文件")
		return
	}

	// 临时目录存上传文件；同步 handler 内处理完即清理（goroutine 不会跨 handler 生命周期继续读文件）
	tmpDir, err := os.MkdirTemp("", "kb-upload-*")
	if err != nil {
		kbFail(c, "创建临时目录失败: "+err.Error())
		return
	}
	defer os.RemoveAll(tmpDir)

	var paths []string
	for _, fh := range files {
		// 单文件 ≤10MB（对齐前端模板提示）；超限直接拒绝
		if fh.Size > 10<<20 {
			kbFail(c, "单文件超过 10MB 限制: "+fh.Filename)
			return
		}
		// ⚠️ 只用 base name：防止 fh.Filename 含 ../ 路径穿越写到任意目录
		dst := filepath.Join(tmpDir, filepath.Base(fh.Filename))
		if err := c.SaveUploadedFile(fh, dst); err != nil {
			kbFail(c, "保存文件失败: "+err.Error())
			return
		}
		paths = append(paths, dst)
	}

	summary, err := agent.AddFilesToKBByUserID(userID, kbName, paths)
	if err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": summary})
}

// SearchKnowledgeBaseHandler 检索知识库
func SearchKnowledgeBaseHandler(c *gin.Context) {
	userID := kbUserID(c)

	var body struct {
		KBName string `json:"kbName"`
		Query  string `json:"query"`
		TopK   int    `json:"topK"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		kbFail(c, "参数解析失败: "+err.Error())
		return
	}
	if body.TopK <= 0 {
		body.TopK = 5
	}

	results, err := agent.SearchKnowledgeBaseByUserID(context.Background(), userID, body.KBName, body.Query, body.TopK)
	if err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": results})
}

// ListKBDocumentsHandler 列出知识库文档
func ListKBDocumentsHandler(c *gin.Context) {
	userID := kbUserID(c)
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		name = strings.TrimSpace(c.Query("kbName"))
	}
	if name == "" {
		kbFail(c, "知识库名称不能为空")
		return
	}

	docs, err := agent.ListDocumentsInKBByUserID(userID, name)
	if err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": docs})
}

// ListKBDocumentsPagedHandler 文档分页列表
//
// 返回 data = {items, total}（前端读 res.items / res.total）
func ListKBDocumentsPagedHandler(c *gin.Context) {
	userID := kbUserID(c)
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		name = strings.TrimSpace(c.Query("kbName"))
	}
	if name == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": gin.H{"items": []interface{}{}, "total": 0}})
		return
	}

	page, _ := strconv.Atoi(c.Query("page"))
	if page <= 0 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(c.Query("pageSize"))
	if pageSize <= 0 {
		pageSize = 20
	}

	result, err := agent.ListDocumentsInKBPagedByUserID(userID, name, page, pageSize)
	if err != nil {
		kbFail(c, err.Error())
		return
	}
	if result == nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": gin.H{"items": []interface{}{}, "total": 0}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": gin.H{"items": result.Items, "total": result.Total}})
}

// DeleteKBDocumentHandler 删除知识库文档
func DeleteKBDocumentHandler(c *gin.Context) {
	userID := kbUserID(c)

	var body struct {
		KBName string `json:"kbName"`
		DocID  string `json:"docId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		kbFail(c, "参数解析失败: "+err.Error())
		return
	}
	if err := agent.DeleteDocumentFromKBByUserID(userID, body.KBName, body.DocID); err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": nil})
}

// ========== 向量化状态 ==========

// GetKBVectorizingStatusHandler 获取指定 KB 的向量化状态
//
// ⚠️ 必须用 ByUserID 变体：KB 不可见时返回 null（不泄露他人 KB 的进度）
func GetKBVectorizingStatusHandler(c *gin.Context) {
	userID := kbUserID(c)
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		name = strings.TrimSpace(c.Query("kbName"))
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": agent.GetKBVectorizingStatusByUserID(userID, name)})
}

// GetAllKBVectorizingStatusesHandler 获取所有 KB 的向量化状态
//
// ⚠️ 只返回该用户可见的 KB（私有 + 共享），不返回他人的私有 KB
func GetAllKBVectorizingStatusesHandler(c *gin.Context) {
	userID := kbUserID(c)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": agent.GetAllKBVectorizingStatusesByUserID(userID)})
}

// ========== 知识图谱（028 批次新增接线）============

// BuildKBGraphHandler 启动知识图谱构建（异步，立即返回）
//
// 前端通过 GetKBGraphBuildStatusHandler 轮询进度。
func BuildKBGraphHandler(c *gin.Context) {
	userID := kbUserID(c)

	var body struct {
		KBName     string `json:"kbName"`
		AIConfigID uint   `json:"aiConfigId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		kbFail(c, "参数解析失败: "+err.Error())
		return
	}
	if strings.TrimSpace(body.KBName) == "" {
		kbFail(c, "知识库名称不能为空")
		return
	}

	if err := agent.BuildKBGraphByUserID(userID, body.KBName, body.AIConfigID); err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": nil})
}

// GetKBGraphHandler 获取知识图谱数据
//
// 图谱尚未构建时返回 data:null（非错误），与底层 GetKBGraphByUserID 语义一致。
func GetKBGraphHandler(c *gin.Context) {
	userID := kbUserID(c)
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		name = strings.TrimSpace(c.Query("kbName"))
	}
	if name == "" {
		kbFail(c, "知识库名称不能为空")
		return
	}

	graph, err := agent.GetKBGraphByUserID(userID, name)
	if err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": graph})
}

// GetKBGraphBuildStatusHandler 查询知识图谱构建状态
func GetKBGraphBuildStatusHandler(c *gin.Context) {
	userID := kbUserID(c)
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		name = strings.TrimSpace(c.Query("kbName"))
	}
	if name == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": nil})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": agent.GetKBGraphBuildStatusByUserID(userID, name)})
}

// DeleteKBGraphHandler 删除知识图谱
func DeleteKBGraphHandler(c *gin.Context) {
	userID := kbUserID(c)

	var body struct {
		KBName string `json:"kbName"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		kbFail(c, "参数解析失败: "+err.Error())
		return
	}
	if strings.TrimSpace(body.KBName) == "" {
		kbFail(c, "知识库名称不能为空")
		return
	}

	if err := agent.DeleteKBGraphByUserID(userID, body.KBName); err != nil {
		kbFail(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": nil})
}
