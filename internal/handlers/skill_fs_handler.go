package handlers

// skill_fs_handler.go — 011 批次：文件系统技能管理 Web 端对齐桌面。
// 桌面端对应 app.go 的 ImportSkillFromBase64/PackSkillToBase64/Enable|Disable|DeleteFilesystemSkill/
// UpdateFilesystemSkillDescription；语义逐行对齐（启停 = SKILL.md ↔ SKILL.md.disabled 重命名），
// 使同一 skills 目录在桌面/Web 两侧状态互通。写操作全部挂 AdminRequired（多用户隔离）。

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"go-stock/backend/logger"
)

// FsSkillImportHandler POST /skills/filesystem/import  body: {contentBase64}
// 从技能广场下载的 base64 zip 技能包导入服务器 skills 目录（校验规则与桌面一致）。
func FsSkillImportHandler(c *gin.Context) {
	var req struct {
		ContentBase64 string `json:"contentBase64"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.ContentBase64))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能包解码失败: " + err.Error()})
		return
	}
	if len(raw) == 0 {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能包内容为空"})
		return
	}
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能包不是有效的 ZIP 文件: " + err.Error()})
		return
	}

	// 验证包含 SKILL.md，并确定技能目录名（与桌面 ImportSkillPackage 规则一致）
	var skillDirName string
	hasSkillMd := false
	for _, f := range reader.File {
		if strings.Contains(f.Name, "..") {
			c.JSON(http.StatusOK, gin.H{"code": 1, "message": "压缩包包含非法路径: " + f.Name})
			return
		}
		base := filepath.Base(f.Name)
		if base == "SKILL.md" && !f.FileInfo().IsDir() {
			hasSkillMd = true
			dir := filepath.Dir(f.Name)
			if dir == "." || dir == "" {
				skillDirName = "imported-skill"
			} else {
				skillDirName = strings.SplitN(filepath.ToSlash(dir), "/", 2)[0]
			}
			break
		}
	}
	if !hasSkillMd {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能包中未找到 SKILL.md 文件，不是有效的技能包"})
		return
	}

	skillDirName = sanitizeSkillDirName(skillDirName)
	if skillDirName == "" {
		skillDirName = "imported-skill"
	}

	targetDir := filepath.Join(skillsDir(), skillDirName)
	if _, err := os.Stat(targetDir); err == nil {
		os.RemoveAll(targetDir)
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "创建技能目录失败: " + err.Error()})
		return
	}

	const maxFileSize = 10 * 1024 * 1024
	var totalSize int64
	const maxTotalSize = 100 * 1024 * 1024
	for _, f := range reader.File {
		// zip 顶层目录名与技能目录名一致时剥离前缀，避免解压后双层嵌套
		name := filepath.ToSlash(f.Name)
		prefix := skillDirName + "/"
		if strings.HasPrefix(name, prefix) {
			name = strings.TrimPrefix(name, prefix)
		}
		if name == "" {
			continue
		}

		if f.FileInfo().IsDir() {
			os.MkdirAll(filepath.Join(targetDir, name), 0o755)
			continue
		}

		if f.UncompressedSize64 > maxFileSize {
			os.RemoveAll(targetDir)
			c.JSON(http.StatusOK, gin.H{"code": 1, "message": "文件过大（超过10MB）: " + f.Name})
			return
		}
		totalSize += int64(f.UncompressedSize64)
		if totalSize > maxTotalSize {
			os.RemoveAll(targetDir)
			c.JSON(http.StatusOK, gin.H{"code": 1, "message": "压缩包总大小超过 100MB 限制"})
			return
		}

		rc, err := f.Open()
		if err != nil {
			os.RemoveAll(targetDir)
			c.JSON(http.StatusOK, gin.H{"code": 1, "message": "解压失败: " + err.Error()})
			return
		}

		fullPath := filepath.Join(targetDir, name)
		os.MkdirAll(filepath.Dir(fullPath), 0o755)

		outFile, err := os.Create(fullPath)
		if err != nil {
			rc.Close()
			os.RemoveAll(targetDir)
			c.JSON(http.StatusOK, gin.H{"code": 1, "message": "创建文件失败: " + err.Error()})
			return
		}

		// 限制实际解压字节数（zip 头声明大小可被伪造，不能仅信任 UncompressedSize64）
		written, err := io.Copy(outFile, io.LimitReader(rc, maxFileSize+1))
		rc.Close()
		outFile.Close()
		if err != nil {
			os.RemoveAll(targetDir)
			c.JSON(http.StatusOK, gin.H{"code": 1, "message": "写入文件失败: " + err.Error()})
			return
		}
		if written > maxFileSize {
			os.RemoveAll(targetDir)
			c.JSON(http.StatusOK, gin.H{"code": 1, "message": "文件过大（超过10MB）: " + f.Name})
			return
		}
	}

	logger.SugaredLogger.Infof("技能广场技能导入成功(Web): %s -> %s", skillDirName, targetDir)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "技能 '" + skillDirName + "' 导入成功"})
}

// FsSkillPackHandler GET /skills/filesystem/:dirName/pack
// 将服务器 skills 目录下的技能打包为 base64 zip（技能广场上传用）。
func FsSkillPackHandler(c *gin.Context) {
	dirName := sanitizeSkillDirName(c.Param("dirName"))
	if dirName == "" {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "无效的技能目录名"})
		return
	}
	skillPath := filepath.Join(skillsDir(), dirName)
	if _, err := os.Stat(skillPath); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "技能目录不存在: " + dirName})
		return
	}
	skillMdPath := filepath.Join(skillPath, skillMdFileName)
	if _, err := os.Stat(skillMdPath); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "技能目录中缺少 SKILL.md，不是有效的技能"})
		return
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var fileCount int
	var totalSize int64
	err := filepath.Walk(skillPath, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() {
			return nil
		}
		totalSize += info.Size()
		rel, _ := filepath.Rel(skillPath, path)
		header := &zip.FileHeader{Name: dirName + "/" + filepath.ToSlash(rel), Method: zip.Deflate}
		w, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, src)
		src.Close()
		if err == nil {
			fileCount++
		}
		return err
	})
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "打包失败: " + err.Error()})
		return
	}
	if err := zw.Close(); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "完成压缩包失败: " + err.Error()})
		return
	}
	const maxShareTotal = 2 * 1024 * 1024 // 与服务端技能包 2MB 限制保持一致
	if totalSize > maxShareTotal {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": fmt.Sprintf("技能总大小 %.1fMB 超过分享上限 2MB", float64(totalSize)/1024/1024)})
		return
	}

	name, description := dirName, ""
	if data, err := os.ReadFile(skillMdPath); err == nil {
		info := parseSkillFrontmatter(string(data))
		if info.Name != "" {
			name = info.Name
		}
		description = info.Description
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "打包成功", "data": gin.H{
		"dirName":     dirName,
		"name":        name,
		"description": description,
		"content":     base64.StdEncoding.EncodeToString(buf.Bytes()),
		"fileCount":   fileCount,
		"packageSize": buf.Len(),
	}})
}

// FsSkillEnableHandler POST /skills/filesystem/:dirName/enable（SKILL.md.disabled → SKILL.md）
func FsSkillEnableHandler(c *gin.Context) {
	dirName := sanitizeSkillDirName(c.Param("dirName"))
	if dirName == "" {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "无效的技能目录名"})
		return
	}
	disabledPath := filepath.Join(skillsDir(), dirName, skillMdDisabledName)
	if _, err := os.Stat(disabledPath); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能不存在或已处于启用状态: " + dirName})
		return
	}
	enabledPath := filepath.Join(skillsDir(), dirName, skillMdFileName)
	if _, err := os.Stat(enabledPath); err == nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能已处于启用状态: " + dirName})
		return
	}
	if err := os.Rename(disabledPath, enabledPath); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "启用失败: " + err.Error()})
		return
	}
	logger.SugaredLogger.Infof("技能已启用(Web): %s", dirName)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "技能 '" + dirName + "' 已启用"})
}

// FsSkillDisableHandler POST /skills/filesystem/:dirName/disable（SKILL.md → SKILL.md.disabled）
func FsSkillDisableHandler(c *gin.Context) {
	dirName := sanitizeSkillDirName(c.Param("dirName"))
	if dirName == "" {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "无效的技能目录名"})
		return
	}
	enabledPath := filepath.Join(skillsDir(), dirName, skillMdFileName)
	if _, err := os.Stat(enabledPath); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能不存在或已处于停用状态: " + dirName})
		return
	}
	disabledPath := filepath.Join(skillsDir(), dirName, skillMdDisabledName)
	if err := os.Rename(enabledPath, disabledPath); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "停用失败: " + err.Error()})
		return
	}
	logger.SugaredLogger.Infof("技能已停用(Web): %s", dirName)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "技能 '" + dirName + "' 已停用，对下一次对话即时生效"})
}

// FsSkillDeleteHandler DELETE /skills/filesystem/:dirName
func FsSkillDeleteHandler(c *gin.Context) {
	dirName := sanitizeSkillDirName(c.Param("dirName"))
	if dirName == "" {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "无效的技能目录名"})
		return
	}
	target := filepath.Join(skillsDir(), dirName)
	if _, err := os.Stat(target); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能目录不存在: " + dirName})
		return
	}
	if err := os.RemoveAll(target); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "删除失败: " + err.Error()})
		return
	}
	logger.SugaredLogger.Infof("技能已删除(Web): %s", dirName)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "技能 '" + dirName + "' 已删除"})
}

// FsSkillUpdateDescriptionHandler PUT /skills/filesystem/:dirName/description  body: {description}
// 行级替换 SKILL.md frontmatter 的 description 字段（与桌面一致：保证 frontmatter 其他字段
// 与正文格式完全不被改动；无 frontmatter 时补建；CRLF 保留）。
func FsSkillUpdateDescriptionHandler(c *gin.Context) {
	dirName := sanitizeSkillDirName(c.Param("dirName"))
	if dirName == "" {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "无效的技能目录名"})
		return
	}
	var req struct {
		Description string `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}
	filePath := filepath.Join(skillsDir(), dirName, skillMdFileName)
	if _, err := os.Stat(filePath); err != nil {
		filePath = filepath.Join(skillsDir(), dirName, skillMdDisabledName)
		if _, err := os.Stat(filePath); err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 1, "message": "技能不存在: " + dirName})
			return
		}
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "读取技能文件失败: " + err.Error()})
		return
	}
	updated, err := replaceFrontmatterDescription(string(data), req.Description, dirName)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "修改失败: " + err.Error()})
		return
	}
	if err := os.WriteFile(filePath, []byte(updated), 0644); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "写入技能文件失败: " + err.Error()})
		return
	}
	logger.SugaredLogger.Infof("技能描述已更新(Web): %s", dirName)
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "描述已更新"})
}

