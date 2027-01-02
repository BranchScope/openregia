// The search of the settings: it opens every setting of the index, as anybody would, and looks whether it is on screen and lit.
//   node t193.mjs          all of them, in a few windows at a time: some minutes
//   node t193.mjs audio    only the pages with this in the address        LIST=1: say where each one led        SHARE=2/3: the second third of them
import { B, browser, call, check, done, sleep } from './lib.mjs'
const only = process.argv[2] ?? '', WINDOWS = Number(process.env.WINDOWS ?? 2)
const [share, shares] = (process.env.SHARE || '1/1').split('/').map(Number)
const br = await browser(), errors = new Map()
const r = await fetch(B + '/api/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-OpenRegia': '1' }, body: JSON.stringify({ email: 'admin@example.test', password: process.env.ADMIN_PASS }) })
if (!r.ok) throw new Error('login ' + r.status)
const cookie = r.headers.getSetCookie()[0].split(';')[0], [name, value] = cookie.split(/=(.*)/)
const inside = async (b) => (await b.setCookie({ name, value, domain: new URL(B).hostname, path: '/' }), b); await inside(br)
const api = async (method, path, body) => (await fetch(B + '/api' + path, { method, headers: { 'Content-Type': 'application/json', 'X-OpenRegia': '1', Cookie: cookie }, body: body && JSON.stringify(body) })).json().catch(() => null)
await api('PUT', '/me', { locale: 'en' })
const st = (await api('GET', '/stations'))[0], home = `/station/${st.uuid}`
async function open(path = home, b = br) {
  const p = await b.newPage(); await p.setViewport({ width: 1280, height: 900 }); await p.emulateMediaFeatures([{ name: 'prefers-reduced-motion', value: 'reduce' }])
  p.on('dialog', (d) => d.accept().catch(() => {})) // "Leave without saving?"
  p.on('pageerror', (e) => errors.set(e.message, p.url()))
  await p.evaluateOnNewDocument(() => performance.setResourceTimingBufferSize(2000)) // the pages read ahead are more than the 250 that a browser writes down
  await p.goto(B + path); await p.waitForSelector('main h1', { timeout: 30000 }); return p
}
const text = (p, q) => p.$$eval(q, (l) => l.map((e) => e.innerText.replace(/\s+/g, ' ').trim()))
const ask = async (p, words) => { await p.$eval('dialog[open] input', (e) => e.select()); await p.keyboard.type(words); await sleep(0.15); return p.$$eval('[role=option]', (l) => l.map((e) => [...e.querySelector('[data-words]').children].map((x) => x.innerText.replace(/\s+/g, ' ').trim()))) }
const lit = (p) => p.waitForSelector('[data-lit]', { timeout: 12000 }).then((e) => e.evaluate((x) => x.dataset.set ?? x.dataset.title ?? x.innerText), () => '')

