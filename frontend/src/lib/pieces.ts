import { loudest } from './meter'
import { VoiceChain } from './voice'

// A show recorded in pieces: tracks, and what somebody says between them. See core/prepared.go.

export interface ShowPiece {
  key: string
  media_id?: number // none: somebody talks
  title?: string
  artist?: string
  length: number
  from?: number
  gain?: number // dB
  over?: number // seconds of the voice over the end of the track before
  under?: number // seconds before the end of the voice when the next track begins
  at?: number
}
export interface PreparedShow {
  id: number
  by: string
  title: string
  pieces: ShowPiece[]
  rev: string // changes each time the pieces do
  air_at: string | null
  state: '' | 'waiting' | 'making' | 'ready' | 'failed'
  progress: number
  error: string
  changed: boolean
  length: number
  media_id: number | null
  aired_at: string | null
  cross: number // seconds that two tracks play together
}
export const isTalk = (p?: ShowPiece) => !!p && !p.media_id
/** How a voice begins and ends over the tracks until somebody chooses: a jingle, or a few words, would be covered. */
export const joint = (before: ShowPiece | undefined, long: number) => ({ over: before && before.length > 30 ? 4 : 0, under: long > 12 ? 4 : long > 6 ? 2 : 0 })
export const newKey = () => [...crypto.getRandomValues(new Uint8Array(10))].map((b) => b.toString(16).padStart(2, '0')).join('')

/** The pieces changed here and somewhere else, starting from the same ones: what each side added, took away or moved. Nothing that was said is lost. */
export function merge(was: ShowPiece[], mine: ShowPiece[], theirs: ShowPiece[]): ShowPiece[] {
  const of = (l: ShowPiece[], key: string) => l.find((x) => x.key === key)
  const order = (l: ShowPiece[], in_: ShowPiece[]) => l.filter((x) => of(in_, x.key)).map((x) => x.key).join()
  const [lead, rest] = order(mine, was) !== order(was, mine) ? [mine, theirs] : [theirs, mine] // who moved something decides the order
  const out = lead.filter((x) => of(rest, x.key) || !of(was, x.key))
  rest.forEach((x, i) => {
    if (of(out, x.key) || of(was, x.key)) return
    const before = rest.slice(0, i).findLast((y) => of(out, y.key))
    out.splice(before ? out.findIndex((y) => y.key === before.key) + 1 : 0, 0, x)
  })
  return out.map(({ key }) => {
    const a = of(mine, key), b = of(theirs, key), o = of(was, key)
    return a && b ? (JSON.stringify(a) === JSON.stringify(o) ? b : a) : (a ?? b)!
  })
}

/** When each piece begins. The server does the same. */
export function layOut(l: ShowPiece[], cross: number): { at: number[]; length: number } {
  const at: number[] = []
  let end = 0
  l.forEach((x, i) => {
    const p = l[i - 1]
    let t = end
    if (p) {
      if (isTalk(x) && !isTalk(p)) t -= Math.min(x.over ?? 0, p.length)
      else if (isTalk(p) && !isTalk(x)) t -= Math.min(p.under ?? 0, p.length)
      else if (!isTalk(x)) t -= Math.min(cross, x.length / 3, p.length / 3)
      t = Math.max(t, at[i - 1])
    }
    at.push(t)
    end = Math.max(end, t + x.length)
  })
  return { at, length: end }
}

// ---------------------------------------------------------------- what stays on the phone

/** A voice that has still to reach the server. It is written down while it is recorded: closing the page loses nothing. */
export interface Take {
  key: string
  show: number
  /** The piece it follows, '' at the beginning. */
  after: string
  /** The voice it takes the place of. */
  instead?: string
  type: string
}
let opened: Promise<IDBDatabase> | undefined
const base = () =>
  (opened ??= new Promise<IDBDatabase>((ok, no) => {
    const r = indexedDB.open('openregia-pieces', 1)
    r.onupgradeneeded = () => {
      r.result.createObjectStore('takes', { keyPath: 'key' })
      r.result.createObjectStore('bits', { keyPath: ['key', 'n'] })
    }
    r.onsuccess = () => ok(r.result)
    r.onerror = () => no(r.error)
  }))
async function store<T>(name: 'takes' | 'bits', mode: IDBTransactionMode, f: (s: IDBObjectStore) => IDBRequest<T>) {
  const db = await base()
  return new Promise<T>((ok, no) => {
    const r = f(db.transaction(name, mode).objectStore(name))
    r.onsuccess = () => ok(r.result)
    r.onerror = () => no(r.error)
  })
}
const bits = (key: string) => IDBKeyRange.bound([key, 0], [key, Infinity])
/** The browsers that refuse it in private windows still have the voice in memory. */
const memory = new Map<string, { take: Take; bits: Blob[] }>()

export async function takesOf(show: number): Promise<Take[]> {
  const kept = await store<Take[]>('takes', 'readonly', (s) => s.getAll()).catch(() => [])
  const all = new Map([...kept, ...[...memory.values()].map((x) => x.take)].map((x) => [x.key, x]))
  return [...all.values()].filter((x) => x.show === show && !recording.has(x.key))
}
export async function soundOf(t: Take): Promise<Blob> {
  const m = memory.get(t.key)
  if (m) return new Blob(m.bits, { type: t.type })
  return new Blob((await store<{ data: ArrayBuffer }[]>('bits', 'readonly', (s) => s.getAll(bits(t.key)))).map((x) => x.data), { type: t.type })
}
export async function forgetTake(key: string) {
  memory.delete(key)
  await store('bits', 'readwrite', (s) => s.delete(bits(key))).catch(() => undefined)
  await store('takes', 'readwrite', (s) => s.delete(key)).catch(() => undefined)
}
const recording = new Set<string>()

