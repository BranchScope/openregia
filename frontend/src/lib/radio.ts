import { useSyncExternalStore } from 'react'
import { here } from './api'
import { Chase } from './chase'
import { Feed, canFeed } from './feed'
import { Phone, app } from './phone'

interface Track {
  url: string
  title: string
  artist: string
  art: string
}
export interface Source {
  id: string
  url: string
  hls?: boolean
  /** The pieces of HLS arrive in bits: three seconds behind instead of twelve. */
  low?: boolean
  /** The shortest possible delay, for whoever is in the control room. */
  tight?: boolean
}
type State = {
  /** off: stopped. wait: connecting. on: playing. retry: the line dropped, trying again by itself. */
  state: 'off' | 'wait' | 'on' | 'retry'
  file: Track | null
  time: number
  length: number
  volume: number
  sleepAt: number | null
  blocked: boolean
  /** Listening to a moment that has already gone by. */
  past: boolean
}
const read = (k: string, d: string) => {
  try {
    return localStorage.getItem(k) ?? d
  } catch {
    return d
  }
}
const write = (k: string, v: string) => {
  try {
    localStorage.setItem(k, v)
  } catch {
    /* private browsing: carry on without remembering */
  }
}

/** One player for live streams and files. Live streams reconnect by themselves when they drop. */
class RadioPlayer {
  private phone = app && new Phone((o) => {
    this.want = true
    this.from = null
    this.set({ file: o.live ? null : { url: o.url, title: o.title ?? '', artist: o.artist ?? '', art: o.art ?? '' }, past: false })
  })
  private el = (this.phone as unknown as HTMLAudioElement) ?? new Audio()
  private hls: any = null
  private src: Source | null = null
  /** Address of the standby server: used when this one stops answering. */
  standby = ''
  private want = false
  private tries = 0
  private timer = 0
  private seen = { t: -1, at: 0 }
  private subs = new Set<() => void>()
  private quiet = 0
  private chase: Chase | null = null
  private feed: Feed | null = null
  private native = !canFeed() || !!app
  /** Tells the server which connection this is: see heard. */
  private tag = ''
  /** Where in the past this connection starts from, in milliseconds. */
  private from: { url: string; at: number } | null = null
  s: State = { state: 'off', file: null, time: 0, length: 0, volume: Number(read('openregia-volume', '0.85')), sleepAt: null, blocked: false, past: false }

