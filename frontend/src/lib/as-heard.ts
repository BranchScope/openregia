// How the station sounds on what people listen with. The same curves make the sound and the sentences about what is lost: see lost().

export type WayId = 'as_is' | 'phone' | 'laptop' | 'kitchen' | 'car' | 'buds' | 'shop' | 'mono'
type Kind = 'lowpass' | 'highpass' | 'peaking' | 'lowshelf' | 'highshelf'
/** Kind, where, how wide (for the passes: how high the corner is, in dB), how many decibels. */
export type Curve = [Kind, number, number, number?]
export interface Way {
  /** 0: mono. 1: the two sides as they are. */
  width: number
  curves: Curve[]
  /** What is around: its level under the loudest parts, in dB. */
  noise?: { kind: 'road' | 'people'; under: number }
  /** Seconds that the room goes on for. */
  room?: number
}
// Two in a row with these corners make a slope of 24 dB for each octave.
const STEEP = [-5.33, 2.32] as const
const steep = (kind: 'lowpass' | 'highpass', at: number): Curve[] => STEEP.map((q) => [kind, at, q])

export const WAYS: Record<WayId, Way> = {
  as_is: { width: 1, curves: [] },
  phone: { width: 0, curves: [...steep('highpass', 380), ['peaking', 950, 1.4, 4], ['peaking', 3200, 1.1, 4], ['peaking', 550, 1.2, -2], ['lowpass', 12500, -3]] },
  laptop: { width: 0.6, curves: [...steep('highpass', 190), ['peaking', 420, 1, -3], ['peaking', 1400, 1, 3], ['peaking', 5200, 1.2, 3], ['lowpass', 15000, -3]] },
  kitchen: { width: 0, curves: [['highpass', 130, 1], ['peaking', 230, 1, 4], ['peaking', 1600, 0.9, 3], ['highshelf', 6000, 0, -4], ['lowpass', 8500, -3]] },
  car: { width: 0.8, curves: [['lowshelf', 90, 0, 5], ['peaking', 380, 1, -3], ['peaking', 2400, 1, 2], ['lowpass', 15500, -3]], noise: { kind: 'road', under: 12 } },
  buds: { width: 1, curves: [['highpass', 90, 0], ['lowshelf', 160, 0, -5], ['peaking', 3200, 1.1, 7], ['peaking', 7800, 2, 4], ['lowpass', 14500, -3]] },
  shop: { width: 0, curves: [...steep('highpass', 150), ['peaking', 1200, 0.9, 3], ['highshelf', 7000, 0, -5], ['lowpass', 11000, -3]], noise: { kind: 'people', under: 16 }, room: 1.1 },
  mono: { width: 0, curves: [] },
}

/** Thirds of an octave, from 25 Hz to 16 kHz. */
export const BANDS = Array.from({ length: 29 }, (_, i) => 1000 * 2 ** ((i - 16) / 3))
/** About what popular music has in each of them, in dB. */
const USUAL: [number, number][] = [[25, -14], [40, -5], [63, 0], [100, 0], [125, -2], [200, -5], [315, -6], [500, -7], [1000, -9], [2000, -11.5], [4000, -14], [8000, -18], [12500, -24], [16000, -32]]
const between = (l: [number, number][], f: number) => {
  const i = l.findIndex(([x]) => x >= f)
  if (i < 1) return l[i < 0 ? l.length - 1 : 0][1]
  const [[a, x], [b, y]] = [l[i - 1], l[i]]
  return x + ((y - x) * Math.log(f / a)) / Math.log(b / a)
}
const power = (db: number) => 10 ** (db / 10)
const db = (p: number) => 10 * Math.log10(p + 1e-12)
const sum = (l: number[]) => l.reduce((a, b) => a + b, 0)

