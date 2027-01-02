// Checks the guides: every page in docs/ has its Italian version in docs/it/, with the same sections and numbers, no link is
// broken, the buttons they name exist with that name, and what was measured belongs to this version.
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const read = (f) => readFileSync(join(root, f), 'utf8')
const bare = (s) => s.replace(/```[\s\S]*?```/g, '')
const heads = (s) => [...bare(s).matchAll(/^(#+) (.+)$/gm)]
const anchor = (h) => h.toLowerCase().replace(/[^\p{L}\p{N} _-]/gu, '').replace(/ /g, '-')
const bad = []
const list = (d) => readdirSync(join(root, d)).filter((f) => f.endsWith('.md'))

const pairs = [['README.md', 'README.it.md'], ...list('docs').map((f) => ['docs/' + f, 'docs/it/' + f])]
for (const f of list('docs/it')) if (!existsSync(join(root, 'docs', f))) bad.push(`docs/it/${f} has no English page`)
for (const [en, it] of pairs) {
  if (!existsSync(join(root, it))) {
    bad.push(`${it} is missing: translate ${en}`)
    continue
  }
  const shape = (f) => heads(read(f)).map((h) => h[1]).join(' ')
  if (shape(en) !== shape(it)) bad.push(`${it} doesn't have the same sections as ${en}`)
}
for (const f of pairs.flat().filter((f) => existsSync(join(root, f))))
  for (const [, to] of bare(read(f)).matchAll(/\]\(([^)\s]+)\)/g)) {
    if (/^\w+:/.test(to)) continue
    const [file, id] = to.split('#')
    const target = file ? join(dirname(f), file) : f
    if (!existsSync(join(root, target))) bad.push(`${f}: ${to} doesn't exist`)
    else if (id && !heads(read(target)).some((h) => anchor(h[2]) === id)) bad.push(`${f}: no section ${to}`)
    else if (/\.it\.|docs[\\/]it/.test(f) && /^docs[\\/][\w-]+\.md$/.test(target)) bad.push(`${f}: ${to} leads to the English page`)
  }

// Numbers: the same on every line, with a comma for the decimals in Italian.
const plain = (f) => bare(read(f)).replace(/\]\([^)]*\)/g, ']').split('\n')
const numbers = (l, it) =>
  (l.match(/\d[\d.,:]*/g) ?? [])
    .map((x) => x.replace(/[.,:]$/, ''))
    .map((x) => ((it ? /^\d{1,3}(\.\d{3})+$/ : /^\d{1,3}(,\d{3})+$/).test(x) ? x.replace(/[.,]/g, '') : it ? x.replace(',', '.') : x))
    .sort()
    .join(' ')
for (const [en, it] of pairs.filter((p) => existsSync(join(root, p[1])))) {
  const a = plain(en), b = plain(it)
  a.forEach((l, i) => numbers(l) !== numbers(b[i] ?? '', true) && bad.push(`${en}:${i + 1} and ${it} have different numbers`))
}

// Names of buttons and pages, in bold: they must be those of the interface.
const words = (lang) => {
  const out = {}
  const walk = (o) => Object.entries(o).forEach(([k, v]) => (typeof v !== 'object' ? (out[k] = v) : 'other' in v ? Object.assign(out, { [k]: v.other, [k + ' one']: v.one ?? v.other }) : walk(v)))
  Object.values(JSON.parse(read(`locales/${lang}.json`))).filter((x) => typeof x === 'object').forEach(walk) // a section can have a text called "other"
  return out
}
const text = (s) => s.replace(/<[^>]+>/g, '').replace(/[.:,]$/, '').trim()
const en = words('en'), it = words('it'), ids = new Map()
for (const [k, v] of Object.entries(en)) ids.set(text(v), [...(ids.get(text(v)) ?? []), k])
const theirs = ['Start', 'APIs & Services', 'Google Auth Platform', 'External', 'Publish app', 'Clients', 'Connect YouTube', 'Connect Mastodon', 'Connect Telegram', 'Preferences', 'Development', 'New application', 'Bot', 'Reset Token', 'Server settings', 'Edit zone DNS', 'Storage Boxes', 'External Reachability', 'Image', 'Networking', 'SSH keys', 'Bare Metal Cloud', 'IP addresses', 'Create Droplet', 'Choose an image', 'Authentication', 'Apply to Droplets', 'Virtual Cloud Networks', 'Security', 'Add Ingress Rules', 'GET request in background', 'Alexa'] // buttons of Telegram, Discord, Cloudflare, Elgato and the hosting companies, and names that are the same everywhere
for (const f of list('docs')) {
  const italian = existsSync(join(root, 'docs/it', f)) ? read('docs/it/' + f).toLowerCase() : ''
  for (const [, before, bold] of bare(read('docs/' + f)).matchAll(/(\w+(?: the)?)? ?\*\*([^*\n]+)\*\*/g))
    for (const name of bold.split(' > ').map(text)) {
      if (theirs.some((x) => bold.startsWith(x) || name === x)) continue
      const same = ids.get(name)
      if (!same) /^(press|open|under|in|choose|tick|on|off)( the)?$/i.test(before ?? '') && bad.push(`docs/${f}: there is no "${name}" in the interface`)
      else if (!same.some((id) => italian.includes(text(it[id] ?? '-').toLowerCase()))) bad.push(`docs/it/${f}: "${name}" is called "${text(it[same[0]])}" in the interface`)
    }
}

// The comparison with AzuraCast: measured again at every version with news.
const version = read('backend/internal/core/app.go').match(/Version = "(\d+\.\d+)\.\d+"/)[1]
for (const f of ['docs/azuracast.md', 'docs/it/azuracast.md'])
  for (const [, v] of read(f).matchAll(/(?:compares|confronta|\|) OpenRegia (\d+\.\d+)\.\d+/g)) if (v !== version) bad.push(`${f} still talks about ${v}: measure ${version} and update it`)

if (bad.length) {
  console.error(bad.join('\n'))
  process.exit(1)
}
console.log(`${pairs.length} pages, all in English and Italian`)
