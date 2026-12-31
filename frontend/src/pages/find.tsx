import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDownNarrowWide, ArrowUpNarrowWide, Download, ExternalLink, RotateCcw, Search, SlidersHorizontal, Trash2, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, qs } from '@/lib/api'
import { clock } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useMe, useStation } from '@/lib/station'
import type { Fetch, FoundList, FoundSong, SongMatch } from '@/lib/types'
import { Album, Art, Button, Checkbox, Empty, ErrorBox, Field, IconButton, Input, LinkButton, Loading, Meter, Notice, Page, Pager, Panel, Select, Tag, cx, toast, useAction } from '@/ui'
import { usePlaylists } from '@/ui/tape'

/** A song that is wanted, and what the source has for it. */
interface Row {
  want: FoundSong
  found: FoundSong[] | null // null: still looking
  pick: number
  sure: boolean
  on: boolean
}
const BATCH = 5

/** How the songs are shown. The browser remembers it. */
interface View {
  per: number // songs in a page
  by: '' | 'title' | 'artist' | 'album' | 'length' | 'quality'
  down: boolean
  least: number // kbit/s. 1000: only without loss
  fresh: boolean // only those that are not in the library
}
const PER = [5, 10, 20, 50, 100]
const sorts = (): [View['by'], string][] => [['', t('as_they_come')], ['title', t('title')], ['artist', t('artist')], ['album', t('album')], ['length', t('length')], ['quality', t('quality')]]
const KEY = 'openregia-find'
const readView = (): View => {
  const v: View = { per: 20, by: '', down: false, least: 0, fresh: false }
  try {
    const kept = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Partial<View>
    // The filters start open: a song that is missing for a choice of last month would be a mystery.
    if (PER.includes(kept.per!)) v.per = kept.per!
    if (kept.by && kept.by in ORDER) Object.assign(v, { by: kept.by, down: !!kept.down })
  } catch {
    /* as it comes */
  }
  return v
}
const LOSSLESS = /^(flac|alac|wav|aiff?|ape|wv|tta)$/i
/** What the source says about the file, as a number that grows with the quality. */
const quality = (r: Row) => {
  const x = r.found?.[r.pick]
  return x ? (LOSSLESS.test(x.kind ?? '') ? 1000 : 0) + Math.min(x.kbps ?? 0, 990) : -1
}
const passes = (r: Row, v: View) => !(v.fresh && r.want.media_id) && (!v.least || quality(r) >= v.least)
const words = (a: string, b: string) => a.localeCompare(b, undefined, { sensitivity: 'base', numeric: true })
const ORDER: Record<Exclude<View['by'], ''>, (a: Row, b: Row) => number> = {
  title: (a, b) => words(a.want.title, b.want.title),
  artist: (a, b) => words(by(a.want), by(b.want)),
  album: (a, b) => words(a.want.album, b.want.album),
  length: (a, b) => a.want.seconds - b.want.seconds,
  quality: (a, b) => quality(a) - quality(b),
}
const isLink = (q: string) => /^(https?:\/\/)?open\.spotify\.com\/|^spotify:/i.test(q.trim())
const by = (s: Pick<FoundSong, 'artists'>) => (s.artists ?? []).join(', ')

