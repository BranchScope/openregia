import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Eye, FolderInput, ListVideo, MoreVertical, Pencil, Play, Plus, RefreshCw, SlidersHorizontal, SkipForward, Trash2, Tv, Upload, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { plural, rich, t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { bytes, clock, day, hour, int } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Slot } from '@/lib/types'
import { uploadFiles } from '@/lib/upload'
import { Screen } from '@/public/player'
import {
  Button,
  Checkbox,
  Choice,
  CopyText,
  Dialog,
  Empty,
  ErrorBox,
  Field,
  FilePick,
  FormDialog,
  IconButton,
  Input,
  Loading,
  Menu,
  Meter,
  Notice,
  NumberInput,
  Page,
  Panel,
  Segmented,
  Select,
  Switch,
  Tag,
  btn,
  confirm,
  useAction,
  useForm,
} from '@/ui'
import { ScheduleEditor, slotText } from '@/ui/schedule-editor'

type Kind = 'program' | 'jingle' | 'ad'
interface Channel {
  is_enabled: boolean
  quality: number
  frames: number
  jingle_every: number
  ad_every: number
  ads_in_a_row: number
  break_long: boolean
  on_page: boolean
}
export interface Shown {
  at: string
  seconds: number
  title: string
  kind: Kind
  video: number
  list: string
}
export interface OnTv {
  on: boolean
  now: Shown | null
  guide: Shown[]
  opens: string | null
  watching: number
}
interface Tele {
  channel: Channel
  air: OnTv
  able: boolean
  address: string
}
interface Video {
  id: number
  title: string
  kind: Kind
  start_date: string
  end_date: string
  status: 'waiting' | 'working' | 'ready' | 'error'
  progress: number
  error: string
  source: string
  length: number
  quality: number
  frames: number
  size: number
  plays: number
}
interface List {
  id: number
  name: string
  is_enabled: boolean
  how: 'in_order' | 'from_start' | 'shuffle'
  on_time: boolean
  videos: number[]
  schedule: Slot[]
}

const FILES = '.mp4,.mov,.mkv,.webm,.avi,.mpg,.mpeg,.ts,.flv,.m4v,video/*'
const noon = (d: string) => day(d + 'T12:00')

export function TvPage() {
  const s = useStation()
  const { busy, run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'tv'], refetchInterval: 10_000, queryFn: () => api.get<Tele>(s.base + '/tv') })
  const videos = useQuery({ queryKey: [s.id, 'tv', 'videos'], queryFn: () => api.get<Video[]>(s.base + '/tv/videos') })
  const lists = useQuery({ queryKey: [s.id, 'tv', 'lists'], queryFn: () => api.get<List[]>(s.base + '/tv/lists') })
  const [options, setOptions] = useState(false)
  const qc = useQueryClient()
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'tv'] })
  const d = q.data
  const can = s.can('broadcast')
  const error = q.error ?? videos.error ?? lists.error
  const turn = (on: boolean) => run('on', () => api.put(s.base + '/tv', { is_enabled: on }).then(again), t(on ? 'the_tv_is_on' : 'the_tv_is_off'))
  return (
    <Page
      title={t('tv')}
      intro={t('tv_intro')}
      actions={
        d?.able && can && videos.data?.length ? (
          <>
            <Button icon={<SlidersHorizontal className="size-4" />} onClick={() => setOptions(true)}>
              {t('options')}
            </Button>
            <Button variant={d.channel.is_enabled ? 'soft' : 'primary'} busy={busy === 'on'} onClick={() => turn(!d.channel.is_enabled)}>
              {t(d.channel.is_enabled ? 'turn_the_tv_off' : 'turn_the_tv_on')}
            </Button>
          </>
        ) : undefined
      }
    >
      {error && <ErrorBox error={error} retry={() => void again()} />}
      {!d || !videos.data || !lists.data ? (
        <Loading />
      ) : !d.able ? (
        <Notice tone="amber">{t('this_station_cannot_have_a_tv')}</Notice>
      ) : (
        <>
          {d.channel.is_enabled && <Air d={d} again={again} />}
          <Videos l={videos.data} lists={lists.data} again={again} />
          {!!videos.data.length && <Lists l={lists.data} videos={videos.data} again={again} />}
          {d.channel.is_enabled && !!d.air.guide.length && <Guide l={d.air.guide} />}
        </>
      )}
      {options && d && <Options x={d.channel} onClose={() => setOptions(false)} again={again} />}
    </Page>
  )
}

