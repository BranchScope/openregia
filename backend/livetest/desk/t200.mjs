// "Your buttons": a pretend MIDI controller, a pretend pedal and a pretend Stream Deck on the desk of the Studio.
import { browser, call, check, done, page, press, sleep, sound, studio, tones, upload } from './lib.mjs'
import { says, until } from './panel.mjs'
const br = await browser(sound('mic.wav', 20, tones([500]))), p = await page(br)
await p.evaluateOnNewDocument(() => {
  const dev = { productId: 0x80, opened: false, out: [], async open() { this.opened = true }, async close() { this.opened = false }, async sendReport(id, d) { this.out.push([id, [...new Uint8Array(d.buffer ?? d)]]) }, async sendFeatureReport(id, d) { this.out.push(['feature ' + id, [...new Uint8Array(d.buffer ?? d)]]) }, oninputreport: null }
  const hid = Object.assign(new EventTarget(), { async getDevices() { return [dev] }, async requestDevice(o) { window.asked = o; return [dev] } })
  Object.defineProperty(Navigator.prototype, 'hid', { get: () => hid, configurable: true })
  window.deck = dev
  /** Presses or releases a key of it. */
  window.key = (i, on) => { const b = new Uint8Array(511); b[1] = 15; if (on) b[3 + i] = 1; dev.oninputreport?.({ data: new DataView(b.buffer) }) }
  /** The last picture of a key, and how light it is in the middle of its border. */
  window.face = async (i) => { const l = dev.out.filter(([id, b]) => id === 2 && b[0] === 7 && b[1] === i); let a = l.length - 1; while (a > 0 && l[a][1][5] + l[a][1][6] * 256) a--; const x = l.slice(a).flatMap(([, b]) => b.slice(7, 7 + b[3] + b[4] * 256)); if (!x.length) return null; const m = await createImageBitmap(new Blob([Uint8Array.from(x)], { type: 'image/jpeg' })), c = new OffscreenCanvas(m.width, m.height).getContext('2d'); c.drawImage(m, 0, 0); return { n: l.filter(([, b]) => b[2] === 1).length, w: m.width, h: m.height, edge: [...c.getImageData(2, 36, 1, 1).data], back: [...c.getImageData(12, 64, 1, 1).data] } }
  // the lights of the MIDI controller
  const was = navigator.requestMIDIAccess; window.lights = []; window.piano = []
  navigator.requestMIDIAccess = async () => { const a = await was(); a.outputs = new Map([['0', { name: 'Pretend controller', send: (d) => window.lights.push([...d]) }], ['1', { name: 'A piano', send: (d) => window.piano.push([...d]) }]]); return a }
})
const { S, open } = await studio(p)
for (const x of await call('GET', S + '/studio/pads')) if (x.label.startsWith('T200')) await call('DELETE', `${S}/pads/${x.id}`)
const m = await upload(S, sound('j.wav', 20, tones([800])), 'T200 jingle.wav'); await call('POST', S + '/pads', { media_id: m.id, label: 'T200 jingle', color: '#e4572e', mode: 'loop' })
await open(); await press(p, 'Your buttons')
const mic = () => p.evaluate(() => [...document.querySelectorAll('button')].find((b) => /^(Microphone open|Open the microphone)$/.test(b.innerText.trim()))?.getAttribute('aria-pressed') === 'true')
const micIs = (on) => until(p, (on) => ([...document.querySelectorAll('button')].find((b) => /^(Microphone open|Open the microphone)$/.test(b.innerText.trim()))?.getAttribute('aria-pressed') === 'true') === on, on)
const choose = async (what) => { await p.waitForSelector('dialog[open] select'); await p.evaluate((w) => { const s = document.querySelector('dialog[open] select'), o = [...s.options].find((x) => x.text === w); if (!o) throw new Error('not in the list: ' + w); Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value').set.call(s, o.value); s.dispatchEvent(new Event('change', { bubbles: true })) }, what); await press(p, 'Save'); await until(p, () => !document.querySelector('dialog[open]')) }
const type = (code, key, down, o = {}) => p.evaluate((code, key, down, o) => (document.activeElement ?? document.body).dispatchEvent(new KeyboardEvent(down ? 'keydown' : 'keyup', { code, key, bubbles: true, cancelable: true, ...o })), code, key, down, o)
const rows = () => p.evaluate(() => JSON.parse(localStorage.getItem('openregia-buttons') ?? '[]'))

// ---------------------------------------------------------------- a pedal that types F13
await press(p, 'Add a button'); check('it waits for the button', await says(p, 'Now press the button')); await type('F13', 'F13', true); await type('F13', 'F13', false); await choose('Microphone on while you hold it'); check('the pedal is in the list', await says(p, 'Key F13'), await rows())
await type('F13', 'F13', true); check('while the pedal is down the microphone is on', await micIs(true)); await type('F13', 'F13', false); check('and off when it comes up', await micIs(false))
await type('F13', 'F13', true); await type('F13', 'F13', false); await sleep(1.5); check('a quick touch does not leave it on', !(await mic()))
await p.focus('form input'); await type('F13', 'F13', true); check('it works even while writing', await micIs(true)); await p.evaluate(() => dispatchEvent(new Event('blur'))); check('and if the window goes away, it lets go', await micIs(false)); await p.evaluate(() => document.activeElement.blur())

// ---------------------------------------------------------------- a letter that the jingles have too
await press(p, 'Add a button'); await type('Digit1', '1', true); await choose('Microphone on or off'); await type('Digit1', '1', true); await type('Digit1', '1', true, { repeat: true }); await type('Digit1', '1', false); check('my choice comes before the keys of the desk', (await micIs(true)) && !(await p.evaluate(() => [...document.querySelectorAll('button[aria-pressed=true]')].some((b) => b.innerText.includes('T200')))))
await p.focus('form input'); await p.keyboard.type('1'); check('and in a field it only writes', (await p.evaluate(() => document.activeElement.value)) === '1' && (await mic())); await p.evaluate(() => document.activeElement.blur()); await type('Digit1', '1', true); await type('Digit1', '1', false); await micIs(false)
await press(p, 'Add a button'); await type('Escape', 'Escape', true); check('Escape gives up', await until(p, () => !document.body.innerText.includes('Now press the button')))

// ---------------------------------------------------------------- MIDI: a key with a light, and a fader
await press(p, 'Add a button'); await sleep(0.3); await p.evaluate(() => (midi(0x91, 36, 127), midi(0x81, 36, 0))); await choose('T200 jingle')
await p.evaluate(() => (midi(0x91, 36, 127), midi(0x81, 36, 0))); check('a MIDI key plays the jingle', await until(p, () => [...document.querySelectorAll('button[aria-pressed=true]')].some((b) => b.innerText.includes('T200')))); check('   and its light goes on', await until(p, () => String(window.lights.at(-1)) === '145,36,127'), await p.evaluate(() => lights))
await p.evaluate(() => midi(0x91, 36, 127)); check('   then off', await until(p, () => String(window.lights.at(-1)) === '145,36,0')); check('nothing is sent to what is not the controller', (await p.evaluate(() => window.piano.length)) === 0)
await press(p, 'Add a button'); await sleep(0.3); await p.evaluate(() => midi(0xb0, 7, 64)); await choose('Volume of Deck A'); await p.evaluate(() => midi(0xb0, 7, 32)); const vol = () => p.evaluate(() => +document.querySelector('input[aria-label="Volume of Deck A"]').value); await sleep(0.3); check('a fader of the controller moves the volume', Math.abs((await vol()) - 32 / 127) < 0.02, await vol()); await p.evaluate(() => midi(0xb0, 7, 127))

// ---------------------------------------------------------------- the Stream Deck
await press(p, 'Connect a Stream Deck'); check('the Stream Deck is on the page', await says(p, 'Fill the free keys for me')); const asked = await p.evaluate(() => window.asked.filters.map((f) => f.vendorId)); check('the browser is asked only for those of Elgato', asked.length > 10 && asked.every((x) => x === 0x0fd9), asked)
await press(p, 'Fill the free keys for me'); await sleep(1); const l = (await rows()).filter((x) => x.from.startsWith('deck:')); check('its keys are filled', l.length > 5 && l.length <= 15 && new Set(l.map((x) => x.does)).size === l.length, l)
const at = (does) => +l.find((x) => x.does === does).from.split(':')[2], C = at('mic:cough'), A = at('play:a'), cold = await p.evaluate((i) => face(i), A); check('a key has its picture', cold?.w === 72 && cold.h === 72 && cold.back[3] === 255 && cold.back[1] < 90, cold)
await p.evaluate(() => key(14, true)); check('a free key does nothing', !(await p.evaluate(() => document.querySelector('dialog[open]')))); await p.evaluate(() => key(14, false))
// a track on the deck, so that its key has something to do
const tone = sound('a.wav', 120, tones([400])), f = await p.$$('input[type=file][accept="audio/*"]'); await f[0].uploadFile(tone); await sleep(1)
await p.evaluate((i) => (key(i, true), key(i, false)), A); check('a key of it starts the deck', await until(p, () => [...document.querySelectorAll('section')].find((s) => s.querySelector('h2')?.innerText === 'Deck A')?.innerText.includes('Pause'))); await sleep(0.8)
const warm = await p.evaluate((i) => face(i), A); check('   and lights up, with a frame', warm.back[1] > cold.back[1] + 25 && warm.edge[0] > 200 && cold.edge[0] < 120, [cold, warm]); const n = warm.n; await sleep(3); check('   a picture is sent only when it changes', (await p.evaluate((i) => face(i), A)).n === n)
await type('Digit1', '1', true); await type('Digit1', '1', false); await micIs(true); await p.evaluate((i) => key(i, true), C); check('the microphone is silent while the key is down', await micIs(false)); await p.evaluate((i) => key(i, false), C); check('   and comes back', await micIs(true))
await press(p, `Stream Deck, key ${C + 1}: Microphone off while you hold it`); await p.waitForSelector('dialog[open] input'); await p.type('dialog[open] input:not([type=color])', 'Cough'); await press(p, '#2a7de1'); await press(p, 'Save'); await sleep(0.8); const blue = await p.evaluate((i) => face(i), C); check('a name and a color of my own', (await p.evaluate(() => !!document.querySelector('button[aria-label$=": Cough"]'))) && blue.back[2] > blue.back[0] + 60, blue)
await p.evaluate((i) => key(i, true), at('mic')); await sleep(0.3); await p.evaluate((i) => key(i, false), at('mic')); await micIs(false); await p.evaluate((i) => key(i, true), at('mic')); await micIs(true)
await p.evaluate(() => { const e = new Event('disconnect'); e.device = window.deck; navigator.hid.dispatchEvent(e) }); check('unplugged, it goes away from the page', await until(p, () => !document.body.innerText.includes('Touch a key here')))
await p.evaluate(() => { window.deck.opened = false; window.deck.out.length = 0; const e = new Event('connect'); e.device = window.deck; navigator.hid.dispatchEvent(e) }); check('plugged in again, it comes back with its pictures', (await says(p, 'Touch a key here')) && (await until(p, (i) => window.deck.out.some(([id, b]) => id === 2 && b[1] === i), A)))
await open(); check('the next time it is there by itself', await until(p, () => window.deck.opened && window.deck.out.filter(([id]) => id === 2).length > 10)); await type('F13', 'F13', true); check('and the buttons are remembered', await micIs(true)); await type('F13', 'F13', false)
await press(p, 'Disconnect'); check('disconnected, it has its own picture again', await until(p, () => !window.deck.opened && window.deck.out.at(-1)[0] === 'feature 3' && window.deck.out.at(-1)[1][0] === 2))
for (const x of await call('GET', S + '/studio/pads')) if (x.label.startsWith('T200')) await call('DELETE', `${S}/pads/${x.id}`)
await call('POST', S + '/media/batch', { do: 'delete', ids: [m.id] }); await done(br)
