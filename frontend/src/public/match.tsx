import { useEffect, useReducer } from 'react'
import { t } from '@/lib/i18n'
import { says } from '@/lib/score'
import type { Clock, PublicMatch } from '@/lib/score'

/** A match that the station is telling. skew: how wrong the clock of this device is. */
export function LiveMatch({ m, skew }: { m: PublicMatch; skew: number }) {
  const [, tick] = useReducer((n: number) => n + 1, 0)
  const runs = m.clock?.running
  useEffect(() => {
    if (!runs) return
    const timer = setInterval(tick, 250)
    return () => clearInterval(timer)
  }, [runs])
  const small = m.set ?? m.apart
  return (
    <section aria-labelledby="match" className="mb-12 rounded-panel border-2 border-brand p-5 @min-[40rem]:p-6">
      <h2 id="match" className="sr-only">
        {t('the_match_home_away', { home: m.home, away: m.away })}
      </h2>
      <div className="grid grid-cols-[1fr_auto_1fr] items-start gap-x-3 gap-y-3 @min-[40rem]:gap-x-6">
        {[0, 1].map((i) => (
          <div key={i} className={i ? 'order-3 min-w-0' : 'order-1 min-w-0 text-right'}>
            <p className="wide text-lg leading-tight font-extrabold break-words @min-[40rem]:text-2xl">{i ? m.away : m.home}</p>
            {!!m.scorers[i].length && (
              <ul className="num mt-2 text-sm text-muted" aria-label={t('who_scored')}>
                {m.scorers[i].slice(0, 12).map((x) => (
                  <li key={x} className="break-words">
                    {x}
                  </li>
                ))}
              </ul>
            )}
          </div>
        ))}
        <div className="order-2 text-center">
          <p role="status" className="num wide rounded-ctl bg-brand px-4 py-2 text-3xl leading-none font-extrabold whitespace-nowrap text-on-brand @min-[40rem]:text-5xl">
            {m.score.join(' – ')}
          </p>
          <p className="num mt-2 grid gap-0.5 font-semibold">
            {small && <span className="text-xl">{small.join(' – ')}</span>}
            {m.clock && <span className="text-xl">{says(m.clock, Date.now() + skew)}</span>}
            <span className="text-sm">{m.over ? t('final_score') : m.started ? m.period : t('it_has_not_started_yet')}</span>
          </p>
        </div>
      </div>
      {!!m.past?.length && <p className="num mt-4 text-center text-sm text-muted">{m.past.map((x) => x.join('–')).join('   ')}</p>}
    </section>
  )
}

/** What the video says of a match: see Match in backend/internal/video/score.go. */
export interface BoardView {
  home: string
  away: string
  score: [string, string]
  small: [string, string]
  period: string
  line: string
  timed: boolean
  clock: Clock
}
/** How high it is at the bottom of the video, in points of its canvas. */
export const boardHeight = (b: BoardView | null) => (b ? 56 + (b.line ? 38 : 0) : 0)

/** The result over the picture, as the server draws it: in the corner over a camera, else from side to side. */
export function Board({ b, corner, tall, px, back, ink, now, top }: { b: BoardView; corner: boolean; tall: boolean; px: (n: number) => string; back: string; ink: string; now: () => number; top?: string }) {
  const [, tick] = useReducer((n: number) => n + 1, 0)
  const runs = b.timed && b.clock.running
  useEffect(() => {
    if (!runs) return
    const timer = setInterval(tick, 250)
    return () => clearInterval(timer)
  }, [runs])
  const middle = b.small[0] || b.small[1] ? `${b.score[0]} (${b.small[0]}) – (${b.small[1]}) ${b.score[1]}` : b.score.join(' – ')
  return (
    <div role="status" className="absolute font-bold" style={{ ...(corner ? { left: '5%', top: '7%', maxWidth: '90%' } : { left: 0, right: 0, ...(tall ? { top } : { bottom: 0 }) }), color: ink, background: back }}>
      <div className="flex items-center justify-center" style={{ height: px(56), gap: px(20), padding: `0 ${px(20)}`, fontSize: px(26) }}>
        <span className="min-w-0 truncate">{b.home}</span>
        <span className="num flex h-full shrink-0 items-center whitespace-nowrap" style={{ background: ink, color: back, padding: `0 ${px(18)}`, fontSize: px(30) }}>
          {middle}
        </span>
        <span className="min-w-0 truncate">{b.away}</span>
        {b.timed && (
          <span className="num shrink-0" style={{ fontSize: px(30) }}>
            {says(b.clock, now())}
          </span>
        )}
        {b.period && (
          <span className="shrink-0 font-medium opacity-75" style={{ fontSize: px(22) }}>
            {b.period}
          </span>
        )}
      </div>
      {b.line && (
        <p className={corner ? 'truncate font-medium' : 'truncate text-center font-medium'} style={{ fontSize: px(22), height: px(38), padding: `0 ${px(20)}` }}>
          {b.line}
        </p>
      )}
    </div>
  )
}
