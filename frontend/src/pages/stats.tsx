import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Download, FileText, Minus, ThumbsDown, ThumbsUp } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { inside, plural, rich, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { DAYS, country, date, dateTime, dayShort, dec, hour, int, isoDay, songLabel, span } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Elsewhere } from '@/lib/types'
import { Art, Dialog, Empty, ErrorBox, Loading, Notice, Page, Panel, Segmented, Select, Table, Tabs, btn, cx } from '@/ui'
import { TrackLink } from '@/ui/track-link'
import { AreaChart, BarList, ChartPanel, Columns, Dumbbell, Heatmap, Spark, SplitBar, StackChart } from '@/ui/charts'
import type { Layer } from '@/ui/charts'
import { usePeriod } from '@/ui/period'
import type { Period, PeriodWords } from '@/ui/period'
import { AdviceView } from './advice'
import { CurveView } from './curve'
import { ExperimentsView } from './experiments'
import { YearView } from './year'
import { ForecastView } from './forecast'
import { HeartsView } from './hearts'
import { MonthView } from './month'
import { PodcastNumbers } from './podcast-numbers'

interface Count {
  name: string
  n: number
  unique: number
  seconds: number
}
interface Summary {
  sessions: number
  unique: number
  seconds: number
  peak: number
  avg: number
  /** Seconds spent on other platforms, already counted in "seconds". */
  elsewhere: number
}
interface PlatformStat {
  platform: string
  name: string
  seconds: number
  prev_seconds: number
  air: number
  peak: number
  avg: number
}
interface PlatformCell {
  t: string
  platform: string
  seconds: number
  avg: number
  max: number
}
interface PlatformChart {
  step: 'hour' | 'day'
  times: string[]
  rows: PlatformStat[]
  cells: PlatformCell[]
  now: Elsewhere[]
  shows?: { kind: 'live' | 'call'; name: string; start: string; end: string; seconds: number; air: number; peak: number; avg: number }[]
}
interface Slot {
  t: string
  avg: number
  max: number
  unique: number
  seconds: number
}
interface Trend {
  step: 'hour' | 'day'
  level: 'full' | 'anonymous' | 'none'
  summary: Summary
  previous: Summary
  series: Slot[]
  previous_series: Slot[]
  heatmap: { dow: number; hour: number; avg: number }[]
  platforms: PlatformStat[]
  platform_cells: PlatformCell[]
}
interface SongStat {
  pos: number
  prev: number | null
  song_id: string
  title: string
  artist: string
  art: string
  plays: number
  seconds: number
  air: number
  people: number
  delta: number
  up: number
  down: number
}
interface ArtistStat {
  pos: number
  name: string
  songs: number
  plays: number
  seconds: number
  air: number
  art: string
}
interface SongChart {
  total: { songs: number; plays: number; seconds: number; air: number }
  rows: SongStat[]
}
interface PlaylistStat {
  key: string
  name: string
  plays: number
  songs: number
  air: number
  seconds: number
  prev_seconds: number
  people: number
  delta: number
}
interface PlaylistChart {
  step: 'hour' | 'day'
  times: string[]
  rows: PlaylistStat[]
  cells: { t: string; key: string; seconds: number }[]
  silent: string[]
}
interface Audience {
  countries: Count[]
  cities: Count[]
  clients: Count[]
  systems: Count[]
  devices: Count[]
  mounts: Count[]
  stays: { upto: number; n: number }[]
  typical_seconds: number
  returning: number | null
}
interface View {
  p: Period
  words: PeriodWords
}

const HOUR = 3600
/** Hours listened: everyone's time added up. Below one hour we say minutes. */
const hours = (sec: number) => (sec < HOUR ? t('number_min', { number: dec(sec / 60, 0) }) : t('number_hours', { number: dec(sec / HOUR, sec < 100 * HOUR ? 1 : 0) }))
export const devices: Record<string, string> = { mobile: t('phone'), desktop: t('computer'), tablet: t('tablet'), speaker: t('smart_speaker'), tv: 'TV', car: t('car'), shop: t('shop_or_place'), app: t('app'), bot: t('automatic_program') }
export const unknown = (x: string) => x || t('unknown')

function useReport<T>(what: string, p: Period, extra: Record<string, unknown> = {}) {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'stats', what, p, extra], placeholderData: keepPreviousData, queryFn: () => api.get<T>(`${s.base}/reports/${what}${qs({ ...p, ...extra })}`) })
}

/** Time labels: hours for short periods, days otherwise. */
function useTimes(step: 'hour' | 'day' | undefined) {
  const tz = useStation().overview?.station.timezone
  return {
    label: (x: string) => (step === 'day' ? date(x, { day: 'numeric', month: 'short', timeZone: tz }) : hour(x, tz)),
    title: (x: string) => (step === 'day' ? dayShort(x, tz) : `${dayShort(x, tz)}, ${hour(x, tz)}`),
  }
}

export function StatsPage() {
  const s = useStation()
  const { view = 'trends' } = useParams()
  const { search } = useLocation()
  const [p, picker, words] = usePeriod('7')
  const to = (x: string) => s.link('stats' + (x && '/' + x)) + search
  return (
    <Page
      title={t('statistics')}
      actions={
        <Link className={btn('soft')} to={s.link('royalties')}>
          <FileText className="size-4" />
          {t('royalty_report')}
        </Link>
      }
    >
      <div className="grid gap-4">
        {!['advice', 'month', 'forecast', 'moments', 'experiments', 'year'].includes(view) && picker}
        <Tabs
          items={[
            { to: to(''), label: t('trends'), end: true },
            { to: to('tracks'), label: t('tracks') },
            { to: to('artists'), label: t('artists') },
            { to: to('hearts'), label: t('hearts') },
            { to: to('playlists'), label: t('playlists') },
            { to: to('audience'), label: t('audience') },
            { to: to('platforms'), label: t('platforms') },
            { to: to('podcasts'), label: t('podcasts') },
            { to: to('moments'), label: t('minute_by_minute') },
            { to: to('forecast'), label: t('forecast') },
            { to: to('experiments'), label: t('experiments') },
            { to: to('advice'), label: t('advice') },
            { to: to('month'), label: t('month') },
            { to: to('year'), label: t('year') },
          ]}
        />
      </div>
      {view === 'tracks' ? <SongsView p={p} words={words} /> : view === 'artists' ? <ArtistsView p={p} words={words} /> : view === 'hearts' ? <HeartsView p={p} /> : view === 'playlists' ? <PlaylistsView p={p} words={words} /> : view === 'audience' ? <AudienceView p={p} words={words} /> : view === 'advice' ? <AdviceView /> : view === 'month' ? <MonthView /> : view === 'year' ? <YearView /> : view === 'podcasts' ? <PodcastNumbers p={p} words={words} /> : view === 'forecast' ? <ForecastView /> : view === 'experiments' ? <ExperimentsView /> : view === 'moments' ? <CurveView /> : view === 'platforms' ? <PlatformsView p={p} words={words} /> : <TrendView p={p} words={words} />}
    </Page>
  )
}

