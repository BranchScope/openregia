// Live sports: what happened in a match is a list of steps, and how it stands is worked out from all of them. The server does the same
// sums for who watches (backend/internal/core/match.go); here they are done also while there is no line, with the steps that wait.
import { t } from './i18n'
import { ApiError } from './api'
import type { Clock } from './score'

export interface Period {
  name: string
  minutes: number
  apart: boolean
}
export type Sport = 'football' | 'basketball' | 'volleyball' | 'other'
export interface Match {
  id: number
  sport: Sport
  home: string
  away: string
  periods: Period[]
  timed: boolean
  down: boolean
  pad_id: number
  page: boolean
  video: boolean
  key: string
  is_on: boolean
  score: string
  over_at: string | null
  session_id: number
  created_at: string
}
export type Kind = 'score' | 'who' | 'start' | 'stop' | 'clock' | 'period' | 'end' | 'undo'
export interface Step {
  op: string
  kind: Kind
  team?: number
  points?: number
  who?: string
  period?: number
  ms?: number
  target?: string
  by?: string
  at: string
}
export interface Scored {
  op: string
  team: number
  points: number
  who: string
  minute: string
}
export interface Standing {
  points: [number, number]
  sets: [number, number]
  past: [number, number][]
  apart: [number, number]
  period: number
  ms: number
  at: number
  running: boolean
  started: boolean
  over: boolean
  goals: Scored[]
  /** The last thing that can be taken back. */
  last?: Step
}
const MIN = 60_000
const earlier = (m: Match, i: number) => m.periods.slice(0, i).reduce((n, p) => n + p.minutes * MIN, 0)

function minuteOf(m: Match, period: number, ms: number) {
  if (!m.timed || m.down) return ''
  const n = Math.floor(ms / MIN) + 1
  const b = earlier(m, period) / MIN
  const l = m.periods[period]?.minutes ?? 0
  return l > 0 && n > l ? `${b + l}+${n - l}'` : `${b + n}'`
}

export function fold(m: Match, steps: Step[]): Standing {
  const list = steps.map((x) => ({ x, at: Date.parse(x.at) })).sort((a, b) => a.at - b.at || (a.x.op < b.x.op ? -1 : 1))
  const gone = new Set(steps.filter((x) => x.kind === 'undo').map((x) => x.target))
  const who = new Map(list.filter(({ x }) => x.kind === 'who' && !gone.has(x.op)).map(({ x }) => [x.target, x.who ?? '']))
  const s: Standing = { points: [0, 0], sets: [0, 0], past: [], apart: [0, 0], period: 0, ms: 0, at: 0, running: false, started: false, over: false, goals: [] }
  const closeSet = () => {
    if (m.sport !== 'volleyball' || !(s.points[0] || s.points[1])) return
    s.past.push(s.points)
    if (s.points[0] !== s.points[1]) s.sets[s.points[0] > s.points[1] ? 0 : 1]++
    s.points = [0, 0]
  }
  const ms = (at: number) => s.ms + (s.running ? Math.max(0, at - s.at) : 0)
  for (const { x, at } of list) {
    if (gone.has(x.op) || x.kind === 'undo' || x.kind === 'who') continue
    s.last = x
    if (x.kind === 'start' || x.kind === 'score' || x.kind === 'period') s.started = true
    const team = x.team ? 1 : 0
    if (x.kind === 'score') {
      const points = x.points ?? 1
      if (m.periods[s.period]?.apart) s.apart[team] += points
      else {
        s.points[team] += points
        s.goals.push({ op: x.op, team, points, who: who.get(x.op) ?? x.who ?? '', minute: minuteOf(m, s.period, ms(at)) })
      }
    } else if (x.kind === 'start') {
      if (!s.running) [s.running, s.at] = [true, at]
      s.over = false
    } else if (x.kind === 'stop') [s.ms, s.running, s.at] = [ms(at), false, at]
    else if (x.kind === 'clock') [s.ms, s.at] = [x.ms ?? 0, at]
    else if (x.kind === 'period') {
      if ((x.period ?? 0) !== s.period) {
        closeSet()
        ;[s.period, s.ms, s.running, s.at] = [x.period ?? 0, 0, false, at]
      }
      s.over = false
    } else if (x.kind === 'end') {
      closeSet()
      ;[s.ms, s.running, s.at, s.over] = [ms(at), false, at, true]
    }
  }
  return s
}

export const clockOf = (m: Match, s: Standing): Clock => ({ ms: s.ms, at: s.at, running: s.running, down: m.down, base: m.down ? 0 : earlier(m, s.period), length: (m.periods[s.period]?.minutes ?? 0) * MIN })

interface View {
  match: Match
  steps?: Step[]
  rev: number
  now: number
}
type Waiting = Step & { tapped: number }

/** Keeps the score of a match: every tap counts at once, and goes to the server as soon as there is a line. */
export class Keeper {
  match?: Match
  steps: Step[] = []
  waiting: Waiting[] = []
  /** The server answered the last time. */
  online = true
  /** The link does not work any more. */
  gone = ''
  onchange = () => {}
  private rev = -1
  private skew = 0
  private trip = Infinity
  private timer = 0
  private busy = false
  private again = false
  private tries = 0
  private closed = false

