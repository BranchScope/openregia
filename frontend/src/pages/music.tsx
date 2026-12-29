import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Folder, FolderInput, FolderPlus, HardDrive, ListMusic, ListPlus, MoreVertical, Music, Pause, Pencil, Play, RefreshCw, Tags, Trash2, Upload, Wand2, X, Download, FileUp } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { bytes, clock, date, songLabel, span } from '@/lib/format'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Browse, Folder as Dir, Media, Playlist } from '@/lib/types'
import { filesFromDrop, uploadFiles } from '@/lib/upload'
import { Art, Button, Checkbox, Choice, CopyText, Dialog, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, Loading, Menu, Notice, Page, Pager, Panel, SearchInput, Select, Tag, Textarea, btn, confirm, cx, toast, useAction, useForm } from '@/ui'
import { MediaEditor, mediaArt } from '@/ui/media-editor'
import { usePlaylists } from '@/ui/tape'
import { mediaTitle } from '@/ui/song-picker'

export const AUDIO = '.mp3,.flac,.wav,.ogg,.oga,.opus,.m4a,.m4b,.aac,.wma,.aif,.aiff,.mka,.webm,.mp4,audio/*'
const LIMIT = 100
const filters = [
  ['', t('All music')],
  ['no-playlist', t('Not in any playlist')],
  ['never-played', t('Never played')],
  ['duplicates', t('Duplicates')],
  ['no-artist', t('Without an artist')],
  ['no-cover', t('Without a cover')],
  ['errors', t('Unreadable files')],
] as const

interface Sel {
  ids: Set<number>
  dirs: Set<string>
}
const none = (): Sel => ({ ids: new Set(), dirs: new Set() })
type Modal = null | 'folder' | 'playlists' | 'move' | 'edit' | 'sftp' | 'csv' | { rename: string } | { media: number }

