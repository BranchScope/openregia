import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Heart } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { remember } from '@/lib/radio'
import { cx, toast } from '@/ui'
import { say } from './data'

export interface Kept {
  song_id: string
  title: string
  artist: string
  art: string
  play?: string
  at: string
}
/** The tracks somebody keeps, and the key that opens the same list at the station. */
export interface Mine {
  key: string
  rows: Kept[]
}
const none: Mine = { key: '', rows: [] }
const held = new Map<string, Mine>() // for the browsers that remember nothing: it lasts as long as the page
const slot = (short: string) => `openregia-hearts-${short}`
function read(short: string): Mine {
  try {
    const m = JSON.parse(remember.read(slot(short), ''))
    if (m.key) return m
  } catch {
    /* nothing yet */
  }
  return held.get(short) ?? none
}

let line: Promise<unknown> = Promise.resolve()
/** One at a time: two hearts in a hurry would make two lists. */
const turn = <T,>(f: () => Promise<T>): Promise<T> => {
  const mine = line.then(f, f)
  line = mine.catch(() => {})
  return mine
}
export const openList = (short: string, key: string) => api.post<Kept[]>(`/public/${short}/hearts/list`, { key })

export function useHearts(short: string) {
  const qc = useQueryClient()
  const id = ['pub', short, 'hearts']
  const keep = (m: Mine) => {
    held.set(short, m)
    remember.write(slot(short), m.key ? JSON.stringify(m) : '')
    return m
  }
  const put = (m: Mine) => void qc.setQueryData(id, keep(m))
  const q = useQuery({
    queryKey: id,
    initialData: () => read(short),
    initialDataUpdatedAt: 0,
    staleTime: 300_000,
    queryFn: () =>
      turn(async () => {
        const m = read(short)
        if (!m.key) return m
        try {
          return keep({ key: m.key, rows: await openList(short, m.key) })
        } catch (e: any) {
          return e.status === 404 ? keep(none) : m // deleted from another device, or the network is down
        }
      }),
  })
  const mine = q.data
  return {
    mine,
    has: (song: string) => mine.rows.some((r) => r.song_id === song),
    set: (song: Omit<Kept, 'at'>, on: boolean) =>
      turn(async () => {
        const m = read(short)
        const { key } = await api.post<{ key: string }>(`/public/${short}/hearts`, { key: m.key, song_id: song.song_id, on })
        const rest = key === m.key || !on ? m.rows.filter((r) => r.song_id !== song.song_id) : []
        put(key ? { key, rows: on ? [{ song_id: song.song_id, title: song.title, artist: song.artist, art: song.art, play: song.play, at: new Date().toISOString() }, ...rest] : rest } : none)
        return !m.key
      }),
    /** Takes the list of another device, with the tracks of this one. */
    join: (key: string) =>
      turn(async () => {
        const m = read(short)
        if (m.key) await api.post(`/public/${short}/hearts/join`, { from: m.key, into: key })
        put({ key, rows: await openList(short, key) })
      }),
    drop: (key: string) =>
      turn(async () => {
        await api.post(`/public/${short}/hearts/delete`, { key })
        if (read(short).key === key) put(none)
      }),
  }
}

/** Keeps a track among one's own, or takes it out. */
export function HeartButton({ short, song, className }: { short: string; song: Omit<Kept, 'at'>; className?: string }) {
  const h = useHearts(short)
  const [want, setWant] = useState<boolean>()
  const on = want ?? h.has(song.song_id)
  const press = async () => {
    setWant(!on)
    try {
      if ((await h.set(song, !on)) && !on) toast(t('kept_find_it_under_my_tracks'))
    } catch (e) {
      toast(say(e), 'error')
    }
    setWant(undefined)
  }
  return (
    <button type="button" aria-pressed={on} aria-label={t('keep_title_among_my_tracks', { title: song.title })} title={t('keep_among_my_tracks')} className={className ?? 'grid size-10 shrink-0 place-items-center rounded-full hover:bg-sunken'} onClick={press}>
      <Heart className={cx('size-5', on && 'fill-current')} />
    </button>
  )
}
