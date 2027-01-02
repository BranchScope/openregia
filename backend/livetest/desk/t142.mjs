// Points, loops and two tracks on the same beat: what arrives on air, and what stays in the library.
import { Ear, browser, call, check, done, heard, knocks, load, page, press, sleep, sound, studio, upload } from './lib.mjs'
const slow = process.env.CI ? 2 : 1 // four cores for the server and the browser together
const A = [0.5, 300], B = [60 / 126, 340], LATE = 7
const br = await browser(), p = await page(br), { S, open } = await studio(p)
const old = (await call('GET', S + '/media?flat=1&q=T142&limit=50')).files; if (old.length) await call('POST', S + '/media/batch', { do: 'delete', ids: old.map((x) => x.id) })
const a = await upload(S, sound('a.flac', 240, knocks(...A), '0'), 'T142 Slow.flac'), b = await upload(S, sound('b.flac', 240, '0', knocks(...B)), 'T142 Fast.flac'); check('two tracks', a.id && b.id, [a, b])
const points = (x) => call('GET', `${S}/media/${x.id}/points`)
await open(); await press(p, 'Points and loops'); await load(p, 'Deck A', 'T142 Slow'); await load(p, 'Deck B', 'T142 Fast')
const t0 = Date.now(); await p.waitForFunction(() => /120 BPM/.test(document.body.innerText) && /126 BPM/.test(document.body.innerText), { timeout: 90000 }).catch(() => {}); const text = () => p.evaluate(() => [...document.querySelectorAll('section[aria-label]')].map((s) => s.innerText.replace(/\s+/g, ' ')).join(' || '))
check('the beat is found by itself', /120 BPM/.test(await text()) && /126 BPM/.test(await text()), await text()); console.log(`     in ${((Date.now() - t0) / 1000).toFixed(0)} s`, JSON.stringify(await points(a)), JSON.stringify(await points(b)))
await press(p, 'Play', 'Deck A'); await sleep(0.3); await press(p, 'Go live'); await p.waitForFunction(() => document.body.innerText.includes('End the show'), { timeout: 20000 })
const air = new Ear('/listen/demo/radio.mp3'); await sleep(10)
const gaps = (l) => l.slice(1).map((x, i) => x.at - l[i].at), even = (l, period, by) => gaps(l).every((g) => Math.abs(g - period) < by), worst = (l, period) => +(Math.max(...gaps(l).map((g) => Math.abs(g - period))) * 1000).toFixed(2)

// the track passes from the player of the browser to ours and back while it is on air
await press(p, 'Points and loops'); await sleep(5); await press(p, 'Points and loops'); await sleep(5 + LATE); let l = heard(air.last(16)[0], A[1]); console.log('     closed and opened again: off by at most', worst(l, 0.5), 'ms'); check('opening and closing the panel is not heard', l.length > 29 && even(l, 0.5, 0.004) && l.every((x, i) => !i || x.n === (l[i - 1].n + 1) % 50), l)

// a point, by the mouse and by the keyboard
await press(p, 'Put point 1 here', 'section Deck A'); await sleep(1); let k = (await points(a)).points[0]; check('a point is put where the track is, on a beat', k?.n === 1 && k.at > 5 && Math.abs(k.at / 0.5 - Math.round(k.at / 0.5)) < 0.03, k)
await sleep(5); await p.keyboard.down('Shift'); await p.keyboard.press('KeyQ'); await p.keyboard.up('Shift'); await sleep(LATE); l = heard(air.last(9)[0], A[1])
const jump = l.findIndex((x, i) => i && x.n !== (l[i - 1].n + 1) % 50); console.log('     beats', l.map((x) => x.n).join(' '), 'gap off by at most', worst(l, 0.5), 'ms'); check('Shift and Q go back to it, and nobody loses the beat', jump > 0 && Math.abs(l[jump].n - Math.round(k.at / 0.5) % 50) <= 1 && even(l, 0.5, 0.004), l)

