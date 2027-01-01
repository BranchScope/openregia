import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, MoreVertical, Pencil, Play, Plus, Trash2, Zap } from 'lucide-react'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago, fromHhmm, hhmm, showHhmm } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Announcement, AutoStep, Automation, LiveVideo, Podcast, Webhook } from '@/lib/types'
import { Button, Empty, Field, FormDialog, IconButton, Input, Loading, Menu, Notice, NumberInput, Panel, Select, Switch, Textarea, confirm, toast, useAction, useForm } from '@/ui'
import { MediaField } from '@/ui/media-field'
import { DayButtons } from '@/ui/schedule-editor'
import { usePlaylists } from '@/ui/tape'

const whens = (): [string, string][] => [
  ['live_connect', t('a_dj_goes_live')],
  ['live_disconnect', t('a_live_show_ends')],
  ['recording', t('the_recording_of_a_show_is_ready')],
  ['show_soon', t('a_show_is_about_to_start')],
  ['listeners', t('there_are_at_least_so_many_listeners')],
  ['clock', t('at_a_time_of_the_day')],
  ['silence', t('the_station_goes_silent')],
  ['silence_end', t('the_sound_comes_back')],
  ['station_online', t('the_station_turns_on')],
  ['station_offline', t('the_station_turns_off')],
  ['request', t('a_listener_requests_a_track')],
  ['message', t('a_listener_writes_to_the_studio')],
  ['few_listeners', t('far_fewer_people_than_usual_listen')],
]
const dos = (): [string, string][] => [
  ['telegram', t('write_to_the_team_on_telegram')],
  ['integration', t('send_an_integration')],
  ['podcast', t('publish_the_recording_in_a_podcast')],
  ['track', t('put_a_track_on_air')],
  ['announcement', t('put_an_announcement_on_air')],
  ['live_on', t('start_a_live_video')],
  ['live_off', t('stop_a_live_video')],
  ['playlist_on', t('turn_on_a_playlist')],
  ['playlist_off', t('turn_off_a_playlist')],
  ['wait', t('wait_a_while')],
]
const label = (l: [string, string][], k: string) => l.find((x) => x[0] === k)?.[1] ?? k
const step = (d: string): AutoStep => ({ do: d, id: 0, text: '', next: false, wait: d === 'wait' ? 60 : 0 })

/** When something happens, do something: without anybody at the computer. */
export function Automations() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: [s.id, 'automations'], queryFn: () => api.get<Automation[]>(s.base + '/automations') })
  const [edit, setEdit] = useState<Partial<Automation> | null>(null)
  const can = s.can('webhooks')
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'automations'] })
  const playlists = usePlaylists()
  const about = (y: AutoStep) => (y.do.startsWith('playlist') ? playlists.data?.find((p) => p.id === y.id)?.name : y.do === 'wait' ? `${y.wait} s` : y.text.slice(0, 80))
  const when = (x: Automation) => (x.when === 'listeners' ? plural(x.listeners, 'with_at_least_n_listeners') : x.when === 'clock' ? t('every_day_at_time', { time: showHhmm(x.clock) }) : label(whens(), x.when))
  return (
    <>
      <Panel
        flush
        title={t('when_something_happens_do_something')}
        actions={
          can && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
              {t('new_automation')}
            </Button>
          )
        }
      >
        {!q.data ? (
          <Loading />
        ) : !q.data.length ? (
          <Empty title={t('no_automations_yet')} icon={<Zap />}>
            {t('for_example_when_a_recording_is_ready')}
          </Empty>
        ) : (
          <ul>
            {q.data.map((x) => (
              <li key={x.id} className="flex items-start gap-3 border-b border-line/60 px-5 py-4 last:border-0">
                <div className="grid min-w-0 flex-1 gap-1">
                  <p className="font-bold">{x.name}</p>
                  <p className="text-sm">{when(x)}</p>
                  <ol className="list-decimal pl-5 text-sm">
                    {x.then.map((y, i) => (
                      <li key={i}>
                        {label(dos(), y.do)}
                        <span className="text-muted"> {about(y)}</span>
                      </li>
                    ))}
                  </ol>
                  <p className="text-note text-muted">{x.last_run ? t('last_time_when', { when: ago(x.last_run) }) : t('it_has_never_run')}</p>
                </div>
                <Switch label={<span className="sr-only">{t('name_active', { name: x.name })}</span>} checked={x.is_enabled} disabled={!can} onChange={(v) => void run('t', () => api.put(`${s.base}/automations/${x.id}`, { is_enabled: v }).then(again))} />
                {can && (
                  <Menu
                    label={t('actions_for_name', { name: x.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(x) },
                      { label: t('try_it_now'), icon: <Play />, disabled: busy === 'run', onClick: () => void run('run', () => api.post(`${s.base}/automations/${x.id}/run`).finally(again), t('done')) },
                      {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_name_question', { name: x.name }), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/automations/${x.id}`).then(again))
                        },
                      },
                    ]}
                  />
                )}
              </li>
            ))}
          </ul>
        )}
      </Panel>
      {q.data?.some((x) => x.last_error) && (
        <Notice tone="lamp">
          {q.data
            .filter((x) => x.last_error)
            .map((x) => (
              <p key={x.id}>
                <strong>{x.name}:</strong> {x.last_error}
              </p>
            ))}
        </Notice>
      )}
      {edit && <AutomationForm x={edit} onClose={() => setEdit(null)} again={again} />}
    </>
  )
}

