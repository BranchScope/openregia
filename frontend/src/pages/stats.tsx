import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Download, FileText, Minus, ThumbsDown, ThumbsUp } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { DAYS, country, dateTime, dayShort, dec, hour, int, isoDay, plural, songLabel, span } from '@/lib/format'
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
/** Ore ascoltate: la somma del tempo di tutti. Sotto l'ora si dicono i minuti. */
const hours = (sec: number) => (sec < HOUR ? `${dec(sec / 60, 0)} min` : `${dec(sec / HOUR, sec < 100 * HOUR ? 1 : 0)} ore`)
const devices: Record<string, string> = { mobile: 'Telefono', desktop: 'Computer', tablet: 'Tablet', speaker: 'Altoparlante smart', tv: 'TV', car: 'Auto', app: 'App', bot: 'Programma automatico' }
const unknown = (x: string) => x || 'Sconosciuto'

function useReport<T>(what: string, p: Period, extra: Record<string, unknown> = {}) {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'stats', what, p, extra], placeholderData: keepPreviousData, queryFn: () => api.get<T>(`${s.base}/reports/${what}${qs({ ...p, ...extra })}`) })
}

/** Etichette del tempo: ore se il periodo è breve, giorni altrimenti. */
function useTimes(step: 'hour' | 'day' | undefined) {
  const tz = useStation().overview?.station.timezone
  return {
    label: (t: string) => (step === 'day' ? new Date(t).toLocaleDateString('it-IT', { day: 'numeric', month: 'short', timeZone: tz }) : hour(t, tz)),
    title: (t: string) => (step === 'day' ? dayShort(t, tz) : `${dayShort(t, tz)}, ore ${hour(t, tz)}`),
  }
}

export function StatsPage() {
  const s = useStation()
  const { view = 'andamento' } = useParams()
  const { search } = useLocation()
  const [p, picker, words] = usePeriod('7')
  const [royal, setRoyal] = useState(false)
  const to = (x: string) => s.link('statistiche' + (x && '/' + x)) + search
  return (
    <Page
      title="Statistiche"
      actions={
        <button className={btn('soft')} onClick={() => setRoyal(true)}>
          <FileText className="size-4" />
          Borderò per i diritti
        </button>
      }
    >
      <div className="grid gap-4">
        {picker}
        <Tabs
          items={[
            { to: to(''), label: 'Andamento', end: true },
            { to: to('brani'), label: 'Brani' },
            { to: to('playlist'), label: 'Playlist' },
            { to: to('pubblico'), label: 'Pubblico' },
          ]}
        />
      </div>
      {view === 'brani' ? <SongsView p={p} words={words} /> : view === 'playlist' ? <PlaylistsView p={p} words={words} /> : view === 'pubblico' ? <AudienceView p={p} words={words} /> : <TrendView p={p} words={words} />}
      {royal && <Royalties p={p} onClose={() => setRoyal(false)} />}
    </Page>
  )
}

/** Attesa, errore e velo sui dati vecchi mentre arrivano quelli nuovi. */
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
      {flat ? 'uguale' : `${dec(Math.abs(d), 0)}%`}
    </span>
  )
}

// ---------------------------------------------------------------- andamento

type Measure = 'seconds' | 'unique' | 'avg' | 'max'