/** Loading, error, and a veil over old data while the new data arrives. */
export function Body<T>({ q, children }: { q: { data?: T; error: unknown; refetch: () => void; isPlaceholderData: boolean }; children: (d: T) => ReactNode }) {
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={10} />
  return <div className={cx('grid gap-5 transition-opacity', q.isPlaceholderData && 'opacity-60')}>{children(q.data)}</div>
}

export const Lead = ({ children }: { children: ReactNode }) => <p className="wide max-w-[46ch] text-xl leading-snug font-semibold text-balance sm:text-[1.4375rem]">{children}</p>

export function Change({ now, before, className }: { now: number; before: number; className?: string }) {
  if (!before) return null
  const d = (now / before - 1) * 100
  const flat = Math.abs(d) < 1
  return (
    <span className={cx('num inline-flex items-center gap-0.5 text-note font-semibold', flat ? 'text-muted' : d > 0 ? 'text-ok' : 'text-lamp', className)}>
      {flat ? <Minus className="size-3.5" /> : d > 0 ? <ArrowUp className="size-3.5" /> : <ArrowDown className="size-3.5" />}
      {flat ? t('same') : `${dec(Math.abs(d), 0)}%`}
    </span>
  )
}

// ---------------------------------------------------------------- trends

type Measure = 'seconds' | 'unique' | 'avg' | 'max'

function TrendView({ p, words }: View) {
  const q = useReport<Trend>('overview', p)
  const [m, setM] = useState<Measure>('seconds')
  const times = useTimes(q.data?.step)
  return (
    <Body q={q}>
      {(r) => {
        const none = r.level === 'none'
        const now = Date.now()
        const all: { id: Measure; label: string; help: string; total: string; now: number; before: number; pick: (x: Slot) => number; unit: string; show?: boolean }[] = [
          { id: 'seconds', label: t('hours_listened'), help: t('everyones_listening_time_added_up'), total: hours(r.summary.seconds), now: r.summary.seconds, before: r.previous.seconds, pick: (x) => x.seconds / HOUR, unit: t('hours_listened_lowercase'), show: !none },
          { id: 'unique', label: t('different_people'), help: t('each_counted_only_once'), total: int(r.summary.unique), now: r.summary.unique, before: r.previous.unique, pick: (x) => x.unique, unit: t('people_lowercase'), show: !none },
          { id: 'avg', label: t('average_listeners'), help: t('how_many_people_are_connected'), total: dec(r.summary.avg), now: r.summary.avg, before: r.previous.avg, pick: (x) => x.avg, unit: t('listeners_lowercase') },
          { id: 'max', label: t('peak_listeners'), help: t('the_most_crowded_moment'), total: int(r.summary.peak), now: r.summary.peak, before: r.previous.peak, pick: (x) => x.max, unit: t('listeners_lowercase') },
        ]
        const list = all.filter((x) => x.show !== false)
        const cur = list.find((x) => x.id === m) ?? list[0]
        // Hours and days still to come are not "zero listeners": the line stops at the present.
        const series = r.series.filter((x) => +new Date(x.t) <= now)
        const best = [...r.heatmap].sort((a, b) => b.avg - a.avg)[0]
        const change = cur.before && r.previous.seconds ? (r.summary.seconds / r.previous.seconds - 1) * 100 : null
        return (
          <>
            {none ? (
              <Notice tone="neutral">{t('statistics_are_set_to_count_only')}</Notice>
            ) : r.summary.sessions ? (
              <Lead>
                {plural(r.summary.unique, 'period_n_people_listened_to_you', { period: words.name, hours: hours(r.summary.seconds) })}
                {change == null
                  ? '.'
                  : Math.abs(change) < 1
                    ? t('about_the_same_as_before', { before: words.before })
                    : change > 0
                      ? t('percent_percent_more_than_before', { percent: dec(change, 0), before: words.before })
                      : t('percent_percent_less_than_before', { percent: dec(-change, 0), before: words.before })}
              </Lead>
            ) : r.summary.elsewhere ? (
              <Lead>{t('period_they_followed_you_elsewhere', { period: words.name, hours: hours(r.summary.elsewhere) })}</Lead>
            ) : (
              <Empty title={t('no_listening_in_this_period')}>{t('choose_a_longer_period_or_share')}</Empty>
            )}
            <section className="min-w-0 overflow-hidden rounded-panel bg-surface">
              <div role="group" aria-label={t('what_to_show_in_the_chart')} className={cx('grid grid-cols-2 border-b border-line', list.length > 2 && 'lg:grid-cols-4')}>
                {list.map((x) => {
                  const on = x.id === cur.id
                  return (
                    <button key={x.id} type="button" title={x.help} aria-pressed={on} onClick={() => setM(x.id)} className={cx('grid gap-0.5 border-b-[3px] px-5 pt-3.5 pb-3 text-left transition', on ? 'border-brand' : 'border-transparent hover:bg-sunken/50')}>
                      <span className={cx('text-note', on ? 'font-semibold' : 'text-muted')}>{x.label}</span>
                      <span className="flex flex-wrap items-baseline gap-x-2.5">
                        <span className="wide text-[1.375rem] leading-tight font-extrabold">{x.total}</span>
                        <Change now={x.now} before={x.before} />
                      </span>
                      <Spark values={series.map(x.pick)} className={cx('mt-1', on ? 'text-brand-ink' : 'text-muted/50')} />
                    </button>
                  )
                })}
              </div>
              <div className="px-5 pt-4 pb-5">
                <p className="mb-2 flex flex-wrap gap-x-5 gap-y-1 text-note text-muted">
                  <span className="flex items-center gap-2">
                    <span className="h-0.5 w-5 rounded-full bg-brand" />
                    {cur.label}, {r.step === 'day' ? t('day_by_day') : t('hour_by_hour')}
                  </span>
                  {!!cur.before && (
                    <span className="flex items-center gap-2">
                      <span className="w-5 border-t-2 border-dotted border-muted" />
                      {t('previous_period')}
                    </span>
                  )}
                </p>
                <AreaChart
                  height={270}
                  peak
                  unit={cur.unit}
                  axis={cur.id === 'seconds' ? 'h' : undefined}
                  whole={cur.id !== 'seconds'}
                  format={(v) => dec(v)}
                  before={cur.before ? r.previous_series.map(cur.pick) : undefined}
                  running={r.step === 'day' && series.length === r.series.length && p.to === isoDay(new Date())}
                  points={r.series.map((x) => ({ label: times.label(x.t), title: times.title(x.t), value: +new Date(x.t) <= now ? cur.pick(x) : null }))}
                />
              </div>
            </section>
            {!!r.platforms.length && <Origins r={r} />}
            <Highlights p={p} best={best} />
            {new Set(r.heatmap.map((x) => x.dow)).size > 1 && <ChartPanel title={t('when_people_listen_most')} note={best && best.avg > 0 ? t('day_from_start_to_end', { day: DAYS[best.dow - 1], start: best.hour, end: best.hour + 1 }) : t('average_by_day_of_the_week')} head={[t('day'), t('time'), t('average')]} rows={r.heatmap.map((x) => [DAYS[x.dow - 1], x.hour, x.avg])}>
              <Heatmap cells={r.heatmap} />
            </ChartPanel>}
          </>
        )
      }}
    </Body>
  )
}

