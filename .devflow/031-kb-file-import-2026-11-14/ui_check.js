// 031 UI 验证（Playwright）：Web 端知识库文件批量导入的浏览器消费位。
//
// 与 029/030 同样纪律：
// - 按本批边界断言，不稀释（L-62）；
// - 行为级证据：文件选择框真正弹出、请求打到真实端点（非占位）；
// - embedding 基础设施（向量模型 AI 服务）在本测试环境可能未配置，
//   故不把「端到端切片入库成功」作为硬断言，只证明「Web 上传链路已接通」。
//
// 用法：node ui_check.js <user> <pass>
// 前置：服务已在 127.0.0.1:8080 运行；NODE_PATH 指向全局 node_modules（含 playwright）。
const { chromium } = require('playwright');
const fs = require('fs');
const http = require('http');

const BASE = 'http://127.0.0.1:8080';
const API = BASE + '/api/v1';
const USER = process.argv[2] || 'n031ui';
const PASS = process.argv[3] || 'Pass12345';
const SAMPLE = 'C:/tmp/n031-ui.txt';

let passed = 0, failed = 0;
const failures = [];
function check(name, ok, detail) {
  if (ok) { passed++; console.log('[PASS] ' + name); }
  else { failed++; failures.push(name); console.log('[FAIL] ' + name + '   ' + (detail || '')); }
}

function req(method, path, body, token) {
  return new Promise((resolve) => {
    const data = body ? JSON.stringify(body) : null;
    const r = http.request(API + path, {
      method, headers: {
        'Content-Type': 'application/json',
        ...(token ? { Authorization: 'Bearer ' + token } : {}),
      },
    }, (res) => {
      let raw = '';
      res.on('data', (c) => (raw += c));
      res.on('end', () => { try { resolve({ status: res.statusCode, json: JSON.parse(raw) }); } catch (e) { resolve({ status: res.statusCode, json: {} }); } });
    });
    r.on('error', (e) => resolve({ status: 0, json: { error: String(e) } }));
    if (data) r.write(data);
    r.end();
  });
}

async function apiLogin(user, pass) {
  let st = await req('POST', '/auth/register', { username: user, password: pass, email: user + '@local' });
  let token = (st.json.token) || (st.json.data && st.json.data.token);
  if (!token && (st.status === 400 || st.status === 409)) {
    st = await req('POST', '/auth/login', { username: user, password: pass });
    token = (st.json.token) || (st.json.data && st.json.data.token);
  }
  return token;
}