function TrendView({ p, words }: View) {
  const q = useReport<Trend>('overview', p)
  const [m, setM] = useState<Measure>('seconds')
  const t = useTimes(q.data?.step)
  return (
    <Body q={q}>
      {(r) => {
        const none = r.level === 'none'
        const now = Date.now()
        const all: { id: Measure; label: string; help: string; total: string; now: number; before: number; pick: (x: Slot) => number; unit: string; show?: boolean }[] = [
          { id: 'seconds', label: 'Ore ascoltate', help: 'Il tempo di ascolto di tutti, sommato', total: hours(r.summary.seconds), now: r.summary.seconds, before: r.previous.seconds, pick: (x) => x.seconds / HOUR, unit: 'ore ascoltate', show: !none },
          { id: 'unique', label: 'Persone diverse', help: 'Ognuna contata una volta sola', total: int(r.summary.unique), now: r.summary.unique, before: r.previous.unique, pick: (x) => x.unique, unit: 'persone', show: !none },
          { id: 'avg', label: 'In media insieme', help: 'Quante persone collegate in un momento qualsiasi', total: dec(r.summary.avg), now: r.summary.avg, before: r.previous.avg, pick: (x) => x.avg, unit: 'insieme' },
          { id: 'max', label: 'Massimo insieme', help: 'Il momento più affollato', total: int(r.summary.peak), now: r.summary.peak, before: r.previous.peak, pick: (x) => x.max, unit: 'insieme' },
        ]
        const list = all.filter((x) => x.show !== false)
        const cur = list.find((x) => x.id === m) ?? list[0]
        // Le ore e i giorni non ancora arrivati non sono "zero ascoltatori": la linea si ferma ad adesso.
        const series = r.series.filter((x) => +new Date(x.t) <= now)
        const best = [...r.heatmap].sort((a, b) => b.avg - a.avg)[0]
        const change = cur.before && r.previous.seconds ? (r.summary.seconds / r.previous.seconds - 1) * 100 : null
        return (
          <>
            {none ? (
              <Notice tone="neutral">Le statistiche sono impostate su «Solo il conteggio»: si vede quanta gente ascolta, non quante persone diverse né da dove. Si cambia in Sistema, Impostazioni.</Notice>
            ) : r.summary.sessions ? (
              <Lead>
                {words.name} {r.summary.unique === 1 ? 'ti ha ascoltato 1 persona' : `ti hanno ascoltato ${int(r.summary.unique)} persone`}, per {hours(r.summary.seconds)} in tutto
                {change == null ? '.' : Math.abs(change) < 1 ? `: come ${words.before.replace(/^a(i|l)? /, (_, x) => (x === 'i' ? 'i ' : x === 'l' ? 'il ' : ''))}.` : `: il ${dec(Math.abs(change), 0)}% in ${change > 0 ? 'più' : 'meno'} rispetto ${words.before}.`}
              </Lead>
            ) : (
              <Empty title="Nessun ascolto in questo periodo">Scegli un periodo più lungo, oppure condividi la pagina pubblica della radio: i numeri compaiono qui da soli.</Empty>
            )}
            <section className="min-w-0 overflow-hidden rounded-panel bg-surface">
              <div role="group" aria-label="Cosa mostrare nel grafico" className={cx('grid grid-cols-2 border-b border-line', list.length > 2 && 'lg:grid-cols-4')}>
                {list.map((x) => {
                  const on = x.id === cur.id
                  return (
                    <button key={x.id} type="button" title={x.help} aria-pressed={on} onClick={() => setM(x.id)} className={cx('grid gap-0.5 border-b-[3px] px-5 pt-3.5 pb-3 text-left transition', on ? 'border-brand' : 'border-transparent hover:bg-sunken/50')}>
                      <span className={cx('text-[13px]', on ? 'font-semibold' : 'text-muted')}>{x.label}</span>
                      <span className="flex flex-wrap items-baseline gap-x-2.5">
                        <span className="wide text-[22px] leading-tight font-extrabold">{x.total}</span>
                        <Change now={x.now} before={x.before} />
                      </span>
                      <Spark values={series.map(x.pick)} className={cx('mt-1', on ? 'text-brand' : 'text-muted/50')} />
                    </button>
                  )
                })}
              </div>
              <div className="px-5 pt-4 pb-5">
                <p className="mb-2 flex flex-wrap gap-x-5 gap-y-1 text-[13px] text-muted">
                  <span className="flex items-center gap-2">
                    <span className="h-0.5 w-5 rounded-full bg-brand" />
                    {cur.label}, {r.step === 'day' ? 'giorno per giorno' : 'ora per ora'}
                  </span>
                  {!!cur.before && (
                    <span className="flex items-center gap-2">
                      <span className="w-5 border-t-2 border-dotted border-muted" />
                      Periodo precedente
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
                  points={r.series.map((x) => ({ label: t.label(x.t), title: t.title(x.t), value: +new Date(x.t) <= now ? cur.pick(x) : null }))}
                />
              </div>
            </section>
            <Highlights p={p} best={best} />
            {new Set(r.heatmap.map((x) => x.dow)).size > 1 && <ChartPanel title="Quando si ascolta di più" note={best && best.avg > 0 ? `${DAYS[best.dow - 1]} dalle ${best.hour} alle ${best.hour + 1} è il momento più seguito` : 'Media per giorno della settimana e ora'} head={['Giorno', 'Ora', 'Media']} rows={r.heatmap.map((x) => [DAYS[x.dow - 1], x.hour, x.avg])}>
              <Heatmap cells={r.heatmap} />
            </ChartPanel>}
          </>
        )
      }}
    </Body>
  )
}

/** Il brano, la playlist e l'orario che contano di più: portano alla scheda che li spiega. */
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
        <Link to={s.link('statistiche/brani') + search} className={box}>
          <Art src={song.art} className="size-20 rounded-ctl" />
          <span className="grid gap-0.5">
            <span className="text-[13px] text-muted">Il brano più ascoltato</span>
            <strong className="line-clamp-2 leading-snug">{songLabel(song)}</strong>
            <span className="num text-sm text-muted">
              {hours(song.seconds)}, {plural(song.plays, 'passaggio', 'passaggi')}
            </span>
          </span>
        </Link>
      )}
      {pl && (
        <Link to={s.link('statistiche/playlist') + search} className={box}>
          <Ring share={pl.seconds / total} />
          <span className="grid gap-0.5">
            <span className="text-[13px] text-muted">La playlist più ascoltata</span>
            <strong className="line-clamp-2 leading-snug">{pl.name}</strong>
            <span className="num text-sm text-muted">
              {hours(pl.seconds)}
              {best && best.avg > 0 && `, ${dec(pl.seconds / Math.max(pl.air, 1))} ascoltatori in media`}
            </span>
          </span>
        </Link>
      )}
    </div>
  )
}
const Ring = ({ share }: { share: number }) => (
  <svg viewBox="0 0 80 80" className="size-20" role="img" aria-label={`${dec(share * 100, 0)}% dell'ascolto`}>
    <circle cx="40" cy="40" r="33" fill="none" stroke="var(--c-sunken)" strokeWidth="9" />
    <circle cx="40" cy="40" r="33" fill="none" stroke="var(--c-brand)" strokeWidth="9" pathLength="100" strokeDasharray={`${share * 100} 100`} transform="rotate(-90 40 40)" />
    <text x="40" y="46" textAnchor="middle" fontSize="18" fontWeight="800" fill="var(--c-ink)">
      {dec(share * 100, 0)}%
    </text>
  </svg>
)

