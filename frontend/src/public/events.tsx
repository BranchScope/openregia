import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import type { ReactNode } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { date, dayShort, hour, hourRange } from '@/lib/format'
import { Art, cx } from '@/ui'
import { Block } from './blocks'

export interface EventView {
  id: number
  title: string
  text: string
  starts_at: string
  ends_at: string
  place: string
  address: string
  tickets: string
  on_air: boolean
  canceled: boolean
  over: boolean
  art: string
  picture: boolean
  counted: boolean
  going: number
  /** Minutes before the start, while there is time to ask for the reminder. */
  remind: number
}
type Times = { starts_at: string; ends_at: string }

/** Saturday, June 1, 9:00 – 11:00 PM. Longer than a day, it says both days. */
export const eventTime = (x: Times, tz?: string) =>
  Date.parse(x.ends_at) - Date.parse(x.starts_at) < 86_400_000
    ? `${date(x.starts_at, { weekday: 'long', day: 'numeric', month: 'long', timeZone: tz })}, ${hourRange(x.starts_at, x.ends_at, tz)}`
    : `${dayShort(x.starts_at, tz)}, ${hour(x.starts_at, tz)} – ${dayShort(x.ends_at, tz)}, ${hour(x.ends_at, tz)}`

/** The events that are coming, from the nearest. The ones that are over are not here any more. */
export function Events({ short, tz, title, empty = null }: { short: string; tz: string; title?: string; empty?: ReactNode }) {
  const q = useQuery({ queryKey: ['pub', short, 'events'], refetchInterval: 300_000, queryFn: () => api.get<EventView[]>(`/public/${short}/agenda`) })
  if (!q.data?.length) return empty
  return (
    <Block title={title || t('events')} id="events">
      <ul className={cx('grid grid-cols-1 gap-x-8 gap-y-6', q.data.length > 1 && '@min-[48rem]:grid-cols-2')}>
        {q.data.map((x) => (
          <li key={x.id}>
            <Link to={`/${short}/event/${x.id}`} className="group flex items-start gap-4">
              <Art src={x.art} className={cx('size-28 rounded-panel @min-[30rem]:size-36', x.canceled && 'opacity-50')} />
              <span className="grid min-w-0 gap-1">
                <span className="text-sm font-bold first-letter:uppercase">{eventTime(x, tz)}</span>
                <strong className={cx('wide line-clamp-3 text-xl leading-tight font-extrabold group-hover:underline', x.canceled && 'line-through')}>{x.title}</strong>
                {x.canceled ? <span className="font-bold">{t('event_canceled')}</span> : x.place ? <span className="line-clamp-2 text-sm">{x.place}</span> : x.on_air && <span className="text-sm">{t('event_on_air')}</span>}
                {x.going > 0 && !x.canceled && <span className="text-sm text-muted">{plural(x.going, 'n_will_be_there')}</span>}
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </Block>
  )
}
