// Checks the guides: every page in docs/ has its Italian version in docs/it/, with the same sections, and no link is broken.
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
if (bad.length) {
  console.error(bad.join('\n'))
  process.exit(1)
}
console.log(`${pairs.length} pages, all in English and Italian`)