/** Music that the station does not have yet: a search, or a whole playlist from its link. */
export function FindPage() {
  const s = useStation()
  const me = useMe().data
  const qc = useQueryClient()
  const state = useQuery({
    queryKey: [s.id, 'find'],
    queryFn: () => api.get<{ sources: { id: number; kind: string; name: string }[]; songs: Fetch[]; left: number }>(s.base + '/find'),
    refetchInterval: (q) => (q.state.data?.left ? 3000 : false),
  })
  const [source, setSource] = useState(0)
  const [q, setQ] = useState('')
  const [list, setList] = useState<Omit<FoundList, 'songs'> | null>(null)
  const [rows, setRows] = useState<Row[] | null>(null)
  const [stop, setStop] = useState('') // why the search of a list ended before its time
  const [next, setNext] = useState('') // the word that asks the source for more songs
  const [offset, setOffset] = useState(0)
  const [seen, setSeen] = useState(0) // the same, among the songs taken
  const [view, setView] = useState(readView)
  const top = useRef<HTMLDivElement>(null)
  const { run, busy } = useAction()
  const turn = useRef(0) // a new search leaves the old one behind
  const asked = useRef({ q: '', source: 0 }) // what the songs on the page were looked for with
  const left = state.data?.left ?? 0
  const was = useRef(0)
  useEffect(() => {
    if (was.current && left < was.current) void qc.invalidateQueries({ queryKey: [s.id, 'media'] })
    was.current = left
  }, [left]) // eslint-disable-line
  useEffect(() => () => void turn.current++, [])

  if (state.error) return <ErrorBox error={state.error} />
  if (!state.data) return <Loading rows={8} />
  const { sources, songs } = state.data
  const settings = me?.global.includes('settings')
  const from = sources.find((x) => x.id === source) ?? sources[0]
  if (!from)
    return (
      <Page title={t('find_music')} intro={t('look_for_songs_you_do_not_have')}>
        <Panel>
          <Empty title={t('no_source_is_on_yet')} icon={<Search />} action={settings ? <LinkButton to="/system/sources" variant="primary">{t('choose_the_sources')}</LinkButton> : undefined}>
            {t('the_administrator_turns_on_the_sources')}
          </Empty>
        </Panel>
      </Page>
    )

  const some = async (page: string) => {
    const l = await api.get<{ songs: FoundSong[]; next: string }>(`${s.base}/find/songs${qs({ ...asked.current, page })}`)
    return { songs: l.songs.map((x): Row => ({ want: x, found: [x], pick: 0, sure: true, on: false })), next: l.next }
  }
  const show = (v: Partial<View>) => {
    const next = { ...view, ...v }
    setView(next)
    setOffset(0)
    setSeen(0)
    try {
      localStorage.setItem(KEY, JSON.stringify(next))
    } catch {
      /* private browsing: it is forgotten */
    }
  }
  /** Another page of songs. The source is asked only for those that nobody has seen yet. */
  const turnTo = async (o: number) => {
    const mine = turn.current
    let all = rows ?? []
    let more = next
    const enough = () => all.filter((r) => passes(r, view)).length
    for (let i = 0; i < 6 && more && enough() < o + view.per; i++) {
      const l = await some(more)
      if (mine !== turn.current) return
      const known = new Set(all.map((r) => r.want.id))
      all = [...all, ...l.songs.filter((r) => !known.has(r.want.id))]
      more = l.next
    }
    // What was ticked while the answer was on its way stays.
    setRows((r) => r && [...r, ...all.slice(r.length)])
    setNext(more)
    if (o < enough()) setOffset(o)
    top.current?.scrollIntoView({ block: 'start' })
  }

  const look = async () => {
    const mine = ++turn.current
    const text = q.trim()
    if (!text) return
    setRows(null)
    setList(null)
    setStop('')
    setNext('')
    setOffset(0)
    asked.current = { q: text, source: from.id }
    if (!isLink(text)) {
      const l = await some('')
      if (mine === turn.current) {
        setRows(l.songs)
        setNext(l.next)
      }
      return
    }
    const l = await api.get<FoundList>(`${s.base}/find/link${qs({ url: text })}`)
    if (mine !== turn.current) return
    setList(l)
    setRows(l.songs.map((x) => ({ want: x, found: null, pick: 0, sure: false, on: !x.media_id })))
    await match(l.songs, 0)
  }
  /** Looks for the songs of a list, a few at a time, from one of them on. If the source has had enough it stops there. */
  const match = async (songs: FoundSong[], start: number) => {
    const mine = turn.current
    setStop('')
    for (let i = start; i < songs.length; i += BATCH) {
      const part = songs.slice(i, i + BATCH)
      const m = await api.post<SongMatch[]>(s.base + '/find/match', { source: from.id, songs: part })
      if (mine !== turn.current) return
      const bad = m.findIndex((x) => x.error)
      const good = bad < 0 ? m : m.slice(0, bad)
      setRows((r) => r && r.map((x, n) => (n >= i && n < i + good.length ? { ...x, found: good[n - i].found, sure: good[n - i].sure, on: x.on && good[n - i].sure } : x)))
      if (bad >= 0) return setStop(m[bad].error!)
    }
  }
  const put = (i: number, v: Partial<Row>) => setRows((r) => r && r.map((x, n) => (n === i ? { ...x, ...v } : x)))
  const looking = rows?.filter((r) => !r.found).length ?? 0
  // What is on the page, each with its place in the list as it came.
  const shown = (rows ?? []).map((r, i) => ({ r, i })).filter((x) => passes(x.r, view))
  if (view.by) shown.sort((a, b) => ORDER[view.by as keyof typeof ORDER](a.r, b.r) * (view.down ? -1 : 1) || a.i - b.i)
  const chosen = shown.map((x) => x.r).filter((r) => r.on && r.found?.length) // what a filter hides is not taken
  const able = shown.map((x) => x.r).filter((r) => r.found?.length)
  const told = rows?.some((r) => quality(r) > 0) // some sources say nothing about it
  const start = Math.min(offset, Math.max(0, Math.ceil(shown.length / view.per) - 1) * view.per)
  const page2 = Math.min(seen, Math.max(0, Math.ceil(songs.length / view.per) - 1) * view.per) // the list gets shorter by itself

  return (
    <Page title={t('find_music')} intro={t('look_for_songs_you_do_not_have')} actions={settings && <LinkButton to="/system/sources" icon={<SlidersHorizontal className="size-4" />}>{t('manage_sources')}</LinkButton>}>
      <Panel>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            void run('look', look)
          }}
        >
          <Field label={t('a_song_or_a_spotify_link')} className="min-w-0 flex-1 basis-64">
            <Input type="search" autoFocus value={q} placeholder={t('title_artist_or_link')} onChange={(e) => setQ(e.target.value)} />
          </Field>
          {sources.length > 1 && (
            <Field label={t('look_in')}>
              <Select value={from.id} onChange={(e) => setSource(Number(e.target.value))}>
                {sources.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.name}
                  </option>
                ))}
              </Select>
            </Field>
          )}
          <Button type="submit" variant="primary" busy={busy === 'look'} icon={<Search className="size-4" />}>
            {t('search')}
          </Button>
        </form>
        <p className="mt-3 text-note text-muted">{t('spotify_only_gives_the_list')}</p>
      </Panel>

      <div ref={top} className="scroll-mt-20 empty:hidden">
      {rows && (
        <Panel
          flush
          title={list ? list.name : t('songs_found')}
          actions={able.length > 0 && <Checkbox label={t('choose_them_all')} checked={able.every((r) => r.on)} mixed={able.some((r) => r.on)} onChange={(on) => setRows(rows.map((r) => (able.includes(r) ? { ...r, on: on && !r.want.media_id } : r)))} />}
        >
          {list?.cut && <Notice tone="lamp">{t('spotify_shows_only_the_first_songs', { n: rows.length })}</Notice>}
          {list && looking > 0 && (
            <div className="px-4 pt-1 pb-3 sm:px-5">
              <Meter progress value={rows.length - looking} max={rows.length} label={t('found_n_of_total', { n: rows.length - looking, total: rows.length })} />
            </div>
          )}
          {stop && (
            <Notice tone="lamp" action={<Button small busy={busy === 'look'} onClick={() => void run('look', () => match(rows.map((r) => r.want), rows.findIndex((r) => !r.found)))}>{t('continue')}</Button>}>
              {stop}
            </Notice>
          )}
          {(rows.length > PER[0] || !!next) && (
            <div className="flex flex-wrap items-end gap-3 border-b border-line/60 px-4 pb-4 sm:px-5">
              <Field label={t('songs_per_page')}>
                <Select value={view.per} onChange={(e) => show({ per: Number(e.target.value) })}>
                  {PER.map((n) => (
                    <option key={n} value={n}>
                      {n}
                    </option>
                  ))}
                </Select>
              </Field>
              <div className="flex items-end gap-1">
                <Field label={t('sort_songs_by')}>
                  <Select value={view.by} onChange={(e) => show({ by: e.target.value as View['by'], down: e.target.value === 'quality' })}>
                    {sorts().filter(([k]) => k !== 'quality' || told || view.by === k).map(([k, name]) => (
                      <option key={k} value={k}>
                        {name}
                      </option>
                    ))}
                  </Select>
                </Field>
                {view.by && (
                  <IconButton label={t('turn_the_order_around')} onClick={() => show({ down: !view.down })}>
                    {view.down ? <ArrowDownNarrowWide className="size-4" /> : <ArrowUpNarrowWide className="size-4" />}
                  </IconButton>
                )}
              </div>
              {(told || view.least > 0) && (
                <Field label={t('quality')}>
                  <Select value={view.least} onChange={(e) => show({ least: Number(e.target.value) })}>
                    <option value={0}>{t('any_quality')}</option>
                    {[192, 256, 320].map((n) => (
                      <option key={n} value={n}>
                        {t('at_least_n_kbit_s', { n })}
                      </option>
                    ))}
                    <option value={1000}>{t('lossless_only')}</option>
                  </Select>
                </Field>
              )}
              <div className="flex min-h-10 items-center">
                <Checkbox label={t('only_songs_you_do_not_have')} checked={view.fresh} onChange={(fresh) => show({ fresh })} />
              </div>
              {!!next && (view.by || view.least > 0 || view.fresh) && <p className="basis-full text-note text-muted">{t('among_the_songs_found_so_far', { n: rows.length })}</p>}
            </div>
          )}
          {!rows.length ? (
            <Empty title={t('nothing_found')}>{t('try_with_other_words')}</Empty>
          ) : !shown.length ? (
            <Empty title={t('no_song_passes_the_filters')} action={next ? <Button busy={busy === 'page'} onClick={() => void run('page', () => turnTo(0))}>{t('look_for_more_songs')}</Button> : undefined} />
          ) : (
            <ul className="divide-y divide-line/60">
              {shown.slice(start, start + view.per).map(({ r, i }) => (
                <SongRow key={i} r={r} asked={!!list} onChange={(v) => put(i, v)} />
              ))}
            </ul>
          )}
          <Pager total={shown.length} more={!!next && shown.length > 0} busy={busy === 'page'} limit={view.per} offset={start} onChange={(o) => void run('page', () => turnTo(o))} />
          {chosen.length > 0 && <Take key={list?.name ?? ''} name={list?.kind === 'track' ? '' : (list?.name ?? '')} source={from.id} songs={chosen.map((r) => ({ ...r.found![r.pick], cover: r.found![r.pick].cover || r.want.cover, album: r.found![r.pick].album || r.want.album }))} done={() => (setRows(null), setList(null), setQ(''), void state.refetch())} />}
        </Panel>
      )}
      </div>

      {songs.length > 0 && (
        <Panel
          flush
          title={left ? plural(left, 'songs_on_their_way') : t('taken_so_far')}
          actions={
            <>
              {songs.some((x) => x.status === 'error') && (
                <Button small icon={<RotateCcw className="size-4" />} onClick={() => void run('again', () => api.post(s.base + '/find/again').then(() => state.refetch()))}>
                  {t('try_again')}
                </Button>
              )}
              <Button small icon={<Trash2 className="size-4" />} onClick={() => void run('clear', () => api.del(s.base + '/find' + (left ? '?all=1' : '')).then(() => state.refetch()))}>
                {left ? t('stop_and_clear') : t('clear_the_list')}
              </Button>
            </>
          }
        >
          <ul className="divide-y divide-line/60">
            {songs.slice(page2, page2 + view.per).map((x) => (
              <li key={x.id} className="flex items-center gap-3 px-4 py-2.5 text-sm sm:px-5">
                <div className="min-w-0 flex-1">
                  <p className="truncate font-semibold">{x.title}</p>
                  <p className="truncate text-note text-muted">{by(x)}</p>
                  {x.error && <p className="text-note font-semibold">{x.error}</p>}
                </div>
                {x.status === 'ready' ? <Tag tone="brand">{t('in_your_library')}</Tag> : x.status === 'error' ? <Tag tone="amber">{t('not_taken')}</Tag> : x.status === 'taking' ? <Tag tone="lamp">{t('arriving')}</Tag> : <Tag>{t('waiting')}</Tag>}
                <IconButton label={t(x.status === 'taking' ? 'stop_taking_title' : 'remove_title', { title: x.title })} onClick={() => void run('drop', () => api.del(`${s.base}/find/${x.id}`).then(() => state.refetch()))}>
                  <X className="size-4" />
                </IconButton>
              </li>
            ))}
          </ul>
          <Pager total={songs.length} limit={view.per} offset={page2} onChange={setSeen} />
        </Panel>
      )}
      <p className="max-w-[70ch] text-note text-muted">{t('take_only_music_you_may_use')}</p>
    </Page>
  )
}

