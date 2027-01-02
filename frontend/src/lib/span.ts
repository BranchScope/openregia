import type { Span } from './types'

export const SPANS = ['always', 'today', 'weekend', 'sunday', 'week', 'dates'] as const
export type SpanKind = (typeof SPANS)[number]

/** From and until of the choices that take one click, in the time of whoever chooses. */
export function spanOf(kind: SpanKind, now = new Date()): Span {
  const week = now.getDay() // 0 is Sunday
  const day = (n: number, hour = 0) => new Date(now.getFullYear(), now.getMonth(), now.getDate() + n, hour)
  const until = (d: Date) => ({ until: d.toISOString() })
  switch (kind) {
    case 'today':
      return until(day(1))
    case 'weekend': {
      const monday = week === 0 ? 1 : 8 - week
      return week === 0 || week === 6 ? until(day(monday)) : { from: day(monday - 2).toISOString(), ...until(day(monday)) }
    }
    case 'sunday': {
      const sunday = (7 - week) % 7
      return until(day(sunday, 20) > now ? day(sunday, 20) : day(sunday + 7, 20))
    }
    case 'week':
      return until(new Date(now.getFullYear(), now.getMonth(), now.getDate() + 7, now.getHours(), now.getMinutes()))
    default:
      return {}
  }
}
