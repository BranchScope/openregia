// Old recordings in the browser: what is said before beginning, two files together, and a piece that goes in the memory.
import { browser, check, done, sleep, sound, tones } from './lib.mjs'
import { Person, button, errors, fits, press, says, until, words } from './panel.mjs'
const br = await browser(), boss = await Person.enter(br)
for (const s of await boss.ask('GET', '/stations')) if (s.short_name === 'd211') await boss.ask('DELETE', `/stations/${s.id}?confirm=d211`)
const st = await boss.ask('POST', '/stations', { name: 'D211', short_name: 'd211' }); boss.home = '/station/' + st.uuid; const S = '/stations/' + st.uuid
const a = sound('1984 Summer party.wav', 70, '(' + tones([300, 450], -18) + ')*gt(sin(2*PI*0.4*t),0)+0.02*sin(2*PI*50*t)'), b = sound('Lato A.mp3', 30, '(' + tones([500], -18) + ')*gt(sin(2*PI*0.3*t),0)')

const p = await boss.open('tapes'); check('a new page says what it is for', await says(p, 'No old recordings yet'))
const pick = async (...f) => (await p.$('input[type=file]')).uploadFile(...f)
await pick(a, b); check('before beginning: how many, how long, how much room and time', (await says(p, '2 old recordings')) && (await until(p, () => /About 2 min/.test(document.querySelector('dialog[open]')?.innerText) && /needed/.test(document.querySelector('dialog[open]').innerText))), (await words(p, 'dialog[open]'))[0])
await p.evaluate(() => { const c = [...document.querySelectorAll('dialog[open] input[type=checkbox]')].at(-1); if (c?.checked) c.click() })
await press(p, 'Begin', 'dialog[open]'); check('they arrive', await until(p, () => document.querySelectorAll('main li a').length === 2), await words(p, 'main li'))
const end = Date.now() + 90000; while (Date.now() < end && (await boss.ask('GET', S + '/tapes')).waiting) await sleep(1)
check('and wait for somebody to confirm', await until(p, () => (document.querySelector('main').innerText.match(/1 piece to confirm/g) ?? []).length === 2), await words(p, 'main li'))
await p.evaluate(() => [...document.querySelectorAll('main li a')].find((x) => /Summer party/.test(x.innerText)).click()); check('the year comes from the name', (await says(p, '1984')) && (await says(p, 'The name of the file says it.')))
check('the hum is written', await says(p, 'The hum of the mains, at 50 Hz'))
await press(p, 'Look and confirm'); await p.waitForSelector('dialog[open] input'); const names = await p.$$('dialog[open] input'); await names.at(2).click(); await p.keyboard.type('Carla'); await p.keyboard.press('Enter'); await p.type('dialog[open] textarea', 'On the beach.')
await press(p, 'Put it in the memory', 'dialog[open]'); check('confirmed', (await says(p, 'In the memory')) && (await says(p, 'With Carla')), await words(p, 'main li')); check('the keyboard is not lost', await p.evaluate(() => document.activeElement && document.activeElement !== document.body))
await press(p, 'Edit'); await p.waitForSelector('dialog[open] select'); await p.select('dialog[open] select', '08'); await press(p, 'Save', 'dialog[open]'); check('the month too, when somebody knows it', await says(p, 'August 1984'))
await boss.go(p, 'memory'); check('the memory has it', (await says(p, 'Summer party')) && (await says(p, 'On the beach.')) && (await says(p, 'Carla'))); await press(p, 'Recording', 'main'); check('and leads to it', await until(p, () => /\/tapes\/\d+$/.test(location.pathname)))
await p.setViewport({ width: 360, height: 800 }); await fits(p, 'a recording fits on a phone'); await boss.go(p, 'tapes'); await fits(p, 'and the list')
check('no error in the pages', !errors.size, [...errors]); await boss.ask('DELETE', `/stations/${st.id}?confirm=d211`); await done(br)
