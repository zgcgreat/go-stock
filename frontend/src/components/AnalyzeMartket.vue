<script setup>

import { GetTodayMarketStatistic, GetMarketStatisticByDate, GetIndexTline, GetSectorAnchors, GetMarketEmotion, GetIndexQuotes, GlobalStockIndexes, GetGlobalIndexTrend, GetKoreaDayKLine } from '../../wailsjs/go/main/MarketService'
import { RzrqTrend } from '../../wailsjs/go/main/MarketService';
import * as echarts from "../echartsSetup";
import {onMounted, onUnmounted, ref, computed, nextTick, watch} from "vue";
import {usePolling} from '../utils/usePolling'
import { smaValues } from './kline/calc/core'
import {ChevronDownOutline, ChevronForwardOutline, ExpandOutline, CloseOutline} from "@vicons/ionicons5";
// 046 合并恢复：Web 端异动分析套件所需的桥接函数（源自 23e91f9）
import { AnalyzeSentimentWithFreqWeight, GetRecentDaysMarketStatistic, GetDailyChangeStats, GetChangeTypeDailyStats, GetChangeRank, GetDailyDimensionStats, GetTypeStatsByDate, IsTradingTime } from "../services/wails-bridge.js";
const {darkTheme, chartHeight} = defineProps({
  chartHeight: {
    type: Number,
    default: 500
  },
  darkTheme: {
    type: Boolean,
    default: false
  }
})
// === 046 合并恢复：Web 端异动分析套件声明（源自 23e91f9，必须早于 watch/onMounted 求值） ===
const treemapRef = ref(null)
const dailyUpDownChartRef = ref(null)
const dailyLimitChartRef = ref(null)
const changeStatsChartRef = ref(null)
const changeTypeChartRef = ref(null)
const changeRankStockRef = ref(null)
const changeRankIndustryRef = ref(null)
const changeRankConceptRef = ref(null)
const showTreemap = ref(false)
const showDailyChart = ref(false)
const showChangeStats = ref(false)
const showChangeRank = ref(false)
const changeRankDays = ref(1)
const showBullBearRank = ref(false)
const bullBearDays = ref(1)
const bullBearStockUpRef = ref(null)
const bullBearStockDownRef = ref(null)
const bullBearIndustryUpRef = ref(null)
const bullBearIndustryDownRef = ref(null)
const bullBearConceptUpRef = ref(null)
const bullBearConceptDownRef = ref(null)
const showDimensionModal = ref(false)
const dimensionModalTitle = ref('')
const dimensionDetailChartRef = ref(null)
// 046 合并恢复：折叠面板触发区域（源自 23e91f9）
const triggerAreas = ref(["main", "extra", "arrow"])

function getOrInitChart(el) {
  if (!el) return null
  if (!el.clientWidth || !el.clientHeight) return null
  const exist = echarts.getInstanceByDom(el)
  if (exist) return exist
  return echarts.init(el)
}

function aggregateByDate(data) {
  if (!data || data.length === 0) return []
  const grouped = {}
  data.forEach(d => {
    const date = d.dataDate
    if (!grouped[date] || d.dataTime >= grouped[date].dataTime) {
      grouped[date] = d
    }
  })
  return Object.keys(grouped).sort().map(date => grouped[date])
}

// === 046 合并恢复：上游市场概览状态与函数（源自 982c4d0） ===
const todayTs = Date.now()
const selectedDate = ref(todayTs)
const selectedDateStr = computed(() => {
  const d = new Date(selectedDate.value)
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
})
const viewingToday = computed(() => {
  const d = new Date(selectedDate.value)
  const t = new Date()
  return d.getFullYear() === t.getFullYear() && d.getMonth() === t.getMonth() && d.getDate() === t.getDate()
})
function disableFutureDate(ts) {
  return ts > Date.now()
}
const emotion = ref(null)
const globalIndexes = ref([])
const aShareIndexNames = ['上证指数', '深证成指', '创业板指', '科创50']
const aShareIndexes = ref([])

async function handleIndexQuotes() {
  try {
    const quotes = await GetIndexQuotes()
    if (!quotes || quotes.length === 0) return
    aShareIndexes.value = aShareIndexNames
      .map(n => {
        const q = quotes.find(i => i.secu_name === n || i.secu_name.startsWith(n) || n.startsWith(i.secu_name))
        return q ? {
          name: q.secu_name,
          lastPx: q.last_px,
          change: (q.change * 100).toFixed(2) + '%'
        } : null
      })
      .filter(Boolean)
    console.log('[AnalyzeMartket] aShareIndexes:', aShareIndexes.value)
  } catch (error) {
    console.error('获取A股指数行情失败:', error)
  }
}

async function handleEmotion() {
  try {
    emotion.value = await GetMarketEmotion()
  } catch (error) {
    console.error('获取市场情绪数据失败:', error)
  }
}

async function handleGlobalIndexes() {
  try {
    const resp = await GlobalStockIndexes()
    if (!resp) return
    const all = [
      ...(resp.common || []),
      ...(resp.asia || []),
      ...(resp.america || [])
    ]
    globalIndexes.value = all.map(item => {
      const zxj = parseFloat(item.zxj)
      return {
        name: item.name || item.code || '',
        lastPx: isNaN(zxj) ? null : zxj,
        change: item.zdf || ''
      }
    }).filter(i => i.name)
    console.log('[AnalyzeMartket] globalIndexes names:', globalIndexes.value.map(i => i.name))
  } catch (error) {
    console.error('获取全球指数数据失败:', error)
  }
}

function minuteToTime(minute) {
  const h = Math.floor(minute / 100)
  const m = minute % 100
  return (h < 10 ? '0' + h : h) + ':' + (m < 10 ? '0' + m : m)
}

// 046 合并恢复：格式化成交额（源自 982c4d0，renderTlineChart tooltip 依赖）
function formatBalance(val) {
  if (!val || val <= 0) return '--'
  if (val >= 1e12) return (val / 1e12).toFixed(2) + '万亿'
  if (val >= 1e8) return (val / 1e8).toFixed(2) + '亿'
  if (val >= 1e4) return (val / 1e4).toFixed(2) + '万'
  return val.toFixed(0)
}

function parseMinuteFromTime(cTime) {
  const timePart = cTime.split(' ')[1] || ''
  const parts = timePart.split(':')
  if (parts.length >= 2) {
    return parseInt(parts[0]) * 100 + parseInt(parts[1])
  }
  return 0
}

const common = ref([])
const america = ref([])
const europe = ref([])
const asia = ref([])
const mainIndex = ref([])
const chinaIndex = ref([])
const other = ref([])
const globalStockIndexes = ref(null)
const chartRef = ref(null);
const limitChartRef = ref(null);
const tlineChartRef = ref(null);
const rzrqChartRef = ref(null);
const kospiChartRef = ref(null);
const hynixChartRef = ref(null);
const samsungChartRef = ref(null);
// usePolling：每分钟刷新市场数据；窗口隐藏时自动暂停，卸载自动清理
const {start: startPolling, stop: stopPolling} = usePolling(function () {
  handleGlobalIndexes()
  handleIndexQuotes()
  handleEmotion()
  // 韩国KOSPI指数与SK海力士分时始终为当日实时数据（KST交易时段与A股不同，不受日期筛选影响）
  handleKoreaCharts()
  // 仅查看当日时自动刷新涨跌停和分时
  if (viewingToday.value) {
    handleChart()
    handleTlineChart()
  }
}, 1000 * 60)
// 图表全屏查看：fullscreenType 取 'tline'（指数分时）/ 'limit'（涨跌停家数比）/ 'rzrq'（融资融券走势）
const fullscreenChartRef = ref(null)
const showFullscreen = ref(false)
const fullscreenType = ref('')
// 缓存各图表最近一次的数据，供全屏弹窗复用，避免重复请求
let tlineCache = null
let limitCache = null
let rzrqCache = null

function openFullscreen(type) {
  fullscreenType.value = type
  showFullscreen.value = true
  nextTick(() => renderFullscreenChart())
}

function renderFullscreenChart() {
  const el = fullscreenChartRef.value
  if (!el) return
  const type = fullscreenType.value
  if (type === 'tline' && tlineCache) {
    renderTlineChart(tlineCache.items, tlineCache.anchors, el)
  } else if (type === 'limit' && limitCache) {
    renderLimitChart(limitCache, el)
  } else if (type === 'rzrq' && rzrqCache) {
    renderRzrqChart(rzrqCache.items, rzrqCache.rzyeUnit, rzrqCache.rzjlrUnit, rzrqCache.updateTime, el)
  }
}

// 弹窗关闭后销毁实例，避免重复 init 告警与内存泄漏
watch(showFullscreen, (show) => {
  if (!show && fullscreenChartRef.value) {
    const inst = echarts.getInstanceByDom(fullscreenChartRef.value)
    if (inst) inst.dispose()
  }
})

// 韩国市场图表（KOSPI + SK海力士 + 三星电子）：显示/隐藏 + 分时/日K切换 + 数据与错误状态
// 默认隐藏，用户点击展开后记住选择（存 '1' 才显示）
const koreaChartsVisible = ref(localStorage.getItem('koreaChartsVisible') === '1')
const kospiResult = ref(null)
const hynixResult = ref(null)
const samsungResult = ref(null)
const kospiError = ref('')
const hynixError = ref('')
const samsungError = ref('')
// 日K模式状态（数据源 Naver：分时主源东财失败时后端自动切 Naver 兜底；日K仅 Naver，腾讯韩股历史K线仅返回1根不可用）
const kospiMode = ref('trend')
const hynixMode = ref('trend')
const samsungMode = ref('trend')
const kospiDayK = ref(null)
const hynixDayK = ref(null)
const samsungDayK = ref(null)
const kospiDayError = ref('')
const hynixDayError = ref('')
const samsungDayError = ref('')

// 三张图的统一配置（代码/名称/单位/各状态 ref），驱动通用取数与渲染逻辑
const koreaCards = {
  kospi: {
    code: '100.KS11', name: '韩国KOSPI', unit: '点位',
    chartRef: kospiChartRef, result: kospiResult, error: kospiError,
    mode: kospiMode, dayK: kospiDayK, dayError: kospiDayError,
  },
  hynix: {
    code: '177.000660', name: 'SK海力士', unit: '韩元',
    chartRef: hynixChartRef, result: hynixResult, error: hynixError,
    mode: hynixMode, dayK: hynixDayK, dayError: hynixDayError,
  },
  samsung: {
    code: '177.005930', name: '三星电子', unit: '韩元',
    chartRef: samsungChartRef, result: samsungResult, error: samsungError,
    mode: samsungMode, dayK: samsungDayK, dayError: samsungDayError,
  },
}

// 046 合并恢复：韩股卡片模式错误与切换（源自 982c4d0）
// 当前模式下图表应展示的错误文案（空串=无错误）
function koreaCardError(key) {
  const c = koreaCards[key]
  return c.mode.value === 'day' ? c.dayError.value : c.error.value
}

// 切换分时/日K，切换后立即拉取并渲染
function setKoreaMode(key, mode) {
  const c = koreaCards[key]
  if (c.mode.value === mode) return
  c.mode.value = mode
  fetchKoreaCard(key)
}

function toggleKoreaCharts() {
  koreaChartsVisible.value = !koreaChartsVisible.value
  localStorage.setItem('koreaChartsVisible', koreaChartsVisible.value ? '1' : '0')
  if (koreaChartsVisible.value) {
    nextTick(() => renderKoreaCharts())
  }
}

