import { Maximize, Minimize } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { api, here } from '@/lib/api'
import { listen } from '@/lib/events'
import { clock } from '@/lib/format'
import { t } from '@/lib/i18n'
import { radio } from '@/lib/radio'
import type { NowPlaying, Piece } from '@/lib/types'
import { cx } from '@/ui'
import { inkOn, luminance, mix, redOn } from './color'
import { onAir } from './data'
import { PlayButton, PlayerState, Volume, artOf } from './player'
import type { Hero } from './player'
import { Scene, Sign } from './scene'

const BANDS = 64
const STEP = 1000 / 15 // milliseconds between two measures of the bars

/** Where a track was at one moment of the broadcast, and its lyrics. */
interface Song {
  started: number
  at: number
  position: number
  lyrics: [number, string][]
}
interface Bars {
  at: number
  data: Uint8Array
}

/**
 * Follows the sound this device is playing. Every listener hears the radio with their own delay, so everything the
 * server sends carries the moment of the broadcast it belongs to: here it waits until that moment is heard.
 */
class Follower {
  private from: { tag: string; at: number } | null = null
  private asking = ''
  private bars: Bars[] = []
  private songs: Song[] = []
  skew = 0
  constructor(private short: string) {}

  /** The moment of the broadcast heard right now, in milliseconds, or null when nothing is playing. */
  now(): number | null {
    const h = radio().heard()
    if (!h) return null
    if (h.tag && this.from?.tag === h.tag) return this.from.at + h.time * 1000
    if (h.tag && this.asking !== h.tag) void this.ask(h.tag)
    return Date.now() + this.skew - h.behind * 1000
  }
  private async ask(tag: string) {
    this.asking = tag
    for (let i = 0; i < 10 && this.asking === tag; i++) {
      try {
        const { at } = await api.get<{ at: number }>(`/public/${this.short}/heard?tag=${tag}`)
        this.from = { tag, at }
        return
      } catch {
        await new Promise((f) => setTimeout(f, 1500)) // still listening to the greeting
      }
    }
  }
  addBars(at: number, text: string) {
    this.bars.push({ at, data: Uint8Array.from(atob(text), (c) => c.charCodeAt(0)) })
    while (this.bars.length > 120) this.bars.shift()
  }
  addSong(s: Song) {
    this.songs = [...this.songs.slice(-3), s]
  }
  /** The bars at a moment, between one measure and the next. */
  read(moment: number, out: Float32Array) {
    let a: Bars | undefined
    for (let i = this.bars.length; i--; ) if (this.bars[i].at <= moment) {
      a = this.bars[i]
      const b = this.bars[i + 1]
      const k = (moment - a.at) / STEP
      const n = Math.floor(k)
      const count = a.data.length / BANDS
      for (let x = 0; x < BANDS; x++) {
        const from = n < count ? a.data[n * BANDS + x] : 0
        const to = n + 1 < count ? a.data[(n + 1) * BANDS + x] : n < count ? (b?.data[x] ?? from) : 0
        out[x] = (from + (to - from) * (k - n)) / 255
      }
      return
    }
    out.fill(0)
  }
  /** The lyrics of a track, and how far it is into them. */
  sung(started: number, moment: number): { lines: Song['lyrics']; position: number } | null {
    const s = this.songs.filter((x) => Math.abs(x.started - started) < 1500).at(-1)
    return s?.lyrics.length ? { lines: s.lyrics, position: s.position + (moment - s.at) / 1000 } : null
  }
}

/** Shrinks the text until it takes at most these lines. */
function Title({ text, most, least, lines }: { text: string; most: number; least: number; lines: number }) {
  const el = useRef<HTMLParagraphElement>(null)
  useLayoutEffect(() => {
    const e = el.current
    if (!e) return
    let size = most
    for (;;) {
      e.style.fontSize = `calc(${size} * var(--u))`
      if (size <= least || e.scrollHeight <= parseFloat(getComputedStyle(e).lineHeight) * lines + 2) break
      size -= 4
    }
  })
  return (
    <p ref={el} className="leading-[1.08] font-bold text-balance break-words" style={{ display: '-webkit-box', WebkitBoxOrient: 'vertical', WebkitLineClamp: lines, overflow: 'hidden', maxHeight: `${lines * 1.12}em` }}>
      {text}
    </p>
  )
}

