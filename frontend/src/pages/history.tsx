import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { dateTime, hour } from '@/lib/format'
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
  const [p, picker] = usePeriod('today')
  const text = sp.get('q') ?? ''
  const [jingles, setJingles] = useState(false)
  const offset = Number(sp.get('offset') ?? 0)
  const put = (k: string, v: string) => {
    const n = new URLSearchParams(sp)
    if (k !== 'offset') n.delete('offset')
    v ? n.set(k, v) : n.delete(k)
    setSp(n, { replace: true })
  }
  const f = { ...p, q: text, jingles }
  const q = useQuery({ queryKey: [s.id, 'history', f, offset], placeholderData: keepPreviousData, refetchInterval: 60_000, queryFn: () => api.get<{ total: number; rows: Row[] }>(`${s.base}/reports/timeline${qs({ ...f, limit: 100, offset })}`) })
  const tz = s.overview?.station.timezone
  return (
    <Page
      title={t('Played tracks')}
      actions={
        <a className={btn('soft')} href={`/api${s.base}/reports/timeline${qs({ ...f, format: 'csv' })}`}>
          <Download className="size-4" />
          {t('Download CSV')}
        </a>
      }
    >
      <div className="flex flex-wrap items-center gap-x-5 gap-y-3">
        {picker}
        <SearchInput className="w-64" value={text} onChange={(v) => put('q', v)} placeholder={t('Search for a track')} />
        <Checkbox checked={jingles} onChange={setJingles} label={t('Also show jingles and announcements')} />
      </div>
      <Panel flush title={q.data ? plural(q.data.total, '{n} play', '{n} plays') : undefined}>
        {!q.data ? (
          <Loading rows={8} />
        ) : !q.data.rows.length ? (
          <Empty title={t('Nothing in this period')}>{text ? t('No track matches your search.') : t("The station didn't broadcast on these days.")}</Empty>
        ) : (
          <Table head={[t('Time'), t('Track'), { label: t('From'), className: 'max-md:hidden' }, { label: t('Listeners'), className: 'text-right' }, { label: t('Change'), className: 'text-right' }]}>
            {q.data.rows.map((r) => (
              <tr key={r.id} className={cx(!r.visible && 'text-muted')}>
                <td className="num whitespace-nowrap text-muted">{p.from === p.to ? hour(r.started_at, tz) : dateTime(r.started_at, tz)}</td>
                <td>
                  <p className="font-semibold">{r.title || t('Untitled')}</p>
                  <p className="text-[13px] text-muted">{r.artist}</p>
                </td>
                <td className="max-md:hidden">{r.request_id ? <Tag tone="brand">{t('Request')}</Tag> : r.streamer ? <Tag tone="lamp">{r.streamer}</Tag> : r.playlist}</td>
                <td className="num text-right">{r.listeners_start}</td>
                <td className="num text-right">{r.delta > 0 ? `+${r.delta}` : r.delta || '–'}</td>
              </tr>
            ))}
          </Table>
        )}
        {q.data && <Pager total={q.data.total} limit={100} offset={offset} onChange={(o) => put('offset', o ? String(o) : '')} />}
      </Panel>
    </Page>
  )
}
