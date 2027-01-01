// ear.mjs KIND URL SECONDS: opens the page, presses play, and says what the player thinks of itself.
import puppeteer from 'puppeteer-core'
const [kind, url, sec] = process.argv.slice(2)
const firefox = kind === 'firefox'
const b = await puppeteer.launch({
  browser: kind,
  executablePath: firefox ? '/usr/bin/firefox-esr' : '/usr/bin/chromium',
  headless: true,
  ignoreDefaultArgs: ['--mute-audio'],
  args: firefox ? [] : ['--no-sandbox', '--disable-dev-shm-usage', '--autoplay-policy=no-user-gesture-required'],
  extraPrefsFirefox: { 'media.autoplay.default': 0, 'media.cubeb.backend': 'pulse' },
})
const p = await b.newPage()
p.on('pageerror', (e) => console.log('ERROR', e.message))
await p.goto(url, { waitUntil: 'load', timeout: 90_000 })
await p.waitForSelector('header button:not([disabled])', { timeout: 60_000 })
await p.click('header button')
for (let i = 0; i < sec / 5; i++) {
  await new Promise((r) => setTimeout(r, 5000))
  console.log(await p.$eval('[role=status]', (e) => e.textContent))
}
await b.close()
