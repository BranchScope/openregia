import { DndContext, KeyboardSensor, PointerSensor, closestCenter, useSensor, useSensors } from '@dnd-kit/core'
import { SortableContext, arrayMove, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarClock, Copy, Download, FileUp, Folder, FolderPlus, GripVertical, ListMusic, MoreVertical, Pencil, Plus, RotateCcw, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api } from '@/lib/api'
import { clock, plural, span } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Playlist, PlaylistSong } from '@/lib/types'
import { Art, Button, Dialog, Empty, ErrorBox, Field, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Notice, Page, Panel, SearchInput, Segmented, Switch, Table, Tag, confirm, cx, toast, useAction } from '@/ui'
import { mediaArt } from '@/ui/media-editor'
import { usePlaylists } from '@/ui/nastro'
import { PlaylistForm, whenText } from '@/ui/playlist-form'
import { slotText } from '@/ui/schedule-editor'
import { SongPicker } from '@/ui/song-picker'

const sourceText = (p: Playlist) => (p.source === 'group' ? `Scaletta di ${plural(p.members.length, 'blocco', 'blocchi')}` : p.source === 'remote' ? 'Da internet' : `${plural(p.num_songs, 'brano', 'brani')}, ${span(p.total_length)}`)

function usePlaylistActions() {
  const s = useStation()
  const qc = useQueryClient()
  const nav = useNavigate()
  const { run } = useAction()
  const again = () => {
    for (const k of ['playlists', 'playlist', 'calendar', 'health', 'queue']) void qc.invalidateQueries({ queryKey: [s.id, k] })
  }
  return {
    again,
    run,
    toggle: (p: Playlist, v: boolean) => run('t', () => api.put(`${s.base}/playlists/${p.id}`, { ...p, is_enabled: v }).then(again), v ? `${p.name} attiva` : `${p.name} spenta`),
    clone: (p: Playlist) => run('c', () => api.post(`${s.base}/playlists/${p.id}/clone`).then(again), 'Copia creata, ancora spenta'),
    restart: (p: Playlist) => run('r', () => api.post(`${s.base}/playlists/${p.id}/restart`).then(again), 'Il giro ricomincia da capo'),
    remove: async (p: Playlist) => {
      if (await confirm({ title: `Eliminare ${p.name}?`, body: 'I brani restano nella tua musica. Spariscono la playlist e le sue fasce nel palinsesto.', action: 'Elimina', danger: true }))
        await run('d', async () => {
          await api.del(`${s.base}/playlists/${p.id}`)
          again()
          nav(s.link('playlist'))
        }, 'Playlist eliminata')
    },
  }
}