/** How much a curve changes a tone, in dB: the same arithmetic as a BiquadFilterNode. */
export function bends([kind, at, q, gain = 0]: Curve, f: number, rate = 48000) {
  const w = (2 * Math.PI * at) / rate
  const [c, s, A] = [Math.cos(w), Math.sin(w), 10 ** (gain / 40)]
  const shelf = 2 * Math.sqrt(A) * (s / 2) * Math.SQRT2
  const a = kind === 'peaking' ? s / (2 * q) : s / (2 * 10 ** (q / 20))
  const [b0, b1, b2, a0, a1, a2] = {
    lowpass: [(1 - c) / 2, 1 - c, (1 - c) / 2, 1 + a, -2 * c, 1 - a],
    highpass: [(1 + c) / 2, -1 - c, (1 + c) / 2, 1 + a, -2 * c, 1 - a],
    peaking: [1 + a * A, -2 * c, 1 - a * A, 1 + a / A, -2 * c, 1 - a / A],
    lowshelf: [A * (A + 1 - (A - 1) * c + shelf), 2 * A * (A - 1 - (A + 1) * c), A * (A + 1 - (A - 1) * c - shelf), A + 1 + (A - 1) * c + shelf, -2 * (A - 1 + (A + 1) * c), A + 1 + (A - 1) * c - shelf],
    highshelf: [A * (A + 1 + (A - 1) * c + shelf), -2 * A * (A - 1 + (A + 1) * c), A * (A + 1 + (A - 1) * c - shelf), A + 1 - (A - 1) * c + shelf, 2 * (A - 1 - (A + 1) * c), A + 1 - (A - 1) * c - shelf],
  }[kind]
  const x = (2 * Math.PI * f) / rate
  const size = (p: number, q1: number, r: number) => (p + q1 * Math.cos(x) + r * Math.cos(2 * x)) ** 2 + (q1 * Math.sin(x) + r * Math.sin(2 * x)) ** 2
  return db(size(b0, b1, b2) / size(a0, a1, a2))
}
/** How the ear weighs each band: ITU-R BS.1770. */
const EAR = BANDS.map((f) => bends(['highpass', 38.1, -6], f) + bends(['highshelf', 1682, 0, 4], f))
/** The weighting of who measures noise, A, which hears little bass. */
const SOFT = (f: number) => 2 + 20 * Math.log10((12194 ** 2 * f ** 4) / ((f ** 2 + 20.6 ** 2) * Math.sqrt((f ** 2 + 107.7 ** 2) * (f ** 2 + 737.9 ** 2)) * (f ** 2 + 12194 ** 2)))
/** For how much of a sound is bass: the ear hears more of it when it is loud, so halfway between the two. */
const HALF = BANDS.map((f, i) => (SOFT(f) + EAR[i]) / 2)
const SHAPE = Object.fromEntries(Object.entries(WAYS).map(([id, w]) => [id, BANDS.map((f) => sum(w.curves.map((c) => bends(c, f))))])) as Record<WayId, number[]>

/** How loud something is once it has gone through: all is the two sides together, mono is what is the same in both. */
export function through(id: WayId, all: number[], mono: number[], ear = true) {
  const w = WAYS[id].width ** 2
  return db(sum(all.map((p, i) => (mono[i] + w * Math.max(0, p - mono[i])) * power(SHAPE[id][i] + (ear ? EAR[i] : 0)))))
}
const usual = BANDS.map((f) => power(between(USUAL, f)))
const usualMono = usual.map((p) => p * 0.9)
/** What makes up for what each one takes away, so that one hears how it sounds and not how loud it is. */
export const makeup = (id: WayId) => Math.min(18, through('as_is', usual, usualMono) - through(id, usual, usualMono))

export interface Measured {
  seconds: number
  /** The power in each band. */
  all: number[]
  mono: number[]
  /** How loud it was in each tenth of a second, in dB. */
  loud: number[]
}
export type LostId = 'mono_voice' | 'mono_gone' | 'mono_bass' | 'mono_fine' | 'phone_bass' | 'phone_gone' | 'phone_fine' | 'car_lost' | 'car_fine' | 'buds_harsh' | 'buds_fine'
export interface Lost {
  id: LostId
  n: number
  tone: 'ok' | 'neutral' | 'amber' | 'lamp'
}
const part = (l: number[], from: number, to: number) => sum(l.filter((_, i) => BANDS[i] >= from && BANDS[i] < to))
/** Sides that have nothing to do with each other lose 3 dB in mono. More than this, and something cancels out. */
const CANCELS = 4
export const ENOUGH = 8 // seconds

