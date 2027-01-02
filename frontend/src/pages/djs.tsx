import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Cable, Clapperboard, Copy, MoreVertical, Pencil, Plus, Trash2, Upload, UserRound } from 'lucide-react'
import { useState } from 'react'
import { useOpen } from '@/lib/open'
import type { ReactNode } from 'react'
import { plural, rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { bytes, dateTime, hour, span } from '@/lib/format'
import { useNow, useStation } from '@/lib/station'
import type { Streamer } from '@/lib/types'
import { SpanPicker, spanText } from '@/ui/span'
import { Art, Button, Choice, CopyText, Dialog, Empty, ErrorBox, Field, FilePick, FormDialog, Input, LinkButton, Loading, Menu, Notice, Page, Panel, Segmented, Select, Switch, Table, Tag, Textarea, confirm, copy, toast, useAction, useForm, useNarrow } from '@/ui'
import { ScheduleEditor, slotText } from '@/ui/schedule-editor'
import { SeasonNote } from '@/ui/season-note'
import { FeedDialog } from '@/ui/feed'
import { Shifts, remindTimes } from '@/ui/shifts'
import { PlanB, PlanNote } from '@/ui/plan-b'
import { Recordings } from './recordings'
import type { PastShows } from './recordings'

export function DjsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const now = useNow(10_000)
  const { run } = useAction()
  const [how, setHow] = useState<{ d: Streamer; password?: string } | null>(null)
  const [gone, setGone] = useState<Streamer | null>(null)
  const q = useQuery({ queryKey: [s.id, 'streamers'], queryFn: () => api.get<Streamer[]>(s.base + '/streamers') })
  const [edit, setEdit] = useState<Partial<Streamer> | null>(null)
  const [obs, setObs] = useState(0)
  const can = s.can('streamers')
  useOpen(q.data, (x) => can && setEdit(x))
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
      <SeasonNote part="djs" />
      <PlanNote />
      {live && (
        <Notice
          tone="lamp"
          action={
            s.can('broadcast') && (
              <Button
                small
                onClick={async () => {
                  if (await confirm({ title: t('disconnect_name', { name: live.name }), body: t('the_show_ends_right_away'), action: t('disconnect'), danger: true })) await run('kick', () => api.post(s.base + '/kick-dj'), t('dj_disconnected'))
                }}
              >
                {t('disconnect')}
              </Button>
            )
          }
        >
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
          <Empty
            title={t('no_djs_yet')}
            icon={<UserRound />}
            action={
              can && (
                <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
                  {t('new_dj')}
                </Button>
              )
            }
          >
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
                  <td>{live?.streamer_id === d.id ? <Tag tone="lamp">{t('live')}</Tag> : !d.is_active ? <Tag>{t('turned_off')}</Tag> : d.ends_at && Date.parse(d.ends_at) < Date.now() ? <Tag title={t('ended_at_time', { time: dateTime(d.ends_at) })}>{t('their_time_is_over')}</Tag> : d.starts_at && Date.parse(d.starts_at) > Date.now() ? <Tag title={spanText({ from: d.starts_at, until: d.ends_at })}>{t('not_yet')}</Tag> : blocked ? <Tag tone="amber">{t('blocked_until_time', { time: hour(d.blocked_until!) })}</Tag> : <Tag tone="ok">{t('active')}</Tag>}</td>
                  <td className="text-right whitespace-nowrap">
                    <span className="mr-1 max-sm:hidden">
                      <Button small icon={<Cable className="size-4" />} onClick={() => setHow({ d })}>
                        {t('how_to_connect')}
                      </Button>
                    </span>
                    {can && (
                      <Menu
                        label={t('actions_for_username', { username: d.display_name || d.username })}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(d) },
                          { label: t('how_to_connect'), icon: <Cable />, onClick: () => setHow({ d }) },
                          { label: t('come_in_from_obs'), icon: <Clapperboard />, onClick: () => setObs(d.id) },
                          { label: t('delete'), icon: <Trash2 />, danger: true, onClick: () => setGone(d) },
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
      <PlanB djs={q.data ?? []} />
      {s.can('reports') && <Recordings />}
      <Connect />
      {obs > 0 && <FeedDialog id={'dj' + obs} load={() => api.get(`${s.base}/streamers/${obs}/feed`)} change={(o) => api.post(`${s.base}/streamers/${obs}/feed`, o)} onClose={() => setObs(0)} />}
      {edit && <DjForm d={edit} onClose={() => setEdit(null)} again={again} onKey={(d, password) => setHow({ d, password })} />}
      {how && <HowToConnect {...how} onClose={() => setHow(null)} />}
      {gone && <DeleteDj d={gone} onClose={() => setGone(null)} again={() => (again(), void qc.invalidateQueries({ queryKey: [s.id, 'broadcasts'] }))} />}
    </Page>
  )
}

/** Their recordings stay, or go with them: whoever deletes a DJ is told how many there are, and chooses. */
function DeleteDj({ d, onClose, again }: { d: Streamer; onClose: () => void; again: () => void }) {
  const s = useStation()
  const [way, setWay] = useState<'keep' | 'delete'>('keep')
  const q = useQuery({ queryKey: [s.id, 'broadcasts', 'of', d.id], queryFn: () => api.get<PastShows>(`${s.base}/broadcasts?streamer=${d.id}&limit=1`), enabled: s.can('reports'), gcTime: 0 })
  const name = d.display_name || d.username
  return (
    <FormDialog
      open
      danger
      size="sm"
      title={t('delete_username_question', { username: name })}
      action={t('delete')}
      onClose={onClose}
      onSubmit={async () => {
        await api.del(`${s.base}/streamers/${d.id}?recordings=${way}`)
        again()
        toast(t('dj_deleted'))
        onClose()
      }}
    >
      <p className="text-sm leading-relaxed text-muted">{t('name_will_not_be_able_to_connect', { name })}</p>
      {q.isLoading ? (
        <Loading rows={2} />
      ) : (
        !!q.data?.kept && (
          <Choice
            value={way}
            onChange={setWay}
            options={[
              { value: 'keep', label: plural(q.data.kept, 'keep_the_n_recordings'), help: t('they_stay_in_past_shows_as_name', { name }) },
              { value: 'delete', label: plural(q.data.kept, 'delete_the_n_recordings_too'), help: t('it_frees_size', { size: bytes(q.data.size) }) },
            ]}
          />
        )
      )}
    </FormDialog>
  )
}

interface Connection {
  stream_port: string
  shoutcast_port: string
  mount: string
}
const useConnection = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'connection'], queryFn: () => api.get<Connection>(s.base + '/connection') }).data
}

