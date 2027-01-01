import { useEffect, useMemo, useState } from 'react'
import { api } from '@/lib/api'
import type { NowPlaying } from '@/lib/types'

/** What a code of who supports the station opens. */
export interface Perk {
  code: string
  until: string | null
  good: boolean
  no_ads: boolean
  address: string
  qualities: NowPlaying['mounts']
}

const key = (short: string) => `openregia-code-${short}`
const CHANGED = 'openregia-code'
const read = (short: string) => {
  try {
    return localStorage.getItem(key(short)) ?? ''
  } catch {
    return ''
  }
}

/** Remembers a code on this device. Empty: forgets it. */
export function keepCode(short: string, code: string) {
  try {
    if (code) localStorage.setItem(key(short), code)
    else localStorage.removeItem(key(short))
  } catch {
    /* private browsing: it lasts for this page */
  }
  dispatchEvent(new CustomEvent(CHANGED, { detail: code }))
}

/** What this device may hear. A link with the code after the # sets it: that part of an address stays in the browser. */
export function usePerk(short: string, on: boolean): Perk | null {
  const [code, setCode] = useState('')
  const [perk, setPerk] = useState<Perk | null>(null)
  useEffect(() => {
    if (!on) return
    const given = /^#code=([\w-]+)/.exec(location.hash)?.[1]
    if (given) {
      history.replaceState(history.state, '', location.pathname + location.search)
      keepCode(short, given)
    }
    setCode(given ?? read(short))
    const changed = (e: Event) => setCode((e as CustomEvent<string>).detail)
    addEventListener(CHANGED, changed)
    return () => removeEventListener(CHANGED, changed)
  }, [short, on])
  useEffect(() => {
    if (!code) return setPerk(null)
    let gone = false
    const ask = () =>
      api.post<Perk>(`/public/${short}/supporter`, { code }).then(
        (x) => !gone && setPerk(x),
        (e) => !gone && e.status === 404 && keepCode(short, ''),
      )
    void ask()
    const timer = setInterval(ask, 3600_000) // it ends, or the station changes it
    return () => {
      gone = true
      clearInterval(timer)
    }
  }, [short, code])
  return perk
}

/** The same addresses, as who has a code opens them. */
export function usePerked(np: NowPlaying | undefined, perk: Perk | null): NowPlaying | undefined {
  return useMemo(() => {
    if (!np || !perk?.good) return np
    const mine = (u: string) => (/\/listen\//.test(u) ? `${u}${u.includes('?') ? '&' : '?'}code=${perk.code}` : u)
    return {
      ...np,
      mounts: [...perk.qualities, ...np.mounts].map((m) => (m.kind === 'mount' ? { ...m, url: mine(m.url) } : m)),
      hls_url: np.hls_url && np.hls_url.replace(/\/live\.m3u8$/, `/${perk.code}/live.m3u8`),
    }
  }, [np, perk])
}
