// The director's headset: a colleague on another computer hears the studio and talks in the ears of the host. Their voice is measured
// on air, in the recording and in the separate voices: it must not be there. Then the cues, and who broadcasts with another program.
import { execFileSync, spawn } from 'node:child_process'
import { readFileSync, writeFileSync } from 'node:fs'
import { inflateRawSync } from 'node:zlib'
import { B, Ear, RATE, browser, check, done, level, page, sleep, sound } from './lib.mjs'
import { Person, colleague, errors, press, says, until, words } from './panel.mjs'
const HOST = 500, DIR = 1300, LATE = 7
const beat = (f, db) => `${10 ** (db / 20)}*sin(2*PI*${f}*t)*lt(mod(t,0.5),0.3)` // it comes and goes, or the browser takes it for noise
const br = await browser(sound('host.wav', 20, beat(HOST, -12))), far = await browser(sound('dir.wav', 20, beat(DIR, -9)))
const boss = await Person.enter(br), { S } = boss, st = await boss.ask('GET', S), was = st.broadcast
await boss.ask('PUT', S, { broadcast: { ...was, record_streams: true, record_voices: true } })
const dan = await colleague(far, boss, 'Dan', ['view', 'studio'])
/** A window with an ear on what the page plays. */
const open = async (who, br, path) => {
  const p = await page(br), [name, value] = who.cookie.split(/=(.*)/)
  await p.setCookie({ name, value, url: B }); await p.goto(B + (path[0] === '/' ? path : who.home + '/' + path)); await until(p, () => !!document.querySelector('main h1')); return p
}
/** What the page of the host plays apart from the show: all the sound of its second audio context. */
const spy = (p) => p.evaluateOnNewDocument(() => {
  const was = AudioNode.prototype.connect, all = (window.outs = [])
  AudioNode.prototype.connect = function (to, ...a) {
    if (to instanceof AudioDestinationNode) { const c = this.context; if (!c.spy) { c.spy = new AnalyserNode(c, { fftSize: 32768 }); all.push(c) } was.call(this, c.spy) }
    return was.call(this, to, ...a)
  }
})
const hears = async (p, f) => Math.max(-140, ...(await p.evaluate(() => window.outs.filter((c) => c.state !== 'closed').map((c) => { const x = new Float32Array(c.spy.fftSize); c.spy.getFloatTimeDomainData(x); return [[...x], c.sampleRate] }))).map(([x, r]) => level(x, f, r)))
const loud = async (p, f, more = -50) => { for (let i = 0; i < 40; i++) { const v = await hears(p, f); if (v > more) return +v.toFixed(1); await sleep(0.25) } return +(await hears(p, f)).toFixed(1) }

const p = await page(br); await spy(p); { const [name, value] = boss.cookie.split(/=(.*)/); await p.setCookie({ name, value, url: B }) }
await p.goto(B + boss.home + '/studio'); await says(p, 'Go live'); await press(p, 'Open the microphone'); await sleep(1); await press(p, 'Go live'); await until(p, () => document.body.innerText.includes('End the show'))
const mic = await p.evaluate(() => [...document.querySelectorAll('button')].find((b) => /Microphone (open|closed)|Talk/i.test(b.innerText))?.innerText); console.log('     microphone:', mic)
check('without a director nothing is different on the desk', !(await p.evaluate(() => /control room|is directing/i.test(document.body.innerText))))
const air = new Ear('/listen/demo/radio.mp3')