let p = await open()
const files = () => p.evaluate(() => performance.getEntriesByType('resource').map((x) => x.name).filter((x) => /\/find-[^/]*\.js$/.test(x)))
if (share === 1) { // ---- by hand, as one does
await sleep(3); const before = await p.evaluate(() => performance.getEntriesByType('resource').filter((x) => /\.js$/.test(x.name)).length)
await p.keyboard.press('/'); await p.waitForSelector('dialog[open] [role=combobox]'); await sleep(0.8)
check('the index comes only when somebody searches', (await p.evaluate(() => performance.getEntriesByType('resource').filter((x) => /\.js$/.test(x.name)).length)) > before)
let l = await ask(p, 'blocked countries'); check('a setting by its name, with the way to get there', l[0]?.[0] === 'Blocked countries' && /^Station Settings Who can listen$/.test(l[0][1]), l.slice(0, 3))
l = await ask(p, 'COUNTRIES bloc'); check('the words in another order, with the beginning of one', l[0]?.[0] === 'Blocked countries', l.slice(0, 3))
l = await ask(p, 'blokced contries'); check('two words written wrong', l[0]?.[0] === 'Blocked countries', l.slice(0, 3))
l = await ask(p, 'loudness'); check('the word other people use', l.some((x) => /volume/i.test(x[0])), l.slice(0, 5))
l = await ask(p, 'smtp'); check('from a station, the settings of the server too: the path says so', l.some((x) => /^System/.test(x[1])), l.slice(0, 5))
l = await ask(p, 'qwertyuiop'); await p.waitForFunction(() => /another word/.test(document.querySelector('dialog[open] [role=status]')?.innerText), { timeout: 5000 }).catch(() => {}); check('nothing found: a line says what to do', !l.length && /another word/.test((await text(p, 'dialog[open] [role=status]'))[0]), await text(p, 'dialog[open]'))
await ask(p, 'blocked'); await p.keyboard.press('ArrowDown'); check('the arrows move the choice', await p.$eval('dialog[open] input', (e) => document.getElementById(e.getAttribute('aria-activedescendant'))?.getAttribute('aria-selected') === 'true' && e.getAttribute('aria-activedescendant').endsWith('1')))
await p.keyboard.press('Escape'); await sleep(0.2); check('Esc closes it', !(await p.$('dialog[open]')))
await p.keyboard.down('Control'); await p.keyboard.press('k'); await p.keyboard.up('Control'); await p.waitForSelector('dialog[open] [role=combobox]'); await ask(p, 'blocked countries'); await p.keyboard.press('Enter')
check('Enter opens it and lights it', (await lit(p)) === 'Blocked countries' && /\/settings\?find=/.test(p.url()), p.url()); const address = p.url()
check('the light goes out', await p.waitForSelector('[data-lit]', { hidden: true, timeout: 5000 }).then(() => true, () => false))
await p.goBack(); await sleep(0.8); check('back goes back', new URL(p.url()).pathname === home, p.url())
await p.close(); p = await open(address.slice(B.length)); check('the address opens it again, in another window', (await lit(p)) === 'Blocked countries', p.url())

// ---- somebody who only takes care of the music
const mail = `find-${Date.now()}@example.test`, secret = 'sample-Find-2027'
const role = await api('POST', '/roles', { name: mail, stations: [{ station_id: st.id, actions: ['media'] }] }), person = await api('POST', '/users', { name: 'Music only', email: mail, password: secret, role_ids: [role.id] })
const theirs = (await fetch(B + '/api/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-OpenRegia': '1' }, body: JSON.stringify({ email: mail, password: secret }) })).headers.getSetCookie()[0].split(';')[0].split(/=(.*)/)
const own = await br.createBrowserContext(); await own.setCookie({ name: theirs[0], value: theirs[1], domain: new URL(B).hostname, path: '/' })
const q = await open(home, own); await q.keyboard.press('/'); await q.waitForSelector('dialog[open] [role=combobox]'); await sleep(0.8)
l = await ask(q, 'upload'); check('who takes care of the music finds the music', l.some((x) => /Music/.test(x[1] + x[0])), l.slice(0, 4))
for (const x of ['blocked countries', 'smtp', 'backup', 'bitrate (aac)']) { l = await ask(q, x); check(`and does not find what they cannot open: ${x}`, !l.some((y) => y[0].toLowerCase().includes(x) || /^System/.test(y[1])), l.slice(0, 4)) }
await own.close(); await api('DELETE', '/users/' + person.id); await api('DELETE', '/roles/' + role.id)
}

