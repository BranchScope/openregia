import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, useContext, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { api } from './api'
import { first } from './first'
import { listen } from './events'
import { here } from './here'
import { tab } from './tab'
import type { Me, NowPlaying, Overview, Status, StudioMessage } from './types'
import { venueTold } from './venue'
import type { Applause } from './venue'

export const useStatus = () => useQuery({ queryKey: ['status'], queryFn: () => api.get<Status>('/status'), staleTime: 60_000, ...first<Status>('/status') })
/** The page on GitHub that tells what a version changes. */
export const releaseOf = (version: string) => `https://github.com/BranchScope/openregia/releases/tag/v${version}`
export const useMe = () => useQuery({ queryKey: ['me'], queryFn: () => api.get<Me>('/me'), staleTime: 30_000, retry: false })

interface Ctx {
  id: number
  base: string // API path of the station
  link: (p?: string) => string
  can: (action: string) => boolean
  room: boolean // the listeners' room is on
  overview?: Overview
}
const StationCtx = createContext<Ctx | null>(null)
export const useStation = () => useContext(StationCtx)!

export function StationProvider({ station, children }: { station: Me['stations'][number]; children: ReactNode }) {
  const qc = useQueryClient()
  const { id, uuid } = station
  const base = `/stations/${uuid}`
  const view = station.permissions.includes('view') // who only keeps order in the listeners' room sees nothing else
  const overview = useQuery({ queryKey: [id, 'overview'], enabled: view, queryFn: () => api.get<Overview>(base + '/overview'), refetchInterval: 30_000 })

  // A single real-time channel: each event refreshes the screens that need it.
  useEffect(() => {
    // The news come in groups: when a track starts there are two or three at once, and each screen asks only one time.
    const old = new Set<string>()
    let hello = true
    let timer = 0
    const again = (...keys: string[]) => {
      keys.forEach((k) => old.add(k))
      timer ||= window.setTimeout(() => {
        timer = 0
        old.forEach((k) => void qc.invalidateQueries({ queryKey: [id, k] }))
        old.clear()
      }, 200)
    }
    const close = listen(
      base + (view ? '/events?tab=' + tab : '/room/events'),
      {
        nowplaying: (np: NowPlaying) => {
          const was = qc.getQueryData<Overview>([id, 'overview'])
          if (was) qc.setQueryData<Overview>([id, 'overview'], { ...was, nowplaying: np })
          // The channel opens by telling what is on: the page has just asked, and does not ask again.
          if (!hello || (was && was.nowplaying.now?.started_at !== np.now?.started_at)) again('overview', 'queue')
          hello = false
        },
        door: () => void qc.invalidateQueries({ queryKey: ['me'] }), // what they may do here has changed
        listeners: () => again('overview'),
        queue: () => again('queue', 'overview'),
        status: () => again('overview', 'health'),
        live: () => again('overview', 'broadcasts'),
        silence: () => again('overview', 'health'),
        media: () => again('media', 'health', 'playlists'),
        request: () => (again('requests'), again('messages')),
        message: () => again('messages'),
        chat: () => again('chat'),
        'room-desk': () => again('room'),
        venue: (v: Parameters<typeof venueTold>[2]) => venueTold(qc, id, v),
        'venue-claps': (applause: Applause) => venueTold(qc, id, { applause }),
        'venue-desk': () => again('venue'),
        clips: () => again('clips'),
        automations: () => again('automations'),
        rundown: () => again('rundowns'),
        practice: () => again('practices'),
        board: () => again('board'),
        'shift-log': () => again('shift-log'),
        newsroom: () => again('newsroom'),
        serials: () => again('serials'),
        tapes: () => again('tapes', 'words'),
        archive: () => again('archive'),
        sponsors: () => again('sponsor-asks'),
        submissions: () => again('submissions', 'overview'),
        gifts: () => again('goals', 'gifts'),
        bulletin: () => again('letter'),
        posts: () => again('posts'),
        supporters: () => again('supporters'),
        languages: () => again('languages'),
        matches: () => again('matches'),
        shifts: () => again('shifts', 'calendar'),
        ...(view && {
          build: () => here.opened((b) => api.post(base + '/here', b)), // the first thing the channel says, each time it opens
          here: here.people,
          changed: (d: Parameters<typeof here.changed>[0]) => {
            const k = d.at.split('/')[0]
            again(k, ...(k === 'playlists' ? ['playlist', 'calendar'] : []))
            here.changed(d)
          },
        }),
        seasons: () => again('seasons', 'calendar', 'overview', 'playlists', 'clocks'),
      },
      () => qc.invalidateQueries({ predicate: ({ queryKey: [x, k] }) => x === id && !['station', 'layouts', 'checkup'].includes(k as string) }), // not what somebody is filling in
    )
    return () => {
      clearTimeout(timer)
      close()
      here.left()
    }
  }, [id]) // eslint-disable-line

  return <StationCtx.Provider value={{ id, base, link: (p = '') => `/station/${uuid}${p ? '/' + p : ''}`, can: (a) => station.permissions.includes(a), room: station.room, overview: overview.data }}>{children}</StationCtx.Provider>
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
  return useQuery({ queryKey: [s.id, 'messages'], enabled: s.can('studio'), queryFn: () => api.get<{ rows: StudioMessage[]; unread: number; asked: number }>(s.base + '/messages') })
}
