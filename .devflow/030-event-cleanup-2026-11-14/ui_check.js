const { chromium } = require('playwright')

const BASE = 'http://127.0.0.1:8080'
const USER = process.argv[2] || 'n030ui'
const USER_PASS = process.argv[3] || 'Pass12345'

let PASS = 0
let FAIL = 0
function check(name, ok, detail = '') {
  if (ok) { PASS++; console.log(`[PASS] ${name} ${detail}`) }
  else { FAIL++; console.log(`[FAIL] ${name} ${detail}`) }
}

// 030 本批 27 处订阅涉及的事件名（去重 24 个）。
// ⚠️ L-62：断言口径必须等于本批改动边界 —— 不能用「全站 web-event-* 差值」，
// 029 已修的 7 文件与 signalMonitor.ts 等既有订阅点会稀释结论。
// ⚠️ 'agent-message' 同时被 agent-chat.vue 与常驻浮窗 FloatingAgentAssistant
// (AGENT_EVENT 同值) 订阅 —— L-63 同名多订阅方，按名字批量解绑会误杀。
const TARGET_EVENTS = [
  'realtime_profit', 'telegraph', 'loadingMsg',                        // App.vue（常驻）
  'loadingDone', 'refresh', 'showSearch', 'stock_price', 'refreshFollowList',
  'newChatStream', 'changeTab', 'updateVersion', 'updateNeedAdmin', 'warnMsg', // stock.vue + about.vue
  'dailyReviewGenerated', 'dailyReviewProgress',                       // DailyReview.vue
  'changeFundTab',                                                      // fund.vue
  'agent-message',                                                      // agent-chat.vue + 常驻浮窗
  'policyNewsUpdated',                                                  // PolicyNewsList.vue
  'promptBacktestProgress',                                            // PromptBacktest.vue
  'klineSelectStock',                                                   // kline-analysis.vue
  'kb-qa-message',                                                      // knowledge-base-manager.vue
  'updateSettings',                                                     // FloatingAgentAssistant.vue（常驻）
  'aiAssistantSummaryStockNews', 'promptTemplatesChanged'               // FloatingAiAssistant.vue（常驻）
]

// 每轮固定序列：从 /home 出发，最后回到 /home（所有路由组件都已卸载）
const ROUND = ['/stock', '/about', '/fund', '/daily-review', '/prompt-backtest', '/policy-news', '/home']