// ---- every one of them
await p.keyboard.press('Escape'); await p.keyboard.down('Control'); await p.keyboard.press('k'); await p.keyboard.up('Control'); await p.waitForSelector('dialog[open] [role=combobox]'); await sleep(1)
const url = (await files())
const all = await p.evaluate(async (urls) => { for (const u of urls) { const m = await import(u); if (m.settings) return m.settings.map((s, i) => ({ i, ...s, to: m.addressOf(s, location.pathname.split('/')[2]) })) } return [] }, url)
check('the index is there', all.length > 500, [all.length, url]); await p.close()
const some = all.filter((s) => s.to.includes(only)), list = some.slice(Math.floor((some.length * (share - 1)) / shares), Math.floor((some.length * share) / shares)), queue = [...list], last = new Map(), ways = { here: [], by: [], inside: [], near: [], no: [] }
async function look(p, s) {
  // From another page, or from the same one when nothing was opened in it: people do both.
  const was = last.get(p), here = was === s.page && !s.steps.length && s.kind; last.set(p, s.steps.length ? '' : s.page)
  if (here) await p.evaluate(() => document.querySelectorAll('[data-lit]').forEach((e) => delete e.dataset.lit))
  else if (was === '') { await p.goto(B + '/account/api'); await p.waitForSelector('main h1', { timeout: 15000 }) } // something is open: its page may ask before leaving
  else await p.evaluate(() => { history.pushState({ key: 'away' + Math.random(), idx: 1 }, '', '/account/api'); dispatchEvent(new PopStateEvent('popstate', { state: history.state })) }).then(() => p.waitForFunction(() => location.pathname === '/account/api' && document.querySelector('main h1') && !document.querySelector('dialog[open]'), { timeout: 15000 }))
  await p.evaluate((to) => { window.old = document.querySelector('h1'); for (const b of document.querySelectorAll('[popover] button')) b.click(); history.pushState({ key: 'k' + Math.random(), idx: 1 }, '', to); dispatchEvent(new PopStateEvent('popstate', { state: history.state })) }, s.to)
  if (!s.kind) return (await p.waitForFunction((path) => { const h = document.querySelector('h1'); return location.pathname === path && h && (h !== window.old || path === '/account/api') && !document.querySelector('main [aria-busy=true]') }, { timeout: 15000 }, s.to).then(() => 'here', () => 'no'))
  const e = await p.waitForSelector('[data-lit]', { timeout: 15000 }).catch(() => null)
  if (!e) return 'no'
  await sleep(0.15)
  return p.evaluate((s) => {
    const e = document.querySelector('[data-lit]'); if (!e) return 'no'
    const clean = (x) => (x ?? '').replace(/\s+/g, ' ').trim(), r = e.getBoundingClientRect()
    const seen = r.width > 0 && r.height > 0 && r.bottom > 0 && r.top < innerHeight && r.right > 0 && r.left < innerWidth
    const x = Math.min(Math.max(r.left + Math.min(r.width / 2, 200), 1), innerWidth - 1), y = Math.min(Math.max(r.top + Math.min(r.height / 2, 30), r.bottom > 75 ? 70 : 1), innerHeight - 2), top = document.elementFromPoint(x, y)
    if (!seen || !top || !(e.contains(top) || top.contains(e))) return 'no: it is lit, but not on screen'
    if (clean(e.dataset.set ?? e.dataset.title ?? e.getAttribute('aria-label') ?? e.textContent) === clean(s.name)) return 'here'
    const say = clean([...document.querySelectorAll('[popover]')].map((x) => x.innerText).join(' '))
    return /is inside/.test(say) ? 'inside' : /shows up when you/.test(say) ? 'by' : 'near'
  }, s)
}
const t0 = Date.now()
await Promise.all(Array.from({ length: WINDOWS }, async () => {
  // A browser each: what is behind another window is not drawn. And a new one now and then: they grow.
  let b, p
  for (let s, n = 0; (s = queue.shift()); n++) {
    if (n % 120 === 0) { await b?.close(); b = await inside(await browser()); p = await open('/account/api', b) }
    let how = await look(p, s).catch((e) => 'no: ' + e.message.slice(0, 80))
    if (how.startsWith('no')) { await p.close().catch(() => {}); p = await open('/account/api', b); how = await look(p, s).catch((e) => 'no: ' + e.message.slice(0, 80)) } // once more, in a new window: the computer may have been busy
    ;(ways[how.split(':')[0]] ?? ways.no).push(Object.assign(s, { how }))
    if (process.env.LIST) console.log('    ', how.padEnd(7), s.to.replace(home, '~'), '|', [...s.way, s.name].join(' > '))
  }
  await b?.close()
}))
const say = (l) => l.slice(0, 40).map((s) => `\n       ${s.to.replace(home, '~')} | ${[...s.way, s.name].join(' > ')} | ${s.how}`).join('')
console.log(`     ${list.length} settings and pages in ${((Date.now() - t0) / 1000).toFixed(0)} s: ${ways.here.length} lit, ${ways.by.length} on what makes them appear, ${ways.inside.length} on the list they are in, ${ways.near.length} on the nearest thing`)
check('every one leads somewhere', !ways.no.length, say(ways.no))
const sure = [...ways.by, ...ways.near].filter((s) => s.always); check('those that are always there are there, but for a few', sure.length <= 9, say(sure))
if (sure.length) console.log('     always there for the index, and not here now:' + say(sure))
check('no error in the pages', !errors.size, [...errors])
await done(br)
