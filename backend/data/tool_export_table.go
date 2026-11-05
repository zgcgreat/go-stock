package data

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

func init() {
	registerToolHandler("ExportTableToXLSX", handleExportTableToXLSX)
}

// handleExportTableToXLSX 处理 ExportTableToXLSX 工具调用：把表格数据导出为 Excel 文件（写操作）
func handleExportTableToXLSX(o *OpenAi, funcArguments string, ctx *ToolContext) error {
	ctx.Ch <- map[string]any{
		"code":              1,
		"question":          ctx.Question,
		"chatId":            ctx.StreamResponseID,
		"model":             ctx.Model,
		"reasoning_content": "\r\n```\r\n🔧 开始调用工具：ExportTableToXLSX\r\n```\r\n",
		"time":              time.Now().Format(time.DateTime),
	}

	table, errMsg := ParseExportTable(funcArguments)
	if table == nil {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, errMsg)
		return nil
	}

	filePath, err := ExportTableToXLSXFile(*table, strings.TrimSpace(gjson.Get(funcArguments, "fileName").String()))
	if err != nil {
		appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
			ctx.CurrentCallID, ctx.FuncName, funcArguments, "导出 Excel 失败："+err.Error())
		return nil
	}

	appendToolMessages(ctx.Messages, ctx.CurrentAIContent.String(), ctx.ReasoningContentText.String(),
		ctx.CurrentCallID, ctx.FuncName, funcArguments,
		fmt.Sprintf("Excel 导出成功，共 %d 行：%s", len(table.Rows), filePath))
	return nil
}

// ParseExportTable 解析导出表格参数（columns/rows JSON）。纯函数，供两条链路复用与单测。
// 解析失败返回 (nil, 错误说明)。
func ParseExportTable(funcArguments string) (*ExportTableData, string) {
	args := gjson.Parse(funcArguments)
	columnsJson := args.Get("columns")
	rowsJson := args.Get("rows")
	if !columnsJson.IsArray() || len(columnsJson.Array()) == 0 {
		return nil, "请提供 columns 列定义数组（如 [{\"title\":\"代码\",\"key\":\"code\"},{\"title\":\"名称\",\"key\":\"name\"}]）。"
	}
	if !rowsJson.IsArray() || len(rowsJson.Array()) == 0 {
		return nil, "请提供 rows 行数据数组（如 [{\"code\":\"000001\",\"name\":\"平安银行\"}]）。"
	}

	var table ExportTableData
	table.SheetName = strings.TrimSpace(args.Get("sheetName").String())
	if table.SheetName == "" {
		table.SheetName = "AI导出"
	}
	if err := json.Unmarshal([]byte(columnsJson.Raw), &table.Columns); err != nil {
		return nil, "columns 格式无效：" + err.Error()
	}
	if err := json.Unmarshal([]byte(rowsJson.Raw), &table.Rows); err != nil {
		return nil, "rows 格式无效：" + err.Error()
	}
	return &table, ""
}

// ExportTableToXLSXFile 生成 XLSX 字节并落盘到 data/exports 目录，返回绝对路径。
func ExportTableToXLSXFile(table ExportTableData, fileName string) (string, error) {
	xlsx, err := NewStockDataApi().BuildTableXLSX(table)
	if err != nil {
		return "", err
	}

	dir, err := ensureExportsDir()
	if err != nil {
		return "", err
	}

	name := sanitizeExportFileName(fileName)
	if name == "" {
		name = "export_" + time.Now().Format("20060102_150405")
	}
	filePath := filepath.Join(dir, name+".xlsx")
	if err := os.WriteFile(filePath, xlsx, 0o644); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(filePath)
	if err != nil {
		return filePath, nil
	}
	return abs, nil
}

// ensureExportsDir 确保导出目录存在（工作目录下 data/exports）。
func ensureExportsDir() (string, error) {
	dir := filepath.Join("data", "exports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// sanitizeExportFileName 清理文件名：仅保留字母/数字/中文/下划线/中横线。
func sanitizeExportFileName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '_', r == '-', r >= 0x4e00 && r <= 0x9fff: // 中文
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "-_")
}
