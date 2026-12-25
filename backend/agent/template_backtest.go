package agent

// template_backtest.go — 提示词模板回测统计（P4，基于 AI 推荐回测结果）。
//
// 在 ai_recommend_backtest 的基础上按"提示词模板 ID"聚合，评估每个模板在选股/分析
// 场景下的质量与稳定性：
//   - 胜率：绝对胜率（收益>0）+ 超额胜率（超额收益>0，剔除大盘时点偏差）
//   - 收益：平均收益率 / 中位数收益率 / 平均超额收益
//   - 波动率：各次推荐收益率的标准差（%）
//   - 稳定性：变异系数 CV=σ/|μ|（越小越稳定，均值≈0 时标记 -1 无效）
//   - 组合口径：按推荐日等权组合的累计收益净值曲线 + 最大回撤（取样本最多的回测周期）
//   - 综合评分：0-100，见 templateScore 注释
//
// 模板 ID 关联策略：
//   - 新推荐记录：AgentMeta.SysPromptId 在生成时快照（agent_api.go 注入）
//   - 存量记录：写入回测行时若 SysPromptId=0，按"系统提示词快照以模板内容为前缀"反查
//     （系统提示词在 agent 层会在模板内容后追加静态规则/时间上下文等，见 agent_api.go）
//   - 存量回测行：统计/过滤时同样用前缀反查兜底，无需回填写库

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/models"

	"gorm.io/gorm"
)

// EquityPoint 等权组合净值曲线点（equity 从 1.0 起步）。
type EquityPoint struct {
	Date     string  `json:"date"`     // 推荐日（yyyy-MM-dd）
	Equity   float64 `json:"equity"`   // 当日组合净值
	DailyPct float64 `json:"dailyPct"` // 当日组合平均收益率（%）
}

// TemplateStat 按提示词模板聚合的回测统计。
type TemplateStat struct {
	TemplateID    int            `json:"templateId"`      // 模板 ID（0=内置/非模板提示词）
	TemplateName  string         `json:"templateName"`    // 模板名（ID=0 时为"内置/非模板提示词"）
	Total         int            `json:"total"`           // 已回测推荐数
	Win           int            `json:"win"`             // 绝对正收益数
	WinRate       float64        `json:"winRate"`         // 绝对胜率（%）
	ExcessWin     int            `json:"excessWin"`       // 超额收益>0 数
	ExcessWinRate float64        `json:"excessWinRate"`   // 超额胜率（%）
	AvgReturn     float64        `json:"avgReturn"`       // 平均收益率（%）
	MedianReturn  float64        `json:"medianReturn"`    // 收益率中位数（%）
	AvgExcess     float64        `json:"avgExcess"`       // 平均超额收益（%）
	Volatility    float64        `json:"volatility"`      // 收益率标准差/波动率（%）
	CV            float64        `json:"cv"`              // 变异系数 σ/|μ|，越小越稳定；均值≈0 时为 -1（无效）
	Sharpe        float64        `json:"sharpe"`          // 简版夏普：平均超额收益/波动率
	MaxDrawdown   float64        `json:"maxDrawdown"`     // 等权组合最大回撤（%，≤0）
	CumReturn     float64        `json:"cumReturn"`       // 等权组合累计收益（%）
	Score         float64        `json:"score"`           // 综合评分 0-100（见 templateScore）
	PeriodDays    int            `json:"periodDays"`      // 主回测周期（样本最多的周期，净值曲线按它构建）
	SampleCount   int            `json:"sampleCount"`     // 主周期样本数
	FirstTime     string         `json:"firstTime"`       // 最早推荐时间
	LastTime      string         `json:"lastTime"`        // 最近推荐时间
	Curve         []*EquityPoint `json:"curve,omitempty"` // 净值曲线（仅详情接口返回）
}

