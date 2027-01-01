import { useEffect, useState } from 'react'
import type { CSSProperties } from 'react'
import type { Block, BlockKind, FontId, Look, Theme } from '@/lib/types'
import { asVars, inkOn, isColor, lch, readable, shades, toLch } from './color'
import type { CoverColors } from './cover'

export const LOOKS: Look[] = ['classic', 'dial', 'poster', 'cassette', 'sky', 'sleeve']

interface Font {
  name: string
  head: string
  body: string
  /** How headings are drawn with it. */
  axes?: string
  weight: number
  /** The narrowest and the widest it goes, for headings that fill a line. */
  stretch?: [number, number]
  load: () => Promise<unknown>
}
const plain = "system-ui, 'Segoe UI', sans-serif"
const archivo = `'Archivo Variable', ${plain}`
export const FONTS: Record<FontId, Font> = {
  archivo: { name: 'Archivo', head: archivo, body: archivo, axes: "'wdth' 118", weight: 800, stretch: [62, 125], load: async () => {} },
  saira: { name: 'Saira', head: `'Saira Variable', ${archivo}`, body: `'Saira Variable', ${archivo}`, axes: "'wdth' 82", weight: 600, stretch: [50, 125], load: () => import('@fontsource-variable/saira/standard.css') },
  anybody: { name: 'Anybody', head: `'Anybody Variable', ${archivo}`, body: archivo, axes: "'wdth' 112", weight: 800, stretch: [50, 150], load: () => import('@fontsource-variable/anybody/standard.css') },
  shantell: { name: 'Shantell Sans', head: `'Shantell Sans Variable', ${plain}`, body: `'Rethink Sans Variable', ${plain}`, weight: 700, load: () => Promise.all([import('@fontsource-variable/shantell-sans/wght.css'), import('@fontsource-variable/rethink-sans/wght.css')]) },
  forum: { name: 'Forum', head: `'Forum', 'Times New Roman', serif`, body: `'Mulish Variable', ${plain}`, weight: 400, load: () => Promise.all([import('@fontsource/forum/400.css'), import('@fontsource-variable/mulish/wght.css')]) },
  hanken: { name: 'Hanken Grotesk', head: `'Hanken Grotesk Variable', ${plain}`, body: `'Hanken Grotesk Variable', ${plain}`, weight: 800, load: () => import('@fontsource-variable/hanken-grotesk/wght.css') },
}

const CORNERS = { square: [0, 0], soft: [6, 10], round: [14, 26] } as const

interface LookInfo {
  font: FontId
  corners: keyof typeof CORNERS
  /** The colors of the page for an accent: light and dark. */
  pages: (accent: string) => [string, string]
  /** The color of its texts, when it is not simply dark or light. */
  ink?: (accent: string) => string
  /** What the player already shows: the page does not repeat it. */
  shows: BlockKind[]
}
/** The second color that goes with an accent: far enough to stand apart, for the poster. */
export const partner = (accent: string) => {
  const [, c, h] = toLch(accent)
  if (c < 0.04 || h < 150 || h > 330) return 264 // blue goes with every warm color
  return h > 280 ? 205 : (h + 130) % 360
}
export const INFO: Record<Look, LookInfo> = {
  classic: { font: 'archivo', corners: 'soft', pages: () => ['#edf1f0', '#0e1a1d'], shows: [] },
  dial: { font: 'saira', corners: 'square', pages: () => ['#cdd1ce', '#1c1f20'], shows: ['schedule'] },
  poster: { font: 'anybody', corners: 'round', pages: (a) => ['#ffffff', lch(0.2, 0.07, partner(a))], ink: (a) => lch(0.36, 0.17, partner(a)), shows: ['schedule'] },
  cassette: { font: 'shantell', corners: 'round', pages: (a) => cassettePages(a), shows: ['history', 'schedule'] },
  sky: { font: 'forum', corners: 'round', pages: () => ['#f6f0ee', '#17122b'], shows: [] },
  sleeve: { font: 'hanken', corners: 'soft', pages: (a) => coverPages(toLch(a)[2]), shows: ['history'] },
}
function cassettePages(a: string): [string, string] {
  const [, c, h] = toLch(a)
  return c < 0.04 ? ['#e6e4df', '#26262a'] : [lch(0.85, 0.155, h + 50), lch(0.255, 0.036, h + 175)]
}
const coverPages = (h: number): [string, string] => [lch(0.955, 0.016, h), lch(0.2, 0.032, h)]

