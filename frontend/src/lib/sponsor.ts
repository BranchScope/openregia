import { useQuery } from '@tanstack/react-query'
import { api } from './api'
import { useStation } from './station'

export interface Plan {
  start_date: string
  end_date: string
  days: number[] | null
  start_time: number
  end_time: number
  per_day: number
}
/** What a sponsor asks for: a recording, or other days and hours when there is a plan. */
export interface Ask {
  id: number
  campaign_id: number
  state: 'draft' | 'waiting' | 'yes' | 'no'
  name: string
  length: number
  instead: boolean
  plan: Plan | null
  note: string
  answer: string
  answered_at: string | null
  created_at: string
}
export interface StationAsk extends Ask {
  sponsor: string
  now: Plan | null
  answered_by?: string
}
export function useAsks() {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'sponsor-asks'], enabled: s.can('playlists'), staleTime: 60_000, queryFn: () => api.get<{ waiting: StationAsk[]; answered: StationAsk[] }>(s.base + '/sponsor-asks') }).data
}
