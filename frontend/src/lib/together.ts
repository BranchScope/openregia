import { api, here } from './api'

const FRAME = 1024
/** Frames of the piece before that are decoded again, so that there is no click where two pieces meet. */
const LEAD = 4
/** Samples scheduled at a time: how often the speed can change. */
const SLICE = FRAME * 32

export interface TogetherState {
  /** off: stopped. wait: getting ready. on: playing with the others. late: the network does not keep up. lost: no answer. */
  state: 'off' | 'wait' | 'on' | 'late' | 'lost'
  devices: number
  behind: number
}
interface Room {
  /** Samples a second of the station. */
  rate: number
  line: number
  next: number
  from: number
  behind: number
  devices: number
  long: number
  places: Record<string, Record<string, number>>
}
interface Piece {
  n: number
  q: string
  sound: AudioBuffer
  /** Where the piece begins in the decoded sound, in samples. */
  skip: number
  length: number
}

const middle = (l: number[]) => [...l].sort((a, b) => a - b)[l.length >> 1]

/** The clock of the server: of many short questions, the one answered fastest is the one to trust. */
class Clock {
  private l: { at: number; rtt: number; off: number }[] = []
  constructor(private url: string) {}
  async ask(times: number) {
    for (let i = 0; i < times; i++) {
      const url = `${this.url}?${Math.random().toString(36).slice(2)}`
      let a = performance.now()
      const r = await fetch(url, { cache: 'no-store', signal: AbortSignal.timeout(4000) })
      const now = Number(await r.text())
      let b = performance.now()
      if (!r.ok || !now) throw new Error('no clock')
      const e = performance.getEntriesByName(new URL(url, location.href).href)[0] as PerformanceResourceTiming | undefined
      if (e?.requestStart && e.responseStart) [a, b] = [e.requestStart, e.responseStart] // without the time the page took to notice
      this.l.push({ at: b, rtt: b - a, off: now - (a + b) / 2 })
    }
    performance.clearResourceTimings()
    this.l = this.l.slice(-60)
  }
  /** What to add to performance.now(). */
  get off() {
    const now = performance.now()
    const cost = (x: { at: number; rtt: number }) => x.rtt / 2 + (now - x.at) * 5e-5 // the two clocks drift apart
    return middle([...this.l].sort((a, b) => cost(a) - cost(b)).slice(0, 3).map((x) => x.off))
  }
  get ready() {
    return this.l.length > 3
  }
}

/** The AAC frames of a piece, each with its own header: this is how they come, or in the boxes of an MP4. */
export function frames(b: Uint8Array, rate = 44100): Uint8Array[] {
  const v = new DataView(b.buffer, b.byteOffset, b.byteLength)
  const out: Uint8Array[] = []
  if (b[0] === 0x49) b = b.subarray(10 + ((b[6] << 21) | (b[7] << 14) | (b[8] << 7) | b[9])) // ID3
  if (b[0] === 0xff) {
    for (let i = 0; i + 7 <= b.length; ) {
      const n = ((b[i + 3] & 3) << 11) | (b[i + 4] << 3) | (b[i + 5] >> 5)
      if (b[i] !== 0xff || n < 8 || i + n > b.length) break
      out.push(b.subarray(i, i + n))
      i += n
    }
    return out
  }
  let sizes: number[] = []
  const walk = (from: number, to: number) => {
    for (let i = from; i + 8 <= to; ) {
      const n = v.getUint32(i)
      const kind = String.fromCharCode(...b.subarray(i + 4, i + 8))
      if (n < 8) return
      if (kind === 'moof' || kind === 'traf') walk(i + 8, i + n)
      else if (kind === 'trun') sizes = Array.from({ length: v.getUint32(i + 12) }, (_, k) => v.getUint32(i + 20 + k * 4))
      else if (kind === 'mdat') {
        let at = i + 8
        for (const s of sizes) {
          const f = new Uint8Array(s + 7)
          const all = s + 7
          f.set([0xff, 0xf1, rate === 48000 ? 0x4c : 0x50, 0x80 | (all >> 11), (all >> 3) & 255, ((all & 7) << 5) | 31, 0xfc]) // AAC-LC, stereo
          f.set(b.subarray(at, at + s), 7)
          out.push(f)
          at += s
        }
      }
      i += n
    }
  }
  walk(0, b.length)
  return out
}

