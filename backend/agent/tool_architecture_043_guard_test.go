package agent

import (
	"strings"
	"testing"
)

// tool_architecture_043_guard_test.go — 043 Wave3 工具检索架构守卫。
//
// 背景：01b 决策曾选「内置工具接 ToolSearch」，但 007 批次（提交 f4ca2516）
// 的实测注释已明确否决该方案（多轮往返 / KV-cache 打穿 / 工具搜不到即不存在）。
// 043 经勘察确认现有机制已达成「210+ 工具按需发现」目标，Wave3 改为验证加固：
// 本守卫锁定「内置常驻 + 仅 MCP 走 ToolSearch + 关键词裁剪」架构决策，
// 防止未来改动把内置工具下沉 ToolSearch 而重蹈实测退化（L-74）。

// TestToolArch043BuiltinStayStatic 锁定 splitStaticAndDynamicTools 只把动态
// （MCP）工具下沉 ToolSearch，内置工具恒留 staticTools。
func TestToolArch043BuiltinStayStatic(t *testing.T) {
	src := stripGoComments043(readSrc043(t, "agent.go"))

	// 架构锚点：splitStaticAndDynamicTools 仅按 IsDynamicTool 分流。
	// 注意逐行断言：源码 CRLF，跨行 \n 匹配不可靠（MEMORY 坑）。
	if !strings.Contains(src, "if tools.IsDynamicTool(t) {") {
		t.Fatal("splitStaticAndDynamicTools 必须只把 IsDynamicTool（MCP）工具下沉动态检索")
	}
	if !strings.Contains(src, "dynamicTools = append(dynamicTools, t)") {
		t.Fatal("动态工具必须分流到 dynamicTools")
	}
	// ToolSearch 中间件只允许注入 dynamicTools（MCP），不得注入全量 allTools。
	if strings.Contains(src, "DynamicTools: allTools") {
		t.Fatal("ToolSearch 禁止注入全量工具（内置下沉会打穿 KV-cache，007 实测否决）")
	}
	if !strings.Contains(src, "DynamicTools: dynamicTools") {
		t.Fatal("ToolSearch 只能注入 dynamicTools（MCP 工具）")
	}
	// 降级路径必须把动态工具放回常驻列表，否则工具凭空消失。
	if !strings.Contains(src, "staticTools = append(staticTools, dynamicTools...)") {
		t.Fatal("ToolSearch 创建失败时必须把动态工具放回常驻列表，禁止工具凭空消失")
	}
}

// TestToolArch043KeywordFilteringIntact 锁定 React/PlanExecute 的关键词裁剪链路。
func TestToolArch043KeywordFilteringIntact(t *testing.T) {
	src := stripGoComments043(readSrc043(t, "agent.go"))

	if !strings.Contains(src, "groups := tools.ClassifyQuestion(question)") {
		t.Fatal("工具注入必须经 ClassifyQuestion 按问题分组")
	}
	if !strings.Contains(src, "filtered := tools.FilterToolsByGroups(allTools, groups)") {
		t.Fatal("工具注入必须经 FilterToolsByGroups 裁剪，否则 210+ 工具全量注入")
	}
	// getToolsByQuestion 必须被模式分派调用（三种模式统一入口）。
	if !strings.Contains(src, "allTools := getToolsByQuestion(question, mcpCtx, mode == DeepAgents)") {
		t.Fatal("模式分派必须经 getToolsByQuestion，禁止绕过裁剪链路")
	}
}

// TestToolArch043ToolGroupRegistration 锁定分组登记的完整性与闲聊兜底。
func TestToolArch043ToolGroupRegistration(t *testing.T) {
	groupSrc := stripGoComments043(readSrc043(t, "tools/tool_groups.go"))

	// 未登记工具一律保留（向后兼容），但必须有 IsToolGrouped 让守护测试暴露静默失效。
	if !strings.Contains(groupSrc, "func IsToolGrouped(name string) bool") {
		t.Fatal("必须保留 IsToolGrouped，否则新增工具忘记登记会静默关闭裁剪")
	}
	// 常驻白名单必须存在（知识库/长期记忆/画像跨领域常驻）。
	if !strings.Contains(groupSrc, "var alwaysVisibleTools = map[string]string") {
		t.Fatal("必须保留 alwaysVisibleTools 跨领域常驻白名单")
	}
	// 闲聊兜底必须只保留 base 组，避免「你好」背着 180+ 工具 schema。
	if !strings.Contains(groupSrc, "if len(matched) == 1 && IsChitchatQuestion(question)") {
		t.Fatal("闲聊判定必须只保留 base 组")
	}
	chitchatBlock := groupSrc[strings.Index(groupSrc, "if len(matched) == 1 && IsChitchatQuestion(question)"):]
	if end := strings.Index(chitchatBlock, "return matched"); end < 0 || end > 200 {
		t.Fatal("闲聊分支必须提前 return matched，不得继续注入 coreResearchGroups")
	}
}
