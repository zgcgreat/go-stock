package data

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go-stock/backend/models"
)

// 新增数据源工具的纯函数单测：只测参数解析与 Markdown 构建，不依赖网络。

func TestMarketEmotionToMarkdown(t *testing.T) {
	em := &MarketEmotion{
		MarketDegree:      "72",
		ShszBalance:       "1.5万亿",
		ShszBalanceChange: "+300亿",
		UpRatio:           "65%",
		UpRatioNum:        "3200",
		Performance:       "2.5%",
		UpOpenRatio:       "20%",
		ProfitRatio:       "80%",
		UpDownDis: struct {
			SuspendNum int `json:"suspend_num"`
			UpNum      int `json:"up_num"`
			DownNum    int `json:"down_num"`
			RiseNum    int `json:"rise_num"`
			FallNum    int `json:"fall_num"`
			FlatNum    int `json:"flat_num"`
		}{SuspendNum: 2, UpNum: 50, DownNum: 5, RiseNum: 3200, FallNum: 1500, FlatNum: 300},
		LimitUpBoard: struct {
			Row1 []string `json:"row1"`
			Row2 []string `json:"row2"`
			Row3 []string `json:"row3"`
		}{Row1: []string{"一板", "二板"}, Row2: []string{"30", "5"}, Row3: []string{"15%", ""}},
	}
	quotes := []IndexQuoteItem{{SecuName: "上证指数", LastPx: 3500.5, Change: 0.015, ChangePx: 52}}

	md := MarketEmotionToMarkdown(em, quotes)
	for _, want := range []string{"市场热度", "72", "上涨 3200", "涨停 50", "一板", "上证指数", "1.50%"} {
		if !strings.Contains(md, want) {
			t.Errorf("MarketEmotionToMarkdown 缺少 %q\n%s", want, md)
		}
	}
}

func TestIndexTlineToMarkdownSampling(t *testing.T) {
	res := &IndexTlineResult{
		Date:             "2026-11-01",
		TotalBalance:     1.5e12,
		BalanceChange:    3e10,
		BalanceChangePct: 2.0,
	}
	for i := 0; i < 240; i++ {
		res.Items = append(res.Items, IndexTlineItem{Minute: 930 + i, LastPx: 3500 + float64(i)*0.1, Change: 0.5, BusinessBalance: 1e10})
	}
	md := IndexTlineToMarkdown(res)
	if !strings.Contains(md, "15000 亿") || !strings.Contains(md, "+300 亿") {
		t.Errorf("成交额换算错误:\n%s", md)
	}
	if got := strings.Count(md, "\n| "); got > 35 {
		t.Errorf("分时点未抽样到 30 行以内: %d 行", got)
	}
}

func TestSectorAnchorsToMarkdown(t *testing.T) {
	empty := SectorAnchorsToMarkdown(nil)
	if !strings.Contains(empty, "暂无") {
		t.Errorf("空数据应返回提示: %s", empty)
	}
	md := SectorAnchorsToMarkdown([]SectorAnchor{
		{SymbolName: "半导体", CTime: "10:30", Float: "up"},
		{SymbolName: "券商", CTime: "11:00", Float: "down"},
	})
	for _, want := range []string{"半导体", "上涨", "券商", "下跌"} {
		if !strings.Contains(md, want) {
			t.Errorf("SectorAnchorsToMarkdown 缺少 %q\n%s", want, md)
		}
	}
}

func TestMarketStatisticToMarkdown(t *testing.T) {
	empty := MarketStatisticToMarkdown(nil)
	if !strings.Contains(empty, "暂无") {
		t.Errorf("空数据应返回提示: %s", empty)
	}
	md := MarketStatisticToMarkdown([]models.MarketStatistic{{
		DataDate: "2026-11-01", DataTime: "10:30", UpCount: 3200, DownCount: 1500,
		UpRatio: 0.65, SentimentDesc: "偏强", LimitUp: 50, LimitDown: 5, LimitRatio: 10,
		ShUpCount: 1500, ShDownCount: 700, SzUpCount: 1700, SzDownCount: 800,
	}})
	for _, want := range []string{"2026-11-01 10:30", "3200", "1500", "偏强"} {
		if !strings.Contains(md, want) {
			t.Errorf("MarketStatisticToMarkdown 缺少 %q\n%s", want, md)
		}
	}
}