  /** send hands over what happened since the last answer. name: where it waits, if the page is closed meanwhile. */
  constructor(
    private send: (ops: object[], rev: number, signal: AbortSignal) => Promise<View>,
    private name: string,
  ) {
    try {
      const was = JSON.parse(localStorage.getItem(name) ?? '{}')
      this.waiting = was.waiting ?? []
      this.steps = was.steps ?? []
      this.match = was.match
      this.skew = was.skew ?? 0
    } catch {
      /* private browsing */
    }
    addEventListener('online', this.wake)
    document.addEventListener('visibilitychange', this.wake)
    void this.sync()
  }
  private wake = () => {
    if (document.hidden) return
    this.tries = 0
    void this.sync()
  }
  /** The time of the server. */
  now = () => Date.now() + this.skew
  all = (): Step[] => [...this.steps, ...this.waiting.filter((w) => !this.steps.some((x) => x.op === w.op))]
  do(kind: Kind, more: Partial<Step> = {}) {
    const tapped = Date.now()
    const op = `${tapped.toString(36)}-${crypto.getRandomValues(new Uint32Array(2)).join('').slice(0, 14).padEnd(8, '0')}`
    this.waiting.push({ op, kind, ...more, at: new Date(tapped + this.skew).toISOString(), tapped })
    this.keep()
    this.tries = 0
    void this.sync()
    return op
  }
  async sync(): Promise<void> {
    if (this.busy) {
      this.again = true
      return
    }
    clearTimeout(this.timer)
    this.busy = true
    const sent = this.waiting.slice(0, 200)
    const t0 = Date.now()
    try {
      const v = await this.send(
        sent.map(({ tapped, at: _, ...x }) => ({ ...x, ago: Math.max(0, Date.now() - tapped) })),
        this.rev,
        AbortSignal.timeout(8000),
      )
      if (this.closed) return
      const trip = Date.now() - t0
      if (trip <= this.trip * 1.5) { // the quickest answers say best what time it is there
        this.trip = trip
        this.skew = v.now - (t0 + trip / 2)
      }
      this.match = v.match
      if (v.steps || v.rev === 0) this.steps = v.steps ?? []
      this.rev = v.rev
      const done = new Set(sent.map((x) => x.op))
      this.waiting = this.waiting.filter((x) => !done.has(x.op))
      this.online = true
      this.gone = ''
      this.tries = 0
    } catch (e) {
      if (this.closed) return
      if (e instanceof ApiError && e.code === 'gone') this.gone = e.message
      else if (e instanceof ApiError && e.status === 400 && sent.length) { // these will never be taken: better to say it than to hold the others
        const bad = new Set(sent.map((x) => x.op))
        this.waiting = this.waiting.filter((x) => !bad.has(x.op))
        this.gone = e.message
      } else this.online = false
      this.tries++
    } finally {
      this.busy = false
    }
    this.keep()
    if (this.again) {
      this.again = false
      return void this.sync()
    }
    this.timer = window.setTimeout(() => void this.sync(), this.tries ? Math.min(6000, 700 * this.tries) : document.hidden && !this.waiting.length ? 20_000 : 3000)
  }
  private keep() {
    try {
      localStorage.setItem(this.name, JSON.stringify({ waiting: this.waiting, steps: this.steps, match: this.match, skew: this.skew }))
    } catch {
      /* private browsing */
    }
    this.onchange()
  }
  close() {
    this.closed = true
    clearTimeout(this.timer)
    removeEventListener('online', this.wake)
    document.removeEventListener('visibilitychange', this.wake)
  }
}

/** What a step was, in words. */
export function told(m: Match, s: Standing, x: Step): string {
  const team = x.team ? m.away : m.home
  if (x.kind === 'score') {
    const g = s.goals.find((y) => y.op === x.op)
    return [(x.points ?? 1) > 1 || m.sport === 'basketball' ? t('n_points_for_team', { n: x.points ?? 1, team }) : m.sport === 'football' ? t('goal_of_team', { team }) : t('point_for_team', { team }), g?.who, g?.minute].filter(Boolean).join(' · ')
  }
  if (x.kind === 'start') return t('the_clock_started')
  if (x.kind === 'stop') return t('the_clock_stopped')
  if (x.kind === 'clock') return t('the_clock_was_set')
  if (x.kind === 'period') return m.periods[x.period ?? 0]?.name ?? ''
  return t('end_of_the_match')
}

/** The periods of each sport, as they usually are. */
export const usual = (sport: Sport): Pick<Match, 'periods' | 'timed' | 'down'> => {
  const p = (name: string, minutes = 0, apart = false) => ({ name, minutes, apart })
  if (sport === 'football') return { timed: true, down: false, periods: [p(t('first_half'), 45), p(t('second_half'), 45), p(t('first_extra_time'), 15), p(t('second_extra_time'), 15), p(t('penalties'), 0, true)] }
  if (sport === 'basketball') return { timed: true, down: true, periods: [...[1, 2, 3, 4].map((n) => p(t('quarter_n', { n }), 10)), p(t('overtime'), 5)] }
  if (sport === 'volleyball') return { timed: false, down: false, periods: [1, 2, 3, 4, 5].map((n) => p(t('set_n', { n }))) }
  return { timed: true, down: false, periods: [p(t('first_half')), p(t('second_half'))] }
}
