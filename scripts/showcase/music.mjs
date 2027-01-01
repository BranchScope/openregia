// The music of the video: written for it, note by note, so it belongs to nobody else.
//   node music.mjs scenes.json OUT.wav [VOICE.wav]
// 120 beats per minute: a bar lasts two seconds, and so every scene begins on the first beat of one.
import { readFileSync, writeFileSync } from 'node:fs'

const [scenesFile, out, ...voices] = process.argv.slice(2) // voices: scene=seconds=file
const { starts, length } = JSON.parse(readFileSync(scenesFile, 'utf8'))
const SR = 44100, BAR = 2, BEAT = 0.5
const N = Math.ceil((length + 0.5) * SR), bars = Math.round(length / BAR)
const track = () => [new Float32Array(N), new Float32Array(N)]
const hz = (midi) => 440 * 2 ** ((midi - 69) / 12)
let seed = 7
const rnd = () => ((seed = (seed * 16807) % 2147483647) / 2147483647) * 2 - 1

/** Adds a sound: wave(t, seconds) is its shape, already with its own envelope. */
function put([l, r], at, seconds, volume, pan, wave) {
  const s = Math.round(at * SR), n = Math.round(seconds * SR), a = Math.cos(((pan + 1) * Math.PI) / 4) * volume, b = Math.sin(((pan + 1) * Math.PI) / 4) * volume
  for (let i = Math.max(0, -s); i < n && s + i < N; i++) {
    const v = wave(i / SR, seconds)
    l[s + i] += v * a
    r[s + i] += v * b
  }
}
const fade = (t, d, attack, release) => Math.min(1, t / attack, (d - t) / release)
const TAU = Math.PI * 2

// ---- the instruments
const keys = (m) => { const f = hz(m); return (t, d) => Math.sin(TAU * f * t + 1.6 * Math.exp(-t * 7) * Math.sin(TAU * f * 2 * t) + 0.35 * Math.exp(-t * 22) * Math.sin(TAU * f * 7 * t)) * Math.exp(-t * 2.4) * fade(t, d, 0.004, 0.08) }
const bell = (m) => { const f = hz(m); return (t, d) => (Math.sin(TAU * f * t + 0.9 * Math.exp(-t * 5) * Math.sin(TAU * f * 3.01 * t)) * Math.exp(-t * 4.5)) * fade(t, d, 0.003, 0.08) }
const bass = (m) => { const f = hz(m); return (t, d) => Math.tanh(1.7 * (Math.sin(TAU * f * t) + 0.35 * Math.sin(TAU * 2 * f * t) * Math.exp(-t * 6))) * fade(t, d, 0.008, 0.05) * (0.75 + 0.25 * Math.exp(-t * 8)) }
const pad = (m) => { const f = hz(m); return (t, d) => { let v = 0; for (let k = 1; k <= 7; k++) for (const c of [-1, 1]) v += Math.sin(TAU * f * k * (1 + c * 0.0021) * t + k * c) / (k * k * 0.8 + 0.5); return v * 0.3 * fade(t, d, 0.5, 0.6) } }
const kick = (t, d) => Math.sin(TAU * (48 * t + (118 / 28) * (1 - Math.exp(-28 * t)))) * Math.exp(-t * 8.5) * fade(t, d, 0.001, 0.03) + Math.exp(-t * 400) * 0.35
const noiseHit = (speed, bright) => { let low = 0; return (t, d) => { const x = rnd(); low += (x - low) * bright; return (x - low) * Math.exp(-t * speed) * fade(t, d, 0.001, 0.01) } }
const clap = () => { const n = noiseHit(17, 0.25); return (t, d) => n(t, d) * (t < 0.024 ? 0.4 + 0.6 * (((t * 1000) % 9) < 4) : 1) }
const riser = () => { let a = 0, b = 0; return (t, d) => { const k = t / d, x = rnd(); a += (x - a) * (0.02 + 0.45 * k * k); b += (a - b) * 0.02; return (a - b) * k * k * fade(t, d, 0.2, 0.03) } }

