import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AudioLines, Clapperboard, Download, MoreVertical, Pause, Pencil, Play, Plus, Sparkles, Trash2, Upload, UserRound, Users } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { rich, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { bytes, dateTime, hour, span } from '@/lib/format'
import { preview, usePreview } from '@/lib/player'
import { useNow, useStation } from '@/lib/station'
import type { LiveSession, Streamer } from '@/lib/types'
import { Art, Button, CopyText, Dialog, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Notice, Page, Pager, Panel, Segmented, Select, Switch, Table, Tag, Textarea, confirm, toast, useAction, useForm, useNarrow } from '@/ui'
import { ScheduleEditor, slotText } from '@/ui/schedule-editor'
import { FeedDialog } from '@/ui/feed'
import { Shifts, remindTimes } from '@/ui/shifts'
import { CleanDialog } from './cleaned'

export function DjsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const now = useNow(10_000)
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'streamers'], queryFn: () => api.get<Streamer[]>(s.base + '/streamers') })
  const [edit, setEdit] = useState<Partial<Streamer> | null>(null)
  const [obs, setObs] = useState(0)
  const can = s.can('streamers')
  const again = () => {
    for (const k of ['streamers', 'calendar', 'health']) void qc.invalidateQueries({ queryKey: [s.id, k] })
  }
  const live = s.overview?.live
  const short = s.overview?.station.short_name
  return (
    <Page
      title={t('djs_and_recordings')}
      intro={t('each_dj_has_their_own_credentials')}
      actions={
        <>
          {s.can('studio') && <LinkButton to={s.link('studio')}>{t('go_live_from_the_browser')}</LinkButton>}
          {can && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
              {t('new_dj')}
            </Button>
          )}
        </>
      }
    >
      {s.overview && !s.overview.station.enable_streamers && (
        <Notice tone="amber" action={s.can('profile') && <LinkButton small to={s.link('settings')}>{t('open_the_settings')}</LinkButton>}>
          {t('live_shows_are_turned_off_for_this_station')}
        </Notice>
      )}
      {live && (
        <Notice tone="lamp">
          {rich(live.client ? 'name_is_live_for_duration_with_client' : 'name_is_live_for_duration', {
            name: live.name,
            b: (x) => <strong>{x}</strong>,
            duration: span((now - new Date(live.started_at).getTime()) / 1000),
            client: live.client,
          })}{' '}
          {live.recording && t('the_show_is_being_recorded')}
        </Notice>
      )}
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      <Panel flush>
        {q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title={t('no_djs_yet')} icon={<UserRound />}>
            {t('create_credentials_for_people_broadcasting')}
          </Empty>
        ) : (
          <Table head={['DJ', { label: t('when_they_can_connect'), className: 'max-md:hidden' }, t('status'), '']}>
            {q.data.map((d) => {
              const blocked = d.blocked_until && new Date(d.blocked_until).getTime() > now
              return (
                <tr key={d.id} className="row-hover">
                  <td>
                    <div className="flex items-center gap-3">
                      <Art src={d.art_updated_at ? `/api/public/${short}/streamer-art/${d.id}?v=${d.art_updated_at}` : undefined} name={d.display_name || d.username} className="size-10 rounded-full" />
                      <div>
                        <p className="font-semibold">{d.display_name || d.username}</p>
                        <p className="text-note text-muted">{d.username}</p>
                      </div>
                    </div>
                  </td>
                  <td className="max-w-80 text-muted max-md:hidden">{d.enforce_schedule ? d.schedule?.length ? d.schedule.map((x, i) => <div key={i}>{slotText(x)}</div>) : t('never_a_time_slot_is_missing') : t('whenever_they_like')}</td>
                  <td>{live?.streamer_id === d.id ? <Tag tone="lamp">{t('live')}</Tag> : !d.is_active ? <Tag>{t('turned_off')}</Tag> : blocked ? <Tag tone="amber">{t('blocked_until_time', { time: hour(d.blocked_until!) })}</Tag> : <Tag tone="ok">{t('active')}</Tag>}</td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={t('actions_for_username', { username: d.display_name || d.username })}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(d) },
                          { label: t('come_in_from_obs'), icon: <Clapperboard />, onClick: () => setObs(d.id) },
                          {
                            label: t('delete'),
                            icon: <Trash2 />,
                            danger: true,
                            onClick: async () => {
                              if (await confirm({ title: t('delete_username_question', { username: d.display_name || d.username }), body: t('they_wont_be_able_to_connect'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/streamers/${d.id}`).then(again), t('dj_deleted'))
                            },
                          },
                        ]}
                      />
                    )}
                  </td>
                </tr>
              )
            })}
          </Table>
        )}
      </Panel>
      <Shifts djs={q.data ?? []} />
      <Connect />
      {s.can('reports') && <Recordings />}
      {obs > 0 && <FeedDialog id={'dj' + obs} load={() => api.get(`${s.base}/streamers/${obs}/feed`)} change={(o) => api.post(`${s.base}/streamers/${obs}/feed`, o)} onClose={() => setObs(0)} />}
      {edit && <DjForm d={edit} onClose={() => setEdit(null)} again={again} />}
    </Page>
  )
}

function DjForm({ d, onClose, again }: { d: Partial<Streamer>; onClose: () => void; again: () => void }) {
  const s = useStation()
  const f = useForm<Partial<Streamer>>({ username: '', display_name: '', comments: '', is_active: true, enforce_schedule: false, schedule: [], remind_minutes: 60, ...d, password: '' })
  const [pic, setPic] = useState<File | null>(null)
  return (
    <FormDialog
      open
      size="lg"
      title={d.id ? t('edit_username', { username: d.display_name || d.username }) : t('new_dj')}
      onClose={onClose}
      onSubmit={async () => {
        const r = d.id ? await api.put(`${s.base}/streamers/${d.id}`, f.v) : await api.post(s.base + '/streamers', f.v)
        if (pic) await api.upload(`${s.base}/streamers/${r.id}/art`, pic).catch((e) => toast(e.message, 'error'))
        again()
        onClose()
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('on_air_name')} help={t('what_listeners_read')}>
          <Input autoFocus {...f.text('display_name')} />
        </Field>
        <Field label={t('username')}>
          <Input required autoComplete="off" {...f.text('username')} />
        </Field>
        <Field label={t('password')} help={d.id ? t('leave_it_empty_to_keep') : t('at_least_6_characters_with_no')}>
          <Input type="password" autoComplete="new-password" required={!d.id} {...f.text('password')} />
        </Field>
        <div className="grid content-start gap-1.5">
          <span className="text-sm font-semibold">{t('photo')}</span>
          <span className="justify-self-start">
            <FilePick accept="image/*" onFiles={(x) => setPic(x[0])}>
              <Upload className="size-4" />
              {pic ? pic.name.slice(0, 24) : d.art_updated_at ? t('change_photo') : t('choose_a_photo')}
            </FilePick>
          </span>
        </div>
      </div>
      <Switch {...f.flag('is_active')} label={t('can_connect')} />
      <Switch {...f.flag('enforce_schedule')} label={t('only_at_set_times')} help={t('outside_these_times_the_connection')} />
      <div className="grid gap-2">
        <p className="text-sm font-semibold">{t('times')}</p>
        <p className="text-note text-muted">{t('they_appear_in_the_schedule_even')}</p>
        <ScheduleEditor dj value={f.v.schedule ?? []} onChange={(x) => f.set('schedule', x)} />
      </div>
      <Field label={t('remind_them_before')} help={t('on_telegram_if_they_connect_it')} className="max-w-md">
        <Select value={f.v.remind_minutes} onChange={(e) => f.set('remind_minutes', Number(e.target.value))}>
          {remindTimes(f.v.remind_minutes ?? 60).map(([n, l]) => (
            <option key={n} value={n}>
              {l}
            </option>
          ))}
        </Select>
      </Field>
      <Field label={t('notes')}>
        <Textarea {...f.text('comments')} />
      </Field>
    </FormDialog>
  )
}

function Connect() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'connection'], queryFn: () => api.get<{ stream_port: string; shoutcast_port: string; mount: string }>(s.base + '/connection') })
  const narrow = useNarrow()
  const [prog, setProg] = useState(0)
  const c = q.data
  if (!c) return null
  const copy = (label: string, text: string) => <CopyText text={text} label={t('copy_what', { what: label })} />
  const not = <span className="text-muted">{t('not_needed')}</span>
  const rows: [string, ReactNode, ReactNode][] = [
    [t('server'), copy(t('server'), location.hostname), copy(t('server'), location.hostname)],
    [t('port'), copy(t('port'), c.stream_port), copy(t('port'), c.shoutcast_port)],
    [t('mount_point'), copy(t('mount_point'), c.mount), not],
    [t('username'), t('the_djs_own_username'), not],
    [t('password'), t('the_djs_own_password'), <code className="font-sans text-note">{t('username_password')}</code>],
  ]
  // One program at a time on phones: two columns of addresses do not fit.
  const names = [t('icecast_recommended'), 'Shoutcast v1']
  const shown = narrow ? [prog] : [0, 1]
  return (
    <Panel title={t('connect_a_program')} flush>
      <p className="px-5 pb-2 text-sm text-muted">{t('choose_icecast_if_the_program_allows')}</p>
      {narrow && (
        <div className="px-5 pb-2">
          <Segmented label={t('program')} value={String(prog)} onChange={(v) => setProg(Number(v))} options={names.map((label, i) => ({ value: String(i), label }))} />
        </div>
      )}
      <Table head={[t('field'), ...shown.map((i) => names[i])]}>
        {rows.map((r) => (
          <tr key={r[0]}>
            <td className="text-muted">{r[0]}</td>
            {shown.map((i) => (
              <td key={i}>{r[i + 1]}</td>
            ))}
          </tr>
        ))}
      </Table>
    </Panel>
  )
}

function Recordings() {
  const s = useStation()
  const qc = useQueryClient()
  const pv = usePreview()
  const { run } = useAction()
  const [offset, setOffset] = useState(0)
  const q = useQuery({ queryKey: [s.id, 'broadcasts', offset], queryFn: () => api.get<{ total: number; rows: LiveSession[] }>(`${s.base}/broadcasts${qs({ limit: 20, offset })}`) })
  const can = s.can('streamers')
  const tz = s.overview?.station.timezone
  const rec = s.overview?.station.broadcast.record_streams
  const film = (l: LiveSession) => `/api${s.base}/broadcasts/${l.id}/video`
  const [clean, setClean] = useState<{ rec: number; title: string } | null>(null)
  const [shown, setFilm] = useState<{ src: string; title: string } | null>(null)
  return (
    <Panel title={t('past_shows')} flush>
      {!rec && <p className="px-5 pb-2 text-sm text-muted">{t('automatic_recording_is_off_you_can')}</p>}
      {!q.data ? (
        <Loading />
      ) : !q.data.rows.length ? (
        <Empty title={t('no_live_shows_yet')} icon={<AudioLines />}>
          {t('here_youll_find_who_broadcast')}
        </Empty>
      ) : (
        <Table head={[t('when'), 'DJ', t('length'), { label: t('program'), className: 'max-md:hidden' }, t('recording'), t('video'), '']}>
          {q.data.rows.map((l) => {
            const src = `/api${s.base}/broadcasts/${l.id}/audio${l.clean_used ? '?clean=1' : ''}`
            const name = l.streamer?.display_name || l.streamer?.username || (l.streamer_id ? t('dj_deleted') : t('the_radio_in_the_backpack'))
            return (
              <tr key={l.id}>
                <td className="num whitespace-nowrap">{dateTime(l.started_at, tz)}</td>
                <td className="font-medium">{name}</td>
                <td className="num whitespace-nowrap">{l.ended_at ? span((+new Date(l.ended_at) - +new Date(l.started_at)) / 1000) : <Tag tone="lamp">{t('in_progress')}</Tag>}</td>
                <td className="max-w-48 truncate text-muted max-md:hidden">{l.client}</td>
                <td>
                  {l.recording_path && l.ended_at ? (
                    can ? (
                      <span className="flex items-center gap-1">
                        <IconButton label={pv.is(src) ? t('pause') : t('listen')} onClick={() => preview.toggle({ src, title: `${name}, ${dateTime(l.started_at, tz)}` })}>
                          {pv.is(src) ? <Pause className="size-4" /> : <Play className="size-4" />}
                        </IconButton>
                        <IconButton label={t('download')} onClick={() => (location.href = src + (l.clean_used ? '&' : '?') + 'download=1')}>
                          <Download className="size-4" />
                        </IconButton>
                        <IconButton label={t('clean_up_the_sound')} onClick={() => setClean({ rec: l.id, title: `${name}, ${dateTime(l.started_at, tz)}` })}>
                          <Sparkles className="size-4" />
                        </IconButton>
                        <span className="num text-note text-muted">{bytes(l.recording_size)}</span>
                      </span>
                    ) : (
                      bytes(l.recording_size)
                    )
                  ) : (
                    <span className="text-muted">{t('no')}</span>
                  )}
                  {(l.clean_state || l.clean_path) && <Tag tone={l.clean_state === 'error' ? 'lamp' : undefined}>{t(l.clean_state === 'error' ? 'not_cleaned' : l.clean_state ? 'cleaning_up' : l.clean_used ? 'cleaned_up' : 'cleaned_copy_ready')}</Tag>}
                  {l.voices_path && can && (
                    <span className="flex items-center gap-1">
                      <IconButton label={t('the_voices_one_by_one')} onClick={() => (location.href = `/api${s.base}/broadcasts/${l.id}/voices`)}>
                        <Users className="size-4" />
                      </IconButton>
                      <span className="num text-note text-muted">{bytes(l.voices_size)}</span>
                    </span>
                  )}
                </td>
                <td>
                  {l.video_path && can ? (
                    <span className="flex items-center gap-1">
                      <IconButton label={t('watch')} onClick={() => setFilm({ src: film(l), title: `${name}, ${dateTime(l.started_at, tz)}` })}>
                        <Clapperboard className="size-4" />
                      </IconButton>
                      <IconButton label={t('download')} onClick={() => (location.href = film(l) + '?download=1')}>
                        <Download className="size-4" />
                      </IconButton>
                      <span className="num text-note text-muted">{bytes(l.video_size)}</span>
                    </span>
                  ) : (
                    <span className="text-muted">{t('no')}</span>
                  )}
                </td>
                <td className="text-right">
                  {can && l.ended_at && (
                    <IconButton
                      label={t('delete')}
                      onClick={async () => {
                        if (await confirm({ title: t('delete_this_show'), body: l.recording_path || l.video_path ? t('the_recording_is_deleted_too') : undefined, action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/broadcasts/${l.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'broadcasts'] })))
                      }}
                    >
                      <Trash2 className="size-4" />
                    </IconButton>
                  )}
                </td>
              </tr>
            )
          })}
        </Table>
      )}
      {q.data && <Pager total={q.data.total} limit={20} offset={offset} onChange={setOffset} />}
      {clean && <CleanDialog {...clean} onClose={() => setClean(null)} />}
      {shown && (
        <Dialog open size="lg" title={shown.title} onClose={() => setFilm(null)}>
          <video src={shown.src} controls autoPlay playsInline className="aspect-video w-full rounded-ctl bg-black" />
        </Dialog>
      )}
    </Panel>
  )
}