/** What is going out this moment. */
function Air({ d, again }: { d: Tele; again: () => unknown }) {
  const s = useStation()
  const { busy, run } = useAction()
  const [show, setShow] = useState(false)
  const now = useNow()
  const x = d.air.now
  const tz = s.overview?.station.timezone
  const next = d.air.guide.find((g) => +new Date(g.at) > now)
  const over = !!x && now > +new Date(x.at) + x.seconds * 1000
  useEffect(() => void (over && again()), [over, x?.at]) // eslint-disable-line
  return (
    <Panel title={t('on_air_now')} actions={<span className="text-sm text-muted">{plural(d.air.watching, 'n_are_watching')}</span>}>
      <div className="grid items-start gap-6 md:grid-cols-[minmax(0,20rem)_1fr]">
        {show ? (
          <Screen url={here('/hls' + d.address.split('/hls')[1])} quiet onClose={undefined} />
        ) : (
          <button className="group relative aspect-video overflow-hidden rounded-panel bg-sunken" onClick={() => setShow(true)} disabled={!d.air.on} aria-label={t('watch')}>
            {x && <img src={here(`${'/api' + s.base}/tv/videos/${x.video}/still`)} alt="" className="size-full object-cover" />}
            {d.air.on && (
              <span className="absolute inset-0 m-auto grid size-14 place-items-center rounded-full bg-brand text-on-brand transition group-hover:scale-105">
                <Play className="size-6 fill-current" />
              </span>
            )}
          </button>
        )}
        <div className="grid min-w-0 content-start gap-4">
          {x ? (
            <div className="grid gap-2">
              <p className="text-lg leading-tight font-bold break-words">{x.title}</p>
              <Meter progress value={(now - +new Date(x.at)) / 1000} max={x.seconds} label={x.title} />
              <p className="text-sm text-muted">
                {clock(Math.max(0, Math.min(x.seconds, (now - +new Date(x.at)) / 1000)))} / {clock(x.seconds)}
              </p>
            </div>
          ) : (
            <p>{d.air.opens ? t('nothing_now_it_starts_at', { time: hour(d.air.opens, tz), day: day(d.air.opens, tz) }) : t('there_is_nothing_to_broadcast')}</p>
          )}
          {next && <p className="text-sm">{t('then_title_at_time', { title: next.title, time: hour(next.at, tz) })}</p>}
          {s.can('broadcast') && x && (
            <div>
              <Button icon={<SkipForward className="size-4" />} busy={busy === 'skip'} onClick={() => run('skip', () => api.post(s.base + '/tv/skip').then(again), t('the_next_video_starts_in_a_few_seconds'))}>
                {t('next_video')}
              </Button>
            </div>
          )}
          <Field
            label={t('address_for_players_and_smart_tvs')}
            help={
              s.can('webhooks') &&
              rich('watch_it_on_youtube_too', {
                a: (x) => (
                  <Link className="underline" to={s.link('integrations/live')}>
                    {x}
                  </Link>
                ),
              })
            }
          >
            <CopyText text={new URL(d.address, location.origin).href} />
          </Field>
        </div>
      </div>
    </Panel>
  )
}

const useNow = () => {
  const [n, setN] = useState(Date.now())
  useEffect(() => {
    const i = setInterval(() => setN(Date.now()), 1000)
    return () => clearInterval(i)
  }, [])
  return n
}

