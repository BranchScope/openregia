// t159.mjs: the plugin in a WordPress that is already there, as its owner would use it: upload, address, block, page. Started by run.sh.
import { B, browser, check, done, sleep } from '../desk/lib.mjs'
const W = process.argv[2], S = '/stations/demo', host = new URL(W).host
const until = async (f, s = 30) => { for (const end = Date.now() + s * 1000; Date.now() < end; await sleep(0.3)) { const r = await f().catch(() => null); if (r) return r } return null }

const head = { 'Content-Type': 'application/json', 'X-OpenRegia': '1' }
const r = await fetch(B + '/api/auth/login', { method: 'POST', headers: head, body: JSON.stringify({ email: 'admin@example.test', password: process.env.ADMIN_PASS }) }); if (!r.ok) throw new Error('sign in: ' + r.status + ' ' + (await r.text())); head.Cookie = r.headers.get('set-cookie').split(';')[0]
const call = async (method, path, body) => (await fetch(B + '/api' + path, { method, headers: head, body: body && JSON.stringify(body) })).json().catch(() => null)

// something to show
for (const x of await call('GET', S + '/podcasts')) if (x.title.startsWith('T159')) await call('DELETE', `${S}/podcasts/${x.id}`)
for (const x of (await call('GET', S + '/agenda')) ?? []) if (x.title?.startsWith('T159')) await call('DELETE', `${S}/agenda/${x.id}`)
const was = await call('GET', S), media = (await call('GET', S + '/media?flat=1&limit=1')).files[0]
await call('PUT', S, { enable_public_page: true, access: { ...was.access, only_sites: false, sites: [] } })
const pod = await call('POST', S + '/podcasts', { title: 'T159 talks', is_enabled: true }), pod2 = await call('POST', S + '/podcasts', { title: 'T159 others', is_enabled: true })
await call('POST', `${S}/podcasts/${pod.id}/episodes/from-media`, { ids: [media.id] })
const at = (h) => new Date(Date.now() + h * 3.6e6).toISOString()
const ev = await call('POST', S + '/agenda', { title: 'T159 concert', starts_at: at(30), ends_at: at(33), is_enabled: true, place: 'The square' })
check('a podcast and an event to show', pod?.id && ev?.id, { pod, ev })

const br = await browser(), p = await br.newPage(); await p.setViewport({ width: 1280, height: 900 })
const text = (q = 'body') => p.$eval(q, (e) => e.innerText)
const go = (u) => p.goto(u.startsWith('http') ? u : W + u, { waitUntil: 'load' })
const click = async (q) => Promise.all([p.waitForNavigation({ waitUntil: 'load', timeout: 60000 }), p.$eval(q, (e) => e.click())])
const login = async (who) => { await p.deleteCookie(...(await p.cookies(W))); await go('/wp-login.php'); await sleep(0.5); await p.$eval('#user_login', (e, v) => (e.value = v), who); await p.$eval('#user_pass', (e, v) => (e.value = v), process.env.WP_PASS); await click('#wp-submit') }

// the zip, as anybody installs one
await login('admin'); await go('/wp-admin/plugin-install.php?tab=upload')
await (await p.$('#pluginzip')).uploadFile('/z/openregia-wordpress.zip'); await click('#install-plugin-submit')
const on = await p.$('a.button-primary[href*="action=activate"]'); check('WordPress accepts the zip', on, (await text()).slice(0, 300))
await click('a.button-primary[href*="action=activate"]')
check('it says what to do next', (await text('#wpbody-content')).includes('OpenRegia does not know which station'), await text('#wpbody-content'))

