import { useSearchParams } from 'react-router'
import { t } from '@/lib/i18n'
import { addDays, date, isoDay, wall } from '@/lib/format'
import { useStation } from '@/lib/station'
import { Input, Segmented } from '.'

export interface Period {
  from: string
  to: string
}
/** Today where the station is: the reports are made of its days. */
const today = (tz?: string) => new Date(wall(new Date(), tz).slice(0, 10) + 'T12:00')
/** How a period is named inside a sentence: "In the last 7 days… more than the 7 days before". */
export interface PeriodWords {
  name: string
  before: string
}
const PRESETS: { value: string; label: string; words: PeriodWords; get: (today: Date) => Period }[] = [
  { value: 'today', label: t('today'), words: { name: t('today'), before: t('yesterday_at_the_same_time_after') }, get: (today) => ({ from: isoDay(today), to: isoDay(today) }) },
  { value: 'yesterday', label: t('yesterday'), words: { name: t('yesterday'), before: t('the_day_before_after_more_than') }, get: (today) => ({ from: isoDay(addDays(today, -1)), to: isoDay(addDays(today, -1)) }) },
  { value: '7', label: t('n7_days'), words: { name: t('in_the_last_7_days'), before: t('the_7_days_before_after_more') }, get: (today) => ({ from: isoDay(addDays(today, -6)), to: isoDay(today) }) },
  { value: '30', label: t('n30_days'), words: { name: t('in_the_last_30_days'), before: t('the_30_days_before_after_more') }, get: (today) => ({ from: isoDay(addDays(today, -29)), to: isoDay(today) }) },
  { value: 'last-month', label: t('last_month_button'), words: { name: t('last_month'), before: t('the_period_before_after_more_than') }, get: (today) => ({ from: isoDay(new Date(today.getFullYear(), today.getMonth() - 1, 1)), to: isoDay(new Date(today.getFullYear(), today.getMonth(), 0)) }) },
]

/** Chosen period, kept in the address so the link can be shared. */
export function usePeriod(def: string): [Period, React.ReactNode, PeriodWords] {
  const [sp, setSp] = useSearchParams()
  const now = today(useStation().overview?.station.timezone)
  const from = sp.get('from')
  const to = sp.get('to')
  const key = sp.get('period') ?? (from && to ? 'custom' : def)
  const preset = key === 'custom' && from && to ? undefined : (PRESETS.find((x) => x.value === key) ?? PRESETS.find((x) => x.value === def)!)
  const p = preset ? preset.get(now) : { from: from!, to: to! }
  const put = (o: Record<string, string>) => {
    const n = new URLSearchParams(sp)
    for (const k of ['period', 'from', 'to', 'offset']) n.delete(k)
    for (const [k, v] of Object.entries(o)) n.set(k, v)
    setSp(n, { replace: true })
  }
  const ui = (
    <div className="flex max-w-full min-w-0 flex-wrap items-center gap-3">
      <Segmented label={t('period')} value={key} onChange={(v) => (v === 'custom' ? put({ from: p.from, to: p.to }) : put({ period: v }))} options={[...PRESETS.map(({ value, label }) => ({ value, label })), { value: 'custom', label: t('choose_the_dates') }]} />
      {key === 'custom' && (
        <span className="flex items-center gap-2 text-sm">
          <Input type="date" aria-label={t('from_date')} className="w-auto!" value={p.from} max={p.to} onChange={(e) => e.target.value && put({ from: e.target.value, to: p.to })} />
          –
          <Input type="date" aria-label={t('to_date')} className="w-auto!" value={p.to} min={p.from} max={isoDay(now)} onChange={(e) => e.target.value && put({ from: p.from, to: e.target.value })} />
        </span>
      )}
    </div>
  )
  const short = (d: string) => date(`${d}T12:00`, { day: 'numeric', month: 'long' })
  return [p, ui, preset?.words ?? (p.from === p.to ? { name: t('on_date', { date: short(p.from) }), before: t('the_day_before_after_more_than') } : { name: t('from_start_to_end_dates', { start: short(p.from), end: short(p.to) }), before: t('the_period_before_after_more_than') })]
}