export function PlaylistsPage() {
  const s = useStation()
  const nav = useNavigate()
  const q = usePlaylists()
  const a = usePlaylistActions()
  const [edit, setEdit] = useState<Partial<Playlist> | null>(null)
  const can = s.can('playlists')
  const rows = [...(q.data ?? [])].sort((x, y) => Number(y.is_enabled) - Number(x.is_enabled) || x.name.localeCompare(y.name))
  return (
    <Page
      title="Playlist"
      intro="Ogni playlist decide cosa suona e quando. Quelle in rotazione si alternano secondo il peso; quelle con una fascia oraria hanno la precedenza."
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
            Nuova playlist
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      <Panel flush>
        {q.isLoading ? (
          <Loading />
        ) : !rows.length ? (
          <Empty title="Nessuna playlist" icon={<ListMusic />}>
            Senza una playlist attiva la radio non sa cosa suonare. Creane una e aggiungi i brani.
          </Empty>
        ) : (
          <Table head={['Playlist', 'Quando', { label: 'Contenuto', className: 'max-md:hidden' }, 'Attiva', '']}>
            {rows.map((p) => (
              <tr key={p.id} className={cx('row-hover', !p.is_enabled && 'text-muted')}>
                <td>
                  <div className="flex items-center gap-3">
                    <span className={cx('h-9 w-1.5 shrink-0 rounded-full', !p.is_enabled && 'opacity-40')} style={{ background: p.color }} />
                    <div className="min-w-0">
                      <Link to={s.link(`playlist/${p.id}`)} className="font-semibold hover:underline">
                        {p.name}
                      </Link>
                      <div className="flex flex-wrap gap-1.5">
                        {p.is_jingle && <Tag>Jingle</Tag>}
                        {p.interrupt && <Tag>Interrompe</Tag>}
                        {p.type === 'default' && p.source !== 'remote' && !p.schedule.length && <span className="num text-[13px] text-muted">Peso {p.weight}</span>}
                      </div>
                    </div>
                  </div>
                </td>
                <td className="max-w-72">{whenText(p)}</td>
                <td className="num whitespace-nowrap max-md:hidden">{sourceText(p)}</td>
                <td>
                  <Switch label={<span className="sr-only">{p.name} attiva</span>} checked={p.is_enabled} disabled={!can} onChange={(v) => void a.toggle(p, v)} />
                </td>
                <td className="text-right">
                  {can && (
                    <Menu
                      label={`Azioni per ${p.name}`}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: 'Impostazioni', icon: <Pencil />, onClick: () => setEdit(p) },
                        { label: 'Duplica', icon: <Copy />, onClick: () => void a.clone(p) },
                        { label: 'Elimina', icon: <Trash2 />, danger: true, onClick: () => void a.remove(p) },
                      ]}
                    />
                  )}
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      {edit && <PlaylistForm p={edit} onClose={() => setEdit(null)} onSaved={(id) => !edit.id && nav(s.link(`playlist/${id}`))} />}
    </Page>
  )
}

export function PlaylistPage() {
  const s = useStation()
  const qc = useQueryClient()
  const id = Number(useParams().id)
  const all = usePlaylists()
  const p = all.data?.find((x) => x.id === id)
  const a = usePlaylistActions()
  const [view, setView] = useState<'ordine' | 'giro'>('ordine')
  const [text, setText] = useState('')
  const [sel, setSel] = useState<Set<number>>(new Set())
  const [modal, setModal] = useState<null | 'edit' | 'when' | 'add' | 'folder' | { missing: string[]; added: number }>(null)
  const key = [s.id, 'playlist', id, 'songs', view]
  const q = useQuery({ queryKey: key, enabled: p?.source === 'songs', queryFn: () => api.get<PlaylistSong[]>(`${s.base}/playlists/${id}/songs${view === 'giro' ? '?view=giro' : ''}`) })
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }), useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }))
  const can = s.can('playlists')
  if (all.data && !p)
    return (
      <Page title="Playlist non trovata">
        <span>
          <LinkButton to={s.link('playlist')} variant="primary">
            Torna alle playlist
          </LinkButton>
        </span>
      </Page>
    )
  if (!p) return <Loading rows={8} />
  const songs = q.data ?? []
  const t = text.toLowerCase()
  const shown = t ? songs.filter((x) => `${x.title} ${x.artist} ${x.album} ${x.path}`.toLowerCase().includes(t)) : songs
  const drag = can && view === 'ordine' && !t && p.order === 'sequential'
  const remove = (ids: number[]) =>
    a.run('rm', async () => {
      await api.post(`${s.base}/playlists/${id}/songs/remove`, { ids })
      setSel(new Set())
      a.again()
    }, plural(ids.length, 'brano tolto', 'brani tolti'))
  return (
    <Page
      title={p.name}
      intro={
        <>
          {whenText(p)}. {!p.is_enabled && <strong className="text-ink">Adesso è spenta.</strong>}
        </>
      }
      actions={
        can && (
          <>
            <Button icon={<CalendarClock className="size-4" />} onClick={() => setModal('when')}>
              Quando suona
            </Button>
            {p.source === 'songs' && (
              <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setModal('add')}>
                Aggiungi brani
              </Button>
            )}
            <Menu
              label="Altre azioni sulla playlist"
              icon={<MoreVertical className="size-5" />}
              items={[
                { label: 'Impostazioni', icon: <Pencil />, onClick: () => setModal('edit') },
                p.source === 'songs' && { label: 'Collega una cartella', icon: <FolderPlus />, onClick: () => setModal('folder') },
                p.source === 'songs' && { label: 'Ricomincia il giro', icon: <RotateCcw />, onClick: () => void a.restart(p) },
                p.source === 'songs' && { label: 'Esporta M3U', icon: <Download />, onClick: () => (location.href = `/api${s.base}/playlists/${id}/export?format=m3u`) },
                p.source === 'songs' && {
                  label: 'Importa M3U o PLS',
                  icon: <FileUp />,
                  onClick: () => {
                    const i = document.createElement('input')
                    i.type = 'file'
                    i.accept = '.m3u,.m3u8,.pls,.txt'
                    i.onchange = () =>
                      i.files?.[0] &&
                      void a.run('imp', async () => {
                        const r = await api.upload(`${s.base}/playlists/${id}/import`, await i.files![0].text())
                        a.again()
                        if (r.missing?.length) setModal({ missing: r.missing, added: r.added })
                        else toast(plural(r.added, 'brano aggiunto', 'brani aggiunti'))
                      })
                    i.click()
                  },
                },
                { label: 'Duplica', icon: <Copy />, onClick: () => void a.clone(p) },
                { label: 'Elimina', icon: <Trash2 />, danger: true, onClick: () => void a.remove(p) },
              ]}
            />
          </>
        )
      }
    >
      {p.schedule.length > 1 && (
        <ul className="grid gap-1 text-sm">
          {p.schedule.map((x, i) => (
            <li key={i}>{slotText(x)}</li>
          ))}
        </ul>
      )}
      {p.source === 'group' && (
        <Panel title="Scaletta">
          <ol className="grid gap-2">
            {p.members.map((m, i) => {
              const x = all.data!.find((y) => y.id === m.playlist_id)
              return (
                <li key={i} className="flex items-center gap-3 text-sm">
                  <span className="num w-6 text-muted">{i + 1}</span>
                  <span className="h-7 w-1.5 rounded-full" style={{ background: x?.color }} />
                  {plural(m.count, 'brano', 'brani')} da
                  <Link className="font-semibold hover:underline" to={s.link(`playlist/${m.playlist_id}`)}>
                    {x?.name}
                  </Link>
                </li>
              )
            })}
          </ol>
        </Panel>
      )}
      {p.source === 'remote' && (
        <Panel title="Indirizzo">
          <code className="font-sans text-sm break-all">{p.remote_url}</code>
        </Panel>
      )}
      {p.source === 'songs' && (
        <>
          {p.folders.length > 0 && (
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="text-muted">Si riempie da sola con:</span>
              {p.folders.map((f) => (
                <span key={f.id} className="flex items-center gap-1.5 rounded-ctl bg-sunken py-0.5 pr-0.5 pl-2.5">
                  <Folder className="size-4 text-brand" />
                  {f.path || 'Tutta la musica, tranne sigle e voci'}
                  {can && (
                    <IconButton
                      label={`Scollega ${f.path || 'tutta la musica'}`}
                      className="size-7"
                      onClick={async () => {
                        if (await confirm({ title: f.path ? `Scollegare ${f.path}?` : 'Smettere di aggiungere tutta la musica?', body: 'I brani arrivati così escono dalla playlist. I file restano dove sono.', action: 'Scollega' })) await a.run('uf', () => api.del(`${s.base}/playlists/${id}/folders/${f.id}`).then(a.again))
                      }}
                    >
                      <X className="size-3.5" />
                    </IconButton>
                  )}
                </span>
              ))}
            </div>
          )}
          <Panel flush>
            <div className="flex flex-wrap items-center gap-3 px-5 pt-4 pb-2">
              <SearchInput className="min-w-52 flex-1 sm:max-w-xs" value={text} onChange={setText} placeholder="Cerca nella playlist" />
              {p.order === 'shuffle' && (
                <Segmented
                  label="Vista"
                  value={view}
                  onChange={setView}
                  options={[
                    { value: 'ordine', label: 'Elenco' },
                    { value: 'giro', label: 'Giro in corso' },
                  ]}
                />
              )}
              {sel.size > 0 ? (
                <Button small variant="danger" onClick={() => void remove([...sel])}>
                  Togli {plural(sel.size, 'brano', 'brani')}
                </Button>
              ) : (
                <span className="num ml-auto text-sm text-muted">{sourceText(p)}</span>
              )}
            </div>
            {view === 'giro' && <p className="px-5 pb-2 text-[13px] text-muted">L'ordine con cui i brani escono in questo giro. Quelli già suonati sono in fondo e tornano quando il giro ricomincia.</p>}
            {q.isLoading ? (
              <Loading />
            ) : !songs.length ? (
              <Empty title="Playlist vuota" icon={<ListMusic />}>
                Aggiungi i brani uno a uno, oppure collega una cartella: quello che ci metti entra da solo.
              </Empty>
            ) : (
              <DndContext
                sensors={sensors}
                collisionDetection={closestCenter}
                onDragEnd={({ active, over }) => {
                  if (!over || active.id === over.id) return
                  const next = arrayMove(songs, songs.findIndex((x) => x.id === active.id), songs.findIndex((x) => x.id === over.id))
                  qc.setQueryData(key, next)
                  void a.run('o', () => api.put(`${s.base}/playlists/${id}/order`, next.map((x) => x.id)))
                }}
              >
                <SortableContext items={shown.map((x) => x.id)} strategy={verticalListSortingStrategy} disabled={!drag}>
                  <ul>
                    {shown.map((x, i) => (
                      <SongRow
                        key={x.id}
                        x={x}
                        n={i + 1}
                        drag={drag}
                        dim={view === 'giro' && !x.pending}
                        short={s.overview?.station.short_name ?? ''}
                        sel={sel.has(x.id)}
                        onSel={
                          can
                            ? () => {
                                const n = new Set(sel)
                                n.has(x.id) ? n.delete(x.id) : n.add(x.id)
                                setSel(n)
                              }
                            : undefined
                        }
                        remove={can ? () => void remove([x.id]) : undefined}
                      />
                    ))}
                  </ul>
                </SortableContext>
              </DndContext>
            )}
          </Panel>
          {p.order !== 'sequential' && songs.length > 1 && can && <Notice tone="neutral">Per decidere tu la sequenza, scegli «Nell'ordine che decido io» nelle impostazioni: potrai trascinare i brani.</Notice>}
        </>
      )}
      {(modal === 'edit' || modal === 'when') && <PlaylistForm p={p} tab={modal === 'when' ? 'quando' : 'cosa'} onClose={() => setModal(null)} />}
      {modal === 'add' && <SongPicker title={`Aggiungi a ${p.name}`} onClose={() => setModal(null)} actions={[{ label: 'Aggiungi', run: (m) => api.post(`${s.base}/playlists/${id}/songs`, { ids: [m.id] }).then(a.again) }]} />}
      {modal === 'folder' && <LinkFolder id={id} onClose={() => setModal(null)} again={a.again} />}
      {modal && typeof modal === 'object' && (
        <Dialog open size="sm" title="Importazione completata" onClose={() => setModal(null)}>
          <p className="text-sm">{plural(modal.added, 'brano aggiunto', 'brani aggiunti')}. Questi non li ho trovati nella tua musica, o il nome corrisponde a più file:</p>
          <ul className="mt-3 max-h-64 overflow-y-auto text-sm text-muted">
            {modal.missing.map((m, i) => (
              <li key={i}>{m}</li>
            ))}
          </ul>
        </Dialog>
      )}
    </Page>
  )
}

