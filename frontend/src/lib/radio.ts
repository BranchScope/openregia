import { useSyncExternalStore } from 'react'
import { here } from './api'
import { Cast } from './cast'
import type { Sent } from './cast'
import { Chase } from './chase'
import { Feed, canFeed } from './feed'
import { heard } from './heard'
import { base, hasOther, moved, onMove } from './spare'
import type { Chapter } from './types'

interface Track {
  url: string
  title: string
  artist: string
  art: string
  chapters?: Chapter[]
}
export interface Source {
  id: string
  url: string
  hls?: boolean
  /** The pieces of HLS arrive in bits: three seconds behind instead of twelve. */
  low?: boolean
  /** The shortest possible delay, for whoever is in the control room. */
  tight?: boolean
  /** How many seconds behind the live moment it stays, to have something to play when the line drops. */
  aside?: number
  /** A speaker or a TV can open it by itself. */
  plain?: boolean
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
  /** The line is down, and this many seconds are left to play. */
  left: number | null
  /** near: there is a speaker or a TV that can play. on: it is playing. */
  cast: '' | 'near' | 'on'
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

/** How HLS behaves for who stays behind: it takes all there is, and when the line drops it asks again soon and for as long as it takes. */
const patient = (behind: number) => {
  const retry = { maxNumRetry: 3, retryDelayMs: 500, maxRetryDelayMs: 2000 }
  const policy = { default: { maxTimeToFirstByteMs: 5000, maxLoadTimeMs: 15_000, timeoutRetry: retry, errorRetry: retry } }
  return { liveSyncDuration: behind, maxBufferLength: behind * 2, maxMaxBufferLength: behind * 3, playlistLoadPolicy: policy, manifestLoadPolicy: policy, fragLoadPolicy: policy }
}

let sets: boolean | undefined
/** Whether a page can change the volume: on iPhone and iPad only the buttons of the device do. */
export const setsVolume = () => {
  if (sets === undefined) {
    const a = new Audio()
    a.volume = 0.5
    sets = a.volume === 0.5
  }
  return sets
}

/** One player for live streams and files. Live streams reconnect by themselves when they drop. */
class RadioPlayer {
  private el = new Audio()
  private hls: any = null
  private src: Source | null = null
  /** Address of the standby server: used when this one stops answering. */
  standby = ''
  private want = false
  private tries = 0
  private timer = 0
  private seen = { t: -1, at: 0 }
  private got = { end: 0, at: 0 } // up to where the sound has arrived, and when
  private subs = new Set<() => void>()
  private quiet = 0
  private turn = 0 // what is playing now is the work of this connection, and of no other
  private fading = 0
  private low = 1 // what is left of the volume while something is said over it
  private ducking = 0
  private chase: Chase | null = null
  private feed: Feed | null = null
  private native = !canFeed()
  /** What comes next does not arrive: see keepStep. */
  private down = false
  /** Tells the server which connection this is: see heard. */
  private tag = ''
  private asked = '' // the address this sound comes from: see spare.ts
  private hz = 0
  /** Where in the past this connection starts from, in milliseconds. */
  private from: { url: string; at: number } | null = null
  /** What was playing here before the sound went to a speaker or a TV. */
  private home: Source | null = null
  /** What a speaker or a TV can open by itself, among the qualities of the station. */
  plain: Source | undefined
  private cast = new Cast(this.el, () => this.sent())
  s: State = { state: 'off', file: null, time: 0, length: 0, volume: Number(read('openregia-volume', '0.85')), sleepAt: null, blocked: false, past: false, left: null, cast: '' }