// ---- the song
const chords = [[53, 57, 60, 64], [55, 59, 62, 64], [52, 55, 59, 62], [57, 60, 64, 67]] // Fmaj7, G6, Em7, Am7
const roots = [41, 43, 40, 45]
const finale = [[53, 57, 60, 64], [55, 59, 62, 65], [48, 55, 60, 64], [48, 55, 60, 64]]
const drums = track(), low = track(), soft = track(), bright = track()
// Without the scene that brings an instrument in, the instrument comes in after the first ones.
const first = { install: 3, music: 3, autodj: 5, studio: 7 }
const at = (name) => (starts[name] != null ? Math.round(starts[name] / BAR) : (first[name] ?? 1e6))
const kicks = []
for (let b = 0; b < bars; b++) {
  const t = b * BAR, left = bars - b
  const end = left <= 4, last = left <= 2
  const calm = b < at('install') || (starts.voice != null && b >= at('voice') && b < at('voice') + 3) || last
  const full = b >= at('studio') && !calm
  const c = (end ? finale[4 - left] : chords[b % 4]) ?? chords[0], root = end ? [41, 43, 48, 48][4 - left] : roots[b % 4]
  if (!(last && left === 1)) for (const [i, m] of c.entries()) put(soft, t, last ? 4 : BAR + 0.5, 0.17, (i - 1.5) / 2.2, pad(m))
  if (last) { if (left === 2) { for (const [i, m] of [48, 60, 64, 67, 72, 76].entries()) put(bright, t + i * 0.06, 3.6, 0.2, (i - 2.5) / 4, keys(m)); put(low, t, 3.2, 0.34, 0, (x, d) => bass(36)(x, d) * Math.exp(-x)); put(drums, t, 0.6, 0.9, 0, kick) } continue }
  // The keys: two chords in every bar, the second one before the beat.
  if (b >= 1) for (const [when, v] of [[0, 0.16], [0.75, 0.11], ...(full ? [[1.5, 0.09]] : [])]) for (const [i, m] of c.entries()) put(bright, t + when + i * 0.006, 0.9, v, (i - 1.5) / 3, keys(m + 12))
  // The little melody.
  const order = [0, 2, 1, 3, 2, 3, 1, 2]
  if (b >= at('music')) for (let i = 0; i < 8; i++) { if (!full && i % 2) continue
    put(bright, t + i * 0.25, 0.7, calm ? 0.05 : 0.085, Math.sin(i * 1.9 + b) * 0.6, bell(c[order[(i + b) % 8]] + 24)) }
  if (!calm) {
    for (const [when, d, up] of full ? [[0, 0.45, 0], [0.75, 0.2, 0], [1, 0.4, 0], [1.5, 0.2, 12], [1.75, 0.2, 7]] : [[0, 0.9, 0], [1.25, 0.6, 0]]) put(low, t + when, d, 0.4, 0, bass(root + up))
    for (let i = 0; i < 4; i++) { put(drums, t + i * BEAT, 0.4, 0.85, 0, kick); kicks.push(t + i * BEAT) }
    if (b >= at('autodj')) for (const i of [1, 3]) put(drums, t + i * BEAT, 0.25, 0.3, 0.05, clap())
    for (let i = 0; i < 8; i++) if (full || i % 2) put(drums, t + i * 0.25 + (i % 2 ? 0.012 : 0), i % 2 ? 0.12 : 0.05, i % 2 ? 0.13 : 0.06, 0.25, noiseHit(i % 2 ? 32 : 70, 0.6))
  }
}
// A breath before every scene, so that the change is felt.
for (const [name, t] of Object.entries(starts)) if (t > 0) put(soft, t - 0.9, 0.95, ['studio', 'video', 'stats', 'outro'].includes(name) ? 0.5 : 0.22, 0, riser())

