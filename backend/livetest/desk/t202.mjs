// The audience in the room, as people use it: the screen of the venue, a phone that comes in with its code, and the desk.
import { B, browser, check, done, sleep } from './lib.mjs'
import { Person, press, says } from './panel.mjs'
const one = await browser(), boss = await Person.enter(one), V = boss.S + '/venue'
if ((await boss.ask('GET', V)).now) await boss.ask('POST', V + '/close')
const open = async (w, h, phone) => { const p = await (await one.createBrowserContext()).newPage(); p.bad = []; p.on('pageerror', (e) => p.bad.push(e.message)); await p.setViewport({ width: w, height: h, isMobile: !!phone, hasTouch: !!phone }); return p }
const signed = async (w, h) => { const p = await open(w, h), [name, value] = boss.cookie.split(/=(.*)/); await p.setCookie({ name, value, url: B }); return p }
const text = (p) => p.evaluate(() => document.body.innerText), level = (p) => p.evaluate(() => +document.querySelector('[role=meter]').getAttribute('aria-valuenow'))
const wait = async (f, s = 12) => { for (const end = Date.now() + s * 1000; Date.now() < end; await sleep(0.1)) if (await f()) return true; return false }
const fits = (p) => p.evaluate(() => document.documentElement.scrollWidth <= innerWidth)

const desk = await signed(1300, 1000); await desk.goto(B + boss.home + '/venue'); check('the page says what it is for', await says(desk, 'No evening is going on')); await press(desk, 'Begin the evening'); check('the evening begins', await says(desk, '0 phones in the room'))
const link = await desk.evaluate(() => [...document.querySelectorAll('a')].find((a) => /\/screen#/.test(a.href)).href)
const wall = await open(1920, 1080); await wall.goto(link); check('the screen opens without signing in', await says(wall, 'Take part from your phone'))
const code = async () => (await text(wall)).match(/\b[2-9CFGHJKMPQRVWX]{6}\b/)?.[0]; const first = await code(); check('   with the code', !!first, await text(wall)); check('   all in one screen', await wall.evaluate(() => document.documentElement.scrollHeight <= innerHeight))
check('a screen without its key shows nothing', await (async () => { const p = await open(800, 600); await p.goto(link.split('#')[0]); const ok = await says(p, 'This screen is not open'); await p.close(); return ok })())

const phone = await open(375, 740, true); await phone.goto(`${B}/demo/here#222222`); check('an old code is refused, and says why', await says(phone, 'This code is not the one on the screen now')); check('   the address does not keep it', !(await phone.evaluate(() => location.hash)))
await phone.type('input', (await code()).toLowerCase()); await press(phone, 'Come in'); check('with the one on the screen they are in', await says(phone, 'You are in')); check('   and the screen counts them', await says(wall, '1 phone in the room')); check('   it fits on a phone', await fits(phone))
const scan = await open(390, 800, true); await scan.goto(`${B}/demo/here#${await code()}`); check('from the QR code there is nothing to write', await says(scan, 'You are in') && (await says(wall, '2 phones in the room')))
await phone.reload(); check('who reloads is still in, and counts once', await says(phone, 'You are in') && (await says(wall, '2 phones in the room')))

await press(desk, 'Ask the room'); await sleep(0.3); await desk.keyboard.type('Another song?'); const fields = await desk.$$('dialog[open] fieldset input'); await fields[0].type('Yes please'); await fields[1].type('Home now'); await press(desk, 'Put it on the screen')
check('the question is on the phone and on the wall', await says(phone, 'Another song?') && (await says(wall, 'Home now'))); await press(phone, 'Yes please'); await press(scan, 'Home now'); check('the bars move', await wait(async () => (await text(wall)).match(/50% \(1\)/g)?.length === 2)); await press(scan, 'Yes please'); check('   and follow who changes their mind', await says(wall, '100% (2)') && (await says(desk, '100% (2)')))
await press(phone, 'Clap!'); check('applause on the wall and on the desk', await says(wall, '1 person is clapping') && (await wait(async () => (await level(desk)) === 25, 2)), await level(desk)); await press(scan, 'Clap!'); await press(phone, 'Clap!'); check('   it grows with how many clap', await wait(async () => (await level(wall)) === 50, 5), await level(wall)); check('   then it goes down', await says(wall, 'Nobody is clapping'))
await phone.type('textarea', 'Greetings from table five'); await phone.type('input[autocomplete=given-name]', 'Ann'); await press(phone, 'Send'); check('a message waits', await says(phone, 'It goes on the screen if the station says yes') && (await says(desk, 'Greetings from table five'))); await sleep(1); check('   and is not on the wall', !(await text(wall)).includes('table five'))

const studio = await signed(1500, 1000); await studio.goto(B + boss.home + '/studio'); check('it is beside the mixer too', await says(studio, 'Greetings from table five')); await press(studio, 'On the screen'); check('with a yes it is on the wall', await says(wall, 'Greetings from table five') && (await says(wall, 'Ann')))
await press(desk, 'Close the vote'); check('the vote closes', await says(phone, 'The vote is closed')); check('the code changes', await wait(async () => { const c = await code(); return c && c !== first }, 35), first)
await press(desk, 'End the evening'); await sleep(0.3); await desk.evaluate(() => [...document.querySelectorAll('dialog[open] button')].find((b) => b.innerText.trim() === 'End the evening').click())
check('everybody is thanked', await says(phone, 'The evening is over') && (await says(wall, 'The evening is over'))); check('the totals stay', await says(desk, 'Past evenings')); await studio.reload(); await says(studio, 'Go live'); check('the Studio is as before', !(await studio.evaluate(() => [...document.querySelectorAll('h2')].some((h) => h.innerText === 'Audience in the room'))))
check('no error in any page', ![desk, wall, phone, scan, studio].some((p) => p.bad.length), [desk, wall, phone, scan, studio].flatMap((p) => p.bad)); for (const n of (await boss.ask('GET', V)).nights) await boss.ask('DELETE', `${V}/nights/${n.id}`); await done(one)
