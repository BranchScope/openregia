export type Theme = 'system' | 'light' | 'dark'
const media = matchMedia('(prefers-color-scheme: dark)')
const read = (): Theme => (localStorage.getItem('openregia-theme') as Theme) || 'system'
export function applyTheme(t: Theme = read()) {
  if (t === 'system') localStorage.removeItem('openregia-theme')
  else localStorage.setItem('openregia-theme', t)
  document.documentElement.classList.toggle('dark', t === 'dark' || (t === 'system' && media.matches))
}
media.addEventListener('change', () => applyTheme())
