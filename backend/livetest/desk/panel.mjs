// The control panel in a real browser, with more than one person in it: for t181-t184.
import { readFileSync } from 'node:fs'
import { B, check } from './lib.mjs'
export const errors = new Map()
const head = { 'Content-Type': 'application/json', 'X-OpenRegia': '1' }

/** Somebody who is signed in: what they ask the server, and their own windows. */
export class Person {
  static async enter(br, email = 'admin@example.test', password = process.env.ADMIN_PASS) {
    const r = await fetch(B + '/api/auth/login', { method: 'POST', headers: head, body: JSON.stringify({ email, password }) })
    if (!r.ok) throw new Error(`login of ${email}: ${r.status}`)
    const x = new Person(); x.cookie = r.headers.getSetCookie()[0].split(';')[0]; x.own = await br.createBrowserContext()
    const [name, value] = x.cookie.split(/=(.*)/); await x.own.setCookie({ name, value, domain: new URL(B).hostname, path: '/' })
    await x.ask('PUT', '/me', { locale: 'en', panel: {} })
    x.station = (await x.ask('GET', '/stations'))[0]; x.S = '/stations/' + x.station.uuid; x.home = '/station/' + x.station.uuid
    return x
  }
  async ask(method, path, body) { const r = await fetch(B + '/api' + path, { method, headers: { ...head, Cookie: this.cookie }, body: body && JSON.stringify(body) }); this.status = r.status; return r.json().catch(() => null) }
  /** A window of theirs on a page of the station. */
  async open(path = '', size = { width: 1280, height: 900 }) {
    const p = await this.own.newPage(); await p.setViewport(size); await p.emulateMediaFeatures([{ name: 'prefers-reduced-motion', value: 'reduce' }])
    p.on('pageerror', (e) => errors.set(e.message, p.url()))
    p.asked = []; p.on('request', (r) => r.url().startsWith(B + '/api/') && p.asked.push(r.method() + ' ' + r.url().slice(B.length + 4)))
    await this.go(p, path); return p
  }
  async go(p, path) { await p.goto(B + (path[0] === '/' ? path : this.home + (path && '/' + path))); await p.waitForSelector('main h1', { timeout: 30000 }) }
}
/** A colleague with some permissions on the station, made by the administrator. */
export async function colleague(br, boss, name, actions, global = []) {
  const email = name.toLowerCase() + '@example.test', password = 'quite a long one ' + name
  for (const u of await boss.ask('GET', '/users')) if (u.email === email) await boss.ask('DELETE', '/users/' + u.id)
  for (const r of await boss.ask('GET', '/roles')) if (r.name === 'For ' + name) await boss.ask('DELETE', '/roles/' + r.id)
  const role = await boss.ask('POST', '/roles', { name: 'For ' + name, global, stations: [{ station_id: boss.station.id, actions }] })
  const u = await boss.ask('POST', '/users', { name, email, password, role_ids: [role.id] })
  if (!u?.id) throw new Error('no colleague: ' + JSON.stringify([role, u]))
  const x = await Person.enter(br, email, password); x.bye = async () => { await boss.ask('DELETE', '/users/' + u.id); await boss.ask('DELETE', '/roles/' + role.id) }
  return x
}
export const words = (p, q) => p.$$eval(q, (l) => l.filter((e) => e.getClientRects().length).map((e) => (e.getAttribute('aria-label') || e.innerText).replace(/\s+/g, ' ').trim()))
/** Waits until the page says so. */
export const until = (p, f, ...a) => p.waitForFunction(f, { timeout: 12000, polling: 100 }, ...a).then(() => true, () => false)
export const says = (p, what) => until(p, (w) => document.body.innerText.includes(w), what)
export const button = async (p, name, where = '') => { const h = await p.evaluateHandle((n, w) => [...document.querySelectorAll(`${w} button, ${w} a, ${w} [role=option], ${w} label`)].filter((e) => e.getClientRects().length).find((e) => (e.getAttribute('aria-label') || e.innerText).replace(/\s+/g, ' ').trim() === n) ?? null, name, where); const e = h.asElement(); if (!e) throw new Error(`no button: ${name} | ${p.url()} | ${(await words(p, `${where} button`)).join(' | ').slice(0, 900)}`); return e }
export const press = async (p, name, where) => { const e = await button(p, name, where); await e.evaluate((x) => x.scrollIntoView({ block: 'center' })); await e.evaluate((x) => x.click()) }
/** Nothing sticks out of the side of a page. */
export const fits = async (p, what) => check(what, await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth), await p.evaluate(() => [...document.querySelectorAll('body *')].filter((e) => e.getBoundingClientRect().right > innerWidth + 1).slice(0, 5).map((e) => e.outerHTML.slice(0, 120))))
/** A file of the library, as this person uploads it. */
export const upload = async (who, file, name) => { const b = readFileSync(file), r = await fetch(`${B}/api${who.S}/media/upload?id=${crypto.randomUUID()}&offset=0&total=${b.length}&name=${encodeURIComponent(name)}&dir=`, { method: 'POST', headers: { ...head, Cookie: who.cookie, 'Content-Type': 'audio/wav' }, body: b }), j = await r.json(); return j.media ?? j }
