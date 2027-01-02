import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { App, bring } from './app'
import { ApiError } from './lib/api'
import { undone } from './lib/undo'
import './lib/back'
import { inPanel } from './lib/where'
import { Overlays } from './ui'
import { AwayLine } from './ui/away'

const qc = new QueryClient({
  defaultOptions: { queries: { staleTime: 5_000, retry: (n, e) => n < 2 && !(e instanceof ApiError && e.status >= 400 && e.status < 500) } },
})
// Session expired while working: go to the sign-in page and then back to the same page.
qc.getQueryCache().subscribe((ev) => {
  const e = ev.query.state.error
  if (ev.type === 'updated' && ev.action.type === 'error' && e instanceof ApiError && e.status === 401 && e.code === 'login' && ev.query.queryKey[0] !== 'me') void qc.invalidateQueries({ queryKey: ['me'] })
})

undone.sub(() => void qc.invalidateQueries())

if (!inPanel()) await bring().catch(() => {}) // the page asks again by itself

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={qc}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
      <Overlays />
      <AwayLine />
    </QueryClientProvider>
  </StrictMode>,
)
