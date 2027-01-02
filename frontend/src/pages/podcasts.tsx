import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, ImageIcon, ListVideo, MessageSquareQuote, MoreVertical, Pencil, Plus, Podcast as PodIcon, Send, Trash2, Upload, Music } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { inside, locale, plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock, dateTime, listed } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Episode, Podcast } from '@/lib/types'
import { uploadFiles } from '@/lib/upload'
import { Art, Button, CopyText, Empty, ErrorBox, Field, FilePick, FormDialog, Input, LinkButton, Loading, Menu, Notice, Page, Panel, Select, Switch, Table, Tag, Textarea, btn, confirm, toast, useAction, useForm } from '@/ui'
import { PosterDialog } from '@/ui/poster'
import { usePublish } from '@/ui/publish'
import { BoardNotes, NoteMark } from '@/ui/board'
import { usePlaylists } from '@/ui/tape'
import { SongPicker } from '@/ui/song-picker'
import { AUDIO } from './music'

// Apple Podcasts categories: the English names are the ones required in the feed.
const CATS: [string, string][] = [
  ['Arts', t('arts')], ['Arts|Books', t('arts_books')], ['Arts|Food', t('arts_food')], ['Business', t('business')], ['Comedy', t('comedy')], ['Education', t('education')], ['Fiction', t('fiction')], ['Government', t('government')],
  ['Health & Fitness', t('health_and_fitness')], ['History', t('history')], ['Kids & Family', t('kids_and_family')], ['Leisure', t('leisure')], ['Music', t('music')], ['Music|Music Commentary', t('music_commentary')], ['Music|Music History', t('music_history')], ['Music|Music Interviews', t('music_interviews')],
  ['News', t('news')], ['News|Politics', t('news_politics')], ['News|Sports News', t('news_sports')], ['Religion & Spirituality', t('religion_and_spirituality')], ['Science', t('science')], ['Society & Culture', t('society_and_culture')], ['Society & Culture|Documentary', t('society_documentary')], ['Sports', t('sports')],
  ['Technology', t('technology')], ['True Crime', t('true_crime')], ['TV & Film', t('tv_and_film')],
]

/** The languages of a show, by their code in the feed, each with its name in the language of the reader. */
const TONGUES = 'ar bg ca cs da de el en es et eu fa fi fr gl he hi hr hu id is it ja ko lt lv mk ms mt nb nl pl pt ro ru sk sl sq sr sv th tr uk vi zh'.split(' ')
const languages = () => {
  const names = new Intl.DisplayNames(locale, { type: 'language' })
  const l = TONGUES.map((code) => [code, names.of(code) ?? code])
  return l.sort((a, b) => a[1].localeCompare(b[1], locale))
}

const art = (short: string, p: Podcast) => `/api/public/${short}/podcasts/${p.id}/art.jpg?v=${p.art_updated_at}`
const usePodcasts = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'podcasts'], queryFn: () => api.get<Podcast[]>(s.base + '/podcasts') })
}

export function PodcastsPage() {
  const s = useStation()
  const nav = useNavigate()
  const q = usePodcasts()
  const [add, setAdd] = useState(false)
  const short = s.overview?.station.short_name ?? ''
  return (
    <Page
      title={t('podcasts')}
      intro={t('publish_shows_people_can_listen')}
      actions={
        s.can('podcasts') && (
          <>
            <LinkButton to={s.link('words')} icon={<MessageSquareQuote className="size-4" />}>
              {t('search_the_words')}
            </LinkButton>
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
              {t('new_podcast')}
            </Button>
          </>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty title={t('no_podcasts')} icon={<PodIcon />}>
            {t('you_can_upload_episodes_by_hand')}
          </Empty>
        </Panel>
      ) : (
        <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {q.data.map((p) => (
            <li key={p.id} className="relative flex gap-4 rounded-panel bg-surface p-4 transition hover:bg-brand-soft/40">
              <Art src={art(short, p)} className="size-24 rounded-ctl" />
              <div className="min-w-0">
                <Link to={s.link(`podcasts/${p.id}`)} className="line-clamp-2 font-bold after:absolute after:inset-0">
                  {p.title}
                </Link>
                <p className="text-sm text-muted">{plural(p.episodes, 'n_episodes')}</p>
                <span className="mt-1.5 flex gap-1.5">
                  {!p.is_enabled && <Tag>{t('hidden')}</Tag>}
                  {p.source === 'playlist' && <Tag>{t('from_a_playlist')}</Tag>}
                </span>
              </div>
            </li>
          ))}
        </ul>
      )}
      {add && <PodcastForm onClose={() => setAdd(false)} onSaved={(id) => nav(s.link(`podcasts/${id}`))} />}
    </Page>
  )
}

