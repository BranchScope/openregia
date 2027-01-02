// Two on the same page: who is there, what the others do that arrives by itself, and two changes of the same thing that both stay.
import { browser, check, done, sleep, sound } from './lib.mjs'
import { Person, colleague, errors, press, says, until, upload, words } from './panel.mjs'
const br = await browser(), boss = await Person.enter(br), anna = await colleague(br, boss, 'Anna', ['view', 'studio', 'playlists', 'media']), S = boss.S
const lines = (p, w) => until(p, (x) => [...document.querySelectorAll('main [role=status]')].some((e) => e.textContent.includes(x)), w)
const nobody = (p) => until(p, () => ![...document.querySelectorAll('main [role=status]')].some((e) => /Also here|another window/.test(e.textContent)))
const value = (p, label) => p.evaluate((l) => [...document.querySelectorAll('label')].find((x) => x.innerText.trim().startsWith(l))?.querySelector('input, textarea, select')?.value ?? [...document.querySelectorAll('input, textarea')].find((x) => x.labels?.[0]?.innerText.trim().startsWith(l))?.value, label)
/** Writes in a field as a person does. */
const write = async (p, label, text, where = 'main') => {
  const h = await p.evaluateHandle((l, w) => [...document.querySelectorAll(`${w} input, ${w} textarea`)].find((x) => x.getClientRects().length && (x.labels?.[0]?.innerText ?? '').trim().startsWith(l)) ?? null, label, where)
  const e = h.asElement(); if (!e) throw new Error('no field: ' + label)
  await e.evaluate((x) => { x.focus(); x.select?.() }); await p.keyboard.type(text); await e.evaluate((x) => x.blur())
}
const told = (p) => p.asked.filter((x) => x.includes('/here')).length

// ------------------------------------------------ a rundown
for (const r of await boss.ask('GET', S + '/rundowns')) if (/^T183/.test(r.name)) await boss.ask('DELETE', `${S}/rundowns/${r.id}`)
const item = (title, o) => ({ kind: 'talk', title, text: '', seconds: 60, media_id: 0, took: 0, ...o })
let r = await boss.ask('POST', S + '/rundowns', { name: 'T183', items: [item('Hello'), item('News'), item('Bye')] }); const R = `${S}/rundowns/${r.id}`
check('every item has a name of its own', r.items.every((x) => x.id) && new Set(r.items.map((x) => x.id)).size === 3, r.items)
const a = await boss.open('rundowns/' + r.id); await says(a, 'Hello'); await sleep(3)
check('whoever is alone is told nothing, and asks once', told(a) === 1 && !/Also here/.test(await a.evaluate(() => document.body.innerText)), a.asked.filter((x) => x.includes('/here')))
const b = await anna.open('rundowns/' + r.id)
check('each one sees the other', (await lines(a, 'Also here now: Anna')) && (await lines(b, 'Also here now: ')), await words(b, 'main [role=status]'))
await press(b, '0:00 Hello 1:00', 'main').catch(() => b.evaluate(() => [...document.querySelectorAll('main button[aria-expanded]')].find((x) => x.innerText.includes('Hello')).click()))
check('and in which item they are writing', await until(a, () => [...document.querySelectorAll('main li')].some((l) => l.innerText.includes('Hello') && l.innerText.includes('Anna is writing here'))))

// they write in two different items, and both stay
const open = (p, title) => p.evaluate((t) => { const x = [...document.querySelectorAll('main button[aria-expanded]')].find((e) => e.innerText.includes(t)); if (x.getAttribute('aria-expanded') !== 'true') x.click() }, title)
await open(a, 'News'); await write(a, 'Text to read', 'what the boss says'); await write(b, 'Text to read', 'what Anna says'); await press(b, 'Save', 'main')
check('what the other saved arrives while I am writing', await until(a, () => document.body.innerText.includes('what Anna says')), (await boss.ask('GET', R)).items)
check('it says who did it', await lines(a, 'Anna has just changed it')); check('and what I was writing is still there', (await value(a, 'Text to read')) === 'what the boss says', await value(a, 'Text to read'))
await press(a, 'Save', 'main'); await sleep(0.8); r = await boss.ask('GET', R); check('saved: both are there', r.items[0].text === 'what Anna says' && r.items[1].text === 'what the boss says', r.items)

// both save without having seen each other: the channel of one is closed
const late = { ...r, items: r.items.map((x, i) => (i === 2 ? { ...x, title: 'Goodbye' } : x)) }, base = r
await anna.ask('PUT', R, { ...r, name: 'T183 evening', items: [item('Jingle', { kind: 'jingle' }), ...r.items], _base: r })
const no = await boss.ask('PUT', R, { ...late, _base: base }); check('the server does not save over what it was not told about', boss.status === 409 && no.code === 'both' && no.now.items.length === 4, [boss.status, no?.code])
const only = await boss.ask('PUT', R, { ...base, starts_at: '2027-02-01T20:00:00Z', _base: base }); check('what nobody else touched is saved, and the rest is not undone', boss.status === 200 && only.name === 'T183 evening' && only.items.length === 4 && !!only.starts_at, only)
const old = await boss.ask('PUT', R, { ...only, name: 'T183' }); check('a program that knows nothing of this works as before', boss.status === 200 && old.name === 'T183', boss.status)