/** All that a DJ needs to go live, in one message to send them. The password is known only to who has just written it. */
function HowToConnect({ d, password, onClose }: { d: Streamer; password?: string; onClose: () => void }) {
  const s = useStation()
  const c = useConnection()
  const st = s.overview?.station
  if (!c || !st) return null
  const name = d.display_name || d.username
  const page = `${location.origin}/${st.short_name}/dj`
  const rows: [string, string][] = [
    [t('kind_of_server'), 'Icecast'],
    [t('server'), location.hostname],
    [t('port'), c.stream_port],
    [t('mount_point'), c.mount],
    [t('username'), d.username],
    [t('password'), password ?? ''],
  ]
  const all = [t('data_to_go_live_on_station', { name, station: st.name }), '', ...rows.map(([k, v]) => `${k}: ${v || t('the_one_you_were_given')}`), '', `${t('from_the_browser_nothing_to_install')}: ${page}`].join('\n')
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('how_name_connects', { name })}
      footer={
        <Button variant="primary" icon={<Copy className="size-4" />} onClick={() => void copy(all).then(() => toast(t('copied')))}>
          {t('copy_it_all')}
        </Button>
      }
    >
      <div className="grid gap-5">
        <p className="text-sm text-muted">{t('send_these_to_name', { name })}</p>
        {password && <Notice tone="amber">{t('the_password_is_shown_only_now')}</Notice>}
        <section className="grid gap-2">
          <h3 className="text-sm font-bold">{t('with_a_program')}</h3>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-4 gap-y-1 text-sm">
            {rows.map(([k, v]) => (
              <div key={k} className="contents">
                <dt className="text-muted">{k}</dt>
                <dd className="flex min-h-9 items-center">{k === t('kind_of_server') ? v : v ? <CopyText text={v} label={t('copy_what', { what: k })} /> : <span>{t('the_one_you_chose')}</span>}</dd>
              </div>
            ))}
          </dl>
          <p className="text-note text-muted">{t('if_the_program_only_speaks_shoutcast', { port: c.shoutcast_port, user: d.username })}</p>
        </section>
        <section className="grid gap-2 border-t border-line pt-4">
          <h3 className="text-sm font-bold">{t('from_the_browser_nothing_to_install')}</h3>
          <p className="text-sm text-muted">{t('this_page_asks_username_and_password')}</p>
          <CopyText text={page} />
        </section>
      </div>
    </Dialog>
  )
}

function DjForm({ d, onClose, again, onKey }: { d: Partial<Streamer>; onClose: () => void; again: () => void; onKey: (d: Streamer, password: string) => void }) {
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
        const r = d.id ? await api.put<Streamer>(`${s.base}/streamers/${d.id}`, f.v) : await api.post<Streamer>(s.base + '/streamers', f.v)
        if (pic) await api.upload(`${s.base}/streamers/${r.id}/art`, pic).catch((e) => toast(e.message, 'error'))
        again()
        onClose()
        if (f.v.password) onKey(r, f.v.password)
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
          <Input autoComplete="off" spellCheck={false} required={!d.id} {...f.text('password')} />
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
      {f.v.is_active && <SpanPicker label={t('when_they_come_in')} value={{ from: f.v.starts_at, until: f.v.ends_at }} onChange={(x) => f.setV((o) => ({ ...o, starts_at: x.from ?? null, ends_at: x.until ?? null }))} />}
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
  const c = useConnection()
  const narrow = useNarrow()
  const [prog, setProg] = useState(0)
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

