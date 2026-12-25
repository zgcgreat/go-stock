// 045 冒烟：8 路由登录后遍历，检查 JS 错误与关键渲染
const { chromium } = require('playwright-core')

const BASE = 'http://127.0.0.1:18666'
const ROUTES = [
  ['home', '/#/'],
  ['market', '/#/market'],
  ['review', '/#/daily-review'],
  ['research', '/#/stock-list'],
  ['tools', '/#/agent-chat'],
  ['settings', '/#/settings'],
  ['kline', '/#/kline-analysis'],
  ['user', '/#/user-profile'],
]

;(async () => {
  const browser = await chromium.launch({ channel: 'chrome', headless: true })
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } })
  const page = await ctx.newPage()
  const errors = []
  page.on('pageerror', e => errors.push('[pageerror] ' + String(e).slice(0, 200)))
  page.on('console', m => { if (m.type() === 'error') errors.push('[console] ' + m.text().slice(0, 200)) })

  // 注册登录，把 token 写进 localStorage（与前端 auth.js 同口径）
  const reg = await page.request.post(BASE + '/api/v1/auth/register', {
    data: { username: 'smoke045b', password: 'smoke045pass123' },
  })
  let token = null
  try { token = (await reg.json()).token } catch (e) {}
  if (!token) {
    const login = await page.request.post(BASE + '/api/v1/auth/login', {
      data: { username: 'smoke045b', password: 'smoke045pass123' },
    })
    token = (await login.json()).token
  }
  console.log('token?', !!token)
  await page.goto(BASE + '/#/', { waitUntil: 'domcontentloaded' })
  await page.evaluate(t => localStorage.setItem('token', t), token)

  for (const [name, path] of ROUTES) {
    const errsBefore = errors.length
    await page.goto(BASE + path, { waitUntil: 'domcontentloaded' })
    await page.waitForTimeout(2500)
    const appHtmlLen = await page.evaluate(() => {
      const app = document.querySelector('#app')
      return app ? app.innerHTML.length : -1
    })
    const bodyText = (await page.evaluate(() => document.body.innerText.slice(0, 120))).replace(/\n/g, ' | ')
    const newErrs = errors.slice(errsBefore)
    console.log(`== ${name}: appHTML=${appHtmlLen} errs=${newErrs.length}`)
    if (newErrs.length) newErrs.slice(0, 3).forEach(e => console.log('   ' + e))
    console.log('   text: ' + bodyText.slice(0, 100))
  }
  await browser.close()
  const fatal = errors.filter(e => !/favicon|net::|Failed to load resource|40[134]/.test(e))
  console.log('\nTOTAL js errors:', fatal.length)
  if (fatal.length) fatal.slice(0, 10).forEach(e => console.log(' - ' + e))
  process.exit(0)
})().catch(e => { console.error('SMOKE FAIL', e); process.exit(1) })
