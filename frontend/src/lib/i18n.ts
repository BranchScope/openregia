/**
 * Interface texts in many languages.
 *
 * The code names each text with an id: t('skip_track'). The texts live in locales/, one file per
 * language: en.json has "skip_track": "Skip track", it.json has "skip_track": "Salta il brano".
 * An id that is not in en.json is a type error. A text missing from a language is shown in its
 * fallback language, then in English.
 *
 *   t('hello_name', { name })                 variable parts: "Hello {name}"
 *   plural(n, 'n_listeners')                  "n_listeners": { "one": "{n} listener", "other": "{n} listeners" }
 *   rich('read_the_guide', { a: (x) => <Link to="…">{x}</Link> })   "Read the <a>guide</a>": part of a sentence with its own look
 *
 * The language is loaded before the application (main.tsx) and changing it reloads the page,
 * so t() can be used anywhere, even outside components. The pages for the listeners come with their texts only: the
 * others arrive before the control panel does (allTexts, and ../../texts.ts).
 */
import { Fragment, createElement } from 'react'
import type { ReactNode } from 'react'
import languages from 'virtual:texts'
import type english from '../../../locales/en.json'

type Sections = Omit<typeof english, `_${string}`>
/** Every id in locales/en.json. */
export type TextId = { [S in keyof Sections]: keyof Sections[S] }[keyof Sections]
type Forms = Partial<Record<Intl.LDMLPluralRule, string>>
type Text = string | Forms
type Vars = Record<string, string | number | null | undefined>

export const LANGUAGES = __LANGUAGES__

const KEY = 'openregia-lang'
/** The server reads the same choice from a cookie: it covers downloads and live updates, where no header can be sent. */
const cookie = (code: string) => (document.cookie = `${KEY}=${code}; path=/; samesite=lax; max-age=${code ? 31536000 : 0}`)
export let lang = 'en'
/** For dates and numbers: the chosen language, with the habits of the reader's country when the browser tells us. */
export let locale = 'en'
const texts = new Map<string, Text>()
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

async function load(part: 'first' | 'rest') {
  const file = await languages[lang][part]().catch(() => null)
  for (const [id, x] of Object.entries(file?.default ?? {})) texts.set(id, x)
}

let rest: Promise<void> | undefined
/** The texts of the control panel too. */
export const allTexts = () => (rest ??= load('rest'))

/** Prepares the language of this page, with the texts for the listeners. */
export async function loadLanguage() {
  lang = wanted()
  document.documentElement.lang = lang
  const chain = [lang]
  for (let c = lang; c !== 'en'; chain.push(c)) c = LANGUAGES.find((x) => x.code === c)?.fallback ?? 'en'
  // Browsers do not know how to write dates in every language: those borrow the habits of their fallback.
  const known = chain.find((c) => Intl.DateTimeFormat.supportedLocalesOf(c).length) ?? 'en'
  locale = navigator.languages.find((x) => x.split('-')[0] === known) ?? known
  rules = new Intl.PluralRules(known)
  await load('first')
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

export function t(id: TextId, vars?: Vars): string {
  const x = texts.get(id)
  return fill(typeof x === 'string' ? x : id, vars)
}

/** Picks the right form for n: some languages have more than two. */
export function plural(n: number, id: TextId, vars?: Vars): string {
  const x = texts.get(id)
  const s = x && typeof x === 'object' ? x[rules.select(n)] || Object.values(x).at(-1) : undefined
  return fill(s ?? id, { n: n.toLocaleString(locale), ...vars })
}

/** Like t(), for sentences with a link or an emphasized word: <name>text</name> and {name} become whatever `parts` says. */
export function rich(id: TextId, parts: Record<string, ReactNode | ((inner: string) => ReactNode)>): ReactNode {
  const vars = Object.fromEntries(Object.entries(parts).filter(([, v]) => typeof v === 'string' || typeof v === 'number')) as Vars
  const out: ReactNode[] = []
  let at = 0
  const s = t(id)
  for (const m of s.matchAll(/<(\w+)>(.*?)<\/\1>|\{(\w+)\}/g)) {
    const p = parts[m[1] ?? m[3]]
    out.push(s.slice(at, m.index), typeof p === 'function' ? p(fill(m[2] ?? '', vars)) : (p ?? m[0]))
    at = m.index + m[0].length
  }
  return createElement(Fragment, null, ...out, s.slice(at))
}

/** A text that begins with a capital letter, in the middle of a sentence. In German nouns keep it, and so do initials. */
export const inside = (x: string) => (locale.startsWith('de') || x.charAt(1) !== x.charAt(1).toLowerCase() ? x : x.charAt(0).toLocaleLowerCase(locale) + x.slice(1))