/** The track, playlist and time that matter most: they lead to the tab that explains them. */
function Highlights({ p, best }: { p: Period; best?: { dow: number; hour: number; avg: number } }) {
  const s = useStation()
  const { search } = useLocation()
  const songs = useReport<SongChart>('songs', p, { sort: 'seconds', limit: 1 })
  const lists = useReport<PlaylistChart>('playlists', p)
  const song = songs.data?.rows[0]
  const pl = lists.data?.rows.find((x) => x.seconds > 0)
  const total = lists.data?.rows.reduce((n, x) => n + x.seconds, 0) || 1
  if (!song && !pl) return null
  const box = 'grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-center gap-4 rounded-panel bg-surface p-4 transition hover:bg-brand-soft'
  return (
    <div className="grid gap-5 md:grid-cols-2">
      {song && (
        <Link to={s.link('stats/tracks') + search} className={box}>
          <Art src={song.art} className="size-20 rounded-ctl" />
          <span className="grid gap-0.5">
            <span className="text-note text-muted">{t('the_most_listened_track')}</span>
            <strong className="line-clamp-2 leading-snug">{songLabel(song)}</strong>
            <span className="num text-sm text-muted">
              {hours(song.seconds)}, {plural(song.plays, 'n_plays')}
            </span>
          </span>
        </Link>
      )}
      {pl && (
        <Link to={s.link('stats/playlists') + search} className={box}>
          <Ring share={pl.seconds / total} />
          <span className="grid gap-0.5">
            <span className="text-note text-muted">{t('the_most_listened_playlist')}</span>
            <strong className="line-clamp-2 leading-snug">{pl.name}</strong>
            <span className="num text-sm text-muted">
              {hours(pl.seconds)}
              {best && best.avg > 0 && t('n_listeners_on_average', { n: dec(pl.seconds / Math.max(pl.air, 1)) })}
            </span>
          </span>
        </Link>
      )}
    </div>
  )
}
const Ring = ({ share }: { share: number }) => (
  <svg viewBox="0 0 80 80" className="size-20" role="img" aria-label={t('percent_percent_of_all_listening', { percent: dec(share * 100, 0) })}>
    <circle cx="40" cy="40" r="33" fill="none" stroke="var(--c-sunken)" strokeWidth="9" />
    <circle cx="40" cy="40" r="33" fill="none" stroke="var(--c-brand)" strokeWidth="9" pathLength="100" strokeDasharray={`${share * 100} 100`} transform="rotate(-90 40 40)" />
    <text x="40" y="46" textAnchor="middle" fontSize="18" fontWeight="800" fill="var(--c-ink)">
      {dec(share * 100, 0)}%
    </text>
  </svg>
)

// ---------------------------------------------------------------- tracks

type Sort = 'seconds' | 'people' | 'plays' | 'gain' | 'loss' | 'votes'
const SORTS: { value: Sort; label: string; note: string; empty: string }[] = [
  { value: 'seconds', label: t('most_listened'), note: t('by_listening_time_each_person_counts'), empty: t('nobody_was_connected_while_this_periods') },
  { value: 'people', label: t('most_people'), note: t('by_number_of_different_people'), empty: t('nobody_was_connected_while_this_periods') },
  { value: 'plays', label: t('most_played'), note: t('by_number_of_plays_regardless'), empty: t('the_station_didnt_play_any_tracks') },
  { value: 'gain', label: t('gain_listeners'), note: t('while_these_tracks_are_on_air_the_audience'), empty: t('no_track_made_the_audience_grow') },
  { value: 'loss', label: t('lose_listeners'), note: t('while_these_tracks_are_on_air'), empty: t('no_track_made_the_audience_shrink') },
  { value: 'votes', label: t('top_rated'), note: t('by_rating_likes_minus_dislikes'), empty: t('no_votes_in_this_period') },
]

