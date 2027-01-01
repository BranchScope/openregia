import type { Ear } from './types'

/** What one wants to hear: see core/tryout.go. */
export interface EarTrial { target: string; sound: '' | 'plain' | 'ear'; ear: Ear }
export interface EarView {
  on: 'off' | 'starting' | 'playing'
  title: string
  artist: string
  louder: number // dB, of after over before
  cut: boolean // peaks that the limiter did not hold
  error: string
}
export const silent: EarView = { on: 'off', title: '', artist: '', louder: 0, cut: false, error: '' }

const ASIDE = 0.25 // seconds: little, because what one hears has to follow the hand that moves a slider

/**
 * The same music twice at the same moment, as it sounds now and as it would: one of the two is heard, and going from one to the other
 * takes no time. It is made of short pieces one after the other, because an AudioWorklet wants HTTPS and many radios do not have it.
 */
export class EarPlayer {
  private ctx: AudioContext
  private sides: GainNode[]
  private ws: WebSocket
  private next = 0
  private view: EarView = { ...silent, on: 'starting' }
  private was = { cut: 0, at: 0 }
  private loud = [0, 0] // dB, to hear them at the same volume

  constructor(url: string, private rate: number, trial: EarTrial, private after: boolean, private even: boolean, private tell: (v: EarView) => void, media = 0) {
    this.ctx = new AudioContext({ sampleRate: rate, latencyHint: 'interactive' })
    this.sides = [this.ctx.createGain(), this.ctx.createGain()]
    for (const g of this.sides) g.connect(this.ctx.destination)
    void this.ctx.resume()
    this.mix(0)
    this.ws = new WebSocket(url.replace(/^http/, 'ws'))
    this.ws.binaryType = 'arraybuffer'
    this.ws.onopen = () => this.ws.send(JSON.stringify({ ...trial, media }))
    this.ws.onmessage = (e) => (typeof e.data === 'string' ? this.said(JSON.parse(e.data)) : this.play(new Int16Array(e.data)))
    this.ws.onclose = () => this.end()
    this.say({})
  }

  private say(x: Partial<EarView>) {
    this.view = { ...this.view, ...x }
    this.tell(this.view)
  }

  private said(m: any) {
    if (m.type === 'error') return this.say({ error: m.message })
    const heard = m.before > -60 && m.after > -60
    const louder = heard ? m.after - m.before : this.view.louder
    this.loud = [Math.min(louder, 0), Math.min(-louder, 0)] // the louder one comes down: nothing is pushed up
    this.mix(0.2)
    const now = Date.now()
    let { cut } = this.view
    if (now - this.was.at > 2000) {
      cut = this.was.at > 0 && m.cut - this.was.cut > 200
      this.was = { cut: m.cut, at: now }
    }
    this.say({ title: m.title, artist: m.artist, louder, cut })
  }

  private play(x: Int16Array<ArrayBuffer>) {
    const n = x.length / 4
    const now = this.ctx.currentTime
    if (this.next < now + 0.02) this.next = now + ASIDE
    if (this.next > now + 1.5) return // it came all together, after a stop
    this.sides.forEach((out, side) => {
      const b = this.ctx.createBuffer(2, n, this.rate)
      for (let c = 0; c < 2; c++) {
        const to = b.getChannelData(c)
        for (let i = 0, k = side * 2 + c; i < n; i++, k += 4) to[i] = x[k] / 32768
      }
      const s = this.ctx.createBufferSource()
      s.buffer = b
      s.connect(out)
      s.start(this.next)
    })
    this.next += n / this.rate
    if (this.view.on !== 'playing') this.say({ on: 'playing' })
  }

  private mix(slow: number) {
    this.sides.forEach((g, i) => {
      const v = (i === 1) === this.after ? (this.even ? 10 ** (this.loud[i] / 20) : 1) : 0
      g.gain.setTargetAtTime(v, this.ctx.currentTime, slow || 0.008)
    })
  }

  hear(after: boolean) { this.after = after; this.mix(0) }
  same(even: boolean) { this.even = even; this.mix(0.05) }
  change(t: EarTrial) { if (this.ws.readyState === 1) this.ws.send(JSON.stringify({ type: 'change', ...t })) }
  another(media = 0) { if (this.ws.readyState === 1) this.ws.send(JSON.stringify({ type: 'play', media })) }

  private end() {
    if (this.ctx.state !== 'closed') void this.ctx.close()
    this.say({ on: 'off' })
  }
  stop() {
    this.ws.onmessage = this.ws.onclose = null
    this.ws.close()
    this.end()
  }
}