function SongRow({ x, n, drag, dim, short, sel, onSel, remove }: { x: PlaylistSong; n: number; drag: boolean; dim: boolean; short: string; sel: boolean; onSel?: () => void; remove?: () => void }) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id: x.id, disabled: !drag })
  return (
    <li ref={setNodeRef} style={{ transform: CSS.Translate.toString(transform), transition }} className={cx('flex items-center gap-3 border-b border-line/60 px-5 py-1.5 last:border-0', isDragging && 'relative z-10 bg-brand-soft', sel && 'bg-brand-soft/60', dim && 'opacity-50')}>
      {onSel && <input type="checkbox" aria-label={`Seleziona ${x.title}`} className="size-[17px] accent-(--c-brand)" checked={sel} onChange={onSel} />}
      {drag ? (
        <button type="button" className="cursor-grab touch-none text-muted" aria-label={`Sposta ${x.title}`} {...attributes} {...listeners}>
          <GripVertical className="size-4" />
        </button>
      ) : null}
      <span className="num w-8 text-right text-[13px] text-muted">{n}</span>
      <Art src={mediaArt(short, x)} className="size-9 rounded-[4px]" />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-semibold">{x.title || x.path.split('/').pop()}</p>
        <p className="truncate text-[13px] text-muted">{x.artist || 'Artista sconosciuto'}</p>
      </div>
      {x.from_folder && (
        <span title="Arriva da una cartella collegata">
          <Folder className="size-4 text-muted" />
        </span>
      )}
      <span className="num text-sm text-muted">{clock(x.length)}</span>
      {remove && (
        <IconButton label={`Togli ${x.title}`} onClick={remove}>
          <X className="size-4" />
        </IconButton>
      )}
    </li>
  )
}