let handleChartInterval=null
let handleIndexInterval=null
let treemapchart =null;

onMounted(() => {
  handleChart()
  handleTlineChart()
  handleKoreaCharts()
  handleRzrqChart()
  handleGlobalIndexes()
  handleIndexQuotes()
  handleEmotion()
  // 每分钟刷新行情；窗口隐藏（最小化/托盘）时 usePolling 自动暂停
  startPolling()
})

onUnmounted(() => {
  stopPolling()
})

watch(showTreemap, (newVal) => {
  if (newVal) {
    nextTick(() => {
      handleTreemap()
    })
  }
})

watch(showDailyChart, (newVal) => {
  if (newVal) {
    nextTick(() => {
      handleDailyChart()
    })
  }
})

watch(showChangeStats, (newVal) => {
  if (newVal) {
    nextTick(() => {
      handleChangeStats()
    })
  }
})

watch(showChangeRank, (newVal) => {
  if (newVal) {
    nextTick(() => {
      handleChangeRank()
    })
  }
})

watch(changeRankDays, () => {
  handleChangeRank()
})

// 「主要股指」折叠块：默认收起。
// 配合 display-directive="if"，收起时内容不渲染（图表容器 ref 为 null，echarts 不会在隐藏容器上初始化出 0 宽高空白图）；
// 展开时内容挂载后再统一渲染常驻的三张图（涨跌家数比 / 涨跌停家数比 / 当日异动次数最多的概念）。
const collapseExpanded = ref([])

watch(collapseExpanded, (newVal) => {
  if (!newVal || newVal.length === 0) return
  nextTick(() => {
    handleChart()
    handleChangeRank()
  })
})

watch(showBullBearRank, (newVal) => {
  if (newVal) {
    nextTick(() => {
      handleBullBearRank()
    })
  }
})

watch(bullBearDays, () => {
  handleBullBearRank()
})

watch(showDimensionModal, (newVal) => {
  if (newVal) {
    nextTick(() => {
      handleDimensionDetail()
    })
  }
})

function getIndex() {
  GlobalStockIndexes().then((res) => {
    globalStockIndexes.value = res
    common.value = res["common"]
    america.value = res["america"]
    europe.value = res["europe"]
    asia.value = res["asia"]
    other.value = res["other"]
    mainIndex.value=asia.value.filter(function (item) {
      return ['上海',"深圳","香港","台湾","北京","东京","首尔","纽约","纳斯达克"].includes(item.location)
    }).concat(america.value.filter(function (item) {
      return ['上海',"深圳","香港","台湾","北京","东京","首尔","纽约","纳斯达克"].includes(item.location)
    }))

    chinaIndex.value=asia.value.filter(function (item) {
      return ['上海',"深圳","香港","台湾","北京"].includes(item.location)
    })

  })
}

async function handleChart(){
  try {
    const data = await GetTodayMarketStatistic()
    if (data && data.length > 0) {
      limitCache = data
      renderLimitChart(data)
    }
  } catch (error) {
    console.error('获取市场统计数据失败:', error)
  }
}

// 指数分时图 + 板块异动标记
async function handleTlineChart() {
  try {
    const [tlineResult, anchors] = await Promise.all([
      GetIndexTline(selectedDateStr.value),
      GetSectorAnchors(selectedDateStr.value)
    ])
    console.log('[AnalyzeMartket] date:', selectedDateStr.value, 'tline:', tlineResult?.items?.length, 'items, anchors:', (anchors || []).length)
    if (tlineResult && tlineResult.items && tlineResult.items.length > 0) {
      tlineCache = {items: tlineResult.items, anchors: anchors || []}
      renderTlineChart(tlineResult.items, anchors || [])
    }
  } catch (error) {
    console.error('获取指数分时数据失败:', error)
  }
}

// 韩国市场图表：KOSPI + SK海力士 + 三星电子
// 分时：主源东财（后端内置 3 次重试 + Naver 兜底，KOSPI 指数 Naver 不支持分时仅东财）
// 日K：Naver（KOSPI 指数与个股全支持，250 根）
// 错误直接展示在图表区域（不吞掉），便于定位（如后端未重启导致绑定缺失、接口失败等）
async function handleKoreaCharts() {
  await Promise.allSettled(Object.keys(koreaCards).map(key => fetchKoreaCard(key)))
}

// 按当前模式拉取单张卡片数据（分时 or 日K）
async function fetchKoreaCard(key) {
  const c = koreaCards[key]
  const isDay = c.mode.value === 'day'
  try {
    if (isDay) {
      const kl = await GetKoreaDayKLine(c.code, 250)
      if (kl && kl.length > 0) {
        c.dayK.value = kl
        c.dayError.value = ''
      } else {
        c.dayK.value = null
        c.dayError.value = '暂无日K数据'
      }
    } else {
      const v = await GetGlobalIndexTrend(c.code)
      if (v && v.items && v.items.length > 0) {
        c.result.value = v
        c.error.value = ''
      } else {
        c.result.value = null
        c.error.value = '暂无分时数据'
      }
    }
  } catch (e) {
    const msg = '获取失败: ' + (e && e.message ? e.message : String(e))
    if (isDay) {
      c.dayK.value = null
      c.dayError.value = msg
    } else {
      c.result.value = null
      c.error.value = msg
    }
    console.error('获取' + c.name + (isDay ? '日K' : '分时') + '数据失败:', e)
  }
  renderKoreaCard(key)
}

// 仅在可见时渲染（隐藏状态下 echarts 初始化会得到 0 尺寸导致空白）
function renderKoreaCharts() {
  if (!koreaChartsVisible.value) return
  Object.keys(koreaCards).forEach(key => renderKoreaCard(key))
}

// 按当前模式渲染单张卡片
function renderKoreaCard(key) {
  if (!koreaChartsVisible.value) return
  const c = koreaCards[key]
  if (c.mode.value === 'day') {
    if (c.dayK.value) {
      renderKoreaDayChart(c.chartRef, c.dayK.value, c.name)
    }
  } else {
    if (c.result.value) {
      renderKoreaTrendChart(c.chartRef, c.result.value, c.name, c.unit)
    }
  }
}

function renderKoreaTrendChart(chartRef, result, defaultName, yUnit) {
  if (!chartRef.value || !result || !result.items || result.items.length === 0) return
  const chart = echarts.init(chartRef.value)

  const times = result.items.map(d => (d.time || '').split(' ')[1])
  const prices = result.items.map(d => d.price)
  const avgPrices = result.items.map(d => d.avgPrice)
  const preClose = result.preClose || 0
  const last = prices[prices.length - 1] || 0
  const changeVal = preClose > 0 ? last - preClose : 0
  const changePct = preClose > 0 ? changeVal / preClose * 100 : 0
  const upColor = '#ef4444'
  const downColor = '#22c55e'
  const priceColor = changePct >= 0 ? upColor : downColor

  const textColor = darkTheme ? '#ccc' : '#333'
  const subTextColor = darkTheme ? '#999' : '#666'
  const lineColor = darkTheme ? '#444' : '#ccc'

  const option = {
    darkMode: darkTheme,
    title: {
      text: (result.name || defaultName) + ' 分时',
      left: 'center',
      textStyle: {color: textColor, fontSize: 14},
      subtext: last.toFixed(2) + '  ' + (changeVal >= 0 ? '+' : '') + changeVal.toFixed(2)
        + '  ' + (changePct >= 0 ? '+' : '') + changePct.toFixed(2) + '%'
        + (result.date ? '（' + result.date + '）' : ''),
      subtextStyle: {color: priceColor, fontSize: 12}
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {type: 'cross'},
      formatter: function (params) {
        let html = '<b>' + params[0].axisValue + '</b><br/>'
        const idx = params[0].dataIndex
        params.forEach(function (p) {
          if (p.value == null) return
          html += p.marker + ' ' + p.seriesName + ': <b>' + p.value.toFixed(2) + '</b><br/>'
        })
        const price = prices[idx]
        if (preClose > 0 && price != null) {
          const pct = (price - preClose) / preClose * 100
          const color = pct >= 0 ? upColor : downColor
          html += '<span style="color:' + color + '">涨跌幅: ' + (pct >= 0 ? '+' : '') + pct.toFixed(2) + '%</span>'
        }
        return html
      }
    },
    legend: {
      data: [yUnit, '均价'],
      top: 60,
      textStyle: {color: textColor, fontSize: 11}
    },
    grid: {left: '3%', right: '4%', bottom: '3%', top: 82, containLabel: true},
    xAxis: {
      type: 'category',
      data: times,
      boundaryGap: false,
      axisLabel: {color: subTextColor},
      axisLine: {lineStyle: {color: lineColor}}
    },
    yAxis: {
      type: 'value', name: yUnit, scale: true,
      axisLabel: {color: subTextColor},
      axisLine: {lineStyle: {color: lineColor}},
      splitLine: {lineStyle: {color: darkTheme ? '#333' : '#eee'}}
    },
    series: [
      {
        name: yUnit,
        type: 'line',
        data: prices,
        smooth: false,
        symbol: 'none',
        lineStyle: {color: priceColor, width: 1.5},
        itemStyle: {color: priceColor},
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            {offset: 0, color: changePct >= 0 ? 'rgba(239, 68, 68, 0.15)' : 'rgba(34, 197, 94, 0.15)'},
            {offset: 1, color: 'rgba(59, 130, 246, 0.01)'}
          ])
        },
        markLine: {
          silent: true,
          symbol: 'none',
          label: {
            formatter: '昨收 ' + preClose.toFixed(2),
            position: 'insideEndTop',
            color: subTextColor,
            fontSize: 10
          },
          lineStyle: {color: '#888', type: 'dashed', width: 1},
          data: preClose > 0 ? [{yAxis: preClose}] : []
        }
      },
      {
        name: '均价',
        type: 'line',
        data: avgPrices,
        smooth: false,
        symbol: 'none',
        lineStyle: {color: '#f59e0b', width: 1},
        itemStyle: {color: '#f59e0b'}
      }
    ]
  }

  chart.setOption(option)
  chart.resize()
}