;(async () => {
  const browser = await chromium.launch({ channel: 'chrome' })
  const page = await browser.newPage({ viewport: { width: 1680, height: 950 } })

  await page.addInitScript(() => {
    // 幂等初始化 + 记录执行次数：若 hash 导航导致整页重载，统计会被重置 → 自检必须发现
    window.__evBootCount = (window.__evBootCount || 0) + 1
    if (window.__evStats) return
    window.__evStats = { add: 0, remove: 0, byName: {} }
    const bump = (type, key) => {
      if (!String(type).startsWith('web-event-')) return
      window.__evStats[key]++
      const n = String(type).slice('web-event-'.length)
      if (!window.__evStats.byName[n]) window.__evStats.byName[n] = { add: 0, remove: 0 }
      window.__evStats.byName[n][key]++
    }
    const origAdd = window.addEventListener.bind(window)
    const origRemove = window.removeEventListener.bind(window)
    window.addEventListener = function (type, ...args) {
      bump(type, 'add')
      return origAdd(type, ...args)
    }
    window.removeEventListener = function (type, ...args) {
      bump(type, 'remove')
      return origRemove(type, ...args)
    }
  })

  const netOf = (stats, names) => names.reduce((s, n) => {
    const x = (stats.byName && stats.byName[n]) || { add: 0, remove: 0 }
    return s + x.add - x.remove
  }, 0)
  const snapshot = () => page.evaluate(() => ({
    add: window.__evStats.add,
    remove: window.__evStats.remove,
    boot: window.__evBootCount,
    byName: JSON.parse(JSON.stringify(window.__evStats.byName))
  }))

  const pageErrors = []
  const failedResponses = []
  page.on('pageerror', e => pageErrors.push('pageerror: ' + e.message))
  page.on('response', r => {
    if (r.status() >= 500) failedResponses.push(`${r.status()} ${r.url().replace(BASE, '')}`)
  })

  // ── 登录 ────────────────────────────────────────────────────────
  await page.goto(BASE + '/#/home', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(1500)
  await page.evaluate(([u, p]) => fetch('/api/v1/auth/login', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username: u, password: p })
  }).then(r => r.json()).then(d => {
    if (d.token) localStorage.setItem('token', d.token)
    return d
  }), [USER, USER_PASS])
  const token = await page.evaluate(() => localStorage.getItem('token'))
  check('U1 登录成功取得 token', !!token, token ? 'ok' : '无 token')

  // 重新载一次让带 token 的路由生效
  await page.goto(BASE + '/#/home', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(2500)
  const s0 = await snapshot()
  check('U2 页面确实注册了 web-event-* 监听（提取非空自检）', s0.add > 0,
    `全站 add=${s0.add} remove=${s0.remove}`)
  check('U2b 统计未被整页重载重置（bootCount=1，L-61 提取自检）',
    s0.boot === 1, `bootCount=${s0.boot}`)

  // ⚠️ 初始停在 /home：只有 App.vue 与常驻浮窗会注册，路由组件的订阅尚未走到。
  // 这里只做「统计通道工作正常」的提取自检，覆盖面断言放到第一轮往返后（U3b）。
  const residentEvents = ['realtime_profit', 'telegraph', 'loadingMsg', 'updateSettings']
  const residentHit = residentEvents.filter(n => s0.byName[n] && s0.byName[n].add > 0)
  check('U3 /home 初始态常驻订阅已注册（统计通道提取自检）',
    residentHit.length >= 3,
    `命中 ${residentHit.length}/${residentEvents.length}：${residentHit.join(',')}`)

  // ── 第一轮往返 ──────────────────────────────────────────────────
  for (const path of ROUND) {
    await page.goto(BASE + '/#' + path, { waitUntil: 'domcontentloaded' })
    await page.waitForTimeout(path === '/stock' ? 2200 : 1100)
  }
  const s1 = await snapshot()
  const net1 = netOf(s1, TARGET_EVENTS)

  // L-54：行为级断言须证明路径被走过 —— 第一轮遍历 6 个路由页后，
  // 本批事件名应有足够多真的在运行时注册过（不是只写了代码没跑到）。
  const covered = TARGET_EVENTS.filter(n => s1.byName[n] && s1.byName[n].add > 0)
  check('U3b 第一轮往返后本批事件名覆盖 >= 12 个（行为级路径证据）',
    covered.length >= 12,
    `命中 ${covered.length}/${TARGET_EVENTS.length}：${covered.slice(0, 10).join(',')}`)

  // 行为级断言：路由组件卸载时确实调用了 removeEventListener（不是只写了代码没跑到）
  const routeEvents = ['changeFundTab', 'dailyReviewGenerated', 'dailyReviewProgress',
    'promptBacktestProgress', 'policyNewsUpdated', 'loadingDone', 'changeTab']
  const removed = routeEvents.reduce((s, n) => s + ((s1.byName[n] || {}).remove || 0), 0)
  check('U4 路由组件卸载时真实调用了 cleanup（按事件名统计 remove）',
    removed >= routeEvents.length,
    `本批路由事件 remove=${removed}（期望 >= ${routeEvents.length}）`)

  // ── 第二轮往返：净增不得增长 ────────────────────────────────────
  for (const path of ROUND) {
    await page.goto(BASE + '/#' + path, { waitUntil: 'domcontentloaded' })
    await page.waitForTimeout(path === '/stock' ? 2200 : 1100)
  }
  const s2 = await snapshot()
  const net2 = netOf(s2, TARGET_EVENTS)
  check('U5 两轮路由往返后本批事件监听净增不增长（无累积泄漏）',
    net2 <= net1,
    `第1轮 net=${net1} 第2轮 net=${net2}｜全站 add=${s2.add} remove=${s2.remove}`)

  // ── 第三轮：进一步放大泄漏信号 ──────────────────────────────────
  for (const path of ROUND) {
    await page.goto(BASE + '/#' + path, { waitUntil: 'domcontentloaded' })
    await page.waitForTimeout(path === '/stock' ? 2000 : 1000)
  }
  const s3 = await snapshot()
  const net3 = netOf(s3, TARGET_EVENTS)
  check('U6 第三轮后净增仍不增长（泄漏信号被放大也未出现）',
    net3 <= net1, `net1=${net1} net2=${net2} net3=${net3}`)
  check('U6b 统计始终未被整页重载重置', s3.boot === 1, `bootCount=${s3.boot}`)

  // ── L-63：同名多订阅方未被误杀 ──────────────────────────────────
  // agent-message 有两个订阅方：常驻浮窗 + /agent 路由页。
  // 进出 /agent 只应移除路由页那 1 个，常驻浮窗不能被按名字批量解绑误杀。
  const beforeAgent = (await snapshot()).byName['agent-message'] || { add: 0, remove: 0 }
  await page.goto(BASE + '/#/agent', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(1800)
  await page.goto(BASE + '/#/home', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(1500)
  const afterAgent = (await snapshot()).byName['agent-message'] || { add: 0, remove: 0 }
  const dAdd = afterAgent.add - beforeAgent.add
  const dRemove = afterAgent.remove - beforeAgent.remove
  check('U7 同名 agent-message 进出 /agent 后 add/remove 配平（未误杀常驻浮窗）',
    dAdd === dRemove && dAdd >= 1,
    `Δadd=${dAdd} Δremove=${dRemove}（常驻浮窗未重复注册）`)

  // ── 运行期错误 / 截图 ───────────────────────────────────────────
  const realErrors = pageErrors.filter(e => !e.includes('favicon'))
  check('U8 无未捕获运行时异常（pageerror）', realErrors.length === 0,
    realErrors.slice(0, 3).join(' | '))
  check('U9 无服务端 5xx 响应', failedResponses.length === 0,
    failedResponses.slice(0, 4).join(' | '))

  await page.goto(BASE + '/#/stock', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(2500)
  await page.screenshot({ path: 'C:/tmp/n030-stock.png', fullPage: false })
  check('U10 股票页截图已生成', true, 'C:/tmp/n030-stock.png')

  await browser.close()
  console.log('')
  console.log('='.repeat(62))
  console.log(`030 UI 验证: PASS=${PASS} FAIL=${FAIL}`)
  console.log('='.repeat(62))
  process.exit(FAIL === 0 ? 0 : 1)
})().catch(e => {
  console.error('UI check crashed:', e)
  process.exit(1)
})