function SongsView({ p }: View) {
  const s = useStation()
  const [sp, setSp] = useSearchParams()
  const sort = (SORTS.find((x) => x.value === sp.get('sort')) ?? SORTS[0]) as (typeof SORTS)[number]
  const pl = sp.get('playlist') ?? ''
  const [open, setOpen] = useState<SongStat | null>(null)
  const [limit, setLimit] = useState(25)
  const put = (k: string, v: string) => {
    const n = new URLSearchParams(sp)
    v ? n.set(k, v) : n.delete(k)
    setSp(n, { replace: true })
  }
  const f = { sort: sort.value, playlist: pl, limit }
  const q = useReport<SongChart>('songs', p, f)
  const lists = useReport<PlaylistChart>('playlists', p)
  const value = (x: SongStat): number => ({ seconds: x.seconds, people: x.people, plays: x.plays, gain: x.delta, loss: -x.delta, votes: x.up - x.down })[sort.value]
  const text = (x: SongStat): ReactNode =>
    ({
      seconds: hours(x.seconds),
      people: plural(x.people, 'n_people'),
      plays: plural(x.plays, 'n_times'),
      gain: `+${dec(x.delta)}`,
      loss: dec(x.delta),
      votes: (
        <span className="flex items-center justify-end gap-3">
          <span className="flex items-center gap-1" title={t('like')}>
            <ThumbsUp className="size-3.5 text-muted" />
            {x.up}
          </span>
          <span className="flex items-center gap-1" title={t('dislike')}>
            <ThumbsDown className="size-3.5 text-muted" />
            {x.down}
          </span>
        </span>
      ),
    })[sort.value]
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <Segmented label={t('chart')} value={sort.value} onChange={(v) => put('sort', v === 'seconds' ? '' : v)} options={SORTS.map(({ value, label }) => ({ value, label }))} />
        <Select aria-label={t('playlist')} className="w-auto! max-w-60" value={pl} onChange={(e) => put('playlist', e.target.value)}>
          <option value="">{t('all_playlists')}</option>
          {(lists.data?.rows ?? []).map((x) => (
            <option key={x.key} value={x.key}>
              {x.name}
            </option>
          ))}
        </Select>
        <a className={btn('soft') + ' ml-auto'} href={`/api${s.base}/reports/songs${qs({ ...p, ...f, format: 'csv' })}`}>
          <Download className="size-4" />
              {t('download_csv')}
            </a>
      </div>
      <Body q={q}>
        {(r) => {
          const max = Math.max(...r.rows.map(value), 0) || 1
          return (
            <Panel flush title={sort.label}>
              <p className="-mt-1 max-w-[80ch] px-5 pb-3 text-note text-muted">{sort.note}</p>
              {!r.rows.length ? (
                <Empty title={t('the_chart_is_empty')}>{sort.value === 'votes' && !s.overview?.station.enable_votes ? t('voting_is_off_turn') : sort.empty}</Empty>
              ) : (
                <ol>
                  {r.rows.map((x) => (
                    <li key={x.song_id} className="border-t border-line/60">
                      <button type="button" onClick={() => setOpen(x)} className="row-hover grid w-full grid-cols-[2.25rem_3.5rem_minmax(0,1fr)_5rem] items-center gap-x-3 px-4 py-2.5 text-left sm:gap-x-4 sm:px-5 lg:grid-cols-[2.5rem_3.5rem_minmax(0,1fr)_7rem_7rem_7rem]">
                        <span className="grid justify-items-center">
                          <span className={cx('wide num leading-none font-extrabold', x.pos <= 3 ? 'text-[1.625rem]' : 'text-lg text-muted')}>{x.pos}</span>
                          {sort.value === 'seconds' && !pl && <Move now={x.pos} before={x.prev} />}
                        </span>
                        <Art src={x.art} className={cx('justify-self-center rounded-ctl', x.pos <= 3 ? 'size-14' : 'size-10')} />
                        <span className="grid min-w-0 gap-1">
                          <span className="truncate leading-snug font-semibold">{x.title || t('untitled')}</span>
                          <span className="truncate text-note leading-snug text-muted">{x.artist || t('unknown_artist')}</span>
                          <span className="mt-0.5 h-1.5 rounded-r-[4px] bg-sunken">
                            <span className={cx('block h-full rounded-r-[4px]', sort.value === 'loss' ? 'bg-lamp' : 'bg-brand')} style={{ width: `${Math.max(1, (Math.max(value(x), 0) / max) * 100)}%` }} />
                          </span>
                        </span>
                        <span className="num text-right font-bold">{text(x)}</span>
                        <span className="num text-right text-note text-muted max-lg:hidden">{sort.value === 'people' ? hours(x.seconds) : plural(x.people, 'n_people')}</span>
                        <span className="num text-right text-note text-muted max-lg:hidden">{sort.value === 'plays' ? hours(x.seconds) : plural(x.plays, 'n_plays')}</span>
                      </button>
                    </li>
                  ))}
                </ol>
              )}
              {r.rows.length === limit && limit < 200 && (
                <button type="button" className={btn('plain') + ' mx-3 mt-2'} onClick={() => setLimit(limit === 25 ? 100 : 200)}>
                  {t('show_more_tracks')}
                </button>
              )}
            </Panel>
          )
        }}
      </Body>
      {open && <SongDialog p={p} song={open} playlist={pl} source={lists.data?.rows.find((x) => x.key === pl)?.name} onClose={() => setOpen(null)} />}
    </>
  )
}

function ArtistsView({ p }: View) {
  const s = useStation()
  const [sort, setSort] = useState<'seconds' | 'plays'>('seconds')
  const [limit, setLimit] = useState(25)
  const q = useReport<{ rows: ArtistStat[] }>('artists', p, { sort, limit })
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <Segmented
          label={t('chart')}
          value={sort}
          onChange={setSort}
          options={[
            { value: 'seconds', label: t('most_listened') },
            { value: 'plays', label: t('most_played') },
          ]}
        />
        <a className={btn('soft') + ' ml-auto'} href={`/api${s.base}/reports/artists${qs({ ...p, sort, format: 'csv' })}`}>
          <Download className="size-4" />
          {t('download_csv')}
        </a>
      </div>
      <Body q={q}>
        {(r) => {
          const max = Math.max(...r.rows.map((x) => x[sort]), 0) || 1
          return (
            <Panel flush title={t('artists')}>
              <p className="-mt-1 max-w-[80ch] px-5 pb-3 text-note text-muted">{t('a_track_with_more_artists_counts')}</p>
              {!r.rows.length ? (
                <Empty title={t('the_chart_is_empty')}>{t('the_station_didnt_play_any_tracks')}</Empty>
              ) : (
                <ol>
                  {r.rows.map((x) => (
                    <li key={x.name} className="grid grid-cols-[2.25rem_3.5rem_minmax(0,1fr)_5rem] items-center gap-x-3 border-t border-line/60 px-4 py-2.5 sm:gap-x-4 sm:px-5 lg:grid-cols-[2.5rem_3.5rem_minmax(0,1fr)_6rem_6rem_7rem]">
                      <span className={cx('wide num text-center leading-none font-extrabold', x.pos <= 3 ? 'text-[1.625rem]' : 'text-lg text-muted')}>{x.pos}</span>
                      <Art src={x.art} className={cx('justify-self-center rounded-full', x.pos <= 3 ? 'size-14' : 'size-10')} />
                      <span className="grid min-w-0 gap-1.5">
                        <span className="truncate leading-snug font-semibold">{x.name}</span>
                        <span className="h-1.5 rounded-r-[4px] bg-sunken">
                          <span className="block h-full rounded-r-[4px] bg-brand" style={{ width: `${Math.max(1, (x[sort] / max) * 100)}%` }} />
                        </span>
                      </span>
                      <span className="num text-right font-bold">{sort === 'seconds' ? hours(x.seconds) : plural(x.plays, 'n_times')}</span>
                      <span className="num text-right text-note text-muted max-lg:hidden">{plural(x.songs, 'n_tracks')}</span>
                      <span className="num text-right text-note text-muted max-lg:hidden">{sort === 'seconds' ? plural(x.plays, 'n_plays') : hours(x.seconds)}</span>
                    </li>
                  ))}
                </ol>
              )}
              {r.rows.length === limit && limit < 200 && (
                <button type="button" className={btn('plain') + ' mx-3 mt-2'} onClick={() => setLimit(limit === 25 ? 100 : 200)}>
                  {t('show_more_artists')}
                </button>
              )}
            </Panel>
          )
        }}
      </Body>
    </>
  )
}

