import { useQuery } from '@tanstack/react-query'
import { KeyRound, Mic, UserRound } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { dateTime } from '@/lib/format'
import { t } from '@/lib/i18n'
import { Button, Empty, ErrorBox, Loading, Panel, Table, Tag } from '@/ui'

interface Row {
  kind: 'user' | 'dj' | 'key'
  id: string
  name: string
  what: string
  station?: string
  from: string | null
  until: string | null
  state: 'now' | 'later' | 'ended'
  live: boolean
}
const ICONS = { user: UserRound, dj: Mic, key: KeyRound }
const KINDS = { user: () => t('person'), dj: () => t('dj'), key: () => t('api_key') }

/** People, DJs and API keys: who comes in now, and until when. First who is about to leave. */
export function WhoComesIn() {
  const q = useQuery({ queryKey: ['users', 'access'], queryFn: () => api.get<Row[]>('/access') })
  const [all, setAll] = useState(false)
  const rank = (x: Row) => (x.state === 'ended' ? 3 : x.until ? 0 : x.from && x.state === 'later' ? 1 : 2)
  const some = (q.data ?? []).filter((x) => x.from || x.until)
  const rows = [...(all ? (q.data ?? []) : some)].sort((a, b) => rank(a) - rank(b) || (a.until ?? '').localeCompare(b.until ?? '') * (a.state === 'ended' ? -1 : 1))
  return (
    <Panel
      flush
      title={t('who_comes_in_now_and_until_when')}
      actions={
        !!q.data?.length && (
          <Button small onClick={() => setAll(!all)} aria-pressed={all}>
            {all ? t('only_who_has_an_end') : t('everybody')}
          </Button>
        )
      }
    >
      {q.error ? (
        <ErrorBox error={q.error} />
      ) : !q.data ? (
        <Loading />
      ) : !rows.length ? (
        <Empty title={t('nobody_has_an_end')} icon={<UserRound />}>
          {t('choose_it_in_the_account_the_dj_or_the_key')}
        </Empty>
      ) : (
        <Table head={[t('who_comes_in'), { label: t('comes_in_as'), className: 'max-sm:hidden' }, t('until_when')]}>
          {rows.map((x) => {
            const Icon = ICONS[x.kind]
            return (
              <tr key={x.kind + x.id + x.what} className="row-hover">
                <td>
                  <p className="flex items-center gap-2 font-semibold">
                    <Icon className="size-4 shrink-0 text-muted" aria-label={KINDS[x.kind]()} />
                    <span className="min-w-0 break-words">{x.name}</span>
                    {x.live && <Tag tone="lamp">{t('on_air')}</Tag>}
                  </p>
                  <p className="text-note text-muted sm:hidden">{x.what}</p>
                </td>
                <td className="text-muted max-sm:hidden">{x.what}</td>
                <td>
                  {x.state === 'ended' ? (
                    <span className="text-muted">{x.live ? t('until_the_end_of_this_live') : t('ended_at_time', { time: dateTime(x.until!) })}</span>
                  ) : (
                    <>
                      {x.until ? dateTime(x.until) : <span className="text-muted">{t('goes_on_without_an_end')}</span>}
                      {x.state === 'later' && <span className="block text-note text-muted">{t('from_this_time', { time: dateTime(x.from!) })}</span>}
                    </>
                  )}
                </td>
              </tr>
            )
          })}
        </Table>
      )}
    </Panel>
  )
}