export function Lyrics({ lines, at, size = 44 }: { lines: Song['lyrics']; at: number; size?: number }) {
  const box = useRef<HTMLDivElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const [y, setY] = useState(0)
  useLayoutEffect(() => {
    const row = list.current?.children[Math.max(0, at)] as HTMLElement | undefined
    if (row && box.current) setY(box.current.clientHeight * 0.4 - row.offsetTop - row.offsetHeight / 2) // what comes next matters more
  }, [at, lines, box.current?.clientHeight])
  return (
    <div ref={box} className="relative h-full min-h-0 min-w-0 flex-1 overflow-hidden" style={{ maskImage: 'linear-gradient(transparent, #000 14%, #000 86%, transparent)' }}>
      <div ref={list} className="absolute inset-x-0 top-0 transition-transform duration-500 ease-out motion-reduce:transition-none" style={{ transform: `translateY(${y}px)`, fontSize: `calc(${size} * var(--u))` }}>
        {lines.map(([, text], i) => (
          <p key={i} aria-current={i === at || undefined} className={cx('py-[0.22em] leading-[1.15] font-bold text-balance transition-opacity duration-500', i === at ? 'opacity-100' : 'opacity-40')}>
            {text || '\u00a0'}
          </p>
        ))}
      </div>
    </div>
  )
}

const ALONE = !document.documentElement.requestFullscreen // iPhones cannot enlarge a part of the page: it covers the rest instead

/** The live video of the station, drawn here over the sound of the radio: nothing but numbers comes from the server.
 * Controls: the ones the look of the page puts away while the video is there. */