export function MusicPage() {
  const s = useStation()
  const qc = useQueryClient()
  const [sp, setSp] = useSearchParams()
  const p = { dir: sp.get('dir') ?? '', q: sp.get('q') ?? '', filter: sp.get('filter') ?? '', playlist: sp.get('playlist') ?? '', sort: sp.get('sort') ?? '', desc: sp.get('desc') ?? '', offset: Number(sp.get('offset') ?? 0) }
  const go = (o: Record<string, string | number>) => {
    const n = new URLSearchParams(sp)
    if (!('offset' in o)) n.delete('offset')
    for (const [k, v] of Object.entries(o)) v ? n.set(k, String(v)) : n.delete(k)
    setSp(n)
    setSel(none())
  }
  const bad = p.filter === 'errors'
  const list = useQuery({
    queryKey: [s.id, 'media', 'list', p],
    enabled: !bad,
    placeholderData: keepPreviousData,
    queryFn: () => api.get<Browse>(`${s.base}/media${qs({ dir: p.dir, q: p.q, filter: p.filter, playlist: p.playlist, sort: p.sort, desc: p.desc, limit: LIMIT, offset: p.offset })}`),
  })
  const pls = usePlaylists().data ?? []
  const [sel, setSel] = useState<Sel>(none())
  const [modal, setModal] = useState<Modal>(null)
  const { run } = useAction()
  const can = s.can('media')
  const again = () => {
    for (const k of ['media', 'playlists', 'playlist', 'health']) void qc.invalidateQueries({ queryKey: [s.id, k] })
  }
  const upload = (files: { file: File; dir: string }[]) => {
    const ok = files.filter((f) => !/^\.|^(thumbs\.db|desktop\.ini)$/i.test(f.file.name))
    if (!ok.length) return
    uploadFiles(
      ok.map((f) => ({ file: f.file, params: { dir: [p.dir, f.dir].filter(Boolean).join('/'), playlist: p.playlist } })),
      s.base + '/media/upload',
      again,
    )
  }
  const batch = async (body: object, ok?: string) => {
    const r = await api.post(s.base + '/media/batch', { ids: [...sel.ids], dirs: [...sel.dirs], ...body })
    if (r.failed?.length) toast(r.failed.slice(0, 3).join('\n'), 'error')
    else if (ok) toast(ok)
    again()
    return r
  }
  const b = list.data
  const flat = !!(p.q || p.filter || p.playlist)
  const count = sel.ids.size + sel.dirs.size
  const remove = async (x: Sel, what: string) => {
    if (await confirm({ title: t('Delete {what}?', { what }), body: t("The files are deleted from the library and removed from every playlist. This can't be undone."), action: t('Delete'), danger: true }))
      await run('delete', async () => {
        const r = await api.post(s.base + '/media/batch', { do: 'delete', ids: [...x.ids], dirs: [...x.dirs] })
        if (r.failed?.length) throw new Error(r.failed[0])
        setSel(none())
        again()
      }, t('Deleted'))
  }

  return (
    <Drop enabled={can && !bad} onDrop={upload} into={p.dir}>
      <Page
        wide
        title={t('Music')}
        actions={
          can && (
            <>
              <Button icon={<FolderPlus className="size-4" />} onClick={() => setModal('folder')}>
                {t('New folder')}
              </Button>
              <FilePick className={btn('primary')} accept={AUDIO} multiple onFiles={(f) => upload(f.map((file) => ({ file, dir: '' })))}>
                <Upload className="size-4" />
              {t('Upload tracks')}
            </FilePick>
              <Menu
                label={t('More music actions')}
                icon={<MoreVertical className="size-5" />}
                items={[
                  {
                    label: t('Rescan the library'),
                    icon: <RefreshCw />,
                    onClick: () =>
                      void run('scan', async () => {
                        const r = await api.post(s.base + '/media/rescan')
                        again()
                        toast(t('Found {found} files: {added} new, {removed} gone, {updated} updated', { found: r.found, added: r.added, removed: r.removed, updated: r.updated }))
                      }),
                  },
                  { label: t('Upload over SFTP'), icon: <HardDrive />, onClick: () => setModal('sftp') },
                  { label: t('Export track details (CSV)'), icon: <Download />, onClick: () => (location.href = `/api${s.base}/media/export`) },
                  { label: t('Import track details (CSV)'), icon: <FileUp />, onClick: () => setModal('csv') },
                ]}
              />
            </>
          )
        }
      >
        <div className="flex flex-wrap items-center gap-3">
          <SearchInput className="min-w-56 flex-1 sm:max-w-sm" value={p.q} onChange={(v) => go({ q: v })} placeholder={t('Search by title, artist, album')} />
          <Select aria-label={t('Show')} className="w-auto! min-w-44" value={p.filter} onChange={(e) => go({ filter: e.target.value })}>
            {filters.map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
          <Select aria-label={t('Playlist')} className="w-auto! min-w-40" value={p.playlist} disabled={bad} onChange={(e) => go({ playlist: e.target.value })}>
            <option value="">{t('All playlists')}</option>
            {pls
              .filter((x) => x.source === 'songs')
              .map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
          </Select>
          {b && !bad && (
            <span className="num ml-auto text-sm text-muted">
              {plural(b.total + b.dirs.reduce((a, d) => a + d.songs, 0), '{n} track', '{n} tracks')}, {span(b.length + b.dirs.reduce((a, d) => a + d.length, 0))}
            </span>
          )}
        </div>
        {!bad && (p.dir || !flat) && <Crumbs dir={p.dir} go={(d) => go({ dir: d })} />}
        {!!b?.pending && !bad && <Notice>{plural(b.pending, 'Measuring volume and silence of {n} track. You can keep working: it can already go on air.', 'Measuring volume and silence of {n} tracks. You can keep working: they can already go on air.')}</Notice>}
        {list.error && <ErrorBox error={list.error} retry={list.refetch} />}
        {bad ? (
          <Unreadable again={again} />
        ) : (
          <Panel flush>
            {!b ? (
              <Loading rows={10} />
            ) : !b.files.length && !b.dirs.length ? (
              flat ? (
                <Empty title={t('No tracks found')} icon={<Music />}>
                  {p.filter && !p.q ? t('No track matches this filter.') : t('Try other words or remove the filters.')}
                </Empty>
              ) : (
                <Empty title={p.dir ? t('Empty folder') : t('No tracks yet')} icon={<Music />}>
                  {t('Drag files or whole folders here from your computer: the structure is kept, and title, artist and cover are read from the files.')}
                </Empty>
              )
            ) : (
              <List b={b} p={p} go={go} sel={sel} setSel={setSel} can={can} flat={flat} open={setModal} remove={remove} />
            )}
            {b && <Pager total={b.total} limit={LIMIT} offset={p.offset} onChange={(o) => go({ offset: o })} />}
          </Panel>
        )}
        {b && b.quota > 0 && (
          <p className="num text-sm text-muted">
            {t('Space used: {used} of {total}', { used: bytes(b.used), total: bytes(b.quota) })}
          </p>
        )}
      </Page>

      {count > 0 && (
        <div className="sticky bottom-3 z-10 mx-4 flex w-fit max-w-[calc(100%-2rem)] flex-wrap items-center gap-1.5 rounded-panel bg-rail p-2 text-rail-ink shadow-2xl sm:mx-8">
          <span className="num px-3 text-sm font-bold">{plural(count, '{n} selected', '{n} selected')}</span>
          {s.can('playlists') && (
            <SelButton icon={<ListMusic />} onClick={() => setModal('playlists')}>
              {t('Playlists')}
            </SelButton>
          )}
          {s.can('broadcast') && sel.ids.size > 0 && (
            <SelButton icon={<ListPlus />} onClick={() => void run('q', () => batch({ do: 'queue', when: 'next' }, t('Queue right after this track')).then(() => setSel(none())))}>
              {t('Add to queue')}
            </SelButton>
          )}
          {can && (
            <>
              <SelButton icon={<FolderInput />} onClick={() => setModal('move')}>
                {t('Move')}
              </SelButton>
              {sel.ids.size > 0 && (
                <SelButton icon={<Tags />} onClick={() => setModal('edit')}>
                  {t('Edit details')}
                </SelButton>
              )}
              <SelButton icon={<Wand2 />} onClick={() => void run('an', () => batch({ do: 'analyze' }, t('Analysis started')))}>
                {t('Analyze again')}
              </SelButton>
              <SelButton icon={<Trash2 />} onClick={() => void remove(sel, plural(count, '{n} item', '{n} items'))}>
                {t('Delete')}
              </SelButton>
            </>
          )}
          <button type="button" aria-label={t('Clear the selection')} title={t('Clear the selection')} className="grid size-9 place-items-center rounded-ctl hover:bg-white/10" onClick={() => setSel(none())}>
            <X className="size-4" />
          </button>
        </div>
      )}

      {modal === 'folder' && <NameDialog title={t('New folder')} label={t('Name')} action={t('Create')} onClose={() => setModal(null)} onSave={(n) => api.post(s.base + '/media/folders', { path: p.dir ? `${p.dir}/${n}` : n }).then(again)} />}
      {modal && typeof modal === 'object' && 'rename' in modal && (
        <NameDialog title={t('Rename')} label={t('New name')} action={t('Rename')} value={modal.rename.split('/').pop()} onClose={() => setModal(null)} onSave={(n) => api.post(s.base + '/media/rename', { from: modal.rename, name: n }).then(again)} />
      )}
      {modal && typeof modal === 'object' && 'media' in modal && <MediaEditor id={modal.media} onClose={() => setModal(null)} />}
      {modal === 'playlists' && b && <PlaylistsDialog sel={sel} files={b.files} dirs={b.dirs} pls={pls} onClose={() => setModal(null)} batch={batch} done={() => setSel(none())} />}
      {modal === 'move' && <MoveDialog onClose={() => setModal(null)} onMove={(to) => batch({ do: 'move', to }, t('Moved')).then(() => setSel(none()))} />}
      {modal === 'edit' && <GroupEdit n={sel.ids.size} onClose={() => setModal(null)} onSave={(fields) => batch({ do: 'edit', fields }, t('Details updated'))} />}
      {modal === 'sftp' && <SftpDialog onClose={() => setModal(null)} />}
      {modal === 'csv' && <CsvDialog onClose={() => setModal(null)} again={again} />}
    </Drop>
  )
}
const SelButton = ({ icon, children, onClick }: { icon: React.ReactNode; children: React.ReactNode; onClick: () => void }) => (
  <button type="button" onClick={onClick} className="flex min-h-9 items-center gap-2 rounded-ctl px-3 text-sm font-semibold transition hover:bg-white/12 [&>svg]:size-4">
    {icon}
    {children}
  </button>
)

function Crumbs({ dir, go }: { dir: string; go: (d: string) => void }) {
  const parts = dir ? dir.split('/') : []
  return (
    <nav aria-label={t('Folder')} className="-my-2 flex flex-wrap items-center gap-1 text-sm">
      <button className={cx('rounded-ctl px-1.5 py-1 font-semibold', parts.length ? 'text-brand-ink hover:underline' : 'text-ink')} onClick={() => go('')}>
        {t('Library')}
      </button>
      {parts.map((x, i) => (
        <span key={i} className="flex items-center gap-1">
          <span className="text-muted">/</span>
          <button className={cx('rounded-ctl px-1.5 py-1 font-semibold', i < parts.length - 1 ? 'text-brand-ink hover:underline' : 'text-ink')} onClick={() => go(parts.slice(0, i + 1).join('/'))}>
            {x}
          </button>
        </span>
      ))}
    </nav>
  )
}

function Drop({ enabled, onDrop, into, children }: { enabled: boolean; into: string; onDrop: (f: { file: File; dir: string }[]) => void; children: React.ReactNode }) {
  const [over, setOver] = useState(false)
  const n = useRef(0)
  const files = (e: React.DragEvent) => enabled && [...e.dataTransfer.types].includes('Files')
  return (
    <div
      className="relative min-h-[70dvh]"
      onDragEnter={(e) => files(e) && (n.current++, setOver(true))}
      onDragLeave={(e) => files(e) && --n.current <= 0 && ((n.current = 0), setOver(false))}
      onDragOver={(e) => files(e) && e.preventDefault()}
      onDrop={(e) => {
        if (!files(e)) return
        e.preventDefault()
        n.current = 0
        setOver(false)
        void filesFromDrop(e.dataTransfer).then(onDrop)
      }}
    >
      {children}
      {over && (
        <div className="pointer-events-none absolute inset-3 z-20 grid place-items-center rounded-panel border-2 border-dashed border-brand bg-brand-soft/90">
          <p className="wide text-xl font-bold">{into ? t('Drop to upload to {folder}', { folder: into }) : t('Drop to upload to the library')}</p>
        </div>
      )}
    </div>
  )
}

const heads = [
  ['title', t('Track'), ''],
  ['album', t('Album'), 'max-xl:hidden'],
  ['', t('Playlists'), 'max-lg:hidden'],
  ['uploaded_at', t('Uploaded'), 'max-xl:hidden'],
  ['length', t('Length'), 'text-right'],
] as const
function List({ b, p, go, sel, setSel, can, flat, open, remove }: { b: Browse; p: { sort: string; desc: string }; go: (o: Record<string, string>) => void; sel: Sel; setSel: (s: Sel) => void; can: boolean; flat: boolean; open: (m: Modal) => void; remove: (s: Sel, w: string) => void }) {
  const s = useStation()
  const pv = usePreview()
  const { run } = useAction()
  const short = s.overview?.station.short_name ?? ''
  const last = useRef<number | null>(null)
  const all = b.files.length + b.dirs.length
  const n = sel.ids.size + sel.dirs.size
  const pick = (i: number, shift: boolean) => {
    const ids = new Set(sel.ids)
    const id = b.files[i].id
    if (shift && last.current != null) {
      const [x, y] = [Math.min(last.current, i), Math.max(last.current, i)]
      for (let k = x; k <= y; k++) ids.add(b.files[k].id)
    } else if (ids.has(id)) ids.delete(id)
    else ids.add(id)
    last.current = i
    setSel({ ...sel, ids })
  }
  const queue = (m: Media, when: string, ok: string) => run('q', () => api.post(`${s.base}/media/${m.id}/queue?when=${when}`), ok)
  return (
    <div className="overflow-x-auto">
      <table className="w-full border-collapse text-left text-sm [&_td]:px-3 [&_td]:py-1.5 [&_th]:px-3 [&_th]:py-2.5">
        <thead>
          <tr className="border-b border-line text-[13px] text-muted">
            <th className="w-10 pl-5!">
              <Checkbox label={<span className="sr-only">{t('Select all')}</span>} checked={n > 0 && n === all} mixed={n > 0 && n < all} onChange={(v) => setSel(v ? { ids: new Set(b.files.map((f) => f.id)), dirs: new Set(b.dirs.map((d) => d.path)) } : none())} />
            </th>
            <th className="w-10" />
            {heads.map(([k, l, c]) => (
              <th key={l} className={cx('font-semibold whitespace-nowrap', c)}>
                {k ? (
                  <button className="inline-flex items-center gap-1 hover:text-ink" onClick={() => go({ sort: k, desc: p.sort === k && !p.desc ? '1' : '' })}>
                    {l}
                    {p.sort === k && (p.desc ? <ArrowDown className="size-3.5" /> : <ArrowUp className="size-3.5" />)}
                  </button>
                ) : (
                  l
                )}
              </th>
            ))}
            <th className="w-12" />
          </tr>
        </thead>
        <tbody>
          {b.dirs.map((d) => (
            <tr key={d.path} className="row-hover border-b border-line/60">
              <td className="pl-5!">
                <Checkbox
                  label={<span className="sr-only">{t('Select the folder {name}', { name: d.name })}</span>}
                  checked={sel.dirs.has(d.path)}
                  onChange={(v) => {
                    const x = new Set(sel.dirs)
                    v ? x.add(d.path) : x.delete(d.path)
                    setSel({ ...sel, dirs: x })
                  }}
                />
              </td>
              <td>
                <Folder className="mx-auto size-5 text-brand-ink" />
              </td>
              <td className="py-3!">
                <button className="font-semibold hover:underline" onClick={() => go({ dir: d.path })}>
                  {d.name}
                </button>
                <span className="num ml-2 text-[13px] text-muted">{plural(d.songs, '{n} track', '{n} tracks')}</span>
              </td>
              <td className="max-xl:hidden" />
              <td className="max-lg:hidden">
                <Chips folder refs={d.playlists} title={t('Linked: new tracks are added automatically')} />
              </td>
              <td className="max-xl:hidden" />
              <td className="num text-right text-muted">{clock(d.length)}</td>
              <td>
                {can && (
                  <Menu
                    label={t('Actions for {name}', { name: d.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('Add to a playlist'), icon: <ListMusic />, onClick: () => (setSel({ ids: new Set(), dirs: new Set([d.path]) }), open('playlists')) },
                      { label: t('Rename'), icon: <Pencil />, onClick: () => open({ rename: d.path }) },
                      { label: t('Delete'), icon: <Trash2 />, danger: true, onClick: () => remove({ ids: new Set(), dirs: new Set([d.path]) }, t('the folder {name} with {count}', { name: d.name, count: plural(d.songs, '{n} track', '{n} tracks') })) },
                    ]}
                  />
                )}
              </td>
            </tr>
          ))}
          {b.files.map((m, i) => {
            const src = `/api${s.base}/media/${m.id}/audio`
            const on = pv.is(src)
            return (
              <tr key={m.id} className={cx('border-b border-line/60 last:border-0', sel.ids.has(m.id) ? 'bg-brand-soft/60' : 'row-hover')}>
                <td className="pl-5!" onClickCapture={(e) => e.shiftKey && (e.preventDefault(), e.stopPropagation(), pick(i, true))}>
                  <Checkbox label={<span className="sr-only">{t('Select {name}', { name: mediaTitle(m) })}</span>} checked={sel.ids.has(m.id)} onChange={() => pick(i, false)} />
                </td>
                <td className="px-0!">
                  <button type="button" aria-label={on ? t('Pause') : t('Listen to {title}', { title: mediaTitle(m) })} className="group relative block size-10 overflow-hidden rounded-[4px]" onClick={() => preview.toggle({ src, title: songLabel({ title: mediaTitle(m), artist: m.artist }) })}>
                    <Art src={mediaArt(short, m)} className="size-10" />
                    <span className={cx('absolute inset-0 grid place-items-center bg-black/55 text-white transition', on ? 'opacity-100' : 'opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100')}>{on ? <Pause className="size-4" /> : <Play className="size-4" />}</span>
                  </button>
                </td>
                <td className="max-w-80 min-w-44">
                  <button className="block max-w-full truncate text-left font-semibold hover:underline" onClick={() => open({ media: m.id })}>
                    {mediaTitle(m)}
                  </button>
                  <span className="block truncate text-[13px] text-muted">
                    {m.artist || t('Unknown artist')}
                    {flat && m.path.includes('/') && <span className="narrow"> in {m.path.slice(0, m.path.lastIndexOf('/'))}</span>}
                  </span>
                </td>
                <td className="max-w-48 truncate text-muted max-xl:hidden">{m.album}</td>
                <td className="max-lg:hidden">
                  <Chips refs={m.playlists} />
                </td>
                <td className="num whitespace-nowrap text-muted max-xl:hidden">{date(m.uploaded_at)}</td>
                <td className="num text-right text-muted">{clock(m.length)}</td>
                <td>
                  <Menu
                    label={t('Actions for {title}', { title: mediaTitle(m) })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('Open details'), icon: <Pencil />, onClick: () => open({ media: m.id }) },
                      s.can('broadcast') && { label: t('Play it now'), icon: <Play />, onClick: () => void queue(m, 'now', t('On air in a moment')) },
                      s.can('broadcast') && { label: t('After this track'), icon: <ListPlus />, onClick: () => void queue(m, 'next', t("It'll be next")) },
                      can && { label: t('Rename the file'), icon: <Tags />, onClick: () => open({ rename: m.path }) },
                      can && { label: t('Download'), icon: <Download />, onClick: () => (location.href = src + '?download=1') },
                      can && { label: t('Delete'), icon: <Trash2 />, danger: true, onClick: () => remove({ ids: new Set([m.id]), dirs: new Set() }, mediaTitle(m)) },
                    ]}
                  />
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
const Chips = ({ refs, title, folder }: { refs: { id: number; name: string }[]; title?: string; folder?: boolean }) =>
  refs?.length ? (
    <span className="flex flex-wrap gap-1" title={title}>
      {refs.slice(0, 3).map((r) => (
        <Tag key={r.id}>{r.name}</Tag>
      ))}
      {refs.length > 3 && <Tag title={refs.map((r) => r.name).join(', ')}>+{refs.length - 3}</Tag>}
    </span>
  ) : folder ? null : (
    <span className="text-[13px] text-muted">{t('none')}</span>
  )

function Unreadable({ again }: { again: () => void }) {
  const s = useStation()
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'media', 'errors'], queryFn: () => api.get<{ id: number; path: string; error: string }[]>(s.base + '/media/errors') })
  return (
    <Panel flush>
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Empty title={t('Every file is readable')} icon={<Music />}>
          {t("If an uploaded file weren't valid audio you'd find it here, with the reason.")}
        </Empty>
      ) : (
        <ul className="px-5">
          {q.data.map((e) => (
            <li key={e.id} className="flex items-center gap-4 border-b border-line/60 py-3 last:border-0">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-semibold">{e.path}</p>
                <p className="text-[13px] text-muted">{e.error}</p>
              </div>
              {s.can('media') && (
                <Button small variant="danger" onClick={() => void run('d', () => api.post(s.base + '/media/batch', { do: 'delete', dirs: [e.path] }).then(again), t('File deleted'))}>
                  {t('Delete')}
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}

export function NameDialog({ title, label, action, value = '', help, onSave, onClose }: { title: string; label: string; action: string; value?: string; help?: string; onSave: (v: string) => Promise<unknown>; onClose: () => void }) {
  const [v, setV] = useState(value)
  return (
    <FormDialog open size="sm" title={title} action={action} onClose={onClose} onSubmit={() => onSave(v.trim()).then(onClose)}>
      <Field label={label} help={help}>
        <Input autoFocus required value={v} onChange={(e) => setV(e.target.value)} onFocus={(e) => e.target.setSelectionRange(0, v.replace(/\.[^.]+$/, '').length)} />
      </Field>
    </FormDialog>
  )
}

function PlaylistsDialog({ sel, files, dirs, pls, onClose, batch, done }: { sel: Sel; files: Media[]; dirs: Dir[]; pls: Playlist[]; onClose: () => void; batch: (o: object, ok?: string) => Promise<any>; done: () => void }) {
  const s = useStation()
  const songs = files.filter((f) => sel.ids.has(f.id))
  const own = pls.filter((p) => p.source === 'songs')
  // Starting state: how many playlists already contain the selection.
  const start = useMemo(() => new Map(own.map((p) => [p.id, songs.filter((m) => m.playlists.some((x) => x.id === p.id)).length])), []) // eslint-disable-line
  const [want, setWant] = useState<Record<number, boolean>>({})
  const [name, setName] = useState('')
  const [mode, setMode] = useState<'now' | 'link'>('link')
  const folders = [...sel.dirs]
  const link = folders.length > 0 && !sel.ids.size
  return (
    <FormDialog
      open
      title={t('Playlists for {count}', { count: plural(sel.ids.size + folders.length, '{n} item', '{n} items') })}
      onClose={onClose}
      onSubmit={async () => {
        const add = Object.entries(want).flatMap(([k, v]) => (v ? [Number(k)] : []))
        const rm = Object.entries(want).flatMap(([k, v]) => (v ? [] : [Number(k)]))
        if (link && mode === 'link') {
          if (name) add.push((await api.post(s.base + '/playlists', { name })).id)
          for (const id of add) for (const path of folders) await api.post(`${s.base}/playlists/${id}/folders`, { path }).catch((e) => toast(`${e.message}`, 'error'))
          await batch({ do: 'playlists', ids: [], dirs: [] }, t('Folder linked'))
        } else {
          const n = await batch({ do: 'playlists', add, remove: rm, new: name })
          if (add.length + rm.length || name) toast(t('Playlists updated ({count})', { count: plural(n.done, '{n} change', '{n} changes') }))
        }
        done()
        onClose()
      }}
    >
      {link && (
        <Choice
          value={mode}
          onChange={setMode}
          options={[
            { value: 'link', label: dirs.length && folders.length === 1 ? t('Link the folder') : t('Link the folders'), help: t('Tracks you add later join the playlist automatically too.') },
            { value: 'now', label: t('Only add the tracks that are there now') },
          ]}
        />
      )}
      <ul className="grid gap-2.5">
        {own.map((p) => {
          const n = start.get(p.id) ?? 0
          const v = want[p.id]
          return (
            <li key={p.id}>
              <Checkbox
                checked={v ?? (n > 0 && n === songs.length && songs.length > 0)}
                mixed={v === undefined && n > 0 && n < songs.length}
                onChange={(x) => setWant({ ...want, [p.id]: x })}
                label={
                  <span className="flex items-center gap-2">
                    <span className="size-3 rounded-full" style={{ background: p.color }} />
                    {p.name}
                    {v === undefined && n > 0 && n < songs.length && (
                      <span className="text-[13px] text-muted">
                        ({t('{n} of {total}', { n, total: songs.length })})
                      </span>
                    )}
                  </span>
                }
              />
            </li>
          )
        })}
      </ul>
      <Field label={t('Or in a new playlist')}>
        <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t('Name of the new playlist')} />
      </Field>
    </FormDialog>
  )
}

function MoveDialog({ onClose, onMove }: { onClose: () => void; onMove: (to: string) => Promise<unknown> }) {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'media', 'folders'], queryFn: () => api.get<string[]>(s.base + '/media/folders') })
  const [to, setTo] = useState('')
  return (
    <FormDialog open size="sm" title={t('Move')} action={t('Move here')} onClose={onClose} onSubmit={() => onMove(to).then(onClose)}>
      <Field label={t('Destination folder')} help={t('Choose one, or type a new name and it will be created. Empty means the top of the library.')}>
        <Input list="folders" value={to} onChange={(e) => setTo(e.target.value)} autoFocus placeholder={t('Library')} />
      </Field>
      <datalist id="folders">
        {q.data?.map((d) => (
          <option key={d} value={d} />
        ))}
      </datalist>
    </FormDialog>
  )
}

function GroupEdit({ n, onClose, onSave }: { n: number; onClose: () => void; onSave: (f: Record<string, string>) => Promise<unknown> }) {
  const f = useForm<Record<string, string>>({})
  const names = { artist: t('Artist'), album: t('Album'), genre: t('Genre'), year: t('Year'), label: t('Label'), composer: t('Composer') }
  return (
    <FormDialog open title={t('Edit {count}', { count: plural(n, '{n} track', '{n} tracks') })} onClose={onClose} onSubmit={() => onSave(Object.fromEntries(Object.entries(f.v).filter(([, v]) => v.trim()))).then(onClose)}>
      <p className="text-sm text-muted">{t('Only fill in what should be the same for all: empty fields stay as they are.')}</p>
      <div className="grid gap-4 sm:grid-cols-2">
        {Object.entries(names).map(([k, l]) => (
          <Field key={k} label={l}>
            <Input {...f.text(k)} />
          </Field>
        ))}
      </div>
    </FormDialog>
  )
}

function CsvDialog({ onClose, again }: { onClose: () => void; again: () => void }) {
  const s = useStation()
  const [file, setFile] = useState<File | null>(null)
  const [empty, setEmpty] = useState(false)
  const [res, setRes] = useState<{ updated: number; same: number; missing: string[] } | null>(null)
  if (res)
    return (
      <Dialog open size="sm" title={t('Import finished')} onClose={onClose}>
        <p className="text-sm">
          {plural(res.updated, '{n} track updated', '{n} tracks updated')}, {t('{n} already the same.', { n: res.same })}
        </p>
        {!!res.missing?.length && (
          <div className="mt-3 text-sm">
            <p className="font-semibold">{t('Not found in the library:')}</p>
            <ul className="mt-1 max-h-48 overflow-y-auto text-muted">
              {res.missing.map((m) => (
                <li key={m}>{m}</li>
              ))}
            </ul>
          </div>
        )}
      </Dialog>
    )
  return (
    <FormDialog
      open
      size="sm"
      title={t('Import track details from CSV')}
      action={t('Import')}
      onClose={onClose}
      onSubmit={async () => {
        if (!file) throw new Error(t('Choose the CSV file'))
        setRes(await api.upload(`${s.base}/media/import${empty ? '?empty=1' : ''}`, file))
        again()
      }}
    >
      <p className="text-sm leading-relaxed text-muted">{t('The easiest way to fix many titles: export the details, edit them in a spreadsheet and upload them here. Tracks are matched by the “id” or “path” column.')}</p>
      <FilePick accept=".csv,text/csv" onFiles={(f) => setFile(f[0])}>
        <FileUp className="size-4" />
        {file ? file.name : t('Choose the CSV file')}
      </FilePick>
      <Checkbox checked={empty} onChange={setEmpty} label={t('Empty cells clear the value')} />
    </FormDialog>
  )
}

interface SftpUser {
  id: number
  username: string
  public_keys: string
}
function SftpDialog({ onClose }: { onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'sftp'], queryFn: () => api.get<SftpUser[]>(s.base + '/sftp-users') })
  const cn = useQuery({ queryKey: [s.id, 'connection'], queryFn: () => api.get<{ sftp_port: number }>(s.base + '/connection') })
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'sftp'] })
  const [edit, setEdit] = useState<Partial<SftpUser> | null>(null)
  return (
    <>
      <Dialog open onClose={onClose} title={t('Upload over SFTP')}>
        <div className="grid gap-5">
          <p className="text-sm leading-relaxed text-muted">{t('For large libraries, a program such as FileZilla or WinSCP is handy. Uploaded tracks show up here automatically.')}</p>
          <dl className="grid gap-2 text-sm [&>div]:flex [&>div]:items-center [&>div]:gap-3 [&_dt]:w-20 [&_dt]:text-muted">
            <div>
              <dt>{t('Address')}</dt>
              <dd>
                <CopyText text={`sftp://${location.hostname}:${cn.data?.sftp_port ?? ''}`} />
              </dd>
            </div>
          </dl>
          <ul>
            {q.data?.map((u) => (
              <li key={u.id} className="flex items-center gap-3 border-b border-line/60 py-2">
                <span className="flex-1 text-sm font-semibold">{u.username}</span>
                <IconButton label={t('Edit {username}', { username: u.username })} onClick={() => setEdit(u)}>
                  <Pencil className="size-4" />
                </IconButton>
                <IconButton label={t('Delete {username}', { username: u.username })} onClick={() => void run('d', () => api.del(`${s.base}/sftp-users/${u.id}`).then(again), t('Access deleted'))}>
                  <Trash2 className="size-4" />
                </IconButton>
              </li>
            ))}
          </ul>
          <Button className="justify-self-start" onClick={() => setEdit({})}>
            {t('New access')}
          </Button>
        </div>
      </Dialog>
      {edit && <SftpEdit u={edit} onClose={() => setEdit(null)} again={again} />}
    </>
  )
}
function SftpEdit({ u, onClose, again }: { u: Partial<SftpUser>; onClose: () => void; again: () => void }) {
  const s = useStation()
  const f = useForm({ username: u.username ?? '', password: '', public_keys: u.public_keys ?? '' })
  return (
    <FormDialog open size="sm" title={u.id ? t('Access {username}', { username: u.username }) : t('New SFTP access')} onClose={onClose} onSubmit={() => (u.id ? api.put(`${s.base}/sftp-users/${u.id}`, f.v) : api.post(`${s.base}/sftp-users`, f.v)).then(again).then(onClose)}>
      <Field label={t('Username')}>
        <Input required autoFocus autoComplete="off" {...f.text('username')} />
      </Field>
      <Field label={t('Password')} help={u.id ? t('Leave it empty to keep the current one.') : t('At least 8 characters, or use an SSH key below.')}>
        <Input type="password" autoComplete="new-password" {...f.text('password')} />
      </Field>
      <Field label={t('Public SSH keys')} help={t('One per line, optional.')}>
        <Textarea {...f.text('public_keys')} />
      </Field>
    </FormDialog>
  )
}