// templateScore 综合评分（0-100）：
//
//	胜率分 40 分：超额胜率 * 40 / 100
//	收益分 30 分：30 * (tanh(平均超额收益/10) + 1) / 2 —— 超额 ±10% 对应 6.5~23.5 分，±30% 接近满/零分
//	稳定分 30 分：30 * (1 - min(CV, 1)) —— CV≥1 得 0 分，CV=0 得满分；CV 无效（-1）按 0.5 计 15 分
//
// 样本量小时评分仅供参考（前端对 total<10 的模板标注"样本不足"）。
func templateScore(excessWinRate, avgExcess, cv float64) float64 {
	retScore := 30 * (math.Tanh(avgExcess/10) + 1) / 2
	if cv < 0 {
		cv = 0.5 // 均值≈0 时 CV 无效，按中性 0.5 计
	}
	stabScore := 30 * (1 - math.Min(cv, 1))
	return round1(excessWinRate/100*40 + retScore + stabScore)
}

// ---- 提示词模板列表缓存（反查 ID 用，5 分钟 TTL；与 sysprompt_cache.go 的按 ID 缓存互补） ----

// promptTemplateListCacheEntry 单个用户的模板列表缓存项。
type promptTemplateListCacheEntry struct {
	loadedAt time.Time
	items    []models.PromptTemplate
}

// promptTemplateListCache 提示词模板列表缓存。
//
// 024 批次 F4：缓存键升维含 userID —— 引入可见性过滤后，同一模板集合对不同用户
// **不同**；不含 userID 的缓存会让属主读过一次后，别人命中到同一份内容 → 缓存串味成越权。
// 与 023 批次给 promptTemplateCache 升维（map[int] → map[{userID,id}]）同构。
var promptTemplateListCache struct {
	sync.Mutex
	entries map[uint]promptTemplateListCacheEntry
}

// loadPromptTemplatesCached 加载**该用户可见**的提示词模板（带 5 分钟 TTL 缓存，按 userID 分桶，
// 查询失败退回该用户的旧缓存）。
//
// 024 批次 F4：原实现是全表 `Find(&items)` —— 反查范围覆盖所有用户的私有模板，
// 导致 ① 跨用户反查到他人私有模板 ID（越权）；② 用户 A 与 B 有同名内容模板时，
// 遍历顺序决定命中谁 → **A 的回测行被归因到 B 的模板 ID**，
// 而统计查询带 user_id 过滤 → A 自己的回测统计凭空消失（功能性 bug）。
//
// 桌面端（userID=0）走不过滤分支，行为与原实现完全一致（不变量 I4）。
func loadPromptTemplatesCached(userID uint) []models.PromptTemplate {
	promptTemplateListCache.Lock()
	defer promptTemplateListCache.Unlock()
	if promptTemplateListCache.entries == nil {
		promptTemplateListCache.entries = map[uint]promptTemplateListCacheEntry{}
	}
	entry := promptTemplateListCache.entries[userID]
	if entry.items != nil && time.Since(entry.loadedAt) < 5*time.Minute {
		return entry.items
	}
	if db.Dao == nil {
		return entry.items // DB 未初始化（如单测环境）
	}
	var items []models.PromptTemplate
	q := data.ApplyPromptTemplateVisibility(db.Dao.Model(&models.PromptTemplate{}), userID)
	if err := q.Find(&items).Error; err != nil {
		return entry.items // 查询失败时返回旧缓存（可能为 nil）
	}
	promptTemplateListCache.entries[userID] = promptTemplateListCacheEntry{
		loadedAt: time.Now(),
		items:    items,
	}
	return items
}

// matchTemplateIDByContent 按"模板内容为提示词快照前缀"反查模板 ID（存量数据兜底）。
// promptType 为空表示不限类型；多个模板同时命中时取内容最长者（最精确）。未命中返回 0。
// 024 批次 F4：反查范围限定为该用户可见的模板（与列表/解析同口径）。
func matchTemplateIDByContent(prompt, promptType string, minLen int, userID uint) int {
	return matchTemplateIDByContentOpts(prompt, promptType, minLen, userID, false)
}

