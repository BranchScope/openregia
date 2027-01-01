import { Maximize, Minimize } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { api, here } from '@/lib/api'
import { useAwake } from '@/lib/awake'
import { listen } from '@/lib/events'
import { t } from '@/lib/i18n'
import { noCover } from '@/lib/places'
import type { Rect } from '@/lib/places'
import { radio } from '@/lib/radio'
import type { NowPlaying, Piece } from '@/lib/types'
import { cx } from '@/ui'
import { Board, boardHeight } from './match'
import type { BoardView } from './match'
import { inkOn, luminance, mix, redOn } from './color'
import { onAir } from './data'
import { Film, films } from './film'
import type { Turn } from './film'
import { PlayButton, PlayerState, Volume, artOf } from './player'
import type { Hero } from './player'
import { BAND, CANVAS, Scene, band } from './scene'

const STEP = 2000 / 15 // milliseconds between two measures of the bars
const HEIGHTS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_' // from 0 to 63

/** Where a track was at one moment of the broadcast, and its lyrics. */
interface Song {
  started: number
  at: number
  position: number
  lyrics: [number, string][]
}
/** The heights of the bars, one measure after the other. */
interface Bars {
  at: number
  count: number // bars in each measure
  data: number[]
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
    if (h.at) return h.at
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
  addBars(x: { at: number; count: number; bars: string }) {
    this.bars.push({ at: x.at, count: x.count, data: Array.from(x.bars, (c) => HEIGHTS.indexOf(c) / 63) })
    while (this.bars.length > 60) this.bars.shift()
  }
  addSong(s: Song) {
    this.songs = [...this.songs.slice(-3), s]
  }
  /** The bars at a moment, between one measure and the next, as many as there is room for. */
  read(moment: number, out: Float32Array) {
    const i = this.bars.findLastIndex((x) => x.at <= moment)
    out.fill(0)
    if (i < 0) return
    const a = this.bars[i]
    const b = this.bars[i + 1]
    const k = (moment - a.at) / STEP
    const n = Math.floor(k)
    const length = a.data.length / a.count
    const at = (m: number, x: number) => (m < length ? a.data[m * a.count + x] : b?.count === a.count ? b.data[x] : 0)
    if (n >= length) return
    for (let y = 0; y < out.length; y++) {
      const first = Math.floor((y * a.count) / out.length)
      for (let x = first; x < Math.max(Math.floor(((y + 1) * a.count) / out.length), first + 1); x++) out[y] = Math.max(out[y], at(n, x) + (at(n + 1, x) - at(n, x)) * (k - n))
    }
  }
  /** The lyrics of a track, and how far it is into them. */
  sung(started: number, moment: number): { lines: Song['lyrics']; position: number } | null {
    const s = this.songs.filter((x) => Math.abs(x.started - started) < 1500).at(-1)
    return s?.lyrics.length ? { lines: s.lyrics, position: s.position + (moment - s.at) / 1000 } : null
  }
}

