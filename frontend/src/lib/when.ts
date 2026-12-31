import { locale, t } from './i18n'

/**
 * Finds a day and an hour in what somebody writes, in the language of the page: "yesterday around three",
 * "Tuesday evening", "29 December 21:30", "half an hour ago". Days, months and "yesterday" come from the browser,
 * which knows them in every language; the words of the hours come from the translations.
 */
export interface When {
  /** 2026-12-30 */
  day: string
  /** Minutes from midnight. */
  at?: number
  /** The other half of the day, when three can be both 3:00 and 15:00. */
  or?: { day: string; at: number }
}

const plain = (s: string) =>
  s
    .toLocaleLowerCase(locale)
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .replace(/[’']/g, ' ')
const WORDS = /[\p{L}]+|\d+/gu

const addDays = (day: string, n: number) => new Date(Date.parse(day + 'T12:00:00Z') + n * 864e5).toISOString().slice(0, 10)
const names = (o: Intl.DateTimeFormatOptions, n: number, date: (i: number) => number) => {
  const f = new Intl.DateTimeFormat(locale, { ...o, timeZone: 'UTC' })
  return Array.from({ length: n }, (_, i) => plain(f.format(date(i))).replace(/\.$/, ''))
}

/** From Monday to Sunday. */
const weekdays = () => names({ weekday: 'long' }, 7, (i) => Date.UTC(2024, 0, 1 + i))

/** Whether the text has one of these words, or groups of words. Languages without spaces are searched as they are. */
const has = (text: string, list: string) =>
  list.split(',').some((w) => {
    const x = plain(w).trim()
    return !!x && (/[\u3040-\u9fff]/.test(x) ? text.includes(x) : (' ' + (text.match(WORDS) ?? []).join(' ') + ' ').includes(` ${(x.match(WORDS) ?? []).join(' ')} `))
  })

/** now: the day and the minutes from midnight at the station. */
export function when(input: string, now: { day: string; at: number }): When | null {
  let text = plain(input).replace(/(^|\s)вчора/, '$1учора') // both are right in Ukrainian, the browser knows one
  if (/^(de|nl)/.test(locale)) {
    // Words written together: "Dienstagabend", "gisteravond".
    text = text.replace(/(^|\s)gister(?!en)/, '$1gisteren ')
    for (const w of weekdays()) text = text.replace(new RegExp(`(^|\\s)${w}(?=\\p{L})`, 'u'), `$1${w} `)
  }
  const nowAt = Date.parse(now.day + 'T00:00:00Z') + now.at * 6e4
  const from = (ms: number): When => ({ day: new Date(ms).toISOString().slice(0, 10), at: Math.floor((ms / 6e4) % 1440) })

  // So long ago.
  const rel = new Intl.RelativeTimeFormat(locale, { numeric: 'always' })
  const count = Number(text.match(/\d+/)?.[0] ?? hourWord(text) ?? 1)
  for (const [unit, min] of [
    ['minute', 1],
    ['hour', 60],
  ] as const) {
    // Everything but the number: "minutes ago", or "il y a" and "minutes".
    const said = [count, 1].map((n) => plain(rel.format(-n, unit)).split(/\d+/).map((s) => s.trim()))
    const half = unit === 'hour' && !/\d/.test(text) && has(text, t('words_half'))
    if (said.some((parts) => parts.every((x) => text.includes(x))) && count < 600 / min + 72) return from(nowAt - (half ? 30 : count * min) * 6e4)
  }

  let day = ''
  // Yesterday, the day before, today.
  const auto = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' })
  for (const n of [-2, -1, 0]) {
    const said = plain(auto.format(n, 'day'))
    if (!/\d/.test(said) && has(text, said)) {
      day = addDays(now.day, n)
      break
    }
  }
  // 29 December, 12/29, 2026-12-29.
  const iso = text.match(/(\d{4})-(\d{1,2})-(\d{1,2})/)
  const short = text.match(/(?:^|\s)(\d{1,2})[/.-](\d{1,2})(?:[/.-]\d{2,4})?(?=\s|$|,)/)
  const recent = (m: number, d: number) => {
    const year = Number(now.day.slice(0, 4))
    const s = (y: number) => `${y}-${String(m).padStart(2, '0')}-${String(d).padStart(2, '0')}`
    return m >= 1 && m <= 12 && d >= 1 && d <= 31 ? (s(year) > now.day ? s(year - 1) : s(year)) : ''
  }
  if (!day && iso) {
    day = `${iso[1]}-${iso[2].padStart(2, '0')}-${iso[3].padStart(2, '0')}`
    text = text.replace(iso[0], ' ')
  } else if (!day && short) {
    const monthFirst = new Intl.DateTimeFormat(locale).formatToParts(0).find((p) => p.type === 'day' || p.type === 'month')?.type === 'month'
    const [a, b] = [Number(short[1]), Number(short[2])]
    day = monthFirst && a <= 12 ? recent(a, b) : recent(b, a)
    if (day) text = text.replace(short[0], ' ')
  }
  if (!day) {
    const months = [names({ month: 'long' }, 12, (i) => Date.UTC(2024, i, 15)), names({ month: 'long', day: 'numeric' }, 12, (i) => Date.UTC(2024, i, 15)).map((s) => s.match(/[^\d\s.,]{3,}/)?.[0] ?? '')]
    const words = text.match(WORDS) ?? []
    for (let i = 0; i < 12 && !day; i++) {
      const at = words.findIndex((w) => w.length > 2 && months.some((l) => l[i] && (w === l[i] || (w.length > 2 && l[i].startsWith(w) && months[0].filter((m) => m.startsWith(w)).length === 1))))
      const cjk = text.match(new RegExp(`(?:^|\\D)${i + 1}\\s*月\\s*(\\d{1,2})`))
      const d = cjk ? cjk[1] : at >= 0 ? (words[at - 1] === 'de' ? [words[at - 2], words[at + 1]] : [words[at - 1], words[at + 1], words[at - 2]]).find((w) => /^\d{1,2}$/.test(w ?? '')) : undefined
      if (d) {
        day = recent(i + 1, Number(d))
        text = cjk ? text.replace(cjk[0], ' ') : text.replace(words[at], ' ').replace(new RegExp(`(^|\\D)${d}(?=\\D|$)`), '$1 ')
      }
    }
  }
  // Tuesday: the last one.
  if (!day) {
    const week = weekdays()
    const only = (x: string) => week.filter((y) => y.startsWith(x)).length === 1
    const i = week.findIndex(
      (w) =>
        has(text, w) ||
        has(text, w.replace(/^星期/, '周').replace(/曜日$/, '曜')) ||
        // "Tue", and languages that change the end of the word: "в среду" for среда.
        (text.match(WORDS) ?? []).some((x) => (x.length > 2 && w.startsWith(x) && only(x) && !has(text, t('words_morning'))) || (x.length > 3 && x.length === w.length && x.slice(0, -1) === w.slice(0, -1) && only(x.slice(0, -1)))),
    )
    if (i >= 0) {
      const today = (new Date(now.day + 'T12:00:00Z').getUTCDay() + 6) % 7
      day = addDays(now.day, -((today - i + 7) % 7 || 7))
    }
  }

  // The hour.
  const [morning, afternoon, evening, night] = [has(text, t('words_morning')), has(text, t('words_afternoon')), has(text, t('words_evening')), has(text, t('words_night'))]
  const half = has(text, t('words_half'))
  // A number alone may well be a part of the title: something else must say that it is an hour.
  const clear = !!day || morning || afternoon || evening || night || half || has(text, t('words_around')) || /^\s*\d+\s*$/.test(text)
  let at: number | undefined
  let or: number | undefined
  if (has(text, t('words_noon'))) at = 720
  else if (has(text, t('words_midnight'))) at = 0
  else {
    const exact = text.match(/(\d{1,2})\s*(?:[:.h時时点]|uhr)\s*(\d{2})/) ?? text.match(/(\d{1,2})()(?!\d)/)
    let h = !clear && !exact?.[2] && !/\d\s*(?:[ap]\.?\s?m\b|[時时点])/.test(text) ? undefined : exact ? Number(exact[1]) : hourWord(text)
    if (h !== undefined && h <= 24) {
      let m = Number(exact?.[2] || 0)
      if (!m && half) {
        m = 30
        if (/^(de|nl|pl|uk)/.test(locale)) h = (h + 23) % 24 // halb vier: half an hour before four
      }
      const m12 = text.match(/\d\s*([ap])\.?\s?m\b/)?.[1]
      const sure = (exact && (exact[2] !== '' || Number(exact[1]) > 12)) || h > 12
      if (m12) h = (h % 12) + (m12 === 'p' ? 12 : 0)
      else if (h <= 12) {
        if (afternoon || (evening && h >= 4)) h = (h % 12) + 12
        else if (night) h = h >= 8 && h < 12 ? h + 12 : h % 12
        else if (!morning && !sure) {
          // Around three is more often in the afternoon. The other one stays a tap away.
          const other = (h + 12) % 24
          ;[h, or] = h < 8 || h === 12 ? [h === 12 ? 12 : other, (h === 12 ? 0 : h) * 60 + m] : [h, other * 60 + m]
        }
      }
      at = (h % 24) * 60 + m
    } else if (morning) at = 540
    else if (afternoon) at = 900
    else if (evening) at = 1230
    else if (night) at = 60
  }
  if (!day && at === undefined) return null
  if (day > now.day) return null
  // Without a day it is the last time it was that hour.
  const last = (x: number) => ({ day: day || (x > now.at ? addDays(now.day, -1) : now.day), at: x })
  return at === undefined ? { day } : { ...last(at), ...(or !== undefined && { or: last(or) }) }
}

/** One, two, three… as words. */
function hourWord(text: string): number | undefined {
  const list = t('words_hours').split('|')
  for (let i = list.length; i > 0; i--) if (has(text, list[i - 1])) return i // from twelve down: "on bir" is eleven, not one
  return undefined
}