func TestKoreaToolsMarkdown(t *testing.T) {
	klineMd := KoreaKLineToMarkdown("177.005930", []KLineData{
		{Day: "2026-10-30", Open: "70000", Close: "71000", High: "71500", Low: "69800", ChangePercent: "1.43", Volume: "1000"},
	})
	for _, want := range []string{"177.005930", "2026-10-30", "71000", "1.43"} {
		if !strings.Contains(klineMd, want) {
			t.Errorf("KoreaKLineToMarkdown 缺少 %q\n%s", want, klineMd)
		}
	}

	res := &GlobalIndexTrendResult{Code: "005930", Name: "三星电子", PreClose: 70000, Date: "2026-10-30"}
	res.Items = append(res.Items, GlobalIndexTrendItem{Time: "2026-10-30 09:00", Price: 70500, AvgPrice: 70200})
	trendMd := KoreaTrendToMarkdown(res)
	for _, want := range []string{"三星电子", "70000.00", "+0.71%"} {
		if !strings.Contains(trendMd, want) {
			t.Errorf("KoreaTrendToMarkdown 缺少 %q\n%s", want, trendMd)
		}
	}
}

func TestTushareDailyToMarkdown(t *testing.T) {
	if got := TushareDailyToMarkdown("000001.SZ", ""); !strings.Contains(got, "为空") {
		t.Errorf("空 CSV 应返回提示: %s", got)
	}
	csv := "ts_code,trade_date,close\n000001.SZ,20261030,12.30\n000001.SZ,20261029,12.10"
	md := TushareDailyToMarkdown("000001.SZ", csv)
	for _, want := range []string{"ts_code", "| 000001.SZ | 20261030 | 12.30 |", "20261029"} {
		if !strings.Contains(md, want) {
			t.Errorf("TushareDailyToMarkdown 缺少 %q\n%s", want, md)
		}
	}
	// 超过 60 行应截断
	var long strings.Builder
	long.WriteString("ts_code,trade_date,close\n")
	for i := 0; i < 100; i++ {
		long.WriteString("000001.SZ,20260101,1.0\n")
	}
	if !strings.Contains(TushareDailyToMarkdown("000001.SZ", long.String()), "仅展示前 60 行") {
		t.Error("长结果应截断到 60 行并提示")
	}
}

func TestReutersNewsToMarkdown(t *testing.T) {
	// 匿名结构体字段众多，经 JSON 反序列化构造测试数据
	newsJSON := `{
		"statusCode": 200,
		"result": {"articles": [
			{"title": "Fed cuts rates", "published_time": "2026-11-01T10:00:00Z",
			 "source": {"name": "Reuters"}, "description": "The Federal Reserve cut rates."}
		]}
	}`
	var news models.ReutersNews
	if err := json.Unmarshal([]byte(newsJSON), &news); err != nil {
		t.Fatalf("构造测试数据失败: %v", err)
	}

	md := ReutersNewsToMarkdown(&news, 10)
	for _, want := range []string{"Fed cuts rates", "Reuters", "The Federal Reserve cut rates."} {
		if !strings.Contains(md, want) {
			t.Errorf("ReutersNewsToMarkdown 缺少 %q\n%s", want, md)
		}
	}

	empty := &models.ReutersNews{StatusCode: 200}
	if got := ReutersNewsToMarkdown(empty, 10); !strings.Contains(got, "暂无") {
		t.Errorf("无文章应返回提示: %s", got)
	}
}

