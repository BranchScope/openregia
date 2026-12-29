import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, Download, Moon, Pause, Play, Rss, Square, ThumbsDown, ThumbsUp, Volume2, X, MonitorPlay } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { Link, useParams, useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, here, qs } from '@/lib/api'
import { clock, date, hour, hourTick, timeRange } from '@/lib/format'
import { listen } from '@/lib/events'
import { remember, useRadio } from '@/lib/radio'
import type { Source } from '@/lib/radio'
import { useNow } from '@/lib/station'
import type { CalItem, NowPlaying, Song } from '@/lib/types'
import { Art, Field, Input, cx } from '@/ui'
import { Console } from '@/ui/console'
import { Preferences } from '@/ui/preferences'

const say = (e: any): string => (e.status === 429 ? t('too_many_attempts_try_again') : e.message)

// ---------------------------------------------------------------- data

interface Brand {
  accent: string
  logo: string
  background: string
  tagline: string
  contacts: string
  privacy: string
  instagram: string
  facebook: string
  whatsapp: string
  offline_message: string
  css: string
  js: string
}
interface Pub {
  nowplaying: NowPlaying
  branding: Brand
  standby: string
  votes: boolean
  messages: boolean
  requests: boolean
  on_demand: boolean
  on_demand_download: boolean
  podcasts: number
  djs: boolean
  recommends: boolean
}
interface Row {
  id: string
  title: string
  artist: string
  album: string
  length: number
  art: string
}

function usePub(short: string) {
  const [, radio] = useRadio()
  const q = useQuery({ queryKey: ['pub', short], queryFn: () => api.get<Pub>(`/public/${short}`), staleTime: 60_000 })
  useEffect(() => {
    if (q.data) radio.standby = q.data.standby
  }, [q.data]) // eslint-disable-line
  return q
}

/** What is on air, in real time. `skew` corrects listeners' wrong clocks. */
function useLive(short: string, first?: NowPlaying) {
  const [v, setV] = useState<{ np: NowPlaying; skew: number } | null>(null)
  useEffect(() => listen(`/public/${short}/events`, { nowplaying: (np: NowPlaying) => setV({ np, skew: Date.parse(np.time) - Date.now() }) }), [short])
  return v ?? (first ? { np: first, skew: Date.parse(first.time) - Date.now() } : null)
}

