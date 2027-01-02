import { fresh } from './fresh'
import { inPanel } from './where'

/**
 * OpenRegia leaves for a few seconds when it is updated, and the page stays: what is typed in it, and the radio that plays, go on.
 * While it is away the door keeps who asks, and answers when it is back; when it takes long it says so with a 503.
 *   soon: an update is about to begin.   now: it is away.   back, updated: it is here again, for the time to read it.
 */
export type Away = '' | 'soon' | 'now' | 'back' | 'updated'

const LATE = 5000 // before that nobody notices
let state: Away = ''
let timer = 0
let looking = false
let leaving = '' // the one that said goodbye: until it is gone it still answers
let here = ''
const subs = new Set<() => void>()

function set(s: Away, clear = 0) {
  clearTimeout(timer)
  if (clear) timer = window.setTimeout(() => set(''), clear)
  if (s === state) return
  state = s
  subs.forEach((f) => f())
}

/** Is it there? yes. no: its door is held by who waits for it. lost: nobody answers, and it may be the connection of this computer. */
async function ask(): Promise<'yes' | 'no' | 'lost'> {
  const stop = new AbortController()
  const end = setTimeout(() => stop.abort(), 2500)
  try {
    const r = await fetch('/healthz', { cache: 'no-store', signal: stop.signal })
    here = r.headers.get('X-OpenRegia') ?? ''
    fresh.told(r.headers.get('X-OpenRegia-Build') ?? '')
    return r.ok ? 'yes' : 'no'
  } catch {
    return stop.signal.aborted ? 'no' : 'lost'
  } finally {
    clearTimeout(end)
  }
}

/** Looks until it is back. */
async function look(wait: number) {
  if (looking) return
  looking = true
  for (const began = Date.now(); ; ) {
    await new Promise((r) => setTimeout(r, wait))
    const is = await ask()
    if (is === 'yes' && (!leaving || here !== leaving)) break
    if (is === 'yes' && Date.now() - began > 120_000) { // it changed its mind
      set('')
      break
    }
    if (is === 'no') set('now')
    wait = 2000
  }
  looking = false
  leaving = ''
  if (state === 'now') welcome()
}

/** It is back. */
const welcome = () => set(fresh.old() ? 'updated' : 'back', 8000)

export const away = {
  get: () => state,
  subscribe: (f: () => void) => (subs.add(f), () => void subs.delete(f)),
  /** OpenRegia says what it is about to do. */
  told(s: string) {
    if (s === 'soon') set('soon', 60_000)
    else if (s === 'now' && inPanel()) set('now')
    if (s === 'now')
      void ask().then((is) => {
        if (is === 'yes') leaving = here
        void look(LATE)
      })
  },
  /** A channel closed, or the door did not answer. */
  lost: () => void look(LATE),
  /** A channel is open again. */
  found() {
    if (state === 'now' && !looking && !leaving) welcome()
  },
}
