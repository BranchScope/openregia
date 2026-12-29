import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, useContext, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { api } from './api'
import { listen } from './events'
import type { Me, NowPlaying, Overview, Status, StudioMessage } from './types'

export const useStatus = () => useQuery({ queryKey: ['status'], queryFn: () => api.get<Status>('/status'), staleTime: 60_000 })
export const useMe = () => useQuery({ queryKey: ['me'], queryFn: () => api.get<Me>('/me'), staleTime: 30_000, retry: false })

interface Ctx {
  id: number
  base: string // API path of the station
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

  // A single real-time channel: each event refreshes the screens that need it.
  useEffect(() => {
    const again = (...keys: string[]) => keys.forEach((k) => qc.invalidateQueries({ queryKey: [id, k] }))
    return listen(
      base + '/events',
      {
        nowplaying: (np: NowPlaying) => {
          qc.setQueryData<Overview>([id, 'overview'], (o) => (o ? { ...o, nowplaying: np } : o))
          again('overview', 'queue')
        },
        listeners: () => again('overview'),
        queue: () => again('queue', 'overview'),
        status: () => again('overview', 'health'),
        live: () => again('overview', 'broadcasts'),
        silence: () => again('overview', 'health'),
        media: () => again('media', 'health', 'playlists'),
        request: () => again('requests'),
        message: () => again('messages'),
      },
      () => qc.invalidateQueries({ queryKey: [id] }),
    )
  }, [id]) // eslint-disable-line

  return <StationCtx.Provider value={{ id, base, link: (p = '') => `/station/${id}${p ? '/' + p : ''}`, can: (a) => perms.includes(a), overview: overview.data }}>{children}</StationCtx.Provider>
}

/** Shared clock for progress bars and countdowns. */
export function useNow(ms = 1000) {
  const [n, setN] = useState(Date.now())
  useEffect(() => {
    const timer = setInterval(() => setN(Date.now()), ms)
    return () => clearInterval(timer)
  }, [ms])
  return n
}

export function useMessages() {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'messages'], enabled: s.can('studio'), queryFn: () => api.get<{ rows: StudioMessage[]; unread: number }>(s.base + '/messages') })
}