// the address, asked once
const S2 = '/wp-admin/options-general.php?page=openregia'
const write = async (v) => { await go(S2); await p.$eval('#openregia-address', (e, v) => (e.value = v), v); await click('#submit'); return text('#wpbody-content') }
check('what is not an address', (await write('my radio')).includes('not an address'), await text('#wpbody-content'))
check('nobody there', (await write('http://nobody.example.com/demo')).includes('Nobody answers'), await text('#wpbody-content'))
check('a server without that station', (await write(B + '/nothing')).includes('no station at this address'), await text('#wpbody-content'))
check('an address of another kind', (await write(W)).match(/no station|Nobody answers/), await text('#wpbody-content'))
await call('PUT', S, { enable_public_page: false })
check('a station whose page is closed', (await write(B + '/demo')).includes('is closed'), await text('#wpbody-content'))
await call('PUT', S, { enable_public_page: true })
const all = (await (await fetch(B + '/api/public/stations')).json()).length
if (all === 1) check('the server alone is enough, when it has one station', (await write(B)).includes('Found: ' + was.name), await text('#wpbody-content'))
check('the address from the browser', (await write(`${B}/demo?x=1#there`)).includes('Found: ' + was.name) && (await p.$eval('#openregia-address', (e) => e.value)) === B + '/demo', await text('#wpbody-content'))

// the block, from the button with the plus
await go('/wp-admin/post-new.php?post_type=page'); await until(() => p.evaluate(() => !!window.wp?.data?.select('core/editor')?.getCurrentPostId())); await sleep(4) // the editor sets itself up in more than one go
await p.evaluate(() => { wp.data.dispatch('core/preferences').set('core/edit-post', 'welcomeGuide', false); wp.data.dispatch('core/preferences').set('core', 'enableChoosePatternModal', false); wp.data.dispatch('core/editor').editPost({ title: 'The radio' }) })
await sleep(1); await p.keyboard.press('Escape')
await p.$$eval('button', (l) => l.find((b) => /block inserter/i.test(b.getAttribute('aria-label') ?? '') && !b.closest('.block-list-appender'))?.click())
const find = await until(() => p.$('.block-editor-inserter__search input, .block-editor-inserter__menu input[type=search]')); await find?.type('OpenRegia', { delay: 20 }); await sleep(2)
const item = await until(() => p.$('button.editor-block-list-item-openregia-station')); check('the plus finds it', item); await item?.evaluate((e) => e.click())
const blocks = () => p.evaluate(() => wp.data.select('core/block-editor').getBlocks().map((b) => [b.name, b.attributes.show]))
check('the block is in the page', (await until(async () => (await blocks()).some((b) => b[0] === 'openregia/station'))), await blocks())
const canvas = async () => (await (await p.$('iframe[name="editor-canvas"]'))?.contentFrame()) ?? p.mainFrame()
const inside = () => canvas().then((f) => f.$eval('[data-type="openregia/station"] iframe', (e) => e.src))
check('it shows the player at once', (await until(async () => (await inside()).includes('/demo/embed?type=player'))), await inside().catch(String))
const menu = await until(async () => (await canvas()).$('[data-type="openregia/station"] select')); check('the menu is on the block', menu); await menu?.select('podcasts')
check('another choice shows at once', (await until(async () => (await inside()).includes('type=podcasts'))), await inside().catch(String))
await p.evaluate(() => { const b = wp.data.dispatch('core/block-editor'); for (const show of ['player', 'bar', 'schedule', 'chart', 'events', 'history']) b.insertBlock(wp.blocks.createBlock('openregia/station', { show })) })
const page = await p.evaluate(async () => { await wp.data.dispatch('core/editor').editPost({ status: 'publish' }); await wp.data.dispatch('core/editor').savePost(); return { link: wp.data.select('core/editor').getPermalink(), bad: wp.data.select('core/block-editor').getBlocks().filter((b) => !b.isValid).length, status: wp.data.select('core/editor').getCurrentPostAttribute('status') } })
check('the page is published', page.status === 'publish' && !page.bad, page)