/** How many positions it gained or lost since the previous period, as in radio charts. */
function Move({ now, before }: { now: number; before: number | null }) {
  const d = before ? before - now : 0
  const c = 'num mt-1 flex items-center text-[0.6875rem] leading-none font-bold'
  if (!before)
    return (
      <span className={cx(c, 'text-brand-ink')} title={t('it_wasnt_in_the_previous_periods')}>
        {t('new')}
      </span>
    )
  if (!d)
    return (
      <span className={cx(c, 'text-muted')} title={t('same_position_as_in_the_previous')}>
        <Minus className="size-3" />
      </span>
    )
  return (
    <span className={cx(c, d > 0 ? 'text-ok' : 'text-lamp')} title={t('it_was_number_before', { before })}>
      {d > 0 ? <ArrowUp className="size-3" /> : <ArrowDown className="size-3" />}
      {Math.abs(d)}
    </span>
  )
}

function SongDialog({ p, song, playlist, source, onClose }: { p: Period; song: SongStat; playlist: string; source?: string; onClose: () => void }) {
  const tz = useStation().overview?.station.timezone
  const q = useReport<{ step: 'hour' | 'day'; series: { t: string; seconds: number; plays: number }[]; plays: { started_at: string; source: string; listeners_start: number; delta: number; seconds: number }[] }>(`songs/${song.song_id}`, p, { playlist })
  const times = useTimes(q.data?.step)
  return (
    <Dialog open onClose={onClose} size="lg" title={song.title || t('untitled')}>
      <div className="grid gap-5">
        <div className="flex items-center gap-4">
          <Art src={song.art} className="size-20 rounded-ctl" />
          <div className="grid gap-1">
            <p className="font-semibold">{song.artist || t('unknown_artist')}</p>
            <p className="text-sm text-muted">
              {source && t('from_source_prefix', { source })}
              {t('hours_of_listening_people_plays_average', {
                hours: hours(song.seconds),
                people: plural(song.people, 'n_people'),
                plays: plural(song.plays, 'n_plays'),
                average: dec(song.seconds / Math.max(song.air, 1)),
              })}
            </p>
            <p className="text-sm">
              <TrackLink of={song.song_id} className="font-semibold underline">
                {t('everything_about_this_track')}
              </TrackLink>
            </p>
          </div>
        </div>
        {!q.data ? (
          <Loading />
        ) : (
          <>
            <div>
              <h3 className="mb-1 text-sm font-bold">{t('minutes_listened')}</h3>
              <AreaChart height={180} whole={false} unit={t('minutes')} points={q.data.series.map((x) => ({ label: times.label(x.t), title: times.title(x.t), value: x.seconds / 60, extra: plural(x.plays, 'n_plays') }))} />
            </div>
            <div>
              <h3 className="mb-1 text-sm font-bold">{t('when_it_was_on_air')}</h3>
              <Table className="-mx-2" head={[t('time'), t('from'), { label: t('listeners'), className: 'text-right' }, { label: t('change'), className: 'text-right' }]}>
                {q.data.plays.map((x) => (
                  <tr key={x.started_at}>
                    <td className="num whitespace-nowrap">{dateTime(x.started_at, tz)}</td>
                    <td className="text-muted">{x.source || '–'}</td>
                    <td className="num text-right">{x.listeners_start}</td>
                    <td className="num text-right">{x.delta > 0 ? `+${x.delta}` : x.delta || '–'}</td>
                  </tr>
                ))}
              </Table>
            </div>
          </>
        )}
      </div>
    </Dialog>
  )
}

// ---------------------------------------------------------------- playlists

