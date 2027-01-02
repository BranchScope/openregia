import { useQuery } from '@tanstack/react-query'
import { Printer } from 'lucide-react'
import { useParams } from 'react-router'
import { api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { readable } from '@/public/color'
import { Button, Empty, ErrorBox, Loading, useTitle } from '@/ui'
import { NumbersPaper } from './numbers-paper'
import type { Numbers } from './numbers-paper'

interface Opened {
  station: string
  branding: { accent: string; logo: string }
  words: string
  contact: string
  page: Numbers
}

/** The numbers of a station, for who has the link. */
export function NumbersPage() {
  const { station, key } = useParams()
  const q = useQuery({ queryKey: ['numbers', station, key], retry: false, queryFn: () => api.get<Opened>(`/public/${station}/numbers/${key}`) })
  const d = q.data
  useTitle(d?.station ?? '')
  if (q.error) return <main className="mx-auto max-w-xl p-5">{(q.error as { status?: number }).status === 404 ? <Empty as="h1" title={t('this_link_does_not_work_any_more')}>{t('ask_the_station_for_a_new_one')}</Empty> : <ErrorBox error={q.error} retry={q.refetch} />}</main>
  if (!d) return <Loading rows={12} />
  return (
    <main className="mx-auto grid max-w-4xl gap-4 p-3 sm:p-6">
      <style>{`:root{--c-brand:${readable(d.branding.accent, '#000000', '#ffffff')}}@media screen{.dark{--c-brand:${readable(d.branding.accent, '#ffffff', '#15262a')}}}`}</style>
      <div className="flex justify-end print:hidden">
        <Button icon={<Printer className="size-4" />} onClick={() => print()}>
          {t('print_or_save_as_pdf')}
        </Button>
      </div>
      <NumbersPaper alone n={d.page} station={d.station} logo={d.branding.logo} words={d.words} contact={d.contact} />
    </main>
  )
}