/** Some samples of a sound made to last a little more or a little less. The speed of an AudioBufferSourceNode would do the same, but in
 *  Firefox every change is a click. */
function slice(c: AudioContext, sound: AudioBuffer, from: number, n: number, long: number) {
  const out = c.createBuffer(sound.numberOfChannels, long, c.sampleRate)
  for (let ch = 0; ch < sound.numberOfChannels; ch++) {
    const x = sound.getChannelData(ch)
    const y = out.getChannelData(ch)
    const at = (i: number) => x[i < 0 ? 0 : i < x.length ? i : x.length - 1]
    if (n === long && from >= 0) y.set(x.subarray(from, from + n))
    else
      for (let i = 0; i < long; i++) {
        const w = from + (i * n) / long
        const k = Math.floor(w)
        const f = w - k
        const [a, b, d, e] = [at(k - 1), at(k), at(k + 1), at(k + 2)]
        y[i] = b + 0.5 * f * (d - a + f * (2 * a - 5 * b + 4 * d - e + f * (3 * (b - d) + e - a)))
      }
  }
  return out
}

/** Plays the broadcast at the same instant as every other device of the same room. */
export class TogetherPlayer {
  s: TogetherState = { state: 'off', devices: 0, behind: 0 }
  private ctx: AudioContext | null = null
  private gain!: GainNode
  private clock: Clock
  private room: Room | null = null
  private me = Math.random().toString(36).slice(2, 12).padEnd(6, '0')
  private ready = 0
  private readies: { at: number; line: number }[] = []
  private maps: number[] = []
  private pieces: Piece[] = []
  private tail: Uint8Array[] = []
  private last = -1
  private at: { n: number; off: number; frame: number } | null = null // what comes next, and the frame of the context it starts from
  private live: AudioBufferSourceNode[] = []
  private timers: number[] = []
  private levels: { name: string; kbps: number }[] = []
  private level = 0
  private busy = false
  private good = 0
  private heard = 0
  private asked = 0
  /** How far from where it should be the sound was scheduled last, in milliseconds. */
  off = 0
  constructor(private short: string, private hls: string, private rate: number, private code: string, private nudge: number, private volume: number, private tell: (s: TogetherState) => void) {
    this.clock = new Clock(here(`/api/public/${short}/together/clock`))
  }
  private set(p: Partial<TogetherState>) {
    if (Object.entries(p).every(([k, v]) => this.s[k as keyof TogetherState] === v)) return
    this.s = { ...this.s, ...p }
    this.tell(this.s)
  }
  /** From a tap: the browsers want one before letting the sound out. */
  async start() {
    const session = (navigator as any).audioSession
    if (session) session.type = 'playback' // an iPhone on silent would keep quiet
    const ctx = (this.ctx = new AudioContext({ sampleRate: this.rate, latencyHint: 'playback' }))
    this.gain = ctx.createGain()
    this.gain.gain.value = this.volume
    this.gain.connect(ctx.destination)
    this.set({ state: 'wait' })
    void ctx.resume()
    ctx.onstatechange = () => ctx.state !== 'running' && ctx.state !== 'closed' && this.ctx === ctx && void ctx.resume().catch(() => {}) // a phone call is over
    const every = (ms: number, f: () => unknown) => this.timers.push(window.setInterval(() => void f(), ms))
    every(100, () => this.map())
    every(200, () => this.schedule())
    every(500, () => this.fetch())
    every(4000, () => this.meet())
    every(10_000, () => this.clock.ask(3).catch(() => {}))
    await Promise.all([this.clock.ask(10).catch(() => {}), this.meet()])
    void this.fetch()
  }
  stop() {
    this.timers.forEach(clearInterval)
    this.timers = []
    const c = this.ctx
    this.ctx = null
    void c?.close()
    this.pieces = []
    this.live = []
    this.set({ state: 'off', devices: 0 })
  }
  loud(v: number) {
    this.volume = v
    if (this.ctx) this.gain.gain.setTargetAtTime(v, this.ctx.currentTime, 0.02)
  }
  /** Some speakers, above all without a wire, play later than they say: whoever listens moves this device. */
  move(ms: number) {
    this.nudge = ms
    this.at = null
  }
  private now = () => performance.now() + this.clock.off
  /** When a moment of the context is heard, in the time of performance.now(): it is the same for all the moments once the
   *  difference is known. */
  private map() {
    const c = this.ctx
    if (!c || c.state !== 'running') return
    const t = c.getOutputTimestamp?.()
    const plain = performance.now() - c.currentTime * 1000
    const told = t?.performanceTime && t.contextTime ? t.performanceTime - t.contextTime * 1000 : plain
    const d = told > plain + 1 ? told : plain + (c.outputLatency || c.baseLatency || 0) * 1000 // Firefox leaves the speaker out
    const was = this.beat
    if (this.maps.length > 5 && Math.abs(d - was) > 80) this.maps = [] // another speaker, or the device was asleep
    this.maps = [...this.maps.slice(-40), d]
  }
  /** The clock of the context moves in steps in some browsers: right after a step it is right, later it is behind. */
  private get beat() {
    return [...this.maps].sort((a, b) => a - b)[Math.min(2, this.maps.length - 1)]
  }
  private async meet() {
    try {
      const r = await api.post<Room>(`/public/${this.short}/together`, { code: this.code, device: this.me, ready: this.ready })
      if (!this.ctx) return
      if (r.rate !== this.rate) return this.set({ state: 'lost' }) // the station has just changed: a tap starts again
      this.room = r
      this.asked = Date.now()
      this.set({ devices: r.devices, behind: Math.round(r.behind / 1000) })
      if (this.s.state === 'lost') this.set({ state: 'wait' })
    } catch {
      if (this.ctx && Date.now() - this.asked > 15_000) this.set({ state: 'lost' })
    }
  }
  private line = (now: number) => (this.room ? (now >= this.room.from ? this.room.next : this.room.line) : 0)
  private place = (q: string, n: number) => this.room!.places[q]?.[n] ?? n * this.room!.long
  /** The frame of the context at which a sample of the broadcast has to start, to be heard when everybody hears it. */
  private frame = (pos: number, now: number) => ((this.line(now) + (pos * 1000) / this.rate - this.nudge - this.clock.off - this.beat) * this.rate) / 1000
  private async fetch() {
    const c = this.ctx
    if (!c || this.busy || !this.room) return
    this.busy = true
    try {
      if (!this.levels.length) {
        const m = await (await fetch(here(this.hls), { signal: AbortSignal.timeout(10_000) })).text()
        this.levels = [...m.matchAll(/BANDWIDTH=(\d+)[^\n]*\n([^\n.]+)\.m3u8/g)].map((x) => ({ name: x[2], kbps: Number(x[1]) / 1000 })).sort((a, b) => a.kbps - b.kbps)
        this.level = this.levels.length >> 1
      }
      const q = this.levels[this.level]
      if (!q) return
      const base = here(this.hls).replace(/[^/]*$/, '')
      const list = await (await fetch(`${base}${q.name}.m3u8`, { cache: 'no-store', signal: AbortSignal.timeout(10_000) })).text()
      const files = [...list.matchAll(/^(.+_(\d+)\.(?:aac|m4s))$/gm)].map((x) => ({ url: x[1], n: Number(x[2]) }))
      const end = files.at(-1)?.n ?? 0
      if (this.last > end + 3) this.again() // the broadcast began again
      const due = this.now() - this.line(this.now()) // what is playing now, in milliseconds from the first sample
      for (const f of files) {
        if (f.n <= this.last || this.place(q.name, f.n) + this.room.long < (due / 1000) * this.rate) continue
        const t = performance.now()
        const r = await fetch(base + f.url, { signal: AbortSignal.timeout(15_000) })
        if (!r.ok) break
        const l = frames(new Uint8Array(await r.arrayBuffer()), this.rate)
        const took = performance.now() - t
        if (!l.length || this.ctx !== c) break
        const lead = f.n === this.last + 1 ? this.tail : []
        const all = [...lead, ...l]
        const b = new Uint8Array(all.reduce((n, x) => n + x.length, 0))
        all.reduce((i, x) => (b.set(x, i), i + x.length), 0)
        const sound = await c.decodeAudioData(b.buffer)
        // Some browsers leave out the silence an encoder begins with: what is missing is missing there.
        const gone = Math.max(0, all.length * FRAME - sound.length)
        this.pieces.push({ n: f.n, q: q.name, sound, skip: lead.length * FRAME - gone, length: l.length * FRAME })
        this.tail = l.slice(-LEAD)
        const line = this.now() - (this.place(q.name, f.n) * 1000) / this.rate + 700
        if (f.n === end) this.readies = [...this.readies.filter((x) => t - x.at < 40_000), { at: t, line }]
        this.ready = Math.max(0, ...this.readies.map((x) => x.line))
        this.last = f.n
        const long = (this.room.long / this.rate) * 1000
        this.good = took < long * 0.12 ? this.good + 1 : 0
        if (took > long * 0.45 && this.level > 0) {
          this.level--
          break
        }
        if (this.good > 5 && this.level < this.levels.length - 1) {
          this.level++
          this.good = -10
          break
        }
      }
    } catch {
      /* the next round tries again */
    } finally {
      this.busy = false
    }
  }
  private again() {
    this.pieces = []
    this.tail = []
    this.last = -1
    this.at = null
    this.readies = []
    this.ready = 0
  }
  /** Lets out softly what was about to play. */
  private hush(c: AudioContext) {
    if (!this.live.length) return
    const old = this.gain
    old.gain.setTargetAtTime(0, c.currentTime, 0.006)
    const l = this.live
    setTimeout(() => (l.forEach((x) => x.disconnect()), old.disconnect()), 120)
    this.live = []
    this.gain = c.createGain()
    this.gain.gain.value = this.volume
    this.gain.connect(c.destination)
  }
  private schedule() {
    const c = this.ctx
    if (!c || !this.room || c.state !== 'running' || this.maps.length < 5 || !this.clock.ready) return
    const ahead = (document.hidden ? 2.5 : 1) * this.rate
    const soon = c.currentTime * this.rate + 0.06 * this.rate
    for (let guard = 0; guard < 40; guard++) {
      const now = this.now()
      const at = this.at
      let p = at ? this.pieces.find((x) => x.n === at.n) : undefined
      let off = at?.off ?? 0
      const begin = (x: Piece) => this.place(x.q, x.n)
      const due = (x: Piece, o: number) => this.frame(begin(x) + o, now + Math.max(0, ((at?.frame ?? soon) - soon) / this.rate) * 1000)
      if (p && at && Math.abs(due(p, off) - at.frame) > 0.04 * this.rate) {
        this.hush(c) // too far to get there little by little
        p = this.at = undefined as any
      }
      let when = at?.frame ?? 0
      if (!p || when < soon - 0.05 * this.rate) {
        // It starts from the sample that everybody will be hearing in a moment.
        p = this.pieces.find((x) => due(x, x.length - SLICE / 2) > soon)
        if (!p) break
        const first = Math.ceil(Math.max(due(p, 0), soon))
        off = Math.max(0, Math.round(first - due(p, 0)))
        when = first
        if (when > soon + ahead) break
      } else if (when > soon + ahead) break
      const n = Math.min(SLICE, p.length - off)
      const error = due(p, off) - when
      this.off = (error / this.rate) * 1000
      // A little faster or slower, and always a whole number of frames: nobody hears it, and no click where two slices meet.
      const turn = Math.abs(error) < 0.001 * this.rate ? 0 : Math.round(Math.max(-0.003 * n, Math.min(0.003 * n, error / 2)))
      const src = c.createBufferSource()
      src.buffer = slice(c, p.sound, p.skip + off, n, n + turn)
      src.connect(this.gain)
      src.start(when / this.rate)
      this.live = [...this.live.slice(-6), src]
      this.heard = performance.now() + ((when + n) / this.rate - c.currentTime) * 1000
      this.at = off + n >= p.length ? { n: p.n + 1, off: 0, frame: when + n + turn } : { n: p.n, off: off + n, frame: when + n + turn }
      const keep = this.at.n
      this.pieces = this.pieces.filter((x) => x.n >= keep)
      this.set({ state: 'on' })
    }
    if (performance.now() > this.heard + 300 && this.s.state === 'on') this.set({ state: 'late' })
  }
}
