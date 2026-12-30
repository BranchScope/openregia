import './index.css'
import { ahead } from './lib/ahead'
import { allTexts, loadLanguage } from './lib/i18n'
import { inPanel } from './lib/where'

// After an update, a tab left open asks for pieces of the old version: it reloads itself, once.
addEventListener('vite:preloadError', (e) => {
  if (ahead.on) return
  const last = Number(sessionStorage.getItem('openregia-reload') ?? 0)
  if (Date.now() - last < 30_000) return
  sessionStorage.setItem('openregia-reload', String(Date.now()))
  e.preventDefault()
  location.reload()
})

// First the language, then everything else, so t() also works in module constants.
const ready = loadLanguage()
if (inPanel()) void allTexts() // together with the others: they are needed right away
void ready.then(() => import('./start'))
