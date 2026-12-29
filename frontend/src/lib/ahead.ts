/** Above zero while pieces of the interface are being fetched in advance: if one does not arrive nobody is waiting for it, so the page in use is left alone (main.tsx). */
export const ahead = { on: 0 }
export async function fetchAhead(pieces: Iterable<() => Promise<unknown>>) {
  ahead.on++
  try {
    for (const load of pieces) await load()
  } catch {
    /* no connection right now: each piece will be fetched when it is needed */
  }
  ahead.on--
}
