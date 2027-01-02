import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import type { Plugin } from 'vite'
import { GUIDE, SHELVES, type Book } from './src/lib/guide-pages.ts'

/**
 * The guides of docs/ inside the control panel: one file for each language, downloaded when somebody opens them. They are written by us,
 * in the little Markdown they use: whatever else there is in a text is shown as it is, never as HTML.
 */
const docs = fileURLToPath(new URL('../docs', import.meta.url))
const LANGS = ['en', 'it']
const files = SHELVES.flatMap(([, l]) => l)

const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
/** As GitHub writes the addresses of the titles. */
export const slug = (s: string) => s.replace(/[*`_]/g, '').toLowerCase().replace(/[^\p{L}\p{N}\s-]/gu, '').trim().replace(/\s/g, '-')

type Link = (to: string) => string | null
function inline(s: string, link: Link) {
  const kept: string[] = []
  const keep = (x: string) => `\0${kept.push(x) - 1}\0`
  return esc(s)
    .replace(/`([^`]+)`/g, (_, x) => keep(`<code>${x}</code>`))
    .replace(/!\[([^\]]*)\]\(([^)]+)\)/g, (_, alt, to) => keep(`<img alt="${alt}" src="${link('!' + to)}" loading="lazy">`))
    .replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_, x, to) => {
      const a = link(to.replace(/&amp;/g, '&'))
      return a ? keep(`<a ${a}>`) + x + keep('</a>') : x
    })
    .replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>')
    .replace(/(^|[\s(])[*_]([^*_\s](?:[^*_]*[^*_\s])?)[*_](?=$|[\s.,;:)!?])/g, '$1<em>$2</em>')
    .replace(/\0(\d+)\0/g, (_, n) => kept[n])
}