function SongRow({ r, asked, onChange }: { r: Row; asked: boolean; onChange: (v: Partial<Row>) => void }) {
  const x = r.found?.[r.pick]
  const kind = x && [x.kind, x.kbps && `${x.kbps} kbit/s`].filter(Boolean).join(' ')
  const tag = r.want.media_id ? <Tag tone="brand">{t('in_your_library')}</Tag> : r.found && !x && <Tag>{t('nothing_found')}</Tag>
  return (
    <li className={cx('flex items-center gap-3 px-4 py-2.5 text-sm sm:px-5', r.found && !x && 'opacity-60')}>
      <Checkbox label={<span className="sr-only">{t('choose_title', { title: r.want.title })}</span>} checked={r.on && !!x} disabled={!x} onChange={(on) => onChange({ on })} />
      <Art src={x?.cover || r.want.cover || undefined} className="size-10 shrink-0 rounded" />
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-center gap-2">
          <p className="truncate font-semibold">{r.want.title}</p>
          {tag && <span className="shrink-0 max-sm:hidden">{tag}</span>}
        </div>
        <p className="truncate text-note text-muted">{by(r.want)}</p>
        <Album name={r.want.album} className="mt-0.5 sm:hidden" />
        {tag && <div className="mt-1 sm:hidden">{tag}</div>}
        {asked && r.found && !r.sure && x && (
          <label className="mt-1.5 flex max-w-md items-center gap-2 text-note">
            <span className="shrink-0 font-semibold text-lamp-ink">{t('is_it_this_one')}</span>
            <Select className="min-w-0" value={r.pick} onChange={(e) => onChange({ pick: Number(e.target.value), on: true })}>
              {r.found.map((y, n) => (
                <option key={y.id} value={n}>
                  {[y.title, by(y)].filter(Boolean).join(' – ') + (y.seconds ? ` (${clock(y.seconds)})` : '')}
                </option>
              ))}
            </Select>
          </label>
        )}
      </div>
      <div className="w-[30%] max-sm:hidden">
        <Album name={r.want.album} />
      </div>
      {x?.license && (
        <a href={x.license} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-note underline">
          {t('license')} <ExternalLink className="size-3" />
        </a>
      )}
      {kind && <span className="hidden w-28 text-right text-note text-muted sm:inline">{kind}</span>}
      <span className="w-10 shrink-0 text-right text-note text-muted tabular-nums">{r.want.seconds ? clock(r.want.seconds) : ''}</span>
    </li>
  )
}

