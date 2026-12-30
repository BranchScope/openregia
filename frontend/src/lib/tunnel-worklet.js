// The two ends of the tunnel of a guest, in the thread of the sound. Plain JavaScript: the browser loads this file as it is.

/** Takes the sound out, 20 thousandths of a second at a time, at the pace asked for. */
class Take extends AudioWorkletProcessor {
  constructor({ processorOptions: o }) {
    super()
    this.step = sampleRate / o.rate
    this.channels = o.channels
    this.size = Math.round(o.rate / 50)
    this.fresh()
    this.at = 0
    this.last = new Float32Array(o.channels)
    this.port.onmessage = () => (this.over = true)
  }
  fresh() {
    this.out = new Float32Array(this.size * this.channels)
    this.n = 0
  }
  process([input]) {
    const n = input[0]?.length ?? 128
    // Between two samples there is a straight line: at.. counts from the last sample of the block before.
    for (; this.at < n; this.at += this.step) {
      const i = Math.floor(this.at), k = this.at - i
      for (let c = 0; c < this.channels; c++) {
        const x = input[Math.min(c, input.length - 1)]
        const a = i === 0 ? this.last[c] : x ? x[i - 1] : 0
        this.out[this.n * this.channels + c] = a + ((x ? x[i] : 0) - a) * k
      }
      if (++this.n === this.size) {
        this.port.postMessage(this.out, [this.out.buffer])
        this.fresh()
      }
    }
    this.at -= n
    for (let c = 0; c < this.channels; c++) this.last[c] = input[Math.min(c, input.length - 1)]?.[n - 1] ?? 0
    return !this.over
  }
}

/** Puts it back in time: it keeps a little aside, and runs a hair faster or slower so that the store never runs out nor grows. */
class Give extends AudioWorkletProcessor {
  constructor() {
    super()
    this.parts = []
    this.held = 0 // seconds kept aside
    this.goal = 0.12
    this.at = 0
    this.flowing = false
    this.port.onmessage = ({ data }) => {
      if (!data) return (this.over = true)
      this.parts.push(data)
      this.held += data.sound.length / data.channels / data.rate
      while (this.held > this.goal + 0.5) this.drop() // after a hiccup of the network: better a skip than a delay that stays
    }
  }
  drop() {
    const p = this.parts.shift()
    this.held -= p.sound.length / p.channels / p.rate
    this.at = 0
  }
  process(_, [output]) {
    if (!this.flowing && this.held >= this.goal) this.flowing = true
    if (this.flowing)
      for (let i = 0; i < output[0].length; i++) {
        let p = this.parts[0]
        while (p && this.at >= p.sound.length / p.channels) {
          const left = this.at - p.sound.length / p.channels
          this.drop()
          this.at = left
          p = this.parts[0]
        }
        if (!p) {
          this.flowing = false
          this.goal = Math.min(0.4, this.goal + 0.04) // this network needs more
          break
        }
        const j = Math.floor(this.at), k = this.at - j, n = p.sound.length / p.channels
        for (let c = 0; c < output.length; c++) {
          const s = Math.min(c, p.channels - 1), a = p.sound[j * p.channels + s]
          const b = j + 1 < n ? p.sound[(j + 1) * p.channels + s] : (this.parts[1]?.sound[s] ?? a)
          output[c][i] = a + (b - a) * k
        }
        this.at += (p.rate / sampleRate) * (1 + Math.max(-0.01, Math.min(0.01, (this.held - this.goal) * 0.05)))
      }
    return !this.over
  }
}
registerProcessor('tunnel-take', Take)
registerProcessor('tunnel-give', Give)
