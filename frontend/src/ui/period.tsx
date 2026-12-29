import { useSearchParams } from 'react-router'
import { t } from '@/lib/i18n'
import { addDays, date, isoDay } from '@/lib/format'
import { Input, Segmented } from '.'

export interface Period {
  from: string
  to: string
}
const today = () => new Date()
/** How a period is named inside a sentence: "In the last 7 days… more than the 7 days before". */
export interface PeriodWords {
  name: string
  before: string
}
const PRESETS: { value: string; label: string; words: PeriodWords; get: () => Period }[] = [
  { value: 'today', label: t('Today'), words: { name: t('Today'), before: t('yesterday at the same time|after “more than”') }, get: () => ({ from: isoDay(today()), to: isoDay(today()) }) },
  { value: 'yesterday', label: t('Yesterday'), words: { name: t('Yesterday'), before: t('the day before|after “more than”') }, get: () => ({ from: isoDay(addDays(today(), -1)), to: isoDay(addDays(today(), -1)) }) },
  { value: '7', label: t('7 days'), words: { name: t('In the last 7 days'), before: t('the 7 days before|after “more than”') }, get: () => ({ from: isoDay(addDays(today(), -6)), to: isoDay(today()) }) },
  { value: '30', label: t('30 days'), words: { name: t('In the last 30 days'), before: t('the 30 days before|after “more than”') }, get: () => ({ from: isoDay(addDays(today(), -29)), to: isoDay(today()) }) },
  { value: 'last-month', label: t('Last month|button'), words: { name: t('Last month'), before: t('the period before|after “more than”') }, get: () => ({ from: isoDay(new Date(today().getFullYear(), today().getMonth() - 1, 1)), to: isoDay(new Date(today().getFullYear(), today().getMonth(), 0)) }) },
]

/** Chosen period, kept in the address so the link can be shared. */
export function usePeriod(def: string): [Period, React.ReactNode, PeriodWords] {
  const [sp, setSp] = useSearchParams()
  const from = sp.get('from')
  const to = sp.get('to')
  const key = sp.get('period') ?? (from && to ? 'custom' : def)
  const preset = key === 'custom' && from && to ? undefined : (PRESETS.find((x) => x.value === key) ?? PRESETS.find((x) => x.value === def)!)
  const p = preset ? preset.get() : { from: from!, to: to! }
  const put = (o: Record<string, string>) => {
    const n = new URLSearchParams(sp)
    for (const k of ['period', 'from', 'to', 'offset']) n.delete(k)
    for (const [k, v] of Object.entries(o)) n.set(k, v)
    setSp(n, { replace: true })
  }
  const ui = (
    <div className="flex max-w-full min-w-0 flex-wrap items-center gap-3">
      <Segmented label={t('Period')} value={key} onChange={(v) => (v === 'custom' ? put({ from: p.from, to: p.to }) : put({ period: v }))} options={[...PRESETS.map(({ value, label }) => ({ value, label })), { value: 'custom', label: t('Choose the dates') }]} />
      {key === 'custom' && (
        <span className="flex items-center gap-2 text-sm">
          <Input type="date" aria-label={t('From|date')} className="w-auto!" value={p.from} max={p.to} onChange={(e) => e.target.value && put({ from: e.target.value, to: p.to })} />
          –
          <Input type="date" aria-label={t('To|date')} className="w-auto!" value={p.to} min={p.from} max={isoDay(today())} onChange={(e) => e.target.value && put({ from: p.from, to: e.target.value })} />
        </span>
      )}
    </div>
  )
  const short = (d: string) => date(`${d}T12:00`, { day: 'numeric', month: 'long' })
  return [p, ui, preset?.words ?? (p.from === p.to ? { name: t('On {date}', { date: short(p.from) }), before: t('the day before|after “more than”') } : { name: t('From {start} to {end}|dates', { start: short(p.from), end: short(p.to) }), before: t('the period before|after “more than”') })]
}
