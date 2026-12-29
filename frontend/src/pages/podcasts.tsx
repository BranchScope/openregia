import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, MoreVertical, Pencil, Plus, Podcast as PodIcon, Trash2, Upload, Music } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '@/lib/api'
import { clock, dateTime, plural } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Episode, Podcast } from '@/lib/types'
import { uploadFiles } from '@/lib/upload'
import { Art, Button, CopyText, Empty, ErrorBox, Field, FilePick, FormDialog, Input, LinkButton, Loading, Menu, Notice, Page, Panel, Select, Switch, Table, Tag, Textarea, btn, confirm, toast, useAction, useForm } from '@/ui'
import { usePlaylists } from '@/ui/nastro'
import { SongPicker } from '@/ui/song-picker'
import { AUDIO } from './music'

// Categorie dell'elenco di Apple Podcasts: i nomi inglesi sono quelli richiesti nel feed.
const CATS: [string, string][] = [
  ['Arts', 'Arte'], ['Arts|Books', 'Arte: libri'], ['Arts|Food', 'Arte: cucina'], ['Business', 'Economia'], ['Comedy', 'Commedia'], ['Education', 'Istruzione'], ['Fiction', 'Narrativa'], ['Government', 'Istituzioni'],
  ['Health & Fitness', 'Salute e benessere'], ['History', 'Storia'], ['Kids & Family', 'Bambini e famiglia'], ['Leisure', 'Tempo libero'], ['Music', 'Musica'], ['Music|Music Commentary', 'Musica: critica'], ['Music|Music History', 'Musica: storia'], ['Music|Music Interviews', 'Musica: interviste'],
  ['News', 'Notizie'], ['News|Politics', 'Notizie: politica'], ['News|Sports News', 'Notizie: sport'], ['Religion & Spirituality', 'Religione e spiritualità'], ['Science', 'Scienza'], ['Society & Culture', 'Società e cultura'], ['Society & Culture|Documentary', 'Società: documentari'], ['Sports', 'Sport'],
  ['Technology', 'Tecnologia'], ['True Crime', 'True crime'], ['TV & Film', 'TV e cinema'],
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
      title="Podcast"
      intro="Pubblica trasmissioni da riascoltare. Ogni podcast ha una pagina e un feed RSS per Apple Podcasts, Spotify e le altre app."
      actions={
        s.can('podcasts') && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
            Nuovo podcast
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty title="Nessun podcast" icon={<PodIcon />}>
            Puoi caricare gli episodi a mano oppure farli nascere da una playlist: ogni brano aggiunto diventa un episodio.
          </Empty>
        </Panel>
      ) : (
        <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {q.data.map((p) => (
            <li key={p.id} className="relative flex gap-4 rounded-panel bg-surface p-4 transition hover:bg-brand-soft/40">
              <Art src={art(short, p)} className="size-24 rounded-ctl" />
              <div className="min-w-0">
                <Link to={s.link(`podcast/${p.id}`)} className="line-clamp-2 font-bold after:absolute after:inset-0">
                  {p.title}
                </Link>
                <p className="text-sm text-muted">{plural(p.episodes, 'episodio', 'episodi')}</p>
                <span className="mt-1.5 flex gap-1.5">
                  {!p.is_enabled && <Tag>Nascosto</Tag>}
                  {p.source === 'playlist' && <Tag>Da playlist</Tag>}
                </span>
              </div>
            </li>
          ))}
        </ul>
      )}
      {add && <PodcastForm onClose={() => setAdd(false)} onSaved={(id) => nav(s.link(`podcast/${id}`))} />}
    </Page>
  )
}