// 韩股日K：蜡烛图 + MA5/10/20 + 成交量（数据源 Naver，KLineData 字段为字符串）
function renderKoreaDayChart(chartRef, klines, name) {
  if (!chartRef.value || !klines || klines.length === 0) return
  const chart = echarts.init(chartRef.value)

  const dates = klines.map(k => k.day)
  const opens = klines.map(k => parseFloat(k.open))
  const closes = klines.map(k => parseFloat(k.close))
  // ECharts candlestick 数据格式：[开, 收, 低, 高]
  const ohlc = klines.map(k => [parseFloat(k.open), parseFloat(k.close), parseFloat(k.low), parseFloat(k.high)])
  const volumes = klines.map((k, i) => ({
    value: parseFloat(k.volume),
    itemStyle: {color: closes[i] >= opens[i] ? 'rgba(239,68,68,0.7)' : 'rgba(34,197,94,0.7)'}
  }))
  const calcMA = n => smaValues(closes, n).map(v => (v == null ? null : +v.toFixed(2)))

  const last = closes[closes.length - 1]
  const prev = closes.length > 1 ? closes[closes.length - 2] : last
  const changeVal = last - prev
  const changePct = prev > 0 ? changeVal / prev * 100 : 0
  const upColor = '#ef4444'
  const downColor = '#22c55e'
  const priceColor = changeVal >= 0 ? upColor : downColor
  // 韩股个股价格量级大（如三星 248250 韩元）不显示小数；KOSPI 指数保留两位
  const fmt = v => v >= 10000 ? v.toFixed(0) : v.toFixed(2)

  const textColor = darkTheme ? '#ccc' : '#333'
  const subTextColor = darkTheme ? '#999' : '#666'
  const lineColor = darkTheme ? '#444' : '#ccc'

  const option = {
    darkMode: darkTheme,
    title: {
      text: name + ' 日K',
      left: 'center',
      textStyle: {color: textColor, fontSize: 14},
      subtext: fmt(last) + '  ' + (changeVal >= 0 ? '+' : '') + fmt(changeVal)
        + '  ' + (changePct >= 0 ? '+' : '') + changePct.toFixed(2) + '%'
        + '（' + dates[0] + ' ~ ' + dates[dates.length - 1] + '）',
      subtextStyle: {color: priceColor, fontSize: 12}
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {type: 'cross'},
      formatter: function (params) {
        const idx = params[0].dataIndex
        let html = '<b>' + dates[idx] + '</b><br/>'
        const k = klines[idx]
        if (k) {
          html += '开: ' + k.open + ' 高: ' + k.high + '<br/>低: ' + k.low + ' 收: <b>' + k.close + '</b><br/>量: ' + k.volume
        }
        return html
      }
    },
    legend: {
      data: ['MA5', 'MA10', 'MA20'],
      top: 60,
      textStyle: {color: textColor, fontSize: 11}
    },
    grid: [
      {left: '3%', right: '3%', top: 82, height: '46%'},
      {left: '3%', right: '3%', top: '82%', height: '12%'}
    ],
    xAxis: [
      {
        type: 'category', data: dates, gridIndex: 0,
        axisLabel: {color: subTextColor},
        axisLine: {lineStyle: {color: lineColor}}
      },
      {
        type: 'category', data: dates, gridIndex: 1,
        axisLabel: {show: false}, axisTick: {show: false},
        axisLine: {lineStyle: {color: lineColor}}
      }
    ],
    yAxis: [
      {
        type: 'value', gridIndex: 0, scale: true,
        axisLabel: {color: subTextColor},
        axisLine: {lineStyle: {color: lineColor}},
        splitLine: {lineStyle: {color: darkTheme ? '#333' : '#eee'}}
      },
      {
        type: 'value', gridIndex: 1, scale: true,
        axisLabel: {show: false}, splitLine: {show: false}
      }
    ],
    // 内部缩放默认显示最近 30%（约75根），可滚轮/拖动查看更多
    dataZoom: [{type: 'inside', xAxisIndex: [0, 1], start: 70, end: 100}],
    series: [
      {
        name: 'K线',
        type: 'candlestick',
        data: ohlc,
        xAxisIndex: 0,
        yAxisIndex: 0,
        itemStyle: {color: upColor, color0: downColor, borderColor: upColor, borderColor0: downColor}
      },
      {name: 'MA5', type: 'line', data: calcMA(5), symbol: 'none', smooth: false, lineStyle: {width: 1}, xAxisIndex: 0, yAxisIndex: 0},
      {name: 'MA10', type: 'line', data: calcMA(10), symbol: 'none', smooth: false, lineStyle: {width: 1}, xAxisIndex: 0, yAxisIndex: 0},
      {name: 'MA20', type: 'line', data: calcMA(20), symbol: 'none', smooth: false, lineStyle: {width: 1}, xAxisIndex: 0, yAxisIndex: 0},
      {
        name: '成交量',
        type: 'bar',
        data: volumes,
        xAxisIndex: 1,
        yAxisIndex: 1
      }
    ]
  }

  chart.setOption(option)
  chart.resize()
}
function renderLimitChart(data, el) {
  const target = el || limitChartRef.value
  if (!target || !data || data.length === 0) return

  const chart = echarts.getInstanceByDom(target) || echarts.init(target)

  const times = data.map(d => d.dataTime)
  const limitUps = data.map(d => d.limitUp)
  const limitDowns = data.map(d => d.limitDown)
  const ratios = data.map(d => d.limitRatio.toFixed(2))
  
  const option = {
    darkMode: darkTheme,
    title: {
      text: '涨跌停家数比',
      left: 'center',
      textStyle: {
        color: darkTheme ? '#ccc' : '#333',
        fontSize: 14
      }
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {
        type: 'cross'
      },
      formatter: function(params) {
        let result = params[0].axisValue + '<br/>'
        params.forEach(param => {
          result += param.marker + ' ' + param.seriesName + ': ' + param.value + '<br/>'
        })
        const idx = params[0].dataIndex
        if (idx < data.length) {
          const d = data[idx]
          result += `<span style="color:#666">涨跌停比: ${d.limitRatio.toFixed(2)}</span><br/>`
        }
        return result
      }
    },
    legend: {
      data: ['涨停家数', '跌停家数', '涨跌停比'],
      top: 36,
      textStyle: {color: darkTheme ? '#ccc' : '#333'}
    },
    xAxis: {
      type: 'category',
      data: times,
      axisLabel: {
        color: darkTheme ? '#999' : '#666',
        rotate: 45
      },
      axisLine: {
        lineStyle: {
          color: darkTheme ? '#444' : '#ccc'
        }
      }
    },
    yAxis: [
      {
        type: 'value',
        name: '家数',
        position: 'left',
        axisLabel: {
          color: darkTheme ? '#999' : '#666'
        },
        axisLine: {
          lineStyle: {
            color: darkTheme ? '#444' : '#ccc'
          }
        },
        splitLine: {
          lineStyle: {
            color: darkTheme ? '#333' : '#eee'
          }
        }
      },
      {
        type: 'value',
        name: '涨跌停比',
        position: 'right',
        axisLabel: {
          color: darkTheme ? '#999' : '#666'
        },
        axisLine: {
          lineStyle: {
            color: darkTheme ? '#444' : '#ccc'
          }
        },
        splitLine: {
          show: false
        }
      }
    ],
    series: [
      {
        name: '涨停家数',
        type: 'bar',
        stack: 'total',
        data: limitUps,
        itemStyle: {
          color: '#ef4444'
        }
      },
      {
        name: '跌停家数',
        type: 'bar',
        stack: 'total',
        data: limitDowns,
        itemStyle: {
          color: '#22c55e'
        }
      },
      {
        name: '涨跌停比',
        type: 'line',
        yAxisIndex: 1,
        data: ratios,
        smooth: true,
        lineStyle: {
          color: '#f59e0b',
          width: 2
        },
        itemStyle: {
          color: '#f59e0b'
        },
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: 'rgba(245, 158, 11, 0.3)' },
            { offset: 1, color: 'rgba(245, 158, 11, 0.05)' }
          ])
        },
        markLine: {
          silent: true,
          data: [
            { yAxis: 1, name: '平衡线', lineStyle: { color: '#888', type: 'dashed' } }
          ]
        }
      }
    ]
  }
  
  chart.setOption(option, true)
}

function renderTlineChart(items, anchors, el) {
  const target = el || tlineChartRef.value
  if (!target || !items || items.length === 0) return

  const chart = echarts.getInstanceByDom(target) || echarts.init(target)

  const times = items.map(d => minuteToTime(d.minute))
  const prices = items.map(d => d.last_px)
  const balances = items.map(d => d.business_balance)

  // 按分钟分组板块异动
  const anchorMap = {}
  anchors.forEach(a => {
    const minute = parseMinuteFromTime(a.c_time)
    if (!anchorMap[minute]) anchorMap[minute] = []
    anchorMap[minute].push(a)
  })

  // 构建异动标记 scatter 数据（使用数值索引作为 x 值，匹配 category 轴）
  const scatterData = []
  Object.keys(anchorMap).forEach(minuteStr => {
    const minute = parseInt(minuteStr)
    const idx = items.findIndex(d => d.minute === minute)
    if (idx >= 0) {
      const group = anchorMap[minute]
      const hasUp = group.some(a => a.float === 'up')
      const hasDown = group.some(a => a.float === 'down')
      const color = hasUp && hasDown ? '#f59e0b' : (hasUp ? '#ef4444' : '#22c55e')
      scatterData.push({
        value: [idx, prices[idx]],
        itemStyle: {
          color: color,
          borderColor: '#fff',
          borderWidth: 1.5,
          shadowBlur: 4,
          shadowColor: color
        },
        sectors: group.map(g => ({
          name: g.symbol_name,
          direction: g.float,
          time: g.c_time
        }))
      })
    } else {
      console.warn('[AnalyzeMartket] anchor minute', minute, 'not found in tline')
    }
  })
  console.log('[AnalyzeMartket] scatterData:', scatterData.length, 'points')

  const textColor = darkTheme ? '#ccc' : '#333'
  const subTextColor = darkTheme ? '#999' : '#666'
  const lineColor = darkTheme ? '#444' : '#ccc'

  const option = {
    darkMode: darkTheme,
    title: {
      text: '指数分时 · 板块异动标记',
      left: 'center',
      textStyle: {color: textColor, fontSize: 14}
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {type: 'cross'},
      formatter: function (params) {
        let result = params[0].axisValue + '<br/>'
        params.forEach(param => {
          if (param.seriesName === '指数点位') {
            const val = Array.isArray(param.value) ? param.value[1] : param.value
            result += param.marker + ' ' + param.seriesName + ': ' + (val != null ? val.toFixed(2) : '--') + '<br/>'
          }
          if (param.seriesName === '成交额') {
            const val = Array.isArray(param.value) ? param.value[1] : param.value
            result += param.marker + ' ' + param.seriesName + ': ' + formatBalance(val) + '<br/>'
          }
        })
        // 查找该时间点的板块异动
        const scatterParam = params.find(p => p.seriesName === '板块异动')
        if (scatterParam && scatterParam.data && scatterParam.data.sectors) {
          result += '<b style="color:#f59e0b">板块异动:</b><br/>'
          scatterParam.data.sectors.forEach(s => {
            const color = s.direction === 'up' ? '#ef4444' : '#22c55e'
            const arrow = s.direction === 'up' ? '↑' : '↓'
            result += `<span style="color:${color}">${arrow} ${s.name}</span> <span style="color:#888">${s.time.split(' ')[1]}</span><br/>`
          })
        }
        return result
      }
    },
    legend: {
      data: ['指数点位', '板块异动'],
      top: 36,
      textStyle: {color: textColor}
    },
    grid: {left: '3%', right: '4%', bottom: '3%', top: 60, containLabel: true},
    xAxis: {
      type: 'category',
      data: times,
      boundaryGap: false,
      axisLabel: {color: subTextColor},
      axisLine: {lineStyle: {color: lineColor}}
    },
    yAxis: [
      {
        type: 'value', name: '点位', position: 'left', scale: true,
        axisLabel: {color: subTextColor},
        axisLine: {lineStyle: {color: lineColor}},
        splitLine: {lineStyle: {color: darkTheme ? '#333' : '#eee'}}
      },
      {
        type: 'value', name: '成交额', position: 'right',
        axisLabel: {
          color: subTextColor,
          formatter: function (val) {
            if (val >= 1e8) return (val / 1e8).toFixed(0) + '亿'
            if (val >= 1e4) return (val / 1e4).toFixed(0) + '万'
            return val
          }
        },
        axisLine: {lineStyle: {color: lineColor}},
        splitLine: {show: false}
      }
    ],
    series: [
      {
        name: '指数点位',
        type: 'line',
        data: prices,
        smooth: false,
        symbol: 'none',
        lineStyle: {color: '#3b82f6', width: 1.5},
        itemStyle: {color: '#3b82f6'},
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            {offset: 0, color: 'rgba(59, 130, 246, 0.2)'},
            {offset: 1, color: 'rgba(59, 130, 246, 0.01)'}
          ])
        }
      },
      {
        name: '成交额',
        type: 'bar',
        yAxisIndex: 1,
        data: balances,
        itemStyle: {
          color: darkTheme ? 'rgba(120,120,140,0.3)' : 'rgba(180,180,200,0.4)'
        },
        barWidth: '60%'
      },
      {
        name: '板块异动',
        type: 'scatter',
        data: scatterData,
        symbol: 'circle',
        symbolSize: 12,
        z: 10,
        label: {
          show: true,
          position: 'top',
          distance: 8,
          formatter: function (param) {
            if (param.data && param.data.sectors) {
              return param.data.sectors.map(s => s.name).join('/')
            }
            return ''
          },
          fontSize: 11,
          fontWeight: 'bold',
          color: textColor,
          backgroundColor: darkTheme ? 'rgba(50,50,55,0.9)' : 'rgba(255,255,255,0.9)',
          padding: [2, 5],
          borderRadius: 3,
          borderColor: darkTheme ? '#666' : '#ddd',
          borderWidth: 0.5
        },
        emphasis: {
          focus: 'series',
          itemStyle: {borderWidth: 2},
          label: {
            show: true,
            fontSize: 12
          }
        }
      }
    ]
  }

  chart.setOption(option)
}

