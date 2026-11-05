package tools

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// 014 批次 F14：Agent 工具层的用户隔离静态守卫。
//
// 背景
// ----
// 013 批次审计只覆盖了 HTTP handler 路径，漏掉了 Agent 工具层。
// 实战中 170 个工具用无 ctx 构造器（NewDataToolWrapper），
// 其中 5 个直接读取用户私有数据（交易记录 / 自选股 / 分组 / 提示词 / 操作计划），
// 导致普通用户在 AI 对话里能问到他人数据（BLIND-01~BLIND-05）。
//
// 本守卫把这条约束固化为机器判据：
//   1. 涉及用户私有数据的工具，**必须**用 NewDataToolWrapperWithCtx 构造；
//   2. 这些工具的 handler 体里**必须**出现归属来源（agentUserID(ctx)）；
//   3. data 层对应的查询函数**必须**带 userID 维度。
//
// 这样今后新增工具时，若忘了透传归属，测试会直接失败并指出工具名与行号。

// mustPassUserIDTools 是「涉及用户私有数据、必须走 ctx 工具链」的工具名清单。
//
// 判定依据：该工具的返回值来自带 user_id 维度的表
// （trading_records / followed_stock / stock_groups / group_stock_info /
// prompt_templates / daily_operation_plans）。
var mustPassUserIDTools = []string{
	"GetTradingRecordList",
	"GetTradingRecordStatistics",
	"GetFollowedStocks",
	"GetStockGroups",
	"ListPromptTemplates",
	"GetPromptTemplate",
	"AddDailyOperationPlan",
	"GetDailyOperationPlanList",
	"UpdateDailyOperationPlan",
	"UpdateDailyOperationPlanStatus",
}

// toolSourceFile 是本包内承载全部工具定义的文件。
const toolSourceFile = "data_tools_wrapper.go"

func readToolSource(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(toolSourceFile)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", toolSourceFile, err)
	}
	return string(b)
}

// toolBlock 提取某个工具定义的源码块：从 `tools = append(tools, NewDataToolWrapper...`
// 开始，到对应的 `))` 结束（即下一个工具注册之前）。
//
// 014 批次 F31（GAP-07）：原实现用 `strings.Index(src, "\"ToolName\"")` 定位工具名，
// 而工具的**描述字符串里也常含工具名**（如 "GetFollowedStocks" 的描述提到本工具名），
// 导致 `idx` 命中的是描述而非注册行 → 块边界错位 → 后续对块的断言被**静默跳过**
// （守卫显示 PASS，实则什么都没检查）。这正是 GAP-02 能在守卫全绿的情况下漏网的原因。
//
// 修法：定位「注册行」而不是「任意引号包裹的名字」——
// 必须形如 `NewDataToolWrapper...(` 之后紧跟换行 + 制表符 + 引号 + 工具名 + 引号 + 逗号。
func toolBlock(src, toolName string) (string, int, bool) {
	// 逐个查找构造器调用点，在其后的紧邻位置匹配工具名注册行
	const ctor = "tools = append(tools, NewDataToolWrapper"
	searchFrom := 0
	for {
		ctorIdx := strings.Index(src[searchFrom:], ctor)
		if ctorIdx < 0 {
			return "", 0, false
		}
		ctorIdx += searchFrom
		// 从构造器调用点往后找该工具名的**注册行**
		// 形如：\n\t\t"ToolName",
		regPat := "\n\t\t\"" + toolName + "\","
		rel := strings.Index(src[ctorIdx:], regPat)
		if rel < 0 {
			// 该构造器不是目标工具，继续往后找下一个构造器
			searchFrom = ctorIdx + len(ctor)
			continue
		}
		idx := ctorIdx + rel
		// 往前找最近的 tools = append( —— 即本工具所属的注册块起点
		start := strings.LastIndex(src[:idx], ctor)
		if start < 0 {
			return "", 0, false
		}
		// 往后找下一个工具注册作为块尾
		next := strings.Index(src[idx:], ctor)
		end := len(src)
		if next > 0 {
			end = idx + next
		}
		return src[start:end], start, true
	}
}

// TestPrivateDataToolsMustUseCtxConstructor 断言：涉及用户私有数据的工具
// 全部用 NewDataToolWrapperWithCtx 构造（而非无 ctx 版本）。
func TestPrivateDataToolsMustUseCtxConstructor(t *testing.T) {
	src := readToolSource(t)

	for _, name := range mustPassUserIDTools {
		block, _, ok := toolBlock(src, name)
		if !ok {
			t.Errorf("工具 %s 未在 %s 中找到（工具被改名或删除？需同步本守卫清单）", name, toolSourceFile)
			continue
		}
		if !strings.Contains(block, "NewDataToolWrapperWithCtx(") {
			t.Errorf("工具 %s 涉及用户私有数据，必须用 NewDataToolWrapperWithCtx 构造；"+
				"当前用的是无 ctx 版本 → Agent 工具层拿不到归属，会读到他人数据", name)
		}
	}
}

// TestPrivateDataToolsMustReferenceUserID 断言：这些工具的 handler 体里
// 出现了归属来源（agentUserID(ctx)），而不是硬编码或完全缺失。
func TestPrivateDataToolsMustReferenceUserID(t *testing.T) {
	src := readToolSource(t)

	for _, name := range mustPassUserIDTools {
		block, _, ok := toolBlock(src, name)
		if !ok {
			continue // 已在上一条用例里报错
		}
		if !strings.Contains(block, "agentUserID(ctx)") {
			t.Errorf("工具 %s 的 handler 未引用 agentUserID(ctx)；"+
				"归属必须取自 ctx（服务端注入），不得信任模型入参", name)
		}
	}
}

