package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/internal/middleware"
)

// UserSetting 用户设置模型
type UserSetting struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	UserID      uint      `gorm:"index" json:"userId"`
	Type        string    `json:"type"`
	Key         string    `json:"key"`
	Value       string    `json:"value"`
	Description string    `json:"description"`
}

func (UserSetting) TableName() string {
	return "user_settings"
}

// GetUserSettings 获取用户设置列表
func GetUserSettings(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	page, _ := strconv.Atoi(c.Query("page"))
	if page <= 0 {
		page = 1
	}

	pageSize, _ := strconv.Atoi(c.Query("pageSize"))
	if pageSize <= 0 {
		pageSize = 20
	}

	offset := (page - 1) * pageSize

	var total int64
	var settings []UserSetting

	query := db.Dao.Where("user_id = ?", userID)

	if key := c.Query("key"); key != "" {
		query = query.Where("key LIKE ?", "%"+key+"%")
	}

	if typeVal := c.Query("type"); typeVal != "" {
		query = query.Where("type LIKE ?", "%"+typeVal+"%")
	}

	if description := c.Query("description"); description != "" {
		query = query.Where("description LIKE ?", "%"+description+"%")
	}

	query.Model(&UserSetting{}).Count(&total)

	err := query.Offset(offset).Limit(pageSize).Order("created_at DESC").Find(&settings).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to fetch user settings",
			"message": "获取用户设置失败",
		})
		return
	}

	totalPages := total / int64(pageSize)
	if total%int64(pageSize) > 0 {
		totalPages++
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data": gin.H{
			"list":       settings,
			"total":      total,
			"page":       page,
			"pageSize":   pageSize,
			"totalPages": totalPages,
		},
	})
}

// SetUserSetting 设置用户设置
func SetUserSetting(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	var settingReq struct {
		Type        string `json:"type" binding:"required"`
		Key         string `json:"key" binding:"required"`
		Value       string `json:"value" binding:"required"`
		Description string `json:"description,omitempty"`
	}

	if err := c.ShouldBindJSON(&settingReq); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"details": err.Error(),
		})
		return
	}

	var existingSetting UserSetting
	result := db.Dao.Where("key = ? AND user_id = ?", settingReq.Key, userID).First(&existingSetting)
	if result.Error == nil {
		err := db.Dao.Model(&existingSetting).Where("id = ?", existingSetting.ID).Updates(UserSetting{
			Type:        settingReq.Type,
			Value:       settingReq.Value,
			Description: settingReq.Description,
		}).Error

		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error":   "Failed to update user setting",
				"message": "更新用户设置失败",
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"message": "User setting updated successfully",
			"data": gin.H{
				"type":        settingReq.Type,
				"key":         settingReq.Key,
				"value":       settingReq.Value,
				"description": settingReq.Description,
			},
		})
		return
	}

	newSetting := &UserSetting{
		UserID:      userID,
		Type:        settingReq.Type,
		Key:         settingReq.Key,
		Value:       settingReq.Value,
		Description: settingReq.Description,
	}

	if err := db.Dao.Create(newSetting).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to create user setting",
			"message": "创建用户设置失败",
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"code":    0,
		"message": "User setting created successfully",
		"data":    newSetting,
	})
}

// UpdateUserSetting 更新用户设置
func UpdateUserSetting(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	key := c.Param("key")
	if key == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Setting key is required",
			"message": "设置键不能为空",
		})
		return
	}

	var updateReq struct {
		Type        *string `json:"type"`
		Value       *string `json:"value"`
		Description *string `json:"description"`
	}

	if err := c.ShouldBindJSON(&updateReq); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"details": err.Error(),
		})
		return
	}

	var setting UserSetting
	result := db.Dao.Where("key = ? AND user_id = ?", key, userID).First(&setting)
	if result.Error != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "User setting not found",
			"message": "未找到对应的用户设置",
		})
		return
	}

	updates := make(map[string]interface{})

	if updateReq.Type != nil {
		updates["type"] = *updateReq.Type
	}

	if updateReq.Value != nil {
		updates["value"] = *updateReq.Value
	}

	if updateReq.Description != nil {
		updates["description"] = *updateReq.Description
	}

	if len(updates) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "No fields to update",
			"message": "没有可更新的字段",
		})
		return
	}

	err := db.Dao.Model(&setting).Where("id = ?", setting.ID).Updates(updates).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to update user setting",
			"message": "更新用户设置失败",
		})
		return
	}

	db.Dao.Where("id = ?", setting.ID).First(&setting)

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "User setting updated successfully",
		"data":    setting,
	})
}

