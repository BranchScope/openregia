// Where the cameras go in the live video. The host's browser puts everybody who is filmed in one picture, one next to
// the other, and says which part of it goes where: the server and the devices that draw the video cut the faces out.

/** x, y, width and height, each from 0 to 1. */
export type Rect = [number, number, number, number]
export interface Cut {
  src: Rect
  wide: Rect
  tall: Rect
}
export type Shape = 'wide' | 'tall'
/** full: the whole video. cover: in place of the cover. corner and free: with the rest of the video around them. */
export type Spot = 'full' | 'cover' | 'corner' | 'free'
export type Corner = 'tl' | 'tr' | 'bl' | 'br'
export type Form = 'wide' | 'square' | 'tall'
export interface Slot {
  x: number
  y: number
  w: number
}
export interface Plan {
  spot: Spot
  corner: Corner
  /** Of a face in a corner, as a part of the width of a horizontal video. */
  size: number
  form: Form
  free: Record<Shape, Slot[]>
}

/** The picture that leaves this browser. */
export const FILMED = { w: 1280, h: 720 }
const RATIO: Record<Form, number> = { wide: 16 / 9, square: 1, tall: 9 / 16 }
const VIDEO: Record<Shape, number> = { wide: 16 / 9, tall: 9 / 16 }

export const usual: Plan = { spot: 'full', corner: 'br', size: 0.26, form: 'wide', free: { wide: [], tall: [] } }

const KEY = 'openregia-cameras'
export function remembered(): Plan {
  try {
    const p = JSON.parse(localStorage.getItem(KEY) ?? '{}')
    return { ...usual, ...p, free: { ...usual.free, ...p.free } }
  } catch {
    return usual
  }
}
export function remember(p: Plan) {
  try {
    localStorage.setItem(KEY, JSON.stringify(p))
  } catch {
    /* private browsing */
  }
}

/** The place of face i out of n in the picture that leaves the browser. */
export function cell(i: number, n: number): Rect {
  const cols = n < 2 ? 1 : n === 2 || n === 4 ? 2 : 3
  const rows = Math.max(1, Math.ceil(n / cols))
  const gap = n > 1 ? 8 : 0
  const w = (FILMED.w - gap * (cols - 1)) / cols
  const h = (FILMED.h - gap * (rows - 1)) / rows
  return [((i % cols) * (w + gap)) / FILMED.w, (Math.floor(i / cols) * (h + gap)) / FILMED.h, w / FILMED.w, h / FILMED.h]
}

/** The largest part of an area with these proportions, from its middle. */
export function middle([x, y, w, h]: Rect, ratio: number, side = FILMED.w / FILMED.h): Rect {
  const k = ((w / h) * side) / ratio
  return k > 1 ? [x + (w - w / k) / 2, y, w / k, h] : [x, y + (h - h * k) / 2, w, h * k]
}

/** How tall a face is, compared with the video. */
export const tallness = (w: number, form: Form, shape: Shape) => (w * VIDEO[shape]) / RATIO[form]

/** A face stays inside the video. */
export function inside(s: Slot, form: Form, shape: Shape): Slot {
  const w = Math.min(Math.max(s.w, 0.08), 1, RATIO[form] / VIDEO[shape])
  return { w, x: Math.min(Math.max(s.x, 0), 1 - w), y: Math.min(Math.max(s.y, 0), 1 - tallness(w, form, shape)) }
}

function corners(p: Plan, n: number, shape: Shape): Slot[] {
  // the apps cover the top and the bottom of a vertical video with their own buttons
  const [mx, top, bottom, gap] = shape === 'wide' ? [0.035, 0.06, 0.06, 0.015] : [0.05, 0.12, 0.16, 0.03]
  const down = shape === 'wide' // one below the other, or side by side
  let w = shape === 'wide' ? p.size : Math.min(0.9, p.size * 1.6)
  const long = down ? tallness(w, p.form, shape) * n + gap * VIDEO.wide * (n - 1) : w * n + gap * (n - 1)
  const room = down ? 1 - top - bottom : 1 - 2 * mx
  if (long > room) w *= room / long
  const h = tallness(w, p.form, shape)
  if (h > 1 - top - bottom) w *= (1 - top - bottom) / h
  const tall = tallness(w, p.form, shape)
  return Array.from({ length: n }, (_, i) => {
    const x = p.corner[1] === 'l' ? mx : 1 - mx - w
    const y = p.corner[0] === 't' ? top : 1 - bottom - tall
    const by = down ? (tall + gap * VIDEO.wide) * i : (w + gap) * i
    return down ? { w, x, y: p.corner[0] === 't' ? y + by : y - by } : { w, y, x: p.corner[1] === 'l' ? x + by : x - by }
  })
}

const rect = (s: Slot, form: Form, shape: Shape): Rect => [s.x, s.y, s.w, tallness(s.w, form, shape)]

/** The parts of the cover, one for each face. */
function shares(n: number): Rect[] {
  const cols = Math.ceil(Math.sqrt(n))
  const rows = Math.ceil(n / cols)
  return Array.from({ length: n }, (_, i) => {
    const row = Math.floor(i / cols)
    const here = row === rows - 1 ? n - row * cols : cols
    return n === 2 ? [0, i / 2, 1, 1 / 2] : [(i % cols) / here, row / rows, 1 / here, 1 / rows]
  })
}

/** Where a face goes when it should be on the cover and there is none. The same as in backend/internal/video/cuts.go. */
export function noCover(shape: Shape): Rect {
  if (shape === 'wide') return [1 - 1 / 25 - 0.4 / VIDEO.wide, 1 - 1 / 14 - 0.4, 0.4 / VIDEO.wide, 0.4]
  return [1 - 1 / 18 - 0.4, 1 - 1 / 6 - 0.4 * VIDEO.tall, 0.4, 0.4 * VIDEO.tall]
}

/** The places of n faces in a video, as parts of it. None when they take all of it. */
export function places(p: Plan, n: number, shape: Shape, cover: Rect): Rect[] {
  if (p.spot === 'full') return []
  if (p.spot === 'cover') return shares(n).map(([x, y, w, h]) => [cover[0] + x * cover[2], cover[1] + y * cover[3], w * cover[2], h * cover[3]])
  const near = corners(p, n, shape)
  return near.map((s, i) => rect(inside((p.spot === 'free' && p.free[shape][i]) || s, p.form, shape), p.form, shape))
}

/** What the server is told: which part of the picture goes where. */
export function cuts(p: Plan, n: number): Cut[] {
  if (p.spot === 'full') return []
  if (p.spot === 'cover') return shares(n).map((r, i) => ({ src: middle(cell(i, n), r[2] / r[3]), wide: r, tall: r }))
  const [wide, tall] = [places(p, n, 'wide', [0, 0, 1, 1]), places(p, n, 'tall', [0, 0, 1, 1])]
  return wide.map((r, i) => ({ src: middle(cell(i, n), RATIO[p.form]), wide: r, tall: tall[i] }))
}
