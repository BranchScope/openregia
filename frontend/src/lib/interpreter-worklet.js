// The ears and the mouth of an interpreter, in the thread of the sound. Plain JavaScript: the browser loads this file as it is.
// The sound of the station comes with its place in the broadcast, 24000 samples a second. While it plays, the microphone is taken at
// the same pace: each sample of the voice leaves with the place of what was playing at that moment.

const RATE = 24000
const PIECE = 480 // 20 thousandths of a second

class Interpreter extends AudioWorkletProcessor {
  constructor() {
    super()
    this.parts = []
    this.at = 0 // the place being played
    this.goal = 0.15 // seconds kept aside
    this.flowing = false
    this.before = 0 // the last sample of the microphone, and the one before
    this.older = 0
    this.out = new Int16Array(PIECE)
    this.n = 0
    this.from = 0
    this.port.onmessage = ({ data }) => {
      if (!data) return (this.over = true)
      this.parts.push(data)
      if (this.held() > this.goal + 1) this.at = this.end() - this.goal * RATE // after a hiccup of the network: better a skip than a delay that stays
    }
  }
  end() {
    const p = this.parts.at(-1)
    return p ? p.at + p.pcm.length : this.at
  }
  held() {
    return (this.end() - (this.flowing ? this.at : (this.parts[0]?.at ?? 0))) / RATE
  }
  sample(k) {
    while (this.parts.length && k >= this.parts[0].at + this.parts[0].pcm.length) this.parts.shift()
    const p = this.parts[0]
    return p && k >= p.at ? p.pcm[k - p.at] / 32768 : 0
  }
  process([input], [output]) {
    const mic = input[0]
    if (!this.flowing && this.parts.length && this.held() >= this.goal) {
      this.flowing = true
      this.at = this.parts[0].at
    }
    for (let i = 0; i < output[0].length; i++) {
      const now = mic ? mic[i] : 0
      if (this.flowing) {
        if (this.at >= this.end()) {
          this.flowing = false
          this.goal = Math.min(0.6, this.goal + 0.05) // this network needs more
        } else {
          const k = Math.floor(this.at)
          const a = this.sample(k)
          const next = this.parts[0]?.pcm[k + 1 - this.parts[0].at]
          const v = a + ((next === undefined ? a : next / 32768) - a) * (this.at - k)
          for (const o of output) o[i] = v
          const then = this.at
          this.at += (RATE / sampleRate) * (1 + Math.max(-0.01, Math.min(0.01, (this.held() - this.goal) * 0.05)))
          for (let j = k + 1; j <= this.at; j++) { // one sample of the voice for each of the station
            const f = (j - then) / (this.at - then)
            this.say(j, (this.older + this.before) / 2 + ((this.before + now) / 2 - (this.older + this.before) / 2) * f)
          }
        }
      }
      this.older = this.before
      this.before = now
    }
    return !this.over
  }
  say(place, v) {
    if (this.n && place !== this.from + this.n) this.n = 0 // the station jumped: what was being put together has no place any more
    if (!this.n) this.from = place
    this.out[this.n++] = Math.max(-1, Math.min(1, v)) * 32767
    if (this.n < PIECE) return
    this.port.postMessage({ at: this.from, pcm: this.out }, [this.out.buffer])
    this.out = new Int16Array(PIECE)
    this.n = 0
  }
}
registerProcessor('interpreter', Interpreter)
