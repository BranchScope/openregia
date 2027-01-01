// A live show over a line that drops. Its recording leaves in numbered pieces, and each stays here (on the disk of the phone,
// too) until the server says that it has arrived: after a drop it goes on from the one that is missing. See core.Line.

import { Roads, framed } from './roads'

export interface Piece {
  n: number
  begins: boolean // a new recording starts here
  data: ArrayBuffer
}
interface Show {
  id: string
  url: string
  user: string
  at: number
}
/** What the desk shows of the line. */
export interface LineView {
  /** The server hears us. */
  on: boolean
  /** Listeners hear us. */
  air: boolean
  /** Seconds of the show that are still here. */
  waiting: number
  /** With two networks at once: how many are bringing the show. */
  networks?: number
}
export const PIECE = 250 // ms
const SILENT = 6000 // without a word from the server for so long, the connection is dead even if it looks alive

// ---------------------------------------------------------------- what stays on the disk
let opened: Promise<IDBDatabase> | undefined
const base = () =>
  (opened ??= new Promise<IDBDatabase>((ok, no) => {
    const r = indexedDB.open('openregia-shows', 1)
    r.onupgradeneeded = () => {
      r.result.createObjectStore('shows', { keyPath: 'id' })
      r.result.createObjectStore('pieces', { keyPath: ['id', 'n'] })
    }
    r.onsuccess = () => ok(r.result)
    r.onerror = () => no(r.error)
  }))
const all = (id: string, to = Infinity) => IDBKeyRange.bound([id, 0], [id, to])
async function store<T>(name: 'shows' | 'pieces', mode: IDBTransactionMode, f: (s: IDBObjectStore) => IDBRequest<T>) {
  const db = await base()
  return new Promise<T>((ok, no) => {
    const r = f(db.transaction(name, mode).objectStore(name))
    r.onsuccess = () => ok(r.result)
    r.onerror = () => no(r.error)
  })
}
/** Some browsers refuse it in private windows: the show goes on, only closing the page loses what is still here. */
const quiet = (p: Promise<unknown>) => void p.catch(() => undefined)

export class Line {
  readonly id: string
  view: LineView = { on: false, air: false, waiting: 0 }
  onchange = () => {}
  /** A new recording is needed: the server cannot read the old one from the middle. */
  onfresh = () => {}
  /** The show is over, for a reason that the host did not choose. */
  onend = (_why: string) => {}
  onword = (_m: { type: string; [k: string]: any }) => {}
  onopen = () => {}
  /** Everything has arrived. */
  ondone = () => {}

  private pieces: Piece[] = []
  private last = 0 // the newest
  private sent = 0
  private begun = 0 // where the recording in progress starts
  private over = false
  private joined = false // the server knows this connection
  private shut = false
  private told = false // the server knows how many they are
  private ws?: WebSocket
  private roads?: Roads
  private tries = 0
  private retry = 0
  private heard = 0
  private tick = 0
  private release?: () => void

  constructor(
    private url: string,
    private hello: { user: string; password: string; held: number; after?: string; safety?: number },
    private late?: Show,
  ) {
    this.id = late?.id ?? [...crypto.getRandomValues(new Uint8Array(12))].map((b) => b.toString(16).padStart(2, '0')).join('')
    addEventListener('online', this.back)
    document.addEventListener('visibilitychange', this.back)
    this.tick = window.setInterval(() => {
      if (this.ws?.readyState === 1 && Date.now() - this.heard > SILENT) this.redial()
      this.pump()
      this.look()
    }, 250)
  }
  /** Leaves by two networks at once, if this device has them. */
  two(on: boolean) {
    if (on === !!this.roads) return
    this.roads?.close()
    this.roads = on ? new Roads((m) => this.write(m), (m) => (m.type === 'fresh' ? this.fresh() : this.state(m))) : undefined
    this.look()
  }
  private write(m: object) {
    if (this.ws?.readyState === 1 && Date.now() - this.heard < 1500) return (this.ws.send(JSON.stringify(m)), true)
    return !!this.roads?.say(m)
  }
  /** The show is leaving, by the connection of the page or by another. */
  private look() {
    const on = (this.ws?.readyState === 1 && this.joined) || !!this.roads?.up
    const networks = this.roads?.networks
    if (on === this.view.on && networks === this.view.networks) return
    this.view = { ...this.view, on, networks }
    this.onchange()
  }

  async start() {
    // another page of this browser must not take it for a show that was left behind
    if (navigator.locks) await new Promise<void>((ok) => void navigator.locks.request('show-' + this.id, () => (ok(), new Promise<void>((r) => (this.release = r)))).catch(() => ok()))
    if (this.late) {
      this.pieces = await store<any[]>('pieces', 'readonly', (s) => s.getAll(all(this.id)))
      this.last = this.pieces.at(-1)?.n ?? 0
      this.over = true
      if (!this.last) return this.finished()
    } else quiet(store('shows', 'readwrite', (s) => s.put({ id: this.id, url: this.url, user: this.hello.user, at: Date.now() })))
    this.dial()
  }
  push(begins: boolean, data: ArrayBuffer) {
    if (this.over) return
    const p = { n: ++this.last, begins, data }
    if (begins) this.begun = p.n
    this.pieces.push(p)
    quiet(store('pieces', 'readwrite', (s) => s.put({ id: this.id, ...p })))
    this.pump()
    this.count()
  }
  /** The number of the last piece. */
  get newest() {
    return this.last
  }
  say(m: object) {
    if (this.ws?.readyState === 1) this.ws.send(JSON.stringify(m))
  }
  /** The show is over. What is still here goes on leaving. */
  finish() {
    if (this.over) return
    this.over = true
    if (!this.last) return this.finished()
    this.stop()
  }
  private stop() {
    if (this.view.on && this.write({ type: 'stop', total: this.last })) this.told = true
  }
  close() {
    this.shut = true
    clearInterval(this.tick)
    clearTimeout(this.retry)
    removeEventListener('online', this.back)
    document.removeEventListener('visibilitychange', this.back)
    this.roads?.close()
    this.roads = undefined
    const ws = this.ws
    this.ws = undefined
    ws?.close()
    this.release?.()
  }

