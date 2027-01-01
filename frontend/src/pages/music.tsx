import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { Search, BookSearch, ScanSearch, ArrowDown, ArrowUp, CopyCheck, Folder, FolderInput, FolderPlus, HardDrive, ListMusic, ListPlus, MoreVertical, Music, Pause, Pencil, Play, RefreshCw, Tags, Trash2, Upload, Wand2, X, Download, FileUp, MicVocal } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { bytes, clock, date, songLabel, span } from '@/lib/format'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Browse, Folder as Dir, Media, Playlist } from '@/lib/types'
import { AUDIO, filesFromDrop, uploadFiles } from '@/lib/upload'
import { Album, Art, Button, Checkbox, Choice, CopyText, Dialog, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Notice, Page, Pager, Panel, SearchInput, Select, Tag, Textarea, btn, confirm, cx, toast, useAction, useForm } from '@/ui'
import { MediaEditor, mediaArt } from '@/ui/media-editor'
import { usePlaylists } from '@/ui/tape'
import { mediaTitle } from '@/ui/song-picker'
import { FAULTS } from '@/ui/xray'
import type { Kind } from '@/ui/xray'
import { DuplicatesTabs } from './doubles'

export { AUDIO }
const LIMIT = 100
const filters = [
  ['', t('all_music')],
  ['no-playlist', t('not_in_any_playlist')],
  ['never-played', t('never_played')],
  ['duplicates', t('same_title_and_artist')],
  ['no-artist', t('without_an_artist')],
  ['no-cover', t('without_a_cover')],
  ['faulty', t('files_with_something_wrong')],
  ['errors', t('unreadable_files')],
] as const

interface Sel {
  ids: Set<number>
  dirs: Set<string>
}
const none = (): Sel => ({ ids: new Set(), dirs: new Set() })
const touch = matchMedia('(pointer: coarse)').matches
type Modal = null | 'folder' | { playlists: Sel } | 'move' | 'edit' | 'sftp' | 'csv' | { rename: string } | { media: number }

