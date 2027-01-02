import { useSyncExternalStore } from 'react'
import { t } from './i18n'
import { keyName } from './acts'
import { connectMidi, lightMidi, midiSupported, midiWanted, onMidi } from './midi'
import { ELGATO, STRIP, bmp, bright, logo, models, onKey, onStrip, read } from './streamdeck'
import type { Model, Packet } from './streamdeck'
import { inkOn } from '@/public/color'

// "Your buttons": a key of a MIDI controller, of the keyboard, of a pedal or of a Stream Deck, and what it does on the desk. They
// are kept in this browser, because the things they belong to are plugged in here.
//   from   midi:292   key:F13   key:Shift+KeyB   deck:classic:3   deck:plus:turn:1   deck:plus:push:1

export interface Mine {
  from: string
  does: string
  /** On the key of a Stream Deck. Empty: those of what it does. */
  name?: string
  color?: string
}
/** Something that a button can do on the desk. */
export interface Doing {
  id: string
  group: string
  name: string
  color: string
  /** It is happening now: its key lights up. undefined: there is nothing to light. */
  on?: boolean
  /** A key does nothing now. */
  off?: boolean
  /** For a knob or a fader: where it is, from 0 to 1. */
  value?: number
  /** value: where the knob is now. turns: by how many clicks a dial without ends was turned. */
  run: (down: boolean, value?: number, turns?: number) => void
}

const KEY = 'openregia-buttons'
const DECK = 'openregia-streamdeck'
interface State {
  list: Mine[]
  /** The next key that is pressed is told to the page, and does nothing else. */
  learns: boolean
  decks: Deck[]
}
let now: State = { list: load(), learns: false, decks: [] }
const subs = new Set<() => void>()
let doings = new Map<string, Doing>()
let taught = (_from: string) => {}
const held = new Map<string, Doing>() // with what each one was doing when it went down
const lit = new Map<string, boolean>() // on the controllers

function load(): Mine[] {
  try {
    const l = JSON.parse(localStorage.getItem(KEY) ?? '[]')
    return Array.isArray(l) ? l.filter((x) => typeof x?.from === 'string' && typeof x?.does === 'string') : []
  } catch {
    return []
  }
}
const set = (v: Partial<State>) => {
  now = { ...now, ...v }
  subs.forEach((f) => f())
}
export const useMine = () =>
  useSyncExternalStore(
    (f) => (subs.add(f), () => void subs.delete(f)),
    () => now,
  )
export const buttons = {
  get now() {
    return now
  },
  learn: (f: (from: string) => void) => {
    taught = f
    set({ learns: true })
    if (midiSupported()) void connectMidi().catch(() => undefined) // without it the keyboard still works
  },
  stop: () => set({ learns: false }),
  /** One of them, in place of what it did before. Without does it is free again. */
  put: (...l: Mine[]) => {
    const list = [...now.list.filter((x) => !l.some((y) => y.from === x.from)), ...l.filter((x) => x.does)]
    localStorage.setItem(KEY, JSON.stringify(list))
    for (const x of l) if (x.from.startsWith('midi:') && lit.delete(x.from)) lightMidi(+x.from.slice(5), false)
    set({ list })
  },
  /** What the desk can do now. It changes at every turn of the page. */
  know: (l: Doing[]) => {
    doings = new Map(l.map((x) => [x.id, x]))
    light()
  },
  get doings() {
    return doings
  },
}

/** Whether a key is ours. down is false when it goes up. */
function hear(from: string, down: boolean, value?: number, turns?: number): boolean {
  if (now.learns) {
    if (!down || document.querySelector('dialog[open]')) return true
    set({ learns: false })
    taught(from)
    return true
  }
  const was = held.get(from)
  if (!down && was) {
    held.delete(from)
    was.run(false, value)
    return true
  }
  const d = doings.get(now.list.find((x) => x.from === from)?.does ?? '')
  if (!d) return false
  if (document.querySelector('dialog[open]')) return true
  if (value !== undefined && d.value !== undefined) d.run(true, value)
  else if (turns !== undefined) d.run(true, undefined, turns)
  else if (down && !was) {
    held.set(from, d)
    d.run(true)
  }
  return true
}
/** A key that nobody will see going up any more. */
const letGo = (which = '') => {
  for (const [from, d] of [...held]) if (from.startsWith(which)) (held.delete(from), d.run(false))
}

