import type { QueryClient } from '@tanstack/react-query'
import { useQuery } from '@tanstack/react-query'
import { api } from './api'
import { useStation } from './station'

// The audience in the room: who is at the venue takes part from the phone, and a screen there shows everything.

export interface VenueQuestion {
  id: number
  text: string
  choices: string[]
  votes: number[]
  total: number
  open: boolean
}
export interface VenueLine {
  id: number
  name: string
  text: string
  at: string
}
export interface VenueView {
  since: string
  people: number
  write: boolean
  question: VenueQuestion | null
  lines: VenueLine[]
}
export interface Applause {
  people: number
  level: number
}
export interface VenueNow extends VenueView {
  key: string
  home: boolean
  applause: Applause
  waiting: VenueLine[]
}
export interface VenueNight {
  id: number
  started_at: string
  ended_at: string
  people: number
  peak: number
  votes: number
  clapping: number
  messages: number
  shown: number
  asked: { question: string; choices: string[]; votes: number[] }[]
}
type Data = { now: VenueNow | null; nights: VenueNight[] }

export function useVenue() {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'venue'], enabled: s.can('studio'), queryFn: () => api.get<Data>(s.base + '/venue') })
}

/** What the station says while the evening goes on. It is not asked for again: with a full room it changes twice a second. */
export const venueTold = (qc: QueryClient, id: number, now: Partial<VenueNow> | null) => {
  const was = qc.getQueryData<Data>([id, 'venue'])
  if (was?.now && now) qc.setQueryData<Data>([id, 'venue'], { ...was, now: { ...was.now, ...now } })
  else void qc.invalidateQueries({ queryKey: [id, 'venue'] })
}
