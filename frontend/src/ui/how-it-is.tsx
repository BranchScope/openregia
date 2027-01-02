import { Check, CircleAlert, CirclePause, Wrench } from 'lucide-react'
import type { ReactNode } from 'react'
import { date, dateTime, day, hour, int, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { Tag, cx } from '.'

// How a station is doing: for the page that everybody can open and for the panel. See core/statuspage.go.

export type Part = 'air' | 'sound' | 'video' | 'page'
type State = 'ok' | 'fault' | 'off' | 'work' | 'with'
export interface Stop {
  id: number
  what: Part
  begins: string
  ends: string | null
  why: '' | 'planned' | 'update' | 'restart' | 'spare' | 'outside'
  note: string
}
export interface Work {
  id: number
  begins: string
  ends: string
  parts: Part[]
  text: string
}
export interface HowItIs {
  name: string
  state: Exclude<State, 'with'>
  since: string | null
  from: string | null
  days: string[]
  parts: { what: Part; state: State; since: string | null; why: string; down: number[]; aside: number[]; stopped: number }[]
  stops: Stop[]
  chosen: { times: number; seconds: number }
  works: Work[]
  line: string
  line_at: string | null
  spare: boolean
  zone: string
}

export const PARTS: Record<Part, string> = { air: t('the_station_on_air'), sound: t('sound'), video: t('live_video'), page: t('the_page_of_the_station') }
const STATES: Record<State, [string, 'ok' | 'lamp' | undefined]> = { ok: [t('part_works'), 'ok'], fault: [t('part_does_not_work'), 'lamp'], off: [t('part_is_off'), undefined], work: [t('part_as_planned'), undefined], with: [t('part_with_the_station'), undefined] }
const TOLD: Record<Part, [string, string]> = {
  air: [t('the_station_is_not_on_air'), t('the_station_was_not_on_air')],
  sound: [t('there_is_no_sound'), t('there_was_no_sound')],
  video: [t('the_live_video_is_not_working'), t('the_live_video_was_not_working')],
  page: [t('the_page_does_not_open'), t('the_page_did_not_open')],
}
const WHY: Record<Stop['why'], string> = { '': '', planned: t('it_was_planned'), update: t('it_was_an_update'), restart: t('the_server_was_turned_off_and_on'), spare: t('another_server_was_ready'), outside: t('it_was_seen_from_outside') }
const WHOLE: Record<HowItIs['state'], [string, ReactNode, string]> = {
  ok: [t('everything_works'), <Check />, 'bg-ok text-white'],
  fault: [t('something_is_not_working'), <CircleAlert />, 'bg-lamp text-white'],
  work: [t('maintenance_is_going_on'), <Wrench />, 'bg-sunken text-ink'],
  off: [t('the_station_is_off_by_choice'), <CirclePause />, 'bg-sunken text-ink'],
}
const LONG = 600 // seconds

/** The same day is said once. */
const between = (a: string, b: string, tz: string) => (day(a, tz) === day(b, tz) ? `${day(a, tz)}, ${hour(a, tz)} – ${hour(b, tz)}` : `${dateTime(a, tz)} – ${dateTime(b, tz)}`)

/** In one line, whether it works. */
export function Whole({ v, children }: { v: HowItIs; children?: ReactNode }) {
  const [title, icon, look] = WHOLE[v.state]
  const now = v.works.find((w) => Date.parse(w.begins) <= Date.now())
  const broken = v.parts.filter((p) => p.state === 'fault')
  return (
    <section className="flex items-center gap-4 rounded-panel border border-line bg-surface p-5" role="status">
      <span className={cx('grid size-12 shrink-0 place-items-center rounded-full [&>svg]:size-6', look)}>{icon}</span>
      <div className="grid min-w-0 gap-1">
        <p className="wide text-xl leading-tight font-extrabold sm:text-2xl">{title}</p>
        {v.state === 'fault' && broken.map((p) => <p key={p.what}>{`${TOLD[p.what][0]}. ${t('since_time', { time: dateTime(p.since!, v.zone) })}`}</p>)}
        {v.state === 'work' && now && <p>{t('the_maintenance_ends_at', { time: dateTime(now.ends, v.zone) })}</p>}
        {v.state === 'off' && v.since && <p>{t('since_time', { time: dateTime(v.since, v.zone) })}</p>}
        {children}
      </div>
    </section>
  )
}

/** Ninety days of one thing: how tall a bar is says it too, for who does not tell the colors apart. */
function Days({ v, p }: { v: HowItIs; p: HowItIs['parts'][number] }) {
  return (
    <div className="grid gap-1">
      <svg viewBox="0 0 360 32" preserveAspectRatio="none" className="h-8 w-full" role="img" aria-label={p.stopped ? t('stopped_for_time', { time: span(p.stopped) }) : t('it_never_stopped')}>
        {v.days.map((d, i) => {
          const [down, aside] = [p.down[i], p.aside[i]]
          const name = { day: date(d + 'T12:00', { day: 'numeric', month: 'long' }) }
          const [h, look, words] =
            down < 0 ? [4, 'fill-muted/50', t('the_day_nobody_was_looking', name)] : down >= LONG ? [14, 'fill-lamp', t('the_day_it_stopped', { ...name, time: span(down) })] : down > 0 ? [23, 'fill-amber', t('the_day_it_stopped', { ...name, time: span(down) })] : aside > 0 ? [32, 'fill-muted', t('the_day_it_was_off', { ...name, time: span(aside) })] : [32, 'fill-ok', t('the_day_it_worked', name)]
          return (
            <rect key={d} x={i * 4} y={32 - h} width="3" height={h} className={look}>
              <title>{words}</title>
            </rect>
          )
        })}
      </svg>
      <p className="flex justify-between text-note text-muted">
        <span>{t('ninety_days_ago')}</span>
        <span>{t('today')}</span>
      </p>
    </div>
  )
}

export function Parts({ v }: { v: HowItIs }) {
  return (
    <>
      <ul className="grid gap-6">
        {v.parts.map((p) => (
          <li key={p.what} className="grid gap-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="font-bold">{PARTS[p.what]}</h3>
              <Tag tone={STATES[p.state][1]}>{STATES[p.state][0]}</Tag>
            </div>
            <Days v={v} p={p} />
            <p className="text-sm text-muted">{p.stopped ? t('stopped_for_time', { time: span(p.stopped) }) : t('it_never_stopped')}</p>
          </li>
        ))}
      </ul>
      <p className="mt-5 text-note text-muted">{t('each_bar_is_a_day')}</p>
    </>
  )
}

export function Works({ v }: { v: HowItIs }) {
  return (
    <ul className="grid gap-4">
      {v.works.map((w) => (
        <li key={w.id} className="grid gap-0.5">
          <p className="font-semibold">{between(w.begins, w.ends, v.zone)}</p>
          {!!w.parts.length && <p className="text-sm text-muted">{`${t('what_may_stop')}: ${w.parts.map((x) => PARTS[x].toLocaleLowerCase()).join(', ')}`}</p>}
          {w.text && <p className="whitespace-pre-line wrap-anywhere">{w.text}</p>}
        </li>
      ))}
    </ul>
  )
}

/** What stopped, from the last one. act: what the station can do with each. */
export function Stops({ v, act }: { v: HowItIs; act?: (x: Stop) => ReactNode }) {
  return (
    <>
      {v.stops.length ? (
        <ul className="grid">
          {v.stops.map((x) => (
            <li key={x.id} className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2 border-b border-line/60 py-3 first:pt-0 last:border-0 last:pb-0">
              <div className="grid min-w-0 flex-1 basis-56 gap-0.5">
                <p className="font-semibold">{TOLD[x.what][x.ends ? 1 : 0]}</p>
                <p className="text-sm text-muted">{x.ends ? `${between(x.begins, x.ends, v.zone)} (${span((Date.parse(x.ends) - Date.parse(x.begins)) / 1000)})` : `${t('since_time', { time: dateTime(x.begins, v.zone) })}. ${t('it_still_goes_on')}.`}</p>
                {WHY[x.why] && <p className="text-sm">{WHY[x.why]}</p>}
                {x.note && <p className="text-sm whitespace-pre-line wrap-anywhere">{x.note}</p>}
              </div>
              {act?.(x)}
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-muted">{t('nothing_stopped')}</p>
      )}
      {!!v.chosen.times && <p className="mt-4 text-sm text-muted">{plural(v.chosen.times, 'off_by_choice_times', { n: int(v.chosen.times), time: span(v.chosen.seconds) })}</p>}
      {v.from && <p className="mt-2 text-note text-muted">{t('counted_since', { day: day(v.from, v.zone) })}</p>}
    </>
  )
}
