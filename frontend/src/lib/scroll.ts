import { useEffect, useLayoutEffect, useRef } from 'react'
import { useLocation, useNavigationType } from 'react-router'

const KEY = 'openregia-scroll'
const left = new Map<string, number>()
try {
  for (const [k, v] of JSON.parse(sessionStorage.getItem(KEY) ?? '[]')) left.set(k, v)
} catch {
  /* private browsing */
}

/** A new page begins at its top, with the keyboard in it; going back, a page is found where it was left. */
export function usePlace() {
  const main = useRef<HTMLElement>(null)
  const { key, pathname } = useLocation()
  const back = useNavigationType() === 'POP'
  const kept = useNavigationType() === 'REPLACE'
  const before = useRef(pathname)
  useLayoutEffect(() => {
    const put = () => left.set(key, scrollY)
    const save = () => {
      try {
        sessionStorage.setItem(KEY, JSON.stringify([...left].slice(-60)))
      } catch {
        /* private browsing */
      }
    }
    history.scrollRestoration = 'manual'
    addEventListener('scroll', put, { passive: true })
    addEventListener('pagehide', save)
    return () => {
      history.scrollRestoration = 'auto'
      removeEventListener('scroll', put)
      removeEventListener('pagehide', save)
    }
  }, [key])
  useLayoutEffect(() => {
    if (!back && !kept) scrollTo(0, 0)
    const want = back ? (left.get(key) ?? 0) : 0
    if (!want) return
    // What the page shows may still be on its way: it is tried again until there is enough of it, or somebody moves.
    const end = Date.now() + 3000
    const stop = () => clearInterval(timer)
    const go = () => {
      scrollTo(0, want)
      if (scrollY >= want - 1 || Date.now() > end) stop()
    }
    const timer = setInterval(go, 60)
    go()
    const moves = ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const
    for (const m of moves) addEventListener(m, stop, { passive: true })
    return () => {
      stop()
      for (const m of moves) removeEventListener(m, stop)
    }
  }, [key]) // eslint-disable-line
  useEffect(() => {
    if (before.current === pathname) return
    before.current = pathname
    const f = document.activeElement
    if (!f || f === document.body || f.closest('aside')) main.current?.focus({ preventScroll: true })
  }, [pathname])
  return main
}
