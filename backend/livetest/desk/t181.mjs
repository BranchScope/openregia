// The control panel your way: the blocks of the first page and the pages of the menu, for each account.
import { B, browser, check, done, sleep } from './lib.mjs'
import { Person, colleague, errors, fits, press, says, until, words } from './panel.mjs'
const br = await browser(), boss = await Person.enter(br), anna = await colleague(br, boss, 'Anna', ['view', 'reports', 'studio', 'playlists'])
const USUAL = ['Listeners in the last 24 hours', 'Just played', 'Coming up', 'Where to listen']
const blocks = async (p) => { await says(p, 'Choose what you see'); await sleep(0.8); return (await words(p, 'main section h2')).filter((x) => x !== 'Needs attention') }
const menu = (p) => words(p, 'nav[aria-label=Menu] a')
const column = (p, z) => words(p, `section[aria-label="${z}"] li span > span:first-child`)
const saved = async (who) => (await sleep(0.4), (await who.ask('GET', '/me')).user.panel ?? {})

let p = await boss.open(); check('the first page is the usual one', JSON.stringify(await blocks(p)) === JSON.stringify(USUAL), await blocks(p)); const all = await menu(p)
check('nothing more is asked of the server than before', !p.asked.some((x) => /calendar/.test(x)), p.asked)

// with the keyboard
await press(p, 'Choose what you see', 'main'); await says(p, 'Across the page')
check('the page shows the same blocks', JSON.stringify(await column(p, 'On the left')) === JSON.stringify(USUAL.slice(0, 2)) && JSON.stringify(await column(p, 'On the right')) === JSON.stringify(USUAL.slice(2)), [await column(p, 'On the left'), await column(p, 'On the right')])
await p.focus('button[aria-label="Move Coming up up"]'); await p.keyboard.press('Enter'); await sleep(0.3)
check('a key moves a block to the column above', (await column(p, 'On the left')).at(-1) === 'Coming up', await column(p, 'On the left'))
check('and the focus stays on its button', (await p.evaluate(() => document.activeElement.getAttribute('aria-label'))) === 'Move Coming up up')
check('a screen reader hears where it is', /On the left. Place 3 of 3/.test(await p.$eval('main [role=status]', (e) => e.textContent)))
await p.keyboard.press('Enter'); await p.keyboard.press('Enter'); await sleep(0.3); check('up again, to the first place', (await column(p, 'On the left'))[0] === 'Coming up', await column(p, 'On the left'))
await p.focus('button[aria-label="Move Just played"]'); await p.keyboard.press('Space'); await sleep(0.3); await p.keyboard.press('ArrowRight'); await sleep(0.3); await p.keyboard.press('Space'); await sleep(0.5)
check('the handle works with the keyboard too', (await column(p, 'On the right')).includes('Just played'), [await column(p, 'On the left'), await column(p, 'On the right')])

// with the mouse
const at = async (q) => { const r = await (await p.$(q)).boundingBox(); return [r.x + r.width / 2, r.y + r.height / 2] }
const size = p.viewport(); await p.setViewport({ ...size, height: 2200 }); await p.evaluate(() => scrollTo(0, 0)); await sleep(0.3); const from = await at('button[aria-label="Move Where to listen"]'), to = await at('[data-block=health]')
await p.mouse.move(...from); await p.mouse.down(); await p.mouse.move(from[0], from[1] - 20, { steps: 4 }); await p.mouse.move(...to, { steps: 15 }); await sleep(0.3); await p.mouse.up(); await sleep(0.5); await p.setViewport(size)
check('the mouse drags a block to another column', (await column(p, 'Across the page')).includes('Where to listen'), await column(p, 'Across the page'))
await press(p, 'Hide Listeners in the last 24 hours'); await press(p, 'Show Next on the schedule on the first page'); await press(p, "Show The team's board on the first page"); await press(p, 'Show Messages from listeners on the first page')

// the menu
const sw = async (name) => { await p.evaluate((n) => [...document.querySelectorAll('main label')].find((l) => l.innerText.trim() === n).querySelector('input').click(), name); await sleep(0.2) }
check('there is a switch for each page of the menu, and not for the first', (await p.$$eval('main fieldset [role=switch]', (l) => l.length)) === all.filter((x) => !/^(Overview|Open the public page|Choose what you see)$/.test(x)).length, all)
for (const x of ['Playlists', 'Weekly chart', 'Quizzes']) await sw(x)
check('the menu changes while one chooses', !(await menu(p)).some((x) => /^(Playlists|Weekly chart|Quizzes)/.test(x)), await menu(p))
await press(p, 'See the first page', 'main'); await sleep(1); const mine = await blocks(p)
check('the first page is as it was chosen', !mine.includes(USUAL[0]) && ['Next on the schedule', "The team's board", 'Messages from listeners', 'Where to listen'].every((x) => mine.includes(x)) && mine[0] === 'Where to listen', mine)
await boss.go(p, 'playlists'); check('a page that is not in the menu still opens, and then it is there', await says(p, 'New playlist') && (await menu(p)).includes('Playlists'), await menu(p))

// on another device, and for somebody else
const phone = await boss.open('', { width: 390, height: 800 }); check('another device of the same person shows the same', JSON.stringify(await blocks(phone)) === JSON.stringify(mine), await blocks(phone)); await fits(phone, 'the first page fits on a phone')
await boss.go(phone, 'my-panel'); await says(phone, 'Across the page'); await fits(phone, 'so does the page where one chooses'); await phone.close()
let q = await anna.open(); check('a colleague sees the usual page', JSON.stringify((await blocks(q)).slice(0, 4)) === JSON.stringify(USUAL), await blocks(q)); check('and the whole menu', (await menu(q)).includes('Playlists'), await menu(q))
await anna.go(q, 'my-panel'); await says(q, 'Across the page'); check('who cannot change the settings has no switch for them', !(await words(q, 'main fieldset label')).includes('Settings'), await words(q, 'main fieldset label')); await q.close()

// what the server takes
for (const bad of [{ menu: ['../x'] }, { menu: Array(101).fill('a') }, { home: { wide: ['<b>'], left: [], right: [], off: [] } }, { tour: 'a b' }]) { await boss.ask('PUT', '/me', { panel: bad }); check('refused: ' + JSON.stringify(bad).slice(0, 40), boss.status === 400, boss.status) }
check('what was there is still there', (await saved(boss)).menu?.length === 3, await saved(boss))
await boss.ask('PUT', '/me', { theme: 'system' }); check('the theme does not touch it', (await saved(boss)).menu?.length === 3)

// back
await boss.go(p, 'my-panel'); await press(p, 'Put everything back'); await sleep(0.4); check('one press puts everything back', !Object.keys(await saved(boss)).length, await saved(boss))
check('the menu too', JSON.stringify(await menu(p)) === JSON.stringify(all), await menu(p)); await press(p, 'See the first page', 'main'); check('and the first page', JSON.stringify(await blocks(p)) === JSON.stringify(USUAL), await blocks(p))
check('no error in the pages', !errors.size, [...errors]); await anna.bye(); await done(br)
