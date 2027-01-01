import { Check, ChevronRight, CloudOff, Flag, Pause, Play, Timer, Undo2 } from 'lucide-react'
import { useEffect, useReducer, useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { clockOf, fold, told } from '@/lib/match'
import type { Keeper, Match, Standing } from '@/lib/match'
import { says } from '@/lib/score'
import { Button, Input, confirm, cx } from '.'

const big = 'flex min-h-20 min-w-0 flex-1 basis-32 flex-col items-center justify-center rounded-panel px-2 py-3 text-lg leading-tight font-bold'

/** The clock of a match, which goes on by itself. */
export function MatchClock({ m, s, now, className }: { m: Match; s: Standing; now: () => number; className?: string }) {
  const [, tick] = useReducer((n: number) => n + 1, 0)
  useEffect(() => {
    if (!s.running) return
    const timer = setInterval(tick, 200)
    return () => clearInterval(timer)
  }, [s.running])
  return <span className={cx('num', className)}>{says(clockOf(m, s), now())}</span>
}

/** The big buttons of who keeps the score: at the desk, and on the phone of a friend. */
export function MatchBoard({ k, roomy }: { k: Keeper; roomy?: boolean }) {
  const [asked, ask] = useState<string | null>(null) // the goal that wants a name
  const [clock, setClock] = useState(false)
  const m = k.match
  if (!m) return null
  const steps = k.all()
  const s = fold(m, steps)
  const set = m.sport === 'volleyball'
  const p = m.periods[s.period]
  const next = m.periods[s.period + 1]
  const shown = p?.apart ? s.apart : s.points
  const names = [...new Set(s.goals.filter((g) => g.who).map((g) => g.who))]
  const goal = s.goals.find((g) => g.op === asked)
  const apart = p?.apart || s.apart[0] + s.apart[1] > 0
  return (
    <div className="grid gap-4">
      <div className="grid grid-cols-[1fr_auto_1fr] items-center gap-x-3 text-center">
        <p className="min-w-0 text-lg leading-tight font-bold break-words">{m.home}</p>
        <p className={cx('num wide leading-none font-extrabold whitespace-nowrap', roomy ? 'text-6xl' : 'text-5xl')}>
          {(set ? s.sets : s.points).join(' – ')}
        </p>
        <p className="min-w-0 text-lg leading-tight font-bold break-words">{m.away}</p>
        <p className="num col-span-3 mt-2 flex flex-wrap items-baseline justify-center gap-x-3 font-semibold">
          {(set || apart) && !s.over && <span className="text-2xl">{(set ? s.points : s.apart).join(' – ')}</span>}
          {m.timed && !p?.apart && <MatchClock m={m} s={s} now={k.now} className="text-2xl" />}
          <span>{s.over ? t('final_score') : p?.name}</span>
        </p>
      </div>
      {!s.over && (
        <div className="grid grid-cols-2 gap-3">
          {[m.home, m.away].map((name, team) => (
            <div key={team} role="group" aria-label={name} className="flex min-w-0 flex-wrap gap-2">
              {(m.sport === 'basketball' ? [1, 2, 3] : [1]).map((points) => (
                <button
                  key={points}
                  type="button"
                  className={cx(big, m.sport === 'basketball' && 'basis-12', team ? 'bg-sunken hover:bg-brand-soft' : 'bg-brand text-on-brand hover:brightness-95')}
                  aria-label={m.sport === 'basketball' ? t('n_points_for_team', { n: points, team: name }) : undefined}
                  onClick={() => {
                    const op = k.do('score', { team, points })
                    if (!set && !p?.apart) ask(op)
                    if (navigator.vibrate) navigator.vibrate(40)
                  }}
                >
                  <span className="num text-3xl">+{points}</span>{' '}
                  {m.sport !== 'basketball' && <span className="w-full truncate text-sm">{name}</span>}
                </button>
              ))}
            </div>
          ))}
        </div>
      )}
      {goal && (
        <form
          key={goal.op}
          className="grid gap-2 rounded-ctl bg-brand-soft p-3"
          onSubmit={(e) => {
            e.preventDefault()
            const who = String(new FormData(e.currentTarget).get('who') ?? '').trim()
            if (who) k.do('who', { target: goal.op, who })
            ask(null)
          }}
        >
          <label className="text-sm font-semibold" htmlFor={`who-${goal.op}`}>
            {t('who_scored_for_team', { team: goal.team ? m.away : m.home })}
          </label>
          <div className="flex gap-2">
            <Input id={`who-${goal.op}`} name="who" maxLength={40} autoComplete="off" autoCapitalize="words" className="min-h-11 min-w-0 flex-1" />
            <Button type="submit" variant="primary" icon={<Check className="size-4" />}>
              {t('save')}
            </Button>
          </div>
          {!!names.length && (
            <div className="flex flex-wrap gap-2">
              {names.slice(-6).map((who) => (
                <Button key={who} small onClick={() => (k.do('who', { target: goal.op, who }), ask(null))}>
                  {who}
                </Button>
              ))}
            </div>
          )}
        </form>
      )}
      <div className="flex flex-wrap gap-2">
        {m.timed && !s.over && !p?.apart && (
          <>
            <Button variant={s.running ? undefined : 'primary'} className="min-h-12 flex-1" icon={s.running ? <Pause className="size-5" /> : <Play className="size-5" />} onClick={() => k.do(s.running ? 'stop' : 'start')}>
              {s.running ? t('stop_the_clock') : t('start_the_clock')}
            </Button>
            <Button className="min-h-12" aria-expanded={clock} icon={<Timer className="size-5" />} onClick={() => setClock(!clock)}>
              {t('correct_it')}
            </Button>
          </>
        )}
        {next && !s.over && (
          <Button
            className="min-h-12 flex-1"
            icon={<ChevronRight className="size-5" />}
            onClick={async () => {
              if (m.timed && s.running && !(await confirm({ title: t('go_to_name', { name: next.name }), body: t('the_clock_is_still_running'), action: t('go_to_name', { name: next.name }) }))) return
              k.do('period', { period: s.period + 1 })
            }}
          >
            {t('go_to_name', { name: next.name })}
          </Button>
        )}
      </div>
      {clock && m.timed && !s.over && (
        <div role="group" aria-label={t('correct_it')} className="grid grid-cols-4 gap-2">
          {[-60, -5, 5, 60].map((d) => (
            <Button key={d} className="num" aria-label={d < 0 ? plural(-d, 'n_seconds_back') : plural(d, 'n_seconds_forward')} onClick={() => k.do('clock', { ms: Math.max(0, Math.round(s.ms + (s.running ? k.now() - s.at : 0) + (m.down ? -d : d) * 1000)) })}>
              {d < 0 ? '−' : '+'}
              {Math.abs(d) === 60 ? '1:00' : '0:05'}
            </Button>
          ))}
        </div>
      )}
      <div className="flex flex-wrap gap-2">
        <Button className="min-h-12 min-w-0 flex-1" disabled={!s.last} icon={<Undo2 className="size-5" />} onClick={() => (k.do('undo', { target: s.last!.op }), ask(null))}>
          <span className="min-w-0 truncate">{s.last ? t('take_back_what', { what: told(m, s, s.last) }) : t('nothing_to_take_back')}</span>
        </Button>
        {!s.over && s.started && (
          <Button
            className="min-h-12"
            icon={<Flag className="size-5" />}
            onClick={async () => {
              if (await confirm({ title: t('is_the_match_over'), body: t('the_result_is_n', { result: `${m.home} ${(set ? s.sets : shown).join(' – ')} ${m.away}` }), action: t('end_the_match') })) k.do('end')
            }}
          >
            {t('end_the_match')}
          </Button>
        )}
      </div>
      <p role="status" className={cx('flex items-center gap-2 text-sm', k.online ? 'text-muted' : 'font-semibold')}>
        {!k.online && <CloudOff className="size-4 shrink-0" aria-hidden />}
        {!k.online ? (k.waiting.length ? plural(k.waiting.length, 'no_line_n_things_wait') : t('no_line_go_on')) : k.waiting.length ? t('sending') : t('everything_arrived')}
      </p>
    </div>
  )
}
