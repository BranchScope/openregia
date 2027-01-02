import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Download, Rss } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { MouseEvent, ReactNode } from 'react'
import { Link, useParams, useSearchParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { clock, date, hourRange, timeRange } from '@/lib/format'
import { useRadio } from '@/lib/radio'
import { useDark } from '@/lib/theme'
import type { Chapter, NowPlaying } from '@/lib/types'
import { AlertButton } from '@/public/alerts'
import { FileButton, History, Podcasts, Requests, nextTime, useWeek } from '@/public/blocks'
import { Chart } from '@/public/chart'
import { Events } from '@/public/events'
import type { Pod, ShowView } from '@/public/blocks'
import { onAir, useExtras, useLive, usePub, useSources } from '@/public/data'
import type { Brand } from '@/public/data'
import { Missing, Station } from '@/public/page'
import { Bar, PlayButton, PlayerState, SendTo, Volume } from '@/public/player'
import { colors, dress, useFont } from '@/public/themes'
import { Art, cx } from '@/ui'
import { Preferences } from '@/ui/preferences'

export { bring } from '@/public/page'

// ---------------------------------------------------------------- station page

/** The page of the station in the address, or of the main station when it is the home page. */
export function PublicStation({ short }: { short?: string }) {
  const p = useParams().station
  return <Station short={short ?? p!} home={!!short} />
}

// ---------------------------------------------------------------- podcasts

interface Ep {
  id: number
  title: string
  description: string
  date: string
  length: number
  season: number
  number: number
  audio: string
  art: string
  chapters: Chapter[]
  people: { id: number; name: string }[] | null // the guests who have a page here
}
const track = (pod: Pod, e: Ep) => ({ url: here(e.audio), title: e.title, artist: pod.title, art: e.art, chapters: e.chapters })
/** The chapters of an episode: each one plays from there. */
function Chapters({ pod, e }: { pod: Pod; e: Ep }) {
  const [r, p] = useRadio()
  const now = r.file?.url === here(e.audio) ? e.chapters.findLast((c) => c.at <= r.time + 0.5) : null
  return (
    <ol aria-label={t('chapters')} className="mt-3 grid justify-items-start">
      {e.chapters.map((c) => (
        <li key={c.at}>
          <button aria-current={c === now || undefined} className={cx('grid min-h-9 grid-cols-[3.5rem_minmax(0,1fr)] items-baseline gap-2 py-1.5 text-left text-sm hover:underline hover:underline-offset-4', c === now && 'font-bold')} onClick={() => p.playFile(track(pod, e), c.at)}>
            <span className="num text-muted">{clock(c.at)}</span>
            <span className="wrap-anywhere">{c.title}</span>
          </button>
        </li>
      ))}
    </ol>
  )
}
function Episodes({ pod, list }: { pod: Pod; list: Ep[] }) {
  const [r, p] = useRadio()
  const { station } = useParams()
  return (
    <ol className="grid">
      {list.map((e) => (
        <li key={e.id} className="flex items-start gap-4 border-t border-line py-5">
          <FileButton playing={r.file?.url === here(e.audio) && r.state === 'on'} label={e.title} onClick={() => p.playFile(track(pod, e))} />
          <div className="min-w-0 flex-1">
            <h2 className="text-lg leading-snug font-bold">{e.title}</h2>
            <p className="text-sm text-muted">
              {date(e.date, { day: 'numeric', month: 'long', year: 'numeric' })}, {clock(e.length)}
              {e.season > 0 && e.number > 0 && `, ${t('season_s_episode_n', { s: e.season, n: e.number })}`}
            </p>
            {!!e.people?.length && (
              <p className="flex flex-wrap items-center gap-x-3 text-sm">
                {t('with_guests_of_the_memory')}
                {e.people.map((x) => (
                  <Link key={x.id} to={`/${station}/person/${x.id}`} className="inline-flex min-h-9 items-center font-semibold underline underline-offset-4">
                    {x.name}
                  </Link>
                ))}
              </p>
            )}
            {e.description && <p className="mt-2 max-w-[68ch] text-sm leading-relaxed whitespace-pre-line">{e.description}</p>}
            {e.chapters.length > 0 && <Chapters pod={pod} e={e} />}
          </div>
          {pod.download && (
            <a className="grid size-10 place-items-center rounded-full hover:bg-sunken" href={`${e.audio}?download=1`} aria-label={t('download_title', { title: e.title })}>
              <Download className="size-5" />
            </a>
          )}
        </li>
      ))}
      {!list.length && <li className="text-muted">{t('the_first_episode_is_coming_soon')}</li>}
    </ol>
  )
}
export function PublicPodcast() {
  const { station, id } = useParams()
  const [r] = useRadio()
  const pub = usePub(station!)
  const q = useQuery({ queryKey: ['pub', station, 'podcast', id], queryFn: () => api.get<{ podcast: Pod; episodes: Ep[] }>(`/public/${station}/podcasts/${id}`) })
  const b = pub.data?.branding
  const pod = q.data?.podcast
  useEffect(() => void (pod && (document.title = pod.title)), [pod?.title]) // eslint-disable-line
  const theme = dress(pub.data?.theme, b?.accent ?? '', useDark())
  useFont(theme.font)
  if (q.error && !q.data) return <Missing why={q.error} />
  if (!q.data || !pod) return <div className="min-h-dvh" aria-busy />
  return (
    <div style={theme.style} className={cx('themed min-h-dvh pb-28', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-4xl gap-6 px-5 py-8 sm:px-8">
          <Link to={`/${station}`} className="flex min-h-9 items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {pub.data?.nowplaying.station.name ?? t('back_to_the_station')}
          </Link>
          <div className="flex flex-wrap items-end gap-6">
            <Art src={pod.art} className="size-44 rounded-panel shadow-xl" />
            <div className="min-w-0 flex-1 basis-64">
              <h1 className="wide text-[clamp(1.7rem,4vw,2.8rem)] leading-tight font-extrabold">{pod.title}</h1>
              <p className="font-medium">{pod.author}</p>
            </div>
          </div>
          <a className="flex min-h-9 items-center gap-2 justify-self-start text-sm font-semibold underline underline-offset-4" href={pod.feed}>
            <Rss className="size-4" />
            {t('rss_feed_for_your_podcast_app')}
          </a>
        </div>
      </header>
      <main className="mx-auto grid max-w-4xl gap-8 px-5 py-8 sm:px-8">
        <p className="max-w-[68ch] leading-relaxed whitespace-pre-line">{pod.description}</p>
        <Episodes pod={pod} list={q.data.episodes} />
        <Preferences className="border-t border-line pt-3 text-muted" />
      </main>
      {r.file && <Bar />}
    </div>
  )
}

// ---------------------------------------------------------------- shows

/** The page of a show: who hosts it, when it airs, the alert for the next time and what can be heard again. */
export function PublicShow() {
  const { station, id } = useParams()
  const [r] = useRadio()
  const pub = usePub(station!)
  const q = useQuery({ queryKey: ['pub', station, 'show', id], refetchInterval: 60_000, queryFn: () => api.get<ShowView>(`/public/${station}/shows/${id}`) })
  const x = q.data
  const pod = useQuery({ queryKey: ['pub', station, 'podcast', String(x?.podcast)], enabled: !!x?.podcast, queryFn: () => api.get<{ podcast: Pod; episodes: Ep[] }>(`/public/${station}/podcasts/${x!.podcast}`) }).data
  const b = pub.data?.branding
  useEffect(() => void (x && (document.title = x.name)), [x?.name]) // eslint-disable-line
  const theme = dress(pub.data?.theme, b?.accent ?? '', useDark())
  useFont(theme.font)
  if (q.error && !x) return <Missing why={q.error} />
  if (!x || !pub.data) return <div className="min-h-dvh" aria-busy />
  const st = pub.data.nowplaying.station
  return (
    <div style={theme.style} className={cx('themed min-h-dvh pb-28', theme.dark ? 'shade-dark' : 'shade-light')}>
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-4xl gap-6 px-5 py-8 sm:px-8">
          <Link to={`/${station}`} className="flex min-h-9 items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
            <ChevronLeft className="size-4" />
            {st.name}
          </Link>
          <div className="flex flex-wrap items-end gap-6">
            <Art src={x.art} className="size-44 rounded-panel shadow-xl" />
            <div className="grid min-w-0 flex-1 basis-64 gap-2">
              <h1 className="wide text-[clamp(1.7rem,4vw,2.8rem)] leading-tight font-extrabold break-words">{x.name}</h1>
              {!!x.hosts.length && <p className="font-medium">{t('with_names', { names: x.hosts.join(', ') })}</p>}
              {!!x.season && <p className="text-sm font-medium">{t('season_season', { season: x.season })}</p>}
              {x.on_air ? (
                <Link to={`/${station}`} className="justify-self-start text-lg font-bold underline underline-offset-4">
                  {t('on_air_now_listen')}
                </Link>
              ) : (
                <p className="text-lg font-bold first-letter:uppercase">{nextTime(x, st.timezone)}</p>
              )}
            </div>
          </div>
          {x.alerts && <AlertButton short={station!} show={x.id} />}
        </div>
      </header>
      <main className="mx-auto grid max-w-4xl gap-8 px-5 py-8 sm:px-8">
        {x.text && <p className="max-w-[68ch] text-lg leading-relaxed whitespace-pre-line">{x.text}</p>}
        {x.times.length > 1 && (
          <section className="grid gap-3">
            <h2 className="wide text-2xl font-extrabold">{t('this_week')}</h2>
            <ul className="grid gap-1.5">
              {x.times.map((y) => (
                <li key={y.start} className="flex flex-wrap gap-x-4">
                  <span className="min-w-36 font-semibold first-letter:uppercase">{date(y.start, { weekday: 'long', day: 'numeric', month: 'short', timeZone: st.timezone })}</span>
                  <span className="num">{hourRange(y.start, y.end, st.timezone)}</span>
                </li>
              ))}
            </ul>
          </section>
        )}
        {!!pod?.episodes.length && (
          <section className="grid gap-3">
            <h2 className="wide text-2xl font-extrabold">{t('listen_again')}</h2>
            <Episodes pod={pod.podcast} list={pod.episodes} />
          </section>
        )}
        <Preferences className="border-t border-line pt-3 text-muted" />
      </main>
      {r.file && <Bar />}
    </div>
  )
}

// ---------------------------------------------------------------- embeddable players

export function EmbedPage() {
  const short = useParams().station!
  const [sp] = useSearchParams()
  const kind = sp.get('type') ?? 'player'
  const q = usePub(short)
  // These do not change with what is on air: many on the same page would take all the connections a browser allows without HTTPS.
  const still = ['schedule', 'podcasts', 'chart', 'events'].includes(kind)
  const live = useLive(still ? '' : short, q.data?.nowplaying)
  const [, p] = useRadio()
  const np = live?.np
  const b = q.data?.branding
  const [, src] = useSources(np)
  const started = useRef(false)
  const dark = useDark()
  useExtras(b, false)
  useEffect(() => {
    if (!src) return
    p.source(src)
    if (sp.get('autoplay') === '1' && !started.current && np?.online) {
      started.current = true
      p.play(src)
    }
  }, [src?.id, src?.url, np?.online]) // eslint-disable-line
  if (q.error && !q.data) return <p className="p-4 text-sm">{t('this_station_is_not_available')}</p>
  if (!np || !b) return null
  const now = np.now
  const text = (
    <div className="min-w-0 flex-1">
      <h1 className="truncate text-sm font-semibold">
        <a href={`/${short}`} target="_blank" rel="noreferrer" className="hover:underline">
          {np.station.name}
          <span className="font-normal">, {onAir(np).toLowerCase()}</span>
        </a>
      </h1>
      <p className="truncate text-lg leading-tight font-bold">{now?.title || b.offline_message || '–'}</p>
      <p className="truncate text-sm">{now?.artist}</p>
    </div>
  )
  const tz = np.station.timezone
  const none = <p className="text-muted">{t('nothing_here_for_now')}</p>
  return (
    <main style={colors(b.accent, dark)} className="min-h-dvh bg-surface">
      {(still || kind === 'requests' || kind === 'history') && <h1 className="sr-only">{np.station.name}</h1>}
      {kind === 'bar' ? (
        <div className="flex min-h-dvh items-center gap-3 bg-brand px-3 text-on-brand">
          <PlayButton src={np.online ? src : undefined} className="bg-(--c-on-brand) text-brand" />
          <div className="min-w-0 flex-1">
            <p className="truncate font-bold">{now?.text || np.station.name}</p>
            <h1 className="truncate text-sm">{np.station.name}</h1>
          </div>
          <SendTo small />
          <Volume className="max-sm:hidden" />
        </div>
      ) : kind === 'podcasts' ? (
        <EmbedPodcasts short={short} none={none} />
      ) : kind === 'chart' || kind === 'events' ? (
        <Tall className="@container p-4">{kind === 'chart' ? <Chart short={short} tz={tz} empty={none} /> : <Events short={short} tz={tz} empty={none} />}</Tall>
      ) : kind === 'requests' ? (
        <div className="p-4">{q.data?.requests ? <Requests short={short} /> : <p>{t('requests_are_closed_sentence')}</p>}</div>
      ) : kind === 'history' ? (
        <Tall className="p-4">
          <History np={np} />
        </Tall>
      ) : kind === 'schedule' ? (
        <Tall>
          <WeekList short={short} tz={tz} />
        </Tall>
      ) : (
        <div className="flex min-h-dvh items-center gap-4 bg-brand p-4 text-on-brand">
          <Art src={now?.art ?? `/api/public/${short}/art/default`} className="size-32 rounded-ctl max-[22rem]:hidden" />
          <div className="grid min-w-0 flex-1 gap-3">
            {text}
            <div className="flex items-center gap-4">
              <PlayButton src={np.online ? src : undefined} className="bg-(--c-on-brand) text-brand" />
              <Volume />
              <SendTo small />
              <PlayerState />
            </div>
          </div>
        </div>
      )}
    </main>
  )
}

/** What is in here tells the page around it how tall it is, if that page wants to know: the plugin for WordPress does. Its links open on their own, out of the frame. */
function Tall({ className, onPodcast, children }: { className?: string; onPodcast?: (id: string) => void; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (parent === window) return
    const tell = () => parent.postMessage({ openregia: 'height', height: Math.ceil(box.current!.getBoundingClientRect().height) }, '*')
    const asked = (e: MessageEvent) => e.source === parent && e.data?.openregia === 'how tall' && tell()
    const o = new ResizeObserver(tell)
    o.observe(box.current!)
    addEventListener('message', asked)
    return () => {
      o.disconnect()
      removeEventListener('message', asked)
    }
  }, [])
  const out = (e: MouseEvent) => {
    const a = (e.target as Element).closest<HTMLAnchorElement>('a[href]')
    if (!a || a.hasAttribute('download') || a.search.includes('download=')) return
    e.preventDefault()
    e.stopPropagation()
    const id = onPodcast && /\/podcast\/(\d+)$/.exec(a.pathname)?.[1]
    if (id) onPodcast(id)
    else window.open(a.href, '_blank', 'noopener')
  }
  return (
    <div ref={box} className={className} onClickCapture={out}>
      {children}
    </div>
  )
}
/** The podcasts of the station: one opens in the same place, so that its episodes play without leaving the site. */
function EmbedPodcasts({ short, none }: { short: string; none: ReactNode }) {
  const [sp] = useSearchParams()
  const [r] = useRadio()
  const list = useQuery({ queryKey: ['pub', short, 'podcasts'], queryFn: () => api.get<Pod[]>(`/public/${short}/podcasts`) }).data
  const [pick, setPick] = useState(sp.get('podcast') ?? '')
  const only = list?.length === 1 ? String(list[0].id) : ''
  const id = pick || only
  const q = useQuery({ queryKey: ['pub', short, 'podcast', id], enabled: !!id, queryFn: () => api.get<{ podcast: Pod; episodes: Ep[] }>(`/public/${short}/podcasts/${id}`) })
  return (
    <Tall className={cx('@container grid grid-cols-1 gap-4 p-4', r.file && 'pb-24')} onPodcast={setPick}>
      {!id || q.error ? (
        list && <Podcasts short={short} empty={none} />
      ) : (
        q.data && (
          <>
            {!only && !sp.get('podcast') && (
              <button className="flex min-h-9 items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4" onClick={() => setPick('')}>
                <ChevronLeft className="size-4" />
                {t('podcasts')}
              </button>
            )}
            <div className="flex items-center gap-4">
              <Art src={q.data.podcast.art} className="size-20 rounded-panel" />
              <h2 className="wide min-w-0 text-2xl leading-tight font-extrabold break-words">{q.data.podcast.title}</h2>
            </div>
            <Episodes pod={q.data.podcast} list={q.data.episodes} />
          </>
        )
      )}
      {r.file && <Bar />}
    </Tall>
  )
}
function WeekList({ short, tz }: { short: string; tz: string }) {
  const week = useWeek(short, tz)
  return (
    <div className="grid gap-5 p-4">
      {week.map(([d, l]) => (
        <section key={d} className="grid gap-1.5">
          <h2 className="font-bold first-letter:uppercase">{date(d + 'T12:00', { weekday: 'long', day: 'numeric', month: 'long' })}</h2>
          <ul>
            {l.map((s, i) => (
              <li key={i} className="flex gap-4 border-t border-line py-2 text-sm">
                <span className="num w-36 shrink-0 whitespace-nowrap text-muted">
                  {timeRange(s.a, s.b)}
                </span>
                <span className="font-semibold">{s.it.title}</span>
              </li>
            ))}
          </ul>
        </section>
      ))}
      {!week.length && <p className="text-muted">{t('no_shows_scheduled')}</p>}
    </div>
  )
}

// ---------------------------------------------------------------- station list

export function PublicHome() {
  const dark = useDark()
  const q = useQuery({ queryKey: ['pub-stations'], refetchInterval: 15_000, queryFn: () => api.get<{ nowplaying: NowPlaying; branding: Brand }[]>('/public/stations') })
  useEffect(() => void (document.title = t('radio')), [])
  if (!q.data) return <div className="min-h-dvh" aria-busy />
  return (
    <main className="mx-auto grid min-h-dvh max-w-5xl content-start gap-8 px-5 py-10 sm:px-8">
      <h1 className="wide text-3xl font-extrabold">{q.data.length === 1 ? t('our_station') : t('our_stations')}</h1>
      <ul className="grid gap-3">
        {q.data.map(({ nowplaying: np, branding: b }) => (
          <li key={np.station.id} style={colors(b.accent, dark)}>
            <Link to={`/${np.station.short_name}`} className="flex items-center gap-5 rounded-panel bg-brand p-4 text-on-brand transition hover:brightness-95">
              <Art src={np.now?.art ?? `/api/public/${np.station.short_name}/art/default`} className="size-24 rounded-ctl" />
              <span className="min-w-0 flex-1">
                <span className="wide block truncate text-xl font-extrabold">{np.station.name}</span>
                <span className="block truncate text-sm font-semibold">{onAir(np)}</span>
                <span className="block truncate">{np.now?.text || b.tagline}</span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
      {!q.data.length && <p className="text-muted">{t('no_station_is_open')}</p>}
      <footer className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 border-t border-line pt-4">
        <Link to="/login" className="text-sm font-semibold underline underline-offset-4">
          {t('station_login')}
        </Link>
        <Preferences className="text-muted" />
      </footer>
    </main>
  )
}