// ---------------------------------------------------------------- recording

export class Recorder {
  readonly since = Date.now()
  /** How loud it is now, 0 to 1. */
  level = () => 0
  private constructor(
    private rec: MediaRecorder,
    private end: () => void,
  ) {}

  static async start(take: Omit<Take, 'type'>): Promise<Recorder> {
    const st = await navigator.mediaDevices.getUserMedia({ audio: true })
    const ctx = new AudioContext()
    await ctx.resume()
    const mic = ctx.createMediaStreamSource(st)
    const meter = new AnalyserNode(ctx, { fftSize: 1024 })
    const chain = new VoiceChain(ctx) // the voice sounds as it does in the studio
    await chain.set(chain.now).catch(() => undefined)
    const out = ctx.createMediaStreamDestination()
    mic.connect(chain.input)
    chain.output.connect(out)
    chain.output.connect(meter)
    const rec = new MediaRecorder(out.stream, { audioBitsPerSecond: 160_000 })
    const t: Take = { ...take, type: rec.mimeType }
    const mem = { take: t, bits: [] as Blob[] }
    memory.set(t.key, mem)
    recording.add(t.key)
    await store('takes', 'readwrite', (s) => s.put(t)).catch(() => undefined)
    let n = 0
    rec.ondataavailable = (e) => {
      if (!e.data.size) return
      mem.bits.push(e.data)
      const at = n++
      void e.data.arrayBuffer().then((data) => store('bits', 'readwrite', (s) => s.put({ key: t.key, n: at, data })).catch(() => undefined))
    }
    const r = new Recorder(rec, () => {
      st.getTracks().forEach((x) => x.stop())
      void ctx.close()
      recording.delete(t.key)
    })
    r.level = () => loudest(meter)
    rec.start(1000)
    return r
  }
  /** Ends it, and tells how long it is. */
  stop(): Promise<number> {
    const long = (Date.now() - this.since) / 1000
    return new Promise((ok) => {
      const done = () => (this.end(), ok(long))
      if (this.rec.state !== 'recording') return done()
      this.rec.addEventListener('stop', done)
      this.rec.stop()
    })
  }
}

// ---------------------------------------------------------------- hearing it

const UNDER = 0.2 // like core/prepared.go
const DOWN = 0.4
const UP = 1.5
const AROUND = 7 // seconds of the tracks before and after the voice

/** Plays a voice with the end of the track before and the beginning of the next one, as they will go on air. It returns how to stop. */
export function hearJoint(before: ShowPiece | undefined, talk: ShowPiece, next: ShowPiece | undefined, src: (p: ShowPiece) => Promise<string>, over: () => void): () => void {
  const ctx = new AudioContext()
  const timers: number[] = []
  const els: HTMLAudioElement[] = []
  let gone = false
  const stop = () => {
    if (gone) return
    gone = true
    timers.forEach(clearTimeout)
    els.forEach((e) => (e.pause(), e.removeAttribute('src'), e.load()))
    void ctx.close()
    over()
  }
  const { at } = layOut([before, talk, next].filter((x): x is ShowPiece => !!x), 0)
  const list = [before, talk, next].filter((x): x is ShowPiece => !!x).map((p, i) => ({ p, at: at[i], el: new Audio(), g: ctx.createGain() }))
  const voice = list.find((x) => x.p === talk)!
  const t0 = Math.max(0, voice.at - (before ? AROUND - Math.min(3, talk.over ?? 0) : 0))
  const t1 = voice.at + talk.length + (next ? AROUND : 0.5)
  // A phone lets a sound start by itself only if it has already been touched: all of them start now, and wait.
  const ready = list.map(async (x) => {
    els.push(x.el)
    x.el.preload = 'auto'
    x.el.muted = true
    const first = x.el.play().catch(() => undefined)
    x.el.src = await src(x.p)
    await first
    await x.el.play()
    x.el.pause()
    const want = (x.p.from ?? 0) + Math.max(0, t0 - x.at)
    if (Math.abs(x.el.currentTime - want) > 0.005)
      await new Promise<void>((ok, no) => {
        x.el.onseeked = () => ok()
        x.el.onerror = () => no(new Error())
        x.el.currentTime = want
      })
    x.el.muted = false
    ctx.createMediaElementSource(x.el).connect(x.g).connect(ctx.destination)
  })
  void Promise.all([ctx.resume(), ...ready]).then(
    () => {
      if (gone) return
      const zero = ctx.currentTime + 0.1 - t0
      for (const x of list) {
        const full = 10 ** ((x.p.gain ?? 0) / 20)
        const g = x.g.gain
        g.setValueAtTime(full, 0)
        if (x !== voice) {
          const a = voice.at
          const b = voice.at + talk.length
          const line = (t: number, v: number) => zero + t > ctx.currentTime && g.linearRampToValueAtTime(full * v, zero + t)
          if (a - DOWN / 2 > t0) g.setValueAtTime(full, zero + a - DOWN / 2)
          line(a + DOWN / 2, UNDER)
          if (b - (UP * 2) / 3 > a + DOWN / 2) g.setValueAtTime(full * UNDER, zero + b - (UP * 2) / 3)
          line(b + UP / 3, 1)
        }
        timers.push(window.setTimeout(() => void x.el.play().catch(stop), Math.max(0, (zero + x.at - ctx.currentTime) * 1000)))
        timers.push(window.setTimeout(() => x.el.pause(), Math.max(0, (zero + x.at + x.p.length - ctx.currentTime) * 1000)))
      }
      timers.push(window.setTimeout(stop, (zero + t1 - ctx.currentTime) * 1000))
    },
    stop,
  )
  return stop
}
