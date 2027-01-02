import { arrayMove } from '@dnd-kit/sortable'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarClock, Copy, Download, FileUp, Folder, FolderPlus, ListMusic, Mic, MoreVertical, Pencil, Plus, RotateCcw, Sparkles, Trash2, Upload, X } from 'lucide-react'
import { Fragment, useEffect, useRef, useState } from 'react'
import type { ComponentProps, ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { plural, rich, t } from '@/lib/i18n'

import { uploadFiles } from '@/lib/upload'
import { api } from '@/lib/api'
import { clock, songLabel, span } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Playlist, PlaylistSong } from '@/lib/types'
import { Album, Art, Button, Checkbox, Dialog, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Notice, Page, Panel, SearchInput, Segmented, Switch, Table, Tag, btn, confirm, cx, toast, useAction } from '@/ui'
import { mediaArt } from '@/ui/media-editor'
import { Sorting, useSorted } from '@/ui/sort'
import { usePlaylists } from '@/ui/tape'
import { PlaylistForm, Rest, allDay, whenText } from '@/ui/playlist-form'
import { slotText } from '@/ui/schedule-editor'
import { SamePage } from '@/ui/same-page'
import { SeasonNote } from '@/ui/season-note'
import { SongPicker } from '@/ui/song-picker'
import { useElsewhere } from '@/ui/templates'
import { VoiceDialog, type LinkPlace } from '@/ui/voice'
import { AUDIO } from './music'

const sourceText = (p: Playlist) => (p.source === 'group' ? t('running_order_of_count', { count: plural(p.members.length, 'n_blocks') }) : p.source === 'remote' ? t('from_the_internet') : `${plural(p.num_songs, 'n_tracks')}, ${span(p.total_length)}`)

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
    toggle: (p: Playlist, v: boolean) => run('t', () => api.put(`${s.base}/playlists/${p.id}`, { is_enabled: v }).then(again), v ? t('name_turned_on', { name: p.name }) : t('name_turned_off', { name: p.name })),
    clone: (p: Playlist) => run('c', () => api.post(`${s.base}/playlists/${p.id}/clone`).then(again), t('copy_created_still_turned_off')),
    restart: (p: Playlist) => run('r', () => api.post(`${s.base}/playlists/${p.id}/restart`).then(again), t('the_round_starts_again')),
    remove: async (p: Playlist) => {
      if (await confirm({ title: t('delete_name_question', { name: p.name }), body: t('the_tracks_stay_in_your_music'), action: t('delete'), danger: true }))
        await run('d', async () => {
          await api.del(`${s.base}/playlists/${p.id}`)
          again()
          nav(s.link('playlists'))
        }, t('playlist_deleted'))
    },
  }
}

/** What a person wants to know first: what plays all day, and what comes in between. */
const GROUPS: [string, (p: Playlist, all: Playlist[]) => boolean][] = [
  [t('turned_off_group'), (p) => !p.is_enabled],
  [t('plays_all_day'), (p, all) => allDay(all).includes(p)],
  [t('plays_at_certain_times'), (p) => p.type === 'default' && p.schedule.length > 0],
  [t('plays_now_and_then'), (p) => p.type !== 'default' && p.type !== 'advanced'],
  [t('only_from_a_lineup_or_the_code'), () => true],
]