// matchTemplateIDByContentAllowEmptyType 同 matchTemplateIDByContent，但允许 Type 为空的历史模板
// 参与匹配（系统提示词反查兼容存量无类型模板）。
func matchTemplateIDByContentAllowEmptyType(prompt, promptType string, minLen int, userID uint) int {
	return matchTemplateIDByContentOpts(prompt, promptType, minLen, userID, true)
}

func matchTemplateIDByContentOpts(prompt, promptType string, minLen int, userID uint, allowEmptyType bool) int {
	s := strings.TrimSpace(prompt)
	if s == "" {
		return 0
	}
	bestID, bestLen := 0, 0
	for _, t := range loadPromptTemplatesCached(userID) {
		if promptType != "" && t.Type != promptType && !(allowEmptyType && t.Type == "") {
			continue
		}
		c := strings.TrimSpace(t.Content)
		if len(c) < minLen || len(c) <= bestLen {
			continue
		}
		// 快照正文可能被截断为 PromptSnapshotMaxLen 字符存储（prompt 快照瘦身）：
		// 此时模板完整内容不在快照内，前缀匹配退化为比较两侧前 PromptSnapshotMaxLen
		// 字符；短于阈值的快照未被截断，保持原语义（模板必须是快照的前缀）。
		matched := false
		if len([]rune(s)) < models.PromptSnapshotMaxLen {
			matched = strings.HasPrefix(s, c)
			// 用户模板可能被技能激活块前置，允许模板内容从行首/空白边界开始。
			if !matched && promptType == promptTemplateTypeUser {
				if i := strings.Index(s, c); i > 0 && unicode.IsSpace(rune(s[i-1])) {
					matched = true
				}
			}
		} else {
			// 快照已达 PromptSnapshotMaxLen：两侧都钳到同一 rune 窗口再比较。
			// 注意模板内容本身可能短于该窗口（历史短模板），切片前必须按各自长度钳制。
			sc := []rune(s)
			if len(sc) > models.PromptSnapshotMaxLen {
				sc = sc[:models.PromptSnapshotMaxLen]
			}
			cc := []rune(c)
			if len(cc) > models.PromptSnapshotMaxLen {
				cc = cc[:models.PromptSnapshotMaxLen]
			}
			sWin, cWin := string(sc), string(cc)
			matched = strings.HasPrefix(sWin, cWin)
			if !matched && promptType == promptTemplateTypeUser {
				if i := strings.Index(sWin, cWin); i > 0 && unicode.IsSpace(rune(sWin[i-1])) {
					matched = true
				}
			}
		}
		if !matched {
			continue
		}
		bestID, bestLen = t.ID, len(c)
	}
	return bestID
}

// matchPromptTemplateID 依据系统提示词快照反查系统模板 ID（存量数据兜底）。
// 系统提示词在 agent 层 = 模板内容 + 静态规则 + 时间上下文 + …，故用前缀匹配。
func matchPromptTemplateID(systemPrompt string, userIDs ...uint) int {
	userID := uint(0)
	if len(userIDs) > 0 {
		userID = userIDs[0]
	}
	return matchTemplateIDByContentAllowEmptyType(systemPrompt, promptTemplateTypeSystem, 1, userID)
}

// promptTemplateNameMap 返回模板 ID → 名称映射（含缓存，按 userID 分桶）。
//
// 024 批次 F4：映射范围限定为该用户可见的模板 —— 否则统计聚合会把行归到
// 他人私有模板 ID 上并顺带泄露其名称。
func promptTemplateNameMap(userID uint) map[int]string {
	m := map[int]string{}
	for _, t := range loadPromptTemplatesCached(userID) {
		m[t.ID] = t.Name
	}
	return m
}

