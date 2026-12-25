package data

import (
	"encoding/json"

	"github.com/duke-git/lancet/v2/convertor"
)

// ---- 供 tools 子包使用的包内函数导出包装 ----

// ThsResultToMarkdown 将通联/同花顺搜索结果统一转换为 markdown 表格，供 tools 子包使用。
// 唯一调用方为 tools 子包的 SearchBk / SearchETF / SearchStockByIndicators 处理函数；原实现位于 openai_tools.go，
// 随 llm 拆分后 llm 包内已无调用方，故实现迁入本文件（data 对 tools 与 llm 均可见，避免 tools → llm 的反向依赖）。
func ThsResultToMarkdown(res map[string]any, title string) string {
	if convertor.ToString(res["code"]) != "100" {
		return "无符合条件的数据"
	}

	resData, ok := res["data"].(map[string]any)
	if !ok {
		return "无符合条件的数据"
	}
	result, ok := resData["result"].(map[string]any)
	if !ok {
		return "无符合条件的数据"
	}

	dataList, ok := result["dataList"].([]any)
	if !ok {
		return "无符合条件的数据"
	}
	columns, ok := result["columns"].([]any)
	if !ok {
		return "无符合条件的数据"
	}

	headers := map[string]string{}
	for _, v := range columns {
		d := v.(map[string]any)
		colTitle := convertor.ToString(d["title"])
		if dm := convertor.ToString(d["dateMsg"]); dm != "" {
			colTitle += "[" + dm + "]"
		}
		if u := convertor.ToString(d["unit"]); u != "" {
			colTitle += "(" + u + ")"
		}
		headers[d["key"].(string)] = colTitle
	}

	table := &[]map[string]any{}
	for _, v := range dataList {
		d := v.(map[string]any)
		row := map[string]any{}
		for key, colTitle := range headers {
			row[colTitle] = convertor.ToString(d[key])
		}
		*table = append(*table, row)
	}

	jsonData, _ := json.Marshal(*table)
	markdownTable, _ := JSONToMarkdownTable(jsonData)
	return "\r\n### " + title + "：\r\n" + markdownTable + "\r\n"
}

// ---- TdxHooks nil 保护包装的导出转发（供 tools 子包调用；tools → tdx 会成环，故 tdx 域仍经钩子表）----

// TdxHooksGetF10Data 通达信 F10 公司资料（经 TdxHooks 转发，包内实现见 TdxHooks.getF10Data）。
func TdxHooksGetF10Data(stockCode string) *TdxCompanyInfoBundle {
	return TdxHooks.getF10Data(stockCode)
}

// TdxHooksGetF10CategoryList 通达信 F10 分类列表（经 TdxHooks 转发，包内实现见 TdxHooks.getF10CategoryList）。
func TdxHooksGetF10CategoryList(stockCode string) *[]TdxCompanyCategory {
	return TdxHooks.getF10CategoryList(stockCode)
}

// TdxHooksGetF10CategoryContent 通达信 F10 分类内容（经 TdxHooks 转发，包内实现见 TdxHooks.getF10CategoryContent）。
func TdxHooksGetF10CategoryContent(stockCode, categoryName string) *TdxCompanyInfoSection {
	return TdxHooks.getF10CategoryContent(stockCode, categoryName)
}

// TdxHooksGetFinanceInfo 通达信财务信息（经 TdxHooks 转发，包内实现见 TdxHooks.getFinanceInfo）。
func TdxHooksGetFinanceInfo(stockCode string) *TdxFinanceInfo {
	return TdxHooks.getFinanceInfo(stockCode)
}

// TdxHooksGetXDXRInfo 通达信除权除息信息（经 TdxHooks 转发，包内实现见 TdxHooks.getXDXRInfo）。
func TdxHooksGetXDXRInfo(stockCode string) *[]TdxXDXRItem {
	return TdxHooks.getXDXRInfo(stockCode)
}

// TdxHooksGetMACSymbolBelongBoard MAC 标的所属板块（经 TdxHooks 转发，包内实现见 TdxHooks.getMACSymbolBelongBoard）。
func TdxHooksGetMACSymbolBelongBoard(stockCode string) *[]MACBelongBoardItem {
	return TdxHooks.getMACSymbolBelongBoard(stockCode)
}

// TdxHooksGetMACCapitalFlow MAC 资金流向（经 TdxHooks 转发，包内实现见 TdxHooks.getMACCapitalFlow）。
func TdxHooksGetMACCapitalFlow(stockCode string) *MACCapitalFlowData {
	return TdxHooks.getMACCapitalFlow(stockCode)
}