export function MusicPage() {
  const s = useStation()
  const qc = useQueryClient()
  const [sp, setSp] = useSearchParams()
  const open = useNavigate()
  const p = { dir: sp.get('dir') ?? '', q: sp.get('q') ?? '', filter: sp.get('filter') ?? '', playlist: sp.get('playlist') ?? '', sort: sp.get('sort') ?? '', desc: sp.get('desc') ?? '', offset: Number(sp.get('offset') ?? 0) }
  const go = (o: Record<string, string | number>) => {
    const n = new URLSearchParams(sp)
    if (!('offset' in o)) n.delete('offset')
    for (const [k, v] of Object.entries(o)) v ? n.set(k, String(v)) : n.delete(k)
    setSp(n, { replace: 'q' in o }) // "Back" goes to the page before, not through the words one letter at a time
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
  const batch = async (body: object, ok?: string, of = sel) => {
    const r = await api.post(s.base + '/media/batch', { ids: [...of.ids], dirs: [...of.dirs], ...body })
    if (r.failed?.length) toast(r.failed.slice(0, 3).join('\n'), 'error')
    else if (ok) toast(ok)
    again()
    return r
  }
  const b = list.data
  const flat = !!(p.q || p.filter || p.playlist)
  const count = sel.ids.size + sel.dirs.size
  const bare = !!b && !flat && !p.dir && !b.files.length && !b.dirs.length // the first day: nothing to search in
  const alone = pls.find((x) => x.is_enabled && x.folders.some((f) => !f.path)) // it takes whatever is uploaded
  const pick = (
    <FilePick className={btn('primary')} accept={AUDIO} multiple onFiles={(f) => upload(f.map((file) => ({ file, dir: '' })))}>
      <Upload className="size-4" />
      {t('upload_tracks')}
    </FilePick>
  )
  const remove = async (x: Sel, what: string) => {
    if (await confirm({ title: t('delete_what', { what }), body: t('the_files_are_deleted'), action: t('delete'), danger: true }))
      await run('delete', async () => {
        const r = await api.post(s.base + '/media/batch', { do: 'delete', ids: [...x.ids], dirs: [...x.dirs] })
        if (r.failed?.length) throw new Error(r.failed[0])
        setSel(none())
        again()
      }, t('deleted'))
  }

  return (
    <Drop enabled={can && !bad} onDrop={upload} into={p.dir}>
      <Page
        wide
        title={t('music')}
        actions={
          can && (
            <>
              <LinkButton to={s.link('music/find')} icon={<Search className="size-4" />}>
                {t('find_music')}
              </LinkButton>
              {pick}
              <Menu
                label={t('more_music_actions')}
                icon={<MoreVertical className="size-5" />}
                items={[
                  { label: t('new_folder'), icon: <FolderPlus />, onClick: () => setModal('folder') },
                  { label: t('find_doubles'), icon: <CopyCheck />, onClick: () => void open(s.link('music/doubles')) },
                  { label: t('xray_of_your_files'), icon: <ScanSearch />, onClick: () => void open(s.link('music/xray')) },
                  { label: t('missing_details'), icon: <BookSearch />, onClick: () => void open(s.link('music/missing')) },
                  { label: t('where_the_singing_starts'), icon: <MicVocal />, onClick: () => void open(s.link('music/singing')) },
                  {
                    label: t('rescan_the_library'),
                    icon: <RefreshCw />,
                    onClick: () =>
                      void run('scan', async () => {
                        const r = await api.post(s.base + '/media/rescan')
                        again()
                        toast(t('found_found_files_added_new_removed', { found: r.found, added: r.added, removed: r.removed, updated: r.updated }))
                      }),
                  },
                  { label: t('upload_over_sftp'), icon: <HardDrive />, onClick: () => setModal('sftp') },
                  { label: t('export_track_details_csv'), icon: <Download />, onClick: () => (location.href = `/api${s.base}/media/export`) },
                  { label: t('import_track_details_csv'), icon: <FileUp />, onClick: () => setModal('csv') },
                ]}
              />
            </>
          )
        }
      >
        {p.filter === 'duplicates' && can && <DuplicatesTabs value="title" />}
        <div className={cx('flex flex-wrap items-center gap-3', bare && 'hidden')}>
          <SearchInput className="min-w-56 flex-1 sm:max-w-sm" value={p.q} onChange={(v) => go({ q: v })} placeholder={t('search_by_title_artist_album')} />
          <Select aria-label={t('show')} className="w-auto! min-w-44" value={p.filter} onChange={(e) => go({ filter: e.target.value })}>
            {filters.map(([k, l]) => (
              <option key={k} value={k}>
                {l}
              </option>
            ))}
          </Select>
          <Select aria-label={t('playlist')} className="w-auto! min-w-40" value={p.playlist} disabled={bad} onChange={(e) => go({ playlist: e.target.value })}>
            <option value="">{t('all_playlists')}</option>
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
              {plural(b.total + b.dirs.reduce((a, d) => a + d.songs, 0), 'n_tracks')}, {span(b.length + b.dirs.reduce((a, d) => a + d.length, 0))}
            </span>
          )}
        </div>
        {!bad && !bare && (p.dir || !flat) && (
          <div className="-my-1 flex flex-wrap items-center justify-between gap-2">
            <Crumbs dir={p.dir} go={(d) => go({ dir: d })} />
            {can && (
              <Button small variant="plain" icon={<FolderPlus className="size-4" />} onClick={() => setModal('folder')}>
                {t('new_folder')}
              </Button>
            )}
          </div>
        )}
        {p.filter === 'duplicates' && can && <p className="max-w-[70ch] text-sm text-muted">{t('same_title_explained')}</p>}
        {!!b?.pending && !bad && <Notice>{plural(b.pending, 'measuring_volume_and_silence_of_n')}</Notice>}
        {list.error && <ErrorBox error={list.error} retry={list.refetch} />}
        {bad ? (
          <Unreadable again={again} />
        ) : (
          <Panel flush>
            {!b ? (
              <Loading rows={10} />
            ) : !b.files.length && !b.dirs.length ? (
              flat ? (
                <Empty title={t('no_tracks_found')} icon={<Music />}>
                  {p.filter && !p.q ? t('no_track_matches_this_filter') : t('try_other_words_or_remove')}
                </Empty>
              ) : (
                <Empty title={p.dir ? t('empty_folder') : t('no_tracks_yet')} icon={<Music />} action={can && pick}>
                  {can && (touch ? t('choose_the_files_on_this_device') : t('drag_files_or_whole_folders_here'))}
                  {can && alone && <p className="mt-2">{t('what_you_upload_goes_on_air', { name: alone.name })}</p>}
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
            {t('space_used_used_of_total', { used: bytes(b.used), total: bytes(b.quota) })}
          </p>
        )}
      </Page>

      {count > 0 && (
        <div className="sticky bottom-3 z-10 mx-4 flex w-fit max-w-[calc(100%-2rem)] flex-wrap items-center gap-1.5 rounded-panel bg-rail p-2 text-rail-ink shadow-2xl sm:mx-8">
          <span className="num px-3 text-sm font-bold">{plural(count, 'n_selected')}</span>
          {s.can('playlists') && (
            <SelButton icon={<ListMusic />} onClick={() => setModal({ playlists: sel })}>
              {t('playlists')}
            </SelButton>
          )}
          {s.can('broadcast') && sel.ids.size > 0 && (
            <SelButton icon={<ListPlus />} onClick={() => void run('q', () => batch({ do: 'queue', when: 'next' }, t('queue_right_after_this_track')).then(() => setSel(none())))}>
              {t('add_to_queue')}
            </SelButton>
          )}
          {can && (
            <>
              <SelButton icon={<FolderInput />} onClick={() => setModal('move')}>
                {t('move')}
              </SelButton>
              {sel.ids.size > 0 && (
                <SelButton icon={<Tags />} onClick={() => setModal('edit')}>
                  {t('edit_details')}
                </SelButton>
              )}
              {sel.ids.size > 0 && (
                <SelButton icon={<BookSearch />} onClick={() => void run('find', () => api.post(s.base + '/media/details/search', { ids: [...sel.ids] }).then(() => open(s.link('music/missing'))))}>
                  {t('find_the_details')}
                </SelButton>
              )}
              <SelButton icon={<Wand2 />} onClick={() => void run('an', () => batch({ do: 'analyze' }, t('analysis_started')))}>
                {t('analyze_again')}
              </SelButton>
              <SelButton icon={<Trash2 />} onClick={() => void remove(sel, plural(count, 'n_items'))}>
                {t('delete')}
              </SelButton>
            </>
          )}
          <button type="button" aria-label={t('clear_the_selection')} title={t('clear_the_selection')} className="grid size-9 place-items-center rounded-ctl hover:bg-white/10" onClick={() => setSel(none())}>
            <X className="size-4" />
          </button>
        </div>
      )}

      {modal === 'folder' && <NameDialog title={t('new_folder')} label={t('name')} action={t('create')} onClose={() => setModal(null)} onSave={(n) => api.post(s.base + '/media/folders', { path: p.dir ? `${p.dir}/${n}` : n }).then(again)} />}
      {modal && typeof modal === 'object' && 'rename' in modal && (
        <NameDialog title={t('rename')} label={t('new_name')} action={t('rename')} value={modal.rename.split('/').pop()} onClose={() => setModal(null)} onSave={(n) => api.post(s.base + '/media/rename', { from: modal.rename, name: n }).then(again)} />
      )}
      {modal && typeof modal === 'object' && 'media' in modal && <MediaEditor id={modal.media} onClose={() => setModal(null)} />}
      {modal && typeof modal === 'object' && 'playlists' in modal && b && <PlaylistsDialog sel={modal.playlists} files={b.files} dirs={b.dirs} pls={pls} onClose={() => setModal(null)} batch={(o, ok) => batch(o, ok, modal.playlists)} done={() => setSel(none())} />}
      {modal === 'move' && <MoveDialog onClose={() => setModal(null)} onMove={(to) => batch({ do: 'move', to }, t('moved')).then(() => setSel(none()))} />}
      {modal === 'edit' && <GroupEdit n={sel.ids.size} onClose={() => setModal(null)} onSave={(fields) => batch({ do: 'edit', fields }, t('details_updated'))} />}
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
    <nav aria-label={t('folder')} className="flex flex-wrap items-center gap-1 text-sm">
      <button className={cx('rounded-ctl px-1.5 py-1 font-semibold', parts.length ? 'text-brand-ink hover:underline' : 'text-ink')} onClick={() => go('')}>
        {t('library')}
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
          <p className="wide text-xl font-bold">{into ? t('drop_to_upload_to_folder', { folder: into }) : t('drop_to_upload_to_the_library')}</p>
        </div>
      )}
    </div>
  )
}

