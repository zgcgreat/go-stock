// 一次性脚本：从 stock.vue 的 script setup 中删除指定顶层声明（含前导注释）
const fs = require('fs')
const parser = require('@babel/parser')

const file = 'src/components/stock.vue'
const targets = new Set(process.argv.slice(2))
if (!targets.size) { console.error('usage: node remove_decls.js name1 name2 ...'); process.exit(1) }

const src = fs.readFileSync(file, 'utf8')
const m = src.match(/<script[^>]*setup[^>]*>([\s\S]*?)<\/script>/)
if (!m) throw new Error('no script setup')
const scriptStart = m.index + m[0].indexOf('>') + 1 // char offset of script body start
const code = m[1]
const ast = parser.parse(code, { sourceType: 'module', plugins: ['jsx', 'typescript'], errorRecovery: true })

const lines = src.split('\n')
// script body line offset within file (0-based)
const bodyLine0 = src.slice(0, scriptStart).split('\n').length - 1

const ranges = [] // [startLine0, endLine0) 0-based inclusive-exclusive

function maybeDelete(node, name) {
  if (!targets.has(name)) return
  const s0 = bodyLine0 + node.loc.start.line - 1 // 0-based file line of decl start
  const e0 = bodyLine0 + node.loc.end.line       // exclusive end
  // extend upward over leading comments/blank-ish comment lines
  let s = s0
  while (s - 1 >= 0) {
    const prev = lines[s - 1].trim()
    if (prev.startsWith('//') || prev === '') { s--; if (prev === '') break }
    else break
  }
  ranges.push([s, e0])
  targets.delete(name)
  console.log(`will remove ${name}: file lines ${s + 1}-${e0}`)
}

for (const node of ast.program.body) {
  if (node.type === 'FunctionDeclaration' && node.id) { maybeDelete(node, node.id.name); continue }
  if (node.type === 'VariableDeclaration') {
    for (const d of node.declarations) {
      // 只处理 Identifier 声明；ObjectPattern（composable 解构）绝不能删
      if (d.id.type === 'Identifier') maybeDelete(d, d.id.name)
    }
  }
}

if (targets.size) {
  console.error('NOT FOUND (left):', [...targets].join(', '))
  process.exit(2)
}

// merge & delete from bottom up
ranges.sort((a, b) => b[0] - a[0])
let merged = []
for (const r of ranges) {
  const last = merged[merged.length - 1]
  if (last && r[1] >= last[0]) last[0] = Math.min(last[0], r[0])
  else merged.push([...r])
}
for (const [s, e] of merged) lines.splice(s, e - s)
fs.writeFileSync(file, lines.join('\n'))
console.log(`removed ${ranges.length} decls (${merged.length} merged ranges), new total ${lines.length} lines`)
