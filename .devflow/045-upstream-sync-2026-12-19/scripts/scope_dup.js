// 一次性脚本：扫描 .vue script 块中同块作用域内的重声明（含嵌套），宁多勿漏
const fs = require('fs')
const parser = require('@babel/parser')

const file = process.argv[2]
const src = fs.readFileSync(file, 'utf8')
const m = src.match(/<script[^>]*setup[^>]*>([\s\S]*?)<\/script>/)
if (!m) { console.log('(no script setup)'); process.exit(0) }
const code = m[1]
const ast = parser.parse(code, { sourceType: 'module', plugins: ['jsx', 'typescript'], errorRecovery: true })

const issues = []

// 收集某节点直接声明的名字（不递归进子作用域）
function collectNames(node, names) {
  if (!node || typeof node.type !== 'string') return
  switch (node.type) {
    case 'VariableDeclaration':
      for (const d of node.declarations) patNames(d.id, names)
      return
    case 'FunctionDeclaration':
      if (node.id) names.set(node.id.name, node.loc.start.line)
      // 参数属于函数自身作用域，由 walk() 收集，这里不收
      return
    case 'ClassDeclaration':
      if (node.id) names.set(node.id.name, node.loc.start.line)
      return
    case 'ImportDeclaration':
      for (const s of node.specifiers) names.set(s.local.name, node.loc.start.line)
      return
    case 'CatchClause':
      if (node.param) patNames(node.param, names)
      return
  }
  // 其他类型：继续找其中的声明，但不进入会开新作用域的节点
  const scopeTypes = ['Program', 'BlockStatement', 'StaticBlock', 'FunctionDeclaration', 'FunctionExpression', 'ArrowFunctionExpression', 'SwitchStatement', 'CatchClause', 'ForStatement', 'ForOfStatement', 'ForInStatement']
  if (scopeTypes.includes(node.type)) return
  for (const k of Object.keys(node)) {
    if (k === 'loc' || k === 'start' || k === 'end' || k === 'leadingComments' || k === 'trailingComments' || k === 'innerComments' || k === 'extra') continue
    const v = node[k]
    const check = x => {
      if (x && typeof x.type === 'string' && !scopeTypes.includes(x.type)) collectNames(x, names)
    }
    if (Array.isArray(v)) v.forEach(check)
    else if (v && typeof v === 'object') check(v)
  }
}

function patNames(p, names) {
  if (!p) return
  switch (p.type) {
    case 'Identifier': names.set(p.name, p.loc.start.line); return
    case 'ObjectPattern': p.properties.forEach(x => patNames(x.type === 'ObjectProperty' ? x.value : x.argument, names)); return
    case 'ArrayPattern': p.elements.forEach(e => e && patNames(e, names)); return
    case 'AssignmentPattern': patNames(p.left, names); return
    case 'RestElement': patNames(p.argument, names); return
  }
}

// 获取节点的"体"（应作为新作用域遍历的部分）
function bodyNodes(node) {
  switch (node.type) {
    case 'Program': return node.body
    case 'BlockStatement': return node.body
    case 'StaticBlock': return node.body
    case 'FunctionDeclaration': case 'FunctionExpression': case 'ArrowFunctionExpression':
      return node.body.type === 'BlockStatement' ? [node.body] : []
    case 'ForStatement': case 'ForOfStatement': case 'ForInStatement':
      return [node.body]
    case 'SwitchStatement': return node.cases
    case 'CatchClause': return node.body ? [node.body] : []
    default: return null
  }
}

function walk(node, lineBase) {
  if (!node || typeof node.type !== 'string') return
  const bodies = bodyNodes(node)
  if (bodies) {
    // 该节点开新作用域
    const names = new Map()
    // 函数/Catch 参数归属自身作用域
    if (node.type === 'FunctionDeclaration' || node.type === 'FunctionExpression' || node.type === 'ArrowFunctionExpression') {
      for (const p of node.params) patNames(p, names)
    } else if (node.type === 'CatchClause' && node.param) {
      patNames(node.param, names)
    } else if (node.type === 'ForStatement' || node.type === 'ForOfStatement' || node.type === 'ForInStatement') {
      if (node.left && node.left.type === 'VariableDeclaration') node.left.declarations.forEach(d => patNames(d.id, names))
      else if (node.left && node.left.type === 'Identifier') names.set(node.left.name, node.left.loc.start.line)
    }
    for (const b of bodies) {
      if (b.type === 'SwitchCase') {
        // case 里声明的名字归属 switch 作用域
        const caseNames = new Map()
        for (const st of b.consequent) collectNames(st, caseNames)
        for (const [n, l] of caseNames) {
          if (names.has(n) && !issues.some(i => i.name === n && i.line === l + lineBase)) {
            issues.push({ name: n, line: l + lineBase, prev: names.get(n) + lineBase })
          }
          names.set(n, l)
          st && walkIn(st, b.consequent, names, n)
        }
        continue
      }
      const inner = new Map()
      collectNames(b, inner)
      for (const [n, l] of inner) {
        if (names.has(n)) issues.push({ name: n, line: l + lineBase, prev: names.get(n) + lineBase })
        names.set(n, l)
      }
      // 递归子作用域
      walk(b, lineBase)
    }
    return
  }
  // 非作用域节点：继续深入
  for (const k of Object.keys(node)) {
    if (k === 'loc' || k === 'start' || k === 'end' || k === 'leadingComments' || k === 'trailingComments' || k === 'innerComments' || k === 'extra' || k === 'range') continue
    const v = node[k]
    if (Array.isArray(v)) v.forEach(x => walk(x, lineBase))
    else if (v && typeof v.type === 'string') walk(v, lineBase)
  }
}
function walkIn() {}

const bodyLine0 = src.slice(0, m.index + m[0].indexOf('>') + 1).split('\n').length - 1
walk(ast.program, bodyLine0)
if (issues.length) {
  for (const i of issues) console.log(`DUP-IN-SCOPE ${i.name}: line ${i.line} (already at ${i.prev})`)
} else console.log('clean')