function PodcastForm({ p, onClose, onSaved }: { p?: Podcast; onClose: () => void; onSaved?: (id: number) => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const pls = (usePlaylists().data ?? []).filter((x) => x.source === 'songs')
  const f = useForm<Partial<Podcast>>({ title: '', description: '', author: s.overview?.station.name, email: '', link: '', language: 'it', categories: [], explicit: false, is_enabled: true, source: 'manual', playlist_id: null, auto_publish: true, ...p })
  const [pic, setPic] = useState<File | null>(null)
  return (
    <FormDialog
      open
      size="lg"
      title={p ? `Modifica ${p.title}` : 'Nuovo podcast'}
      action={p ? 'Salva' : 'Crea il podcast'}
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
        <Field label="Titolo" className="sm:col-span-2">
          <Input autoFocus required {...f.text('title')} />
        </Field>
        <Field label="Descrizione" className="sm:col-span-2">
          <Textarea rows={4} {...f.text('description')} />
        </Field>
        <Field label="Autore">
          <Input {...f.text('author')} />
        </Field>
        <Field label="Email di contatto" help="Apple e Spotify la usano per verificare che il podcast è tuo. È pubblica nel feed.">
          <Input type="email" {...f.text('email')} />
        </Field>
        <Field label="Categoria">
          <Select value={f.v.categories?.[0] ?? ''} onChange={(e) => f.set('categories', e.target.value ? [e.target.value, ...(f.v.categories ?? []).slice(1)] : [])}>
            <option value="">Scegli…</option>
            {CATS.map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Lingua">
          <Select {...f.text('language')}>
            {[['it', 'Italiano'], ['en', 'Inglese'], ['fr', 'Francese'], ['de', 'Tedesco'], ['es', 'Spagnolo'], ['pt', 'Portoghese']].map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Sito" help="Facoltativo: se vuoto si usa la pagina del podcast.">
          <Input type="url" placeholder="https://" {...f.text('link')} />
        </Field>
        <div className="grid content-start gap-1.5">
          <span className="text-sm font-semibold">Copertina</span>
          <span className="justify-self-start">
            <FilePick accept="image/*" onFiles={(x) => setPic(x[0])}>
              <Upload className="size-4" />
              {pic ? pic.name.slice(0, 24) : p?.art_updated_at ? "Cambia l'immagine" : "Scegli un'immagine"}
            </FilePick>
          </span>
          <span className="text-[13px] text-muted">Quadrata, almeno 1400 pixel per lato.</span>
        </div>
        <Field label="Da dove arrivano gli episodi" className="sm:col-span-2">
          <Select {...f.text('source')}>
            <option value="manual">Li carico io</option>
            <option value="playlist">Da una playlist: ogni brano è un episodio</option>
          </Select>
        </Field>
        {f.v.source === 'playlist' && (
          <Field label="Playlist" className="sm:col-span-2">
            <Select value={f.v.playlist_id ?? ''} onChange={(e) => f.set('playlist_id', Number(e.target.value) || null)}>
              <option value="">Scegli…</option>
              {pls.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </Select>
          </Field>
        )}
      </div>
      {f.v.source === 'playlist' && <Switch {...f.flag('auto_publish')} label="Pubblica subito i nuovi episodi" help="Altrimenti restano in bozza finché non li pubblichi." />}
      <Switch {...f.flag('is_enabled')} label="Visibile al pubblico" />
      <Switch {...f.flag('explicit')} label="Contenuti espliciti" />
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
      <Page title="Podcast non trovato">
        <span>
          <LinkButton to={s.link('podcast')} variant="primary">
            Torna ai podcast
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
                  Dalla mia musica
                </Button>
                <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setModal({ e: {} })}>
                  Nuovo episodio
                </Button>
              </>
            )}
            <Menu
              label="Altre azioni sul podcast"
              icon={<MoreVertical className="size-5" />}
              items={[
                { label: 'Modifica', icon: <Pencil />, onClick: () => setModal('edit') },
                {
                  label: 'Elimina',
                  icon: <Trash2 />,
                  danger: true,
                  onClick: async () => {
                    if (await confirm({ title: `Eliminare ${p.title}?`, body: 'Si cancellano tutti gli episodi e i loro file, e chi è abbonato non riceve più nulla. Non si può annullare.', action: 'Elimina il podcast', danger: true }))
                      await run('d', async () => {
                        await api.del(`${s.base}/podcasts/${id}`)
                        nav(s.link('podcast'))
                        again()
                      }, 'Podcast eliminato')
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
          <p className="max-w-[68ch] text-sm leading-relaxed whitespace-pre-line text-muted">{p.description || 'Manca una descrizione: aiuta chi non ti conosce a capire di cosa parli.'}</p>
          <div className="grid gap-1 text-sm">
            <span className="font-semibold">Feed RSS da inviare alle app di podcast</span>
            <CopyText text={`${location.origin}/${short}/podcast/${id}/feed`} label="Copia l'indirizzo del feed" />
          </div>
          <a href={`/${short}/podcast/${id}`} target="_blank" rel="noreferrer" className={btn('soft', true) + ' justify-self-start'}>
            <ExternalLink className="size-4" />
            Pagina del podcast
          </a>
        </div>
      </div>
      {!p.is_enabled && <Notice tone="amber">Il podcast è nascosto: la pagina e il feed non sono raggiungibili.</Notice>}
      <Panel flush title="Episodi">
        {!q.data ? (
          <Loading />
        ) : !q.data.length ? (
          <Empty title="Nessun episodio" icon={<PodIcon />}>
            {p.source === 'playlist' ? 'Aggiungi brani alla playlist collegata: diventeranno episodi.' : 'Crea il primo e carica il file audio.'}
          </Empty>
        ) : (
          <Table head={['Episodio', { label: 'Data', className: 'max-md:hidden' }, 'Durata', 'Stato', '']}>
            {q.data.map((e) => (
              <tr key={e.id} className="row-hover">
                <td>
                  <button className="text-left font-semibold hover:underline" onClick={() => setModal({ e })}>
                    {e.title}
                  </button>
                  {(e.season > 0 || e.number > 0) && (
                    <span className="block text-[13px] text-muted">
                      {e.season > 0 && `Stagione ${e.season}`}
                      {e.season > 0 && e.number > 0 && ', '}
                      {e.number > 0 && `episodio ${e.number}`}
                    </span>
                  )}
                </td>
                <td className="num whitespace-nowrap text-muted max-md:hidden">{dateTime(e.publish_at ?? e.created_at)}</td>
                <td className="num">{e.length ? clock(e.length) : '–'}</td>
                <td>{e.is_published ? <Tag tone="ok">Pubblicato</Tag> : !e.media_path && !e.media_id ? <Tag tone="amber">Manca l'audio</Tag> : <Tag>Programmato</Tag>}</td>
                <td className="text-right">
                  {can && (
                    <Menu
                      label={`Azioni per ${e.title}`}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: 'Modifica', icon: <Pencil />, onClick: () => setModal({ e }) },
                        {
                          label: 'Elimina',
                          icon: <Trash2 />,
                          danger: true,
                          onClick: async () => {
                            if (await confirm({ title: `Eliminare ${e.title}?`, body: e.media_id ? "Il brano resta nella tua musica." : "Si cancella anche il file audio. Non si può annullare.", action: 'Elimina', danger: true })) await run('d', () => api.del(`${s.base}/podcasts/${id}/episodes/${e.id}`).then(again), 'Episodio eliminato')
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
      {modal === 'pick' && <SongPicker title="Scegli i brani da pubblicare" onClose={() => setModal(null)} actions={[{ label: 'Pubblica', run: (m) => api.post(`${s.base}/podcasts/${id}/episodes/from-media`, { ids: [m.id] }).then(again) }]} />}
      {modal && typeof modal === 'object' && <EpisodeForm pod={id} e={modal.e} onClose={() => setModal(null)} again={again} />}
    </Page>
  )
}

const toLocal = (t: string | null | undefined) => {
  if (!t) return ''
  const d = new Date(t)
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
      title={e.id ? `Modifica ${e.title}` : 'Nuovo episodio'}
      action={e.id ? 'Salva' : 'Crea l’episodio'}
      onClose={onClose}
      onSubmit={async () => {
        const r = e.id ? await api.put(`${base}/${e.id}`, f.v) : await api.post(base, f.v)
        if (pic) await api.upload(`${base}/${r.id}/art`, pic).catch((x) => toast(x.message, 'error'))
        if (file) uploadFiles([{ file }], `${base}/${r.id}/audio`, again)
        again()
        onClose()
      }}
    >
      <Field label="Titolo">
        <Input autoFocus required {...f.text('title')} />
      </Field>
      <Field label="Descrizione">
        <Textarea rows={5} {...f.text('description')} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label="Stagione">
          <Input type="number" min={0} value={f.v.season || ''} onChange={(x) => f.set('season', Number(x.target.value))} />
        </Field>
        <Field label="Numero">
          <Input type="number" min={0} value={f.v.number || ''} onChange={(x) => f.set('number', Number(x.target.value))} />
        </Field>
        <Field label="Pubblica il" help="Vuoto: subito.">
          <Input type="datetime-local" value={toLocal(f.v.publish_at)} onChange={(x) => f.set('publish_at', x.target.value ? new Date(x.target.value).toISOString() : null)} />
        </Field>
      </div>
      {e.media_id ? (
        <Notice tone="neutral">L'audio è un brano della tua musica: {e.media_name}</Notice>
      ) : (
        <div className="flex flex-wrap items-center gap-3">
          <FilePick accept={AUDIO} onFiles={(x) => setFile(x[0])}>
            <Upload className="size-4" />
            {file ? file.name : e.media_path ? "Sostituisci l'audio" : "Scegli il file audio"}
          </FilePick>
          {!file && e.media_name && <span className="text-sm text-muted">{e.media_name}</span>}
        </div>
      )}
      <FilePick accept="image/*" onFiles={(x) => setPic(x[0])}>
        <Upload className="size-4" />
        {pic ? pic.name : 'Immagine dell’episodio (facoltativa)'}
      </FilePick>
      <Switch {...f.flag('explicit')} label="Contenuti espliciti" />
    </FormDialog>
  )
}
