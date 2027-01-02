import { radio, remember } from '@/lib/radio'
import { wall } from '@/lib/format'

/**
 * How long somebody listened with this browser, for the story of their year. It is counted only for who keeps a list of tracks, it
 * stays here, and nobody else ever reads it: not even the station.
 */
export interface Tally {
  year: number
  seconds: number
  hours: number[] // seconds, by hour of the day at the station
  days: number
  day: string // the last one that was counted
  nights: number
  night: string
}
const slot = (short: string) => `openregia-year-${short}`

export function tallies(short: string): Tally[] {
  try {
    const l = JSON.parse(remember.read(slot(short), '[]'))
    return Array.isArray(l) ? l.filter((x) => x?.hours?.length === 24) : []
  } catch {
    return []
  }
}
export const forgetTally = (short: string) => remember.write(slot(short), '')

/** Some more seconds, at a moment written as the station reads it: 2026-12-31T23:40. */
export function add(l: Tally[], at: string, seconds: number): Tally[] {
  const year = Number(at.slice(0, 4))
  const day = at.slice(0, 10)
  const h = Number(at.slice(11, 13))
  const was = l.find((x) => x.year === year) ?? { year, seconds: 0, hours: Array<number>(24).fill(0), days: 0, day: '', nights: 0, night: '' }
  const x = { ...was, seconds: was.seconds + seconds, hours: was.hours.map((v, i) => (i === h ? v + seconds : v)) }
  if (x.day !== day) Object.assign(x, { day, days: x.days + 1 })
  if (h < 5 && x.night !== day) Object.assign(x, { night: day, nights: x.nights + 1 })
  return [x, ...l.filter((y) => y.year !== year)].sort((a, b) => b.year - a.year).slice(0, 2) // this year and the one before
}

const STEP = 60
let who: { short: string; tz?: string } | null = null
let timer = 0
/** Called by the pages of a station. One clock for all of them, because the sound goes on from one page to the other. */
export function keepTally(short: string, tz?: string) {
  who = { short, tz }
  timer ||= window.setInterval(() => {
    const r = radio().s
    if (!who || r.state !== 'on' || r.file || !remember.read(`openregia-hearts-${who.short}`, '')) return
    remember.write(slot(who.short), JSON.stringify(add(tallies(who.short), wall(new Date(), who.tz), STEP)))
  }, STEP * 1000)
}
