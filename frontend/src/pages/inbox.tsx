import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MessageSquare, X } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { ago, dateTime } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { SongRequest } from '@/lib/types'
import { Button, Empty, LinkButton, Loading, Page, Panel, Segmented, Table, useAction } from '@/ui'
import { mediaTitle } from '@/ui/song-picker'
import { Messages } from './studio'

export function InboxPage() {
  const s = useStation()
  const st = s.overview?.station
  return (
    <Page
      title={t('Messages and requests')}
      intro={t('What listeners send from the public page.')}
      actions={s.can('profile') && st && (!st.enable_messages || !st.enable_requests) && <LinkButton to={s.link('settings')}>{t('Turn on messages and requests')}</LinkButton>}
    >
      <Requests />
      {s.can('studio') && <Messages />}
    </Page>
  )
}

function Requests() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const [tab, setTab] = useState<'wait' | 'played'>('wait')
  const q = useQuery({ queryKey: [s.id, 'requests', tab], queryFn: () => api.get<SongRequest[]>(`${s.base}/reports/requests${qs({ status: tab === 'played' ? 'played' : '' })}`) })
  return (
    <Panel
      title={t('Requested tracks')}
      flush
      actions={
        <Segmented
          label={t('Which requests')}
          value={tab}
          onChange={setTab}
          options={[
            { value: 'wait', label: t('Waiting') },
            { value: 'played', label: t('Played|filter') },
          ]}
        />
      }
    >
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Empty title={tab === 'wait' ? t('No requests waiting') : t('No requests played')} icon={<MessageSquare />}>
          {s.overview?.station.enable_requests ? t('Requests join the queue automatically, within the limits you chose in the settings.') : t('Requests are turned off for this station.')}
        </Empty>
      ) : (
        <Table head={[t('Track'), t('From whom'), tab === 'wait' ? t('When') : t('Played|when'), '']}>
          {q.data.map((r) => (
            <tr key={r.id}>
              <td>
                <p className="font-semibold">{r.media ? mediaTitle(r.media) : t('Deleted track')}</p>
                <p className="text-[13px] text-muted">{r.media?.artist}</p>
              </td>
              <td className="max-w-80">
                <p>{r.name || t('Anonymous')}</p>
                {r.message && <p className="text-[13px] text-muted">«{r.message}»</p>}
              </td>
              <td className="whitespace-nowrap text-muted">{r.played_at ? dateTime(r.played_at) : ago(r.created_at)}</td>
              <td className="text-right">
                {tab === 'wait' && s.can('broadcast') && (
                  <Button small variant="plain" icon={<X className="size-4" />} onClick={() => void run('x', () => api.del(`${s.base}/reports/requests/${r.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'requests'] })), t('Request rejected'))}>
                    {t('Reject')}
                  </Button>
                )}
              </td>
            </tr>
          ))}
        </Table>
      )}
    </Panel>
  )
}
