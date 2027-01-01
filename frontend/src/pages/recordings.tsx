import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AudioLines, Clapperboard, Download, MessageSquareQuote, MessageSquareWarning, MicOff, MoreVertical, Pause, Play, Podcast as PodcastIcon, Scissors, Sparkles, Trash2, Users } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useLocation } from 'react-router'
import { t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { bytes, dateTime, day, span } from '@/lib/format'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { LiveSession, Podcast, ShowPage } from '@/lib/types'
import { Button, Dialog, Empty, ErrorBox, Field, FormDialog, Input, LinkButton, Loading, Menu, Notice, Pager, Panel, Select, Tag, confirm, cx, toast, useAction } from '@/ui'
import { SaidNotice, SaidTags, useSaid } from '@/ui/said'
import { CleanDialog } from './cleaned'

export interface PastShows {
  total: number
  kept: number
  size: number
  rows: LiveSession[]
}
export const djOf = (l: LiveSession) => l.streamer?.display_name || l.streamer?.username || l.host || t('dj_deleted')

/** Every live show there was, with all that can be done with its recording. Studio, podcasts and shows send here: #recordings. */
export function Recordings() {
  const s = useStation()
  const qc = useQueryClient()
  const pv = usePreview()
  const { run } = useAction()
  const { hash } = useLocation()
  const top = useRef<HTMLDivElement>(null)
  const [offset, setOffset] = useState(0)
  const q = useQuery({ queryKey: [s.id, 'broadcasts', offset], queryFn: () => api.get<PastShows>(`${s.base}/broadcasts${qs({ limit: 20, offset })}`), placeholderData: (x) => x })
  const [clean, setClean] = useState<{ rec: number; title: string } | null>(null)
  const [film, setFilm] = useState<{ src: string; title: string } | null>(null)
  const [publish, setPublish] = useState<LiveSession | null>(null)
  const said = useSaid(q.data?.rows.map((l) => l.id) ?? [])
  const can = s.can('streamers')
  const edits = s.can('podcasts')
  const tz = s.overview?.station.timezone
  const here = hash === '#recordings' && !!q.data
  useEffect(() => {
    if (here) top.current?.scrollIntoView({ block: 'start' })
  }, [here])
  const save = (url: string) => (location.href = url)
  return (
    <div ref={top} id="recordings" className="scroll-mt-20">
      <Panel
        title={t('past_shows_and_recordings')}
        flush
        actions={
          <>
            {edits && (
              <LinkButton small to={s.link('words')} icon={<MessageSquareQuote className="size-4" />}>
                {t('search_the_words')}
              </LinkButton>
            )}
            {can && (
              <LinkButton small to={s.link('consent')} icon={<MessageSquareWarning className="size-4" />}>
                {t('consent_of_the_guests')}
              </LinkButton>
            )}
          </>
        }
      >
        {s.overview && !s.overview.station.broadcast.record_streams && (
          <div className="px-5 pb-3">
            <Notice action={s.can('profile') && <LinkButton small to={s.link('audio/live')}>{t('turn_on_the_recording')}</LinkButton>}>{t('live_shows_are_not_recorded')}</Notice>
          </div>
        )}
        {q.error && !q.data ? (
          <div className="px-5 pb-4">
            <ErrorBox error={q.error} retry={q.refetch} />
          </div>
        ) : !q.data ? (
          <Loading />
        ) : !q.data.rows.length ? (
          <Empty title={t('no_live_shows_yet')} icon={<AudioLines />} action={s.can('studio') && <LinkButton to={s.link('studio')}>{t('go_live_from_the_browser')}</LinkButton>}>
            {t('here_youll_find_who_broadcast')}
          </Empty>
        ) : (
          <ul>
            {q.data.rows.map((l) => {
              const at = `/api${s.base}/broadcasts/${l.id}`
              const src = at + '/audio' + (l.clean_used ? '?clean=1' : '')
              const name = djOf(l)
              const title = `${name}, ${dateTime(l.started_at, tz)}`
              const heard = !!l.recording_path && !!l.ended_at
              const on = pv.is(src)
              return (
                <li key={l.id} className="flex flex-wrap items-center gap-x-3 gap-y-2.5 border-b border-line/60 px-5 py-3.5 last:border-0">
                  {heard && can ? (
                    <button type="button" aria-label={t(on ? 'pause_title' : 'listen_to_title', { title })} title={on ? t('pause') : t('listen')} onClick={() => preview.toggle({ src, title })} className={cx('grid size-11 shrink-0 place-items-center rounded-full transition', on ? 'bg-brand text-on-brand' : 'bg-sunken hover:bg-brand-soft')}>
                      {on ? <Pause className="size-5" /> : <Play className="size-5 translate-x-px" />}
                    </button>
                  ) : (
                    <span className="grid size-11 shrink-0 place-items-center rounded-full bg-sunken text-muted">{heard ? <AudioLines className="size-5" /> : <MicOff className="size-5" />}</span>
                  )}
                  <div className="min-w-0 flex-1 basis-52">
                    <p className="flex flex-wrap items-center gap-x-2 gap-y-1 font-semibold">
                      <span className="truncate">{name}</span>
                      {!l.ended_at && <Tag tone="lamp">{t('in_progress')}</Tag>}
                      {(l.clean_state || l.clean_path) && <Tag tone={l.clean_state === 'error' ? 'lamp' : undefined}>{t(l.clean_state === 'error' ? 'not_cleaned' : l.clean_state ? 'cleaning_up' : l.clean_used ? 'cleaned_up' : 'cleaned_copy_ready')}</Tag>}
                    </p>
                    <p className="num text-note text-muted">
                      {[dateTime(l.started_at, tz), l.ended_at && span((+new Date(l.ended_at) - +new Date(l.started_at)) / 1000), heard ? bytes(l.recording_size) : l.ended_at && t('not_recorded'), l.client].filter(Boolean).join(' · ')}
                    </p>
                    {l.matches?.map((x) => <p key={x} className="num text-note font-semibold break-words">{x}</p>)}
                    <SaidTags list={said(l.id)} />
                  </div>
                  {heard && edits && (
                    <div className="flex flex-wrap items-center gap-2 max-sm:order-last max-sm:w-full">
                      <LinkButton small to={s.link(`shows/recordings/${l.id}/words`)} icon={<Scissors className="size-4" />}>
                        {t('edit_from_the_words')}
                      </LinkButton>
                      <LinkButton small to={s.link(`shows/recordings/${l.id}/videos`)} icon={<Clapperboard className="size-4" />}>
                        {t('short_videos')}
                      </LinkButton>
                      {l.episode_id ? (
                        <LinkButton small to={s.link(`podcasts/${l.podcast_id}`)} icon={<PodcastIcon className="size-4" />}>
                          {t('already_an_episode')}
                        </LinkButton>
                      ) : (
                        <Button small icon={<PodcastIcon className="size-4" />} onClick={() => setPublish(l)}>
                          {t('publish_as_an_episode')}
                        </Button>
                      )}
                    </div>
                  )}
                  {can && l.ended_at && (
                    <Menu
                      label={t('actions_for_name', { name: title })}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        heard && { label: t('download'), icon: <Download />, onClick: () => save(src + (l.clean_used ? '&' : '?') + 'download=1') },
                        heard && { label: t('clean_up_the_sound'), icon: <Sparkles />, onClick: () => setClean({ rec: l.id, title }) },
                        !!l.voices_path && { label: t('download_each_voice_size', { size: bytes(l.voices_size) }), icon: <Users />, onClick: () => save(at + '/voices') },
                        !!l.video_path && { label: t('watch_the_video'), icon: <Clapperboard />, onClick: () => setFilm({ src: at + '/video', title }) },
                        !!l.video_path && { label: t('download_the_video_size', { size: bytes(l.video_size) }), icon: <Download />, onClick: () => save(at + '/video?download=1') },
                        {
                          label: t('delete'),
                          icon: <Trash2 />,
                          danger: true,
                          onClick: async () => {
                            if (await confirm({ title: t('delete_this_show'), body: l.recording_path || l.video_path ? t('its_recording_goes_too', { title }) : title, action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/broadcasts/${l.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'broadcasts'] })), t('live_show_deleted'))
                          },
                        },
                      ]}
                    />
                  )}
                </li>
              )
            })}
          </ul>
        )}
        {q.data && <Pager total={q.data.total} limit={20} offset={offset} onChange={setOffset} />}
      </Panel>
      {clean && <CleanDialog {...clean} onClose={() => setClean(null)} />}
      {film && (
        <Dialog open size="lg" title={film.title} onClose={() => setFilm(null)}>
          <video src={film.src} controls autoPlay playsInline className="aspect-video w-full rounded-ctl bg-black" />
        </Dialog>
      )}
      {publish && <Publish l={{ id: publish.id, host: djOf(publish), start: publish.started_at, dj: publish.streamer_id }} onClose={() => setPublish(null)} />}
    </div>
  )
}

