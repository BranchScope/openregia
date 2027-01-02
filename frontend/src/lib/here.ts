import { useEffect, useId, useSyncExternalStore } from 'react'

export interface Companion {
  name: string
  /** The same account, in another window. */
  me: boolean
  /** The item they are writing in. */
  on: string
}
export interface News {
  by: string
  gone: boolean
}
interface Here {
  people: Companion[]
  /** Who has just changed it: for half a minute, or as long as it is open here if it was deleted. */
  news: News | null
}

/**
 * Who else has the same thing open. The server is told once, when a page opens, and answers who is there; the rest comes by the
 * channel of the station. Whoever is alone asks nothing more.
 */
const none: Here = { people: [], news: null }
const heard = new Set<() => void>()
let claims: { id: string; at: string; on: string }[] = [] // a form opened over a page is about the same thing, or another: the last one counts
let now = { at: '', ...none } as Here & { at: string }
let said = ''
let old = 0
let ask: ((body: { at: string; on: string }) => Promise<{ people: Companion[] }>) | null = null
const show = (o: Partial<typeof now>) => {
  now = { ...now, ...o }
  heard.forEach((f) => f())
}

async function say() {
  const { at, on } = claims.at(-1) ?? { at: '', on: '' }
  if (at !== now.at) show({ at, ...none })
  const what = at + (now.people.length || !at ? ' ' + on : '') // nobody is interested in where I write when I am alone
  if (!ask || what === said || (!at && !said)) return
  said = what
  const r = await ask({ at, on }).catch(() => null)
  if (r && now.at === at) {
    const first = !now.people.length && r.people.length > 0
    show({ people: r.people })
    if (first && on) void say()
  }
}

export const here = {
  /** The channel is open: until now the server did not know this page. */
  opened(post: typeof ask) {
    ask = post
    said = ''
    void say()
  },
  left() {
    ask = null
    said = ''
    show(none)
  },
  people(d: { at: string; people: Companion[] }) {
    if (d.at !== now.at) return
    show({ people: d.people })
    void say() // whoever has just come does not know where I am
  },
  changed(d: { at: string; by: string; me: boolean; gone: boolean }) {
    if (d.at !== now.at || d.me) return
    const news = { by: d.by, gone: d.gone }
    show({ news })
    clearTimeout(old)
    if (!d.gone) old = window.setTimeout(() => now.news === news && show({ news: null }), 30_000)
  },
}

/** Says that this page is about something ("rundowns/3"), and in which item one is writing. */
export function useHere(at: string, on = ''): Here {
  const id = useId()
  useEffect(() => {
    if (!at) return
    const mine = claims.find((x) => x.id === id)
    if (mine) Object.assign(mine, { at, on })
    else claims.push({ id, at, on })
    void say()
  }, [at, on]) // eslint-disable-line
  useEffect(() => {
    if (!at) return
    return () => {
      claims = claims.filter((x) => x.id !== id)
      void say()
    }
  }, [!at]) // eslint-disable-line
  const x = useSyncExternalStore((f) => (heard.add(f), () => void heard.delete(f)), () => now)
  return at && x.at === at ? x : none
}