// four bars for a minute
await press(p, '4 bars', 'section Deck A'); await sleep(64 + LATE); l = heard(air.last(60)[0], A[1]); const first = l.findIndex((x, i) => i && x.n !== (l[i - 1].n + 1) % 50), turns = l.filter((x, i) => i && x.n !== (l[i - 1].n + 1) % 50).length
console.log('     a minute:', l.length, 'beats, from the first to the last', (l.at(-1).at - l[0].at).toFixed(4), 's instead of', ((l.length - 1) * 0.5).toFixed(4), '- off by at most', worst(l, 0.5), 'ms,', turns, 'turns')
check('four bars repeat for a minute, in time', l.length > 117 && Math.abs(l.at(-1).at - l[0].at - (l.length - 1) * 0.5) < 0.003 * slow && even(l, 0.5, 0.004 * slow) && turns >= 7 && l.slice(first, -16).every((x, i) => x.n === l[first + i + 16].n), l.slice(0, 40))
await press(p, '4 bars', 'section Deck A'); await sleep(8 + LATE); l = heard(air.last(6)[0], A[1]); check('then the track goes on from there', l.every((x, i) => !i || x.n === (l[i - 1].n + 1) % 50) && even(l, 0.5, 0.004), l)

// two tracks on the same beat
await press(p, 'Play', 'Deck B'); await sleep(2); await press(p, 'Same beat as Deck A', 'section Deck B'); await sleep(LATE + 31)
const apart = (s) => { const [x, y] = air.last(s), u = heard(x, A[1]), v = heard(y, B[1]); return v.slice(1, -1).map((o) => (o.at - u.reduce((m, q) => (Math.abs(q.at - o.at) < Math.abs(m.at - o.at) ? q : m)).at) * 1000) }
const mean = (l) => l.reduce((s, x) => s + x, 0) / l.length
let d = apart(30); console.log('     the same beat for 30 s: apart by', mean(d).toFixed(1), 'ms on average,', Math.max(...d.map(Math.abs)).toFixed(1), 'ms at most, over', d.length, 'beats'); check('two tracks beat together', d.length > 50 && d.every((x) => Math.abs(x) < 14 * slow) && Math.abs(mean(d)) < 6 * slow, d); check('   at 120 both', (await text()).match(/120 BPM/g)?.length === 2, await text())
const was = mean(d); for (let i = 0; i < 4; i++) { await press(p, 'A hundredth of a second forward', 'section Deck B'); await sleep(0.3) } await sleep(LATE + 11); d = apart(10); console.log('     four touches of a hundredth of a second:', (mean(d) - was).toFixed(1), 'ms'); check('a touch moves one of them a little', Math.abs(mean(d) - was + 40) < 7, d)
await press(p, 'Its own speed', 'section Deck B'); await sleep(8); check('it goes back to its own speed', /126 BPM/.test(await text()), await text())

// a controller
await press(p, 'MIDI keys'); await sleep(0.5); await press(p, 'Go to point 1', 'section Deck A'); await p.evaluate(() => midi(0x91, 36, 127)); await press(p, 'Done'); await sleep(0.3)
await p.evaluate(() => midi(0x90, 36, 127)); await sleep(LATE); l = heard(air.last(5)[0], A[1]); check('the same key of the other half of the controller does nothing', l.every((x, i) => !i || x.n === (l[i - 1].n + 1) % 50), l)
await p.evaluate(() => midi(0x91, 36, 127)); await sleep(LATE); l = heard(air.last(8)[0], A[1]); check('a key of the controller goes to the point', l.some((x, i) => i && x.n !== (l[i - 1].n + 1) % 50) && even(l, 0.5, 0.004), l)

// a name, a page opened again, and the point taken away
await press(p, 'Edit', 'section Deck A'); await press(p, 'Change point 1', 'section Deck A'); await p.waitForSelector('dialog[open] input'); await p.type('dialog[open] input', 'Chorus'); await press(p, 'Save'); await sleep(1); k = (await points(a)).points[0]; check('a point has a name', k.name === 'Chorus', k)
await press(p, 'End the show'); await sleep(1); await open(); await load(p, 'Deck B', 'T142 Slow'); await sleep(2); check('the next time it is there, and the panel is as it was left', /Chorus/.test(await text()), await text())
await press(p, 'Edit', 'section Deck B'); await press(p, 'Change point 1', 'section Deck B'); await sleep(0.5); await press(p, 'Remove'); await sleep(1); check('and it can be taken away', (await points(a)).points.length === 0, await points(a))
await call('POST', S + '/media/batch', { do: 'delete', ids: [a.id, b.id] }); air.close(); await done(br)
