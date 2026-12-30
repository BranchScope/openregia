import { useQuery } from '@tanstack/react-query'
import { Loader2, RefreshCw } from 'lucide-react'
import { api } from '@/lib/api'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { HealthCheck } from '@/lib/types'
import { Button, ErrorBox, Page, Panel } from '@/ui'
import { Checks, levels } from './overview'

interface Group {
  name: string
  checks: HealthCheck[]
}
/** One button that tries everything for real, and says in plain words what to fix. */
export function CheckupPage() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'checkup'], queryFn: () => api.post<Group[]>(`${s.base}/checkup`), staleTime: Infinity, gcTime: 0, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false })
  const all = q.data?.flatMap((g) => g.checks) ?? []
  const wrong = all.filter((c) => c.level === 'error' || c.level === 'warning').length
  return (
    <Page
      title={t('check_up')}
      intro={t('openregia_listens_to_your_radio')}
      actions={
        <Button icon={<RefreshCw className="size-4" />} busy={q.isFetching} onClick={() => void q.refetch()}>
          {t('try_everything_again')}
        </Button>
      }
    >
      {q.isFetching ? (
        <p role="status" className="flex items-center gap-3 text-lg font-semibold">
          <Loader2 className="size-6 animate-spin text-brand-ink" /> {t('trying_everything_it_takes_a_few_seconds')}
        </p>
      ) : q.error ? (
        <ErrorBox error={q.error} />
      ) : (
        <>
          <p role="status" className="flex items-center gap-3 text-lg font-semibold">
            {wrong ? levels.warning.icon : levels.ok.icon}
            {wrong ? plural(wrong, 'n_things_to_look_at') : t('everything_is_fine')}
          </p>
          {q.data?.map((g) => (
            <Panel key={g.name} title={g.name} flush>
              <Checks list={g.checks} />
            </Panel>
          ))}
        </>
      )}
    </Page>
  )
}
