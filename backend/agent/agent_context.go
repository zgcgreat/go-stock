package agent

import (
	"fmt"
	toolsapi "go-stock/backend/data/tools"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// assembleRuntimeSuffix 按前缀缓存的要求拼接运行时段落。
// 项目指令、用户偏好、自我进化文件层在前；时间、大盘和本轮召回在后。
// 任一参数为空则不占位置。
func assembleRuntimeSuffix(project, profile, evolution, timeCtx, recall string) string {
	return project + profile + evolution + timeCtx + recall
}

// buildAgentTimeContext 注入当前时间与市场状态，避免模型依赖训练数据中的过时时间/行情。
func buildAgentTimeContext() string {
	now := time.Now()
	weekday := toolsapi.WeekdayCN(now.Weekday())

	var sb strings.Builder
	sb.WriteString("\n\n【当前环境】\n")
	// 041：分钟级时间戳——秒级每轮必变，跨 ReAct 循环重发时打穿 provider 前缀缓存；
	// 行情时效由工具返回的 [as_of=...] 元数据承载，分钟级不影响判断。
	sb.WriteString(fmt.Sprintf("- 本地时间：%s %s\n", now.Format("2006-01-02 15:04"), weekday))

	// 全球指数状态走 30s TTL 缓存（sysprompt_cache.go），避免每轮都调用外部 API。
	if status := getMarketStatusShortTTL(); status != "" {
		sb.WriteString("- 全球市场状态：\n")
		for _, line := range strings.Split(status, "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				sb.WriteString("  ")
				sb.WriteString(line)
				sb.WriteByte('\n')
			}
		}
	}

	sb.WriteString("- A股是否交易日请以 IsTradingDay 工具查询为准（含法定节假日与调休）。\n")
	sb.WriteString("- 对话历史中的股价、财务等数字可能已过时；涉及具体数值必须重新调用工具，不得直接引用历史数字或训练记忆。\n")
	sb.WriteString("- 工具返回以 [as_of=...] [tool=...] [status=...] 元数据为准；status=empty/error 时不得编造数据。\n")
	sb.WriteString("- 上述 [as_of=...] [observed_at=...] [source=...] [tool=...] [status=...] 是内部元数据标记，仅供你判断数据时效与来源；严禁写进面向用户的回答正文（不要复制、不要引用、不要输出这些方括号标记）。\n")

	return sb.String()
}

// loadProjectInstructions 从工作目录递归向上查找项目指令文件（.go-stock.md 或 AGENTS.md），
// 合并多级指令内容后拼装到系统提示词。文件全部缺失时返回空字符串，不阻断主流程。
//
// 设计参考：Claude Code（CLAUDE.md 递归向上）、Cursor（.cursorrules）、OpenAI Codex（AGENTS.md）。
// 优先级：同一目录下 .go-stock.md > AGENTS.md（只取一个）；越靠近当前目录优先级越高（放最后）。
// 查找深度上限为 5 层，避免在根目录意外命中系统级 AGENTS.md。
func loadProjectInstructions(workDir string) string {
	if workDir == "" {
		wd, err := os.Getwd()
		if err != nil || wd == "" {
			return ""
		}
		workDir = wd
	}

	const maxDepth = 5
	var instructions []string
	seen := make(map[string]bool)

	dir := workDir
	for i := 0; i < maxDepth; i++ {
		for _, name := range []string{".go-stock.md", "AGENTS.md"} {
			path := filepath.Join(dir, name)
			abs, err := filepath.Abs(path)
			if err != nil || seen[abs] {
				continue
			}
			// 走文件级 mtime 缓存（sysprompt_cache.go），mtime 不变时免读盘。
			content, _, _ := globalFileCache.readCachedFile(path)
			trimmed := strings.TrimSpace(content)
			if trimmed != "" {
				instructions = append(instructions, fmt.Sprintf("# 项目指令（%s）\n%s", name, trimmed))
				seen[abs] = true
				break // 同一目录只取一个文件
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	if len(instructions) == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("\n\n【项目指令】\n")
	// 从外层到内层合并：根目录在前，当前目录在后（优先级递增）
	for i := len(instructions) - 1; i >= 0; i-- {
		sb.WriteString(instructions[i])
		sb.WriteString("\n\n")
	}
	return sb.String()
}

// loadUserProfile 读取用户偏好文件（用户数据目录 memory/user_profile.md）并注入到系统提示词。
// 文件不存在或为空时返回空字符串，不阻断主流程。
//
// 设计参考：Claude Code（~/.claude/profile.md）、Cursor（用户设置）。
// 让 Agent 跨会话记住用户的风险偏好、关注市场、默认分析模式等。
//
// 014 批次 T14：按用户目录读取（Web 端各用户画像互不可见），
// 路径解析复用 userProfilePaths（与 user_profile_learner.go 的写侧同源，避免读写不一致）。
func loadUserProfile() string {
	return loadUserProfileFor(0)
}

// loadUserProfileFor 读取指定用户的偏好文件并注入系统提示词。
// userID=0 表示桌面端语义（公共目录）。
func loadUserProfileFor(userID uint) string {
	if !IsUserProfileEnabledFor(userID) {
		return ""
	}
	primary, fallback := userProfilePaths(userID)
	if primary == "" {
		return ""
	}
	readProfile := func(path string) string {
		if path == "" {
			return ""
		}
		// 走文件级 mtime 缓存（sysprompt_cache.go），文件未修改时免读盘。
		content, _, _ := globalFileCache.readCachedFile(path)
		return strings.TrimSpace(content)
	}
	text := readProfile(primary)
	if text == "" && fallback != "" {
		// 回退公共目录（分目录上线前的历史画像，保证老用户数据不丢）
		text = readProfile(fallback)
	}
	if text == "" {
		return ""
	}
	// 主动承接引导：让 Agent 开场承接用户关注标的/持仓，但须先经工具确认实时数据。
	return "\n\n【用户偏好】\n" + text +
		"\n\n开场时可主动承接用户的关注标的或持仓（参考以上画像），" +
		"但涉及行情/价格等实时数据时，必须先调用工具获取最新值，不得凭画像直接断言。\n"
}

// sessionStockCodeRe 匹配用户问题中常见的股票代码格式。
// A股：6 位数字且以 6/0/3 开头（沪市/深市/创业板），可选 .SH/.SZ/.BJ 后缀
// 港股：5 位数字 + .HK 后缀
// 不匹配纯 4 位数字（年份如 2024）和 8 位数字（日期如 20260811），减少误匹配。
var sessionStockCodeRe = regexp.MustCompile(`\b([630]\d{5})(\.(?:SH|SZ|BJ))?\b|\b(\d{5}\.HK)\b`)

// buildSessionContext 从用户问题中提取股票代码，注入"当前会话状态"。
// 帮助 Agent 在多轮对话中聚焦用户当前关注的标的，减少反复确认。
// 提取失败或无代码时返回空字符串，不阻断主流程。
func buildSessionContext(question string) string {
	if question == "" {
		return ""
	}
	matches := sessionStockCodeRe.FindAllString(question, -1)
	if len(matches) == 0 {
		return ""
	}
	seen := make(map[string]bool)
	var codes []string
	for _, m := range matches {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		codes = append(codes, m)
	}
	if len(codes) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n\n【当前会话状态】\n")
	sb.WriteString("- 用户问题中提到的标的：" + strings.Join(codes, "、") + "\n")
	sb.WriteString("- 后续工具调用请优先针对这些标的查询\n")
	return sb.String()
}
