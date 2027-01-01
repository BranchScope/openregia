// Measures the microphones that balance themselves (frontend/src/lib/share-worklet.js) on four rooms, each with its own noise.
// ./fe.sh node ../scripts/share.mjs            voices made here, the same every time
// ./fe.sh node ../scripts/share.mjs a.s16 b.s16 c.s16 d.s16   recorded ones: one channel, 48 kHz, 16 bits, no header
import fs from 'node:fs'

const RATE = 48000, B = 128, N = 4, TALK = 8
globalThis.sampleRate = RATE
globalThis.AudioWorkletProcessor = class { port = { postMessage() {} } }
let Share
globalThis.registerProcessor = (_, c) => (Share = c)
await import(new URL('../frontend/src/lib/share-worklet.js', import.meta.url))

let seed = 7
const rnd = () => ((seed = (seed * 48271) % 2147483647) / 2147483647) * 2 - 1
const dB = (p) => 10 * Math.log10(p + 1e-20), amp = (v) => 10 ** (v / 20)
const power = (x, a = 0, b = x.length) => { let t = 0; for (let i = a; i < b; i++) t += x[i] * x[i]; return t / (b - a) }
const level = (x, v) => { const g = amp(v) / Math.sqrt(power(x)); return x.map((y) => y * g) }
const room = (n, v) => { let a = 0; return level(Float32Array.from({ length: n }, () => (a += 0.05 * (rnd() - a)) + 0.02 * rnd()), v) }
// Syllables of a voice: 4 or 5 a second, a pause every two seconds, and the first one begins at once.
const speak = (n, pitch) => { const x = new Float32Array(n); for (let t = 0, k = 0; t < n; k++) { const l = Math.round(RATE * (0.13 + 0.06 * (rnd() + 1))), v = 0.5 + 0.25 * (rnd() + 1); for (let i = 0; i < l && t + i < n; i++) { const s = (t + i) / RATE, e = Math.min(1, i / 240) * Math.min(1, (l - i) / 2000); for (let h = 1; h < 24; h++) x[t + i] += (v * e * Math.sin(2 * Math.PI * pitch * h * s + h * h)) / h } t += l + Math.round(RATE * (k % 9 === 8 ? 0.45 : 0.04)) } return x }