// replaceFrontmatterDescription / yamlDoubleQuote：与桌面 app.go 同名函数逐行一致的平移版。
// 行级处理而非 YAML 反序列化回写；支持单行值（含引号）、块标量（| / |- / > / >- 及缩进行）；无 frontmatter 补建。
func replaceFrontmatterDescription(content, description, fallbackName string) (string, error) {
	newDescLine := "description: " + yamlDoubleQuote(description)

	// 统一按 \n 处理；原文件为 CRLF 时最终恢复，避免整文件换行符被改动
	usedCRLF := strings.Contains(content, "\r\n")
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	// 无 frontmatter（首行不是 ---）：补建，name 取目录名
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		out := "---\nname: " + fallbackName + "\n" + newDescLine + "\n---\n\n" + normalized
		if usedCRLF {
			out = strings.ReplaceAll(out, "\n", "\r\n")
		}
		return out, nil
	}

	// 定位闭合 ---；未闭合视为无 frontmatter
	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			endIdx = i
			break
		}
	}
	if endIdx == -1 {
		return "", fmt.Errorf("SKILL.md frontmatter 未闭合（缺少结束 ---）")
	}

	// 在 frontmatter 内定位 description 行（顶层键，无缩进）
	descIdx := -1
	for i := 1; i < endIdx; i++ {
		if strings.HasPrefix(lines[i], "description:") {
			descIdx = i
			break
		}
	}

	if descIdx >= 0 {
		// 块标量值（| / |- / > / >- 等）：连同后续缩进行一并移除
		indicator := strings.TrimSpace(strings.TrimPrefix(lines[descIdx], "description:"))
		if indicator == "|" || indicator == "|-" || indicator == "|+" ||
			indicator == ">" || indicator == ">-" || indicator == ">+" {
			last := descIdx
			for i := descIdx + 1; i < endIdx; i++ {
				if lines[i] == "" || strings.HasPrefix(lines[i], " ") || strings.HasPrefix(lines[i], "\t") {
					last = i
				} else {
					break
				}
			}
			lines = append(lines[:descIdx], append([]string{newDescLine}, lines[last+1:]...)...)
		} else {
			lines[descIdx] = newDescLine
		}
	} else {
		// 无 description 字段：插入到 name 行之后，否则插到 frontmatter 首行
		insertAt := 1
		for i := 1; i < endIdx; i++ {
			if strings.HasPrefix(lines[i], "name:") {
				insertAt = i + 1
				break
			}
		}
		lines = append(lines[:insertAt], append([]string{newDescLine}, lines[insertAt:]...)...)
	}

	out := strings.Join(lines, "\n")
	if usedCRLF {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return out, nil
}

// yamlDoubleQuote 将字符串编码为 YAML 双引号标量（转义反斜杠、双引号与控制字符）。
func yamlDoubleQuote(s string) string {
	return "\"" + strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"\n", `\n`,
		"\r", `\r`,
		"\t", `\t`,
	).Replace(s) + "\""
}