const SHOWN = 5
function PlaylistsView({ p, words }: View) {
  const s = useStation()
  const nav = useNavigate()
  const { search } = useLocation()
  const q = useReport<PlaylistChart>('playlists', p)
  const times = useTimes(q.data?.step)
  return (
    <Body q={q}>
      {(r) => {
        const heard = r.rows.filter((x) => x.seconds > 0)
        const seconds = heard.reduce((n, x) => n + x.seconds, 0)
        const air = r.rows.reduce((n, x) => n + x.air, 0)
        if (!r.rows.length) return <Empty title={t('nothing_on_air_in_this_period')}>{t('choose_another_period')}</Empty>
        const avg = seconds / Math.max(air, 1)
        // The color follows the playlist, not its position: it stays the same when the chart changes.
        const top = heard.slice(0, SHOWN)
        const slot = new Map([...top].sort((a, b) => a.key.localeCompare(b.key, 'en', { numeric: true })).map((x, i) => [x.key, `var(--c-s${i + 1})`]))
        const color = (k: string) => slot.get(k) ?? 'var(--c-other)'
        const at = new Map(r.times.map((x, i) => [+new Date(x), i]))
        const fill = (keep: (k: string) => boolean) => {
          const v = r.times.map(() => 0)
          for (const c of r.cells) if (keep(c.key)) v[at.get(+new Date(c.t)) ?? 0] += c.seconds / HOUR
          return v
        }
        const layers: Layer[] = top.map((x) => ({ key: x.key, name: x.name, color: color(x.key), values: fill((k) => k === x.key) })).sort((a, b) => a.color.localeCompare(b.color))
        if (heard.length > SHOWN) layers.push({ key: 'rest', name: heard.length === SHOWN + 1 ? heard[SHOWN].name : t('n_others', { n: heard.length - SHOWN }), color: 'var(--c-other)', values: fill((k) => !slot.has(k)) })
        const max = Math.max(...heard.map((x) => x.seconds), 0) || 1
        const pay = r.rows.filter((x) => x.air / Math.max(air, 1) > 0.005).slice(0, 12)
        return (
          <>
            {heard[0] ? (
              <Lead>
                {t('period_the_most_listened_playlist', { period: words.name, name: heard[0].name, percent: dec((heard[0].seconds / seconds) * 100, 0) })}
              </Lead>
            ) : (
              <Notice tone="neutral">{t('the_station_was_on_air')}</Notice>
            )}
            <Panel
              flush
              title={t('playlist_chart')}
              actions={
                <a className={btn('plain', true)} href={`/api${s.base}/reports/playlists${qs({ ...p, format: 'csv' })}`}>
                  <Download className="size-4" />
              {t('download_csv')}
            </a>
              }
            >
              <ol>
                {r.rows.map((x, i) => (
                  <li key={x.key} className="border-t border-line/60 first:border-0">
                    <button type="button" title={t('see_this_playlists_tracks')} onClick={() => nav(`${s.link('stats/tracks')}${search ? search + '&' : '?'}playlist=${x.key}`)} className="row-hover grid w-full grid-cols-[1.75rem_minmax(0,1fr)_4.5rem] items-center gap-x-4 px-5 py-3 text-left lg:grid-cols-[1.75rem_minmax(0,1fr)_7.5rem_9rem_8rem]">
                      <span className={cx('wide num text-center leading-none font-extrabold', i < 3 && x.seconds > 0 ? 'text-2xl' : 'text-lg text-muted')}>{i + 1}</span>
                      <span className="grid min-w-0 gap-1.5">
                        <span className="flex min-w-0 items-center gap-2">
                          <span className="truncate font-semibold">{x.name}</span>
                          <Change now={x.seconds} before={x.prev_seconds} />
                        </span>
                        <span className="h-2 rounded-r-[4px] bg-sunken">
                          <span className="block h-full rounded-r-[4px]" style={{ width: `${(x.seconds / max) * 100}%`, background: color(x.key) }} />
                        </span>
                      </span>
                      <span className="num text-right font-bold">{hours(x.seconds)}</span>
                      <span className="num text-right text-note text-muted max-lg:hidden">{plural(x.people, 'n_people')}</span>
                      <span className="num text-right text-note text-muted max-lg:hidden">{plural(x.plays, 'n_plays')}</span>
                    </button>
                  </li>
                ))}
              </ol>
            </Panel>
            {!!heard.length && (
              <ChartPanel title={t('what_brings_listening_over_time')} note={t('hours_listened_by_playlist_period', { period: r.step === 'day' ? t('day_by_day') : t('hour_by_hour') })} head={[r.step === 'day' ? t('day') : t('time'), ...layers.map((l) => l.name)]} rows={r.times.map((x, i) => [times.title(x), ...layers.map((l) => l.values[i])])}>
                <StackChart axis="h" format={(v) => hours(v * HOUR)} layers={layers} labels={r.times.map(times.label)} titles={r.times.map(times.title)} />
              </ChartPanel>
            )}
            {!!heard.length && pay.length > 1 && (
              <ChartPanel
                title={t('how_well_each_playlist_performs')}
                note={t('solid_dot_to_the_right')}
                head={[t('playlist'), t('airtime_percent'), t('listening_percent'), t('average_listeners')]}
                rows={pay.map((x) => [x.name, (x.air / air) * 100, (x.seconds / seconds) * 100, x.seconds / Math.max(x.air, 1)])}
              >
                <Dumbbell
                  a={t('share_of_airtime')}
                  b={t('share_of_listening')}
                  rows={pay.map((x) => {
                    const d = avg ? (x.seconds / Math.max(x.air, 1) / avg - 1) * 100 : 0
                    return {
                      key: x.key,
                      name: x.name,
                      a: (x.air / air) * 100,
                      b: (x.seconds / seconds) * 100,
                      note: <span className={cx('font-semibold', Math.abs(d) < 5 ? 'text-muted' : d > 0 ? 'text-ok' : 'text-lamp')}>{Math.abs(d) < 5 ? t('average_lowercase') : t('sign_percent_percent_vs_average', { sign: d > 0 ? '+' : '−', percent: dec(Math.abs(d), 0) })}</span>,
                    }
                  })}
                />
              </ChartPanel>
            )}
            {!!r.silent.length && (
              <Notice tone="neutral" action={<Link to={s.link('playlists')} className={btn('soft', true)}>{t('open_the_playlists')}</Link>}>
                {r.silent.length === 1 ? t('on_but_never_aired') : t('on_but_never_aired_in_this_period')}
                <strong>{r.silent.slice(0, 8).join(', ')}</strong>
                {r.silent.length > 8 && t('and_n_more', { n: r.silent.length - 8 })}.
              </Notice>
            )}
          </>
        )
      }}
    </Body>
  )
}

// ---------------------------------------------------------------- audience

const stay: Record<number, string> = { 1: t('under_1_min'), 5: '1–5 min', 15: '5–15 min', 30: '15–30 min', 60: '30–60 min', 180: t('n1_3_hours'), 0: t('over_3_hours') }

function AudienceView({ p, words }: View) {
  const s = useStation()
  const { search } = useLocation()
  const q = useReport<Audience>('audience', p)
  const people = useReport<Trend>('overview', p)
  const time = (l: Count[], f = unknown) => l.map((c) => ({ name: f(c.name), value: c.seconds, note: `${plural(c.n, 'n_listens')}, ${plural(c.unique, 'n_people')}` }))
  const rows = (l: Count[], f = unknown) => l.map((c) => [f(c.name), hours(c.seconds), c.n, c.unique])
  const head = (a: string) => [a, t('listening_time'), t('listens'), t('people')]
  const device = (x: string) => devices[x] ?? unknown(x)
  return (
    <Body q={q}>
      {(r) => {
        const total = r.stays.reduce((n, x) => n + x.n, 0)
        const unique = people.data?.summary.unique ?? 0
        if (!total) return <Empty title={t('no_listening_in_this_period')}>{t('here_you_see_where_and_how')}</Empty>
        const long = r.stays.filter((x) => x.upto === 0 || x.upto >= 60).reduce((n, x) => n + x.n, 0)
        return (
          <>
            <Lead>
              {t('period_half_of_all_listens_lasted', { period: words.name, duration: span(r.typical_seconds) })}
              {!!r.returning && !!unique && ' ' + plural(r.returning, 'out_of_people_n_had_already', { people: plural(unique, 'n_people') })}
            </Lead>
            <div className="grid gap-5 lg:grid-cols-[3fr_2fr]">
              <ChartPanel title={t('how_long_they_stay')} note={t('percent_percent_stay_for_at_least', { percent: dec((long / total) * 100, 0) })} head={[t('length'), t('listens')]} rows={r.stays.map((x) => [stay[x.upto], x.n])}>
                <Columns height={220} rows={r.stays.map((x) => ({ label: stay[x.upto], value: x.n }))} format={int} note={(v) => t('percent_percent_of_listens', { percent: dec((v / total) * 100) })} />
              </ChartPanel>
              <ChartPanel title={t('what_they_listen_with')} note={t('share_of_listening_time')} head={head(t('device'))} rows={rows(r.devices, device)}>
                <SplitBar parts={r.devices.map((c, i) => ({ name: device(c.name), value: c.seconds, color: i < 5 && c.name && c.name !== 'other' ? `var(--c-s${i + 1})` : 'var(--c-other)' }))} />
              </ChartPanel>
            </div>
            <div className="gap-5 lg:columns-2 [&>*]:mb-5 [&>*]:break-inside-avoid">
              <ChartPanel title={t('countries')} head={head(t('country'))} rows={rows(r.countries, country)} actions={<Link to={`${s.link('listeners')}${search}`} className="text-sm font-semibold text-brand-ink hover:underline">{t('see_the_map')}</Link>}>
                <BarList rows={time(r.countries, country)} format={hours} />
              </ChartPanel>
              <ChartPanel title={t('cities')} head={head(t('city'))} rows={rows(r.cities)}>
                <BarList rows={time(r.cities)} format={hours} />
              </ChartPanel>
              <ChartPanel title={t('programs_and_browsers')} head={head(t('program'))} rows={rows(r.clients)}>
                <BarList rows={time(r.clients)} format={hours} />
              </ChartPanel>
              <ChartPanel title={t('systems')} head={head(t('system'))} rows={rows(r.systems)}>
                <BarList rows={time(r.systems)} format={hours} />
              </ChartPanel>
              <ChartPanel title={t('streams')} head={head(t('stream'))} rows={rows(r.mounts)}>
                <BarList rows={time(r.mounts)} format={hours} />
              </ChartPanel>
            </div>
            <p className="text-note text-muted">
              {rich('approximate_locations_from_db_ip_automatic', {
                a: (x) => (
                  <a className="underline" href="https://db-ip.com" target="_blank" rel="noreferrer">
                    {x}
                  </a>
                ),
              })}
            </p>
          </>
        )
      }}
    </Body>
  )
}

