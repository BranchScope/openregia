import { ArrowDown, ArrowUp, Minus } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { DAYS, country, date, dateTime, dec, hour, hourMark, int, span, timeRange } from '@/lib/format'
import { plural, rich, t } from '@/lib/i18n'
import { KINDS } from '@/pages/advice'
import type { Tip } from '@/pages/advice'
import { Art, Table, cx } from '@/ui'

/** The month on one page, for a screen, a phone and two sheets of paper. */

interface Heard {
  month: string
  days: number
  seconds: number
  listens: number
  people: number
  mean: number
  change: number
}
interface Day {
  day: number
  seconds: number
  people: number
  plays: number
}
interface Place {
  name: string
  people: number
  seconds: number
}
interface New {
  name: string
  of: string
  seconds: number
  peak: number
}
interface Base {
  month: string
  zone: string
  from: string
  to: string
  over: boolean
  level: 'full' | 'anonymous' | 'none'
  days: Day[]
  hours: number[]
  countries: Place[]
  cities: Place[]
}
export interface StationMonth extends Base {
  few: boolean
  heard: Heard
  before: Heard | null
  year: Heard | null
  best_day: Day | null
  best_hour: { day: number; hour: number; avg: number } | null
  peak: number
  peak_at: string | null
  shows: { kind: string; id: number; name: string; seconds: number; air: number }[]
  tracks: { media_id: number | null; title: string; artist: string; plays: number; seconds: number; art: string }[]
  keeps: Tip[]
  loses: Tip[]
  left: number
  needed: number
  tips: Tip[]
  devices: Place[]
  episodes: New[]
  lives: New[]
}
export interface SponsorMonth extends Base {
  name: string
  plays: number
  before: number | null
  seconds: number
  contacts: number
  people: number
  spots: { title: string; plays: number }[]
  times: { at: string; title: string; people: number }[]
}
export const isSponsor = (m: StationMonth | SponsorMonth): m is SponsorMonth => 'plays' in m

const HOUR = 3600
export const hours = (sec: number) => (sec < HOUR ? t('number_min', { number: dec(sec / 60, 0) }) : t('number_hours', { number: dec(sec / HOUR, sec < 100 * HOUR ? 1 : 0) }))
export const devices: Record<string, string> = { mobile: t('phone'), desktop: t('computer'), tablet: t('tablet'), speaker: t('smart_speaker'), tv: 'TV', car: t('car'), shop: t('shop_or_place'), app: t('app'), other: t('other') }

