#!/usr/bin/env node
/**
 * Keeps the files in locales/ in step with the ids used in the code.
 *
 *   ./fe.sh npm run locales                      check every language (this is what CI runs)
 *   ./fe.sh npm run locales -- fix               give every language the same ids and order as en.json
 *   ./fe.sh npm run locales -- prune             the same, after taking away what the code no longer uses
 *   ./fe.sh npm run locales -- new sv Svenska    start a new language
 *
 * To add a text: write its id in the code and the id with the English text in locales/en.json, then run "fix".
 * An empty translation is fine: the fallback language is shown until someone fills it in.
 */
import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve(import.meta.dirname, '..')
const dir = path.join(root, 'locales')

/** Server functions that take the id of a text, with the position of the id among the arguments. The last column: it changes with a number. */
const SERVER = [
  ['i18n\\.(?:Err|Note|Key)', 0],
  ['i18n\\.Keys', -1],
  ['i18n\\.T', 1],
  ['i18n\\.Plural', 2, true],
  ['amount', 0, true],
  ['bad', 0],
  ['(?:a|(?:e|s)\\.app|c\\.App)\\.T', 0],
  ['c\\.Audit', 1],
  ['s\\.handle', 3],
  ['ctl', 1],
  ['open', 2],
  ['does', 1],
  ['h', 3],
  ['on', 2],
  ['pub', 2],
  ['c\\.t', 0],
  ['note', 0],
]

/** What takes the id of a text in Rust. */
const RUST = /(?<![\w.])(?:said!|refuse!|bad|note)\(\s*"([a-z][a-z0-9_]*)"/g
/** The line of an address in Rust: who can use it, and what it does. */
const RUST_ROUTE = /"(?:GET|POST|PUT|DELETE)",[^\n|]*"(?:public|user|super|global:\w+|station:\w+)",\s*"([a-z][a-z0-9_]*)"/g

const walk = (d) => fs.readdirSync(d, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(path.join(d, e.name)) : [path.join(d, e.name)]))

/** String literals of the n-th argument (-1 = all of them) of a call whose opening parenthesis is at `i`. */
function literals(src, i, wanted) {
  const out = []
  let depth = 0
  let arg = 0
  for (; i < src.length; i++) {
    const c = src[i]
    if (c === "'" || c === '"' || c === '`') {
      let s = ''
      const before = src.slice(i - 5, i)
      for (i++; src[i] !== c; i++) {
        if (src[i] === '\\') s += { n: '\n', t: '\t' }[src[++i]] ?? src[i]
        else s += src[i]
      }
      if (depth === 1 && (arg === wanted || wanted < 0) && !/[=!]==? $/.test(before)) out.push(s) // not what is only compared
    } else if ('([{'.includes(c)) depth++
    else if (')]}'.includes(c)) {
      if (!--depth) return out
    } else if (c === ',' && depth === 1 && arg++ === wanted) return out
  }
  return out
}

const read = (code) => JSON.parse(fs.readFileSync(path.join(dir, code + '.json'), 'utf8'))
const sections = (file) => Object.entries(file).filter(([k]) => !k.startsWith('_'))
const flat = (file) => new Map(sections(file).flatMap(([, texts]) => Object.entries(texts)))
const en = read('en')
const english = flat(en)

/** Every id used in the code → true if it changes with a number. */
function used() {
  const found = new Map()
  const web = path.join(root, 'frontend/src')
  for (const f of walk(web).filter((f) => /\.tsx?$/.test(f) && !f.endsWith('i18n.ts'))) {
    const src = fs.readFileSync(f, 'utf8')
    for (const m of src.matchAll(/(?<![\w.$])(t|rich|plural)\(/g)) for (const id of literals(src, m.index + m[1].length, m[1] === 'plural' ? 1 : 0)) found.set(id, m[1] === 'plural')
  }
  for (const f of walk(path.join(root, 'rust/crates')).filter((f) => f.endsWith('.rs') && f.includes(path.sep + 'src' + path.sep))) {
    const src = fs.readFileSync(f, 'utf8').split('#[cfg(test)]\nmod tests')[0].replace(/^\s*\/\/.*$/gm, '')
    for (const r of [RUST, RUST_ROUTE]) for (const m of src.matchAll(r)) found.set(m[1], false)
    // An id can also travel through a variable or a list: any text that is the same as one counts.
    for (const m of src.matchAll(/"([a-z][a-z0-9_]*)"/g)) if (typeof english.get(m[1]) === 'string') found.set(m[1], false)
      else if (english.has(m[1])) found.set(m[1], true)
  }
  for (const f of walk(path.join(root, 'backend')).filter((f) => f.endsWith('.go') && !f.endsWith('_test.go') && !f.endsWith('i18n.go'))) {
    const src = fs.readFileSync(f, 'utf8')
    for (const [call, arg, plural = false] of SERVER) for (const m of src.matchAll(new RegExp(`(?<!func )(?<![\\w.])${call}\\(`, 'g'))) for (const id of literals(src, m.index + m[0].length - 1, arg)) found.set(id, found.get(id) ?? plural)
    for (const m of src.matchAll(/\bclass: "([^"]+)"/g)) found.set(m[1], false)
  }
  return found
}

const write = (code, data) => fs.writeFileSync(path.join(dir, code + '.json'), JSON.stringify(data, null, 2) + '\n')
const codes = fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => f.slice(0, -5))
const FREE = /^it_is_(hour|one)_/ // every language tells the time in its own way, with the pieces it needs
const holes = (s) => [...new Set(s.match(/\{\w+\}|<\/?\w+>/g) ?? [])].sort().join(' ')
/** The plural forms a language uses to count things; those browsers do not know follow their fallback. */
function forms(code, file) {
  const rules = new Intl.PluralRules(Intl.PluralRules.supportedLocalesOf(code).length ? code : (file._fallback ?? 'en'))
  return [...new Set(Array.from({ length: 200 }, (_, n) => rules.select(n)))].sort((a, b) => ORDER.indexOf(a) - ORDER.indexOf(b))
}
const ORDER = ['zero', 'one', 'two', 'few', 'many', 'other']

