import { useId } from 'react'
import { t } from '@/lib/i18n'
import type { Use } from '@/lib/types'
import { cx } from '.'

/** A yes or a no for each question. None is chosen to begin with: an answer that was already there is not an answer. */
export function Questions({ list, value, onChange }: { list: { id: Use; text: string }[]; value: Partial<Record<Use, boolean>>; onChange: (v: Partial<Record<Use, boolean>>) => void }) {
  const id = useId()
  return list.map((q) => (
    <fieldset key={q.id} className="grid gap-2">
      <legend className="mb-2 text-sm leading-snug font-semibold">{q.text}</legend>
      <div className="grid grid-cols-2 gap-2">
        {[true, false].map((v) => (
          <label key={String(v)} className={cx('flex min-h-11 items-center gap-2.5 rounded-ctl border px-3 text-sm font-semibold transition has-focus-visible:outline-2 has-focus-visible:outline-brand', value[q.id] === v ? 'border-brand bg-brand-soft/50' : 'border-line hover:bg-sunken/60')}>
            <input type="radio" required name={id + q.id} className="size-4 shrink-0 accent-(--c-brand)" checked={value[q.id] === v} onChange={() => onChange({ ...value, [q.id]: v })} />
            {t(v ? 'yes_agreed' : 'no_not_agreed')}
          </label>
        ))}
      </div>
    </fieldset>
  ))
}
