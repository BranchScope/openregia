import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Download, FileText, Minus, ThumbsDown, ThumbsUp } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { plural, rich, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { DAYS, country, date, dateTime, day, dayShort, dec, hour, int, isoDay, songLabel, span } from '@/lib/format'
import { useStation } from '@/lib/station'
import { Art, Choice, Dialog, Empty, ErrorBox, Loading, Notice, Page, Panel, Segmented, Select, Table, Tabs, btn, cx } from '@/ui'
import { AreaChart, BarList, ChartPanel, Columns, Dumbbell, Heatmap, Spark, SplitBar, StackChart } from '@/ui/charts'
import type { Layer } from '@/ui/charts'
import { usePeriod } from '@/ui/period'
import type { Period, PeriodWords } from '@/ui/period'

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
const hours = (sec: number) => (sec < HOUR ? t('{number} min', { number: dec(sec / 60, 0) }) : t('{number} hours', { number: dec(sec / HOUR, sec < 100 * HOUR ? 1 : 0) }))
const devices: Record<string, string> = { mobile: t('Phone'), desktop: t('Computer'), tablet: t('Tablet'), speaker: t('Smart speaker'), tv: 'TV', car: t('Car'), app: t('App'), bot: t('Automatic program') }
const unknown = (x: string) => x || t('Unknown')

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
  const [royal, setRoyal] = useState(false)
  const to = (x: string) => s.link('stats' + (x && '/' + x)) + search
  return (
    <Page
      title={t('Statistics')}
      actions={
        <button className={btn('soft')} onClick={() => setRoyal(true)}>
          <FileText className="size-4" />
              {t('Royalty report')}
        </button>
      }
    >
      <div className="grid gap-4">
        {picker}
        <Tabs
          items={[
            { to: to(''), label: t('Trends'), end: true },
            { to: to('tracks'), label: t('Tracks') },
            { to: to('playlists'), label: t('Playlists') },
            { to: to('audience'), label: t('Audience') },
          ]}
        />
      </div>
      {view === 'tracks' ? <SongsView p={p} words={words} /> : view === 'playlists' ? <PlaylistsView p={p} words={words} /> : view === 'audience' ? <AudienceView p={p} words={words} /> : <TrendView p={p} words={words} />}
      {royal && <Royalties p={p} onClose={() => setRoyal(false)} />}
    </Page>
  )
}

/** Loading, error, and a veil over old data while the new data arrives. */
function Body<T>({ q, children }: { q: { data?: T; error: unknown; refetch: () => void; isPlaceholderData: boolean }; children: (d: T) => ReactNode }) {
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={10} />
  return <div className={cx('grid gap-5 transition-opacity', q.isPlaceholderData && 'opacity-60')}>{children(q.data)}</div>
}

const Lead = ({ children }: { children: ReactNode }) => <p className="wide max-w-[46ch] text-xl leading-snug font-semibold text-balance sm:text-[23px]">{children}</p>