// promptTemplateNameForUser 按归属解析模板名称（私有优先 → 平台预置 → 已发布公共）。
//
// 023 批次：templateId 来自客户端 query，若直接用全表映射（promptTemplateNameMap），
// 跨用户传他人私有模板 ID 即可拿到其**名称** —— 数据行虽已按 user_id 过滤，
// 名称却未过滤，构成「读路径口径分裂」的弱泄露。这里与数据侧同口径：
// 解析不到 → 返回空名。
//
// 桌面端（userID=0）行为不变：其模板均为 user_id=0，落在平台预置回落分支内。
func promptTemplateNameForUser(userID uint, templateID int) string {
	tmpl, ok := data.ResolvePromptTemplateForUser(userID, templateID)
	if !ok {
		return ""
	}
	return tmpl.Name
}

// templateIDResolver 批量归因时的模板 ID 解析器：同一份提示词快照只匹配一次。
// 存量回测行多达数万条，逐条遍历模板列表会明显拖慢统计接口。
type templateIDResolver struct {
	uid      uint
	sysCache map[string]int
	usrCache map[string]int
}

func newTemplateIDResolver(userID uint) *templateIDResolver {
	return &templateIDResolver{uid: userID, sysCache: map[string]int{}, usrCache: map[string]int{}}
}

func (r *templateIDResolver) systemID(prompt string) int {
	k := strings.TrimSpace(prompt)
	if id, ok := r.sysCache[k]; ok {
		return id
	}
	id := matchPromptTemplateID(k, r.uid)
	r.sysCache[k] = id
	return id
}

func (r *templateIDResolver) userID(prompt string) int {
	k := strings.TrimSpace(prompt)
	if id, ok := r.usrCache[k]; ok {
		return id
	}
	id := matchUserPromptTemplateID(k, r.uid)
	r.usrCache[k] = id
	return id
}

// templateIDsForRow 返回一条回测行应归属的全部模板 ID（系统维度 + 用户维度）。
// 一条推荐通常同时使用系统模板和用户模板，两者应各自独立统计，故可返回两个 ID。
// 都没有命中时归入 0（内置/非模板提示词）。
func (r *templateIDResolver) templateIDsForRow(b models.AiRecommendBacktest) []int {
	sysID := b.SysPromptId
	if sysID == 0 {
		sysID = r.systemID(b.SystemPrompt)
	}
	usrID := b.UserPromptId
	if usrID == 0 {
		usrID = r.userID(b.UserPrompt)
	}
	ids := make([]int, 0, 2)
	if sysID > 0 {
		ids = append(ids, sysID)
		if usrID == sysID {
			usrID = 0 // 定时任务曾把用户模板 ID 传入 sysPromptId，避免重复计数
		}
	}
	if usrID > 0 {
		ids = append(ids, usrID)
	}
	if len(ids) == 0 {
		ids = append(ids, 0)
	}
	return ids
}

// ---- 统计计算 ----

// computeTemplateStats 把回测行按（解析后的）模板 ID 聚合成 TemplateStat 列表（不含净值曲线）。
// 行的 SysPromptId=0 时用前缀反查兜底（覆盖存量数据）。withCurve 控制是否构建净值曲线。
// 统计前先按 (提示词, 日期, 个股, 周期) 去重（重跑取均值），避免同日重复推荐被重复计数。
//
// 024 批次 F4：userID 决定反查范围与名称映射范围（该用户可见的模板），
// 避免把行归因到他人私有模板 ID 上并顺带泄露其名称。
func computeTemplateStats(rows []models.AiRecommendBacktest, withCurve bool, userID uint) []*TemplateStat {
	return computeTemplateStatsFromDeduped(dedupBacktestRows(rows), withCurve, userID)
}

