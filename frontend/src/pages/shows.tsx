import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Clapperboard, ExternalLink, ImageIcon, Megaphone, Mic2, MoreVertical, Pencil, Plus, Scissors, Trash2, Upload } from 'lucide-react'
import { useState } from 'react'
import { useOpen } from '@/lib/open'
import { Link } from 'react-router'
import { plural, rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { bytes, clock, dateTime, dayShort, hour, span } from '@/lib/format'
import { breakText } from '@/lib/breaks'
import { useStation } from '@/lib/station'
import type { Podcast, ShowPage, ShowRecording, Streamer } from '@/lib/types'
import { Art, Button, Checkbox, Dialog, Empty, ErrorBox, Field, FilePick, FormDialog, Input, LinkButton, Loading, Menu, Names, Notice, Page, Panel, Select, Switch, Tag, Textarea, btn, confirm, toast, useAction, useForm } from '@/ui'
import { PosterDialog } from '@/ui/poster'
import { SaidTags, saidLine, useSaid } from '@/ui/said'
import { useShared } from '@/ui/same-page'
import { EpisodeNumber, ShowSeasons } from '@/ui/show-seasons'
import { slotText } from '@/ui/schedule-editor'
import { useElsewhere } from '@/ui/templates'
import { usePlaylists } from '@/ui/tape'
import { SharedShows } from './shared'

const EMPTY: Partial<ShowPage> = { name: '', text: '', hosts: [], playlists: [], streamers: [], podcast_id: null, auto_publish: false, alerts: true, announce: 0, is_enabled: true, seasons: [], break_playlist: 0 }

export function ShowsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'shows'], queryFn: () => api.get<ShowPage[]>(s.base + '/shows') })
  const [edit, setEdit] = useState<Partial<ShowPage> | null>(null)
  const [recordings, setRecordings] = useState<ShowPage | null>(null)
  const [poster, setPoster] = useState<string | null>(null)
  const other = useElsewhere('show')
  const can = s.can('podcasts')
  const st = s.overview?.station
  useOpen(q.data, (x) => can && setEdit(x))
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'shows'] })
  return (
    <Page
      title={t('shows')}
      intro={t('each_show_has_a_page')}
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit(EMPTY)}>
            {t('new_show')}
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {st && !st.enable_public_page && !!q.data?.length && <Notice>{t('the_public_page_is_off_shows')}</Notice>}
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty title={t('no_shows_yet')} icon={<Mic2 />}>
            {t('a_show_puts_together')}
          </Empty>
        </Panel>
      ) : (
        <ul className="grid gap-4 lg:grid-cols-2">
          {q.data.map((x) => (
            <li key={x.id} className="flex gap-4 rounded-panel bg-surface p-4">
              <Art src={x.art} name={x.name} className="size-24 rounded-ctl sm:size-28" />
              <div className="grid min-w-0 flex-1 content-start gap-1">
                <div className="flex items-start gap-2">
                  <p className="min-w-0 flex-1 text-lg leading-tight font-bold break-words">{x.name}</p>
                  <Menu
                    label={t('actions_for_name', { name: x.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      can && { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(x) },
                      { label: t('poster'), icon: <ImageIcon />, onClick: () => setPoster(`show-${x.id}`) },
                      !!x.streamers.length && { label: t('recordings'), icon: <Upload />, onClick: () => setRecordings(x) },
                      !!st?.enable_public_page && x.is_enabled && { label: t('open_its_page'), icon: <ExternalLink />, onClick: () => void window.open(`/${st.short_name}/show/${x.id}`, '_blank', 'noopener') },
                      can && other.entry(x),
                      can && {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_name_question', { name: x.name }), body: t('its_page_and_its_alerts_go_away'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/shows/${x.id}`).then(again), t('show_deleted'))
                        },
                      },
                    ]}
                  />
                </div>
                {!!x.hosts.length && <p className="truncate text-sm text-muted">{x.hosts.join(', ')}</p>}
                <p className="text-sm">{x.break ? breakText(x.break, st?.timezone) : x.next ? t('next_time_day_time', { day: dayShort(x.next, st?.timezone), time: hour(x.next, st?.timezone) }) : t('no_times_in_the_next_week')}</p>
                <span className="mt-1 flex flex-wrap gap-1.5">
                  {!x.is_enabled && <Tag>{t('hidden')}</Tag>}
                  {x.alerts && <Tag tone={x.followers ? 'brand' : 'neutral'}>{plural(x.followers, 'n_people_follow_it')}</Tag>}
                </span>
              </div>
            </li>
          ))}
        </ul>
      )}
      {q.data && <SharedShows shows={q.data} />}
      {edit && <ShowForm x={edit} row={q.data?.find((y) => y.id === edit.id)} onClose={() => setEdit(null)} onSaved={again} />}
      {poster && <PosterDialog k={poster} onClose={() => setPoster(null)} />}
      {other.dialog}
      {recordings && <Recordings x={recordings} onClose={() => setRecordings(null)} />}
    </Page>
  )
}