async function handleDailyChart() {
  try {
    const data = await GetRecentDaysMarketStatistic(30)
    if (data && data.length > 0) {
      const dailyData = aggregateByDate(data)
      renderDailyUpDownChart(dailyData)
      renderDailyLimitChart(dailyData)
    }
  } catch (error) {
    console.error('获取历史市场统计数据失败:', error)
  }
}

function renderDailyUpDownChart(data) {
  if (!dailyUpDownChartRef.value || !data || data.length === 0) return

  const chart = getOrInitChart(dailyUpDownChartRef.value)
    if (!chart) return

  const dates = data.map(d => d.dataDate)
  const upCounts = data.map(d => d.upCount)
  const downCounts = data.map(d => d.downCount)
  const ratios = data.map(d => d.upRatio.toFixed(2))
  const upDownRatios = data.map(d => d.upDownRatio.toFixed(2))

  const option = {
    darkMode: darkTheme,
    title: {
      text: '近30日涨跌家数趋势',
      left: 'center',
      textStyle: {
        color: darkTheme ? '#ccc' : '#333',
        fontSize: 14
      }
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {
        type: 'cross'
      },
      formatter: function(params) {
        let result = params[0].axisValue + '<br/>'
        params.forEach(param => {
          result += param.marker + ' ' + param.seriesName + ': ' + param.value + '<br/>'
        })
        const idx = params[0].dataIndex
        if (idx < data.length) {
          const d = data[idx]
          result += `<span style="color:#666">红盘率: ${d.upRatio.toFixed(1)}%</span><br/>`
          result += `<span style="color:#666">情绪指标: ${d.upDownRatio.toFixed(2)} (${d.sentimentDesc || ''})</span>`
        }
        return result
      }
    },
    legend: {
      data: ['指数点位', '板块异动'],
      top: 36,
      textStyle: {color: textColor}
    },
    grid: {left: '3%', right: '4%', bottom: '3%', top: 60, containLabel: true},
    xAxis: {
      type: 'category',
      data: times,
      boundaryGap: false,
      axisLabel: {color: subTextColor},
      axisLine: {lineStyle: {color: lineColor}}
    },
    yAxis: [
      {
        type: 'value', name: '点位', position: 'left', scale: true,
        axisLabel: {color: subTextColor},
        axisLine: {lineStyle: {color: lineColor}},
        splitLine: {lineStyle: {color: darkTheme ? '#333' : '#eee'}}
      },
      {
        type: 'value', name: '成交额', position: 'right',
        axisLabel: {
          color: subTextColor,
          formatter: function (val) {
            if (val >= 1e8) return (val / 1e8).toFixed(0) + '亿'
            if (val >= 1e4) return (val / 1e4).toFixed(0) + '万'
            return val
          }
        },
        axisLine: {lineStyle: {color: lineColor}},
        splitLine: {show: false}
      }
    ],
    series: [
      {
        name: '指数点位',
        type: 'line',
        data: prices,
        smooth: false,
        symbol: 'none',
        lineStyle: {color: '#3b82f6', width: 1.5},
        itemStyle: {color: '#3b82f6'},
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            {offset: 0, color: 'rgba(59, 130, 246, 0.2)'},
            {offset: 1, color: 'rgba(59, 130, 246, 0.01)'}
          ])
        }
      },
      {
        name: '成交额',
        type: 'bar',
        yAxisIndex: 1,
        data: balances,
        itemStyle: {
          color: darkTheme ? 'rgba(120,120,140,0.3)' : 'rgba(180,180,200,0.4)'
        },
        barWidth: '60%'
      },
      {
        name: '板块异动',
        type: 'scatter',
        data: scatterData,
        symbol: 'circle',
        symbolSize: 12,
        z: 10,
        label: {
          show: true,
          position: 'top',
          distance: 8,
          formatter: function (param) {
            if (param.data && param.data.sectors) {
              return param.data.sectors.map(s => s.name).join('/')
            }
            return ''
          },
          fontSize: 11,
          fontWeight: 'bold',
          color: textColor,
          backgroundColor: darkTheme ? 'rgba(50,50,55,0.9)' : 'rgba(255,255,255,0.9)',
          padding: [2, 5],
          borderRadius: 3,
          borderColor: darkTheme ? '#666' : '#ddd',
          borderWidth: 0.5
        },
        emphasis: {
          focus: 'series',
          itemStyle: {borderWidth: 2},
          label: {
            show: true,
            fontSize: 12
          }
        }
      }
    ]
  }

  chart.setOption(option)
}

// 融资融券走势图
async function handleRzrqChart() {
  try {
    const res = await RzrqTrend('', '')
    if (res && res.items && res.items.length > 0) {
      rzrqCache = {
        items: res.items,
        rzyeUnit: res.rzyeUnit || '亿',
        rzjlrUnit: res.rzjlrUnit || '亿',
        updateTime: res.updateTime || ''
      }
      renderRzrqChart(res.items, res.rzyeUnit || '亿', res.rzjlrUnit || '亿', res.updateTime || '')
    }
  } catch (error) {
    console.error('获取融资融券走势数据失败:', error)
  }
}

function renderRzrqChart(items, rzyeUnit, rzjlrUnit, updateTime, el) {
  const target = el || rzrqChartRef.value
  if (!target || !items || items.length === 0) return
  const chart = echarts.getInstanceByDom(target) || echarts.init(target)
  const dates = items.map(i => i.date)
  const rzyeVals = items.map(i => parseFloat(i.rzye) || 0)
  const rzjlrVals = items.map(i => parseFloat(i.rzjlr) || 0)
  const textColor = darkTheme ? '#aaa' : '#666'
  const axisColor = darkTheme ? '#444' : '#ccc'
  const splitColor = darkTheme ? '#333' : '#eee'
  const option = {
    darkMode: darkTheme,
    title: {
      text: '融资融券走势' + (updateTime ? '（' + updateTime + '）' : ''),
      left: 'center',
      textStyle: {color: darkTheme ? '#ccc' : '#333', fontSize: 14}
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {type: 'cross'},
      formatter: function (params) {
        let html = '<b>' + params[0].axisValue + '</b><br/>'
        params.forEach(function (p) {
          const val = typeof p.value === 'object' ? p.value.value : p.value
          if (val == null) return
          const unit = p.seriesName === '融资余额' ? rzyeUnit : rzjlrUnit
          const sign = val > 0 ? '+' : ''
          html += p.marker + ' ' + p.seriesName + ': <b>' + sign + val.toFixed(2) + unit + '</b><br/>'
        })
        return html
      }
    },
    legend: {
      data: ['融资余额', '融资净买入'],
      top: 36,
      textStyle: {color: textColor, fontSize: 11}
    },
    grid: {left: '3%', right: '4%', bottom: '3%', top: 60, containLabel: true},
    xAxis: {
      type: 'category',
      data: dates,
      axisLine: {lineStyle: {color: axisColor}},
      splitLine: {show: false},
      axisLabel: {
        color: textColor,
        rotate: 30,
        fontSize: 10,
        interval: dates.length <= 30 ? 0 : Math.floor(dates.length / 8)
      }
    },
    yAxis: [
      {
        name: '融资余额(' + rzyeUnit + ')',
        type: 'value',
        position: 'left',
        nameTextStyle: {color: textColor, fontSize: 11},
        axisLine: {show: true, lineStyle: {color: axisColor}},
        splitLine: {lineStyle: {color: splitColor, type: 'dashed'}},
        axisLabel: {color: textColor, fontSize: 11}
      },
      {
        name: '融资净买入(' + rzjlrUnit + ')',
        type: 'value',
        position: 'right',
        nameTextStyle: {color: textColor, fontSize: 11},
        axisLine: {show: true, lineStyle: {color: axisColor}},
        splitLine: {show: false},
        axisLabel: {color: textColor, fontSize: 11}
      }
    ],
    series: [
      {
        name: '融资余额',
        type: 'line',
        yAxisIndex: 0,
        data: rzyeVals,
        smooth: true,
        showSymbol: false,
        lineStyle: {width: 2, color: '#5470c6'},
        itemStyle: {color: '#5470c6'},
        areaStyle: {color: 'rgba(84,112,198,0.1)'}
      },
      {
        name: '融资净买入',
        type: 'bar',
        yAxisIndex: 1,
        data: rzjlrVals.map(function (v) {
          return {value: v, itemStyle: {color: v >= 0 ? '#e88080' : '#00b42a'}}
        }),
        barWidth: '60%'
      }
    ],
    dataZoom: [
      {type: 'inside', xAxisIndex: [0], start: 0, end: 100}
    ]
  }
  chart.setOption(option)
}