// computeTemplateStatsFromDeduped 同 computeTemplateStats，但接受已去重的行
//（避免大文本哈希重复计算；去重幂等，调用方口径一致时结果相同）。
func computeTemplateStatsFromDeduped(deduped []models.AiRecommendBacktest, withCurve bool, userID uint) []*TemplateStat {
	rows := deduped
	nameMap := promptTemplateNameMap(userID)

	type tmplAcc struct {
		rows        []models.AiRecommendBacktest
		periodCnt   map[int]int // 周期 → 样本数
		first, last time.Time
	}
	accs := map[int]*tmplAcc{}
	resolver := newTemplateIDResolver(userID)
	for _, r := range rows {
		// 系统模板与用户模板各自独立归因；同一行可同时计入两组
		for _, id := range resolver.templateIDsForRow(r) {
			acc := accs[id]
			if acc == nil {
				acc = &tmplAcc{periodCnt: map[int]int{}}
				accs[id] = acc
			}
			acc.rows = append(acc.rows, r)
			acc.periodCnt[r.PeriodDays]++
			if acc.first.IsZero() || r.RecommendTime.Before(acc.first) {
				acc.first = r.RecommendTime
			}
			if r.RecommendTime.After(acc.last) {
				acc.last = r.RecommendTime
			}
		}
	}

	stats := make([]*TemplateStat, 0, len(accs))
	for id, acc := range accs {
		st := &TemplateStat{
			TemplateID: id,
			Total:      len(acc.rows),
			FirstTime:  acc.first.Format("2006-01-02"),
			LastTime:   acc.last.Format("2006-01-02"),
		}
		if id == 0 {
			st.TemplateName = "内置/非模板提示词"
		} else {
			st.TemplateName = nameMap[id]
			if st.TemplateName == "" {
				st.TemplateName = "已删除模板#" + strconv.Itoa(id)
			}
		}

		returns := make([]float64, 0, len(acc.rows))
		sumRet, sumExcess := 0.0, 0.0
		for _, r := range acc.rows {
			returns = append(returns, r.ReturnPct)
			sumRet += r.ReturnPct
			sumExcess += r.ExcessPct
			if r.ReturnPct > 0 {
				st.Win++
			}
			if r.ExcessPct > 0 {
				st.ExcessWin++
			}
		}
		n := float64(len(acc.rows))
		avgRet := sumRet / n
		avgExcess := sumExcess / n
		st.WinRate = round2(float64(st.Win) / n * 100)
		st.ExcessWinRate = round2(float64(st.ExcessWin) / n * 100)
		st.AvgReturn = round2(avgRet)
		st.AvgExcess = round2(avgExcess)
		st.MedianReturn = round2(median(returns))
		st.Volatility = round2(stddev(returns, avgRet))
		if st.Volatility > 0 {
			st.Sharpe = round2(avgExcess / st.Volatility)
			if len(returns) >= 2 && math.Abs(avgRet) > 0.005 { // 单样本/均值≈0 时 CV 无意义
				st.CV = round2(st.Volatility / math.Abs(avgRet))
			} else {
				st.CV = -1
			}
		} else if len(returns) < 2 {
			st.CV = -1
		}
		st.Score = templateScore(st.ExcessWinRate, avgExcess, st.CV)

		// 主周期（样本最多）用于净值曲线与组合指标
		st.PeriodDays, st.SampleCount = dominantPeriod(acc.periodCnt)
		curve := buildEquityCurve(acc.rows, st.PeriodDays)
		if len(curve) > 0 {
			last := curve[len(curve)-1]
			st.CumReturn = round2((last.Equity - 1) * 100)
			st.MaxDrawdown = round2(maxDrawdownPct(curve) * 100)
			if withCurve {
				st.Curve = curve
			}
		}
		stats = append(stats, st)
	}
	// 评分降序，同分按样本数降序
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].Score != stats[j].Score {
			return stats[i].Score > stats[j].Score
		}
		return stats[i].Total > stats[j].Total
	})
	return stats
}