func TestConceptPlatesToMarkdown(t *testing.T) {
	plates := []ConceptPlate{
		{Code: "885640", Name: "人工智能"},
		{Code: "881121", Name: "半导体"},
	}
	md := ConceptPlatesToMarkdown("", plates, "智能")
	if !strings.Contains(md, "人工智能") || strings.Contains(md, "半导体") {
		t.Errorf("keyword 过滤失效:\n%s", md)
	}
	if got := ConceptPlatesToMarkdown("", plates, "不存在"); !strings.Contains(got, "未找到") {
		t.Errorf("无匹配应返回提示: %s", got)
	}
	if got := ConceptPlatesToMarkdown("industry", nil, ""); !strings.Contains(got, "行业板块") {
		t.Errorf("industry 标签错误: %s", got)
	}
}

func TestConceptKLineToMarkdown(t *testing.T) {
	if got := ConceptKLineToMarkdown("人工智能", "885640", nil, 60); !strings.Contains(got, "未找到") {
		t.Errorf("空数据应返回提示: %s", got)
	}
	kline := &models.ConceptKLineData{Name: "人工智能"}
	for i := 0; i < 10; i++ {
		kline.KLines = append(kline.KLines, models.ConceptKLineItem{Date: "2026-10-30", Open: 1, Close: 2, High: 3, Low: 0.5, Volume: 100})
	}
	md := ConceptKLineToMarkdown("人工智能", "885640", kline, 5)
	if got := strings.Count(md, "\n| 2026"); got != 5 {
		t.Errorf("bars 截断失效, got %d 行", got)
	}
}

func TestSignalRecordsAndStatsMarkdown(t *testing.T) {
	q, ok := parseSignalRecordQuery(`{"keyword":"平安","page":0,"pageSize":500}`)
	if !ok {
		t.Fatal("解析失败")
	}
	if q.Page != 1 || q.PageSize != 100 {
		t.Errorf("默认值修正失效: page=%d pageSize=%d", q.Page, q.PageSize)
	}

	if got := SignalRecordsToMarkdown(nil); !strings.Contains(got, "未找到") {
		t.Errorf("空数据应返回提示: %s", got)
	}
	price := 12.3
	score := 7.0
	pageData := &models.SignalRecordPageData{
		Total: 1, Page: 1, PageSize: 20, TotalPages: 1,
		List: []models.SignalRecord{{
			Code: "000001", Name: "平安银行", Kind: "buy", Family: "buysell", Klt: "101",
			Price: &price, Score: &score, Detail: "三路共振", At: time.Now().UnixMilli(),
		}},
	}
	md := SignalRecordsToMarkdown(pageData)
	for _, want := range []string{"平安银行", "买点", "buysell", "12.300", "三路共振"} {
		if !strings.Contains(md, want) {
			t.Errorf("SignalRecordsToMarkdown 缺少 %q\n%s", want, md)
		}
	}

	stats := &models.SignalStatResult{
		Overall: models.SignalStatItem{Trades: 10, Wins: 6, WinRate: 0.6, Return: 0.05, Open: 2},
		Stocks:  []models.SignalStatItem{{Code: "000001", Name: "平安银行", Trades: 5, Wins: 3, WinRate: 0.6, Return: 0.03}},
	}
	statsMd := SignalStatsToMarkdown(stats)
	for _, want := range []string{"胜率 60.0%", "+5.00%", "平安银行"} {
		if !strings.Contains(statsMd, want) {
			t.Errorf("SignalStatsToMarkdown 缺少 %q\n%s", want, statsMd)
		}
	}
}

func TestCustomStrategiesToMarkdown(t *testing.T) {
	if got := CustomStrategiesToMarkdown(nil); !strings.Contains(got, "暂无") {
		t.Errorf("空数据应返回提示: %s", got)
	}
	md := CustomStrategiesToMarkdown(&models.CustomStrategyPageData{
		Total: 1, Page: 1, PageSize: 20, TotalPages: 1,
		List: []models.CustomStrategy{{ID: 3, Name: "低波蓝筹", Description: "低市盈率", SortOrder: 1}},
	})
	for _, want := range []string{"低波蓝筹", "低市盈率"} {
		if !strings.Contains(md, want) {
			t.Errorf("CustomStrategiesToMarkdown 缺少 %q\n%s", want, md)
		}
	}
}