const given = process.argv.slice(2), LOUD = [-20, -32, -24, -28], NOISE = [-50, -58, -44, -54] // dB: one guest is far from the microphone, and one has a loud room
const said = given.length ? given.map((f) => { const b = fs.readFileSync(f), x = Float32Array.from(new Int16Array(b.buffer, b.byteOffset, b.length >> 1), (v) => v / 32768); let a = 0; while (Math.abs(x[a]) < 0.02) a++; return x.subarray(a, a + TALK * RATE) }) : [110, 190, 140, 220].map((p) => speak(TALK * RATE, p))
const voices = said.map((x, i) => level(x, LOUD[i]))
// Nobody, each one alone with silence between, two together, two who break in while the first one talks, nobody.
const GAP = 5 * RATE, LONG = (N + 2) * (TALK * RATE + GAP) + GAP, starts = voices.map((_, i) => GAP + i * (TALK * RATE + GAP)), both = GAP + N * (TALK * RATE + GAP), over = both + TALK * RATE + GAP, LATE = 512, cutin = [3.1, 5.3].map((t) => Math.round(t * RATE))
const noise = NOISE.map((v) => room(LONG, v)), talk = voices.map((x, i) => { const y = new Float32Array(LONG); y.set(x, starts[i]); if (i < 2) y.set(x, both); if (!i) y.set(x, over); if (i > 1) y.set(x.subarray(0, 2 * RATE), over + cutin[i - 2]); return y })
const p = new Share({ numberOfInputs: 8 }), gains = Array.from({ length: N }, () => new Float32Array(LONG)), t0 = performance.now(), before = new Float64Array(N)
for (let t = 0; t + B <= LONG; t += B) {
  const ins = Array.from({ length: 8 }, (_, i) => (i < N ? [talk[i].subarray(t, t + B).map((v, j) => v + noise[i][t + j])] : []))
  before.set(p.gain.subarray(0, N)); p.process(ins, Array.from({ length: 8 }, () => [new Float32Array(B), new Float32Array(B)]))
  for (let i = 0; i < N; i++) for (let j = 0; j < B; j++) t + j >= LATE && (gains[i][t + j - LATE] = before[i] + ((p.gain[i] - before[i]) * (j + 1)) / B)
}
console.log(`time: ${((performance.now() - t0) / (LONG / RATE) / 10).toFixed(2)}% of one processor`)
const sum = (l) => l.reduce((a, x) => a.map((v, i) => v + x[i])), air = (x) => x.map((y, i) => y.map((v, j) => v * gains[i][j]))
const open = sum(noise), shared = sum(air(noise)), heard = air(talk)
let bad = 0
const ok = (name, v, good, unit = 'dB') => { if (!good) bad++; console.log(good ? '  ok  ' : '  FAIL', name, v.toFixed(1), unit) }
const less = (a, b) => dB(power(shared, a, b)) - dB(power(open, a, b)), S = (s) => Math.round(s * RATE)
ok('noise of four rooms, nobody talks:', less(S(2), S(5)), less(S(2), S(5)) < -5.5)
ok('sum of the gains, against one microphone:', Math.max(...Array.from({ length: LONG / 4800 | 0 }, (_, k) => Math.abs(dB(gains.reduce((a, g) => a + g[k * 4800 + 4799] ** 2, 0))))), gains.reduce((a, g) => a + g[S(4)] ** 2, 0) < 1.01)
starts.forEach((s, i) => {
  const e = s + TALK * RATE, others = sum(noise.filter((_, k) => k !== i)), now = sum(air(noise).filter((_, k) => k !== i)), cut = (a, b) => dB(power(heard[i], a, b)) - dB(power(talk[i], a, b))
  console.log(`who talks at ${LOUD[i]} dB`)
  ok('  noise of the other three rooms:', dB(power(now, s, e)) - dB(power(others, s, e)), dB(power(now, s, e)) - dB(power(others, s, e)) < -12)
  ok('  noise of all four, against the room of who talks:', dB(power(shared, s, e)) - dB(power(noise[i], s, e)), dB(power(shared, s, e)) - dB(power(noise[i], s, e)) < 0.5)
  console.log(`        and against all of them open: ${less(s, e).toFixed(1)} dB`)
  ok('  the voice:', cut(s, e), cut(s, e) > -0.5)
  ok('  its first 10 ms:', cut(s, s + S(0.01)), cut(s, s + S(0.01)) > -3)
  ok('  its first 50 ms:', cut(s, s + S(0.05)), cut(s, s + S(0.05)) > -1)
  const w = Array.from({ length: TALK * 10 - 5 }, (_, k) => dB(power(shared, s + S(0.5 + k / 10), s + S(0.6 + k / 10)))).sort((a, b) => a - b), o = Array.from({ length: TALK * 10 - 5 }, (_, k) => dB(power(open, s + S(0.5 + k / 10), s + S(0.6 + k / 10)))).sort((a, b) => a - b), wide = (l) => l[Math.floor(l.length * 0.95)] - l[Math.floor(l.length * 0.05)]
  ok(`  how much the noise moves (${wide(o).toFixed(1)} with all open):`, wide(w), wide(w) < wide(o) + 2)
})
for (const i of [0, 1]) { const c = dB(power(heard[i], both, both + TALK * RATE)) - dB(power(talk[i], both, both + TALK * RATE)); ok(`two talk together, the one at ${LOUD[i]} dB:`, c, c > -4) }
for (const i of [2, 3]) for (const ms of [10, 50, 200]) { const a = over + cutin[i - 2], b = a + S(ms / 1000), c = dB(power(heard[i], a, b)) - dB(power(talk[i], a, b)), soft = dB(power(voices[0])) - dB(power(talk[i], a, b)); ok(`somebody breaks in at ${LOUD[i]} dB, the first ${ms} ms (${soft.toFixed(0)} dB under who talks):`, c, c > -5 || soft > 20) } // that far under, nobody hears it
process.exit(bad ? 1 : 0)
