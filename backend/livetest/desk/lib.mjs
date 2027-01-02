// A browser with a pretend microphone that uses the Studio, and a listener that hears what arrives on air.
import puppeteer from 'puppeteer-core'
import { execFileSync, spawn } from 'node:child_process'
import { readFileSync } from 'node:fs'
export const B = `http://${process.env.H}:8080`, RATE = 44100
export const sleep = (s) => new Promise((ok) => setTimeout(ok, s * 1000))
let ok = 0, failed = 0
export const check = (name, good, info = '') => { good ? ok++ : failed++; console.log(good ? '  ok ' : '  FAIL ', name, good && !process.env.LOUD ? '' : typeof info === 'string' ? info : JSON.stringify(info).slice(0, 500)) }
export const done = async (br) => { await br?.close(); console.log(`--- ${ok} ok, ${failed} failed`); process.exit(failed ? 1 : 0) }

/** A sound made by a formula, one for each ear. */
export function sound(name, seconds, left, right = left, more = []) {
  execFileSync('ffmpeg', ['-v', 'error', '-y', '-f', 'lavfi', '-i', `aevalsrc='${left}|${right}':s=${RATE}:d=${seconds}`, ...more, '/tmp/' + name])
  return '/tmp/' + name
}
export const tones = (l, db = -26) => l.map((f) => `${10 ** (db / 20)}*sin(2*PI*${f}*t)`).join('+')

/** Hears the station as anybody does, and keeps the last minute and a half. */
export class Ear {
  constructor(url) {
    this.x = new Float32Array(0); this.n = 0; const KEEP = 90 * RATE * 2; this.ring = new Float32Array(KEEP)
    this.p = spawn('ffmpeg', ['-v', 'error', '-i', B + url, '-f', 'f32le', '-ac', '2', '-ar', String(RATE), '-'])
    let rest = Buffer.alloc(0)
    this.p.stdout.on('data', (d) => { d = Buffer.concat([rest, d]); const k = d.length >> 2; for (let i = 0; i < k; i++) this.ring[this.n++ % KEEP] = d.readFloatLE(i * 4); rest = d.subarray(k * 4) })
  }
  /** The last seconds: left and right. */
  last(s) { const k = Math.min(this.n, Math.round(s * RATE) * 2), a = this.n - k, l = new Float32Array(k / 2), r = new Float32Array(k / 2); for (let i = 0; i < k / 2; i++) (l[i] = this.ring[(a + 2 * i) % this.ring.length]), (r[i] = this.ring[(a + 2 * i + 1) % this.ring.length]); return [l, r] }
  close() { this.p.kill('SIGKILL') }
}
/** How loud a tone is, in decibels. */
export function level(x, f, rate = RATE) {
  let re = 0, im = 0, w = 0
  for (let i = 0; i < x.length; i++) { const h = 0.5 - 0.5 * Math.cos((2 * Math.PI * i) / x.length), a = (2 * Math.PI * f * i) / rate; re += x[i] * h * Math.cos(a); im += x[i] * h * Math.sin(a); w += h }
  return 20 * Math.log10((2 * Math.hypot(re, im)) / w + 1e-7)
}
export const levels = (x, l) => l.map((f) => +level(x, f).toFixed(1))