// ---------------------------------------------------------------- the headset
const d = await open(dan, far, 'direct'); await says(d, 'Put the headset on'); await press(d, 'Put the headset on')
check('the director hears the studio', await until(d, () => document.body.innerText.includes('You hear the studio as it is now')), await words(d, 'main p'))
check('the host sees who directs', await says(p, 'Dan is directing')); check('and nobody was invited by this', !(await p.evaluate(() => /\/guest#/.test(document.body.innerHTML))))

const talk = (on) => d.evaluate((on) => dispatchEvent(new KeyboardEvent(on ? 'keydown' : 'keyup', { code: 'Space', key: ' ', bubbles: true, cancelable: true })), on)
const quiet = await hears(p, DIR); await sleep(1); check('before they hold the button the host hears nothing of them', quiet < -75, quiet)
await talk(true); const inEars = await loud(p, DIR); check('while they hold it, they are in the headphones of the host', inEars > -50, inEars)
check('the desk says who it is', await says(p, 'Dan is talking in your headphones')); await sleep(12); const during = air.last(5)[0]
await talk(false); check('and it ends with the button', await until(p, () => !document.body.innerText.includes('is talking in your headphones'))); await sleep(1.2); const after = await hears(p, DIR); check('   the sound too', after < -70, after)
const a = [level(during, HOST), level(during, DIR)].map((v) => +v.toFixed(1)); console.log('     on air: host', a[0], 'dB, director', a[1], 'dB; in the headphones', inEars, 'dB'); check('the host is on air', a[0] > -40, a); check('the director is NOT on air: below -80 dB', a[1] < -80, a)

// ---------------------------------------------------------------- the cues
await press(d, 'Thirty seconds'); check('a cue is large on the desk, and it counts', await until(p, () => { const e = document.querySelector('[data-cue]'); return e?.innerText.includes('Thirty seconds') && /0:(30|2\d)/.test(e.querySelector('[role=timer]').innerText) && parseFloat(getComputedStyle(e.querySelector('p')).fontSize) >= 28 }))
await press(p, 'Got it', '[data-cue]'); check('the answer goes back with one click', await until(d, () => [...document.querySelectorAll('li')].some((l) => l.innerText.includes('Thirty seconds') && l.innerText.includes('Got it'))) && !(await p.$('[data-cue]')))
await d.type('input[maxlength="80"]', 'Say hello to Ada'); await press(d, 'Send'); check('and so do their own words', await until(p, () => document.querySelector('[data-cue]')?.innerText.includes('Say hello to Ada')))
await press(d, 'Take back: Say hello to Ada'); check('which can be taken back', await until(p, () => !document.querySelector('[data-cue]')))
await dan.ask('PUT', S + '/studio/cues', [{ text: 'Call the baker', seconds: 90 }, { text: '  ', seconds: 5 }]); const own = await dan.ask('GET', S + '/studio/cues'); check('the station has cues of its own', own.length === 1 && own[0].text === 'Call the baker', own)
await press(p, 'Call the control room'); check('the host calls the control room', await says(d, 'is calling you')); await press(d, "I'm here")

// ---------------------------------------------------------------- a guest, only when the director wants so
await press(p, 'Invite a guest'); await until(p, () => /\/guest#[\w-]+/.test(document.body.innerHTML + [...document.querySelectorAll('input')].map((x) => x.value).join())); const link = await p.evaluate(() => /[^\s"'<>]*\/guest#[\w-]+/.exec([document.body.innerText, ...[...document.querySelectorAll('input')].map((x) => x.value)].join(' '))?.[0])
const g = await page(br); await spy(g); await g.goto(link); await g.waitForSelector('input[autocomplete=name]'); await g.type('input[autocomplete=name]', 'Ada'); await g.click('button[type=submit]'); await until(p, () => [...document.querySelectorAll('li')].some((x) => /Ada/.test(x.innerText))); await sleep(3)
await talk(true); await loud(p, DIR); const g1 = await hears(g, DIR); check('a guest does not hear what is said to the host', g1 < -75, g1); await talk(false)
await press(d, 'The guests hear me too'); await talk(true); const g2 = await loud(g, DIR); check('unless the director wants so', g2 > -50, g2); check('   and they are told that it is not on air', await says(g, 'Dan is talking to you from the control room')); await sleep(5); await talk(false); console.log('     in the ears of the guest', g1, 'dB, then', +g2.toFixed(1), 'dB')
await sleep(LATE); const b = level(air.last(9)[0], DIR); check('on air there is nothing of it', b < -80, b); await press(g, 'Leave'); await sleep(0.5); await g.close()

// ---------------------------------------------------------------- after the show
await p.bringToFront(); await press(p, 'End the show'); await sleep(0.5); await p.evaluate(() => [...document.querySelectorAll('dialog[open] button')].pop()?.click())
check('the director is told that it is over', await says(d, 'Nobody is live right now')); air.close()
let r; for (let i = 0; i < 40; i++) { r = (await boss.ask('GET', S + '/broadcasts')).rows?.[0] ?? (await boss.ask('GET', S + '/broadcasts'))[0]; if (r?.ended_at && r.recording_size && r.voices_size) break; await sleep(1) }
const get = async (what, to) => writeFileSync(to, Buffer.from(await (await fetch(`${B}/api${S}/broadcasts/${r.id}/${what}`, { headers: { Cookie: boss.cookie, 'X-OpenRegia': '1' } })).arrayBuffer()))
const wave = (file) => { const x = execFileSync('ffmpeg', ['-v', 'error', '-i', file, '-f', 'f32le', '-ac', '1', '-ar', String(RATE), '-'], { maxBuffer: 1 << 29 }); return new Float32Array(x.buffer.slice(x.byteOffset, x.byteOffset + (x.length & ~3))) }
/** The loudest four seconds of it. */
const top = (x, f) => { let t = -140; for (let i = 0; i + 4 * RATE <= x.length; i += RATE) t = Math.max(t, level(x.subarray(i, i + 4 * RATE), f)); return +t.toFixed(1) }
/** The files of a zip, by its index. */
const unzip = (b) => { const out = []; for (let i = b.indexOf('PK\x01\x02', 0, 'latin1'); i >= 0 && b.readUInt32LE(i) === 0x02014b50; i += 46 + b.readUInt16LE(i + 28) + b.readUInt16LE(i + 30) + b.readUInt16LE(i + 32)) { const at = b.readUInt32LE(i + 42), from = at + 30 + b.readUInt16LE(at + 26) + b.readUInt16LE(at + 28), x = b.subarray(from, from + b.readUInt32LE(i + 20)); out.push([b.toString('utf8', i + 46, i + 46 + b.readUInt16LE(i + 28)), b.readUInt16LE(i + 10) ? inflateRawSync(x) : x]) } return out }
await get('audio', '/tmp/rec'); const rec = wave('/tmp/rec'); console.log('     recording: host', top(rec, HOST), 'dB, director', top(rec, DIR), 'dB'); check('nor is it in the recording', top(rec, HOST) > -40 && top(rec, DIR) < -80, [top(rec, HOST), top(rec, DIR)])
await get('voices', '/tmp/v.zip'); const v = unzip(readFileSync('/tmp/v.zip')).map(([f, b]) => { writeFileSync('/tmp/one', b); const x = wave('/tmp/one'); return [f, top(x, HOST), top(x, DIR)] }); console.log('     voices', JSON.stringify(v)); check('nor in the separate voices, which have no file of the director', v.length > 0 && !v.some((x) => /dan/i.test(x[0])) && v.every((x) => x[2] < -80), v)

// ---------------------------------------------------------------- another program: the page of the cues
for (const x of await boss.ask('GET', S + '/streamers')) if (x.username === 't199') await boss.ask('DELETE', `${S}/streamers/${x.id}`)
const dj = await boss.ask('POST', S + '/streamers', { username: 't199', display_name: 'Ben', password: 'sample-t199', is_active: true })
const q = await br.createBrowserContext(), c = await q.newPage(); await c.setViewport({ width: 390, height: 800 }); await c.goto(`${B}/demo/cues`); await c.waitForSelector('input[autocomplete=username]'); await c.type('input[autocomplete=username]', 't199'); await c.type('input[type=password]', 'wrong'); await press(c, 'Show the cues'); check('the page of the cues wants the right password', await until(c, () => document.querySelector('main').innerText.length && !document.querySelector('[data-cue]') && !/Nobody is live/.test(document.body.innerText) && [...document.querySelectorAll('main div')].some((e) => /password/i.test(e.innerText) && /wrong|right|incorrect/i.test(e.innerText))), await words(c, 'main'))
await c.evaluate(() => (document.querySelector('input[type=password]').select())); await c.type('input[type=password]', 'sample-t199'); await press(c, 'Show the cues'); await says(c, 'Nobody is live right now')
const butt = spawn('ffmpeg', ['-v', 'error', '-re', '-f', 'lavfi', '-i', 'sine=500', '-c:a', 'libmp3lame', '-b:a', '128k', '-content_type', 'audio/mpeg', '-f', 'mp3', `icecast://t199:sample-t199@${process.env.H}:8000/demo`]); butt.stderr.on('data', (x) => console.log('     ffmpeg', String(x).trim()))
check('who directs knows that they use another program, and that they read', (await says(d, 'They are live from another program')) && (await says(d, 'Their page of the cues is open')), await words(d, 'main p'))
await press(d, 'Wrap up'); check('the cue is on their page, very large', await until(c, () => { const e = document.querySelector('[data-cue] p'); return e?.innerText === 'Wrap up' && parseFloat(getComputedStyle(e).fontSize) >= 44 })); await press(c, 'In a moment', '[data-cue]'); check('and they answer from there', await until(d, () => [...document.querySelectorAll('li')].some((l) => l.innerText.includes('Wrap up') && l.innerText.includes('In a moment'))))
butt.kill('SIGKILL')

// ---------------------------------------------------------------- who may
const eva = await colleague(br, boss, 'Eva', ['view']); await eva.ask('GET', S + '/studio/cues'); check('without the permission of the Studio there is nothing', eva.status === 403, eva.status)
const ws = (await import('node:http')).request({ host: process.env.H, port: 8080, path: `/api${S}/studio/booth`, headers: { Cookie: eva.cookie, Origin: B, Connection: 'Upgrade', Upgrade: 'websocket', 'Sec-WebSocket-Version': '13', 'Sec-WebSocket-Key': 'AAAAAAAAAAAAAAAAAAAAAA==' } }); const code = await new Promise((ok) => { ws.on('response', (r) => ok(r.statusCode)); ws.on('upgrade', () => ok(101)); ws.on('error', () => ok(0)); ws.end() }); check('   nor the line of the headset', code === 403, code)
check('no error in any page', errors.size === 0, [...errors]); await boss.ask('PUT', S + '/studio/cues', []); await boss.ask('DELETE', `${S}/streamers/${dj.id}`); await boss.ask('PUT', S, { broadcast: was }); await dan.bye(); await eva.bye(); await far.close(); await done(br)