// ---- the mix: everything leaves room for the kick, and the soft sounds get a room around them
const duck = new Float32Array(N).fill(1)
for (const k of kicks) for (let i = 0, s = Math.round(k * SR); i < SR * 0.32 && s + i < N; i++) duck[s + i] = Math.min(duck[s + i], 0.45 + 0.55 * (i / (SR * 0.32)) ** 0.8)
const mix = track()
for (const c of [0, 1]) {
  const wet = new Float32Array(N), send = new Float32Array(N)
  for (let i = 0; i < N; i++) { const echo = i >= SR * 0.375 ? send[i - Math.round(SR * 0.375)] * 0.32 : 0; send[i] = bright[c][i] * 0.6 + soft[c][i] * 0.5 + echo }
  for (const [delay, back] of [[1557 + c * 23, 0.8], [1617 + c * 23, 0.79], [1491 + c * 23, 0.81], [1422 + c * 23, 0.8]]) { const line = new Float32Array(delay); let p = 0, damp = 0
    for (let i = 0; i < N; i++) { const y = line[p]; damp += (y - damp) * 0.55; line[p] = send[i] + damp * back; p = (p + 1) % delay; wet[i] += y * 0.09 } }
  for (let i = 0; i < N; i++) mix[c][i] = drums[c][i] * 0.5 + low[c][i] * duck[i] * 0.42 + (soft[c][i] + bright[c][i] * 1.5 + wet[i] * 1.3) * (0.35 + 0.65 * duck[i])
}

// While the standby server is taking over, the music sounds far away. In the scene of the sound by ear it is only dull, as it was before.
for (const [scene, later, until, a, loud] of [['standby', 4, 5.6, 0.03, 0.8], ['ear', 5.6, 7.3, 0.11, 0.9]]) if (starts[scene] != null) for (const c of [0, 1]) {
  let y = 0, z = 0
  const from = starts[scene] + later, to = starts[scene] + until
  for (let i = 0; i < N; i++) { const t = i / SR, k = Math.min(1, Math.max(0, t < to ? (t - from) / 0.25 : 1 - (t - to) / 0.12))
    y += (mix[c][i] - y) * a; z += (y - z) * a; mix[c][i] += (z * loud - mix[c][i]) * k }
}

// The voices, with the music that steps back.
for (const [scene, later, file] of voices.map((x) => x.split('='))) {
  if (starts[scene] == null) continue
  const w = readFileSync(file), rate = w.readUInt32LE(24), data = w.indexOf('data') + 8, n = (w.length - data) / 2, from = Math.round((starts[scene] + Number(later)) * SR), len = Math.round((n / rate) * SR)
  for (let i = -SR; i < len + SR && from + i < N; i++) {
    const k = Math.min(1, Math.max(0, (i + SR * 0.5) / (SR * 0.4)), Math.max(0, (len + SR * 0.6 - i) / (SR * 0.5)))
    let v = 0
    if (i >= 0 && i < len) { const p = (i * rate) / SR, a = Math.floor(p); v = ((a < n ? w.readInt16LE(data + a * 2) : 0) * (1 - p + a) + (a + 1 < n ? w.readInt16LE(data + a * 2 + 2) : 0) * (p - a)) / 32768 }
    for (const c of [0, 1]) mix[c][from + i] = mix[c][from + i] * (1 - 0.72 * k) + v * 0.85
  }
}

const wav = Buffer.alloc(44 + N * 4)
wav.write('RIFF', 0); wav.writeUInt32LE(36 + N * 4, 4); wav.write('WAVEfmt ', 8); wav.writeUInt32LE(16, 16); wav.writeUInt16LE(1, 20); wav.writeUInt16LE(2, 22)
wav.writeUInt32LE(SR, 24); wav.writeUInt32LE(SR * 4, 28); wav.writeUInt16LE(4, 32); wav.writeUInt16LE(16, 34); wav.write('data', 36); wav.writeUInt32LE(N * 4, 40)
for (let i = 0; i < N; i++) { const k = Math.min(1, (length + 0.4 - i / SR) / 1.2); for (const c of [0, 1]) wav.writeInt16LE(Math.round(Math.tanh(mix[c][i] * 0.85) * 32000 * Math.max(0, k)), 44 + i * 4 + c * 2) }
writeFileSync(out, wav)
