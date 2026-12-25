// 对比两个 .vue 的 script setup 顶层声明集合差
const fs = require('fs')
const parser = require('@babel/parser')

function topDecls(file) {
  const src = fs.readFileSync(file, 'utf8')
  const m = src.match(/<script[^>]*setup[^>]*>([\s\S]*?)<\/script>/)
  if (!m) throw new Error('no script setup: ' + file)
  const ast = parser.parse(m[1], { sourceType: 'module', plugins: ['jsx'], errorRecovery: true })
  const out = new Map() // name -> line
  function add(n, line) { if (!out.has(n)) out.set(n, line) }
  function pat(p, line) {
    if (p.type === 'Identifier') add(p.name, line)
    else if (p.type === 'ObjectPattern') p.properties.forEach(x => x.type === 'ObjectProperty' ? pat(x.value, line) : x.type === 'RestElement' ? pat(x.argument, line) : 0)
    else if (p.type === 'ArrayPattern') p.elements.forEach(e => e && pat(e, line))
    else if (p.type === 'AssignmentPattern') pat(p.left, line)
    else if (p.type === 'RestElement') pat(p.argument, line)
  }
  for (const node of ast.program.body) {
    if (node.type === 'FunctionDeclaration' && node.id) add(node.id.name, node.loc.start.line)
    else if (node.type === 'ImportDeclaration') node.specifiers.forEach(s => add(s.local.name, node.loc.start.line))
    else if (node.type === 'VariableDeclaration') node.declarations.forEach(d => pat(d.id, node.loc.start.line))
  }
  return out
}

const [a, b] = process.argv.slice(2) // a = ref, b = ours; report: in a, missing in b
const da = topDecls(a), db = topDecls(b)
const miss = []
for (const [n, line] of da) if (!db.has(n)) miss.push(`${n}(ref@${line})`)
console.log(`In REF but missing in OURS (${miss.length}):`)
console.log(miss.join('\n'))
