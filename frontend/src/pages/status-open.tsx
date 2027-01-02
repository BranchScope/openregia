import { useQuery } from '@tanstack/react-query'
import { Rss } from 'lucide-react'
import { Link, useParams } from 'react-router'
import { api } from '@/lib/api'
import { dateTime, hour } from '@/lib/format'
import { t } from '@/lib/i18n'
import { readable } from '@/public/color'
import { Empty, ErrorBox, Loading, Notice, Panel, useTitle } from '@/ui'
import { Parts, Stops, Whole, Works } from '@/ui/how-it-is'
import type { HowItIs } from '@/ui/how-it-is'
import { Preferences } from '@/ui/preferences'

interface Opened {
  view: HowItIs
  branding: { accent: string; logo: string }
  page: boolean
}

/** How a station is doing, for everybody. */
export function StatusOpen() {
  const { station } = useParams()
  const q = useQuery({ queryKey: ['how-it-is', station], refetchInterval: 15_000, retry: false, queryFn: () => api.get<Opened>(`/public/${station}/status`) })
  const d = q.data
  const name = d?.view.name ?? ''
  useTitle(name && t('how_name_is_doing', { name }))
  const closed = (q.error as { status?: number } | null)?.status === 404
  if (closed || (q.error && !d)) return <main className="mx-auto max-w-xl p-5">{closed ? <Empty as="h1" title={t('this_page_is_not_open')}>{t('the_station_has_not_opened_it')}</Empty> : <ErrorBox error={q.error} retry={q.refetch} />}</main>
  if (!d) return <Loading rows={12} />
  const v = d.view
  return (
    <main className="mx-auto grid max-w-3xl grid-cols-[minmax(0,1fr)] gap-5 p-4 pb-10 sm:p-8">
      <style>{`:root{--c-brand:${readable(d.branding.accent, '#000000', '#ffffff')}}.dark{--c-brand:${readable(d.branding.accent, '#ffffff', '#15262a')}}`}</style>
      <header className="flex items-center gap-4 py-2">
        {d.branding.logo && <img src={d.branding.logo} alt="" className="size-14 rounded-ctl object-contain" />}
        <div className="min-w-0">
          <h1 className="wide text-2xl leading-tight font-extrabold wrap-anywhere">{t('how_name_is_doing', { name })}</h1>
          {d.page && (
            <Link to={`/${station}`} className="inline-flex min-h-9 items-center text-sm font-semibold underline underline-offset-4">
              {t('to_the_page_of_the_station')}
            </Link>
          )}
        </div>
      </header>
      {q.error && <Notice tone="amber">{t('this_page_does_not_answer_now', { time: hour(q.dataUpdatedAt) })}</Notice>}
      <Whole v={v} />
      {v.line && (
        <section className="grid gap-1 rounded-panel border border-line border-l-4 border-l-brand bg-surface p-5">
          <h2 className="text-sm font-bold">{t('from_the_station')}</h2>
          <p className="whitespace-pre-line wrap-anywhere">{v.line}</p>
          {v.line_at && <p className="text-note text-muted">{dateTime(v.line_at, v.zone)}</p>}
        </section>
      )}
      {!!v.works.length && (
        <Panel title={t('planned_maintenance')}>
          <Works v={v} />
        </Panel>
      )}
      <Panel title={t('the_last_ninety_days')}>
        <Parts v={v} />
      </Panel>
      <Panel title={t('what_stopped')}>
        <Stops v={v} />
      </Panel>
      <footer className="grid gap-3 border-t border-line pt-4 text-sm text-muted">
        <p>{v.spare ? t('another_server_is_ready') : t('this_page_is_on_the_same_server')}</p>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <a href={`/api/public/${station}/status/feed`} className="inline-flex min-h-9 items-center gap-2 font-semibold underline underline-offset-4">
            <Rss className="size-4" />
            {t('follow_it_as_a_feed')}
          </a>
          <Preferences className="text-muted" />
        </div>
      </footer>
    </main>
  )
}