/** A recording goes in a podcast: the one of the show of that DJ, if there is one. */
export function Publish({ l, onClose }: { l: { id: number; host: string; start: string; dj?: number }; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const pods = useQuery({ queryKey: [s.id, 'podcasts'], queryFn: () => api.get<Podcast[]>(s.base + '/podcasts') }).data?.filter((p) => p.source === 'manual')
  const shows = useQuery({ queryKey: [s.id, 'shows'], queryFn: () => api.get<ShowPage[]>(s.base + '/shows') }).data
  const [pod, setPod] = useState<number>()
  const [name, setName] = useState(s.overview?.station.name ?? '')
  const show = shows?.find((x) => !!l.dj && x.streamers.includes(l.dj))
  const [own, setTitle] = useState<string>()
  const title = own ?? `${show?.name ?? l.host}, ${day(l.start, s.overview?.station.timezone)}`
  const chosen = pod ?? pods?.find((p) => p.id === show?.podcast_id)?.id ?? pods?.[0]?.id ?? 0
  return (
    <FormDialog
      open
      size="sm"
      title={t('publish_as_an_episode')}
      action={t('publish')}
      onClose={onClose}
      onSubmit={async () => {
        await api.post(`${s.base}/broadcasts/${l.id}/episode`, { podcast: chosen, name, title })
        await Promise.all(['broadcasts', 'podcasts', 'episodes', 'shows'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
        toast(t('episode_published'))
        onClose()
      }}
    >
      {!pods || !shows ? (
        <Loading />
      ) : (
        <>
          <SaidNotice show={l.id} use="podcast" />
          <Field label={t('in_which_podcast')}>
            <Select value={chosen} onChange={(e) => setPod(Number(e.target.value))}>
              {pods.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.title}
                </option>
              ))}
              <option value={0}>{t('a_new_podcast')}</option>
            </Select>
          </Field>
          {!chosen && (
            <Field label={t('name_of_the_podcast')}>
              <Input required maxLength={200} value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
          )}
          <Field label={t('title_of_the_episode')}>
            <Input autoFocus required maxLength={200} value={title} onChange={(e) => setTitle(e.target.value)} />
          </Field>
          <p className="text-note leading-snug text-muted">{t('it_goes_out_at_once_mind_the_music')}</p>
        </>
      )}
    </FormDialog>
  )
}
