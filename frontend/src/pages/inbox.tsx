import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, MessageSquare, X } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { ago, dateTime } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { SongRequest } from '@/lib/types'
import { Album, Button, Empty, LinkButton, Loading, Page, Panel, Segmented, Tag, useAction } from '@/ui'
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
  const { run, busy } = useAction()
  const [tab, setTab] = useState<'wait' | 'played'>('wait')
  const q = useQuery({ queryKey: [s.id, 'requests', tab], queryFn: () => api.get<SongRequest[]>(`${s.base}/reports/requests${qs({ status: tab === 'played' ? 'played' : '' })}`) })
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'requests'] })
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
          {s.overview?.station.enable_requests ? t('requests_wait_for_your_yes') : t('requests_are_turned_off')}
        </Empty>
      ) : (
        <ul>
          {q.data.map((r) => (
            <li key={r.id} className="grid items-center gap-x-4 gap-y-2 border-b border-line/60 px-5 py-3 text-sm last:border-0 max-sm:px-4 md:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)_7rem_13rem]">
              <div className="min-w-0">
                <p className="font-semibold">{r.media ? mediaTitle(r.media) : t('deleted_track')}</p>
                <p className="text-note text-muted">{r.media?.artist}</p>
                <Album name={r.media?.album} className="mt-0.5" />
              </div>
              <div className="min-w-0">
                <p className="break-words">{r.name ? t('from_name', { name: r.name }) : t('anonymous')}</p>
                {r.message && <p className="text-note text-muted">{t('quoted_text', { text: r.message })}</p>}
                {tab === 'wait' && r.accepted && <Tag tone="ok">{t('approved_in_the_queue')}</Tag>}
                {r.message && r.approved && <Tag tone="ok">{t('for_everybody')}</Tag>}
              </div>
              <p className="text-note text-muted">{r.played_at ? t('played_at_when', { when: dateTime(r.played_at) }) : ago(r.created_at)}</p>
              <div>
                {tab === 'wait' && s.can('broadcast') && (
                  <div className="flex flex-wrap gap-2 md:justify-end">
                    {!r.accepted && (
                      <Button small variant="primary" busy={busy === `yes${r.id}`} icon={<Check className="size-4" />} onClick={() => void run(`yes${r.id}`, () => api.post(`${s.base}/reports/requests/${r.id}/accept`).then(again), t('request_approved'))}>
                        {t('approve')}
                      </Button>
                    )}
                    <Button small busy={busy === `no${r.id}`} icon={<X className="size-4" />} onClick={() => void run(`no${r.id}`, () => api.del(`${s.base}/reports/requests/${r.id}`).then(again), t('request_rejected'))}>
                      {t('reject')}
                    </Button>
                  </div>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}
