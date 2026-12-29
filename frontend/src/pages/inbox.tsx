import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MessageSquare, X } from 'lucide-react'
import { useState } from 'react'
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
      title="Messaggi e richieste"
      intro="Quello che gli ascoltatori mandano dalla pagina pubblica."
      actions={s.can('profile') && st && (!st.enable_messages || !st.enable_requests) && <LinkButton to={s.link('impostazioni')}>Attiva messaggi e richieste</LinkButton>}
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
      title="Brani richiesti"
      flush
      actions={
        <Segmented
          label="Quali richieste"
          value={tab}
          onChange={setTab}
          options={[
            { value: 'wait', label: 'In attesa' },
            { value: 'played', label: 'Trasmesse' },
          ]}
        />
      }
    >
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Empty title={tab === 'wait' ? 'Nessuna richiesta in attesa' : 'Nessuna richiesta trasmessa'} icon={<MessageSquare />}>
          {s.overview?.station.enable_requests ? 'Le richieste entrano in coda da sole, rispettando i limiti che hai scelto nelle impostazioni.' : 'Le richieste sono disattivate per questa stazione.'}
        </Empty>
      ) : (
        <Table head={['Brano', 'Da chi', tab === 'wait' ? 'Quando' : 'Trasmessa', '']}>
          {q.data.map((r) => (
            <tr key={r.id}>
              <td>
                <p className="font-semibold">{r.media ? mediaTitle(r.media) : 'Brano eliminato'}</p>
                <p className="text-[13px] text-muted">{r.media?.artist}</p>
              </td>
              <td className="max-w-80">
                <p>{r.name || 'Anonimo'}</p>
                {r.message && <p className="text-[13px] text-muted">«{r.message}»</p>}
              </td>
              <td className="whitespace-nowrap text-muted">{r.played_at ? dateTime(r.played_at) : ago(r.created_at)}</td>
              <td className="text-right">
                {tab === 'wait' && s.can('broadcast') && (
                  <Button small variant="plain" icon={<X className="size-4" />} onClick={() => void run('x', () => api.del(`${s.base}/reports/requests/${r.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'requests'] })), 'Richiesta rifiutata')}>
                    Rifiuta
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
