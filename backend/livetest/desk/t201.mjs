// The change of the guard: who comes next hears who is on air, and nobody hears them. The line passes at the end of a shift from
// another program, then by hand from one Studio to another. On air there is no gap and nothing twice, and the shows are three.
import { execFileSync, spawn } from 'node:child_process'
import { writeFileSync } from 'node:fs'
import { B, Ear, RATE, browser, check, done, heard, knocks, level, page, sleep, sound } from './lib.mjs'
import { Person, colleague, errors, press, says, until, words } from './panel.mjs'
const MIC = { ann: [400, 7000], dan: [2000, 6000], ben: [3600, 5000] } // where the knocks begin, and the tone under them
const LATE = 7, mic = (n, s = 25) => `${knocks(0.5, MIC[n][0])}+0.06*sin(2*PI*${MIC[n][1]}*t)`
const one = await browser(sound('ann.wav', 25, mic('ann'))), two = await browser(sound('dan.wav', 25, mic('dan')))
const boss = await Person.enter(one), { S } = boss, st = await boss.ask('GET', S), was = st.broadcast
await boss.ask('PUT', S, { broadcast: { ...was, record_streams: true } })
const dan = await colleague(two, boss, 'Dan', ['view', 'studio', 'reports'])
for (const x of await boss.ask('GET', S + '/streamers')) if (x.username === 't201') await boss.ask('DELETE', `${S}/streamers/${x.id}`)
const hhmm = (t) => +new Date(t).toLocaleTimeString('en-GB', { timeZone: st.timezone, hour: '2-digit', minute: '2-digit' }).replace(':', '')
const ends = Math.ceil((Date.now() + 30_000) / 60_000) * 60_000 // a shift ends on the minute
const ben = await boss.ask('POST', S + '/streamers', { username: 't201', display_name: 'Ben', password: 'sample-t201', is_active: true, schedule: [{ start_time: hhmm(ends - 20 * 60_000), end_time: hhmm(ends), days: [] }] })

/** A page of somebody, with an ear on every voice that arrives in it. */
const open = async (who, br, path) => {
  const p = await page(br), [name, value] = who.cookie.split(/=(.*)/)
  await p.evaluateOnNewDocument(() => { const d = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, 'srcObject'); window.came = []; Object.defineProperty(HTMLMediaElement.prototype, 'srcObject', { ...d, set(v) { if (v && !this.muted) window.came.push(v); d.set.call(this, v) } }) })
  await p.setCookie({ name, value, url: B }); await p.goto(B + who.home + '/' + path); await says(p, 'Go live'); return p
}
const arrives = async (p, f) => { const [x, r] = await p.evaluate(async () => { const c = new AudioContext(), m = new AnalyserNode(c, { fftSize: 32768 }); for (const s of window.came) if (s.active) c.createMediaStreamSource(s).connect(m); await new Promise((ok) => setTimeout(ok, 1500)); const x = new Float32Array(m.fftSize); m.getFloatTimeDomainData(x); const r = c.sampleRate; await c.close(); return [[...x], r] }); return +level(x, f, r).toFixed(1) }
const ears = async (p, f) => { const [x, r] = await p.evaluate(() => { const x = new Float32Array(window.ears[0].fftSize); window.ears[0].getFloatTimeDomainData(x); return [[...x], window.rate] }); return +level(x, f, r).toFixed(1) }
/** What was on air around a change: the longest silence, and the knocks of each one. */
const joint = (x, a, b) => {
  const w = RATE / 100; let most = 0, now = 0, at = 0
  for (let i = 0; i + w <= x.length; i += w) { let s = 0; for (let k = i; k < i + w; k++) s += x[k] * x[k]; now = Math.sqrt(s / w) < 0.006 ? now + 10 : 0; if (now > most) (most = now), (at = i / RATE) }
  const of = (n) => heard(x, MIC[n][0]).filter((o) => level(x.subarray(o.at * RATE, o.at * RATE + RATE * 0.08), MIC[n][0] + 20 * o.n) > -24)
  const k = [of(a), of(b)], step = (l) => l.every((o, i) => !i || (o.n - l[i - 1].n + 50) % 50 === 1)
  return { silence: most, at: +at.toFixed(2), first: k[0].map((o) => o.n), then: k[1].map((o) => o.n), good: k[0].length > 2 && k[1].length > 2 && step(k[0]) && step(k[1]) && k[0].at(-1).at < k[1][0].at }
}
const live = async () => (await boss.ask('GET', S + '/overview')).live
const wait = async (f, s = 15) => { for (let i = 0; i < s * 5; i++) { const v = await f(); if (v) return v; await sleep(0.2) } return f() }

