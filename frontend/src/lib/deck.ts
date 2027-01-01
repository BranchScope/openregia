import worklet from './desk-worklet.js?url&no-inline'

// What plays a track. To begin with it is the player of the browser, which needs nothing. Points, loops and tempo ask for more:
// then the whole track is kept in memory, and a worklet plays it. It takes the place of the other one without being heard.

export interface Beat {
  first: number // seconds: where one of them is
  period: number // and how long until the next
}
export interface Loop {
  from: number
  to: number
  bars: number
}
/** no: nobody asked. long: too much for the memory of a browser. */
export type Ready = 'no' | 'loading' | 'yes' | 'long' | 'failed'

const MOST = 12 * 60 // seconds kept in memory: 140 MB
const FADE = 0.005 // as in the worklet
const SOON = 0.04 // seconds: for a moment that the worklet has yet to reach
export const PEAKS = 400
/** How much a track may be slowed down or hurried up to go with another, before it stops sounding like itself. */
export const STRETCH = 0.16

const loaded = new WeakMap<BaseAudioContext, Promise<void>>()
export function deskWorklet(ctx: BaseAudioContext) {
  let p = loaded.get(ctx)
  if (!p) {
    p = ctx.audioWorklet.addModule(worklet)
    p.catch(() => loaded.delete(ctx))
    loaded.set(ctx, p)
  }
  return p
}
const pause = (ms = 0) => new Promise((ok) => setTimeout(ok, ms))

/** Where a piece of sound is inside another, in samples, and how alike they are, up to 1. */
export function findIn(x: Float32Array, y: Float32Array): [number, number] {
  const thin = (v: Float32Array) => Float32Array.from({ length: v.length >> 2 }, (_, i) => v[4 * i] + v[4 * i + 1] + v[4 * i + 2] + v[4 * i + 3])
  const score = (a: Float32Array, b: Float32Array, lag: number) => {
    let ab = 0
    let aa = 1e-9
    let bb = 1e-9
    for (let i = 0; i < a.length; i++) {
      ab += a[i] * b[lag + i]
      aa += a[i] * a[i]
      bb += b[lag + i] * b[lag + i]
    }
    return (ab / Math.sqrt(aa * bb)) * (1 - Math.abs(2 * lag - b.length + a.length) / (50 * b.length)) // of two places that are alike, the nearer one
  }
  // First a rough look everywhere, then a close one at the best places: a rhythm looks like itself at every beat.
  const [a, b] = [thin(x), thin(y)]
  const rough = Array.from({ length: b.length - a.length }, (_, lag) => [score(a, b, lag), lag])
  const last = y.length - x.length
  let best: [number, number] = [last >> 1, 0.05] // in the silence there is nothing to find
  for (let n = 0; n < 16; n++) {
    const [v, near] = rough.reduce((p, q) => (q[0] > p[0] ? q : p))
    if (v < 0) break
    for (let lag = Math.max(0, near * 4 - 6); lag <= Math.min(last, near * 4 + 6); lag++) {
      const w = score(x, y, lag)
      if (w > best[1]) best = [lag, w]
    }
    for (let i = Math.max(0, near - 3); i < Math.min(rough.length, near + 4); i++) rough[i] = [-1, i]
  }
  return best
}

export class Player extends EventTarget {
  readonly out: GainNode
  ready: Ready = 'no'
  /** The picture of the track, from 0 to 1: it comes with the memory. */
  peaks: number[] = []
  loop: Loop | null = null
  beat: Beat | null = null
  rate = 1
  /** The deck whose beat this one keeps. */
  with: Player | null = null
  private el = new Audio()
  private dry: GainNode
  private source: MediaElementAudioSourceNode
  private node?: AudioWorkletNode
  private held = false // the worklet plays, the other one rests
  private on = false
  private last = { at: 0, pos: 0, rate: 1 } // what the worklet said
  private src = ''
  private long = 0
  private wanted = false // see arm
  private turn = 0
  private taking?: Promise<boolean>
  private answer?: (x: { at: number; x: Float32Array; from: number; y: Float32Array }) => void

  constructor(private ctx: AudioContext) {
    super()
    this.el.preload = 'auto'
    this.out = ctx.createGain()
    this.dry = ctx.createGain()
    this.source = ctx.createMediaElementSource(this.el)
    this.source.connect(this.dry).connect(this.out)
    for (const e of ['ended', 'play', 'pause', 'loadedmetadata']) this.el.addEventListener(e, () => !this.held && this.tell(e))
  }
  private tell(e: string) {
    this.dispatchEvent(new Event(e))
  }

  open(src: string, length = 0) {
    this.turn++
    this.forget()
    this.src = src
    this.long = length
    if (src) this.el.src = src
    else {
      this.el.pause()
      this.el.removeAttribute('src')
      this.el.load()
    }
    if (this.wanted) void this.prepare()
  }
  /** Back to the player of the browser. */
  private forget() {
    this.node?.port.postMessage({ do: 'empty' })
    this.held = this.on = false
    this.ready = 'no'
    this.peaks = []
    this.loop = this.with = this.beat = null
    this.rate = 1
    this.taking = undefined
    this.dry.gain.cancelScheduledValues(0)
    this.dry.gain.value = 1
  }

