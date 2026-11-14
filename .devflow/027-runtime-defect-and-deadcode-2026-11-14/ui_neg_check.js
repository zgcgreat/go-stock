const { chromium } = require('playwright')

/**
 * 027 批次 · 负向实机验证（UI 层）。
 *
 * 目的：证明「F1 的 ReferenceError 是**活的运行时缺陷**」，而不是一段没人走到的死代码。
 *
 * 做法：把 dist 构建成**破坏版**（组件改回调用未定义的 modelLabelForConfig），
 *       打开真实页面 → 必须复现 `ReferenceError: modelLabelForConfig is not defined`；
 *       再构建回修复版 → 必须复现不了。
 *
 * 触发链（修复版源码）：
 *   onMounted → loadAiConfigs() → aiConfigId.value = … → watch(aiConfigId)
 *     → modelLabelForConfig(val) → ReferenceError
 *   注意：这条链**不需要打开 Agent 面板**（面板需 VIP2），配置列表加载即触发。
 *
 * 用法：
 *   node ui_neg_check.js break   # 期望：复现 ReferenceError（退出码 0 = 符合预期）
 *   node ui_neg_check.js fixed   # 期望：无 ReferenceError（退出码 0 = 符合预期）
 */

const MODE = process.argv[2] || 'fixed'
const BASE = 'http://127.0.0.1:8080'
const USER = process.argv[3] || 'u027uialice'
const USER_PASS = process.argv[4] || 'Pass12345'

;(async () => {
  const browser = await chromium.launch({ channel: 'chrome' })
  const page = await browser.newPage({ viewport: { width: 1680, height: 950 } })
  const errors = []
  page.on('console', m => { if (m.type() === 'error') errors.push('console: ' + m.text()) })
  page.on('pageerror', e => errors.push('pageerror: ' + e.message))

  await page.goto(`${BASE}/#/login`, { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(1500)
  await page.fill('input[placeholder="用户名"], input[type="text"]', USER)
  await page.fill('input[type="password"]', USER_PASS)
  await page.click('button:has-text("登录")')
  await page.waitForTimeout(5000)

  const refErr = errors.filter(e => /modelLabelForConfig is not defined/.test(e))
  console.log(`[info] mode=${MODE} 总错误=${errors.length} ReferenceError=${refErr.length}`)
  if (refErr.length) console.log('[info] 首条: ' + refErr[0].slice(0, 220))

  let ok = false
  if (MODE === 'break') {
    ok = refErr.length > 0
    console.log(ok
      ? '[PASS] 破坏版 dist 成功复现 ReferenceError（证明该路径是活的）'
      : '[FAIL] 破坏版 dist 未能复现 ReferenceError → 该错误路径可能根本没被执行，负向结论不成立')
  } else {
    ok = refErr.length === 0
    console.log(ok
      ? '[PASS] 修复版 dist 无 ReferenceError'
      : '[FAIL] 修复版 dist 仍出现 ReferenceError')
  }
  console.log('='.repeat(60))
  await browser.close()
  process.exit(ok ? 0 : 1)
})().catch(e => { console.error('脚本异常:', e); process.exit(2) })