// ---------------------------------------------------------------- from another program, at the end of the shift
const butt = spawn('ffmpeg', ['-v', 'error', '-re', '-f', 'lavfi', '-i', `aevalsrc='${mic('ben')}':s=44100`, '-ac', '2', '-c:a', 'libmp3lame', '-b:a', '128k', '-content_type', 'audio/mpeg', '-f', 'mp3', `icecast://t201:sample-t201@${process.env.H}:8000/demo`], { stdio: 'ignore' })
const d = await open(dan, two, 'studio'); check('Ben is on air with another program', await wait(async () => (await live())?.name === 'Ben'))
const air = new Ear('/listen/demo/radio.mp3')
check('who opens the Studio can take over', await says(d, 'Take over from Ben')); await press(d, 'Open the microphone'); await press(d, 'I come next')
check('   they hear the station, and know it is late', await says(d, 'You hear Ben from the station')); check('   they see how much time there is', await until(d, () => [...document.querySelectorAll('[role=timer]')].some((e) => /^[0-2]:\d\d/.test(e.innerText) && /to the end of the time of Ben/.test(e.innerText))), await words(d, 'main [role=timer]'))
const c = await page(two); await c.goto(`${B}/demo/cues`); await c.waitForSelector('input[autocomplete=username]'); await c.type('input[autocomplete=username]', 't201'); await c.type('input[type=password]', 'sample-t201'); await press(c, 'Show the cues')
check('who is on air sees them on the page of the cues', await says(c, 'Dan comes after you')); await press(d, "I'm ready"); check('   and then that they are ready', await says(c, 'Dan is ready to take over'))
await c.evaluate(() => [...document.querySelectorAll('label')].find((l) => /Pass it by itself at/.test(l.innerText)).click()); check('both agreed on the time', await says(d, 'the line is yours by itself'))
await sleep(1); check('nobody hears them yet', level(air.last(4)[0], MIC.dan[1]) < -75 && (await live()).name === 'Ben', level(air.last(4)[0], MIC.dan[1]))
for (let left; (left = ends - Date.now() - 2000) > 0; ) await sleep(Math.min(5, left / 1000))
check('the line passes', await until(d, () => document.body.innerText.includes('End the show'))); const late = (Date.now() - ends) / 1000; check('   at the time of the schedule', Math.abs(late) < 2, late)
check('   and the show is theirs', await wait(async () => (await live())?.name === 'Dan', 5), await live()); check('   the focus is not lost', await d.evaluate(() => document.activeElement?.id === 'desk-status'), await d.evaluate(() => document.activeElement?.outerHTML.slice(0, 200)))