// dominantPeriod 返回样本数最多的（周期, 样本数）。
func dominantPeriod(cnt map[int]int) (int, int) {
	best, bestCnt := 0, 0
	for p, c := range cnt {
		if c > bestCnt || (c == bestCnt && p < best) {
			best, bestCnt = p, c
		}
	}
	return best, bestCnt
}

// buildEquityCurve 按推荐日等权组合构建净值曲线：同一推荐日的多条推荐等权平均为
// 当日组合收益率，逐日复合。仅取 periodDays == 主周期 的行，避免混合周期失真。
func buildEquityCurve(rows []models.AiRecommendBacktest, periodDays int) []*EquityPoint {
	daySum := map[string][2]float64{} // 日期 → {收益和, 条数}（同日多次推荐等权）
	var days []string
	for _, r := range rows {
		if r.PeriodDays != periodDays {
			continue
		}
		d := r.RecommendTime.Format("2006-01-02")
		s, ok := daySum[d]
		if !ok {
			days = append(days, d)
		}
		daySum[d] = [2]float64{s[0] + r.ReturnPct, s[1] + 1}
	}
	if len(days) == 0 {
		return nil
	}
	sort.Strings(days)
	curve := make([]*EquityPoint, 0, len(days))
	equity := 1.0
	for _, d := range days {
		s := daySum[d]
		dailyPct := s[0] / s[1]
		equity *= 1 + dailyPct/100
		curve = append(curve, &EquityPoint{Date: d, Equity: round4(equity), DailyPct: round2(dailyPct)})
	}
	return curve
}

// maxDrawdownPct 返回净值曲线最大回撤（小数形式，≤0）。
func maxDrawdownPct(curve []*EquityPoint) float64 {
	peak, maxDD := 0.0, 0.0
	for _, p := range curve {
		if p.Equity > peak {
			peak = p.Equity
		}
		if peak > 0 {
			dd := p.Equity/peak - 1
			if dd < maxDD {
				maxDD = dd
			}
		}
	}
	return maxDD
}

// median 返回中位数（入参非空）。
func median(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	s := append([]float64(nil), vals...)
	sort.Float64s(s)
	m := len(s) / 2
	if len(s)%2 == 1 {
		return s[m]
	}
	return (s[m-1] + s[m]) / 2
}

// stddev 返回样本标准差（ddof=1；单样本返回 0）。
func stddev(vals []float64, mean float64) float64 {
	if len(vals) < 2 {
		return 0
	}
	sum := 0.0
	for _, v := range vals {
		sum += (v - mean) * (v - mean)
	}
	return math.Sqrt(sum / float64(len(vals)-1))
}

// round4 保留四位小数（净值用）。
func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

// round1 保留一位小数（评分用）。
func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

// ---- 对外 API（Wails 绑定） ----

// TemplateBacktestStats 返回全部有回测数据的模板统计（不含净值曲线，按评分降序）。
// periodDays<=0 表示统计全部持有期。结果缓存（回测执行后随统计缓存一并失效）。
func (a *RecommendBacktestApi) TemplateBacktestStats(periodDays int) ([]*TemplateStat, error) {
	return a.TemplateBacktestStatsForUser(periodDays, a.userID)
}

// TemplateBacktestStatsForUser 返回当前用户有回测数据的模板统计（按评分降序）。
// 替代 018 §1.2 #7：桌面 TemplateBacktestStats(periodDays) 查 AiRecommendBacktest 无 user_id 过滤，
// Web 暴露会泄漏他人回测数据。userID=0 时退化为全局（兼容桌面语义）。
func (a *RecommendBacktestApi) TemplateBacktestStatsForUser(periodDays int, userID uint) ([]*TemplateStat, error) {
	key := statsCacheKey{periodDays: periodDays, userID: userID}
	backtestStatsCacheMu.RLock()
	if cached, ok := backtestTemplateStatsCache[key]; ok {
		backtestStatsCacheMu.RUnlock()
		return cached, nil
	}
	backtestStatsCacheMu.RUnlock()

	var rows []models.AiRecommendBacktest
	q := applyBacktestPeriodFilter(db.Dao.Model(&models.AiRecommendBacktest{}), periodDays)
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	var out []*TemplateStat
	if len(rows) == 0 {
		out = []*TemplateStat{}
	} else {
		out = computeTemplateStatsFromDeduped(dedupBacktestRows(rows), false, userID)
	}

	backtestStatsCacheMu.Lock()
	backtestTemplateStatsCache[key] = out
	backtestStatsCacheMu.Unlock()
	return out, nil
}