export function PlaylistsPage() {
  const s = useStation()
  const nav = useNavigate()
  const q = usePlaylists()
  const a = usePlaylistActions()
  const other = useElsewhere('playlist')
  const [edit, setEdit] = useState<Partial<Playlist> | null>(null)
  const [text, setText] = useState('')
  const can = s.can('playlists')
  const all = q.data ?? []
  const rows = all.filter((x) => x.name.toLowerCase().includes(text.toLowerCase())).sort((x, y) => x.name.localeCompare(y.name))
  const group = new Map(rows.map((p) => [p, GROUPS.find(([, of]) => of(p, all))![0]]))
  const groups = [...GROUPS.slice(1), GROUPS[0]].map(([name]) => [name, rows.filter((p) => group.get(p) === name)] as const).filter(([, l]) => l.length)
  return (
    <Page
      title={t('playlists')}
      intro={t('each_playlist_decides_what_plays')}
      actions={
        can && (
          <>
            <LinkButton to={s.link('playlists/from')} icon={<FileUp className="size-4" />}>
              {t('from_another_program')}
            </LinkButton>
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
              {t('new_playlist')}
            </Button>
          </>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      <SeasonNote part="playlists" />
      {all.length > 12 && <SearchInput className="max-w-sm" value={text} onChange={setText} placeholder={t('search_a_playlist')} />}
      {!q.isLoading && all.length > 0 && !allDay(all).length && <Notice tone="amber">{t('no_playlist_plays_all_day')}</Notice>}
      <Panel flush>
        {q.isLoading ? (
          <Loading />
        ) : !rows.length ? (
          <Empty
            title={t('no_playlists')}
            icon={<ListMusic />}
            action={
              can && !text && (
                <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
                  {t('new_playlist')}
                </Button>
              )
            }
          >
            {!text && t('without_an_active_playlist_the_station')}
          </Empty>
        ) : (
          <Table head={[t('playlist'), t('when'), { label: t('contents'), className: 'max-md:hidden' }, t('on'), '']}>
            {groups.map(([name, list]) => (
              <Fragment key={name}>
                {groups.length > 1 && (
                  <tr className="bg-sunken/60">
                    <th colSpan={5} scope="colgroup" className="px-4 py-1.5 text-note font-semibold text-muted sm:px-5">
                      {name}
                    </th>
                  </tr>
                )}
                {list.map((p) => (
                  <tr key={p.id} className={cx('row-hover', !p.is_enabled && 'text-muted')}>
                    <td>
                      <div className="flex items-center gap-3">
                        <span className={cx('h-9 w-1.5 shrink-0 rounded-full', !p.is_enabled && 'opacity-40')} style={{ background: p.color }} />
                        <div className="min-w-0">
                          <Link to={s.link(`playlists/${p.id}`)} className="-my-1 inline-block py-1.5 font-semibold hover:underline">
                            {p.name}
                          </Link>
                          <div className="flex flex-wrap gap-1.5">
                            {p.is_jingle && <Tag>{t('jingle')}</Tag>}
                            {p.interrupt && <Tag>{t('interrupts')}</Tag>}
                            {p.type === 'default' && p.source !== 'remote' && !p.schedule.length && <span className="num text-note text-muted">{t('weight_n', { n: p.weight })}</span>}
                          </div>
                        </div>
                      </div>
                    </td>
                    <td className="max-w-72">{whenText(p)}</td>
                    <td className="num whitespace-nowrap max-md:hidden">{sourceText(p)}</td>
                    <td>
                      <Switch label={<span className="sr-only">{t('name_active', { name: p.name })}</span>} checked={p.is_enabled} disabled={!can} onChange={(v) => void a.toggle(p, v)} />
                    </td>
                    <td className="text-right">
                      {can && (
                        <Menu
                          label={t('actions_for_name', { name: p.name })}
                          icon={<MoreVertical className="size-4" />}
                          items={[
                            { label: t('settings'), icon: <Pencil />, onClick: () => setEdit(p) },
                            { label: t('duplicate'), icon: <Copy />, onClick: () => void a.clone(p) },
                            other.entry(p),
                            { label: t('delete'), icon: <Trash2 />, danger: true, onClick: () => void a.remove(p) },
                          ]}
                        />
                      )}
                    </td>
                  </tr>
                ))}
              </Fragment>
            ))}
          </Table>
        )}
      </Panel>
      {edit && <PlaylistForm p={edit} onClose={() => setEdit(null)} onSaved={(id) => !edit.id && nav(s.link(`playlists/${id}`))} />}
      {other.dialog}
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
  const other = useElsewhere('playlist')
  const [view, setView] = useState<'order' | 'round'>('order')
  const [text, setText] = useState('')
  const [sel, setSel] = useState<Set<number>>(new Set())
  const [link, setLink] = useState<LinkPlace | null>(null)
  const [modal, setModal] = useState<null | 'edit' | 'when' | 'add' | 'folder' | { missing: string[]; added: number }>(null)
  const key = [s.id, 'playlist', id, 'songs', view]
  const q = useQuery({ queryKey: key, enabled: p?.source === 'songs', queryFn: () => api.get<PlaylistSong[]>(`${s.base}/playlists/${id}/songs${view === 'round' ? '?view=round' : ''}`) })

  const can = s.can('playlists')
  const upload = (files: File[]) => uploadFiles(files.map((file) => ({ file, params: { dir: '', playlist: String(id) } })), s.base + '/media/upload', () => (a.again(), void qc.invalidateQueries({ queryKey: [s.id, 'media'] })))
  if (all.data && !p)
    return (
      <Page title={t('playlist_not_found')}>
        <span>
          <LinkButton to={s.link('playlists')} variant="primary">
            {t('back_to_playlists')}
          </LinkButton>
        </span>
      </Page>
    )
  if (!p) return <Loading rows={8} />
  const songs = q.data ?? []
  const needle = text.toLowerCase()
  const shown = needle ? songs.filter((x) => `${x.title} ${x.artist} ${x.album} ${x.path}`.toLowerCase().includes(needle)) : songs
  const drag = can && view === 'order' && !needle && p.order === 'sequential'
  const remove = (ids: number[]) =>
    a.run('rm', async () => {
      await api.post(`${s.base}/playlists/${id}/songs/remove`, { ids })
      setSel(new Set())
      a.again()
    }, plural(ids.length, 'n_tracks_removed'))
  return (
    <Page
      title={p.name}
      intro={
        <>
          {whenText(p)}. {!p.is_enabled && <strong className="text-ink">{t('its_off_right_now')}</strong>}
          {p.is_enabled && p.type === 'default' && p.schedule.length > 0 && allDay(all.data ?? []).length > 0 && <Rest all={all.data ?? []} />}
        </>
      }
      actions={
        can && (
          <>
            <Button icon={<CalendarClock className="size-4" />} onClick={() => setModal('when')}>
              {t('when_it_plays')}
            </Button>
            {p.source === 'songs' && (
              <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setModal('add')}>
                {t('add_tracks')}
              </Button>
            )}
            <Menu
              label={t('more_playlist_actions')}
              icon={<MoreVertical className="size-5" />}
              items={[
                { label: t('settings'), icon: <Pencil />, onClick: () => setModal('edit') },
                p.source === 'songs' && { label: t('link_a_folder'), icon: <FolderPlus />, onClick: () => setModal('folder') },
                p.source === 'songs' && { label: t('start_the_round_again'), icon: <RotateCcw />, onClick: () => void a.restart(p) },
                p.source === 'songs' && { label: t('export_m3u'), icon: <Download />, onClick: () => (location.href = `/api${s.base}/playlists/${id}/export?format=m3u`) },
                p.source === 'songs' && {
                  label: t('import_m3u_or_pls'),
                  icon: <FileUp />,
                  onClick: () => {
                    const i = document.createElement('input')
                    i.type = 'file'
                    i.accept = '.m3u,.m3u8,.pls,.txt'
                    i.onchange = () =>
                      i.files?.[0] &&
                      void a.run('import', async () => {
                        const r = await api.upload(`${s.base}/playlists/${id}/import`, await i.files![0].text())
                        a.again()
                        if (r.missing?.length) setModal({ missing: r.missing, added: r.added })
                        else toast(plural(r.added, 'n_tracks_added'))
                      })
                    i.click()
                  },
                },
                { label: t('duplicate'), icon: <Copy />, onClick: () => void a.clone(p) },
                other.entry(p),
                { label: t('delete'), icon: <Trash2 />, danger: true, onClick: () => void a.remove(p) },
              ]}
            />
          </>
        )
      }
    >
      <SamePage at={`playlists/${id}`} />
      {other.dialog}
      {p.schedule.length > 1 && (
        <ul className="grid gap-1 text-sm">
          {p.schedule.map((x, i) => (
            <li key={i}>{slotText(x)}</li>
          ))}
        </ul>
      )}
      {p.source === 'group' && (
        <Panel title={t('lineup')}>
          <ol className="grid gap-2">
            {p.members.map((m, i) => {
              const x = all.data!.find((y) => y.id === m.playlist_id)
              return (
                <li key={i} className="flex items-center gap-3 text-sm">
                  <span className="num w-6 text-muted">{i + 1}</span>
                  <span className="h-7 w-1.5 rounded-full" style={{ background: x?.color }} />
                  <span>
                    {plural(m.count, 'n_tracks')}:{' '}
                    <Link className="inline-block py-1 font-semibold hover:underline" to={s.link(`playlists/${m.playlist_id}`)}>
                      {x?.name}
                    </Link>
                  </span>
                </li>
              )
            })}
          </ol>
        </Panel>
      )}
      {p.source === 'remote' && (
        <Panel title={t('address')}>
          <code className="font-sans text-sm break-all">{p.remote_url}</code>
        </Panel>
      )}
      {p.source === 'songs' && (
        <>
          {p.folders.length > 0 && (
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="text-muted">{t('filled_automatically_with')}</span>
              {p.folders.map((f) => (
                <span key={f.id} className="flex items-center gap-1.5 rounded-ctl bg-sunken py-0.5 pr-0.5 pl-2.5">
                  <Folder className="size-4 text-brand-ink" />
                  {f.path || t('all_music_except_jingles_and_voice')}
                  {can && (
                    <IconButton
                      label={t('unlink_folder', { folder: f.path || t('all_music_lowercase') })}
                      className="size-7"
                      onClick={async () => {
                        if (await confirm({ title: f.path ? t('disconnect_path', { path: f.path }) : t('stop_adding_all_music'), body: t('tracks_that_arrived_this_way_leave'), action: t('disconnect') })) await a.run('uf', () => api.del(`${s.base}/playlists/${id}/folders/${f.id}`).then(a.again))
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
            <div className={cx('flex flex-wrap items-center gap-3 rounded-t-panel bg-surface px-5 pt-4 pb-2', sel.size > 0 && 'sticky top-14 z-10', !songs.length && 'hidden')}>
              <SearchInput className="min-w-52 flex-1 sm:max-w-xs" value={text} onChange={setText} placeholder={t('search_in_the_playlist')} />
              {p.order === 'shuffle' && (
                <Segmented
                  label={t('view')}
                  value={view}
                  onChange={setView}
                  options={[
                    { value: 'order', label: t('list') },
                    { value: 'round', label: t('current_round') },
                  ]}
                />
              )}
              {sel.size > 0 ? (
                <Button small variant="danger" onClick={() => void remove([...sel])}>
                  {plural(sel.size, 'remove_n_tracks')}
                </Button>
              ) : (
                <span className="num ml-auto text-sm text-muted">{sourceText(p)}</span>
              )}
            </div>
            {view === 'round' && <p className="px-5 pb-2 text-note text-muted">{t('the_order_tracks_come_out')}</p>}
            {q.isLoading ? (
              <Loading />
            ) : !songs.length ? (
              <Empty
                title={t('empty_playlist')}
                icon={<ListMusic />}
                action={
                  can && (
                    <>
                      <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setModal('add')}>
                        {t('add_tracks')}
                      </Button>
                      {s.can('media') && (
                        <FilePick className={btn()} accept={AUDIO} multiple onFiles={upload}>
                          <Upload className="size-4" />
                          {t('upload_tracks')}
                        </FilePick>
                      )}
                      <Button icon={<FolderPlus className="size-4" />} onClick={() => setModal('folder')}>
                        {t('link_a_folder')}
                      </Button>
                    </>
                  )
                }
              >
                {t('add_tracks_one_by_one')}
              </Empty>
            ) : (
              <Rows
                total={shown.length}
                drag={drag}
                ids={drag ? shown.map((x) => x.id) : []}
                onMove={(from, to) => {
                  const next = arrayMove(songs, from, to)
                  qc.setQueryData(key, next)
                  void a.run('o', () => api.put(`${s.base}/playlists/${id}/order`, { id: next[to].id, after: next[to - 1]?.id ?? 0, before: next[to + 1]?.id ?? 0 }))
                }}
              >
                {(n) =>
                  shown.slice(0, n).map((x, i) => {
                    const Row = drag ? SortedRow : SongRow
                    return (
                      <Row
                        key={x.id}
                        x={x}
                        n={i + 1}
                        dim={view === 'round' && !x.pending}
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
                        link={
                          drag && s.can('media')
                            ? () => {
                                const next = songs[songs.findIndex((y) => y.id === x.id) + 1]
                                setLink({ query: { playlist: id, song: x.id }, before: { title: songLabel(x), media_id: x.media_id }, next: next && { title: songLabel(next), media_id: next.media_id } })
                              }
                            : undefined
                        }
                      />
                    )
                  })
                }
              </Rows>
            )}
          </Panel>
          {p.order !== 'sequential' && songs.length > 1 && can && <Notice tone="neutral" action={<Button small onClick={() => setModal('edit')}>{t('settings')}</Button>}>{t('to_decide_the_sequence_yourself_choose')}</Notice>}
        </>
      )}
      {(modal === 'edit' || modal === 'when') && <PlaylistForm p={p} tab={modal === 'when' ? 'when' : 'what'} onClose={() => setModal(null)} />}
      {modal === 'add' && <SongPicker title={t('add_to_name', { name: p.name })} hint={rich('to_add_many_at_once', { a: (x) => <Link className="font-semibold text-brand-ink hover:underline" to={s.link('music')}>{x}</Link> })} onClose={() => setModal(null)} actions={[{ label: t('add'), run: (m) => api.post(`${s.base}/playlists/${id}/songs`, { ids: [m.id] }).then(a.again) }]} />}
      {link && <VoiceDialog link={link} onSaved={() => a.again()} onClose={() => setLink(null)} />}
      {modal === 'folder' && <LinkFolder id={id} onClose={() => setModal(null)} again={a.again} />}
      {modal && typeof modal === 'object' && (
        <Dialog open size="sm" title={t('import_finished')} onClose={() => setModal(null)}>
          <p className="text-sm">{plural(modal.added, 'n_tracks_added')}. {t('these_werent_found_in_your_music')}</p>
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

const STEP = 200
/** Thousands of rows at once would stop the browser for seconds: the others arrive while scrolling. */
function Rows({ total, drag, ids, onMove, children }: { total: number; drag: boolean; ids: number[]; onMove: (from: number, to: number) => void; children: (n: number) => ReactNode }) {
  const [n, setN] = useState(STEP)
  const end = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!end.current) return
    const o = new IntersectionObserver(([e]) => e.isIntersecting && setN((x) => x + STEP), { rootMargin: '1200px' })
    o.observe(end.current)
    return () => o.disconnect()
  }, [n, total])
  const list = <ul>{children(n)}</ul>
  return (
    <>
      {drag ? (
        <Sorting ids={ids.slice(0, n)} onMove={onMove}>
          {list}
        </Sorting>
      ) : (
        list
      )}
      {total > n && (
        <div ref={end} className="px-5 py-3 text-center text-note text-muted">
          {t('loading')}
        </div>
      )}
    </>
  )
}

interface SongProps {
  x: PlaylistSong
  n: number
  dim: boolean
  short: string
  sel: boolean
  onSel?: () => void
  remove?: () => void
  link?: () => void
  grip?: ReactNode
  item?: ComponentProps<'li'>
}
function SortedRow(p: SongProps) {
  const { ref, style, moving, grip } = useSorted(p.x.id, t('move_title', { title: p.x.title }))
  return <SongRow {...p} grip={grip} item={{ ref, style, className: moving ? 'relative z-10 bg-brand-soft' : undefined }} />
}
function SongRow({ x, n, dim, short, sel, onSel, remove, link, grip, item }: SongProps) {
  return (
    <li {...item} className={cx('flex items-center gap-3 border-b border-line/60 px-5 py-1.5 last:border-0 max-sm:gap-2 max-sm:px-3', sel && 'bg-brand-soft/60', dim && 'opacity-50', item?.className)}>
      {onSel && <Checkbox label={<span className="sr-only">{t('select_title', { title: x.title || x.path })}</span>} checked={sel} onChange={onSel} />}
      {grip}
      <span className="num w-8 text-right text-note text-muted max-sm:w-5">{n}</span>
      <Art src={mediaArt(short, x)} className="size-9 rounded-[4px]" />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-semibold">{x.title || x.path.split('/').pop()}</p>
        <p className="truncate text-note text-muted">{x.artist || t('unknown_artist')}</p>
        <Album name={x.album} className="mt-0.5 lg:hidden" />
      </div>
      <div className="w-[26%] max-lg:hidden">
        <Album name={x.album} />
      </div>
      {x.from_folder && (
        <span className="max-sm:hidden" title={t('comes_from_a_linked_folder')}>
          <Folder className="size-4 text-muted" />
        </span>
      )}
      {x.from_rules && (
        <span className="max-sm:hidden" title={t('the_rules_chose_it')}>
          <Sparkles className="size-4 text-muted" />
        </span>
      )}
      {x.bpm > 0 && (
        <span className="num text-note text-muted max-md:hidden">
          {Math.round(x.bpm)} BPM{x.key && `, ${x.key}`}
        </span>
      )}
      <span className="num text-sm text-muted">{clock(x.length)}</span>
      {link && (
        <IconButton label={t('record_a_link_after_title', { title: x.title })} onClick={link}>
          <Mic className="size-4" />
        </IconButton>
      )}
      {remove && (
        <IconButton label={t('remove_title', { title: x.title })} onClick={remove}>
          <X className="size-4" />
        </IconButton>
      )}
    </li>
  )
}

function LinkFolder({ id, onClose, again }: { id: number; onClose: () => void; again: () => void }) {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'media', 'folders'], queryFn: () => api.get<string[]>(s.base + '/media/folders') })
  const all = t('all_music')
  const [path, setPath] = useState('')
  return (
    <FormDialog
      open
      size="sm"
      title={t('link_a_folder')}
      action={t('link')}
      onClose={onClose}
      onSubmit={async () => {
        if (path !== all && !q.data?.includes(path)) throw new Error(t('choose_a_folder_from_the_list'))
        const r = await api.post(`${s.base}/playlists/${id}/folders`, { path: path === all ? '' : path })
        toast(t('folder_linked_count', { count: plural(r.added, 'n_tracks_added') }))
        again()
        onClose()
      }}
    >
      <Field label={t('folder')} help={t('the_tracks_in_it_and_those')}>
        <Input list="folders-to-link" value={path} onChange={(e) => setPath(e.target.value)} autoFocus />
      </Field>
      <datalist id="folders-to-link">
        <option value={all} />
        {q.data?.map((d) => (
          <option key={d} value={d} />
        ))}
      </datalist>
    </FormDialog>
  )
}
