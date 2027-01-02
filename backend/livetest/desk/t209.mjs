// How the station sounds to them, in a real browser: what each way of listening takes away is measured on the sound that comes out, and the words are right for two tracks made on purpose.
import { browser, check, done, ears, page, sleep, sound, tones } from './lib.mjs'
import { Person, button, errors, fits, press, says, until, upload } from './panel.mjs'
const br = await browser(), me = await Person.enter(br), { S } = me
// A voice that is nearly the opposite on the other side: the two together have 9 dB less. And a jingle of nothing but bass.
const voice = tones([500, 1000, 2000], -20), low = tones([90], -20)
const wide = await upload(me, sound('wide.wav', 40, `${low}+${voice}`, `${low}-0.45*(${voice})`), 'T209 wide voice.wav'), bass = await upload(me, sound('bass.wav', 40, tones([60, 90], -14)), 'T209 bass jingle.wav')
const before = JSON.stringify(await me.ask('GET', S))
const p = await page(me.own); p.on('pageerror', (e) => errors.set(e.message, p.url())); await p.setViewport({ width: 390, height: 900 }); await me.go(p, 'audio/ear')
check('the panel is there', await says(p, 'How it sounds to them')); await fits(p, 'it fits in a small phone')
const P = 'section:has([aria-label="Where it is heard"])'
const choose = async (title) => { await p.evaluate((q) => [...document.querySelectorAll(`${q} [aria-label="Track"] button`)][0].click(), P); await p.waitForSelector('dialog[open] input'); await p.type('dialog[open] input', title); await until(p, (x) => [...document.querySelectorAll('dialog[open] li')].length === 1 && document.querySelector('dialog[open] li').innerText.includes(x), title); await press(p, 'Choose…', 'dialog[open]'); await until(p, () => !document.querySelector('dialog[open]')) }
const way = async (name) => { await p.evaluate((q, n) => [...document.querySelectorAll(`${q} [aria-label="Where it is heard"] button`)].find((b) => b.innerText.startsWith(n)).click(), P, name); await sleep(1.3); const [l, r] = await ears(p); return { l, r } }
const panel = () => p.evaluate((q) => document.querySelector(q).innerText, P)
await press(p, 'A track', P); await sleep(0.3); await choose('T209 wide voice'); await press(p, 'Listen', P); check('it plays', await until(p, (q) => [...document.querySelectorAll(`${q} button`)].some((b) => b.innerText.trim() === 'Stop'), P)); await sleep(1)
const as = await way('As it is'), at = { bass: as.l(90), voice: as.l(1000) }
check('as it is: as in the file, and the two sides are different', Math.abs(at.bass + 20) < 1.5 && Math.abs(at.voice + 20) < 1.5 && Math.abs(as.r(1000) - at.voice + 6.9) < 1, [at, as.r(1000)])
const mono = await way('In mono'); check('in mono the two sides are the same', Math.abs(mono.l(1000) - mono.r(1000)) < 0.3, [mono.l(1000), mono.r(1000)]); const m = (mono.l(1000) - mono.l(90)) - (at.voice - at.bass); check('   and the voice is lower, against the bass', Math.abs(m + 11.2) < 1, m)
const phone = await way('The speaker of a phone'); check('on a phone the bass is not there', (phone.l(90) - phone.l(1000)) - (mono.l(90) - mono.l(1000)) < -35, [phone.l(90), phone.l(1000)])
const car = await way('A car on the highway'); check('in a car there is more bass', (car.l(90) - car.l(1000)) - (at.bass - at.voice) > 1, [car.l(90), car.l(1000)]); check('   and the noise of the road', car.l(140) > as.l(140) + 10 && car.l(140) > -75, [car.l(140), as.l(140)])
const shop = await way('The ceiling of a shop'); check('in a shop it goes on in the room', shop.l(700) > -95 && Math.abs(shop.l(500) - shop.r(500)) < 9, [shop.l(700), shop.l(500), shop.r(500)])
check('the words: the voice in mono', await says(p, 'In mono the voice goes down by 9 dB.'), await panel()); check('   and why', (await panel()).includes('One side is the opposite of the other')); await fits(p, '   in a small phone too')
await press(p, 'Stop', P); await choose('T209 bass jingle').catch((e) => check('another track', false, e.message)); await press(p, 'Listen', P); check('the words: a jingle of bass on a phone', await says(p, 'On a phone almost nothing is left: 100% of this sound is bass.'), await panel()); check('   and it is fine in mono', (await panel()).includes('In mono nothing is lost.'), await panel())
await press(p, 'What is on air now', P); await sleep(0.3); check('the other sound has stopped', !!await button(p, 'Listen', P)); await press(p, 'Listen', P); check('the station is measured too', await until(p, (q) => /Listen for \d seconds more|Measured on/.test(document.querySelector(q).innerText), P), await panel())
// The sound set by ear, above, and this one never play together.
await press(p, 'Listen', 'section[aria-label="Listen"]'); check('the other listener of the page takes its place', await until(p, (q) => [...document.querySelectorAll(`${q} button`)].some((b) => b.innerText.trim() === 'Listen'), P)); await press(p, 'Stop', 'section[aria-label="Listen"]')
const strip = (x) => { const o = JSON.parse(x); return JSON.stringify([o.broadcast, o.name, o.enable_hls]) }; check('nothing changed on air', strip(before) === strip(JSON.stringify(await me.ask('GET', S))))
for (const x of [wide, bass]) await me.ask('DELETE', `${S}/media/${x.id}`)
check('no error in the page', !errors.size, [...errors])
await done(br)
