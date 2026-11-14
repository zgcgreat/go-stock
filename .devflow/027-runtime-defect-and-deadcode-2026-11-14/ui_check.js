const { chromium } = require('playwright')

const BASE = 'http://127.0.0.1:8080'
const USER = process.argv[2] || 'u027uialice'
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

  const errors = []
  page.on('console', m => { if (m.type() === 'error') errors.push('console: ' + m.text()) })
  page.on('pageerror', e => errors.push('pageerror: ' + e.message))

  // AI 配置列表接口的响应 —— 用来证明「配置已加载 → aiConfigId 被赋值 → watch 触发」
  let configsStatus = 0
  let configsCount = -1
  page.on('response', async r => {
    if (r.url().includes('/api/v1/ai/configs') && r.request().method() === 'GET') {
      configsStatus = r.status()
      try {
        const j = JSON.parse(await r.text())
        const d = j && j.data
        configsCount = Array.isArray(d) ? d.length : -1
      } catch (e) { /* ignore */ }
    }
  })

  // ── 登录 ────────────────────────────────────────────────────────
  await page.goto(`${BASE}/#/login`, { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(1500)
  await page.fill('input[placeholder="用户名"], input[type="text"]', USER)
  await page.fill('input[type="password"]', USER_PASS)
  await page.click('button:has-text("登录")')
  await page.waitForTimeout(3500)
  const stillLogin = await page.locator('input[type="password"]').count()
  check('U1 登录成功（离开登录页）', stillLogin === 0, `passwordInputs=${stillLogin}`)
  if (stillLogin > 0) { await browser.close(); process.exit(1) }

  // 等待 AI 配置列表加载完成（watch(aiConfigId) 的触发前提）
  await page.waitForTimeout(4000)

  // ── F3：三个边缘触发条必须互不重叠 ─────────────────────────────
  const triggers = await page.$$eval('.edge-trigger', els => els.map(el => {
    const r = el.getBoundingClientRect()
    const cs = getComputedStyle(el)
    return {
      title: el.getAttribute('title') || '',
      text: (el.textContent || '').trim().slice(0, 12),
      x: Math.round(r.x), y: Math.round(r.y),
      w: Math.round(r.width), h: Math.round(r.height),
      top: cs.top, zIndex: cs.zIndex,
    }
  }))
  triggers.forEach(t => console.log(`[info] trigger "${t.title}" top=${t.top} y=${t.y} h=${t.h} text="${t.text}"`))
  check('U2 页面存在 3 个边缘触发条（AI 资讯 / Agent 助手 / 信号监控）',
    triggers.length === 3, `count=${triggers.length}`)

  let overlap = null
  for (let i = 0; i < triggers.length; i++) {
    for (let j = i + 1; j < triggers.length; j++) {
      const a = triggers[i], b = triggers[j]
      const ox = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x)
      const oy = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y)
      if (ox > 0 && oy > 0) overlap = { a: a.title || a.text, b: b.title || b.text, ox, oy }
    }
  }
  check('U3 各触发条互不重叠', overlap === null,
    overlap ? `重叠: ${JSON.stringify(overlap)}` : `tops=${triggers.map(t => t.top).join(',')}`)

  // ── F1：watch(aiConfigId) 触发路径 ─────────────────────────────
  // 证据链：onMounted → loadAiConfigs() → aiConfigId.value=… → watch(aiConfigId)
  //   ① AI 配置列表接口返回 200 且非空 → 配置已加载
  //   ② localStorage 写入 last-model-id → aiConfigId 确实被赋值过 → watch 确实跑过
  check('U4 AI 配置列表加载成功（watch 触发前提）',
    configsStatus === 200 && configsCount > 0, `status=${configsStatus} count=${configsCount}`)

  const ls = await page.evaluate(() => {
    const o = {}
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i)
      o[k] = String(localStorage.getItem(k))
    }
    return o
  })
  const modelIdKey = Object.keys(ls).find(k => /go-stock-agent-last-model-id$/.test(k))
  check('U5 aiConfigId 已被赋值并持久化（证明 watch(aiConfigId) 真的执行过）',
    !!modelIdKey && ls[modelIdKey] && ls[modelIdKey] !== '0',
    modelIdKey ? `${modelIdKey}=${ls[modelIdKey]}` : '未找到 last-model-id')

  const refErr = errors.filter(e => /modelLabelForConfig|is not defined/i.test(e))
  check('U6 无 ReferenceError（modelLabelForConfig 未定义）', refErr.length === 0,
    refErr.length ? JSON.stringify(refErr.slice(0, 3)) : `扫描 ${errors.length} 条错误`)

  const realErr = errors.filter(e => !/401|Unauthorized|API Error/i.test(e))
  console.log('[info] 非鉴权类错误:', JSON.stringify(realErr.slice(0, 6), null, 1))

  await page.screenshot({ path: 'C:/tmp/027-ui-agent.png' })
  console.log('[info] 截图: C:/tmp/027-ui-agent.png')

  console.log('\n' + '='.repeat(60))
  console.log(`UI 实机验证: ${PASS} 通过 / ${FAIL} 失败`)
  console.log('='.repeat(60))
  await browser.close()
  process.exit(FAIL > 0 ? 1 : 0)
})().catch(e => { console.error('脚本异常:', e); process.exit(2) })
