import { useQuery } from '@tanstack/react-query'
import { api } from './api'
import { useStation } from './station'

export type BoardKind = 'todo' | 'shift' | 'note'
export interface BoardItem {
  id: number
  kind: BoardKind
  text: string
  day: string
  user_id: number | null
  dj_id: number | null
  media_id: number | null
  episode_id: number | null
  by_id: number
  by_name: string
  done_at: string | null
  done_by: string
  created_at: string
  who: string
  track: { id: number; title: string; artist: string } | null
  episode: { id: number; title: string; podcast_id: number } | null
  mine: boolean
}
export interface About {
  media_id?: number
  episode_id?: number
}
interface Board {
  open: BoardItem[]
  done: BoardItem[]
  me: number
}

/** What is on the board of the team. It is asked once, and again when somebody changes it. */
export function useBoard() {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'board'], queryFn: () => api.get<Board>(s.base + '/board'), staleTime: 60_000 }).data
}
/** What is waiting for whoever is looking. */
export function useForMe() {
  const b = useBoard()
  return b?.open.filter((x) => x.user_id === b.me) ?? []
}
export const isAbout = (x: BoardItem, a: About) => (a.media_id ? x.media_id === a.media_id : x.episode_id === a.episode_id)

/** What the team wrote about a track, in a few lines. */
export function useTrackNotes() {
  const b = useBoard()
  return (id: number) =>
    b?.open
      .filter((x) => x.media_id === id)
      .map((x) => x.text)
      .join('\n') || undefined
}