// what visitors see, and who their browser talks to
const see = async (link) => {
  const v = await (await br.createBrowserContext()).newPage(), hosts = new Set(); await v.setViewport({ width: 1280, height: 900 })
  v.on('request', (r) => /^https?:/.test(r.url()) && hosts.add(new URL(r.url()).host)); v.on('pageerror', (e) => check('no error in the page', false, e.message))
  await v.goto(link, { waitUntil: 'load' })
  for (const f of await v.$$('iframe')) { await f.scrollIntoView(); await sleep(0.5) }
  await sleep(3); return { v, hosts: [...hosts] }
}
const { v, hosts } = await see(page.link), frames = await v.$$('iframe[src*="/demo/embed"]')
check('every piece is there', frames.length === 7, frames.length)
const seen = {}
for (const f of frames) { const c = await f.contentFrame(), k = new URL(c.url()).searchParams.get('type'); seen[k] = await c.evaluate(() => ({ text: document.body.innerText, over: document.documentElement.scrollHeight - innerHeight })) }
check('the podcasts', seen.podcasts.text.includes('T159 talks') && seen.podcasts.text.includes('T159 others'), seen.podcasts)
check('the event', seen.events.text.includes('T159 concert'), seen.events); check('the player with the name of the station', seen.player.text.includes(was.name), seen.player)
check('the latest tracks, the schedule and the chart say something', ['history', 'schedule', 'chart'].every((k) => seen[k].text.trim()), seen)
check('no second scroll bar: every frame is as tall as what it holds', Object.values(seen).every((x) => x.over <= 1), Object.fromEntries(Object.entries(seen).map(([k, x]) => [k, x.over])))
check('nothing comes from other sites', hosts.every((h) => [host, new URL(B).host].includes(h)), hosts)
const pods = await frames[0].contentFrame(); await pods.evaluate(() => [...document.querySelectorAll('a')].find((a) => a.innerText.includes('T159 talks')).click())
check('a podcast opens in its place, with the episode', await until(() => pods.evaluate(() => document.querySelectorAll('ol > li button').length > 0 && document.body.innerText.includes('T159 talks')), 10), await pods.evaluate(() => document.body.innerText))
await pods.evaluate(() => document.querySelector('ol > li button').click())
check('   and plays there', await until(() => pods.evaluate(() => !!document.querySelector('aside input[type=range]')), 10)); await v.close()

// old themes, and who writes without being trusted with HTML
await login('writer')
const post = async (content) => { await go('/wp-admin/post-new.php'); await until(() => p.evaluate(() => !!window.wp?.apiFetch)); return p.evaluate(async (content) => (await wp.apiFetch({ path: '/wp/v2/posts', method: 'POST', data: { title: 'T', content, status: 'draft' } })).id, content) }
const id = await post(`[openregia show="chart" theme="dark" height="300"] [openregia show='"><script>alert(1)</script>' station="../../evil" theme="x" height="99999999" lang="visitor"]`)
const html = await (await p.goto(`${W}/?p=${id}&preview=true`)).text(), l = [...html.matchAll(/<iframe[^>]*demo\/embed[^>]*>/g)].map((m) => m[0])
check('the shortcode', l[0]?.includes('type=chart') && l[0].includes('theme=dark') && l[0].includes('height="300"') && !l[0].includes('data-openregia'), l)
check('   does not let anything else in', l.length === 2 && l[1].includes('type=player') && l[1].includes('height="5000"') && !l[1].includes('lang=') && !html.includes('alert(1)') && !html.includes('evil'), l)
await p.goto(W + S2); check('   and who only writes cannot change the station', !(await p.$('#openregia-address')))

// a station that chose its sites
await login('admin'); await call('PUT', S, { access: { ...was.access, only_sites: true, sites: ['friend.example'] } })
await go(S2); check('the station lets other sites only: it says which one to add', (await text('#wpbody-content')).includes(`and add: ${new URL(W).hostname}`), await text('#wpbody-content'))
await call('PUT', S, { access: { ...was.access, only_sites: true, sites: [new URL(W).hostname] } })
await go(S2); check('   and once it is there it says nothing', !(await text('#wpbody-content')).includes('and add:'))
const again = await see(page.link); const first = await (await again.v.$('iframe[src*="type=player"]')).contentFrame(); check('   and the player shows', (await first.evaluate(() => document.body.innerText)).includes(was.name)); await again.v.close()
await call('PUT', S, { access: was.access, enable_public_page: was.enable_public_page })

// away without a trace
await go('/wp-admin/plugins.php'); await click('tr[data-plugin="openregia/openregia.php"] .deactivate a')
const gone = await see(page.link); check('turned off, it leaves nothing in the pages', !(await gone.v.$('iframe[src*="embed"]'))); await gone.v.close()
for (const x of [pod, pod2]) await call('DELETE', `${S}/podcasts/${x.id}`); await call('DELETE', `${S}/agenda/${ev.id}`)
await done(br)