function Videos({ l, lists, again }: { l: Video[]; lists: List[]; again: () => unknown }) {
  const s = useStation()
  const { run } = useAction()
  const [kind, setKind] = useState<Kind>('program')
  const [edit, setEdit] = useState<Video>()
  const [see, setSee] = useState<Video>()
  const [take, setTake] = useState(false)
  const can = s.can('media')
  const mine = l.filter((v) => v.kind === kind)
  const alone = (v: Video) => v.kind === 'program' && !!lists.length && !lists.some((x) => x.videos.includes(v.id))
  const upload = (files: File[]) =>
    uploadFiles(
      files.map((file) => ({ file, params: { kind } })),
      s.base + '/tv/videos',
      again,
    )
  const buttons = can && (
    <div className="flex flex-wrap gap-2">
      <Button icon={<FolderInput className="size-4" />} onClick={() => setTake(true)}>
        {t('take_it_from_here')}
      </Button>
      <FilePick accept={FILES} multiple onFiles={upload} className={btn('primary')}>
        <Upload className="size-4" /> {t('upload_videos')}
      </FilePick>
    </div>
  )
  return (
    <Panel title={t('videos')} actions={!!l.length && buttons}>
      <div className="grid gap-4">
        {!!l.length && (
          <Segmented
            label={t('kind')}
            value={kind}
            onChange={setKind}
            options={(['program', 'jingle', 'ad'] as const).map((k) => ({ value: k, label: `${t(k === 'program' ? 'videos' : k === 'jingle' ? 'jingles' : 'ads')} (${int(l.filter((v) => v.kind === k).length)})` }))}
          />
        )}
        {!mine.length ? (
          <Empty title={t(kind === 'program' ? 'no_videos_yet' : kind === 'jingle' ? 'no_jingles_yet' : 'no_ads_yet')} icon={<Tv />} action={!l.length && buttons}>
            {t(kind === 'program' ? 'each_video_is_prepared_once' : kind === 'jingle' ? 'jingles_go_between_videos' : 'ads_go_every_so_many_minutes')}
          </Empty>
        ) : (
          <ul className="grid gap-x-6 gap-y-4 2xl:grid-cols-2">
            {mine.map((v) => (
              <li key={v.id} className="flex items-center gap-4">
                <button className="relative aspect-video w-28 shrink-0 overflow-hidden rounded-ctl bg-sunken" disabled={v.status !== 'ready'} onClick={() => setSee(v)} aria-label={t('watch_name', { name: v.title })}>
                  {v.status === 'ready' && <img src={here(`/api${s.base}/tv/videos/${v.id}/still`)} alt="" loading="lazy" className="size-full object-cover" />}
                </button>
                <div className="grid min-w-0 flex-1 gap-1">
                  <p className="line-clamp-2 leading-snug font-semibold break-words" title={v.title}>
                    {v.title}
                  </p>
                  {v.status === 'ready' ? (
                    <p className="text-note text-muted">{[clock(v.length), `${v.quality}p`, bytes(v.size), alone(v) ? t('in_no_list') : plural(v.plays, 'n_times_on_air'), period(v)].filter(Boolean).join(' · ')}</p>
                  ) : v.status === 'working' ? (
                    <>
                      <Meter progress value={v.progress} max={1} label={t('preparing')} />
                      <p className="text-note text-muted">{t('preparing_percent', { percent: Math.round(v.progress * 100) })}</p>
                    </>
                  ) : v.status === 'waiting' ? (
                    <p className="text-note text-muted">{t('waiting_for_its_turn')}</p>
                  ) : (
                    <p className="text-note font-medium text-lamp">{v.error}</p>
                  )}
                </div>
                {can && (
                  <Menu
                    label={t('actions_for_name', { name: v.title })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      v.status === 'ready' && { label: t('watch'), icon: <Eye />, onClick: () => setSee(v) },
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(v) },
                      (v.status === 'error' || (v.status === 'ready' && !!v.source)) && {
                        label: t('prepare_it_again'),
                        icon: <RefreshCw />,
                        onClick: () => void run('again', () => api.post(`${s.base}/tv/videos/${v.id}/again`).then(again)),
                      },
                      {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_name_question', { name: v.title }), body: v.source ? t('the_original_stays_where_it_is') : t('the_video_is_deleted_from_the_server'), action: t('delete'), danger: true }))
                            await run('d', () => api.del(`${s.base}/tv/videos/${v.id}`).then(again), t('video_deleted'))
                        },
                      },
                    ]}
                  />
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
      {see && (
        <Dialog open onClose={() => setSee(undefined)} title={see.title} size="lg">
          <Screen url={here(`/api${s.base}/tv/videos/${see.id}/watch.m3u8`)} />
        </Dialog>
      )}
      {edit && <VideoForm x={edit} onClose={() => setEdit(undefined)} again={again} />}
      {take && <Take kind={kind} onClose={() => setTake(false)} again={again} />}
    </Panel>
  )
}

const period = (v: Video) =>
  (v.start_date && v.end_date
    ? t('from_start_date_to_end_date', { start_date: noon(v.start_date), end_date: noon(v.end_date) })
    : v.start_date
      ? t('from_start_date', { start_date: noon(v.start_date) })
      : v.end_date
        ? t('until_end_date', { end_date: noon(v.end_date) })
        : ''
  ).trim()

function VideoForm({ x, onClose, again }: { x: Video; onClose: () => void; again: () => unknown }) {
  const s = useStation()
  const f = useForm(x)
  return (
    <FormDialog
      open
      title={t('edit_title', { title: x.title })}
      onClose={onClose}
      onSubmit={async () => {
        await api.put(`${s.base}/tv/videos/${x.id}`, f.v)
        await again()
        onClose()
      }}
    >
      <Field label={t('title')} help={t('whoever_watches_reads_it')}>
        <Input autoFocus required {...f.text('title')} />
      </Field>
      <Field label={t('kind')}>
        <Select value={f.v.kind} onChange={(e) => f.set('kind', e.target.value as Kind)}>
          <option value="program">{t('video')}</option>
          <option value="jingle">{t('jingle')}</option>
          <option value="ad">{t('ad')}</option>
        </Select>
      </Field>
      {f.v.kind === 'ad' && (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('from_the_day')} help={t('empty_means_always')}>
            <Input type="date" {...f.text('start_date')} />
          </Field>
          <Field label={t('to_the_day')}>
            <Input type="date" {...f.text('end_date')} />
          </Field>
        </div>
      )}
    </FormDialog>
  )
}

/** Videos that are already on this server: with the music, or next to the recordings of the shows. */
function Take({ kind, onClose, again }: { kind: Kind; onClose: () => void; again: () => unknown }) {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'tv', 'choices'], queryFn: () => api.get<{ media: { id: number; title: string; length: number }[]; shows: { id: number; title: string; at: string; size: number }[] }>(s.base + '/tv/choices') })
  const [media, setMedia] = useState<number[]>([])
  const [shows, setShows] = useState<number[]>([])
  const flip = (l: number[], id: number) => (l.includes(id) ? l.filter((x) => x !== id) : [...l, id])
  const n = media.length + shows.length
  const d = q.data
  return (
    <FormDialog
      open
      size="lg"
      title={t('videos_already_here')}
      action={n ? plural(n, 'add_n_videos') : t('add')}
      onClose={onClose}
      onSubmit={async () => {
        if (!n) throw new Error(t('choose_at_least_one_video'))
        await api.post(s.base + '/tv/videos/take', { media, shows, kind })
        await again()
        onClose()
      }}
    >
      {q.error ? (
        <ErrorBox error={q.error} />
      ) : !d ? (
        <Loading />
      ) : !d.media.length && !d.shows.length ? (
        <p className="text-muted">{t('there_are_no_videos_here')}</p>
      ) : (
        <div className="grid gap-5">
          {!!d.media.length && (
            <fieldset className="grid gap-2">
              <legend className="mb-2 font-bold">{t('in_the_music')}</legend>
              {d.media.map((m) => (
                <Checkbox key={m.id} checked={media.includes(m.id)} onChange={() => setMedia(flip(media, m.id))} label={`${m.title} (${clock(m.length)})`} />
              ))}
            </fieldset>
          )}
          {!!d.shows.length && (
            <fieldset className="grid gap-2">
              <legend className="mb-2 font-bold">{t('recordings_of_the_shows')}</legend>
              {d.shows.map((m) => (
                <Checkbox key={m.id} checked={shows.includes(m.id)} onChange={() => setShows(flip(shows, m.id))} label={`${m.title} ${day(m.at)} (${bytes(m.size)})`} />
              ))}
            </fieldset>
          )}
        </div>
      )}
    </FormDialog>
  )
}