// ---------------------------------------------------------------- the keyboard, and the pedals that type a key

const typing = () => {
  const el = document.activeElement as HTMLElement | null
  return !!el && (el.isContentEditable || el.matches('textarea, select, input:not([type=range]):not([type=checkbox]):not([type=radio])'))
}
const ALONE = /^(Control|Shift|Alt|Meta|OS|Fn|CapsLock|Tab|Escape|Dead|Process)/
function typed(e: KeyboardEvent) {
  if (!listening || (e.type === 'keydown' && ALONE.test(e.key))) return
  const from = 'key:' + (e.ctrlKey ? 'Ctrl+' : '') + (e.altKey ? 'Alt+' : '') + (e.metaKey ? 'Meta+' : '') + (e.shiftKey ? 'Shift+' : '') + e.code
  if (e.type === 'keyup') { // the other keys may have gone up first
    for (const f of held.keys()) if (f.startsWith('key:') && f.split(/[:+]/).pop() === e.code) hear(f, false)
    return
  }
  // A pedal is often F13 or more: no field takes those for writing.
  if (typing() && !/^F\d+$/.test(e.code)) return
  if (now.learns ? document.querySelector('dialog[open]') || (/^(Enter|Space|NumpadEnter)$/.test(e.code) && document.activeElement?.matches('button, a')) : !now.list.some((x) => x.from === from)) return
  e.preventDefault()
  e.stopImmediatePropagation()
  if (!e.repeat) hear(from, true)
}
let listening = 0
if (typeof window !== 'undefined') { // from the beginning, so that a key chosen here comes before the ones the desk has of its own
  addEventListener('keydown', typed, true)
  addEventListener('keyup', typed, true)
  addEventListener('blur', () => letGo('key:'))
}

// ---------------------------------------------------------------- the Stream Deck

interface Hid {
  productId: number
  opened: boolean
  open(): Promise<void>
  close(): Promise<void>
  sendReport(id: number, data: BufferSource): Promise<void>
  sendFeatureReport(id: number, data: BufferSource): Promise<void>
  oninputreport: ((e: { data: DataView }) => void) | null
}
const hid = () => (navigator as any).hid as (EventTarget & { getDevices(): Promise<Hid[]>; requestDevice(o: object): Promise<Hid[]> }) | undefined
export const deckSupported = () => !!hid()

