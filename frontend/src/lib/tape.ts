import { deskWorklet } from './deck'

// The last seconds of the show, in the memory of this page and nowhere else.

export const KEPT = 30
const EDGE = 0.005 // seconds: a piece that is cut out does not click

export class Tape {
  private parts: Int16Array<ArrayBuffer>[] = [] // a tenth of a second each, left then right
  private node?: AudioWorkletNode
  private over = false

  constructor(private ctx: AudioContext, private from: AudioNode) {
    void deskWorklet(ctx).then(
      () => {
        if (this.over) return
        this.node = new AudioWorkletNode(ctx, 'tape', { numberOfOutputs: 0 })
        this.node.port.onmessage = (e) => {
          this.parts.push(e.data)
          if (this.parts.length > KEPT * 10) this.parts.shift()
        }
        from.connect(this.node)
      },
      () => undefined,
    )
  }
  get seconds() {
    return this.parts.length / 10
  }
  close() {
    this.over = true
    if (this.node) this.from.disconnect(this.node)
    this.parts = []
  }
  /** What was thrown away before anybody heard it must not come back from here. */
  forget() {
    this.parts = []
  }
  /** What there is, as a sound of its own. */
  take(): AudioBuffer | null {
    const n = this.parts[0]?.length / 2
    if (!n) return null
    const b = this.ctx.createBuffer(2, n * this.parts.length, this.ctx.sampleRate)
    this.parts.forEach((p, i) => {
      for (const c of [0, 1]) b.getChannelData(c).set(Float32Array.from(p.subarray(c * n, (c + 1) * n), (v) => v / 32767), i * n)
    })
    return b
  }
}

/** A piece of a sound, after another one if there is any. */
export function cut(ctx: BaseAudioContext, b: AudioBuffer, from: number, to: number, before?: AudioBuffer) {
  const sr = b.sampleRate
  const a = Math.max(0, Math.round(from * sr))
  const n = Math.max(1, Math.min(b.length, Math.round(to * sr)) - a)
  const lead = before?.length ?? 0
  const edge = Math.min(n / 2, EDGE * sr)
  const out = ctx.createBuffer(2, lead + n, sr)
  for (const c of [0, 1]) {
    const x = out.getChannelData(c)
    if (before) x.set(before.getChannelData(Math.min(c, before.numberOfChannels - 1)))
    x.set(b.getChannelData(Math.min(c, b.numberOfChannels - 1)).subarray(a, a + n), lead)
    for (let i = 0; i < edge; i++) {
      x[lead + i] *= i / edge
      x[lead + n - 1 - i] *= i / edge
    }
  }
  return out
}
/** How loud it is along the way, from 0 to 1. */
export function picture(b: AudioBuffer, n: number) {
  const x = b.getChannelData(0)
  const y = b.getChannelData(1)
  return Array.from({ length: n }, (_, i) => {
    let top = 0
    for (let j = Math.floor((i / n) * x.length); j < ((i + 1) / n) * x.length; j += 4) top = Math.max(top, Math.abs(x[j]), Math.abs(y[j]))
    return Math.min(1, top)
  })
}
/** A WAV file, as good as what was on air. */
export function wav(b: AudioBuffer) {
  const n = b.length
  const v = new DataView(new ArrayBuffer(44 + n * 4))
  const word = (at: number, s: string) => [...s].forEach((c, i) => v.setUint8(at + i, c.charCodeAt(0)))
  word(0, 'RIFF')
  v.setUint32(4, 36 + n * 4, true)
  word(8, 'WAVEfmt ')
  v.setUint32(16, 16, true)
  v.setUint16(20, 1, true)
  v.setUint16(22, 2, true)
  v.setUint32(24, b.sampleRate, true)
  v.setUint32(28, b.sampleRate * 4, true)
  v.setUint16(32, 4, true)
  v.setUint16(34, 16, true)
  word(36, 'data')
  v.setUint32(40, n * 4, true)
  const l = b.getChannelData(0)
  const r = b.getChannelData(1)
  for (let i = 0; i < n; i++) {
    v.setInt16(44 + i * 4, Math.max(-1, Math.min(1, l[i])) * 32767, true)
    v.setInt16(46 + i * 4, Math.max(-1, Math.min(1, r[i])) * 32767, true)
  }
  return new Blob([v], { type: 'audio/wav' })
}
