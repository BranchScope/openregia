import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { lang, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { bytes } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Voice } from '@/lib/types'
import { Field, Select } from '.'

export const useVoices = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'voices'], refetchInterval: 15_000, queryFn: () => api.get<{ on: boolean; voices: Voice[] }>(s.base + '/voices') })
}
const language = (code: string) => {
  const name = new Intl.DisplayNames([lang], { type: 'language' }).of(code) ?? code
  return name[0].toUpperCase() + name.slice(1)
}
/** The voice to begin with: one that speaks the language of the control panel. */
export const firstVoice = (list: Voice[]) => list.find((v) => v.lang.startsWith(lang.slice(0, 2))) ?? list.find((v) => v.lang.startsWith('en')) ?? list[0]

/** The language, and one of its voices. */
export function VoicePick({ value, onChange }: { value?: string; onChange: (key: string) => void }) {
  const list = useVoices().data?.voices ?? []
  const langs = useMemo(() => [...new Set(list.map((v) => v.lang))].map((c) => [c, language(c)] as const).sort((a, b) => a[1].localeCompare(b[1])), [list.length]) // eslint-disable-line
  const cur = list.find((v) => v.key === value)
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <Field label={t('language')}>
        <Select value={cur?.lang ?? ''} onChange={(e) => onChange(list.find((v) => v.lang === e.target.value)!.key)}>
          {langs.map(([c, n]) => (
            <option key={c} value={c}>
              {n}
            </option>
          ))}
        </Select>
      </Field>
      <Field label={t('voice')} help={cur && !cur.ready ? t('the_first_time_it_downloads_size', { size: bytes(cur.size) }) : undefined}>
        <Select value={value} onChange={(e) => onChange(e.target.value)}>
          {list
            .filter((v) => v.lang === cur?.lang)
            .map((v) => (
              <option key={v.key} value={v.key}>
                {v.name}
              </option>
            ))}
        </Select>
      </Field>
    </div>
  )
}
