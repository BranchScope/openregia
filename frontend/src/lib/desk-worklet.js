// Two helpers of the desk, in the thread of the sound. Plain JavaScript: the browser loads this file as it is.
// "deck" plays a track from memory: it jumps, repeats and changes speed without losing a sample, and keeps the pitch.
// "tape" hands over what went on air, a tenth of a second at a time.

const FADE = Math.round(sampleRate * 0.005) // from one place of the track to another
const HOP = Math.round(sampleRate * 0.02) // at another speed the sound is made of pieces this long, laid one over the other
const LOOK = Math.round(sampleRate * 0.006) // how far from its place a piece may be, before the next one is looked for elsewhere
const HEAR = 4096 // what is compared to find where the other player is
const AROUND = Math.round(sampleRate * 0.25)
const rise = Float32Array.from({ length: HOP }, (_, i) => Math.sin((Math.PI / 2) * ((i + 0.5) / HOP)) ** 2)

/** One reading of the track. When the deck jumps, the old one fades out while the new one comes in. */
class Voice {
  constructor() {
    this.gain = 0
    this.to = 0
    this.l = new Float32Array(HOP)
    this.r = new Float32Array(HOP)
    this.i = HOP
    this.next = 0 // where the sound would go on by itself
  }
  start(pos) {
    this.next = Math.round(pos)
    this.i = HOP
    this.to = 1
  }
  fill(t, pos, rate) {
    const a = this.next, l = this.l, r = this.r
    const b = rate === 1 ? a : t.fit(a, Math.round(pos))
    for (let i = 0; i < HOP; i++) {
      const w = b === a ? 0 : rise[i]
      l[i] = (at(t.l, a + i) * (1 - w) + (w && at(t.l, b + i) * w)) / 16384
      r[i] = (at(t.r, a + i) * (1 - w) + (w && at(t.r, b + i) * w)) / 16384
    }
    this.next = b + HOP
    this.i = 0
  }
}
const at = (x, i) => (i >= 0 && i < x.length ? x[i] : 0)

