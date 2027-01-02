import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Download, Pause, Play } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { clock, date, hour, hourRange, hourTick, timeRange } from '@/lib/format'
import { remember, useRadio } from '@/lib/radio'
import { useNow } from '@/lib/station'
import { useDark } from '@/lib/theme'
import { breakText, resting } from '@/lib/breaks'
import type { CalItem, NowPlaying, ShowBreak } from '@/lib/types'
import { Art, Field, Input, Segmented, cx } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { say } from './data'
import { HeartButton } from './hearts'
import { Recorder } from './recorder'
import type { Brand, Row } from './data'
import { colors } from './themes'

export interface OthersData {
  title: string
  place: 'top' | 'bottom'
  style: 'cards' | 'list' | 'banner'
  show_song: boolean
  stations: { nowplaying: NowPlaying; branding: Brand; text: string }[]
  main: { name: string; short_name: string } | null
}

/** The other stations this one recommends. */
export function Others({ r, title, empty = null }: { r?: OthersData; title?: string; empty?: ReactNode }) {
  const now = useNow(8000)
  const dark = useDark()
  if (!r?.stations.length) return empty
  const list = r.style === 'banner' ? [r.stations[Math.floor(now / 8000) % r.stations.length]] : r.stations
  return (
    <Block title={title || r.title || t('you_might_also_like')}>
      <ul className={cx('grid gap-3', r.style === 'cards' && '@min-[40rem]:grid-cols-2 @min-[64rem]:grid-cols-3')}>
        {list.map(({ nowplaying: np, branding: b, text }) => {
          const song = r.show_song && np.online && np.now?.text
          const plain = r.style === 'list'
          return (
            <li key={np.station.id} style={colors(b.accent, dark)} className="min-w-0">
              <Link to={`/${np.station.short_name}`} className={cx('flex h-full items-center gap-4 rounded-panel', plain ? 'bg-surface p-2.5 pr-4 hover:bg-line/40' : 'bg-brand p-4 text-on-brand transition hover:brightness-95', r.style === 'banner' && '@min-[40rem]:gap-7 @min-[40rem]:p-6')}>
                <Art src={(r.show_song && np.now?.art) || b.logo || `/api/public/${np.station.short_name}/art/default`} className={cx('shrink-0 rounded-ctl', plain ? 'size-12' : r.style === 'banner' ? 'size-24 @min-[40rem]:size-32' : 'size-20')} />
                <span className="grid min-w-0 flex-1 gap-0.5">
                  <span className={cx('truncate font-extrabold', !plain && 'wide', r.style === 'banner' ? 'text-xl @min-[40rem]:text-3xl' : plain ? '' : 'text-lg')}>{np.station.name}</span>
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

export const Block = ({ title, id, children }: { title?: string; id?: string; children: ReactNode }) => (
  <section id={id} className="grid min-w-0 scroll-mt-6 grid-cols-1 gap-4">
    {title && <h2 className="wide text-2xl font-extrabold">{title}</h2>}
    {children}
  </section>
)

// ---------------------------------------------------------------- schedule: the tuning dial

const parts = (d: Date, tz: string) => {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-GB', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(d).map((x) => [x.type, x.value]))
  return { day: `${p.year}-${p.month}-${p.day}`, h: Number(p.hour) + Number(p.minute) / 60 }
}
export interface Show {
  it: CalItem
  a: number
  b: number
  lane: number
}
/** Splits the week into days and puts overlapping shows on different rows. */
export function useWeek(short: string, tz: string) {
  const q = useQuery({ queryKey: ['pub', short, 'schedule'], staleTime: 300_000, refetchInterval: 300_000, queryFn: () => api.get<CalItem[] | null>(`/public/${short}/schedule`) })
  return useMemo(() => {
    const days = new Map<string, Show[]>()
    for (const x of q.data ?? []) {
      if (x.point || (!x.enabled && x.kind !== 'break')) continue
      const it = resting(x, tz)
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

/** The shows of one day at a time, today first, and what time it is at the station. */
export function useDays(short: string, tz: string) {
  const week = useWeek(short, tz)
  const [pick, setPick] = useState('')
  const now = useNow()
  const here = parts(new Date(now), tz)
  const cur = week.find(([d]) => d === pick) ?? week.find(([d]) => d === here.day) ?? week[0]
  const today = cur?.[0] === here.day
  return {
    days: week.map(([d]) => ({ id: d, name: d === here.day ? t('today') : date(d + 'T12:00', { weekday: 'long' }), on: d === cur?.[0] })),
    pick: setPick,
    shows: cur?.[1] ?? [],
    /** Today's shows, whichever day is on screen. */
    todays: week.find(([d]) => d === here.day)?.[1] ?? [],
    today,
    /** Hours since midnight, with decimals. */
    hour: here.h,
    onNow: (s: Show) => today && here.h >= s.a && here.h < s.b,
  }
}
export type Days = ReturnType<typeof useDays>
export const DayPicker = ({ d, className, button }: { d: Days; className?: string; button: (on: boolean) => string }) =>
  d.days.length > 1 ? (
    <div className={cx('flex max-w-full gap-1 overflow-x-auto', className)} role="group" aria-label={t('day')}>
      {d.days.map((x) => (
        <button key={x.id} aria-pressed={x.on} onClick={() => d.pick(x.id)} className={button(x.on)}>
          {x.name}
        </button>
      ))}
    </div>
  ) : null

export function Schedule({ short, tz, title, empty = null }: { short: string; tz: string; title?: string; empty?: ReactNode }) {
  const d = useDays(short, tz)
  const { shows, today } = d
  const box = useRef<HTMLDivElement>(null)
  const day = d.days.find((x) => x.on)?.id
  useEffect(() => {
    const e = box.current
    if (e) e.scrollLeft = ((today ? d.hour : Math.max(0, (shows[0]?.a ?? 0) + 3)) / 24) * e.scrollWidth - e.clientWidth / 2
  }, [day, today]) // eslint-disable-line
  if (!shows.length) return empty
  const lanes = Math.max(...shows.map((s) => s.lane)) + 1
  const x = (h: number) => `${(h / 24) * 100}%`
  return (
    <section className="grid grid-cols-1 gap-4">
      <div className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-2">
        <h2 className="wide text-2xl font-extrabold">{title || t('schedule_public_page')}</h2>
        <DayPicker d={d} button={(on) => cx('min-h-9 rounded-ctl px-3 text-sm font-semibold whitespace-nowrap capitalize', on ? 'bg-ink text-bg' : 'text-muted hover:text-ink')} />
      </div>
      <div ref={box} tabIndex={0} role="region" aria-label={t('the_days_shows')} className="overflow-x-auto rounded-panel bg-surface">
        <div className="relative min-w-[92rem] px-5 pt-4 pb-3">
          <div className="relative" style={{ height: `${(lanes * 72 + 44) / 16}rem` }}>
            <ol>
              {shows.map((s, i) => {
                const live = d.onNow(s)
                return (
                  <li key={i} className={cx('absolute overflow-hidden rounded-ctl px-2.5 py-1.5', live ? 'bg-brand text-on-brand' : 'bg-sunken')} style={{ left: x(s.a), width: `calc(${x(s.b - s.a)} - 3px)`, top: s.lane * 72, height: 66 }} title={`${s.it.title}, ${timeRange(s.a, s.b)}`}>
                    <p className="line-clamp-2 text-sm leading-tight font-bold">
                      {s.it.show || s.it.kind === 'event' ? (
                        <Link to={`/${short}/${s.it.show ? `show/${s.it.show}` : `event/${s.it.id}`}`} className="after:absolute after:inset-0 hover:underline">
                          {s.it.title}
                        </Link>
                      ) : (
                        s.it.title
                      )}
                    </p>
                    <p className="num truncate text-note">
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
                <span key={i} className={cx('num absolute top-4 text-note whitespace-nowrap', i ? '-translate-x-1/2' : '', i % 6 ? 'text-muted' : 'font-bold')} style={{ left: x(i) }}>
                  {hourTick(i)}
                </span>
              ))}
            </div>
            {today && <span className="absolute inset-y-0 w-[3px] -translate-x-1/2 rounded-full bg-brand ring-2 ring-surface" style={{ left: x(d.hour) }} aria-hidden />}
          </div>
        </div>
      </div>
    </section>
  )
}

// ---------------------------------------------------------------- blocks

export function History({ np, again, download, hearts, limit = 50, className = 'grid grid-cols-1 gap-3' }: { np: NowPlaying; again?: boolean; download?: boolean; hearts?: boolean; limit?: number; className?: string }) {
  return (
    <ol className={className}>
      {np.history.slice(0, limit).map((s, i) => (
        <li key={i} className="flex items-center gap-3">
          <Art src={s.art} className="size-12 rounded-ctl" />
          <span className="min-w-0 flex-1">
            <span className="block truncate font-semibold">{s.title}</span>
            <span className="block truncate text-sm text-muted">{s.artist}</span>
          </span>
          <span className="num text-sm text-muted">{hour(s.started_at!, np.station.timezone)}</span>
          {again && s.play && <Again short={np.station.short_name} id={s.play} song={s} download={download} />}
          {hearts && s.song_id && <HeartButton short={np.station.short_name} song={s} />}
        </li>
      ))}
    </ol>
  )
}

/** Play one track on request, and download it: only where the station turned these on. */
export function Again({ short, id, song, download }: { short: string; id: string; song: { title: string; artist: string; art: string }; download?: boolean }) {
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

export function Requests({ short, everybody }: { short: string; everybody?: boolean }) {
  const s = useSearch(`/public/${short}/requests`)
  const [pick, setPick] = useState<Row | null>(null)
  const [name, setName] = useState(() => remember.read('openregia-name', ''))
  const [message, setMessage] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const was = useRef(pick)
  useEffect(() => {
    if (was.current !== pick && document.activeElement === document.body) box.current?.focus() // the button just pressed is not there any more
    was.current = pick
  }, [pick])
  const send = async () => {
    setBusy(true)
    try {
      await api.post(`/public/${short}/requests`, { id: pick!.id, name, message })
      remember.write('openregia-name', name)
      setMsg({ ok: true, text: t('request_sent_the_station_decides', { title: pick!.title }) })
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
    <div ref={box} tabIndex={-1} className="grid grid-cols-1 gap-4 outline-none">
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
          <Field label={t('a_dedication_optional')} help={everybody && t('if_the_station_approves_it_everybody')}>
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

export function Message({ short, voice }: { short: string; voice?: boolean }) {
  const [speak, setSpeak] = useState(false)
  const [name, setName] = useState(() => remember.read('openregia-name', ''))
  const [text, setText] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  return (
    <form
      className="grid gap-4"
      onSubmit={async (e) => {
        e.preventDefault()
        if (speak) return // Enter in the name: the voice has its own button
        setBusy(true)
        try {
          await api.post(`/public/${short}/messages`, { name, text })
          remember.write('openregia-name', name)
          setText('')
          setMsg({ ok: true, text: t('your_message_reached_the_studio') })
        } catch (x) {
          setMsg({ ok: false, text: say(x) })
        }
        setBusy(false)
      }}
    >
      <Field label={t('your_name_optional')}>
        <Input maxLength={60} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      {voice && (
        <Segmented
          label={t('message')}
          value={speak ? 'voice' : 'text'}
          onChange={(v) => (setMsg(null), setSpeak(v === 'voice'))}
          options={[
            { value: 'text', label: t('write') },
            { value: 'voice', label: t('speak') },
          ]}
        />
      )}
      {speak ? (
        <Recorder short={short} name={name} button={bigBtn} />
      ) : (
        <Field label={t('message')}>
          <textarea required maxLength={500} rows={3} className="ctl" value={text} onChange={(e) => setText(e.target.value)} />
        </Field>
      )}
      <div className={cx('flex flex-wrap items-center gap-3', speak && 'hidden')}>
        <button className={bigBtn} disabled={busy}>
          {t('send')}
        </button>
        <span role="status" className={cx('text-sm font-medium', msg?.ok ? 'text-ok' : 'text-lamp')}>
          {msg?.text}
        </span>
      </div>
    </form>
  )
}

export function OnDemand({ short, download, title }: { short: string; download: boolean; title?: string }) {
  const s = useSearch(`/public/${short}/ondemand`)
  return (
    <Block title={title || t('listen_on_demand')}>
      <Input type="search" className="max-w-md" aria-label={t('search_a_title_or_artist')} placeholder={t('search_a_title_or_artist')} value={s.text} onChange={(e) => s.setText(e.target.value)} />
      <SongRows
        rows={s.res.data?.rows}
        more={s.more}
        action={(x) => (
          <span className="flex shrink-0 items-center gap-1">
            <span className="num text-sm text-muted @max-[40rem]:hidden">{clock(x.length)}</span>
            <Again short={short} id={x.id} song={x} download={download} />
          </span>
        )}
      />
    </Block>
  )
}
export const FileButton = ({ playing, label, onClick }: { playing: boolean; label: string; onClick: () => void }) => {
  return (
    <button className="grid size-10 shrink-0 place-items-center rounded-full bg-brand text-on-brand" aria-label={playing ? t('pause_title', { title: label }) : t('play_title', { title: label })} onClick={onClick}>
      {playing ? <Pause className="size-4 fill-current" /> : <Play className="size-4 fill-current" />}
    </button>
  )
}

export interface Pod {
  id: number
  title: string
  description: string
  author: string
  art: string
  feed: string
  episodes: number
  download: boolean
}
export function Podcasts({ short, title, empty = null }: { short: string; title?: string; empty?: ReactNode }) {
  const q = useQuery({ queryKey: ['pub', short, 'podcasts'], queryFn: () => api.get<Pod[]>(`/public/${short}/podcasts`) })
  if (!q.data?.length) return empty
  return (
    <Block title={title || t('podcasts')}>
      <ul className="grid grid-cols-2 gap-5 @min-[40rem]:grid-cols-3 @min-[64rem]:grid-cols-5">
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

export interface ShowView {
  id: number
  name: string
  text: string
  hosts: string[]
  art: string
  podcast: number | null
  alerts: boolean
  on_air: boolean
  times: { start: string; end: string }[]
  episodes: number
  break?: ShowBreak
  season?: number
}
/** "Friday, 9 PM – 11 PM", or that it is on air now. */
export const nextTime = (x: ShowView, tz: string) => {
  const n = x.times[0]
  if (x.on_air) return t('on_air_now')
  if (x.break) return breakText(x.break, tz)
  return n ? `${date(n.start, { weekday: 'long', timeZone: tz })}, ${hourRange(n.start, n.end, tz)}` : t('coming_back_soon')
}
export function Shows({ short, tz, title, empty = null }: { short: string; tz: string; title?: string; empty?: ReactNode }) {
  const q = useQuery({ queryKey: ['pub', short, 'shows'], refetchInterval: 60_000, queryFn: () => api.get<ShowView[]>(`/public/${short}/shows`) })
  if (!q.data?.length) return empty
  return (
    <Block title={title || t('shows')}>
      <ul className="grid grid-cols-1 gap-x-8 gap-y-5 @min-[40rem]:grid-cols-2 @min-[64rem]:grid-cols-3">
        {q.data.map((x) => (
          <li key={x.id}>
            <Link to={`/${short}/show/${x.id}`} className="group flex items-center gap-4">
              <Art src={x.art} className="size-24 rounded-panel" />
              <span className="grid min-w-0 gap-0.5">
                <strong className="line-clamp-2 text-lg leading-tight group-hover:underline">{x.name}</strong>
                {!!x.hosts.length && <span className="truncate text-sm">{x.hosts.join(', ')}</span>}
                <span className={cx('text-sm first-letter:uppercase', x.on_air ? 'font-bold' : 'text-muted')}>{nextTime(x, tz)}</span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </Block>
  )
}

export function Foot({ b, np, short, djs, home, synthetic, hearts, year, archive, artists, status }: { b: Brand; np: NowPlaying; short: string; djs: boolean; home: boolean; synthetic?: boolean; hearts?: boolean; year?: number; archive?: boolean; artists?: boolean; status?: boolean }) {
  const link = 'inline-flex min-h-9 items-center font-semibold underline underline-offset-4'
  const wa = b.whatsapp.replace(/\D/g, '')
  const url = !b.notice && /^https?:\/\//.test(b.privacy.trim())
  const safe = (u: string) => (/^https?:\/\//.test(u) ? u : `https://${u}`)
  return (
    <footer className="mx-auto grid max-w-6xl gap-4 border-t border-line px-5 pt-8 text-sm @min-[40rem]:px-8">
      <div className="flex flex-wrap gap-x-6">
        {hearts && (
          <Link className={link} to={`/${short}/my-tracks`}>
            {t('my_tracks')}
          </Link>
        )}
        {!!year && (
          <Link className={link} to={`/${short}/year/${year}`}>
            {t('the_story_of_year', { year })}
          </Link>
        )}
        {archive && (
          <Link className={link} to={`/${short}/archive`}>
            {t('our_archive')}
          </Link>
        )}
        {artists && (
          <Link className={link} to={`/${short}/send-music`}>
            {t('send_us_your_music')}
          </Link>
        )}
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
        {status && (
          <Link className={link} to={`/${short}/status`}>
            {t('does_everything_work')}
          </Link>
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
        {b.notice && (
          <Link className={link} to={`/${short}/privacy`}>
            Privacy
          </Link>
        )}
        {url && (
          <a className={link} href={b.privacy.trim()}>
            Privacy
          </a>
        )}
      </div>
      {b.contacts && <p className="whitespace-pre-line text-muted">{b.contacts}</p>}
      {b.privacy && !url && !b.notice && (
        <details>
          <summary className="font-semibold">Privacy</summary>
          <p className="mt-2 max-w-[70ch] whitespace-pre-line text-muted">{b.privacy}</p>
        </details>
      )}
      {synthetic && <p className="text-muted">{t('some_voices_are_synthetic')}</p>}
      <Preferences className="text-muted" />
    </footer>
  )
}