function renderDailyLimitChart(data) {
  if (!dailyLimitChartRef.value || !data || data.length === 0) return

  const chart = getOrInitChart(dailyLimitChartRef.value)
    if (!chart) return

  const dates = data.map(d => d.dataDate)
  const limitUps = data.map(d => d.limitUp)
  const limitDowns = data.map(d => d.limitDown)
  const ratios = data.map(d => d.limitRatio.toFixed(2))

  const option = {
    darkMode: darkTheme,
    title: {
      text: '近30日涨跌停趋势',
      left: 'center',
      textStyle: {
        color: darkTheme ? '#ccc' : '#333',
        fontSize: 14
      }
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {
        type: 'cross'
      },
      formatter: function(params) {
        let result = params[0].axisValue + '<br/>'
        params.forEach(param => {
          result += param.marker + ' ' + param.seriesName + ': ' + param.value + '<br/>'
        })
        const idx = params[0].dataIndex
        if (idx < data.length) {
          const d = data[idx]
          result += `<span style="color:#666">涨跌停比: ${d.limitRatio.toFixed(2)}</span><br/>`
          result += `<span style="color:#666">涨停: ${d.limitUp} 跌停: ${d.limitDown}</span>`
        }
        return result
      }
    },
    legend: {
      data: ['涨停家数', '跌停家数', '涨跌停比'],
      top: 25,
      textStyle: {
        color: darkTheme ? '#ccc' : '#333'
      }
    },
    grid: {
      left: '3%',
      right: '4%',
      bottom: '3%',
      top: 60,
      containLabel: true
    },
    xAxis: {
      type: 'category',
      data: dates,
      axisLabel: {
        color: darkTheme ? '#999' : '#666',
        rotate: 45
      },
      axisLine: {
        lineStyle: {
          color: darkTheme ? '#444' : '#ccc'
        }
      }
    },
    yAxis: [
      {
        type: 'value',
        name: '家数',
        position: 'left',
        axisLabel: {
          color: darkTheme ? '#999' : '#666'
        },
        axisLine: {
          lineStyle: {
            color: darkTheme ? '#444' : '#ccc'
          }
        },
        splitLine: {
          lineStyle: {
            color: darkTheme ? '#333' : '#eee'
          }
        }
      },
      {
        type: 'value',
        name: '涨跌停比',
        position: 'right',
        axisLabel: {
          color: darkTheme ? '#999' : '#666'
        },
        axisLine: {
          lineStyle: {
            color: darkTheme ? '#444' : '#ccc'
          }
        },
        splitLine: {
          show: false
        }
      }
    ],
    series: [
      {
        name: '涨停家数',
        type: 'bar',
        data: limitUps,
        itemStyle: {
          color: '#ef4444'
        }
      },
      {
        name: '跌停家数',
        type: 'bar',
        data: limitDowns,
        itemStyle: {
          color: '#22c55e'
        }
      },
      {
        name: '涨跌停比',
        type: 'line',
        yAxisIndex: 1,
        data: ratios,
        smooth: true,
        lineStyle: {
          color: '#f59e0b',
          width: 2
        },
        itemStyle: {
          color: '#f59e0b'
        },
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: 'rgba(245, 158, 11, 0.3)' },
            { offset: 1, color: 'rgba(245, 158, 11, 0.05)' }
          ])
        },
        markLine: {
          silent: true,
          data: [
            { yAxis: 1, name: '平衡线', lineStyle: { color: '#888', type: 'dashed' } }
          ]
        }
      }
    ]
  }

  chart.setOption(option, true)
}

async function handleChangeStats() {
  try {
    const [dailyStats, typeStats] = await Promise.all([
      GetDailyChangeStats(30),
      GetChangeTypeDailyStats(30)
    ])
    if (dailyStats && dailyStats.length > 0) {
      renderChangeStatsChart(dailyStats)
    }
    if (typeStats && typeStats.length > 0) {
      renderChangeTypeChart(typeStats)
    }
  } catch (error) {
    console.error('获取异动统计数据失败:', error)
  }
}

function renderChangeStatsChart(data) {
  if (!changeStatsChartRef.value || !data || data.length === 0) return

  const chart = getOrInitChart(changeStatsChartRef.value)
    if (!chart) return

  const dates = data.map(d => d.changeDate)
  const totalCounts = data.map(d => d.totalCount)
  const upCounts = data.map(d => d.upCount)
  const downCounts = data.map(d => d.downCount)
  const limitUps = data.map(d => d.limitUp)
  const limitDowns = data.map(d => d.limitDown)

  const option = {
    darkMode: darkTheme,
    title: {
      text: '近30日异动统计趋势',
      left: 'center',
      textStyle: {
        color: darkTheme ? '#ccc' : '#333',
        fontSize: 14
      }
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {
        type: 'cross'
      },
      formatter: function(params) {
        let result = params[0].axisValue + '<br/>'
        params.forEach(param => {
          result += param.marker + ' ' + param.seriesName + ': ' + param.value + '<br/>'
        })
        const idx = params[0].dataIndex
        if (idx < data.length) {
          const d = data[idx]
          result += `<span style="color:#666">封涨停: ${d.limitUp} 封跌停: ${d.limitDown}</span>`
        }
        return result
      }
    },
    legend: {
      data: ['上涨异动', '下跌异动', '封涨停', '封跌停', '总异动数'],
      top: 25,
      textStyle: {
        color: darkTheme ? '#ccc' : '#333'
      }
    },
    grid: {
      left: '3%',
      right: '4%',
      bottom: '3%',
      top: 60,
      containLabel: true
    },
    xAxis: {
      type: 'category',
      data: dates,
      axisLabel: {
        color: darkTheme ? '#999' : '#666',
        rotate: 45
      },
      axisLine: {
        lineStyle: {
          color: darkTheme ? '#444' : '#ccc'
        }
      }
    },
    yAxis: [
      {
        type: 'value',
        name: '家数',
        position: 'left',
        axisLabel: {
          color: darkTheme ? '#999' : '#666'
        },
        axisLine: {
          lineStyle: {
            color: darkTheme ? '#444' : '#ccc'
          }
        },
        splitLine: {
          lineStyle: {
            color: darkTheme ? '#333' : '#eee'
          }
        }
      },
      {
        type: 'value',
        name: '总异动数',
        position: 'right',
        axisLabel: {
          color: darkTheme ? '#999' : '#666'
        },
        axisLine: {
          lineStyle: {
            color: darkTheme ? '#444' : '#ccc'
          }
        },
        splitLine: {
          show: false
        }
      }
    ],
    series: [
      {
        name: '上涨异动',
        type: 'bar',
        stack: 'direction',
        data: upCounts,
        itemStyle: {
          color: '#ef4444'
        }
      },
      {
        name: '下跌异动',
        type: 'bar',
        stack: 'direction',
        data: downCounts,
        itemStyle: {
          color: '#22c55e'
        }
      },
      {
        name: '封涨停',
        type: 'bar',
        data: limitUps,
        itemStyle: {
          color: '#f97316'
        }
      },
      {
        name: '封跌停',
        type: 'bar',
        data: limitDowns,
        itemStyle: {
          color: '#06b6d4'
        }
      },
      {
        name: '总异动数',
        type: 'line',
        yAxisIndex: 1,
        data: totalCounts,
        smooth: true,
        lineStyle: {
          color: '#8b5cf6',
          width: 2
        },
        itemStyle: {
          color: '#8b5cf6'
        },
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: 'rgba(139, 92, 246, 0.3)' },
            { offset: 1, color: 'rgba(139, 92, 246, 0.05)' }
          ])
        }
      }
    ]
  }

  chart.setOption(option, true)
  chart.off('click')
  chart.on('click', function(params) {
    if (params.componentType === 'series' && params.name) {
      openDimensionDetail('date', params.name)
    }
  })
}

function renderChangeTypeChart(data) {
  if (!changeTypeChartRef.value || !data || data.length === 0) return

  const chart = getOrInitChart(changeTypeChartRef.value)
    if (!chart) return

  const dateSet = [...new Set(data.map(d => d.changeDate))].sort()

  const upTypes = ['封涨停板', '打开涨停板', '火箭发射', '快速反弹', '大笔买入', '有大买盘', '竞价上涨', '高开5日线', '向上缺口', '60日新高', '60日大幅上涨']
  const downTypes = ['封跌停板', '打开跌停板', '高台跳水', '加速下跌', '大笔卖出', '有大卖盘', '竞价下跌', '低开5日线', '向下缺口', '60日新低', '60日大幅下跌']

  const typeColorMap = {
    '封涨停板': '#ef4444',
    '封跌停板': '#22c55e',
    '打开涨停板': '#f97316',
    '打开跌停板': '#06b6d4',
    '火箭发射': '#dc2626',
    '快速反弹': '#f59e0b',
    '高台跳水': '#10b981',
    '加速下跌': '#14b8a6',
    '大笔买入': '#e11d48',
    '大笔卖出': '#059669',
    '有大买盘': '#db2777',
    '有大卖盘': '#0d9488',
    '竞价上涨': '#f43f5e',
    '竞价下跌': '#0891b2',
    '高开5日线': '#fb923c',
    '低开5日线': '#2dd4bf',
    '向上缺口': '#f87171',
    '向下缺口': '#34d399',
    '60日新高': '#c026d3',
    '60日新低': '#0ea5e9',
    '60日大幅上涨': '#a855f7',
    '60日大幅下跌': '#38bdf8',
  }

  const upSeries = upTypes.filter(typeName => data.some(d => d.typeName === typeName)).map(typeName => {
    const typeData = dateSet.map(date => {
      const found = data.find(d => d.changeDate === date && d.typeName === typeName)
      return found ? found.count : 0
    })
    return {
      name: typeName,
      type: 'bar',
      stack: 'up',
      emphasis: { focus: 'series' },
      data: typeData,
      itemStyle: { color: typeColorMap[typeName] || '#ef4444' }
    }
  })

  const downSeries = downTypes.filter(typeName => data.some(d => d.typeName === typeName)).map(typeName => {
    const typeData = dateSet.map(date => {
      const found = data.find(d => d.changeDate === date && d.typeName === typeName)
      return found ? found.count : 0
    })
    return {
      name: typeName,
      type: 'bar',
      stack: 'down',
      emphasis: { focus: 'series' },
      data: typeData,
      itemStyle: { color: typeColorMap[typeName] || '#22c55e' }
    }
  })

  const series = [...upSeries, ...downSeries]

  const option = {
    darkMode: darkTheme,
    title: {
      text: '近30日异动类型分布(利好↑/利空↓)',
      left: 'center',
      textStyle: {
        color: darkTheme ? '#ccc' : '#333',
        fontSize: 14
      }
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {
        type: 'shadow'
      }
    },
    legend: {
      type: 'scroll',
      top: 25,
      textStyle: {
        color: darkTheme ? '#ccc' : '#333',
        fontSize: 11
      },
      pageIconColor: darkTheme ? '#aaa' : '#333',
      pageTextStyle: {
        color: darkTheme ? '#aaa' : '#333'
      }
    },
    grid: {
      left: '3%',
      right: '4%',
      bottom: '3%',
      top: 60,
      containLabel: true
    },
    xAxis: {
      type: 'category',
      data: dateSet,
      axisLabel: {
        color: darkTheme ? '#999' : '#666',
        rotate: 45
      },
      axisLine: {
        lineStyle: {
          color: darkTheme ? '#444' : '#ccc'
        }
      }
    },
    yAxis: {
      type: 'value',
      name: '次数',
      axisLabel: {
        color: darkTheme ? '#999' : '#666'
      },
      axisLine: {
        lineStyle: {
          color: darkTheme ? '#444' : '#ccc'
        }
      },
      splitLine: {
        lineStyle: {
          color: darkTheme ? '#333' : '#eee'
        }
      }
    },
    series: series
  }

  chart.setOption(option, true)
  chart.off('click')
  chart.on('click', function(params) {
    if (params.componentType === 'series' && params.seriesName) {
      openDimensionDetail('type', params.seriesName)
    }
  })
}

let currentDimension = ''
let currentDimensionName = ''

function openDimensionDetail(dimension, name) {
  currentDimension = dimension
  currentDimensionName = name
  const labels = { stock: '股票', industry: '行业', concept: '概念', type: '异动类型' }
  dimensionModalTitle.value = `${name} - 近30日${labels[dimension] || ''}异动趋势`
  showDimensionModal.value = true
}

async function handleDimensionDetail() {
  if (!currentDimension || !currentDimensionName) return
  try {
    if (currentDimension === 'date') {
      const data = await GetTypeStatsByDate(currentDimensionName)
      if (data && data.length > 0) {
        renderDateTypeChart(data)
      }
    } else {
      const data = await GetDailyDimensionStats(currentDimension, currentDimensionName, 30)
      if (data && data.length > 0) {
        renderDimensionDetailChart(data)
      }
    }
  } catch (error) {
    console.error('获取维度详情数据失败:', error)
  }
}

