package data

// 本文件是 022 批次「用户隔离边界修正」的语义层，提供 AI 配置的
// **私有隔离 / 共享只存一份**的统一实现。
//
// ## 背景（021 遗留 + 022 新发现）
//
// 014 批次为 Web 端引入用户隔离时，把「全局 AI 配置」的处理实现成了
// **复制**：GetSettingConfigByUserID 在用户没有配置行时，把全局 AI 配置
// 复制成 ID=0 的内存副本交给前端；前端整份回写时，写入层又把这些
// ID=0 的副本当成「新配置」逐条 Create —— 于是每保存一次设置，
// 库里就多出一份共享配置的私有副本。
//
// 实测：user_id=1 名下 80 行 ai_config，11 个配置各重复 8 / 4 / 2 次。
// 这与「所有用户都能看到的数据只存一份」的原则直接冲突。
//
// ## 语义（本批次确立）
//
//   - **私有配置**（user_id = 用户）：用户自己新建 / 修改的，只有本人能改能删 → 隔离；
//   - **共享配置**（user_id = 0）：实例级配置，所有用户都能看到 → **物理上只存一份**，
//     用户对它只有**只读引用**权；
//   - 运行时解析：**私有优先 → 共享回落**（ResolveAIConfigForUser 是唯一口径）；
//   - 写入时：绝不修改 / 删除共享行；用户对共享行有实质改动时，
//     落成一条**私有覆盖行**（凭据不继承，用户需自行填写自己的 key）。
//
// 密钥类字段（apiKey / extraHeaders）无论共享还是私有，**响应恒脱敏**
// （见 user_filter.go 的 ToPublicAIConfig）。

import (
	"strconv"
	"strings"

	"go-stock/backend/db"
)

// ListAIConfigsForUser 返回用户可见的 AI 配置列表。
//
// 语义：**私有配置 + 共享配置回落合并**。
//   - 私有配置（user_id = userID）排在前面，用户可编辑 / 可删除；
//   - 共享配置（user_id = 0）排在后面，用户只读；
//   - 若私有配置与某条共享配置**内容完全相同**（同一份配置被复制过），
//     只保留私有那一条，避免列表里出现两份一样的配置。
//
// userID == 0（桌面端单用户语义）时只返回共享配置，与 GetSettingConfig 口径一致。
func ListAIConfigsForUser(userID uint) []*AIConfig {
	if db.Dao == nil {
		return nil
	}
	out := make([]*AIConfig, 0, 8)
	seen := make(map[string]struct{}, 8)

	var private []*AIConfig
	if userID > 0 {
		db.Dao.Model(&AIConfig{}).Where("user_id = ?", userID).Order("id asc").Find(&private)
	}
	for _, c := range private {
		if c == nil {
			continue
		}
		out = append(out, c)
		seen[aiConfigFingerprint(c)] = struct{}{}
	}

	var shared []*AIConfig
	db.Dao.Model(&AIConfig{}).Where("user_id = ?", 0).Order("id asc").Find(&shared)
	for _, c := range shared {
		if c == nil {
			continue
		}
		fp := aiConfigFingerprint(c)
		if _, dup := seen[fp]; dup {
			// 私有侧已有一份完全相同的配置 → 不重复展示共享那条
			continue
		}
		seen[fp] = struct{}{}
		out = append(out, c)
	}
	return out
}

// ResolveAIConfigForUser 按「私有优先 → 共享回落」解析一条 AI 配置。
//
// 这是**运行时唯一的解析口径**：定时任务、Agent 对话、长期记忆等所有
// 需要按 ID 取 AI 配置的地方都必须走它，避免「建任务时选得到、跑任务时取不到」
// 的口径分裂（021 批次 L-26 教训）。
//
// 共享行必须带 user_id = 0 条件：桌面端与 Web 端共用同一个 stock.db，
// 若不加该条件，某个 Web 用户的私有配置会被当成全局配置取走。
func ResolveAIConfigForUser(userID uint, aiConfigID int) (*AIConfig, bool) {
	if db.Dao == nil || aiConfigID <= 0 {
		return nil, false
	}
	// 1) 私有优先
	if userID > 0 {
		var cfg AIConfig
		if err := db.Dao.Where("id = ? AND user_id = ?", aiConfigID, userID).First(&cfg).Error; err == nil {
			return &cfg, true
		}
	}
	// 2) 共享回落
	var shared AIConfig
	if err := db.Dao.Where("id = ? AND user_id = ?", aiConfigID, 0).First(&shared).Error; err == nil {
		return &shared, true
	}
	return nil, false
}

// SharedAIConfigsByID 返回共享配置（user_id = 0）按 ID 索引的表。
//
// 写入路径用它识别「前端提交来的这条配置其实是共享配置」——
// 共享配置不能被单个用户改写，更不能被删。
func SharedAIConfigsByID() map[uint]*AIConfig {
	out := make(map[uint]*AIConfig)
	if db.Dao == nil {
		return out
	}
	var shared []*AIConfig
	db.Dao.Model(&AIConfig{}).Where("user_id = ?", 0).Find(&shared)
	for _, c := range shared {
		if c == nil {
			continue
		}
		out[c.ID] = c
	}
	return out
}

// aiConfigContentEqual 比较两条配置的**非机密**内容是否实质相同。
//
// 刻意不比较 apiKey / extraHeaders：机密字段遵循「留空 = 不修改」语义，
// 前端回写时本来就拿不到原值，拿空值来比较会把「没改」误判成「改了」。
func aiConfigContentEqual(a, b *AIConfig) bool {
	if a == nil || b == nil {
		return false
	}
	return a.Name == b.Name &&
		a.BaseUrl == b.BaseUrl &&
		a.ModelName == b.ModelName &&
		a.ModelType == b.ModelType &&
		a.MaxTokens == b.MaxTokens &&
		a.ContextWindow == b.ContextWindow &&
		a.Temperature == b.Temperature &&
		a.TimeOut == b.TimeOut &&
		a.HttpProxy == b.HttpProxy &&
		a.HttpProxyEnabled == b.HttpProxyEnabled &&
		a.Thinking == b.Thinking &&
		a.SupportVision == b.SupportVision &&
		a.EmbeddingModel == b.EmbeddingModel
}

// aiConfigFingerprint 计算一条配置的**内容指纹**，用于识别「完全重复的配置」。
//
// 字段归一化规则：字符串去首尾空白；数值列统一按字符串比较。
// SessionId 不参与指纹（它是会话级标识，不是配置身份的一部分）。
func aiConfigFingerprint(c *AIConfig) string {
	if c == nil {
		return ""
	}
	parts := []string{
		strings.TrimSpace(c.Name),
		strings.TrimSpace(c.BaseUrl),
		strings.TrimSpace(c.ModelName),
		strings.TrimSpace(c.ModelType),
		strconv.Itoa(c.MaxTokens),
		strconv.Itoa(c.ContextWindow),
		strconv.FormatFloat(c.Temperature, 'f', -1, 64),
		strconv.Itoa(c.TimeOut),
		strings.TrimSpace(c.HttpProxy),
		strconv.FormatBool(c.HttpProxyEnabled),
		strconv.FormatBool(c.Thinking),
		strconv.FormatBool(c.SupportVision),
		strings.TrimSpace(c.EmbeddingModel),
		strings.TrimSpace(c.ApiKey),
		strings.TrimSpace(c.ExtraHeaders),
	}
	return strings.Join(parts, "\x00")
}
