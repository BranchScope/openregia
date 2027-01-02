// The open archive in the browser: a piece goes from an old tape to the page that everybody opens, without the part left out, and who recognizes their voice is heard.
import { execFileSync } from 'node:child_process'
import { B, browser, check, done, sleep, sound, tones } from './lib.mjs'
import { Person, button, errors, fits, press, says, until, words } from './panel.mjs'
const br = await browser(), boss = await Person.enter(br)
for (const s of await boss.ask('GET', '/stations')) if (s.short_name === 'd212') await boss.ask('DELETE', `/stations/${s.id}?confirm=d212`)
const st = await boss.ask('POST', '/stations', { name: 'D212', short_name: 'd212' }); boss.home = '/station/' + st.uuid; const S = '/stations/' + st.uuid
const a = sound('1988 The first day.wav', 70, '(' + tones([300, 450], -18) + ')*gt(sin(2*PI*0.4*t),0)'), pic = '/tmp/studio.png'; execFileSync('ffmpeg', ['-v', 'error', '-y', '-f', 'lavfi', '-i', 'testsrc=s=640x400:d=0.1', '-frames:v', '1', pic])

let p = await boss.open('tapes'); await says(p, 'No old recordings yet'); await (await p.$('input[type=file]')).uploadFile(a); await says(p, '1 old recording')
await p.evaluate(() => { const c = [...document.querySelectorAll('dialog[open] input[type=checkbox]')].at(-1); if (c?.checked) c.click() }); await press(p, 'Begin', 'dialog[open]')
let t; for (const end = Date.now() + 90000; Date.now() < end && t?.state !== 'ready'; await sleep(0.5)) t = (await boss.ask('GET', S + '/tapes')).rows?.[0]
const q = (await boss.ask('GET', `${S}/tapes/${t.id}`)).pieces[0]; await boss.ask('PUT', `${S}/tape-pieces/${q.id}`, { title: 'The first day', day: '1988', story: 'We were four.', start: q.start, until: q.until, confirmed: true, people: [{ id: 0, name: 'Carla' }] })
await boss.go(p, `tapes/${t.id}`); await says(p, 'In the memory'); await press(p, 'Put it in the open archive'); check('from the tape to the archive', (await until(p, () => /\/archive\/\d+$/.test(location.pathname))) && (await says(p, 'What everybody reads')))
check('its name is proposed, not written', (await says(p, 'The memory of the station says there was also')) && !(await p.evaluate(() => document.querySelector('[aria-label="Remove Carla"]')))); await press(p, 'Carla')
check('and is added with a press', await until(p, () => !!document.querySelector('[aria-label="Remove Carla"]')))
await press(p, 'Leave out another part'); await p.waitForSelector('dialog[open] input'); const [from, to] = await p.$$('dialog[open] input'); for (const [e, v] of [[from, '0:10'], [to, '0:25']]) { await e.click({ count: 3 }); await p.keyboard.type(v) }
await press(p, 'Leave it out', 'dialog[open]'); check('a part is left out by hand', (await says(p, '0:10 – 0:25')) && (await says(p, 'left out by you')))
await (await p.$('input[type=file][accept="image/*"]')).uploadFile(pic); await p.waitForSelector('main li img'); const caption = await p.evaluateHandle(() => [...document.querySelectorAll('label')].find((x) => /What picture 1 shows/.test(x.innerText)).control); await caption.asElement().type('The studio')
await press(p, 'Show it to everybody'); check('the sound is made', await until(p, () => document.body.innerText.includes('It is in the archive.')), (await words(p, 'main [role=status]'))[0]); check('the keyboard is not lost', await p.evaluate(() => document.activeElement && document.activeElement !== document.body))
await p.setViewport({ width: 360, height: 800 }); await fits(p, 'a piece fits on a phone'); await p.setViewport({ width: 1280, height: 900 })

const other = await br.createBrowserContext(), v = await other.newPage(); await v.emulateMediaFeatures([{ name: 'prefers-reduced-motion', value: 'reduce' }]); v.on('pageerror', (e) => errors.set(e.message, v.url())); await v.setViewport({ width: 390, height: 800 })
await v.evaluateOnNewDocument(() => localStorage.setItem('locale', 'en')); await v.goto(B + '/d212/archive'); check('closed until the station opens it', (await v.waitForSelector('h1')) && !(await v.evaluate(() => /first day/i.test(document.body.innerText))))
await boss.go(p, 'archive'); await says(p, 'The first day'); await p.evaluate(() => document.querySelector('main [role=switch]').click()); check('open', await says(p, '/d212/archive'), await words(p, 'main'))
await v.goto(B + '/d212/archive'); check('everybody finds the year and the piece', (await says(v, '1988')) && (await says(v, 'The first day')) && (await says(v, 'With Carla')), await words(v, 'main')); await fits(v, 'the page fits on a phone')
await v.type('input[type=search]', 'carla'); check('the search finds a name', await says(v, 'Found in 1 place'), await words(v, '[role=status]')); await press(v, 'The first day', 'main h3')
check('the piece tells its story, and why something is missing', (await says(v, 'We were four.')) && (await says(v, 'The studio')) && (await says(v, 'Left out of this piece')), await words(v, 'main p'))
await press(v, 'Listen', 'header'); check('and it plays', await until(v, () => [...document.querySelectorAll('button')].some((x) => /^Pause/.test(x.getAttribute('aria-label') || x.innerText.trim()))), await words(v, 'button'))
await v.evaluate(() => (document.querySelector('details').open = true)); await v.type('main textarea', 'That is me.'); await press(v, 'Send', 'main form'); check('who recognizes their voice writes', await says(v, 'The station has your message'))
await boss.go(p, 'archive'); check('the station reads it', (await says(p, '1 person wants to be taken out')) && (await says(p, 'That is me.'))); await press(p, 'Take it out of the archive'); check('and takes it away', await says(p, '1 request already answered'))
await v.reload(); check('at once', await until(v, () => document.querySelector('h1') && !document.body.innerText.includes('We were four.')), await words(v, 'h1'))
check('no error in the pages', !errors.size, [...errors]); await boss.ask('DELETE', `/stations/${st.id}?confirm=d212`); await done(br)
