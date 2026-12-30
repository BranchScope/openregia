// Takes the steady noise out of a voice (fans, hum, hiss), in the thread of the sound. Plain JavaScript: the browser
// loads this file as it is. It learns the noise from the pauses, and lowers each frequency by how little voice is in it.

const N = 512, HOP = N / 2, BINS = HOP + 1

/** Fourier transform of N numbers, in place. */
const cos = new Float32Array(HOP), sin = new Float32Array(HOP), rev = new Uint16Array(N)
for (let i = 0; i < HOP; i++) (cos[i] = Math.cos((2 * Math.PI * i) / N)), (sin[i] = Math.sin((2 * Math.PI * i) / N))
for (let i = 0; i < N; i++) for (let b = 1, j = i; b < N; b <<= 1, j >>= 1) rev[i] = (rev[i] << 1) | (j & 1)
function fft(re, im, back) {
  for (let i = 0; i < N; i++) {
    const j = rev[i]
    if (j > i) {
      let t = re[i]
      re[i] = re[j]
      re[j] = t
      t = im[i]
      im[i] = im[j]
      im[j] = t
    }
  }
  for (let half = 1, step = HOP; half < N; half <<= 1, step >>= 1)
    for (let from = 0; from < N; from += half * 2)
      for (let k = 0; k < half; k++) {
        const a = from + k, b = a + half, c = cos[k * step], s = back ? sin[k * step] : -sin[k * step]
        const x = re[b] * c - im[b] * s, y = re[b] * s + im[b] * c
        re[b] = re[a] - x
        im[b] = im[a] - y
        re[a] += x
        im[a] += y
      }
}

class Clean extends AudioWorkletProcessor {
  constructor() {
    super()
    this.window = Float32Array.from({ length: N }, (_, i) => Math.sin((Math.PI * (i + 0.5)) / N))
    this.last = new Float32Array(N) // the latest samples, oldest first
    this.sum = new Float32Array(N) // what is being put back together
    this.ready = new Float32Array(HOP)
    this.at = 0
    this.re = new Float32Array(N)
    this.im = new Float32Array(N)
    this.power = new Float32Array(BINS)
    this.noise = new Float32Array(BINS)
    this.low = [0, 1, 2, 3, 4, 5].map(() => new Float32Array(BINS).fill(Infinity)) // quietest of the last pieces of time
    this.gain = new Float32Array(BINS).fill(1)
    this.clean = new Float32Array(BINS)
    this.count = 0
    this.piece = Math.round((sampleRate / HOP) * 0.4)
    this.port.onmessage = () => (this.over = true)
  }
  block() {
    const { re, im, window, last, power, noise, low, gain, clean } = this
    for (let i = 0; i < N; i++) {
      re[i] = last[i] * window[i]
      im[i] = 0
    }
    fft(re, im, false)
    const now = low[0]
    for (let i = 0; i < BINS; i++) {
      const p = re[i] * re[i] + im[i] * im[i]
      power[i] = this.count ? power[i] * 0.8 + p * 0.2 : p
      if (power[i] < now[i]) now[i] = power[i]
    }
    if (++this.count % this.piece === 0) {
      low.unshift(low.pop().fill(Infinity))
      low[0].set(power)
    }
    for (let i = 0; i < BINS; i++) {
      let m = Infinity
      for (const l of low) if (l[i] < m) m = l[i]
      noise[i] = m * 1.9 // the quietest moment is always below the average
      const p = re[i] * re[i] + im[i] * im[i]
      const post = Math.max(0, p / (noise[i] + 1e-12) - 1)
      const prior = 0.94 * (clean[i] / (noise[i] + 1e-12)) + 0.06 * post
      const g = Math.max(0.09, prior / (1 + prior))
      gain[i] = g
      clean[i] = g * g * p
    }
    for (let i = 0; i < BINS; i++) {
      // the neighbors smooth the gain: without this the noise that is left sounds like little bells
      const g = i && i < HOP ? (gain[i - 1] + 2 * gain[i] + gain[i + 1]) / 4 : gain[i]
      re[i] *= g
      im[i] *= g
      if (i && i < HOP) {
        re[N - i] = re[i]
        im[N - i] = -im[i]
      }
    }
    fft(re, im, true)
    for (let i = 0; i < N; i++) this.sum[i] += (re[i] / N) * window[i]
    this.ready.set(this.sum.subarray(0, HOP))
    this.sum.copyWithin(0, HOP)
    this.sum.fill(0, HOP)
  }
  process([input], [output]) {
    const x = input[0], y = output[0]
    for (let i = 0; i < y.length; i++) {
      y[i] = this.ready[this.at]
      this.last[HOP + this.at] = x ? x[i] : 0
      if (++this.at === HOP) {
        this.block()
        this.last.copyWithin(0, HOP)
        this.at = 0
      }
    }
    return !this.over
  }
}
registerProcessor('clean', Clean)
