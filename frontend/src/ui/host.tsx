import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Mic, RefreshCw, Settings2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { fromHhmm, hhmm } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Host, Station } from '@/lib/types'
import { Button, Checkbox, Field, FormDialog, Input, LinkButton, Notice, NumberInput, Panel, Switch, Textarea, useAction, useForm } from '.'
import { DayButtons } from './schedule-editor'
import { Listen, VoiceMarks, VoicePick, firstVoice, useVoices } from './voice-pick'

/** The synthetic voice that talks between the tracks, when nobody is in the studio. */
export function HostPanel() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base) }).data
  const [edit, setEdit] = useState(false)
  const h = st?.host
  if (!h) return null
  const can = s.can('profile')
  const save = async (x: Partial<Host>) => qc.setQueryData([s.id, 'station'], await api.put<Station>(s.base, { host: { ...h, ...x } }))
  return (
    <Panel title={t('automatic_host')}>
      <div className="grid justify-items-start gap-4">
        <Switch
          checked={h.enabled}
          disabled={!can}
          onChange={(v) => (v && !h.voice ? setEdit(true) : void run('on', () => save({ enabled: v })))}
          label={t('a_voice_talks_between_the_tracks')}
          help={t('it_says_what_has_played_and')}
        />
        {h.enabled && <Example h={h} />}
        <div className="flex flex-wrap gap-2">
          {can && (
            <Button icon={<Settings2 className="size-4" />} onClick={() => setEdit(true)}>
              {t('choose_what_it_says')}
            </Button>
          )}
          {h.enabled && s.can('broadcast') && (
            <Button busy={busy === 'now'} icon={<Mic className="size-4" />} onClick={() => void run('now', () => api.post(s.base + '/host/play'), t('it_talks_after_this_track'))}>
              {t('have_it_talk_now')}
            </Button>
          )}
        </div>
      </div>
      {edit && <HostForm h={h} onClose={() => setEdit(false)} onSave={save} />}
    </Panel>
  )
}

/** What it would say now: each time in a different way. */
function Example({ h, hear }: { h: Host; hear?: boolean }) {
  const s = useStation()
  const [turn, setTurn] = useState(0)
  const on = useVoices().data?.on
  const q = useQuery({ queryKey: [s.id, 'host-words', turn, h], retry: false, placeholderData: (x) => x, queryFn: () => api.get<{ text: string; say: string }>(`${s.base}/host/words${qs({ host: JSON.stringify(h), turn })}`) })
  return (
    <div className="grid w-full gap-1">
      <p className="text-note text-muted">{t('right_now_it_would_say')}</p>
      <p className="max-w-[70ch] text-sm leading-relaxed">{q.error ? q.error.message : (q.data?.text ?? '…')}</p>
      <button type="button" className="inline-flex min-h-8 items-center gap-1.5 justify-self-start text-note font-semibold underline underline-offset-4" onClick={() => setTurn(turn + 1)}>
        <RefreshCw className="size-3.5" /> {t('another_way')}
      </button>
      {hear && q.data && <Listen off={!on} body={{ voice: h.voice, speed: h.speed, text: q.data.say }} />}
    </div>
  )
}

/** The host can only stop in time where somebody has looked for the point. */
function Unheard() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'media', 'singing', 'state'], queryFn: () => api.get<{ search: { mode: string; done: number } }>(s.base + '/media/singing?limit=1') }).data
  if (!q || q.search.done || q.search.mode) return null
  return (
    <Notice tone="amber" action={<LinkButton small to={s.link('music/singing')}>{t('where_the_singing_starts')}</LinkButton>}>
      {t('nobody_has_listened_to_your_music')}
    </Notice>
  )
}

function HostForm({ h, onClose, onSave }: { h: Host; onClose: () => void; onSave: (h: Partial<Host>) => Promise<unknown> }) {
  const f = useForm<Host>({ ...h, enabled: true, every: h.every || 4, speed: h.speed || 1, days: h.days ?? [], lines: h.lines ?? [], ...(!h.voice && { before: true, after: true, station: true }) })
  const [lines, setLines] = useState((h.lines ?? []).join('\n'))
  const voices = useVoices().data
  const area = useRef<HTMLTextAreaElement>(null)
  useEffect(() => {
    if (!f.v.voice && voices) f.set('voice', firstVoice(voices))
  }, [!!voices]) // eslint-disable-line
  const all = f.v.start_time === f.v.end_time
  const v = { ...f.v, lines: lines.split('\n').filter((x) => x.trim()) }
  return (
    <FormDialog
      open
      size="lg"
      title={t('automatic_host')}
      onClose={onClose}
      onSubmit={async () => {
        await onSave(v)
        onClose()
      }}
    >
      <VoicePick value={f.v.voice} onChange={(k) => f.set('voice', k)} />
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('it_talks_every')} help={t('it_stays_quiet_near_jingles')}>
          <NumberInput unit={t('tracks_lowercase')} min={1} max={50} {...f.num('every')} />
        </Field>
        <Field label={t('over_the_beginning_of_the_track')} help={t('its_last_words_go_over_the_music')}>
          <NumberInput unit="s" min={0} max={8} {...f.num('over')} />
        </Field>
        <div className="grid gap-2 sm:col-span-2">
          <Switch {...f.flag('vocals')} label={t('stop_before_the_singing')} help={t('stop_before_the_singing_help')} />
          {f.v.vocals && <Unheard />}
        </div>
      </div>
      <fieldset className="grid gap-2 sm:grid-cols-2">
        <legend className="mb-2 text-sm font-semibold">{t('what_it_says')}</legend>
        <Checkbox {...f.flag('before')} label={t('the_track_that_has_just_ended')} />
        <Checkbox {...f.flag('after')} label={t('the_track_that_comes_next')} />
        <Checkbox {...f.flag('requests')} label={t('who_asked_for_it')} />
        <Checkbox {...f.flag('station')} label={t('the_name_of_the_station')} />
        <Checkbox {...f.flag('clock')} label={t('the_time')} />
      </fieldset>
      <Field label={t('your_own_sentences')} help={t('one_on_each_line_it_says_one')}>
        <Textarea ref={area} rows={4} value={lines} onChange={(e) => setLines(e.target.value)} placeholder={t('write_to_us_from_our_page')} />
      </Field>
      <VoiceMarks voice={f.v.voice} area={area} value={lines} onChange={setLines} />
      <Example h={v} hear />
      <div className="grid gap-3">
        <span className="text-sm font-semibold">{t('when')}</span>
        <Switch checked={all} onChange={(x) => f.setV((o) => ({ ...o, start_time: x ? 0 : 700, end_time: x ? 0 : 2300 }))} label={t('at_any_time_of_the_day')} />
        {!all && (
          <div className="grid max-w-md grid-cols-2 gap-4">
            <Field label={t('from_time')}>
              <Input type="time" required value={hhmm(f.v.start_time)} onChange={(e) => f.set('start_time', fromHhmm(e.target.value))} />
            </Field>
            <Field label={t('to_time')}>
              <Input type="time" required value={hhmm(f.v.end_time)} onChange={(e) => f.set('end_time', fromHhmm(e.target.value))} />
            </Field>
          </div>
        )}
        <DayButtons days={f.v.days ?? []} onChange={(d) => f.set('days', d)} />
      </div>
    </FormDialog>
  )
}
