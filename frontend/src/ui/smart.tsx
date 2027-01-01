import { useQuery } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { inside, plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useStation } from '@/lib/station'
import type { SmartRules } from '@/lib/types'
import { Button, Field, IconButton, Input, NumberInput, Segmented, Select, Switch } from '.'

type Kind = 'text' | 'number' | 'flag'
/** What a rule can look at: see backend/internal/core/smart.go. */
const FIELDS = (): Record<string, [string, Kind, string?]> => ({
  genre: [t('genre'), 'text'],
  artist: [t('artist'), 'text'],
  title: [t('title'), 'text'],
  album: [t('album'), 'text'],
  label: [t('record_label'), 'text'],
  folder: [t('folder_and_file_name'), 'text'],
  year: [t('year'), 'number'],
  minutes: [t('length'), 'number', t('minutes')],
  bpm: [t('speed_of_the_beat'), 'number', 'BPM'],
  added: [t('uploaded'), 'number', t('days_ago')],
  played: [t('last_time_on_air'), 'number', t('days_ago')],
  plays: [t('plays_in_the_last_30_days'), 'number'],
  likes: [t('likes_minus_dislikes'), 'number'],
  hearts: [t('hearts'), 'number'],
  has_video: [t('it_has_a_video'), 'flag'],
})
const OPS = (): Record<Kind, [string, string][]> => ({
  text: [
    ['contains', inside(t('contains'))],
    ['is', t('is_exactly')],
    ['not_contains', t('does_not_contain')],
    ['is_not', t('is_not')],
  ],
  number: [
    ['at_least', t('at_least')],
    ['at_most', t('at_most')],
    ['is', t('is_exactly')],
  ],
  flag: [
    ['yes', t('yes')],
    ['no', t('no')],
  ],
})

/** The rules of a playlist that fills by itself, and how many tracks follow them. */
export function Smart({ value, onChange }: { value: SmartRules; onChange: (v: SmartRules) => void }) {
  const s = useStation()
  const fields = FIELDS()
  const ops = OPS()
  const v: SmartRules = { ...value, rules: value.rules ?? [] }
  const rules = v.rules!
  const set = (i: number, o: object) => onChange({ ...v, rules: rules.map((r, k) => (k === i ? { ...r, ...o } : r)) })
  const [asked, setAsked] = useState(v)
  const now = JSON.stringify(v)
  useEffect(() => {
    const id = setTimeout(() => setAsked(v), 500)
    return () => clearTimeout(id)
  }, [now]) // eslint-disable-line
  const ready = asked.enabled && !!asked.rules?.length && asked.rules.every((r) => r.value.trim() || fields[r.field]?.[1] === 'flag')
  const q = useQuery({ queryKey: [s.id, 'smart', asked], enabled: ready, retry: false, placeholderData: (x) => x, queryFn: () => api.post<{ count: number; some: string[] }>(s.base + '/playlists/rules', asked) })
  return (
    <div className="grid gap-3">
      <Switch checked={v.enabled} onChange={(on) => onChange({ ...v, enabled: on, sort: v.sort || 'newest', rules: on && !rules.length ? [{ field: 'genre', op: 'contains', value: '' }] : rules })} label={t('it_fills_by_itself')} help={t('you_write_the_rules_new_tracks')} />
      {v.enabled && (
        <div className="grid gap-3 border-l-2 border-line pl-4">
          {rules.length > 1 && (
            <Segmented
              label={t('rules')}
              value={v.any ? 'any' : 'all'}
              onChange={(x) => onChange({ ...v, any: x === 'any' })}
              options={[
                { value: 'all', label: t('all_the_rules') },
                { value: 'any', label: t('at_least_one_rule') },
              ]}
            />
          )}
          {rules.map((r, i) => {
            const [name, kind, unit] = fields[r.field] ?? fields.genre
            return (
              <div key={i} className="grid grid-cols-[1fr_1fr_auto] items-center gap-2 max-sm:border-b max-sm:border-line max-sm:pb-3 sm:grid-cols-[1.2fr_1fr_1.2fr_auto]">
                <Select
                  aria-label={t('what_it_looks_at')}
                  value={r.field}
                  onChange={(e) => {
                    const k = fields[e.target.value][1]
                    set(i, k === kind ? { field: e.target.value } : { field: e.target.value, op: ops[k][0][0], value: '' })
                  }}
                >
                  {Object.entries(fields).map(([k, [l]]) => (
                    <option key={k} value={k}>
                      {l}
                    </option>
                  ))}
                </Select>
                <Select aria-label={t('how_it_compares')} value={r.op} onChange={(e) => set(i, { op: e.target.value })}>
                  {ops[kind].map(([k, l]) => (
                    <option key={k} value={k}>
                      {l}
                    </option>
                  ))}
                </Select>
                {kind === 'text' && <Input aria-label={name} className="max-sm:order-1 max-sm:col-span-2" value={r.value} onChange={(e) => set(i, { value: e.target.value })} />}
                {kind === 'number' && (
                  <span className="flex items-center gap-2 max-sm:order-1 max-sm:col-span-2">
                    <Input type="number" step="any" aria-label={name} className="num w-24!" value={r.value} onChange={(e) => set(i, { value: e.target.value })} />
                    {unit && <span className="text-sm text-muted">{unit}</span>}
                  </span>
                )}
                {kind === 'flag' && <span className="max-sm:hidden" />}
                <IconButton label={t('remove_the_rule')} onClick={() => onChange({ ...v, rules: rules.filter((_, k) => k !== i) })}>
                  <Trash2 className="size-4" />
                </IconButton>
              </div>
            )
          })}
          {rules.length < 20 && (
            <Button small className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => onChange({ ...v, rules: [...rules, { field: 'year', op: 'at_least', value: '' }] })}>
              {t('add_a_rule')}
            </Button>
          )}
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('how_many_tracks_at_most')} help={t('n0_all_of_them')}>
              <NumberInput min={0} value={v.limit} onValue={(n) => onChange({ ...v, limit: n ?? 0 })} />
            </Field>
            {v.limit > 0 && (
              <Field label={t('which_ones_first')}>
                <Select value={v.sort} onChange={(e) => onChange({ ...v, sort: e.target.value })}>
                  <option value="newest">{t('the_newest_ones')}</option>
                  <option value="oldest">{t('the_oldest_ones')}</option>
                  <option value="liked">{t('the_most_liked_ones')}</option>
                  <option value="loved">{t('those_with_most_hearts')}</option>
                  <option value="most_played">{t('the_most_played_ones')}</option>
                  <option value="least_played">{t('the_least_played_ones')}</option>
                </Select>
              </Field>
            )}
          </div>
          {ready && (
            <p role="status" className="text-sm">
              {q.error ? q.error.message : q.data ? <strong>{plural(q.data.count, 'n_tracks_follow_the_rules')}</strong> : '…'}
              {!q.error && !!q.data?.some?.length && <span className="text-muted"> {q.data.some.join('; ')}</span>}
            </p>
          )}
        </div>
      )}
    </div>
  )
}
