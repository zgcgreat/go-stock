// 一次性脚本：对 .vue 中的重复顶层声明，删除与 HEAD 版一致的那份（保留上游新份）
// 用法: node dup_resolver.js <file.vue>
const fs = require('fs')
const path = require('path')
const { execSync } = require('child_process')
const parser = require('@babel/parser')

const file = process.argv[2]
if (!file) { console.error('usage: node dup_resolver.js <file.vue>'); process.exit(1) }

function extractScript(src) {
  const m = src.match(/<script[^>]*setup[^>]*>([\s\S]*?)<\/script>/)
  if (!m) return null
  return { code: m[1], bodyOffset: m.index + m[0].indexOf('>') + 1 }
}

function declIndex(src) {
  const s = extractScript(src)
  if (!s) return new Map()
  const ast = parser.parse(s.code, { sourceType: 'module', plugins: ['jsx', 'typescript'], errorRecovery: true })
  const out = new Map()
  function add(name, node) {
    if (!out.has(name)) out.set(name, [])
    out.get(name).push({ node, text: s.code.slice(node.start, node.end) })
  }
  function pat(p, node) {
    if (p.type === 'Identifier') add(p.name, node)
    else if (p.type === 'ObjectPattern') p.properties.forEach(x => x.type === 'ObjectProperty' ? pat(x.value, node) : 0)
    else if (p.type === 'ArrayPattern') p.elements.forEach(e => e && pat(e, node))
    else if (p.type === 'AssignmentPattern') pat(p.left, node)
  }
  for (const node of ast.program.body) {
    if (node.type === 'FunctionDeclaration' && node.id) add(node.id.name, node)
    else if (node.type === 'ImportDeclaration') node.specifiers.forEach(sp => add(sp.local.name, node))
    else if (node.type === 'VariableDeclaration') node.declarations.forEach(d => pat(d.id, node))
  }
  return out
}

function norm(t) { return t.replace(/\s+/g, ' ').trim() }

const cur = fs.readFileSync(file, 'utf8')
const curIdx = declIndex(cur)
const repoRoot = execSync('git rev-parse --show-toplevel', { encoding: 'utf8' }).trim()
const gitPath = path.relative(repoRoot, path.resolve(file)).replace(/\\/g, '/')
let headSrc = '', upstreamSrc = ''
try { headSrc = execSync(`git show HEAD:${gitPath}`, { encoding: 'utf8', maxBuffer: 50e6 }) } catch (e) {}
try { upstreamSrc = execSync(`git show origin/dev:${gitPath}`, { encoding: 'utf8', maxBuffer: 50e6 }) } catch (e) {}
const headIdx = headSrc ? declIndex(headSrc) : new Map()
const upIdx = upstreamSrc ? declIndex(upstreamSrc) : new Map()

// 收集重复名单（VariableDeclaration 级别去重：同 node 只删一次）
const toDelete = [] // {start,end}
const seen = new Set()
let ambiguous = []
for (const [name, list] of curIdx) {
  if (list.length < 2) continue
  // 只处理 Identifier/Function 声明；解构(ObjectPattern)不可删
  const headText = headIdx.has(name) ? norm(headIdx.get(name)[0].text) : null
  const upText = upIdx.has(name) ? norm(upIdx.get(name)[0].text) : null
  const deletedNodes = new Set()
  for (const item of list) {
    const t = norm(item.text)
    if (headText && t === headText) { toDelete.push(item); deletedNodes.add(item.node); break }
  }
  if (!deletedNodes.size) {
    // 没有 ours 份（可能与 HEAD 不同——Web 补丁版），列出候选人工判断
    ambiguous.push(`${name}: cur x${list.length}, HEAD=${headText ? 'y' : 'n'}, UP=${upText ? 'y' : 'n'}`)
  }
}

if (!toDelete.length) { console.log('nothing to delete (all ambiguous or none)'); if (ambiguous.length) console.log(ambiguous.join('\n')); process.exit(0) }

// 按行删（含前导注释）
const lines = cur.split('\n')
const bodyLine0 = cur.slice(0, extractScript(cur).bodyOffset).split('\n').length - 1
const ranges = toDelete.map(item => {
  let s0 = bodyLine0 + item.node.loc.start.line - 1
  const e0 = bodyLine0 + item.node.loc.end.line
  let s = s0
  while (s - 1 >= 0) {
    const prev = lines[s - 1].trim()
    if (prev.startsWith('//')) s--
    else break
  }
  return [s, e0]
})
ranges.sort((a, b) => b[0] - a[0])
let merged = []
for (const r of ranges) {
  const last = merged[merged.length - 1]
  if (last && r[1] >= last[0]) last[0] = Math.min(last[0], r[0])
  else merged.push([...r])
}
for (const [s, e] of merged) lines.splice(s, e - s)
fs.writeFileSync(file, lines.join('\n'))
console.log(`removed ${toDelete.length} decls (${merged.length} ranges), lines ${cur.split('\n').length} -> ${lines.length}`)
if (ambiguous.length) { console.log('AMBIGUOUS (manual review):'); console.log(ambiguous.join('\n')) }
