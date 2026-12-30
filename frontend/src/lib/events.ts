import { fresh } from './fresh'

/**
 * Live updates from the server. Reopens the channel when it drops, and closes it while the page
 * is parked in the browser's back/forward cache: a parked page would keep its connection, and
 * without HTTPS a browser only allows six of them per site.
 */
export function listen(path: string, on: Record<string, (data: any) => void>, back?: () => void) {
  let es: EventSource | undefined
  let timer = 0
  const open = () => {
    es = new EventSource('/api' + path)
    es.addEventListener('build', (e) => fresh.told(JSON.parse(e.data)))
    for (const [name, fn] of Object.entries(on)) es.addEventListener(name, (e) => fn(JSON.parse((e as MessageEvent).data || 'null')))
    es.onerror = () => {
      if (es?.readyState !== EventSource.CLOSED) return // the browser tries again by itself
      clearTimeout(timer)
      timer = window.setTimeout(open, 5000 + Math.random() * 5000) // a server that comes back does not find everybody at the door together
    }
  }
  const close = () => {
    clearTimeout(timer)
    es?.close()
  }
  const show = (e: PageTransitionEvent) => {
    if (!e.persisted) return
    open()
    back?.()
  }
  open()
  addEventListener('pagehide', close)
  addEventListener('pageshow', show)
  return () => {
    removeEventListener('pagehide', close)
    removeEventListener('pageshow', show)
    close()
  }
}
