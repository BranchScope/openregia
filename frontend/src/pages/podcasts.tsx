import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, MoreVertical, Pencil, Plus, Podcast as PodIcon, Trash2, Upload, Music } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock, dateTime } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Episode, Podcast } from '@/lib/types'
import { uploadFiles } from '@/lib/upload'
import { Art, Button, CopyText, Empty, ErrorBox, Field, FilePick, FormDialog, Input, LinkButton, Loading, Menu, Notice, Page, Panel, Select, Switch, Table, Tag, Textarea, btn, confirm, toast, useAction, useForm } from '@/ui'
import { usePlaylists } from '@/ui/tape'
import { SongPicker } from '@/ui/song-picker'
import { AUDIO } from './music'

// Apple Podcasts categories: the English names are the ones required in the feed.
const CATS: [string, string][] = [
  ['Arts', t('Arts')], ['Arts|Books', t('Arts: books')], ['Arts|Food', t('Arts: food')], ['Business', t('Business')], ['Comedy', t('Comedy')], ['Education', t('Education')], ['Fiction', t('Fiction')], ['Government', t('Government')],
  ['Health & Fitness', t('Health and fitness')], ['History', t('History')], ['Kids & Family', t('Kids and family')], ['Leisure', t('Leisure')], ['Music', t('Music')], ['Music|Music Commentary', t('Music: commentary')], ['Music|Music History', t('Music: history')], ['Music|Music Interviews', t('Music: interviews')],
  ['News', t('News')], ['News|Politics', t('News: politics')], ['News|Sports News', t('News: sports')], ['Religion & Spirituality', t('Religion and spirituality')], ['Science', t('Science')], ['Society & Culture', t('Society and culture')], ['Society & Culture|Documentary', t('Society: documentary')], ['Sports', t('Sports')],
  ['Technology', t('Technology')], ['True Crime', t('True crime')], ['TV & Film', t('TV and film')],
]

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
      title={t('Podcasts')}
      intro={t('Publish shows people can listen to later. Every podcast has a page and an RSS feed for Apple Podcasts, Spotify and other apps.')}
      actions={
        s.can('podcasts') && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
            {t('New podcast')}
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty title={t('No podcasts')} icon={<PodIcon />}>
            {t('You can upload episodes by hand, or let them come from a playlist: every track you add becomes an episode.')}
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
                <p className="text-sm text-muted">{plural(p.episodes, '{n} episode', '{n} episodes')}</p>
                <span className="mt-1.5 flex gap-1.5">
                  {!p.is_enabled && <Tag>{t('Hidden')}</Tag>}
                  {p.source === 'playlist' && <Tag>{t('From a playlist')}</Tag>}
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
  const f = useForm<Partial<Podcast>>({ title: '', description: '', author: s.overview?.station.name, email: '', link: '', language: 'it', categories: [], explicit: false, is_enabled: true, source: 'manual', playlist_id: null, auto_publish: true, allow_download: false, ...p })
  const [pic, setPic] = useState<File | null>(null)
  return (
    <FormDialog
      open
      size="lg"
      title={p ? t('Edit {title}', { title: p.title }) : t('New podcast')}
      action={p ? t('Save') : t('Create the podcast')}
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
        <Field label={t('Title')} className="sm:col-span-2">
          <Input autoFocus required {...f.text('title')} />
        </Field>
        <Field label={t('Description')} className="sm:col-span-2">
          <Textarea rows={4} {...f.text('description')} />
        </Field>
        <Field label={t('Author')}>
          <Input {...f.text('author')} />
        </Field>
        <Field label={t('Contact email')} help={t("Apple and Spotify use it to check that the podcast is yours. It's public in the feed.")}>
          <Input type="email" {...f.text('email')} />
        </Field>
        <Field label={t('Category')}>
          <Select value={f.v.categories?.[0] ?? ''} onChange={(e) => f.set('categories', e.target.value ? [e.target.value, ...(f.v.categories ?? []).slice(1)] : [])}>
            <option value="">{t('Choose…')}</option>
            {CATS.map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('Language')}>
          <Select {...f.text('language')}>
            {[['it', t('Italian')], ['en', t('English')], ['fr', t('French')], ['de', t('German')], ['es', t('Spanish')], ['pt', t('Portuguese')]].map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('Website')} help={t('Optional: if empty, the podcast page is used.')}>
          <Input type="url" placeholder="https://" {...f.text('link')} />
        </Field>
        <div className="grid content-start gap-1.5">
          <span className="text-sm font-semibold">{t('Cover')}</span>
          <span className="justify-self-start">
            <FilePick accept="image/*" onFiles={(x) => setPic(x[0])}>
              <Upload className="size-4" />
              {pic ? pic.name.slice(0, 24) : p?.art_updated_at ? t('Change the image') : t('Choose an image')}
            </FilePick>
          </span>
          <span className="text-[13px] text-muted">{t('Square, at least 1400 pixels per side.')}</span>
        </div>
        <Field label={t('Where episodes come from')} className="sm:col-span-2">
          <Select {...f.text('source')}>
            <option value="manual">{t('I upload them')}</option>
            <option value="playlist">{t('From a playlist: every track is an episode')}</option>
          </Select>
        </Field>
        {f.v.source === 'playlist' && (
          <Field label={t('Playlist')} className="sm:col-span-2">
            <Select value={f.v.playlist_id ?? ''} onChange={(e) => f.set('playlist_id', Number(e.target.value) || null)}>
              <option value="">{t('Choose…')}</option>
              {pls.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </Select>
          </Field>
        )}
      </div>
      {f.v.source === 'playlist' && <Notice>{t('Every track becomes a file that podcast apps download: check that your license allows it.')}</Notice>}
      {f.v.source === 'playlist' && <Switch {...f.flag('auto_publish')} label={t('Publish new episodes right away')} help={t('Otherwise they stay as drafts until you publish them.')} />}
      <Switch {...f.flag('is_enabled')} label={t('Visible to the public')} />
      <Switch {...f.flag('allow_download')} label={t('Download button next to the episodes')} help={t("Podcast apps can always download the episodes: that's how they work.")} />
      <Switch {...f.flag('explicit')} label={t('Explicit content')} />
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
  const [modal, setModal] = useState<null | 'edit' | 'pick' | { e: Partial<Episode> }>(null)
  const again = () => {
    void qc.invalidateQueries({ queryKey: [s.id, 'episodes', id] })
    void qc.invalidateQueries({ queryKey: [s.id, 'podcasts'] })
  }
  const short = s.overview?.station.short_name ?? ''
  const can = s.can('podcasts')
  if (all.data && !p)
    return (
      <Page title={t('Podcast not found')}>
        <span>
          <LinkButton to={s.link('podcasts')} variant="primary">
            {t('Back to podcasts')}
          </LinkButton>
        </span>
      </Page>
    )
  if (!p) return <Loading rows={8} />
  return (
    <Page
      title={p.title}
      actions={
        can && (
          <>
            {p.source === 'manual' && (
              <>
                <Button icon={<Music className="size-4" />} onClick={() => setModal('pick')}>
                  {t('From your music')}
                </Button>
                <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setModal({ e: {} })}>
                  {t('New episode')}
                </Button>
              </>
            )}
            <Menu
              label={t('More podcast actions')}
              icon={<MoreVertical className="size-5" />}
              items={[
                { label: t('Edit'), icon: <Pencil />, onClick: () => setModal('edit') },
                {
                  label: t('Delete'),
                  icon: <Trash2 />,
                  danger: true,
                  onClick: async () => {
                    if (await confirm({ title: t('Delete {title}?', { title: p.title }), body: t("All episodes and their files are deleted, and subscribers stop receiving anything. This can't be undone."), action: t('Delete the podcast'), danger: true }))
                      await run('d', async () => {
                        await api.del(`${s.base}/podcasts/${id}`)
                        nav(s.link('podcasts'))
                        again()
                      }, t('Podcast deleted'))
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
          <p className="max-w-[68ch] text-sm leading-relaxed whitespace-pre-line text-muted">{p.description || t("There's no description: it helps people who don't know you understand what you talk about.")}</p>
          <div className="grid gap-1 text-sm">
            <span className="font-semibold">{t('RSS feed to submit to podcast apps')}</span>
            <CopyText text={`${location.origin}/${short}/podcast/${id}/feed`} label={t('Copy the feed address')} />
          </div>
          <a href={`/${short}/podcast/${id}`} target="_blank" rel="noreferrer" className={btn('soft', true) + ' justify-self-start'}>
            <ExternalLink className="size-4" />
              {t('Podcast page')}
          </a>
        </div>
      </div>
      {!p.is_enabled && <Notice tone="amber">{t("The podcast is hidden: its page and feed can't be reached.")}</Notice>}
      <Panel flush title={t('Episodes')}>
        {!q.data ? (
          <Loading />
        ) : !q.data.length ? (
          <Empty title={t('No episodes')} icon={<PodIcon />}>
            {p.source === 'playlist' ? t("Add tracks to the linked playlist: they'll become episodes.") : t('Create the first one and upload the audio file.')}
          </Empty>
        ) : (
          <Table head={[t('Episode'), { label: t('Date'), className: 'max-md:hidden' }, t('Length'), t('Status'), '']}>
            {q.data.map((e) => (
              <tr key={e.id} className="row-hover">
                <td>
                  <button className="text-left font-semibold hover:underline" onClick={() => setModal({ e })}>
                    {e.title}
                  </button>
                  {(e.season > 0 || e.number > 0) && (
                    <span className="block text-[13px] text-muted">
                      {e.season > 0 && t('Season {season}', { season: e.season })}
                      {e.season > 0 && e.number > 0 && ', '}
                      {e.number > 0 && t('episode {n}', { n: e.number })}
                    </span>
                  )}
                </td>
                <td className="num whitespace-nowrap text-muted max-md:hidden">{dateTime(e.publish_at ?? e.created_at)}</td>
                <td className="num">{e.length ? clock(e.length) : '–'}</td>
                <td>{e.is_published ? <Tag tone="ok">{t('Published')}</Tag> : !e.media_path && !e.media_id ? <Tag tone="amber">{t('Audio is missing')}</Tag> : <Tag>{t('Scheduled')}</Tag>}</td>
                <td className="text-right">
                  {can && (
                    <Menu
                      label={t('Actions for {title}', { title: e.title })}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: t('Edit'), icon: <Pencil />, onClick: () => setModal({ e }) },
                        {
                          label: t('Delete'),
                          icon: <Trash2 />,
                          danger: true,
                          onClick: async () => {
                            if (await confirm({ title: t('Delete {title}?', { title: e.title }), body: e.media_id ? t('The track stays in your music.') : t("The audio file is deleted too. This can't be undone."), action: t('Delete'), danger: true })) await run('d', () => api.del(`${s.base}/podcasts/${id}/episodes/${e.id}`).then(again), t('Episode deleted'))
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
      {modal === 'edit' && <PodcastForm p={p} onClose={() => setModal(null)} />}
      {modal === 'pick' && <SongPicker title={t('Choose the tracks to publish')} onClose={() => setModal(null)} actions={[{ label: t('Publish'), run: (m) => api.post(`${s.base}/podcasts/${id}/episodes/from-media`, { ids: [m.id] }).then(again) }]} />}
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
      title={e.id ? t('Edit {title}', { title: e.title }) : t('New episode')}
      action={e.id ? t('Save') : t('Create the episode')}
      onClose={onClose}
      onSubmit={async () => {
        const r = e.id ? await api.put(`${base}/${e.id}`, f.v) : await api.post(base, f.v)
        if (pic) await api.upload(`${base}/${r.id}/art`, pic).catch((x) => toast(x.message, 'error'))
        if (file) uploadFiles([{ file }], `${base}/${r.id}/audio`, again)
        again()
        onClose()
      }}
    >
      <Field label={t('Title')}>
        <Input autoFocus required {...f.text('title')} />
      </Field>
      <Field label={t('Description')}>
        <Textarea rows={5} {...f.text('description')} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label={t('Season')}>
          <Input type="number" min={0} value={f.v.season || ''} onChange={(x) => f.set('season', Number(x.target.value))} />
        </Field>
        <Field label={t('Number')}>
          <Input type="number" min={0} value={f.v.number || ''} onChange={(x) => f.set('number', Number(x.target.value))} />
        </Field>
        <Field label={t('Publish on')} help={t('Empty: right away.')}>
          <Input type="datetime-local" value={toLocal(f.v.publish_at)} onChange={(x) => f.set('publish_at', x.target.value ? new Date(x.target.value).toISOString() : null)} />
        </Field>
      </div>
      {e.media_id ? (
        <Notice tone="neutral">{t('The audio is a track from your music: {name}', { name: e.media_name })}</Notice>
      ) : (
        <div className="flex flex-wrap items-center gap-3">
          <FilePick accept={AUDIO} onFiles={(x) => setFile(x[0])}>
            <Upload className="size-4" />
            {file ? file.name : e.media_path ? t('Replace the audio') : t('Choose the audio file')}
          </FilePick>
          {!file && e.media_name && <span className="text-sm text-muted">{e.media_name}</span>}
        </div>
      )}
      <FilePick accept="image/*" onFiles={(x) => setPic(x[0])}>
        <Upload className="size-4" />
        {pic ? pic.name : t('Episode image (optional)')}
      </FilePick>
      <Switch {...f.flag('explicit')} label={t('Explicit content')} />
    </FormDialog>
  )
}