function Take({ songs, source, name, done }: { songs: FoundSong[]; source: number; name: string; done: () => void }) {
  const s = useStation()
  const pls = usePlaylists().data ?? []
  const { run, busy } = useAction()
  const [f, setF] = useState({ folder: name || t('from_outside'), playlist: name ? 'new' : '', mp3: false })
  const put = (v: Partial<typeof f>) => setF({ ...f, ...v })
  const take = async () => {
    let playlist = Number(f.playlist) || null
    if (f.playlist === 'new') playlist = (await api.post<{ id: number }>(s.base + '/playlists', { name })).id
    await api.post(s.base + '/find', { source, songs, folder: f.folder, playlist_id: playlist, mp3: f.mp3 })
    toast(plural(songs.length, 'songs_are_on_their_way'))
    done()
  }
  return (
    <div className="grid gap-4 border-t border-line p-4 sm:grid-cols-3 sm:p-5">
      <Field label={t('folder')}>
        <Input value={f.folder} onChange={(e) => put({ folder: e.target.value })} />
      </Field>
      <Field label={t('playlist')}>
        <Select value={f.playlist} onChange={(e) => put({ playlist: e.target.value })}>
          <option value="">{t('none')}</option>
          {name && s.can('playlists') && <option value="new">{t('a_new_one_called_name', { name })}</option>}
          {pls.filter((p) => p.source === 'songs').map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </Select>
      </Field>
      <Field label={t('file')} help={f.mp3 ? t('converting_does_not_add_quality') : undefined}>
        <Select value={f.mp3 ? 'mp3' : ''} onChange={(e) => put({ mp3: e.target.value === 'mp3' })}>
          <option value="">{t('as_it_is_the_best')}</option>
          <option value="mp3">{t('mp3_at_320_kbit_s')}</option>
        </Select>
      </Field>
      <Button variant="primary" className="justify-self-start sm:col-span-3" busy={busy === 'take'} icon={<Download className="size-4" />} onClick={() => void run('take', take)}>
        {plural(songs.length, 'take_n_songs')}
      </Button>
    </div>
  )
}
