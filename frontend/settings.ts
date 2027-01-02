import { readFileSync, readdirSync, statSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseAst } from 'vite'
import type { Plugin } from 'vite'

/**
 * The index behind the search of the control panel: every setting, with the page it is in and the way to get there.
 *
 * Nobody writes it: it is read from the code at every build. Starting from the pages in src/manage.tsx, this follows the
 * components as React would and takes note of what has a name (the fields, the switches, the sections, the windows…), of
 * what hides it (a tab, a window with the button that opens it, a switch that is off) and of who may see it. Only the ids
 * of the texts go in the index: the words are in the language file that is already there. src/lib/find.ts reads it.
 *
 *   ./fe.sh npm run settings             how many there are, and what stays outside
 *   ./fe.sh npm run settings -- list     all of them
 */
const src = fileURLToPath(new URL('src', import.meta.url))
type Node = any

// ---------------------------------------------------------------- the files

interface Module {
  file: string
  top: Scope
  exports: Map<string, Node>
}
type Bind = { node: Node; scope: Scope } | { state: State } | { setter: State } | { from: string; name: string } | { lazy: Node; name: string; scope: Scope } | { none: true }
/** What a component keeps in mind (useState), with the buttons that change it. */
interface State {
  on: unknown // how it begins
  buttons: { arg: unknown; ctx: Ctx; steps: Step[]; row: boolean }[] // arg: what the button puts there, or the pieces of an object that are known
  hints: { arg: unknown; id: string }[] // the buttons that change it and do something else too: nobody presses them but who is looking
}
class Scope {
  vars = new Map<string, Bind>()
  names = new Map<string, string[]>() // 'f.enable_requests' → the setting that changes it
  mod: Module
  up?: Scope
  constructor(mod: Module, up?: Scope) {
    this.mod = mod
    this.up = up
  }
  get(name: string): Bind | undefined {
    return this.vars.get(name) ?? this.up?.get(name)
  }
  named(key: string): string[] | undefined {
    return this.names.get(key) ?? this.up?.named(key)
  }
}

const isFile = (p: string) => statSync(p, { throwIfNoEntry: false })?.isFile()
const locate = (from: string, name: string) => {
  const p = name.startsWith('@/') ? join(src, name.slice(2)) : name.startsWith('.') ? join(dirname(from), name) : ''
  return p ? ['.tsx', '.ts', '/index.tsx', '/index.ts'].map((x) => p + x).find(isFile) : undefined
}
const mods = new Map<string, Module>()
function read(file: string): Module {
  const old = mods.get(file)
  if (old) return old
  const mod = { file, exports: new Map() } as unknown as Module
  mod.top = new Scope(mod)
  mods.set(file, mod)
  for (const s of (parseAst(readFileSync(file, 'utf8'), { lang: file.endsWith('x') ? 'tsx' : 'ts' }) as Node).body) {
    const d = s.type === 'ExportNamedDeclaration' ? s.declaration : s
    if (s.type === 'ImportDeclaration') {
      const to = locate(file, s.source.value)
      for (const x of s.specifiers) mod.top.vars.set(x.local.name, to ? { from: to, name: x.imported?.name ?? 'default' } : { none: true })
    } else if (d) declare(d, mod.top)
  }
  return mod
}

/** Puts in the scope what a statement declares. */
function declare(d: Node, scope: Scope, params?: Record<string, Node>) {
  if (d.type === 'FunctionDeclaration' && d.id) scope.vars.set(d.id.name, { node: d, scope })
  if (d.type !== 'VariableDeclaration') return
  for (const { id, init } of d.declarations) {
    if (!init) continue
    const v = bare(init)
    const call = v.type === 'CallExpression' && v.callee.type === 'Identifier' ? v.callee.name : ''
    if (id.type === 'Identifier') {
      const lazy = ['page', 'later'].includes(call) && constant(v.arguments[1], scope)
      scope.vars.set(id.name, lazy ? { lazy: v.arguments[0], name: lazy as string, scope } : { node: v, scope })
    } else if (id.type === 'ArrayPattern' && call === 'useState') {
      const first = v.arguments[0] && bare(v.arguments[0])
      const state: State = { on: !first || (first.type === 'Identifier' && first.name === 'undefined') ? undefined : first.type === 'Literal' && first.value === null ? null : (constant(first, scope) ?? MAYBE), buttons: [], hints: [] }
      if (id.elements[0]) scope.vars.set(id.elements[0].name, { state })
      if (id.elements[1]) scope.vars.set(id.elements[1].name, { setter: state })
    } else if (id.type === 'ObjectPattern' && call === 'useParams' && params) {
      for (const p of id.properties) scope.vars.set((p.value.left ?? p.value).name, params[p.key.name] ? { node: params[p.key.name], scope } : { none: true })
    } else take(id, v, scope, scope)
  }
}
/** The names a pattern gives to the pieces of a value. */
function take(id: Node, v: Node, from: Scope, scope: Scope) {
  const piece = (object: Node, key: string | number) => ({ type: 'MemberExpression', object, property: { type: 'Literal', value: key }, computed: true })
  if (id.type === 'AssignmentPattern') return take(id.left, v, from, scope)
  if (id.type === 'Identifier') scope.vars.set(id.name, { node: v, scope: from })
  if (id.type === 'ArrayPattern') id.elements.forEach((e: Node, i: number) => e && take(e, piece(v, i), from, scope))
  if (id.type === 'ObjectPattern') for (const p of id.properties) if (p.type !== 'RestElement') take(p.value, piece(v, p.key.name ?? p.key.value), from, scope)
}

const WRAPS = ['ParenthesizedExpression', 'TSAsExpression', 'TSNonNullExpression', 'TSSatisfiesExpression', 'ChainExpression', 'JSXExpressionContainer', 'AwaitExpression']
const bare = (n: Node): Node => (n && WRAPS.includes(n.type) ? bare(n.expression ?? n.argument) : n)
const isFn = (n: Node) => ['ArrowFunctionExpression', 'FunctionExpression', 'FunctionDeclaration'].includes(n?.type)
const isJsx = (n: Node) => n?.type === 'JSXElement' || n?.type === 'JSXFragment'
const MAYBE = Symbol('not known')

/** The function a name stands for, wherever it is written. */
function functionOf(n: Node, scope: Scope, deep = 0): { node: Node; scope: Scope } | undefined {
  n = bare(n)
  if (!n || deep > 8) return
  if (isFn(n)) return { node: n, scope }
  if (n.type === 'JSXIdentifier' || n.type === 'Identifier') {
    const b = scope.get(n.name)
    if (!b) return
    if ('node' in b) {
      const f = functionOf(b.node, b.scope, deep + 1)
      if (f || bare(b.node).type !== 'MemberExpression') return f
      for (const v of values(b.node, b.scope)) if (isFn(v.node)) return v // a component kept in a list
    }
    if ('from' in b) return named(b.from, b.name)
    if ('lazy' in b) {
      const load = functionOf(b.lazy, b.scope)
      const file = load && locate(load.scope.mod.file, findImport(load.node))
      return file ? named(file, b.name) : undefined
    }
  }
  if (n.type === 'CallExpression' && ['useCallback', 'memo', 'forwardRef'].includes(n.callee.name)) return functionOf(n.arguments[0], scope, deep + 1)
}
const named = (file: string, name: string) => functionOf({ type: 'Identifier', name }, read(file).top)
function findImport(n: Node): string {
  if (!n || typeof n !== 'object') return ''
  if (n.type === 'ImportExpression') return n.source.value
  for (const k in n) if (k !== 'type') for (const x of [n[k]].flat()) if (x && typeof x === 'object') { const r = findImport(x); if (r) return r }
  return ''
}

// ---------------------------------------------------------------- what an expression is worth, as far as it can be known