  // ---- what every deck does
  get paused() {
    return this.held ? !this.on : this.el.paused
  }
  get duration() {
    return this.held ? this.long : this.el.duration
  }
  get currentTime() {
    return this.held ? Math.min(this.long, Math.max(0, this.posAt(this.ctx.currentTime))) : this.el.currentTime
  }
  set currentTime(v: number) {
    if (this.loop && (v < this.loop.from || v >= this.loop.to)) this.loop = null
    if (this.held) this.say({ pos: v, loop: this.loop })
    else this.el.currentTime = v
  }
  async play() {
    if (!this.held) return this.el.play()
    if (this.on) return
    const from = this.currentTime >= this.long - 0.05 ? 0 : this.currentTime
    if (this.with && !this.with.paused) {
      const at = this.ctx.currentTime + SOON
      this.say({ on: true, pos: this.inTime(this.with, at, from), at })
    } else this.say({ on: true, pos: from })
    this.tell('play')
  }
  pause() {
    if (!this.held) return this.el.pause()
    if (!this.on) return
    this.say({ on: false, pos: this.currentTime })
    this.tell('pause')
  }
  close() {
    this.turn++
    this.node?.disconnect()
    this.node = undefined
  }

  // ---- what takes the track in memory
  /** From now on each track is kept in memory too, or not anymore. What is there stays. */
  arm(on: boolean) {
    this.wanted = on
    if (on && this.ready === 'no' && this.src) void this.prepare()
  }
  private async prepare() {
    const turn = this.turn
    const gone = () => turn !== this.turn
    const end = (r: Ready) => {
      if (gone()) return
      this.ready = r
      this.tell('ready')
    }
    this.ready = 'loading'
    try {
      await deskWorklet(this.ctx)
      if (!this.long) {
        if (this.el.readyState < 1) await new Promise((ok) => (this.el.addEventListener('loadedmetadata', ok, { once: true }), this.el.addEventListener('error', ok, { once: true })))
        this.long = this.el.duration || 0
      }
      if (gone()) return
      if (!(this.long <= MOST)) return end('long')
      const r = await fetch(this.src)
      if (!r.ok) return end('failed')
      const sound = await this.ctx.decodeAudioData(await r.arrayBuffer())
      if (gone()) return
      // Half the memory, and room for what goes over the top. A little at a time: the page must not stop.
      const sides = [0, 1].slice(0, sound.numberOfChannels).map((c) => ({ from: sound.getChannelData(c), to: new Int16Array(sound.length) }))
      const peaks = new Array<number>(PEAKS).fill(0)
      const part = 1 << 18
      for (let i = 0; i < sound.length; i += part) {
        for (const { from, to } of sides)
          for (let j = i; j < Math.min(sound.length, i + part); j++) {
            const v = from[j]
            to[j] = Math.max(-32767, Math.min(32767, Math.round(v * 16384)))
            const p = ((j / sound.length) * PEAKS) | 0
            if (v > peaks[p]) peaks[p] = v
          }
        await pause()
        if (gone()) return
      }
      const top = Math.max(0.01, ...peaks)
      this.peaks = peaks.map((v) => v / top)
      this.long = sound.duration
      const node = this.worklet()
      const [l, right] = sides.map((x) => x.to)
      node.port.postMessage({ do: 'track', l, r: right }, [l.buffer, ...(right ? [right.buffer] : [])])
      if (this.el.paused) this.take()
      end('yes')
    } catch {
      end('failed')
    }
  }
  private worklet() {
    if (this.node) return this.node
    const n = (this.node = new AudioWorkletNode(this.ctx, 'deck', { outputChannelCount: [2] }))
    this.source.connect(n)
    n.connect(this.out)
    n.port.onmessage = ({ data: m }) => {
      if (m.heard) return this.answer?.(m.heard)
      if (!this.held) return
      if (m.ended) {
        this.on = false
        this.tell('ended')
      } else this.last = m
    }
    return n
  }
  /** The track is stopped: the worklet has it from here on. */
  private take() {
    this.held = true
    this.on = false
    this.last = { at: this.ctx.currentTime * this.ctx.sampleRate, pos: this.el.currentTime * this.ctx.sampleRate, rate: 1 }
    this.say({ pos: this.el.currentTime, on: false })
  }
  /** Gives the track to the worklet, also in the middle of it: it finds the very sample that is playing, and nobody hears the change. */
  hold(): Promise<boolean> {
    if (this.held) return Promise.resolve(true)
    if (this.ready !== 'yes') return Promise.resolve(false)
    return (this.taking ??= this.grab().finally(() => (this.taking = undefined)))
  }
  private async grab() {
    if (this.el.paused) {
      this.take()
      return true
    }
    const turn = this.turn
    const { sampleRate: sr } = this.ctx
    const heard = await new Promise<Parameters<NonNullable<typeof this.answer>>[0]>((ok) => {
      this.answer = ok
      this.node!.port.postMessage({ do: 'hear', shift: (this.el.currentTime - this.ctx.currentTime) * sr })
    })
    if (turn !== this.turn) return false
    if (this.el.paused) {
      this.take()
      return true
    }
    const [lag] = findIn(heard.x, heard.y)
    const at = this.ctx.currentTime + SOON
    const pos = (heard.from + lag - heard.at) / sr + at
    this.held = true
    this.on = true
    this.say({ pos, on: true, at })
    this.dry.gain.setValueAtTime(1, at)
    this.dry.gain.linearRampToValueAtTime(0, at + FADE)
    void pause(150).then(() => turn === this.turn && this.el.pause())
    return true
  }
  /** Times are in seconds here, and in samples there. */
  private say(m: { at?: number; pos?: number; by?: number; on?: boolean; loop?: Loop | null; rate?: number; glide?: number }) {
    const { sampleRate: sr, currentTime: now } = this.ctx
    const at = (m.at ?? now) * sr
    const pos = (m.pos ?? this.posAt(at / sr) + (m.by ?? 0)) * sr
    this.node!.port.postMessage({ ...m, at: m.at === undefined ? 0 : Math.round(at), pos: m.pos === undefined ? undefined : pos, by: m.by && m.by * sr, loop: m.loop && { from: m.loop.from * sr, to: m.loop.to * sr } })
    if (m.on !== undefined) this.on = m.on
    this.last = { at, pos, rate: m.glide ? this.last.rate : (m.rate ?? this.last.rate) }
    this.tell('change')
  }
  /** The place of the track at a moment of the desk. */
  posAt(t: number) {
    const { sampleRate: sr } = this.ctx
    const { at, pos, rate } = this.last
    const p = this.on ? (pos + (t * sr - at) * rate) / sr : pos / sr
    const o = this.loop
    return o && p >= o.to ? o.from + ((p - o.from) % (o.to - o.from)) : p
  }

