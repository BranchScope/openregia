import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useReducer } from 'react'
import { toast } from '@/ui'
import { api } from './api'
import type { Beat } from './deck'
import type { DeckTrack } from './mixer'
import { useStation } from './station'

// The points of a track are kept with it in the library. A file of this computer is not there: its own stay in this browser.

/** The keys of the eight points of each deck, with Shift. */
export const pointKeys = { a: 'QWERTYUI', b: 'ASDFGHJK' }

export interface Point {
  n: number // its key, from 1 to 8
  at: number
  name: string
}
interface Known {
  points: Point[]
  may: boolean
  bpm: number
  first: number
  period: number
  measuring: boolean
}
const KEY = 'openregia-points'
const MANY = 200 // files of this computer whose points are remembered
function here(): [string, Point[]][] {
  try {
    return JSON.parse(localStorage.getItem(KEY) ?? '[]')
  } catch {
    return []
  }
}

export function usePoints(cur: DeckTrack | null) {
  const s = useStation() as ReturnType<typeof useStation> | null // a DJ without an account has none
  const qc = useQueryClient()
  const [, again] = useReducer((n: number) => n + 1, 0)
  const own = !s || !cur || cur.src.startsWith('blob:')
  const url = own ? '' : `${s.base}/media/${cur.id}/points`
  const key = [s?.id, 'points', own ? '' : cur.id]
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Known>(url), enabled: !own, refetchInterval: (x) => (x.state.data?.measuring ? 2500 : false) })
  const points = !cur ? [] : own ? (here().find(([id]) => id === cur.id)?.[1] ?? []) : (q.data?.points ?? [])
  const beat: Beat | null = !own && q.data && q.data.period > 0 ? { first: q.data.first, period: q.data.period } : null
  const put = async (l: Point[], send: () => Promise<unknown>) => {
    l.sort((a, b) => a.n - b.n)
    if (own) {
      localStorage.setItem(KEY, JSON.stringify([[cur!.id, l], ...here().filter(([id]) => id !== cur!.id)].slice(0, MANY)))
      return again()
    }
    qc.setQueryData(key, (o?: Known) => o && { ...o, points: l })
    try {
      await send()
    } catch (e: any) {
      toast(e.message, 'error')
      void qc.invalidateQueries({ queryKey: key })
    }
  }
  return {
    points,
    beat,
    may: !!cur && (own || !!q.data?.may),
    measuring: !own && !!q.data?.measuring,
    set: (p: Point) => put([...points.filter((x) => x.n !== p.n), p], () => api.put(`${url}/${p.n}`, { at: p.at, name: p.name })),
    drop: (n: number) => put(points.filter((x) => x.n !== n), () => api.del(`${url}/${n}`)),
  }
}
