import type { Ease } from './ease'

/**
 * Language, theme and how easy it is to read, chosen before signing in are saved in the account right after,
 * otherwise the ones already stored there would replace them.
 */
const KEY = 'openregia-prefs'
type Prefs = { locale?: string; theme?: string; ease?: Ease }

export function takePending(): Prefs | null {
  try {
    const p = JSON.parse(sessionStorage.getItem(KEY) ?? 'null') as Prefs | null
    sessionStorage.removeItem(KEY)
    return p
  } catch {
    return null
  }
}

export function keepForAccount(p: Prefs) {
  try {
    sessionStorage.setItem(KEY, JSON.stringify({ ...takePending(), ...p }))
  } catch {
    /* private browsing */
  }
}
