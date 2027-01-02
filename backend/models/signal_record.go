package models

import "time"

// SignalRecord 后台买卖点信号流水。
//
// ⚠️ 表语义（032 批次实测澄清）：本表是「**用户监控实例流水**」，**不是市场事实表**。
// 信号由前端 TypeScript 算法（kline/calc.ts）算出，Go 侧只负责落库与查询：
// 买卖点/TEMA 转折算法只保留一份 TS 实现，移植到 Go 会造成永久双份维护，
// 并与图上箭头逐根漂移。
//
// 算法输入只依赖 K 线本身，但**入选判定是 per-user 的**，所以同一条客观行情在不同用户下
// 会得到不同的信号集合：
//   - minScore（共振路数门槛，signalMonitor.ts:827→834→853 → calc.ts:2040,2042）按用户命名空间
//     隔离存储（localStorage key 带 `u:<userId>:` 前缀），A 用 4 路、B 用 7 路时，
//     同一根 K 线 A 有信号、B 无；
//   - families / klt（信号族与周期）同为 per-user 配置；
//   - 监控起点（前端内存 baselines）决定「只上报比上次基线更新的信号」——用户何时开始看，
//     直接决定他能看到多少历史流水。
// 因此「信号事实共享 + 用户可见性关联表」的拆分模型**建不起来**（共享后只能选「都看到」或
// 「都看不到」，两者都不对），027 遗留的该项经实测**降级为口径澄清，不改表结构**。
//
// 唯一索引 (user_id, code, klt, family, kind, bar_time) 保证同一根 K 线的同向信号在同一用户下
// 只落一条：前端重复上报（重启后重新扫描、同一 tick 重跑）不会产生重复流水。
// 004 批2：Web 多用户隔离——索引重建为 (user_id, code, klt, family, kind, bar_time)，
// 由 data.MigrateSignalRecordSchema 在桌面/WEB 两侧启动时幂等重建（GORM AutoMigrate 不会
// 重建已存在的同名索引，且 SaveSignalRecords 的 ON CONFLICT 冲突目标必须与索引完全一致）。
type SignalRecord struct {
	ID        uint      `json:"id" gorm:"primarykey"`
	UserID    uint      `json:"-"`                                                   // 004 批2：用户隔离；桌面语义为 0（不过滤），落库时由服务端注入
	Code      string    `json:"code" gorm:"uniqueIndex:idx_signal_unique;size:32"`   // 股票代码
	Klt       string    `json:"klt" gorm:"uniqueIndex:idx_signal_unique;size:8"`     // 周期（101=日K）
	Family    string    `json:"family" gorm:"uniqueIndex:idx_signal_unique;size:16"` // 信号族：buysell / tema / hull
	Kind      string    `json:"kind" gorm:"uniqueIndex:idx_signal_unique;size:8"`    // 方向：buy / sell
	BarTime   int64     `json:"time" gorm:"uniqueIndex:idx_signal_unique"`           // 信号所在 K 线时间
	Name      string    `json:"name" gorm:"size:64"`                                 // 股票名称
	Price     *float64  `json:"price"`                                               // 信号价格；TEMA 转折无价位
	Score     *float64  `json:"score"`                                               // 买卖点共振路数(0-15)；any/all 组合模式=窗口内命中路由数；TEMA 转折无
	// ScoreMode 买卖点组合模式（037 上游同步）：score=共振分数门槛（默认）/ any=任一选中路由命中 /
	// all=窗口内全部选中路由齐备。any/all 模式下自动交易对绝对分数门槛放行；空串=旧数据，按 score 语义处理。
	ScoreMode string    `json:"scoreMode" gorm:"size:8"`
	Detail    string    `json:"detail" gorm:"size:500"`                              // 命中说明
	// At 首次观测时刻（墙钟毫秒）：该流水被**本用户**首次扫描到的时间。
	// ⚠️ 032 批次实测订正：它**既不用于排序也不用于未读角标**——
	// 列表排序用 bar_time（data/signal_record_api.go 的 ORDER BY bar_time DESC/ASC），
	// 未读角标是前端内存计数（SignalMonitorPanel.vue 的 state.newCount），与本字段无关。
	// 唯一消费方是 AI 工具的 Markdown 时间列（data/tool_signal_record.go）。
	At        int64     `json:"at" gorm:"index"`
	// Envs 来源监控池环境标注：sim=OKX 模拟盘池、live=OKX 实盘池，逗号分隔（同一信号两池都命中）。
	// 空 = 未标注（股票信号或旧版本数据），自动交易按两环境开关兜底处理。
	Envs string `json:"envs" gorm:"size:16"`
	// Pool 上报该信号的监控池：stock / okx / bn，逗号分隔（同一信号被多个池命中）。
	// 空 = 旧数据。OKX 池允许 bn: 合约，靠这个字段和币安池的流水区分开。
	Pool      string    `json:"pool" gorm:"size:16"`
	CreatedAt time.Time `json:"createdAt" gorm:"autoCreateTime"`
}