// TemplateBacktestDetail 返回单个模板的回测统计（含净值曲线）；无数据时 Total=0。
// periodDays<=0 表示不限持有期（净值曲线取样本最多的周期）。
func (a *RecommendBacktestApi) TemplateBacktestDetail(templateId, periodDays int) (*TemplateStat, error) {
	if templateId < 0 {
		templateId = 0
	}
	rows, err := loadBacktestRowsByTemplate(a.userID, templateId, periodDays)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return &TemplateStat{
			TemplateID: templateId,
			// 023 批次：模板名按归属解析（与数据过滤同口径），
			// 不可用全表映射 —— 否则传他人私有模板 ID 即可拿到其名称。
			TemplateName: promptTemplateNameForUser(a.userID, templateId),
			CV:           -1,
		}, nil
	}
	stats := computeTemplateStats(rows, true, a.userID)
	for _, st := range stats {
		if st.TemplateID == templateId {
			return st, nil
		}
	}
	// 未找到目标分组（如模板 0 的行全部归属到具体模板）时返回空统计，
	// 不能拿别的模板统计冒充当前模板的结果。
	return &TemplateStat{
		TemplateID:   templateId,
		TemplateName: promptTemplateNameForUser(a.userID, templateId),
		CV:           -1,
	}, nil
}

// resolveTemplateContentForUser 按归属解析模板内容（私有优先 → 共享回落）。
//
// 023 批次 F1：抽取为共用函数，避免 loadBacktestRowsByTemplate 与 ListBacktestByTemplate
// 两处各写一份模板查询而产生口径漂移（同一模板 ID 在两处解析结果必须一致）。
func resolveTemplateContentForUser(userID uint, templateID int) (string, bool) {
	tmpl, ok := data.ResolvePromptTemplateForUser(userID, templateID)
	if !ok {
		return "", false
	}
	c := strings.TrimSpace(tmpl.Content)
	if c == "" {
		return "", false
	}
	return c, true
}

// applyTemplateFilter 按模板 ID 过滤回测行，兼容存量数据的三种归因路径：
//   - sys_prompt_id = templateId（新数据；定时任务曾把用户模板 ID 传作 sysPromptId 的存量数据）
//   - 系统模板：sys_prompt_id=0 且模板内容是系统提示词快照的前缀
//   - 用户模板：user_prompt_id = templateId，或 user_prompt_id=0 且模板内容是用户提示词快照的前缀
//
// templateId<=0 只取 sys_prompt_id=0 的行（内置/非模板提示词）。
// 模板内容按 userID 归属解析（私有优先 → 共享回落），避免用他人私有模板做前缀反查。
func applyTemplateFilter(q *gorm.DB, templateId int, userID uint) *gorm.DB {
	if templateId <= 0 {
		return q.Where("sys_prompt_id = ?", 0)
	}
	tmpl, ok := data.ResolvePromptTemplateForUser(userID, templateId)
	if !ok || strings.TrimSpace(tmpl.Content) == "" {
		return q.Where("sys_prompt_id = ?", templateId)
	}
	c := strings.TrimSpace(tmpl.Content)
	conds := []string{"sys_prompt_id = ?"}
	args := []any{templateId}
	if tmpl.Type == promptTemplateTypeUser {
		conds = append(conds, "(user_prompt_id = ? OR (user_prompt_id = 0 AND substr(user_prompt, 1, length(?)) = ?))")
		args = append(args, templateId, c, c)
	} else {
		conds = append(conds, "(sys_prompt_id = 0 AND substr(system_prompt, 1, length(?)) = ?)")
		args = append(args, c, c)
	}
	return q.Where(strings.Join(conds, " OR "), args...)
}

