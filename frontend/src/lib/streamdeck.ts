// The messages of a Stream Deck, from the description that Elgato publishes (docs.elgato.com/streamdeck/hid). Here there are only
// bytes: from what it sends to what was pressed, and from a picture to the packets that put it on a key. buttons.ts talks with it.
// A browser keeps the number of a report apart from its bytes, so every offset here is one less than in that description.

export interface Model {
  kind: string // keys keep their place when a deck is changed for another one of the same kind
  name: string
  across: number
  down: number
  /** The side of the picture of a key. 0: it has no pictures. */
  size: number
  jpeg: boolean
  /** How the picture is laid on the screen. flip: both ways. swap: the lines become columns. */
  turn: '' | 'flip' | 'swap'
  talk: 'old' | 'mini' | 'new'
  dials: number
}
const classic: Model = { kind: 'classic', name: 'Stream Deck', across: 5, down: 3, size: 72, jpeg: true, turn: 'flip', talk: 'new', dials: 0 }
const mini: Model = { ...classic, kind: 'mini', name: 'Stream Deck Mini', across: 3, down: 2, size: 80, jpeg: false, turn: 'swap', talk: 'mini' }
const xl: Model = { ...classic, kind: 'xl', name: 'Stream Deck XL', across: 8, down: 4, size: 96 }
export const ELGATO = 0x0fd9
export const models: Record<number, Model> = {
  0x0060: { ...classic, jpeg: false, talk: 'old' },
  0x006d: classic,
  0x0080: classic,
  0x00a5: classic,
  0x00b9: classic,
  0x0063: mini,
  0x0090: mini,
  0x00b3: mini,
  0x00b8: mini,
  0x006c: xl,
  0x008f: xl,
  0x00ba: xl,
  0x0084: { ...classic, kind: 'plus', name: 'Stream Deck +', across: 4, down: 2, size: 120, turn: '', dials: 4 },
  0x0086: { ...classic, kind: 'pedal', name: 'Stream Deck Pedal', across: 3, down: 1, size: 0, turn: '' },
}
/** The wide screen over the dials. */
export const STRIP = { wide: 800, high: 100 }

/** What one message says. keys and dials: all of them, pressed or not. turns: by how many clicks, to the right or to the left. */
export interface Heard {
  keys?: boolean[]
  dials?: boolean[]
  turns?: number[]
}
export function read(m: Model, b: Uint8Array): Heard {
  const n = m.across * m.down
  const bits = (from: number, n: number) => Array.from({ length: n }, (_, i) => b[from + i] === 1)
  if (m.talk === 'mini') return { keys: bits(0, n) }
  if (m.talk === 'old') {
    const l = bits(0, n)
    return { keys: l.map((_, i) => l[mirrored(m, i)]) }
  }
  if (b[0] === 0) return { keys: bits(3, n) }
  if (b[0] === 3 && m.dials) return b[3] === 1 ? { turns: Array.from({ length: m.dials }, (_, i) => (b[4 + i] << 24) >> 24) } : { dials: bits(4, m.dials) }
  return {} // a finger on the wide screen
}
/** The first model counts its keys from the right. */
const mirrored = (m: Model, i: number) => i - (i % m.across) + (m.across - 1 - (i % m.across))

/** One message for the deck. */
export interface Packet {
  report: number
  data: Uint8Array<ArrayBuffer>
}
const packet = (size: number, head: number[], body: Uint8Array) => {
  const data = new Uint8Array(size)
  data.set(head)
  data.set(body, head.length)
  return { report: 2, data }
}
const two = (n: number) => [n & 255, n >> 8]
function cut(b: Uint8Array, most: number, f: (body: Uint8Array, i: number, last: number) => Packet) {
  const n = Math.max(1, Math.ceil(b.length / most))
  return Array.from({ length: n }, (_, i) => f(b.subarray(i * most, (i + 1) * most), i, i === n - 1 ? 1 : 0))
}
/** The packets that put a picture on a key. It is a JPEG or a BMP, already turned as this model wants it. */
export function onKey(m: Model, key: number, picture: Uint8Array): Packet[] {
  if (!m.size) return []
  if (m.talk === 'new') return cut(picture, 1016, (b, i, last) => packet(1023, [7, key, last, ...two(b.length), ...two(i)], b))
  const [size, most, k] = m.talk === 'old' ? [8190, Math.ceil(picture.length / 2), mirrored(m, key)] : [1023, 1008, key]
  return cut(picture, most, (b, i, last) => packet(size, [1, m.talk === 'old' ? i + 1 : i, 0, last, k + 1, ...Array(10).fill(0)], b))
}
/** The packets that put a JPEG on a part of the wide screen. */
export const onStrip = (x: number, wide: number, picture: Uint8Array): Packet[] => cut(picture, 1008, (b, i, last) => packet(1023, [12, ...two(x), 0, 0, ...two(wide), ...two(STRIP.high), last, ...two(i), ...two(b.length), 0], b))

/** How bright it is, from 0 to 100. These go out as feature reports. */
export const bright = (m: Model, v: number): Packet => (m.talk === 'new' ? feature(3, 31, [8, v]) : feature(5, 16, [0x55, 0xaa, 0xd1, 1, v]))
/** Its own picture again, for when this page goes away. */
export const logo = (m: Model): Packet => (m.talk === 'new' ? feature(3, 31, [2]) : feature(11, 16, [0x63]))
function feature(report: number, size: number, b: number[]): Packet {
  const data = new Uint8Array(size)
  data.set(b)
  return { report, data }
}

/** A picture, 4 bytes for each dot, as a BMP laid as the model wants it. */
export function bmp(m: Model, rgba: Uint8Array | Uint8ClampedArray) {
  const n = m.size
  const line = Math.ceil((n * 3) / 4) * 4
  const out = new Uint8Array(54 + line * n)
  const v = new DataView(out.buffer)
  out.set([0x42, 0x4d])
  for (const [at, x] of [[2, out.length], [10, 54], [14, 40], [18, n], [22, n], [34, line * n], [38, 2835], [42, 2835]]) v.setUint32(at, x, true)
  v.setUint16(26, 1, true)
  v.setUint16(28, 24, true)
  for (let y = 0; y < n; y++)
    for (let x = 0; x < n; x++) {
      // A BMP begins with its last line: that alone turns the picture upside down.
      const up = n - 1 - y
      const [sx, sy] = m.turn === 'swap' ? [up, x] : m.turn === 'flip' ? [n - 1 - x, y] : [x, up]
      const from = (sy * n + sx) * 4
      const to = 54 + y * line + x * 3
      out[to] = rgba[from + 2]
      out[to + 1] = rgba[from + 1]
      out[to + 2] = rgba[from]
    }
  return out
}
