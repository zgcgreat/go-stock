const { chromium } = require('playwright')

const BASE = 'http://127.0.0.1:8080'
const USER = process.argv[2] || 'u028uialice'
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
  const pageErrors = []
  const consoleErrors = []
  page.on('console', m => {
    if (m.type() === 'error') {
      consoleErrors.push('console: ' + m.text())
      errors.push('console: ' + m.text())
    }
  })
  page.on('pageerror', e => {
    pageErrors.push('pageerror: ' + e.message)
    errors.push('pageerror: ' + e.message)
  })

  // ── 记录 KB 相关接口调用（证明前端真的打到了后端） ────────────────
  const kbCalls = []
  const failedResponses = []
  page.on('response', async r => {
    const u = r.url()
    if (u.includes('/api/v1/knowledge-base/')) {
      kbCalls.push(`${r.request().method()} ${u.replace(BASE, '')} -> ${r.status()}`)
    }
    if (r.status() >= 400) {
      failedResponses.push(`${r.status()} ${r.request().method()} ${u.replace(BASE, '')}`)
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

  // ── 进入知识库管理页 ────────────────────────────────────────────
  // 先用 token 建一个 KB，让图谱页签有可选知识库（否则构建按钮恒禁用）
  const token = await page.evaluate(() => localStorage.getItem('token'))
  const kbName = 'kb028_ui_' + Date.now()
  const createRes = await fetch(`${BASE}/api/v1/knowledge-base/create`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + token },
    body: JSON.stringify({ name: kbName, description: '028 UI 验证', aiConfigId: 0 })
  })
  const createJson = await createRes.json()
  check('U0 UI 用例知识库创建成功', createJson && createJson.code === 0,
    `code=${createJson && createJson.code} msg=${createJson && createJson.message}`)

  await page.goto(`${BASE}/#/knowledge-base`, { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(4000)

  const bodyText = await page.locator('body').innerText()

  // U2：旧的「暂未启用」占位必须消失
  check('U2 页面不再出现「暂未启用」占位文案',
    !bodyText.includes('暂未启用'), bodyText.includes('暂未启用') ? '仍存在占位' : '')

  // U3：知识库列表真实渲染（表头存在）
  const hasTable = await page.locator('.n-data-table').count()
  check('U3 知识库列表已渲染（真实数据表）', hasTable > 0, `tables=${hasTable}`)

  // U4：图谱页签存在（013 欠账的 UI 消费位）
  const graphTab = page.locator('.n-tabs-tab:has-text("知识图谱")')
  const graphTabCount = await graphTab.count()
  check('U4 存在「知识图谱」页签', graphTabCount > 0, `count=${graphTabCount}`)

  // U5：切到图谱页签后，构建控件可见
  if (graphTabCount > 0) {
    await graphTab.first().click()
    await page.waitForTimeout(1200)
    const buildBtn = page.locator('button:has-text("构建图谱")')
    check('U5 图谱页签内可见「构建图谱」按钮', await buildBtn.count() > 0)

    // ⚠️ 必须把选择器限定在「知识图谱」页签内 —— 全局 .n-select 会命中
    // AI 助手面板里的隐藏下拉（chat-footer-select），导致点击超时。
    const graphPane = page.locator('.n-tab-pane').filter({
      has: page.locator('button:has-text("构建图谱")')
    })
    const kbSelect = graphPane.locator('.n-select').first()
    check('U6 图谱页签内可见知识库选择器', await kbSelect.count() > 0)

    // U7：图谱画布容器存在；未构建时显示空状态（画布隐藏）
    const canvasInfo = await page.evaluate(() => {
      const el = document.querySelector('div[style*="520px"]')
      if (!el) return { exists: false }
      const r = el.getBoundingClientRect()
      return {
        exists: true,
        w: Math.round(r.width), h: Math.round(r.height),
        display: getComputedStyle(el).display
      }
    })
    check('U7 图谱画布容器存在于 DOM', canvasInfo.exists === true, JSON.stringify(canvasInfo))
    const emptyVisible = await page.locator('.n-empty:has-text("尚未构建图谱")').count()
    check('U8 未构建图谱时显示空状态', emptyVisible > 0 || (canvasInfo.w > 100 && canvasInfo.h > 100),
      `empty=${emptyVisible} canvas=${JSON.stringify(canvasInfo)}`)

    // U9：点击「构建图谱」→ 前端真的打通到后端（四层接线闭环证据）
    const buildBtn2 = graphPane.locator('button:has-text("构建图谱")')
    const disabled = await buildBtn2.first().isDisabled().catch(() => true)
    check('U9 选中知识库后构建按钮可用', disabled === false, `disabled=${disabled}`)
    if (!disabled) {
      await buildBtn2.first().click()
      await page.waitForTimeout(2500)
      const buildCall = kbCalls.find(c => c.includes('/knowledge-base/graph/build'))
      check('U10 构建图谱请求真实到达后端并 200', !!buildCall && buildCall.includes('200'),
        buildCall || '未捕获到构建请求')
    }

    await page.screenshot({ path: 'C:/tmp/kb028-graph-tab.png', fullPage: false })
  }

  // U11：返回知识库页签，确认列表与操作列正常
  const kbTab = page.locator('.n-tabs-tab:has-text("知识库管理")')
  if (await kbTab.count() > 0) {
    await kbTab.first().click()
    await page.waitForTimeout(1000)
  }

  // U12：确实打到了后端 KB 接口（不是前端假数据）
  check('U12 前端真实调用了知识库接口', kbCalls.length > 0, kbCalls.slice(0, 6).join(' | '))
  const listCall = kbCalls.find(c => c.includes('/knowledge-base/list'))
  check('U13 知识库列表接口返回 200', !!listCall && listCall.includes('200'), listCall || '无')

  // U14：无未捕获异常（pageerror）；console 里的网络错误属既有行为，另行记录
  check('U14 无未捕获运行时异常', pageErrors.length === 0, pageErrors.slice(0, 3).join(' | '))
  const realConsole = consoleErrors.filter(e =>
    !e.includes('AxiosError') && !e.includes('API Error') &&
    !e.includes('Request failed with status code') &&
    !e.includes('Failed to load resource') && !e.includes('favicon')
  )
  check('U15 无非网络类 console 错误', realConsole.length === 0, realConsole.slice(0, 3).join(' | '))

  // U16：KB 相关接口不得有 4xx/5xx
  const kbFailed = failedResponses.filter(c => c.includes('/knowledge-base/'))
  check('U16 知识库接口无失败响应', kbFailed.length === 0, kbFailed.slice(0, 4).join(' | '))

  // 记录非 KB 失败响应供人工判读
  console.log(`[info] 非 KB 失败响应: ${failedResponses.filter(c => !c.includes('/knowledge-base/')).slice(0, 6).join(' | ') || '无'}`)

  // 清理：删除 UI 用例 KB
  try {
    await fetch(`${BASE}/api/v1/knowledge-base/delete`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + token },
      body: JSON.stringify({ name: kbName })
    })
  } catch (e) { /* ignore */ }

  await page.screenshot({ path: 'C:/tmp/kb028-kb-list.png', fullPage: false })

  console.log('')
  console.log('='.repeat(60))
  console.log(`028 UI 验证: PASS=${PASS} FAIL=${FAIL}`)
  console.log('='.repeat(60))
  await browser.close()
  process.exit(FAIL === 0 ? 0 : 1)
})().catch(e => { console.error('UI 检查异常:', e); process.exit(1) })