function blocks(lines: string[], link: Link): string {
  const out: string[] = []
  const text = (s: string) => inline(s, link)
  for (let i = 0; i < lines.length; ) {
    const l = lines[i]
    const mark = /^( *)([-*]|\d+\.) +(.*)$/.exec(l)
    if (!l.trim()) i++
    else if (l.startsWith('```')) {
      const end = lines.findIndex((x, n) => n > i && x.startsWith('```'))
      out.push(`<pre tabindex="0"><code>${esc(lines.slice(i + 1, end).join('\n'))}</code></pre>`)
      i = end + 1
    } else if (l.startsWith('|')) {
      const rows: string[][] = []
      for (; lines[i]?.startsWith('|'); i++) if (!/^\|[\s:|-]+\|?$/.test(lines[i])) rows.push(lines[i].replace(/^\||\|\s*$/g, '').split(/(?<!\\)\|/).map((x) => text(x.trim().replace(/\\\|/g, '|'))))
      const row = (r: string[], c: string) => `<tr>${r.map((x) => `<${c}>${x}</${c}>`).join('')}</tr>`
      out.push(`<div class="wide" tabindex="0"><table><thead>${row(rows[0], 'th')}</thead><tbody>${rows.slice(1).map((r) => row(r, 'td')).join('')}</tbody></table></div>`)
    } else if (l.startsWith('>')) {
      const q: string[] = []
      for (; lines[i]?.startsWith('>'); i++) q.push(lines[i].replace(/^> ?/, ''))
      out.push(`<blockquote>${blocks(q, link)}</blockquote>`)
    } else if (mark) {
      const deep = mark[1].length
      const tag = /\d/.test(mark[2]) ? 'ol' : 'ul'
      const items: string[][] = []
      for (; i < lines.length; i++) {
        const m = /^( *)([-*]|\d+\.) +(.*)$/.exec(lines[i])
        if (m && m[1].length === deep && /\d/.test(m[2]) === (tag === 'ol')) items.push([m[3]])
        else if (/^ /.test(lines[i]) && (!m || m[1].length > deep)) items.at(-1)!.push(lines[i].replace(new RegExp(`^ {1,${deep + mark[2].length + 1}}`), ''))
        else if (!lines[i].trim() && /^ +\S/.test(lines[i + 1] ?? '')) items.at(-1)!.push('')
        else break
      }
      out.push(`<${tag}>${items.map((x) => `<li>${x.length === 1 ? text(x[0]) : text(x[0]) + blocks(x.slice(1), link)}</li>`).join('')}</${tag}>`)
    } else {
      const p = [l]
      while (++i < lines.length && lines[i].trim() && !/^(```|\||>| *([-*]|\d+\.) )/.test(lines[i])) p.push(lines[i])
      out.push(`<p>${text(p.join(' '))}</p>`)
    }
  }
  return out.join('\n')
}

const read = (lang: string, id: string) => readFileSync(join(docs, lang === 'en' ? '' : lang, id + '.md'), 'utf8').replace(/\r/g, '')
/** The pieces of a guide, each with its title. What is inside ``` is never a title. */
function cut(src: string) {
  const parts: { level: number; title: string; lines: string[] }[] = []
  let code = false
  for (const l of src.split('\n')) {
    if (l.startsWith('```')) code = !code
    const h = !code && /^(#{1,3}) (.+)$/.exec(l)
    if (h) parts.push({ level: h[1].length, title: h[2].trim(), lines: [] })
    else parts.at(-1)?.lines.push(l)
  }
  return parts
}

export function guide(): Plugin {
  const name = 'virtual:guide'
  const english = new Map(files.map((id) => [id, cut(read('en', id)).map((p) => p.title)]))
  for (const [page, to] of Object.entries(GUIDE)) {
    const [id, title] = to.split('#')
    if (!english.get(id)) throw new Error(`guide: ${page} opens docs/${id}.md, which is not among the guides of src/lib/guide-pages.ts`)
    if (title && !english.get(id)!.includes(title)) throw new Error(`guide: ${page} opens "${title}" in docs/${id}.md, and there is no such title. Change it in src/lib/guide-pages.ts`)
  }
  let serve = false
  return {
    name: 'guide',
    configResolved: (c) => void (serve = c.command === 'serve'),
    resolveId: (id) => (id === name || id.startsWith(name + '/') ? '\0' + id : undefined),
    load(id) {
      if (id === '\0' + name) return `export default { ${LANGS.map((l) => `${l}: () => import('${name}/${l}')`).join(', ')} }`
      if (!id.startsWith(`\0${name}/`)) return
      const lang = id.slice(name.length + 2)
      const parts = new Map(files.map((f) => [f, cut(read(lang, f))]))
      const pictures: string[] = []
      const books: Book[] = files.map((f) => {
        const own = parts.get(f)!
        if (own.length !== english.get(f)!.length) throw new Error(`guide: docs/${lang}/${f}.md does not have the same titles as the English one`)
        const ids = english.get(f)!.map(slug)
        const link: Link = (to) => {
          if (to[0] === '!') {
            const at = join(docs, lang === 'en' ? '' : lang, to.slice(1))
            this.addWatchFile(at)
            if (serve) return `data:image/webp;base64,${readFileSync(at, 'base64')}` // while developing there are no files to put beside
            // Text, so that it goes through JSON: the address of the file is put in its place at the end.
            return `@@${pictures.push(this.emitFile({ type: 'asset', name: to.split('/').at(-1)!, source: readFileSync(at) })) - 1}@@`
          }
          if (/^https?:/.test(to)) return `href="${esc(to)}" target="_blank" rel="noreferrer"`
          const m = /^(?:([a-z-]+)\.md)?(?:#(.+))?$/.exec(to)
          const book = m?.[1] ?? f
          if (!m || !parts.has(book)) return null // the README, the list of the changes: they are not here, and the words are enough
          const n = m[2] ? parts.get(book)!.findIndex((p) => slug(p.title) === m[2]) : 0
          if (n < 0) this.warn(`docs/${lang}/${f}.md: ${to} goes nowhere`)
          return `href="#${book}/${n > 0 ? slug(english.get(book)![n]) : ''}"`
        }
        this.addWatchFile(join(docs, lang === 'en' ? '' : lang, f + '.md'))
        return { id: f, parts: own.map((p, i) => ({ id: i ? ids[i] : '', level: p.level, title: p.title.replace(/[*`]/g, ''), html: blocks(p.lines, link) })) }
      })
      const code = JSON.stringify(books).replace(/@@(\d+)@@/g, (_, n) => `" + import.meta.ROLLUP_FILE_URL_${pictures[n]} + "`)
      return `export default ${code}`
    },
  }
}
