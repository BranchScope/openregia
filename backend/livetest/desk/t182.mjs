// One box for everything: a track with a letter wrong, a person, a playlist, a page, and what can be done, each only for who may.
import { browser, check, done, sleep, sound } from './lib.mjs'
import { Person, colleague, errors, until, upload } from './panel.mjs'
const br = await browser(), boss = await Person.enter(br), S = boss.S
const rows = (p) => p.$$eval('dialog[open] [role=option]', (l) => l.map((e) => ({ name: e.querySelector('[data-words]').children[0].innerText, way: e.querySelector('[data-words]').children[1].innerText.replace(/\s+/g, ' ').trim(), on: e.getAttribute('aria-selected') === 'true' })))
const open = async (p) => { await p.keyboard.down('Control'); await p.keyboard.press('k'); await p.keyboard.up('Control'); await p.waitForSelector('dialog[open] [role=combobox]') }
const ask = async (p, text) => { await p.$eval('dialog[open] input', (e) => e.select()); await p.keyboard.type(text); await sleep(0.7); return rows(p) }
const at = (p, x) => until(p, (w) => (location.pathname + location.search).includes(w), x)

for (const d of await boss.ask('GET', S + '/streamers')) if (d.username === 't182') await boss.ask('DELETE', `${S}/streamers/${d.id}`)
for (const d of await boss.ask('GET', S + '/shows')) if (/^T182/.test(d.name)) await boss.ask('DELETE', `${S}/shows/${d.id}`)
for (const d of await boss.ask('GET', S + '/playlists')) if (/^T182/.test(d.name)) await boss.ask('DELETE', `${S}/playlists/${d.id}`)
const dj = await boss.ask('POST', S + '/streamers', { username: 't182', password: 'secret999', display_name: 'Annabella Quarzo', is_active: true })
const show = await boss.ask('POST', S + '/shows', { name: 'T182 Nightfall', hosts: ['Ugo Ferrovia'], description: '', links: [] }), list = await boss.ask('POST', S + '/playlists', { name: 'T182 Slow mornings', type: 'default', is_enabled: false })
check('there is something to find', dj?.id && show?.id && list?.id, [dj, show, list])
const song = await upload(boss, sound('t182.flac', 6, '0.2*sin(440*2*PI*t)', '0'), 'T182 - Zwischenfall.flac'); await sleep(1); await boss.ask('PUT', `${S}/media/${song.id}`, { title: 'Zwischenfall', artist: 'Quintetto Lampone' })

const p = await boss.open(); await open(p); let l = await rows(p)
check('empty, it says what can be done', l.some((x) => x.name === 'Skip track') && l.some((x) => /theme$/.test(x.name)) && !l.some((x) => x.on), l)
l = await ask(p, 'zwichenfal'); check('a track, with two letters missing', l[0]?.name === 'Zwischenfall' && l[0].way === 'Quintetto Lampone' && l[0].on, l)
await p.keyboard.press('Enter'); check('it opens its page', await at(p, '/music/track/' + song.id))
await open(p); await p.keyboard.type('annabella'); await p.keyboard.press('Enter') // before the answer is there
check('Enter waits for the answer', await until(p, () => location.pathname.endsWith('/djs') && [...document.querySelectorAll('dialog[open] input')].some((e) => e.value === 'Annabella Quarzo')), p.url())
check('and the address is clean', !p.url().includes('open=')); await p.keyboard.press('Escape'); await sleep(0.5)
await open(p); l = await ask(p, 'ferrovia'); check('a show, by who hosts it', l[0]?.name === 'T182 Nightfall' && l[0].way === 'Show: Ugo Ferrovia', l); await p.keyboard.press('Enter'); check('with its window', await until(p, () => location.pathname.endsWith('/shows') && [...document.querySelectorAll('dialog[open] input')].some((e) => e.value === 'T182 Nightfall')))
await p.keyboard.press('Escape'); await sleep(0.5); await open(p); l = await ask(p, 'slow morn'); check('a playlist', l[0]?.name === 'T182 Slow mornings', l); await p.keyboard.press('Enter'); check('and its page', await at(p, '/playlists/' + list.id))
await open(p); l = await ask(p, 'blocked countries'); check('a setting still comes first', l[0]?.name === 'Blocked countries', l.slice(0, 3)); l = await ask(p, 'qqzzxx'); check('nothing, and it says so', !l.length && (await p.$eval('dialog[open] [role=status]', (e) => e.innerText)).includes('Nothing has that name'))

// ------------------------------------------------ what can be done
const on = async () => (await boss.ask('GET', S + '/overview')).on_air?.started_at
const was = await on(); l = await ask(p, 'skip'); check('a command', l[0]?.name === 'Skip track', l.slice(0, 3)); await p.keyboard.press('Enter')
check('it says what stops, before', await until(p, () => [...document.querySelectorAll('dialog[open] button')].some((e) => e.innerText.trim() === 'Skip track'))); await sleep(1); check('and nothing happened yet', (await on()) === was)
await p.evaluate(() => [...document.querySelectorAll('dialog[open] button')].find((e) => e.innerText.trim() === 'Skip track').click()); let now = was; for (let i = 0; i < 20 && now === was; i++) { await sleep(0.5); now = await on() } check('then the next one plays', now !== was)
await open(p); await ask(p, 'dark'); const dark = () => p.evaluate(() => document.documentElement.classList.contains('dark') || document.documentElement.dataset.theme === 'dark'); const d0 = await dark(); l = await rows(p); await p.keyboard.press('Enter'); await sleep(0.5); check('the theme, at once', /theme$/.test(l[0]?.name) && (await dark()) !== d0, l.slice(0, 2)); await boss.ask('PUT', '/me', { theme: 'system' })

// ------------------------------------------------ who may do less
const anna = await colleague(br, boss, 'Anna', ['view']), q = await anna.open(); await open(q); l = await rows(q); check('no commands for the air', !l.some((x) => /Skip|Restart|Stop broad/.test(x.name)) && l.length > 1, l)
l = await ask(q, 'anna@example'); check('nor the people of the system', !l.some((x) => /^User/.test(x.way)), l); l = await ask(q, 'slow morn'); check('what they can see is there', l[0]?.name === 'T182 Slow mornings', l); await q.keyboard.press('Escape')

// ------------------------------------------------ on a phone
const t = await boss.open('', { width: 390, height: 844 }); await t.evaluate(() => [...document.querySelectorAll('header button')].find((e) => e.getAttribute('aria-label') === 'Search').click()); await t.waitForSelector('dialog[open] [role=combobox]')
l = await ask(t, 'zwischenfall'); check('on a phone, from the bar', l[0]?.name === 'Zwischenfall', l); const box = await t.$eval('dialog[open]', (e) => e.getBoundingClientRect().toJSON()); check('and it fits', box.left >= 0 && box.right <= 390 && (await t.evaluate(() => document.documentElement.scrollWidth)) <= 390, box)
check('the page says nothing in the console', !errors.size, [...errors])
await anna.bye(); await boss.ask('DELETE', `${S}/streamers/${dj.id}`); await boss.ask('DELETE', `${S}/shows/${show.id}`); await boss.ask('DELETE', `${S}/playlists/${list.id}`); await boss.ask('DELETE', `${S}/media/${song.id}`)
await br.close(); done()