// the same words
await says(a, 'Jingle'); await says(b, 'Jingle'); await open(a, 'Bye'); await open(b, 'Bye'); await sleep(0.3)
const title = async (p, x) => write(p, 'Title', x)
await title(a, 'See you'); await title(b, 'Good night'); await press(b, 'Save', 'main'); await lines(a, 'Anna has just changed it'); await sleep(0.5)
check('mine is not taken away from under my hands', (await value(a, 'Title')) === 'See you', await value(a, 'Title')); await press(a, 'Save', 'main')
check('it asks which one stays, with both in sight', await until(a, () => { const d = document.querySelector('dialog[open]')?.innerText ?? ''; return d.includes('See you') && d.includes('Good night') && d.includes("Anna's") }), await words(a, 'dialog[open]'))
await press(a, 'Let me look again', 'dialog[open]'); await sleep(0.4); r = await boss.ask('GET', R); check('until I choose nothing is saved', r.items[3].title === 'Good night', r.items[3]); check('and mine is still there', (await value(a, 'Title')) === 'See you')
await press(a, 'Save', 'main'); await says(a, 'You both changed'); await press(a, 'Save', 'dialog[open]'); await sleep(0.8); r = await boss.ask('GET', R); check('then mine is saved', r.items[3].title === 'See you', r.items[3]); check('and arrives at hers', await until(b, () => document.body.innerText.includes('See you')))

// what is on air moves on while somebody writes
await boss.ask('POST', R + '/go', { index: 1 }); await open(b, 'News'); await write(b, 'Text to read', 'changed on air'); await boss.ask('POST', R + '/go', { index: 2 }); await press(b, 'Save', 'main'); await sleep(0.8)
r = await boss.ask('GET', R); check('moving on and writing do not disturb each other', r.index === 2 && r.items[1].took > 0 && r.items.some((x) => x.text === 'changed on air'), r); await boss.ask('POST', R + '/go', { index: null })

// they go away
await b.close(); check('whoever closes the page is not there any more', await nobody(a), await words(a, 'main [role=status]'))
const mine = await boss.open('rundowns/' + r.id); check('another window of mine says so', await lines(a, 'another window')); await mine.close()
await anna.ask('DELETE', R); await sleep(0.3)

// ------------------------------------------------ a playlist
const had = (await boss.ask('GET', S + '/media?flat=1&q=T183&limit=50')).files; if (had.length) await boss.ask('POST', S + '/media/batch', { do: 'delete', ids: had.map((x) => x.id) })
const song = (n) => upload(boss, sound(n + '.flac', 4, '0.2*sin(440*2*PI*t)', '0'), `T183 ${n}.flac`), songs = [await song('One'), await song('Two'), await song('Three'), await song('Four')]
for (const x of await boss.ask('GET', S + '/playlists')) if (/^T183/.test(x.name)) await boss.ask('DELETE', `${S}/playlists/${x.id}`)
const pl = await boss.ask('POST', S + '/playlists', { name: 'T183', order: 'sequential', is_enabled: false }), P = `${S}/playlists/${pl.id}`
await boss.ask('POST', P + '/songs', { ids: [2, 0, 1].map((i) => songs[i].id) }); let l = await boss.ask('GET', P + '/songs'); check('three tracks, in the order they were added', l.map((x) => x.title).join() === 'T183 Three,T183 One,T183 Two', l)
const c = await boss.open('playlists/' + pl.id), d = await anna.open('playlists/' + pl.id); check('they see each other here too', (await lines(c, 'Anna')) && (await lines(d, 'Also here')))
await anna.ask('POST', P + '/songs', { ids: [songs[3].id] }); check('a track somebody adds arrives by itself', await until(c, () => document.body.innerText.includes('T183 Four')))
await Promise.all([boss.ask('PUT', P + '/order', { id: l[0].id, after: l[2].id, before: 0 }), anna.ask('POST', P + '/songs/remove', { ids: [l[1].id] })])
const names = (await boss.ask('GET', P + '/songs')).map((x) => x.title.replace('T183 ', '')).join(' '); check('one moves a track while the other takes one away', names === 'Two Three Four', names)
await boss.ask('PUT', P + '/order', (await boss.ask('GET', P + '/songs')).map((x) => x.id).reverse()); check('the whole order still goes as before', boss.status === 200)
await press(c, 'When it plays', 'main'); await says(c, 'Settings of'); await press(c, 'What it plays', 'dialog[open]'); await write(c, 'Name', 'T183 by night', 'dialog[open]')
await anna.ask('PUT', P, { weight: 9, description: 'from Anna' }); await sleep(0.8); await press(c, 'Save', 'dialog[open]'); await sleep(0.8); const now = (await boss.ask('GET', S + '/playlists')).find((x) => x.id === pl.id)
check('the settings of the playlist: both stay', now.name === 'T183 by night' && now.weight === 9 && now.description === 'from Anna', now); check('after the window is closed the page still says who is there', await lines(c, 'Anna'))

// ------------------------------------------------ who may know
const carlo = await colleague(br, boss, 'Carlo', ['view'])
await carlo.ask('POST', S + '/here', { at: 'prepared/1' }); check('who cannot open a page is not told who is there', carlo.status === 403, carlo.status)
for (const at of ['playlists/99999999', 'users/1', 'playlists/1 OR 1=1', 'playlists/01']) { await boss.ask('POST', S + '/here', { at }); check('refused: ' + at, boss.status === 400 || boss.status === 404, boss.status) }
await boss.ask('DELETE', P); check('a thing that was deleted says so', (await lines(d, 'has just deleted it')) || (await says(d, 'Playlist not found')))
await boss.ask('POST', S + '/media/batch', { do: 'delete', ids: songs.map((x) => x.id) })
check('no error in the pages', !errors.size, [...errors]); await carlo.bye(); await anna.bye(); await done(br)
