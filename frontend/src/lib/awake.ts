import { useEffect } from 'react'

/** Keeps the screen on while it is needed: a phone that goes to sleep closes the microphone and stops the pictures. */
export function useAwake(on: boolean) {
  useEffect(() => {
    if (!on) return
    let lock: WakeLockSentinel | undefined
    let over = false
    // the browser lets it go by itself whenever the page is hidden
    const hold = () => {
      if (document.visibilityState !== 'visible') return
      navigator.wakeLock?.request('screen').then(
        (x) => (over ? void x.release() : (lock = x)),
        () => undefined,
      )
    }
    hold()
    document.addEventListener('visibilitychange', hold)
    return () => {
      over = true
      document.removeEventListener('visibilitychange', hold)
      void lock?.release()
    }
  }, [on])
}

/** Asks before the page is closed by mistake. */
export function useStay(on: boolean) {
  useEffect(() => {
    if (!on) return
    const ask = (e: BeforeUnloadEvent) => e.preventDefault()
    addEventListener('beforeunload', ask)
    return () => removeEventListener('beforeunload', ask)
  }, [on])
}
