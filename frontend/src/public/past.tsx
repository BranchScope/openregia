import { History, Radio, Undo2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { hour } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useRadio } from '@/lib/radio'
import { useNow } from '@/lib/station'
import type { NowPlaying, Song } from '@/lib/types'
import { cx } from '@/ui'
import type { Hero } from './player'

const start = (s: Song) => Date.parse(s.started_at ?? '')

/** What the page shows is what is being heard: whoever went back sees the track of that moment. */
export function usePast(short: string, live: { np: NowPlaying; skew: number } | undefined) {
  const [r, p] = useRadio()
  const [songs, setSongs] = useState<Song[]>()
  const [seen, setSeen] = useState<{ song?: Song; skew: number }>()
  const past = r.past || p.aside
  const last = live?.np.now?.started_at
  useEffect(() => {
    if (!past) return setSongs(undefined)
    if (!r.past) return setSongs([live?.np.now, ...(live?.np.history ?? [])].filter((s): s is Song => !!s?.started_at)) // a minute ago
    let gone = false
    api.get<Song[]>(`/public/${short}/past`).then(
      (s) => gone || setSongs(s),
      () => {},
    )
    return () => void (gone = true)
  }, [past, r.past, last, short]) // eslint-disable-line
  useEffect(() => {
    if (!past || !songs) return setSeen(undefined)
    const look = () => {
      const at = p.moment()
      if (at === null) return
      const song = songs.find((s) => start(s) <= at)
      const skew = at - Date.now()
      setSeen((o) => (o && o.song === song && Math.abs(o.skew - skew) < 700 ? o : { song, skew }))
    }
    look()
    const id = setInterval(look, 500)
    return () => clearInterval(id)
  }, [past, songs, p])
  if (!live || !past) return live
  return { np: { ...live.np, now: seen ? (seen.song ?? null) : live.np.now, next: r.past || !seen?.song ? null : (songs?.[songs.indexOf(seen.song) - 1] ?? live.np.next) }, skew: seen?.skew ?? live.skew }
}

/** Moves the cursor back in the last minutes of the station. */
export function GoBack({ h, className }: { h: Hero; className?: string }) {
  const [r, p] = useRadio()
  const now = useNow() + h.clock
  const [open, setOpen] = useState(false)
  const [drag, setDrag] = useState<number>()
  const wait = useRef(0)
  const back = h.np.back
  useEffect(() => () => clearTimeout(wait.current), [])
  if (!back || !h.src || r.state === 'off' || r.file) return null
  const room = Math.floor((now - Math.max(Date.parse(back.since), now - back.minutes * 60_000)) / 1000)
  if (room < 20 && !r.past) return null
  const go = (behind: number) => (behind < 3 ? r.past && p.play(h.src!) : p.back(back.url, now - behind * 1000))
  const behind = Math.max(0, Math.min(room, drag ?? (r.past ? (now - (p.moment() ?? now)) / 1000 : 0)))
  const song = !r.past && h.np.now ? (now - start(h.np.now)) / 1000 + 0.5 : 0
  const button = 'inline-flex min-h-9 items-center gap-1.5 font-semibold underline underline-offset-4'
  const time = hour(now - behind * 1000, h.np.station.timezone) // as in the tracks played
  const text = behind < 3 ? t('live') : t('n_min_ago_at', { n: behind < 60 ? '<1' : Math.round(behind / 60), time })
  if (!open && !r.past)
    return (
      <button className={cx(button, className)} onClick={() => setOpen(true)}>
        <History className="size-4" aria-hidden /> {t('go_back')}
      </button>
    )
  return (
    <div className={cx('flex w-full min-w-0 basis-full flex-wrap items-center gap-x-4 gap-y-1', className)} role="group" aria-label={t('go_back')}>
      <input
        type="range"
        className="min-w-40 flex-1 accent-current"
        min={0}
        max={room}
        step={5}
        value={room - behind}
        aria-label={t('go_back')}
        aria-valuetext={text}
        onChange={(e) => {
          const x = room - Number(e.target.value)
          setDrag(x)
          clearTimeout(wait.current)
          wait.current = window.setTimeout(() => {
            go(x)
            setDrag(undefined)
          }, 400)
        }}
      />
      <span className="num min-w-32">{text}</span>
      {song > 3 && song < room && (
        <button className={button} onClick={() => go(song)}>
          <Undo2 className="size-4" aria-hidden /> {t('from_the_start_of_the_track')}
        </button>
      )}
      {r.past && (
        <button className={button} onClick={() => p.play(h.src!)}>
          <Radio className="size-4" aria-hidden /> {t('back_to_live')}
        </button>
      )}
    </div>
  )
}
