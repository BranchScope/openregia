// Easy to read in a real browser: what each choice does to the page of the station and to the panel, by the numbers of the page and not by pictures.
import { B, browser, call, check, done, sleep } from './lib.mjs'
const br = await browser(), ctx = await br.createBrowserContext()
const open = async (path, w = 390, h = 800) => { const p = await ctx.newPage(); await p.setViewport({ width: w, height: h }); p.on('pageerror', (e) => check('no error in the page', false, e.message)); await p.goto(B + path, { waitUntil: 'networkidle2' }); await sleep(1); return p }
const keep = (p, x) => p.evaluate((x) => (x ? localStorage.setItem('openregia-ease', JSON.stringify(x)) : localStorage.removeItem('openregia-ease')), x)
/** What goes out of the screen on the right, without a part that scrolls by itself. */
const out = (p) => p.evaluate(() => { const W = document.documentElement.clientWidth, l = []; if (document.documentElement.scrollWidth > W + 1) for (const e of document.querySelectorAll('body *')) { const r = e.getBoundingClientRect(); if (r.right > W + 1 && r.width && !e.closest('[class*=overflow]')) l.push(`${e.tagName}.${String(e.className).slice(0, 60)} +${Math.round(r.right - W)}`) } return l.slice(0, 5) })
const look = (p) => p.evaluate(() => { const s = (q) => getComputedStyle(document.querySelector(q)); return { size: s('html').fontSize, body: s('body').fontFamily, ink: s('main').color, back: s('.themed') ? getComputedStyle(document.querySelector('.themed')).backgroundColor : '', theme: document.querySelector('[data-theme]')?.dataset.theme, faces: [...document.fonts].filter((f) => f.status === 'loaded').map((f) => f.family.replace(/"/g, '')) } })
const press = (p, name) => p.evaluate((n) => { const l = [...document.querySelectorAll('dialog[open] button, dialog[open] label, button, a')].filter((e) => (e.innerText || '').trim().startsWith(n) && e.getClientRects().length); l[0]?.click(); return !!l[0] }, name)

await call('POST', '/auth/login', { email: 'admin@example.test', password: process.env.ADMIN_PASS })
console.log('== the page of the station')
let p = await open('/demo'); const before = await look(p)
check('nobody is given anything by default', before.size === '16px' && !before.faces.some((f) => /Dyslexic|Atkinson/.test(f)) && !(await p.evaluate(() => document.documentElement.className.match(/contrast|still/))), before)
await p.keyboard.press('Tab'); let at = await p.evaluate(() => { const e = document.activeElement, r = e.getBoundingClientRect(); return { text: e.innerText, seen: r.width > 20 && r.left >= 0 && r.top >= 0 } }); check('it is the first thing the keyboard meets, and it can be seen', at.text === 'Easy to read' && at.seen, at)
await p.keyboard.press('Enter'); await p.waitForSelector('dialog[open] [role=group]', { timeout: 5000 }); await sleep(0.5)
for (const x of ['Very large', 'OpenDyslexic', 'Strong contrast', 'Less movement']) check('   ' + x, await press(p, x))
await sleep(2); let a = await look(p); check('the letters are larger', a.size === '24px', a); check('   of the other kind', /OpenDyslexic/.test(a.body) && a.faces.includes('OpenDyslexic'), a); check('   black on white, or the other way round', ['rgb(0, 0, 0)rgb(255, 255, 255)', 'rgb(255, 255, 255)rgb(0, 0, 0)'].includes(a.ink + a.back) && a.theme === 'classic', a)
await p.keyboard.press('Escape'); await sleep(0.5); check('the keyboard is back where it was', await p.evaluate(() => document.activeElement?.innerText === 'Easy to read')); check('nothing out of a small screen', !(await out(p)).length, await out(p)); await p.close()
p = await open('/demo'); a = await look(p); check('it is still there', a.size === '24px' && /OpenDyslexic/.test(a.body), a)
check('what moves has stopped', await p.evaluate(() => { const e = document.createElement('i'); e.style.cssText = 'animation:lamp 2s infinite;transition:all 1s'; document.body.append(e); const s = getComputedStyle(e), r = s.animationIterationCount === '1' && parseFloat(s.transitionDuration) < 0.01; e.remove(); return r }))
for (const look_ of ['dial', 'poster', 'cassette', 'sky', 'sleeve']) for (const w of [390, 1280]) { await keep(p, { text: 150, contrast: false, font: 'dyslexic', still: false }); const q = await open(`/demo?theme=${look_}`, w); const l = await out(q); check(`${look_} at ${w} with the largest letters`, !l.length, l); await q.close() }
for (const path of ['/demo/send-music', '/demo/privacy', '/demo/dj']) { const q = await open(path), l = await out(q); check(path + ' too', !l.length, l); await q.close() }
await keep(p, null); await p.reload({ waitUntil: 'networkidle2' }); await sleep(1); a = await look(p); check('and as it was before', a.size === before.size && a.body === before.body && a.theme === before.theme && a.back === before.back, a); await p.close()

console.log('== the panel')
p = await open('/login', 1280); await keep(p, null); await p.evaluate(async (password) => { await fetch('/api/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-OpenRegia': '1' }, body: JSON.stringify({ email: 'admin@example.test', password }) }) }, process.env.ADMIN_PASS)
await p.goto(B + '/account', { waitUntil: 'networkidle2' }); await sleep(1); const usual = (await look(p)).size
check('the choices are in the profile', await press(p, 'Large')); await sleep(1); check('   they are seen at once', Math.abs(parseFloat((await look(p)).size) / parseFloat(usual) - 1.25) < 0.01, (await look(p)).size); check('   and the account has them', (await call('GET', '/me')).user.ease?.text === 125)
const other = await br.createBrowserContext(), o = await other.newPage(); await o.goto(B + '/login'); await o.evaluate(async (password) => { await fetch('/api/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-OpenRegia': '1' }, body: JSON.stringify({ email: 'admin@example.test', password }) }) }, process.env.ADMIN_PASS)
await o.goto(B + '/account', { waitUntil: 'networkidle2' }); await sleep(1); check('another browser of the same person has them too', await o.evaluate(() => JSON.parse(localStorage.getItem('openregia-ease') ?? '{}').text === 125)); await other.close()
await call('PUT', '/me', { ease: { text: 150, contrast: true, font: 'hyper', still: true } }); const st = (await call('GET', '/me')).stations.find((s) => s.short_name === 'demo').uuid
for (const w of [390, 1280]) for (const path of ['/account', '/account/notifications', `/station/${st}`, `/station/${st}/artists`, `/station/${st}/music`]) { const q = await open(path, w); const l = await out(q); check(`${path.replace(st, 'demo')} at ${w}, with everything on`, !l.length, l); await q.close() }
await call('PUT', '/me', { ease: { text: 100, contrast: false, font: '', still: false } })
await done(br)
