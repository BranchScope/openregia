import { useSyncExternalStore } from 'react'
import { here } from './api'

export interface Track {
  url: string
  title: string
  artist: string
  art: string
}
export interface Source {
  id: string
  url: string
  hls?: boolean
}
type State = {
  /** off: fermo. wait: si collega. on: suona. retry: linea caduta, ci riprova da solo. */
  state: 'off' | 'wait' | 'on' | 'retry'
  file: Track | null
  time: number
  length: number
  volume: number
  sleepAt: number | null
  blocked: boolean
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
    /* navigazione privata: si va avanti senza ricordare */
  }
}

/** Lettore unico per diretta e file. La diretta si ricollega da sola quando cade. */
class RadioPlayer {
  private el = new Audio()
  private hls: any = null
  private src: Source | null = null
  private want = false
  private tries = 0
  private timer = 0
  private seen = { t: -1, at: 0 }
  private subs = new Set<() => void>()
  private quiet = 0
  s: State = { state: 'off', file: null, time: 0, length: 0, volume: Number(read('openregia-volume', '0.85')), sleepAt: null, blocked: false }

  constructor() {
    const e = this.el
    e.preload = 'none'
    e.volume = this.s.volume
    e.addEventListener('playing', () => {
      this.tries = 0
      this.seen = { t: -1, at: Date.now() }
      this.set({ state: 'on', blocked: false })
    })
    e.addEventListener('waiting', () => this.want && this.s.state === 'on' && this.set({ state: 'wait' }))
    e.addEventListener('error', () => this.want && !this.hls && this.dropped())
    e.addEventListener('ended', () => (this.s.file ? this.stop() : this.want && this.dropped()))
    e.addEventListener('pause', () => {
      // Pausa chiesta dal sistema (cuffie scollegate, telefonata): una diretta va fermata, non messa in attesa.
      if (this.want && !this.s.file && Date.now() > this.quiet && !e.ended && !e.error) this.stop()
      else if (this.want && this.s.file && Date.now() > this.quiet && !e.ended) this.set({ state: 'off' })
    })
    e.addEventListener('timeupdate', () => this.s.file && this.set({ time: e.currentTime, length: Number.isFinite(e.duration) ? e.duration : 0 }))
    addEventListener('online', () => this.want && this.s.state === 'retry' && this.connect())
    setInterval(() => this.watch(), 2000)
    const ms = navigator.mediaSession
    if (ms) {
      ms.setActionHandler('play', () => (this.s.file ? this.resume() : this.src && this.play(this.src)))
      ms.setActionHandler('pause', () => (this.s.file ? this.el.pause() : this.stop()))
      ms.setActionHandler('stop', () => this.stop())
    }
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
    if (!this.want || this.s.file || this.s.state === 'retry') return
    const t = this.el.currentTime
    if (t !== this.seen.t) this.seen = { t, at: Date.now() }
    else if (Date.now() - this.seen.at > 12_000) this.dropped() // collegato ma muto: si ricomincia
  }
  private dropped() {
    clearTimeout(this.timer)
    this.set({ state: 'retry' })
    this.timer = window.setTimeout(() => this.connect(), Math.min(15_000, 800 * 2 ** this.tries++))
  }
  private clear() {
    this.quiet = Date.now() + 400
    this.hls?.destroy()
    this.hls = null
    this.el.pause()
    this.el.removeAttribute('src') // chiude davvero la connessione, altrimenti la diretta riparte da minuti prima
    this.el.load()
  }
  private async connect() {
    clearTimeout(this.timer)
    const s = this.src
    if (!s || !this.want) return
    this.clear()
    this.seen = { t: -1, at: Date.now() }
    this.set({ state: 'wait' })
    if (s.hls && !this.el.canPlayType('application/vnd.apple.mpegurl')) {
      const { default: Hls } = await import('hls.js/light')
      if (this.src !== s || !this.want) return
      const h = new Hls({ liveSyncDurationCount: 3 })
      h.on(Hls.Events.ERROR, (_: unknown, d: any) => d.fatal && this.hls === h && this.want && this.dropped())
      h.loadSource(s.url)
      h.attachMedia(this.el)
      this.hls = h
    } else this.el.src = s.url + (s.url.includes('?') ? '&' : '?') + 't=' + Date.now()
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
    this.want = true
    this.tries = 0
    this.el.volume = this.s.volume
    this.set({ file: null, time: 0, length: 0 })
    void this.connect()
  }
  /** Cambia qualità senza fermarsi se sta già suonando. */
  source(s: Source) {
    if (this.want && !this.s.file && this.src?.id !== s.id) this.play(s)
    else this.src = s
  }
  playFile(f: Track) {
    if (this.s.file?.url === f.url) return this.s.state === 'on' ? this.el.pause() : this.resume()
    this.want = true
    this.clear()
    clearTimeout(this.timer)
    this.el.src = f.url
    this.el.volume = this.s.volume
    this.set({ file: f, state: 'wait', time: 0, length: 0 })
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
  seek(t: number) {
    if (this.s.file) this.el.currentTime = t
  }
  stop() {
    this.want = false
    clearTimeout(this.timer)
    this.clear()
    this.set({ state: 'off', file: null, sleepAt: null, time: 0, length: 0 })
  }
  volume(v: number) {
    this.el.volume = v
    write('openregia-volume', String(v))
    this.set({ volume: v })
  }
  sleep(min: number) {
    this.set({ sleepAt: min ? Date.now() + min * 60_000 : null })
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
  /** Titolo e copertina sulla schermata di blocco e in auto. */
  info(t: Omit<Track, 'url'>) {
    if (!navigator.mediaSession || typeof MediaMetadata === 'undefined') return
    navigator.mediaSession.metadata = new MediaMetadata({ title: t.title, artist: t.artist, artwork: t.art ? [{ src: new URL(here(t.art), location.href).href }] : [] })
  }
}

let one: RadioPlayer | null = null
export const radio = () => (one ??= new RadioPlayer())
export function useRadio(): [State, RadioPlayer] {
  const r = radio()
  return [useSyncExternalStore(r.subscribe, r.get), r]
}
export const remember = { read, write }
