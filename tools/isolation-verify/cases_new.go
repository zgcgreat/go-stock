//go:build !baseline

// cases_new.go —— 依赖 014 批次**新增符号**的用例（IV-22、IV-23）。
//
// 为什么单独拆文件：这批用例要引用 data.PlanUserIsolationCleanup /
// agent.UserRootDir / agent.SaveUserProfileByUserID 等修复后才存在的导出符号。
// 跑「修复前基线」时（-tags baseline）这些符号不存在，本文件会被编译期排除，
// 对应用例改由 cases_baseline.go 给出 SKIP（而不是整份工具编译失败）。
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go-stock/backend/agent"
	"go-stock/backend/data"
	"go-stock/backend/db"
)

// baselineBuild 标记当前不是基线构建。
const baselineBuild = false

// newSymbolCases 返回依赖新符号的用例。
func newSymbolCases() []Case {
	return []Case{
		{ID: "IV-22", AC: "AC-25", Title: "清洗命令默认 dry-run 且零写入", Run: iv22},
		{ID: "IV-23", AC: "AC-28", Title: "文件型存储按 userID 分目录并隔离", Run: iv23},
	}
}

// ---------------------------------------------------------------------------
// IV-22 清洗命令默认 dry-run 且零写入
// ---------------------------------------------------------------------------

func iv22(e *env) (string, error) {
	before, err := isolationFingerprint()
	if err != nil {
		return "", err
	}
	plan, err := data.PlanUserIsolationCleanup(db.Dao)
	if err != nil {
		return "", fmt.Errorf("生成清洗计划失败: %w", err)
	}
	after, err := isolationFingerprint()
	if err != nil {
		return "", err
	}
	if before != after {
		return "", fmt.Errorf("dry-run 改变了库内容（指纹 %s → %s），违反「零写入」约束", before, after)
	}
	if plan.Total() == 0 {
		return "", fmt.Errorf("清洗计划为空，用例失去判别力（应至少识别出历史扩散的密钥副本或孤儿 AI 配置）")
	}
	return fmt.Sprintf("dry-run 识别出 %d 项待办变更（密钥副本 %d / 孤儿 AI 配置 %d），库指纹未变，零写入成立",
		plan.Total(), len(plan.SecretResets), len(plan.AIConfigRelocations)), nil
}

// isolationFingerprint 计算 settings + ai_config 两张表的内容指纹。
func isolationFingerprint() (string, error) {
	var sb strings.Builder
	rows, err := db.Dao.Raw(
		"SELECT user_id, IFNULL(tushare_token,''), IFNULL(em_api_key,''), IFNULL(okx_api_key,''), " +
			"IFNULL(okx_secret_key,''), IFNULL(okx_passphrase,''), IFNULL(okx_live_api_key,''), " +
			"IFNULL(okx_live_secret_key,''), IFNULL(okx_live_passphrase,''), IFNULL(feishu_secret,''), " +
			"IFNULL(feishu_app_secret,''), IFNULL(deepseek_search_api_key,''), IFNULL(iwencai_api_key,''), " +
			"IFNULL(ding_robot,''), IFNULL(feishu_robot,''), IFNULL(profile_learn_ai_config_id,0) " +
			"FROM settings ORDER BY user_id").Rows()
	if err != nil {
		return "", fmt.Errorf("读取 settings 失败: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var userID uint
		var vals []any
		dest := make([]any, 0, 16)
		dest = append(dest, &userID)
		for i := 0; i < 15; i++ {
			var s string
			dest = append(dest, &s)
			vals = append(vals, &s)
		}
		if err := rows.Scan(dest...); err != nil {
			return "", fmt.Errorf("扫描 settings 行失败: %w", err)
		}
		fmt.Fprintf(&sb, "settings:%d:", userID)
		for _, v := range vals {
			fmt.Fprintf(&sb, "%v|", *v.(*string))
		}
		sb.WriteString("\n")
	}

	aiRows, err := db.Dao.Raw(
		"SELECT id, IFNULL(user_id, -1), IFNULL(name,''), IFNULL(api_key,''), IFNULL(base_url,'') " +
			"FROM ai_config ORDER BY id").Rows()
	if err != nil {
		return "", fmt.Errorf("读取 ai_config 失败: %w", err)
	}
	defer func() { _ = aiRows.Close() }()
	for aiRows.Next() {
		var id int64
		var userID int64
		var name, apiKey, baseURL string
		if err := aiRows.Scan(&id, &userID, &name, &apiKey, &baseURL); err != nil {
			return "", fmt.Errorf("扫描 ai_config 行失败: %w", err)
		}
		fmt.Fprintf(&sb, "ai_config:%d:%d:%s:%s:%s\n", id, userID, name, apiKey, baseURL)
	}

	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:8]), nil
}

// ---------------------------------------------------------------------------
// IV-23 文件型存储按 userID 分目录并隔离
// ---------------------------------------------------------------------------

func iv23(e *env) (string, error) {
	attackerID := e.ids[roleAttacker]
	victimID := e.ids[roleVictim]

	rootA := agent.UserRootDir(attackerID)
	rootB := agent.UserRootDir(victimID)
	if rootA == rootB {
		return "", fmt.Errorf("两个用户的根目录相同（%s），未按 userID 分目录", rootA)
	}
	if !strings.Contains(rootA, filepath.Join("users", fmt.Sprint(attackerID))) {
		return "", fmt.Errorf("攻击者根目录 %s 不含 users/<userID> 分层", rootA)
	}

	const contentA = "IV_PROFILE_ATTACKER_CONTENT"
	const contentB = "IV_PROFILE_VICTIM_CONTENT"
	api := agent.NewUserProfileApi()
	if err := api.SaveUserProfileByUserID(attackerID, contentA); err != nil {
		return "", fmt.Errorf("保存攻击者画像失败: %w", err)
	}
	if err := api.SaveUserProfileByUserID(victimID, contentB); err != nil {
		return "", fmt.Errorf("保存受害者画像失败: %w", err)
	}

	fileA := filepath.Join(rootA, "memory", "user_profile.md")
	fileB := filepath.Join(rootB, "memory", "user_profile.md")
	rawA, err := os.ReadFile(fileA)
	if err != nil {
		return "", fmt.Errorf("攻击者画像文件不存在（%s）：%w", fileA, err)
	}
	rawB, err := os.ReadFile(fileB)
	if err != nil {
		return "", fmt.Errorf("受害者画像文件不存在（%s）：%w", fileB, err)
	}
	if strings.Contains(string(rawA), contentB) {
		return "", fmt.Errorf("攻击者的画像文件里出现了受害者的内容")
	}
	if strings.Contains(string(rawB), contentA) {
		return "", fmt.Errorf("受害者的画像文件里出现了攻击者的内容")
	}
	// 读侧同样隔离
	gotA := api.GetUserProfileByUserID(attackerID)
	gotB := api.GetUserProfileByUserID(victimID)
	if strings.TrimSpace(gotA) != contentA {
		return "", fmt.Errorf("攻击者读到的画像不是自己的内容：%q", truncate(gotA, 120))
	}
	if strings.TrimSpace(gotB) != contentB {
		return "", fmt.Errorf("受害者读到的画像不是自己的内容：%q", truncate(gotB, 120))
	}
	return fmt.Sprintf("画像分别落在 %s 与 %s，两侧内容互不可见", truncate(fileA, 160), truncate(fileB, 160)), nil
}