export class Deck {
  private shown = new Map<string, string>()
  private line = Promise.resolve()
  private was = { keys: [] as boolean[], dials: [] as boolean[] }
  constructor(
    readonly dev: Hid,
    readonly m: Model,
  ) {
    dev.oninputreport = ({ data }) => {
      const h = read(m, new Uint8Array(data.buffer, data.byteOffset, data.byteLength))
      const tell = (kind: 'keys' | 'dials', say: string) => {
        h[kind]?.forEach((on, i) => on !== !!this.was[kind][i] && hear(`deck:${m.kind}:${say}${i}`, on))
        if (h[kind]) this.was[kind] = h[kind]
      }
      tell('keys', '')
      tell('dials', 'push:')
      h.turns?.forEach((n, i) => n && hear(`deck:${m.kind}:turn:${i}`, true, undefined, n))
    }
    this.send(bright(m, 80), true)
  }
  private send(p: Packet, feature = false) {
    this.line = this.line.then(() => (feature ? this.dev.sendFeatureReport(p.report, p.data) : this.dev.sendReport(p.report, p.data))).catch(() => undefined)
  }
  /** Draws the keys that are not as they should be. */
  show(list: Mine[]) {
    const { m } = this
    if (!m.size) return
    for (let i = 0; i < m.across * m.down; i++) this.draw(`${i}`, look(list, `deck:${m.kind}:${i}`), m.size, m.size, (b) => onKey(m, i, b))
    const wide = STRIP.wide / (m.dials || 1)
    for (let i = 0; i < m.dials; i++) this.draw(`turn:${i}`, look(list, `deck:${m.kind}:turn:${i}`) ?? look(list, `deck:${m.kind}:push:${i}`), wide, STRIP.high, (b) => onStrip(i * wide, wide, b))
  }
  private draw(key: string, l: Look | undefined, w: number, h: number, packets: (b: Uint8Array) => Packet[]) {
    const as = JSON.stringify(l ?? null)
    if (this.shown.get(key) === as) return
    this.shown.set(key, as)
    const { m } = this
    this.line = this.line
      .then(async () => {
        if (this.shown.get(key) !== as) return // it has changed again in the meantime
        const c = Object.assign(document.createElement('canvas'), { width: w, height: h })
        const x = c.getContext('2d', { willReadFrequently: !m.jpeg })!
        if (m.jpeg && m.turn === 'flip') x.setTransform(-1, 0, 0, -1, w, h)
        paint(x, w, h, l)
        const b = m.jpeg ? new Uint8Array(await (await new Promise<Blob>((ok, no) => c.toBlob((b) => (b ? ok(b) : no()), 'image/jpeg', 0.92))).arrayBuffer()) : bmp(m, x.getImageData(0, 0, w, h).data)
        for (const p of packets(b)) await this.dev.sendReport(p.report, p.data)
      })
      .catch(() => void this.shown.delete(key))
  }
  /** What a page that closes leaves on it. */
  async close(there = true) {
    this.dev.oninputreport = null
    letGo(`deck:${this.m.kind}:`)
    if (!there) return
    this.send(logo(this.m), true)
    await this.line
    await this.dev.close().catch(() => undefined)
  }
}
interface Look {
  name: string
  color: string
  on?: boolean
  value?: number
}
function look(list: Mine[], from: string): Look | undefined {
  const x = list.find((y) => y.from === from)
  if (!x) return
  const d = doings.get(x.does)
  return { name: x.name || d?.name || '', color: x.color || d?.color || '#5b6472', on: d?.on, value: d?.value === undefined ? undefined : Math.round(d.value * 20) / 20 }
}
/** A key is its color, dark while what it does is not happening, and bright with a frame while it is. */
function paint(x: CanvasRenderingContext2D, w: number, h: number, l?: Look) {
  x.fillStyle = '#000'
  x.fillRect(0, 0, w, h)
  if (!l) return
  const dark = l.on === false || l.value !== undefined
  x.fillStyle = l.color
  x.globalAlpha = dark ? 0.35 : 1
  x.fillRect(0, 0, w, h)
  x.globalAlpha = 1
  if (l.value !== undefined) (x.fillStyle = l.color), x.fillRect(0, h * 0.86, w * l.value, h * 0.14)
  if (l.on) {
    x.strokeStyle = inkOn(l.color)
    x.lineWidth = h / 12
    x.strokeRect(x.lineWidth / 2, x.lineWidth / 2, w - x.lineWidth, h - x.lineWidth)
  }
  x.fillStyle = dark ? '#fff' : inkOn(l.color)
  x.textAlign = 'center'
  x.textBaseline = 'middle'
  // The largest letters with which the whole name fits, in three lines at most.
  const words = l.name.split(/\s+/)
  for (let size = Math.round(h * 0.26); ; size--) {
    x.font = `700 ${size}px system-ui, sans-serif`
    const lines: string[] = []
    for (const word of words) {
      const more = lines.length ? `${lines.at(-1)} ${word}` : word
      if (lines.length && x.measureText(more).width <= w * 0.84) lines[lines.length - 1] = more
      else lines.push(word)
    }
    if (size > h * 0.13 && (lines.length * size * 1.1 > h * 0.76 || lines.some((s) => x.measureText(s).width > w * 0.84))) continue
    lines.forEach((s, i) => x.fillText(s, w / 2, h / 2 + (i - (lines.length - 1) / 2) * size * 1.1, w * 0.9))
    return
  }
}

