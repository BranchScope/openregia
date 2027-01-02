import type { Poster } from './story-scenes'

export type Shape = 'tall' | 'square'
export const SIZE: Record<Shape, [number, number]> = { tall: [1080, 1920], square: [1080, 1080] }

/** Draws the picture to share, in this browser: what it says goes nowhere until somebody shares it. */
export async function draw(p: Poster, shape: Shape, look: { back: string; ink: string; font: string }, foot: string): Promise<Blob> {
  const [w, h] = SIZE[shape]
  const c = Object.assign(document.createElement('canvas'), { width: w, height: h })
  const g = c.getContext('2d')!
  const family = look.font || 'system-ui, sans-serif'
  await Promise.all([500, 800].map((n) => document.fonts.load(`${n} 80px ${family}`))).catch(() => undefined)
  const s = shape === 'tall' ? 1 : 0.62
  const edge = 84
  const room = w - edge * 2
  g.fillStyle = look.back
  g.fillRect(0, 0, w, h)
  g.fillStyle = look.ink
  g.textBaseline = 'alphabetic'
  /** One line, as large as it can be. What does not fit even when it is small ends with dots. */
  const line = (text: string, size: number, weight: number, x: number, y: number, width: number, faint = false) => {
    let n = size
    const set = () => void (g.font = `${weight} ${n}px ${family}`)
    for (set(); n > size * 0.5 && g.measureText(text).width > width; set()) n -= 2
    let shown = text
    while (shown.length > 1 && g.measureText(shown).width > width) shown = shown.replace(/…?$/, '').slice(0, -1).trimEnd() + '…'
    g.globalAlpha = faint ? 0.78 : 1
    g.fillText(shown, x, y)
    g.globalAlpha = 1
  }
  let y = edge + 46 * s
  line(p.name, 54 * s, 800, edge, y, room)
  y += 250 * s
  line(p.title, 260 * s, 800, edge - 6, y, room)
  y += 70 * s
  const numbers = p.numbers.slice(0, shape === 'tall' ? 3 : 2)
  const side = shape === 'square' ? (room - 40) / 2 : room // in the square they stand side by side
  numbers.forEach((n, i) => {
    const x = shape === 'square' ? edge + i * (side + 40) : edge
    if (shape === 'tall' || !i) y += 130 * s
    line(n.big, 130 * s, 800, x, y, side)
    line(n.small, 46 * s, 500, x, y + 58 * s, side, true)
    if (shape === 'tall') y += 88 * s
  })
  if (shape === 'square') y += 88 * s
  const end = h - edge - 50 * s
  if (p.list) {
    y += 90 * s
    line(p.list.title, 46 * s, 800, edge, y, room)
    for (const [i, r] of p.list.rows.slice(0, 5).entries()) {
      if (y + 78 * s > end - 40 * s) break
      y += 78 * s
      line(String(i + 1), 50 * s, 800, edge, y, 60 * s, true)
      line(r, 50 * s, 500, edge + 74 * s, y, room - 74 * s)
    }
  }
  line(foot, 40 * s, 500, edge, h - edge, room, true)
  return new Promise((ok, no) => c.toBlob((b) => (b ? ok(b) : no(new Error('no picture'))), 'image/png'))
}
