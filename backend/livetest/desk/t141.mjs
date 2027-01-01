// The full mixer: what each knob does on air, the cut, the filter, and a track that only the host hears.
import { Ear, browser, call, check, done, ears, levels, otherOutput, page, press, put, slide, sleep, sound, studio, tones, upload } from './lib.mjs'
const THREE = [60, 800, 8000], LATE = 7 // seconds until it is heard
const mic = sound('mic.wav', 20, tones([70, 900, 7000])), a = sound('a.wav', 600, tones(THREE)), b = sound('b.wav', 600, tones([1500])), j = sound('j.wav', 50, tones([100, 500, 5000]))
const br = await browser(mic), p = await page(br), { S, open } = await studio(p)
for (const x of await call('GET', S + '/studio/pads')) if (x.label.startsWith('T141')) await call('DELETE', `${S}/pads/${x.id}`)
const m = await upload(S, j, 'T141 jingle.wav'); await call('POST', S + '/pads', { media_id: m.id, label: 'T141 jingle', color: '#2f6f73', mode: 'loop' })
await open()
check('the new things are folded', !(await p.$('input[aria-label="Filter, Deck A"]')) && (await p.$$eval('button[aria-expanded]', (l) => l.filter((x) => /Full mixer|Points and loops|Play that again/.test(x.innerText)).every((x) => x.getAttribute('aria-expanded') === 'false'))))
await put(p, 0, a); await sleep(1); await press(p, 'Play', 'Deck A'); await sleep(0.5); await press(p, 'Go live')
await p.waitForFunction(() => document.body.innerText.includes('End the show'), { timeout: 20000 })
const air = new Ear('/listen/demo/radio.mp3'); await sleep(12)
const now = (l = THREE) => levels(air.last(1.5)[0], l)
const plain = now(); console.log('     as it was', plain); check('the track is on air', plain.every((x) => x > -40), plain)
await press(p, 'Full mixer'); await sleep(LATE); let x = now(); check('opening the mixer changes nothing', x.every((v, i) => Math.abs(v - plain[i]) < 0.3), x)
const by = async (name, set, want, back) => { await set(); await sleep(LATE); const d = now().map((v, i) => +(v - plain[i]).toFixed(1)); console.log('    ', name.padEnd(22), d.join('  ')); check(name, want(d), d); await back() }
const knob = (n, v) => () => slide(p, `${n}, Deck A`, v), near = (d, ...w) => d.every((v, i) => w[i] === null || Math.abs(v - w[i]) < 1.5)
await by('bass at the least', knob('Bass', -24), (d) => near(d, -24, 0, 0), knob('Bass', 0))
await by('bass at the most', knob('Bass', 9), (d) => near(d, 9, 0, 0), knob('Bass', 0))
await by('mids at the least', knob('Mids', -24), (d) => near(d, 0, -22, 0), knob('Mids', 0))
await by('mids at the most', knob('Mids', 9), (d) => near(d, 0, 9, 0), knob('Mids', 0))
await by('treble at the least', knob('Treble', -24), (d) => near(d, 0, 0, -24), knob('Treble', 0))
await by('treble at the most', knob('Treble', 9), (d) => near(d, 0, 0, 9), knob('Treble', 0))
for (const [n, i] of [['bass', 0], ['mids', 1], ['treble', 2]]) { const c = () => press(p, `Cut the ${n}, Deck A`); await by(`${n} cut`, c, (d) => d[i] < -30 && d.every((v, k) => k === i || Math.abs(v) < 1), c) }
await by('filter to the left', knob('Filter', -1), (d) => d[0] > -2 && d[1] < -45 && d[2] < -45, knob('Filter', 0))
await by('filter to the right', knob('Filter', 1), (d) => d[0] < -45 && d[1] < -45 && d[2] > -6, knob('Filter', 0))
await by('gain at the least', knob('Gain', -12), (d) => near(d, -12, -12, -12), knob('Gain', 0))
await by('gain at the most', knob('Gain', 12), (d) => d.every((v) => v > 7 && v < 12.5), knob('Gain', 0))
await sleep(LATE); x = now(); check('back in the middle, it is as it was', x.every((v, i) => Math.abs(v - plain[i]) < 0.3), x)