interface Value {
  node: Node
  scope: Scope
  need?: Need
}
/** All the things an expression can be. What is not known stays as it is written. */
function values(n: Node, scope: Scope, deep = 0): Value[] {
  n = bare(n)
  const self = [{ node: n, scope }]
  if (!n || deep > 14) return self
  const again = (x: Node, s = scope) => values(x, s, deep + 1)
  switch (n.type) {
    case 'Identifier': {
      const b = scope.get(n.name)
      if (b && 'from' in b) {
        const m = read(b.from)
        const x = m.top.vars.get(b.name)
        return x && 'node' in x ? again(x.node, x.scope) : self
      }
      return b && 'node' in b && b.node !== n ? again(b.node, b.scope) : self
    }
    case 'ConditionalExpression': {
      const c = constant(n.test, scope)
      return c !== undefined ? again(c ? n.consequent : n.alternate) : [...again(n.consequent), ...again(n.alternate)]
    }
    case 'LogicalExpression': {
      if (n.operator !== '&&') return [...again(n.left), ...again(n.right)]
      const need = perms(n.left, scope)
      return again(n.right).map((v) => ({ ...v, need: both(v.need, need) }))
    }
    case 'MemberExpression': {
      const key = n.computed ? constant(n.property, scope) : n.property.name
      const out: Value[] = []
      for (const o of again(n.object)) {
        if (o.node?.type === 'ArrayExpression') {
          const all = o.node.elements.filter((e: Node) => e && e.type !== 'SpreadElement')
          const at = typeof key === 'number' ? [all[key]].filter(Boolean) : key === undefined ? all : []
          out.push(...at.flatMap((e: Node) => again(e, o.scope)))
        } else if (o.node?.type === 'ObjectExpression') {
          const all = o.node.properties.filter((p: Node) => p.type === 'Property')
          const at = key === undefined || key === MAYBE ? all : all.filter((p: Node) => String(p.key.name ?? p.key.value) === String(key))
          out.push(...at.flatMap((p: Node) => again(p.value, o.scope)))
        }
      }
      return out.length ? out : self
    }
    case 'CallExpression': {
      const m = n.callee.type === 'MemberExpression' && !n.callee.computed ? n.callee.property.name : ''
      if (m === 'entries' && n.callee.object.name === 'Object')
        return again(n.arguments[0]).map((o) =>
          o.node?.type !== 'ObjectExpression' ? { node: n, scope } : { scope: o.scope, node: { type: 'ArrayExpression', elements: o.node.properties.filter((p: Node) => p.type === 'Property').map((p: Node) => ({ type: 'ArrayExpression', elements: [{ type: 'Literal', value: p.key.name ?? p.key.value }, p.value] })) } },
        )
      if (['filter', 'sort', 'toSorted', 'slice', 'concat'].includes(m)) return again(n.callee.object)
      if (m === 'map') {
        const list = items(n.callee.object, scope)
        const cb = functionOf(n.arguments[0], scope)
        if (!list || !cb) return self
        const elements = list.flatMap((x) => results(cb, [x]).map((r) => ({ ...r, need: both(x.need, r.need) })))
        return [{ node: { type: 'ArrayExpression', known: elements, elements: elements.map((e) => e.node) }, scope }]
      }
      const f = n.callee.type === 'Identifier' ? functionOf(n.callee, scope) : undefined
      if (f && /^use[A-Z]/.test(n.callee.name) && f.scope.mod.file.startsWith(src)) { // what a hook gives back: always the same one, with what it keeps in mind
        const r = hooks.get(n) ?? results(f, n.arguments.map((node: Node) => ({ node, scope })))
        hooks.set(n, r)
        return r.length === 1 ? r : self
      }
      return f && f.node.type !== 'FunctionDeclaration' && f.node.body.type !== 'BlockStatement' && n.callee.name !== 't' ? results(f, n.arguments.map((node: Node) => ({ node, scope }))).flatMap((r) => again(r.node, r.scope)) : self
    }
    case 'TemplateLiteral': {
      const c = constant(n, scope)
      return c === undefined ? self : [{ node: { type: 'Literal', value: c }, scope }]
    }
  }
  return self
}
const hooks = new Map<Node, Value[]>()
/** The pieces of a list, when they are written in the code. */
function items(n: Node, scope: Scope): Value[] | undefined {
  const all = values(n, scope)
  if (!all.length || all.some((v) => v.node?.type !== 'ArrayExpression')) return
  return all.flatMap((v) => v.node.known ?? v.node.elements.filter((e: Node) => e && e.type !== 'SpreadElement').map((node: Node) => ({ node, scope: v.scope, need: shown(node, v.scope) })))
}
/** { id: 'sound', label: …, show: s.can('profile') }: who may see it. */
const shown = (n: Node, scope: Scope): Need | undefined => {
  const p = bare(n)?.type === 'ObjectExpression' && bare(n).properties.find((x: Node) => x.key?.name === 'show')
  return p ? perms(p.value, scope) : undefined
}
/** What a short function gives back. */
function results(f: { node: Node; scope: Scope }, args: Value[]): Value[] {
  const scope = new Scope(f.scope.mod, f.scope)
  f.node.params.forEach((p: Node, i: number) => (args[i] ? take(p, args[i].node, args[i].scope, scope) : 0))
  if (f.node.body.type !== 'BlockStatement') return [{ node: bare(f.node.body), scope }]
  const out: Value[] = []
  for (const s of f.node.body.body) {
    declare(s, scope)
    if (s.type === 'ReturnStatement' && s.argument) out.push({ node: bare(s.argument), scope })
  }
  return out
}

/** A value that does not depend on anything, or undefined. */
function constant(n: Node, scope: Scope, deep = 0): any {
  n = bare(n)
  if (!n || deep > 10) return
  const c = (x: Node, s = scope) => constant(x, s, deep + 1)
  switch (n.type) {
    case 'Literal':
      return n.value
    case 'TemplateLiteral': {
      const parts = n.expressions.map((e: Node) => c(e))
      return parts.includes(undefined) ? undefined : n.quasis.map((q: Node, i: number) => q.value.cooked + (parts[i] ?? '')).join('')
    }
    case 'UnaryExpression': {
      const x = c(n.argument)
      return x === undefined ? undefined : n.operator === '!' ? !x : n.operator === '-' ? -x : undefined
    }
    case 'BinaryExpression': {
      const [a, b] = [c(n.left), c(n.right)]
      if (a === undefined || b === undefined) return
      return n.operator === '===' ? a === b : n.operator === '!==' ? a !== b : n.operator === '+' ? a + b : undefined
    }
    case 'LogicalExpression': {
      const [a, b] = [c(n.left), c(n.right)]
      if (n.operator === '&&') return a !== undefined && !a ? a : b !== undefined && !b ? b : a === undefined ? undefined : b
      return n.operator === '||' ? (a ? a : a === undefined ? undefined : b) : a
    }
    case 'ConditionalExpression': {
      const t = c(n.test)
      return t === undefined ? undefined : c(t ? n.consequent : n.alternate)
    }
    case 'Identifier':
    case 'MemberExpression': {
      const v = values(n, scope, deep + 4)
      return v.length === 1 && v[0].node !== n && v[0].node?.type === 'Literal' ? v[0].node.value : undefined
    }
    case 'CallExpression': {
      // s.link('audio'), and the short functions made with it
      if (n.callee.type === 'MemberExpression' && n.callee.property.name === 'link') return n.arguments.length ? c(n.arguments[0]) : ''
      const m = n.callee.type === 'MemberExpression' ? n.callee.property.name : ''
      if (m === 'includes' || m === 'some') {
        const list = items(n.callee.object, scope)
        const cb = m === 'some' && functionOf(n.arguments[0], scope)
        const has = list?.map((x) => (cb ? results(cb, [x]).map((r) => c(r.node, r.scope))[0] : [c(x.node, x.scope), c(n.arguments[0])]))
        if (!has || has.flat().includes(undefined)) return
        return has.some((x) => (Array.isArray(x) ? x[0] === x[1] : x))
      }
      const f = n.callee.type === 'Identifier' && n.callee.name !== 't' ? functionOf(n.callee, scope) : undefined
      if (!f || f.node.body.type === 'BlockStatement') return
      const r = results(f, n.arguments.map((node: Node) => ({ node, scope })))
      return c(r[0].node, r[0].scope)
    }
  }
}