/** mic: what the pretend microphone hears. */
export async function browser(mic) {
  return puppeteer.launch({ executablePath: '/usr/bin/chromium', args: ['--no-sandbox', '--disable-dev-shm-usage', '--lang=en-US', '--autoplay-policy=no-user-gesture-required', '--use-fake-ui-for-media-stream', '--use-fake-device-for-media-stream', ...(mic ? ['--use-file-for-fake-audio-capture=' + mic] : []), '--unsafely-treat-insecure-origin-as-secure=' + B] })
}
export async function page(br) {
  const p = await br.newPage(); await p.setViewport({ width: 1400, height: 1000 })
  p.on('pageerror', (e) => check('no error in the page', false, e.message))
  // What goes to the headphones of the host can be heard from here too.
  await p.evaluateOnNewDocument(() => {
    const was = AudioNode.prototype.connect
    AudioNode.prototype.connect = function (to, ...a) {
      if (to instanceof AudioDestinationNode && this.context instanceof AudioContext) {
        const c = this.context
        if (!c.ears) { const s = c.createChannelSplitter(2); c.ears = new GainNode(c, { channelCount: 2, channelCountMode: 'explicit' }); was.call(c.ears, s); window.ears = [0, 1].map((i) => { const m = new AnalyserNode(c, { fftSize: 32768 }); was.call(s, m, i); return m }); window.rate = c.sampleRate }
        was.call(this, c.ears)
      }
      return was.call(this, to, ...a)
    }
  })
  // A controller that is not there: midi(0x90, 36, 127) presses one of its keys.
  await p.evaluateOnNewDocument(() => { const i = { name: 'Pretend controller' }, a = { inputs: new Map([['0', i]]) }; navigator.requestMIDIAccess = async () => a; window.midi = (...data) => i.onmidimessage?.({ data }) })
  await p.evaluateOnNewDocument(() => { const was = HTMLMediaElement.prototype.setSinkId; HTMLMediaElement.prototype.setSinkId = function (id) { window.other = this; return was.call(this, id) } })
  return p
}
/** What goes to another output of the computer. */
export const otherOutput = async (p, f) => { const [x, rate] = await p.evaluate(async () => { const c = new AudioContext(), m = new AnalyserNode(c, { fftSize: 32768 }); c.createMediaStreamSource(window.other.srcObject).connect(m); await new Promise((ok) => setTimeout(ok, 1500)); const x = new Float32Array(m.fftSize); m.getFloatTimeDomainData(x); const r = [window.other.paused ? [] : [...x], c.sampleRate]; await c.close(); return r }); return x.length ? +level(x, f, rate).toFixed(1) : null }
/** What the host hears: left and right. */
export const ears = async (p) => { const [l, r, rate] = await p.evaluate(() => [...window.ears.map((m) => { const x = new Float32Array(m.fftSize); m.getFloatTimeDomainData(x); return [...x] }), window.rate]); return [l, r].map((x) => (f) => +level(x, f, rate).toFixed(1)) }
let cookie = ''
const head = () => ({ 'Content-Type': 'application/json', 'X-OpenRegia': '1', Cookie: cookie })
export const call = async (method, path, body) => (await fetch(B + '/api' + path, { method, headers: head(), body: body && JSON.stringify(body) })).json().catch(() => null)
/** Puts a file in the music of the station. */
export const upload = async (S, file, name) => { const b = readFileSync(file), j = await (await fetch(`${B}/api${S}/media/upload?id=${crypto.randomUUID()}&offset=0&total=${b.length}&name=${encodeURIComponent(name)}&dir=`, { method: 'POST', headers: { ...head(), 'Content-Type': 'audio/wav' }, body: b })).json(); return j.media ?? j }
/** Presses the button with this name, in the panel with this title if there is one. "li Deck A" is its channel in the mixer, "section Deck A" its half of the points. */
export async function press(p, name, where) {
  const h = await p.evaluateHandle((n, w) => {
    const t = (e) => (e.getAttribute('aria-label') || e.innerText || '').replace(/\s+/g, ' ').trim()
    const [, kind, title] = /^(li |section )?(.*)$/.exec(w ?? '')
    const top = [...document.querySelectorAll('dialog[open]')].pop() ?? (w ? [...document.querySelectorAll(kind ?? 'section')].find((s) => (kind === 'section ' ? s.getAttribute('aria-label') : s.querySelector(kind ? 'h3' : 'h2')?.innerText) === title) : document)
    const l = [...(top?.querySelectorAll('button,a,label') ?? [])].filter((e) => e.getClientRects().length)
    return l.find((e) => t(e) === n) ?? l.find((e) => t(e).startsWith(n)) ?? null
  }, name, where)
  const e = h.asElement()
  if (!e) throw new Error(`no button: ${name}${where ? ' in ' + where : ''}`)
  await e.evaluate((x) => x.scrollIntoView({ block: 'center' })); await e.evaluate((x) => x.click())
}
/** Moves the slider with this name. */
export const slide = (p, name, v) => p.evaluate((n, v) => { const e = [...document.querySelectorAll('input[type=range]')].find((x) => x.getAttribute('aria-label') === n || x.closest('label')?.innerText.trim().startsWith(n)); if (!e) throw new Error('no slider: ' + n); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(e, String(v)); e.dispatchEvent(new Event('input', { bubbles: true })) }, name, v)
/** A track of the library on a deck. */
export const load = async (p, deck, title) => { await press(p, 'From your music', deck); await p.waitForSelector('dialog[open] input'); await p.type('dialog[open] input', title); await sleep(1.5); await press(p, 'Add'); await sleep(0.5); await p.evaluate(() => document.querySelector('dialog[open]') && [...document.querySelectorAll('dialog[open] button')].find((b) => /^(Close|Done)$/.test(b.getAttribute('aria-label') || b.innerText))?.click()); await sleep(0.5) }
/** A knock at each beat, with a tone that tells which one it is. */
export const knocks = (period, base, db = -9) => `${10 ** (db / 20)}*exp(-25*mod(t,${period}))*sin(2*PI*(${base}+20*mod(floor(t/${period}),50))*mod(t,${period}))`
/** When each knock of a sound is, in seconds, and its number. */
export function heard(x, base) {
  const out = []
  for (let i = 1; i < x.length; i++) if (Math.abs(x[i]) > 0.12 && i - (out.at(-1)?.i ?? -1e9) > RATE * 0.25) out.push({ i })
  for (const o of out) { const y = x.subarray(o.i, o.i + RATE * 0.08); if (y.length < RATE * 0.08) { o.n = -1; continue } let top = -200; for (let n = 0; n < 50; n++) { const v = level(y, base + 20 * n); if (v > top) (top = v), (o.n = n) } }
  return out.filter((o) => o.n >= 0 && o.i > RATE * 0.005).map((o) => ({ at: o.i / RATE, n: o.n })) // one that is there from the first sample began before the recording
}
/** A file of the computer on a deck: 0 or 1. */
export const put = async (p, deck, ...files) => { const l = await p.$$('input[type=file][accept="audio/*"]'); await l[deck].uploadFile(...files) }
export const has = (p, what) => p.waitForFunction((w) => document.body.innerText.includes(w), { timeout: 20000 }, what).catch(async () => { throw new Error('not in the page: ' + what + ' | ' + p.url() + ' | ' + (await p.evaluate(() => document.body.innerText)).slice(0, 600)) })
/** The Studio of the demo station, signed in. */
export async function studio(p) {
  const r = await fetch(B + '/api/auth/login', { method: 'POST', headers: head(), body: JSON.stringify({ email: 'admin@example.test', password: process.env.ADMIN_PASS }) })
  if (!r.ok) throw new Error('login ' + r.status)
  cookie = r.headers.getSetCookie()[0].split(';')[0]
  const [name, value] = cookie.split(/=(.*)/); await p.setCookie({ name, value, url: B })
  await call('PUT', '/me', { locale: 'en' })
  const st = (await call('GET', '/stations'))[0]
  return { S: '/stations/' + st.uuid, open: async (where = 'studio') => { await p.goto(`${B}/station/${st.uuid}/${where}`); await has(p, 'Full mixer') } }
}
