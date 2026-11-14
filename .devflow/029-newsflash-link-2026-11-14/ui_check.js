const { chromium } = require('playwright')

const BASE = 'http://127.0.0.1:8080'
const USER = process.argv[2] || 'n029ui'
const USER_PASS = process.argv[3] || 'Pass12345'

let PASS = 0
let FAIL = 0
function check(name, ok, detail = '') {
  if (ok) { PASS++; console.log(`[PASS] ${name} ${detail}`) }
  else { FAIL++; console.log(`[FAIL] ${name} ${detail}`) }
}

;(async () => {
  const browser = await chromium.launch({ channel: 'chrome' })
  const page = await browser.newPage({ viewport: { width: 1680, height: 950 } })

  // 统计 web-event-* 监听的注册/移除，用于证明 cleanup 真的生效。
  // ⚠️ 按事件名分组：全站还有约 20 个订阅点依赖 no-op 的 EventsOff（既有遗留），
  // 用「全站 add/remove」当指标会把本批改动的结论稀释掉 → 断言必须落到本批的 5 个事件名上。
  await page.addInitScript(() => {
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
  const MARKET_EVENTS = ['changeMarketTab', 'newTelegraph', 'newSinaNews', 'tradingViewNews', 'summaryStockNews']
  const marketDelta = (a, b) => MARKET_EVENTS.reduce((sum, n) => {
    const before = (a.byName && a.byName[n]) || { add: 0, remove: 0 }
    const after = (b.byName && b.byName[n]) || { add: 0, remove: 0 }
    return sum + (after.add - before.add) - (after.remove - before.remove)
  }, 0)

  const pageErrors = []
  const failedResponses = []
  page.on('pageerror', e => pageErrors.push('pageerror: ' + e.message))
  page.on('response', r => {
    if (r.status() >= 500) failedResponses.push(`${r.status()} ${r.url().replace(BASE, '')}`)
  })

  // ── 登录 ────────────────────────────────────────────────────────
  await page.goto(BASE + '/#/', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(1200)
  await page.evaluate(([u, p]) => {
    return fetch('/api/v1/auth/login', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username: u, password: p })
    }).then(r => r.json()).then(d => {
      if (d.token) localStorage.setItem('token', d.token)
      return d
    })
  }, [USER, USER_PASS])
  const token = await page.evaluate(() => localStorage.getItem('token'))
  check('U1 登录成功取得 token', !!token, token ? 'ok' : '无 token')

  // ── 进入市场快讯页 ──────────────────────────────────────────────
  await page.goto(BASE + '/#/market', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(4000)
  const bodyText = await page.locator('body').innerText()
  check('U2 市场页正常渲染（含财联社电报栏）', bodyText.includes('财联社电报'),
    bodyText.slice(0, 60).replace(/\n/g, ' '))

  const stats1 = await page.evaluate(() => ({ ...window.__evStats }))
  check('U3 页面确实注册了 web-event-* 监听（前端订阅位存在）',
    stats1.add > 0, JSON.stringify(stats1))

  // ── 三个快讯事件的消费位验证 ────────────────────────────────────
  const mkItem = title => ({
    ID: 990000 + Math.floor(Math.random() * 1000),
    title, content: 'N029 哨兵内容', time: '16:00',
    dataTime: '2026-11-14T16:00:00', url: '', source: '财联社电报',
    isRed: false, sentimentResult: ''
  })

  for (const [ev, title] of [
    ['newTelegraph', 'N029_SENTINEL_CLS'],
    ['newSinaNews', 'N029_SENTINEL_SINA'],
    ['tradingViewNews', 'N029_SENTINEL_TV']
  ]) {
    await page.evaluate(([name, item]) => {
      window.dispatchEvent(new CustomEvent('web-event-' + name, { detail: [item] }))
    }, [ev, mkItem(title)])
    await page.waitForTimeout(600)
    const text = await page.locator('body').innerText()
    check(`U4 前端消费 ${ev} 事件并插入数据`, text.includes(title),
      title)
  }

  // ── cleanup 验证：离开页面后 market.vue 的 5 个监听应被移除 ─────
  await page.goto(BASE + '/#/knowledge-base', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(1500)
  const stats2 = await page.evaluate(() => ({ ...window.__evStats, byName: JSON.parse(JSON.stringify(window.__evStats.byName)) }))
  const removedOnLeave = MARKET_EVENTS.reduce((sum, n) => {
    const x = stats2.byName[n] || { remove: 0 }
    return sum + x.remove
  }, 0)
  check('U5 离开 market 页时 cleanup 移除了本批 5 个监听（Web 端 EventsOff 是 no-op 的补救）',
    removedOnLeave >= 5,
    `本批事件 remove=${removedOnLeave}｜全站 add=${stats2.add} remove=${stats2.remove}（其余为既有遗留）`)

  // 往返一次：本批 5 个事件名的「净新增监听」不应持续增长
  await page.goto(BASE + '/#/market', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(2500)
  await page.goto(BASE + '/#/knowledge-base', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(1500)
  const stats3 = await page.evaluate(() => ({ ...window.__evStats, byName: JSON.parse(JSON.stringify(window.__evStats.byName)) }))
  const leak1 = MARKET_EVENTS.reduce((s, n) => {
    const x = stats2.byName[n] || { add: 0, remove: 0 }; return s + x.add - x.remove
  }, 0)
  const leak2 = MARKET_EVENTS.reduce((s, n) => {
    const x = stats3.byName[n] || { add: 0, remove: 0 }; return s + x.add - x.remove
  }, 0)
  check('U6 二次往返后本批事件监听差值不增长（market.vue 无累积泄漏）', leak2 <= leak1,
    `第一次差值=${leak1} 第二次差值=${leak2}｜本批净增=${marketDelta(stats1, stats3)}`)

  // ── 运行期错误 / 截图 ───────────────────────────────────────────
  const realErrors = pageErrors.filter(e => !e.includes('favicon'))
  check('U7 无未捕获运行时异常（pageerror）', realErrors.length === 0,
    realErrors.slice(0, 3).join(' | '))
  check('U8 无服务端 5xx 响应', failedResponses.length === 0,
    failedResponses.slice(0, 4).join(' | '))

  await page.goto(BASE + '/#/market', { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(2500)
  await page.screenshot({ path: 'C:/tmp/n029-market.png', fullPage: false })

  await browser.close()
  console.log('')
  console.log('='.repeat(60))
  console.log(`029 UI 验证: PASS=${PASS} FAIL=${FAIL}`)
  console.log('='.repeat(60))
  process.exit(FAIL === 0 ? 0 : 1)
})().catch(e => {
  console.error('UI check crashed:', e)
  process.exit(1)
})