const heads = [
  ['title', t('track'), ''],
  ['album', t('album'), 'max-xl:hidden'],
  ['', t('playlists'), 'max-lg:hidden'],
  ['uploaded_at', t('uploaded'), 'max-xl:hidden'],
  ['length', t('length'), 'text-right'],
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
    <div className="relative overflow-x-auto">
      <table className="w-full border-collapse text-left text-sm [&_td]:px-3 [&_td]:py-1.5 [&_th]:px-3 [&_th]:py-2.5">
        <thead>
          <tr className="border-b border-line text-note text-muted">
            <th className="w-10 pl-5!">
              <Checkbox label={<span className="sr-only">{t('select_all')}</span>} checked={n > 0 && n === all} mixed={n > 0 && n < all} onChange={(v) => setSel(v ? { ids: new Set(b.files.map((f) => f.id)), dirs: new Set(b.dirs.map((d) => d.path)) } : none())} />
            </th>
            <td className="w-10" />
            {heads.map(([k, l, c]) => (
              <th key={l} aria-sort={!k || p.sort !== k ? undefined : p.desc ? 'descending' : 'ascending'} className={cx('font-semibold whitespace-nowrap', c)}>
                {k ? (
                  <button className="-my-2 inline-flex items-center gap-1 py-2 hover:text-ink" onClick={() => go({ sort: k, desc: p.sort === k && !p.desc ? '1' : '' })}>
                    {l}
                    {p.sort === k && (p.desc ? <ArrowDown className="size-3.5" /> : <ArrowUp className="size-3.5" />)}
                  </button>
                ) : (
                  l
                )}
              </th>
            ))}
            <td className="w-12" />
          </tr>
        </thead>
        <tbody>
          {b.dirs.map((d) => (
            <tr key={d.path} className="row-hover border-b border-line/60">
              <td className="pl-5!">
                <Checkbox
                  label={<span className="sr-only">{t('select_the_folder_name', { name: d.name })}</span>}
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
                <button className="-my-1 py-1 text-left font-semibold hover:underline" onClick={() => go({ dir: d.path })}>
                  {d.name}
                </button>
                <span className="num ml-2 text-note text-muted">{plural(d.songs, 'n_tracks')}</span>
              </td>
              <td className="max-xl:hidden" />
              <td className="max-lg:hidden">
                <Chips folder refs={d.playlists} title={t('linked_new_tracks_are_added_automatically')} />
              </td>
              <td className="max-xl:hidden" />
              <td className="num text-right text-muted">{clock(d.length)}</td>
              <td>
                {can && (
                  <Menu
                    label={t('actions_for_name', { name: d.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('add_to_a_playlist'), icon: <ListMusic />, onClick: () => open({ playlists: { ids: new Set(), dirs: new Set([d.path]) } }) },
                      { label: t('rename'), icon: <Pencil />, onClick: () => open({ rename: d.path }) },
                      { label: t('delete'), icon: <Trash2 />, danger: true, onClick: () => remove({ ids: new Set(), dirs: new Set([d.path]) }, t('the_folder_name_with_count', { name: d.name, count: plural(d.songs, 'n_tracks') })) },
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
                  <Checkbox label={<span className="sr-only">{t('select_name', { name: mediaTitle(m) })}</span>} checked={sel.ids.has(m.id)} onChange={() => pick(i, false)} />
                </td>
                <td className="px-0!">
                  <button type="button" aria-label={on ? t('pause') : t('listen_to_title', { title: mediaTitle(m) })} className="group relative block size-10 overflow-hidden rounded-[4px]" onClick={() => preview.toggle({ src, title: songLabel({ title: mediaTitle(m), artist: m.artist }) })}>
                    <Art src={mediaArt(short, m)} className="size-10" />
                    <span className={cx('absolute inset-0 grid place-items-center bg-black/55 text-white transition', on ? 'opacity-100' : 'opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100')}>{on ? <Pause className="size-4" /> : <Play className="size-4" />}</span>
                  </button>
                </td>
                <td className="max-w-80 min-w-44 max-sm:w-full max-sm:max-w-0 max-sm:min-w-0">
                  <button className="-my-1 block max-w-full truncate py-1 text-left font-semibold hover:underline" onClick={() => open({ media: m.id })}>
                    {mediaTitle(m)}
                  </button>
                  <span className="block truncate text-note text-muted">
                    {m.artist || t('unknown_artist')}
                    {flat && m.path.includes('/') && <span className="narrow"> · {m.path.slice(0, m.path.lastIndexOf('/'))}</span>}
                  </span>
                  <Album name={m.album} className="mt-0.5 xl:hidden" />
                  {!!m.faults?.length && (
                    <span className="mt-1 flex flex-wrap gap-1">
                      {m.faults.map((f) => (
                        <Tag key={f} tone="amber">
                          {FAULTS[f as Kind]}
                        </Tag>
                      ))}
                    </span>
                  )}
                </td>
                <td className="max-w-56 max-xl:hidden">
                  <Album name={m.album} />
                </td>
                <td className="max-lg:hidden">
                  <Chips refs={m.playlists} />
                </td>
                <td className="num whitespace-nowrap text-muted max-xl:hidden">{date(m.uploaded_at)}</td>
                <td className="num text-right text-muted">{clock(m.length)}</td>
                <td>
                  <Menu
                    label={t('actions_for_title', { title: mediaTitle(m) })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('open_details'), icon: <Pencil />, onClick: () => open({ media: m.id }) },
                      s.can('playlists') && { label: t('playlists_of_this_track'), icon: <ListMusic />, onClick: () => open({ playlists: { ids: new Set([m.id]), dirs: new Set() } }) },
                      s.can('broadcast') && { label: t('play_it_now'), icon: <Play />, onClick: () => void queue(m, 'now', t('on_air_in_a_moment')) },
                      s.can('broadcast') && { label: t('after_this_track'), icon: <ListPlus />, onClick: () => void queue(m, 'next', t('itll_be_next')) },
                      can && { label: t('rename_the_file'), icon: <Tags />, onClick: () => open({ rename: m.path }) },
                      can && { label: t('download'), icon: <Download />, onClick: () => (location.href = src + '?download=1') },
                      can && { label: t('delete'), icon: <Trash2 />, danger: true, onClick: () => remove({ ids: new Set([m.id]), dirs: new Set() }, mediaTitle(m)) },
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
    <span className="text-note text-muted">{t('none_lowercase')}</span>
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
        <Empty title={t('every_file_is_readable')} icon={<Music />}>
          {t('if_an_uploaded_file_werent_valid')}
        </Empty>
      ) : (
        <ul className="px-5">
          {q.data.map((e) => (
            <li key={e.id} className="flex items-center gap-4 border-b border-line/60 py-3 last:border-0">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-semibold">{e.path}</p>
                <p className="text-note text-muted">{e.error}</p>
              </div>
              {s.can('media') && (
                <Button small variant="danger" onClick={() => void run('d', () => api.post(s.base + '/media/batch', { do: 'delete', dirs: [e.path] }).then(again), t('file_deleted'))}>
                  {t('delete')}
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
      title={t('playlists_for_count', { count: plural(sel.ids.size + folders.length, 'n_items') })}
      onClose={onClose}
      onSubmit={async () => {
        const add = Object.entries(want).flatMap(([k, v]) => (v ? [Number(k)] : []))
        const rm = Object.entries(want).flatMap(([k, v]) => (v ? [] : [Number(k)]))
        if (link && mode === 'link') {
          if (name) add.push((await api.post(s.base + '/playlists', { name })).id)
          for (const id of add) for (const path of folders) await api.post(`${s.base}/playlists/${id}/folders`, { path }).catch((e) => toast(`${e.message}`, 'error'))
          await batch({ do: 'playlists', ids: [], dirs: [] }, t('folder_linked'))
        } else {
          const n = await batch({ do: 'playlists', add, remove: rm, new: name })
          if (add.length + rm.length || name) toast(t('playlists_updated_count', { count: plural(n.done, 'n_changes') }))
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
            { value: 'link', label: dirs.length && folders.length === 1 ? t('link_the_folder') : t('link_the_folders'), help: t('tracks_you_add_later_join') },
            { value: 'now', label: t('only_add_the_tracks') },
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
                      <span className="text-note text-muted">
                        ({t('n_of_total', { n, total: songs.length })})
                      </span>
                    )}
                  </span>
                }
              />
            </li>
          )
        })}
      </ul>
      <Field label={t('or_in_a_new_playlist')}>
        <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t('name_of_the_new_playlist')} />
      </Field>
    </FormDialog>
  )
}

function MoveDialog({ onClose, onMove }: { onClose: () => void; onMove: (to: string) => Promise<unknown> }) {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'media', 'folders'], queryFn: () => api.get<string[]>(s.base + '/media/folders') })
  const [to, setTo] = useState('')
  return (
    <FormDialog open size="sm" title={t('move')} action={t('move_here')} onClose={onClose} onSubmit={() => onMove(to).then(onClose)}>
      <Field label={t('destination_folder')} help={t('choose_one_or_type_a_new')}>
        <Input list="folders" value={to} onChange={(e) => setTo(e.target.value)} autoFocus placeholder={t('library')} />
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
  const names = { artist: t('artist'), album: t('album'), genre: t('genre'), year: t('year'), label: t('label'), composer: t('composer') }
  return (
    <FormDialog open title={t('edit_count', { count: plural(n, 'n_tracks') })} onClose={onClose} onSubmit={() => onSave(Object.fromEntries(Object.entries(f.v).filter(([, v]) => v.trim()))).then(onClose)}>
      <p className="text-sm text-muted">{t('only_fill_in_what_should')}</p>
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
      <Dialog open size="sm" title={t('import_finished')} onClose={onClose}>
        <p className="text-sm">
          {plural(res.updated, 'n_tracks_updated')}, {t('n_already_the_same', { n: res.same })}
        </p>
        {!!res.missing?.length && (
          <div className="mt-3 text-sm">
            <p className="font-semibold">{t('not_found_in_the_library')}</p>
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
      title={t('import_track_details_from_csv')}
      action={t('import')}
      onClose={onClose}
      onSubmit={async () => {
        if (!file) throw new Error(t('choose_the_csv_file'))
        setRes(await api.upload(`${s.base}/media/import${empty ? '?empty=1' : ''}`, file))
        again()
      }}
    >
      <p className="text-sm leading-relaxed text-muted">{t('the_easiest_way_to_fix_many')}</p>
      <FilePick accept=".csv,text/csv" onFiles={(f) => setFile(f[0])}>
        <FileUp className="size-4" />
        {file ? file.name : t('choose_the_csv_file')}
      </FilePick>
      <Checkbox checked={empty} onChange={setEmpty} label={t('empty_cells_clear_the_value')} />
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
      <Dialog open onClose={onClose} title={t('upload_over_sftp')}>
        <div className="grid gap-5">
          <p className="text-sm leading-relaxed text-muted">{t('for_large_libraries_a_program_such')}</p>
          <dl className="grid gap-2 text-sm [&>div]:flex [&>div]:items-center [&>div]:gap-3 [&_dt]:w-20 [&_dt]:text-muted">
            <div>
              <dt>{t('address')}</dt>
              <dd>
                <CopyText text={`sftp://${location.hostname}:${cn.data?.sftp_port ?? ''}`} />
              </dd>
            </div>
          </dl>
          <ul>
            {q.data?.map((u) => (
              <li key={u.id} className="flex items-center gap-3 border-b border-line/60 py-2">
                <span className="flex-1 text-sm font-semibold">{u.username}</span>
                <IconButton label={t('edit_username', { username: u.username })} onClick={() => setEdit(u)}>
                  <Pencil className="size-4" />
                </IconButton>
                <IconButton label={t('delete_username', { username: u.username })} onClick={() => void run('d', () => api.del(`${s.base}/sftp-users/${u.id}`).then(again), t('access_deleted'))}>
                  <Trash2 className="size-4" />
                </IconButton>
              </li>
            ))}
          </ul>
          <Button className="justify-self-start" onClick={() => setEdit({})}>
            {t('new_access')}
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
    <FormDialog open size="sm" title={u.id ? t('access_username', { username: u.username }) : t('new_sftp_access')} onClose={onClose} onSubmit={() => (u.id ? api.put(`${s.base}/sftp-users/${u.id}`, f.v) : api.post(`${s.base}/sftp-users`, f.v)).then(again).then(onClose)}>
      <Field label={t('username')}>
        <Input required autoFocus autoComplete="off" {...f.text('username')} />
      </Field>
      <Field label={t('password')} help={u.id ? t('leave_it_empty_to_keep') : t('at_least_8_characters_or_use')}>
        <Input type="password" autoComplete="new-password" {...f.text('password')} />
      </Field>
      <Field label={t('public_ssh_keys')} help={t('one_per_line_optional')}>
        <Textarea {...f.text('public_keys')} />
      </Field>
    </FormDialog>
  )
}