function ShowForm({ x, row, onClose, onSaved }: { x: Partial<ShowPage>; row?: ShowPage; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const f = useForm(x)
  const [pic, setPic] = useState<File | null>(null)
  const g = useShared<ShowPage>({
    kind: 'shows',
    row,
    v: f.v,
    set: f.setV,
    fields: { name: [t('name')], text: [t('description')], hosts: [t('hosts')], podcast_id: [t('podcast_of_the_recordings'), (n) => pods.find((p) => p.id === n)?.title ?? '?'], announce: [t('announce_it_with_a_poster'), (n) => (n < 0 ? t('dont_announce_it') : t('time_before', { time: span((n || 30) * 60) }))] },
  })
  const every = usePlaylists().data ?? []
  const pls = every.filter((p) => p.schedule?.some((i) => i.start_time !== i.end_time))
  const djs = useQuery({ queryKey: [s.id, 'streamers'], queryFn: () => api.get<Streamer[]>(s.base + '/streamers') }).data ?? []
  const pods = (useQuery({ queryKey: [s.id, 'podcasts'], queryFn: () => api.get<Podcast[]>(s.base + '/podcasts') }).data ?? []).filter((p) => p.source === 'manual')
  const tick = (k: 'playlists' | 'streamers', id: number) => (on: boolean) => f.set(k, on ? [...(f.v[k] ?? []), id] : (f.v[k] ?? []).filter((y) => y !== id))
  return (
    <FormDialog
      open
      size="lg"
      title={x.id ? t('edit_title', { title: x.name! }) : t('new_show')}
      action={x.id ? t('save') : t('create_the_show')}
      onClose={onClose}
      onSubmit={async () => {
        const r = x.id ? (await g.save()).row : await api.post(s.base + '/shows', f.v)
        if (pic) await api.upload(`${s.base}/shows/${r.id}/art`, pic).catch((e) => toast(e.message, 'error'))
        await onSaved()
        onClose()
      }}
    >
      {g.line}
      <Field label={t('name')}>
        <Input autoFocus required maxLength={120} {...f.text('name')} />
      </Field>
      <Field label={t('hosts')} help={t('press_enter_after_each_name')}>
        <Names value={f.v.hosts ?? []} add={t('add_a_host')} onChange={(v) => f.set('hosts', v)} />
      </Field>
      <Field label={t('description')}>
        <Textarea rows={4} maxLength={5000} {...f.text('text')} />
      </Field>
      <div className="grid justify-items-start gap-1.5">
        <span className="text-sm font-semibold">{t('picture')}</span>
        <FilePick accept="image/*" onFiles={(l) => setPic(l[0])}>
          <Upload className="size-4" />
          {pic ? pic.name : t('choose_a_picture')}
        </FilePick>
      </div>
      <fieldset className="grid gap-3">
        <legend className="mb-1 text-sm font-semibold">{t('what_is_it_made_of')}</legend>
        <p className="text-note text-muted">{t('its_times_are_those')}</p>
        {!pls.length && !djs.length && <Notice>{t('schedule_a_playlist_or_add_a_dj')}</Notice>}
        {djs.map((d) => (
          <Checkbox key={'d' + d.id} checked={!!f.v.streamers?.includes(d.id)} onChange={tick('streamers', d.id)} label={<Part name={d.display_name || d.username} text={d.schedule?.length ? d.schedule.map(slotText).join(', ') : t('dj_without_fixed_times')} />} />
        ))}
        {pls.map((p) => (
          <Checkbox key={'p' + p.id} checked={!!f.v.playlists?.includes(p.id)} onChange={tick('playlists', p.id)} label={<Part name={p.name} text={p.schedule.map(slotText).join(', ')} />} />
        ))}
      </fieldset>
      {!!f.v.streamers?.length && (
        <>
          <Field label={t('podcast_of_the_recordings')} help={t('where_the_recordings_go')}>
            <Select value={f.v.podcast_id ?? ''} onChange={(e) => f.set('podcast_id', Number(e.target.value) || null)}>
              <option value="">{t('a_new_one_the_first_time')}</option>
              {pods.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.title}
                </option>
              ))}
            </Select>
          </Field>
          <Switch {...f.flag('auto_publish')} label={t('publish_every_recording_by_itself')} help={t('mind_the_music_in_the_recordings')} />
        </>
      )}
      <ShowSeasons v={f.v} set={(o) => f.setV((v) => ({ ...v, ...o }))} playlists={every} since={x.created_at?.slice(0, 10)} />
      <Switch {...f.flag('alerts')} label={t('alerts_on_the_phone')} help={t('whoever_wants_gets_a_notification')} />
      <Field label={t('announce_it_with_a_poster')} help={rich('a_poster_with_name_time_and_hosts_goes', { a: (y) => <Link target="_blank" className="font-semibold underline" to={s.link('integrations')}>{y}</Link> })}>
        <Select value={f.v.announce ?? 0} onChange={(e) => f.set('announce', Number(e.target.value))}>
          <option value={-1}>{t('dont_announce_it')}</option>
          {[10, 0, 60, 180, 1440].map((n) => (
            <option key={n} value={n}>
              {t('time_before', { time: span((n || 30) * 60) })}
            </option>
          ))}
        </Select>
      </Field>
      <Switch {...f.flag('is_enabled')} label={t('visible_on_the_public_page')} />
    </FormDialog>
  )
}
const Part = ({ name, text }: { name: string; text: string }) => (
  <span className="grid">
    <span className="font-semibold">{name}</span>
    <span className="text-note text-muted">{text}</span>
  </span>
)

