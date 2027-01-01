/** Colors of the public pages. The station picks one or two: everything else is worked out from those, and stays readable. */

export const isColor = (s?: string) => /^#[0-9a-f]{6}$/i.test(s ?? '')
const rgb = (hex: string) => {
  const n = parseInt(hex.slice(1), 16)
  return [n >> 16, (n >> 8) & 255, n & 255]
}
const hex = (c: number[]) => '#' + c.map((v) => Math.round(Math.max(0, Math.min(255, v))).toString(16).padStart(2, '0')).join('')
const linear = (c: number) => ((c /= 255) <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
export const luminance = (color: string) => {
  const [r, g, b] = rgb(color).map(linear)
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}
const contrast = (a: string, b: string) => {
  const [x, y] = [luminance(a), luminance(b)]
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}
export const mix = (a: string, b: string, k: number) => {
  const to = rgb(b)
  return hex(rgb(a).map((v, i) => v + (to[i] - v) * k))
}
/** Moves a color toward another one until it can be read on all the given backgrounds. */
export function readable(color: string, toward: string, ...on: string[]) {
  for (let i = 0; i <= 10; i++) {
    const c = mix(color, toward, i / 10)
    if (on.every((x) => contrast(c, x) >= 4.5)) return c
  }
  return toward
}
/** Black or white, whichever reads better on a color. */
export const inkOn = (color: string) => (contrast(color, '#ffffff') >= contrast(color, '#10181a') ? '#ffffff' : '#10181a')

const REDS = ['#e3170a', '#ff3b2f', '#c01006', '#ff6a5e', '#9c0a03', '#ff8f86', '#7d0803']
/** The red of the light on air that can be told from what is behind it. The server picks it the same way: backend/internal/video/scene.go. */
export const redOn = (back: string) => REDS.find((c) => contrast(c, back) >= 2.3) ?? [...REDS].sort((a, b) => contrast(b, back) - contrast(a, back))[0]

/** Lightness, strength and hue of a color (OKLCH: equal steps look equal to the eye). */
export function toLch(color: string): [number, number, number] {
  const [r, g, b] = rgb(color).map(linear)
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
  const A = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s
  const B = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s
  return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, Math.hypot(A, B), ((Math.atan2(B, A) * 180) / Math.PI + 360) % 360]
}
/** The other way around. A color no screen can show becomes less strong, not different. */
export function lch(L: number, C: number, H: number): string {
  const h = (H * Math.PI) / 180
  for (let c = C; ; c = Math.max(0, c - 0.006)) {
    const [A, B] = [c * Math.cos(h), c * Math.sin(h)]
    const l = (L + 0.3963377774 * A + 0.2158037573 * B) ** 3
    const m = (L - 0.1055613458 * A - 0.0638541728 * B) ** 3
    const s = (L - 0.0894841775 * A - 1.291485548 * B) ** 3
    const v = [4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s, -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s, -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s]
    if (c === 0 || v.every((x) => x > -0.0005 && x < 1.0005)) return hex(v.map((x) => 255 * ((x = Math.max(0, Math.min(1, x))) <= 0.0031308 ? 12.92 * x : 1.055 * x ** (1 / 2.4) - 0.055)))
  }
}

export interface Shades {
  bg: string
  surface: string
  sunken: string
  line: string
  ink: string
  muted: string
  brand: string
  'on-brand': string
  'brand-ink': string
  'brand-soft': string
}
/** A whole set of colors that fits a page color and an accent. */
export function shades(page: string, accent: string, text?: string): Shades {
  const [L, C, H] = toLch(page)
  const base = inkOn(page)
  const night = base === '#ffffff'
  const soft = lch(night ? 0.95 : 0.24, Math.min(C, 0.035), H)
  const ink = text ? readable(text, night ? '#ffffff' : '#000000', page) : contrast(soft, page) >= 7 ? soft : night ? '#ffffff' : '#0c1213'
  const lift = lch(Math.min(1, L + 0.055), C * 0.95, H)
  const surface = !night ? mix(page, '#ffffff', L > 0.93 ? 0.7 : 0.86) : contrast(ink, lift) >= 5 ? lift : lch(L - 0.06, C, H)
  const sunken = night ? lch(Math.max(0, L - 0.035), C, H) : mix(page, ink, 0.07)
  return {
    bg: page,
    surface,
    sunken,
    line: mix(page, ink, night ? 0.2 : 0.18),
    ink,
    muted: readable(mix(ink, page, 0.32), ink, page, surface, sunken),
    brand: accent,
    'on-brand': inkOn(accent),
    'brand-ink': readable(accent, night ? '#ffffff' : '#000000', page, surface),
    'brand-soft': mix(surface, accent, 0.18),
  }
}
/** As CSS variables. */
export const asVars = (s: Shades) => Object.fromEntries(Object.entries(s).map(([k, v]) => ['--c-' + k, v]))
