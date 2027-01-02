/**
 * The search of the settings. What there is to find is read from the code of the pages while building (../../settings.ts):
 * this file looks in it. It is downloaded the first time somebody searches.
 */
import index from 'virtual:settings'
import { lang, t } from './i18n'
import type { TextId } from './i18n'
import type { Me } from './types'

export interface Setting {
  key: string
  page: string // '~/audio': a page of the station
  name: string
  kind: 0 | 1 | 2 // a page, a title, a setting
  path: string[] // in the page
  way: string[] // what people see: the menu, the page, and where it is in it
  help: string
  steps: string[][] // the buttons to press before it is there
  by: string[] // what makes it appear
  inside: boolean // it is inside each thing of a list
  always: boolean // nothing has to be on, or to be there, for it to appear
  need: string[][]
}

/** A name that is the same in every language begins with "=". */
const say = (i: number) => (i < 0 ? '' : index.ids[i][0] === '=' ? index.ids[i].slice(1) : t(index.ids[i] as TextId))
export const settings: Setting[] = index.set.map(([p, id, kind, path, need = 0, help = [], steps = [], by = [], inside, key]) => {
  const [page, over, who] = index.pages[p]
  const name = say(id)
  const title = index.set.find((x) => x[0] === p && !x[2])!
  return {
    key: key || index.ids[id].replace('=', ''),
    page,
    name,
    kind: kind as Setting['kind'],
    path: path.map(say),
    way: [...over, ...(kind ? [title[1], ...path] : [])].map(say).filter((x, i, l) => x !== l[i - 1]),
    help: help.map(say).join(' '),
    steps: steps.map((s) => s.map(say)),
    by: by.map(say),
    inside: inside === 1,
    always: !inside,
    need: [...index.needs[who], ...index.needs[need]],
  }
})

/** Without accents and capitals. */
const plain = (s: string) =>
  s
    .toLowerCase()
    .normalize('NFD')
    .replace(/\p{Mn}/gu, '')
    .replace(/[ßøłđæœı]/g, (c) => ({ ß: 'ss', ø: 'o', ł: 'l', đ: 'd', æ: 'ae', œ: 'oe', ı: 'i' })[c]!)
const split = (s: string) => plain(s).match(/[\p{L}\p{N}]+/gu) ?? []
/** Where words have no spaces between them, a piece is enough. */
const whole = /^(ja|zh)/.test(lang)

const names = settings.map((x) => ({ name: split(x.name), english: [] as string[], way: split(x.way.join(' ')), help: split(x.help) }))
/** Other words people use for the same thing: a few groups, in the language of the panel and in English. */
const groups = t('other_words_to_find').split(';').map(split)
export const ready: Promise<unknown> =
  lang === 'en'
    ? Promise.resolve()
    : import('virtual:settings/en').then((m) => {
        const english = m.default.map(split)
        index.set.forEach((x, i) => (names[i].english = english[x[1]] ?? []))
      })

/** How many letters are wrong, when they are few: one changed, missing, added or swapped with the next. What follows in b does not count. */
function wrong(a: string, b: string, most: number) {
  let [old, row] = [[] as number[], Array.from({ length: b.length + 1 }, (_, i) => i)]
  for (let i = 1; i <= a.length; i++) {
    const next = [i]
    for (let j = 1; j <= b.length; j++) {
      next[j] = Math.min(row[j] + 1, next[j - 1] + 1, row[j - 1] + Number(a[i - 1] !== b[j - 1]))
      if (i > 1 && j > 1 && a[i - 1] === b[j - 2] && a[i - 2] === b[j - 1]) next[j] = Math.min(next[j], old[j - 2] + 1)
    }
    if (Math.min(...next) > most) return most + 1
    ;[old, row] = [row, next]
  }
  return Math.min(...row.slice(-most - 2))
}
/** From 0 to 1: how much a word of a name is the one that was written. */
function like(word: string, x: string) {
  if (x === word) return 1
  if (x.startsWith(word)) return 0.75 + (0.2 * word.length) / x.length
  if (word.length > 2 && x.includes(word)) return whole ? 0.8 : 0.4
  const most = word.length < 4 ? 0 : word.length < 8 ? 1 : 2
  if (!most || x.length < word.length - most) return 0
  const n = wrong(word, x.slice(0, word.length + most), most)
  return n > most ? 0 : 0.55 - 0.15 * n + (x[0] === word[0] ? 0.05 : 0)
}

export interface Who {
  me: Me
  station?: Me['stations'][number]
}
const may = (need: string[][], { me, station }: Who) =>
  need.every((any) => any.some((x) => (x === 'admin' ? me.user.is_admin : x.startsWith('g:') ? me.global.includes(x.slice(2)) : station?.permissions.includes(x))))

/** From 0 to 1: how well a name answers to what was written. Every word has to be there. */
export function named(text: string, name: string) {
  const words = split(text)
  const own = split(name)
  return words.length ? Math.min(...words.map((w) => own.reduce((a, x) => Math.max(a, like(w, x)), 0))) : 0
}

/** What somebody can open, the best first. */
export function search(text: string, who: Who): Setting[] {
  const words = [...new Set(split(text))].slice(0, 8)
  if (!words.length) return []
  const sure = words.map(() => new Map<string, number>())
  const also = words.map((w) => (w.length < 3 ? [] : groups.filter((g) => g.some((x) => like(w, x) > 0.8)).flat()))
  const match = (i: number, x: string) => {
    let n = sure[i].get(x)
    if (n === undefined) sure[i].set(x, (n = like(words[i], x)))
    return n
  }
  const best = (l: string[], f: (x: string) => number) => l.reduce((a, x) => Math.max(a, f(x)), 0)
  const found: { s: Setting; score: number; all: boolean }[] = []
  settings.forEach((s, n) => {
    if (s.page[0] === '~' ? !who.station?.permissions.includes('view') : false) return
    if (!may(s.need, who)) return
    const at = names[n]
    let score = 0
    let hits = 0
    let named = 0
    words.forEach((_, i) => {
      const own = best(at.name, (x) => match(i, x))
      const v = Math.max(10 * own, 7 * best(at.english, (x) => match(i, x)), also[i].length ? 6 * best(at.name, (x) => (also[i].includes(x) ? 1 : 0)) : 0, 3 * best(at.way, (x) => match(i, x)), 2 * best(at.help, (x) => (match(i, x) > 0.5 ? match(i, x) : 0)))
      if (v) hits++
      if (own > 0.5) named++
      score += v
    })
    if (hits < words.length / 2 || !score) return
    // The name that says only that comes before the one that also says that, and what is always there before what is not.
    score += (4 * named) / Math.max(words.length, at.name.length) + [2, 0, 1][s.kind] + Number(s.always)
    found.push({ s, score, all: hits === words.length })
  })
  const list = found.some((x) => x.all) ? found.filter((x) => x.all) : found
  const top = Math.max(...list.map((x) => x.score))
  return list
    .filter((x) => x.score > top / 5)
    .sort((a, b) => b.score - a.score)
    .slice(0, 40)
    .map((x) => x.s)
}

/** The address that opens a setting. */
export const addressOf = (s: Setting, station?: string) => s.page.replace('~', `/station/${station}`) + (s.kind ? `?find=${encodeURIComponent(s.key)}` : '')
/** The setting an address asks for. */
export function asked(pathname: string, key: string) {
  const page = pathname.replace(/^\/station\/[^/]+/, '~').replace(/(.)\/$/, '$1')
  return settings.find((s) => s.key === key && s.page === page) ?? settings.find((s) => s.key.split('.')[0] === key.split('.')[0] && s.page === page)
}
