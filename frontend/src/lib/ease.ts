import { useSyncExternalStore } from 'react'
import { lang } from './i18n'
import { enlarge } from './size'

/** What makes the pages easier to read. This browser keeps it, and the account of who manages a station too. */
export interface Ease {
  text: 100 | 125 | 150
  contrast: boolean
  font: '' | 'hyper' | 'dyslexic'
  still: boolean
}
export const USUAL: Ease = { text: 100, contrast: false, font: '', still: false }
const KEY = 'openregia-ease'

/** The typefaces, downloaded only by who chooses them, and the languages whose letters they do not have. */
export const TYPEFACES = {
  hyper: { name: 'Atkinson Hyperlegible', family: "'Atkinson Hyperlegible Next Variable'", lacks: ['ru', 'uk', 'ja', 'zh'], load: () => import('@fontsource-variable/atkinson-hyperlegible-next/wght.css') },
  dyslexic: { name: 'OpenDyslexic', family: "'OpenDyslexic'", lacks: ['ja', 'zh'], load: () => Promise.all([import('@fontsource/opendyslexic/400.css'), import('@fontsource/opendyslexic/700.css')]) },
} as const
export const typefaces = () => (Object.keys(TYPEFACES) as (keyof typeof TYPEFACES)[]).filter((k) => !(TYPEFACES[k].lacks as readonly string[]).includes(lang))

/** Whatever arrives from the browser or from the account, as it has to be. */
const clean = (x: Partial<Ease> | null | undefined): Ease => ({ text: x?.text === 125 || x?.text === 150 ? x.text : 100, contrast: !!x?.contrast, font: x?.font === 'hyper' || x?.font === 'dyslexic' ? x.font : '', still: !!x?.still })

function read(): Ease {
  try {
    return clean(JSON.parse(localStorage.getItem(KEY) ?? 'null'))
  } catch {
    return USUAL
  }
}

const watching = new Set<() => void>()
let now = read()

// The first paint is up to index.html, so that the page does not jump. The typeface comes after.
function paint() {
  const root = document.documentElement
  root.classList.toggle('contrast', now.contrast)
  root.classList.toggle('still', now.still)
  root.classList.toggle('larger', now.text > 100)
  enlarge(now.text / 100)
  const face = now.font && TYPEFACES[now.font]
  if (face) void face.load().then(() => now.font && TYPEFACES[now.font] === face && (root.style.setProperty('--f-easy', face.family), (root.dataset.type = now.font)), () => {})
  else {
    delete root.dataset.type
    root.style.removeProperty('--f-easy')
  }
  watching.forEach((f) => f())
}
export function applyEase(x: Partial<Ease>) {
  now = clean(x)
  try {
    if (JSON.stringify(now) === JSON.stringify(USUAL)) localStorage.removeItem(KEY)
    else localStorage.setItem(KEY, JSON.stringify(now))
  } catch {
    /* private browsing: it only lasts for this page */
  }
  paint()
}
export const useEase = () => useSyncExternalStore((f) => (watching.add(f), () => void watching.delete(f)), () => now)

/** How a page moves to a point: sliding, or at once for who wants nothing that moves. */
export const glide = (): ScrollBehavior => (now.still || matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth')

if (now.text !== 100 || now.font) paint()