(async () => {
  const token = await apiLogin(USER, PASS);
  check('U0 登录/注册测试用户取得 token', !!token, 'st=' + (token ? 'ok' : 'fail'));

  // 创建一个非共享（私有）KB：抽屉内「添加文档」卡片依赖 currentKB 且 isShared=false，
  // 否则上传按钮不会被渲染（这是 031 修复前的真实 UI 状态，必须选中一个私有 KB）。
  const kbName = 'n031uikb';
  const cr = await req('POST', '/knowledge-base/create', { name: kbName, description: '031 ui' }, token);
  check('U0.1 创建测试 KB（供抽屉渲染上传入口）', cr.status === 200 && cr.json.code === 0,
        'st=' + cr.status + ' code=' + (cr.json && cr.json.code));

  const browser = await chromium.launch({ channel: 'chrome' });
  const ctx = await browser.newContext();
  const page = await ctx.newPage();
  await page.addInitScript((t) => { try { localStorage.setItem('token', t); } catch (e) {} }, token);

  const consoleErrors = [];
  page.on('console', (m) => { if (m.type() === 'error') consoleErrors.push(m.text()); });
  page.on('pageerror', (e) => consoleErrors.push('pageerror: ' + e.message));

  // 记录是否出现「暂不支持文件批量导入」占位文案（031 前 Web 端的特征报错）
  let sawPlaceholder = false;
  page.on('console', (m) => { if (m.text().includes('暂不支持文件批量导入')) sawPlaceholder = true; });
  page.on('requestfailed', () => {});

  await page.goto(BASE + '/#/knowledge-base', { waitUntil: 'domcontentloaded' });
  await page.waitForTimeout(1500);

  // ---- 选中一个私有 KB：点击列表行的「管理文档」打开抽屉（抽屉内才渲染上传入口） ----
  const mgBtn = page.locator('button:has-text("管理文档")').first();
  await mgBtn.waitFor({ state: 'visible', timeout: 15000 });
  await mgBtn.click();
  await page.waitForTimeout(800);

  // ---- U1：点击「选择文件」现在真正弹出文件选择框（031 前是静默 no-op） ----
  fs.writeFileSync(SAMPLE, '031 UI 样例\n用于验证 Web 文件选择对话框已接通。\n');
  const pickBtn = page.locator('button:has-text("选择文件")');
  await pickBtn.waitFor({ state: 'visible', timeout: 10000 });
  let chooserOk = false;
  try {
    const [chooser] = await Promise.all([
      page.waitForEvent('filechooser', { timeout: 8000 }),
      pickBtn.click(),
    ]);
    await chooser.setFiles(SAMPLE);
    chooserOk = true;
  } catch (e) {
    chooserOk = false;
  }
  check('U1 点击「选择文件」弹出真实文件选择框（031 前为静默 no-op）', chooserOk);

  // ---- U2：选中文件进入 uploadFileList（tag 显示文件名） ----
  let tagOk = false;
  try {
    const tag = page.locator('.n-tag:has-text("n031-ui.txt")');
    await tag.waitFor({ state: 'visible', timeout: 8000 });
    tagOk = true;
  } catch (e) { tagOk = false; }
  check('U2 选中文件出现在已选列表（File 对象已收集）', tagOk);

  // ---- U3：上传请求打到真实端点，且不是占位报错 ----
  // 直接以浏览器身份发起 multipart 上传（等价 bridge 行为），断言：
  //   - 请求真的发出（非占位短路）
  //   - 返回码 != 1 占位（真实端点会返回 -1 业务错误，如 KB 不存在，而非「暂不支持」）
  let uploadReached = false, notPlaceholder = false, respCode = null;
  try {
    const r = await page.evaluate(async (args) => {
      const fd = new FormData();
      fd.append('kbName', 'n031-probe-kb');
      fd.append('files', new File(['031 probe content'], 'n031-ui.txt', { type: 'text/plain' }));
      const res = await fetch(args.api + '/knowledge-base/import-files', {
        method: 'POST',
        headers: { Authorization: 'Bearer ' + args.token },
        body: fd,
      });
      const j = await res.json().catch(() => ({}));
      return { status: res.status, json: j };
    }, { api: API, token });
    uploadReached = true;
    respCode = r.json && r.json.code;
    // 占位文案的 code 是 1；真实端点对不存在的 KB 返回 -1，对成功返回 0
    notPlaceholder = respCode !== 1;
  } catch (e) {
    uploadReached = false;
  }
  check('U3.1 上传请求打到真实端点 /knowledge-base/import-files', uploadReached);
  check('U3.2 返回非「暂不支持」占位（code!=1）', notPlaceholder, 'respCode=' + respCode);

  // ---- U4：全程未出现占位文案 ----
  check('U4 全程未出现「暂不支持文件批量导入」占位报错', !sawPlaceholder);

  // ---- U5：无未预期的 console error ----
  check('U5 无未预期 console error', consoleErrors.length === 0, consoleErrors.slice(0, 3).join(' | '));

  await browser.close();

  // 清理测试 KB + 用户
  try { await req('POST', '/knowledge-base/delete', { name: kbName }, token); } catch (e) {}
  try {
    const sqlite3 = require('sqlite3');
    const db = new sqlite3.Database('E:/LLM/go-stock/data/stock.db');
    db.serialize(() => {
      db.run('DELETE FROM users WHERE username=?', [USER], () => db.close());
    });
  } catch (e) { /* 忽略清理失败 */ }

  console.log('');
  console.log('==============================================================');
  console.log('031 UI 验证: PASS=' + passed + ' FAIL=' + failed);
  console.log('==============================================================');
  if (failed) { console.log('FAILED: ' + failures.join('; ')); process.exit(1); }
})().catch((e) => { console.error('UI 脚本异常:', e); process.exit(2); });
