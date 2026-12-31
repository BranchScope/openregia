import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { plural, rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { dateTime, dec, hour, int } from '@/lib/format'
import { CopyText, Loading, Notice, Panel, Segmented } from '@/ui'
import { AreaChart, ChartPanel, SplitBar } from '@/ui/charts'

export interface Work {
  radio: number
  sound: number
  video: number
  jobs: number
  program: number
  other: number
}
export interface Warning {
  id: string
  text: string
  advice: string
}
interface Vital {
  moment: string
  cpu: number
  cpu_max: number
  stolen: number
  memory: number
  late: number
  holes: number
  silent: number
  dropped: number
}

export const Warnings = ({ list }: { list: Warning[] | null }) =>
  !!list?.length && (
    <Notice tone="lamp">
      {list.map((w) => (
        <p key={w.id}>
          <strong>{w.text}.</strong> {w.advice}
        </p>
      ))}
    </Notice>
  )

/** Which part of OpenRegia is working, right now. */
export function WhoWorks({ work, cpus }: { work: Work; cpus: number }) {
  const all = Object.values(work).reduce((a, b) => a + b, 0)
  const part = (name: string, value: number, i: number) => ({ name, value, color: i ? `var(--c-s${i})` : 'var(--c-other)', note: t('percent_of_a_core', { percent: dec(value) }) })
  return (
    <Panel title={t('who_is_using_the_processor')}>
      <p className="-mt-1 mb-4 max-w-[68ch] text-sm text-muted">{t('n_cores_out_of_total_in_the_last_ten_seconds', { n: dec(all / 100), total: int(cpus) })}</p>
      <SplitBar
        parts={[
          part(t('mixing_the_programming'), work.radio, 1),
          part(t('live_video'), work.video, 2),
          part(t('sound_encoded_for_who_listens'), work.sound, 3),
          part('OpenRegia', work.program, 4),
          part(t('jobs_that_can_wait'), work.jobs, 5),
          part(t('everything_else_on_the_server'), work.other, 0),
        ]}
      />
    </Panel>
  )
}

type Measure = 'cpu' | 'memory' | 'late' | 'silent'

/** The last day, or the last seven: what the server had to do, and what went wrong. */
export function ServerHistory() {
  const [days, setDays] = useState<'1' | '7'>('1')
  const [what, setWhat] = useState<Measure>('cpu')
  const q = useQuery({ queryKey: ['server-history', days], queryFn: () => api.get<Vital[]>(`/system/history?days=${days}`), refetchInterval: 60_000 })
  const measures = [
    { value: 'cpu' as const, label: t('processor') },
    { value: 'memory' as const, label: t('memory') },
    { value: 'late' as const, label: t('lost_frames') },
    { value: 'silent' as const, label: t('holes_in_the_sound') },
  ]
  const rows = q.data ?? []
  const sum = (k: 'late' | 'holes' | 'silent' | 'dropped') => rows.reduce((n, r) => n + r[k], 0)
  const extra = (r: Vital) => (what === 'cpu' ? t('up_to_percent', { percent: dec(r.cpu_max) }) + (r.stolen >= 0.5 ? `, ${t('taken_by_the_provider_percent', { percent: dec(r.stolen) })}` : '') : what === 'silent' && r.holes ? plural(r.holes, 'n_times') : undefined)
  const unit = what === 'cpu' || what === 'memory' ? '%' : what === 'late' ? t('frames') : 's'
  const label = (r: Vital) => (days === '1' ? hour(r.moment) : dateTime(r.moment))
  return (
    <ChartPanel
      title={t('how_the_server_did')}
      note={t('holes_late_and_dropped', { holes: int(sum('holes')), seconds: dec(sum('silent')), late: int(sum('late')), dropped: int(sum('dropped')) })}
      head={[t('time'), t('processor') + ', %', t('busiest_moment') + ', %', t('taken_by_the_provider') + ', %', t('memory') + ', %', t('lost_frames'), t('holes_in_the_sound'), t('silence') + ', s', t('listeners_dropped')]}
      rows={rows.map((r) => [dateTime(r.moment), r.cpu, r.cpu_max, r.stolen, r.memory, r.late, r.holes, r.silent, r.dropped])}
      actions={
        <Segmented
          label={t('period')}
          value={days}
          onChange={setDays}
          options={[
            { value: '1', label: t('last_day') },
            { value: '7', label: t('last_seven_days') },
          ]}
        />
      }
    >
      <div className="relative mb-3 overflow-x-auto">
        <Segmented label={t('what_to_show')} value={what} onChange={setWhat} options={measures} />
      </div>
      {q.isLoading ? <Loading /> : <AreaChart whole={what === 'late'} unit={unit} axis={unit === '%' ? '%' : undefined} points={rows.map((r) => ({ label: label(r), title: dateTime(r.moment), value: r[what], extra: extra(r) }))} />}
    </ChartPanel>
  )
}

export const Prometheus = () => (
  <Panel title={t('for_prometheus_and_grafana')}>
    <div className="grid max-w-[72ch] gap-3 text-sm">
      <p className="text-muted">{rich('the_same_numbers_at_an_address', { a: (x) => <a className="underline" href="https://github.com/BranchScope/openregia/blob/main/docs/upkeep.md#prometheus-and-grafana" target="_blank" rel="noreferrer">{x}</a> })}</p>
      <CopyText text={`${location.origin}/api/metrics`} label={t('copy_the_address_of_name', { name: 'Prometheus' })} />
    </div>
  </Panel>
)
