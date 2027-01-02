import { useState } from 'react'
import { dateTime, wall } from '@/lib/format'
import { t } from '@/lib/i18n'
import { SPANS, spanOf, type SpanKind } from '@/lib/span'
import type { Span } from '@/lib/types'
import { Field, Input, Select } from '@/ui'

const NAMES: Record<SpanKind, () => string> = {
  always: () => t('always'),
  today: () => t('only_today'),
  weekend: () => t('this_weekend'),
  sunday: () => t('until_sunday_at_eight'),
  week: () => t('for_a_week'),
  dates: () => t('from_when_to_when'),
}

/** In words: "Until January 3, 8:00 PM". Empty when there is no end and no beginning. */
export const spanText = ({ from, until }: Span) => (from && until ? t('from_time_until_end', { time: dateTime(from), end: dateTime(until) }) : until ? t('until_this_time', { time: dateTime(until) }) : from ? t('from_this_time', { time: dateTime(from) }) : '')

/** When somebody comes in: two clicks for the usual choices. */
export function SpanPicker({ label, value, onChange }: { label: string; value: Span; onChange: (x: Span) => void }) {
  const [kind, setKind] = useState<SpanKind>(value.from || value.until ? 'dates' : 'always')
  const field = (k: 'from' | 'until') => ({
    value: value[k] ? wall(new Date(value[k])) : '',
    onChange: (e: { target: { value: string } }) => onChange({ ...value, [k]: e.target.value ? new Date(e.target.value).toISOString() : null }),
  })
  return (
    <div className="grid gap-2">
      <Field label={label}>
        <Select
          value={kind}
          onChange={(e) => {
            const k = e.target.value as SpanKind
            setKind(k)
            if (k !== 'dates') onChange(spanOf(k))
          }}
        >
          {SPANS.map((k) => (
            <option key={k} value={k}>
              {NAMES[k]()}
            </option>
          ))}
        </Select>
      </Field>
      {kind === 'dates' ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t('comes_in_from')} help={t('empty_from_now')}>
            <Input type="datetime-local" {...field('from')} />
          </Field>
          <Field label={t('comes_in_until')} help={t('empty_without_an_end')}>
            <Input type="datetime-local" {...field('until')} />
          </Field>
        </div>
      ) : (
        spanText(value) && <p className="text-note text-muted">{spanText(value)}</p>
      )}
    </div>
  )
}