function Change({ now, before, className }: { now: number; before: number; className?: string }) {
  if (!before) return null
  const d = (now / before - 1) * 100
  const flat = Math.abs(d) < 1
  return (
    <span className={cx('num inline-flex items-center gap-0.5 text-[13px] font-semibold', flat ? 'text-muted' : d > 0 ? 'text-ok' : 'text-lamp', className)}>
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
          { id: 'seconds', label: t('Hours listened'), help: t("Everyone's listening time, added up"), total: hours(r.summary.seconds), now: r.summary.seconds, before: r.previous.seconds, pick: (x) => x.seconds / HOUR, unit: t('hours listened'), show: !none },
          { id: 'unique', label: t('Different people'), help: t('Each counted only once'), total: int(r.summary.unique), now: r.summary.unique, before: r.previous.unique, pick: (x) => x.unique, unit: t('people'), show: !none },
          { id: 'avg', label: t('Average listeners'), help: t('How many people are connected at any given moment'), total: dec(r.summary.avg), now: r.summary.avg, before: r.previous.avg, pick: (x) => x.avg, unit: t('listeners') },
          { id: 'max', label: t('Peak listeners'), help: t('The most crowded moment'), total: int(r.summary.peak), now: r.summary.peak, before: r.previous.peak, pick: (x) => x.max, unit: t('listeners') },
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
              <Notice tone="neutral">{t('Statistics are set to “Count only”: you see how many people listen, not how many are different or where they are. You can change it in System, Settings.')}</Notice>
            ) : r.summary.sessions ? (
              <Lead>
                {plural(r.summary.unique, '{period} {n} person listened to you, for {hours} in total', '{period} {n} people listened to you, for {hours} in total', { period: words.name, hours: hours(r.summary.seconds) })}
                {change == null
                  ? '.'
                  : Math.abs(change) < 1
                    ? t(': about the same as {before}.', { before: words.before })
                    : change > 0
                      ? t(': {percent}% more than {before}.', { percent: dec(change, 0), before: words.before })
                      : t(': {percent}% less than {before}.', { percent: dec(-change, 0), before: words.before })}
              </Lead>
            ) : (
              <Empty title={t('No listening in this period')}>{t("Choose a longer period, or share the station's public page: the numbers will show up here.")}</Empty>
            )}
            <section className="min-w-0 overflow-hidden rounded-panel bg-surface">
              <div role="group" aria-label={t('What to show in the chart')} className={cx('grid grid-cols-2 border-b border-line', list.length > 2 && 'lg:grid-cols-4')}>
                {list.map((x) => {
                  const on = x.id === cur.id
                  return (
                    <button key={x.id} type="button" title={x.help} aria-pressed={on} onClick={() => setM(x.id)} className={cx('grid gap-0.5 border-b-[3px] px-5 pt-3.5 pb-3 text-left transition', on ? 'border-brand' : 'border-transparent hover:bg-sunken/50')}>
                      <span className={cx('text-[13px]', on ? 'font-semibold' : 'text-muted')}>{x.label}</span>
                      <span className="flex flex-wrap items-baseline gap-x-2.5">
                        <span className="wide text-[22px] leading-tight font-extrabold">{x.total}</span>
                        <Change now={x.now} before={x.before} />
                      </span>
                      <Spark values={series.map(x.pick)} className={cx('mt-1', on ? 'text-brand-ink' : 'text-muted/50')} />
                    </button>
                  )
                })}
              </div>
              <div className="px-5 pt-4 pb-5">
                <p className="mb-2 flex flex-wrap gap-x-5 gap-y-1 text-[13px] text-muted">
                  <span className="flex items-center gap-2">
                    <span className="h-0.5 w-5 rounded-full bg-brand" />
                    {cur.label}, {r.step === 'day' ? t('day by day') : t('hour by hour')}
                  </span>
                  {!!cur.before && (
                    <span className="flex items-center gap-2">
                      <span className="w-5 border-t-2 border-dotted border-muted" />
                      {t('Previous period')}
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
            <Highlights p={p} best={best} />
            {new Set(r.heatmap.map((x) => x.dow)).size > 1 && <ChartPanel title={t('When people listen most')} note={best && best.avg > 0 ? t('{day} from {start} to {end} is the most popular time', { day: DAYS[best.dow - 1], start: best.hour, end: best.hour + 1 }) : t('Average by day of the week and hour')} head={[t('Day'), t('Time'), t('Average')]} rows={r.heatmap.map((x) => [DAYS[x.dow - 1], x.hour, x.avg])}>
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
            <span className="text-[13px] text-muted">{t('The most listened track')}</span>
            <strong className="line-clamp-2 leading-snug">{songLabel(song)}</strong>
            <span className="num text-sm text-muted">
              {hours(song.seconds)}, {plural(song.plays, '{n} play', '{n} plays')}
            </span>
          </span>
        </Link>
      )}
      {pl && (
        <Link to={s.link('stats/playlists') + search} className={box}>
          <Ring share={pl.seconds / total} />
          <span className="grid gap-0.5">
            <span className="text-[13px] text-muted">{t('The most listened playlist')}</span>
            <strong className="line-clamp-2 leading-snug">{pl.name}</strong>
            <span className="num text-sm text-muted">
              {hours(pl.seconds)}
              {best && best.avg > 0 && t(', {n} listeners on average', { n: dec(pl.seconds / Math.max(pl.air, 1)) })}
            </span>
          </span>
        </Link>
      )}
    </div>
  )
}
const Ring = ({ share }: { share: number }) => (
  <svg viewBox="0 0 80 80" className="size-20" role="img" aria-label={t('{percent}% of all listening', { percent: dec(share * 100, 0) })}>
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
  { value: 'seconds', label: t('Most listened'), note: t('By listening time: each person counts for the minutes they were connected while the track was on air.'), empty: t("Nobody was connected while this period's tracks were on air.") },
  { value: 'people', label: t('Most people'), note: t('By number of different people who heard the track, even just part of it.'), empty: t("Nobody was connected while this period's tracks were on air.") },
  { value: 'plays', label: t('Most played'), note: t('By number of plays, regardless of how many people were there.'), empty: t("The station didn't play any tracks in this period.") },
  { value: 'gain', label: t('Gain listeners'), note: t('While these tracks are on air, the audience usually grows.'), empty: t('No track made the audience grow in this period.') },
  { value: 'loss', label: t('Lose listeners'), note: t('While these tracks are on air, someone usually leaves.'), empty: t('No track made the audience shrink in this period.') },
  { value: 'votes', label: t('Top rated'), note: t('By rating: likes minus dislikes.'), empty: t('No votes in this period.') },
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
      people: plural(x.people, '{n} person', '{n} people'),
      plays: plural(x.plays, '{n} time', '{n} times'),
      gain: `+${dec(x.delta)}`,
      loss: dec(x.delta),
      votes: (
        <span className="flex items-center justify-end gap-3">
          <span className="flex items-center gap-1" title={t('Like')}>
            <ThumbsUp className="size-3.5 text-muted" />
            {x.up}
          </span>
          <span className="flex items-center gap-1" title={t('Dislike')}>
            <ThumbsDown className="size-3.5 text-muted" />
            {x.down}
          </span>
        </span>
      ),
    })[sort.value]
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <Segmented label={t('Chart')} value={sort.value} onChange={(v) => put('sort', v === 'seconds' ? '' : v)} options={SORTS.map(({ value, label }) => ({ value, label }))} />
        <Select aria-label={t('Playlist')} className="w-auto! max-w-60" value={pl} onChange={(e) => put('playlist', e.target.value)}>
          <option value="">{t('All playlists')}</option>
          {(lists.data?.rows ?? []).map((x) => (
            <option key={x.key} value={x.key}>
              {x.name}
            </option>
          ))}
        </Select>
        <a className={btn('soft') + ' ml-auto'} href={`/api${s.base}/reports/songs${qs({ ...p, ...f, format: 'csv' })}`}>
          <Download className="size-4" />
              {t('Download CSV')}
            </a>
      </div>
      <Body q={q}>
        {(r) => {
          const max = Math.max(...r.rows.map(value), 0) || 1
          return (
            <Panel flush title={sort.label}>
              <p className="-mt-1 max-w-[80ch] px-5 pb-3 text-[13px] text-muted">{sort.note}</p>
              {!r.rows.length ? (
                <Empty title={t('The chart is empty')}>{sort.value === 'votes' && !s.overview?.station.enable_votes ? t('Voting is off: turn it on in the station settings.') : sort.empty}</Empty>
              ) : (
                <ol>
                  {r.rows.map((x) => (
                    <li key={x.song_id} className="border-t border-line/60">
                      <button type="button" onClick={() => setOpen(x)} className="row-hover grid w-full grid-cols-[2.25rem_3.5rem_minmax(0,1fr)_5rem] items-center gap-x-3 px-4 py-2.5 text-left sm:gap-x-4 sm:px-5 lg:grid-cols-[2.5rem_3.5rem_minmax(0,1fr)_7rem_7rem_7rem]">
                        <span className="grid justify-items-center">
                          <span className={cx('wide num leading-none font-extrabold', x.pos <= 3 ? 'text-[26px]' : 'text-lg text-muted')}>{x.pos}</span>
                          {sort.value === 'seconds' && !pl && <Move now={x.pos} before={x.prev} />}
                        </span>
                        <Art src={x.art} className={cx('justify-self-center rounded-ctl', x.pos <= 3 ? 'size-14' : 'size-10')} />
                        <span className="grid min-w-0 gap-1">
                          <span className="truncate leading-snug font-semibold">{x.title || t('Untitled')}</span>
                          <span className="truncate text-[13px] leading-snug text-muted">{x.artist || t('Unknown artist')}</span>
                          <span className="mt-0.5 h-1.5 rounded-r-[4px] bg-sunken">
                            <span className={cx('block h-full rounded-r-[4px]', sort.value === 'loss' ? 'bg-lamp' : 'bg-brand')} style={{ width: `${Math.max(1, (Math.max(value(x), 0) / max) * 100)}%` }} />
                          </span>
                        </span>
                        <span className="num text-right font-bold">{text(x)}</span>
                        <span className="num text-right text-[13px] text-muted max-lg:hidden">{sort.value === 'people' ? hours(x.seconds) : plural(x.people, '{n} person', '{n} people')}</span>
                        <span className="num text-right text-[13px] text-muted max-lg:hidden">{sort.value === 'plays' ? hours(x.seconds) : plural(x.plays, '{n} play', '{n} plays')}</span>
                      </button>
                    </li>
                  ))}
                </ol>
              )}
              {r.rows.length === limit && limit < 200 && (
                <button type="button" className={btn('plain') + ' mx-3 mt-2'} onClick={() => setLimit(limit === 25 ? 100 : 200)}>
                  {t('Show more tracks')}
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

/** How many positions it gained or lost since the previous period, as in radio charts. */
function Move({ now, before }: { now: number; before: number | null }) {
  const d = before ? before - now : 0
  const c = 'num mt-1 flex items-center text-[11px] leading-none font-bold'
  if (!before)
    return (
      <span className={cx(c, 'text-brand-ink')} title={t("It wasn't in the previous period's chart")}>
        {t('New')}
      </span>
    )
  if (!d)
    return (
      <span className={cx(c, 'text-muted')} title={t('Same position as in the previous period')}>
        <Minus className="size-3" />
      </span>
    )
  return (
    <span className={cx(c, d > 0 ? 'text-ok' : 'text-lamp')} title={t('It was number {before}', { before })}>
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
    <Dialog open onClose={onClose} size="lg" title={song.title || t('Untitled')}>
      <div className="grid gap-5">
        <div className="flex items-center gap-4">
          <Art src={song.art} className="size-20 rounded-ctl" />
          <div className="grid gap-1">
            <p className="font-semibold">{song.artist || t('Unknown artist')}</p>
            <p className="text-sm text-muted">
              {source && t('From “{source}”: ', { source })}
              {t('{hours} of listening, {people}, {plays}. {average} listeners on average while it plays.', {
                hours: hours(song.seconds),
                people: plural(song.people, '{n} person', '{n} people'),
                plays: plural(song.plays, '{n} play', '{n} plays'),
                average: dec(song.seconds / Math.max(song.air, 1)),
              })}
            </p>
          </div>
        </div>
        {!q.data ? (
          <Loading />
        ) : (
          <>
            <div>
              <h3 className="mb-1 text-sm font-bold">{t('Minutes listened')}</h3>
              <AreaChart height={180} whole={false} unit={t('minutes')} points={q.data.series.map((x) => ({ label: times.label(x.t), title: times.title(x.t), value: x.seconds / 60, extra: plural(x.plays, '{n} play', '{n} plays') }))} />
            </div>
            <div>
              <h3 className="mb-1 text-sm font-bold">{t('When it was on air')}</h3>
              <Table className="-mx-2" head={[t('Time'), t('From'), { label: t('Listeners'), className: 'text-right' }, { label: t('Change'), className: 'text-right' }]}>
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
        if (!r.rows.length) return <Empty title={t('Nothing on air in this period')}>{t('Choose another period.')}</Empty>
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
        if (heard.length > SHOWN) layers.push({ key: 'rest', name: heard.length === SHOWN + 1 ? heard[SHOWN].name : t('{n} others', { n: heard.length - SHOWN }), color: 'var(--c-other)', values: fill((k) => !slot.has(k)) })
        const max = Math.max(...heard.map((x) => x.seconds), 0) || 1
        const pay = r.rows.filter((x) => x.air / Math.max(air, 1) > 0.005).slice(0, 12)
        return (
          <>
            {heard[0] ? (
              <Lead>
                {t('{period} the most listened playlist is {name}, with {percent}% of all listening.', { period: words.name, name: heard[0].name, percent: dec((heard[0].seconds / seconds) * 100, 0) })}
              </Lead>
            ) : (
              <Notice tone="neutral">{t('The station was on air in this period, but nobody was connected.')}</Notice>
            )}
            <Panel
              flush
              title={t('Playlist chart')}
              actions={
                <a className={btn('plain', true)} href={`/api${s.base}/reports/playlists${qs({ ...p, format: 'csv' })}`}>
                  <Download className="size-4" />
              {t('Download CSV')}
            </a>
              }
            >
              <ol>
                {r.rows.map((x, i) => (
                  <li key={x.key} className="border-t border-line/60 first:border-0">
                    <button type="button" title={t("See this playlist's tracks")} onClick={() => nav(`${s.link('stats/tracks')}${search ? search + '&' : '?'}playlist=${x.key}`)} className="row-hover grid w-full grid-cols-[1.75rem_minmax(0,1fr)_4.5rem] items-center gap-x-4 px-5 py-3 text-left lg:grid-cols-[1.75rem_minmax(0,1fr)_7.5rem_9rem_8rem]">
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
                      <span className="num text-right text-[13px] text-muted max-lg:hidden">{plural(x.people, '{n} person', '{n} people')}</span>
                      <span className="num text-right text-[13px] text-muted max-lg:hidden">{plural(x.plays, '{n} play', '{n} plays')}</span>
                    </button>
                  </li>
                ))}
              </ol>
            </Panel>
            {!!heard.length && (
              <ChartPanel title={t('What brings listening, over time')} note={t('Hours listened by playlist, {period}', { period: r.step === 'day' ? t('day by day') : t('hour by hour') })} head={[r.step === 'day' ? t('Day') : t('Time'), ...layers.map((l) => l.name)]} rows={r.times.map((x, i) => [times.title(x), ...layers.map((l) => l.values[i])])}>
                <StackChart axis="h" format={(v) => hours(v * HOUR)} layers={layers} labels={r.times.map(times.label)} titles={r.times.map(times.title)} />
              </ChartPanel>
            )}
            {!!heard.length && pay.length > 1 && (
              <ChartPanel
                title={t('How well each playlist performs')}
                note={t("Solid dot to the right of the hollow one: it brings more listening than the airtime it takes. The time of day matters too: at night it's normal to perform less")}
                head={[t('Playlist'), t('Airtime %'), t('Listening %'), t('Average listeners')]}
                rows={pay.map((x) => [x.name, (x.air / air) * 100, (x.seconds / seconds) * 100, x.seconds / Math.max(x.air, 1)])}
              >
                <Dumbbell
                  a={t('Share of airtime')}
                  b={t('Share of listening')}
                  rows={pay.map((x) => {
                    const d = avg ? (x.seconds / Math.max(x.air, 1) / avg - 1) * 100 : 0
                    return {
                      key: x.key,
                      name: x.name,
                      a: (x.air / air) * 100,
                      b: (x.seconds / seconds) * 100,
                      note: <span className={cx('font-semibold', Math.abs(d) < 5 ? 'text-muted' : d > 0 ? 'text-ok' : 'text-lamp')}>{Math.abs(d) < 5 ? t('average') : t('{sign}{percent}% vs average', { sign: d > 0 ? '+' : '−', percent: dec(Math.abs(d), 0) })}</span>,
                    }
                  })}
                />
              </ChartPanel>
            )}
            {!!r.silent.length && (
              <Notice tone="neutral" action={<Link to={s.link('playlists')} className={btn('soft', true)}>{t('Open the playlists')}</Link>}>
                {r.silent.length === 1 ? t('On but never aired in this period: |one playlist') : t('On but never aired in this period: |several playlists')}
                <strong>{r.silent.slice(0, 8).join(', ')}</strong>
                {r.silent.length > 8 && t(' and {n} more', { n: r.silent.length - 8 })}.
              </Notice>
            )}
          </>
        )
      }}
    </Body>
  )
}

// ---------------------------------------------------------------- audience

const stay: Record<number, string> = { 1: t('under 1 min'), 5: '1–5 min', 15: '5–15 min', 30: '15–30 min', 60: '30–60 min', 180: t('1–3 hours'), 0: t('over 3 hours') }

function AudienceView({ p, words }: View) {
  const s = useStation()
  const { search } = useLocation()
  const q = useReport<Audience>('audience', p)
  const people = useReport<Trend>('overview', p)
  const time = (l: Count[], f = unknown) => l.map((c) => ({ name: f(c.name), value: c.seconds, note: `${plural(c.n, '{n} listen', '{n} listens')}, ${plural(c.unique, '{n} person', '{n} people')}` }))
  const rows = (l: Count[], f = unknown) => l.map((c) => [f(c.name), hours(c.seconds), c.n, c.unique])
  const head = (a: string) => [a, t('Listening time'), t('Listens'), t('People')]
  const device = (x: string) => devices[x] ?? unknown(x)
  return (
    <Body q={q}>
      {(r) => {
        const total = r.stays.reduce((n, x) => n + x.n, 0)
        const unique = people.data?.summary.unique ?? 0
        if (!total) return <Empty title={t('No listening in this period')}>{t('Here you see where and how people listen, and how long they stay.')}</Empty>
        const long = r.stays.filter((x) => x.upto === 0 || x.upto >= 60).reduce((n, x) => n + x.n, 0)
        return (
          <>
            <Lead>
              {t('{period} half of all listens lasted longer than {duration}.', { period: words.name, duration: span(r.typical_seconds) })}
              {!!r.returning && !!unique && ' ' + plural(r.returning, 'Out of {people}, {n} had already listened to you before.', 'Out of {people}, {n} had already listened to you before.', { people: plural(unique, '{n} person', '{n} people') })}
            </Lead>
            <div className="grid gap-5 lg:grid-cols-[3fr_2fr]">
              <ChartPanel title={t('How long they stay')} note={t('{percent}% stay for at least half an hour', { percent: dec((long / total) * 100, 0) })} head={[t('Length'), t('Listens')]} rows={r.stays.map((x) => [stay[x.upto], x.n])}>
                <Columns height={220} rows={r.stays.map((x) => ({ label: stay[x.upto], value: x.n }))} format={int} note={(v) => t('{percent}% of listens', { percent: dec((v / total) * 100) })} />
              </ChartPanel>
              <ChartPanel title={t('What they listen with')} note={t('Share of listening time')} head={head(t('Device'))} rows={rows(r.devices, device)}>
                <SplitBar parts={r.devices.map((c, i) => ({ name: device(c.name), value: c.seconds, color: i < 5 && c.name && c.name !== 'other' ? `var(--c-s${i + 1})` : 'var(--c-other)' }))} />
              </ChartPanel>
            </div>
            <div className="gap-5 lg:columns-2 [&>*]:mb-5 [&>*]:break-inside-avoid">
              <ChartPanel title={t('Countries')} head={head(t('Country'))} rows={rows(r.countries, country)} actions={<Link to={`${s.link('listeners')}${search}`} className="text-sm font-semibold text-brand-ink hover:underline">{t('See the map')}</Link>}>
                <BarList rows={time(r.countries, country)} format={hours} />
              </ChartPanel>
              <ChartPanel title={t('Cities')} head={head(t('City'))} rows={rows(r.cities)}>
                <BarList rows={time(r.cities)} format={hours} />
              </ChartPanel>
              <ChartPanel title={t('Programs and browsers')} head={head(t('Program'))} rows={rows(r.clients)}>
                <BarList rows={time(r.clients)} format={hours} />
              </ChartPanel>
              <ChartPanel title={t('Systems')} head={head(t('System'))} rows={rows(r.systems)}>
                <BarList rows={time(r.systems)} format={hours} />
              </ChartPanel>
              <ChartPanel title={t('Streams')} head={head(t('Stream'))} rows={rows(r.mounts)}>
                <BarList rows={time(r.mounts)} format={hours} />
              </ChartPanel>
            </div>
            <p className="text-[13px] text-muted">
              {rich('Approximate locations from <a>DB-IP</a>. Automatic programs (monitors, search engines) are left out.', {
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

// ---------------------------------------------------------------- royalties

function Royalties({ p, onClose }: { p: Period; onClose: () => void }) {
  const s = useStation()
  const [f, setF] = useState<'tracks' | 'plays' | 'soundexchange'>('tracks')
  const url = `/api${s.base}/reports/royalties${qs({ ...p, format: f })}`
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('Royalty report')}
      footer={
        <a className={btn('primary')} href={url}>
          <Download className="size-4" />
          {t('Download')}
        </a>
      }
    >
      <div className="grid gap-4">
        <p className="text-sm text-muted">
          {t('Period from {from} to {to}. Change it on the statistics page.', { from: day(p.from), to: day(p.to) })}
        </p>
        <Choice
          value={f}
          onChange={setF}
          options={[
            { value: 'tracks', label: t('List of tracks'), help: t('One row per track, with plays, total length and listens.') },
            { value: 'plays', label: t('List of plays'), help: t('One row for every time a track aired, with date and time.') },
            { value: 'soundexchange', label: 'SoundExchange', help: t('The text format required in the United States.') },
          ]}
        />
        <Notice tone="neutral">{t('Composer, label and ISRC come from the track details: fill them in on the Music page. Check with your rights organization which format your license requires.')}</Notice>
      </div>
    </Dialog>
  )
}