function PodcastForm({ p, onClose, onSaved }: { p?: Podcast; onClose: () => void; onSaved?: (id: number) => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const pls = (usePlaylists().data ?? []).filter((x) => x.source === 'songs')
  const f = useForm<Partial<Podcast>>({ title: '', description: '', author: s.overview?.station.name, email: '', link: '', language: locale.split('-')[0], categories: [], explicit: false, is_enabled: true, source: 'manual', playlist_id: null, auto_publish: true, allow_download: false, ...p })
  const [pic, setPic] = useState<File | null>(null)
  return (
    <FormDialog
      open
      size="lg"
      title={p ? t('edit_title', { title: p.title }) : t('new_podcast')}
      action={p ? t('save') : t('create_the_podcast')}
      onClose={onClose}
      onSubmit={async () => {
        const r = p ? await api.put(`${s.base}/podcasts/${p.id}`, f.v) : await api.post(s.base + '/podcasts', f.v)
        if (pic) await api.upload(`${s.base}/podcasts/${r.id}/art`, pic).catch((e) => toast(e.message, 'error'))
        await qc.invalidateQueries({ queryKey: [s.id, 'podcasts'] })
        void qc.invalidateQueries({ queryKey: [s.id, 'episodes'] })
        onClose()
        onSaved?.(r.id)
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('title')} className="sm:col-span-2">
          <Input autoFocus required {...f.text('title')} />
        </Field>
        <Field label={t('description')} className="sm:col-span-2">
          <Textarea rows={4} {...f.text('description')} />
        </Field>
        <div className="grid content-start gap-1.5">
          <span className="text-sm font-semibold">{t('cover')}</span>
          <span className="justify-self-start">
            <FilePick accept="image/*" onFiles={(x) => setPic(x[0])}>
              <Upload className="size-4" />
              {pic ? pic.name.slice(0, 24) : p?.art_updated_at ? t('change_the_image') : t('choose_an_image')}
            </FilePick>
          </span>
          <span className="text-note text-muted">{t('square_at_least_1400_pixels_per')}</span>
        </div>
        <Field label={t('where_episodes_come_from')} className="sm:col-span-2">
          <Select {...f.text('source')}>
            <option value="manual">{t('i_upload_them')}</option>
            <option value="playlist">{t('from_a_playlist_every_track')}</option>
          </Select>
        </Field>
        {f.v.source === 'playlist' && (
          <Field label={t('playlist')} className="sm:col-span-2">
            <Select value={f.v.playlist_id ?? ''} onChange={(e) => f.set('playlist_id', Number(e.target.value) || null)}>
              <option value="">{t('choose')}</option>
              {pls.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </Select>
          </Field>
        )}
      </div>
      {f.v.source === 'playlist' && <Notice>{t('every_track_becomes_a_file_podcast')}</Notice>}
      {f.v.source === 'playlist' && <Switch {...f.flag('auto_publish')} label={t('publish_new_episodes_right_away')} help={t('otherwise_they_stay_as_drafts_until')} />}
      <Switch {...f.flag('is_enabled')} label={t('visible_to_the_public')} />
      <Switch {...f.flag('allow_download')} label={t('download_button_next_to_the_episodes')} help={t('podcast_apps_can_always_download_episodes')} />
      <details open={!!p} onInvalidCapture={(e) => (e.currentTarget.open = true)} className="rounded-ctl border border-line">
        <summary className="cursor-pointer px-4 py-2.5 text-sm font-semibold">{t('for_the_podcast_apps')}</summary>
        <div className="grid gap-4 border-t border-line p-4 sm:grid-cols-2">
          <Field label={t('author')}>
            <Input {...f.text('author')} />
          </Field>
          <Field label={t('contact_email')} help={t('apple_and_spotify_use')}>
            <Input type="email" {...f.text('email')} />
          </Field>
          <Field label={t('category')}>
            <Select value={f.v.categories?.[0] ?? ''} onChange={(e) => f.set('categories', e.target.value ? [e.target.value, ...(f.v.categories ?? []).slice(1)] : [])}>
              <option value="">{t('choose')}</option>
              {CATS.map(([k, l]) => (
                <option key={k} value={k}>
                  {l}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('language')}>
            <Select {...f.text('language')}>
              {languages().map(([k, l]) => (
                <option key={k} value={k}>
                  {l}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('website')} help={t('optional_if_empty_the_podcast_page')}>
            <Input type="url" placeholder="https://" {...f.text('link')} />
          </Field>
          <Switch {...f.flag('explicit')} label={t('explicit_content')} />
        </div>
      </details>
    </FormDialog>
  )
}

export function PodcastPage() {
  const s = useStation()
  const qc = useQueryClient()
  const nav = useNavigate()
  const id = Number(useParams().id)
  const all = usePodcasts()
  const p = all.data?.find((x) => x.id === id)
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'episodes', id], queryFn: () => api.get<Episode[]>(`${s.base}/podcasts/${id}/episodes`) })
  const [poster, setPoster] = useState('')
  const { publish } = usePublish()
  const [modal, setModal] = useState<null | 'edit' | 'pick' | { e: Partial<Episode> }>(null)
  const again = () => {
    void qc.invalidateQueries({ queryKey: [s.id, 'episodes', id] })
    void qc.invalidateQueries({ queryKey: [s.id, 'podcasts'] })
  }
  const short = s.overview?.station.short_name ?? ''
  const can = s.can('podcasts')
  if (all.data && !p)
    return (
      <Page title={t('podcast_not_found')}>
        <span>
          <LinkButton to={s.link('podcasts')} variant="primary">
            {t('back_to_podcasts')}
          </LinkButton>
        </span>
      </Page>
    )
  if (!p) return <Loading rows={8} />
  const lacks = [!p.art_updated_at && t('cover'), !p.email && t('contact_email'), !p.categories?.length && t('category')].filter((x) => !!x) as string[]
  return (
    <Page
      title={p.title}
      actions={
        can && (
          <>
            {p.source === 'manual' && (
              <>
                <Button icon={<Music className="size-4" />} onClick={() => setModal('pick')}>
                  {t('from_your_music')}
                </Button>
                <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setModal({ e: {} })}>
                  {t('new_episode')}
                </Button>
              </>
            )}
            <Menu
              label={t('more_podcast_actions')}
              icon={<MoreVertical className="size-5" />}
              items={[
                { label: t('edit'), icon: <Pencil />, onClick: () => setModal('edit') },
                {
                  label: t('delete'),
                  icon: <Trash2 />,
                  danger: true,
                  onClick: async () => {
                    if (await confirm({ title: t('delete_title', { title: p.title }), body: t('the_episodes_go_too_until_the_bin_is_emptied'), action: t('delete_the_podcast'), danger: true }))
                      await run('d', async () => {
                        await api.del(`${s.base}/podcasts/${id}`)
                        nav(s.link('podcasts'))
                        again()
                      }, t('podcast_deleted'))
                  },
                },
              ]}
            />
          </>
        )
      }
    >
      <div className="flex flex-wrap items-start gap-6">
        <Art src={art(short, p)} className="size-36 rounded-ctl" />
        <div className="grid min-w-0 flex-1 basis-72 gap-3">
          <p className="max-w-[68ch] text-sm leading-relaxed whitespace-pre-line text-muted">{p.description || t('theres_no_description_it_helps_people')}</p>
          <div className="grid gap-1 text-sm">
            <span className="font-semibold">{t('rss_feed_to_submit_to_podcast')}</span>
            <CopyText text={`${location.origin}/${short}/podcast/${id}/feed`} label={t('copy_the_feed_address')} />
            {can && !!lacks.length && (
              <p className="text-note text-muted">
                {t('the_apps_also_want_what', { what: listed(lacks.map(inside)) })}{' '}
                <button className="font-semibold text-ink underline underline-offset-4" onClick={() => setModal('edit')}>
                  {t('add_them')}
                </button>
              </p>
            )}
          </div>
          <a href={`/${short}/podcast/${id}`} target="_blank" rel="noreferrer" className={btn('soft', true) + ' justify-self-start'}>
            <ExternalLink className="size-4" />
              {t('podcast_page')}
          </a>
        </div>
      </div>
      {!p.is_enabled && <Notice tone="amber">{t('the_podcast_is_hidden_its_page')}</Notice>}
      <Panel flush title={t('episodes')}>
        {!q.data ? (
          <Loading />
        ) : !q.data.length ? (
          <Empty title={t('no_episodes')} icon={<PodIcon />}>
            {p.source === 'playlist' ? t('add_tracks_to_the_linked_playlist') : t('create_the_first_one_and_upload')}
          </Empty>
        ) : (
          <Table head={[t('episode'), { label: t('date'), className: 'max-md:hidden' }, t('length'), t('status'), '']}>
            {q.data.map((e) => (
              <tr key={e.id} className="row-hover">
                <td>
                  <button className="text-left font-semibold hover:underline" onClick={() => setModal({ e })}>
                    {e.title}
                  </button>
                  {(e.season > 0 || e.number > 0) && (
                    <span className="block text-note text-muted">
                      {e.season > 0 && t('season_season', { season: e.season })}
                      {e.season > 0 && e.number > 0 && ', '}
                      {e.number > 0 && t('episode_n', { n: e.number })}
                    </span>
                  )}
                  <NoteMark about={{ episode_id: e.id }} />
                </td>
                <td className="num whitespace-nowrap text-muted max-md:hidden">{dateTime(e.publish_at ?? e.created_at)}</td>
                <td className="num">{e.length ? clock(e.length) : '–'}</td>
                <td>{e.is_published ? <Tag tone="ok">{t('published')}</Tag> : !e.media_path && !e.media_id ? <Tag tone="amber">{t('audio_is_missing')}</Tag> : <Tag>{t('scheduled')}</Tag>}</td>
                <td className="text-right">
                  {can && (
                    <Menu
                      label={t('actions_for_title', { title: e.title })}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: t('edit'), icon: <Pencil />, onClick: () => setModal({ e }) },
                        { label: t('chapters_and_words'), icon: <ListVideo />, onClick: () => nav(s.link(`podcasts/${id}/episodes/${e.id}`)) },
                        { label: t('poster'), icon: <ImageIcon />, onClick: () => setPoster(`episode-${e.id}`) },
                        { label: t('publish_on_social'), icon: <Send />, onClick: () => publish(`episode-${e.id}`) },
                        {
                          label: t('delete'),
                          icon: <Trash2 />,
                          danger: true,
                          onClick: async () => {
                            if (await confirm({ title: t('delete_title', { title: e.title }), body: e.media_id ? t('the_track_stays_in_your_music') : t('the_sound_goes_too_until_the_bin_is_emptied'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/podcasts/${id}/episodes/${e.id}`).then(again), t('episode_deleted'))
                          },
                        },
                      ]}
                    />
                  )}
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      {poster && <PosterDialog k={poster} onClose={() => setPoster('')} />}
      {modal === 'edit' && <PodcastForm p={p} onClose={() => setModal(null)} />}
      {modal === 'pick' && <SongPicker title={t('choose_the_tracks_to_publish')} onClose={() => setModal(null)} actions={[{ label: t('publish'), run: (m) => api.post(`${s.base}/podcasts/${id}/episodes/from-media`, { ids: [m.id] }).then(again) }]} />}
      {modal && typeof modal === 'object' && <EpisodeForm pod={id} e={modal.e} onClose={() => setModal(null)} again={again} />}
    </Page>
  )
}

const toLocal = (time: string | null | undefined) => {
  if (!time) return ''
  const d = new Date(time)
  return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
}
function EpisodeForm({ pod, e, onClose, again }: { pod: number; e: Partial<Episode>; onClose: () => void; again: () => void }) {
  const s = useStation()
  const f = useForm({ title: e.title ?? '', description: e.description ?? '', link: e.link ?? '', season: e.season ?? 0, number: e.number ?? 0, explicit: e.explicit ?? false, publish_at: e.publish_at ?? null })
  const [file, setFile] = useState<File | null>(null)
  const [pic, setPic] = useState<File | null>(null)
  const base = `${s.base}/podcasts/${pod}/episodes`
  return (
    <FormDialog
      open
      title={e.id ? t('edit_title', { title: e.title }) : t('new_episode')}
      action={e.id ? t('save') : t('create_the_episode')}
      onClose={onClose}
      onSubmit={async () => {
        const r = e.id ? await api.put(`${base}/${e.id}`, f.v) : await api.post(base, f.v)
        if (pic) await api.upload(`${base}/${r.id}/art`, pic).catch((x) => toast(x.message, 'error'))
        if (file) uploadFiles([{ file }], `${base}/${r.id}/audio`, again)
        again()
        onClose()
      }}
    >
      <Field label={t('title')}>
        <Input autoFocus required {...f.text('title')} />
      </Field>
      <Field label={t('description')}>
        <Textarea rows={5} {...f.text('description')} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label={t('season')}>
          <Input type="number" min={0} value={f.v.season || ''} onChange={(x) => f.set('season', Number(x.target.value))} />
        </Field>
        <Field label={t('number')}>
          <Input type="number" min={0} value={f.v.number || ''} onChange={(x) => f.set('number', Number(x.target.value))} />
        </Field>
        <Field label={t('publish_on')} help={t('empty_right_away')}>
          <Input type="datetime-local" value={toLocal(f.v.publish_at)} onChange={(x) => f.set('publish_at', x.target.value ? new Date(x.target.value).toISOString() : null)} />
        </Field>
      </div>
      {e.media_id ? (
        <Notice tone="neutral">{t('the_audio_is_a_track', { name: e.media_name })}</Notice>
      ) : (
        <div className="flex flex-wrap items-center gap-3">
          <FilePick accept={AUDIO} onFiles={(x) => setFile(x[0])}>
            <Upload className="size-4" />
            {file ? file.name : e.media_path ? t('replace_the_audio') : t('choose_the_audio_file')}
          </FilePick>
          {!file && e.media_name && <span className="text-sm text-muted">{e.media_name}</span>}
        </div>
      )}
      <FilePick accept="image/*" onFiles={(x) => setPic(x[0])}>
        <Upload className="size-4" />
        {pic ? pic.name : t('episode_image_optional')}
      </FilePick>
      <Switch {...f.flag('explicit')} label={t('explicit_content')} />
      {e.id && <BoardNotes about={{ episode_id: e.id }} />}
    </FormDialog>
  )
}
