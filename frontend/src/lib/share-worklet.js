// Microphones that share one gain, in the thread of the sound (gain sharing, by Dan Dugan): who talks has all of it, the others
// nearly none, and the sum is always that of one open microphone. Plain JavaScript: the browser loads this file as it is.

const LEAST = 1e-3 // the share of who is silent, against who talks: -30 dB
const AHEAD = 512 // samples, 11 ms: the gain is there before the sound, so that not even a soft letter is lost
const QUIET = 1e-10 // a closed microphone: it takes no share

class Share extends AudioWorkletProcessor {
  constructor({ numberOfInputs: n }) {
    super()
    const s = (v) => new Float64Array(n).fill(v)
    this.power = s(0) // now: it rises at once, or the first syllable would be cut, and falls slowly, or the words would pump
    this.smooth = s(0)
    this.low = s(1) // the noise of the room: the least there was in the last seconds
    this.next = s(1)
    this.voice = s(3e-3) // how loud each one is when they talk: who is far from the microphone counts like the others
    this.gain = s(1)
    this.bass = s(0)
    this.share = s(0)
    this.left = 0
    this.past = Array.from({ length: n * 2 }, () => new Float32Array(AHEAD))
    this.at = 0
    const k = (ms) => 1 - Math.exp(-128 / sampleRate / (ms / 1000))
    this.k = { up: k(3), down: k(180), smooth: k(60), learn: k(1500), bass: 1 - Math.exp((-2 * Math.PI * 200) / sampleRate) }
    this.port.onmessage = () => (this.over = true)
    this.port.postMessage('ready')
  }
  process(inputs, outputs) {
    const { k, power, smooth, low, next, voice, gain, bass, share, past, at } = this
    if (--this.left <= 0) {
      this.left = Math.round((2 * sampleRate) / 128)
      low.set(next)
      next.fill(1)
    }
    let all = 0
    inputs.forEach(([x], i) => {
      let p = 0
      if (x) {
        let b = bass[i]
        for (const v of x) {
          b += k.bass * (v - b) // hum and footsteps are not somebody who talks
          p += (v - b) * (v - b)
        }
        bass[i] = b
        p /= x.length
      }
      if (p < QUIET && power[i] < QUIET) return void (share[i] = power[i] = smooth[i] = 0)
      power[i] += (p > power[i] ? k.up : k.down) * (p - power[i])
      smooth[i] += smooth[i] ? k.smooth * (p - smooth[i]) : p
      if (smooth[i] > QUIET) next[i] = Math.min(next[i], smooth[i])
      const noise = Math.min(low[i], next[i], 1e-4) // louder than that it is no room: it may be an instrument
      const more = Math.max(0, power[i] - 4 * noise)
      if (more > 6 * noise && more > voice[i] / 50) voice[i] = Math.min(0.1, Math.max(1e-4, voice[i] + k.learn * (more - voice[i])))
      all += share[i] = Math.min(1, (8 * more) / voice[i]) + LEAST // a soft letter counts nearly like a loud one
    })
    outputs.forEach((out, i) => {
      const from = inputs[i]
      const to = share[i] ? Math.sqrt(share[i] / all) : 0
      const g = gain[i], step = (to - g) / out[0].length
      gain[i] = to
      out.forEach((y, c) => {
        const x = from[c % from.length], old = past[i * 2 + c]
        for (let j = 0; j < y.length; j++) {
          y[j] = old[at + j] * (g + step * (j + 1))
          old[at + j] = x ? x[j] : 0
        }
      })
    })
    this.at = (at + outputs[0][0].length) % AHEAD
    return !this.over
  }
}
registerProcessor('share', Share)