func TestParseExportTable(t *testing.T) {
	if _, msg := ParseExportTable(`{}`); !strings.Contains(msg, "columns") {
		t.Errorf("缺 columns 应报错: %s", msg)
	}
	if _, msg := ParseExportTable(`{"columns":[{"title":"代码","key":"code"}]}`); !strings.Contains(msg, "rows") {
		t.Errorf("缺 rows 应报错: %s", msg)
	}
	table, msg := ParseExportTable(`{"sheetName":"","columns":[{"title":"代码","key":"code"}],"rows":[{"code":"000001"}]}`)
	if table == nil {
		t.Fatalf("解析失败: %s", msg)
	}
	if table.SheetName != "AI导出" || len(table.Columns) != 1 || len(table.Rows) != 1 {
		t.Errorf("解析结果错误: %+v", table)
	}
}

func TestExportFileNameSanitize(t *testing.T) {
	if got := sanitizeExportFileName("选股:结果/2026*11?01"); got != "选股结果20261101" {
		t.Errorf("文件名清理失效: %q", got)
	}
	if got := sanitizeExportFileName("///"); got != "" {
		t.Errorf("全非法字符应返回空: %q", got)
	}
}

func TestOKXRankingsMarkdown(t *testing.T) {
	empty := OKXRankingsToMarkdown("bad_kind", nil)
	if !strings.Contains(empty, "gainers") {
		t.Errorf("空数据应返回 kind 提示: %s", empty)
	}
	md := OKXRankingsToMarkdown("funding", []OKXRankItem{
		{InstId: "BTC-USDT-SWAP", Last: 68000, ChangePct: 2.5, VolUsd: 1.2e9, FundingRate: 0.01, NextFundingTs: time.Now().UnixMilli()},
	})
	for _, want := range []string{"资金费率榜", "BTC-USDT-SWAP", "+2.50%", "+0.0100%"} {
		if !strings.Contains(md, want) {
			t.Errorf("OKXRankingsToMarkdown 缺少 %q\n%s", want, md)
		}
	}
	lsMd := OKXRankingsToMarkdown("longshort", []OKXRankItem{{InstId: "ETH-USDT-SWAP", LongShortRatio: 1.35}})
	if !strings.Contains(lsMd, "1.35") {
		t.Errorf("多空比列缺失:\n%s", lsMd)
	}
}

func TestExchangeAnnouncementsMarkdown(t *testing.T) {
	if got := ExchangeAnnouncementsToMarkdown(nil); !strings.Contains(got, "binance") {
		t.Errorf("空数据应返回 source 提示: %s", got)
	}
	md := ExchangeAnnouncementsToMarkdown([]ExchangeAnnouncement{
		{Source: "okx", Title: "新币上线公告", PublishedAt: time.Now().UnixMilli(), Catalog: "新币上线", URL: "https://www.okx.com/a"},
	})
	for _, want := range []string{"OKX", "新币上线公告", "https://www.okx.com/a"} {
		if !strings.Contains(md, want) {
			t.Errorf("ExchangeAnnouncementsToMarkdown 缺少 %q\n%s", want, md)
		}
	}
}

func TestSentimentToMarkdown(t *testing.T) {
	result := models.SentimentResult{
		Score: 0.6, Category: Positive, PositiveCount: 5, NegativeCount: 1,
		Description: "整体偏正面",
	}
	words := []models.WordFreqWithWeight{{Word: "利好", Frequency: 3, Weight: 1.5, Score: 4.5}}
	md := SentimentToMarkdown(result, words)
	for _, want := range []string{"正面", "利好", "整体偏正面", "仅供辅助参考"} {
		if !strings.Contains(md, want) {
			t.Errorf("SentimentToMarkdown 缺少 %q\n%s", want, md)
		}
	}
}