const NEW: Partial<List> = { name: '', is_enabled: true, how: 'in_order', on_time: false, videos: [], schedule: [] }

function Lists({ l, videos, again }: { l: List[]; videos: Video[]; again: () => unknown }) {
  const s = useStation()
  const { run } = useAction()
  const [edit, setEdit] = useState<Partial<List>>()
  const can = s.can('playlists')
  const long = (x: List) => x.videos.reduce((n, id) => n + (videos.find((v) => v.id === id)?.length ?? 0), 0)
  return (
    <Panel
      title={t('lists')}
      actions={
        can && (
          <Button icon={<Plus className="size-4" />} onClick={() => setEdit(NEW)}>
            {t('new_list')}
          </Button>
        )
      }
    >
      {!l.length ? (
        <p className="text-muted">{t('without_lists_all_the_videos')}</p>
      ) : (
        <ul className="divide-y divide-line">
          {l.map((x) => (
            <li key={x.id} className="flex items-start gap-4 py-3 first:pt-0 last:pb-0">
              <ListVideo className="mt-0.5 size-5 shrink-0 text-muted" />
              <div className="min-w-0 flex-1">
                <p className="flex flex-wrap items-center gap-2 font-semibold">
                  {x.name} {!x.is_enabled && <Tag>{t('off')}</Tag>} {x.on_time && <Tag>{t('on_the_dot')}</Tag>}
                </p>
                <p className="text-sm text-muted">{x.schedule.length ? x.schedule.map(slotText).join('; ') : t('whenever_there_is_nothing_else')}</p>
                <p className="text-sm text-muted">{x.videos.length ? `${plural(x.videos.length, 'n_videos')}, ${clock(long(x))}` : t('no_videos_yet')}</p>
              </div>
              {can && (
                <Menu
                  label={t('actions_for_name', { name: x.name })}
                  icon={<MoreVertical className="size-4" />}
                  items={[
                    { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(x) },
                    {
                      label: t('delete'),
                      icon: <Trash2 />,
                      danger: true,
                      onClick: async () => {
                        if (await confirm({ title: t('delete_name_question', { name: x.name }), body: t('the_videos_stay'), action: t('delete'), danger: true }))
                          await run('d', () => api.del(`${s.base}/tv/lists/${x.id}`).then(again), t('list_deleted'))
                      },
                    },
                  ]}
                />
              )}
            </li>
          ))}
        </ul>
      )}
      {edit && <ListForm x={edit} videos={videos.filter((v) => v.kind === 'program')} onClose={() => setEdit(undefined)} again={again} />}
    </Panel>
  )
}

