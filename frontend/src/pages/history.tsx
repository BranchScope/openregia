import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { dateTime, hour } from '@/lib/format'
import { useStation } from '@/lib/station'
import { Album, Checkbox, Empty, Loading, Page, Pager, Panel, SearchInput, Table, Tag, btn, cx } from '@/ui'
import { TrackLink } from '@/ui/track-link'
import { usePeriod } from '@/ui/period'

interface Row {
  id: number
  song_id: string
  media_id: number | null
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
      title={t('played_tracks')}
      actions={
        <a className={btn('soft')} href={`/api${s.base}/reports/timeline${qs({ ...f, format: 'csv' })}`}>
          <Download className="size-4" />
          {t('download_csv')}
        </a>
      }
    >
      <div className="flex flex-wrap items-center gap-x-5 gap-y-3">
        {picker}
        <SearchInput className="w-64" value={text} onChange={(v) => put('q', v)} placeholder={t('search_for_a_track')} />
        <Checkbox checked={jingles} onChange={setJingles} label={t('also_show_jingles_and_announcements')} />
      </div>
      <Panel flush title={q.data ? plural(q.data.total, 'n_plays') : undefined}>
        {!q.data ? (
          <Loading rows={8} />
        ) : !q.data.rows.length ? (
          <Empty title={t('nothing_in_this_period')}>{text ? t('no_track_matches_your_search') : t('the_station_didnt_broadcast_on_these')}</Empty>
        ) : (
          <Table head={[t('time'), t('track'), { label: t('album'), className: 'max-lg:hidden' }, { label: t('from'), className: 'max-md:hidden' }, { label: t('listeners'), className: 'text-right' }, { label: t('change'), className: 'text-right' }]}>
            {q.data.rows.map((r) => (
              <tr key={r.id} className={cx(!r.visible && 'text-muted')}>
                <td className="num whitespace-nowrap text-muted">{p.from === p.to ? hour(r.started_at, tz) : dateTime(r.started_at, tz)}</td>
                <td>
                  <p className="font-semibold">
                    <TrackLink of={r.media_id ?? r.song_id}>{r.title || t('untitled')}</TrackLink>
                  </p>
                  <p className="text-note text-muted">{r.artist}</p>
                  <Album name={r.album} className="mt-0.5 lg:hidden" />
                </td>
                <td className="max-w-64 max-lg:hidden">
                  <Album name={r.album} />
                </td>
                <td className="max-md:hidden">{r.request_id ? <Tag tone="brand">{t('request')}</Tag> : r.streamer ? <Tag tone="lamp">{r.streamer}</Tag> : r.playlist}</td>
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
