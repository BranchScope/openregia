import { Plus, Trash2 } from 'lucide-react'
import { t } from '@/lib/i18n'
import { DAYS, fromHhmm, hhmm, showHhmm } from '@/lib/format'
import type { Slot } from '@/lib/types'
import { Button, Checkbox, Field, IconButton, Input, cx } from '.'

export const newSlot = (o: Partial<Slot> = {}): Slot => ({ start_time: 900, end_time: 1200, start_date: '', end_date: '', days: [], loop_once: false, ...o })

/** Summary of a time slot: "Monday, Wednesday from 09:00 to 12:00". */
export function slotText(s: Slot): string {
  const d = [...(s.days ?? [])].sort()
  const days = !d.length || d.length === 7 ? t('Every day') : d.join() === '1,2,3,4,5' ? t('Monday to Friday') : d.join() === '6,7' ? t('Saturday and Sunday') : d.map((x) => DAYS[x - 1]).join(', ')
  const time = s.start_time === s.end_time ? t('at {time}', { time: showHhmm(s.start_time) }) : t('from {start} to {end}{note}', { start: showHhmm(s.start_time), end: showHhmm(s.end_time), note: s.end_time < s.start_time ? t(' the next day') : '' })
  const date = s.start_date && s.end_date ? t(', from {start_date} to {end_date}', { start_date: s.start_date, end_date: s.end_date }) : s.start_date ? t(', from {start_date}', { start_date: s.start_date }) : s.end_date ? t(', until {end_date}', { end_date: s.end_date }) : ''
  return `${days} ${time}${date}`
}

export function ScheduleEditor({ value, onChange, dj }: { value: Slot[]; onChange: (v: Slot[]) => void; dj?: boolean }) {
  const set = (i: number, o: Partial<Slot>) => onChange(value.map((x, j) => (j === i ? { ...x, ...o } : x)))
  return (
    <div className="grid gap-3">
      {value.map((s, i) => {
        const days = s.days ?? []
        const point = s.start_time === s.end_time
        return (
          <fieldset key={i} className="grid gap-4 rounded-ctl border border-line p-4">
            <legend className="sr-only">{t('Time slot {n}', { n: i + 1 })}</legend>
            <div className="flex items-start justify-between gap-3">
              <p className="text-sm font-semibold">{slotText(s)}</p>
              <IconButton label={t('Remove this time slot')} className="-mt-2 -mr-2" onClick={() => onChange(value.filter((_, j) => j !== i))}>
                <Trash2 className="size-4" />
              </IconButton>
            </div>
            <div role="group" aria-label={t('Days')} className="flex flex-wrap gap-1.5">
              {DAYS.map((d, k) => {
                const on = !days.length || days.includes(k + 1)
                return (
                  <button
                    key={d}
                    type="button"
                    aria-pressed={on}
                    aria-label={d}
                    onClick={() => {
                      const cur = days.length ? days : [1, 2, 3, 4, 5, 6, 7]
                      const next = cur.includes(k + 1) ? cur.filter((x) => x !== k + 1) : [...cur, k + 1].sort()
                      if (next.length) set(i, { days: next.length === 7 ? [] : next })
                    }}
                    className={cx('min-h-8 rounded-ctl px-2.5 text-[13px] font-semibold transition', on ? 'bg-brand text-on-brand' : 'bg-sunken text-muted hover:text-ink')}
                  >
                    {d.slice(0, 3)}
                  </button>
                )
              })}
            </div>
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
              <Field label={t('From|time')}>
                <Input type="time" required value={hhmm(s.start_time)} onChange={(e) => set(i, { start_time: fromHhmm(e.target.value) })} />
              </Field>
              <Field label={t('To|time')}>
                <Input type="time" required value={hhmm(s.end_time)} onChange={(e) => set(i, { end_time: fromHhmm(e.target.value) })} />
              </Field>
              <Field label={t('From the day')}>
                <Input type="date" value={s.start_date} onChange={(e) => set(i, { start_date: e.target.value })} />
              </Field>
              <Field label={t('To the day')}>
                <Input type="date" value={s.end_date} onChange={(e) => set(i, { end_date: e.target.value })} />
              </Field>
            </div>
            {!dj && !point && <Checkbox checked={s.loop_once} onChange={(v) => set(i, { loop_once: v })} label={t('Play each track only once, then go back to the rotation')} />}
            {!dj && point && <p className="text-[13px] text-muted">{t('Start and end are the same: the playlist starts at that time and is played once.')}</p>}
          </fieldset>
        )
      })}
      <Button className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => onChange([...value, newSlot()])}>
        {t('Add a time slot')}
      </Button>
    </div>
  )
}
