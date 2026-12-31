import { readFileSync, readdirSync, statSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import type { Plugin } from 'vite'

/**
 * Gives the interface only the texts it needs. locales/ holds all of them, those of the server too: here every language is
 * divided in two files, "first" with what the pages for the listeners say and "rest" with what the control panel adds.
 * Each one is complete: where a translation is missing, there already is the text of the fallback language.
 */
const src = fileURLToPath(new URL('src', import.meta.url))
const dir = fileURLToPath(new URL('../locales', import.meta.url))

type Text = string | Record<string, string>
const languages = Object.fromEntries(
  readdirSync(dir)
    .filter((f) => f.endsWith('.json'))
    .map((f) => {
      const { _name, _fallback, ...sections } = JSON.parse(readFileSync(join(dir, f), 'utf8'))
      return [f.slice(0, -5), { name: _name as string, fallback: _fallback as string | undefined, texts: Object.assign({}, ...Object.values(sections)) as Record<string, Text> }]
    }),
)

/** The menu of languages. English first, then by name. */
export const LANGUAGES = Object.entries(languages)
  .map(([code, x]) => ({ code, name: x.name, fallback: x.fallback }))
  .sort((a, b) => Number(b.code === 'en') - Number(a.code === 'en') || a.name.localeCompare(b.name))

const isFile = (p: string) => statSync(p, { throwIfNoEntry: false })?.isFile()
const locate = (from: string, name: string) => {
  const p = name.startsWith('@/') ? join(src, name.slice(2)) : name.startsWith('.') ? join(dirname(from), name) : ''
  return p ? ['', '.ts', '.tsx', '/index.ts', '/index.tsx'].map((x) => p + x).find(isFile) : undefined
}

/** The files that come with some others. What is fetched later counts in the folder of the public page, and for the pages that do not wait for all the texts. */
function together(roots: string[], also = true) {
  const seen = new Set<string>()
  const visit = (file?: string) => {
    if (!file || seen.has(file) || !/\.tsx?$/.test(file)) return
    seen.add(file)
    const code = readFileSync(file, 'utf8')
    for (const m of code.matchAll(/^(?:import|export)\s(?!type\s)(?:[^'";]*?\sfrom\s+)?['"]([^'"]+)['"]/gm)) visit(locate(file, m[1]))
    if (!also) return
    const later = file.startsWith(join(src, 'public')) ? code : file === join(src, 'app.tsx') ? code.replace(/^.*allTexts\(\).*$/gm, '') : ''
    for (const m of later.matchAll(/\bimport\(['"]([^'"]+)['"]\)/g)) visit(locate(file, m[1]))
  }
  roots.forEach((r) => visit(join(src, r)))
  return [...seen]
}

/** The pieces of the pages for the listeners. */
export const LISTEN = ['main.tsx', 'start.tsx', 'pages/public.tsx']

/**
 * What those pages need from the beginning makes one file, instead of thirty that wait for each other where the connection carries
 * six at a time. Not the modules of main.tsx: they run before the language is there, and the others after.
 */
export function listening(id: string) {
  const file = id.split('?')[0]
  return first.has(file) || (/lucide-react/.test(id) && (!/\/icons\//.test(id) || icons.has(/\/([\w-]+)\.m?js$/.exec(id)?.[1] ?? '')))
}
const before = new Set(together(['main.tsx'], false))
const first = new Set(together(LISTEN, false).filter((f) => !before.has(f)))
const icons = iconsOf([...first])

function iconsOf(files: string[]) {
  const names = files.flatMap((f) => [...readFileSync(f, 'utf8').matchAll(/import \{([^}]+)\} from 'lucide-react'/g)].flatMap((m) => m[1].split(',').map((x) => x.trim().split(' ')[0])))
  return new Set(names.filter(Boolean).map((x) => x.replace(/([a-z])([A-Z0-9])/g, '$1-$2').replace(/([0-9])([A-Z])/g, '$1-$2').toLowerCase()))
}

/** The ids written in some files, whatever they are used for. */
const idsIn = (files: string[]) => new Set(files.flatMap((f) => [...readFileSync(f, 'utf8').matchAll(/['"`]([a-z][a-z0-9_]*)['"`]/g)].map((m) => m[1]).filter((id) => id in languages.en.texts)))

function choose(code: string, ids: Iterable<string>) {
  const chain = [code]
  while (chain.at(-1) !== 'en') chain.push(languages[chain.at(-1)!]?.fallback ?? 'en')
  const good = (x?: Text) => (typeof x === 'object' ? Object.values(x).some(Boolean) : !!x)
  return Object.fromEntries([...ids].map((id) => [id, chain.map((c) => languages[c].texts[id]).find(good)!]))
}

const NAME = 'virtual:texts'
export function texts(): Plugin {
  let first = new Set<string>()
  let all = new Set<string>()
  return {
    name: 'texts',
    buildStart() {
      const files = readdirSync(src, { recursive: true, encoding: 'utf8' }).filter((f) => /\.tsx?$/.test(f)).map((f) => join(src, f))
      first = idsIn(together(LISTEN))
      all = idsIn(files)
    },
    resolveId: (id) => (id.startsWith(NAME) ? '\0' + id : undefined),
    load(id) {
      if (!id.startsWith('\0' + NAME)) return
      const [code, part] = id.slice(NAME.length + 2).split('.')
      if (!code) return `export default {${Object.keys(languages).map((c) => `${JSON.stringify(c)}: { first: () => import('${NAME}/${c}.first'), rest: () => import('${NAME}/${c}.rest') }`)}}`
      const ids = part === 'first' ? first : [...all].filter((x) => !first.has(x))
      return `export default JSON.parse(${JSON.stringify(JSON.stringify(choose(code, ids)))})`
    },
  }
}