export function Stage({ h, controls, onClose }: { h: Hero; controls?: 'all' | 'play'; onClose: () => void }) {
  const box = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const follow = useRef<Follower>(null)
  follow.current ??= new Follower(h.short)
  follow.current.skew = h.skew
  const [look, setLook] = useState<{ still: boolean; hide_next: boolean; hide_address: boolean; layouts?: Record<string, Piece[]> | null }>({ still: false, hide_next: false, hide_address: false })
  const [size, setSize] = useState({ w: 0, h: 0 })
  const [big, setBig] = useState(false)
  const [np, setNp] = useState<NowPlaying>(h.np)
  const [head, setHead] = useState({ elapsed: 0, line: -1 }) // what changes with the time
  const [lines, setLines] = useState<Song['lyrics']>([])
  const [comment, setComment] = useState<{ author: string; text: string } | null>(null)

  useEffect(
    () =>
      listen(`/public/${h.short}/stage`, {
        look: setLook,
        bars: (x: { at: number; bars: string }) => follow.current!.addBars(x.at, x.bars),
        song: (x: Song) => follow.current!.addSong(x),
        comment: setComment,
      }),
    [h.short],
  )
  // A new track shows up when it is heard, not when it leaves the studio.
  useEffect(() => {
    const moment = follow.current!.now()
    const wait = h.np.now?.started_at && moment && h.np.now.song_id !== np.now?.song_id ? Date.parse(h.np.now.started_at) - moment : 0
    const timer = setTimeout(() => setNp(h.np), Math.max(0, Math.min(wait, 30_000)))
    return () => clearTimeout(timer)
  }, [h.np]) // eslint-disable-line
  useLayoutEffect(() => {
    const e = box.current!
    const o = new ResizeObserver(() => setSize({ w: e.clientWidth, h: e.clientHeight }))
    o.observe(e)
    return () => o.disconnect()
  }, [])
  useEffect(() => {
    const f = () => setBig(document.fullscreenElement === box.current)
    document.addEventListener('fullscreenchange', f)
    return () => document.removeEventListener('fullscreenchange', f)
  }, [])
  useEffect(() => {
    if (!big) return
    let lock: { release: () => Promise<void> } | undefined
    void navigator.wakeLock?.request('screen').then((l) => (lock = l)).catch(() => {})
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setBig(false)
    addEventListener('keydown', esc)
    document.documentElement.style.overflow = 'hidden'
    return () => {
      void lock?.release().catch(() => {})
      removeEventListener('keydown', esc)
      document.documentElement.style.overflow = ''
    }
  }, [big])

  const tall = size.h > size.w
  const sing = lines.length > 0
  const pieces = look.layouts?.[(tall ? 'tall' : 'wide') + (sing ? '_lyrics' : '')] // as the station arranged them
  const song = np.now
  const started = song?.started_at ? Date.parse(song.started_at) : 0
  const strip = pieces?.find((p) => p.id === 'bars')
  const count = strip ? Math.min(64, Math.max(8, Math.floor(strip.w / 20))) : tall ? 36 : BANDS
  useEffect(() => {
    const levels = new Float32Array(BANDS)
    let frame = 0
    let last = 0
    const draw = (stamp: number) => {
      frame = requestAnimationFrame(draw)
      const f = follow.current!
      const moment = f.now()
      const c = canvas.current
      if (c) {
        const k = Math.min(devicePixelRatio || 1, 2)
        const w = Math.round(c.clientWidth * k)
        const hh = Math.round(c.clientHeight * k)
        if (c.width !== w || c.height !== hh) Object.assign(c, { width: w, height: hh })
        const g = c.getContext('2d')!
        g.clearRect(0, 0, w, hh)
        g.fillStyle = getComputedStyle(c).color
        if (moment) f.read(moment, levels)
        else levels.fill(0)
        const step = w / count
        for (let i = 0; i < count; i++) {
          let v = 0
          for (let x = Math.floor((i * BANDS) / count); x < Math.max(Math.floor(((i + 1) * BANDS) / count), Math.floor((i * BANDS) / count) + 1); x++) v = Math.max(v, levels[x])
          const y = Math.max(v * hh, 3 * k)
          g.fillRect(i * step + step * 0.14, hh - y, step * 0.72, y)
        }
      }
      if (stamp - last < 100) return
      last = stamp
      const at = moment ?? Date.now() + f.skew
      const s = started ? f.sung(started, at) : null
      const line = s ? s.lines.findLastIndex((l) => l[0] <= s.position + 0.15) : -1
      const elapsed = started ? Math.max(0, Math.floor((at - started) / 1000)) : 0
      setHead((o) => (o.elapsed === elapsed && o.line === line ? o : { elapsed, line }))
      setLines((o) => (o === (s?.lines ?? o) && (s || !o.length) ? o : (s?.lines ?? [])))
    }
    frame = requestAnimationFrame(draw)
    return () => cancelAnimationFrame(frame)
  }, [started, count])

  const enlarge = () => {
    if (big) return document.fullscreenElement ? void document.exitFullscreen() : setBig(false)
    if (ALONE) return setBig(true)
    box.current!.requestFullscreen().catch(() => setBig(true))
  }
  const photo = h.b.background
  const u = tall ? Math.min(size.w / 720, size.h / (pieces ? 1280 : 960)) : Math.min(size.w / 1280, size.h / 720)
  const px = (n: number) => `calc(${n} * var(--u))`
  const length = song?.duration ?? 0
  const elapsed = Math.min(head.elapsed, length)
  const art = <img src={artOf({ ...h, np })} alt="" className="aspect-square shrink-0 object-cover" style={{ width: px(tall ? (sing ? 200 : 440) : sing ? 200 : 392) }} />
  const words = (
    <div className="flex min-w-0 flex-1 flex-col">
      <p className="flex font-medium" style={{ fontSize: px(24) }}>
        {np.online ? <Sign text={onAir(np)} size={24} /> : <span className="truncate">{t('off_air')}</span>}
      </p>
      <div aria-live="polite" style={{ marginTop: px(8) }}>
        <Title text={song?.title || (np.online ? h.name : h.b.offline_message || t('well_be_back_soon'))} most={sing ? 36 : tall ? 54 : 72} least={sing ? 24 : 30} lines={tall ? 2 : 3} />
        {song?.artist && (
          <p className="truncate font-medium" style={{ fontSize: px(sing ? 24 : 32), marginTop: px(10) }}>
            {song.artist}
          </p>
        )}
      </div>
      <div className="mt-auto" style={{ fontSize: px(22), paddingTop: px(16) }}>
        {length > 0 && (
          <div className="num flex items-center" style={{ gap: px(14) }}>
            {clock(elapsed)}
            <span className="flex-1 overflow-hidden bg-current/28" style={{ height: px(6) }}>
              <span className="block h-full bg-current" style={{ width: `${(elapsed / length) * 100}%` }} />
            </span>
            {clock(length)}
          </div>
        )}
        {np.next && !look.hide_next && (
          <p className="truncate opacity-80" style={{ marginTop: px(14) }}>
            {t('next_track_name', { name: np.next.text })}
          </p>
        )}
      </div>
    </div>
  )
  // A shade of the color of the station, away from the text: on a page of the same color it stays a thing of its own.
  const paper = mix(h.x.accent, inkOn(h.x.accent) === '#ffffff' ? '#000000' : '#ffffff', 0.14)
  const bars = photo && luminance(h.x.accent) > 0.12 ? h.x.accent : 'currentColor'
  return (
    <div className="grid gap-4">
      <div
        ref={box}
        role="group"
        aria-label={t('live_video_of_name', { name: h.name })}
        onContextMenu={(e) => e.preventDefault()}
        // It behaves like a video: nothing in it can be selected, copied or dragged away.
        className={cx('relative isolate w-full overflow-hidden select-none [-webkit-touch-callout:none] [&_img]:pointer-events-none', photo ? 'bg-black text-white' : 'text-on-brand', big ? 'h-dvh max-h-none' : look.layouts?.tall || look.layouts?.tall_lyrics ? 'aspect-[9/16] rounded-panel @min-[40rem]:aspect-video' : 'aspect-[3/4] rounded-panel @min-[40rem]:aspect-video', big && !document.fullscreenElement && 'fixed! inset-0 z-50')}
        style={{ '--u': `${u}px`, '--air': redOn(photo ? '#282828' : paper), background: photo ? undefined : paper } as CSSProperties}
      >
        {photo && <img src={here(photo)} alt="" className="absolute inset-0 -z-10 size-full object-cover opacity-33" />}
        {pieces ? (
          <div className="absolute top-1/2 left-1/2 -translate-1/2" style={{ width: px(tall ? 720 : 1280), height: px(tall ? 1280 : 720) }}>
            <Scene
              pieces={pieces}
              d={{
                station: h.name,
                tagline: h.b.tagline,
                address: look.hide_address ? '' : location.host,
                label: np.online ? onAir(np) : '',
                title: song?.title || (np.online ? h.name : h.b.offline_message || t('well_be_back_soon')),
                artist: song?.artist ?? '',
                next: np.next && !look.hide_next ? t('next_track_name', { name: np.next.text }) : '',
                cover: artOf({ ...h, np }),
                logo: h.b.logo && here(h.b.logo),
                elapsed,
                length,
                bars: () => !look.still && <canvas ref={canvas} className="block size-full" style={{ color: bars }} />,
                lyrics: (n) => <Lyrics lines={lines} at={head.line} size={n} />,
              }}
            />
          </div>
        ) : (
        <div className="flex h-full flex-col" style={{ padding: `${px(44)} max(${px(64)}, env(safe-area-inset-right)) 0 max(${px(64)}, env(safe-area-inset-left))` }}>
          <div className="flex items-baseline justify-between" style={{ gap: px(30), marginBottom: px(tall ? 28 : 32), marginTop: big ? 'env(safe-area-inset-top)' : undefined }}>
            <p className="truncate font-bold" style={{ fontSize: px(32) }}>
              {h.name}
            </p>
            {!tall && !look.hide_address && <p className="truncate opacity-80" style={{ fontSize: px(22) }}>{location.host}</p>}
          </div>
          <div className={cx('flex min-h-0 flex-1', tall ? 'flex-col' : sing ? '' : 'items-center')} style={{ gap: px(tall ? 28 : 48), marginBottom: px(tall ? 26 : 32) }}>
            {sing ? (
              <>
                <div className={cx('flex min-w-0', tall ? '' : 'flex-col')} style={{ gap: px(24), width: tall ? undefined : px(380) }}>
                  {art}
                  {words}
                </div>
                <Lyrics lines={lines} at={head.line} />
              </>
            ) : (
              <>
                {art}
                <div className={cx('flex min-w-0', tall && 'min-h-0 flex-1')} style={{ height: tall ? undefined : px(392), flex: tall ? undefined : 1 }}>
                  {words}
                </div>
              </>
            )}
          </div>
          {!look.still && (
            <div style={{ height: px(tall ? 120 : 130), margin: `0 calc(-1 * max(${px(64)}, env(safe-area-inset-right))) 0 calc(-1 * max(${px(64)}, env(safe-area-inset-left)))` }}>
              <canvas ref={canvas} className="block size-full" style={{ color: bars }} />
            </div>
          )}
        </div>
        )}
        {comment && (
          <div role="status" className="absolute" style={{ left: px(tall ? 40 : 64), right: px(tall ? 40 : 64), bottom: px(26), background: photo ? '#fff' : inkOn(h.x.accent), color: photo || inkOn(h.x.accent) === '#ffffff' ? '#14181b' : '#fff', padding: `${px(14)} ${px(28)} ${px(20)}` }}>
            <p className="truncate font-medium opacity-70" style={{ fontSize: px(24) }}>
              {comment.author}
            </p>
            <p className="line-clamp-3 font-bold break-words" style={{ fontSize: px(comment.text.length > 140 ? 26 : 36), lineHeight: 1.16 }}>
              {comment.text}
            </p>
          </div>
        )}
        <button className="absolute top-2 right-2 grid size-11 place-items-center rounded-full bg-black/35 text-white transition hover:bg-black/60" style={{ marginTop: big ? 'env(safe-area-inset-top)' : undefined }} aria-label={big ? t('leave_full_screen') : t('full_screen')} title={big ? t('leave_full_screen') : t('full_screen')} onClick={enlarge}>
          {big ? <Minimize className="size-5" /> : <Maximize className="size-5" />}
        </button>
      </div>
      <div className="flex flex-wrap items-center gap-x-5 gap-y-3">
        {controls && <PlayButton src={h.src} className="border-2 border-current" />}
        {controls === 'all' && (
          <>
            <Volume className="@max-[40rem]:hidden" />
            <PlayerState />
          </>
        )}
        <button className="ml-auto text-sm font-semibold underline underline-offset-4" onClick={onClose}>
          {t('back_to_audio_only')}
        </button>
      </div>
    </div>
  )
}