// loadBacktestRowsByTemplate 加载某模板的全部回测行（含存量前缀兜底）。
// periodDays>0 时仅取该持有期。
//
// 023 批次 F1：userID 参数是**必需**的隔离维度 —— 回测行含 SystemPrompt / UserPrompt
// 全文快照，缺了 user_id 条件即可读出他人的回测明细。
func loadBacktestRowsByTemplate(userID uint, templateId, periodDays int) ([]models.AiRecommendBacktest, error) {
	q := db.Dao.Model(&models.AiRecommendBacktest{}).Where("user_id = ?", userID)
	q = applyTemplateFilter(q, templateId, userID)
	q = applyBacktestPeriodFilter(q, periodDays)
	var rows []models.AiRecommendBacktest
	if err := q.Order("recommend_time asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListBacktestByTemplate 按提示词模板 ID 分页查询回测明细（含存量前缀兜底匹配）。
// periodDays<=0 表示不限持有期。
func (a *RecommendBacktestApi) ListBacktestByTemplate(page, pageSize, templateId, periodDays int) (BacktestPageData, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	// 023 批次 F1：补 user_id 条件 —— 回测行含提示词全文快照，缺条件即跨用户泄露。
	q := db.Dao.Model(&models.AiRecommendBacktest{}).Where("user_id = ?", a.userID)
	q = applyTemplateFilter(q, templateId, a.userID)
	q = applyBacktestPeriodFilter(q, periodDays)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return BacktestPageData{}, err
	}
	var list []models.AiRecommendBacktest
	if err := q.Offset((page - 1) * pageSize).Limit(pageSize).
		Order("recommend_time desc").Find(&list).Error; err != nil {
		return BacktestPageData{}, err
	}
	items := make([]BacktestItem, 0, len(list))
	for _, b := range list {
		items = append(items, BacktestItem{
			AiRecommendBacktest: b,
			RecommendTimeStr:    b.RecommendTime.Format("2006-01-02 15:04"),
		})
	}
	return BacktestPageData{List: items, Total: total}, nil
}

// ListBacktestBySkill 按技能 ID（目录名）分页查询回测明细。
// skillId 为空时等同 ListBacktest；精确匹配 skill_id 快照字段（逗号分隔多选时整串匹配）。
// periodDays<=0 表示不限持有期。
func (a *RecommendBacktestApi) ListBacktestBySkill(page, pageSize int, skillId string, periodDays int) (BacktestPageData, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	// 023 批次 F1：补 user_id 条件 —— 按技能筛选同样必须限定在本用户范围内。
	q := db.Dao.Model(&models.AiRecommendBacktest{}).Where("user_id = ?", a.userID)
	skillId = strings.TrimSpace(skillId)
	if skillId != "" {
		q = q.Where("skill_id = ?", skillId)
	}
	q = applyBacktestPeriodFilter(q, periodDays)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return BacktestPageData{}, err
	}
	var list []models.AiRecommendBacktest
	if err := q.Offset((page - 1) * pageSize).Limit(pageSize).
		Order("recommend_time desc").Find(&list).Error; err != nil {
		return BacktestPageData{}, err
	}
	items := make([]BacktestItem, 0, len(list))
	for _, b := range list {
		items = append(items, BacktestItem{
			AiRecommendBacktest: b,
			RecommendTimeStr:    b.RecommendTime.Format("2006-01-02 15:04"),
		})
	}
	return BacktestPageData{List: items, Total: total}, nil
}
