import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api, qs } from '@/lib/api'
import { listed } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Said, Use } from '@/lib/types'
import { Notice, Tag } from '.'

export const nameOfUse = (u: Use) => t(u === 'replay' ? 'replay_short' : u === 'podcast' ? 'podcast_short' : 'clips_short')

/** What the guests of some live shows do not want. Nothing is asked when the station never asked its guests. */
export function useSaid(shows: number[]) {
  const s = useStation()
  const q = useQuery({
    queryKey: [s.id, 'consents', 'said', shows.join()],
    queryFn: () => api.get<Record<number, Said[]>>(`${s.base}/consents/said${qs({ shows: shows.join() })}`),
    enabled: !!s.overview?.station.asks_guests && shows.length > 0 && (s.can('podcasts') || s.can('streamers')),
  })
  return (show: number, use?: Use) => (q.data?.[show] ?? []).filter((x) => x.waiting || (use ? x.no.includes(use) : x.no.length > 0))
}

export const saidLine = (x: Said) => (x.waiting ? t('name_was_not_asked', { name: x.name || t('someone_on_the_phone') }) : t('name_said_no_to', { name: x.name, uses: listed(x.no.map(nameOfUse)) }))

/** One line for each, next to a recording. */
export const SaidTags = ({ list }: { list: Said[] }) =>
  list.length > 0 && (
    <span className="flex flex-wrap gap-1.5">
      {list.map((x) => (
        <Tag key={x.id} tone="amber">
          {saidLine(x)}
        </Tag>
      ))}
    </span>
  )

/** Before a recording is published: who does not want it, and what can be done. */
export function SaidNotice({ show, use, cut }: { show: number; use: Use; cut?: boolean }) {
  const s = useStation()
  const list = useSaid([show])(show, use)
  if (!list.length) return null
  return (
    <Notice tone="amber">
      <p className="font-bold">{t('not_every_guest_agrees')}</p>
      <ul className="my-1 grid gap-0.5">
        {list.map((x) => (
          <li key={x.id}>{x.waiting ? saidLine(x) : t('name_said_no_to', { name: x.name, uses: nameOfUse(use) })}</li>
        ))}
      </ul>
      <p>
        {t(cut ? 'cut_them_out_here' : 'cut_them_out_first')}{' '}
        {s.can('streamers') && (
          <Link to={s.link('consent')} className="font-semibold underline underline-offset-4">
            {t('look_at_their_answers')}
          </Link>
        )}
      </p>
    </Notice>
  )
}
