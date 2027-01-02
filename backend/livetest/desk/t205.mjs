// The seasons of a show in the control panel: a break in two presses, what it says everywhere, and the number of a season.
import { browser, check, done } from './lib.mjs'
import { Person, errors, fits, press, says, until } from './panel.mjs'
const br = await browser(), me = await Person.enter(br), S = me.S
for (const [k, n] of [['shows', 'T205 desk'], ['playlists', 'T205 desk']]) for (const x of await me.ask('GET', `${S}/${k}`)) if (x.name === n) await me.ask('DELETE', `${S}/${k}/${x.id}`)
const pl = await me.ask('POST', S + '/playlists', { name: 'T205 desk', schedule: [{ start_time: 900, end_time: 1100, days: [] }] })
const sh = await me.ask('POST', S + '/shows', { name: 'T205 desk', playlists: [pl.id] })
const p = await me.open('shows'), box = 'dialog[open]'
await says(p, 'T205 desk'); await press(p, 'Actions for T205 desk'); await press(p, 'Edit'); await until(p, () => document.querySelector('dialog[open] form'))
const fold = () => p.evaluate(() => [...document.querySelectorAll('dialog[open] details')].find((x) => x.dataset.title === 'Seasons and breaks'))
check('off, and folded', await p.evaluate(() => { const d = [...document.querySelectorAll('dialog[open] details')].find((x) => x.dataset.title === 'Seasons and breaks'); const was = d && !d.open && /Off/.test(d.innerText); d.open = true; return was }))
await press(p, 'Take a break', box); check('two seasons, with the cursor on the last day', await until(p, () => document.querySelectorAll('dialog[open] fieldset input[type=date]').length === 4 && document.activeElement.name === 'to'))
check('and what plays meanwhile can be chosen', await p.evaluate(() => [...document.querySelectorAll('dialog[open] label, dialog[open] span')].some((x) => x.textContent === 'During the break')))
await p.setViewport({ width: 390, height: 800 }); await fits(p, 'it fits on a phone'); await p.setViewport({ width: 1280, height: 900 })
await p.evaluate(() => { for (const [name, ago] of [['from', 30], ['to', 1]]) { const d = new Date(), e = document.querySelector(`dialog[open] fieldset [name=${name}]`); d.setDate(d.getDate() - ago); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(e, d.toLocaleDateString('sv')); e.dispatchEvent(new Event('input', { bubbles: true })) } })
check('the title says where the show is', await until(p, () => /it starts again/.test(document.querySelector('dialog[open] details[open] summary')?.innerText ?? '')))
await press(p, 'Save', box); check('the list of the shows says it', await until(p, () => /On a break: it starts again/.test(document.querySelector('main').innerText)), await p.$eval('main', (e) => e.innerText.slice(0, 300)))
await me.go(p, 'schedule'); check('and so does the schedule', await until(p, () => [...document.querySelectorAll('main button')].some((x) => /T205 desk \(starts again/.test(x.innerText))))
const u = await br.newPage(); await u.goto(`${new URL(p.url()).origin}/demo/show/${sh.id}`); check('and the page of the show, for everybody', await until(u, () => /(it starts again|ricomincia)/i.test(document.body.innerText)), await u.evaluate(() => document.body.innerText.slice(0, 200)))
await me.go(p, 'shows'); await press(p, 'Actions for T205 desk'); await press(p, 'Edit'); await until(p, () => document.querySelectorAll('dialog[open] fieldset input[type=date]').length === 4)
await press(p, 'Remove season 2', box); check('the focus stays there when a season goes', await until(p, () => document.activeElement?.innerText === 'Take a break'), await p.evaluate(() => document.activeElement?.outerHTML.slice(0, 100)))
await press(p, 'Remove season 1', box); await press(p, 'Save', box); check('without seasons it is as before', await until(p, () => /Next: |No times/.test(document.querySelector('main').innerText) && !/On a break/.test(document.querySelector('main').innerText)))
await me.ask('DELETE', `${S}/shows/${sh.id}`); await me.ask('DELETE', `${S}/playlists/${pl.id}`); check('no error in the pages', !errors.size, [...errors]); await done(br)
