import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MessageSquare, X } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { ago, dateTime } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { SongRequest } from '@/lib/types'
import { Button, Empty, LinkButton, Loading, Page, Panel, Segmented, Table, Tag, useAction } from '@/ui'
import { Dedications } from '@/ui/dedications'
import { mediaTitle } from '@/ui/song-picker'
import { Messages } from './studio'

export function InboxPage() {
  const s = useStation()
  const st = s.overview?.station
  return (
    <Page
      title={t('messages_and_requests')}
      intro={t('what_listeners_send_from_the_public')}
      actions={s.can('profile') && st && (!st.enable_messages || !st.enable_requests) && <LinkButton to={s.link('settings')}>{t('turn_on_messages_and_requests')}</LinkButton>}
    >
      <Dedications />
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
      title={t('requested_tracks')}
      flush
      actions={
        <Segmented
          label={t('which_requests')}
          value={tab}
          onChange={setTab}
          options={[
            { value: 'wait', label: t('waiting') },
            { value: 'played', label: t('played_filter') },
          ]}
        />
      }
    >
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Empty title={tab === 'wait' ? t('no_requests_waiting') : t('no_requests_played')} icon={<MessageSquare />}>
          {s.overview?.station.enable_requests ? t('requests_join_the_queue_automatically_within') : t('requests_are_turned_off')}
        </Empty>
      ) : (
        <Table head={[t('track'), t('from_whom'), tab === 'wait' ? t('when') : t('played_when'), '']}>
          {q.data.map((r) => (
            <tr key={r.id}>
              <td>
                <p className="font-semibold">{r.media ? mediaTitle(r.media) : t('deleted_track')}</p>
                <p className="text-note text-muted">{r.media?.artist}</p>
              </td>
              <td className="max-w-80">
                <p>{r.name || t('anonymous')}</p>
                {r.message && <p className="text-note text-muted">{t('quoted_text', { text: r.message })}</p>}
                {r.message && r.approved && <Tag tone="ok">{t('for_everybody')}</Tag>}
              </td>
              <td className="whitespace-nowrap text-muted">{r.played_at ? dateTime(r.played_at) : ago(r.created_at)}</td>
              <td className="text-right">
                {tab === 'wait' && s.can('broadcast') && (
                  <Button small variant="plain" icon={<X className="size-4" />} onClick={() => void run('x', () => api.del(`${s.base}/reports/requests/${r.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'requests'] })), t('request_rejected'))}>
                    {t('reject')}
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
