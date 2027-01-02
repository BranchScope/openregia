// The tablet of a shop in a real browser: it plays by itself, lowers the radio at the right moment, comes back after the line was lost, and is told apart when it wants a touch.
import { B, browser, check, done, level, page, sleep, sound, tones } from './lib.mjs'
import { Person, errors, fits, press, says, upload, until } from './panel.mjs'
const br = await browser(), me = await Person.enter(br), { S } = me, was = await me.ask('GET', S)
for (const k of ['shop-announcements', 'shops']) for (const x of await me.ask('GET', `${S}/${k}`)) await me.ask('DELETE', `${S}/${k}/${x.id}`)
await me.ask('PUT', S, { timezone: 'Etc/UTC' })
const up = await upload(me, sound('shop.wav', 4, tones([1733], -12)), 'shop-207.wav')

console.log('== the page of the station')
let p = await me.open('places', { width: 390, height: 800 })
check('with no places it says what to do', await says(p, 'No places yet')); await fits(p, '   on a small phone')
await press(p, 'New place'); await p.waitForSelector('dialog[open] input[name], dialog[open] input'); await p.type('dialog[open] input', 'Coffee bar'); await press(p, 'Add hours', 'dialog[open]'); await sleep(0.3)
await p.$$eval('dialog[open] input[type=time]', (l) => { for (const [i, v] of [[0, '00:00'], [1, '00:00']]) { Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(l[i], v); l[i].dispatchEvent(new Event('input', { bubbles: true })) } })
await fits(p, '   its form too'); await press(p, 'Add the place', 'dialog[open]')
check('its link is there at once', await says(p, 'The link of Coffee bar')); await fits(p, '   in a narrow window')
const place = (await me.ask('GET', S + '/shops'))[0]; check('   from midnight to midnight is all day', place.now.open, place)
await p.keyboard.press('Escape'); await sleep(0.4); await press(p, 'New announcement'); await p.waitForSelector('dialog[open] textarea'); await p.type('dialog[open] input', 'Offer'); await press(p, 'A recording', 'dialog[open]'); await sleep(0.3); await fits(p, 'the form of an announcement fits')
await press(p, 'Every so many minutes', 'dialog[open]'); await sleep(0.3); await fits(p, '   with the minutes too'); await p.keyboard.press('Escape'); await p.close()

console.log('== the tablet')
const own = await br.createBrowserContext(); p = await page(own); await p.setViewport({ width: 1024, height: 768 }); p.on('pageerror', (e) => errors.set(e.message, 'tablet'))
// What the radio plays is an element of the page: heard from its own sound.
await p.evaluateOnNewDocument(() => { window.radios = []; const A = window.Audio; window.Audio = function (...a) { const x = new A(...a); radios.push(x); return x }; window.Audio.prototype = A.prototype; window.volumes = []; setInterval(() => { const x = radios.find((r) => !r.paused && !r.ended && r.currentTime > 0); window.volumes.push([Date.now(), x ? x.volume : -1]) }, 50) })
await p.goto(B + '/demo/place/' + place.link.split('/').pop()); check('it starts by itself', await says(p, 'It is playing')); check('   and says so to the station', (await me.ask('GET', S + '/shops'))[0].now.state === 'on')
const big = await p.evaluate(() => [...document.querySelectorAll('button')].map((b) => Math.round(Math.min(b.getBoundingClientRect().width, b.getBoundingClientRect().height)))); check('the buttons are large', Math.max(...big) >= 128 && Math.min(...big) >= 44, big)
check('the screen stays on', await p.evaluate(() => 'wakeLock' in navigator)); for (const [w, h] of [[360, 640], [800, 480], [1280, 800]]) { await p.setViewport({ width: w, height: h }); await sleep(0.2); await fits(p, `   it fits in ${w}×${h}`) } await p.setViewport({ width: 1024, height: 768 })
// Said in the next minute: the clock of the test is the one of the server.
const at = new Date(Math.ceil((Date.now() + 12000) / 60000) * 60000)
await me.ask('POST', S + '/shop-announcements', { name: 'Offer', what: 'track', media_id: up.id, at: [at.getUTCHours() * 100 + at.getUTCMinutes()] })
await p.reload(); check('it starts again after a reload', await says(p, 'It is playing')); check('the next one is on the page', await says(p, 'Offer'))
const wait = (at - Date.now()) / 1000; console.log(`   the announcement is in ${Math.round(wait)} s`); await sleep(Math.max(0, wait - 3))
// Loud enough to be the announcement: looked at every 20 ms on the output of the page.
const log = await p.evaluate(async (until) => { const out = [], m = window.ears?.[0]; const x = m && new Float32Array(2048); while (Date.now() < until) { if (m) { m.getFloatTimeDomainData(new Float32Array(m.fftSize)); const y = new Float32Array(m.fftSize); m.getFloatTimeDomainData(y); let s = 0; for (const v of y.subarray(-882)) s += v * v; out.push([Date.now(), Math.sqrt(s / 882)]) } await new Promise((ok) => setTimeout(ok, 20)) } return { out, ok: !!x } }, at.getTime() + 8000)
const first = log.out.find(([, v]) => v > 0.05)?.[0], last = log.out.findLast(([, v]) => v > 0.05)?.[0]
check('it is said exactly at its time', first && Math.abs(first - at) < 250, { late: first - at, heard: log.ok }); check('   to the end', last - first > 3700 && last - first < 4400, last - first)
const v = await p.evaluate(() => window.volumes), in_ = (a, b) => v.filter(([t]) => t > at.getTime() + a && t < at.getTime() + b).map((x) => x[1])
check('the radio goes down under it', Math.max(...in_(300, 3500)) <= 0.13 && Math.min(...in_(300, 3500)) >= 0, in_(300, 3500).slice(0, 10)); check('   and comes back', Math.min(...in_(6500, 8000)) > 0.8, in_(6500, 8000).slice(-5)); check('it never stopped', !in_(-2500, 8000).includes(-1))
await until(p, () => true); await sleep(1); let t = 0; while (t++ < 25 && !(await me.ask('GET', S + '/shops'))[0].now.said) await sleep(1); check('the station sees that it was said', (await me.ask('GET', S + '/shops'))[0].now.said?.at, (await me.ask('GET', S + '/shops'))[0].now)