/** What has been recorded of a show: one click makes an episode of it. */
function Recordings({ x, onClose }: { x: ShowPage; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'shows', x.id, 'recordings'], queryFn: () => api.get<ShowRecording[]>(`${s.base}/shows/${x.id}/recordings`) })
  const pod = x.podcast_id
  const said = useSaid(q.data?.map((r) => r.id) ?? [])
  return (
    <Dialog open onClose={onClose} size="lg" title={t('recordings_of_name', { name: x.name })}>
      {q.error && !q.data ? (
        <ErrorBox error={q.error} />
      ) : !q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Empty title={t('nothing_recorded_yet')} icon={<Megaphone />}>
          {s.overview?.station.broadcast?.record_streams ? t('the_next_live_show_will_be_here') : t('turn_on_the_recording_of_live_shows')}
        </Empty>
      ) : (
        <ul>
          {q.data.map((r) => (
            <li key={r.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line/60 py-3 last:border-0">
              <div className="min-w-0 flex-1 basis-48">
                <p className="font-semibold">{dateTime(r.start, s.overview?.station.timezone)}</p>
                <p className="text-sm text-muted">
                  {r.host}
                  {r.end && `, ${clock((Date.parse(r.end) - Date.parse(r.start)) / 1000)}`}, {bytes(r.size)}
                </p>
                <EpisodeNumber show={x} r={r} />
                <SaidTags list={said(r.id)} />
              </div>
              {s.can('podcasts') && r.end && (
                <>
                  <LinkButton small to={s.link(`shows/recordings/${r.id}/words`)} icon={<Scissors className="size-4" />}>
                    {t('edit_from_the_words')}
                  </LinkButton>
                  <LinkButton small to={s.link(`shows/recordings/${r.id}/videos`)} icon={<Clapperboard className="size-4" />}>
                    {t('short_videos')}
                  </LinkButton>
                </>
              )}
              {r.episode ? (
                pod ? (
                  <Link to={s.link(`podcasts/${pod}`)} className="text-sm font-semibold underline">
                    {t('already_an_episode')}
                  </Link>
                ) : (
                  <Tag tone="ok">{t('already_an_episode')}</Tag>
                )
              ) : (
                s.can('podcasts') &&
                r.end && (
                  <button
                    className={btn('soft', true)}
                    disabled={!!busy}
                    onClick={async () => {
                      const no = said(r.id, 'podcast')
                      if (no.length && !(await confirm({ title: t('not_every_guest_agrees'), body: `${no.map(saidLine).join('. ')}. ${t('cut_them_out_first')}`, action: t('publish_all_the_same'), danger: true }))) return
                      await run(
                        'r' + r.id,
                        async () => {
                          await api.post(`${s.base}/shows/${x.id}/recordings/${r.id}`)
                          await Promise.all([q.refetch(), ...['podcasts', 'episodes', 'shows'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] }))])
                        },
                        t('episode_published'),
                      )
                    }}
                  >
                    {busy === 'r' + r.id ? t('publishing') : t('publish_as_an_episode')}
                  </button>
                )
              )}
            </li>
          ))}
        </ul>
      )}
    </Dialog>
  )
}