function renderDimensionDetailChart(data) {
  if (!dimensionDetailChartRef.value) return

  const chart = getOrInitChart(dimensionDetailChartRef.value)
    if (!chart) return

  const dates = data.map(d => d.changeDate)
  const upCounts = data.map(d => d.upCount)
  const downCounts = data.map(d => d.downCount)
  const totalCounts = data.map(d => d.totalCount)

  const option = {
    darkMode: darkTheme,
    title: {
      text: dimensionModalTitle.value,
      left: 'center',
      textStyle: {
        color: darkTheme ? '#ccc' : '#333',
        fontSize: 14
      }
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'cross' },
      formatter: function(params) {
        let result = params[0].axisValue + '<br/>'
        params.forEach(param => {
          result += param.marker + ' ' + param.seriesName + ': ' + param.value + '<br/>'
        })
        return result
      }
    },
    legend: {
      data: ['利好异动', '利空异动', '总异动数'],
      top: 25,
      textStyle: { color: darkTheme ? '#ccc' : '#333' }
    },
    grid: {
      left: '3%',
      right: '4%',
      bottom: '3%',
      top: 60,
      containLabel: true
    },
    xAxis: {
      type: 'category',
      data: dates,
      axisLabel: {
        color: darkTheme ? '#999' : '#666',
        rotate: 45
      },
      axisLine: { lineStyle: { color: darkTheme ? '#444' : '#ccc' } }
    },
    yAxis: [
      {
        type: 'value',
        name: '次数',
        position: 'left',
        axisLabel: { color: darkTheme ? '#999' : '#666' },
        axisLine: { lineStyle: { color: darkTheme ? '#444' : '#ccc' } },
        splitLine: { lineStyle: { color: darkTheme ? '#333' : '#eee' } }
      },
      {
        type: 'value',
        name: '总异动数',
        position: 'right',
        axisLabel: { color: darkTheme ? '#999' : '#666' },
        axisLine: { lineStyle: { color: darkTheme ? '#444' : '#ccc' } },
        splitLine: { show: false }
      }
    ],
    series: [
      {
        name: '利好异动',
        type: 'bar',
        stack: 'direction',
        data: upCounts,
        itemStyle: { color: '#ef4444' }
      },
      {
        name: '利空异动',
        type: 'bar',
        stack: 'direction',
        data: downCounts,
        itemStyle: { color: '#22c55e' }
      },
      {
        name: '总异动数',
        type: 'line',
        yAxisIndex: 1,
        data: totalCounts,
        smooth: true,
        lineStyle: { color: '#8b5cf6', width: 2 },
        itemStyle: { color: '#8b5cf6' },
        areaStyle: {
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: 'rgba(139, 92, 246, 0.3)' },
            { offset: 1, color: 'rgba(139, 92, 246, 0.05)' }
          ])
        }
      }
    ]
  }

  chart.setOption(option, true)
}

function renderDateTypeChart(data) {
  if (!dimensionDetailChartRef.value) return

  const chart = getOrInitChart(dimensionDetailChartRef.value)
    if (!chart) return

  const typeNames = data.map(d => d.typeName).reverse()
  const upValues = data.map(d => d.upCount).reverse()
  const downValues = data.map(d => d.downCount).reverse()

  const option = {
    darkMode: darkTheme,
    title: {
      text: dimensionModalTitle.value,
      left: 'center',
      textStyle: {
        color: darkTheme ? '#ccc' : '#333',
        fontSize: 14
      }
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'shadow' },
      formatter: function(params) {
        let result = params[0].axisValue + '<br/>'
        let total = 0
        params.forEach(param => {
          result += param.marker + ' ' + param.seriesName + ': ' + param.value + '<br/>'
          total += param.value
        })
        result += '<b>合计: ' + total + '</b>'
        return result
      }
    },
    legend: {
      data: ['利好异动', '利空异动'],
      top: 25,
      textStyle: { color: darkTheme ? '#ccc' : '#333' }
    },
    grid: {
      left: '3%',
      right: '8%',
      bottom: '3%',
      top: 55,
      containLabel: true
    },
    xAxis: {
      type: 'value',
      name: '次数',
      axisLabel: { color: darkTheme ? '#999' : '#666' },
      axisLine: { lineStyle: { color: darkTheme ? '#444' : '#ccc' } },
      splitLine: { lineStyle: { color: darkTheme ? '#333' : '#eee' } }
    },
    yAxis: {
      type: 'category',
      data: typeNames,
      axisLabel: {
        color: darkTheme ? '#999' : '#666',
        fontSize: 11,
        width: 100,
        overflow: 'truncate'
      },
      axisLine: { lineStyle: { color: darkTheme ? '#444' : '#ccc' } }
    },
    series: [
      {
        name: '利好异动',
        type: 'bar',
        stack: 'total',
        data: upValues,
        itemStyle: { color: '#ef4444' }
      },
      {
        name: '利空异动',
        type: 'bar',
        stack: 'total',
        data: downValues,
        itemStyle: { color: '#22c55e', borderRadius: [0, 4, 4, 0] },
        label: {
          show: true,
          position: 'right',
          color: darkTheme ? '#ccc' : '#333',
          fontSize: 10,
          formatter: function(params) {
            const total = upValues[params.dataIndex] + downValues[params.dataIndex]
            return total > 0 ? total : ''
          }
        }
      }
    ]
  }

  chart.setOption(option, true)
}

async function handleChangeRank() {
  try {
    const days = changeRankDays.value
    const result = await GetChangeRank(days, 20)
    if (result) {
      const hasData = (result.topStocks && result.topStocks.length > 0) ||
        (result.topIndustries && result.topIndustries.length > 0) ||
        (result.topConcepts && result.topConcepts.length > 0)
      if (days === 1 && !hasData) {
        const isTrading = await IsTradingTime()
        if (!isTrading) {
          changeRankDays.value = 3
          return
        }
      }
      const periodLabel = days === 1 ? '当日' : `近${days}日`
      if (result.topStocks && result.topStocks.length > 0) {
        renderRankChart(changeRankStockRef, `${periodLabel}异动次数最多的股票`, result.topStocks, 'stock')
      }
      if (result.topIndustries && result.topIndustries.length > 0) {
        renderRankChart(changeRankIndustryRef, `${periodLabel}异动次数最多的行业`, result.topIndustries, 'industry')
      }
      if (result.topConcepts && result.topConcepts.length > 0) {
        renderRankChart(changeRankConceptRef, `${periodLabel}异动次数最多的概念`, result.topConcepts, 'concept')
      }
    }
  } catch (error) {
    console.error('获取异动排行数据失败:', error)
  }
}

function renderRankChart(chartRef, title, items, dimension) {
  if (!chartRef.value || !items || items.length === 0) return

  const chart = getOrInitChart(chartRef.value)
    if (!chart) return

  const names = items.map(d => d.name).reverse()
  const upValues = items.map(d => d.upCount).reverse()
  const downValues = items.map(d => d.downCount).reverse()

  const option = {
    darkMode: darkTheme,
    title: {
      text: title,
      left: 'center',
      textStyle: {
        color: darkTheme ? '#ccc' : '#333',
        fontSize: 14
      }
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {
        type: 'shadow'
      },
      formatter: function(params) {
        let result = params[0].axisValue + '<br/>'
        let total = 0
        params.forEach(param => {
          result += param.marker + ' ' + param.seriesName + ': ' + param.value + '<br/>'
          total += param.value
        })
        result += '<b>合计: ' + total + '</b><br/><span style="color:#888">点击查看按天趋势</span>'
        return result
      }
    },
    legend: {
      data: ['利好异动', '利空异动'],
      top: 25,
      textStyle: {
        color: darkTheme ? '#ccc' : '#333'
      }
    },
    grid: {
      left: '3%',
      right: '8%',
      bottom: '3%',
      top: 55,
      containLabel: true
    },
    xAxis: {
      type: 'value',
      name: '异动次数',
      axisLabel: {
        color: darkTheme ? '#999' : '#666'
      },
      axisLine: {
        lineStyle: {
          color: darkTheme ? '#444' : '#ccc'
        }
      },
      splitLine: {
        lineStyle: {
          color: darkTheme ? '#333' : '#eee'
        }
      }
    },
    yAxis: {
      type: 'category',
      data: names,
      axisLabel: {
        color: darkTheme ? '#999' : '#666',
        fontSize: 11,
        width: 80,
        overflow: 'truncate'
      },
      axisLine: {
        lineStyle: {
          color: darkTheme ? '#444' : '#ccc'
        }
      }
    },
    series: [
      {
        name: '利好异动',
        type: 'bar',
        stack: 'total',
        data: upValues,
        itemStyle: {
          color: '#ef4444',
          borderRadius: [0, 0, 0, 0]
        },
        label: {
          show: true,
          position: 'insideRight',
          color: '#fff',
          fontSize: 10,
          formatter: function(params) {
            return params.value > 0 ? params.value : ''
          }
        }
      },
      {
        name: '利空异动',
        type: 'bar',
        stack: 'total',
        data: downValues,
        itemStyle: {
          color: '#22c55e',
          borderRadius: [0, 4, 4, 0]
        },
        label: {
          show: true,
          position: 'right',
          color: darkTheme ? '#ccc' : '#333',
          fontSize: 10,
          formatter: function(params) {
            const total = upValues[params.dataIndex] + downValues[params.dataIndex]
            return total > 0 ? total : ''
          }
        }
      }
    ]
  }

  chart.setOption(option, true)
  chart.off('click')
  chart.on('click', function(params) {
    if (params.componentType === 'series') {
      const clickedName = names[params.dataIndex]
      if (clickedName) {
        openDimensionDetail(dimension, clickedName)
      }
    }
  })
}

async function handleBullBearRank() {
  try {
    const days = bullBearDays.value
    const result = await GetChangeRank(days, 20)
    if (result) {
      const hasData = (result.topStocks && result.topStocks.length > 0) ||
        (result.topIndustries && result.topIndustries.length > 0) ||
        (result.topConcepts && result.topConcepts.length > 0)
      if (days === 1 && !hasData) {
        const isTrading = await IsTradingTime()
        if (!isTrading) {
          bullBearDays.value = 3
          return
        }
      }
      if (result.topStocks && result.topStocks.length > 0) {
        const upStocks = [...result.topStocks].sort((a, b) => b.upCount - a.upCount).slice(0, 15)
        const downStocks = [...result.topStocks].sort((a, b) => b.downCount - a.downCount).slice(0, 15)
        renderBullBearChart(bullBearStockUpRef, '利好异动最多的股票', upStocks, 'up', 'stock')
        renderBullBearChart(bullBearStockDownRef, '利空异动最多的股票', downStocks, 'down', 'stock')
      }
      if (result.topIndustries && result.topIndustries.length > 0) {
        const upIndustries = [...result.topIndustries].sort((a, b) => b.upCount - a.upCount).slice(0, 15)
        const downIndustries = [...result.topIndustries].sort((a, b) => b.downCount - a.downCount).slice(0, 15)
        renderBullBearChart(bullBearIndustryUpRef, '利好异动最多的行业', upIndustries, 'up', 'industry')
        renderBullBearChart(bullBearIndustryDownRef, '利空异动最多的行业', downIndustries, 'down', 'industry')
      }
      if (result.topConcepts && result.topConcepts.length > 0) {
        const upConcepts = [...result.topConcepts].sort((a, b) => b.upCount - a.upCount).slice(0, 15)
        const downConcepts = [...result.topConcepts].sort((a, b) => b.downCount - a.downCount).slice(0, 15)
        renderBullBearChart(bullBearConceptUpRef, '利好异动最多的概念', upConcepts, 'up', 'concept')
        renderBullBearChart(bullBearConceptDownRef, '利空异动最多的概念', downConcepts, 'down', 'concept')
      }
    }
  } catch (error) {
    console.error('获取利好利空排行数据失败:', error)
  }
}

