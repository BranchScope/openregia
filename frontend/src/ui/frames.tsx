import { t } from '@/lib/i18n'
import { Field, Select } from '@/ui'

/** How many pictures a second, in a place that takes more than the usual 30. */
export function Frames({ value, onChange, disabled }: { value?: string; onChange: (v: string) => void; disabled?: boolean }) {
  return (
    <Field label={t('frames_per_second')} help={value === 'auto' ? t('sixty_while_the_processor_has_room') : value ? t('more_frames_cost_more_work') : undefined}>
      <Select value={value ?? ''} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
        <option value="">30</option>
        <option value="50">50</option>
        <option value="60">60</option>
        <option value="auto">{t('automatic')}</option>
      </Select>
    </Field>
  )
}
