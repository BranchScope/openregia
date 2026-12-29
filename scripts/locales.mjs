#!/usr/bin/env node
/**
 * Keeps the files in locales/ in step with the texts used in the code.
 *
 *   ./fe.sh npm run locales             check every language (this is what CI runs)
 *   ./fe.sh npm run locales -- fix      add new texts (left empty), remove unused ones, sort by section
 *   ./fe.sh npm run locales -- new es   start a new language
 *
 * An empty translation is fine: the English text is shown until someone fills it in.
 */
import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve(import.meta.dirname, '..')
const dir = path.join(root, 'locales')

/** Section of the language files where the texts of each source file go. Texts used in several sections go to "General". */
const SECTIONS = {
  'lib/format.ts': 'General',
  'lib/mixer.ts': 'Studio',
  'lib/passkey.ts': 'Sign-in and setup',
  'lib/upload.ts': 'Music',
  'pages/access.tsx': 'Sign-in and setup',
  'pages/account.tsx': 'My account',
  'pages/calendar.tsx': 'Schedule',
  'pages/distribution.tsx': 'Streams and integrations',
  'pages/djs.tsx': 'DJs',
  'pages/history.tsx': 'Played tracks',
  'pages/inbox.tsx': 'Messages and requests',
  'pages/listeners.tsx': 'Listeners',
  'pages/music.tsx': 'Music',
  'pages/overview.tsx': 'Overview',
  'pages/playlists.tsx': 'Playlists',
  'pages/podcasts.tsx': 'Podcasts',
  'pages/public.tsx': 'Public pages',
  'pages/queue.tsx': 'Queue',
  'pages/settings.tsx': 'Station settings',
  'pages/stations.tsx': 'Stations',
  'pages/stats.tsx': 'Statistics',
  'pages/studio.tsx': 'Studio',
  'pages/system.tsx': 'System',
  'pages/users.tsx': 'Users and roles',
  'ui/charts.tsx': 'Statistics',
  'ui/console.tsx': 'Studio',
  'ui/media-editor.tsx': 'Music',
  'ui/period.tsx': 'Statistics',
  'ui/playlist-form.tsx': 'Playlists',
  'ui/schedule-editor.tsx': 'Schedule',
  'ui/song-picker.tsx': 'Music',
  'ui/tape.tsx': 'Overview',
  'ui/world-map.tsx': 'Listeners',
}

/** Server functions that take a text to translate, with the position of the text among the arguments. */
const SERVER = [
  ['i18n\\.(?:Err|Note|Key)', 0],
  ['i18n\\.Keys', -1],
  ['i18n\\.T', 1],
  ['i18n\\.Plural', 2],
  ['bad', 0],
  ['(?:a|s\\.app|c\\.App)\\.T', 0],
  ['c\\.Audit', 1],
  ['s\\.handle', 3, 'API reference'],
  ['ctl', 1, 'API reference'],
  ['h', 3, 'API reference'],
  ['on', 2, 'API reference'],
  ['pub', 2, 'API reference'],
]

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
      for (i++; src[i] !== c; i++) {
        if (src[i] === '\\') s += { n: '\n', t: '\t' }[src[++i]] ?? src[i]
        else s += src[i]
      }
      if (depth === 1 && (arg === wanted || wanted < 0)) out.push(s)
    } else if ('([{'.includes(c)) depth++
    else if (')]}'.includes(c)) {
      if (!--depth) return out
    } else if (c === ',' && depth === 1 && arg++ === wanted) return out
  }
  return out
}

