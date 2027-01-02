import { useQuery, useQueryClient } from '@tanstack/react-query'
import { LifeBuoy, Pencil } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { dateTime, hour, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { PlanRun, Streamer } from '@/lib/types'
import { Button, Checkbox, Choice, Field, Fold, FormDialog, IconButton, Loading, Notice, Panel, Select, Switch, Textarea, confirm, useAction, useForm } from '.'
import { BotsOff } from './bots'
import { MediaField } from './media-field'
import { VoicePick, firstVoice, useVoices } from './voice-pick'

interface Plan {
  is_enabled: boolean
  minutes: number
  drops: boolean
  what: '' | 'playlist' | 'rerun' | 'prepared'
  playlist_id: number
  session_id: number
  again: boolean
  prepared_id: number
  before: '' | 'words' | 'track'
  words: string
  voice: string
  media_id: number
}
interface Named {
  id: number
  name: string
}
interface Plans {
  plan: Plan
  shows: (Named & { plan: Plan | null })[]
  now: PlanRun | null
  last: PlanRun[]
  playlists: Named[]
  prepared: Named[]
  recordings: { id: number; who: string; at: string; length: number; no: number }[]
}

/** What goes on air, in a few words. */
const what = (r: PlanRun, tz?: string) => (r.of ? t('rerun_of_name_day', { name: r.title, day: dateTime(r.of, tz) }) : r.title)
const why = (r: PlanRun, tz?: string) => t(r.session_id ? 'host_was_cut_off_and_did_not_come_back' : 'host_is_not_on_air_for_show_at', { host: r.host, show: r.show || r.host, time: hour(r.start, tz) })

/** While something is on air in place of who is not there. */
export function PlanNote() {
  const s = useStation()
  const { run, busy } = useAction()
  const r = s.overview?.plan_b
  const tz = s.overview?.station.timezone
  if (!r) return null
  const stop = async () => {
    if (await confirm({ title: t('stop_the_plan_b_question'), body: t('the_usual_music_comes_back'), action: t('stop_it') })) await run('plan', () => api.post(s.base + '/plan-b/stop'), t('the_usual_music_is_back'))
  }
  return (
    <div role="status">
      <Notice
        tone="amber"
        action={
          s.can('broadcast') && (
            <Button small busy={!!busy} onClick={() => void stop()}>
              {t('stop_it')}
            </Button>
          )
        }
      >
        {why(r, tz)} {t('in_the_meantime_what_is_on_air', { what: what(r, tz) })} {t('whoever_goes_live_takes_its_place')}
      </Notice>
    </div>
  )
}

/** On the page of the DJs: what goes on air when the host of a show is not there. */
export function PlanB({ djs }: { djs: Streamer[] }) {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const [edit, setEdit] = useState<number | null>(null)
  const q = useQuery({ queryKey: [s.id, 'plan-b', s.overview?.plan_b?.id ?? 0], queryFn: () => api.get<Plans>(s.base + '/plan-b') })
  const d = q.data
  const can = s.can('streamers')
  if (!djs.length) return null
  const says = (p: Plan) => {
    const name = p.what === 'playlist' ? d!.playlists.find((x) => x.id === p.playlist_id)?.name : p.what === 'prepared' ? d!.prepared.find((x) => x.id === p.prepared_id)?.name : p.session_id ? recorded(d!.recordings.find((x) => x.id === p.session_id), tz) : t('the_last_recording_of_the_show')
    return name ? t('after_n_what', { n: plural(p.minutes, 'n_minutes'), what: name }) : t('what_was_chosen_is_not_there_any_more')
  }
  const own = d?.shows.filter((x) => x.plan) ?? []
  const used = !!d && (d.plan.is_enabled || own.length > 0)
  const row = (id: number, name: string, text: string) => (
    <li key={id} className="flex items-center gap-3 border-b border-line/60 py-2 last:border-0">
      <span className="grid min-w-0 flex-1">
        <span className="truncate text-sm font-semibold">{name}</span>
        <span className="text-note text-muted wrap-anywhere">{text}</span>
      </span>
      {can && (
        <IconButton label={t('change_name', { name })} onClick={() => setEdit(id)}>
          <Pencil className="size-4" />
        </IconButton>
      )}
    </li>
  )
  return (
    <Panel title={t('if_the_host_is_not_there')}>
      <div className="grid gap-4">
        <p className="text-sm text-muted">{t('if_the_host_is_not_there_help')}</p>
        {q.isLoading ? (
          <Loading rows={1} />
        ) : !d ? null : !used ? (
          can && (
            <Button className="justify-self-start" icon={<LifeBuoy className="size-4" />} onClick={() => setEdit(0)}>
              {t('choose_what_goes_on_air')}
            </Button>
          )
        ) : (
          <>
            {!djs.some((x) => x.is_active && x.schedule?.length) && <Notice tone="amber">{t('no_dj_has_times_yet')}</Notice>}
            <ul>
              {row(0, t('every_show'), d.plan.is_enabled ? says(d.plan) : t('the_usual_music_goes_on'))}
              {own.map((x) => row(x.id, x.name, x.plan!.is_enabled ? says(x.plan!) : t('the_usual_music_goes_on')))}
            </ul>
          </>
        )}
        {used && d.shows.length > own.length && can && (
          <Fold title={t('a_show_different_from_the_others')}>
            <div className="flex flex-wrap gap-2">
              {d.shows
                .filter((x) => !x.plan)
                .map((x) => (
                  <Button key={x.id} small onClick={() => setEdit(x.id)}>
                    {x.name}
                  </Button>
                ))}
            </div>
          </Fold>
        )}
        {!!d?.last.length && (
          <Fold title={t('when_it_was_needed')}>
            <ul className="grid gap-2 text-sm">
              {d.last.map((r) => (
                <li key={r.id}>
                  <span className="num text-muted">{dateTime(r.started_at, tz)}</span> {why(r, tz)} {r.what ? t('in_its_place_what', { what: what(r, tz) }) : r.title}
                </li>
              ))}
            </ul>
          </Fold>
        )}
      </div>
      {edit != null && d && <PlanForm d={d} show={d.shows.find((x) => x.id === edit)} begin={!used} onClose={() => setEdit(null)} />}
    </Panel>
  )
}

const recorded = (x: Plans['recordings'][number] | undefined, tz?: string) => x && `${x.who}, ${dateTime(x.at, tz)}`

function PlanForm({ d, show, begin, onClose }: { d: Plans; show?: Plans['shows'][number]; begin: boolean; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const tz = s.overview?.station.timezone
  const voices = useVoices().data
  const was = show ? show.plan : d.plan
  const [as, setAs] = useState<'same' | 'own' | 'never'>(!show ? 'own' : !was ? 'same' : was.is_enabled ? 'own' : 'never')
  const first: Plan = { is_enabled: true, minutes: 5, drops: true, what: 'playlist', playlist_id: 0, session_id: 0, again: false, prepared_id: 0, before: '', words: '', voice: '', media_id: 0 }
  const from = was?.what ? was : d.plan.what ? d.plan : first
  const f = useForm<Plan>({ ...from, is_enabled: begin || !!show || from.is_enabled })
  const on = show ? as === 'own' : f.v.is_enabled
  const save = async () => {
    await api.put(s.base + '/plan-b', { show: show?.id ?? 0, plan: show && as === 'same' ? null : { ...f.v, is_enabled: on } })
    await qc.invalidateQueries({ queryKey: [s.id, 'plan-b'] })
    onClose()
  }
  const times = [...new Set([1, 3, 5, 10, 15, 20, 30, f.v.minutes])].sort((a, b) => a - b)
  return (
    <FormDialog open onClose={onClose} title={show ? t('if_the_host_of_show_is_not_there', { show: show.name }) : t('if_the_host_is_not_there')} onSubmit={save}>
      {show ? (
        <Choice
          value={as}
          onChange={setAs}
          options={[
            { value: 'same', label: t('as_every_other_show') },
            { value: 'own', label: t('something_of_its_own') },
            { value: 'never', label: t('the_usual_music_goes_on') },
          ]}
        />
      ) : (
        <Switch {...f.flag('is_enabled')} label={t('put_something_on_air_by_itself')} help={t('put_something_on_air_by_itself_help')} />
      )}
      {on && (
        <>
          <Field label={t('how_long_to_wait')}>
            <Select value={f.v.minutes} onChange={(e) => f.set('minutes', Number(e.target.value))}>
              {times.map((n) => (
                <option key={n} value={n}>
                  {plural(n, 'n_minutes')}
                </option>
              ))}
            </Select>
          </Field>
          <Choice
            value={f.v.what}
            onChange={(x) => f.set('what', x)}
            options={[
              { value: 'playlist', label: t('a_playlist'), help: t('until_the_end_of_the_show') },
              { value: 'rerun', label: t('a_rerun'), help: d.recordings.length ? t('a_rerun_help') : t('there_are_no_recordings_yet'), disabled: !d.recordings.length && f.v.what !== 'rerun' },
              { value: 'prepared', label: t('a_prepared_show'), help: d.prepared.length ? t('a_prepared_show_help') : t('no_prepared_show_is_ready'), disabled: !d.prepared.length && f.v.what !== 'prepared' },
            ]}
          />
          {f.v.what === 'playlist' && (
            <Field label={t('playlist')} help={t('it_may_be_turned_off_the_rest_of_the_time')}>
              <Select required value={f.v.playlist_id || ''} onChange={(e) => f.set('playlist_id', Number(e.target.value))}>
                <option value="">{t('choose')}</option>
                {d.playlists.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.name}
                  </option>
                ))}
              </Select>
            </Field>
          )}
          {f.v.what === 'rerun' && (
            <>
              <Field label={t('recording')}>
                <Select value={f.v.session_id} onChange={(e) => f.set('session_id', Number(e.target.value))}>
                  <option value={0}>{t('the_last_recording_of_the_show')}</option>
                  {d.recordings.map((x) => (
                    <option key={x.id} value={x.id} disabled={x.no > 0}>
                      {recorded(x, tz)} ({span(x.length)}){x.no > 0 && ` – ${t('a_guest_said_no')}`}
                    </option>
                  ))}
                </Select>
              </Field>
              <Checkbox checked={f.v.again} onChange={(x) => f.set('again', x)} label={t('our_recordings_may_go_on_air_again')} />
            </>
          )}
          {f.v.what === 'prepared' && (
            <Field label={t('a_prepared_show')}>
              <Select required value={f.v.prepared_id || ''} onChange={(e) => f.set('prepared_id', Number(e.target.value))}>
                <option value="">{t('choose')}</option>
                {d.prepared.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.name}
                  </option>
                ))}
              </Select>
            </Field>
          )}
          <Field label={t('a_message_before')}>
            <Select
              value={f.v.before}
              onChange={(e) => {
                f.set('before', e.target.value as Plan['before'])
                if (e.target.value === 'words' && !f.v.voice) f.set('voice', firstVoice(voices) ?? '')
                if (e.target.value === 'words' && !f.v.words) f.set('words', t('plan_b_words'))
              }}
            >
              <option value="">{t('no_message')}</option>
              <option value="words">{t('words_that_a_voice_reads')}</option>
              <option value="track">{t('a_recording_of_yours')}</option>
            </Select>
          </Field>
          {f.v.before === 'words' &&
            (voices && !voices.on ? (
              <BotsOff text={t('the_message_needs_a_voice')} />
            ) : (
              <>
                <Field label={t('what_it_says')}>
                  <Textarea rows={2} maxLength={500} required {...f.text('words')} />
                </Field>
                <VoicePick value={f.v.voice} onChange={(voice) => f.set('voice', voice)} hear={{ text: f.v.words, speed: 1 }} />
              </>
            ))}
          {f.v.before === 'track' && <MediaField label={t('recording')} value={f.v.media_id} onChange={(id) => f.set('media_id', id ?? 0)} />}
          <Switch {...f.flag('drops')} label={t('also_when_the_line_drops')} help={t('also_when_the_line_drops_help')} />
        </>
      )}
    </FormDialog>
  )
}