function renderBullBearChart(chartRefVal, title, items, direction, dimension) {
  if (!chartRefVal.value || !items || items.length === 0) return

  const chart = getOrInitChart(chartRefVal.value)
    if (!chart) return

  const names = items.map(d => d.name).reverse()
  const mainValues = direction === 'up'
    ? items.map(d => d.upCount).reverse()
    : items.map(d => d.downCount).reverse()
  const subValues = direction === 'up'
    ? items.map(d => d.downCount).reverse()
    : items.map(d => d.upCount).reverse()

  const mainColor = direction === 'up' ? '#ef4444' : '#22c55e'
  const subColor = direction === 'up' ? '#22c55e' : '#ef4444'
  const mainLabel = direction === 'up' ? '利好次数' : '利空次数'
  const subLabel = direction === 'up' ? '利空次数' : '利好次数'

  const option = {
    darkMode: darkTheme,
    title: {
      text: title,
      left: 'center',
      textStyle: {
        color: darkTheme ? '#ccc' : '#333',
        fontSize: 14
      }
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: {
        type: 'shadow'
      },
      formatter: function(params) {
        let result = params[0].axisValue + '<br/>'
        params.forEach(param => {
          result += param.marker + ' ' + param.seriesName + ': ' + param.value + '<br/>'
        })
        const idx = params[0].dataIndex
        const d = items[items.length - 1 - idx]
        if (d) {
          result += `<b>利好: ${d.upCount} 利空: ${d.downCount} 合计: ${d.count}</b><br/>`
          result += '<span style="color:#888">点击查看按天趋势</span>'
        }
        return result
      }
    },
    legend: {
      data: [mainLabel, subLabel],
      top: 25,
      textStyle: {
        color: darkTheme ? '#ccc' : '#333'
      }
    },
    grid: {
      left: '3%',
      right: '8%',
      bottom: '3%',
      top: 55,
      containLabel: true
    },
    xAxis: {
      type: 'value',
      name: '次数',
      axisLabel: {
        color: darkTheme ? '#999' : '#666'
      },
      axisLine: {
        lineStyle: {
          color: darkTheme ? '#444' : '#ccc'
        }
      },
      splitLine: {
        lineStyle: {
          color: darkTheme ? '#333' : '#eee'
        }
      }
    },
    yAxis: {
      type: 'category',
      data: names,
      axisLabel: {
        color: darkTheme ? '#999' : '#666',
        fontSize: 11,
        width: 80,
        overflow: 'truncate'
      },
      axisLine: {
        lineStyle: {
          color: darkTheme ? '#444' : '#ccc'
        }
      }
    },
    series: [
      {
        name: mainLabel,
        type: 'bar',
        data: mainValues,
        itemStyle: {
          color: mainColor,
          borderRadius: direction === 'up' ? [0, 4, 4, 0] : [0, 4, 4, 0]
        },
        label: {
          show: true,
          position: 'right',
          color: darkTheme ? '#ccc' : '#333',
          fontSize: 10,
          formatter: function(params) {
            return params.value > 0 ? params.value : ''
          }
        }
      },
      {
        name: subLabel,
        type: 'bar',
        data: subValues,
        itemStyle: {
          color: subColor,
          opacity: 0.4
        }
      }
    ]
  }

  chart.setOption(option, true)
  chart.off('click')
  chart.on('click', function(params) {
    if (params.componentType === 'series') {
      const clickedName = names[params.dataIndex]
      if (clickedName) {
        openDimensionDetail(dimension, clickedName)
      }
    }
  })
}

function handleTreemap() {
  // 未展开「查看热词」时不渲染：否则 10s 定时器会反复触发无限重试链（每 500ms 一次），
  // 既刷屏 warn 又高频请求热词接口；展开渲染由 showTreemap 的 watch 负责。
  if (!showTreemap.value) return
  if (!treemapRef.value) {
    // 容器尚未挂载（折叠块收起时内容不渲染），交由 showTreemap 的 watch 在展开后触发
    return
  }
  const formatUtil = echarts.format;
  AnalyzeSentimentWithFreqWeight("").then((res) => {
    treemapchart = getOrInitChart(treemapRef.value);
    if (!treemapchart) return;
    let data = res['frequencies'].map(item => ({
      name: item.Word,
      frequency: item.Frequency,
      weight: item.Weight,
      value: item.Score,
    }));

    let data2 = res['frequencies'].map(item => ({
      name: item.Word,
       value: item.Frequency,
      frequency: item.Frequency,
      weight: item.Weight,
    }));

    let data3 = res['frequencies'].map(item => ({
      name: item.Word,
       value: item.Weight,
      frequency: item.Frequency,
      weight: item.Weight,
    }));

    let option = {
      darkMode: darkTheme,
      title: {
        text:name,
        left: 'center',
        textStyle: {
          color: darkTheme?'#ccc':'#456'
        }
      },
      legend: {
        show: false
      },
      toolbox: {
        left: '20px',
        tooltip:{
          textStyle: {
            color: darkTheme?'#ccc':'#456'
          }
        },
        feature: {
          saveAsImage: {title: '保存图片'},
          restore: {
            title: '默认',
          },
          myTool2: {
            show: true,
            title: '按权重',
            icon:"path://M393.8816 148.1216a29.3376 29.3376 0 0 1-15.2576 38.0928c-43.776 17.152-81.92 43.8272-114.2784 76.2368A345.7536 345.7536 0 0 0 159.5392 512 352.8704 352.8704 0 0 0 512 864.4608a351.744 351.744 0 0 0 249.5488-102.912 353.536 353.536 0 0 0 76.2368-114.2784c5.6832-15.2576 22.8352-20.992 38.0928-15.2576 15.2576 5.7344 20.992 22.8864 15.2576 38.0928a421.2224 421.2224 0 0 1-89.6 133.376A412.6208 412.6208 0 0 1 512 921.6c-226.7136 0-409.6-182.8864-409.6-409.6 0-108.544 41.9328-211.456 120.0128-289.5872A421.2224 421.2224 0 0 1 355.84 132.864a29.3376 29.3376 0 0 1 38.0928 15.2576zM512 102.4c226.7136 0 409.6 182.8864 409.6 409.6 0 15.2576-13.312 28.5696-28.5696 28.5696H512A29.2864 29.2864 0 0 1 483.4304 512V130.9696c0-15.2576 13.312-28.5696 28.5696-28.5696z m28.5696 59.0336v321.9968h321.9968a350.976 350.976 0 0 0-321.9968-321.9968z",
            onclick: function (){
              treemapchart.setOption( {series:{
                  data: data3
                }})
            }
          },
          myTool1: {
            show: true,
            title: '按频次',
            icon:"path://M895.466667 476.8l-87.424-87.424v-123.626667a49.770667 49.770667 0 0 0-49.770667-49.770666h-123.626667L547.2 128.533333a49.792 49.792 0 0 0-70.4 0l-87.424 87.424h-123.626667a49.770667 49.770667 0 0 0-49.770666 49.770667v123.626667L128.533333 476.8a49.792 49.792 0 0 0 0 70.4l87.424 87.424v123.626667a49.770667 49.770667 0 0 0 49.770667 49.770666h123.626667l87.424 87.424a49.792 49.792 0 0 0 70.4 0l87.424-87.424h123.626666a49.770667 49.770667 0 0 0 49.770667-49.770666v-123.626667l87.424-87.424a49.749333 49.749333 0 0 0 0.042667-70.4z m-137.216 137.194667v144.256h-144.256L512 860.266667l-101.994667-101.994667h-144.256v-144.256L163.733333 512l101.994667-101.994667v-144.256h144.256L512 163.733333l101.994667 101.994667h144.256v144.256L860.266667 512l-102.016 101.994667z M414.378667 514.730667l28.672 10.922666c-18.090667 47.445333-38.229333 92.16-60.757334 133.802667l-30.037333-13.653333a1042.133333 1042.133333 0 0 0 62.122667-131.072zM381.952 367.616L355.669333 384c25.258667 26.282667 45.056 50.176 60.074667 72.021333l25.6-17.749333c-13.994667-20.48-33.792-44.032-59.392-70.656zM537.258667 455.338667c-0.682667 43.690667-6.144 79.189333-16.725334 106.837333-14.336 32.768-44.373333 60.416-89.429333 82.944l21.162667 25.941333c52.224-26.624 85.333333-60.074667 99.328-100.693333 1.706667-5.12 3.413333-10.24 4.778666-15.36 21.504 45.738667 52.906667 83.968 93.866667 115.370667l21.504-24.917334c-51.2-34.474667-86.357333-81.237333-105.813333-140.288 1.706667-15.701333 2.730667-32.085333 2.730666-49.834666h-31.402666z M508.586667 434.858667h115.712c-6.826667 25.258667-15.018667 47.786667-24.917334 66.901333l31.744 8.874667a627.008 627.008 0 0 0 27.989334-85.674667v-21.162667H517.12c3.413333-14.336 6.144-29.354667 8.874667-45.738666l-32.426667-5.12c-7.850667 59.392-25.6 105.813333-52.906667 139.264l26.965334 19.114666c16.725333-19.114667 30.378667-44.373333 40.96-76.458666z",
            onclick: function (){
              treemapchart.setOption( {series:{
                  data: data2
                }})
            }
          }
        }
      },
      tooltip: {
        formatter: function (info) {
          var value = info.value.toFixed(2);
          var frequency = info.data.frequency;
          var weight = info.data.weight;
          return [
            '<div class="tooltip-title">' + info.name+ '</div>',
            '热度: ' + formatUtil.addCommas(value) + '',
            '<div class="tooltip-title">频次: ' +  formatUtil.addCommas(frequency)+ '</div>',
            '<div class="tooltip-title">权重: ' +  formatUtil.addCommas(weight)+ '</div>',
          ].join('');
        }
      },
      series: [
        {
          type: 'treemap',
          breadcrumb:{show: false},
          left: '0',
          top: '40',
          right: '0',
          bottom: '0',
          tooltip: {
            show: true
          },
          data: data
        }
      ]
    };
    treemapchart.setOption(option, true);
  })
}
</script>

