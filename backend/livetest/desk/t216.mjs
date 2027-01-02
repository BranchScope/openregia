// The page of the cues, on the phone of somebody who is not the one on air for the server: they read the cues, there are no buttons that
// do nothing, and one line says who can answer and how to come in as them. Here it is the host themselves, with the name of a DJ.
import { B, browser, check, done, page, sleep, sound, tones } from './lib.mjs'
import { Person, colleague, press, says, until } from './panel.mjs'
const br = await browser(sound('mic.wav', 20, tones([440]))), other = await browser(sound('mic2.wav', 20, tones([700])))
const boss = await Person.enter(br), { S } = boss
for (const x of await boss.ask('GET', S + '/streamers')) if (x.username === 't216') await boss.ask('DELETE', `${S}/streamers/${x.id}`)
const dj = await boss.ask('POST', S + '/streamers', { username: 't216', display_name: 'Dj Dan', password: 'sample-t216', is_active: true })
const dan = await colleague(other, boss, 'Dan', ['view', 'studio'])
const open = async (who, b, path) => { const p = await page(b), [name, value] = who.cookie.split(/=(.*)/); await p.setCookie({ name, value, url: B }); await p.goto(B + who.home + '/' + path); return p }
/** Presses a button as soon as the page has it. */
const push = async (p, name) => { await until(p, (n) => [...document.querySelectorAll('button')].some((b) => b.innerText.trim() === n), name); await press(p, name) }
const buttons = (p) => p.evaluate(() => [...document.querySelectorAll('button')].map((b) => b.innerText.trim()))

const desk = await open(dan, other, 'studio'); await push(desk, 'Go live'); check('Dan is on air from the Studio', await until(desk, () => document.body.innerText.includes('End the show')))
const room = await open(boss, br, 'direct'); await push(room, 'Put the headset on')
const far = await br.createBrowserContext(), c = await page(far); await c.goto(`${B}/demo/cues`); await c.waitForSelector('input[autocomplete=username]')
await c.type('input[autocomplete=username]', 't216'); await c.type('input[type=password]', 'sample-t216'); await press(c, 'Show the cues'); await says(c, 'is directing')
await push(room, 'Wrap up'); check('the phone shows the cue', await says(c, 'Wrap up')); await sleep(0.5)
check('   it says who can answer, and how', await says(c, 'Only Dan, who is on air from the Studio, can answer.'), await c.evaluate(() => document.body.innerText)); let l = await buttons(c)
check('   without buttons that do nothing', !l.some((x) => /Got it|In a moment|Call the control room/.test(x)) && l.includes('Leave'), l)
check('   the desk has them', (await buttons(desk)).includes('Got it'))

const [name, value] = dan.cookie.split(/=(.*)/); await c.setCookie({ name, value, url: B }); await press(c, 'Leave'); await c.waitForSelector('input[autocomplete=username]'); await press(c, 'Show the cues')
check('signed in, and without the name of the DJ, it is them', await says(c, 'Got it')); l = await buttons(c); check('   they can call too', l.includes('Call the control room'), l); await press(c, 'Got it')
check('   and the answer arrives', await until(c, () => !document.body.innerText.includes('Got it')) && (await until(desk, () => ![...document.querySelectorAll('button')].some((b) => b.innerText.trim() === 'Got it'))))
await press(desk, 'End the show'); await boss.ask('DELETE', `${S}/streamers/${dj.id}`); await dan.leave?.(); await other.close(); await done(br)
