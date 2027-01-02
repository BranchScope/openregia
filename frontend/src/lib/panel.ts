import { useQueryClient } from '@tanstack/react-query'
import type { QueryClient } from '@tanstack/react-query'
import { toast } from '@/ui'
import { api } from './api'
import type { TextId } from './i18n'
import { useMe, useStation } from './station'
import { textId } from './text-id'
import type { Me } from './types'

/** How somebody wants their own control panel: the same in all the stations, and on all their devices. Nothing in it: as it comes. */
export interface PanelPrefs {
  home?: Record<Zone | 'off', string[]>
  menu?: string[] // the pages that are not in the menu
  tour?: string
}
/** Where a block of the first page goes: across it, or in one of its two columns. A phone shows them in this order. */
export const ZONES = ['wide', 'left', 'right'] as const
export type Zone = (typeof ZONES)[number]
export interface Block {
  id: string
  name: TextId
  about: TextId
  zone: Zone
  needs?: string
  /** It is there only for who wants it. */
  extra?: boolean
}

/** What can be on the first page, in the order in which it comes. What draws them is in pages/overview.tsx. */
export const BLOCKS: Block[] = [
  { id: 'health', name: textId('how_the_station_is_doing'), about: textId('block_health_about'), zone: 'wide' },
  { id: 'last-day', name: textId('listeners_in_the_last_24_hours'), about: textId('block_last_day_about'), zone: 'left', needs: 'reports' },
  { id: 'recent', name: textId('just_played'), about: textId('block_recent_about'), zone: 'left' },
  { id: 'upcoming', name: textId('coming_up'), about: textId('block_upcoming_about'), zone: 'right' },
  { id: 'where', name: textId('where_to_listen'), about: textId('block_where_about'), zone: 'right' },
  { id: 'next', name: textId('next_on_the_schedule'), about: textId('block_next_about'), zone: 'right', extra: true },
  { id: 'messages', name: textId('messages_from_listeners'), about: textId('block_messages_about'), zone: 'left', needs: 'studio', extra: true },
  { id: 'board', name: textId('the_teams_board'), about: textId('block_board_about'), zone: 'left', extra: true },
]
export const blockOf = (id: string) => BLOCKS.find((x) => x.id === id)

export type Home = Record<Zone, string[]>
/** What is on the first page, and where. A block that came with a later version is where it comes, until somebody moves it. */
export function homeOf(p: PanelPrefs | undefined, can: (a: string) => boolean): Home {
  const said = p?.home
  const may = (id: string) => BLOCKS.some((x) => x.id === id && (!x.needs || can(x.needs)))
  const known = new Set(said ? [...ZONES, 'off' as const].flatMap((z) => said[z] ?? []) : [])
  const rest = BLOCKS.filter((x) => !x.extra && !known.has(x.id))
  return Object.fromEntries(ZONES.map((z) => [z, [...(said?.[z] ?? []), ...rest.filter((x) => x.zone === z).map((x) => x.id)].filter(may)])) as Home
}

let last = Promise.resolve()
function save(qc: QueryClient, p: PanelPrefs) {
  void qc.cancelQueries({ queryKey: ['me'] }) // an answer on its way still has the old one
  qc.setQueryData<Me>(['me'], (o) => o && { ...o, user: { ...o.user, panel: p } })
  // One at a time: the last one wins, not the slowest.
  last = last.then(() => api.put('/me', { panel: p })).catch((e) => {
    toast(e.message, 'error')
    void qc.invalidateQueries({ queryKey: ['me'] })
  })
}

/** The control panel of who is looking, and how to change it. It is saved at once. */
export function usePanel() {
  const qc = useQueryClient()
  const panel = useMe().data?.user.panel ?? {}
  return { panel, change: (o: Partial<PanelPrefs>) => save(qc, { ...qc.getQueryData<Me>(['me'])?.user.panel, ...o }) }
}

export function useHome() {
  const s = useStation()
  const { panel, change } = usePanel()
  const home = homeOf(panel, s.can)
  return {
    home,
    usual: !panel.home,
    off: BLOCKS.filter((x) => (!x.needs || s.can(x.needs)) && !ZONES.some((z) => home[z].includes(x.id))),
    place: (h: Home) => {
      const on = new Set(ZONES.flatMap((z) => h[z]))
      // What this account cannot see in this station may be there in another one: it stays where it was.
      const other = homeOf(panel, () => true)
      const kept = (z: Zone) => other[z].filter((id) => !on.has(id) && !home[z].includes(id))
      const all = Object.fromEntries(ZONES.map((z) => [z, [...h[z], ...kept(z)]])) as Home
      const there = new Set(ZONES.flatMap((z) => all[z]))
      change({ home: { ...all, off: BLOCKS.filter((x) => !there.has(x.id)).map((x) => x.id) } })
    },
  }
}