function Lyrics({ lines, at, size = 44 }: { lines: Song['lyrics']; at: number; size?: number }) {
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

/** What stays the same from one track to the next: as the station arranged it. */
interface Look {
  layouts: Record<string, Piece[]>
  still: boolean
  hide_next: boolean
  hide_address: boolean
  name: string
  tagline: string
}

const barsOf = (list?: Piece[]) => {
  const p = list?.find((x) => x.id === 'bars')
  return p ? Math.min(64, Math.max(8, Math.floor(p.w / 20))) : 0
}

const ALONE = !document.documentElement.requestFullscreen // iPhones cannot enlarge a part of the page: it covers the rest instead

/** The live video of the station, drawn here over the sound of the radio: the server sends numbers, and the camera of the
 * host while there is one.
 * Controls: the ones the look of the page puts away while the video is there. */
export function Stage({ h, controls, onClose }: { h: Hero; controls?: 'all' | 'play'; onClose: () => void }) {
  const box = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const follow = useRef<Follower>(null)
  follow.current ??= new Follower(h.short)
  follow.current.skew = h.skew
  const lens = useRef<HTMLCanvasElement>(null)
  const faces = useRef<HTMLCanvasElement>(null)
  const cover = useRef<Rect>([0, 0, 1, 1]) // where it is in the video
  const reels = useRef<Film[]>([])
  const [look, setLook] = useState<Look | null>(null)
  const [filmed, setFilmed] = useState(false) // the camera takes the whole video right now
  const [bare, setBare] = useState(false) // and nothing is written over it
  const [able, setAble] = useState(films.ok)
  const [seen, setSeen] = useState(!document.hidden)
  const [size, setSize] = useState({ w: 0, h: 0 })
  const [big, setBig] = useState(false)
  const [np, setNp] = useState<NowPlaying>(h.np)
  const [head, setHead] = useState({ elapsed: 0, line: -1 }) // what changes with the time
  const [lines, setLines] = useState<Song['lyrics']>([])
  const [comment, setComment] = useState<{ author: string; text: string } | null>(null)
  const [poll, setPoll] = useState<PollView | null>(null)
  const [goal, setGoal] = useState<GoalView | null>(null)
  const [board, setBoard] = useState<BoardView | null>(null)
  const boards = useRef<number[]>([]) // results on their way

  const tall = size.h > size.w
  const corner = filmed && !tall // over a camera that fills the picture
  const lift = corner ? 0 : boardHeight(board)
  useEffect(() => {
    const f = () => setSeen(!document.hidden)
    document.addEventListener('visibilitychange', f)
    return () => document.removeEventListener('visibilitychange', f)
  }, [])
  useEffect(() => {
    if (!seen || !size.w) return // nothing is asked to the server while nobody can see it
    const f = follow.current!
    const stop = listen(`/public/${h.short}/stage?shape=${tall ? 'tall' : 'wide'}${able ? '' : '&whole=1'}`, {
      look: setLook,
      bars: (x) => f.addBars(x),
      song: (x: Song) => f.addSong(x),
      comment: setComment,
      poll: setPoll,
      goal: setGoal,
      match: (x: BoardView | null) => { // nobody wants to read of a goal before they see it
        const heard = f.now()
        boards.current.push(window.setTimeout(() => setBoard(x), heard ? Math.max(0, Math.min(Date.now() + f.skew - heard, 30_000)) : 0))
      },
      camera: (x: { id: number }) => {
        if (films.ok && !reels.current.some((y) => y.id === x.id)) reels.current.push(new Film(h.short, x.id, () => f.now() ?? Date.now() + f.skew - 8000, () => setAble(false)))
      },
    })
    return () => {
      stop()
      boards.current.splice(0).forEach(clearTimeout)
      for (const x of reels.current.splice(0)) x.close()
      setFilmed(false)
    }
  }, [h.short, seen, tall, able, !size.w])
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
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setBig(false)
    addEventListener('keydown', esc)
    document.documentElement.style.overflow = 'hidden'
    return () => {
      removeEventListener('keydown', esc)
      document.documentElement.style.overflow = ''
    }
  }, [big])
  useAwake(big)

  const pieces = look?.layouts[(tall ? 'tall' : 'wide') + (lines.length && !filmed ? '_lyrics' : '')]
  const song = np.now
  const started = song?.started_at ? Date.parse(song.started_at) : 0
  const count = barsOf(pieces)
  useEffect(() => {
    if (!seen) return
    const levels = new Float32Array(count)
    let frame = 0
    let last = 0
    let bar = 0
    let ink = ''
    let inked = 0
    let flat = false // nothing plays: the bars are down and stay so
    const draw = (stamp: number) => {
      frame = requestAnimationFrame(draw)
      const f = follow.current!
      const moment = f.now()
      if (reels.current.length && lens.current && faces.current) {
        const at = moment ?? 0
        const e = faces.current
        const k = Math.min(devicePixelRatio || 1, 1920 / Math.max(e.clientWidth, e.clientHeight, 1))
        const [w, hh] = [Math.round(e.clientWidth * k), Math.round(e.clientHeight * k)]
        if (e.width !== w || e.height !== hh) Object.assign(e, { width: w, height: hh })
        let turn: Turn | null = null
        for (const x of reels.current)
          turn ??= x.draw(at, lens.current, e, (y, cut) => {
            const r = cut[tall ? 'tall' : 'wide']
            const c = cover.current
            return y.spot === 'cover' ? [c[0] + r[0] * c[2], c[1] + r[1] * c[3], r[2] * c[2], r[3] * c[3]] : r
          })
        lens.current.style.opacity = turn && !turn.spot ? '1' : '0'
        e.style.opacity = turn?.spot ? '1' : '0'
        setFilmed(!!turn && !turn.spot)
        setBare(!!turn?.bare)
        const [old] = reels.current
        if (old.ended(at)) reels.current.splice(0, 1)[0].close()
      }
      const c = canvas.current
      if (c && stamp - bar > 30) { // the screen may be faster, the eye is not
        bar = stamp
        const k = Math.min(devicePixelRatio || 1, 2)
        const w = Math.round(c.clientWidth * k)
        const hh = Math.round(c.clientHeight * k)
        const g = c.getContext('2d')!
        const same = c.width === w && c.height === hh
        if (!same) Object.assign(c, { width: w, height: hh })
        if (moment || !flat || !same || stamp - inked > 1000) {
          if (!ink || stamp - inked > 1000) {
            ink = getComputedStyle(c).color
            inked = stamp
          }
          if (moment) f.read(moment, levels)
          else levels.fill(0)
          flat = !moment
          g.clearRect(0, 0, w, hh)
          g.fillStyle = ink
          const step = w / count
          for (let i = 0; i < count; i++) {
            const y = Math.max(levels[i] * hh, 3 * k)
            g.fillRect(i * step + step * 0.14, hh - y, step * 0.72, y)
          }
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
  }, [started, count, seen, tall])

  const enlarge = () => {
    if (big) return document.fullscreenElement ? void document.exitFullscreen() : setBig(false)
    if (ALONE) return setBig(true)
    box.current!.requestFullscreen().catch(() => setBig(true))
  }
  const photo = h.b.background
  const area = CANVAS[tall ? 'tall' : 'wide']
  const u = Math.min(size.w / area.w, size.h / area.h)
  const px = (n: number) => `calc(${n} * var(--u))`
  const length = song?.duration ?? 0
  const elapsed = Math.min(head.elapsed, length)
  const title = song?.title || (np.online ? h.name : h.b.offline_message || t('well_be_back_soon'))
  // The camera takes the whole picture, or goes across a vertical one where the cover is.
  const art = pieces?.find((p) => p.id === 'cover')
  cover.current = art ? [art.x / area.w, art.y / area.h, art.w / area.w, art.h / area.h] : noCover(tall ? 'tall' : 'wide')
  const place = tall ? { top: px(band(art)), height: px(BAND) } : { top: 0, height: '100%' }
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
        className={cx('relative isolate w-full overflow-hidden select-none [-webkit-touch-callout:none] [&_img]:pointer-events-none', photo ? 'bg-black text-white' : 'text-on-brand', big ? 'h-dvh max-h-none' : 'aspect-[9/16] rounded-panel @min-[40rem]:aspect-video', big && !document.fullscreenElement && 'fixed! inset-0 z-50')}
        style={{ '--u': `${u}px`, '--air': redOn(photo ? '#282828' : paper), background: photo ? undefined : paper } as CSSProperties}
      >
        {photo && <img src={here(photo)} alt="" className="absolute inset-0 -z-10 size-full object-cover opacity-33" />}
        <div className="absolute top-1/2 left-1/2 -translate-1/2" style={{ width: px(area.w), height: px(area.h) }}>
          {look && pieces && (
            <Scene
              pieces={standing(standing(pieces, tall, corner ? 0 : boardHeight(board)), tall, goal && !poll && !comment ? STRIP[tall ? 'tall' : 'wide'].height : 0, lift)}
              d={{
                station: look.name,
                tagline: look.tagline,
                address: look.hide_address ? '' : location.host,
                label: np.online ? onAir(np) : '',
                title,
                artist: song?.artist ?? '',
                next: np.next && !look.hide_next && !poll ? t('next_track_name', { name: np.next.text }) : '',
                cover: artOf({ ...h, np }),
                logo: h.b.logo && here(h.b.logo),
                elapsed,
                length,
                bars: () => !look.still && <canvas ref={canvas} className="block size-full" style={{ color: bars }} />,
                lyrics: (n) => <Lyrics lines={lines} at={head.line} size={n} />,
              }}
            />
          )}
          <canvas ref={lens} className="absolute inset-x-0 w-full opacity-0 transition-opacity duration-300" style={place} />
          <canvas ref={faces} className="absolute inset-0 size-full opacity-0 transition-opacity duration-300" />
          {filmed && !bare && !tall && head.elapsed < 9 && ( // who it is, for the first seconds
            <div className="absolute font-bold" style={{ left: '5%', bottom: '8%', maxWidth: '75%', background: h.x.accent, color: inkOn(h.x.accent), padding: `${px(12)} ${px(24)}` }}>
              <p className="truncate" style={{ fontSize: px(30) }}>{title}</p>
              {song?.artist && <p className="truncate font-medium" style={{ fontSize: px(24) }}>{song.artist}</p>}
            </div>
          )}
        </div>
        {comment && (
          <div role="status" className="absolute" style={{ left: px(tall ? 40 : 64), right: px(tall ? 40 : 64), bottom: px(26 + (tall ? 0 : lift)), background: photo ? '#fff' : inkOn(h.x.accent), color: photo || inkOn(h.x.accent) === '#ffffff' ? '#14181b' : '#fff', padding: `${px(14)} ${px(28)} ${px(20)}` }}>
            <p className="truncate font-medium opacity-70" style={{ fontSize: px(24) }}>
              {comment.author}
            </p>
            <p className="line-clamp-3 font-bold break-words" style={{ fontSize: px(comment.text.length > 140 ? 26 : 36), lineHeight: 1.16 }}>
              {comment.text}
            </p>
          </div>
        )}
        {board && <Board b={board} corner={corner} tall={tall} px={px} back={photo ? '#fff' : inkOn(h.x.accent)} ink={photo || inkOn(h.x.accent) === '#ffffff' ? '#14181b' : '#fff'} now={() => follow.current?.now() ?? Date.now() + (follow.current?.skew ?? 0)} top={`calc(${size.h / 2}px + ${STRIP.tall.top - CANVAS.tall.h / 2} * var(--u))`} />}
        {goal && !poll && !comment && <GoalStrip g={goal} tall={tall} lift={lift} px={px} back={photo ? '#fff' : inkOn(h.x.accent)} ink={photo || inkOn(h.x.accent) === '#ffffff' ? '#14181b' : '#fff'} middle={size.h / 2} />}
        {poll && !comment && <PollCard p={poll} tall={tall} lift={tall ? 0 : lift} px={px} back={photo ? '#fff' : inkOn(h.x.accent)} ink={photo || inkOn(h.x.accent) === '#ffffff' ? '#14181b' : '#fff'} />}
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

interface GoalView {
  title: string
  left: string
  sum: string
  share: number
}
// Where the goal goes, as in newGoal in backend/internal/video/notes.go: under the bars, or over them when the video stands up.
const STRIP = { wide: { top: 664, height: 56 }, tall: { top: 1092, height: 60 } }
/** The bars make room for the goal, and for the result of a match. lift: what is already under it. */
function standing(pieces: Piece[], tall: boolean, height: number, lift = 0) {
  if (!height) return pieces
  const r = tall ? { top: STRIP.tall.top + lift, height } : { top: CANVAS.wide.h - lift - height, height }
  return pieces.map((p) => {
    if (p.id !== 'bars' || p.y >= r.top + r.height || p.y + p.h <= r.top) return p
    const y = r.top + r.height < p.y + p.h ? r.top + r.height : p.y
    return { ...p, y, h: Math.max(0, (r.top + r.height < p.y + p.h ? p.y + p.h : r.top) - y) }
  })
}
function GoalStrip({ g, tall, lift, px, back, ink, middle }: { g: GoalView; tall: boolean; lift: number; px: (n: number) => string; back: string; ink: string; middle: number }) {
  const r = STRIP[tall ? 'tall' : 'wide']
  const shade = `color-mix(in srgb, ${ink} 24%, ${back})`
  return (
    <div role="status" className="absolute inset-x-0 flex items-center font-bold" style={{ top: `calc(${middle}px + ${r.top + (tall ? lift : -lift) - CANVAS[tall ? 'tall' : 'wide'].h / 2} * var(--u))`, height: px(r.height), padding: `0 ${px(64)}`, gap: px(28), color: ink, background: `linear-gradient(${shade} 0 0) 0 0 / ${g.share * 100}% 100% no-repeat ${back}`, transition: 'background-size .6s' }}>
      <span className="min-w-0 flex-1 truncate" style={{ fontSize: px(26) }}>
        {g.title}
      </span>
      {!tall && (
        <span className="num shrink-0 font-medium opacity-75" style={{ fontSize: px(22) }}>
          {g.sum}
        </span>
      )}
      <span className="num shrink-0" style={{ fontSize: px(26) }}>
        {g.left}
      </span>
    </div>
  )
}

interface PollView {
  label: string
  rows: { title: string; artist: string; share: number; votes: number }[]
  winner: number
}
/** The vote for the next track, where a comment would go: see newPoll in backend/internal/video/scene.go. */
function PollCard({ p, tall, lift, px, back, ink }: { p: PollView; tall: boolean; lift: number; px: (n: number) => string; back: string; ink: string }) {
  const shade = (n: number) => `color-mix(in srgb, ${ink} ${n}%, ${back})`
  return (
    <div role="status" className="absolute" style={{ left: px(tall ? 40 : 64), right: px(tall ? 40 : 64), bottom: px(26 + lift), background: back, color: ink, padding: `${px(12)} ${px(24)} ${px(20)}` }}>
      <p className="truncate font-bold opacity-80" style={{ fontSize: px(24), lineHeight: 1.4 }}>
        {p.label}
      </p>
      <ol className="grid" style={{ gridTemplateColumns: tall ? undefined : `repeat(${p.rows.length}, minmax(0, 1fr))`, gap: px(14), marginTop: px(8) }}>
        {p.rows.map((r, i) => (
          <li key={i} className="flex items-center" style={{ gap: px(16), height: px(84), padding: `0 ${px(16)}`, background: `linear-gradient(${shade(p.winner === i ? 45 : p.winner >= 0 ? 16 : 30)} 0 0) 0 0 / ${r.share * 100}% 100% no-repeat ${shade(12)}`, transition: 'background-size .6s' }}>
            <span className="font-bold" style={{ fontSize: px(24) }}>
              {i + 1}
            </span>
            <span className="min-w-0 flex-1" style={{ lineHeight: 1.2 }}>
              <span className="block truncate font-bold" style={{ fontSize: px(26) }}>
                {r.title}
              </span>
              <span className="block truncate font-medium opacity-75" style={{ fontSize: px(22) }}>
                {r.artist}
              </span>
            </span>
            <span className="num font-bold" style={{ fontSize: px(24) }}>
              {r.votes}
            </span>
          </li>
        ))}
      </ol>
    </div>
  )
}
