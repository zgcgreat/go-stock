// 本包提供提示词模板 / 技能 / AI 助手会话 / AI 响应结果 CRUD，仅依赖 db/models，不依赖 data 包，供 tools、llm、agent、app 层直接引用。
package assistant

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"go-stock/backend/db"
	"go-stock/backend/logger"
	"go-stock/backend/models"
)

type PromptTemplateApi struct {
}

// GetPromptTemplates 提示词模板列表。
// 014 批次 F05：userID>0 时只返回本用户的模板（变参：桌面端不传=不过滤）。
func (t PromptTemplateApi) GetPromptTemplates(name string, promptType string, userID ...uint) *[]models.PromptTemplate {
	var result []models.PromptTemplate
	uid := firstUserID(userID)
	if name != "" && promptType != "" {
		ApplyPromptTemplateVisibility(db.Dao.Model(&models.PromptTemplate{}), uid).Where("name LIKE ? and type=?", "%"+name+"%", promptType).Find(&result)
	}
	if name != "" && promptType == "" {
		ApplyPromptTemplateVisibility(db.Dao.Model(&models.PromptTemplate{}), uid).Where("name LIKE ?", "%"+name+"%").Find(&result)
	}
	if name == "" && promptType != "" {
		ApplyPromptTemplateVisibility(db.Dao.Model(&models.PromptTemplate{}), uid).Where("type=?", promptType).Find(&result)
	}
	if name == "" && promptType == "" {
		ApplyPromptTemplateVisibility(db.Dao.Model(&models.PromptTemplate{}), uid).Find(&result)
	}

	return &result
}