/** Where a link goes, without what comes after "?". */
function address(n: Node, scope: Scope, deep = 0): string | undefined {
  n = bare(n)
  if (!n || deep > 5) return
  const c = constant(n, scope)
  let out: string | undefined = typeof c === 'string' ? c : undefined
  if (out === undefined && n.type === 'BinaryExpression') out = address(n.left, scope, deep + 1)
  if (out === undefined && n.type === 'TemplateLiteral') {
    out = n.quasis[0].value.cooked
    for (let i = 0; i < n.expressions.length && !out!.includes('?'); i++) {
      const x = address(n.expressions[i], scope, deep + 1)
      if (x === undefined) return
      out += x + n.quasis[i + 1].value.cooked
    }
  }
  if (out === undefined && n.type === 'CallExpression') {
    const f = n.callee.type === 'Identifier' ? functionOf(n.callee, scope) : undefined
    const r = f && f.node.body.type !== 'BlockStatement' && results(f, n.arguments.map((node: Node) => ({ node, scope })))[0]
    out = r ? address(r.node, r.scope, deep + 1) : undefined
  }
  out = out?.split('?')[0]
  return out?.endsWith('/') ? undefined : out
}

// ---------------------------------------------------------------- who may see it

/** All of these, each one with any of its permissions: [['profile'], ['admin']]. 'g:' are those on the whole server. */
type Need = string[][]
const both = (a?: Need, b?: Need | null): Need | undefined => (a?.length || b?.length ? [...new Map([...(a ?? []), ...(b ?? [])].map((x) => [x.join(), x])).values()] : undefined)
function perms(n: Node, scope: Scope, deep = 0): Need | undefined {
  n = bare(n)
  if (!n || deep > 8) return
  if (n.type === 'UnaryExpression' && n.operator === '!' && bare(n.argument).type === 'UnaryExpression') return perms(bare(n.argument).argument, scope, deep + 1)
  if (n.type === 'LogicalExpression') {
    const [a, b] = [perms(n.left, scope, deep + 1), perms(n.right, scope, deep + 1)]
    if (n.operator === '&&') return a && b ? both(a, b) : undefined
    return a?.length === 1 && b?.length === 1 ? [[...new Set([...a[0], ...b[0]])]] : undefined
  }
  if (n.type === 'CallExpression') {
    const m = n.callee.property?.name
    const arg = constant(n.arguments[0], scope)
    if (m === 'can' && arg) return [[arg]]
    if (m === 'includes' && arg && bare(n.callee.object).property?.name === 'global') return [['g:' + arg]]
    const f = n.callee.type === 'Identifier' ? functionOf(n.callee, scope) : undefined
    if (f && f.node.body.type !== 'BlockStatement') {
      const r = results(f, n.arguments.map((node: Node) => ({ node, scope })))[0]
      return perms(r.node, r.scope, deep + 1)
    }
  }
  if (n.type === 'MemberExpression' && n.property.name === 'is_admin') return [['admin']]
  if (n.type === 'Identifier') {
    const b = scope.get(n.name)
    if (b && 'node' in b && b.node !== n) return perms(b.node, b.scope, deep + 1)
  }
}

// ---------------------------------------------------------------- the names

/** The ids of the texts an expression can be. A name that is the same in every language begins with "=". */
function textsOf(n: Node, scope: Scope, deep = 0): string[] {
  n = bare(n)
  if (!n || deep > 6) return []
  const more = (x: Node, s = scope) => textsOf(x, s, deep + 1)
  const one = (l: string[]) => [...new Set(l)]
  if (n.type === 'Literal') return typeof n.value === 'string' && /\p{L}{2}/u.test(n.value) ? ['=' + n.value] : []
  if (n.type === 'JSXText') return /\p{L}{2}/u.test(n.value) ? ['=' + n.value.trim()] : []
  if (isJsx(n)) return /sr-only/.test(constant(attr(n, 'className'), scope) ?? '') ? [] : one(n.children.flatMap((x: Node) => more(x)))
  if (n.type === 'CallExpression' && n.callee.name === 't') {
    const ids = values(n.arguments[0], scope).map((v) => v.node?.value)
    return one(ids.filter((x) => typeof x === 'string'))
  }
  if (n.type === 'TemplateLiteral') return []
  const all = values(n, scope)
  return one(all.flatMap((v) => (v.node === n ? [] : more(v.node, v.scope))))
}
const attr = (el: Node, name: string) => el.openingElement?.attributes.find((a: Node) => a.name?.name === name)?.value
const tagOf = (el: Node): string => el.openingElement?.name.name ?? ''

// ---------------------------------------------------------------- the walk

/** What to press before the setting is there: a button, or a voice in the menu of a button. */
type Step = string[]
interface Ctx {
  path: string[]
  steps: Step[]
  need?: Need
  /** It is there only sometimes. */
  maybe?: boolean
  /** The settings that make it appear. */
  by?: { key: string; scope: Scope }[]
  /** It is in a row of a list that comes from the server. */
  row?: boolean
  wait?: { state: State; ok: (x: unknown) => boolean }[]
}
export interface Entry {
  page: string
  id: string
  kind: 'page' | 'title' | 'set'
  path: string[]
  steps: Step[]
  need?: Need
  help: string[]
  maybe?: boolean
  by: string[]
  inside?: boolean // one has to open one of the things in the list
  at: string
}
interface Found extends Omit<Entry, 'steps'> {
  ctx: Ctx
  node: Node
}

const UI = join(src, 'ui', 'index.tsx')
/** The names of what is in ui/index.tsx: there the walk stops. */
const shared = (name: string, scope: Scope) => {
  const b = scope.get(name)
  return b && 'from' in b && b.from === UI ? b.name : ''
}
const seen = new Set<Node>()

class Walk {
  out: Found[] = []
  tabs: { to: string; id: string; need?: Need }[] = []
  title: string[] = []
  links: { to: string; id: string; need?: Need }[] = []
  stack: Node[] = []
  page: string
  params: Record<string, Node>
  constructor(page: string, params: Record<string, Node>) {
    this.page = page
    this.params = params
  }

  enter(f: { node: Node; scope: Scope }, ctx: Ctx, props?: { el: Node; scope: Scope }) {
    if (this.stack.includes(f.node) || this.stack.length > 14) return
    this.stack.push(f.node)
    const scope = new Scope(f.scope.mod, f.scope)
    const p = f.node.params[0] && (f.node.params[0].left ?? f.node.params[0])
    if (p && props) {
      const given = new Map<string, Node>(props.el.openingElement.attributes.filter((a: Node) => a.name).map((a: Node) => [a.name.name, a.value ?? { type: 'Literal', value: true }]))
      const inner = props.el.children.filter((x: Node) => x.type !== 'JSXText' || x.value.trim())
      if (inner.length) given.set('children', inner.length === 1 && isFn(bare(inner[0])) ? bare(inner[0]) : { type: 'JSXFragment', children: inner }) // a function waits for the data
      if (p.type === 'ObjectPattern')
        for (const x of p.properties) {
          if (x.type === 'RestElement') continue
          const v = given.get(x.key.name)
          const to = x.value.left ?? x.value
          if (v && to.type === 'Identifier') scope.vars.set(to.name, { node: v, scope: props.scope })
          else if (to.type === 'Identifier') scope.vars.set(to.name, x.value.right ? { node: x.value.right, scope } : { node: { type: 'Literal', value: null }, scope })
        }
      else if (p.type === 'Identifier')
        scope.vars.set(p.name, { scope: props.scope, node: { type: 'ObjectExpression', properties: [...given].map(([k, value]) => ({ type: 'Property', key: { name: k }, value })) } })
    }
    if (f.node.body.type !== 'BlockStatement') this.expr(f.node.body, scope, ctx)
    else this.block(f.node.body.body, scope, ctx)
    this.stack.pop()
  }