function ListForm({ x, videos, onClose, again }: { x: Partial<List>; videos: Video[]; onClose: () => void; again: () => unknown }) {
  const s = useStation()
  const f = useForm(x)
  const [l, setL] = useState(x.videos ?? [])
  const move = (i: number, d: number) =>
    setL((o) => {
      const n = [...o]
      ;[n[i], n[i + d]] = [n[i + d], n[i]]
      return n
    })
  const left = videos.filter((v) => !l.includes(v.id))
  const hours = f.v.schedule ?? []
  return (
    <FormDialog
      open
      size="lg"
      title={x.id ? t('edit_title', { title: x.name! }) : t('new_list')}
      onClose={onClose}
      onSubmit={async () => {
        const body = { ...f.v, videos: l }
        await (x.id ? api.put(`${s.base}/tv/lists/${x.id}`, body) : api.post(s.base + '/tv/lists', body))
        await again()
        onClose()
      }}
    >
      <Field label={t('name')}>
        <Input autoFocus required {...f.text('name')} />
      </Field>
      <fieldset className="grid gap-3">
        <legend className="mb-2 font-bold">{t('videos')}</legend>
        {!!l.length && (
          <ol className="divide-y divide-line rounded-ctl border border-line">
            {l.map((id, i) => {
              const v = videos.find((y) => y.id === id)
              return (
                <li key={id} className="flex items-center gap-2 py-1 pr-1 pl-3">
                  <span className="num w-6 shrink-0 text-sm text-muted">{i + 1}</span>
                  <span className="min-w-0 flex-1 truncate text-sm font-medium">{v?.title}</span>
                  <span className="num text-note text-muted">{clock(v?.length ?? 0)}</span>
                  <IconButton label={t('move_up')} disabled={!i} onClick={() => move(i, -1)}>
                    <ArrowUp className="size-4" />
                  </IconButton>
                  <IconButton label={t('move_down')} disabled={i === l.length - 1} onClick={() => move(i, 1)}>
                    <ArrowDown className="size-4" />
                  </IconButton>
                  <IconButton label={t('remove')} onClick={() => setL(l.filter((y) => y !== id))}>
                    <X className="size-4" />
                  </IconButton>
                </li>
              )
            })}
          </ol>
        )}
        {!!left.length && (
          <div className="flex flex-wrap gap-2">
            <Select className="min-w-48 flex-1" aria-label={t('add_a_video')} value="" onChange={(e) => e.target.value && setL([...l, Number(e.target.value)])}>
              <option value="">{t('add_a_video')}</option>
              {left.map((v) => (
                <option key={v.id} value={v.id}>
                  {v.title}
                </option>
              ))}
            </Select>
            <Button onClick={() => setL([...l, ...left.map((v) => v.id)])}>{t('add_them_all')}</Button>
          </div>
        )}
      </fieldset>
      <fieldset>
        <legend className="mb-2 font-bold">{t('order')}</legend>
        <Choice
          name="how"
          value={f.v.how ?? 'in_order'}
          onChange={(v) => f.set('how', v)}
          options={[
            { value: 'in_order', label: t('from_where_it_was'), help: t('from_where_it_was_help') },
            { value: 'from_start', label: t('from_the_first_every_time'), help: t('from_the_first_every_time_help') },
            { value: 'shuffle', label: t('mixed_up') },
          ]}
        />
      </fieldset>
      <fieldset className="grid gap-3">
        <legend className="mb-2 font-bold">{t('when_it_goes_on_air')}</legend>
        {!hours.length && <p className="text-sm text-muted">{t('without_hours_it_goes_on_air')}</p>}
        <ScheduleEditor value={hours} onChange={(v) => f.set('schedule', v)} />
        {!!hours.length && <Switch checked={!!f.v.on_time} onChange={(v) => f.set('on_time', v)} label={t('on_the_dot')} help={t('tv_on_the_dot_help')} />}
      </fieldset>
      <Switch checked={!!f.v.is_enabled} onChange={(v) => f.set('is_enabled', v)} label={t('active')} />
    </FormDialog>
  )
}

