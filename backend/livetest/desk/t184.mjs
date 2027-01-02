// The guide next to the page: the right place for every page, the search in one's own words, and the tour for who begins.
import { B, browser, check, done, sleep } from './lib.mjs'
import { Person, colleague, errors, fits, press, says, until, words } from './panel.mjs'
const br = await browser(), boss = await Person.enter(br), anna = await colleague(br, boss, 'Anna', ['view', 'studio'])
const head = (p) => p.$eval('aside[aria-label=Guide] h3', (e) => e.innerText).catch(() => ''), aside = (p) => p.$('aside[aria-label=Guide]')
const ask = async (p, q) => { await p.$eval('aside[aria-label=Guide] input[type=search]', (e) => { e.focus(); e.select() }); await p.keyboard.type(q); await until(p, () => /found|nothing/.test(document.querySelector('aside[aria-label=Guide] [role=status]')?.textContent ?? '')); await sleep(0.4); return words(p, 'aside[aria-label=Guide] li button') }

const p = await boss.open('playlists'); const before = []; p.on('request', (r) => before.push(r.url()))
check('closed, the guide is not there', !(await aside(p)) && !before.some((x) => /guide/.test(x)))
await p.keyboard.press('F1'); await until(p, () => document.querySelector('aside[aria-label=Guide] h3')); check('F1 opens the guide of the page', (await head(p)) === 'Playlists' || /playlist/i.test(await head(p)), await head(p))
check('nothing is asked outside the server', before.every((x) => x.startsWith(B) || x.startsWith('data:')), before.filter((x) => !x.startsWith(B)))
const wide = await p.evaluate(() => { const a = document.querySelector('aside[aria-label=Guide]').getBoundingClientRect(), m = document.querySelector('main').getBoundingClientRect(); return [m.right, a.left, a.right, innerWidth] }); check('it is beside the page, not over it', wide[0] <= wide[1] + 1 && wide[2] <= wide[3] + 1, wide)
await p.evaluate(() => [...document.querySelectorAll('nav[aria-label=Menu] a')].find((x) => x.innerText.trim() === 'Schedule').click()); check('another page, another guide', await until(p, () => /clock/i.test(document.querySelector('aside[aria-label=Guide] h3')?.innerText ?? '')), await head(p))

// every page has its piece, and the page still fits beside it
const pages = ['', 'my-panel', 'board', 'music', 'music/care', 'music/find', 'playlists', 'schedule', 'schedule/clock', 'queue', 'announcements', 'jingles', 'chart', 'auditions', 'sponsors', 'studio', 'practice', 'prepared', 'rundowns', 'djs', 'inbox', 'room', 'quizzes', 'matches', 'goals', 'languages', 'listeners', 'stats', 'history', 'on-air', 'shows', 'events', 'podcasts', 'letter', 'audio', 'integrations', 'integrations/live', 'public-page', 'privacy', 'settings', 'logs', '/stations', '/system', '/system/users', '/system/storage', '/system/backups', '/system/standby', '/system/status', '/system/updates', '/account']
const lost = [], tight = [], seen = {}
for (const x of pages) {
  await boss.go(p, x); await p.keyboard.press('F1'); await until(p, () => document.querySelector('aside[aria-label=Guide] h3')); await sleep(0.3)
  const list = (await words(p, 'aside[aria-label=Guide] h3')).length > 1; seen[x] = await head(p); if (list || !seen[x]) lost.push(x)
  if (!(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth))) tight.push(x)
}
console.log('    ', JSON.stringify(seen)); check('each page opens its own guide', !lost.length, lost); check('no page sticks out at 1280 pixels with the guide open', !tight.length, tight)

