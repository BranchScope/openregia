// Play that again: the last seconds on air once more, once, with a jingle before; and a piece of them kept among the jingles.
import { Ear, browser, call, check, done, heard, knocks, page, press, put, sleep, sound, studio, upload, levels } from './lib.mjs'
const A = [0.5, 300], LATE = 7
const br = await browser(), p = await page(br), { S, open } = await studio(p)
const wipe = async () => { for (const x of await call('GET', S + '/studio/pads')) if (/^T143/.test(x.label)) await call('DELETE', `${S}/pads/${x.id}`); for (const q of ['T143']) { const l = (await call('GET', `${S}/media?flat=1&q=${q}&limit=50`)).files; if (l.length) await call('POST', S + '/media/batch', { do: 'delete', ids: l.map((x) => x.id) }) } }
await wipe()
const a = sound('a.wav', 300, knocks(...A)), j = await upload(S, sound('j.wav', 2, '0.1*sin(2*PI*3000*t)'), 'T143 before.wav'); await call('POST', S + '/pads', { media_id: j.id, label: 'T143 before', color: '#2f6f73' })
await open(); await put(p, 0, a); await sleep(1); await press(p, 'Play', 'Deck A'); await press(p, 'Go live'); await p.waitForFunction(() => document.body.innerText.includes('End the show'), { timeout: 20000 })
const air = new Ear('/listen/demo/radio.mp3'), ns = (s) => heard(air.last(s)[0], A[1]).map((x) => x.n), steps = (l) => l.slice(1).map((n, i) => (n - l[i] + 50) % 50)
await press(p, 'Play that again'); const text = () => p.evaluate(() => document.body.innerText.replace(/\s+/g, ' '))
await sleep(12); check('it says how much it has', /\d+ seconds are ready/.test(await text()), (await text()).match(/.{60}are ready/)?.[0]); await sleep(22); check('and when it has all thirty', /The last thirty seconds are ready/.test(await text()))

// the key, with the track stopped: what goes on air is only the repeat
await press(p, 'Pause', 'Deck A'); await sleep(1); await p.evaluate(() => document.activeElement?.blur()); await p.keyboard.press('Backspace'); await sleep(0.3); check('the button becomes the one that stops it', /Stop/.test(await p.evaluate(() => [...document.querySelectorAll('button')].filter((b) => b.ariaPressed === 'true').map((b) => b.innerText).join())), ''); await sleep(22 + LATE)
let l = ns(38), st = steps(l), cut = st.findIndex((x) => x !== 1); console.log('     on air', l.join(' ')); check('the last ten seconds are heard once more', st.filter((x) => x !== 1).length === 1 && l.length - cut - 1 >= 17 && l.length - cut - 1 <= 20, l); check('   and just once: then there is silence', ns(6).length === 0, ns(6))

// five seconds, with the jingle before
await press(p, 'Play', 'Deck A'); await sleep(8); await press(p, '5 s'); await p.evaluate(() => { const s = [...document.querySelectorAll('select')].find((x) => [...x.options].some((o) => o.text === 'T143 before')); Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value').set.call(s, [...s.options].find((o) => o.text === 'T143 before').value); s.dispatchEvent(new Event('change', { bubbles: true })) })
await press(p, 'Pause', 'Deck A'); await sleep(0.5); await press(p, 'The last 5 seconds again'); await sleep(12 + LATE)
const [x] = air.last(19), W = 4410, tone = []; for (let i = 0; i + W < x.length; i += W) tone.push(levels(x.subarray(i, i + W), [3000])[0] > -32)
const t0 = tone.indexOf(true) / 10, t1 = tone.lastIndexOf(true) / 10, kn = heard(x, A[1]).filter((k) => k.at > t1 + 0.1); console.log('     the jingle from', t0, 'to', t1, '- then', kn.length, 'beats, from', kn[0]?.at.toFixed(2), 'to', kn.at(-1)?.at.toFixed(2)); check('the jingle comes first, whole', t1 - t0 > 1.6 && t1 - t0 < 2.2, [t0, t1]); check('   then the five seconds', kn.length >= 7 && kn.length <= 10 && kn[0].at < t1 + 1.2, kn)

// stopped halfway
await press(p, 'Play', 'Deck A'); await sleep(8); await press(p, '20 s'); await press(p, 'Pause', 'Deck A'); await sleep(0.3); await press(p, 'The last 20 seconds again'); await sleep(4); await press(p, 'Stop'); await sleep(LATE + 4); check('it can be stopped', ns(3).length === 0, ns(3))

// while the show goes on: the track is not touched
await press(p, 'Play', 'Deck A'); await sleep(LATE + 8); const run = ns(6); check('the track goes on from where it was', run.length > 8 && steps(run).every((s) => s === 1), run)

// kept among the jingles
await press(p, 'Forget this piece'); await sleep(0.3); await press(p, 'Choose the point on the wave'); await sleep(0.5); await press(p, 'Only in my headphones'); await sleep(0.5); await press(p, 'Stop'); await press(p, 'Save it among the jingles'); await p.waitForSelector('dialog[open] input'); await p.type('dialog[open] input', 'T143 goal'); await press(p, 'Save'); await sleep(4)
const pad = (await call('GET', S + '/studio/pads')).find((x) => x.label === 'T143 goal'); check('a piece is kept on a button', pad && Math.abs(pad.length - 20) < 0.2, pad)
await press(p, 'Forget this piece'); await press(p, 'End the show'); await sleep(1); const left = await p.evaluate(async () => [...(await indexedDB.databases()).map((x) => x.name), ...(await caches.keys()), ...Object.keys(localStorage).map((k) => [k, localStorage[k].length])]); check('nothing of it is left on the disk of the browser', left.every((x) => x === 'openregia-shows' || x[1] < 2000), left)

// with the seconds of safety, Backspace throws away: what was said must not come back on air from here
await p.evaluate(() => localStorage.setItem('regia-safety', '10')); await open(); await put(p, 0, a); await sleep(1); await press(p, 'Play', 'Deck A'); await press(p, 'Go live'); await p.waitForFunction(() => document.body.innerText.includes('Throw away what was just said'), { timeout: 20000 }); await sleep(14)
const ready = async () => +((await text()).match(/(\d+) seconds are ready/)?.[1] ?? 0), had = await ready(); await p.evaluate(() => document.activeElement?.blur()); await p.keyboard.press('Backspace'); await sleep(1.5); const now = await text(), has = await ready(); check('with the safety on, the key throws away', /thrown away/.test(now), now.slice(0, 300)); check('   nothing is played again', !/Stop it/.test(now)); check('   and what was said is gone from here too', had >= 10 && has <= 3, [had, has])
await p.evaluate(() => localStorage.removeItem('regia-safety')); await press(p, 'End the show'); await sleep(1)
if (pad) await call('DELETE', `${S}/pads/${pad.id}`); const f = (await call('GET', `${S}/media?flat=1&q=T143&limit=50`)).files; console.log('     files', f.map((x) => x.path).join(', ')); await wipe(); air.close(); await done(br)