/** The same structure as en.json, with the translations of `old`. */
function build(code, old) {
  const known = flat(old)
  const out = Object.fromEntries(Object.entries(old).filter(([k]) => k.startsWith('_')))
  for (const [name, texts] of sections(en)) {
    out[name] = {}
    for (const [id, text] of Object.entries(texts)) {
      const v = known.get(id)
      out[name][id] = typeof text === 'string' ? (typeof v === 'string' ? v : '') : Object.fromEntries(forms(code, old).map((f) => [f, v?.[f] ?? '']))
    }
  }
  return out
}

const [cmd, code, ...name] = process.argv.slice(2)
if (cmd === 'new') {
  if (!/^[a-z]{2,3}(-[A-Za-z]+)?$/.test(code ?? '') || !name.length || codes.includes(code)) {
    console.error('Usage: npm run locales -- new <language code> <name of the language in that language>, for example: sv Svenska')
    process.exit(1)
  }
  write(code, build(code, { _name: name.join(' '), _fallback: 'en' }))
  console.log(`Created locales/${code}.json: write the translation on the right of each id. {names} and <tags> stay as they are.`)
} else if (cmd === 'fix' || cmd === 'prune') {
  if (cmd === 'prune') {
    const kept = used()
    for (const [, texts] of sections(en)) for (const id of Object.keys(texts)) if (!kept.has(id)) (delete texts[id], english.delete(id))
    write('en', en)
  }
  for (const c of codes.filter((c) => c !== 'en')) write(c, build(c, read(c)))
  console.log(`Updated: ${codes.join(', ')}`)
}
if (cmd !== 'new') {
  let wrong = 0
  const say = (file, what, id) => (console.log(`${file}: ${what}: ${id}`), wrong++)
  const code = used()
  if (english.size !== sections(en).reduce((n, [, x]) => n + Object.keys(x).length, 0)) say('en.json', 'the same id is in two sections', '')
  for (const [id, plural] of code) {
    const x = english.get(id)
    if (x === undefined) say('en.json', 'missing', id)
    else if ((typeof x === 'object') !== plural) say('en.json', plural ? 'needs "one" and "other"' : 'must be a single text', id)
  }
  for (const [id, x] of english) {
    if (!code.has(id)) say('en.json', 'no longer used', id)
    if (!/^[a-z][a-z0-9_]*$/.test(id)) say('en.json', 'ids are written_like_this', id)
    if (!(typeof x === 'string' ? x : x.one && x.other)) say('en.json', 'empty', id)
  }
  for (const c of codes.filter((c) => c !== 'en')) {
    const file = read(c)
    const known = flat(file)
    let done = 0
    if (!file._name) say(`${c}.json`, 'missing', '_name')
    for (const [id, x] of english) {
      const v = known.get(id)
      if (v === undefined) say(`${c}.json`, 'missing', id)
      else if (typeof v !== typeof x) say(`${c}.json`, 'plural forms and single texts are mixed up', id)
      else {
        const all = typeof v === 'object' ? forms(c, file).map((f) => v[f]) : [v]
        if (all.every(Boolean)) done++
        const want = holes(typeof x === 'string' ? x : x.other)
        for (const s of all) if (s && !FREE.test(id) && holes(s) !== want && !(typeof x === 'object' && holes(s) === holes(x.other.replace('{n}', '')))) say(`${c}.json`, `different {names} or <tags>, in English they are ${want || 'none'}`, id)
      }
    }
    for (const id of known.keys()) if (!english.has(id)) say(`${c}.json`, 'not in en.json', id)
    console.log(`${c}.json: ${done} of ${english.size} texts translated (${Math.floor((done / english.size) * 100)}%)`)
  }
  if (wrong) {
    console.log('\nRun "./fe.sh npm run locales -- fix" to give every language the ids of en.json.')
    process.exit(1)
  }
}