  block(body: Node[], scope: Scope, ctx: Ctx | null) {
    for (const s of body) declare(s, scope, this.params)
    for (const s of body) {
      if (!ctx) return
      if (s.type === 'ReturnStatement') return void (s.argument && this.expr(s.argument, scope, ctx))
      if (s.type === 'IfStatement') {
        const yes = this.when(s.test, scope, true, ctx)
        if (yes) this.block(s.consequent.type === 'BlockStatement' ? s.consequent.body : [s.consequent], new Scope(scope.mod, scope), yes)
        const leaves = (x: Node): boolean => x.type === 'ReturnStatement' || (x.type === 'BlockStatement' && x.body.some(leaves))
        if (leaves(s.consequent)) ctx = this.when(s.test, scope, false, ctx)
      }
    }
  }

  /** What changes under a condition. null: it never happens. */
  when(n: Node, scope: Scope, yes: boolean, ctx: Ctx): Ctx | null {
    n = bare(n)
    const c = constant(n, scope)
    if (c !== undefined && typeof c !== 'symbol') return !!c === yes ? ctx : null
    if (n.type === 'UnaryExpression' && n.operator === '!') return this.when(n.argument, scope, !yes, ctx)
    const need = perms(n, scope)
    if (need) return yes ? { ...ctx, need: both(ctx.need, need) } : { ...ctx, maybe: true }
    if (n.type === 'LogicalExpression' && (n.operator === '&&') === yes) {
      const a = this.when(n.left, scope, yes, ctx)
      return a && this.when(n.right, scope, yes, a)
    }
    if (n.type === 'Identifier') {
      const b = scope.get(n.name)
      if (b && 'node' in b && b.node !== n) return this.when(b.node, b.scope, yes, ctx)
    }
    // Only until the data comes.
    if (n.type === 'MemberExpression' && ['data', 'ready', 'isLoading', 'error', 'isPending'].includes(n.property.name)) return ctx
    const on = onState(n, scope)
    if (on) {
      const ok = yes ? on.ok : (x: unknown) => !on.ok(x)
      return on.state.on !== MAYBE && ok(on.state.on) ? ctx : { ...ctx, wait: [...(ctx.wait ?? []), { state: on.state, ok }] }
    }
    return { ...ctx, maybe: true, by: [...(ctx.by ?? []), ...keysOf(n, scope).map((key) => ({ key, scope }))] }
  }

  expr(n: Node, scope: Scope, ctx: Ctx, deep = 0) {
    n = bare(n)
    if (!n || deep > 40) return
    if (Array.isArray(n)) return n.forEach((x) => this.expr(x, scope, ctx, deep + 1))
    const go = (x: Node, c: Ctx | null = ctx, s = scope) => c && this.expr(x, s, c, deep + 1)
    switch (n.type) {
      case 'JSXFragment':
        return n.children.forEach((x: Node) => go(x))
      case 'JSXElement':
        return this.element(n, scope, ctx, deep)
      case 'ConditionalExpression':
        go(n.consequent, this.when(n.test, scope, true, ctx))
        return go(n.alternate, this.when(n.test, scope, false, ctx))
      case 'LogicalExpression':
        if (n.operator === '&&') return go(n.right, this.when(n.left, scope, true, ctx))
        go(n.left)
        return go(n.right)
      case 'ArrayExpression':
        return n.elements.forEach((x: Node) => x && go(x))
      case 'Identifier': {
        const b = scope.get(n.name)
        return b && 'node' in b && b.node !== n && !isFn(b.node) ? go(b.node, ctx, b.scope) : undefined
      }
      case 'MemberExpression':
        return values(n, scope).forEach((v) => v.node !== n && (isJsx(v.node) || v.node?.type === 'ConditionalExpression') && go(v.node, ctx, v.scope))
      case 'CallExpression': {
        const m = n.callee.type === 'MemberExpression' ? n.callee.property.name : ''
        if (m === 'map' || m === 'flatMap') {
          const cb = functionOf(n.arguments[0], scope)
          if (!cb) return
          const list = items(n.callee.object, scope)
          const each = (args: Value[], c: Ctx) => {
            const s = new Scope(cb.scope.mod, cb.scope)
            cb.node.params.forEach((p: Node, i: number) => (args[i] ? take(p, args[i].node, args[i].scope, s) : hide(p, s)))
            if (cb.node.body.type !== 'BlockStatement') this.expr(cb.node.body, s, c, deep + 1)
            else this.block(cb.node.body.body, s, c)
          }
          return list ? list.forEach((x) => each([x], x.need ? { ...ctx, need: both(ctx.need, x.need) } : ctx)) : each([], { ...ctx, row: true })
        }
        // children(data), and the small functions that draw a piece of the page
        const f = functionOf(n.callee, scope)
        if (f && f.scope.mod.file.endsWith('.tsx') && n.callee.type === 'Identifier') {
          if (this.stack.includes(f.node) || this.stack.length > 14) return
          this.stack.push(f.node)
          const s = new Scope(f.scope.mod, f.scope)
          f.node.params.forEach((p: Node, i: number) => (n.arguments[i] ? take(p, n.arguments[i], scope, s) : hide(p, s)))
          if (f.node.body.type !== 'BlockStatement') this.expr(f.node.body, s, ctx, deep + 1)
          else this.block(f.node.body.body, s, ctx)
          this.stack.pop()
        }
        return
      }
      case 'ArrowFunctionExpression':
      case 'FunctionExpression': { // given to a component that calls it with the data
        const s = new Scope(scope.mod, scope)
        n.params.forEach((p: Node) => hide(p, s))
        return n.body.type !== 'BlockStatement' ? this.expr(n.body, s, ctx, deep + 1) : this.block(n.body.body, s, ctx)
      }
    }
  }

  note(ids: string[], kind: Entry['kind'], n: Node, scope: Scope, ctx: Ctx, help: string[] = []) {
    seen.add(n)
    const at = `${relative(src, scope.mod.file).replaceAll('\\', '/')}:${n.start}`
    for (const id of ids) {
      const others = ids.filter((x) => x !== id)
      this.out.push({ page: this.page, id, kind, path: ctx.path, ctx: others.length ? { ...ctx, maybe: true } : ctx, need: ctx.need, help, maybe: ctx.maybe || others.length > 0, by: others, at, node: n })
    }
  }

