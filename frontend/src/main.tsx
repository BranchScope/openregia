import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { App } from './app'
import './index.css'
import { ApiError } from './lib/api'
import { Overlays } from './ui'

const qc = new QueryClient({
  defaultOptions: { queries: { staleTime: 5_000, retry: (n, e) => n < 2 && !(e instanceof ApiError && e.status >= 400 && e.status < 500) } },
})
// Sessione scaduta mentre si lavora: si torna all'accesso e poi alla stessa pagina.
qc.getQueryCache().subscribe((ev) => {
  const e = ev.query.state.error
  if (ev.type === 'updated' && ev.action.type === 'error' && e instanceof ApiError && e.status === 401 && e.code === 'login' && ev.query.queryKey[0] !== 'me') void qc.invalidateQueries({ queryKey: ['me'] })
})

// Dopo un aggiornamento una scheda rimasta aperta cerca pezzi della versione vecchia: si ricarica da sola, una volta.
addEventListener('vite:preloadError', (e) => {
  const last = Number(sessionStorage.getItem('openregia-reload') ?? 0)
  if (Date.now() - last < 30_000) return
  sessionStorage.setItem('openregia-reload', String(Date.now()))
  e.preventDefault()
  location.reload()
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={qc}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
      <Overlays />
    </QueryClientProvider>
  </StrictMode>,
)