  constructor() {
    const e = this.el
    e.preload = 'none'
    e.volume = this.s.volume
    e.addEventListener('playing', () => {
      this.tries = 0
      this.seen = { t: -1, at: Date.now() }
      this.set({ state: 'on', blocked: false })
    })
    e.addEventListener('waiting', () => {
      if (!this.want || this.s.state !== 'on') return
      this.chase?.stalled()
      this.set({ state: 'wait' })
    })
    e.addEventListener('error', () => this.want && !this.hls && !this.feed && this.dropped())
    e.addEventListener('ended', () => (this.s.file ? this.stop() : this.want && this.dropped()))
    e.addEventListener('pause', () => {
      // Pause requested by the system (headphones unplugged, phone call): a live stream has to be stopped, not put on hold.
      if (this.want && !this.s.file && Date.now() > this.quiet && !e.ended && !e.error) this.stop()
      else if (this.want && this.s.file && Date.now() > this.quiet && !e.ended) this.set({ state: 'off' })
    })
    e.addEventListener('timeupdate', () => this.s.file && this.set({ time: e.currentTime, length: Number.isFinite(e.duration) ? e.duration : 0 }))
    addEventListener('online', () => this.want && this.s.state === 'retry' && this.connect())
    setInterval(() => this.watch(), 2000)
    setInterval(() => this.s.state === 'on' && this.chase?.tick(), 500)
    const ms = this.phone ? undefined : navigator.mediaSession
    if (ms) {
      ms.setActionHandler('play', () => (this.s.file ? this.resume() : this.src && this.play(this.src)))
      ms.setActionHandler('pause', () => (this.s.file ? this.el.pause() : this.stop()))
      ms.setActionHandler('stop', () => this.stop())
    }
  }
  /** How far into this connection the live stream is, and roughly how many seconds behind the studio. */
  heard(): { tag: string; time: number; behind: number; at?: number } | null {
    if (this.s.state !== 'on' || this.s.file) return null
    const { currentTime: time, buffered: b, seekable: k } = this.el
    if (this.from) return { tag: this.tag, time, behind: 0 } // the moment comes from the tag
    const at = this.hls ? (this.hls.playingDate as Date | null) : this.src?.hls && (this.el as any).getStartDate?.()
    const date = at ? +at + (this.hls ? 0 : time * 1000) : NaN // it is written in the playlist
    if (date > 1e12) return { tag: '', time, behind: 0, at: date }
    const end = this.hls ? (this.hls.liveSyncPosition ?? time) : this.src?.hls && k.length ? k.end(k.length - 1) : b.length ? b.end(b.length - 1) : time
    return { tag: this.tag, time, behind: Math.max(0, Math.min(30, end - time)) + (this.src?.hls ? 6 : 0.5) }
  }
  /** The moment of the broadcast heard now, when it is not the live one. */
  moment() {
    return this.from && this.from.at + this.el.currentTime * 1000
  }
  /** Goes back to a moment of the broadcast. */
  back(url: string, at: number) {
    if (!this.src) return
    this.want = true
    this.tries = 0
    clearTimeout(this.timer)
    this.from = { url, at }
    this.set({ file: null, time: 0, length: 0, past: true })
    void this.connect()
  }
  subscribe = (f: () => void) => {
    this.subs.add(f)
    return () => void this.subs.delete(f)
  }
  get = () => this.s
  private set(p: Partial<State>) {
    this.s = { ...this.s, ...p }
    this.subs.forEach((f) => f())
  }
  private watch() {
    if (this.phone) return // it looks after itself, also when this page is asleep
    if (this.s.sleepAt && Date.now() > this.s.sleepAt) return this.fade()
    if (!this.want || this.s.file || this.s.state === 'retry') return
    const time = this.el.currentTime
    if (time !== this.seen.t) this.seen = { t: time, at: Date.now() }
    else if (Date.now() - this.seen.at > 12_000) this.dropped() // connected but silent: start again
  }
  private dropped() {
    if (this.from) this.from = { ...this.from, at: this.moment()! } // it goes on from here
    clearTimeout(this.timer)
    this.set({ state: 'retry' })
    this.timer = window.setTimeout(() => this.connect(), Math.min(15_000, 800 * 2 ** this.tries++) * (0.75 + Math.random() / 2))
  }
  private clear() {
    this.quiet = Date.now() + 400
    this.hls?.destroy()
    this.hls = null
    this.chase = null
    this.feed?.close()
    this.feed = null
    this.el.pause()
    this.el.removeAttribute('src') // really closes the connection, otherwise the live stream would resume from minutes ago
    this.el.load()
  }
  /** After three failed attempts it tries the two servers in turn. */
  private where(url: string) {
    const u = new URL(url, location.href)
    return this.standby && this.tries >= 3 && this.tries % 2 && /^\/(listen|hls)\//.test(u.pathname) ? this.standby + u.pathname + u.search : url
  }
  private async connect() {
    clearTimeout(this.timer)
    const s = this.src
    if (!s || !this.want) return
    this.clear()
    this.seen = { t: -1, at: Date.now() }
    this.tag = ''
    this.set({ state: 'wait' })
    if (this.from) {
      this.tag = Date.now().toString(36) + Math.random().toString(36).slice(2, 10)
      this.el.src = `${this.where(this.from.url)}?from=${Math.round(this.from.at)}&tag=${this.tag}`
      return this.start()
    }
    // Chrome plays these lists by itself too, but not in bits: only Apple's devices do.
    const alone = this.el.canPlayType('application/vnd.apple.mpegurl') && !(s.low && 'MediaSource' in window && !('getStartDate' in this.el))
    if (s.hls && !alone && !this.phone) {
      const { default: Hls } = await import('hls.js/light')
      if (this.src !== s || !this.want) return
      const h = new Hls(s.low ? { liveSyncDuration: 2.3, liveMaxLatencyDuration: 8 } : { liveSyncDurationCount: 2 })
      h.on(Hls.Events.ERROR, (_: unknown, d: any) => d.fatal && this.hls === h && this.want && this.dropped())
      h.loadSource(this.where(s.url))
      h.attachMedia(this.el)
      this.hls = h
    } else {
      const at = this.where(s.url)
      this.tag = Date.now().toString(36) + Math.random().toString(36).slice(2, 10) // always new, so nothing comes from a cache
      const url = `${at}${at.includes('?') ? '&' : '?'}${s.tight ? 'burst=0.5&' : ''}tag=${this.tag}`
      if (s.tight && !this.native)
        this.feed = new Feed(this.el, url, (native) => {
          this.native ||= native
          if (this.want) native ? void this.connect() : this.dropped()
        })
      else this.el.src = url
      this.chase = new Chase(this.el, !!s.tight, () => void this.connect())
    }
    this.start()
  }
  private start() {
    if (this.phone) this.phone.standby = this.standby
    this.el.play().catch((e) => {
      if (e.name !== 'NotAllowedError') return
      this.want = false
      this.clear()
      this.set({ state: 'off', blocked: true })
    })
  }
  play(s: Source) {
    this.src = s
    this.from = null
    this.want = true
    this.tries = 0
    this.el.volume = this.s.volume
    this.set({ file: null, time: 0, length: 0, past: false })
    void this.connect()
  }
  /** Changes quality without stopping if it is already playing. */
  source(s: Source) {
    if (this.want && !this.s.file && !this.from && this.src?.id !== s.id) this.play(s)
    else this.src = s
  }
  playFile(f: Track) {
    if (this.s.file?.url === f.url) return this.s.state === 'on' ? this.el.pause() : this.resume()
    this.want = true
    this.from = null
    this.clear()
    clearTimeout(this.timer)
    this.el.src = f.url
    this.el.volume = this.s.volume
    this.set({ file: f, state: 'wait', time: 0, length: 0, past: false })
    this.info(f)
    this.start()
  }
  private resume() {
    this.want = true
    this.start()
  }
  toggleFile() {
    if (this.s.state === 'on') this.el.pause()
    else this.resume()
  }
  seek(time: number) {
    if (this.s.file) this.el.currentTime = time
  }
  stop() {
    this.want = false
    this.from = null
    clearTimeout(this.timer)
    this.clear()
    this.set({ state: 'off', file: null, sleepAt: null, time: 0, length: 0, past: false })
  }
  volume(v: number) {
    this.el.volume = v
    write('openregia-volume', String(v))
    this.set({ volume: v })
  }
  sleep(min: number) {
    this.set({ sleepAt: min ? Date.now() + min * 60_000 : null })
    this.phone?.sleep(this.s.sleepAt)
  }
  private fade() {
    const v = this.s.volume
    this.set({ sleepAt: null })
    let k = 20
    const id = setInterval(() => {
      this.el.volume = Math.max(0, (v * --k) / 20)
      if (k > 0) return
      clearInterval(id)
      this.stop()
      this.el.volume = v
    }, 250)
  }
  /** Title and cover on the lock screen and in the car. */
  info(info: Omit<Track, 'url'>) {
    if (this.phone) this.phone.about = { title: info.title, artist: info.artist, art: info.art }
    if (this.phone || !navigator.mediaSession || typeof MediaMetadata === 'undefined') return
    navigator.mediaSession.metadata = new MediaMetadata({ title: info.title, artist: info.artist, artwork: info.art ? [{ src: new URL(here(info.art), location.href).href }] : [] })
  }
}

let one: RadioPlayer | null = null
export const radio = () => (one ??= new RadioPlayer())
export function useRadio(): [State, RadioPlayer] {
  const r = radio()
  return [useSyncExternalStore(r.subscribe, r.get), r]
}
export const remember = { read, write }
