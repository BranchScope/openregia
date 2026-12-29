import { createContext, useContext, useSyncExternalStore } from 'react'

export type Theme = 'system' | 'light' | 'dark'

const KEY = 'openregia-theme'
const media = matchMedia('(prefers-color-scheme: dark)')

/** The theme chosen on this device: "system" follows the computer or the phone. Players embedded in other sites may impose one with ?theme=. */
export function readTheme(): Theme {
  let v = location.pathname.endsWith('/embed') ? new URLSearchParams(location.search).get('theme') : null
  try {
    v ??= localStorage.getItem(KEY)
  } catch {
    /* private browsing */
  }
  return v === 'light' || v === 'dark' ? v : 'system'
}

const watching = new Set<() => void>()
function paint(theme: Theme) {
  document.documentElement.classList.toggle('dark', theme === 'dark' || (theme === 'system' && media.matches))
  watching.forEach((f) => f())
}

/** A part of the screen that is light or dark on its own, such as the page inside the theme editor. */
export const Shade = createContext<boolean | null>(null)
/** What is on screen now, whoever decided it. */
export const useDark = () => {
  const dark = useSyncExternalStore(
    (f) => (watching.add(f), () => void watching.delete(f)),
    () => document.documentElement.classList.contains('dark'),
  )
  return useContext(Shade) ?? dark
}

export function applyTheme(theme: Theme) {
  try {
    if (theme === 'system') localStorage.removeItem(KEY)
    else localStorage.setItem(KEY, theme)
  } catch {
    /* private browsing: it only lasts for this page */
  }
  paint(theme)
}

// The first paint is up to index.html, so that the page does not flash.
media.addEventListener('change', () => paint(readTheme()))