/** What will not be heard, in numbers. */
export function lost(m: Measured): Lost[] {
  const out: Lost[] = []
  const whole = sum(m.all)
  if (!(whole > 0)) return out
  const down = (from: number, to: number) => (part(m.all, from, to) < whole / 1000 ? 0 : db(part(m.all, from, to)) - db(part(m.mono, from, to)))
  const [voice, bass] = [down(280, 3600), down(20, 180)]
  if (voice >= CANCELS) out.push({ id: voice >= 15 ? 'mono_gone' : 'mono_voice', n: Math.round(voice), tone: voice >= 6 ? 'lamp' : 'amber' })
  if (bass >= CANCELS) out.push({ id: 'mono_bass', n: Math.round(bass), tone: bass >= 6 ? 'lamp' : 'amber' })
  if (voice < CANCELS && bass < CANCELS) out.push({ id: 'mono_fine', n: 0, tone: 'ok' })

  const heard = m.all.map((p, i) => p * power(HALF[i]))
  const low = Math.round((100 * part(heard, 20, 280)) / sum(heard))
  out.push(low >= 80 ? { id: 'phone_gone', n: low, tone: 'lamp' } : low >= 12 ? { id: 'phone_bass', n: low, tone: low >= 50 ? 'amber' : 'neutral' } : { id: 'phone_fine', n: low, tone: 'ok' })

  // A second at a time: the pauses between two words are no loss.
  const seconds = Array.from({ length: Math.floor(m.loud.length / 10) }, (_, i) => db(sum(m.loud.slice(i * 10, i * 10 + 10).map(power)) / 10)).filter((x) => x > -60)
  if (seconds.length) {
    const top = [...seconds].sort((a, b) => b - a)[Math.floor(seconds.length / 20)]
    const under = Math.round((100 * seconds.filter((x) => x < top - WAYS.car.noise!.under).length) / seconds.length)
    out.push(under >= 10 ? { id: 'car_lost', n: under, tone: under >= 35 ? 'lamp' : 'amber' } : { id: 'car_fine', n: under, tone: 'ok' })
  }

  const edge = (l: number[]) => db(part(l, 2200, 5700)) - db(part(l, 280, 2200))
  const harsh = Math.round(edge(m.all) - edge(usual))
  out.push(harsh >= 5 && part(m.all, 280, 5700) > whole / 100 ? { id: 'buds_harsh', n: harsh, tone: harsh >= 10 ? 'lamp' : 'amber' } : { id: 'buds_fine', n: 0, tone: 'ok' })
  return out
}

// ---------------------------------------------------------------- the sound

/** What goes around a sound, made here: nothing is downloaded. */
function noise(ctx: BaseAudioContext, kind: 'road' | 'people', seconds = 6) {
  const n = Math.round(seconds * ctx.sampleRate)
  const b = ctx.createBuffer(2, n, ctx.sampleRate)
  const [low, high] = kind === 'road' ? [150, 30] : [1800, 250]
  const k = (f: number) => 1 - Math.exp((-2 * Math.PI * f) / ctx.sampleRate)
  for (let c = 0; c < 2; c++) {
    const x = b.getChannelData(c)
    let [a, d, e, all] = [0, 0, 0, 0]
    for (let i = 0; i < n; i++) {
      const w = Math.random() * 2 - 1
      a += k(low) * (w - a)
      d += k(low * 2) * (a - d)
      e += k(high) * (d - e)
      x[i] = d - e + (kind === 'road' ? w * 0.004 : 0)
      if (kind === 'people') x[i] *= 0.6 + 0.4 * Math.sin((2 * Math.PI * i * (3 + c)) / n) * Math.sin((2 * Math.PI * i * 11) / n)
      all += x[i] ** 2
    }
    const by = 1 / Math.sqrt(all / n)
    const join = Math.round(0.2 * ctx.sampleRate)
    for (let i = 0; i < n; i++) x[i] *= by * Math.min(1, i / join, (n - i) / join) // it goes round and round without a click
  }
  return b
}
function room(ctx: BaseAudioContext, seconds: number) {
  const n = Math.round(seconds * ctx.sampleRate)
  const b = ctx.createBuffer(2, n, ctx.sampleRate)
  for (let c = 0; c < 2; c++) {
    const x = b.getChannelData(c)
    for (let i = Math.round(0.012 * ctx.sampleRate); i < n; i++) x[i] = (Math.random() * 2 - 1) * 10 ** ((-3 * i) / n)
  }
  return b
}