console.log('== the line is lost')
const net = await p.createCDPSession(); await net.send('Network.enable'); await net.send('Network.emulateNetworkConditions', { offline: true, latency: 0, downloadThroughput: -1, uploadThroughput: -1 })
await p.evaluate(() => { for (const r of radios) if (!r.paused) { r.src = r.src.replace(/\?.*/, '?lost'); r.load() } }); check('it says so', await says(p, 'No connection'), await p.evaluate(() => document.body.innerText)); await sleep(3)
await net.send('Network.emulateNetworkConditions', { offline: false, latency: 0, downloadThroughput: -1, uploadThroughput: -1 }); const back = Date.now(); check('it plays again by itself', await p.waitForFunction(() => document.body.innerText.includes('It is playing'), { timeout: 45000 }).then(() => true, () => false)); console.log(`   after ${Math.round((Date.now() - back) / 1000)} s`)
await p.click('button[aria-label="Stop the radio"]'); check('somebody stops it', await says(p, 'Stopped. Press the button')); await sleep(1); check('   and the station knows', (await me.ask('GET', S + '/shops'))[0].now.state === 'hand'); await p.click('button[aria-label="Start the radio"]'); check('   and starts it', await says(p, 'It is playing'))
const h = new Date(Date.now() + 2 * 3600e3).getUTCHours() * 100; await me.ask('PUT', `${S}/shops/${place.id}`, { hours: [{ days: [], from: h, to: (h + 100) % 2400 }] }); await p.reload(); check('closed, it is black and silent', (await says(p, 'Closed. It starts again by itself')) && (await p.evaluate(() => getComputedStyle(document.querySelector('main')).backgroundColor === 'rgb(0, 0, 0)' && !radios.some((r) => !r.paused)))); await me.ask('PUT', `${S}/shops/${place.id}`, { hours: [] }); await own.close()

console.log('== a browser that wants a touch')
const strict = await br.createBrowserContext(); p = await strict.newPage(); await p.setViewport({ width: 800, height: 600 }) // without a screen Chromium never asks: here the page refuses, as the others do
await p.evaluateOnNewDocument(() => { let touched = false; addEventListener('pointerup', () => (touched = true), true); const play = HTMLMediaElement.prototype.play; HTMLMediaElement.prototype.play = function () { return touched ? play.call(this) : Promise.reject(new DOMException('no touch yet', 'NotAllowedError')) } }); await p.goto(B + '/demo/place/' + place.link.split('/').pop())
check('it asks for it', await says(p, 'Touch the screen to start')); await sleep(1); check('   the station knows', (await me.ask('GET', S + '/shops'))[0].now.state === 'touch', (await me.ask('GET', S + '/shops'))[0].now); await p.touchscreen.tap(30, 500); check('anywhere will do', await says(p, 'It is playing')); await sleep(2); check('   and it goes on', await says(p, 'It is playing')); await strict.close()

for (const k of ['shop-announcements', 'shops']) for (const x of await me.ask('GET', `${S}/${k}`)) await me.ask('DELETE', `${S}/${k}/${x.id}`)
await me.ask('DELETE', `${S}/media/${up.id}`); await me.ask('PUT', S, { timezone: was.timezone }); check('no error in the pages', !errors.size, [...errors]); await done(br)
