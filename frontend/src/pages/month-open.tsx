import { useQuery } from '@tanstack/react-query'
import { Printer } from 'lucide-react'
import { useParams, useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { t } from '@/lib/i18n'
import { readable } from '@/public/color'
import { Button, Empty, ErrorBox, Loading, Select, useTitle } from '@/ui'
import { MonthPaper, monthName } from './month-paper'
import type { SponsorMonth, StationMonth } from './month-paper'

interface Opened {
  station: string
  branding: { accent: string; logo: string }
  sponsor: boolean
  months: string[]
  page: StationMonth | SponsorMonth | null
}

/** What a private link opens: the months of a station, or those of a sponsor. */
export function MonthPage() {
  const { station, key } = useParams()
  const [params, set] = useSearchParams()
  const q = useQuery({ queryKey: ['month', station, key, params.get('m')], retry: false, queryFn: () => api.get<Opened>(`/public/${station}/month/${key}${qs({ m: params.get('m') })}`) })
  const d = q.data
  useTitle(d ? (d.page ? `${monthName(d.page.month)}, ${d.station}` : d.station) : '')
  if (q.error) return <main className="mx-auto max-w-xl p-5">{(q.error as { status?: number }).status === 404 ? <Empty as="h1" title={t('this_link_does_not_work_any_more')}>{t('ask_the_station_for_a_new_one')}</Empty> : <ErrorBox error={q.error} retry={q.refetch} />}</main>
  if (!d) return <Loading rows={12} />
  return (
    <main className="mx-auto grid max-w-4xl gap-4 p-3 sm:p-6">
      <style>{`:root{--c-brand:${readable(d.branding.accent, '#000000', '#ffffff')}}@media screen{.dark{--c-brand:${readable(d.branding.accent, '#ffffff', '#15262a')}}}`}</style>
      {d.page ? (
        <>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <Select aria-label={t('month')} className="w-auto!" value={d.page.month} onChange={(e) => set((o) => (o.set('m', e.target.value), o), { replace: true })}>
              {d.months.map((m) => (
                <option key={m} value={m}>
                  {monthName(m)}
                </option>
              ))}
            </Select>
            <Button icon={<Printer className="size-4" />} onClick={() => print()}>
              {t('print_or_save_as_pdf')}
            </Button>
          </div>
          <MonthPaper alone m={d.page} name={d.station} logo={d.branding.logo} />
        </>
      ) : (
        <Empty title={t('no_month_to_show_yet')}>{t('the_first_page_is_ready_when_the_month_is_over')}</Empty>
      )}
    </main>
  )
}
