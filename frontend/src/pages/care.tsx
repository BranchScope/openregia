import { useQueries } from '@tanstack/react-query'
import { BookSearch, ChevronRight, CopyCheck, MicVocal, ScanSearch } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import { int } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { LinkButton, Page, Panel, Tag } from '@/ui'

interface State {
  search: { mode: string; done: number; total: number; new?: number }
  counts?: { all?: number; open?: number }
  total: number
}

/** What can be done to keep the library in good order, and how far each thing is. */
export function CarePage() {
  const s = useStation()
  const jobs: { at: string; from: string; icon: ReactNode; name: string; help: string }[] = [
    { at: 'doubles', from: 'doubles', icon: <CopyCheck />, name: t('duplicates'), help: t('care_doubles') },
    { at: 'xray', from: 'xray', icon: <ScanSearch />, name: t('xray_of_your_files'), help: t('care_xray') },
    { at: 'missing', from: 'details', icon: <BookSearch />, name: t('missing_details'), help: t('care_missing') },
    { at: 'singing', from: 'singing', icon: <MicVocal />, name: t('where_the_singing_starts'), help: t('care_singing') },
  ]
  const states = useQueries({
    queries: jobs.map((j) => ({
      queryKey: [s.id, 'media', 'care', j.at],
      queryFn: () => api.get<State>(`${s.base}/media/${j.from}?limit=1`),
      refetchInterval: (q: { state: { data?: State } }) => (running(q.state.data) ? 5000 : false) as number | false,
    })),
  })
  return (
    <Page title={t('tidy_up_the_library')} intro={t('care_intro')}>
      <Panel flush>
        <ul className="divide-y divide-line">
          {jobs.map((j, i) => (
            <li key={j.at}>
              <Link to={s.link('music/' + j.at)} className="flex items-center gap-4 px-5 py-4 hover:bg-brand-soft/40">
                <span className="text-muted [&>svg]:size-5">{j.icon}</span>
                <span className="grid min-w-0 flex-1 gap-x-4 gap-y-1 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center">
                  <span className="grid gap-0.5">
                    <span className="font-semibold">{j.name}</span>
                    <span className="max-w-[68ch] text-sm text-muted">{j.help}</span>
                  </span>
                  <How at={j.at} state={states[i].data} />
                </span>
                <ChevronRight className="size-4 shrink-0 text-muted" />
              </Link>
            </li>
          ))}
        </ul>
      </Panel>
    </Page>
  )
}

const running = (x?: State) => !!x && x.search.done < x.search.total && (!!x.search.mode || x.search.new !== undefined)

function How({ at, state: x }: { at: string; state?: State }) {
  if (!x) return <span />
  const left = at === 'xray' ? (x.counts?.all ?? 0) : at === 'missing' ? (x.counts?.open ?? 0) : x.total
  return (
    <span className="num flex flex-wrap items-center gap-2 text-sm">
      {running(x) && <Tag tone="brand">{t('care_at_work', { percent: int((100 * x.search.done) / x.search.total) })}</Tag>}
      {left > 0 ? (
        <Tag tone="amber">{plural(left, at === 'singing' ? 'n_to_check' : 'n_to_decide')}</Tag>
      ) : (
        !running(x) && <span className="text-muted">{(at === 'missing' ? x.search.new === 0 : x.search.total > 0 && x.search.done >= x.search.total) ? t('all_good') : t('not_done_yet')}</span>
      )}
    </span>
  )
}

/** From one of these pages to the others. */
export function CareLink() {
  const s = useStation()
  return <LinkButton to={s.link('music/care')}>{t('tidy_up_the_library')}</LinkButton>
}
