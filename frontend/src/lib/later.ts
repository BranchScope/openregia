import { lazy } from 'react'
import type { ComponentType } from 'react'

/** A component in a file of its own, downloaded the first time it is shown. */
export function later<P = object>(load: () => Promise<any>, name = 'default') {
  // No module: main.tsx is reloading the page, there is nothing to show in the meantime.
  return lazy(() => load().then((m) => (m ? { default: m[name] as ComponentType<P> } : new Promise<never>(() => {}))))
}
