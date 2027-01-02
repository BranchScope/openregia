// Plan B in the control panel: chosen in a minute, a show that does otherwise, and the notice while it is on air.
import { browser, check, done } from './lib.mjs'
import { Person, errors, fits, press, says, until } from './panel.mjs'
const br = await browser(), me = await Person.enter(br), S = me.S, box = 'dialog[open]'
const clean = async () => { await me.ask('PUT', S + '/plan-b', { show: 0, plan: null }); for (const [k, n] of [['shows', 'name'], ['playlists', 'name'], ['streamers', 'username']]) for (const x of await me.ask('GET', `${S}/${k}`)) if (/^t204/i.test(x[n])) await me.ask('DELETE', `${S}/${k}/${x.id}`) }
await clean()
const pl = await me.ask('POST', S + '/playlists', { name: 'T204 desk', is_enabled: false }), songs = (await me.ask('GET', S + '/media?flat=1&limit=3')).files.map((x) => x.id); await me.ask('POST', `${S}/playlists/${pl.id}/songs`, { ids: songs })
const dj = await me.ask('POST', S + '/streamers', { username: 't204desk', password: 'secret999', display_name: 'Mia', is_active: true }), sh = await me.ask('POST', S + '/shows', { name: 'T204 desk show', streamers: [dj.id] })
const p = await me.open('djs'), main = () => p.$eval('main', (e) => e.innerText)
check('off, it is one sentence and one button', (await says(p, "If the host isn't there")) && !/Every show/.test(await main()))
await press(p, 'Choose what goes on air', 'main'); await until(p, () => document.querySelector('dialog[open] form')); await p.setViewport({ width: 390, height: 800 }); await fits(p, 'it fits on a phone'); await p.setViewport({ width: 1280, height: 900 })
const pick = (label, text) => p.evaluate((l, x) => { const s = document.querySelector(`dialog[open] [data-set="${l}"] select`), o = [...s.options].find((e) => e.textContent.startsWith(x)); Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value').set.call(s, o.value); s.dispatchEvent(new Event('change', { bubbles: true })) }, label, text)
await pick('How long to wait', '10'); await pick('Playlist', 'T204 desk'); await press(p, 'Save', box)
check('the page says what happens, and when', await until(p, () => /Every show\s+After 10 minutes: T204 desk/.test(document.querySelector('main').innerText)), await main()); check('and that nobody has times yet, when it is so', /No DJ has times yet/.test(await main()) || (await me.ask('GET', S + '/streamers')).some((x) => x.schedule?.length))
await p.evaluate(() => [...document.querySelectorAll('main details')].find((x) => x.dataset.title === 'A show different from the others').querySelector('summary').click()); await press(p, 'T204 desk show', 'main'); await until(p, () => document.querySelector('dialog[open] [role=radiogroup]')); await press(p, 'The usual music goes on', box); await press(p, 'Save', box)
check('a show can do otherwise', await until(p, () => /T204 desk show\s+The usual music goes on/.test(document.querySelector('main').innerText)), await main())
check('no error in the pages', !errors.size, [...errors]); await clean(); await done(br)