<template>
  <!-- [增量叠加] 上游新版「市场概览」区块（跑马灯 / 市场情绪 / 指数分时·涨跌停·融资融券 / 韩国市场），原样叠加不改。
       Web 自研的异动分析套件（「主要股指」折叠块）经 #after-marquee 插槽插入到跑马灯之下：
       即向左流动的全球股指跑马灯在上、「主要股指」在下；图表内容、折叠开关与后端接口均保持原样。 -->
  <MarketOverview :dark-theme="darkTheme" :chart-height="chartHeight">
    <template #after-marquee>
  <n-collapse :trigger-areas="triggerAreas" v-model:expanded-names="collapseExpanded" display-directive="if">
    <n-collapse-item  name="1" >
      <template #header>
          <n-flex :wrap="true">
              <n-tag size="small" :bordered="false" v-for="(item, index) in mainIndex" :type="item.zdf>0?'error':'success'">
                <n-flex>
                  <n-image :width="20" :src="item.img" />
                  <n-text style="font-size: 14px" :type="item.zdf>0?'error':'success'">{{item.name}}&nbsp;{{item.zxj}}</n-text>
                  <n-number-animation :precision="2" :from="0" :to="item.zdf" style="font-size: 14px"/>
                  <n-text style="margin-left: -12px;font-size: 14px" :type="item.zdf>0?'error':'success'">%</n-text>
                </n-flex>
              </n-tag>
          </n-flex>
      </template>
      <template #header-extra>
        主要股指
      </template>
      <n-flex justify="end" style="margin-bottom: 4px">
        <n-button-group size="tiny">
          <n-button :type="changeRankDays===1?'primary':'default'" @click="changeRankDays=1">当日</n-button>
          <n-button :type="changeRankDays===3?'primary':'default'" @click="changeRankDays=3">近3日</n-button>
          <n-button :type="changeRankDays===5?'primary':'default'" @click="changeRankDays=5">近5日</n-button>
          <n-button :type="changeRankDays===10?'primary':'default'" @click="changeRankDays=10">近10日</n-button>
        </n-button-group>
      </n-flex>
      <n-grid :cols="24" :y-gap="0">
        <n-gi span="8">
          <div ref="chartRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
        </n-gi>
        <n-gi span="8">
          <div ref="limitChartRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
        </n-gi>
        <n-gi span="8">
          <div ref="changeRankConceptRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
        </n-gi>
      </n-grid>
      <n-flex justify="center" style="margin: 8px 0" :wrap="false">
        <n-button text @click="showTreemap = !showTreemap" :type="showTreemap?'primary':''">
          {{ showTreemap ? '隐藏热词' : '查看热词' }}
        </n-button>
        <n-divider vertical />
        <n-button text @click="showDailyChart = !showDailyChart" :type="showDailyChart?'primary':''">
          {{ showDailyChart ? '隐藏按天分析' : '按天涨跌/涨跌停分析' }}
        </n-button>
        <n-divider vertical />
        <n-button text @click="showChangeStats = !showChangeStats" :type="showChangeStats?'primary':''">
          {{ showChangeStats ? '隐藏异动分析' : '历史异动分析' }}
        </n-button>
        <n-divider vertical />
        <n-button text @click="showChangeRank = !showChangeRank" :type="showChangeRank?'primary':''">
          {{ showChangeRank ? '隐藏异动排行' : '异动排行' }}
        </n-button>
        <n-divider vertical />
        <n-button text @click="showBullBearRank = !showBullBearRank" :type="showBullBearRank?'primary':''">
          {{ showBullBearRank ? '隐藏利好/利空排行' : '利好/利空排行' }}
        </n-button>
      </n-flex>
      <n-collapse-transition :show="showTreemap">
        <div ref="treemapRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
      </n-collapse-transition>
      <n-collapse-transition :show="showDailyChart">
        <n-grid :cols="24" :y-gap="0">
          <n-gi span="12">
            <div ref="dailyUpDownChartRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
          <n-gi span="12">
            <div ref="dailyLimitChartRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
        </n-grid>
      </n-collapse-transition>
      <n-collapse-transition :show="showChangeStats">
        <n-grid :cols="24" :y-gap="0">
          <n-gi span="12">
            <div ref="changeStatsChartRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
          <n-gi span="12">
            <div ref="changeTypeChartRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
        </n-grid>
      </n-collapse-transition>
      <n-collapse-transition :show="showChangeRank">
        <n-grid :cols="24" :y-gap="0">
          <n-gi span="12">
            <div ref="changeRankStockRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
          <n-gi span="12">
            <div ref="changeRankIndustryRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
        </n-grid>
      </n-collapse-transition>
      <n-collapse-transition :show="showBullBearRank">
        <n-flex justify="end" style="margin-bottom: 4px">
          <n-button-group size="tiny">
            <n-button :type="bullBearDays===1?'primary':'default'" @click="bullBearDays=1">当日</n-button>
            <n-button :type="bullBearDays===3?'primary':'default'" @click="bullBearDays=3">近3日</n-button>
            <n-button :type="bullBearDays===5?'primary':'default'" @click="bullBearDays=5">近5日</n-button>
            <n-button :type="bullBearDays===10?'primary':'default'" @click="bullBearDays=10">近10日</n-button>
            <n-button :type="bullBearDays===30?'primary':'default'" @click="bullBearDays=30">近30日</n-button>
          </n-button-group>
        </n-flex>
        <n-grid :cols="24" :y-gap="0">
          <n-gi span="8">
            <div ref="bullBearStockUpRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
          <n-gi span="8">
            <div ref="bullBearIndustryUpRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
          <n-gi span="8">
            <div ref="bullBearConceptUpRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
        </n-grid>
        <n-grid :cols="24" :y-gap="0">
          <n-gi span="8">
            <div ref="bullBearStockDownRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
          <n-gi span="8">
            <div ref="bullBearIndustryDownRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
          <n-gi span="8">
            <div ref="bullBearConceptDownRef" style="width: 100%;height: auto;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}" ></div>
          </n-gi>
        </n-grid>
      </n-collapse-transition>
    </n-collapse-item>
  </n-collapse>
    </template>
  </MarketOverview>

    <!-- 指数分时图 + 涨跌停图 + 融资融券走势 三图一行（右上角可全屏查看） -->
    <div style="display:flex;gap:8px;align-items:stretch;--wails-draggable:no-drag">
      <div style="flex:1;min-width:0;position:relative;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}">
        <div ref="tlineChartRef" style="width:100%;height:100%;--wails-draggable:no-drag"></div>
        <n-button class="chart-expand-btn" size="tiny" quaternary title="全屏查看"
                  @click="openFullscreen('tline')">
          <template #icon>
            <n-icon :component="ExpandOutline"/>
          </template>
        </n-button>
      </div>
      <div style="flex:1;min-width:0;position:relative;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}">
        <div ref="limitChartRef" style="width:100%;height:100%;--wails-draggable:no-drag"></div>
        <n-button class="chart-expand-btn" size="tiny" quaternary title="全屏查看"
                  @click="openFullscreen('limit')">
          <template #icon>
            <n-icon :component="ExpandOutline"/>
          </template>
        </n-button>
      </div>
      <div style="flex:1;min-width:0;position:relative;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}">
        <div ref="rzrqChartRef" style="width:100%;height:100%;--wails-draggable:no-drag"></div>
        <n-button class="chart-expand-btn" size="tiny" quaternary title="全屏查看"
                  @click="openFullscreen('rzrq')">
          <template #icon>
            <n-icon :component="ExpandOutline"/>
          </template>
        </n-button>
      </div>
    </div>

    <!-- 图表全屏查看弹窗：铺满窗口，Esc 或点击遮罩关闭 -->
    <n-modal v-model:show="showFullscreen" :mask-closable="true" :close-on-esc="true" :z-index="9999"
             :auto-focus="false">
      <div :style="{
             width:'96vw',
             height:'92vh',
             boxSizing:'border-box',
             padding:'12px',
             position:'relative',
             borderRadius:'12px',
             background: darkTheme ? '#1e1e1e' : '#fff',
             boxShadow:'0 8px 32px rgba(0,0,0,0.3)'
           }">
        <div ref="fullscreenChartRef" style="width:100%;height:100%"></div>
        <n-button class="chart-fullscreen-close" size="small" circle quaternary title="关闭"
                  @click="showFullscreen=false">
          <template #icon>
            <n-icon :component="CloseOutline"/>
          </template>
        </n-button>
      </div>
    </n-modal>

    <!-- 韩国市场：KOSPI指数 + SK海力士 + 三星电子 分时/日K（点击标题栏折叠/展开，卡片右上角切换分时/日K） -->
    <div @click="toggleKoreaCharts"
         style="display:flex;align-items:center;gap:4px;margin-top:8px;cursor:pointer;user-select:none;--wails-draggable:no-drag">
      <n-icon size="14" :depth="3" :component="koreaChartsVisible ? ChevronDownOutline : ChevronForwardOutline"/>
      <n-text depth="3" style="font-size:12px">韩国市场 · KOSPI / SK海力士 / 三星电子 分时 / 日K</n-text>
    </div>
    <div v-show="koreaChartsVisible"
         style="display:flex;gap:8px;align-items:stretch;margin-top:4px;--wails-draggable:no-drag">
      <div style="flex:1;min-width:0;position:relative;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}">
        <div style="position:absolute;top:2px;right:4px;z-index:5;--wails-draggable:no-drag">
          <n-button-group size="tiny">
            <n-button size="tiny" :type="kospiMode==='trend' ? 'primary' : 'default'"
                      @click="setKoreaMode('kospi','trend')">分时</n-button>
            <n-button size="tiny" :type="kospiMode==='day' ? 'primary' : 'default'"
                      @click="setKoreaMode('kospi','day')">日K</n-button>
          </n-button-group>
        </div>
        <div v-show="!koreaCardError('kospi')" ref="kospiChartRef" style="width:100%;height:100%;--wails-draggable:no-drag"></div>
        <div v-if="koreaCardError('kospi')"
             style="position:absolute;inset:0;display:flex;align-items:center;justify-content:center;padding:16px;text-align:center">
          <n-text type="error" style="font-size:12px">韩国KOSPI {{ koreaCardError('kospi') }}</n-text>
        </div>
      </div>
      <div style="flex:1;min-width:0;position:relative;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}">
        <div style="position:absolute;top:2px;right:4px;z-index:5;--wails-draggable:no-drag">
          <n-button-group size="tiny">
            <n-button size="tiny" :type="hynixMode==='trend' ? 'primary' : 'default'"
                      @click="setKoreaMode('hynix','trend')">分时</n-button>
            <n-button size="tiny" :type="hynixMode==='day' ? 'primary' : 'default'"
                      @click="setKoreaMode('hynix','day')">日K</n-button>
          </n-button-group>
        </div>
        <div v-show="!koreaCardError('hynix')" ref="hynixChartRef" style="width:100%;height:100%;--wails-draggable:no-drag"></div>
        <div v-if="koreaCardError('hynix')"
             style="position:absolute;inset:0;display:flex;align-items:center;justify-content:center;padding:16px;text-align:center">
          <n-text type="error" style="font-size:12px">SK海力士 {{ koreaCardError('hynix') }}</n-text>
        </div>
      </div>
      <div style="flex:1;min-width:0;position:relative;--wails-draggable:no-drag" :style="{height:chartHeight+'px'}">
        <div style="position:absolute;top:2px;right:4px;z-index:5;--wails-draggable:no-drag">
          <n-button-group size="tiny">
            <n-button size="tiny" :type="samsungMode==='trend' ? 'primary' : 'default'"
                      @click="setKoreaMode('samsung','trend')">分时</n-button>
            <n-button size="tiny" :type="samsungMode==='day' ? 'primary' : 'default'"
                      @click="setKoreaMode('samsung','day')">日K</n-button>
          </n-button-group>
        </div>
        <div v-show="!koreaCardError('samsung')" ref="samsungChartRef" style="width:100%;height:100%;--wails-draggable:no-drag"></div>
        <div v-if="koreaCardError('samsung')"
             style="position:absolute;inset:0;display:flex;align-items:center;justify-content:center;padding:16px;text-align:center">
          <n-text type="error" style="font-size:12px">三星电子 {{ koreaCardError('samsung') }}</n-text>
        </div>
      </div>
    </div>
</template>

<style scoped>
/* 图表右上角全屏查看按钮：默认半透明，悬停/聚焦时高亮 */
.chart-expand-btn {
  position: absolute;
  top: 2px;
  right: 4px;
  z-index: 5;
  opacity: 0.55;
  transition: opacity 0.2s;
  --wails-draggable: no-drag;
}

.chart-expand-btn:hover,
.chart-expand-btn:focus {
  opacity: 1;
}

/* 全屏弹窗右上角关闭按钮 */
.chart-fullscreen-close {
  position: absolute;
  top: 14px;
  right: 16px;
  z-index: 10;
}
</style>