function LinkFolder({ id, onClose, again }: { id: number; onClose: () => void; again: () => void }) {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'media', 'folders'], queryFn: () => api.get<string[]>(s.base + '/media/folders') })
  const all = 'Tutta la musica'
  const [path, setPath] = useState('')
  return (
    <FormDialog
      open
      size="sm"
      title="Collega una cartella"
      action="Collega"
      onClose={onClose}
      onSubmit={async () => {
        if (path !== all && !q.data?.includes(path)) throw new Error("Scegli una cartella dell'elenco")
        const r = await api.post(`${s.base}/playlists/${id}/folders`, { path: path === all ? '' : path })
        toast(`Cartella collegata, ${plural(r.added, 'brano aggiunto', 'brani aggiunti')}`)
        again()
        onClose()
      }}
    >
      <Field label="Cartella" help="I brani presenti e quelli che aggiungerai entrano da soli nella playlist. Con «Tutta la musica» restano fuori solo le sigle e le voci registrate.">
        <Input list="cartelle-pl" value={path} onChange={(e) => setPath(e.target.value)} autoFocus />
      </Field>
      <datalist id="cartelle-pl">
        <option value={all} />
        {q.data?.map((d) => (
          <option key={d} value={d} />
        ))}
      </datalist>
    </FormDialog>
  )
}
