import { Plus, Trash2 } from 'lucide-react'
import { t } from '@/lib/i18n'
import { DAYS, fromHhmm, hhmm, showHhmm } from '@/lib/format'
import type { Slot } from '@/lib/types'
import { Button, Checkbox, Field, Fold, IconButton, Input, cx } from '.'

export const newSlot = (o: Partial<Slot> = {}): Slot => ({ start_time: 900, end_time: 1200, start_date: '', end_date: '', days: [], loop_once: false, ...o })

/** Summary of a time slot: "Monday, Wednesday from 09:00 to 12:00". */
export function slotText(s: Slot): string {
  const d = [...(s.days ?? [])].sort()
  const days = !d.length || d.length === 7 ? t('every_day') : d.join() === '1,2,3,4,5' ? t('monday_to_friday') : d.join() === '6,7' ? t('saturday_and_sunday') : d.map((x) => DAYS[x - 1]).join(', ')
  const time = s.start_time === s.end_time ? t('at_time', { time: showHhmm(s.start_time) }) : t('from_start_to_end_note', { start: showHhmm(s.start_time), end: showHhmm(s.end_time), note: s.end_time < s.start_time ? t('the_next_day') : '' })
  const date = s.start_date && s.end_date ? t('from_start_date_to_end_date', { start_date: s.start_date, end_date: s.end_date }) : s.start_date ? t('from_start_date', { start_date: s.start_date }) : s.end_date ? t('until_end_date', { end_date: s.end_date }) : ''
  return `${days} ${time}${date}`
}

/** The days of the week, on or off. None in the list means all of them. */
export function DayButtons({ days, onChange }: { days: number[]; onChange: (d: number[]) => void }) {
  return (
    <div role="group" aria-label={t('days')} className="flex flex-wrap gap-1.5">
      {DAYS.map((d, k) => {
        const on = !days.length || days.includes(k + 1)
        return (
          <button
            key={d}
            type="button"
            aria-pressed={on}
            title={d} // no aria-label: the name of a button has to hold what is written on it
            onClick={() => {
              const cur = days.length ? days : [1, 2, 3, 4, 5, 6, 7]
              const next = cur.includes(k + 1) ? cur.filter((x) => x !== k + 1) : [...cur, k + 1].sort()
              if (next.length) onChange(next.length === 7 ? [] : next)
            }}
            className={cx('min-h-8 rounded-ctl px-2.5 text-note font-semibold transition', on ? 'bg-brand text-on-brand' : 'bg-sunken text-muted hover:text-ink')}
          >
            {d.slice(0, 3)}
          </button>
        )
      })}
    </div>
  )
}

/** keep: one time at least, because somebody chose to play only at certain times. */
export function ScheduleEditor({ value, onChange, dj, keep }: { value: Slot[]; onChange: (v: Slot[]) => void; dj?: boolean; keep?: boolean }) {
  const set = (i: number, o: Partial<Slot>) => onChange(value.map((x, j) => (j === i ? { ...x, ...o } : x)))
  return (
    <div className="grid gap-3">
      {value.map((s, i) => {
        const point = s.start_time === s.end_time
        return (
          <fieldset key={i} className="grid gap-4 rounded-ctl border border-line p-4">
            <legend className="sr-only">{t('time_slot_n', { n: i + 1 })}</legend>
            <div className="flex items-start justify-between gap-3">
              <p className="text-sm font-semibold">{slotText(s)}</p>
              {!(keep && value.length === 1) && (
                <IconButton label={t('remove_this_time_slot')} className="-mt-2 -mr-2" onClick={() => onChange(value.filter((_, j) => j !== i))}>
                  <Trash2 className="size-4" />
                </IconButton>
              )}
            </div>
            <DayButtons days={s.days ?? []} onChange={(d) => set(i, { days: d })} />
            <div className="grid max-w-sm grid-cols-2 gap-4">
              <Field label={t('from_time')}>
                <Input type="time" required value={hhmm(s.start_time)} onChange={(e) => set(i, { start_time: fromHhmm(e.target.value) })} />
              </Field>
              <Field label={t('to_time')}>
                <Input type="time" required value={hhmm(s.end_time)} onChange={(e) => set(i, { end_time: fromHhmm(e.target.value) })} />
              </Field>
            </div>
            <Fold title={t('only_in_a_period')} open={!!(s.start_date || s.end_date)}>
              <div className="grid max-w-sm grid-cols-2 gap-4">
                <Field label={t('from_the_day')}>
                  <Input type="date" value={s.start_date} onChange={(e) => set(i, { start_date: e.target.value })} />
                </Field>
                <Field label={t('to_the_day')}>
                  <Input type="date" value={s.end_date} onChange={(e) => set(i, { end_date: e.target.value })} />
                </Field>
              </div>
            </Fold>
            {!dj && !point && <Checkbox checked={s.loop_once} onChange={(v) => set(i, { loop_once: v })} label={t('play_each_track_only_once_then')} />}
            {!dj && point && <p className="text-note text-muted">{t('start_and_end_are_the_same')}</p>}
          </fieldset>
        )
      })}
      <Button className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => onChange([...value, newSlot()])}>
        {t('add_a_time_slot')}
      </Button>
    </div>
  )
}
