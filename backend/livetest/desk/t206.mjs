// The log of the shift in the control panel: turned on from the board, read and completed there and in the Studio. The sheets are imitated: t206.py writes real ones.
import { browser, check, done } from './lib.mjs'
import { Person, errors, press, says, until } from './panel.mjs'
const br = await browser(), me = await Person.enter(br), S = me.S, L = S + '/shift-log', box = 'dialog[open]', text = (p) => p.$eval('main', (e) => e.innerText)
await me.ask('PUT', L, { days: 0 })
const p = await me.open('board'); check('off, it is one sentence and one button', (await says(p, 'The log of the shift')) && !/Older ones|How long they are kept/.test(await text(p)))
await press(p, 'Write a sheet for each show', 'main'); check('turned on, it says when the first one comes', await says(p, 'The first sheet comes at the end')); check('   and keeps them for 30 days', (await me.ask('GET', L)).days === 30)
const at = (m) => new Date(Date.now() - m * 6e4).toISOString(), sent = []
const x = { id: 1, host: 'Ada', show: 'Night Talk', started_at: at(70), ended_at: at(10), played: 2, messages: 5, voices: 2, calls: 1, guests: 2, peak: 34, peak_at: at(30), notes: '', noted_by: '', noted_at: null, mine: true, troubles: [{ kind: 'cut', how: 'silent', at: at(50), end: at(48) }] }
await p.setRequestInterception(true)
p.on('request', (r) => {
  const u = new URL(r.url()).pathname
  if (!/shift-log/.test(u)) return r.continue()
  if (r.method() === 'PUT') { sent.push(JSON.parse(r.postData())); Object.assign(x, sent.at(-1), { noted_by: 'Ada', noted_at: at(0) }) }
  r.respond({ contentType: 'application/json', body: JSON.stringify(/\d$/.test(u) ? { ...x, tracks: [{ at: at(60), title: 'First', artist: 'The Generators' }], marked: [{ id: 1, name: 'Mia', text: 'Hello', length: 0 }], names: ['Leo'] } : { days: 30, last: [x], more: false }) })
})
await me.go(p, 'studio'); check('in the Studio, right after the show', (await says(p, 'Your last show')) && (await says(p, 'it was cut off for 2 min')), await text(p))
await press(p, 'Two lines for who comes next', 'main'); await until(p, () => document.querySelector('dialog[open] textarea')); await p.focus(box + ' textarea'); await p.keyboard.type('The second microphone crackles.'); await press(p, 'Save', box)
check('the two lines are sent, and read', (await says(p, 'The second microphone crackles.')) && sent[0]?.notes === 'The second microphone crackles.', sent)
x.mine = false; await me.go(p, 'studio'); check('who comes next finds it before going on air', (await says(p, 'From who was here before you')) && (await says(p, 'The second microphone crackles.')))
await p.evaluate(() => [...document.querySelectorAll('main summary')].find((e) => /What went on air/.test(e.innerText)).click()); check('with the tracks, the messages that were marked and the guests', (await says(p, 'The Generators – First')) && /Mia/.test(await text(p)) && /Guests: Leo/.test(await text(p)), await text(p))
check('no error in the pages', !errors.size, [...errors]); await me.ask('PUT', L, { days: 0 }); await done(br)
