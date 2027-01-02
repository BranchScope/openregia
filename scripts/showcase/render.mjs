// Draws the video of the README, one frame at a time. It runs inside a container with Chromium and ffmpeg: see render.sh.
//   node render.mjs stills en tall DIR        a picture of every scene
//   node render.mjs part en wide 0 300 FILE   the frames from 0 to 299
//   node render.mjs scenes en wide FILE       when each scene begins
import { spawn } from 'node:child_process'
import { createServer } from 'node:http'
import { readFile, readdir, writeFile } from 'node:fs/promises'
import { extname, join } from 'node:path'
import puppeteer from 'puppeteer-core'

const FPS = Number(process.env.FPS || 30)
const here = process.env.SHOWCASE ?? '/showcase'
const fonts = process.env.FONTS ?? '/fonts'
const types = { '.html': 'text/html', '.js': 'text/javascript', '.json': 'application/json', '.jpg': 'image/jpeg', '.woff2': 'font/woff2' }
const files = await readdir(fonts)
const face = (name, set) => `@font-face{font-family:${name[0].toUpperCase() + name.slice(1)};font-weight:100 900;font-stretch:50% 150%;src:url(/fonts/${files.find((f) => f.startsWith(`${name}-${set}-standard`) && f.endsWith('.woff2'))})${set === 'latin' ? '' : ';unicode-range:U+0100-02FF,U+1E00-1EFF'}}`
const css = ['anybody', 'archivo'].flatMap((n) => [face(n, 'latin'), face(n, 'latin-ext')]).join('')

const server = createServer(async (q, r) => {
  const path = new URL(q.url, 'http://x').pathname
  try {
    let body = await readFile(path.startsWith('/fonts/') ? join(fonts, path.slice(7)) : join(here, path))
    if (path.endsWith('.html')) body = body.toString().replace('<style>', `<style>${css}`)
    r.setHeader('Content-Type', types[extname(path)] ?? 'application/octet-stream')
    r.end(body)
  } catch {
    r.statusCode = 404
    r.end()
  }
}).listen(0)
const [mode, lang, shape, a, b, out] = process.argv.slice(2)
const size = { wide: { width: 1920, height: 1080 }, tall: { width: 1080, height: 1920 }, post: { width: 1080, height: 1350 } }[shape]
const more = Object.entries({ only: process.env.ONLY, tagline: process.env.TAGLINE }).filter(([, v]) => v).map(([k, v]) => `&${k}=${encodeURIComponent(v)}`).join('')
const browser = await puppeteer.launch({ executablePath: '/usr/bin/chromium', args: ['--no-sandbox', '--disable-dev-shm-usage', '--force-color-profile=srgb', '--hide-scrollbars'] })
const page = await browser.newPage()
page.on('pageerror', (e) => console.log('error:', e.message))
page.on('console', (m) => m.type() === 'error' && console.log('error:', m.text()))
await page.setViewport(size)
await page.goto(`http://localhost:${server.address().port}/showcase.html?lang=${lang}&${shape}${more}`)
await page.waitForFunction('window.ready', { timeout: 20000 })
const shot = async (t, o) => {
  await page.evaluate((t) => seek(t), t)
  return page.screenshot({ type: 'jpeg', quality: 95, optimizeForSpeed: true, ...o })
}
if (mode === 'scenes') await writeFile(a, JSON.stringify(await page.evaluate('({ starts, length: length_ })')))
else if (mode === 'stills') {
  const starts = await page.evaluate('starts'), all = Object.entries(starts), end = await page.evaluate('length_')
  const still = { camera: 6.4, clips: 5.9, back: 5, steady: 5.2, moment: 4, line: 5.6, prompter: 5, obs: 7, natural: 6, goal: 8.2, pc: 5.4, clock: 8, ring: 4, switch: 5, undo: 4.6, doubles: 4.4, trial: 7, crowd: 8, ear: 4.6, xray: 7.5, test: 7.9, details: 6.2, factory: 5.8, vocals: 5.5, joints: 7.4, hearts: 7.6, room: 5, event: 6.4, practice: 9.3, team: 6.8, sponsor: 9.4, search: 6.4, chapters: 8, consent: 8, sync: 8, sleep: 9, eye: 6.5, record: 7.9, night: 7.3, network: 9, channel: 7, file: 9, sites: 8, import: 8.5, mixer: 4.5, points: 6.1, again: 6, saved: 4.3, pieces: 8.8, mics: 6.6, cameras: 4.6, sports: 3.6, networks: 3.8, interpreter: 4.6, givers: 5.2, kit: 7.3, quote: 7.6, forecast: 9.2, minute: 7.4, versus: 9, counted: 6.6, letter: 8.4, blocks: 8.2, privacy: 6.5, card: 7, tiny: 6.6, tunnel: 5.6, rate: 7.4, drill: 7.9, tidy: 4, checks: 6.1, help: 4.1, lamp: 6.7, spare: 5.6, bench: 3.5, bed: 8.05, effects: 3.9, news: 5.4, parts: 6.9, care: 8.2, sizes: 4.9, publish: 5.55, ago: 7, song: 5.4, past: 5.3, mine: 5.5, askdo: 4.05, season: 5.6, copies: 7.2, both: 3.5, beside: 6.3, artists: 4.5, year: 2.6, buzz: 6.4, easy: 5.6, headset: 3.2, buttons: 5.6, guard: 5.6, venue: 4.6, week: 6.1, planb: 5.2, seasons: 6.4, logbook: 6.6, shop: 4.2, found: 7, theirs: 2.5, tapes: 7.4, archive: 6.6, access: 3.6, status: 4.9 } // seconds, where the best moment is not near the end
  for (const [i, [name, at]] of all.entries()) await shot(at + (still[name] ?? ((all[i + 1]?.[1] ?? end) - at) * Number(b ?? 0.72)), { path: join(a, `${String(i).padStart(2, '0')}-${name}.jpg`) })
} else {
  const ff = spawn('ffmpeg', ['-v', 'error', '-y', '-f', 'image2pipe', '-c:v', 'mjpeg', '-r', String(FPS), '-i', '-', '-c:v', 'libx264', '-preset', 'veryfast', '-crf', '10', '-pix_fmt', 'yuv420p', '-r', String(FPS), out], { stdio: ['pipe', 'inherit', 'inherit'] })
  for (let i = Number(a); i < Number(b); i++) if (!ff.stdin.write(await shot(i / FPS))) await new Promise((f) => ff.stdin.once('drain', f))
  ff.stdin.end()
  await new Promise((f) => ff.on('exit', f))
}
await browser.close()
server.close()
process.exit(0)