// GetPromptTemplateList 分页查询PromptTemplate记录
func (t PromptTemplateApi) GetPromptTemplateList(query *models.PromptTemplateQuery) (*models.PromptTemplatePageData, error) {
	var list []models.PromptTemplate
	var total int64

	q := db.Dao.Model(&models.PromptTemplate{})
	// 014 批次 F05：按 query.UserID 隔离（桌面端 0=不过滤）。
	// 024 批次 F1：改用统一可见性谓词 —— 桌面端 userID=0 仍不过滤，行为不变；
	// Web 端可见范围 = 自己的 + 平台预置(user_id=0) + 别人公开的(is_public)。
	q = ApplyPromptTemplateVisibility(q, query.UserID)

	// 构建查询条件
	if query.Name != "" {
		q = q.Where("name LIKE ?", "%"+query.Name+"%")
	}
	if query.Type != "" {
		q = q.Where("type LIKE ?", "%"+query.Type+"%")
	}
	if query.Content != "" {
		q = q.Where("content LIKE ?", "%"+query.Content+"%")
	}

	// 计算总数
	err := q.Count(&total).Error
	if err != nil {
		return nil, err
	}

	// 设置默认分页参数
	page := query.Page
	pageSize := query.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 10
	}

	// 执行分页查询
	offset := (page - 1) * pageSize
	err = q.Offset(offset).Limit(pageSize).Order("created_at DESC").Find(&list).Error
	if err != nil {
		return nil, err
	}

	totalPages := int((total + int64(pageSize) - 1) / int64(pageSize))

	return &models.PromptTemplatePageData{
		List:       list,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

// AddPrompt 新增 / 更新提示词模板。
//
// 014 批次 T05（D6 签名强制形态 + 归属校验）：
//   - userID 由调用方显式传入，落库时一律以它为准（忽略请求体里的 UserID）；
//   - 更新既有模板前先校验归属，非本用户的模板一律拒绝，杜绝越权改写。
func (t PromptTemplateApi) AddPrompt(template models.PromptTemplate, userID uint) string {
	var tmp models.PromptTemplate
	lookup := db.Dao.Model(&models.PromptTemplate{}).Where("id=?", template.ID).First(&tmp)
	if lookup.Error != nil {
		// 记录不存在 → 新建（UserID 由服务端注入）
		err := db.Dao.Model(&models.PromptTemplate{}).Create(&models.PromptTemplate{
			UserID:  userID,
			Content: template.Content,
			Name:    template.Name,
			Type:    template.Type,
			Version: 1,
		}).Error
		if err != nil {
			return "添加失败"
		} else {
			return "添加成功"
		}
	} else {
		// 归属校验：模板存在但不属于当前用户 → 拒绝
		if userID > 0 && tmp.UserID != userID {
			return "无权修改该模板"
		}
		// 版本号：内容变更才自增（存量记录 Version 可能为 0，视为 1 起算）。
		// 用 map 更新以避免 gorm 忽略零值（struct updates 会跳过空串/0）。
		version := tmp.Version
		if version <= 0 {
			version = 1
		}
		updates := map[string]any{"version": version}
		if template.Content != tmp.Content {
			updates["version"] = version + 1
			updates["content"] = template.Content
		}
		if template.Name != "" {
			updates["name"] = template.Name
		}
		if template.Type != "" {
			updates["type"] = template.Type
		}
		err := applyUserFilter(db.Dao.Model(&models.PromptTemplate{}).Where("id=?", template.ID), userID).Updates(updates).Error
		if err != nil {
			return "更新失败"
		} else {
			return "更新成功"
		}
	}
}

// DelPrompt 删除提示词模板。
// 014 批次 T05：删除前校验归属，非本用户的模板一律拒绝。
func (t PromptTemplateApi) DelPrompt(Id uint, userID uint) string {
	template := &models.PromptTemplate{}
	db.Dao.Model(template).Where("id=?", Id).Find(template)
	if template.ID > 0 {
		// 归属校验：模板存在但不属于当前用户 → 拒绝删除
		if userID > 0 && template.UserID != userID {
			return "无权删除该模板"
		}
		err := applyUserFilter(db.Dao.Model(template).Where("id=?", Id), userID).Delete(template).Error
		if err != nil {
			return "删除失败"
		} else {
			return "删除成功"
		}
	}
	return "模板信息不存在"
}

// GetPromptTemplateByID 按 ID 读取模板内容（**平台预置/桌面语义，不做用户过滤**）。
//
// 用途：读取系统提示词（sysPromptId 指向 user_id=0 的平台预置模板）。
// 若按当前用户过滤，Web 用户将读不到任何系统提示词 —— 这是功能回归。
//
// 用户私有模板的读取必须走 GetUserPromptTemplateByID。
func (t PromptTemplateApi) GetPromptTemplateByID(id int) string {
	prompt := &models.PromptTemplate{}
	db.Dao.Model(&models.PromptTemplate{}).Where("id=?", id).First(prompt)
	logger.SugaredLogger.Infof("GetPromptTemplateByID:%d %s", id, prompt.Content)
	return prompt.Content
}

// GetUserPromptTemplateByID 按 ID 读取**用户私有**模板内容。
//
// 014 批次 F05：userID>0 时只允许读取本用户的模板，
// 否则可按 ID 遍历读出任意用户的私有提示词全文（BLIND-05）。
// userID=0（桌面端）不过滤，沿用桌面语义。
func (t PromptTemplateApi) GetUserPromptTemplateByID(id int, userID uint) string {
	prompt := &models.PromptTemplate{}
	q := applyUserFilter(db.Dao.Model(&models.PromptTemplate{}), userID)
	q.Where("id=?", id).First(prompt)
	logger.SugaredLogger.Infof("GetUserPromptTemplateByID:%d %s", id, prompt.Content)
	return prompt.Content
}

// ApplyPromptTemplateVisibility 提示词模板的可见性谓词（024 批次 F1：全仓唯一定义）。
//
// 语义：自己的私有模板 + 平台预置模板(user_id=0) + 别人主动公开的模板(is_public=true)。
// userID=0（桌面端单用户）→ 不过滤，沿用桌面语义。
//
// 两个共享分支是**独立**的，含义不同，不可压成一维：
//   - user_id = 0      → 实例级平台预置，物理只存一份，无人可改；
//   - is_public = true → 发布者主动公开自己的模板，仍是发布者那一份，**发布者保留写权限**。
// 谓词只负责「可见性」，写权限归属由写路径单独处理（私有优先 → 平台预置回落）。
//
// 本函数是原先五处分散口径的**唯一来源**（024 批次审计结论）：
//   - internal/handlers/prompt_handler.go  GetPromptTemplates（Web 列表唯一入口）
//   - backend/data/prompt_template_api.go GetPromptTemplates（桌面）
//   - backend/data/prompt_template_api.go GetPromptTemplateList（桌面分页）
//   - backend/data/prompt_template_api.go ResolvePromptTemplateForUser（运行时逐条解析）
//   - backend/agent/cron_task_guard.go    checkPromptTemplateOwnership（定时任务守卫）
//
// 统一前 P1（列表）比 P4（解析）**窄**：P1 不含 user_id=0 分支 → 平台预置模板
// 「详情能打开、列表里选不到」。统一后两者语义等价。
func ApplyPromptTemplateVisibility(q *gorm.DB, userID uint) *gorm.DB {
	if userID == 0 {
		return q
	}
	// 占位符与参数必须**一一对应**：谓词里只有 2 个 ?（user_id 与 is_public），
	// 「user_id = 0」是字面量。首版误传了 3 个参数（多传一个 userID），
	// 运行时 SQL 变成 `is_public = 7` → 公开模板对所有用户都不可见。
	// 该缺陷是 Go 单元测试抓出来的 —— 守卫的文本断言查不出参数错位。
	return q.Where("(user_id = ? OR user_id = 0 OR is_public = ?)", userID, true)
}

// PromptTemplateVisibleTo 判断某条模板对某用户是否可见。
// 与 ApplyPromptTemplateVisibility **同语义**（逐条判断版），
// 供无法用 SQL 谓词表达的场景使用（如 cron 守卫已取出行后判定）。
func PromptTemplateVisibleTo(t models.PromptTemplate, userID uint) bool {
	if userID == 0 {
		return true
	}
	return t.UserID == userID || t.UserID == 0 || t.IsPublic
}

// ResolvePromptTemplateForUser 按「私有优先 → 共享回落」解析一条提示词模板。
//
// 023 批次 F3：这是提示词模板运行时解析的**唯一口径**，与 022 的
// ResolveAIConfigForUser 完全同构（同一原则在两类数据上的两种表现）：
//
//  1. 私有优先：user_id = userID 且 userID > 0 → 用户自己的模板；
//  2. 平台预置回落：user_id = 0 → 实例级共享模板，人人可读；
//  3. 已发布公共模板回落：is_public = true → 发布者主动公开的模板；
//  4. 都不中 → 读不到（**他人的私有模板被挡住**）。
//
// 为什么不能简单地套 ApplyUserFilter：
// GetPromptTemplateByIDWithVersion 的既有注释指出，平台预置模板以 user_id=0 落库，
// 若按当前用户过滤，Web 用户将读不到任何系统提示词 —— 那是功能回归。
// 因此必须显式实现「私有 → 共享回落」，而不是一刀切过滤。
//
// 第 3 步（is_public）与既有三处口径保持一致：
//   - internal/handlers/prompt_handler.go:36 列表：user_id = ? OR is_public = ?
//   - backend/agent/cron_task_guard.go:169 守卫：UserID == userID || UserID == 0 || IsPublic
//   - backend/data/prompt_template_api.go GetPromptTemplates：ApplyUserFilter（本表不用）
//
// 三者合起来正是本函数的三个分支，避免「守卫放行 → 列表可见 → 运行期读不到」的口径分裂。
func ResolvePromptTemplateForUser(userID uint, templateID int) (*models.PromptTemplate, bool) {
	if db.Dao == nil || templateID <= 0 {
		return nil, false
	}
	// 桌面端语义（userID=0）：单用户环境，不过滤，直接按 ID 取。
	//
	// 024 批次 F1 修正：023 引入本函数时漏了这条分支 → 桌面端 Agent 选自己的
	// 私有模板（uid=1 的 19 个）会解析失败、系统提示词静默变空。
	// 违反不变量 I4「桌面端行为完全不变」。
	if userID == 0 {
		var desktop models.PromptTemplate
		if err := db.Dao.Where("id = ?", templateID).First(&desktop).Error; err == nil {
			return &desktop, true
		}
		return nil, false
	}
	// 1) 私有优先
	if userID > 0 {
		var own models.PromptTemplate
		if err := db.Dao.Where("id = ? AND user_id = ?", templateID, userID).First(&own).Error; err == nil {
			return &own, true
		}
	}
	// 2) 平台预置模板回落（实例级共享）
	var shared models.PromptTemplate
	if err := db.Dao.Where("id = ? AND user_id = ?", templateID, 0).First(&shared).Error; err == nil {
		return &shared, true
	}
	// 3) 已发布公共模板回落（发布者主动公开）
	var published models.PromptTemplate
	if err := db.Dao.Where("id = ? AND is_public = ?", templateID, true).First(&published).Error; err == nil {
		return &published, true
	}
	return nil, false
}

// GetPromptTemplateByIDWithVersion 按 ID 读取模板内容与版本号，供推荐/回测按提示词版本归因。
// 平台预置/桌面语义，不过滤（与 GetPromptTemplateByID 一致）。
//
// 023 批次 F3：**Web 端不得使用本函数** —— 它按 ID 直取，不做归属校验，
// 而模板 ID 来自客户端请求体（sysPromptId），可按 ID 遍历读出他人私有提示词全文。
// Web 端请改用 ResolvePromptTemplateForUser（私有优先 → 共享回落）。
func (t PromptTemplateApi) GetPromptTemplateByIDWithVersion(id int) (string, int) {
	prompt := &models.PromptTemplate{}
	db.Dao.Model(&models.PromptTemplate{}).Where("id=?", id).First(prompt)
	return prompt.Content, prompt.Version
}

// GetUserPromptTemplateByIDWithVersion 按 ID 读取用户私有模板内容与版本号。
// 014 批次 F05：userID>0 时只允许读取本用户的模板。
func (t PromptTemplateApi) GetUserPromptTemplateByIDWithVersion(id int, userID uint) (string, int) {
	prompt := &models.PromptTemplate{}
	q := applyUserFilter(db.Dao.Model(&models.PromptTemplate{}), userID)
	q.Where("id=?", id).First(prompt)
	return prompt.Content, prompt.Version
}

// ShortPromptHash 计算策略提示词的稳定短哈希（SHA-256 前 16 位十六进制）。
// 计算前对空白做归一化，避免无关空白差异把同一提示词判为不同版本；空串返回空。
func ShortPromptHash(s string) string {
	norm := strings.Join(strings.Fields(s), " ")
	if norm == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:8])
}