  element(el: Node, scope: Scope, ctx: Ctx, deep: number) {
    const tag = tagOf(el)
    const name = shared(tag, scope)
    const text = (a: string) => textsOf(attr(el, a), scope)
    const inner = (c: Ctx | null = ctx, s = scope) => c && el.children.forEach((x: Node) => this.expr(x, s, c, deep + 1))
    const attrs = (c: Ctx, ...skip: string[]) => {
      for (const a of el.openingElement.attributes) if (a.value && !skip.includes(a.name?.name) && !/^on[A-Z]/.test(a.name?.name ?? '')) this.expr(a.value, scope, c, deep + 1)
    }
    const into = (ids: string[], more: Partial<Ctx> = {}): Ctx => ({ ...ctx, ...more, path: ids.length === 1 ? [...ctx.path, ids[0]] : ctx.path })
    switch (name) {
      case 'Page':
        if (!this.title.length) this.title = text('title')
        attrs(ctx, 'title')
        return inner()
      case 'Section':
      case 'Panel':
      case 'Fold': {
        const ids = text('title')
        this.note(ids, 'title', el, scope, ctx, text('intro'))
        const c = into(ids)
        attrs(c, 'title')
        return inner(c)
      }
      case 'Dialog':
      case 'FormDialog': {
        let ids = text('title')
        const open = attr(el, 'open')
        const c = open ? this.when(open, scope, true, ctx) : ctx
        if (!c) return
        // "Edit" and "New" share a window: it is the new one that opens from the page.
        if (ids.length > 1) {
          const ways = reach(c).steps.at(-1)
          ids = ids.filter((x) => x === ways?.at(-1)).concat(ids.at(-1)!).slice(0, 1)
        }
        this.note(ids, 'title', el, scope, c)

        const d = { ...c, path: ids.length === 1 ? [...c.path, ids[0]] : c.path }
        attrs(d, 'title', 'open')
        return inner(d)
      }
      case 'Field': {
        const ids = text('label')
        const child = el.children.find(isJsx)
        for (const k of child ? controls(child, scope) : []) remember(scope, k, ids)
        this.note(ids, 'set', el, scope, ctx, text('help'))
        attrs(ctx, 'label', 'help')
        return inner()
      }
      case 'Switch':
      case 'Checkbox':
      case 'Segmented': {
        const ids = text('label')
        for (const k of controls(el, scope)) remember(scope, k, ids)
        const st = stateOf(attr(el, 'value'), scope)
        if (name === 'Segmented' && st && pure(attr(el, 'onChange'), scope)) for (const o of items(attr(el, 'options'), scope) ?? []) option(o, st, ctx)
        return this.note(ids, 'set', el, scope, ctx, text('help'))
      }
      case 'Choice': {
        const all = items(attr(el, 'options'), scope) ?? []
        const ids = all.map((o) => [textsOf(prop(o.node, 'label'), o.scope), textsOf(prop(o.node, 'help'), o.scope)])
        for (const k of controls(el, scope)) remember(scope, k, ids.flatMap(([x]) => x))
        for (const [x, help] of ids) this.note(x, 'set', el, scope, ctx, help)
        return
      }
      case 'Tabs':
        for (const o of items(attr(el, 'items'), scope) ?? []) {
          const to = address(prop(o.node, 'to'), o.scope)
          const [id] = textsOf(prop(o.node, 'label'), o.scope)
          if (to !== undefined && id) this.tabs.push({ to, id, need: o.need })
        }
        return
      case 'Menu': {
        const [label] = text('label')
        for (const v of (items(attr(el, 'items'), scope) ?? []).flatMap((x) => values(x.node, x.scope).map((y) => ({ ...y, need: both(x.need, y.need) })))) {
          if (v.node?.type !== 'ObjectExpression') continue
          const [id] = textsOf(prop(v.node, 'label'), v.scope)
          if (id) this.button(prop(v.node, 'onClick'), v.scope, v.need ? { ...ctx, need: both(ctx.need, v.need) } : ctx, [label ?? '', id])
        }
        return
      }
      case 'Button':
      case 'IconButton': {
        const [id] = name === 'Button' ? textsOf({ type: 'JSXFragment', children: el.children }, scope) : text('label')
        if (id) this.button(attr(el, 'onClick'), scope, ctx, [id])
        return
      }
    }
    if (attr(el, 'to')) {
      const to = address(attr(el, 'to'), scope)
      const [id] = textsOf({ type: 'JSXFragment', children: el.children }, scope)
      if (to && id) this.links.push({ to: to.startsWith('/') ? to : '/station/:station/' + to, id, need: ctx.need })
    }
    if (name) { // Input, Select, Notice, Table…
      attrs(ctx)
      if (['Input', 'Select', 'Textarea', 'NumberInput', 'SearchInput'].includes(name)) return this.bareInput(el, scope, ctx)
      return inner()
    }
    if (/^[a-z]/.test(tag)) {
      if (tag === 'button') {
        const id = text('aria-label')[0] ?? textsOf({ type: 'JSXFragment', children: el.children }, scope)[0]
        if (id) this.button(attr(el, 'onClick'), scope, ctx, [id])
      }
      if (['h2', 'h3', 'h4', 'summary'].includes(tag)) {
        const ids = textsOf({ type: 'JSXFragment', children: el.children }, scope)
        if (ids.length === 1) this.note(ids, 'title', el, scope, ctx)
      }
      if (['input', 'select', 'textarea'].includes(tag)) this.bareInput(el, scope, ctx)
      attrs(ctx)
      return inner()
    }
    const f = functionOf({ type: 'JSXIdentifier', name: tag }, scope)
    if (f && f.scope.mod.file.startsWith(src)) return this.enter(f, ctx, { el, scope })
    attrs(ctx)
    inner()
  }

  /** A field without a label next to it: its name is only for who listens to the page. */
  bareInput(el: Node, scope: Scope, ctx: Ctx) {
    const ids = textsOf(attr(el, 'aria-label'), scope)
    if (!ids.length || ctx.row || tagOf(el) === 'SearchInput') return
    for (const k of controls(el, scope)) remember(scope, k, ids)
    this.note(ids, 'set', el, scope, ctx)
  }

  button(click: Node, scope: Scope, ctx: Ctx, step: Step) {
    const only = pure(click, scope)
    for (const x of only ?? []) x.state.buttons.push({ arg: x.arg, ctx, steps: [step], row: !!ctx.row })
    if (!only && click && !ctx.row) for (const x of touched(click, scope)) x.state.hints.push({ arg: x.arg, id: step.at(-1)! })
  }
}

const prop = (o: Node, name: string) => bare(o)?.properties?.find((p: Node) => (p.key?.name ?? p.key?.value) === name)?.value
const hide = (p: Node, s: Scope): void => {
  if (!p) return
  if (p.type === 'Identifier') s.vars.set(p.name, { none: true })
  if (p.type === 'AssignmentPattern') hide(p.left, s)
  if (p.type === 'ArrayPattern') p.elements.forEach((x: Node) => hide(x, s))
  if (p.type === 'ObjectPattern') p.properties.forEach((x: Node) => hide(x.value ?? x.argument, s))
}
/** Choosing one of these is only a matter of looking: nothing is saved. */
function option(o: Value, state: State, ctx: Ctx) {
  const value = constant(prop(o.node, 'value'), o.scope)
  const [id] = textsOf(prop(o.node, 'label'), o.scope)
  if (value !== undefined && id) state.buttons.push({ arg: value, ctx, steps: [[id]], row: !!ctx.row })
}