// ---------------------------------------------------------------- from one Studio to another, by hand
const p = await open(boss, one, 'studio'); check('the next one', await says(p, 'Take over from Dan')); await sleep(LATE - 3); const first = joint(air.last(12)[0], 'ben', 'dan'); console.log('     from a program:', JSON.stringify(first)); check('no silence over 100 ms', first.silence <= 100, first); check('nothing is missing or heard twice', first.good, first)
await press(p, 'I come next'); check('   they hear the studio as it is', await says(p, 'You hear Dan as they are now')); const in1 = await arrives(p, MIC.dan[1]); check('      really', in1 > -60, in1)
await press(p, 'Open the microphone'); await sleep(0.5); const q0 = await ears(p, MIC.ann[1]); await p.evaluate(() => [...document.querySelectorAll('label')].find((l) => /Hear my own voice/.test(l.innerText)).click()); await sleep(1.2); const q1 = await ears(p, MIC.ann[1]); check('   they hear their own voice only if they want', q0 < -75 && q1 > -45, [q0, q1])
await press(p, "I'm ready"); check('who is on air sees it', await says(d, 'is ready to take over')); await sleep(2); await d.bringToFront(); await press(d, 'Give them the line')
check('the line passes', await until(p, () => document.body.innerText.includes('End the show'))); check('   the other is told, and is off', (await says(d, 'has the line now. Your show is over.')) && (await until(d, () => [...document.querySelectorAll('button')].some((b) => b.innerText === 'Go live')))); await sleep(1.2); const q2 = await ears(p, MIC.ann[1]); check('   their own voice leaves the headphones', q2 < -75, q2)
await sleep(LATE); const second = joint(air.last(12)[0], 'dan', 'ann'); console.log('     from a Studio:', JSON.stringify(second)); check('no silence over 100 ms', second.silence <= 100, second); check('nothing is missing or heard twice', second.good, second)
const np = await (await fetch(B + '/api/public/demo/nowplaying')).json(); check('the title is theirs', np.live.active && np.live.streamer !== 'Dan' && np.live.streamer !== 'Ben' && JSON.stringify(np.now).includes(np.live.streamer), [np.live, np.now])

// ---------------------------------------------------------------- the shows are three
await p.bringToFront(); await press(p, 'End the show'); await sleep(0.5); await p.evaluate(() => [...document.querySelectorAll('dialog[open] button')].pop()?.click())
const shows = await wait(async () => { const r = await boss.ask('GET', S + '/broadcasts'), l = (r.rows ?? r).slice(0, 3); return l.every((x) => x.ended_at && x.recording_size) && !(await live()) && l }, 25); const [x3, x2, x1] = shows || []
check('three shows, one after the other', shows && Math.abs(new Date(x1.ended_at) - new Date(x2.started_at)) < 1000 && Math.abs(new Date(x2.ended_at) - new Date(x3.started_at)) < 1000, shows && shows.map((x) => [x.started_at, x.ended_at]))
const of = async (x) => { writeFileSync('/tmp/r', Buffer.from(await (await fetch(`${B}/api${S}/broadcasts/${x.id}/audio`, { headers: { Cookie: boss.cookie, 'X-OpenRegia': '1' } })).arrayBuffer())); const b = execFileSync('ffmpeg', ['-v', 'error', '-i', '/tmp/r', '-f', 'f32le', '-ac', '1', '-ar', String(RATE), '-'], { maxBuffer: 1 << 29 }), y = new Float32Array(b.buffer.slice(b.byteOffset, b.byteOffset + (b.length & ~3))); return Object.values(MIC).map(([, f]) => { let t = -140; for (let i = 0; i + 2 * RATE <= y.length; i += RATE) t = Math.max(t, level(y.subarray(i, i + 2 * RATE), f)); return +t.toFixed(1) }) }
if (shows) { const r = [await of(x1), await of(x2), await of(x3)]; console.log('     in the recordings (Ann, Dan, Ben):', JSON.stringify(r)); check('each recording has one voice and no other', [2, 1, 0].every((k, i) => r[i].every((v, j) => (j === k ? v > -45 : v < -65))), r) }
check('no error in any page', errors.size === 0, [...errors])
air.close(); butt.kill('SIGKILL'); await boss.ask('DELETE', `${S}/streamers/${ben.id}`); await boss.ask('PUT', S, { broadcast: was }); await dan.bye(); await two.close(); await done(one)
