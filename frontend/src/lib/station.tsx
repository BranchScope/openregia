import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, useContext, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { api } from './api'
import type { Me, NowPlaying, Overview, Status, StudioMessage } from './types'

export const useStatus = () => useQuery({ queryKey: ['status'], queryFn: () => api.get<Status>('/status'), staleTime: 60_000 })
export const useMe = () => useQuery({ queryKey: ['me'], queryFn: () => api.get<Me>('/me'), staleTime: 30_000, retry: false })

interface Ctx {
  id: number
  base: string // percorso API della stazione
  link: (p?: string) => string
  can: (action: string) => boolean
  overview?: Overview
}
const StationCtx = createContext<Ctx | null>(null)
export const useStation = () => useContext(StationCtx)!

export function StationProvider({ id, me, children }: { id: number; me: Me; children: ReactNode }) {
  const qc = useQueryClient()
  const base = `/stations/${id}`
  const perms = me.stations.find((s) => s.id === id)?.permissions ?? []
  const overview = useQuery({ queryKey: [id, 'overview'], queryFn: () => api.get<Overview>(base + '/overview'), refetchInterval: 30_000 })

  // Un solo canale in tempo reale: ogni evento aggiorna le schermate interessate.
  useEffect(() => {
    const es = new EventSource(`/api${base}/events`)
    const again = (...keys: string[]) => keys.forEach((k) => qc.invalidateQueries({ queryKey: [id, k] }))
    es.addEventListener('nowplaying', (e) => {
      const np = JSON.parse((e as MessageEvent).data) as NowPlaying
      qc.setQueryData<Overview>([id, 'overview'], (o) => (o ? { ...o, nowplaying: np } : o))
      again('overview', 'queue')
    })
    es.addEventListener('listeners', () => again('overview'))
    es.addEventListener('queue', () => again('queue', 'overview'))
    es.addEventListener('status', () => again('overview', 'health'))
    es.addEventListener('live', () => again('overview', 'broadcasts'))
    es.addEventListener('silence', () => again('overview', 'health'))
    es.addEventListener('media', () => again('media', 'health', 'playlists'))
    es.addEventListener('request', () => again('requests'))
    es.addEventListener('message', () => again('messages'))
    return () => es.close()
  }, [id]) // eslint-disable-line

  return <StationCtx.Provider value={{ id, base, link: (p = '') => `/stazione/${id}${p ? '/' + p : ''}`, can: (a) => perms.includes(a), overview: overview.data }}>{children}</StationCtx.Provider>
}

/** Orologio condiviso per barre e conti alla rovescia. */
export function useNow(ms = 1000) {
  const [n, setN] = useState(Date.now())
  useEffect(() => {
    const t = setInterval(() => setN(Date.now()), ms)
    return () => clearInterval(t)
  }, [ms])
  return n
}

export function useMessages() {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'messages'], enabled: s.can('studio'), queryFn: () => api.get<{ rows: StudioMessage[]; unread: number }>(s.base + '/messages') })
}
