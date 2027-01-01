import { Cast, ChevronDown, Moon, MonitorPlay, Pause, Play, Square, ThumbsDown, ThumbsUp, Users, Volume2, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ComponentProps } from 'react'
import { Link } from 'react-router'
import { t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { clock } from '@/lib/format'
import { remember, useRadio } from '@/lib/radio'
import type { Source } from '@/lib/radio'
import { useNow } from '@/lib/station'
import type { NowPlaying, Song } from '@/lib/types'
import { cx } from '@/ui'
import { Alarm } from './alarm'
import type { CoverColors } from './cover'
import { onAir, say } from './data'
import type { Brand } from './data'
import { HeartButton } from './hearts'
import { GoBack } from './past'
import type { Dressed } from './themes'

/** Before looking again for a station that has just restarted: not everybody at the same time. */
const moment = () => 3000 + Math.random() * 3000

/** What every theme gets to draw its player. */
export interface Hero {
  short: string
  name: string
  b: Brand
  np: NowPlaying
  skew: number
  /** How far the clock of the station is from the one of this device, in milliseconds. */
  clock: number
  src?: Source
  many: boolean
  pick: (id: string) => void
  votes: boolean
  hearts: boolean
  /** Several devices can play the same instant. */
  together?: boolean
  main?: { name: string; short_name: string } | null
  watching: boolean
  watch: () => void
  /** Links to the parts of the page further down. */
  jumps: { id: string; label: string }[]
  again: boolean
  download: boolean
  x: Dressed
  cover?: CoverColors | null
}
export const titleOf = (h: Hero) => h.np.now?.title || (h.np.online ? h.name : h.b.offline_message || t('well_be_back_soon'))
export const artOf = (h: Hero) => here(h.np.now?.art ?? `/api/public/${h.short}/art/default`)

/** The live video of the station, in place of the cover. */
export function Screen({ url, onClose, onSound }: { url: string; onClose: () => void; onSound?: (on: boolean) => void }) {
  const el = useRef<HTMLVideoElement>(null)
  const [mute, setMute] = useState(false) // the browser wants a tap before letting the sound out
  const tell = useRef(onSound)
  tell.current = onSound
  useEffect(() => () => tell.current?.(false), [])
  useEffect(() => {
    const v = el.current
    if (!v) return
    let gone = false
    let stop = () => {}
    const start = () =>
      void v.play().then(
        () => gone || v.muted || tell.current?.(true),
        (e: Error) => {
          if (gone || e.name !== 'NotAllowedError' || v.muted) return
          v.muted = true
          setMute(true)
          start()
        },
      )
    if (v.canPlayType('application/vnd.apple.mpegurl')) {
      let timer = 0
      const open = () => {
        v.src = url
        start()
      }
      const again = () => (timer = window.setTimeout(open, moment())) // the station restarted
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
            timer = window.setTimeout(open, moment()) // the station restarted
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
      <video ref={el} controls playsInline className="aspect-video w-full rounded-panel bg-black shadow-2xl" onVolumeChange={(e) => !e.currentTarget.muted && mute && (setMute(false), onSound?.(true))} />
      {mute && (
        <button className="inline-flex min-h-11 items-center gap-2 justify-self-start rounded-full border-2 border-current px-4 font-semibold transition hover:bg-on-brand/10" onClick={() => el.current && ((el.current.muted = false), void el.current.play().catch(() => {}))}>
          <Volume2 className="size-5" /> {t('turn_on_the_sound')}
        </button>
      )}
      <button className="justify-self-start text-sm font-semibold underline underline-offset-4" onClick={onClose}>
        {t('back_to_audio_only')}
      </button>
    </div>
  )
}

/** Listening to the live stream or not, for the button of each theme. */
export function usePlay(src?: Source) {
  const [r, p] = useRadio()
  const on = !r.file && r.state !== 'off'
  return {
    on,
    playing: on && r.state === 'on',
    label: on ? t('stop') : t('listen_live'),
    button: { disabled: !src && !on, 'aria-label': on ? t('stop') : t('listen_live'), onClick: () => (on ? p.stop() : src && p.play(src)) },
  }
}
export const PlayIcon = ({ on, className }: { on: boolean; className?: string }) => (on ? <Square className={cx('fill-current', className)} strokeWidth={0} viewBox="1 1 22 22" /> : <Play className={cx('translate-x-[6%] fill-current', className)} />)

export function PlayButton({ src, big, className }: { src?: Source; big?: boolean; className?: string }) {
  const { on, button } = usePlay(src)
  return (
    <button
      className={cx('grid shrink-0 place-items-center rounded-full transition hover:scale-105 disabled:opacity-40 motion-reduce:transition-none', big ? 'size-20' : 'size-12', className)}
      {...button}
    >
      {on ? <Square className={cx('fill-current', big ? 'size-7' : 'size-4')} /> : <Play className={cx('translate-x-[6%] fill-current', big ? 'size-9' : 'size-5')} />}
    </button>
  )
}
export function PlayerState() {
  const [r] = useRadio()
  const s = r.blocked ? t('your_browser_is_waiting') : r.file ? '' : r.left ? t('no_line_n_seconds_left', { n: r.left }) : r.left === 0 ? t('connection_lost_reconnecting') : r.state === 'wait' ? t('connecting') : r.state === 'retry' ? t('connection_lost_reconnecting') : ''
  return (
    <span role="status" className="text-sm font-medium empty:hidden">
      {s}
    </span>
  )
}
export function Volume({ className }: { className?: string }) {
  const [r, p] = useRadio()
  return (
    <label className={cx('flex min-w-0 items-center gap-2', className)}>
      <Volume2 className="size-5 shrink-0" aria-hidden />
      <input type="range" min={0} max={1} step={0.01} value={r.volume} aria-label={t('volume')} title={t('volume')} onChange={(e) => p.volume(Number(e.target.value))} className="w-28 min-w-0 accent-current" />
    </label>
  )
}
/** Seconds played of a track, by the clock of the station. */
export function useElapsed(song: Song | null | undefined, skew: number) {
  const now = useNow()
  if (!song?.started_at || !song.duration) return null
  return Math.max(0, Math.min(song.duration, (now + skew - Date.parse(song.started_at)) / 1000))
}
export function Progress({ song, skew }: { song: Song; skew: number }) {
  const elapsed = useElapsed(song, skew)
  if (elapsed === null) return null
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
/** What one thinks of the track: a vote for the station, a heart to find it again. */
export function Vote({ h: { short, votes, hearts }, song, button, className }: { h: Hero; song: Song; button?: string; className?: string }) {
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
  const cls = (on: boolean) => button ?? cx('grid size-11 place-items-center rounded-full border-2 border-current transition', on && 'bg-(--c-on-brand) text-brand')
  return (
    <div className={cx('flex items-center', className ?? 'gap-2')}>
      {votes && (
        <>
          <button aria-pressed={mine === 1} aria-label={t('i_like_it')} className={cls(mine === 1)} onClick={() => vote(1)}>
            <ThumbsUp className="size-5" />
          </button>
          <button aria-pressed={mine === -1} aria-label={t('i_dont_like_it')} className={cls(mine === -1)} onClick={() => vote(-1)}>
            <ThumbsDown className="size-5" />
          </button>
        </>
      )}
      {hearts && <HeartButton short={short} song={song} className={cls(false)} />}
      <span role="status" className="text-sm empty:hidden">
        {msg}
      </span>
    </div>
  )
}

/** Browsers draw their own menus with their own colors, which can hide the text: here only the arrow is ours. */
const Select = ({ className, ...o }: ComponentProps<'select'>) => (
  <span className="relative inline-flex max-w-full min-w-0 items-center">
    <select {...o} className={cx('min-w-0 appearance-none bg-none pr-8', className)} />
    <ChevronDown className="pointer-events-none absolute right-2 size-4" />
  </span>
)
const plainSelect = 'min-h-9 rounded-ctl border border-current bg-brand pl-2 font-semibold'
const mountName = (m: NowPlaying['mounts'][number]) => (/kbps|kbit|flac/i.test(m.name) ? m.name : `${m.name}, ${m.format === 'flac' ? 'FLAC' : `${m.bitrate} kbps`}`)
/** The qualities on offer, the automatic one last. */
export const qualities = (np: NowPlaying) => [...np.mounts.map((m) => ({ id: `${m.kind}-${m.id}`, name: mountName(m) })), ...(np.hls_url ? [{ id: 'hls', name: np.low_delay ? t('automatic_three_seconds_behind') : t('automatic_for_unstable_networks') }] : []), ...(np.hls_url && np.aside ? [{ id: 'aside', name: t('automatic_a_minute_aside') }] : [])]
export function Quality({ h, select = plainSelect }: { h: Hero; select?: string }) {
  if (!h.many) return null
  return (
    <label className="flex min-w-0 items-center gap-2">
      {t('quality')}
      <Select className={select} value={h.src?.id} onChange={(e) => h.pick(e.target.value)}>
        {qualities(h.np).map((x) => (
          <option key={x.id} value={x.id}>
            {x.name}
          </option>
        ))}
      </Select>
    </label>
  )
}
export function Watch({ h, className }: { h: Hero; className?: string }) {
  if (!(h.np.video_url || h.np.video_on_device) || h.watching) return null
  return (
    <button className={className ?? 'inline-flex min-h-11 items-center gap-2 rounded-full border-2 border-current px-4 font-semibold transition hover:bg-on-brand/10'} onClick={h.watch}>
      <MonitorPlay className="size-5" /> {t('watch')}
    </button>
  )
}
export const Next = ({ h, className }: { h: Hero; className?: string }) =>
  h.np.next ? (
    <span className={cx('min-w-0 truncate', className)}>
      {t('next_coming_up')}: <strong className="font-semibold">{h.np.next.text}</strong>
    </span>
  ) : null

/** The link to the page where several devices play the same instant, for the stations that want it. */
export const WithOthers = ({ h, className }: { h: Hero; className?: string }) =>
  h.together ? (
    <Link to={`/${h.short}/together`} className={cx('inline-flex min-h-9 items-center gap-2 font-semibold underline-offset-4 hover:underline', className)}>
      <Users className="size-4" aria-hidden /> {t('listen_together')}
    </Link>
  ) : null

export const Extras = ({ h, className, select = 'min-h-9 max-w-full rounded-ctl border border-line bg-surface pl-2 font-semibold text-ink' }: { h: Hero; className?: string; select?: string }) => (
  <div className={cx('flex min-w-0 flex-wrap items-center gap-x-6 gap-y-2 text-sm', className)}>
    <Quality h={h} select={select} />
    <SendTo />
    <Sleep select={select} />
    <Alarm short={h.short} name={h.name} />
    <WithOthers h={h} />
    <GoBack h={h} />
    <Next h={h} />
  </div>
)

/** The name of the station, at the top of every theme. */
export const Masthead = ({ h, className, title = 'wide text-xl leading-tight font-extrabold' }: { h: Hero; className?: string; title?: string }) => (
  <div className={cx('flex items-center gap-4', className)}>
    {h.b.logo && <img src={here(h.b.logo)} alt="" className="h-12 max-w-32 object-contain" />}
    <div className="min-w-0 flex-1">
      <h1 className={title}>{h.name}</h1>
      {h.b.tagline && <p className="text-sm">{h.b.tagline}</p>}
    </div>
    {h.main && (
      <Link to={`/${h.main.short_name}`} className="shrink-0 text-sm font-semibold underline underline-offset-4">
        {h.main.name}
      </Link>
    )}
  </div>
)
export const Jumps = ({ h, className }: { h: Hero; className: string }) =>
  h.jumps.map((j) => (
    <a key={j.id} href={'#' + j.id} className={className}>
      {j.label}
    </a>
  ))

/** Only when the browser can send the sound to a speaker or a TV that is around. */
export function SendTo({ small }: { small?: boolean }) {
  const [r, p] = useRadio()
  const [msg, setMsg] = useState('')
  useEffect(() => setMsg(''), [r.cast])
  if (!r.cast || r.file || r.state === 'off') return null
  const label = r.cast === 'on' ? t('it_plays_on_another_device') : t('play_on_a_speaker_or_tv')
  const send = async () => {
    const sent = await p.send()
    setMsg(sent === 'none' ? t('no_speaker_or_tv_found') : sent === 'error' ? t('the_sound_could_not_be_sent') : '')
  }
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-2">
      <button className={cx('inline-flex min-h-9 items-center gap-2 font-semibold', !small && 'underline underline-offset-4')} aria-label={label} title={label} onClick={() => void send()}>
        <Cast className="size-5 shrink-0" aria-hidden /> {!small && label}
      </button>
      <span role="status" className="text-sm empty:hidden">
        {msg}
      </span>
    </span>
  )
}

export function Sleep({ select = plainSelect }: { select?: string }) {
  const [r, p] = useRadio()
  const now = useNow()
  if (r.state === 'off') return null
  const left = r.sleepAt ? Math.max(1, Math.ceil((r.sleepAt - now) / 60_000)) : 0
  return (
    <label className="flex items-center gap-2">
      <Moon className="size-4" aria-hidden />
      <span className="sr-only">{t('sleep_timer')}</span>
      <Select className={select} value={left ? 'on' : ''} onChange={(e) => p.sleep(Number(e.target.value) || 0)}>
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
      </Select>
    </label>
  )
}

/** The bottom bar: follows the live stream while scrolling, or the file being played again. */
export function Bar({ np, src }: { np?: NowPlaying; src?: Source }) {
  const [r, p] = useRadio()
  const f = r.file
  return (
    <aside aria-label={t('player')} className="fixed inset-x-0 bottom-0 z-20 bg-brand text-on-brand shadow-[0_-8px_30px_rgb(0_0_0/.18)]">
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
          <p className="truncate text-sm">{f ? [f.chapters?.findLast((c) => c.at <= r.time + 0.5)?.title, f.artist].filter(Boolean).join(' · ') : np?.now?.artist || (np && onAir(np))}</p>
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
    </aside>
  )
}
