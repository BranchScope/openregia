/** 3:42 oppure 1:02:03 */
export function clock(sec: number | null | undefined): string {
  if (sec == null || !isFinite(sec)) return '–'
  const s = Math.max(0, Math.round(sec))
  const h = Math.floor(s / 3600)
  const m = Math.floor(s / 60) % 60
  const r = String(s % 60).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${r}` : `${m}:${r}`
}

/** 2 ore e 5 min */
export function span(sec: number): string {
  if (sec < 60) return `${Math.round(sec)} s`
  const m = Math.round(sec / 60)
  if (m < 60) return `${m} min`
  const h = Math.floor(m / 60)
  if (h < 48) return m % 60 ? `${h} h ${m % 60} min` : `${h} h`
  const d = Math.floor(h / 24)
  return h % 24 ? `${d} g ${h % 24} h` : `${d} g`
}

export function bytes(n: number): string {
  if (!n) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(u.length - 1, Math.floor(Math.log2(n) / 10))
  const v = n / 1024 ** i
  return `${v.toLocaleString('it-IT', { maximumFractionDigits: v < 10 && i > 1 ? 1 : 0 })} ${u[i]}`
}

export const int = (n: number) => Math.round(n).toLocaleString('it-IT')
export const dec = (n: number, d = 1) => n.toLocaleString('it-IT', { maximumFractionDigits: d })

type T = string | number | Date
export const hour = (t: T, tz?: string) => new Date(t).toLocaleTimeString('it-IT', { hour: '2-digit', minute: '2-digit', timeZone: tz })
export const hourSec = (t: T, tz?: string) => new Date(t).toLocaleTimeString('it-IT', { timeZone: tz })
export const day = (t: T, tz?: string) => new Date(t).toLocaleDateString('it-IT', { day: 'numeric', month: 'short', year: 'numeric', timeZone: tz })
export const dayShort = (t: T, tz?: string) => new Date(t).toLocaleDateString('it-IT', { weekday: 'short', day: 'numeric', month: 'short', timeZone: tz })
export const dateTime = (t: T, tz?: string) => `${day(t, tz)}, ${hour(t, tz)}`

export function ago(t: T): string {
  const s = (Date.now() - new Date(t).getTime()) / 1000
  if (s < 45) return 'adesso'
  if (s < 3600) return `${Math.max(1, Math.round(s / 60))} min fa`
  if (s < 86400) return `${Math.round(s / 3600)} h fa`
  if (s < 86400 * 7) return `${Math.round(s / 86400)} g fa`
  return day(t)
}

/** 930 → "09:30" */
export const hhmm = (n: number) => `${String(Math.floor(n / 100)).padStart(2, '0')}:${String(n % 100).padStart(2, '0')}`
export const fromHhmm = (s: string) => {
  const [h, m] = s.split(':').map(Number)
  return (h || 0) * 100 + (m || 0)
}

export const isoDay = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
export function addDays(d: Date, n: number): Date {
  const x = new Date(d)
  x.setDate(x.getDate() + n)
  return x
}

const region = new Intl.DisplayNames(['it'], { type: 'region' })
export function country(code: string): string {
  if (!code) return 'Sconosciuto'
  try {
    return region.of(code) ?? code
  } catch {
    return code
  }
}

export const plural = (n: number, one: string, many: string) => `${n.toLocaleString('it-IT')} ${n === 1 ? one : many}`
export const DAYS = ['Lunedì', 'Martedì', 'Mercoledì', 'Giovedì', 'Venerdì', 'Sabato', 'Domenica']
export const songLabel = (s: { title: string; artist: string }) => (s.artist ? `${s.artist} – ${s.title}` : s.title)
