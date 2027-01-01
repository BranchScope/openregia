import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, Download, Headphones, Unplug } from 'lucide-react'
import { Suspense, useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { country, dateTime, span } from '@/lib/format'
import { later } from '@/lib/later'
import { useNow, useStation } from '@/lib/station'
import type { Listener } from '@/lib/types'
import { Button, Empty, IconButton, Loading, Page, Pager, Panel, Segmented, Select, Table, btn, copy, toast, useAction } from '@/ui'
import { usePeriod } from '@/ui/period'
import type { Place } from '@/ui/world-map'

const WorldMap = later<{ places: Place[] }>(() => import('@/ui/world-map'))
const place = (l: Listener) => (l.country ? [l.city, country(l.country)].filter(Boolean).join(', ') : t('local_network_or_unknown'))

export function ListenersPage() {
  const [tab, setTab] = useState<'now' | 'past'>('now')
  return (
    <Page
      title={t('listeners')}
      actions={
        <Segmented
          label={t('when')}
          value={tab}
          onChange={setTab}
          options={[
            { value: 'now', label: t('now') },
            { value: 'past', label: t('over_time') },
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
    <Panel title={q.data ? `${plural(rows.length, 'n_people_connected')}` : t('now')} flush>
      {!q.data ? (
        <Loading />
      ) : !rows.length ? (
        <Empty title={t('nobody_is_listening')} icon={<Headphones />} action={<Button icon={<Copy className="size-4" />} onClick={() => void copy(`${location.origin}/${s.overview?.station.short_name}`).then(() => toast(t('copied')))}>{t('copy_the_page_address')}</Button>}>
          {t('share_the_public_page')}
        </Empty>
      ) : (
        <Table head={[t('for_how_long'), t('with_what'), t('where'), { label: t('stream'), className: 'max-md:hidden' }, { label: t('ip_address'), className: 'max-lg:hidden' }, '']}>
          {rows.map((l) => (
            <tr key={l.id}>
              <td className="num font-semibold whitespace-nowrap">{span((now - +new Date(l.started_at)) / 1000)}</td>
              <td title={l.user_agent}>
                {l.client || t('unknown_player')}
                <span className="block text-note text-muted">{l.os}</span>
              </td>
              <td>{place(l)}</td>
              <td className="max-md:hidden">{l.mount}</td>
              <td className="num text-muted max-lg:hidden">{l.ip || t('hidden_lowercase')}</td>
              <td className="text-right">
                {s.can('broadcast') && (
                  <IconButton label={t('disconnect')} onClick={() => void run('k', () => api.del(`${s.base}/reports/listeners/live/${l.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'live-listeners'] })), t('listener_disconnected'))}>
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
        <Select aria-label={t('minimum_length')} className="w-auto!" value={min} onChange={(e) => (setMin(e.target.value), setOffset(0))}>
          <option value="">{t('any_length')}</option>
          <option value="60">{t('at_least_a_minute')}</option>
          <option value="600">{t('at_least_10_minutes')}</option>
          <option value="3600">{t('at_least_an_hour')}</option>
        </Select>
        <a className={btn('soft') + ' ml-auto'} href={`/api${s.base}/reports/listeners${qs({ ...p, min, format: 'csv' })}`}>
          <Download className="size-4" />
          {t('download_csv')}
        </a>
      </div>
      {!!map.data?.length && (
        <Panel title={t('where_people_listen_from')}>
          <Suspense fallback={<Loading />}>
            <WorldMap places={map.data} />
          </Suspense>
        </Panel>
      )}
      <Panel title={q.data ? plural(q.data.total, 'n_listens') : t('listens')} flush>
        {!q.data ? (
          <Loading />
        ) : !q.data.rows.length ? (
          <Empty title={t('no_listens_in_this_period')} icon={<Headphones />} />
        ) : (
          <Table head={[t('start'), t('length'), t('with_what'), t('where'), { label: t('stream'), className: 'max-md:hidden' }]}>
            {q.data.rows.map((l) => (
              <tr key={l.id}>
                <td className="num whitespace-nowrap">{dateTime(l.started_at, tz)}</td>
                <td className="num font-semibold whitespace-nowrap">{span(l.seconds)}</td>
                <td title={l.user_agent}>{[l.client, l.os].filter(Boolean).join(', ') || t('unknown')}</td>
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