function stateOf(n: Node, scope: Scope, deep = 0): State | undefined {
  n = bare(n)
  if (!n || deep > 8) return
  if (n.type === 'UnaryExpression' && n.operator === '!' && bare(n.argument).type === 'UnaryExpression') return stateOf(bare(n.argument).argument, scope, deep + 1)
  if (n.type !== 'Identifier') return
  const b = scope.get(n.name)
  if (b && 'state' in b) return b.state
  if (b && 'node' in b && b.node !== n) return stateOf(b.node, b.scope, deep + 1)
}
const OBJECT = Symbol('an object')
const isObject = (x: unknown): x is Record<string | symbol, unknown> => !!x && typeof x === 'object' && OBJECT in x
/** A condition on what a component keeps in mind: open, modal === 'move', 'rename' in modal, edit?.kind === 'x'. */
function onState(n: Node, scope: Scope): { state: State; ok: (x: unknown) => boolean } | undefined {
  const own = stateOf(n, scope)
  if (own) return { state: own, ok: (x) => x === MAYBE || !!x }
  if (n.type === 'MemberExpression' && !n.computed) {
    const state = stateOf(n.object, scope)
    return state && { state, ok: (x) => x === MAYBE || (isObject(x) && !!x[n.property.name]) }
  }
  if (n.type === 'CallExpression' && ['includes', 'has'].includes(n.callee.property?.name)) {
    const state = stateOf(n.callee.object, scope)
    const want = constant(n.arguments[0], scope)
    return state && { state, ok: (x) => x === MAYBE || (x !== undefined && x === want) }
  }
  if (n.type !== 'BinaryExpression') return
  const [left, right] = [bare(n.left), bare(n.right)]
  if (n.operator === 'in') {
    const state = stateOf(right, scope)
    return state && { state, ok: (x) => x === MAYBE || (isObject(x) && left.value in x) }
  }
  if (!/^[!=]==?$/.test(n.operator)) return
  const no = n.operator[0] === '!'
  if (left.type === 'UnaryExpression' && left.operator === 'typeof') {
    const state = stateOf(left.argument, scope)
    return state && { state, ok: (x) => x === MAYBE || (isObject(x) === (right.value === 'object')) !== no }
  }
  const want = constant(right, scope)
  const state = stateOf(left, scope)
  if (state) return { state, ok: (x) => x === MAYBE || (want === undefined ? !no : (x === want) !== no) }
  const of = left.type === 'MemberExpression' && !left.computed && stateOf(left.object, scope)
  return of ? { state: of, ok: (x) => x === MAYBE || (isObject(x) && (x[left.property.name] === MAYBE || (x[left.property.name] === want) !== no)) } : undefined
}
/** The states a click changes. null when it does something else too: that button is never pressed for somebody. */
function pure(n: Node, scope: Scope, deep = 0): { state: State; arg: unknown }[] | null {
  n = bare(n)
  if (!n || deep > 8) return null
  const more = (x: Node, s = scope) => pure(x, s, deep + 1)
  const all = (l: Node[]) => l.reduce<{ state: State; arg: unknown }[] | null>((a, x) => { const r = a && more(x); return r ? [...a!, ...r] : null }, [])
  if (isFn(n)) return n.body.type === 'BlockStatement' ? all(n.body.body) : more(n.body)
  if (n.type === 'ExpressionStatement') return more(n.expression)
  if (n.type === 'SequenceExpression') return all(n.expressions)
  if (n.type === 'UnaryExpression' && n.operator === 'void') return more(n.argument)
  if (n.type === 'Identifier') {
    const b = scope.get(n.name)
    if (b && 'setter' in b) return [{ state: b.setter, arg: MAYBE }]
    if (b && 'node' in b && b.node !== n) return more(b.node, b.scope)
  }
  if (n.type === 'CallExpression') {
    if (n.callee.type === 'MemberExpression') return ['stopPropagation', 'preventDefault'].includes(n.callee.property.name) ? [] : null
    const b = n.callee.type === 'Identifier' ? scope.get(n.callee.name) : undefined
    if (b && 'setter' in b) {
      const a = bare(n.arguments[0])
      const c = constant(a, scope)
      const o = a?.type === 'ObjectExpression' && { [OBJECT]: true, ...Object.fromEntries(a.properties.filter((p: Node) => p.type === 'Property').map((p: Node) => [p.key.name ?? p.key.value, constant(p.value, scope) ?? MAYBE])) }
      return [{ state: b.setter, arg: o || (c !== undefined ? c : a?.type === 'Identifier' && a.name === 'undefined' ? undefined : MAYBE) }]
    }
    if (b && 'node' in b) return more(b.node, b.scope)
  }
  return null
}

/** All the states a click changes, whatever else it does. */
function touched(n: Node, scope: Scope, arg: unknown = MAYBE, deep = 0): { state: State; arg: unknown }[] {
  if (!n || typeof n !== 'object' || deep > 3) return []
  const out: { state: State; arg: unknown }[] = []
  if (n.type === 'CallExpression' && n.callee.type === 'Identifier') {
    const b = scope.get(n.callee.name)
    const c = constant(n.arguments[0], scope) ?? arg
    if (b && 'setter' in b) out.push({ state: b.setter, arg: c })
    else if (b && 'node' in b && isFn(b.node)) out.push(...touched(b.node.body, b.scope, c, deep + 1))
  }
  for (const k in n) if (k !== 'type') for (const x of [n[k]].flat()) if (x && typeof x === 'object') out.push(...touched(x, scope, arg, deep))
  return out
}

/** f.flag('x'), f.v.x, x: how a setting and a condition call the same thing. */
function keysOf(n: Node, scope: Scope, out: string[] = []): string[] {
  n = bare(n)
  if (!n) return out
  if (n.type === 'MemberExpression') {
    const root = (x: Node): string => (bare(x).type === 'MemberExpression' ? root(bare(x).object) : (bare(x).name ?? ''))
    if (root(n)) out.push(`${root(n)}.${n.property.name ?? constant(n.property, scope)}`)
  } else if (n.type === 'Identifier') out.push(n.name)
  else if (n.type === 'LogicalExpression' || n.type === 'BinaryExpression') (keysOf(n.left, scope, out), keysOf(n.right, scope, out))
  else if (n.type === 'UnaryExpression') keysOf(n.argument, scope, out)
  else if (n.type === 'CallExpression') {
    if (n.callee.type === 'MemberExpression') keysOf(n.callee.object, scope, out)
    n.arguments.forEach((x: Node) => keysOf(x, scope, out))
  }
  return out
}
function controls(el: Node, scope: Scope): string[] {
  const out: string[] = []
  for (const a of el.openingElement?.attributes ?? []) {
    if (a.type === 'JSXSpreadAttribute' && a.argument.type === 'CallExpression' && a.argument.callee.type === 'MemberExpression') {
      const key = constant(a.argument.arguments[0], scope)
      if (key && a.argument.callee.object.name) out.push(`${a.argument.callee.object.name}.${key}`)
    } else if (['checked', 'value'].includes(a.name?.name) && a.value) keysOf(a.value, scope, out)
  }
  return out
}
const remember = (scope: Scope, key: string, ids: string[]) => ids.length && scope.names.set(key, [...new Set([...(scope.names.get(key) ?? []), ...ids])])

// ---------------------------------------------------------------- the pages

interface Route {
  path: string
  fn: { node: Node; scope: Scope }
}
function routes(): Route[] {
  const m = read(join(src, 'manage.tsx'))
  const out: Route[] = []
  const go = (el: Node, base: string) => {
    if (!isJsx(el)) return
    const p = attr(el, 'path')
    const here = p ? (p.value.startsWith('/') ? p.value : base + '/' + p.value) : base
    const page = tagOf(el) === 'Route' && el.children.every((c: Node) => !isJsx(c)) && bare(attr(el, 'element'))
    const fn = page && functionOf({ type: 'JSXIdentifier', name: tagOf(page) }, m.top)
    if (fn && !fn.scope.mod.file.endsWith('manage.tsx')) out.push({ path: here, fn })
    el.children.forEach((c: Node) => go(c, here))
  }
  const f = functionOf({ type: 'Identifier', name: 'Manage' }, m.top)!
  f.node.body.body.forEach((s: Node) => s.type === 'ReturnStatement' && go(bare(s.argument), ''))
  return out
}
/** The menus at the side: who sees each page, and under which title. */
function menus() {
  const m = read(join(src, 'ui', 'shell.tsx'))
  const out: { to: string; id: string; group: string; need?: Need }[] = []
  for (const [shell, base] of [['StationShell', '/station/:station'], ['SystemShell', '']]) {
    const f = functionOf({ type: 'Identifier', name: shell }, m.top)!
    const scope = new Scope(m, m.top)
    f.node.body.body.forEach((s: Node) => declare(s, scope))
    const go = (n: Node) => {
      if (!n || typeof n !== 'object') return
      if (n.type === 'JSXElement' && tagOf(n) === 'Nav')
        for (const o of items(attr(n, 'items'), scope) ?? []) {
          const to = constant(prop(o.node, 'to'), o.scope)
          out.push({ to: base ? base + (to ? '/' + to : '') : to, id: textsOf(prop(o.node, 'label'), o.scope)[0], group: textsOf(attr(n, 'title'), scope)[0] ?? '', need: o.need })
        }
      else for (const k in n) if (k !== 'type') [n[k]].flat().forEach(go)
    }
    f.node.body.body.forEach(go)
  }
  return out
}

