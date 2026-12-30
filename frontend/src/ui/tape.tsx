import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock, hour, songLabel } from '@/lib/format'
import { useNow, useStation } from '@/lib/station'
import type { Playlist, QueueItem } from '@/lib/types'
import { cx } from '.'

const BACK = 2 * 60_000
const FWD_MIN = 5 * 60_000
const FWD_MAX = 20 * 60_000

export const usePlaylists = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'playlists'], queryFn: () => api.get<Playlist[]>(s.base + '/playlists'), staleTime: 20_000 })
}
export const useQueue = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'queue'], queryFn: () => api.get<QueueItem[]>(s.base + '/queue'), refetchInterval: 60_000 })
}

interface Block {
  key: string
  from: number
  to: number
  title: string
  artist: string
  color: string
  kind: 'past' | 'now' | 'live' | 'next' | 'jingle'
  hint: string
}

/** The tape: what just played, what is playing now and what comes next, to scale in time. */
export function Tape({ tall }: { tall?: boolean }) {
  const s = useStation()
  const now = useNow()
  const o = s.overview
  const queue = useQueue()
  const pls = usePlaylists()
  const tz = o?.station.timezone

  const blocks = useMemo<Block[]>(() => {
    if (!o?.status.running) return []
    const color = (id: number | null) => pls.data?.find((p) => p.id === id)?.color || '#6f8c90'
    const out: Block[] = []
    const cur = o.on_air
    let end = Date.now()
    for (const h of o.nowplaying.history) {
      const f = new Date(h.started_at!).getTime()
      out.push({ key: 'h' + h.started_at, from: f, to: f + h.duration * 1000, title: h.title, artist: h.artist, color: '#6f8c90', kind: 'past', hint: `${hour(f, tz)} ${songLabel(h)}` })
    }
    if (cur) {
      const f = new Date(cur.started_at).getTime()
      end = cur.is_live ? Infinity : f + cur.duration * 1000
      out.push({ key: 'n' + f, from: f, to: end, title: cur.title, artist: cur.artist, color: cur.is_live ? '#e0352b' : color(cur.playlist_id), kind: cur.is_live ? 'live' : 'now', hint: t('on_air_song', { song: songLabel(cur) }) })
    }
    // Each block ends where the next one begins: crossfades do not overlap in the drawing.
    out.sort((a, b) => a.from - b.from).forEach((b, i) => b.kind === 'past' && out[i + 1] && (b.to = Math.min(b.to, out[i + 1].from)))
    if (end !== Infinity)
      for (const q of queue.data ?? []) {
        const f = Math.max(end, new Date(q.play_at).getTime())
        const from = f - end < 5000 ? end : f
        end = from + q.duration * 1000
        out.push({
          key: 'q' + q.id,
          from,
          to: end,
          title: q.title,
          artist: q.artist,
          color: color(q.playlist_id),
          kind: q.is_jingle ? 'jingle' : 'next',
          hint: `${hour(from, tz)} ${songLabel(q)} (${clock(q.duration)})${q.source ? t('from_source_suffix', { source: q.source }) : ''}`,
        })
      }
    return out
  }, [o, queue.data, pls.data, tz])

  // The scale follows the queue: with short or long tracks the tape stays full.
  const last = blocks.reduce((m, b) => (b.kind !== 'past' && b.to !== Infinity ? Math.max(m, b.to) : m), 0)
  const FWD = Math.max(FWD_MIN, Math.min(FWD_MAX, Math.ceil((last - now) / 60_000 + 0.5) * 60_000))
  const t0 = now - BACK
  const pct = (time: number) => ((time - t0) / (BACK + FWD)) * 100
  const ticks: number[] = []
  for (let time = Math.ceil(t0 / 60_000) * 60_000; time < now + FWD; time += 60_000) if (new Date(time).getMinutes() % (tall ? 1 : 5) === 0) ticks.push(time)

  return (
    <div className={cx('relative w-full overflow-hidden rounded-[4px] bg-black/25 select-none', tall ? 'h-24' : 'h-12')} role="img" aria-label={o?.on_air ? t('on_air_song_2', { song: songLabel(o.on_air) }) : t('nothing_on_air')}>
      {ticks.map((time) => {
        const five = new Date(time).getMinutes() % 5 === 0
        return (
          <span key={time} className={cx('absolute top-0 bottom-0 border-l', five ? 'border-white/20' : 'border-white/8')} style={{ left: `${pct(time)}%` }}>
            {five && <span className={cx('narrow num absolute left-1 text-[0.6875rem] leading-none whitespace-nowrap text-rail-muted', tall ? 'bottom-1.5' : 'bottom-1')}>{hour(time, tz)}</span>}
          </span>
        )
      })}
      {blocks.map((b) => {
        const l = pct(Math.max(b.from, t0))
        const r = Math.min(100, pct(Math.min(b.to, now + FWD)))
        if (r <= 0 || l >= 100) return null
        return (
          <div
            key={b.key}
            title={b.hint}
            className={cx('absolute top-0 overflow-hidden border-r-2 border-rail px-1.5', tall ? 'bottom-6 pt-2.5' : 'bottom-4 pt-1.5', b.kind === 'past' ? 'text-white/70' : 'text-white')}
            style={{ left: `${l}%`, width: `${r - l}%`, background: `color-mix(in srgb, ${b.color} ${b.kind === 'now' || b.kind === 'live' ? 78 : b.kind === 'past' ? 16 : 42}%, var(--c-rail))`, borderTop: `3px solid ${b.kind === 'past' ? `color-mix(in srgb, ${b.color} 50%, var(--c-rail))` : b.color}` }}
          >
            {r - l > 3 && (
              <div className="narrow truncate text-note leading-tight font-semibold">
                {b.title}
                {tall && <div className="truncate text-xs font-normal opacity-80">{b.artist}</div>}
              </div>
            )}
          </div>
        )
      })}
      <span className="absolute top-0 bottom-0 w-0.5 bg-white" style={{ left: `${pct(now)}%` }} />
      {o && !o.status.running && <span className="absolute inset-0 grid place-items-center text-note text-rail-muted">{t('the_tape_isnt_moving_the_station')}</span>}
    </div>
  )
}