const rgb = (hex: string) => {
  const n = parseInt(hex.slice(1), 16)
  return [n >> 16, (n >> 8) & 255, n & 255]
}
const luminance = (hex: string) => {
  const [r, g, b] = rgb(hex).map((c) => ((c /= 255) <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}
const contrast = (a: string, b: string) => {
  const [x, y] = [luminance(a), luminance(b)]
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}
/** Moves a color toward black or white until it can be read on the given background. */
function readable(hex: string, toward: string, background: string) {
  const [from, to] = [rgb(hex), rgb(toward)]
  for (let i = 0; i <= 10; i++) {
    const c = '#' + from.map((v, j) => Math.round(v + ((to[j] - v) * i) / 10).toString(16).padStart(2, '0')).join('')
    if (contrast(c, background) >= 4.5) return c
  }
  return toward
}
/** The station picks one color: everything else follows from it, in both themes. */
const colors = (b?: Brand) => {
  const a = /^#[0-9a-f]{6}$/i.test(b?.accent ?? '') ? b!.accent : '#e4572e'
  return {
    '--c-brand': a,
    '--c-on-brand': contrast(a, '#ffffff') >= contrast(a, '#10181a') ? '#ffffff' : '#10181a',
    '--c-brand-soft': `color-mix(in srgb, ${a} 16%, var(--c-surface))`,
    '--c-brand-ink': `light-dark(${readable(a, '#000000', '#e1e8e7')}, ${readable(a, '#ffffff', '#1b3d42')})`,
  } as CSSProperties
}

/** CSS and code added by the station. */
function useExtras(b?: Brand, js = true) {
  useEffect(() => {
    if (!b) return
    const els: HTMLElement[] = []
    if (b.css) {
      const e = document.createElement('style')
      e.textContent = b.css
      els.push(e)
    }
    if (b.js && js) {
      const e = document.createElement('script')
      e.textContent = b.js
      els.push(e)
    }
    els.forEach((e) => document.head.append(e))
    return () => els.forEach((e) => e.remove())
  }, [b?.css, b?.js]) // eslint-disable-line
}

function useSources(np?: NowPlaying): [Source[], Source | undefined, (id: string) => void] {
  const [id, setId] = useState(() => remember.read('openregia-quality', ''))
  const list = useMemo(() => {
    const l: Source[] = (np?.mounts ?? []).map((m) => ({ id: `${m.kind}-${m.id}`, url: m.kind === 'relay' ? m.url : here(m.url) }))
    if (np?.hls_url) l.push({ id: 'hls', url: here(np.hls_url), hls: true })
    return l
  }, [JSON.stringify(np?.mounts.map((m) => m.url)), np?.hls_url]) // eslint-disable-line
  return [
    list,
    list.find((x) => x.id === id) ?? list[0],
    (v) => {
      remember.write('openregia-quality', v)
      setId(v)
    },
  ]
}

// ---------------------------------------------------------------- player parts

/** The live video of the station, in place of the cover. */
function Screen({ url, onClose }: { url: string; onClose: () => void }) {
  const el = useRef<HTMLVideoElement>(null)
  useEffect(() => {
    const v = el.current
    if (!v) return
    let gone = false
    let stop = () => {}
    const start = () => void v.play().catch(() => {}) // some browsers want one more tap: the controls are there
    if (v.canPlayType('application/vnd.apple.mpegurl')) {
      let timer = 0
      const open = () => {
        v.src = url
        start()
      }
      const again = () => (timer = window.setTimeout(open, 4000)) // the station restarted
      v.addEventListener('error', again)
      stop = () => {
        clearTimeout(timer)
        v.removeEventListener('error', again)
      }
      open()
    } else {
      void import('hls.js/light').then(({ default: Hls }) => {
        if (gone) return
        let h: InstanceType<typeof Hls>
        let timer = 0
        const open = () => {
          h = new Hls({ liveSyncDurationCount: 3 })
          h.on(Hls.Events.ERROR, (_: unknown, d: any) => {
            if (!d.fatal) return
            h.destroy()
            timer = window.setTimeout(open, 4000) // the station restarted
          })
          h.loadSource(url)
          h.attachMedia(v)
          start()
        }
        stop = () => {
          clearTimeout(timer)
          h?.destroy()
        }
        open()
      })
    }
    return () => {
      gone = true
      stop()
      v.removeAttribute('src')
      v.load()
    }
  }, [url])
  return (
    <div className="grid gap-3">
      <video ref={el} controls playsInline className="aspect-video w-full rounded-panel bg-black shadow-2xl" />
      <button className="justify-self-start text-sm font-semibold underline underline-offset-4" onClick={onClose}>
        {t('back_to_audio_only')}
      </button>
    </div>
  )
}

function PlayButton({ src, big, className }: { src?: Source; big?: boolean; className?: string }) {
  const [r, p] = useRadio()
  const on = !r.file && r.state !== 'off'
  return (
    <button
      className={cx('grid shrink-0 place-items-center rounded-full transition hover:scale-105 disabled:opacity-40 motion-reduce:transition-none', big ? 'size-20' : 'size-12', className)}
      disabled={!src}
      aria-label={on ? t('stop') : t('listen_live')}
      onClick={() => (on ? p.stop() : src && p.play(src))}
    >
      {on ? <Square className={cx('fill-current', big ? 'size-7' : 'size-4')} /> : <Play className={cx('translate-x-[6%] fill-current', big ? 'size-9' : 'size-5')} />}
    </button>
  )
}
function PlayerState() {
  const [r] = useRadio()
  const s = r.blocked ? t('your_browser_is_waiting') : r.file ? '' : r.state === 'wait' ? t('connecting') : r.state === 'retry' ? t('connection_lost_reconnecting') : ''
  return (
    <span role="status" className="text-sm font-medium empty:hidden">
      {s}
    </span>
  )
}
function Volume({ className }: { className?: string }) {
  const [r, p] = useRadio()
  return (
    <label className={cx('flex items-center gap-2', className)}>
      <Volume2 className="size-5 shrink-0" aria-hidden />
      <input type="range" min={0} max={1} step={0.01} value={r.volume} aria-label={t('volume')} title={t('volume')} onChange={(e) => p.volume(Number(e.target.value))} className="w-28 accent-current" />
    </label>
  )
}
function Progress({ song, skew }: { song: Song; skew: number }) {
  const now = useNow()
  if (!song.started_at || !song.duration) return null
  const elapsed = Math.max(0, Math.min(song.duration, (now + skew - Date.parse(song.started_at)) / 1000))
  return (
    <div className="num flex items-center gap-3 text-sm font-medium">
      {clock(elapsed)}
      <div className="h-1 flex-1 overflow-hidden rounded-full bg-current/25">
        <div className="h-full rounded-full bg-current" style={{ width: `${(elapsed / song.duration) * 100}%` }} />
      </div>
      {clock(song.duration)}
    </div>
  )
}
function Vote({ short, song }: { short: string; song: Song }) {
  const key = `openregia-vote-${short}`
  const read = () => {
    const [id, v] = remember.read(key, '').split('|')
    return id === song.song_id ? Number(v) : 0
  }
  const [mine, setMine] = useState(read)
  const [msg, setMsg] = useState('')
  useEffect(() => (setMine(read()), setMsg('')), [song.song_id]) // eslint-disable-line
  const vote = async (v: number) => {
    const n = mine === v ? 0 : v
    try {
      await api.post(`/public/${short}/vote`, { song_id: song.song_id, value: n })
      setMine(n)
      remember.write(key, `${song.song_id}|${n}`)
      setMsg('')
    } catch (e) {
      setMsg(say(e))
    }
  }
  const cls = (on: boolean) => cx('grid size-11 place-items-center rounded-full border-2 border-current transition', on && 'bg-(--c-on-brand) text-brand')
  return (
    <div className="flex items-center gap-2">
      <button aria-pressed={mine === 1} aria-label={t('i_like_it')} className={cls(mine === 1)} onClick={() => vote(1)}>
        <ThumbsUp className="size-5" />
      </button>
      <button aria-pressed={mine === -1} aria-label={t('i_dont_like_it')} className={cls(mine === -1)} onClick={() => vote(-1)}>
        <ThumbsDown className="size-5" />
      </button>
      <span role="status" className="text-sm">
        {msg}
      </span>
    </div>
  )
}
const onAir = (np: NowPlaying) => (np.live.active ? t('live_with_name', { name: np.live.streamer }) : np.online ? t('on_air_now') : t('off_air'))

// ---------------------------------------------------------------- station page

/** The page of the station in the address, or of the main station when it is the home page. */
export function PublicStation({ short }: { short?: string }) {
  const p = useParams().station
  return <Station short={short ?? p!} home={!!short} />
}

function Missing() {
  return (
    <main className="grid min-h-dvh place-content-center gap-3 p-6 text-center">
      <h1 className="wide text-2xl font-extrabold">{t('this_station_doesnt_exist')}</h1>
      <p className="text-muted">{t('the_address_is_wrong')}</p>
      <Link to="/" className="font-semibold underline">
        {t('go_to_the_home_page')}
      </Link>
    </main>
  )
}

function Station({ short, home }: { short: string; home: boolean }) {
  const q = usePub(short)
  const live = useLive(short, q.data?.nowplaying)
  const [r, p] = useRadio()
  const b = q.data?.branding
  const rec = useQuery({ queryKey: ['pub-others', short], enabled: !!q.data?.recommends, refetchInterval: 30_000, queryFn: () => api.get<OthersData>(`/public/${short}/recommended`) }).data
  const np = live?.np
  const [list, src, setSrc] = useSources(np)
  const hero = useRef<HTMLElement>(null)
  const [away, setAway] = useState(false)
  const [watch, setWatch] = useState(false)
  useExtras(b)
  useEffect(() => src && p.source(src), [src?.id, src?.url]) // eslint-disable-line
  const name = np?.station.name ?? ''
  const on = !r.file && r.state !== 'off'
  useEffect(() => {
    document.title = on && np?.now ? `${np.now.text} – ${name}` : name || t('radio')
    if (on && np?.now) p.info({ title: np.now.title || name, artist: np.now.artist || name, art: np.now.art })
  }, [on, np?.now?.text, name]) // eslint-disable-line
  useEffect(() => {
    if (!hero.current) return
    const o = new IntersectionObserver(([e]) => setAway(!e.isIntersecting), { threshold: 0.15 })
    o.observe(hero.current)
    return () => o.disconnect()
  }, [!!np]) // eslint-disable-line
  if (q.error) return <Missing />
  if (!q.data || !np || !b) return <div className="min-h-dvh" aria-busy />
  const now = np.now
  return (
    <div style={colors(b)} className="min-h-dvh pb-28">
      <header ref={hero} className="relative isolate bg-brand text-on-brand">
        {b.background && (
          <div className="absolute inset-0 -z-10 bg-cover bg-center" style={{ backgroundImage: `url(${b.background})` }}>
            <div className="size-full bg-brand/85" />
          </div>
        )}
        <div className="mx-auto grid max-w-6xl gap-8 px-5 pt-5 pb-10 sm:px-8 sm:pb-14">
          <div className="flex items-center gap-4">
            {b.logo && <img src={b.logo} alt="" className="h-12 max-w-32 object-contain" />}
            <div className="min-w-0 flex-1">
              <h1 className="wide text-xl leading-tight font-extrabold">{name}</h1>
              {b.tagline && <p className="text-sm">{b.tagline}</p>}
            </div>
            {rec?.main && (
              <Link to={`/${rec.main.short_name}`} className="shrink-0 text-sm font-semibold underline underline-offset-4">
                {rec.main.name}
              </Link>
            )}
          </div>
          {watch && np.video_url && <Screen url={here(np.video_url)} onClose={() => setWatch(false)} />}
          <div className={cx('grid items-end gap-x-10 gap-y-6 md:grid-cols-[minmax(0,20rem)_1fr]', watch && np.video_url && 'hidden')}>
            <Art src={now?.art ?? `/api/public/${short}/art/default`} className="aspect-square w-52 rounded-panel shadow-2xl ring-1 ring-on-brand/25 md:w-full" />
            <div className="grid min-w-0 gap-5">
              <div className="grid gap-2" aria-live="polite">
                <p className="flex items-center gap-2 font-semibold">
                  {np.online && <span className="size-2.5 animate-pulse rounded-full bg-current motion-reduce:animate-none" aria-hidden />}
                  {onAir(np)}
                </p>
                <p className="wide text-[clamp(1.9rem,5.2vw,3.6rem)] leading-[1.02] font-extrabold text-balance break-words">{now?.title || (np.online ? name : b.offline_message || t('well_be_back_soon'))}</p>
                {now?.artist && <p className="text-xl font-medium sm:text-2xl">{now.artist}</p>}
              </div>
              {now && live && <Progress song={now} skew={live.skew} />}
              <div className="flex flex-wrap items-center gap-x-6 gap-y-4">
                <PlayButton big src={np.online ? src : undefined} className="bg-(--c-on-brand) text-brand shadow-lg" />
                {q.data.votes && now?.song_id && <Vote short={short} song={now} />}
                <Volume className="max-sm:hidden" />
                {np.video_url && (
                  <button
                    className="inline-flex min-h-11 items-center gap-2 rounded-full border-2 border-current px-4 font-semibold transition hover:bg-on-brand/10"
                    onClick={() => {
                      p.stop()
                      setWatch(true)
                    }}
                  >
                    <MonitorPlay className="size-5" /> {t('watch')}
                  </button>
                )}
                <PlayerState />
              </div>
              <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm">
                {list.length > 1 && (
                  <label className="flex items-center gap-2">
                    {t('quality')}
                    <select className="min-h-9 rounded-ctl border border-current bg-brand px-2 font-semibold" value={src?.id} onChange={(e) => setSrc(e.target.value)}>
                      {np.mounts.map((m) => (
                        <option key={m.kind + m.id} value={`${m.kind}-${m.id}`}>
                          {/kbps|flac/i.test(m.name) ? m.name : `${m.name}, ${m.format === 'flac' ? 'FLAC' : `${m.bitrate} kbps`}`}
                        </option>
                      ))}
                      {np.hls_url && <option value="hls">{t('automatic_for_unstable_networks')}</option>}
                    </select>
                  </label>
                )}
                <Sleep />
                {np.next && (
                  <span className="min-w-0 truncate">
                    {t('next_coming_up')}: <strong className="font-semibold">{np.next.text}</strong>
                  </span>
                )}
              </div>
            </div>
          </div>
        </div>
      </header>
      <main className="mx-auto grid max-w-6xl grid-cols-1 gap-12 px-5 py-10 sm:px-8">
        {rec?.place === 'top' && <Others r={rec} />}
        <Dial short={short} tz={np.station.timezone} />
        {np.station.description && <p className="max-w-[65ch] text-lg leading-relaxed whitespace-pre-line">{np.station.description}</p>}
        <div className="grid grid-cols-1 items-start gap-x-14 gap-y-12 lg:grid-cols-2">
          {!!np.history.length && (
            <Block title={t('recently_played')}>
              <History np={np} again={q.data.on_demand} download={q.data.on_demand_download} />
            </Block>
          )}
          {q.data.requests && (
            <Block title={t('request_a_song')}>
              <Requests short={short} />
            </Block>
          )}
          {q.data.messages && (
            <Block title={t('message_the_studio')}>
              <Message short={short} />
            </Block>
          )}
        </div>
        {q.data.podcasts > 0 && <Podcasts short={short} />}
        {q.data.on_demand && <OnDemand short={short} download={q.data.on_demand_download} />}
        {rec?.place === 'bottom' && <Others r={rec} />}
      </main>
      <Foot b={b} np={np} short={short} djs={q.data.djs} home={home} />
      {(r.file || (away && np.online)) && <Bar np={np} src={src} />}
    </div>
  )
}

interface OthersData {
  title: string
  place: 'top' | 'bottom'
  style: 'cards' | 'list' | 'banner'
  show_song: boolean
  stations: { nowplaying: NowPlaying; branding: Brand; text: string }[]
  main: { name: string; short_name: string } | null
}

/** The other stations this one recommends. */
function Others({ r }: { r: OthersData }) {
  const now = useNow(8000)
  if (!r.stations.length) return null
  const list = r.style === 'banner' ? [r.stations[Math.floor(now / 8000) % r.stations.length]] : r.stations
  return (
    <Block title={r.title || t('you_might_also_like')}>
      <ul className={cx('grid gap-3', r.style === 'cards' && 'sm:grid-cols-2 lg:grid-cols-3')}>
        {list.map(({ nowplaying: np, branding: b, text }) => {
          const song = r.show_song && np.online && np.now?.text
          const plain = r.style === 'list'
          return (
            <li key={np.station.id} style={colors(b)} className="min-w-0">
              <Link to={`/${np.station.short_name}`} className={cx('flex h-full items-center gap-4 rounded-panel', plain ? 'bg-surface p-2.5 pr-4 hover:bg-line/40' : 'bg-brand p-4 text-on-brand transition hover:brightness-95', r.style === 'banner' && 'sm:gap-7 sm:p-6')}>
                <Art src={(r.show_song && np.now?.art) || b.logo || `/api/public/${np.station.short_name}/art/default`} className={cx('shrink-0 rounded-ctl', plain ? 'size-12' : r.style === 'banner' ? 'size-24 sm:size-32' : 'size-20')} />
                <span className="grid min-w-0 flex-1 gap-0.5">
                  <span className={cx('truncate font-extrabold', !plain && 'wide', r.style === 'banner' ? 'text-xl sm:text-3xl' : plain ? '' : 'text-lg')}>{np.station.name}</span>
                  {(text || b.tagline) && <span className={cx('text-sm', plain ? 'truncate text-muted' : 'line-clamp-2')}>{text || b.tagline}</span>}
                  {song && <span className={cx('truncate text-sm', !plain && 'font-semibold')}>{t('now_playing_song', { song })}</span>}
                </span>
                {np.live.active && <span className="shrink-0 text-sm font-bold">{t('live')}</span>}
              </Link>
            </li>
          )
        })}
      </ul>
    </Block>
  )
}

const Block = ({ title, children }: { title: string; children: ReactNode }) => (
  <section className="grid min-w-0 grid-cols-1 gap-4">
    <h2 className="wide text-2xl font-extrabold">{title}</h2>
    {children}
  </section>
)

function Sleep() {
  const [r, p] = useRadio()
  const now = useNow()
  if (r.state === 'off') return null
  const left = r.sleepAt ? Math.max(1, Math.ceil((r.sleepAt - now) / 60_000)) : 0
  return (
    <label className="flex items-center gap-2">
      <Moon className="size-4" aria-hidden />
      <span className="sr-only">{t('sleep_timer')}</span>
      <select className="min-h-9 rounded-ctl border border-current bg-brand px-2 font-semibold" value={left ? 'on' : ''} onChange={(e) => p.sleep(Number(e.target.value) || 0)}>
        {!!left && (
          <option value="on">
            {t('turns_off_in_n_min', { n: left })}
          </option>
        )}
        <option value="">{left ? t('cancel_sleep_timer') : t('no_sleep_timer')}</option>
        {[15, 30, 60, 90].map((m) => (
          <option key={m} value={m}>
            {t('turn_off_in_n_min', { n: m })}
          </option>
        ))}
      </select>
    </label>
  )
}

/** The bottom bar: follows the live stream while scrolling, or the file being played again. */
function Bar({ np, src }: { np?: NowPlaying; src?: Source }) {
  const [r, p] = useRadio()
  const f = r.file
  return (
    <div className="fixed inset-x-0 bottom-0 z-20 bg-brand text-on-brand shadow-[0_-8px_30px_rgb(0_0_0/.18)]">
      <div className="mx-auto flex max-w-6xl items-center gap-4 px-5 py-2.5 pb-[max(0.625rem,env(safe-area-inset-bottom))] sm:px-8">
        {f ? (
          <button className="grid size-12 shrink-0 place-items-center rounded-full bg-(--c-on-brand) text-brand" aria-label={r.state === 'on' ? t('pause') : t('resume')} onClick={() => p.toggleFile()}>
            {r.state === 'on' ? <Pause className="size-5 fill-current" /> : <Play className="size-5 fill-current" />}
          </button>
        ) : (
          <PlayButton src={src} className="bg-(--c-on-brand) text-brand" />
        )}
        <div className="min-w-0 flex-1">
          <p className="truncate font-bold">{f ? f.title : np?.now?.title || np?.station.name}</p>
          <p className="truncate text-sm">{f ? f.artist : np?.now?.artist || (np && onAir(np))}</p>
        </div>
        {f ? (
          <>
            <span className="num text-sm max-sm:hidden">
              {clock(r.time)} / {clock(r.length)}
            </span>
            <input type="range" min={0} max={r.length || 1} step={1} value={r.time} aria-label={t('position')} onChange={(e) => p.seek(Number(e.target.value))} className="w-[30%] max-w-80 accent-current" />
            <button aria-label={t('close')} className="grid size-10 shrink-0 place-items-center" onClick={() => p.stop()}>
              <X className="size-5" />
            </button>
          </>
        ) : (
          <>
            <PlayerState />
            <Volume className="max-sm:hidden" />
          </>
        )}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------- schedule: the tuning dial

const parts = (d: Date, tz: string) => {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-GB', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(d).map((x) => [x.type, x.value]))
  return { day: `${p.year}-${p.month}-${p.day}`, h: Number(p.hour) + Number(p.minute) / 60 }
}
interface Show {
  it: CalItem
  a: number
  b: number
  lane: number
}
/** Splits the week into days and puts overlapping shows on different rows. */
function useWeek(short: string, tz: string) {
  const q = useQuery({ queryKey: ['pub', short, 'schedule'], staleTime: 300_000, queryFn: () => api.get<CalItem[] | null>(`/public/${short}/schedule`) })
  return useMemo(() => {
    const days = new Map<string, Show[]>()
    for (const it of q.data ?? []) {
      if (it.point || !it.enabled) continue
      const a = parts(new Date(it.start), tz)
      const b = parts(new Date(it.end), tz)
      const put = (d: string, x: number, y: number) => y - x > 0.05 && days.set(d, [...(days.get(d) ?? []), { it, a: x, b: y, lane: 0 }])
      if (a.day === b.day) put(a.day, a.h, b.h)
      else {
        put(a.day, a.h, 24)
        if (b.h > 0) put(b.day, 0, b.h)
      }
    }
    const out = [...days].sort(([a], [b]) => (a < b ? -1 : 1)).slice(0, 7)
    for (const [, l] of out) {
      const ends: number[] = []
      l.sort((x, y) => x.a - y.a)
      for (const s of l) {
        let i = ends.findIndex((e) => e <= s.a + 0.01)
        if (i < 0) i = ends.length
        ends[i] = s.b
        s.lane = i
      }
    }
    return out
  }, [q.data, tz])
}

function Dial({ short, tz }: { short: string; tz: string }) {
  const week = useWeek(short, tz)
  const [pick, setPick] = useState('')
  const now = useNow()
  const here = parts(new Date(now), tz)
  const cur = week.find(([d]) => d === pick) ?? week.find(([d]) => d === here.day) ?? week[0]
  const box = useRef<HTMLDivElement>(null)
  const today = cur?.[0] === here.day
  useEffect(() => {
    const e = box.current
    if (e) e.scrollLeft = ((today ? here.h : Math.max(0, (cur?.[1][0]?.a ?? 0) + 3)) / 24) * e.scrollWidth - e.clientWidth / 2
  }, [cur?.[0], today]) // eslint-disable-line
  if (!cur) return null
  const lanes = Math.max(...cur[1].map((s) => s.lane)) + 1
  const dayName = (d: string) => (d === here.day ? t('today') : date(d + 'T12:00', { weekday: 'long' }))
  const x = (h: number) => `${(h / 24) * 100}%`
  return (
    <section className="grid grid-cols-1 gap-4">
      <div className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-2">
        <h2 className="wide text-2xl font-extrabold">{t('schedule_public_page')}</h2>
        <div className="flex max-w-full gap-1 overflow-x-auto" role="group" aria-label={t('day')}>
          {week.map(([d]) => (
            <button key={d} aria-pressed={d === cur[0]} onClick={() => setPick(d)} className={cx('min-h-9 rounded-ctl px-3 text-sm font-semibold whitespace-nowrap capitalize', d === cur[0] ? 'bg-ink text-bg' : 'text-muted hover:text-ink')}>
              {dayName(d)}
            </button>
          ))}
        </div>
      </div>
      <div ref={box} tabIndex={0} role="region" aria-label={t('the_days_shows')} className="overflow-x-auto rounded-panel bg-surface">
        <div className="relative min-w-[92rem] px-5 pt-4 pb-3">
          <div className="relative" style={{ height: lanes * 72 + 44 }}>
            <ol>
              {cur[1].map((s, i) => {
                const live = today && here.h >= s.a && here.h < s.b
                return (
                  <li key={i} className={cx('absolute overflow-hidden rounded-ctl px-2.5 py-1.5', live ? 'bg-brand text-on-brand' : 'bg-sunken')} style={{ left: x(s.a), width: `calc(${x(s.b - s.a)} - 3px)`, top: s.lane * 72, height: 66 }} title={`${s.it.title}, ${timeRange(s.a, s.b)}`}>
                    <p className="line-clamp-2 text-sm leading-tight font-bold">{s.it.title}</p>
                    <p className="num truncate text-[13px]">
                      {timeRange(s.a, s.b)}
                    </p>
                  </li>
                )
              })}
            </ol>
            <div className="absolute inset-x-0 bottom-0 h-9" aria-hidden>
              {Array.from({ length: 97 }, (_, i) => (
                <span key={i} className={cx('absolute top-0 w-px bg-ink', i % 4 ? 'h-1.5 opacity-35' : 'h-3 opacity-80')} style={{ left: x(i / 4) }} />
              ))}
              {Array.from({ length: 24 }, (_, i) => (
                <span key={i} className={cx('num absolute top-4 text-[13px] whitespace-nowrap', i ? '-translate-x-1/2' : '', i % 6 ? 'text-muted' : 'font-bold')} style={{ left: x(i) }}>
                  {hourTick(i)}
                </span>
              ))}
            </div>
            {today && <span className="absolute inset-y-0 w-[3px] -translate-x-1/2 rounded-full bg-brand ring-2 ring-surface" style={{ left: x(here.h) }} aria-hidden />}
          </div>
        </div>
      </div>
    </section>
  )
}

// ---------------------------------------------------------------- blocks

function History({ np, again, download }: { np: NowPlaying; again?: boolean; download?: boolean }) {
  return (
    <ol className="grid grid-cols-1 gap-3">
      {np.history.map((s, i) => (
        <li key={i} className="flex items-center gap-3">
          <Art src={s.art} className="size-12 rounded-ctl" />
          <span className="min-w-0 flex-1">
            <span className="block truncate font-semibold">{s.title}</span>
            <span className="block truncate text-sm text-muted">{s.artist}</span>
          </span>
          <span className="num text-sm text-muted">{hour(s.started_at!, np.station.timezone)}</span>
          {again && s.play && <Again short={np.station.short_name} id={s.play} song={s} download={download} />}
        </li>
      ))}
    </ol>
  )
}

/** Play one track on request, and download it: only where the station turned these on. */
function Again({ short, id, song, download }: { short: string; id: string; song: { title: string; artist: string; art: string }; download?: boolean }) {
  const [r, p] = useRadio()
  const url = `/api/public/${short}/ondemand/${id}/audio`
  return (
    <>
      <FileButton playing={r.file?.url === url && r.state === 'on'} label={song.title} onClick={() => p.playFile({ url, title: song.title, artist: song.artist, art: song.art })} />
      {download && (
        <a className="grid size-10 place-items-center rounded-full hover:bg-sunken" aria-label={t('download_title', { title: song.title })} href={`${url}?download=1`}>
          <Download className="size-5" />
        </a>
      )}
    </>
  )
}

function useSearch(path: string) {
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  const [n, setN] = useState(10)
  useEffect(() => {
    const id = setTimeout(() => (setQ(text), setN(10)), 250)
    return () => clearTimeout(id)
  }, [text])
  const res = useQuery({ queryKey: ['pub', path, q, n], placeholderData: keepPreviousData, queryFn: () => api.get<{ total: number; rows: Row[] }>(`${path}${qs({ q, limit: n })}`) })
  return { text, setText, res, more: res.data && res.data.total > res.data.rows.length && n < 100 ? () => setN(Math.min(100, n + 20)) : null }
}
const bigBtn = 'min-h-10 rounded-ctl bg-brand px-4 text-sm font-semibold text-on-brand hover:brightness-95 disabled:opacity-50'

function Requests({ short }: { short: string }) {
  const s = useSearch(`/public/${short}/requests`)
  const [pick, setPick] = useState<Row | null>(null)
  const [name, setName] = useState(() => remember.read('openregia-name', ''))
  const [message, setMessage] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const send = async () => {
    setBusy(true)
    try {
      await api.post(`/public/${short}/requests`, { id: pick!.id, name, message })
      remember.write('openregia-name', name)
      setMsg({ ok: true, text: t('request_sent_title_will_play', { title: pick!.title }) })
      setPick(null)
      setMessage('')
    } catch (e) {
      setMsg({ ok: false, text: say(e) })
    }
    setBusy(false)
  }
  const note = msg && (
    <p role="status" className={cx('rounded-ctl px-4 py-3 text-sm font-medium', msg.ok ? 'bg-ok-soft text-ok' : 'bg-lamp-soft text-lamp')}>
      {msg.text}
    </p>
  )
  return (
    <div className="grid grid-cols-1 gap-4">
      {!pick && note}
      {pick ? (
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            void send()
          }}
        >
          <div className="flex items-center gap-3">
            <Art src={pick.art} className="size-14 rounded-ctl" />
            <p className="min-w-0">
              <strong className="block truncate">{pick.title}</strong>
              <span className="block truncate text-sm text-muted">{pick.artist}</span>
            </p>
          </div>
          <Field label={t('your_name_optional')}>
            <Input maxLength={60} value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label={t('a_dedication_optional')}>
            <Input maxLength={280} value={message} onChange={(e) => setMessage(e.target.value)} />
          </Field>
          <div className="flex gap-2">
            <button className={bigBtn} disabled={busy}>
              {t('send_request')}
            </button>
            <button type="button" className="min-h-10 px-3 text-sm font-semibold underline" onClick={() => (setMsg(null), setPick(null))}>
              {t('pick_another_song')}
            </button>
          </div>
          {note}
        </form>
      ) : (
        <>
          <Input type="search" aria-label={t('search_a_title_or_artist')} placeholder={t('search_a_title_or_artist')} value={s.text} onChange={(e) => s.setText(e.target.value)} />
          <SongRows
            rows={s.res.data?.rows}
            more={s.more}
            action={(r) => (
              <button className="min-h-9 shrink-0 rounded-ctl border border-line px-3 text-sm font-semibold hover:border-ink" onClick={() => (setMsg(null), setPick(r))}>
                {t('request_button')}
              </button>
            )}
          />
        </>
      )}
    </div>
  )
}

function SongRows({ rows, more, action }: { rows?: Row[]; more: (() => void) | null; action: (r: Row) => ReactNode }) {
  if (!rows) return null
  if (!rows.length) return <p className="text-muted">{t('no_songs_found')}</p>
  return (
    <>
      <ul className="grid grid-cols-1 gap-3">
        {rows.map((r) => (
          <li key={r.id} className="flex items-center gap-3">
            <Art src={r.art} className="size-12 rounded-ctl" />
            <span className="min-w-0 flex-1">
              <span className="block truncate font-semibold">{r.title}</span>
              <span className="block truncate text-sm text-muted">{r.artist}</span>
            </span>
            {action(r)}
          </li>
        ))}
      </ul>
      {more && (
        <button className="min-h-10 justify-self-start text-sm font-semibold underline" onClick={more}>
          {t('show_more_songs')}
        </button>
      )}
    </>
  )
}

function Message({ short }: { short: string }) {
  const [name, setName] = useState(() => remember.read('openregia-name', ''))
  const [text, setText] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  return (
    <form
      className="grid gap-4"
      onSubmit={async (e) => {
        e.preventDefault()
        try {
          await api.post(`/public/${short}/messages`, { name, text })
          remember.write('openregia-name', name)
          setText('')
          setMsg({ ok: true, text: t('your_message_reached_the_studio') })
        } catch (x) {
          setMsg({ ok: false, text: say(x) })
        }
      }}
    >
      <Field label={t('your_name_optional')}>
        <Input maxLength={60} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={t('message')}>
        <textarea required maxLength={500} rows={3} className="ctl" value={text} onChange={(e) => setText(e.target.value)} />
      </Field>
      <div className="flex flex-wrap items-center gap-3">
        <button className={bigBtn}>{t('send')}</button>
        <span role="status" className={cx('text-sm font-medium', msg?.ok ? 'text-ok' : 'text-lamp')}>
          {msg?.text}
        </span>
      </div>
    </form>
  )
}

function OnDemand({ short, download }: { short: string; download: boolean }) {
  const s = useSearch(`/public/${short}/ondemand`)
  return (
    <Block title={t('listen_on_demand')}>
      <Input type="search" className="max-w-md" aria-label={t('search_a_title_or_artist')} placeholder={t('search_a_title_or_artist')} value={s.text} onChange={(e) => s.setText(e.target.value)} />
      <SongRows
        rows={s.res.data?.rows}
        more={s.more}
        action={(x) => (
          <span className="flex shrink-0 items-center gap-1">
            <span className="num text-sm text-muted max-sm:hidden">{clock(x.length)}</span>
            <Again short={short} id={x.id} song={x} download={download} />
          </span>
        )}
      />
    </Block>
  )
}
const FileButton = ({ playing, label, onClick }: { playing: boolean; label: string; onClick: () => void }) => {
  return (
    <button className="grid size-10 shrink-0 place-items-center rounded-full bg-brand text-on-brand" aria-label={playing ? t('pause_title', { title: label }) : t('play_title', { title: label })} onClick={onClick}>
      {playing ? <Pause className="size-4 fill-current" /> : <Play className="size-4 fill-current" />}
    </button>
  )
}

interface Pod {
  id: number
  title: string
  description: string
  author: string
  art: string
  feed: string
  episodes: number
  download: boolean
}
function Podcasts({ short }: { short: string }) {
  const q = useQuery({ queryKey: ['pub', short, 'podcasts'], queryFn: () => api.get<Pod[]>(`/public/${short}/podcasts`) })
  if (!q.data?.length) return null
  return (
    <Block title={t('podcasts')}>
      <ul className="grid grid-cols-2 gap-5 sm:grid-cols-3 lg:grid-cols-5">
        {q.data.map((p) => (
          <li key={p.id}>
            <Link to={`/${short}/podcast/${p.id}`} className="group grid gap-2">
              <Art src={p.art} className="aspect-square w-full rounded-panel" />
              <span>
                <strong className="line-clamp-2 leading-tight group-hover:underline">{p.title}</strong>
                <span className="text-sm text-muted">{p.episodes === 1 ? t('n1_episode') : plural(p.episodes, 'n_episodes')}</span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </Block>
  )
}

function Foot({ b, np, short, djs, home }: { b: Brand; np: NowPlaying; short: string; djs: boolean; home: boolean }) {
  const link = 'font-semibold underline underline-offset-4'
  const wa = b.whatsapp.replace(/\D/g, '')
  const url = /^https?:\/\//.test(b.privacy.trim())
  const safe = (u: string) => (/^https?:\/\//.test(u) ? u : `https://${u}`)
  return (
    <footer className="mx-auto grid max-w-6xl gap-4 border-t border-line px-5 pt-8 text-sm sm:px-8">
      <div className="flex flex-wrap gap-x-6 gap-y-2">
        {np.station.url && (
          <a className={link} href={safe(np.station.url)}>
            {t('website')}
          </a>
        )}
        {b.instagram && (
          <a className={link} href={safe(b.instagram)}>
            Instagram
          </a>
        )}
        {b.facebook && (
          <a className={link} href={safe(b.facebook)}>
            Facebook
          </a>
        )}
        {wa && (
          <a className={link} href={`https://wa.me/${wa}`}>
            WhatsApp
          </a>
        )}
        {np.listen_url && (
          <a className={link} href={np.listen_url}>
            {t('link_for_other_players')}
          </a>
        )}
        {djs && (
          <Link className={link} to={`/${short}/dj`}>
            {t('dj_access')}
          </Link>
        )}
        {home && (
          <Link className={link} to="/login">
            {t('station_login')}
          </Link>
        )}
        {url && (
          <a className={link} href={b.privacy.trim()}>
            Privacy
          </a>
        )}
      </div>
      {b.contacts && <p className="whitespace-pre-line text-muted">{b.contacts}</p>}
      {b.privacy && !url && (
        <details>
          <summary className="font-semibold">Privacy</summary>
          <p className="mt-2 max-w-[70ch] whitespace-pre-line text-muted">{b.privacy}</p>
        </details>
      )}
      <Preferences className="text-muted" />
    </footer>
  )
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
}
export function PublicPodcast() {
  const { station, id } = useParams()
  const [r, p] = useRadio()
  const pub = usePub(station!)
  const q = useQuery({ queryKey: ['pub', station, 'podcast', id], queryFn: () => api.get<{ podcast: Pod; episodes: Ep[] }>(`/public/${station}/podcasts/${id}`) })
  const b = pub.data?.branding
  const pod = q.data?.podcast
  useEffect(() => void (pod && (document.title = pod.title)), [pod?.title]) // eslint-disable-line
  if (q.error) return <Missing />
  if (!q.data || !pod) return <div className="min-h-dvh" aria-busy />
  return (
    <div style={colors(b)} className="min-h-dvh pb-28">
      <header className="bg-brand text-on-brand">
        <div className="mx-auto grid max-w-4xl gap-6 px-5 py-8 sm:px-8">
          <Link to={`/${station}`} className="flex items-center gap-1 justify-self-start text-sm font-semibold underline underline-offset-4">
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
          <a className="flex items-center gap-2 justify-self-start text-sm font-semibold underline underline-offset-4" href={pod.feed}>
            <Rss className="size-4" />
            {t('rss_feed_for_your_podcast_app')}
          </a>
        </div>
      </header>
      <main className="mx-auto grid max-w-4xl gap-8 px-5 py-8 sm:px-8">
        <p className="max-w-[68ch] leading-relaxed whitespace-pre-line">{pod.description}</p>
        <ol className="grid">
          {q.data.episodes.map((e) => (
            <li key={e.id} className="flex items-start gap-4 border-t border-line py-5">
              <FileButton playing={r.file?.url === here(e.audio) && r.state === 'on'} label={e.title} onClick={() => p.playFile({ url: here(e.audio), title: e.title, artist: pod.title, art: e.art })} />
              <div className="min-w-0 flex-1">
                <h2 className="text-lg leading-snug font-bold">{e.title}</h2>
                <p className="text-sm text-muted">
                  {date(e.date, { day: 'numeric', month: 'long', year: 'numeric' })}, {clock(e.length)}
                </p>
                {e.description && <p className="mt-2 max-w-[68ch] text-sm leading-relaxed whitespace-pre-line">{e.description}</p>}
              </div>
              {pod.download && (
                <a className="grid size-10 place-items-center rounded-full hover:bg-sunken" href={`${e.audio}?download=1`} aria-label={t('download_title', { title: e.title })}>
                  <Download className="size-5" />
                </a>
              )}
            </li>
          ))}
          {!q.data.episodes.length && <li className="text-muted">{t('the_first_episode_is_coming_soon')}</li>}
        </ol>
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
  const live = useLive(short, q.data?.nowplaying)
  const [, p] = useRadio()
  const np = live?.np
  const b = q.data?.branding
  const [, src] = useSources(np)
  const started = useRef(false)
  useExtras(b, false)
  useEffect(() => {
    if (!src) return
    p.source(src)
    if (sp.get('autoplay') === '1' && !started.current && np?.online) {
      started.current = true
      p.play(src)
    }
  }, [src?.id, src?.url, np?.online]) // eslint-disable-line
  if (q.error) return <p className="p-4 text-sm">{t('this_station_is_not_available')}</p>
  if (!np || !b) return null
  const now = np.now
  const text = (
    <div className="min-w-0 flex-1">
      <a href={`/${short}`} target="_blank" rel="noreferrer" className="block truncate text-sm font-semibold hover:underline">
        {np.station.name}
        <span className="font-normal">, {onAir(np).toLowerCase()}</span>
      </a>
      <p className="truncate text-lg leading-tight font-bold">{now?.title || b.offline_message || '–'}</p>
      <p className="truncate text-sm">{now?.artist}</p>
    </div>
  )
  return (
    <div style={colors(b)} className="min-h-dvh bg-surface">
      {kind === 'bar' ? (
        <div className="flex min-h-dvh items-center gap-3 bg-brand px-3 text-on-brand">
          <PlayButton src={np.online ? src : undefined} className="bg-(--c-on-brand) text-brand" />
          <div className="min-w-0 flex-1">
            <p className="truncate font-bold">{now?.text || np.station.name}</p>
            <p className="truncate text-sm">{np.station.name}</p>
          </div>
          <Volume className="max-sm:hidden" />
        </div>
      ) : kind === 'requests' ? (
        <div className="p-4">{q.data?.requests ? <Requests short={short} /> : <p>{t('requests_are_closed_sentence')}</p>}</div>
      ) : kind === 'history' ? (
        <div className="p-4">
          <History np={np} />
        </div>
      ) : kind === 'schedule' ? (
        <WeekList short={short} tz={np.station.timezone} />
      ) : (
        <div className="flex min-h-dvh items-center gap-4 bg-brand p-4 text-on-brand">
          <Art src={now?.art ?? `/api/public/${short}/art/default`} className="size-32 rounded-ctl max-[22rem]:hidden" />
          <div className="grid min-w-0 flex-1 gap-3">
            {text}
            <div className="flex items-center gap-4">
              <PlayButton src={np.online ? src : undefined} className="bg-(--c-on-brand) text-brand" />
              <Volume />
              <PlayerState />
            </div>
          </div>
        </div>
      )}
    </div>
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

// ---------------------------------------------------------------- station list and DJ access

export function PublicHome() {
  const q = useQuery({ queryKey: ['pub-stations'], refetchInterval: 15_000, queryFn: () => api.get<{ nowplaying: NowPlaying; branding: Brand }[]>('/public/stations') })
  useEffect(() => void (document.title = t('radio')), [])
  if (!q.data) return <div className="min-h-dvh" aria-busy />
  return (
    <main className="mx-auto grid min-h-dvh max-w-5xl content-start gap-8 px-5 py-10 sm:px-8">
      <h1 className="wide text-3xl font-extrabold">{q.data.length === 1 ? t('our_station') : t('our_stations')}</h1>
      <ul className="grid gap-3">
        {q.data.map(({ nowplaying: np, branding: b }) => (
          <li key={np.station.id} style={colors(b)}>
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

export function PublicDj() {
  const short = useParams().station!
  const q = useQuery({ queryKey: ['pub', short, 'np'], queryFn: () => api.get<NowPlaying>(`/public/${short}/nowplaying`), refetchInterval: 10_000 })
  const cred = useRef({ user: '', password: '' })
  useEffect(() => void (document.title = t('dj_studio')), [])
  return (
    <main className="mx-auto grid max-w-5xl content-start gap-6 px-4 py-6 sm:px-8 sm:py-8">
      <header className="grid gap-1">
        <h1 className="wide text-[26px] leading-tight font-extrabold">{t('studio_of_name', { name: q.data?.station.name ?? short })}</h1>
        <p className="max-w-[68ch] text-muted">{t('broadcast_from_your_browser_without_installing')}</p>
        {q.data?.live.active && <p className="font-semibold text-lamp">{t('name_is_live_right_now', { name: q.data.live.streamer })}</p>}
      </header>
      <div className="grid gap-4 sm:max-w-xl sm:grid-cols-2">
        <Field label={t('dj_username')}>
          <Input autoComplete="username" onChange={(e) => (cred.current.user = e.target.value.trim())} />
        </Field>
        <Field label={t('password')}>
          <Input type="password" autoComplete="current-password" onChange={(e) => (cred.current.password = e.target.value)} />
        </Field>
      </div>
      <Console url={`${location.origin}/api/public/${short}/studio/live`} creds={() => cred.current} />
      <Preferences className="border-t border-line pt-3 text-muted" />
    </main>
  )
}
