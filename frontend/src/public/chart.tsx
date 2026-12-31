import { useQuery } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Minus } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { date, hour } from '@/lib/format'
import type { ChartRow } from '@/lib/types'
import { Art, cx } from '@/ui'
import { Block } from './blocks'

/** How a track moved since the week before. */
export function Move({ r }: { r: Pick<ChartRow, 'place' | 'was'> }) {
  const n = r.was - r.place
  if (!r.was) return <span className="text-note font-bold text-brand-ink">{t('new_in_the_chart')}</span>
  return (
    <span className={cx('num inline-flex items-center gap-0.5 text-note font-semibold', n > 0 ? 'text-ok' : 'text-muted')} title={t('it_was_at_number_n', { n: r.was })}>
      {n > 0 ? <ArrowUp className="size-3.5" aria-hidden /> : n < 0 ? <ArrowDown className="size-3.5" aria-hidden /> : <Minus className="size-3.5" aria-hidden />}
      <span className="sr-only">{t('it_was_at_number_n', { n: r.was })}</span>
      {n !== 0 && <span aria-hidden>{Math.abs(n)}</span>}
    </span>
  )
}

/** The weekly chart: the first three stand out, the others follow. */
export function Chart({ short, tz, title, empty }: { short: string; tz: string; title?: string; empty: ReactNode }) {
  const c = useQuery({ queryKey: ['pub', short, 'chart'], refetchInterval: 10 * 60_000, queryFn: () => api.get<{ rows: ChartRow[]; made_at?: string; next: string } | null>(`/public/${short}/chart`) }).data
  const [all, setAll] = useState(false)
  if (!c?.rows.length) return empty
  const [top, rest] = [c.rows.slice(0, 3), c.rows.slice(3)]
  return (
    <Block id="chart" title={title || t('weekly_chart')}>
      <p className="text-sm text-muted">
        {t('the_tracks_people_liked_most', { day: date(c.made_at!, { day: 'numeric', month: 'long', timeZone: tz }) })} {t('the_next_one_comes_out', { day: date(c.next, { weekday: 'long', timeZone: tz }), time: hour(c.next, tz) })}
      </p>
      <ol className="grid gap-3 @min-[40rem]:grid-cols-3">
        {top.map((r) => (
          <li key={r.place} className="flex min-w-0 items-center gap-3 @min-[40rem]:grid @min-[40rem]:content-start">
            <span className="relative shrink-0">
              <Art src={r.art} className="size-20 rounded-panel @min-[40rem]:size-auto @min-[40rem]:w-full" />
              <span className="wide num absolute -bottom-2 left-2 grid size-9 place-items-center rounded-full bg-brand text-lg font-extrabold text-on-brand">{r.place}</span>
            </span>
            <span className="min-w-0 flex-1 @min-[40rem]:pt-2">
              <strong className="block truncate">{r.title}</strong>
              <span className="block truncate text-sm text-muted">{r.artist}</span>
              <span className="flex items-center gap-2 text-note text-muted">
                <Move r={r} /> {plural(r.weeks, 'n_weeks_in_the_chart')}
              </span>
            </span>
          </li>
        ))}
      </ol>
      {!!rest.length && (
        <ol start={4} className="grid gap-x-10 @min-[48rem]:grid-cols-2">
          {(all ? rest : rest.slice(0, 7)).map((r) => (
            <li key={r.place} className="flex items-center gap-3 border-t border-line py-2">
              <span className="wide num w-7 text-right text-lg font-extrabold">{r.place}</span>
              <Art src={r.art} className="size-11 rounded-ctl" />
              <span className="min-w-0 flex-1">
                <span className="block truncate font-semibold">{r.title}</span>
                <span className="block truncate text-sm text-muted">{r.artist}</span>
              </span>
              <Move r={r} />
            </li>
          ))}
        </ol>
      )}
      {rest.length > 7 && !all && (
        <button className="min-h-10 justify-self-start text-sm font-semibold underline underline-offset-4" onClick={() => setAll(true)}>
          {t('the_whole_chart')}
        </button>
      )}
    </Block>
  )
}
