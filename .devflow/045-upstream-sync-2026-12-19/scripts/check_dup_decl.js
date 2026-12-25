// 一次性排查脚本：找出 SFC <script setup> 顶层重复声明（与 vite 报错同口径）
const fs = require('fs')
const path = require('path')
const parser = require('@babel/parser')

const file = process.argv[2]
if (!file) { console.error('usage: node check_dup_decl.js <file.vue>'); process.exit(1) }
const src = fs.readFileSync(path.resolve(file), 'utf8')

// 提取 script 块（支持 setup）
const m = src.match(/<script[^>]*setup[^>]*>([\s\S]*?)<\/script>/)
if (!m) { console.error('no script setup block'); process.exit(1) }
const code = m[1]

const ast = parser.parse(code, { sourceType: 'module', plugins: ['jsx', 'typescript'], errorRecovery: true })
const decls = new Map()

function add(name, kind, line) {
  if (!decls.has(name)) decls.set(name, [])
  decls.get(name).push({ kind, line })
}

for (const node of ast.program.body) {
  const line = node.loc.start.line
  if (node.type === 'FunctionDeclaration') { add(node.id.name, 'function', line); continue }
  if (node.type === 'ImportDeclaration') { 
    for (const s of node.specifiers) add(s.local.name, 'import', line)
    continue
  }
  if (node.type === 'VariableDeclaration') {
    for (const d of node.declarations) collectPattern(d.id, node.kind, line)
    continue
  }
}

function collectPattern(pat, kind, line) {
  if (pat.type === 'Identifier') add(pat.name, kind, line)
  else if (pat.type === 'ObjectPattern') for (const p of pat.properties) {
    if (p.type === 'ObjectProperty') collectPattern(p.value, kind, line)
    else if (p.type === 'RestElement') collectPattern(p.argument, kind, line)
  }
  else if (pat.type === 'ArrayPattern') for (const e of pat.elements) if (e) collectPattern(e, kind, line)
  else if (pat.type === 'AssignmentPattern') collectPattern(pat.left, kind, line)
  else if (pat.type === 'RestElement') collectPattern(pat.argument, kind, line)
}

let dup = 0
for (const [name, list] of decls) {
  if (list.length > 1) {
    dup++
    console.log(`DUP ${name}: ${list.map(x => `${x.kind}@${x.line}`).join(', ')}`)
  }
}
console.log(`\n${dup} duplicate(s) found`)
