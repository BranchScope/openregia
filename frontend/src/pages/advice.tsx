import { useQuery } from '@tanstack/react-query'
import { CalendarClock, ListMusic, Megaphone, Mic2, Music2, TrendingDown, TrendingUp } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import { DAYS, ago, dec, hourRange, int } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Empty, ErrorBox, Loading, Panel, cx } from '@/ui'

export interface Tip {
  kind: string
  name: string
  artist?: string
  id?: number
  day: number
  hour: number
  left: number
  expected: number
  plays: number
  share: number
  people: number
}
interface Advice {
  days: number
  left: number
  needed: number
  off: boolean
  tips: Tip[]
  made_at: string
}

/** What the last weeks suggest to change, each with the numbers it comes from. */
export function AdviceView() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'advice'], queryFn: () => api.get<Advice>(s.base + '/reports/advice') })
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading />
  const a = q.data
  if (a.off)
    return (
      <Panel>
        <Empty title={t('advice_needs_the_statistics')} icon={<TrendingUp />}>
          {t('advice_statistics_are_off')}
        </Empty>
      </Panel>
    )
  if (a.left < a.needed)
    return (
      <Panel>
        <Empty title={t('advice_too_early')} icon={<TrendingUp />}>
          {t('advice_too_early_why', { n: int(a.left), needed: int(a.needed), days: a.days })}
        </Empty>
      </Panel>
    )
  return (
    <Panel>
      {!a.tips.length ? (
        <Empty title={t('advice_none')} icon={<TrendingUp />}>
          {t('advice_none_why', { days: a.days })}
        </Empty>
      ) : (
        <ul>
          {a.tips.map((x) => (
            <Row key={[x.kind, x.name, x.artist, x.day, x.hour].join()} x={x} />
          ))}
        </ul>
      )}
      <p className="mt-4 max-w-prose text-note text-muted">{t('advice_how', { days: a.days, n: int(a.left), time: ago(a.made_at) })}</p>
    </Panel>
  )
}

function Row({ x }: { x: Tip }) {
  const s = useStation()
  const k = KINDS[x.kind]
  if (!k) return null
  const good = k.good
  const when = x.hour >= 0 && `${x.day < 0 ? t('every_day') : DAYS[(x.day + 6) % 7]}, ${hourRange(Date.UTC(2024, 0, 1, x.hour), Date.UTC(2024, 0, 1, x.hour + 1), 'UTC')}`
  return (
    <li className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 border-b border-line/60 py-4 first:pt-0 last:border-0">
      <span className={cx('row-span-2 mt-0.5 grid size-9 place-items-center rounded-full [&>svg]:size-4.5', good ? 'bg-ok-soft text-ok' : 'bg-lamp-soft text-lamp')} aria-hidden>
        {k.icon}
      </span>
      <div className="min-w-0">
        {when && <p className="text-sm font-semibold text-muted">{when}</p>}
        <p className="font-semibold break-words">{k.title(x)}</p>
      </div>
      <div className="min-w-0 text-sm">
        <p className="max-w-prose text-muted">
          {x.kind === 'empty_peak'
            ? t('advice_peak_why', { n: dec(x.people) })
            : t(x.left >= x.expected ? 'advice_left_more' : 'advice_left_less', { left: int(x.left), expected: int(Math.max(1, Math.round(x.expected))), plays: plural(x.plays, 'n_plays') })}
          {x.kind.startsWith('genre') && ' ' + t('advice_share', { n: Math.round(x.share * 100) })}
        </p>
        <Link className="mt-1 inline-block font-semibold underline underline-offset-2" to={s.link(k.to(x))}>
          {k.go()}
        </Link>
      </div>
    </li>
  )
}

const words = (x: Tip) => ({ name: x.name, artist: x.artist || t('unknown') })
export const KINDS: Record<string, { title: (x: Tip) => string; go: () => string; to: (x: Tip) => string; icon: ReactNode; good?: boolean }> = {
  song_loses: { title: (x) => t('advice_song_loses', words(x)), go: () => t('advice_go_song'), to: (x) => 'music?q=' + encodeURIComponent(x.name), icon: <TrendingDown /> },
  song_keeps: { title: (x) => t('advice_song_keeps', words(x)), go: () => t('advice_go_song'), to: (x) => 'music?q=' + encodeURIComponent(x.name), icon: <TrendingUp />, good: true },
  playlist_loses: { title: (x) => t('advice_playlist_loses', words(x)), go: () => t('advice_go_playlists'), to: () => 'playlists', icon: <ListMusic /> },
  playlist_keeps: { title: (x) => t('advice_playlist_keeps', words(x)), go: () => t('advice_go_playlists'), to: () => 'playlists', icon: <ListMusic />, good: true },
  genre_more: { title: (x) => t('advice_genre_more', words(x)), go: () => t('advice_go_playlists'), to: () => 'playlists', icon: <Music2 />, good: true },
  genre_less: { title: (x) => t('advice_genre_less', words(x)), go: () => t('advice_go_playlists'), to: () => 'playlists', icon: <Music2 /> },
  ads: { title: (x) => t('advice_ads', words(x)), go: () => t('advice_go_sponsors'), to: () => 'sponsors', icon: <Megaphone /> },
  voices: { title: (x) => t('advice_voices', words(x)), go: () => t('advice_go_announcements'), to: () => 'announcements', icon: <Megaphone /> },
  jingles: { title: (x) => t('advice_jingles', words(x)), go: () => t('advice_go_playlists'), to: () => 'playlists', icon: <Megaphone /> },
  live_keeps: { title: (x) => t('advice_live_keeps', words(x)), go: () => t('advice_go_calendar'), to: () => 'schedule', icon: <Mic2 />, good: true },
  live_loses: { title: (x) => t('advice_live_loses', words(x)), go: () => t('advice_go_shows'), to: () => 'shows', icon: <Mic2 /> },
  empty_peak: { title: (x) => t('advice_empty_peak', words(x)), go: () => t('advice_go_calendar'), to: () => 'schedule', icon: <CalendarClock />, good: true },
}