  private back = () => {
    if (this.shut || document.visibilityState !== 'visible') return
    if (!this.ws || this.ws.readyState > 1 || Date.now() - this.heard > 2000) this.redial()
  }
  private redial() {
    const ws = this.ws
    this.ws = undefined
    ws?.close()
    this.tries = 0
    this.off()
    this.dial()
  }
  private off() {
    this.joined = false
    this.look()
  }
  private dial() {
    clearTimeout(this.retry)
    if (this.shut) return
    const ws = new WebSocket(this.url.replace(/^http/, 'ws'))
    this.ws = ws
    this.heard = Date.now()
    let refused = ''
    const slow = setTimeout(() => ws.readyState === 0 && ws.close(), 8000)
    ws.onopen = () => ws.send(JSON.stringify({ type: 'hello', ...this.hello, line: this.id, late: !!this.late }))
    ws.onmessage = (e) => {
      if (this.ws !== ws) return
      this.heard = Date.now()
      const m = JSON.parse(e.data as string)
      switch (m.type) {
        case 'go':
          this.tries = 0
          this.arrived(m.have)
          this.sent = m.have
          this.joined = true
          this.view = { ...this.view, on: true }
          if (m.fresh) this.fresh()
          this.told = false
          if (this.over) this.stop()
          this.onopen()
          this.pump()
          this.onchange()
          break
        case 'fresh':
          this.fresh()
          break
        case 'state':
          this.onword(m)
          this.state(m)
          break
        case 'road':
          void this.roads?.answer(m)
          break
        case 'gone':
          this.finished()
          break
        case 'error':
          refused = m.message
          break
        default:
          this.onword(m)
      }
    }
    ws.onclose = () => {
      clearTimeout(slow)
      if (this.ws !== ws) return
      this.ws = undefined
      this.off()
      if (refused) return this.onend(refused)
      this.retry = window.setTimeout(() => this.dial(), Math.min(5000, 400 * 2 ** this.tries++))
    }
  }
  private state(m: { have: number; air: boolean; ended: boolean }) {
    this.arrived(m.have)
    if (this.view.air !== m.air) {
      this.view = { ...this.view, air: m.air }
      this.onchange()
    }
    this.count()
    if (this.told && m.have >= this.last) this.finished()
    else if (m.ended && !this.over) this.onend('')
  }
  private fresh() {
    if (!this.over && this.begun <= this.sent && this.last > 0) this.onfresh() // else one has begun already, and it is about to leave
  }
  private arrived(have: number) {
    if (!this.pieces.length || this.pieces[0].n > have) return
    this.pieces = this.pieces.filter((p) => p.n > have)
    quiet(store('pieces', 'readwrite', (s) => s.delete(all(this.id, have))))
  }
  private count() {
    const waiting = Math.round((this.pieces.length * PIECE) / 1000)
    if (waiting === this.view.waiting) return
    this.view = { ...this.view, waiting }
    this.onchange()
  }
  /** Sends what the line can take: what waits in the browser would be lost with the connection. */
  private pump() {
    const ws = this.ws
    this.roads?.pump(this.pieces)
    if (this.roads?.up) return void (this.sent = (this.pieces[0]?.n ?? this.last + 1) - 1) // if they go, from the first that is missing
    if (ws?.readyState !== 1 || !this.joined) return
    for (const p of this.pieces) {
      if (p.n <= this.sent) continue
      if (ws.bufferedAmount > 128 << 10) return
      ws.send(framed(p))
      this.sent = p.n
    }
  }
  private finished() {
    quiet(store('shows', 'readwrite', (s) => s.delete(this.id)))
    quiet(store('pieces', 'readwrite', (s) => s.delete(all(this.id))))
    this.pieces = []
    this.view = { on: false, air: false, waiting: 0 }
    this.close()
    this.ondone()
  }
}

/** Shows of this browser that the page did not finish to send: it was closed, or the phone went off. */
export async function leftBehind(url: string, user?: string): Promise<Show[]> {
  try {
    const out: Show[] = []
    for (const s of await store<Show[]>('shows', 'readonly', (x) => x.getAll())) {
      if (s.url !== url || (user !== undefined && s.user !== user)) continue
      const free = navigator.locks ? await navigator.locks.request('show-' + s.id, { ifAvailable: true }, (l) => Promise.resolve(!!l)) : Date.now() - s.at > 6 * 3600_000
      if (free) out.push(s)
    }
    return out
  } catch {
    return []
  }
}

/** Sends what was left behind. It tells how many seconds are still here. */
export async function sendLeft(url: string, creds: { user: string; password: string }, left: (seconds: number, why?: string) => void) {
  for (const s of await leftBehind(url, creds.user))
    await new Promise<void>((ok) => {
      const l = new Line(url, { ...creds, held: 0 }, s)
      l.onchange = () => left(l.view.waiting)
      l.ondone = () => (left(0), ok())
      l.onend = (why) => (l.close(), left(l.view.waiting, why), ok())
      l.start().catch(() => (l.close(), ok()))
    })
}
