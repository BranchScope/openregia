// open.mjs URL SPKI TIMES [h3] [listen SECONDS]: how long the page takes to open, from nothing; then, whether the sound goes on.
import puppeteer from 'puppeteer-core'
const [url, spki, times, h3, , sec] = process.argv.slice(2)
const host = new URL(url).host
const go = () => puppeteer.launch({ executablePath: '/usr/bin/chromium', headless: true, ignoreDefaultArgs: ['--mute-audio', '--disable-features=Translate,AcceptCHFrame,MediaRouter,OptimizationHints,WebUIReloadButton,ProcessPerSiteUpToMainFrameThreshold,IsolateSandboxedIframes'],
  args: ['--no-sandbox', '--disable-dev-shm-usage', '--autoplay-policy=no-user-gesture-required', '--user-data-dir=/tmp/u' + Math.random(), `--ignore-certificate-errors-spki-list=${spki}`, h3 === 'h3' ? `--origin-to-force-quic-on=${host}:443` : '--disable-quic'] })
const at = (l, k) => Math.round([...l].sort((a, b) => a - b)[Math.floor(l.length * k)])
const all = [], how = {}
for (let i = 0; i < times; i++) {
  const b = await go(), p = await b.newPage()
  try {
    await p.goto(url, { waitUntil: 'load', timeout: 60_000 })
    await p.waitForSelector('h1', { timeout: 60_000 })
    const r = await p.evaluate(() => ({ h1: performance.now(), how: [...performance.getEntriesByType('navigation'), ...performance.getEntriesByType('resource')].map((x) => x.nextHopProtocol) }))
    all.push(r.h1); r.how.forEach((x) => x && (how[x] = (how[x] ?? 0) + 1))
  } catch (e) { console.log('  did not open:', e.message.slice(0, 80)) }
  await b.close()
}
if (times > 0) console.log(`${h3 === 'h3' ? 'HTTP/3' : 'HTTP/2'}: half of the times within ${at(all, 0.5)} ms, three in four ${at(all, 0.75)}, nine in ten ${at(all, 0.9)}, ${all.length} openings`, JSON.stringify(how))
if (sec) { // goes from the page by itself, as a visitor would: first HTTP/2, then what the header offers
  const b = await puppeteer.launch({ executablePath: '/usr/bin/chromium', headless: true, ignoreDefaultArgs: ['--mute-audio'], args: ['--no-sandbox', '--disable-dev-shm-usage', '--autoplay-policy=no-user-gesture-required', '--user-data-dir=/tmp/v', `--ignore-certificate-errors-spki-list=${spki}`, ...(h3 === 'h3' ? [`--origin-to-force-quic-on=${host}:443`] : [])] })
  const p = await b.newPage()
  await p.goto(url, { waitUntil: 'load' }); await new Promise((r) => setTimeout(r, 3000)); await p.reload({ waitUntil: 'load' })
  await p.select('select', 'hls').catch(() => {})
  await p.waitForSelector('button[aria-label="Listen live"]'); await p.click('button[aria-label="Listen live"]')
  let was = 0, stops = 0
  for (let i = 0; i < sec; i++) {
    await new Promise((r) => setTimeout(r, 1000))
    const s = await p.evaluate(() => ({ playing: !!document.querySelector('button[aria-label="Stop"]'), says: [...document.querySelectorAll('[role=status]')].map((x) => x.textContent).filter(Boolean).join(), last: performance.getEntriesByType('resource').filter((x) => /\/hls\//.test(x.name)).slice(-1).map((x) => [x.nextHopProtocol, Math.round(x.connectStart - x.startTime), Math.round(x.duration), x.name.split('/').pop()]) }))
    if (s.says) stops++
    if (i % 5 === 0) console.log(i, JSON.stringify(s))
  }
  console.log('seconds without sound after the start:', stops)
  await b.close()
}
