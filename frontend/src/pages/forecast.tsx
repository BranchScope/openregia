import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarClock } from 'lucide-react'
import { api } from '@/lib/api'
import { country, date, dayShort, dec, hour, int } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Empty, ErrorBox, Field, Loading, Notice, Panel, Select, Switch, Table, useAction } from '@/ui'
import { BandChart } from '@/ui/band-chart'
import { ChartPanel } from '@/ui/charts'
import { Lead } from './stats'

interface Hour {
  t: string
  people: number
  low: number
  high: number
  holiday: boolean
}
interface Forecast {
  weeks: number
  needed: number
  few: boolean
  hours: Hour[]
  wrong: number
  notice: boolean
  country: string
  found: string
  countries: string[]
  listening: number
}

/** How many people there should be in each hour of the next seven days, and a notice when there are far fewer. */
export function ForecastView() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const key = [s.id, 'stats', 'forecast']
  const q = useQuery({ queryKey: key, refetchInterval: 60_000, queryFn: () => api.get<Forecast>(s.base + '/reports/forecast') })
  const tz = s.overview?.station.timezone
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={10} />
  const f = q.data
  if (!f.hours.length)
    return (
      <Panel>
        <Empty icon={<CalendarClock />} title={f.few ? t('too_few_people_for_a_forecast') : t('too_early_for_a_forecast')}>
          {f.few ? t('too_few_people_for_a_forecast_why') : t('too_early_for_a_forecast_why', { needed: f.needed, weeks: f.weeks })}
        </Empty>
      </Panel>
    )
  const save = (x: { notice?: boolean; country?: string }) => run('save', async () => qc.setQueryData(key, await api.put<Forecast>(s.base + '/reports/forecast', { notice: f.notice, country: f.country, ...x })))
  const best = f.hours.reduce((a, b) => (b.people > a.people ? b : a))
  const when = (h: Hour) => `${dayShort(h.t, tz)}, ${hour(h.t, tz)}`
  const of = (h: Hour) => date(h.t, { timeZone: tz })
  const days = [...new Set(f.hours.map(of))].map((d) => f.hours.filter((h) => of(h) === d))
  const now = f.hours[0]
  const between = (h: Hour) => t('from_low_to_high', { low: int(h.low), high: int(h.high) })
  return (
    <div className="grid gap-5">
      <Lead>{t('the_most_people_will_be', { when: when(best), n: int(best.people), low: int(best.low), high: int(best.high) })}</Lead>
      {now.low >= 5 && f.listening < now.low * 0.6 ? (
        <Notice tone="amber">{t('now_fewer_people_than_usual', { n: int(f.listening), low: int(now.low), high: int(now.high) })}</Notice>
      ) : (
        <p className="text-sm text-muted">{t('now_people_are_listening', { n: int(f.listening), low: int(now.low), high: int(now.high) })}</p>
      )}
      <ChartPanel title={t('the_next_seven_days')} note={t('the_line_is_the_forecast')} head={[t('time'), t('people'), t('at_least_this_many'), t('at_most_this_many')]} rows={f.hours.map((h) => [when(h) + (h.holiday ? ` · ${t('public_holiday')}` : ''), Math.round(h.people), Math.round(h.low), Math.round(h.high)])}>
        <BandChart unit={t('people_lowercase')} points={f.hours.map((h, i) => ({ value: h.people, low: h.low, high: h.high, title: when(h), label: !i || of(h) !== of(f.hours[i - 1]) ? date(h.t, { weekday: 'short', timeZone: tz }) : undefined, extra: h.holiday ? t('public_holiday_as_a_sunday') : undefined }))} />
      </ChartPanel>
      <div className="grid items-start gap-5 lg:grid-cols-[3fr_2fr]">
        <Panel title={t('the_best_hour_of_each_day')} flush>
          <Table head={[t('day'), t('time'), t('people'), t('almost_always')]}>
            {days
              .filter((d) => d.length > 11)
              .map((d) => {
                const top = d.reduce((a, b) => (b.people > a.people ? b : a))
                return (
                  <tr key={top.t}>
                    <td className="font-semibold">
                      {date(top.t, { weekday: 'long', day: 'numeric', month: 'long', timeZone: tz })}
                      {top.holiday && <span className="block text-note font-normal text-muted">{t('public_holiday')}</span>}
                    </td>
                    <td className="num">{hour(top.t, tz)}</td>
                    <td className="num">{int(top.people)}</td>
                    <td className="num text-muted">{between(top)}</td>
                  </tr>
                )
              })}
          </Table>
        </Panel>
        <Panel title={t('when_far_fewer_people_listen')}>
          <div className="grid gap-4">
            <Switch checked={f.notice} disabled={!!busy || !s.can('profile')} onChange={(notice) => void save({ notice })} label={t('write_to_me_when_few_listen')} help={t('write_to_me_when_few_listen_how')} />
            <Field label={t('public_holidays_of')} help={t('public_holidays_of_how')}>
              <Select value={f.country} disabled={!!busy || !s.can('profile')} onChange={(e) => void save({ country: e.target.value })}>
                <option value="">{f.country === '' && f.found ? t('by_the_time_zone_country', { country: country(f.found) }) : t('by_the_time_zone')}</option>
                <option value="-">{t('do_not_count_holidays')}</option>
                {[...f.countries]
                  .map((c) => [c, country(c)])
                  .sort((a, b) => a[1].localeCompare(b[1]))
                  .map(([c, name]) => (
                    <option key={c} value={c}>
                      {name}
                    </option>
                  ))}
              </Select>
            </Field>
          </div>
        </Panel>
      </div>
      <p className="max-w-prose text-note text-muted">{t('how_the_forecast_is_made', { weeks: f.weeks, wrong: dec(f.wrong * 100, 0) })}</p>
    </div>
  )
}
