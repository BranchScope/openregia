import { locale, t } from '@/lib/i18n'
import { Input, Select } from '.'

const MONTHS = Array.from({ length: 12 }, (_, i) => new Date(Date.UTC(2024, i, 1)).toLocaleDateString(locale, { month: 'long', timeZone: 'UTC' }))

/** A day of long ago, as much as is known of it: 1987-05-03, 1987-05 or 1987. Without the year, 05-03. */
export function pastDay(s: string) {
  const [y, m, d] = /^\d\d-/.test(s) ? [0, ...s.split('-').map(Number)] : s.split('-').map(Number)
  if (!m) return s
  return new Date(Date.UTC(y || 2024, m - 1, d || 1)).toLocaleDateString(locale, { year: y ? 'numeric' : undefined, month: 'long', day: d ? 'numeric' : undefined, timeZone: 'UTC' })
}

/** The day, the month and the year, each on its own: of an old recording one may know only the year. */
export function PastDay({ value, onChange, label, help, required }: { value: string; onChange: (v: string) => void; label: string; help?: string; required?: boolean }) {
  const [y = '', m = '', d = ''] = value.split('-')
  const put = (year: string, month: string, day: string) => onChange([year, year && month, year && month && day].filter(Boolean).join('-'))
  const days = y.length === 4 && m ? new Date(Date.UTC(+y, +m, 0)).getUTCDate() : 31
  return (
    <fieldset className="grid gap-1.5">
      <legend className="mb-1.5 text-sm font-semibold">{label}</legend>
      <div className="flex max-w-md flex-wrap gap-2">
        <Input aria-label={t('year')} className="num w-24!" required={required} inputMode="numeric" pattern="(19|20)[0-9]{2}" maxLength={4} placeholder={t('year')} value={y} onChange={(e) => put(e.target.value.replace(/\D/g, ''), m, d)} />
        <Select aria-label={t('month')} className="w-40!" disabled={y.length < 4} value={m} onChange={(e) => put(y, e.target.value, d)}>
          <option value="">{t('month_not_known')}</option>
          {MONTHS.map((x, i) => (
            <option key={x} value={String(i + 1).padStart(2, '0')}>
              {x}
            </option>
          ))}
        </Select>
        <Select aria-label={t('day')} className="w-36!" disabled={!m} value={+d > days ? '' : d} onChange={(e) => put(y, m, e.target.value)}>
          <option value="">{t('day_not_known')}</option>
          {Array.from({ length: days }, (_, i) => (
            <option key={i} value={String(i + 1).padStart(2, '0')}>
              {i + 1}
            </option>
          ))}
        </Select>
      </div>
      {help && <p className="text-note text-muted">{help}</p>}
    </fieldset>
  )
}