class Deck extends AudioWorkletProcessor {
  constructor() {
    super()
    this.voices = [new Voice(), new Voice(), new Voice()]
    this.l = this.r = new Int16Array(0)
    this.clear()
    this.port.onmessage = ({ data: m }) => {
      if (m.do === 'track') {
        this.clear()
        this.l = m.l
        this.r = m.r ?? m.l
        this.old = false
      } else if (m.do === 'empty') {
        this.clear()
        this.old = true // it goes away once it has faded out
      }
      else if (m.do === 'hear') this.ear = { x: new Float32Array(HEAR), n: 0, at: 0, shift: m.shift }
      else {
        this.plan.push(m)
        this.plan.sort((a, b) => a.at - b.at)
      }
    }
  }
  clear() {
    this.pos = 0 // where the track should be, in samples. The pieces of a changed speed move around it
    this.rate = this.want = 1
    this.step = 1
    this.on = false
    this.loop = null
    this.plan = []
    this.told = 0
    this.ear = null
    for (const v of this.voices) v.to = 0
  }
  go(pos) {
    let free = this.voices[0]
    for (const v of this.voices) {
      v.to = 0
      if (v.gain < free.gain) free = v
    }
    free.gain = 0
    free.start(pos)
    this.head = free
  }
  run(m, now) {
    if (m.pos !== undefined && m.at && m.on !== false) m.pos += Math.max(0, now - m.at) * (m.rate ?? this.rate) // it arrived late
    if (m.loop !== undefined) this.loop = m.loop
    if (m.rate !== undefined) {
      this.want = m.rate
      this.step = m.glide ? m.glide / sampleRate : 9
    }
    let to = m.pos ?? (m.by ? this.pos + m.by : undefined)
    const o = this.loop
    if (o && (to ?? this.pos) >= o.to) to = o.from + (((to ?? this.pos) - o.from) % (o.to - o.from))
    if (to !== undefined) this.pos = Math.max(0, to)
    const was = this.on
    if (m.on !== undefined) this.on = m.on
    if (this.on && (!was || to !== undefined)) this.go(this.pos)
    if (!this.on) for (const v of this.voices) v.to = 0
    this.told = 0
  }
  /** The place around `near` that goes on best from `a`. Close enough, it just goes on: the fewer the seams, the better it sounds. */
  fit(a, near) {
    if (Math.abs(a - near) <= LOOK) return a
    let best = near, most = -Infinity
    const look = (from, to, step, every) => {
      for (let s = from; s <= to; s += step) {
        let xy = 0, yy = 1
        for (let i = 0; i < HOP; i += every) {
          const x = at(this.l, a + i) + at(this.r, a + i), y = at(this.l, s + i) + at(this.r, s + i)
          xy += x * y
          yy += y * y
        }
        const v = xy / Math.sqrt(yy)
        if (v > most) (most = v), (best = s)
      }
    }
    look(near, near, 1, 6) // in the silence all places are the same
    const far = Math.round(LOOK * 1.75) // past the middle, or the track would always be early, or late
    look(near - (a > near ? far : 0), near + (a > near ? 0 : far), 6, 6)
    look(best - 5, best + 5, 1, 3)
    return best
  }
  /** Writes down what the other player is playing, and what the track has around there: the page finds the exact place. */
  listen(input) {
    const e = this.ear
    if (!e.n) e.at = currentFrame
    const l = input[0], r = input[1] ?? l
    for (let i = 0; i < 128 && e.n < HEAR; i++) e.x[e.n++] = l ? (l[i] + r[i]) / 2 : 0
    if (e.n < HEAR) return
    this.ear = null
    const from = Math.round(e.at + e.shift) - AROUND
    const y = new Float32Array(HEAR + 2 * AROUND)
    for (let i = 0; i < y.length; i++) y[i] = (at(this.l, from + i) + at(this.r, from + i)) / 32768
    this.port.postMessage({ heard: { at: e.at, x: e.x, from, y } }, [e.x.buffer, y.buffer])
  }
  process([input], [out]) {
    if (this.ear) this.listen(input)
    const [l, r] = out, n = l.length
    if (this.on || this.plan.length || this.voices.some((v) => v.gain > 0))
      for (let i = 0; i < n; i++) {
        while (this.plan.length && this.plan[0].at <= currentFrame + i) this.run(this.plan.shift(), currentFrame + i)
        let x = 0, y = 0
        for (const v of this.voices) {
          if (!v.gain && !v.to) continue
          if (v.i >= HOP) v.fill(this, this.pos, v === this.head ? this.rate : 1)
          x += v.l[v.i] * v.gain
          y += v.r[v.i++] * v.gain
          v.gain = v.to ? Math.min(1, v.gain + 1 / FADE) : Math.max(0, v.gain - 1 / FADE)
        }
        l[i] = x
        r[i] = y
        if (!this.on) continue
        if (this.rate !== this.want) this.rate = this.rate < this.want ? Math.min(this.want, this.rate + this.step) : Math.max(this.want, this.rate - this.step)
        this.pos += this.rate
        const o = this.loop
        // The new reading begins a little before the loop does: its first beat is whole.
        if (o && this.pos >= o.to - FADE * this.rate && this.pos < o.to) {
          this.pos -= o.to - o.from
          this.go(this.pos)
        } else if (this.pos >= this.l.length) {
          this.on = false
          for (const v of this.voices) v.to = 0
          this.tell(i)
          this.port.postMessage({ ended: true })
        }
      }
    else if (this.old) {
      this.l = this.r = new Int16Array(0)
      this.old = false
    }
    if (this.on ? currentFrame >= this.told : !this.told) this.tell(n)
    return true
  }
  tell(i) {
    this.told = currentFrame + sampleRate / 20
    this.port.postMessage({ at: currentFrame + i, pos: this.pos, on: this.on, rate: this.rate })
  }
}
registerProcessor('deck', Deck)

const PIECE = Math.round(sampleRate / 10)
class Tape extends AudioWorkletProcessor {
  constructor() {
    super()
    this.fresh()
  }
  fresh() {
    this.b = new Int16Array(PIECE * 2) // left, then right
    this.n = 0
  }
  process([input]) {
    const l = input[0], r = input[1] ?? l
    for (let i = 0; i < 128; i++) {
      this.b[this.n] = l ? Math.max(-1, Math.min(1, l[i])) * 32767 : 0
      this.b[PIECE + this.n++] = l ? Math.max(-1, Math.min(1, r[i])) * 32767 : 0
      if (this.n < PIECE) continue
      this.port.postMessage(this.b, [this.b.buffer])
      this.fresh()
    }
    return true
  }
}
registerProcessor('tape', Tape)
