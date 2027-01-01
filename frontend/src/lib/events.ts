import { away } from './away'
import { fresh } from './fresh'
import { base, moved, onMove } from './spare'

/**
 * Live updates from the server. Reopens the channel when it drops, and closes it while the page
 * is parked in the browser's back/forward cache: a parked page would keep its connection, and
 * without HTTPS a browser only allows six of them per site. `back` is called every time it opens
 * again: what happened in the meantime was told to nobody.
 */
export function listen(path: string, on: Record<string, (data: any) => void>, back?: () => void) {
  let es: EventSource | undefined
  let timer = 0
  let before = false
  const open = () => {
    es = new EventSource(base() + '/api' + path)
    es.onopen = () => {
      away.found()
      if (before) back?.()
      before = true
    }
    es.addEventListener('build', (e) => fresh.told(JSON.parse(e.data)))
    es.addEventListener('away', (e) => away.told(JSON.parse(e.data).state))
    for (const [name, fn] of Object.entries(on)) es.addEventListener(name, (e) => fn(JSON.parse((e as MessageEvent).data || 'null')))
    es.onerror = () => {
      void moved().then((there) => there || base() || away.lost()) // at the second address everything goes on
      if (es?.readyState !== EventSource.CLOSED) return // the browser tries again by itself
      clearTimeout(timer)
      timer = window.setTimeout(open, 5000 + Math.random() * 5000) // a server that comes back does not find everybody at the door together
    }
  }
  const close = () => {
    clearTimeout(timer)
    es?.close()
  }
  const show = (e: PageTransitionEvent) => e.persisted && open()
  const off = onMove(() => {
    close()
    open()
  })
  open()
  addEventListener('pagehide', close)
  addEventListener('pageshow', show)
  return () => {
    off()
    removeEventListener('pagehide', close)
    removeEventListener('pageshow', show)
    close()
  }
}
