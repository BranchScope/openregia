/**
 * What the server already wrote in the page, so that a listener can press play without waiting for another answer. It is as old
 * as the page.
 */
let all: Record<string, unknown> | undefined

const read = (): Record<string, unknown> => {
  const trip = performance.getEntriesByType('navigation')[0] as PerformanceNavigationTiming | undefined
  if (trip?.type === 'back_forward') return {} // the browser may have kept the page of an hour ago
  try {
    return JSON.parse(document.getElementById('openregia-first')?.textContent || '{}')
  } catch {
    return {}
  }
}

/** fresh: there is no need to ask again. */
export const first = <T>(path: string, fresh = false) => ({
  initialData: () => (performance.now() < 20_000 ? ((all ??= read())[path] as T | undefined) : undefined),
  initialDataUpdatedAt: fresh ? Date.now : 0,
})
