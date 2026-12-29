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

const paint = (theme: Theme) => document.documentElement.classList.toggle('dark', theme === 'dark' || (theme === 'system' && media.matches))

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
