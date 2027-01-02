import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Flame, Square } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { dateTime, dec, int } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { Button, Field, Notice, Panel, Select, Tag, confirm, useAction } from '@/ui'

type Kind = 'engine' | 'database' | 'disk' | 'storage'
interface Part {
  kind: Kind
  skipped: boolean
  seconds: number
  quiet: number
  left: number
  tracks: number
  lost: number
  back: number
}
interface Drills {
  work: { step: Kind | 'copying' | 'starting' | 'stopped'; error: string } | null
  drills: { at: string; seconds: number; station: string; people: number; scale: number; parts: Part[] }[]
}

const STEPS = { copying: t('drill_copying'), starting: t('drill_starting'), engine: t('drill_engine_now'), database: t('drill_database_now'), disk: t('drill_disk_now'), storage: t('drill_storage_now') }
const KINDS = { engine: [t('drill_engine'), t('drill_engine_do')], database: [t('drill_database'), t('drill_database_do')], disk: [t('drill_disk'), t('drill_disk_do')], storage: [t('drill_storage'), t('drill_storage_do')] }

/** What happens when something breaks, tried on a copy. */
export function DrillPanel({ stations, change }: { stations: { id: number; name: string }[]; change: boolean }) {
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const q = useQuery({
    queryKey: ['drill'],
    queryFn: () => api.get<Drills>('/system/drill'),
    refetchInterval: (x) => (x.state.data?.work && x.state.data.work.step !== 'stopped' ? 2000 : 30_000),
  })
  const [station, setStation] = useState(0)
  if (!q.data) return null
  const { work, drills } = q.data
  const last = drills[0]
  const chosen = stations.some((x) => x.id === station) ? station : stations[0]?.id
  const again = () => qc.invalidateQueries({ queryKey: ['drill'] })
  const start = async () => {
    if (await confirm({ title: t('drill_sure'), body: t('drill_sure_body'), action: t('drill_start') })) await run('go', () => api.post('/system/drill', { station: chosen }).then(again))
  }
  return (
    <Panel title={t('fire_drill')}>
      <div className="grid gap-4">
        <p className="-mt-1 max-w-[68ch] text-sm text-muted">{t('drill_intro')}</p>
        <div className="grid gap-3 text-sm" aria-live="polite">
          {work && work.step !== 'stopped' ? (
            <>
              <p className="font-semibold">{STEPS[work.step]}</p>
              {change && (
                <Button className="justify-self-start" busy={busy === 'stop'} icon={<Square className="size-4" />} onClick={() => run('stop', () => api.del('/system/drill').then(again))}>
                  {t('stop')}
                </Button>
              )}
            </>
          ) : (
            work && <Notice tone="amber">{t('drill_did_not_end', { error: work.error })}</Notice>
          )}
        </div>
        {change && (!work || work.step === 'stopped') && (
          <div className="flex flex-wrap items-end gap-3">
            {stations.length > 1 && (
              <Field label={t('station')} className="min-w-56">
                <Select value={chosen} onChange={(e) => setStation(+e.target.value)}>
                  {stations.map((x) => (
                    <option key={x.id} value={x.id}>
                      {x.name}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            <Button busy={busy === 'go'} disabled={!stations.length} icon={<Flame className="size-4" />} onClick={() => void start()}>
              {t(last ? 'try_again' : 'drill_start')}
            </Button>
          </div>
        )}
        {last && (
          <>
            <p className="text-sm text-muted">{t('drill_when', { when: dateTime(last.at), station: last.station, minutes: int(Math.ceil(last.seconds / 60)), people: last.people })}</p>
            <ul className="border-t border-line/60">
              {last.parts.map((p) => (
                <PartRow key={p.kind} p={p} />
              ))}
            </ul>
            {last.scale > 1.5 && <p className="max-w-[68ch] text-sm text-muted">{t('drill_scale', { minutes: int(last.scale) })}</p>}
          </>
        )}
      </div>
    </Panel>
  )
}

function PartRow({ p }: { p: Part }) {
  const [what, advice] = KINDS[p.kind]
  const bad = p.back < 0
  const heard = p.quiet > 0 || p.left > 0
  return (
    <li className="grid gap-1 border-b border-line/60 py-4 last:border-0">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="font-bold">{what}</h3>
        {p.skipped ? <Tag>{t('drill_not_tried')}</Tag> : bad ? <Tag tone="lamp">{t('drill_bad')}</Tag> : heard ? <Tag tone="amber">{t('drill_heard')}</Tag> : <Tag tone="ok">{t('drill_fine')}</Tag>}
      </div>
      {p.skipped ? (
        <p className="max-w-[68ch] text-sm">{t('drill_storage_skipped')}</p>
      ) : (
        <p className="max-w-[68ch] text-sm">
          {p.seconds >= 1 && plural(Math.round(p.seconds), 'drill_lasted') + ' '}
          {p.quiet > 0 ? t('drill_quiet', { n: dec(p.quiet) }) : t('drill_no_quiet')} {p.left > 0 ? plural(p.left, 'drill_left') : t('drill_nobody_left')}{' '}
          {bad ? t('drill_not_back') : p.back < 1 ? t('drill_back_at_once') : t('drill_back', { n: dec(p.back) })}
          {p.tracks > 0 && ' ' + (p.lost > 0 ? plural(p.lost, 'drill_lost') : t('drill_none_lost'))}
        </p>
      )}
      <p className="max-w-[68ch] text-sm text-muted">{advice}</p>
    </li>
  )
}
