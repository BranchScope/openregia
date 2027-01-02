import { useSyncExternalStore } from 'react'
import { inPanel } from './where'

/** How big the control panel is on this device, in percent. Every size in it is in rem, so it grows with the text of the page. */
export const SIZES = [80, 90, 100, 110, 120, 130, 140, 150, 175, 200]
const KEY = 'openregia-size'

/** Big screens stand farther away and have room to spare. */
export const usualSize = () => (screen.width >= 2200 ? 130 : screen.width >= 1700 ? 120 : screen.width >= 1100 ? 110 : 100)

/** The size chosen here: 0 when it follows the screen. */
function readSize() {
  try {
    const n = Number(localStorage.getItem(KEY))
    return SIZES.includes(n) ? n : 0
  } catch {
    return 0 // private browsing
  }
}

const watching = new Set<() => void>()
let chosen = readSize()
let scale = 1
let larger = 1
/** The public pages have their own looks: only who asks for larger letters changes their size. */
export function paintSize() {
  const now = (inPanel() ? (chosen || usualSize()) / 100 : 1) * larger
  document.documentElement.style.fontSize = now === 1 ? '' : `${now * 100}%`
  scale = now
  watching.forEach((f) => f())
}
/** For who asked for larger letters: see ease.ts. */
export function enlarge(n: number) {
  larger = n
  paintSize()
}
export function applySize(n: number) {
  chosen = n
  try {
    if (n) localStorage.setItem(KEY, String(n))
    else localStorage.removeItem(KEY)
  } catch {
    /* private browsing: it only lasts for this page */
  }
  paintSize()
}

const watch = (f: () => void) => (watching.add(f), () => void watching.delete(f))
/** For what is drawn in pixels: 1.2 at 120%. */
export const useScale = () => useSyncExternalStore(watch, () => scale)
/** The choice, 0 when automatic. */
export const useSize = () => useSyncExternalStore(watch, () => chosen)