function AutomationForm({ x, onClose, again }: { x: Partial<Automation>; onClose: () => void; again: () => unknown }) {
  const s = useStation()
  const f = useForm<Partial<Automation>>({ name: '', is_enabled: true, when: 'live_connect', listeners: 50, clock: 800, days: [], pause: 0, then: [step('telegram')], ...x })
  const v = f.v
  const then = v.then ?? []
  const list = <T,>(what: string, on: boolean) => useQuery({ queryKey: [s.id, what], enabled: on, queryFn: () => api.get<T[]>(`${s.base}/${what}`) }).data // eslint-disable-line
  const uses = (...k: string[]) => then.some((y) => k.includes(y.do))
  const hooks = list<Webhook>('webhooks', uses('integration'))
  const pods = list<Podcast>('podcasts', uses('podcast'))?.filter((p) => p.source === 'manual')
  const says = list<Announcement>('announcements', uses('announcement'))
  const lives = list<LiveVideo>('lives', uses('live_on', 'live_off'))
  const plays = usePlaylists().data
  const set = (i: number, o: Partial<AutoStep>) => f.set('then', then.map((y, k) => (k === i ? { ...y, ...o } : y)))
  const move = (i: number, d: number) => {
    const l = [...then]
    ;[l[i], l[i + d]] = [l[i + d], l[i]]
    f.set('then', l)
  }
  const pick = (i: number, y: AutoStep, name: string, l?: { id: number; name: string }[], all?: string) => (
    <Field label={name}>
      <Select required={!all} value={y.id || ''} onChange={(e) => set(i, { id: Number(e.target.value) })}>
        <option value="">{all ?? (l && !l.length ? t('there_are_none_yet') : t('choose'))}</option>
        {l?.map((o) => (
          <option key={o.id} value={o.id}>
            {o.name}
          </option>
        ))}
      </Select>
    </Field>
  )
  const late = (i: number, y: AutoStep) => <Switch checked={y.next} onChange={(next) => set(i, { next })} label={t('wait_for_the_end_of_the_track')} />
  return (
    <FormDialog
      open
      size="lg"
      title={v.id ? t('edit_name', { name: x.name }) : t('new_automation')}
      onClose={onClose}
      onSubmit={async () => {
        await (v.id ? api.put(`${s.base}/automations/${v.id}`, v) : api.post(s.base + '/automations', v))
        toast(t('automation_saved'))
        await again()
        onClose()
      }}
    >
      <Field label={t('name')}>
        <Input autoFocus required maxLength={100} placeholder={t('the_show_becomes_a_podcast')} {...f.text('name')} />
      </Field>
      <div className="grid items-start gap-4 sm:grid-cols-2">
        <Field label={t('when')}>
          <Select {...f.text('when')}>
            {whens().map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        {v.when === 'listeners' && (
          <Field label={t('how_many')}>
            <NumberInput required min={1} {...f.num('listeners')} />
          </Field>
        )}
        {v.when === 'clock' && (
          <Field label={t('at_what_time')}>
            <Input type="time" required value={hhmm(v.clock ?? 0)} onChange={(e) => f.set('clock', fromHhmm(e.target.value))} />
          </Field>
        )}
        {v.when !== 'clock' && (
          <Field label={t('at_most_once_every')} help={t('n0_every_time')}>
            <NumberInput unit="min" min={0} {...f.num('pause')} />
          </Field>
        )}
      </div>
      {v.when === 'clock' && <DayButtons days={v.days ?? []} onChange={(d) => f.set('days', d)} />}
      <div className="grid gap-3">
        <p className="text-sm font-semibold">{t('what_to_do_in_order')}</p>
        {then.map((y, i) => (
          <div key={i} className="grid gap-3 rounded-ctl border border-line p-3">
            <div className="flex items-center gap-2">
              <span className="num w-5 text-center text-sm text-muted">{i + 1}</span>
              <Select aria-label={t('what_to_do')} className="min-w-0 flex-1" value={y.do} onChange={(e) => set(i, step(e.target.value))}>
                {dos()
                  .filter(([k]) => k !== 'podcast' || v.when === 'recording' || y.do === 'podcast')
                  .map(([k, l]) => (
                    <option key={k} value={k}>
                      {l}
                    </option>
                  ))}
              </Select>
              <IconButton label={t('move_up')} disabled={!i} onClick={() => move(i, -1)}>
                <ArrowUp className="size-4" />
              </IconButton>
              <IconButton label={t('move_down')} disabled={i === then.length - 1} onClick={() => move(i, 1)}>
                <ArrowDown className="size-4" />
              </IconButton>
              <IconButton label={t('remove')} disabled={then.length === 1} onClick={() => f.set('then', then.filter((_, k) => k !== i))}>
                <Trash2 className="size-4" />
              </IconButton>
            </div>
            {y.do === 'telegram' && (
              <Field label={t('message')} help={t('you_can_use_now_title_now')}>
                <Textarea required rows={2} maxLength={1500} value={y.text} onChange={(e) => set(i, { text: e.target.value })} />
              </Field>
            )}
            {y.do === 'integration' && (
              <>
                {pick(i, y, t('integration'), hooks)}
                <Field label={t('another_text_for_it')} help={t('empty_it_sends_its_own')}>
                  <Textarea rows={2} maxLength={1500} value={y.text} onChange={(e) => set(i, { text: e.target.value })} />
                </Field>
              </>
            )}
            {y.do === 'podcast' && pick(i, y, t('podcast'), pods?.map((p) => ({ id: p.id, name: p.title })))}
            {y.do === 'track' && (
              <>
                <MediaField label={t('track')} value={y.id} onChange={(id) => set(i, { id: id ?? 0 })} />
                {late(i, y)}
              </>
            )}
            {y.do === 'announcement' && (
              <>
                {pick(i, y, t('announcement_field'), says)}
                {late(i, y)}
              </>
            )}
            {(y.do === 'live_on' || y.do === 'live_off') && pick(i, y, t('live_video'), lives, t('all_of_them'))}
            {(y.do === 'playlist_on' || y.do === 'playlist_off') && pick(i, y, t('playlist'), plays)}
            {y.do === 'wait' && (
              <Field label={t('how_long')} className="max-w-40">
                <NumberInput required unit="s" min={1} max={3600} value={y.wait} onValue={(n) => set(i, { wait: n ?? 0 })} />
              </Field>
            )}
          </div>
        ))}
        {then.length < 10 && (
          <Button className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => f.set('then', [...then, step('telegram')])}>
            {t('add_something_to_do')}
          </Button>
        )}
      </div>
      <Switch {...f.flag('is_enabled')} label={t('active')} />
    </FormDialog>
  )
}