/** The parts below the player that an official theme starts with. */
const all: [BlockKind, boolean][] = [
  ['events', false],
  ['schedule', false],
  ['about', false],
  ['history', true],
  ['requests', true],
  ['chart', false],
  ['messages', true],
  ['shows', false],
  ['podcasts', false],
  ['ondemand', false],
]
const block = (kind: BlockKind, half: boolean): Block => ({ id: kind, kind, half, title: '', text: '', image: '', link: '' })
export const startingBlocks = (look: Look, others: 'top' | 'bottom' = 'bottom'): Block[] => {
  const l = all.filter(([k]) => !INFO[look].shows.includes(k)).map(([k, half]) => block(k, half))
  return others === 'top' ? [block('others', false), ...l] : [...l, block('others', false)]
}
/** A theme that has just been made, equal to an official one. */
export const newTheme = (look: Look, name: string): Theme => ({ id: newID(), name, look, accent: '', page: '', font: '', corners: '', blocks: startingBlocks(look).map((b) => ({ ...b, id: newID() })) })
export const newID = () => Array.from(crypto.getRandomValues(new Uint8Array(10)), (n) => (n % 36).toString(36)).join('')

export interface Dressed {
  look: Look
  accent: string
  font: FontId
  blocks: Block[] | null // null: the standard ones of the look
  style: CSSProperties
  /** Its own page color, the same in light and dark. */
  fixed: boolean
  /** On screen now it is a dark page. */
  dark: boolean
  page: string
}
/** Everything a page needs to wear a theme: an official one by name, or one made by the station. */
export function dress(theme: Theme | Look | undefined, brand: string, night: boolean, cover?: CoverColors | null): Dressed {
  const own = typeof theme === 'object' ? theme : null
  const name = own?.look ?? (theme as Look)
  const look = LOOKS.includes(name) ? name : 'classic'
  const accent = isColor(own?.accent) ? own!.accent : look === 'sleeve' && cover ? cover.accent : isColor(brand) ? brand : '#e4572e'
  const info = INFO[look]
  const font = own?.font || info.font
  const f = FONTS[font]
  const [ctl, panel] = CORNERS[own?.corners || info.corners]
  const fixed = isColor(own?.page)
  const page = fixed ? own!.page : (look === 'sleeve' && cover ? coverPages(cover.hue) : info.pages(accent))[night ? 1 : 0]
  const dark = fixed ? inkOn(page) === '#ffffff' : night
  const colors = look === 'classic' && !fixed ? classic(accent, dark) : asVars(shades(page, accent, fixed || dark ? undefined : info.ink?.(accent)))
  return {
    look,
    accent,
    font,
    blocks: own?.blocks ?? null,
    fixed,
    dark,
    page,
    style: {
      ...(colors as CSSProperties),
      '--f-head': f.head,
      '--f-body': f.body,
      '--f-axes': f.axes ?? 'normal',
      '--f-weight': f.weight,
      '--r-ctl': ctl + 'px',
      '--r-panel': panel + 'px',
    } as CSSProperties,
  }
}

const brandVars = (a: string, dark: boolean) => ({
  '--c-brand': a,
  '--c-on-brand': inkOn(a),
  '--c-brand-soft': `color-mix(in srgb, ${a} 16%, var(--c-surface))`,
  '--c-brand-ink': dark ? readable(a, '#ffffff', '#1b3d42') : readable(a, '#000000', '#e1e8e7'),
})
/** The classic page keeps the neutral colors of OpenRegia. */
const classic = (a: string, dark: boolean) => ({
  ...(dark ? { '--c-bg': '#0e1a1d', '--c-surface': '#15262a', '--c-sunken': '#0b1518', '--c-line': '#2a4147', '--c-ink': '#e7efee', '--c-muted': '#9ab0b3' } : { '--c-bg': '#edf1f0', '--c-surface': '#ffffff', '--c-sunken': '#e1e8e7', '--c-line': '#ccd7d5', '--c-ink': '#14262b', '--c-muted': '#4d6368' }),
  ...brandVars(a, dark),
})
/** The color of a station where its theme does not matter: lists and players on other sites. */
export const colors = (accent: string | undefined, dark: boolean) => brandVars(isColor(accent) ? accent! : '#e4572e', dark) as CSSProperties

/** Downloads the letters of a theme. True once they are here, or if they do not arrive. */
export function useFont(font: FontId) {
  const [ready, setReady] = useState(font === 'archivo' ? font : '')
  useEffect(() => {
    let gone = false
    const done = () => !gone && setReady(font)
    FONTS[font].load().then(done, done)
    return () => void (gone = true)
  }, [font])
  return ready === font
}
/** The colors of the part around the player, when it is darker or stronger than the page. Everything inside follows. */
export const inside = (page: string, accent: string) => asVars(shades(page, accent)) as CSSProperties
