import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AudioLines, Download, MoreVertical, Pause, Pencil, Play, Plus, Trash2, Upload, UserRound } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { rich, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { bytes, dateTime, hour, span } from '@/lib/format'
import { preview, usePreview } from '@/lib/player'
import { useNow, useStation } from '@/lib/station'
import type { LiveSession, Streamer } from '@/lib/types'
import { Art, Button, CopyText, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Notice, Page, Pager, Panel, Segmented, Switch, Table, Tag, Textarea, confirm, toast, useAction, useForm, useNarrow } from '@/ui'
import { ScheduleEditor, slotText } from '@/ui/schedule-editor'

export function DjsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const now = useNow(10_000)
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'streamers'], queryFn: () => api.get<Streamer[]>(s.base + '/streamers') })
  const [edit, setEdit] = useState<Partial<Streamer> | null>(null)
  const can = s.can('streamers')
  const again = () => {
    for (const k of ['streamers', 'calendar', 'health']) void qc.invalidateQueries({ queryKey: [s.id, k] })
  }
  const live = s.overview?.live
  const short = s.overview?.station.short_name
  return (
    <Page
      title={t('DJs and recordings')}
      intro={t('Each DJ has their own credentials. When they connect, the regular programming gives way to the live show, then resumes automatically.')}
      actions={
        <>
          {s.can('studio') && <LinkButton to={s.link('studio')}>{t('Go live from the browser')}</LinkButton>}
          {can && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
              {t('New DJ')}
            </Button>
          )}
        </>
      }
    >
      {s.overview && !s.overview.station.enable_streamers && (
        <Notice tone="amber" action={s.can('profile') && <LinkButton small to={s.link('settings')}>{t('Open the settings')}</LinkButton>}>
          {t("Live shows are turned off for this station: DJs can't connect.")}
        </Notice>
      )}
      {live && (
        <Notice tone="lamp">
          {rich(live.client ? '<b>{name} is live</b> for {duration}, with {client}.' : '<b>{name} is live</b> for {duration}.', {
            name: live.name,
            b: (x) => <strong>{x}</strong>,
            duration: span((now - new Date(live.started_at).getTime()) / 1000),
            client: live.client,
          })}{' '}
          {live.recording && t('The show is being recorded.')}
        </Notice>
      )}
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      <Panel flush>
        {q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title={t('No DJs yet')} icon={<UserRound />}>
            {t('Create credentials for people broadcasting with BUTT, Mixxx, SAM Broadcaster or another program. From the browser you can go live without installing anything.')}
          </Empty>
        ) : (
          <Table head={['DJ', { label: t('When they can connect'), className: 'max-md:hidden' }, t('Status'), '']}>
            {q.data.map((d) => {
              const blocked = d.blocked_until && new Date(d.blocked_until).getTime() > now
              return (
                <tr key={d.id} className="row-hover">
                  <td>
                    <div className="flex items-center gap-3">
                      <Art src={d.art_updated_at ? `/api/public/${short}/streamer-art/${d.id}?v=${d.art_updated_at}` : undefined} name={d.display_name || d.username} className="size-10 rounded-full" />
                      <div>
                        <p className="font-semibold">{d.display_name || d.username}</p>
                        <p className="text-[13px] text-muted">{d.username}</p>
                      </div>
                    </div>
                  </td>
                  <td className="max-w-80 text-muted max-md:hidden">{d.enforce_schedule ? d.schedule?.length ? d.schedule.map((x, i) => <div key={i}>{slotText(x)}</div>) : t('Never: a time slot is missing') : t('Whenever they like')}</td>
                  <td>{live?.streamer_id === d.id ? <Tag tone="lamp">{t('Live')}</Tag> : !d.is_active ? <Tag>{t('Turned off')}</Tag> : blocked ? <Tag tone="amber">{t('Blocked until {time}', { time: hour(d.blocked_until!) })}</Tag> : <Tag tone="ok">{t('Active')}</Tag>}</td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={t('Actions for {username}', { username: d.display_name || d.username })}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: t('Edit'), icon: <Pencil />, onClick: () => setEdit(d) },
                          {
                            label: t('Delete'),
                            icon: <Trash2 />,
                            danger: true,
                            onClick: async () => {
                              if (await confirm({ title: t('Delete {username}?', { username: d.display_name || d.username }), body: t("They won't be able to connect any more. Recordings of their shows are kept."), action: t('Delete'), danger: true })) await run('d', () => api.del(`${s.base}/streamers/${d.id}`).then(again), t('DJ deleted'))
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
      <Connect />
      {s.can('reports') && <Recordings />}
      {edit && <DjForm d={edit} onClose={() => setEdit(null)} again={again} />}
    </Page>
  )
}

function DjForm({ d, onClose, again }: { d: Partial<Streamer>; onClose: () => void; again: () => void }) {
  const s = useStation()
  const f = useForm<Partial<Streamer>>({ username: '', display_name: '', comments: '', is_active: true, enforce_schedule: false, schedule: [], ...d, password: '' })
  const [pic, setPic] = useState<File | null>(null)
  return (
    <FormDialog
      open
      size="lg"
      title={d.id ? t('Edit {username}', { username: d.display_name || d.username }) : t('New DJ')}
      onClose={onClose}
      onSubmit={async () => {
        const r = d.id ? await api.put(`${s.base}/streamers/${d.id}`, f.v) : await api.post(s.base + '/streamers', f.v)
        if (pic) await api.upload(`${s.base}/streamers/${r.id}/art`, pic).catch((e) => toast(e.message, 'error'))
        again()
        onClose()
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('On-air name')} help={t('What listeners read.')}>
          <Input autoFocus {...f.text('display_name')} />
        </Field>
        <Field label={t('Username')}>
          <Input required autoComplete="off" {...f.text('username')} />
        </Field>
        <Field label={t('Password')} help={d.id ? t('Leave it empty to keep the current one.') : t('At least 6 characters, with no commas or colons.')}>
          <Input type="password" autoComplete="new-password" required={!d.id} {...f.text('password')} />
        </Field>
        <div className="grid content-start gap-1.5">
          <span className="text-sm font-semibold">{t('Photo')}</span>
          <span className="justify-self-start">
            <FilePick accept="image/*" onFiles={(x) => setPic(x[0])}>
              <Upload className="size-4" />
              {pic ? pic.name.slice(0, 24) : d.art_updated_at ? t('Change photo') : t('Choose a photo')}
            </FilePick>
          </span>
        </div>
      </div>
      <Switch {...f.flag('is_active')} label={t('Can connect')} />
      <Switch {...f.flag('enforce_schedule')} label={t('Only at set times')} help={t('Outside these times the connection is refused, and the show closes when the slot ends.')} />
      <div className="grid gap-2">
        <p className="text-sm font-semibold">{t('Times')}</p>
        <p className="text-[13px] text-muted">{t('They appear in the schedule, even if the DJ can connect at any time.')}</p>
        <ScheduleEditor dj value={f.v.schedule ?? []} onChange={(x) => f.set('schedule', x)} />
      </div>
      <Field label={t('Notes')}>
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
  const copy = (label: string, text: string) => <CopyText text={text} label={t('Copy {what}', { what: label })} />
  const not = <span className="text-muted">{t('not needed')}</span>
  const rows: [string, ReactNode, ReactNode][] = [
    [t('Server'), copy(t('Server'), location.hostname), copy(t('Server'), location.hostname)],
    [t('Port'), copy(t('Port'), c.stream_port), copy(t('Port'), c.shoutcast_port)],
    [t('Mount point'), copy(t('Mount point'), c.mount), not],
    [t('Username'), t("the DJ's own|username"), not],
    [t('Password'), t("the DJ's own|password"), <code className="font-sans text-[13px]">{t('username:password')}</code>],
  ]
  // One program at a time on phones: two columns of addresses do not fit.
  const names = [t('Icecast (recommended)'), 'Shoutcast v1']
  const shown = narrow ? [prog] : [0, 1]
  return (
    <Panel title={t('Connect a program')} flush>
      <p className="px-5 pb-2 text-sm text-muted">{t('Choose “Icecast” if the program allows it. “Shoutcast v1” is only for older ones. MP3, AAC, Ogg Vorbis, Opus and FLAC all work.')}</p>
      {narrow && (
        <div className="px-5 pb-2">
          <Segmented label={t('Program')} value={String(prog)} onChange={(v) => setProg(Number(v))} options={names.map((label, i) => ({ value: String(i), label }))} />
        </div>
      )}
      <Table head={[t('Field'), ...shown.map((i) => names[i])]}>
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
  return (
    <Panel title={t('Past shows')} flush>
      {!rec && <p className="px-5 pb-2 text-sm text-muted">{t('Automatic recording is off: you can turn it on in the audio settings.')}</p>}
      {!q.data ? (
        <Loading />
      ) : !q.data.rows.length ? (
        <Empty title={t('No live shows yet')} icon={<AudioLines />}>
          {t("Here you'll find who broadcast, when and for how long, with the recording to listen to again.")}
        </Empty>
      ) : (
        <Table head={[t('When'), 'DJ', t('Length'), { label: t('Program'), className: 'max-md:hidden' }, t('Recording'), '']}>
          {q.data.rows.map((l) => {
            const src = `/api${s.base}/broadcasts/${l.id}/audio`
            const name = l.streamer?.display_name || l.streamer?.username || t('DJ deleted')
            return (
              <tr key={l.id}>
                <td className="num whitespace-nowrap">{dateTime(l.started_at, tz)}</td>
                <td className="font-medium">{name}</td>
                <td className="num whitespace-nowrap">{l.ended_at ? span((+new Date(l.ended_at) - +new Date(l.started_at)) / 1000) : <Tag tone="lamp">{t('In progress')}</Tag>}</td>
                <td className="max-w-48 truncate text-muted max-md:hidden">{l.client}</td>
                <td>
                  {l.recording_path && l.ended_at ? (
                    can ? (
                      <span className="flex items-center gap-1">
                        <IconButton label={pv.is(src) ? t('Pause') : t('Listen')} onClick={() => preview.toggle({ src, title: `${name}, ${dateTime(l.started_at, tz)}` })}>
                          {pv.is(src) ? <Pause className="size-4" /> : <Play className="size-4" />}
                        </IconButton>
                        <IconButton label={t('Download')} onClick={() => (location.href = src + '?download=1')}>
                          <Download className="size-4" />
                        </IconButton>
                        <span className="num text-[13px] text-muted">{bytes(l.recording_size)}</span>
                      </span>
                    ) : (
                      bytes(l.recording_size)
                    )
                  ) : (
                    <span className="text-muted">{t('no')}</span>
                  )}
                </td>
                <td className="text-right">
                  {can && l.ended_at && (
                    <IconButton
                      label={t('Delete')}
                      onClick={async () => {
                        if (await confirm({ title: t('Delete this show?'), body: l.recording_path ? t("The recording is deleted too. This can't be undone.") : undefined, action: t('Delete'), danger: true })) await run('d', () => api.del(`${s.base}/broadcasts/${l.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'broadcasts'] })))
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
    </Panel>
  )
}
