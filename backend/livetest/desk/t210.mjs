// The page that says how the station is doing, in a real browser: opened from the panel, what the station writes reaches people, and it says so when it cannot ask any more.
import { B, browser, check, done, sleep } from './lib.mjs'
import { Person, errors, fits, press, says, until } from './panel.mjs'
const br = await browser(), me = await Person.enter(br), { S } = me
await me.ask('PUT', S + '/status-page', { on: false, line: '', hide: [] }); for (const w of await me.ask('GET', S + '/planned-works')) await me.ask('DELETE', `${S}/planned-works/${w.id}`)
await me.ask('POST', S + '/start')
const out = await br.createBrowserContext(), v = await out.newPage(); await v.setViewport({ width: 390, height: 800 }); v.on('pageerror', (e) => errors.set(e.message, v.url()))
const at = '/demo/status'
await v.goto(B + at); check('closed, it says so', await says(v, 'This page is not open'))
const p = await me.open('status-page', { width: 390, height: 900 }); check('the page is in the menu of the station', await p.evaluate(() => [...document.querySelectorAll('nav a')].some((a) => a.textContent.includes('Status page'))))
const flip = (name) => p.evaluate((n) => [...document.querySelectorAll('label')].find((l) => l.innerText.trim().startsWith(n)).click(), name)
await flip('The page is open to everybody'); check('it is opened', await says(p, 'Everything works')); check('   with its address', await p.evaluate(() => document.body.innerText.includes('/demo/status'))); await fits(p, '   in a small phone')
await p.type('textarea', 'We are changing a cable.'); await press(p, 'Save'); await until(p, () => [...document.querySelectorAll('button')].some((b) => b.innerText.trim() === 'Take it away'))
await press(p, 'Plan a maintenance'); await p.waitForSelector('dialog[open] textarea'); const [a, b] = await p.$$eval('dialog[open] input[type=datetime-local]', (l) => l.map((x) => x.value)); check('a maintenance begins tomorrow and lasts an hour', (Date.parse(b) - Date.parse(a)) / 3.6e6 === 1, [a, b])
await p.type('dialog[open] textarea', 'A new antenna'); await press(p, 'Save', 'dialog[open]'); check('it is in the list', await says(p, 'A new antenna')); await fits(p, '   in a small phone too')
await v.reload(); check('people read that everything works', await says(v, 'Everything works')); const text = await v.evaluate(() => document.body.innerText); check('   the line of the station', text.includes('We are changing a cable.')); check('   what is planned, and what may stop', text.includes('A new antenna') && text.includes('What may stop: on air, the page'), text.slice(0, 900)); check('   and what the page cannot do', text.includes('if the whole server is off, this page is off too'))
check('ninety bars for each thing', await v.evaluate(() => [...document.querySelectorAll('svg[role=img]')].every((s) => s.querySelectorAll('rect').length === 90) && document.querySelectorAll('svg[role=img]').length >= 2)); await fits(v, 'it fits in a small phone'); await v.setViewport({ width: 1280, height: 900 }); await fits(v, '   and in a large one')
check('the browser knows its feed', await v.evaluate(() => !!document.querySelector('link[type="application/atom+xml"]')))
await v.evaluate(() => { const f = window.fetch; window.fetch = (u, o) => (String(u.url ?? u).includes('/status') ? Promise.reject(new TypeError('no')) : f(u, o)) }); check('when it cannot ask any more, it says from when it is', await v.waitForFunction(() => document.body.innerText.includes('This page does not answer now'), { timeout: 25000 }).then(() => true, () => false)); check('   and what it knew stays', await v.evaluate(() => document.body.innerText.includes('We are changing a cable.')))
await v.goto(B + '/demo'); const link = await until(v, () => [...document.querySelectorAll('footer a')].some((x) => x.textContent === 'Does everything work?')); check('the page of the station leads there', link)
await press(p, 'Take it away'); await flip('The page is open to everybody'); check('closed again', await until(p, () => !document.body.innerText.includes('What stopped'))); await v.goto(B + at); check('   for everybody', await says(v, 'This page is not open'))
for (const w of await me.ask('GET', S + '/planned-works')) await me.ask('DELETE', `${S}/planned-works/${w.id}`)
await sleep(0.2); check('no error in the page', !errors.size, [...errors])
await done(br)