  /** To a point, at once. Keeping the beat, it arrives there as far from it as the track was from its own. */
  async jump(to: number, keep: boolean) {
    const held = await this.hold()
    this.loop = null
    if (!held) return void (this.el.currentTime = to)
    const at = this.ctx.currentTime + 0.01
    let pos = to
    if (this.on && keep && this.beat) {
      const { period } = this.beat
      const off = (this.posAt(at) - to) / period
      pos += (off - Math.round(off)) * period
    }
    if (this.on && this.with && !this.with.paused) pos = this.inTime(this.with, at, pos)
    this.say({ pos: this.on ? Math.max(0, pos - (keep && this.beat ? 0 : FADE)) : to, loop: null, at })
  }
  /** Repeats some bars from the beat that is playing. False when there is no room for them. */
  async repeat(bars: number, keep: boolean) {
    if (!this.beat || !(await this.hold())) return false
    const { first, period } = this.beat
    const now = this.posAt(this.ctx.currentTime)
    let from = this.loop?.from
    if (from === undefined) from = keep ? first + Math.floor((now - first) / period + 0.15) * period : now
    from = from < 0 ? from + Math.ceil(-from / period) * period : from
    const to = from + bars * 4 * period
    if (to > this.long) return false
    this.loop = { from, to, bars }
    this.say({ loop: this.loop })
    return true
  }
  leave() {
    if (!this.loop) return
    const pos = this.currentTime
    this.loop = null
    this.say({ loop: null })
    this.last.pos = pos * this.ctx.sampleRate
  }
  /** A little forward or back, without a hole. */
  async nudge(by: number) {
    if (await this.hold()) this.say({ by })
  }
  /** At another speed, with the same pitch. Little by little nobody notices. */
  async speed(rate: number, slowly = false) {
    if (!(await this.hold())) return
    this.with = null
    this.rate = rate
    this.say({ rate, glide: slowly ? 0.01 : undefined })
  }
  /** The place nearest to `pos` where this track beats together with another. */
  private inTime(o: Player, at: number, pos: number) {
    const mine = this.beat!
    const other = o.beat!
    const each = (mine.period / this.rate) * o.rate // one of my beats, in seconds of the other track
    const away = (o.posAt(at) - other.first) / each - (pos - mine.first) / mine.period
    return Math.max(0, pos + (away - Math.round(away)) * mine.period)
  }
  /** The speed at which this track has the beat of another, whose beats may be twice as many, or half. 0: too far. */
  toMatch(o: Player) {
    if (!this.beat || !o.beat) return 0
    let r = (this.beat.period * o.rate) / o.beat.period
    while (r > Math.SQRT2) r /= 2
    while (r < Math.SQRT1_2) r *= 2
    return Math.abs(r - 1) <= STRETCH ? r : 0
  }
  /** Brings this track to the beat of another. */
  async match(o: Player) {
    const rate = this.toMatch(o)
    if (!rate || !(await o.hold()) || !(await this.hold())) return false
    this.rate = rate
    this.with = o
    const at = this.ctx.currentTime + SOON
    if (this.on && !o.paused) this.say({ rate, pos: this.inTime(o, at, this.posAt(at)), at })
    else this.say({ rate })
    return true
  }
}