async function plug(dev: Hid) {
  const m = models[dev.productId]
  if (!m || now.decks.some((d) => d.dev === dev)) return
  if (!dev.opened) await dev.open()
  set({ decks: [...now.decks, new Deck(dev, m)] })
  light()
}
/** Asks which one: the browser shows those that are plugged in. */
export async function addDeck() {
  const l = await hid()!.requestDevice({ filters: Object.keys(models).map((id) => ({ vendorId: ELGATO, productId: +id })) })
  for (const d of l) await plug(d)
  if (l.length) localStorage.setItem(DECK, '1')
  return l.length
}
export async function dropDeck(d: Deck) {
  set({ decks: now.decks.filter((x) => x !== d) })
  if (!now.decks.length) localStorage.removeItem(DECK)
  await d.close()
}

/** The lights of the controllers follow what is on. */
function light() {
  for (const d of now.decks) d.show(now.list)
  for (const x of now.list) {
    const on = x.from.startsWith('midi:') ? doings.get(x.does)?.on : undefined
    if (on === undefined || lit.get(x.from) === on) continue
    lit.set(x.from, on)
    lightMidi(+x.from.slice(5), on)
  }
}
subs.add(light)

/** Listens for as long as the desk is there. */
export function hearButtons() {
  listening++
  if (midiWanted()) void connectMidi().catch(() => undefined)
  const off = onMidi((key, down, channel, value) => hear(`midi:${channel * 256 + key}`, down, key > 128 ? value : undefined), true)
  const h = hid()
  const here = (e: any) => localStorage.getItem(DECK) && void plug(e.device).catch(() => undefined)
  const gone = (e: any) => {
    const d = now.decks.find((x) => x.dev === e.device)
    if (!d) return
    set({ decks: now.decks.filter((x) => x !== d) })
    void d.close(false)
  }
  if (h) {
    if (localStorage.getItem(DECK)) void h.getDevices().then((l) => l.forEach((device) => here({ device })))
    h.addEventListener('connect', here)
    h.addEventListener('disconnect', gone)
  }
  const leave = () => now.decks.forEach((d) => void d.close())
  addEventListener('pagehide', leave)
  return () => {
    listening--
    off()
    letGo()
    lit.clear()
    removeEventListener('pagehide', leave)
    h?.removeEventListener('connect', here)
    h?.removeEventListener('disconnect', gone)
    leave()
    set({ decks: [], learns: false })
  }
}

/** The name of a button, as it is written on it or beside it. */
export function called(from: string) {
  const [kind, a, b, c] = from.split(':')
  if (kind === 'midi') return t('midi_key_n', { n: keyName(+a) })
  if (kind === 'key') return t('key_n_of_the_keyboard', { n: a.replace(/(Key|Digit)(?=.$)/, '').replace('Numpad', t('numeric_pad') + ' ') })
  const name = Object.values(models).find((m) => m.kind === a)?.name ?? a
  if (b === 'turn') return t('name_dial_n', { name, n: +c + 1 })
  if (b === 'push') return t('name_dial_n_pressed', { name, n: +c + 1 })
  return a === 'pedal' ? `${name}, ${[t('left_pedal'), t('middle_pedal'), t('right_pedal')][+b]}` : t('name_key_n', { name, n: +b + 1 })
}
export const isKnob = (from: string) => /:turn:/.test(from) || (from.startsWith('midi:') && (+from.slice(5) % 256 || 256) > 128)
