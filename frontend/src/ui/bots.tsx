import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Power } from 'lucide-react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useMe } from '@/lib/station'
import type { Updates } from '@/pages/updates'
import { Button, CopyText, Notice, Tag, useAction } from '.'

/** Said where the voice or the calls are needed and their container is off, with the ways to turn it on. */
export function BotsOff({ text }: { text: string }) {
  const admin = !!useMe().data?.user.is_admin
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const u = useQuery({ queryKey: ['updates'], enabled: admin, queryFn: () => api.get<Updates>('/system/updates'), refetchInterval: (x) => (x.state.data?.bots === 'running' ? 3000 : 60_000) }).data
  const starting = u?.bots === 'running' || u?.bots === 'done'
  return (
    <Notice>
      <p>{text}</p>
      <div className="my-2 flex max-w-full flex-wrap items-center gap-2">
        <CopyText text="./openregia.sh bots on" />
        {admin && <Tag>{t('recommended')}</Tag>}
      </div>
      <p>{t('the_first_time_it_downloads_300_mb')}</p>
      {u &&
        (u.way === 'button' ? (
          <div className="mt-3 grid justify-items-start gap-1.5">
            <Button small busy={starting || busy === 'bots'} icon={<Power className="size-4" />} onClick={() => run('bots', async () => qc.setQueryData(['updates'], await api.post<Updates>('/system/bots', { on: true })))}>
              {starting ? t('it_is_starting') : t('turn_it_on_from_here')}
            </Button>
            <p>{u.bots === 'failed' ? t('it_did_not_start_the_command') : t('from_the_server_you_see_what')}</p>
          </div>
        ) : (
          <details className="mt-3">
            <summary className="cursor-pointer font-semibold">{t('i_want_a_button_here')}</summary>
            <p className="mt-1">{t('only_a_helper_of_its_own')}</p>
            <div className="mt-2 w-fit max-w-full">
              <CopyText text="./openregia.sh updates on" />
            </div>
          </details>
        ))}
    </Notice>
  )
}