// a track only for the host
const title = async () => (await call('GET', '/public/demo/nowplaying')).now.title, before = await title()
await put(p, 1, b); await sleep(1); await press(p, 'In my headphones', 'li Deck B'); await press(p, 'Play', 'Deck B'); await sleep(LATE)
let [l, r] = await ears(p); console.log('     left ear', [1500, ...THREE].map(l), 'right ear', [1500, ...THREE].map(r))
check('the track being prepared is in the left ear, alone', l(1500) > -40 && THREE.every((f) => l(f) < -75), [1500, ...THREE].map(l)); check('   and the show in the right one', r(1500) < -75 && THREE.every((f) => r(f) > -45), [1500, ...THREE].map(r))
x = [...now([1500]), ...now()]; check('it does NOT go on air', x[0] < -75 && x.slice(1).every((v, i) => Math.abs(v - plain[i]) < 0.3), x); check('   nor does its title', (await title()) === before, await title())
await slide(p, 'Volume of Deck B', 1); await sleep(LATE); x = now([1500]); check('it does when its volume goes up', x[0] > -40, x); check('   with its title', (await title()) === 'b', await title())
// another output of the computer
const outs = await p.evaluate(async () => (await navigator.mediaDevices.enumerateDevices()).filter((d) => d.kind === 'audiooutput').map((d) => [d.deviceId, d.label])); console.log('     outputs', JSON.stringify(outs.map((o) => o[1])))
await press(p, 'Open the microphone'); await sleep(1); const opts = await p.evaluate(() => { const s = [...document.querySelectorAll('select')].find((x) => x.closest('div')?.innerText.includes('Where you hear the track you prepare') || x.labels?.[0]?.innerText.startsWith('Where you hear')); return s ? [...s.options].map((o) => o.value) : null })
if (opts?.length > 2) {
  await p.evaluate((v) => { const s = [...document.querySelectorAll('select')].find((x) => [...x.options].some((o) => o.value === v)); Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value').set.call(s, v); s.dispatchEvent(new Event('change', { bubbles: true })) }, opts.at(-1)); await sleep(2)
  ;[l, r] = await ears(p); check('with another output both ears have the show', l(800) > -60 && r(800) > -60, [l(800), r(800)]); const o = [await otherOutput(p, 1500), await otherOutput(p, 800)]; check('   and the other output only the track being prepared', o[0] > -40 && o[1] < -75, o)
} else check('there is another output to choose', false, opts)

// the microphone, the jingles
await press(p, 'Pause', 'Deck A'); await press(p, 'Pause', 'Deck B'); await sleep(LATE); const M = [70, 900, 7000], v0 = now(M); console.log('     the microphone', v0)
await press(p, 'Cut the bass, Microphone'); await sleep(LATE); x = now(M).map((v, i) => +(v - v0[i]).toFixed(1)); check('the bass of the microphone is cut', x[0] < -30 && Math.abs(x[1]) < 1 && Math.abs(x[2]) < 1, x)
await press(p, 'Microphone open'); await press(p, 'T141 jingle'); await sleep(LATE); const J = [100, 500, 5000], j0 = now(J); await press(p, 'Cut the mids, Jingles'); await sleep(LATE); x = now(J).map((v, i) => +(v - j0[i]).toFixed(1)); check('the mids of the jingles are cut', x[1] < -12 && Math.abs(x[0]) < 1.5 && Math.abs(x[2]) < 1.5, [j0, x])

// a guest, with the same microphone
await press(p, 'T141 jingle'); await press(p, 'Invite a guest'); await sleep(3); const link = await p.evaluate(() => /\S*\/guest#[\w-]+/.exec([document.body.innerText, ...[...document.querySelectorAll('input')].map((x) => x.value)].join(' '))?.[0])
const g = await page(br); await g.goto(link); await g.waitForSelector('input[autocomplete=name]'); await g.type('input[autocomplete=name]', 'Ada'); await g.click('button[type=submit]'); await sleep(6); await p.bringToFront()
await p.evaluate(() => [...document.querySelectorAll('li')].find((x) => /Ada/.test(x.innerText))?.querySelectorAll('button[aria-pressed]').forEach((b) => /air/.test(b.innerText) && b.click())); await sleep(LATE); const g0 = now(M); console.log('     a guest', g0); check('the guest is on air', g0[1] > -45, g0)
await press(p, 'Cut the mids, Guests, all together'); await sleep(LATE); x = now(M).map((v, i) => +(v - g0[i]).toFixed(1)); check('the mids of the guests are cut', x[1] < -25 && Math.abs(x[0]) < 3 && Math.abs(x[2]) < 3, x)
await press(p, 'End the show'); await call('POST', S + '/media/batch', { do: 'delete', ids: [m.id] }); air.close(); await done(br)