// the search
await boss.go(p, ''); await p.keyboard.press('F1'); await until(p, () => document.querySelector('aside[aria-label=Guide] h3'))
for (const [q, want] of [['how do I add a jingle', /jingle/i], ['somebody wants to hear a song', /request/i], ['move to another server', /server|moving/i], ['bakcup password', /password/i], ['who can see my shedule', /./], ['two people on the same playlist', /two on the same page/i]]) { const l = await ask(p, q); check(`"${q}"`, l.slice(0, 3).some((x) => want.test(x)), l.slice(0, 4).map((x) => x.slice(0, 80))) }
check('what is not there says so', !(await ask(p, 'xqzzvk')).length && (await says(p, 'The guides say nothing about that')))
await ask(p, 'two people on the same playlist'); await p.keyboard.press('Enter'); check('Enter opens the first', await until(p, () => /Two on the same page/.test(document.querySelector('aside[aria-label=Guide] h3')?.innerText ?? '')), await head(p))
await press(p, 'All the guides', 'aside[aria-label=Guide]'); await sleep(0.2); await press(p, 'The control panel', 'aside[aria-label=Guide]'); await press(p, 'The first page', 'aside[aria-label=Guide]'); await sleep(0.2)
await p.evaluate(() => document.querySelector('aside[aria-label=Guide] a[href^="#"]').click()); check('a link opens inside', await until(p, () => /Check-up/.test(document.querySelector('aside[aria-label=Guide] h3')?.innerText ?? '')), await head(p)); await press(p, 'Back', 'aside[aria-label=Guide]'); check('and one goes back', (await head(p)) === 'The first page', await head(p))
await p.focus('aside[aria-label=Guide] input'); await p.keyboard.press('Escape'); await sleep(0.2); check('Esc closes it', !(await aside(p)))

// Italian, and a picture
await boss.ask('PUT', '/me', { locale: 'it' }); await boss.go(p, 'rundowns'); await p.keyboard.press('F1'); await until(p, () => document.querySelector('aside img')); await p.$eval('aside img', (e) => e.scrollIntoView()); check('in Italian for who speaks it', /scaletta/i.test(await p.$eval('aside[aria-label=Guida] h3', (e) => e.innerText))); check('with its picture', await until(p, () => document.querySelector('aside img')?.naturalWidth > 100)); await boss.ask('PUT', '/me', { locale: 'de' }); await boss.go(p, 'rundowns'); await p.keyboard.press('F1'); check('in English for the others', await until(p, () => /rundown/i.test(document.querySelector('aside h3')?.innerText ?? ''))); await boss.ask('PUT', '/me', { locale: 'en' })

// the tour
const phone = await anna.open('', { width: 390, height: 800 }); check('a new account is asked once', await says(phone, 'First time here?')); await fits(phone, 'the offer fits on a phone')
await press(phone, 'Take the tour', 'main'); await says(phone, 'Step 1 of'); const total = Number(/Step 1 of (\d)/.exec(await phone.evaluate(() => document.body.innerText))[1]); check('only the steps of what she may do', total === 3, total)
check('what it talks about is lit', await until(phone, () => document.querySelector('[data-tour]'))); const hid = await phone.evaluate(() => { const a = document.querySelector('[data-tour]').getBoundingClientRect(), b = document.querySelector('aside[aria-label=Guide]').getBoundingClientRect(); return [a.top, b.top] }); check('and not covered by the words', hid[0] < hid[1], hid); await fits(phone, 'the tour fits on a phone')
await press(phone, 'Go on', 'aside'); check('the next step opens its page', await until(phone, () => location.pathname.endsWith('/studio') && document.querySelector('[data-tour]')?.textContent.includes('Go live')), await phone.evaluate(() => location.pathname)); await press(phone, 'Close the guide', 'aside'); check('closed, nothing stays lit', await until(phone, () => !document.querySelector('[data-tour]')))
await press(phone, 'Open the menu', 'header'); await sleep(0.4); await press(phone, 'The guide of this page', 'aside'); check('on a phone the guide is in the menu, which closes', await until(phone, () => document.querySelector('aside[aria-label=Guide] h3')?.getClientRects().length && !document.querySelector('.fixed.inset-0.bg-black\\/50'))); await press(phone, 'Close the guide', 'aside[aria-label=Guide]')
const other = await anna.open('', { width: 1280, height: 900 }); check('it is not asked again', !(await other.evaluate(() => document.body.innerText.includes('First time here?')))); await press(other, 'The guide of this page'); await until(other, () => document.querySelector('aside h3')); await press(other, 'Take the tour up again', 'aside'); check('on another device it goes on from where it was', await says(other, 'Step 2 of 3'))
await press(other, 'Go on', 'aside'); await says(other, 'Step 3 of 3'); await press(other, 'Finish', 'aside'); check('it ends', await says(other, 'You have seen what matters')); await sleep(0.4); check('and it is remembered', (await anna.ask('GET', '/me')).user.panel.tour === 'done')
check('no error in the pages', !errors.size, [...errors]); await anna.bye(); await done(br)