// ---------------------------------------------------------------- platforms

const PLATFORMS = ['telegram', 'youtube', 'twitch', 'kick', 'discord']
/** The colors follow the platform. The first one is for the station itself. */
const platformColors = (rows: { platform: string }[]) => {
  const here = PLATFORMS.filter((x) => rows.some((r) => r.platform === x))
  return (x: string) => (here.includes(x) && here.indexOf(x) < 4 ? `var(--c-s${here.indexOf(x) + 2})` : 'var(--c-other)')
}
const spread = (times: string[], cells: PlatformCell[], pick: (c: PlatformCell) => number) => {
  const at = new Map(times.map((x, i) => [+new Date(x), i]))
  const v = times.map(() => 0)
  for (const c of cells) v[at.get(+new Date(c.t)) ?? 0] += pick(c)
  return v
}

/** Where the listening comes from: the station's own addresses, and each of the other platforms. */
function Origins({ r }: { r: Trend }) {
  const s = useStation()
  const { search } = useLocation()
  const times = useTimes(r.step)
  const color = platformColors(r.platforms)
  const list = r.series.map((x) => x.t)
  const others = r.platforms.map((x) => ({ key: x.platform, name: x.name, color: color(x.platform), values: spread(list, r.platform_cells.filter((c) => c.platform === x.platform), (c) => c.seconds / HOUR) }))
  const own: Layer = { key: 'own', name: t('your_page_and_players'), color: 'var(--c-s1)', values: r.series.map((x, i) => Math.max(0, x.seconds / HOUR - others.reduce((n, o) => n + o.values[i], 0))) }
  const layers = [own, ...others]
  return (
    <div className="grid gap-5 lg:grid-cols-[2fr_3fr]">
      <ChartPanel
        title={t('where_people_follow_you')}
        note={t('platforms_tell_how_many_not_who')}
        head={[t('platform'), t('listening_time')]}
        rows={[[own.name, hours(r.summary.seconds - r.summary.elsewhere)], ...r.platforms.map((x) => [x.name, hours(x.seconds)])]}
        actions={
          <Link to={s.link('stats/platforms') + search} className="text-sm font-semibold text-brand-ink hover:underline">
            {t('see_the_platforms')}
          </Link>
        }
      >
        <SplitBar parts={[{ name: own.name, value: r.summary.seconds - r.summary.elsewhere, color: own.color, note: hours(r.summary.seconds - r.summary.elsewhere) }, ...r.platforms.map((x) => ({ name: x.name, value: x.seconds, color: color(x.platform), note: hours(x.seconds) }))]} />
      </ChartPanel>
      <ChartPanel title={t('hours_listened')} note={r.step === 'day' ? t('day_by_day') : t('hour_by_hour')} head={[r.step === 'day' ? t('day') : t('time'), ...layers.map((l) => l.name)]} rows={list.map((x, i) => [times.title(x), ...layers.map((l) => l.values[i])])}>
        <StackChart axis="h" format={(v) => hours(v * HOUR)} layers={layers} labels={list.map(times.label)} titles={list.map(times.title)} />
      </ChartPanel>
    </div>
  )
}