func NewPromptTemplateApi() *PromptTemplateApi {
	return &PromptTemplateApi{}
}

// 044: 上游 local REST API 所需方法（本批仅代码同步，Web 不暴露）
func (t PromptTemplateApi) GetPromptTemplateRecord(id int) *models.PromptTemplate {
	if id <= 0 {
		return nil
	}
	var prompt models.PromptTemplate
	if err := db.Dao.First(&prompt, id).Error; err != nil {
		return nil
	}
	return &prompt
}

// SavePromptTemplate 新建或更新模板，返回落库后的完整记录。
//
//   - ID 为 0：新建，Version 从 1 开始，Name 必填；
//   - ID > 0：更新，只有 Content 变化才让 Version 自增；Name/Type 传空表示保持不变。
//
// 与 AddPrompt 的差异只在于返回结构化结果（含新 ID 与版本），供本地 API 使用；
// AddPrompt 的中文返回串语义保持不变。
func (t PromptTemplateApi) SavePromptTemplate(template models.PromptTemplate) (*models.PromptTemplate, error) {
	name := strings.TrimSpace(template.Name)

	if template.ID == 0 {
		if name == "" {
			return nil, fmt.Errorf("模板名称不能为空")
		}
		rec := models.PromptTemplate{
			Name:    name,
			Content: template.Content,
			Type:    strings.TrimSpace(template.Type),
			Version: 1,
		}
		if err := db.Dao.Create(&rec).Error; err != nil {
			return nil, err
		}
		notifyPromptTemplateChanged(rec.ID)
		return &rec, nil
	}

	var cur models.PromptTemplate
	if err := db.Dao.First(&cur, template.ID).Error; err != nil {
		return nil, fmt.Errorf("模板 %d 不存在或已删除", template.ID)
	}

	version := cur.Version
	if version <= 0 {
		version = 1
	}
	updates := map[string]any{}
	if template.Content != cur.Content {
		version++
		updates["content"] = template.Content
		updates["version"] = version
	}
	if name != "" && name != cur.Name {
		updates["name"] = name
	}
	if typ := strings.TrimSpace(template.Type); typ != "" && typ != cur.Type {
		updates["type"] = typ
	}
	if len(updates) > 0 {
		if err := db.Dao.Model(&models.PromptTemplate{}).Where("id = ?", template.ID).Updates(updates).Error; err != nil {
			return nil, err
		}
	}
	notifyPromptTemplateChanged(template.ID)

	var out models.PromptTemplate
	if err := db.Dao.First(&out, template.ID).Error; err != nil {
		return nil, err
	}
	return &out, nil
}

func (t PromptTemplateApi) GetPromptTemplateByID(id int) string {
	prompt := &models.PromptTemplate{}
	db.Dao.Model(&models.PromptTemplate{}).Where("id=?", id).First(prompt)
	logger.SugaredLogger.Infof("GetPromptTemplateByID:%d %s", id, prompt.Content)
	return prompt.Content
}

// GetPromptTemplateByIDWithVersion 按 ID 读取模板内容与版本号，供推荐/回测按提示词版本归因。
func (t PromptTemplateApi) GetPromptTemplateByIDWithVersion(id int) (string, int) {
	prompt := &models.PromptTemplate{}
	db.Dao.Model(&models.PromptTemplate{}).Where("id=?", id).First(prompt)
	return prompt.Content, prompt.Version
}

// ShortPromptHash 计算策略提示词的稳定短哈希（SHA-256 前 16 位十六进制）。
// 计算前对空白做归一化，避免无关空白差异把同一提示词判为不同版本；空串返回空。
func ShortPromptHash(s string) string {
	norm := strings.Join(strings.Fields(s), " ")
	if norm == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:8])
}

func NewPromptTemplateApi() *PromptTemplateApi {
	return &PromptTemplateApi{}
}