  constructor() {
    const e = this.el
    e.preload = 'none'
    e.volume = this.s.volume
    e.addEventListener('playing', () => {
      this.tries = 0
      this.seen = { t: -1, at: Date.now() }
      this.set({ state: 'on', blocked: false })
      if (!this.s.file && this.plain) this.cast.look()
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
      else if (this.want && this.s.file && Date.now() > this.quiet && !e.ended) {
        this.want = false
        this.set({ state: 'off' })
      }
    })
    e.addEventListener('loadedmetadata', () => this.s.file && this.s.time && (e.currentTime = this.s.time)) // it dropped: from where it was
    e.addEventListener('timeupdate', () => this.s.file && !e.paused && heard(this.s.file.url, e.currentTime))
    e.addEventListener('timeupdate', () => this.s.file && Date.now() > this.quiet && this.set({ time: e.currentTime, length: Number.isFinite(e.duration) ? e.duration : 0 }))
    addEventListener('online', () => {
      if (this.want && this.s.state === 'retry') void this.connect()
      else if (this.down) this.hls?.startLoad()
    })
    onMove(() => {
      if (!this.want || this.s.file) return
      if (this.hls && this.el.buffered.length) {
        this.hls.stopLoad() // what was on its way will not come. What is already here plays on
        this.hls.startLoad()
      } else if (this.s.state !== 'on' || this.idle > 2000) void this.connect()
    })
    setInterval(() => this.watch(), 1000)
    setInterval(() => this.s.state === 'on' && this.s.cast !== 'on' && this.chase?.tick(), 500)
    const ms = navigator.mediaSession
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
  /** What plays is a minute behind, on purpose. */
  get aside() {
    return !!this.src?.aside && !this.from && !this.s.file && this.s.state !== 'off'
  }
  /** The moment of the broadcast heard now, when it is not the live one. */
  moment() {
    return this.from ? this.from.at + this.el.currentTime * 1000 : this.aside ? (this.heard()?.at ?? null) : null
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
  /** The station went from 44.1 to 48 kHz, or back. Apple's browsers go on playing at the speed of before, out of tune: they start
   *  again, once nothing of before is left to hear. The others notice by themselves. */
  rate(hz: number) {
    const was = this.hz
    this.hz = hz
    if (!was || was === hz || !('getStartDate' in this.el)) return
    const { turn } = this
    setTimeout(() => this.turn === turn && this.want && !this.s.file && !this.from && void this.connect(), 1000 * (this.src?.aside ? this.src.aside + 10 : this.src?.hls ? 15 : 3))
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
    if (this.s.sleepAt && Date.now() > this.s.sleepAt) return this.fade()
    if (!this.want || this.s.file || this.s.state === 'retry' || this.s.cast === 'on') return // the time of a speaker is its own
    const now = Date.now()
    const { currentTime: time, buffered: b } = this.el
    const end = b.length ? b.end(b.length - 1) : 0
    if (this.src?.aside && this.hls) this.keepStep()
    if (end !== this.got.end) this.got = { end, at: now }
    if (hasOther() && !this.src?.hls && !this.from) {
      if (this.asked !== base() && this.idle > 1500) return void this.connect() // the news of the page noticed first
      if (this.idle > 2500) void moved()
    }
    if (time !== this.seen.t) this.seen = { t: time, at: now }
    else if (this.src?.aside && this.hls && end && now - this.seen.at < 90_000) return // what comes next is still on the server: see keepStep
    // Connected but silent: start again. Before ten seconds without news the browser would send the new request
    // through the same dead line, without even checking it. It may have more of them: the first attempts are short.
    else if (end ? now - this.seen.at > 2000 && now - this.got.at > 9500 : now - this.seen.at > (this.tries && this.tries < 5 ? 5000 : 12_000)) this.dropped()
  }
  /** For how long nothing has come. Some browsers do not say what they have received: then, for how long it has been silent. */
  private get idle() {
    return Date.now() - (this.got.end ? this.got.at : this.seen.at)
  }
  /** After a tunnel longer than what was set aside one is further behind: 2% faster, like a record on a quick turntable, until it
   *  is right again. Nobody hears it, and nothing is skipped. */
  private keepStep() {
    const left = this.down ? this.ahead : null
    const late = this.hls.liveSyncPosition - this.el.currentTime
    const fast = !this.down && late > (this.el.playbackRate > 1 ? 1 : 6)
    this.el.playbackRate = fast ? 1.02 : 1
    if (this.s.left !== left) this.set({ left })
  }
  /** The seconds of sound that are already here, ten by ten. */
  private get ahead() {
    const { currentTime: time, buffered: b } = this.el
    const left = b.length ? b.end(b.length - 1) - time : 0
    return left < 1 ? 0 : Math.ceil(left / 10) * 10
  }
  private dropped() {
    void moved()
    if (this.from) this.from = { ...this.from, at: this.moment()! } // it goes on from here
    clearTimeout(this.timer)
    if (this.s.file && this.tries > 6) { // it is not there any more, or nothing gets through: who listens can try again
      this.want = false
      return this.set({ state: 'off' })
    }
    this.set({ state: 'retry' })
    this.timer = window.setTimeout(() => this.connect(), Math.min(15_000, 800 * 2 ** this.tries++) * (0.75 + Math.random() / 2))
  }
  private clear() {
    this.turn++
    this.el.playbackRate = 1
    this.down = false
    if (this.s.left !== null) this.set({ left: null })
    this.quiet = Date.now() + 400
    const away = this.want && this.cast.on // the new address takes the place of the old one there too
    this.hls?.destroy()
    this.hls = null
    this.chase = null
    this.feed?.close()
    this.feed = null
    if (away) return
    this.el.pause()
    this.el.removeAttribute('src') // really closes the connection, otherwise the live stream would resume from minutes ago
    this.el.load()
  }
  /** After three failed attempts it tries the two servers in turn. */
  private where(url: string) {
    const u = new URL(url, location.href)
    if (base() && /^\/(listen|hls)\//.test(u.pathname)) return base() + u.pathname + u.search
    return this.standby && this.tries >= 3 && this.tries % 2 && /^\/(listen|hls)\//.test(u.pathname) ? this.standby + u.pathname + u.search : url
  }
  private async connect() {
    clearTimeout(this.timer)
    const { src: s, s: { file } } = this
    if (!this.want || (!s && !file)) return
    this.clear()
    this.asked = base()
    if (file) {
      this.set({ state: 'wait' })
      this.el.src = file.url
      return this.start()
    }
    if (!s) return
    this.seen = { t: -1, at: Date.now() }
    this.got = { end: 0, at: 0 }
    this.tag = ''
    this.set({ state: 'wait' })
    if (this.from) {
      this.tag = Date.now().toString(36) + Math.random().toString(36).slice(2, 10)
      this.el.src = `${this.where(this.from.url)}?from=${Math.round(this.from.at)}&tag=${this.tag}`
      return this.start()
    }
    // Chrome plays these lists by itself too, but not in bits, with little aside, and from one address: only Apple's devices do.
    const alone = this.el.canPlayType('application/vnd.apple.mpegurl') && !((s.low || s.aside || hasOther()) && 'MediaSource' in window && !('getStartDate' in this.el))
    if (s.hls && !alone) {
      const { turn } = this
      const { default: Hls } = await import('hls.js/light')
      if (this.turn !== turn || !this.want) return
      if (s.aside) Object.assign(this.el, { preservesPitch: false, webkitPreservesPitch: false }) // to stretch the sound would spoil it
      const how = s.aside ? patient(s.aside) : s.low ? { liveSyncDuration: 2.3, liveMaxLatencyDuration: 8 } : { liveSyncDurationCount: 2 }
      // Every piece is asked where the station answers now: going from one address to the other is not heard.
      const ask = (x: XMLHttpRequest, url: string) => {
        const late = setTimeout(() => void moved(), 1500)
        x.addEventListener('loadend', () => clearTimeout(late))
        x.open('GET', this.where(url))
      }
      const h = new Hls(hasOther() ? { ...how, xhrSetup: ask } : how)
      h.on(Hls.Events.ERROR, (_: unknown, d: any) => {
        if (this.hls !== h || !this.want) return
        if (d.type === Hls.ErrorTypes.NETWORK_ERROR) void moved()
        if (s.aside && d.type === Hls.ErrorTypes.NETWORK_ERROR && this.el.buffered.length) {
          this.down = true
          if (d.fatal) this.timer = window.setTimeout(() => this.hls === h && h.startLoad(), 1000)
        } else if (d.fatal) this.dropped()
      })
      if (s.aside) h.on(Hls.Events.FRAG_LOADED, () => (this.down = false))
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
    this.stay()
    this.set({ file: null, time: 0, length: 0, past: false })
    void this.connect()
  }
  /** Changes quality without stopping if it is already playing. */
  source(s: Source) {
    if (this.home) this.home = s // for when the sound comes back here
    else if (this.want && !this.s.file && !this.from && this.src?.id !== s.id) this.play(s)
    else this.src = s
  }
  /** Opens the list of speakers and TVs. They open the stream by themselves, so a plain one takes the place of what is
   *  playing when that is not. */
  async send(): Promise<Sent> {
    const now = this.src
    if (!now || !this.want) return 'error'
    if (!this.cast.any && !now.plain) {
      if (!this.plain) return 'error'
      this.home = now
      this.src = this.plain
      await this.connect()
      await this.ready()
    }
    const r = await this.cast.ask()
    if (r !== 'ok') this.comeHome()
    return r
  }
  private ready = () =>
    new Promise<void>((done) => {
      const end = () => (clearTimeout(timer), this.el.removeEventListener('loadedmetadata', end), done())
      const timer = setTimeout(end, 4000) // after five seconds a tap is no longer worth anything
      this.el.addEventListener('loadedmetadata', end)
    })
  private sent() {
    const was = this.s.cast
    if (this.cast.on && was !== 'on') this.quiet = Date.now() + 3000 // what stops here goes on there
    this.set({ cast: this.cast.on ? 'on' : this.cast.near ? 'near' : '' })
    if (was !== 'on' || this.cast.on) return
    if (!this.want) this.cast.rest()
    else if (!this.comeHome() && !this.s.file) void this.connect() // from where the radio is now, not from where it was left
  }
  /** Plays here again what was playing before. */
  private comeHome() {
    const s = this.home
    this.home = null
    if (s && this.want && !this.s.file) this.play(s)
    return !!s
  }
  /** With from, it starts there, in seconds. Without, the second time it pauses. */
  playFile(f: Track, from?: number) {
    if (this.s.file?.url === f.url) {
      if (from !== undefined) this.el.currentTime = from
      else if (this.s.state === 'on') return this.el.pause()
      return this.resume()
    }
    this.want = true
    this.from = null
    this.tries = 0
    this.clear()
    clearTimeout(this.timer)
    this.el.src = f.url
    this.stay()
    this.set({ file: f, state: 'wait', time: from ?? 0, length: 0, past: false })
    this.info(f)
    this.start()
  }
  private resume() {
    this.want = true
    this.tries = 0
    if (this.el.error) void this.connect()
    else this.start()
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
    this.home = null
    this.stay()
    this.set({ state: 'off', file: null, sleepAt: null, time: 0, length: 0, past: false })
    this.cast.rest()
  }
  volume(v: number) {
    this.el.volume = v * this.low
    write('openregia-volume', String(v))
    this.set({ volume: v })
  }
  sleep(min: number) {
    this.stay()
    this.set({ sleepAt: min ? Date.now() + min * 60_000 : null })
  }
  private fade() {
    this.set({ sleepAt: null })
    let k = 20
    this.fading = window.setInterval(() => {
      if (--k) this.el.volume = (this.s.volume * k) / 20
      else this.stop()
    }, 250)
  }
  /** It was going away: it stays. */
  private stay() {
    clearInterval(this.fading)
    this.el.volume = this.s.volume * this.low
  }
  /** Lowers what plays to a part of its volume in some milliseconds, or brings it back with 1. Where a page cannot, it goes silent. */
  duck(to: number, ms: number) {
    clearInterval(this.ducking)
    if (!setsVolume()) return void (this.el.muted = to < 1)
    const from = this.low
    const began = performance.now()
    const step = () => {
      const k = ms ? Math.min(1, (performance.now() - began) / ms) : 1
      this.low = from + (to - from) * k
      this.el.volume = this.s.volume * this.low
      if (k === 1) clearInterval(this.ducking)
    }
    this.ducking = window.setInterval(step, 25)
    step()
  }
  /** Title and cover on the lock screen and in the car. */
  info(info: Omit<Track, 'url'>) {
    if (!navigator.mediaSession || typeof MediaMetadata === 'undefined') return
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