/** A way of listening, between two points. around: how loud the noise has to be, in dB. */
export function build(ctx: BaseAudioContext, id: WayId, from: AudioNode, to: AudioNode) {
  const w = WAYS[id]
  const all: AudioNode[] = []
  const keep = <T extends AudioNode>(x: T) => (all.push(x), x)
  const into = keep(ctx.createGain())
  from.connect(into)
  let at: AudioNode = into
  if (w.width < 1) {
    const [split, join] = [keep(ctx.createChannelSplitter(2)), keep(ctx.createChannelMerger(2))]
    at.connect(split)
    for (const i of [0, 1])
      for (const k of [0, 1]) {
        const g = keep(ctx.createGain())
        g.gain.value = (1 + (i === k ? w.width : -w.width)) / 2
        split.connect(g, i)
        g.connect(join, 0, k)
      }
    at = join
  }
  for (const [type, f, q, gain = 0] of w.curves) {
    const x = keep(Object.assign(ctx.createBiquadFilter(), { type }))
    x.frequency.value = f
    x.Q.value = q
    x.gain.value = gain
    at.connect(x)
    at = x
  }
  const level = keep(ctx.createGain())
  level.gain.value = 10 ** (makeup(id) / 20)
  at.connect(level)
  at = level
  const end = keep(ctx.createGain())
  if (w.room) {
    const [far, wet] = [keep(ctx.createConvolver()), keep(ctx.createGain())]
    far.buffer = room(ctx, w.room)
    wet.gain.value = 0.55
    at.connect(far).connect(wet).connect(end)
  }
  at.connect(end)
  let around: GainNode | null = null
  let hiss: AudioBufferSourceNode | null = null
  if (w.noise) {
    hiss = keep(ctx.createBufferSource())
    hiss.buffer = noise(ctx, w.noise.kind)
    hiss.loop = true
    around = keep(ctx.createGain())
    around.gain.value = 10 ** ((-14 - w.noise.under) / 20)
    hiss.connect(around).connect(end)
    hiss.start()
  }
  end.connect(to)
  return {
    end,
    /** The one who listens turns the volume until the music is above the noise: it follows how loud the music is. */
    follow: (top: number) => around?.gain.setTargetAtTime(10 ** ((Math.max(-50, top) - w.noise!.under) / 20), ctx.currentTime, 1),
    close() {
      from.disconnect(into)
      hiss?.stop()
      for (const x of all) x.disconnect()
    },
  }
}

export interface HeardView {
  on: 'off' | 'starting' | 'playing' | 'failed'
  measured: Measured | null
}
const TICK = 100
const empty = (): Measured => ({ seconds: 0, all: BANDS.map(() => 0), mono: BANDS.map(() => 0), loud: [] })

/** Plays the station or a track as it is heard somewhere, and measures what goes in. */
export class HeardPlayer {
  private ctx = new AudioContext()
  private el = new Audio()
  private source: MediaElementAudioSourceNode
  private out: DynamicsCompressorNode
  private way: ReturnType<typeof build>
  private eyes: AnalyserNode[] = []
  private view: HeardView = { on: 'starting', measured: null }
  private m = empty()
  private timer: ReturnType<typeof setInterval>
  private ticks = 0
  private tell: (v: HeardView) => void