function PlatformsView({ p, words }: View) {
  const s = useStation()
  const [params, setParams] = useSearchParams()
  const one = PLATFORMS.includes(params.get('platform') ?? '') ? params.get('platform')! : ''
  const all = useReport<PlatformChart>('platforms', p)
  const q = useReport<PlatformChart>('platforms', p, { platform: one })
  const times = useTimes(q.data?.step)
  const pick = (x: string) =>
    setParams((o) => {
      const n = new URLSearchParams(o)
      if (x) n.set('platform', x)
      else n.delete('platform')
      return n
    })
  const known = new Map([...(all.data?.now ?? []).map((x) => [x.platform, ''] as const), ...(all.data?.rows ?? []).map((x) => [x.platform, x.name] as const)])
  const label = (x: string) => known.get(x) || x[0].toUpperCase() + x.slice(1)
  const tabs = PLATFORMS.filter((x) => known.has(x) || x === one)
  return (
    <Body q={q}>
      {(r) => {
        const here = r.now.filter((x) => !one || x.platform === one)
        const color = platformColors(all.data?.rows ?? r.rows)
        const layers: Layer[] = r.rows.map((x) => ({ key: x.platform, name: x.name, color: color(x.platform), values: spread(r.times, r.cells.filter((c) => c.platform === x.platform), (c) => c.seconds / HOUR) }))
        const max = Math.max(...r.rows.map((x) => x.seconds), 0) || 1
        const cur = one ? r.rows[0] : undefined
        const now = Date.now()
        const top = r.rows[0]
        return (
          <>
            {tabs.length > 1 && <Segmented label={t('platform')} value={one} onChange={pick} options={[{ value: '', label: t('all_of_them') }, ...tabs.map((x) => ({ value: x, label: label(x) }))]} />}
            {!!here.length && (
              <Panel flush title={t('on_air_now_elsewhere')}>
                <ul>
                  {here.map((x, i) => (
                    <li key={i} className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1 border-t border-line/60 px-5 py-3 first:border-0">
                      <span>
                        <strong>{x.name || label(x.platform)}</strong>
                        <span className="text-muted">
                          , {label(x.platform)}, {inside(x.kind === 'call' ? t('call') : t('live_video'))}
                        </span>
                      </span>
                      {x.viewers == null ? <span className="max-w-[56ch] text-note text-muted">{x.why}</span> : <strong className="num">{plural(x.viewers, 'n_people_now')}</strong>}
                    </li>
                  ))}
                </ul>
              </Panel>
            )}
            {!top || !top.air ? (
              <Empty title={t('no_live_or_call_in_this_period')} action={s.can('webhooks') && <Link to={s.link('integrations/live')} className={btn('soft')}>{t('open_the_integrations')}</Link>}>
                {t('when_the_station_is_live_elsewhere')}
              </Empty>
            ) : cur ? (
              <>
                <section className="grid grid-cols-2 gap-px overflow-hidden rounded-panel bg-line lg:grid-cols-4">
                  {[
                    { label: t('hours_listened'), value: hours(cur.seconds), change: <Change now={cur.seconds} before={cur.prev_seconds} /> },
                    { label: t('average_viewers'), value: dec(cur.avg) },
                    { label: t('peak_viewers'), value: int(cur.peak) },
                    { label: t('time_on_air'), value: hours(cur.air) },
                  ].map((x) => (
                    <div key={x.label} className="grid content-start gap-0.5 bg-surface px-5 pt-3.5 pb-4">
                      <span className="text-note text-muted">{x.label}</span>
                      <span className="flex flex-wrap items-baseline gap-x-2.5">
                        <span className="wide text-[1.375rem] leading-tight font-extrabold">{x.value}</span>
                        {x.change}
                      </span>
                    </div>
                  ))}
                </section>
                <ChartPanel title={t('viewers_over_time')} note={r.step === 'day' ? t('average_day_by_day') : t('average_hour_by_hour')} head={[r.step === 'day' ? t('day') : t('time'), t('average'), t('peak')]} rows={r.cells.map((c) => [times.title(c.t), c.avg, c.max])}>
                  <AreaChart
                    peak
                    whole={false}
                    unit={t('people_lowercase')}
                    format={(v) => dec(v)}
                    points={r.times.map((x) => {
                      const c = r.cells.find((c) => +new Date(c.t) === +new Date(x))
                      return { label: times.label(x), title: times.title(x), value: +new Date(x) <= now ? (c?.avg ?? 0) : null, extra: c ? t('peak_n', { n: int(c.max) }) : undefined }
                    })}
                  />
                </ChartPanel>
                <Panel flush title={t('lives_and_calls')} actions={<PlatformsCsv p={p} platform={one} />}>
                  <Table head={[t('when'), { label: t('name'), className: 'max-md:hidden' }, t('length'), t('average'), t('peak'), { label: t('hours_listened'), className: 'max-md:hidden' }]}>
                    {(r.shows ?? []).map((x, i) => (
                      <tr key={i} className="row-hover">
                        <td>{dateTime(x.start)}</td>
                        <td className="max-md:hidden">
                          {x.name} {x.kind === 'call' && <span className="text-muted">({inside(t('call'))})</span>}
                        </td>
                        <td className="num">{span((+new Date(x.end) - +new Date(x.start)) / 1000)}</td>
                        <td className="num">{dec(x.avg)}</td>
                        <td className="num">{int(x.peak)}</td>
                        <td className="num max-md:hidden">{hours(x.seconds)}</td>
                      </tr>
                    ))}
                  </Table>
                </Panel>
              </>
            ) : (
              <>
                <Lead>{t('period_name_brought_the_most', { period: words.name, name: top.name, hours: hours(top.seconds), people: dec(top.avg) })}</Lead>
                <Panel flush title={t('platforms')} actions={<PlatformsCsv p={p} />}>
                  <ol>
                    {r.rows
                      .filter((x) => x.air)
                      .map((x) => (
                        <li key={x.platform} className="border-t border-line/60 first:border-0">
                          <button type="button" onClick={() => pick(x.platform)} className="row-hover grid w-full grid-cols-[minmax(0,1fr)_4.5rem] items-center gap-4 px-5 py-3 text-left lg:grid-cols-[minmax(0,1fr)_5rem_7rem_7rem_8rem]">
                            <span className="grid min-w-0 gap-1.5">
                              <span className="flex min-w-0 items-center gap-2">
                                <span className="truncate font-semibold">{x.name}</span>
                                <Change now={x.seconds} before={x.prev_seconds} />
                              </span>
                              <span className="h-2 rounded-r-[4px] bg-sunken">
                                <span className="block h-full rounded-r-[4px]" style={{ width: `${(x.seconds / max) * 100}%`, background: color(x.platform) }} />
                              </span>
                            </span>
                            <span className="num text-right font-bold">{hours(x.seconds)}</span>
                            <span className="num text-right text-note text-muted max-lg:hidden">{t('average_n', { n: dec(x.avg) })}</span>
                            <span className="num text-right text-note text-muted max-lg:hidden">{t('peak_n', { n: int(x.peak) })}</span>
                            <span className="num text-right text-note text-muted max-lg:hidden">{t('duration_on_air', { duration: hours(x.air) })}</span>
                          </button>
                        </li>
                      ))}
                  </ol>
                </Panel>
                <ChartPanel title={t('hours_listened')} note={r.step === 'day' ? t('day_by_day') : t('hour_by_hour')} head={[r.step === 'day' ? t('day') : t('time'), ...layers.map((l) => l.name)]} rows={r.times.map((x, i) => [times.title(x), ...layers.map((l) => l.values[i])])}>
                  <StackChart axis="h" format={(v) => hours(v * HOUR)} layers={layers} labels={r.times.map(times.label)} titles={r.times.map(times.title)} />
                </ChartPanel>
              </>
            )}
            <p className="text-note text-muted">{t('counted_once_a_minute')}</p>
          </>
        )
      }}
    </Body>
  )
}

const PlatformsCsv = ({ p, platform }: { p: Period; platform?: string }) => (
  <a className={btn('plain', true)} href={`/api${useStation().base}/reports/platforms${qs({ ...p, platform, format: 'csv' })}`}>
    <Download className="size-4" />
    {t('download_csv')}
  </a>
)
