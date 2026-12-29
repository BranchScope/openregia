import './index.css'
import { loadLanguage } from './lib/i18n'

// After an update, a tab left open asks for pieces of the old version: it reloads itself, once.
addEventListener('vite:preloadError', (e) => {
  const last = Number(sessionStorage.getItem('openregia-reload') ?? 0)
  if (Date.now() - last < 30_000) return
  sessionStorage.setItem('openregia-reload', String(Date.now()))
  e.preventDefault()
  location.reload()
})

// First the language, then everything else, so t() also works in module constants.
void loadLanguage().then(() => import('./start'))