/** Pages with nothing to search for, and why. Any other page must be in the index, or the build stops. */
const OUTSIDE: Record<string, string> = {
  '/login': 'before signing in',
  '/recover': 'before signing in',
  '/setup': 'before signing in',
  '/station/:station/transmission': 'a screen to hang on the wall',
  '/station/:station/keep-order': 'the same things as the listeners’ room, for who sees nothing else',
}

/** What opens without an account: src/app.tsx says so. */
const LISTENERS = [...readFileSync(join(src, 'app.tsx'), 'utf8').matchAll(/import\('\.\/(pages\/[\w-]+)'\)/g)].map((m) => m[1] + '.tsx')

export interface Index {
  pages: { to: string; path: string[]; need?: Need }[]
  entries: (Entry & { in: number })[]
  outside: string[]
  problems: string[]
}
export function build(): Index {
  mods.clear()
  seen.clear()
  hooks.clear()
  const texts = allTexts()
  /** A name that changes every time cannot be looked for. */
  const plain = (id: string) => id[0] === '=' || (typeof texts[id] === 'string' && !/[{<]/.test(texts[id]))
  const menu = menus()
  const problems: string[] = []
  const walks: Walk[] = []
  const views = new Map<string, { id: string; need?: Need }>()
  for (const r of routes()) {
    if (OUTSIDE[r.path]) continue
    const own = r.path.replace(/^\/station\/:station\/?/, '')
    if (/:(?!view\?)/.test(own)) continue // a page of one thing: which one, only who uses it knows
    const walk = (path: string, params: Record<string, Node>) => {
      const w = new Walk(path, params)
      w.enter(r.fn, { path: [], steps: [] })
      for (const t of w.tabs) {
        const to = t.to.startsWith('/') ? t.to : '/station/:station' + (t.to ? '/' + t.to : '')
        if (!views.has(to)) views.set(to, t)
      }
      return w
    }
    if (!r.path.endsWith('/:view?')) {
      walks.push(walk(r.path, {}))
      continue
    }
    const base = r.path.slice(0, -7)
    const f = walk(base, {})
    const tabs = [...new Set(f.tabs.map((t) => (t.to.startsWith('/') ? t.to : '/station/:station/' + t.to)))].filter((x) => x === base || x.startsWith(base + '/'))
    if (!tabs.length) problems.push(`${base}: it has more than one view, but no tabs were found`)
    const first = defaultView(r.fn.node)
    for (const to of tabs) walks.push(walk(to, { view: { type: 'Literal', value: to.slice(base.length + 1) || first } }))
  }
  const pages: Index['pages'] = []
  const all: (Entry & { in: number; node: Node; order: number })[] = []
  walks.forEach((w) => {
    const voice = (page: string) => menu.filter((m) => page === m.to || page.startsWith(m.to + '/')).sort((a, b) => b.to.length - a.to.length)[0]
    const at = voice(w.page)
    if (!at) return void problems.push(`${w.page}: it is not under any voice of the menu`)
    const tab = views.get(w.page)
    const from = walks.find((x) => x.links.some((l) => l.to === w.page) && x.page !== w.page)
    const link = from?.links.find((l) => l.to === w.page && plain(l.id))
    const last = tab?.id ?? w.title.find(plain) ?? link?.id
    const home = at.to !== w.page && at.to === '/station/:station' // not in the menu: it is under the page with a link to it
    const over = home && from ? voice(from.page) : undefined
    const path = (home ? [over?.group, over?.id, last] : [at.group, at.id, (at.to !== w.page || tab) && last !== at.id ? last : '']).filter((x): x is string => !!x)
    if (at.to !== w.page && !last) problems.push(`${w.page}: it has no title`)
    const need = both(home ? both(over?.need, link?.need) : at.need, tab?.need)
    const n = pages.push({ to: w.page, path: path.slice(0, -1), need }) - 1
    const order = menu.indexOf(at) + (at.to === '/station/:station' || at.to.endsWith('/board') ? 100 : 0)
    all.push({ in: n, page: w.page, id: path.at(-1)!, kind: 'page', path: [], steps: [], help: [], by: [], at: '', node: {}, order })
    for (const { ctx, node, ...e } of w.out) {
      if (!plain(e.id)) continue
      const way = reach(ctx)
      if (way.after && /^(Form)?Dialog$/.test(tagOf(node))) continue
      const by = [...[...e.by, ...(ctx.by ?? []).flatMap((x) => x.scope.named(x.key) ?? [])].filter((x) => x !== e.id), ...(way.by ?? [])].filter(plain)
      all.push({ ...e, in: n, path: e.path.filter(plain), help: e.help.filter(plain), steps: way.steps, need: both(e.need, way.need), maybe: e.maybe || way.maybe || undefined, inside: way.inside, by: [...new Set(by)], node, order })
    }
  })
  // The same window opens from many pages: one is enough. First where it is always there, then the page
  // of the menu before those inside it, then where it is known what to press or to turn on.
  const best = new Map<string, (typeof all)[number]>()
  const rate = (x: (typeof all)[number]) => (x.inside || x.maybe ? 400 : 0) + (menu.some((m) => m.to === x.page) ? 0 : 200) * Number(!!(x.inside || x.maybe)) + (x.inside ? 40 : x.maybe && !x.by.length && !x.steps.length ? 60 : 0) + x.order + x.steps.length / 10
  for (const x of all) {
    const k = x.at ? `${x.at} ${x.id}` : x.page
    const old = best.get(k)
    if (!old || rate(x) < rate(old)) best.set(k, x)
  }
  // A title with the name of its page is the page.
  const first = [...best.values()].sort((a, b) => a.in - b.in || Number(b.kind === 'page') - Number(a.kind === 'page'))
  const entries = [...new Map(first.reverse().map((x) => [[x.page, x.id, ...x.path].join(), x])).values()].reverse().map(({ node, order, ...e }) => e)
  pages.forEach((p, i) => entries.some((e) => e.in === i && e.kind === 'page') || problems.push(`${p.to}: the page itself is not in the index`))
  return { pages, entries, outside: missed(), problems: [...problems, ...lost()] }
}
const defaultView = (fn: Node): string => {
  for (const s of fn.body.body) for (const d of s.declarations ?? []) if (d.init?.callee?.name === 'useParams') return d.id.properties[0].value.right?.value ?? ''
  return ''
}
/** The buttons to press before it is there. */
function reach(ctx: Ctx, deep = 0): { steps: Step[]; need?: Need; maybe?: boolean; inside?: boolean; by?: string[]; after?: boolean } {
  const by: string[] = []
  let steps: Step[] = []
  let need: Need | undefined
  let maybe = ctx.maybe
  let inside = ctx.row
  let after = false // it only comes when something is done: "Import finished"
  for (const state of new Set(ctx.wait?.map((x) => x.state))) {
    // A button that is there only when this is already open does not open it: it changes what somebody is writing.
    const within = (x: Ctx) => !!x.wait?.some((w) => w.state === state && ctx.wait!.includes(w))
    const good = state.buttons.filter((b) => !within(b.ctx) && ctx.wait!.every((w) => w.state !== state || w.ok(b.arg)))
    const again = (x: (typeof good)[number]) => Number(!!x.ctx.wait?.some((w) => w.state === state)) // it is behind itself: the last resort
    const b = good.sort((x, y) => again(x) - again(y) || Number(x.row) - Number(y.row) || Number(x.arg === MAYBE) - Number(y.arg === MAYBE) || x.steps[0].length - y.steps[0].length)[0]
    if (!b || deep > 4) {
      after ||= !b && !state.on && !state.hints.length && !state.buttons.some((x) => x.arg)
      // Who can press none of the buttons never sees it.
      const some = b || deep > 2 ? undefined : state.buttons.filter((x) => x.arg !== null && x.arg !== false).map((x) => both(x.ctx.need, reach(x.ctx, deep + 1).need))
      if (some?.length && some.every((x) => x?.length)) need = both(need, [[...new Set(some.flatMap((x) => x!.flat()))]])
      by.push(...state.hints.filter((h) => ctx.wait!.every((w) => w.state !== state || w.ok(h.arg))).map((h) => h.id))
      maybe = true
      continue
    }
    if (b.row) inside = true
    const before = reach(b.ctx, deep + 1)
    for (const s of [...before.steps, ...b.steps]) if (!steps.some((x) => x.join() === s.join())) steps = [...steps, s]
    need = both(need, both(before.need, b.ctx.need))
    maybe ||= before.maybe
    inside ||= before.inside
  }
  return { steps: inside ? [] : steps, need, maybe: maybe || inside, inside, by, after }
}

const NAMED = ['Field', 'Switch', 'Checkbox', 'Segmented', 'Choice', 'Section', 'Fold']
const files = () => ['pages', 'ui'].flatMap((d) => readdirSync(join(src, d)).filter((f) => f.endsWith('.tsx')).map((f) => join(src, d, f)))
/** Every setting written in the code. */
function written() {
  const out: { file: string; line: number; node: Node; scope: Scope }[] = []
  for (const file of files()) {
    if (file === UI) continue
    const code = readFileSync(file, 'utf8')
    const scope = read(file).top
    const go = (n: Node) => {
      if (!n || typeof n !== 'object') return
      if (n.type === 'JSXElement' && NAMED.includes(shared(tagOf(n), scope)) && textsOf(attr(n, 'label') ?? attr(n, 'title'), scope).length) out.push({ file, line: code.slice(0, n.start).split('\n').length, node: n, scope })
      for (const k in n) if (k !== 'type' && k !== 'loc') [n[k]].flat().forEach(go)
    }
    for (const b of scope.vars.values()) if ('node' in b) go(b.node)
  }
  return out
}
const missed = () => written().filter((x) => !seen.has(x.node)).map((x) => `${relative(src, x.file).replaceAll('\\', '/')}:${x.line} ${tagOf(x.node)} ${textsOf(attr(x.node, 'label') ?? attr(x.node, 'title'), x.scope).join(' | ')}`)
/** Files with settings of which the walk met none: a page that is not in the index. Those outside the panel, and the pages of one thing, have no place in it. */
function lost() {
  const out = new Set<string>(LISTENERS)
  for (const r of routes()) if (OUTSIDE[r.path] || /:(?!station|view\?)/.test(r.path)) out.add(r.fn.scope.mod.file)
  for (const f of LISTENERS) for (const b of read(join(src, f)).top.vars.values()) if ('from' in b) out.add(b.from) // and what those are made of
  const is = (file: string) => [...out].some((f) => f === file || relative(join(src, f), file) === '')
  const all = new Map<string, boolean>()
  for (const { file, node } of written()) all.set(file, all.get(file) || seen.has(node))
  return [...all].filter(([file, met]) => !met && !is(file)).map(([file]) => `${relative(src, file)}: it has settings, but the search does not find any of them. Is its page in src/manage.tsx? If nobody has to find them, say why in OUTSIDE`)
}

/** The index as it travels: each text and each page one time only, and numbers in their place. Its shape is in src/texts.d.ts. */
function compact(x: Index) {
  const ids: string[] = []
  const at = new Map<string, number>()
  const n = (id: string) => at.get(id) ?? (at.set(id, ids.push(id) - 1), ids.length - 1)
  const needs: Need[] = [[]]
  const who = (w?: Need) => {
    const i = needs.findIndex((y) => JSON.stringify(y) === JSON.stringify(w ?? []))
    return i < 0 ? needs.push(w!) - 1 : i
  }
  const keys = new Set<string>()
  const names = x.entries.map((e) => n(e.id)) // first the names: the English ones are in the same order
  const set = x.entries.map((e, i) => {
    const own = e.id.replace('=', '')
    const key = [own, `${own}.${e.path.at(-1) ?? e.kind}`, ...Array.from({ length: 99 }, (_, j) => `${own}.${j + 2}`)].find((k) => !keys.has(e.page + k))!
    keys.add(e.page + key)
    const out = [e.in, names[i], ['page', 'title', 'set'].indexOf(e.kind), e.path.map(n), who(e.need), e.help.map(n), e.steps.map((s) => s.map((y) => (y ? n(y) : -1))), e.by.map(n), e.inside ? 1 : e.maybe ? 2 : 0, key === own ? 0 : key] as unknown[]
    while (out.length > 4 && (!out.at(-1) || (out.at(-1) as unknown[]).length === 0)) out.pop()
    return out
  })
  return { ids, needs, pages: x.pages.map((p) => [p.to.replace('/station/:station', '~'), p.path.map(n), who(p.need)] as [string, number[], number]), set }
}
/** The names in English too: who has read the guide, or asked a friend, looks for those. */
function english(x: Index) {
  const texts = allTexts()
  return [...new Set(x.entries.map((e) => e.id))].map((id) => (id[0] === '=' ? '' : texts[id]))
}
const allTexts = () => Object.assign({}, ...Object.values(JSON.parse(readFileSync(join(src, '../../locales/en.json'), 'utf8'))).filter((x) => typeof x === 'object')) as Record<string, string>

export function settings(): Plugin {
  const NAME = 'virtual:settings'
  let code = ''
  let index: Index | undefined
  return {
    name: 'settings',
    resolveId: (id) => (id === NAME || id === NAME + '/en' ? '\0' + id : undefined),
    buildStart() {
      code = ''
      index = build()
      if (index.problems.length) throw new Error('The search of the settings: see frontend/settings.ts.\n' + index.problems.join('\n'))
    },
    load(id) {
      if (id === '\0' + NAME + '/en') return `export default JSON.parse(${JSON.stringify(JSON.stringify(english(index ??= build())))})`
      if (id !== '\0' + NAME) return
      return (code ||= `export default JSON.parse(${JSON.stringify(JSON.stringify(compact(index ??= build())))})`)
    },
  }
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const x = build()
  const list = process.argv[2]
  if (list === 'list') for (const e of x.entries) console.log([x.pages[e.in].to.replace('/station/:station', '~'), e.kind, [...x.pages[e.in].path, ...e.path, e.id].join(' > '), e.steps.map((s) => '[' + s.join('/') + ']').join(''), e.maybe ? 'maybe' : '', e.inside ? 'inside' : '', e.by.join('|') && 'by ' + e.by.join('|'), JSON.stringify(both(x.pages[e.in].need, e.need) ?? '')].filter(Boolean).join('  '))
  console.log(`${x.pages.length} pages, ${x.entries.length} names: ${x.entries.filter((e) => e.kind === 'set').length} settings, ${x.entries.filter((e) => e.kind === 'title').length} titles. Behind a button: ${x.entries.filter((e) => e.steps.length).length}. Not always there: ${x.entries.filter((e) => e.maybe).length}, inside the things of a list: ${x.entries.filter((e) => e.inside).length}`)
  console.log(`Outside: ${x.outside.length}`)
  for (const o of x.outside) console.log('  ' + o)
  for (const p of x.problems) console.error('! ' + p)
  process.exit(x.problems.length ? 1 : 0)
}