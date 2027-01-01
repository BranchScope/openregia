// What who watches a match needs: how it stands, and its clock.

/** It said ms at the moment at. See MatchClock in backend/internal/video/score.go. */
export interface Clock {
  ms: number
  at: number
  running: boolean
  down: boolean
  base: number
  length: number
}
export interface PublicMatch {
  id: number
  sport: string
  home: string
  away: string
  score: [number, number]
  set?: [number, number]
  past?: [number, number][]
  apart?: [number, number]
  period: string
  clock?: Clock
  scorers: [string[], string[]]
  started: boolean
  over: boolean
  last?: { team: number; who: string; at: number }
}

const MIN = 60_000
const say = (ms: number) => `${String(Math.floor(ms / MIN)).padStart(2, '0')}:${String(Math.floor(ms / 1000) % 60).padStart(2, '0')}`

/** What a clock says at a moment of the server. */
export function says(c: Clock, now: number) {
  const ms = c.ms + (c.running ? Math.max(0, now - c.at) : 0)
  if (c.down) return say(Math.ceil(Math.max(0, c.length - ms) / 1000) * 1000)
  if (c.length > 0 && ms >= c.length) return `${say(c.base + c.length)} +${say(ms - c.length).slice(1)}`
  return say(c.base + ms)
}