/** The hours to come. */
export function Guide({ l, tz, title }: { l: Shown[]; tz?: string; title?: string }) {
  const s = useStationZone(tz)
  const [all, setAll] = useState(false)
  const shown = all ? l : l.slice(0, 8)
  return (
    <Panel title={title ?? t('coming_up')}>
      <ol className="divide-y divide-line">
        {shown.map((x, i) => (
          <li key={x.at + i} className="flex items-baseline gap-4 py-2 first:pt-0">
            <span className="num w-20 shrink-0 font-semibold">{hour(x.at, s)}</span>
            <span className="min-w-0 flex-1 break-words">{x.title}</span>
            <span className="text-note text-muted max-sm:hidden">{x.list}</span>
            <span className="num text-note text-muted">{clock(x.seconds)}</span>
          </li>
        ))}
      </ol>
      {l.length > 8 && !all && (
        <button className="mt-3 text-sm font-semibold underline underline-offset-4" onClick={() => setAll(true)}>
          {t('the_whole_day')}
        </button>
      )}
    </Panel>
  )
}
const useStationZone = (tz?: string) => {
  const s = useStation()
  return tz ?? s.overview?.station.timezone
}

function Options({ x, onClose, again }: { x: Channel; onClose: () => void; again: () => unknown }) {
  const s = useStation()
  const f = useForm(x)
  const v = f.v
  return (
    <FormDialog
      open
      title={t('options_of_the_tv')}
      onClose={onClose}
      onSubmit={async () => {
        await api.put(s.base + '/tv', v)
        await again()
        onClose()
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('quality')} help={t('for_the_videos_you_add_from_now_on')}>
          <Select value={v.quality} onChange={(e) => f.set('quality', Number(e.target.value))}>
            <option value={720}>1280 × 720</option>
            <option value={1080}>1920 × 1080</option>
          </Select>
        </Field>
        <Field label={t('frames_per_second')} help={t('choose_25_for_videos_made_in_europe')}>
          <Select value={v.frames} onChange={(e) => f.set('frames', Number(e.target.value))}>
            <option value={25}>25</option>
            <option value={30}>30</option>
          </Select>
        </Field>
        <Field label={t('a_jingle_after_how_many_videos')} help={t('zero_means_never')}>
          <NumberInput min={0} max={100} value={v.jingle_every} onValue={(n) => f.set('jingle_every', n ?? 0)} />
        </Field>
        <Field label={t('ads_after_how_many_minutes')} help={t('zero_means_never')}>
          <NumberInput min={0} max={240} unit="min" value={v.ad_every} onValue={(n) => f.set('ad_every', n ?? 0)} />
        </Field>
        {!!v.ad_every && (
          <Field label={t('ads_in_a_row')}>
            <NumberInput min={1} max={10} value={v.ads_in_a_row} onValue={(n) => f.set('ads_in_a_row', n ?? 1)} />
          </Field>
        )}
      </div>
      {!!v.ad_every && <Switch checked={v.break_long} onChange={(b) => f.set('break_long', b)} label={t('ads_in_the_middle_of_long_videos')} help={t('ads_in_the_middle_of_long_videos_help')} />}
      <Switch checked={v.on_page} onChange={(b) => f.set('on_page', b)} label={t('people_can_watch_it_from_the_public_page')} />
    </FormDialog>
  )
}