  constructor(url: string, loop: boolean, id: WayId, tell: (v: HeardView) => void) {
    this.tell = tell
    const { ctx, el } = this
    this.source = ctx.createMediaElementSource(el)
    this.out = ctx.createDynamicsCompressor() // so that what stands out does not crackle
    this.out.threshold.value = -2
    this.out.knee.value = 0
    this.out.ratio.value = 20
    this.out.attack.value = 0.002
    this.out.release.value = 0.15
    this.out.connect(ctx.destination)
    this.way = build(ctx, id, this.source, this.out)
    const split = ctx.createChannelSplitter(2)
    const two = ctx.createGain()
    two.channelCount = 2
    two.channelCountMode = 'explicit' // a mono file is the same on both sides
    const mono = ctx.createGain()
    mono.channelCount = 1
    mono.channelCountMode = 'explicit'
    this.source.connect(two)
    two.connect(split)
    two.connect(mono)
    this.eyes = [0, 1, 2].map((i) => {
      const a = ctx.createAnalyser()
      a.fftSize = 8192
      a.smoothingTimeConstant = 0
      if (i < 2) split.connect(a, i)
      else mono.connect(a)
      return a
    })
    el.onplaying = () => this.say({ on: 'playing' })
    el.onerror = () => this.say({ on: 'failed' })
    el.onended = () => this.stop()
    el.loop = loop
    el.src = url
    void ctx.resume()
    void el.play().catch(() => this.view.on !== 'off' && this.say({ on: 'failed' }))
    this.timer = setInterval(() => this.look(), TICK)
    tell(this.view)
  }

  private say(v: Partial<HeardView>) {
    this.view = { ...this.view, ...v }
    this.tell(this.view)
  }

  private look() {
    if (this.el.paused || this.view.on !== 'playing') return
    const step = this.ctx.sampleRate / 8192
    const [l, r, m] = this.eyes.map((a) => {
      const x = new Float32Array(a.frequencyBinCount)
      a.getFloatFrequencyData(x)
      const out = BANDS.map(() => 0)
      for (let i = 1; i < x.length; i++) {
        const k = Math.round(3 * Math.log2((i * step) / 1000)) + 16
        if (k >= 0 && k < out.length && x[i] > -200) out[k] += power(x[i])
      }
      return out
    })
    const all = l.map((p, i) => (p + r[i]) / 2)
    const loud = db(sum(all.map((p, i) => p * power(EAR[i])))) + 1.5 // what the window takes away, near enough
    if (loud < -65) return
    this.m = { seconds: this.m.seconds + TICK / 1000, all: this.m.all.map((p, i) => p + all[i]), mono: this.m.mono.map((p, i) => p + m[i]), loud: [...this.m.loud.slice(-6000), loud] }
    if (++this.ticks % 5) return
    const top = [...this.m.loud.slice(-200)].sort((a, b) => b - a)[Math.floor(Math.min(200, this.m.loud.length) / 20)]
    this.way.follow(top)
    this.say({ measured: this.m })
  }

  /** The same sound somewhere else, from one moment to the next. */
  change(id: WayId) {
    const was = this.way
    const t = this.ctx.currentTime
    this.way = build(this.ctx, id, this.source, this.out)
    this.way.end.gain.setValueAtTime(0, t)
    this.way.end.gain.linearRampToValueAtTime(1, t + 0.06)
    was.end.gain.setValueAtTime(1, t)
    was.end.gain.linearRampToValueAtTime(0, t + 0.06)
    setTimeout(() => was.close(), 200)
  }

  stop() {
    clearInterval(this.timer)
    this.el.onplaying = this.el.onerror = this.el.onended = null
    this.el.pause()
    this.el.removeAttribute('src')
    this.el.load()
    void this.ctx.close().catch(() => undefined)
    this.say({ on: 'off' })
  }
}