/** Every text used in the code: English → { sections, plural }. */
function used() {
  const found = new Map()
  const add = (text, section, plural = false) => {
    const x = found.get(text) ?? { sections: new Set(), plural }
    x.sections.add(section)
    found.set(text, x)
  }
  const web = path.join(root, 'frontend/src')
  for (const f of walk(web).filter((f) => /\.tsx?$/.test(f) && !f.endsWith('i18n.ts'))) {
    const src = fs.readFileSync(f, 'utf8')
    const section = SECTIONS[path.relative(web, f).replaceAll('\\', '/')] ?? 'General'
    for (const m of src.matchAll(/(?<![\w.$])(t|rich|plural)\(/g)) {
      const plural = m[1] === 'plural'
      for (const s of literals(src, m.index + m[1].length, plural ? 1 : 0)) add(s, section, plural)
    }
  }
  const server = path.join(root, 'backend')
  for (const f of walk(server).filter((f) => f.endsWith('.go') && !f.endsWith('_test.go') && !f.endsWith('i18n.go'))) {
    const src = fs.readFileSync(f, 'utf8')
    for (const [call, arg, section = 'Server messages'] of SERVER) {
      for (const m of src.matchAll(new RegExp(`(?<!func )(?<![\\w.])${call}\\(`, 'g'))) {
        for (const s of literals(src, m.index + m[0].length - 1, arg)) add(s, section, call.endsWith('Plural'))
      }
    }
    for (const m of src.matchAll(/\bclass: "([^"]+)"/g)) add(m[1], 'Server messages')
  }
  return found
}

const holes = (s) => [...new Set(s.match(/\{\w+\}|<\/?\w+>/g) ?? [])].sort().join(' ')
const read = (code) => JSON.parse(fs.readFileSync(path.join(dir, code + '.json'), 'utf8'))
const forms = (code) => new Intl.PluralRules(code).resolvedOptions().pluralCategories

function build(code, old) {
  const known = Object.assign({}, ...Object.entries(old).map(([k, v]) => (k.startsWith('_') ? {} : v)))
  const texts = used()
  const out = Object.fromEntries(Object.entries(old).filter(([k]) => k.startsWith('_')))
  const order = ['General', ...new Set(Object.values(SECTIONS).filter((x) => x !== 'General')), 'Server messages', 'API reference']
  for (const s of order) out[s] = {}
  for (const [text, x] of texts) {
    const section = x.sections.size === 1 ? [...x.sections][0] : 'General'
    out[section][text] = known[text] ?? (x.plural ? Object.fromEntries(forms(code).map((f) => [f, ''])) : '')
  }
  return out
}
const write = (code, data) => fs.writeFileSync(path.join(dir, code + '.json'), JSON.stringify(data, null, 2) + '\n')
const codes = fs.readdirSync(dir).filter((f) => f.endsWith('.json')).map((f) => f.slice(0, -5))

const [cmd, arg] = process.argv.slice(2)
if (cmd === 'new') {
  if (!/^[a-z]{2,3}(-[A-Za-z]+)?$/.test(arg ?? '') || codes.includes(arg)) {
    console.error('Usage: npm run locales -- new <language code>, for example: es')
    process.exit(1)
  }
  write(arg, build(arg, { _note: `Translate the text on the right. Leave it empty to keep the English one. {names} and <tags> stay as they are.` }))
  console.log(`Created locales/${arg}.json`)
} else if (cmd === 'fix') {
  for (const c of codes) write(c, build(c, read(c)))
  console.log(`Updated: ${codes.join(', ')}`)
} else {
  const texts = used()
  let wrong = 0
  for (const c of codes) {
    const known = new Map()
    for (const [k, v] of Object.entries(read(c))) if (!k.startsWith('_')) for (const [en, x] of Object.entries(v)) known.set(en, x)
    const say = (what, en) => (console.log(`${c}.json: ${what}: ${JSON.stringify(en)}`), wrong++)
    let done = 0
    for (const [en, x] of texts) {
      const v = known.get(en)
      if (v === undefined) say('missing', en)
      else if ((typeof v === 'object') !== x.plural) say(x.plural ? 'needs plural forms' : 'must be a single text', en)
      else {
        const all = typeof v === 'object' ? Object.values(v) : [v]
        if (all.every(Boolean)) done++
        for (const s of all) if (s && holes(s) !== holes(en) && !(x.plural && holes(s) === holes(en.replace('{n}', '')))) say('different {names} or <tags>', en)
      }
    }
    for (const en of known.keys()) if (!texts.has(en)) say('no longer used', en)
    console.log(`${c}.json: ${done} of ${texts.size} texts translated (${Math.floor((done / texts.size) * 100)}%)`)
  }
  if (wrong) {
    console.log('\nRun "./fe.sh npm run locales -- fix" to add and remove texts automatically.')
    process.exit(1)
  }
}