func (SignalRecord) TableName() string {
	return "signal_record"
}

// SignalRecordQuery 信号流水分页查询条件。
// Keyword 同时模糊匹配股票代码与名称；时间筛的是信号所在 K 线时间（Unix 秒），0 表示该端不限。
type SignalRecordQuery struct {
	Keyword   string `json:"keyword"`
	StartTime int64  `json:"startTime"`
	EndTime   int64  `json:"endTime"`
	Page      int    `json:"page"`
	PageSize  int    `json:"pageSize"`
	// Source 信号来源过滤：crypto=仅加密标的（ok:/bn:/bt: 前缀）、stock=仅股票、空=全部。
	// 股票监控与 OKX 加密监控两套引擎各自的流水列表用它互不串扰。
	Source string `json:"source"`
	// Kind 方向过滤：buy=仅买点、sell=仅卖点，空=全部。对所有信号族生效（买卖点/T确/H确同按方向筛）。
	Kind string `json:"kind"`
	// Env 交易环境过滤：sim=模拟盘、live=实盘，空=不限。
	// 模拟盘同时包含未标注环境的旧加密流水；实盘只含带 live 标注的记录。
	Env string `json:"env"`
}

// SignalRecordPageData 信号流水分页结果。
type SignalRecordPageData struct {
	List       []SignalRecord `json:"list"`
	Total      int64          `json:"total"`
	Page       int            `json:"page"`
	PageSize   int            `json:"pageSize"`
	TotalPages int            `json:"totalPages"`
}

// SignalStatQuery 信号操作收益统计的查询条件：按信号所在 K 线时间（Unix 秒）圈定区间。
type SignalStatQuery struct {
	StartTime int64 `json:"startTime"`
	EndTime   int64 `json:"endTime"`
	// Source 统计来源过滤：crypto=仅加密标的、stock=仅股票、空=全部。语义同 SignalRecordQuery.Source。
	Source string `json:"source"`
	// Env 交易环境过滤，语义同 SignalRecordQuery.Env。
	Env string `json:"env"`
	// Family 统计哪一族。空 = buysell，保持原来的买卖点收益口径。
	Family string `json:"family"`
}

// SignalStatItem 信号操作收益统计：整体为一条，每只股票各一条。
// 口径是「买点开仓、卖点平仓」逐笔配对，同一代码的不同周期各自独立配对，不跨周期混算。
type SignalStatItem struct {
	Code    string  `json:"code"`    // 股票代码；整体统计时为空
	Name    string  `json:"name"`    // 股票名称
	Trades  int     `json:"trades"`  // 已平仓笔数
	Wins    int     `json:"wins"`    // 其中盈利笔数
	WinRate float64 `json:"winRate"` // 胜率（0-1）
	Return  float64 `json:"return"`  // 累计收益率（各笔等权累加，0.012 表示 +1.2%）
	Open    int     `json:"open"`    // 已买入未卖出的笔数（持仓中）
}

// SignalStatResult 信号操作收益统计结果：整体 + 按股票。
type SignalStatResult struct {
	Overall SignalStatItem   `json:"overall"`
	Stocks  []SignalStatItem `json:"stocks"`
}