// ---------------------------------------------------------------- brani

type Sort = 'seconds' | 'people' | 'plays' | 'gain' | 'loss' | 'votes'
const SORTS: { value: Sort; label: string; note: string; empty: string }[] = [
  { value: 'seconds', label: 'Più ascoltati', note: 'In ordine di tempo di ascolto: ogni persona vale per i minuti in cui era collegata mentre il brano era in onda.', empty: 'Nessuno era collegato mentre andavano in onda i brani di questo periodo.' },
  { value: 'people', label: 'Più persone', note: 'In ordine di persone diverse che hanno sentito il brano, anche solo in parte.', empty: 'Nessuno era collegato mentre andavano in onda i brani di questo periodo.' },
  { value: 'plays', label: 'Più trasmessi', note: 'In ordine di passaggi in onda, senza contare quanta gente c’era.', empty: 'In questo periodo la radio non ha trasmesso brani.' },
  { value: 'gain', label: 'Attirano', note: 'Mentre questi brani sono in onda, di solito gli ascoltatori aumentano.', empty: 'Nessun brano ha fatto aumentare gli ascoltatori in questo periodo.' },
  { value: 'loss', label: 'Allontanano', note: 'Mentre questi brani sono in onda, di solito qualcuno se ne va.', empty: 'Nessun brano ha fatto calare gli ascoltatori in questo periodo.' },
  { value: 'votes', label: 'Più votati', note: 'In ordine di gradimento: «mi piace» meno «non mi piace».', empty: 'Nessun voto in questo periodo.' },
]

