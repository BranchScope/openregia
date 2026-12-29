import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Headphones, Unplug } from 'lucide-react'
import { Suspense, lazy, useState } from 'react'
import { api, qs } from '@/lib/api'
import { country, dateTime, plural, span } from '@/lib/format'
import { useNow, useStation } from '@/lib/station'
import type { Listener } from '@/lib/types'
import { Empty, IconButton, Loading, Page, Pager, Panel, Segmented, Select, Table, btn, useAction } from '@/ui'
import { usePeriod } from '@/ui/period'
import type { Place } from '@/ui/world-map'

const WorldMap = lazy(() => import('@/ui/world-map'))
const place = (l: Listener) => (l.country ? [l.city, country(l.country)].filter(Boolean).join(', ') : 'Rete locale o sconosciuto')

export function ListenersPage() {
  const [tab, setTab] = useState<'now' | 'past'>('now')
  return (
    <Page
      title="Ascoltatori"
      actions={
        <Segmented
          label="Quando"
          value={tab}
          onChange={setTab}
          options={[
            { value: 'now', label: 'Adesso' },
            { value: 'past', label: 'Nel tempo' },
          ]}
        />
      }
    >
      {tab === 'now' ? <Now /> : <Past />}
    </Page>
  )
}

function Now() {
  const s = useStation()
  const qc = useQueryClient()
  const now = useNow()
  const { run } = useAction()
  const n = s.overview?.listeners
  const q = useQuery({ queryKey: [s.id, 'live-listeners', n], queryFn: () => api.get<Listener[]>(s.base + '/reports/listeners/live'), refetchInterval: 15_000, placeholderData: keepPreviousData })
  const rows = q.data ?? []
  return (
    <Panel title={q.data ? `${plural(rows.length, 'persona collegata', 'persone collegate')}` : 'Adesso'} flush>
      {!q.data ? (
        <Loading />
      ) : !rows.length ? (
        <Empty title="Nessuno in ascolto" icon={<Headphones />}>
          Condividi la pagina pubblica o il link di ascolto: chi si collega compare qui subito.
        </Empty>
      ) : (
        <Table head={['Da quanto', 'Con cosa', 'Dove', { label: 'Flusso', className: 'max-md:hidden' }, { label: 'Indirizzo IP', className: 'max-lg:hidden' }, '']}>
          {rows.map((l) => (
            <tr key={l.id}>
              <td className="num font-semibold whitespace-nowrap">{span((now - +new Date(l.started_at)) / 1000)}</td>
              <td title={l.user_agent}>
                {l.client || 'Lettore sconosciuto'}
                <span className="block text-[13px] text-muted">{l.os}</span>
              </td>
              <td>{place(l)}</td>
              <td className="max-md:hidden">{l.mount}</td>
              <td className="num text-muted max-lg:hidden">{l.ip || 'nascosto'}</td>
              <td className="text-right">
                {s.can('broadcast') && (
                  <IconButton label="Scollega" onClick={() => void run('k', () => api.del(`${s.base}/reports/listeners/live/${l.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'live-listeners'] })), 'Ascoltatore scollegato')}>
                    <Unplug className="size-4" />
                  </IconButton>
                )}
              </td>
            </tr>
          ))}
        </Table>
      )}
    </Panel>
  )
}

function Past() {
  const s = useStation()
  const [p, picker] = usePeriod('7')
  const [min, setMin] = useState('')
  const [offset, setOffset] = useState(0)
  const q = useQuery({ queryKey: [s.id, 'listeners', p, min, offset], placeholderData: keepPreviousData, queryFn: () => api.get<{ total: number; rows: Listener[] }>(`${s.base}/reports/listeners${qs({ ...p, min, limit: 50, offset })}`) })
  const map = useQuery({ queryKey: [s.id, 'map', p], placeholderData: keepPreviousData, queryFn: () => api.get<Place[] | null>(`${s.base}/reports/map${qs({ ...p })}`) })
  const tz = s.overview?.station.timezone
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        {picker}
        <Select aria-label="Durata minima" className="w-auto!" value={min} onChange={(e) => (setMin(e.target.value), setOffset(0))}>
          <option value="">Qualsiasi durata</option>
          <option value="60">Almeno un minuto</option>
          <option value="600">Almeno 10 minuti</option>
          <option value="3600">Almeno un'ora</option>
        </Select>
        <a className={btn('soft') + ' ml-auto'} href={`/api${s.base}/reports/listeners${qs({ ...p, min, format: 'csv' })}`}>
          <Download className="size-4" />
          Scarica CSV
        </a>
      </div>
      {!!map.data?.length && (
        <Panel title="Da dove ascoltano">
          <Suspense fallback={<Loading />}>
            <WorldMap places={map.data} />
          </Suspense>
        </Panel>
      )}
      <Panel title={q.data ? plural(q.data.total, 'ascolto', 'ascolti') : 'Ascolti'} flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.rows.length ? (
          <Empty title="Nessun ascolto nel periodo" icon={<Headphones />} />
        ) : (
          <Table head={['Inizio', 'Durata', 'Con cosa', 'Dove', { label: 'Flusso', className: 'max-md:hidden' }]}>
            {q.data.rows.map((l) => (
              <tr key={l.id}>
                <td className="num whitespace-nowrap">{dateTime(l.started_at, tz)}</td>
                <td className="num font-semibold whitespace-nowrap">{span(l.seconds)}</td>
                <td title={l.user_agent}>{[l.client, l.os].filter(Boolean).join(', ') || 'Sconosciuto'}</td>
                <td>{place(l)}</td>
                <td className="max-md:hidden">{l.mount}</td>
              </tr>
            ))}
          </Table>
        )}
        {q.data && <Pager total={q.data.total} limit={50} offset={offset} onChange={setOffset} />}
      </Panel>
    </>
  )
}
