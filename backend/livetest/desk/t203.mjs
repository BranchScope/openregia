// A week in ten minutes in the control panel: the questions, the hours painted with the mouse and with the keyboard, a try, and on air. The music is that of the trial station.
import { browser, check, done } from './lib.mjs'
import { Person, errors, fits, press, says, until } from './panel.mjs'
const br = await browser(), me = await Person.enter(br), S = me.S, text = (p) => p.$eval('main', (e) => e.innerText), box = 'dialog[open]'
const before = (await me.ask('GET', S + '/playlists')).map((x) => [x.id, x.is_enabled])
const p = await me.open('schedule/week'); await p.evaluate(() => localStorage.clear()); await me.go(p, 'schedule/week')
check('it says what music there is, and asks', (await says(p, 'What kind of station is it?')) && /\d+ tracks?, [\d.,]+ hours?/.test(await text(p)), (await text(p)).slice(0, 300)); check('nothing else until somebody answers', !/Put it on air/.test((await text(p)).replace(/only then put it on air/, '')))
await p.evaluate(() => [...document.querySelectorAll('main label')].find((x) => /^The songs of the past/.test(x.innerText)).click()); await p.evaluate(() => [...document.querySelectorAll('main label')].find((x) => /^Good company/.test(x.innerText)).click())
// A draft with three lists, whatever the music of the station is: what the server prepares is in t203.py.
const base = { enabled: true, any: false, rules: [{ field: 'minutes', op: 'at_least', value: '0.5' }], limit: 0, sort: 'newest' }, seen = []
const week = { lists: [{ name: 'All the music', color: '#8a8a84', role: 'base', smart: base, every: 0, tracks: 7, hours: 0.5 }, { name: 'Morning', color: '#c9a227', role: 'part', smart: base, every: 0, tracks: 7, hours: 0.5 }, { name: 'Night', color: '#4b5b8c', role: 'part', smart: base, every: 0, tracks: 7, hours: 0.5 }], hours: Array.from({ length: 168 }, (_, n) => (n % 24 < 6 ? 2 : n % 24 < 10 ? 1 : 0)), clocks: null, energy: null, rotation: '', settled: false, turns: null, keep: null, notes: ['You have 0.5 hours of music.'] }
await p.setRequestInterception(true)
p.on('request', (r) => {
  if (r.url().endsWith('/week/air') || r.url().endsWith('/week/rehearsal')) seen.push(JSON.parse(r.postData()))
  r.url().endsWith('/week/plan') ? r.respond({ contentType: 'application/json', body: JSON.stringify(week) }) : r.continue()
})
await press(p, 'Prepare the week', 'main'); check('the week is there, with an honest word', (await says(p, 'Your week')) && (await says(p, 'You have 0.5 hours of music.')))
const cell = (n) => p.$eval(`[data-hour="${n}"]`, (e) => e.getAttribute('aria-label')), pick = (name) => p.evaluate((x) => [...document.querySelectorAll('main label')].find((e) => e.innerText.trim() === x && e.querySelector('[name=brush]')).click(), name)
check('each hour says its day and its music', /^Monday .*, Morning$/.test(await cell(8)), await cell(8))
await pick('Night'); await p.$eval('[data-hour="36"]', (e) => e.scrollIntoView({ block: 'center' })); const at = async (n) => { const b = await (await p.$(`[data-hour="${n}"]`)).boundingBox(); return [b.x + b.width / 2, b.y + b.height / 2] }
await p.mouse.move(...(await at(36))); await p.mouse.down(); await p.mouse.move(...(await at(38)), { steps: 8 }); await p.mouse.up(); await p.mouse.move(...(await at(41)))
check('dragging paints the hours it crosses, and stops with the finger', (await Promise.all([36, 37, 38].map(cell))).every((x) => /Night$/.test(x)) && /All the music$/.test(await cell(39)), await cell(39))
await p.focus('[data-hour="38"]'); await p.keyboard.press('ArrowDown'); await p.keyboard.press('Space'); await p.keyboard.down('Shift'); await p.keyboard.press('ArrowRight'); await p.keyboard.up('Shift')
check('so do the keys', /Night$/.test(await cell(62)) && /Night$/.test(await cell(63)) && (await p.evaluate(() => document.activeElement.dataset.hour)) === '63', [await cell(62), await cell(63)])
await p.setViewport({ width: 390, height: 800 }); await fits(p, 'it fits on a phone'); await p.setViewport({ width: 1280, height: 900 })
await me.go(p, 'schedule/week'); check('leaving the page loses nothing', (await says(p, 'Your week')) && /Night$/.test(await cell(63)))
await press(p, 'See three hours', 'main'); check('a try, track by track, of what was painted', (await until(p, () => /It is an example|What to look at/i.test(document.querySelector('main').innerText))) && seen[0].week.hours[63] === 2, (await text(p)).slice(-400))
await press(p, 'Put it on air', 'main'); await until(p, () => document.querySelector('dialog[open]')); check('it says what goes off before doing it', /switched off, not deleted/.test(await p.$eval(box, (e) => e.innerText)), await p.$eval(box, (e) => e.innerText)); await press(p, 'Put it on air', box)
check('on air', await until(p, () => /From here on each thing has its page/.test(document.querySelector('main').innerText), 20000), (await text(p)).slice(0, 400)); const now = await me.ask('GET', S + '/playlists'), mine = now.filter((x) => !before.some(([id]) => id === x.id)); check('the three playlists play', mine.length === 3 && mine.every((x) => x.is_enabled), mine.map((x) => x.name))
await p.evaluate(() => [...document.querySelectorAll('button')].find((x) => x.innerText.trim() === 'Undo').click()); const same = async () => { for (let i = 0; i < 40; i++) { const l = (await me.ask('GET', S + '/playlists')).map((x) => [x.id, x.is_enabled]); if (JSON.stringify(l) === JSON.stringify(before)) return true; await new Promise((r) => setTimeout(r, 250)) } }
check('the button of the message takes it all back', await same()); check('no error in the pages', !errors.size, [...errors]); await done(br)