/** "December 2026" from "2026-12". */
export const monthName = (m: string) => {
  const s = date(m + '-15T12:00:00Z', { month: 'long', year: 'numeric', timeZone: 'UTC' })
  return s[0].toUpperCase() + s.slice(1)
}
const inText = (m: string) => date(m + '-15T12:00:00Z', { month: 'long', year: 'numeric', timeZone: 'UTC' })
const dayOf = (m: string, d: number) => date(`${m}-${String(d).padStart(2, '0')}T12:00:00Z`, { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' })

export function MonthPaper({ m, name, logo, link, alone }: { m: StationMonth | SponsorMonth; name: string; logo?: string; link?: (to: string) => string; alone?: boolean }) {
  const Title = alone ? 'h1' : 'h2'
  return (
    <article data-paper className="grid gap-7 rounded-panel bg-surface p-5 sm:p-8">
      <header className="flex items-center gap-4 border-b border-line pb-5">
        {logo && <img src={logo} alt="" className="size-14 shrink-0 rounded-ctl object-contain sm:size-16" />}
        <div className="min-w-0">
          <Title className="wide text-2xl leading-tight font-extrabold text-balance sm:text-3xl">{isSponsor(m) ? m.name : monthName(m.month)}</Title>
          <p className="text-muted">
            {isSponsor(m) ? t('month_on_station', { month: inText(m.month), station: name }) : name}
            {!m.over && `, ${t('until_day', { day: date(m.to, { day: 'numeric', month: 'long', timeZone: m.zone }) })}`}
          </p>
        </div>
      </header>
      {isSponsor(m) ? <Sponsor m={m} /> : <Station m={m} link={link} />}
    </article>
  )
}

function Station({ m, link }: { m: StationMonth; link?: (to: string) => string }) {
  const h = m.heard
  if (!h.seconds && !m.tracks.length) return <p className="py-6 text-muted">{t('nothing_to_tell_about_this_month')}</p>
  const counted = h.listens > 0
  const next = date(new Date(Date.UTC(+m.month.slice(0, 4), +m.month.slice(5), 15)), { month: 'long', timeZone: 'UTC' })
  return (
    <>
      <Figures>
        <Figure label={t('hours_listened')} value={hours(h.seconds)}>
          {m.before && <Change n={m.before.change} month={m.before.month} />}
          {m.year && <Change n={m.year.change} month={m.year.month} />}
        </Figure>
        {counted && (
          <Figure label={m.level === 'full' ? t('different_people') : t('people_a_day_on_average')} value={int(h.people)}>
            {m.before && m.before.people > 0 && <p>{t('they_were_in_month', { n: int(m.before.people), month: inText(m.before.month) })}</p>}
          </Figure>
        )}
        {counted && (
          <Figure label={t('how_long_a_listen_lasts')} value={span(h.mean)}>
            <p>{plural(h.listens, 'n_listens_on_average')}</p>
          </Figure>
        )}
        {m.peak > 0 && (
          <Figure label={t('most_people_together')} value={int(m.peak)}>
            {m.peak_at && <p>{date(m.peak_at, { weekday: 'long', day: 'numeric', month: 'long', timeZone: m.zone })}, {hour(m.peak_at, m.zone)}</p>}
          </Figure>
        )}
      </Figures>

      <Part title={t('day_by_day_title')} note={m.best_day ? t('the_best_was', { day: dayOf(m.month, m.best_day.day), hours: hours(m.best_day.seconds) }) : undefined}>
        <Bars label={t('hours_listened_each_day')} head={[t('day'), t('hours_listened')]} rows={m.days.map((d) => ({ name: dayOf(m.month, d.day), mark: d.day === 1 || d.day % 5 === 0 ? String(d.day) : '', value: d.seconds / HOUR, text: hours(d.seconds), best: d.day === m.best_day?.day }))} />
      </Part>

      <div className="grid gap-7 sm:grid-cols-2 print:grid-cols-2">
        <Part title={t('at_what_time')} note={m.best_hour ? t('the_fullest_hour', { day: DAYS[(m.best_hour.day + 6) % 7], time: timeRange(m.best_hour.hour, m.best_hour.hour + 1), n: dec(m.best_hour.avg) }) : m.few ? t('too_few_people_to_say') : undefined}>
          <Clock hours={m.hours} label={t('people_at_each_hour')} head={t('average_listeners')} />
        </Part>
        {counted && (
          <Part title={t('where_and_how')}>
            <Places rows={m.countries.filter((x) => x.seconds >= h.seconds / 200).map((x) => ({ ...x, name: country(x.name) }))} all={h.seconds} />
            {m.cities.length > 0 && <p className="mt-3 text-sm text-muted">{t('most_of_all_from', { places: m.cities.slice(0, 4).map((x) => x.name.replace(/, \w+$/, '')).join(', ') })}</p>}
            {m.devices.length > 0 && <p className="mt-1 text-sm text-muted">{m.devices.map((x) => `${devices[x.name] ?? x.name} ${share(x.seconds, m.devices)}`).join(', ')}</p>}
          </Part>
        )}
      </div>

      <div className="grid gap-7 sm:grid-cols-2 print:grid-cols-2">
        {m.shows.length > 0 && (
          <Part title={t('the_most_heard_shows')}>
            <ol className="grid gap-2.5 text-sm">
              {m.shows.map((x) => (
                <li key={x.kind + x.id} className="grid gap-1">
                  <span className="flex justify-between gap-4">
                    <b className="min-w-0 break-words">{x.name}</b>
                    <span className="num shrink-0">{hours(x.seconds)}</span>
                  </span>
                  <Rule part={x.seconds / m.shows[0].seconds} />
                  <span className="text-note text-muted">{t('on_air_for_with_people', { air: hours(x.air), n: dec(x.seconds / Math.max(x.air, 1)) })}</span>
                </li>
              ))}
            </ol>
          </Part>
        )}
        {m.tracks.length > 0 && (
          <Part title={t('the_most_heard_tracks')}>
            <ol className="grid gap-2 text-sm">
              {m.tracks.map((x) => (
                <li key={x.title + x.artist} className="flex items-center gap-3">
                  <Art src={x.art} className="size-10 rounded-[4px]" />
                  <span className="min-w-0 flex-1">
                    <b className="block break-words">{x.title}</b>
                    <span className="block text-muted">{x.artist || t('unknown')}</span>
                  </span>
                  <span className="shrink-0 text-right">
                    <span className="num block">{hours(x.seconds)}</span>
                    <span className="block text-note text-muted">{plural(x.plays, 'n_plays')}</span>
                  </span>
                </li>
              ))}
            </ol>
          </Part>
        )}
      </div>

      {m.level !== 'none' && counted && (
        <Part title={t('who_stays_and_who_goes')} note={m.left < m.needed ? t('too_few_went_away', { n: int(m.left), needed: int(m.needed) }) : !m.keeps.length && !m.loses.length ? t('no_track_stands_out') : undefined}>
          {(m.keeps.length > 0 || m.loses.length > 0) && (
            <div className="grid gap-5 sm:grid-cols-2 print:grid-cols-2">
              <Tracks title={t('tracks_that_keep_people')} list={m.keeps} />
              <Tracks title={t('tracks_that_make_people_leave')} list={m.loses} />
            </div>
          )}
        </Part>
      )}

      {(m.episodes.length > 0 || m.lives.length > 0) && (
        <Part title={t('new_this_month')}>
          <ul className="grid gap-1.5 text-sm">
            {m.lives.map((x) => (
              <li key={'l' + x.name + x.of}>
                <b>{x.name}</b>, <span className="capitalize">{x.of === 'youtube' ? 'YouTube' : x.of}</span>: {plural(x.peak, 'n_people_at_most')}, {hours(x.seconds)}
              </li>
            ))}
            {m.episodes.map((x, i) => (
              <li key={i}>
                {rich('an_episode_of_podcast', { b: (s) => <b>{s}</b>, name: x.name, podcast: x.of })}
                {x.seconds > 0 && `, ${span(x.seconds)}`}
              </li>
            ))}
          </ul>
        </Part>
      )}

      {m.tips.length > 0 && (
        <Part title={t('to_try_in_month', { month: next })}>
          <ol className="grid gap-3">
            {m.tips.map((x) => (
              <li key={x.kind + x.name} className="flex gap-3">
                <span className={cx('mt-0.5 grid size-8 shrink-0 place-items-center rounded-full [&>svg]:size-4', KINDS[x.kind]?.good ? 'bg-ok-soft text-ok' : 'bg-lamp-soft text-lamp')} aria-hidden>
                  {KINDS[x.kind]?.icon}
                </span>
                <span className="min-w-0 text-sm">
                  {whenOf(x) && <span className="block text-note font-semibold text-muted">{whenOf(x)}</span>}
                  <b className="block text-[0.9375rem]">{KINDS[x.kind]?.title(x)}</b>
                  <span className="text-muted">{why(x)}</span>{' '}
                  {link && KINDS[x.kind] && (
                    <Link className="font-semibold underline underline-offset-2 print:hidden" to={link(KINDS[x.kind].to(x))}>
                      {KINDS[x.kind].go()}
                    </Link>
                  )}
                </span>
              </li>
            ))}
          </ol>
        </Part>
      )}
      <p className="text-note text-muted">{t(counted ? 'how_the_month_is_counted' : 'how_the_month_is_counted_without_people')}</p>
    </>
  )
}

const whenOf = (x: Tip) => x.hour >= 0 && `${x.day < 0 ? t('every_day') : DAYS[(x.day + 6) % 7]}, ${timeRange(x.hour, x.hour + 1)}`
const why = (x: Tip) =>
  x.kind === 'empty_peak' ? t('advice_peak_why', { n: dec(x.people) }) : t(x.left >= x.expected ? 'advice_left_more' : 'advice_left_less', { left: int(x.left), expected: int(Math.max(1, Math.round(x.expected))), plays: plural(x.plays, 'n_plays') })

function Tracks({ title, list }: { title: string; list: Tip[] }) {
  if (!list.length) return null
  return (
    <div>
      <h3 className="text-sm font-semibold text-muted">{title}</h3>
      <ul className="mt-1.5 grid gap-2 text-sm">
        {list.map((x) => (
          <li key={x.name + x.artist}>
            <b>{x.name}</b>, {x.artist || t('unknown')}
            <span className="block text-note text-muted">{why(x)}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

function Sponsor({ m }: { m: SponsorMonth }) {
  if (!m.plays) return <p className="py-6 text-muted">{t('it_did_not_play_in_this_month')}</p>
  return (
    <>
      <Figures>
        <Figure label={t('times_on_air')} value={int(m.plays)}>
          {m.before !== null && <p>{t('they_were_in_month', { n: int(m.before), month: inText(before(m.month)) })}</p>}
        </Figure>
        {m.contacts > 0 && (
          <Figure label={t('times_it_was_heard')} value={int(m.contacts)}>
            <p>{t(m.level === 'none' ? 'people_there_when_it_began' : 'from_beginning_to_end')}</p>
          </Figure>
        )}
        {m.people > 0 && (
          <Figure label={t('different_people')} value={int(m.people)}>
            <p>{t('each_heard_it_n_times', { n: dec(m.contacts / m.people) })}</p>
          </Figure>
        )}
        <Figure label={t('time_on_air_in_all')} value={span(m.seconds)} />
      </Figures>
      <Part title={t('day_by_day_title')}>
        <Bars label={t('times_on_air_each_day')} head={[t('day'), t('times_on_air')]} rows={m.days.map((d) => ({ name: dayOf(m.month, d.day), mark: d.day === 1 || d.day % 5 === 0 ? String(d.day) : '', value: d.plays, text: int(d.plays) }))} />
      </Part>
      <div className="grid gap-7 sm:grid-cols-2 print:grid-cols-2">
        <Part title={t('at_what_time')}>
          <Clock hours={m.hours} label={t('times_on_air_each_hour')} head={t('times_on_air')} />
        </Part>
        {m.level === 'full' && (
          <Part title={t('where_who_heard_it_was')} note={!m.countries.length && !m.cities.length ? t('too_few_people_to_say') : undefined}>
            {(m.cities.length > 0 || m.countries.length > 0) && (
              <>
                <ul className="grid gap-1.5 text-sm">
                  {[...m.countries.map((x) => ({ ...x, name: country(x.name) })), ...m.cities].map((x) => (
                    <li key={x.name} className="flex justify-between gap-4">
                      <span>{x.name}</span>
                      <span className="num shrink-0">{plural(x.people, 'n_people')}</span>
                    </li>
                  ))}
                </ul>
                <p className="mt-2 text-note text-muted">{t('places_with_few_people_are_left_out')}</p>
              </>
            )}
          </Part>
        )}
      </div>
      {m.spots.length > 1 && (
        <Part title={t('recordings')}>
          <ul className="grid gap-1.5 text-sm">
            {m.spots.map((x) => (
              <li key={x.title} className="flex justify-between gap-4">
                <span className="min-w-0 break-words">{x.title}</span>
                <span className="num shrink-0">{plural(x.plays, 'n_times_on_air')}</span>
              </li>
            ))}
          </ul>
        </Part>
      )}
      <details className="print:hidden">
        <summary className="text-sm font-semibold">{t('every_time_one_by_one')}</summary>
        <div className="mt-2 max-h-96 overflow-y-auto">
          <Table head={[t('date'), t('recording'), { label: t('people'), className: 'text-right' }]}>
            {m.times.map((x, i) => (
              <tr key={i}>
                <td className="whitespace-nowrap">{dateTime(x.at, m.zone)}</td>
                <td className="w-full">{x.title}</td>
                <td className="num text-right">{int(x.people)}</td>
              </tr>
            ))}
          </Table>
        </div>
      </details>
    </>
  )
}
const before = (m: string) => new Date(Date.UTC(+m.slice(0, 4), +m.slice(5) - 2, 15)).toISOString().slice(0, 7)

// ---------------------------------------------------------------- pieces

export const Figures = ({ children }: { children: ReactNode }) => <dl className="grid grid-cols-2 gap-x-5 gap-y-5 lg:grid-cols-4 print:grid-cols-4">{children}</dl>
export const Figure = ({ label, value, children }: { label: string; value: string; children?: ReactNode }) => (
  <div className="flex flex-col">
    <dt className="text-note text-muted">{label}</dt>
    <dd>
      <span className="wide block text-[1.625rem] leading-tight font-extrabold">{value}</span>
      <div className="mt-0.5 text-note text-muted">{children}</div>
    </dd>
  </div>
)

function Change({ n, month }: { n: number; month: string }) {
  const p = Math.round(n * 100)
  const Icon = !p ? Minus : p > 0 ? ArrowUp : ArrowDown
  return (
    <p className="flex gap-1">
      <Icon className={cx('mt-0.5 size-3.5 shrink-0', p > 0 ? 'text-ok' : p < 0 && 'text-lamp')} aria-hidden />
      {!p ? t('month_same_as', { month: inText(month) }) : t(p > 0 ? 'month_more_than' : 'month_less_than', { n: int(Math.abs(p)), month: inText(month) })}
    </p>
  )
}

export const Part = ({ title, note, children }: { title: string; note?: string; children?: ReactNode }) => (
  <section className="min-w-0 break-inside-avoid">
    <h2 className="text-base font-bold">{title}</h2>
    {note && <p className="text-sm text-muted">{note}</p>}
    {children && <div className="mt-3">{children}</div>}
  </section>
)

export const Rule = ({ part }: { part: number }) => (
  <span className="h-2 rounded-r-[4px] bg-sunken" aria-hidden>
    <span className="block h-full rounded-r-[4px] bg-brand" style={{ width: `${Math.max(0.6, part * 100)}%` }} />
  </span>
)

export const share = (n: number, all: Place[]) => dec((n / Math.max(1, all.reduce((s, x) => s + x.seconds, 0))) * 100, 0) + '%'

const Places = ({ rows, all }: { rows: Place[]; all: number }) => (
  <ul className="grid gap-2.5 text-sm">
    {rows.slice(0, 5).map((x) => (
      <li key={x.name} className="grid gap-1">
        <span className="flex justify-between gap-4">
          <span>{x.name}</span>
          <span className="num shrink-0">{dec((x.seconds / Math.max(1, all)) * 100, 0)}%</span>
        </span>
        <Rule part={x.seconds / rows[0].seconds} />
      </li>
    ))}
  </ul>
)

/** Columns that fit a phone and a sheet of paper alike. Who cannot see them gets a table. */
export function Bars({ rows, label, head }: { rows: { name: string; mark: string; value: number; text: string; best?: boolean }[]; label: string; head: [string, string] }) {
  const max = Math.max(...rows.map((r) => r.value), 0)
  return (
    <>
      <div className="flex h-32 items-end gap-[2px] border-b border-line sm:gap-1" aria-hidden>
        {rows.map((r, i) => (
          <span key={i} title={`${r.name}: ${r.text}`} className="flex h-full min-w-0 flex-1 items-end">
            <span className={cx('w-full rounded-t-[3px]', r.best ? 'bg-brand' : 'bg-brand/55')} style={{ height: `${max ? (r.value / max) * 100 : 0}%` }} />
          </span>
        ))}
      </div>
      <div className="mt-1 flex gap-[2px] text-[0.6875rem] leading-tight text-muted sm:gap-1" aria-hidden>
        {rows.map((r, i) => (
          <span key={i} className={cx('min-w-0 flex-1', i ? 'text-center' : 'text-left')}>
            <span className={cx('whitespace-nowrap', i ? '-mx-2' : '-mr-4')}>{r.mark}</span>
          </span>
        ))}
      </div>
      <table className="sr-only">
        <caption>{label}</caption>
        <thead>
          <tr>
            <th scope="col">{head[0]}</th>
            <th scope="col">{head[1]}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={i}>
              <th scope="row">{r.name}</th>
              <td>{r.text}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  )
}

export const Clock = ({ hours: l, label, head }: { hours: number[]; label: string; head: string }) => <Bars label={label} head={[t('time'), head]} rows={l.map((v, h) => ({ name: timeRange(h, h + 1), mark: h % 6 ? '' : hourMark(h), value: v, text: dec(v), best: v > 0 && v === Math.max(...l) }))} />