function SongsView({ p }: View) {
  const s = useStation()
  const [sp, setSp] = useSearchParams()
  const sort = (SORTS.find((x) => x.value === sp.get('ordine')) ?? SORTS[0]) as (typeof SORTS)[number]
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
      people: plural(x.people, 'persona', 'persone'),
      plays: plural(x.plays, 'volta', 'volte'),
      gain: `+${dec(x.delta)}`,
      loss: dec(x.delta),
      votes: (
        <span className="flex items-center justify-end gap-3">
          <span className="flex items-center gap-1" title="Mi piace">
            <ThumbsUp className="size-3.5 text-muted" />
            {x.up}
          </span>
          <span className="flex items-center gap-1" title="Non mi piace">
            <ThumbsDown className="size-3.5 text-muted" />
            {x.down}
          </span>
        </span>
      ),
    })[sort.value]
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <Segmented label="Classifica" value={sort.value} onChange={(v) => put('ordine', v === 'seconds' ? '' : v)} options={SORTS.map(({ value, label }) => ({ value, label }))} />
        <Select aria-label="Playlist" className="w-auto! max-w-60" value={pl} onChange={(e) => put('playlist', e.target.value)}>
          <option value="">Tutte le playlist</option>
          {(lists.data?.rows ?? []).map((x) => (
            <option key={x.key} value={x.key}>
              {x.name}
            </option>
          ))}
        </Select>
        <a className={btn('soft') + ' ml-auto'} href={`/api${s.base}/reports/songs${qs({ ...p, ...f, format: 'csv' })}`}>
          <Download className="size-4" />
          Scarica CSV
        </a>
      </div>
      <Body q={q}>
        {(r) => {
          const max = Math.max(...r.rows.map(value), 0) || 1
          return (
            <Panel flush title={sort.label}>
              <p className="-mt-1 max-w-[80ch] px-5 pb-3 text-[13px] text-muted">{sort.note}</p>
              {!r.rows.length ? (
                <Empty title="Classifica vuota">{sort.value === 'votes' && !s.overview?.station.enable_votes ? 'I voti sono spenti: si accendono nelle impostazioni della stazione.' : sort.empty}</Empty>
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
                          <span className="truncate leading-snug font-semibold">{x.title || 'Senza titolo'}</span>
                          <span className="truncate text-[13px] leading-snug text-muted">{x.artist || 'Artista sconosciuto'}</span>
                          <span className="mt-0.5 h-1.5 rounded-r-[4px] bg-sunken">
                            <span className={cx('block h-full rounded-r-[4px]', sort.value === 'loss' ? 'bg-lamp' : 'bg-brand')} style={{ width: `${Math.max(1, (Math.max(value(x), 0) / max) * 100)}%` }} />
                          </span>
                        </span>
                        <span className="num text-right font-bold">{text(x)}</span>
                        <span className="num text-right text-[13px] text-muted max-lg:hidden">{sort.value === 'people' ? hours(x.seconds) : plural(x.people, 'persona', 'persone')}</span>
                        <span className="num text-right text-[13px] text-muted max-lg:hidden">{sort.value === 'plays' ? hours(x.seconds) : plural(x.plays, 'passaggio', 'passaggi')}</span>
                      </button>
                    </li>
                  ))}
                </ol>
              )}
              {r.rows.length === limit && limit < 200 && (
                <button type="button" className={btn('plain') + ' mx-3 mt-2'} onClick={() => setLimit(limit === 25 ? 100 : 200)}>
                  Mostra altri brani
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

/** Quante posizioni ha guadagnato o perso rispetto al periodo prima, come nelle classifiche alla radio. */
function Move({ now, before }: { now: number; before: number | null }) {
  const d = before ? before - now : 0
  const c = 'num mt-1 flex items-center text-[11px] leading-none font-bold'
  if (!before)
    return (
      <span className={cx(c, 'text-brand')} title="Non era in classifica nel periodo precedente">
        Nuovo
      </span>
    )
  if (!d)
    return (
      <span className={cx(c, 'text-muted')} title="Stessa posizione del periodo precedente">
        <Minus className="size-3" />
      </span>
    )
  return (
    <span className={cx(c, d > 0 ? 'text-ok' : 'text-lamp')} title={`Era al numero ${before}`}>
      {d > 0 ? <ArrowUp className="size-3" /> : <ArrowDown className="size-3" />}
      {Math.abs(d)}
    </span>
  )
}

function SongDialog({ p, song, playlist, source, onClose }: { p: Period; song: SongStat; playlist: string; source?: string; onClose: () => void }) {
  const tz = useStation().overview?.station.timezone
  const q = useReport<{ step: 'hour' | 'day'; series: { t: string; seconds: number; plays: number }[]; plays: { started_at: string; source: string; listeners_start: number; delta: number; seconds: number }[] }>(`songs/${song.song_id}`, p, { playlist })
  const t = useTimes(q.data?.step)
  return (
    <Dialog open onClose={onClose} size="lg" title={song.title || 'Senza titolo'}>
      <div className="grid gap-5">
        <div className="flex items-center gap-4">
          <Art src={song.art} className="size-20 rounded-ctl" />
          <div className="grid gap-1">
            <p className="font-semibold">{song.artist || 'Artista sconosciuto'}</p>
            <p className="text-sm text-muted">
              {source && `Da «${source}»: `}
              {hours(song.seconds)} di ascolto, {plural(song.people, 'persona', 'persone')}, {plural(song.plays, 'passaggio', 'passaggi')}. In media {dec(song.seconds / Math.max(song.air, 1))} ascoltatori mentre suona.
            </p>
          </div>
        </div>
        {!q.data ? (
          <Loading />
        ) : (
          <>
            <div>
              <h3 className="mb-1 text-sm font-bold">Minuti ascoltati</h3>
              <AreaChart height={180} whole={false} unit="minuti" points={q.data.series.map((x) => ({ label: t.label(x.t), title: t.title(x.t), value: x.seconds / 60, extra: plural(x.plays, 'passaggio', 'passaggi') }))} />
            </div>
            <div>
              <h3 className="mb-1 text-sm font-bold">Quando è andato in onda</h3>
              <Table className="-mx-2" head={['Ora', 'Da', { label: 'Ascoltatori', className: 'text-right' }, { label: 'Variazione', className: 'text-right' }]}>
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

// ---------------------------------------------------------------- playlist

const SHOWN = 5
function PlaylistsView({ p, words }: View) {
  const s = useStation()
  const nav = useNavigate()
  const { search } = useLocation()
  const q = useReport<PlaylistChart>('playlists', p)
  const t = useTimes(q.data?.step)
  return (
    <Body q={q}>
      {(r) => {
        const heard = r.rows.filter((x) => x.seconds > 0)
        const seconds = heard.reduce((n, x) => n + x.seconds, 0)
        const air = r.rows.reduce((n, x) => n + x.air, 0)
        if (!r.rows.length) return <Empty title="Niente in onda in questo periodo">Scegli un altro periodo.</Empty>
        const avg = seconds / Math.max(air, 1)
        // Il colore segue la playlist, non la posizione: cambiando classifica resta lo stesso.
        const top = heard.slice(0, SHOWN)
        const slot = new Map([...top].sort((a, b) => a.key.localeCompare(b.key, 'it', { numeric: true })).map((x, i) => [x.key, `var(--c-s${i + 1})`]))
        const color = (k: string) => slot.get(k) ?? 'var(--c-other)'
        const at = new Map(r.times.map((x, i) => [+new Date(x), i]))
        const fill = (keep: (k: string) => boolean) => {
          const v = r.times.map(() => 0)
          for (const c of r.cells) if (keep(c.key)) v[at.get(+new Date(c.t)) ?? 0] += c.seconds / HOUR
          return v
        }
        const layers: Layer[] = top.map((x) => ({ key: x.key, name: x.name, color: color(x.key), values: fill((k) => k === x.key) })).sort((a, b) => a.color.localeCompare(b.color))
        if (heard.length > SHOWN) layers.push({ key: 'rest', name: heard.length === SHOWN + 1 ? heard[SHOWN].name : `Altre ${heard.length - SHOWN}`, color: 'var(--c-other)', values: fill((k) => !slot.has(k)) })
        const max = Math.max(...heard.map((x) => x.seconds), 0) || 1
        const pay = r.rows.filter((x) => x.air / Math.max(air, 1) > 0.005).slice(0, 12)
        return (
          <>
            {heard[0] ? (
              <Lead>
                {words.name} la playlist più ascoltata è {heard[0].name}, con il {dec((heard[0].seconds / seconds) * 100, 0)}% di tutto l’ascolto.
              </Lead>
            ) : (
              <Notice tone="neutral">In questo periodo la radio ha trasmesso, ma nessuno era collegato.</Notice>
            )}
            <Panel
              flush
              title="Classifica delle playlist"
              actions={
                <a className={btn('plain', true)} href={`/api${s.base}/reports/playlists${qs({ ...p, format: 'csv' })}`}>
                  <Download className="size-4" />
                  Scarica CSV
                </a>
              }
            >
              <ol>
                {r.rows.map((x, i) => (
                  <li key={x.key} className="border-t border-line/60 first:border-0">
                    <button type="button" title="Vedi i brani di questa playlist" onClick={() => nav(`${s.link('statistiche/brani')}${search ? search + '&' : '?'}playlist=${x.key}`)} className="row-hover grid w-full grid-cols-[1.75rem_minmax(0,1fr)_4.5rem] items-center gap-x-4 px-5 py-3 text-left lg:grid-cols-[1.75rem_minmax(0,1fr)_7.5rem_9rem_8rem]">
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
                      <span className="num text-right text-[13px] text-muted max-lg:hidden">{plural(x.people, 'persona', 'persone')}</span>
                      <span className="num text-right text-[13px] text-muted max-lg:hidden">{plural(x.plays, 'passaggio', 'passaggi')}</span>
                    </button>
                  </li>
                ))}
              </ol>
            </Panel>
            {!!heard.length && (
              <ChartPanel title="Chi porta ascolto, nel tempo" note={`Ore ascoltate per playlist, ${r.step === 'day' ? 'giorno per giorno' : 'ora per ora'}`} head={[r.step === 'day' ? 'Giorno' : 'Ora', ...layers.map((l) => l.name)]} rows={r.times.map((x, i) => [t.title(x), ...layers.map((l) => l.values[i])])}>
                <StackChart axis="h" format={(v) => hours(v * HOUR)} layers={layers} labels={r.times.map(t.label)} titles={r.times.map(t.title)} />
              </ChartPanel>
            )}
            {!!heard.length && pay.length > 1 && (
              <ChartPanel
                title="Quanto rende ogni playlist"
                note="Punto pieno a destra di quello vuoto: porta più ascolto dello spazio che occupa. Conta anche l’orario: di notte è normale rendere meno"
                head={['Playlist', 'Tempo in onda %', 'Ascolto %', 'Ascoltatori in media']}
                rows={pay.map((x) => [x.name, (x.air / air) * 100, (x.seconds / seconds) * 100, x.seconds / Math.max(x.air, 1)])}
              >
                <Dumbbell
                  a="Quota del tempo in onda"
                  b="Quota dell’ascolto"
                  rows={pay.map((x) => {
                    const d = avg ? (x.seconds / Math.max(x.air, 1) / avg - 1) * 100 : 0
                    return {
                      key: x.key,
                      name: x.name,
                      a: (x.air / air) * 100,
                      b: (x.seconds / seconds) * 100,
                      note: <span className={cx('font-semibold', Math.abs(d) < 5 ? 'text-muted' : d > 0 ? 'text-ok' : 'text-lamp')}>{Math.abs(d) < 5 ? 'nella media' : `${d > 0 ? '+' : '−'}${dec(Math.abs(d), 0)}% sulla media`}</span>,
                    }
                  })}
                />
              </ChartPanel>
            )}
            {!!r.silent.length && (
              <Notice tone="neutral" action={<Link to={s.link('playlist')} className={btn('soft', true)}>Apri le playlist</Link>}>
                {r.silent.length === 1 ? 'Accesa ma mai andata in onda in questo periodo: ' : 'Accese ma mai andate in onda in questo periodo: '}
                <strong>{r.silent.slice(0, 8).join(', ')}</strong>
                {r.silent.length > 8 && ` e altre ${r.silent.length - 8}`}.
              </Notice>
            )}
          </>
        )
      }}
    </Body>
  )
}

// ---------------------------------------------------------------- pubblico

const stay: Record<number, string> = { 1: 'meno di 1 min', 5: '1–5 min', 15: '5–15 min', 30: '15–30 min', 60: '30–60 min', 180: '1–3 ore', 0: 'più di 3 ore' }

function AudienceView({ p, words }: View) {
  const s = useStation()
  const { search } = useLocation()
  const q = useReport<Audience>('audience', p)
  const people = useReport<Trend>('overview', p)
  const time = (l: Count[], f = unknown) => l.map((c) => ({ name: f(c.name), value: c.seconds, note: `${plural(c.n, 'ascolto', 'ascolti')}, ${plural(c.unique, 'persona', 'persone')}` }))
  const rows = (l: Count[], f = unknown) => l.map((c) => [f(c.name), hours(c.seconds), c.n, c.unique])
  const head = (a: string) => [a, 'Tempo di ascolto', 'Ascolti', 'Persone']
  const device = (x: string) => devices[x] ?? unknown(x)
  return (
    <Body q={q}>
      {(r) => {
        const total = r.stays.reduce((n, x) => n + x.n, 0)
        const unique = people.data?.summary.unique ?? 0
        if (!total) return <Empty title="Nessun ascolto in questo periodo">Qui si vede da dove e con che cosa ti ascoltano, e quanto restano.</Empty>
        const long = r.stays.filter((x) => x.upto === 0 || x.upto >= 60).reduce((n, x) => n + x.n, 0)
        return (
          <>
            <Lead>
              {words.name} metà degli ascolti è durata più di {span(r.typical_seconds)}.{!!r.returning && !!unique && ` Su ${plural(unique, 'persona', 'persone')}, ${int(r.returning)} ${r.returning === 1 ? 'ti aveva già ascoltato' : 'ti avevano già ascoltato'} prima.`}
            </Lead>
            <div className="grid gap-5 lg:grid-cols-[3fr_2fr]">
              <ChartPanel title="Quanto restano" note={`Il ${dec((long / total) * 100, 0)}% resta almeno mezz’ora`} head={['Durata', 'Ascolti']} rows={r.stays.map((x) => [stay[x.upto], x.n])}>
                <Columns height={220} rows={r.stays.map((x) => ({ label: stay[x.upto], value: x.n }))} format={int} note={(v) => `${dec((v / total) * 100)}% degli ascolti`} />
              </ChartPanel>
              <ChartPanel title="Con che cosa ascoltano" note="Quota del tempo di ascolto" head={head('Dispositivo')} rows={rows(r.devices, device)}>
                <SplitBar parts={r.devices.map((c, i) => ({ name: device(c.name), value: c.seconds, color: i < 5 && c.name && c.name !== 'other' ? `var(--c-s${i + 1})` : 'var(--c-other)' }))} />
              </ChartPanel>
            </div>
            <div className="gap-5 lg:columns-2 [&>*]:mb-5 [&>*]:break-inside-avoid">
              <ChartPanel title="Paesi" head={head('Paese')} rows={rows(r.countries, country)} actions={<Link to={`${s.link('ascoltatori')}${search}`} className="text-sm font-semibold text-brand hover:underline">Vedi la mappa</Link>}>
                <BarList rows={time(r.countries, country)} format={hours} />
              </ChartPanel>
              <ChartPanel title="Città" head={head('Città')} rows={rows(r.cities)}>
                <BarList rows={time(r.cities)} format={hours} />
              </ChartPanel>
              <ChartPanel title="Programmi e browser" head={head('Programma')} rows={rows(r.clients)}>
                <BarList rows={time(r.clients)} format={hours} />
              </ChartPanel>
              <ChartPanel title="Sistemi" head={head('Sistema')} rows={rows(r.systems)}>
                <BarList rows={time(r.systems)} format={hours} />
              </ChartPanel>
              <ChartPanel title="Punti di ascolto" head={head('Flusso')} rows={rows(r.mounts)}>
                <BarList rows={time(r.mounts)} format={hours} />
              </ChartPanel>
            </div>
            <p className="text-[13px] text-muted">
              Posizioni approssimative da{' '}
              <a className="underline" href="https://db-ip.com" target="_blank" rel="noreferrer">
                DB-IP
              </a>
              . I programmi automatici (controlli, motori di ricerca) sono esclusi.
            </p>
          </>
        )
      }}
    </Body>
  )
}

// ---------------------------------------------------------------- borderò

function Royalties({ p, onClose }: { p: Period; onClose: () => void }) {
  const s = useStation()
  const [f, setF] = useState<'brani' | 'passaggi' | 'soundexchange'>('brani')
  const url = `/api${s.base}/reports/royalties${qs({ ...p, format: f })}`
  return (
    <Dialog
      open
      onClose={onClose}
      title="Borderò per i diritti"
      footer={
        <a className={btn('primary')} href={url}>
          <Download className="size-4" />
          Scarica
        </a>
      }
    >
      <div className="grid gap-4">
        <p className="text-sm text-muted">
          Periodo dal {new Date(p.from).toLocaleDateString('it-IT')} al {new Date(p.to).toLocaleDateString('it-IT')}. Cambialo nella pagina delle statistiche.
        </p>
        <Choice
          value={f}
          onChange={setF}
          options={[
            { value: 'brani', label: 'Elenco dei brani', help: 'Una riga per brano, con passaggi, durata totale e ascolti.' },
            { value: 'passaggi', label: 'Elenco dei passaggi', help: 'Una riga per ogni messa in onda, con data e ora.' },
            { value: 'soundexchange', label: 'SoundExchange', help: 'Il formato di testo richiesto negli Stati Uniti.' },
          ]}
        />
        <Notice tone="neutral">Compositore, etichetta e ISRC vengono dalle schede dei brani: compilale nella pagina Musica. Controlla con SIAE e SCF quale tracciato chiedono per la tua licenza.</Notice>
      </div>
    </Dialog>
  )
}
