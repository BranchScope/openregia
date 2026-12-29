import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Headphones, Unplug } from 'lucide-react'
import { Suspense, lazy, useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { country, dateTime, span } from '@/lib/format'
import { useNow, useStation } from '@/lib/station'
import type { Listener } from '@/lib/types'
import { Empty, IconButton, Loading, Page, Pager, Panel, Segmented, Select, Table, btn, useAction } from '@/ui'
import { usePeriod } from '@/ui/period'
import type { Place } from '@/ui/world-map'

const WorldMap = lazy(() => import('@/ui/world-map'))
const place = (l: Listener) => (l.country ? [l.city, country(l.country)].filter(Boolean).join(', ') : t('Local network or unknown'))

export function ListenersPage() {
  const [tab, setTab] = useState<'now' | 'past'>('now')
  return (
    <Page
      title={t('Listeners')}
      actions={
        <Segmented
          label={t('When')}
          value={tab}
          onChange={setTab}
          options={[
            { value: 'now', label: t('Now') },
            { value: 'past', label: t('Over time') },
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
    <Panel title={q.data ? `${plural(rows.length, '{n} person connected', '{n} people connected')}` : t('Now')} flush>
      {!q.data ? (
        <Loading />
      ) : !rows.length ? (
        <Empty title={t('Nobody is listening')} icon={<Headphones />}>
          {t('Share the public page or the listening link: anyone who connects shows up here right away.')}
        </Empty>
      ) : (
        <Table head={[t('For how long'), t('With what'), t('Where'), { label: t('Stream'), className: 'max-md:hidden' }, { label: t('IP address'), className: 'max-lg:hidden' }, '']}>
          {rows.map((l) => (
            <tr key={l.id}>
              <td className="num font-semibold whitespace-nowrap">{span((now - +new Date(l.started_at)) / 1000)}</td>
              <td title={l.user_agent}>
                {l.client || t('Unknown player')}
                <span className="block text-[13px] text-muted">{l.os}</span>
              </td>
              <td>{place(l)}</td>
              <td className="max-md:hidden">{l.mount}</td>
              <td className="num text-muted max-lg:hidden">{l.ip || t('hidden')}</td>
              <td className="text-right">
                {s.can('broadcast') && (
                  <IconButton label={t('Sign out')} onClick={() => void run('k', () => api.del(`${s.base}/reports/listeners/live/${l.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'live-listeners'] })), t('Listener disconnected'))}>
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
        <Select aria-label={t('Minimum length')} className="w-auto!" value={min} onChange={(e) => (setMin(e.target.value), setOffset(0))}>
          <option value="">{t('Any length')}</option>
          <option value="60">{t('At least a minute')}</option>
          <option value="600">{t('At least 10 minutes')}</option>
          <option value="3600">{t('At least an hour')}</option>
        </Select>
        <a className={btn('soft') + ' ml-auto'} href={`/api${s.base}/reports/listeners${qs({ ...p, min, format: 'csv' })}`}>
          <Download className="size-4" />
          {t('Download CSV')}
        </a>
      </div>
      {!!map.data?.length && (
        <Panel title={t('Where people listen from')}>
          <Suspense fallback={<Loading />}>
            <WorldMap places={map.data} />
          </Suspense>
        </Panel>
      )}
      <Panel title={q.data ? plural(q.data.total, '{n} listen', '{n} listens') : t('Listens')} flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.rows.length ? (
          <Empty title={t('No listens in this period')} icon={<Headphones />} />
        ) : (
          <Table head={[t('Start'), t('Length'), t('With what'), t('Where'), { label: t('Stream'), className: 'max-md:hidden' }]}>
            {q.data.rows.map((l) => (
              <tr key={l.id}>
                <td className="num whitespace-nowrap">{dateTime(l.started_at, tz)}</td>
                <td className="num font-semibold whitespace-nowrap">{span(l.seconds)}</td>
                <td title={l.user_agent}>{[l.client, l.os].filter(Boolean).join(', ') || t('Unknown')}</td>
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
