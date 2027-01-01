import { loudest } from './meter'

// One channel of the full mixer. As long as nobody touches its knobs the sound goes straight through, as it always did.

export type Band = 'low' | 'mid' | 'high'
export interface Knobs {
  gain: number // decibels, like the three below
  low: number
  mid: number
  high: number
  filter: number // from -1, only the deep sounds are left, to 1, only the sharp ones
  cut: Band[] // bands that are off
}
export const bands: Band[] = ['high', 'mid', 'low'] // from the top, as on every mixer
export const LEAST = -24
export const MOST = 9
export const GAIN = 12
export const flat = (): Knobs => ({ gain: 0, low: 0, mid: 0, high: 0, filter: 0, cut: [] })

const LOW = 250 // Hz: where the basses end
const HIGH = 2500 // and where the trebles begin
const BUTTER = -3.0103 // in decibels, as the browser wants it: two in a row add up to the whole sound

export class Strip {
  readonly input: GainNode
  readonly output: GainNode
  now = flat()
  private dry: GainNode
  private wet?: { gain: GainNode; end: GainNode; band: Record<Band, GainNode>; down: BiquadFilterNode[]; up: BiquadFilterNode[] }
  private meter?: AnalyserNode
  private rest = 0

  constructor(private ctx: BaseAudioContext) {
    this.input = ctx.createGain()
    this.dry = ctx.createGain()
    this.output = ctx.createGain()
    this.input.connect(this.dry).connect(this.output)
  }
  get used() {
    const k = this.now
    return !!(k.gain || k.low || k.mid || k.high || k.filter || k.cut.length)
  }
  set(v: Partial<Knobs>) {
    this.now = { ...this.now, ...v }
    clearTimeout(this.rest)
    const was = !!this.wet
    if (!was && !this.used) return
    const w = (this.wet ??= this.build())
    const k = this.now
    const db = (x: number) => 10 ** (x / 20)
    const to = (p: AudioParam, x: number, s = 0.015) => {
      p.cancelScheduledValues(this.ctx.currentTime)
      if (was) p.setTargetAtTime(x, this.ctx.currentTime, s)
      else p.value = x
    }
    to(w.gain.gain, db(k.gain))
    for (const b of bands) to(w.band[b].gain, k.cut.includes(b) ? 0 : db(k[b]))
    const top = this.ctx.sampleRate / 2
    for (const f of w.down) to(f.frequency, k.filter < 0 ? 18_000 * (120 / 18_000) ** -k.filter : top)
    for (const f of w.up) to(f.frequency, k.filter > 0 ? 25 * (7000 / 25) ** k.filter : 0)
    this.swap(this.used)
  }
  /** From the straight way to the one with the knobs, or back. */
  private swap(on: boolean) {
    const t = this.ctx.currentTime
    for (const [g, v] of [[this.dry.gain, on ? 0 : 1], [this.wet!.end.gain, on ? 1 : 0]] as const) {
      g.cancelScheduledValues(t)
      g.setTargetAtTime(v, t, on ? 0.01 : 0.04)
    }
    if (on) return
    this.rest = window.setTimeout(() => {
      this.input.disconnect(this.wet!.gain)
      this.wet!.end.disconnect()
      this.wet = undefined
    }, 800)
  }
  private build() {
    const g = () => this.ctx.createGain()
    const f = (type: BiquadFilterType, at: number, q = BUTTER) => {
      const x = Object.assign(this.ctx.createBiquadFilter(), { type })
      x.frequency.value = at
      x.Q.value = q
      return x
    }
    const two = (type: BiquadFilterType, at: number) => [f(type, at), f(type, at)]
    const row = (...l: AudioNode[]) => void l.reduce((a, b) => a.connect(b))
    const gain = g()
    const sum = g()
    const end = g()
    end.gain.value = 0
    const band = { low: g(), mid: g(), high: g() }
    row(gain, ...two('lowpass', LOW), f('allpass', HIGH, Math.SQRT1_2), band.low, sum) // the allpass keeps it in step with the other two
    const above = two('highpass', LOW)
    row(gain, ...above)
    row(above[1], ...two('lowpass', HIGH), band.mid, sum)
    row(above[1], ...two('highpass', HIGH), band.high, sum)
    const down = two('lowpass', this.ctx.sampleRate / 2)
    const up = two('highpass', 0)
    row(sum, ...down, ...up, end, this.output)
    this.input.connect(gain)
    return { gain, end, band, down, up }
  }
  /** Peak level from 0 to 1. It is measured only where somebody looks. */
  level() {
    if (!this.meter) {
      this.meter = Object.assign(this.ctx.createAnalyser(), { fftSize: 1024 })
      this.output.connect(this.meter)
    }
    return loudest(this.meter)
  }
}
