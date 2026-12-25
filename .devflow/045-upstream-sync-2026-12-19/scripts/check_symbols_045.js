// 045: 收集所有 wailsjs 域 import 的符号，与 bridge 导出做差集
const fs = require('fs'), path = require('path');
function walk(dir, out = []) {
  for (const f of fs.readdirSync(dir)) {
    const p = path.join(dir, f);
    const st = fs.statSync(p);
    if (st.isDirectory()) walk(p, out);
    else if (/\.(vue|js|ts)$/.test(f)) out.push(p);
  }
  return out;
}
const bridge = fs.readFileSync('src/services/wails-bridge.js', 'utf8');
const exported = new Set();
for (const m of bridge.matchAll(/export\s+(?:async\s+)?function\s+([A-Za-z_$][\w$]*)/g)) exported.add(m[1]);
for (const m of bridge.matchAll(/export\s+const\s+([A-Za-z_$][\w$]*)/g)) exported.add(m[1]);
for (const m of bridge.matchAll(/export\s*\{([^}]+)\}/g)) {
  for (let n of m[1].split(',')) { n = n.trim().split(/\s+as\s+/).pop().trim(); if (n) exported.add(n); }
}
const missing = new Map();
for (const file of walk('src')) {
  if (file.includes('wails-bridge')) continue;
  const src = fs.readFileSync(file, 'utf8');
  const re = /import\s*\{([^}]+)\}\s*from\s*['"][^'"]*wailsjs[^'"]*['"]/g;
  let m;
  while ((m = re.exec(src))) {
    for (let name of m[1].split(',')) {
      name = name.trim().split(/\s+as\s+/)[0].trim();
      if (!name || !/^[A-Za-z_$]/.test(name)) continue;
      if (!exported.has(name)) {
        if (!missing.has(name)) missing.set(name, new Set());
        missing.get(name).add(file);
      }
    }
  }
}
for (const [name, files] of missing) console.log(name, '<-', [...files].slice(0, 3).join(', '));
console.log('---缺失导出共', missing.size, '个；bridge 导出', exported.size, '个');