// DeleteUserSetting 删除用户设置
func DeleteUserSetting(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)

	key := c.Param("key")
	if key == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Setting key is required",
			"message": "设置键不能为空",
		})
		return
	}

	var setting UserSetting
	result := db.Dao.Where("key = ? AND user_id = ?", key, userID).First(&setting)
	if result.Error != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "User setting not found",
			"message": "未找到对应的用户设置",
		})
		return
	}

	if err := db.Dao.Delete(&setting).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to delete user setting",
			"message": "删除用户设置失败",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "User setting deleted successfully",
	})
}

// GetAppConfig 获取应用配置（对应 Wails 的 GetConfig）
// GetAppConfig 读取应用配置
//
// 014 批次 T07（D1）：响应体经 data.ToPublicSettingConfig 白名单投影——
// 机密字段（密钥 / Webhook / Token）不出现在响应里，只输出 <字段名>Configured 布尔位。
func GetAppConfig(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	config := data.GetSettingConfigByUserID(userID)
	// 022 批次：AI 配置列表**不受 openAiEnable 开关影响**。
	//
	// 开关的语义是「是否发起 AI 调用」，不是「用户能否管理自己的 AI 配置」。
	// 若读路径被开关门控而写路径不受门控，就会出现数据丢失：
	// 用户 openAiEnable=false → 读回来的 aiConfigs 为空 → 保存设置时
	// UpdateConfigByUserID 收到空列表 → updateAiConfigsByUserID 把该用户的
	// 私有 AI 配置**整体删除**（用户只是改了别的设置，AI 配置却全没了）。
	//
	// 因此管理面（读 AI 配置列表）统一走 data.ListAIConfigsForUser：
	// 私有配置 + 共享配置回落，共享配置以真实 ID 返回（只存一份）。
	if config != nil {
		config.AiConfigs = data.ListAIConfigsForUser(userID)
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    data.ToPublicSettingConfig(config),
	})
}

// UpdateAppConfig 更新应用配置（对应 Wails 的 UpdateConfig）
func UpdateAppConfig(c *gin.Context) {
	userID, _ := middleware.GetUserIDFromContext(c)
	// 请求体一次性读入：既要绑定配置本体，又要取出 clearSensitiveFields（显式清除密钥）。
	// 分两次 ShouldBindJSON 会因为请求体已被读空而第二次必然失败。
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"details": err.Error(),
		})
		return
	}
	var config data.SettingConfig
	// 确保 Settings 指针被初始化，否则反序列化无法写入嵌入指针结构体
	config.Settings = &data.Settings{}
	if err := json.Unmarshal(body, &config); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request data",
			"details": err.Error(),
		})
		return
	}
	var clearReq struct {
		ClearSensitiveFields []string `json:"clearSensitiveFields"`
	}
	// 解析失败不阻断主流程（没有该字段是正常情况）
	_ = json.Unmarshal(body, &clearReq)

	if err := data.UpdateConfigByUserID(userID, &config); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    1,
			"message": err.Error(),
		})
		return
	}

	// 014 批次 T06/T07：显式清除机密字段。
	// 「留空 = 不修改」意味着常规保存无法删除密钥，因此提供显式清除入口：
	// 请求体可携带 clearSensitiveFields: ["tushareToken", ...]。
	//
	// 014 批次 F25（EDGE-11）：**逐字段收集错误，不中断主流程**。
	// 原实现遇到第一个失败就 return code:1 —— 而此时常规设置已经保存成功，
	// 用户收到「清除字段失败」会把整体保存误判为失败（配置其实已生效）。
	// 现在：常规保存的结果照常返回，清除失败以 message 追加说明。
	var clearErrs []string
	for _, field := range clearReq.ClearSensitiveFields {
		if err := data.ClearSensitiveSetting(userID, field); err != nil {
			clearErrs = append(clearErrs, fmt.Sprintf("%s：%v", field, err))
		}
	}

	// 回读最新配置（同样走脱敏投影，前端据此刷新「已配置」标记）
	latest := data.GetSettingConfigByUserID(userID)
	message := "配置更新成功"
	if len(clearErrs) > 0 {
		message = "配置已保存，但部分敏感字段清除失败：" + strings.Join(clearErrs, "；")
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": message,
		"data":    data.ToPublicSettingConfig(latest),
	})
}

// HealthCheck 健康检查
func HealthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":    "healthy",
		"service":   "go-stock-web-api",
		"timestamp": time.Now().Format(time.RFC3339),
	})
}
