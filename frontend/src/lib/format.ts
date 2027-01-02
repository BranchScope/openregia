import { lang, locale, plural, t } from '@/lib/i18n'

/** 3:42 or 1:02:03 */
export function clock(sec: number | null | undefined): string {
  if (sec == null || !isFinite(sec)) return '–'
  const s = Math.max(0, Math.round(sec))
  const h = Math.floor(s / 3600)
  const m = Math.floor(s / 60) % 60
  const r = String(s % 60).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${r}` : `${m}:${r}`
}

/** 2 h 5 min */
export function span(sec: number): string {
  if (sec < 60) return `${Math.round(sec)} s`
  const m = Math.round(sec / 60)
  if (m < 60) return `${m} min`
  const h = Math.floor(m / 60)
  if (h < 48) return m % 60 ? `${h} h ${m % 60} min` : `${h} h`
  const days = Math.floor(h / 24).toLocaleString(locale, { style: 'unit', unit: 'day', unitDisplay: 'long' })
  return h % 24 ? `${days} ${h % 24} h` : days
}

export function bytes(n: number): string {
  if (!n) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(u.length - 1, Math.floor(Math.log2(n) / 10))
  const v = n / 1024 ** i
  return `${v.toLocaleString(locale, { maximumFractionDigits: v < 10 && i > 1 ? 1 : 0 })} ${u[i]}`
}

/** "a, b and c" */
export const listed = (l: string[]) => new Intl.ListFormat(locale, { type: 'conjunction' }).format(l)
export const int = (n: number) => Math.round(n).toLocaleString(locale)
export const dec = (n: number, d = 1) => n.toLocaleString(locale, { maximumFractionDigits: d })

/** A sum written in cents, as people read it. */
export const money = (cents: number, currency: string) => (cents / 100).toLocaleString(locale, { style: 'currency', currency, minimumFractionDigits: cents % 100 ? 2 : 0, maximumFractionDigits: cents % 100 ? 2 : 0 })

type T = string | number | Date
/** 2:30 PM or 14:30, as people write it in the reader's country. */
const h12 = !!new Intl.DateTimeFormat(locale, { hour: 'numeric' }).resolvedOptions().hour12
const CLOCK = { hour: h12 ? 'numeric' : '2-digit', minute: '2-digit', hourCycle: h12 ? 'h12' : 'h23' } as const
export const hour = (x: T, tz?: string) => new Date(x).toLocaleTimeString(locale, { ...CLOCK, timeZone: tz })
export const hourSec = (x: T, tz?: string) => new Date(x).toLocaleTimeString(locale, { ...CLOCK, second: '2-digit', timeZone: tz })
/** Hours after midnight, with decimals: 14.5 → 2:30 PM or 14:30. */
export const timeOfDay = (h: number) => hour(Date.UTC(2024, 0, 1, 0, Math.round(h * 60)), 'UTC')
/** 7:00 – 10:00 AM or 07:00–10:00. Across midnight it is two separate times, or the browser would add the dates. */
export const hourRange = (a: T, b: T, tz?: string) => (date(a, { timeZone: tz }) === date(b, { timeZone: tz }) ? new Intl.DateTimeFormat(locale, { ...CLOCK, timeZone: tz }).formatRange(new Date(a), new Date(b)) : `${hour(a, tz)}${h12 ? '\u2009–\u2009' : '–'}${hour(b, tz)}`)
/** The same with hours after midnight, decimals included. */
export const timeRange = (a: number, b: number) => hourRange(Date.UTC(2024, 0, 1, 0, Math.round(a * 60)), Date.UTC(2024, 0, 1, 0, Math.round(b * 60)), 'UTC')
/** The shortest way to say it, for tight spaces: 7 – 10 AM or 7–10. */
export const shortRange = (a: number, b: number) => {
  if (a % 1 || b % 1) return timeRange(a, b)
  if (!h12) return `${a}–${b}`
  return new Intl.DateTimeFormat(locale, { hour: 'numeric', hourCycle: 'h12', timeZone: 'UTC' }).formatRange(Date.UTC(2024, 0, 1, a), Date.UTC(2024, 0, 1, b === 24 ? 0 : b))
}
/** 14 → 2 PM or 14:00 */
export const hourMark = (h: number) => (h12 ? new Date(Date.UTC(2024, 0, 1, h)).toLocaleTimeString(locale, { hour: 'numeric', hourCycle: 'h12', timeZone: 'UTC' }) : timeOfDay(h))
/** For tight scales, just the number: every six hours it also says AM or PM. */
export const hourTick = (h: number) => (!h12 ? String(h) : h % 6 ? String(h % 12 || 12) : hourMark(h))
export const date = (x: T, o: Intl.DateTimeFormatOptions = {}) => new Date(x).toLocaleDateString(locale, o)
export const day = (x: T, tz?: string) => date(x, { day: 'numeric', month: 'short', year: 'numeric', timeZone: tz })
export const dayShort = (x: T, tz?: string) => date(x, { weekday: 'short', day: 'numeric', month: 'short', timeZone: tz })
/** How long something is kept: whole days when they are whole. */
export const keptFor = (hours: number) => (hours % 24 ? plural(hours, 'n_hours') : plural(hours / 24, 'n_days'))
export const dateTime = (x: T, tz?: string) => `${day(x, tz)}, ${hour(x, tz)}`

const relative = new Intl.RelativeTimeFormat(locale, { style: 'short' })
export function ago(x: T): string {
  const s = (Date.now() - new Date(x).getTime()) / 1000
  if (s < 45) return t('just_now')
  if (s < 3600) return relative.format(-Math.max(1, Math.round(s / 60)), 'minute')
  if (s < 86400) return relative.format(-Math.round(s / 3600), 'hour')
  if (s < 86400 * 7) return relative.format(-Math.round(s / 86400), 'day')
  return day(x)
}

/** 930 → "09:30", the value of a time field. */
export const hhmm = (n: number) => `${String(Math.floor(n / 100)).padStart(2, '0')}:${String(n % 100).padStart(2, '0')}`
/** 930 → 9:30 AM or 09:30, for people. */
export const showHhmm = (n: number) => timeOfDay(Math.floor(n / 100) + (n % 100) / 60)
export const fromHhmm = (s: string) => {
  const [h, m] = s.split(':').map(Number)
  return (h || 0) * 100 + (m || 0)
}

/** The day of a date written as 2027-01-31, at midnight here. */
export const dateOf = (iso: string) => new Date(+iso.slice(0, 4), +iso.slice(5, 7) - 1, +iso.slice(8, 10))
export const isoDay = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
export function addDays(d: Date, n: number): Date {
  const x = new Date(d)
  x.setDate(x.getDate() + n)
  return x
}

const region = new Intl.DisplayNames([lang], { type: 'region' })
export function country(code: string): string {
  if (!code) return t('unknown')
  try {
    return region.of(code) ?? code
  } catch {
    return code
  }
}

/** Monday to Sunday, capitalized. */
export const DAYS = Array.from({ length: 7 }, (_, i) => {
  const d = date(Date.UTC(2024, 0, 1 + i), { weekday: 'long', timeZone: 'UTC' })
  return d[0].toLocaleUpperCase(locale) + d.slice(1)
})
export const songLabel = (s: { title: string; artist: string }) => (s.artist ? `${s.artist} – ${s.title}` : s.title)

/** The wall clock of the station as the field wants it, and back. */
export function wall(at: Date, tz?: string) {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(at).map((x) => [x.type, x.value]))
  return `${p.year}-${p.month}-${p.day}T${p.hour}:${p.minute}`
}
export function instant(s: string, tz?: string) {
  const at = Date.parse(s + ':00Z')
  const ahead = (x: number) => Date.parse(wall(new Date(x), tz) + ':00Z') - x
  const first = at - ahead(at) // near the night the clocks change, the first guess may have fallen on the other side of it
  const second = at - ahead(first)
  return new Date(wall(new Date(second), tz) === s ? second : Math.max(first, second)) // an hour that is skipped is the one after it
}
