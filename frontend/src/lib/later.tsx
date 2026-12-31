import { lazy, useState } from 'react'
import type { ComponentType } from 'react'

/**
 * A component in a file of its own, downloaded the first time it is shown. When get() has already brought it, it is there at
 * once: React would first show an empty page, and then leave it there for a third of a second not to flicker.
 */
export function later<P extends object = object>(load: () => Promise<any>, name = 'default') {
  let here: ComponentType<P> | undefined
  // No module: main.tsx is reloading the page, there is nothing to show in the meantime.
  const get = () => load().then((m) => (m ? { default: (here = m[name] as ComponentType<P>) } : new Promise<never>(() => {})))
  const Lazy = lazy(get) as unknown as ComponentType<P>
  function Later(props: P) {
    const [Now] = useState(() => here ?? Lazy)
    return <Now {...props} />
  }
  return Object.assign(Later, { get })
}
