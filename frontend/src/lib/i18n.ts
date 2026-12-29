/**
 * Interface texts in many languages.
 *
 * The code is written in English: t('Skip track'). locales/it.json holds the translation next to
 * the original: "Skip track": "Salta il brano". Anything missing stays in English.
 *
 *   t('Hello {name}', { name })                      variable parts
 *   plural(n, '{n} listener', '{n} listeners')       singular and plural
 *   t('Live|short label')                            after | comes a note for translators, never shown
 *   rich('Read the <a>guide</a>', { a: (x) => <Link to="…">{x}</Link> })   part of a sentence with its own look
 *
 * The language is loaded before the application (main.tsx) and changing it reloads the page,
 * so t() can be used anywhere, even outside components.
 */
import { Fragment, createElement } from 'react'
import type { ReactNode } from 'react'

type Forms = Partial<Record<Intl.LDMLPluralRule, string>>
type Text = string | Forms
type Vars = Record<string, string | number | null | undefined>

const files = import.meta.glob<Record<string, any>>('../../../locales/*.json', { import: 'default' })
const codes = Object.keys(files).map((f) => f.replace(/^.*\/|\.json$/g, ''))
export const LANGUAGES = ['en', ...codes.filter((c) => c !== 'en')].map((code) => {
  const name = new Intl.DisplayNames([code], { type: 'language' }).of(code) ?? code
  return { code, name: name[0].toUpperCase() + name.slice(1) }
})

const KEY = 'openregia-lang'
/** The server reads the same choice from a cookie: it covers downloads and live updates, where no header can be sent. */
const cookie = (code: string) => (document.cookie = `${KEY}=${code}; path=/; samesite=lax; max-age=${code ? 31536000 : 0}`)
export let lang = 'en'
/** For dates and numbers: the chosen language, with the habits of the reader's country when the browser tells us. */
export let locale = 'en'
let texts = new Map<string, Text>()
let rules = new Intl.PluralRules('en')

/** The language chosen on this device, or "" to follow the browser. */
export function savedLanguage(): string {
  try {
    return localStorage.getItem(KEY) ?? ''
  } catch {
    return ''
  }
}

function wanted(): string {
  const ok = (l: string | undefined | null) => LANGUAGES.find((x) => x.code === l || x.code === l?.split('-')[0])?.code
  const saved = savedLanguage()
  if (saved) cookie(saved)
  return ok(new URLSearchParams(location.search).get('lang')) ?? ok(saved) ?? navigator.languages.map(ok).find(Boolean) ?? 'en'
}

export async function loadLanguage() {
  lang = wanted()
  locale = navigator.languages.find((x) => x.split('-')[0] === lang) ?? lang
  document.documentElement.lang = lang
  rules = new Intl.PluralRules(lang)
  const load = files[`../../../locales/${lang}.json`]
  // If the file does not arrive we carry on in English.
  const file = await load?.().catch(() => null)
  for (const [k, v] of Object.entries(file ?? {})) {
    if (k.startsWith('_')) continue // notes and language name
    for (const [en, x] of Object.entries(v as Record<string, Text>)) if (x) texts.set(en, x)
  }
}

/** Changes the language and reloads the page. "" goes back to the browser's. */
export function setLanguage(code: string) {
  cookie(code)
  try {
    if (code) localStorage.setItem(KEY, code)
    else localStorage.removeItem(KEY)
  } catch {
    /* private browsing: it only lasts for this page */
  }
  const u = new URL(location.href)
  u.searchParams.delete('lang')
  location.replace(u)
  if (u.href === location.href) location.reload()
}

const fill = (s: string, v?: Vars) => (v ? s.replace(/\{(\w+)\}/g, (all, k) => (k in v ? String(v[k] ?? '') : all)) : s)
const plain = (s: string) => s.replace(/\|[^|]*$/, '')

export function t(en: string, vars?: Vars): string {
  const x = texts.get(en)
  return fill(typeof x === 'string' ? x : plain(en), vars)
}

/** Picks the right form for n. In language files: "{n} listener": { "one": "…", "other": "…" }. */
export function plural(n: number, one: string, many: string, vars?: Vars): string {
  const x = texts.get(one)
  const s = x && typeof x === 'object' ? (x[rules.select(n)] ?? x.other) : undefined
  return fill(s ?? plain(n === 1 ? one : many), { n: n.toLocaleString(locale), ...vars })
}

/** Like t(), for sentences with a link or an emphasized word: <name>text</name> and {name} become whatever `parts` says. */
export function rich(en: string, parts: Record<string, ReactNode | ((inner: string) => ReactNode)>): ReactNode {
  const vars = Object.fromEntries(Object.entries(parts).filter(([, v]) => typeof v === 'string' || typeof v === 'number')) as Vars
  const out: ReactNode[] = []
  let at = 0
  const s = t(en)
  for (const m of s.matchAll(/<(\w+)>(.*?)<\/\1>|\{(\w+)\}/g)) {
    const p = parts[m[1] ?? m[3]]
    out.push(s.slice(at, m.index), typeof p === 'function' ? p(fill(m[2] ?? '', vars)) : (p ?? m[0]))
    at = m.index + m[0].length
  }
  return createElement(Fragment, null, ...out, s.slice(at))
}
