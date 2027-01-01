import { useQuery } from '@tanstack/react-query'
import { Gift } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { bytes, dateTime, dec, int } from '@/lib/format'
import { useMe, useStation } from '@/lib/station'
import type { Station, StationLimits } from '@/lib/types'
import { Button, CopyText, Dialog, Field, FormDialog, Input, Meter, Notice, NumberInput, Section, Select, Switch, useForm } from '@/ui'

interface Taken {
  now: { space: number; listeners: number; flow: number; mounts: number; memory: number }
  max_listeners: number
  limits: StationLimits
  /** How the certificate of its own domain is doing. */
  cert?: { error?: string; expires?: string } | null
  cores: number
  most_memory: number
  /** This server gets its certificates by itself. */
  own_https: boolean
}
const QUALITIES = [64, 96, 128, 192, 256, 320]
/** "3 of 20 Mbit/s": the unit once, when it is the same. */
const bare = (x: string, y: string) => (x.split(' ')[1] && x.split(' ')[1] === y.split(' ')[1] ? x.split(' ')[0] : x)

/** What a station takes and how much it may take. Whoever manages the stations decides, its people read. */
export function Limits({ v, set, edit }: { v: Station; set: <K extends keyof Station>(k: K, x: Station[K]) => void; edit: boolean }) {
  const s = useStation()
  const give = useMe().data!.global.includes('users')
  const q = useQuery({ queryKey: [s.id, 'limits'], queryFn: () => api.get<Taken>(`${s.base}/limits`), refetchInterval: 15_000 })
  const [giving, setGiving] = useState(false)
  const l = v.limits ?? ({} as StationLimits)
  const fenced = Object.values(l).some(Boolean) || v.max_listeners > 0
  if (!edit && !fenced && !v.domain) return null
  const n = q.data?.now
  const num = (k: Exclude<keyof StationLimits, 'no_lives' | 'no_tv'>) => ({ value: l[k] || null, onValue: (x: number | null) => set('limits', { ...l, [k]: x ?? 0 }), min: 0, placeholder: t('no_limit') })
  const rows: [string, number | undefined, number, (x: number) => string][] = [
    [t('space_of_the_files'), n?.space, l.space_gb * 2 ** 30, bytes],
    [t('listeners'), n?.listeners, v.max_listeners, int],
    [t('bandwidth_of_the_listeners'), n && n.flow / 1000, l.bandwidth, (x) => `${dec(x)} Mbit/s`],
    [t('streams_and_qualities'), n?.mounts, l.mounts, int],
    [t('memory_of_its_process'), n && n.memory * 2 ** 20, l.memory * 2 ** 20, bytes],
  ]
  const error = q.data?.cert?.error
  return (
    <Section title={t('limits_and_address')} intro={edit ? t('for_a_station_that_belongs_to') : t('whoever_runs_this_server_chose_them')}>
      <dl className="grid gap-x-8 gap-y-4 sm:grid-cols-2">
        {rows
          .filter(([, , most]) => edit || most > 0)
          .map(([label, now, most, say]) => (
            <div key={label} className="grid content-start gap-1.5">
              <div className="flex items-baseline justify-between gap-3 text-sm">
                <dt className="font-semibold">{label}</dt>
                <dd className="num text-muted">{now === undefined ? '…' : most > 0 ? t('used_of_most', { used: bare(say(now), say(most)), most: say(most) }) : say(now)}</dd>
              </div>
              {most > 0 && <Meter value={now ?? 0} max={most} label={label} />}
            </div>
          ))}
        {!edit && l.bitrate > 0 && (
          <div className="flex items-baseline justify-between gap-3 text-sm">
            <dt className="font-semibold">{t('highest_quality')}</dt>
            <dd className="num text-muted">{l.bitrate} kbit/s</dd>
          </div>
        )}
      </dl>
      {!edit && v.domain && <CopyText text={`${location.protocol}//${v.domain}/`} label={t('its_own_domain')} />}
      {edit && (
        <>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('space_for_its_files')} help={t('music_recordings_and_podcasts_together')}>
              <NumberInput unit="GB" step="any" {...num('space_gb')} />
            </Field>
            <Field label={t('bandwidth_for_its_listeners')} help={l.bandwidth > 0 ? t('enough_for_count_people_at_128', { count: int(Math.floor((l.bandwidth * 1000) / 128)) }) : undefined}>
              <NumberInput unit="Mbit/s" {...num('bandwidth')} />
            </Field>
            <Field label={t('highest_quality')}>
              <Select value={l.bitrate || 0} onChange={(e) => set('limits', { ...l, bitrate: Number(e.target.value) })}>
                <option value={0}>{t('no_limit')}</option>
                {[...new Set([...QUALITIES, ...(l.bitrate ? [l.bitrate] : [])])].map((k) => (
                  <option key={k} value={k}>
                    {k} kbit/s
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('how_many_streams_and_qualities')}>
              <NumberInput {...num('mounts')} />
            </Field>
            <Field label={t('processors')} help={q.data && t('this_server_has_count_its_sound', { count: q.data.cores })}>
              <NumberInput max={q.data?.cores} {...num('cores')} />
            </Field>
            <Field label={t('memory_for_its_process')} help={t('at_least_256_if_it_needs')}>
              <NumberInput unit="MB" max={q.data?.most_memory || undefined} {...num('memory')} />
            </Field>
          </div>
          <Switch checked={!l.no_lives} onChange={(x) => set('limits', { ...l, no_lives: !x })} label={t('it_can_make_live_videos')} help={t('they_take_more_processor_than')} />
          <Switch checked={!l.no_tv} onChange={(x) => set('limits', { ...l, no_tv: !x })} label={t('it_can_have_a_tv')} help={t('whoever_watches_takes_more_bandwidth')} />
          <Field label={t('its_own_domain')} help={q.data?.own_https ? t('the_page_of_the_station_opens') : t('the_page_opens_there_too_but')}>
            <Input value={v.domain ?? ''} placeholder="radio.example.com" autoCapitalize="none" spellCheck={false} onChange={(e) => set('domain', e.target.value.trim().toLowerCase())} />
          </Field>
          {error && <Notice tone="amber">{error}</Notice>}
          {q.data?.cert?.expires && !error && <p className="text-sm text-muted">{t('the_certificate_is_valid_until_date', { date: dateTime(q.data.cert.expires) })}</p>}
          {give && (
            <div>
              <Button onClick={() => setGiving(true)}>
                <Gift className="size-4" />
                {t('give_it_to_somebody')}
              </Button>
            </div>
          )}
        </>
      )}
      {giving && <Give id={v.id} name={v.name} onClose={() => setGiving(false)} />}
    </Section>
  )
}

/** Somebody else manages the station from now on, and sees nothing else of this server. */
export function Give({ id, name, onClose }: { id: number; name: string; onClose: () => void }) {
  const f = useForm({ name: '', email: '' })
  const [done, setDone] = useState<{ link: string; new: boolean; mailed: boolean } | null>(null)
  if (done)
    return (
      <Dialog open onClose={onClose} title={t('name_has_a_new_manager', { name })} size="sm" footer={<Button onClick={onClose}>{t('close')}</Button>}>
        <div className="grid gap-4">
          <p>{done.new ? t('send_them_this_link_they_choose') : t('they_already_have_an_account_here')}</p>
          <CopyText text={done.link} />
          {done.mailed && <p className="text-sm text-muted">{t('we_have_also_sent_it_by')}</p>}
        </div>
      </Dialog>
    )
  return (
    <FormDialog open onClose={onClose} size="sm" title={t('give_name_to_somebody', { name })} action={t('give_the_station')} onSubmit={async () => setDone(await api.post(`/stations/${id}/give`, f.v))}>
      <p>{t('they_manage_everything_in_this_station')}</p>
      <Field label={t('name')}>
        <Input autoFocus required autoComplete="off" {...f.text('name')} />
      </Field>
      <Field label={t('email')}>
        <Input type="email" required autoComplete="off" {...f.text('email')} />
      </Field>
    </FormDialog>
  )
}