// TestNoUserIDArgumentFromModel 断言：工具参数表里不存在 userId / userID 这类
// 归属类入参 —— 归属只能由服务端注入，模型传入的归属一律不可信。
func TestNoUserIDArgumentFromModel(t *testing.T) {
	src := readToolSource(t)

	// 形如 "userId": { ... } 或 "userID": { ... }
	re := regexp.MustCompile(`"(?i)user_?id"\s*:\s*\{`)
	ms := re.FindAllString(src, -1)
	if len(ms) > 0 {
		t.Errorf("工具参数表中出现归属类入参 %v（%d 处）："+
			"userID 必须由服务端从 ctx 注入，模型传入的归属不可信", ms, len(ms))
	}
}

// TestUserIDPropagatedToDataLayer 断言：工具调用 data 层「带 userID 维度」的
// 查询函数时，必须把归属一起传下去。
//
// 覆盖的 data 层函数都支持变参 userID（不传 = 桌面端不过滤），
// 因此漏传不会编译报错，只会静默返回全站数据 —— 必须靠静态检查守住。
//
// 归属的合法写法有两种：
//
//	① 直接内联：GetFollowList(0, agentUserID(ctx))
//	② 先赋值到局部变量：uid := agentUserID(ctx) → GetFollowList(0, uid)
//
// 变量名以所在工具块内实际赋值为准，不做硬编码猜测。
func TestUserIDPropagatedToDataLayer(t *testing.T) {
	src := readToolSource(t)

	targets := []string{
		"GetTradingRecordList(data.TradingRecordListQuery{",
		"GetTradingRecordStatistics(",
		"GetFollowList(",
		"GetFollowedStockByStockCode(",
		"GetGroupList(",
		"GetGroupStockByGroupId(",
		"GetAllGroupStocks(",
		"GetUserPromptTemplateByID(",
		"GetPromptTemplates(",
		"GetDailyOperationPlanList(",
		"GetDailyOperationPlanByID(",
		"SaveDailyOperationPlan(",
		"UpdateDailyOperationPlanStatus(",
	}

	lines := strings.Split(src, "\n")
	for _, call := range targets {
		for i, line := range lines {
			if !strings.Contains(line, call) {
				continue
			}
			if !strings.Contains(line, "(") || strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			// 定位该调用所属的工具块，收集块内的归属变量
			block, _, ok := toolBlock(src, strings.TrimSpace(line))
			if !ok {
				continue
			}
			owned := ownershipTokens(block)

			// 取该调用往后 8 行（结构体字面量 + 参数）
			end := i + 8
			if end > len(lines) {
				end = len(lines)
			}
			chunk := strings.Join(lines[i:end], "\n")
			if ownershipPresent(chunk, owned) {
				continue
			}
			t.Errorf("%s:%d 调用 %s 时未透传归属（期望出现 agentUserID(ctx) 或块内归属变量 %v）：\n%s",
				toolSourceFile, i+1, call, owned, chunk)
		}
	}
}

// ownershipTokens 收集一个工具块内所有「归属变量」：
//   - 内联写法 agentUserID(ctx) 记为 "__inline__"
//   - 局部赋值 uid := agentUserID(ctx) 记为 "uid"
func ownershipTokens(block string) []string {
	tokens := []string{}
	re := regexp.MustCompile(`(\w+)\s*:=\s*agentUserID\(ctx\)`)
	for _, m := range re.FindAllStringSubmatch(block, -1) {
		tokens = append(tokens, m[1])
	}
	return tokens
}

// ownershipPresent 判断一段代码里是否带了归属。
func ownershipPresent(chunk string, tokens []string) bool {
	if strings.Contains(chunk, "agentUserID(ctx)") {
		return true
	}
	for _, tk := range tokens {
		if tk == "" {
			continue
		}
		// 形如 ", uid)" / ", uid," / "uid)" —— 只认作为实参出现的形态
		re := regexp.MustCompile(`\(` + regexp.QuoteMeta(tk) + `\)|,\s*` + regexp.QuoteMeta(tk) + `\s*[,)]`)
		if re.MatchString(chunk) {
			return true
		}
	}
	return false
}

// TestAgentUserIDNeverZeroOnWebPath 断言：agentUserID 从 ctx 的 AgentMeta 取值，
// 且 AgentMeta 确实带 UserID 字段 —— 归属链路不能断在这里。
func TestAgentUserIDNeverZeroOnWebPath(t *testing.T) {
	src := readToolSource(t)

	if !strings.Contains(src, "func agentUserID(ctx context.Context) uint") {
		t.Fatalf("agentUserID 函数签名缺失，归属提取入口被破坏")
	}
	if !strings.Contains(src, "meta.UserID") {
		t.Errorf("agentUserID 未从 AgentMeta.UserID 取值，归属链路断裂")
	}
	// AgentMeta 结构必须声明 UserID 字段
	metaRe := regexp.MustCompile(`type AgentMeta struct\s*\{([^}]*)\}`)
	m := metaRe.FindStringSubmatch(src)
	if m == nil {
		t.Fatalf("未找到 AgentMeta 结构定义")
	}
	if !strings.Contains(m[1], "UserID") {
		t.Errorf("AgentMeta 结构缺少 UserID 字段，归属无法随 ctx 传递")
	}
}
