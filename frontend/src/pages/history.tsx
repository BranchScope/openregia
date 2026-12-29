import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { dateTime, hour, plural } from '@/lib/format'
import { useStation } from '@/lib/station'
import { Checkbox, Empty, Loading, Page, Pager, Panel, SearchInput, Table, Tag, btn, cx } from '@/ui'
import { usePeriod } from '@/ui/period'

interface Row {
  id: number
  title: string
  artist: string
  album: string
  started_at: string
  listeners_start: number
  delta: number
  playlist: string
  streamer: string
  request_id: number | null
  visible: boolean
}
export function HistoryPage() {
  const s = useStation()
  const [sp, setSp] = useSearchParams()
  const [p, picker] = usePeriod('oggi')
  const text = sp.get('q') ?? ''
  const [jingles, setJingles] = useState(false)
  const offset = Number(sp.get('da') ?? 0)
  const put = (k: string, v: string) => {
    const n = new URLSearchParams(sp)
    if (k !== 'da') n.delete('da')
    v ? n.set(k, v) : n.delete(k)
    setSp(n, { replace: true })
  }
  const f = { ...p, q: text, jingles }
  const q = useQuery({ queryKey: [s.id, 'history', f, offset], placeholderData: keepPreviousData, refetchInterval: 60_000, queryFn: () => api.get<{ total: number; rows: Row[] }>(`${s.base}/reports/timeline${qs({ ...f, limit: 100, offset })}`) })
  const tz = s.overview?.station.timezone
  return (
    <Page
      title="Brani trasmessi"
      actions={
        <a className={btn('soft')} href={`/api${s.base}/reports/timeline${qs({ ...f, format: 'csv' })}`}>
          <Download className="size-4" />
          Scarica CSV
        </a>
      }
    >
      <div className="flex flex-wrap items-center gap-x-5 gap-y-3">
        {picker}
        <SearchInput className="w-64" value={text} onChange={(v) => put('q', v)} placeholder="Cerca un brano" />
        <Checkbox checked={jingles} onChange={setJingles} label="Mostra anche jingle e annunci" />
      </div>
      <Panel flush title={q.data ? plural(q.data.total, 'passaggio', 'passaggi') : undefined}>
        {!q.data ? (
          <Loading rows={8} />
        ) : !q.data.rows.length ? (
          <Empty title="Niente in questo periodo">{text ? 'Nessun brano corrisponde alla ricerca.' : 'In questi giorni la stazione non ha trasmesso.'}</Empty>
        ) : (
          <Table head={['Ora', 'Brano', { label: 'Da', className: 'max-md:hidden' }, { label: 'Ascoltatori', className: 'text-right' }, { label: 'Variazione', className: 'text-right' }]}>
            {q.data.rows.map((r) => (
              <tr key={r.id} className={cx(!r.visible && 'text-muted')}>
                <td className="num whitespace-nowrap text-muted">{p.from === p.to ? hour(r.started_at, tz) : dateTime(r.started_at, tz)}</td>
                <td>
                  <p className="font-semibold">{r.title || 'Senza titolo'}</p>
                  <p className="text-[13px] text-muted">{r.artist}</p>
                </td>
                <td className="max-md:hidden">{r.request_id ? <Tag tone="brand">Richiesta</Tag> : r.streamer ? <Tag tone="lamp">{r.streamer}</Tag> : r.playlist}</td>
                <td className="num text-right">{r.listeners_start}</td>
                <td className="num text-right">{r.delta > 0 ? `+${r.delta}` : r.delta || '–'}</td>
              </tr>
            ))}
          </Table>
        )}
        {q.data && <Pager total={q.data.total} limit={100} offset={offset} onChange={(o) => put('da', o ? String(o) : '')} />}
      </Panel>
    </Page>
  )
}
