import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, CassetteTape, Check, Download, FolderOpen, MoreVertical, Pause, Pencil, Play, Plus, RefreshCw, Scissors, Text, Trash2, Upload } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { bytes, clock, dec, int, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { preview, usePreview, usePreviewTime } from '@/lib/player'
import { seconds } from '@/lib/reel'
import { useStation } from '@/lib/station'
import { AUDIO, uploadFiles } from '@/lib/upload'
import { Button, Checkbox, Dialog, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, Loading, Menu, Meter, Names, Notice, Page, Pager, Panel, SearchInput, Tag, Textarea, btn, confirm, cx, useAction, useForm } from '@/ui'
import { PastDay, pastDay } from '@/ui/past-day'
import { useOpenPiece } from './archive'

interface Tape {
  id: number
  name: string
  title: string
  day: string
  days: { day: string; years?: number[]; from: 'name' | 'words' | 'file'; said: string; at: number }[]
  size: number
  length: number
  clean_size: number
  clean_long: number
  leave: string[]
  found: { hum: { hz: number; db: number }[]; hiss: number; clicks: number; sides: number; empty: '' | 'left' | 'right'; speed: number }
  parts: { from: number; to: number; kind: 'talk' | 'music' | 'both' | 'quiet' }[]
  state: 'sound' | 'words' | 'ready' | 'error'
  error: string
  no_words: boolean
  by_name: string
  original: boolean
  mended: boolean
  pieces: number
  confirmed: number
  work: { progress: number; now: boolean; paused: boolean; loading: boolean; left: number } | null
}
interface Piece {
  id: number
  start: number
  until: number
  title: string
  day: string
  story: string
  confirmed: boolean
  people: { id: number; name: string }[]
  subjects: string[]
  said: string
  entry: number
  open: number
}
interface Room {
  free: number
  pace: { sound: number; words: number; known: boolean }
  hears: boolean
  download: number
  most: number
  long: number
}
interface One {
  tape: Tape
  pieces: Piece[]
  words: boolean
  room: Room
}
const MANY = 50

/** Old recordings: many long files, a queue that mends them, and a person who says what they are. */
export function TapesPage() {
  const s = useStation()
  const [text, setText] = useState('')
  const [offset, setOffset] = useState(0)
  const [files, setFiles] = useState<File[] | null>(null)
  const q = useQuery({
    queryKey: [s.id, 'tapes', 'list', text, offset],
    placeholderData: keepPreviousData,
    queryFn: () => api.get<{ rows: Tape[]; total: number; room: Room; waiting: number; left: number }>(`${s.base}/tapes${qs({ q: text, offset, limit: MANY })}`),
    refetchInterval: (x) => (x.state.data?.waiting ? 4000 : false),
  })
  const x = q.data
  const pick = (
    <FilePick className={btn('primary')} accept={AUDIO} multiple onFiles={setFiles}>
      <Upload className="size-4" /> {t('bring_old_recordings')}
    </FilePick>
  )
  const now = x?.rows.find((r) => r.work?.now)
  return (
    <Page title={t('old_recordings')} intro={t('old_recordings_intro')} actions={!!x && (x.total > 0 || !!text) && pick}>
      {q.error && !x ? (
        <ErrorBox error={q.error} retry={() => void q.refetch()} />
      ) : !x ? (
        <Loading rows={8} />
      ) : (
        <>
          {x.waiting > 0 && (
            <Notice>
              <p className="num font-semibold" role="status">
                {plural(x.waiting, 'n_old_recordings_to_do', { time: span(Math.max(60, x.left)) })}
              </p>
              <p className="text-muted">{t(now?.work?.paused ? 'it_waits_for_a_quiet_moment' : 'it_works_when_nobody_needs_the_server')}</p>
            </Notice>
          )}
          <Panel flush>
            {(x.total > 10 || !!text) && (
              <div className="px-5 py-4">
                <SearchInput className="max-w-md" value={text} onChange={(v) => (setText(v), setOffset(0))} placeholder={t('a_title_or_a_year')} />
              </div>
            )}
            {!x.rows.length ? (
              <Empty icon={<CassetteTape />} title={t(text ? 'nothing_about_this' : 'no_old_recordings_yet')} action={!text && pick}>
                {!text && t('no_old_recordings_yet_help')}
              </Empty>
            ) : (
              <ul>
                {x.rows.map((r) => (
                  <li key={r.id} className="border-b border-line/60 last:border-0">
                    <Link to={s.link(`tapes/${r.id}`)} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-4 hover:bg-sunken">
                      <span className="grid min-w-0 flex-1 basis-64 gap-0.5">
                        <span className="font-bold wrap-anywhere">{r.title}</span>
                        <span className="num text-note text-muted">{[r.day && pastDay(r.day), span(r.clean_long || r.length), bytes(r.size)].filter(Boolean).join(' · ')}</span>
                      </span>
                      <State r={r} />
                    </Link>
                  </li>
                ))}
              </ul>
            )}
            <Pager total={x.total} limit={MANY} offset={offset} onChange={setOffset} />
          </Panel>
        </>
      )}
      {files && x && <Before files={files} room={x.room} onClose={() => setFiles(null)} />}
    </Page>
  )
}

function State({ r }: { r: Tape }) {
  if (r.state === 'error') return <Tag tone="lamp">{t('it_did_not_work')}</Tag>
  if (r.work?.now)
    return (
      <span className="grid w-48 gap-1">
        <span className="text-note font-semibold">{t(r.work.paused ? 'waiting' : r.work.loading ? 'downloading_what_is_needed' : r.state === 'sound' ? 'the_sound_is_being_mended' : 'the_words_are_being_written')}</span>
        <Meter progress value={r.work.progress} max={1} label={r.title} />
      </span>
    )
  if (r.state !== 'ready') return <Tag>{t(r.state === 'sound' ? 'waiting' : 'waiting_for_the_words')}</Tag>
  if (r.confirmed < r.pieces) return <Tag tone="amber">{plural(r.pieces - r.confirmed, 'n_pieces_to_confirm')}</Tag>
  return r.pieces ? <Tag tone="ok">{t('in_the_memory')}</Tag> : <Tag>{t('no_piece_to_keep')}</Tag>
}

/** How long a file is, without sending it. 0 when the browser cannot tell. */
const lengthOf = (f: File) =>
  new Promise<number>((ok) => {
    const a = new Audio()
    const at = URL.createObjectURL(f)
    const end = (n: number) => {
      clearTimeout(timer)
      a.removeAttribute('src')
      URL.revokeObjectURL(at)
      ok(isFinite(n) ? n : 0)
    }
    const timer = setTimeout(() => end(0), 4000)
    a.onloadedmetadata = () => end(a.duration)
    a.onerror = () => end(0)
    a.preload = 'metadata'
    a.src = at
  })
const WORK = 160_000 // bytes for each second, while it works on a file

/** What it takes, said before beginning. */
function Before({ files, room, onClose }: { files: File[]; room: Room; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [long, setLong] = useState<number[] | null>(null)
  const [words, setWords] = useState(room.hears)
  useEffect(() => {
    let on = true
    void (async () => {
      const l: number[] = []
      for (const f of files) l.push((await lengthOf(f)) || f.size / (/\.(wav|aiff?)$/i.test(f.name) ? 176_400 : 24_000))
      if (on) setLong(l)
    })()
    return () => void (on = false)
  }, [files])
  const size = files.reduce((n, f) => n + f.size, 0)
  const all = long?.reduce((n, x) => n + x, 0) ?? 0
  const need = 2 * size + Math.max(0, ...(long ?? [0])) * WORK
  const big = files.filter((f) => f.size > room.most)
  const over = (long ?? []).some((x) => x > room.long * 3600)
  const full = need > room.free
  return (
    <FormDialog
      open
      title={plural(files.length, 'n_old_recordings')}
      action={t('begin')}
      onClose={onClose}
      onSubmit={async () => {
        if (full && !(await confirm({ title: t('there_may_not_be_room'), body: t('there_may_not_be_room_explained'), action: t('begin_anyway') }))) return
        uploadFiles(
          files.filter((f) => !big.includes(f)).map((file) => ({ file, params: words ? undefined : { words: '0' } })),
          s.base + '/tapes',
          () => void qc.invalidateQueries({ queryKey: [s.id, 'tapes'] }),
        )
        onClose()
      }}
    >
      {!long ? (
        <p role="status">{t('looking_at_the_files')}</p>
      ) : (
        <dl className="num grid gap-3 text-sm sm:grid-cols-[auto_1fr] sm:gap-x-6 [&_dt]:font-semibold">
          <dt>{t('length')}</dt>
          <dd>{t('about_time', { time: span(all) })}</dd>
          <dt>{t('room_on_the_disk')}</dt>
          <dd>{t('room_needed_and_free', { need: bytes(need), free: bytes(room.free) })}</dd>
          <dt>{t('time_it_takes')}</dt>
          <dd>{words ? t('time_for_sound_and_words', { sound: span(Math.max(60, all * room.pace.sound)), words: span(Math.max(60, all * room.pace.words)) }) : t('about_time', { time: span(Math.max(60, all * room.pace.sound)) })}</dd>
        </dl>
      )}
      {full && !!long && <Notice tone="amber">{t('the_originals_and_the_copies_need_room')}</Notice>}
      {(big.length > 0 || over) && <Notice tone="amber">{t('old_recordings_most', { size: bytes(room.most), n: room.long })}</Notice>}
      {room.hears ? <Checkbox checked={words} onChange={setWords} label={t('write_down_the_words_too')} /> : <p className="text-sm text-muted">{t('this_installation_cannot_recognize_speech')}</p>}
      {words && room.download > 0 && <p className="text-sm text-muted">{t('first_it_downloads_size', { size: bytes(room.download) })}</p>}
      <p className="text-sm text-muted">{t(room.pace.known ? 'old_recordings_before' : 'old_recordings_before_first')}</p>
    </FormDialog>
  )
}

// ---------------------------------------------------------------- one of them

const KINDS = { talk: 'bg-brand', music: 'bg-amber', both: 'bg-ok', quiet: 'bg-line' } as const

export function TapePage() {
  const s = useStation()
  const id = useParams().id!
  const qc = useQueryClient()
  const go = useNavigate()
  const toArchive = useOpenPiece()
  const [sp] = useSearchParams()
  const { run, busy } = useAction()
  const [modal, setModal] = useState<'edit' | 'again' | null>(null)
  const [piece, setPiece] = useState<Piece | 'new' | null>(null)
  const [read, setRead] = useState<Piece | null>(null)
  const key = [s.id, 'tapes', 'one', id]
  const q = useQuery({ queryKey: key, queryFn: () => api.get<One>(`${s.base}/tapes/${id}`), refetchInterval: (x) => (x.state.data?.tape.work ? 4000 : false) })
  const pv = usePreview()
  const time = usePreviewTime()
  const keep = (d: unknown) => {
    if (d && typeof d === 'object' && 'pieces' in d) qc.setQueryData(key, d)
    void qc.invalidateQueries({ queryKey: [s.id, 'tapes'] })
  }
  const back = (
    <Link to={s.link('tapes')} className="flex min-h-9 w-fit items-center gap-1.5 text-sm font-semibold underline-offset-4 hover:underline">
      <ArrowLeft className="size-4" /> {t('old_recordings')}
    </Link>
  )
  if (!q.data)
    return (
      <Page title={t('old_recordings')}>
        {back}
        {q.error ? <ErrorBox error={q.error} retry={() => void q.refetch()} /> : <Loading rows={8} />}
      </Page>
    )
  const { tape: x, pieces } = q.data
  const base = `${s.base}/tapes/${x.id}`
  const file = `/api${base}/audio`
  const hear = (from: number, until?: number) => preview.toggle({ src: `${file}?v=${x.clean_size}#t=${from}`, title: x.title, from, until })
  const mine = pv.track?.src.startsWith(file + '?v=') ? time.at : null // where it is being listened to
  const asked = Number(sp.get('at') ?? NaN)
  const f = x.found
  const wrong = [
    f.speed > 0 && { k: 'speed', text: t(f.speed > 1 ? 'it_ran_too_fast' : 'it_ran_too_slow', { n: dec(Math.abs(f.speed - 1) * 100) }) },
    f.hum.length > 0 && { k: 'hum', text: t('a_hum_at_n_hz', { n: dec(f.hum[0].hz) }) },
    f.hiss > 0 && { k: 'hiss', text: t('a_hiss_n_db_under', { n: int(f.hiss) }) },
    f.clicks > 0 && { k: 'clicks', text: plural(f.clicks, 'n_clicks_a_minute') },
    f.sides !== 0 && { k: 'sides', text: t(f.sides > 0 ? 'the_left_is_louder' : 'the_right_is_louder', { n: dec(Math.abs(f.sides)) }) },
    !!f.empty && { k: 'sides', text: t(f.empty === 'left' ? 'nothing_on_the_left' : 'nothing_on_the_right') },
  ].filter((w) => !!w)
  const use = (day: string) => run('day', () => api.put(base, { title: x.title, day }).then(keep))
  return (
    <Page
      title={x.title}
      intro={[x.day ? pastDay(x.day) : t('day_not_known'), span(x.clean_long || x.length)].join(' · ')}
      actions={
        <>
          <Button icon={<Pencil className="size-4" />} onClick={() => setModal('edit')}>
            {t('edit')}
          </Button>
          <Menu
            label={t('actions_for_name', { name: x.title })}
            icon={<MoreVertical className="size-4" />}
            items={[
              x.mended && { label: t('download_the_mended_copy'), icon: <Download />, onClick: () => void (location.href = file + '?download=1') },
              x.original && { label: t('download_the_original'), icon: <Download />, onClick: () => void (location.href = file + '?original=1&download=1') },
              (x.state === 'ready' || x.state === 'error') && { label: t('mend_it_again'), icon: <RefreshCw />, onClick: () => setModal('again') },
              x.original &&
                x.mended &&
                x.state === 'ready' && {
                  label: t('delete_the_original'),
                  icon: <Trash2 />,
                  danger: true,
                  onClick: async () => {
                    if (await confirm({ title: t('delete_the_original') + '?', body: t('delete_the_original_explained', { size: bytes(x.size) }), action: t('delete_the_original'), danger: true })) await run('original', () => api.del(base + '/original').then(keep))
                  },
                },
              {
                label: t('delete'),
                icon: <Trash2 />,
                danger: true,
                onClick: async () => {
                  if (await confirm({ title: t('delete_name', { name: x.title }), body: t('delete_an_old_recording_explained'), action: t('delete'), danger: true })) await run('del', () => api.del(base).then(keep).then(() => go(s.link('tapes'))))
                },
              },
            ]}
          />
        </>
      }
    >
      {back}
      {x.state === 'error' && (
        <Notice tone="lamp" action={<Button small onClick={() => void run('again', () => api.post(base + '/again', { leave: x.leave, no_words: x.no_words }).then(keep))}>{t('try_again')}</Button>}>
          {x.error}
        </Notice>
      )}
      {x.work && (
        <Panel title={t(x.state === 'sound' ? 'the_sound_is_being_mended' : 'the_words_are_being_written')}>
          <div className="grid max-w-3xl gap-2">
            <Meter progress value={x.work.progress} max={1} label={x.title} />
            <p className="num text-sm text-muted" role="status">
              {t(!x.work.now ? 'others_come_first' : x.work.paused ? 'it_waits_for_a_quiet_moment' : x.work.loading ? 'downloading_what_is_needed' : 'it_works_when_nobody_needs_the_server')} {t('about_time_to_go', { time: span(Math.max(60, x.work.left)) })}
            </p>
          </div>
        </Panel>
      )}
      {asked >= 0 && x.mended && (
        <Notice action={<Button small icon={<Play className="size-4" />} onClick={() => hear(asked)}>{t('listen_from_time', { time: clock(asked) })}</Button>}>{t('what_you_looked_for_is_at_time', { time: clock(asked) })}</Notice>
      )}
      <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_26rem]">
        <Panel
          flush
          title={t('the_pieces_to_keep')}
          actions={
            x.mended && (
              <Button small icon={<Plus className="size-4" />} onClick={() => setPiece('new')}>
                {t('another_piece')}
              </Button>
            )
          }
        >
          {!pieces.length ? (
            <Empty icon={<Scissors />} title={t(x.work ? 'the_pieces_come_at_the_end' : 'no_piece_to_keep')}>
              {t(x.work ? 'the_pieces_come_at_the_end_help' : 'no_piece_to_keep_help')}
            </Empty>
          ) : (
            <>
              <p className="max-w-[75ch] px-5 pb-3 text-sm text-muted">{t('the_pieces_to_keep_intro')}</p>
              <ul>
                {pieces.map((p) => {
                  const on = pv.playing && mine !== null && pv.track!.src.endsWith('#t=' + p.start)
                  const within = mine !== null && mine > p.start + 1 && mine < p.until - 1
                  return (
                    <li key={p.id} className="flex items-start gap-4 border-t border-line/60 px-5 py-4">
                      <button
                        type="button"
                        aria-label={t(on ? 'pause_name' : 'listen_to_name', { name: p.title })}
                        onClick={() => hear(p.start, p.until)}
                        className={cx('grid size-11 shrink-0 place-items-center rounded-full transition', on ? 'bg-brand text-on-brand' : 'bg-sunken hover:bg-brand-soft')}
                      >
                        {on ? <Pause className="size-5" /> : <Play className="size-5 translate-x-px" />}
                      </button>
                      <div className="grid min-w-0 flex-1 gap-1.5">
                        <h3 className="font-bold wrap-anywhere">{p.title}</h3>
                        <p className="num flex flex-wrap items-center gap-x-2 gap-y-1 text-note text-muted">
                          {[p.day ? pastDay(p.day) : t('day_not_known'), `${clock(p.start)} – ${clock(p.until)}`, span(p.until - p.start)].join(' · ')}
                          {p.confirmed && <Tag tone="ok">{t('in_the_memory')}</Tag>}
                        </p>
                        {!!p.people.length && <p className="text-sm">{t('with_names', { names: p.people.map((y) => y.name).join(', ') })}</p>}
                        {p.story ? <p className="max-w-[72ch] text-sm leading-relaxed whitespace-pre-line wrap-anywhere">{p.story}</p> : p.said && <p className="max-w-[72ch] text-sm text-muted wrap-anywhere">“{p.said}”</p>}
                        <div className="mt-1 flex flex-wrap gap-2">
                          <Button small variant={p.confirmed ? 'soft' : 'primary'} icon={p.confirmed ? <Pencil className="size-4" /> : <Check className="size-4" />} onClick={() => setPiece(p)}>
                            {t(p.confirmed ? 'correct' : 'look_and_confirm')}
                          </Button>
                          {within && (
                            <Button small icon={<Scissors className="size-4" />} busy={busy === 'split'} onClick={() => void run('split', () => api.post(`${s.base}/tape-pieces/${p.id}/split`, { at: mine }).then(keep))}>
                              {t('divide_it_here', { time: clock(mine) })}
                            </Button>
                          )}
                          {p.confirmed && p.entry > 0 && (
                            <Button small icon={<FolderOpen className="size-4" />} busy={busy === 'archive' + p.id} onClick={() => void run('archive' + p.id, () => toArchive(p.entry, p.open))}>
                              {t(p.open ? 'open_it_in_the_open_archive' : 'put_it_in_the_open_archive')}
                            </Button>
                          )}
                          {q.data.words && (
                            <Button small variant="plain" icon={<Text className="size-4" />} onClick={() => setRead(p)}>
                              {t('read_it')}
                            </Button>
                          )}
                        </div>
                      </div>
                      <IconButton
                        label={t('remove_name', { name: p.title })}
                        onClick={async () => {
                          if (!p.confirmed || (await confirm({ title: t('take_this_piece_away'), body: t('take_this_piece_away_explained'), action: t('take_it_out'), danger: true }))) await run('out', () => api.del(`${s.base}/tape-pieces/${p.id}`).then(keep))
                        }}
                      >
                        <Trash2 className="size-4" />
                      </IconButton>
                    </li>
                  )
                })}
              </ul>
            </>
          )}
        </Panel>
        <div className="grid gap-6">
          <Panel title={t('sound')}>
            <div className="grid gap-4">
              {x.mended ? (
                <>
                  <div className="flex flex-wrap gap-2">
                    <Button small icon={pv.is(`${file}?v=${x.clean_size}#t=0`) ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={() => hear(0)}>
                      {t('the_mended_copy')}
                    </Button>
                    {x.original && <Original x={x} file={file} at={mine ?? 0} />}
                  </div>
                  <ul className="grid gap-1 text-sm">
                    {wrong.map((w) => (
                      <li key={w.k + w.text} className="flex gap-2">
                        <Check className={cx('mt-0.5 size-4 shrink-0', x.leave.includes(w.k) ? 'invisible' : 'text-ok')} />
                        <span>
                          {w.text} {x.leave.includes(w.k) && <span className="text-muted">({t('left_as_it_is')})</span>}
                        </span>
                      </li>
                    ))}
                    {!wrong.length && <li>{t('nothing_wrong_was_found')}</li>}
                  </ul>
                </>
              ) : (
                <Button small className="w-fit" icon={<Play className="size-4" />} onClick={() => preview.toggle({ src: file + '?original=1', title: x.title })}>
                  {t('the_original')}
                </Button>
              )}
              {x.parts.length > 0 && <Strip x={x} at={mine} />}
              {!x.original && <p className="text-note text-muted">{t('the_original_is_gone')}</p>}
            </div>
          </Panel>
          {x.days.length > 0 && (
            <Panel title={t('when_it_was')}>
              <ul className="grid gap-4">
                {x.days.map((d) => (
                  <li key={d.day} className="grid gap-1.5 text-sm">
                    <p className="font-semibold">{pastDay(d.day)}</p>
                    <p className="text-muted wrap-anywhere">
                      {t(d.from === 'name' ? 'the_name_of_the_file_says_it' : d.from === 'file' ? 'it_is_written_in_the_file' : 'somebody_says_it')} {d.from === 'words' && `“${d.said}”`}
                    </p>
                    <div className="flex flex-wrap gap-2">
                      {d.from === 'words' && (
                        <Button small icon={<Play className="size-4" />} onClick={() => hear(Math.max(0, d.at - 1))}>
                          {clock(d.at)}
                        </Button>
                      )}
                      {d.day.length !== 5 ? (
                        d.day === x.day ? <Tag tone="ok">{t('chosen')}</Tag> : <Button small busy={busy === 'day'} onClick={() => void use(d.day)}>{t('it_is_this_day')}</Button>
                      ) : d.years?.length ? (
                        <>
                          <span className="w-full text-muted">{t('it_was_that_day_of_the_week_in')}</span>
                          {d.years.map((y) => (
                            <button key={y} type="button" className={cx(btn('soft', true), 'num')} onClick={() => void use(`${y}-${d.day}`)}>
                              {y}
                            </button>
                          ))}
                        </>
                      ) : null}
                    </div>
                  </li>
                ))}
              </ul>
            </Panel>
          )}
        </div>
      </div>
      {modal === 'edit' && <TapeForm x={x} onClose={() => setModal(null)} onSaved={keep} />}
      {modal === 'again' && <Again x={x} room={q.data.room} onClose={() => setModal(null)} onSaved={keep} />}
      {piece && <PieceForm x={x} p={piece === 'new' ? null : piece} at={mine} onClose={() => setPiece(null)} onSaved={keep} />}
      {read && <Read p={read} base={base} hear={hear} onClose={() => setRead(null)} />}
    </Page>
  )
}

/** The original, from the moment the mended copy is at: that is how one compares them. */
function Original({ x, file, at }: { x: Tape; file: string; at: number }) {
  const pv = usePreview()
  const from = Math.round((at * x.length) / x.clean_long)
  const on = pv.playing && pv.track?.src.startsWith(file + '?original=1')
  return (
    <Button small icon={on ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={() => (on ? preview.toggle(pv.track!) : preview.toggle({ src: `${file}?original=1#t=${from}`, title: x.title, from }))}>
      {at > 0 ? t('the_original_from_here') : t('the_original')}
    </Button>
  )
}

/** Where they talk, where music plays. */
function Strip({ x, at }: { x: Tape; at: number | null }) {
  const sum = (k: string) => x.parts.reduce((n, p) => n + (p.kind === k ? p.to - p.from : 0), 0)
  const kinds = (['talk', 'music', 'both', 'quiet'] as const).filter((k) => sum(k) >= 1)
  const name = { talk: t('talk'), music: t('music'), both: t('talk_over_music'), quiet: t('silence') }
  return (
    <div className="grid gap-2">
      <div aria-hidden className="relative flex h-6 overflow-hidden rounded-[4px]">
        {x.parts.map((p, i) => (
          <span key={i} className={KINDS[p.kind]} style={{ width: `${((p.to - p.from) / x.clean_long) * 100}%` }} />
        ))}
        {at !== null && <span className="absolute inset-y-0 w-0.5 bg-ink" style={{ left: `${(at / x.clean_long) * 100}%` }} />}
      </div>
      <ul className="num flex flex-wrap gap-x-4 gap-y-1 text-note">
        {kinds.map((k) => (
          <li key={k} className="flex items-center gap-1.5">
            <span aria-hidden className={cx('size-2.5 rounded-full', KINDS[k])} /> {name[k]} {span(sum(k))}
          </li>
        ))}
      </ul>
    </div>
  )
}

function TapeForm({ x, onClose, onSaved }: { x: Tape; onClose: () => void; onSaved: (d: unknown) => void }) {
  const s = useStation()
  const f = useForm({ title: x.title, day: x.day })
  return (
    <FormDialog open title={t('edit')} onClose={onClose} onSubmit={() => api.put(`${s.base}/tapes/${x.id}`, f.v).then(onSaved).then(onClose)}>
      <Field label={t('title')}>
        <Input required maxLength={200} {...f.text('title')} />
      </Field>
      <PastDay label={t('when_it_was')} help={t('when_it_was_help')} value={f.v.day} onChange={(v) => f.set('day', v)} />
      <p className="text-note text-muted wrap-anywhere">{t('the_file_was_called', { name: x.name })}</p>
    </FormDialog>
  )
}

function Again({ x, room, onClose, onSaved }: { x: Tape; room: Room; onClose: () => void; onSaved: (d: unknown) => void }) {
  const s = useStation()
  const [leave, setLeave] = useState(x.leave)
  const [words, setWords] = useState(!x.no_words && room.hears)
  const all = [
    ['speed', t('wrong_speed')],
    ['hum', t('hum')],
    ['hiss', t('hiss')],
    ['clicks', t('clicks')],
    ['sides', t('one_side_louder')],
  ] as const
  return (
    <FormDialog open title={t('mend_it_again')} action={t('begin')} onClose={onClose} onSubmit={() => api.post(`${s.base}/tapes/${x.id}/again`, { leave, no_words: !words }).then(onSaved).then(onClose)}>
      <fieldset className="grid gap-2">
        <legend className="mb-2 text-sm font-semibold">{t('what_to_mend')}</legend>
        {all.map(([k, label]) => (
          <Checkbox key={k} disabled={!x.original} checked={!leave.includes(k)} onChange={(v) => setLeave(v ? leave.filter((y) => y !== k) : [...leave, k])} label={label} />
        ))}
      </fieldset>
      {!x.original && <p className="text-sm text-muted">{t('without_the_original_only_the_words')}</p>}
      {room.hears && <Checkbox checked={words} onChange={setWords} label={t('write_down_the_words_too')} />}
      <p className="text-sm text-muted">{t('the_pieces_stay_as_they_are')}</p>
    </FormDialog>
  )
}

function PieceForm({ x, p, at, onClose, onSaved }: { x: Tape; p: Piece | null; at: number | null; onClose: () => void; onSaved: (d: unknown) => void }) {
  const s = useStation()
  const from = at ?? 0
  const f = useForm({ title: p?.title ?? '', day: p?.day ?? x.day, story: p?.story ?? '', start: clock(p?.start ?? from), until: clock(p?.until ?? Math.min(x.clean_long, from + 1800)) })
  const [people, setPeople] = useState(p?.people.map((y) => y.name) ?? [])
  const same = (text: string, was?: number) => (was !== undefined && text === clock(was) ? was : seconds(text)) // what was not touched keeps its tenths
  return (
    <FormDialog
      open
      size="lg"
      title={p ? p.title : t('another_piece')}
      action={t(p?.confirmed ? 'save' : 'put_it_in_the_memory')}
      onClose={onClose}
      onSubmit={async () => {
        const body = { ...f.v, start: same(f.v.start, p?.start) ?? -1, until: same(f.v.until, p?.until) ?? -1, confirmed: true, people: people.map((name) => ({ id: p?.people.find((y) => y.name === name)?.id ?? 0, name, host: false })) }
        onSaved(await (p ? api.put(`${s.base}/tape-pieces/${p.id}`, body) : api.post(`${s.base}/tapes/${x.id}/pieces`, body)))
        onClose()
      }}
    >
      <Field label={t('title')}>
        <Input required maxLength={200} {...f.text('title')} />
      </Field>
      <PastDay required label={t('when_it_was')} help={t('when_it_was_help')} value={f.v.day} onChange={(v) => f.set('day', v)} />
      <Field label={t('who_was_there')} help={t('press_enter_to_add')}>
        <Names value={people} onChange={setPeople} add={t('another_name')} />
      </Field>
      <Field label={t('the_story')} help={t('the_story_help')}>
        <Textarea rows={4} maxLength={3000} {...f.text('story')} />
      </Field>
      <div className="grid max-w-md grid-cols-2 gap-4">
        <Field label={t('from_minute')}>
          <Input required className="num" {...f.text('start')} />
        </Field>
        <Field label={t('to_minute')}>
          <Input required className="num" {...f.text('until')} />
        </Field>
      </div>
    </FormDialog>
  )
}

function Read({ p, base, hear, onClose }: { p: Piece; base: string; hear: (from: number) => void; onClose: () => void }) {
  const q = useQuery({ queryKey: ['tape-words', base], queryFn: () => api.get<{ phrases: { from: number; to: number; text: string }[] }>(base + '/words') })
  const l = q.data?.phrases.filter((x) => x.to > p.start && x.from < p.until)
  return (
    <Dialog open size="lg" title={p.title} onClose={onClose} footer={<Button onClick={onClose}>{t('close')}</Button>}>
      {q.error ? (
        <ErrorBox error={q.error} retry={() => void q.refetch()} />
      ) : !l ? (
        <Loading />
      ) : !l.length ? (
        <p>{t('nobody_talks_here')}</p>
      ) : (
        <ul className="grid gap-1">
          {l.map((x) => (
            <li key={x.from} className="grid grid-cols-[4.5rem_minmax(0,1fr)] gap-3 text-sm leading-relaxed">
              <button type="button" className="num h-fit min-h-6 text-left font-semibold underline underline-offset-4" aria-label={t('listen_from_time', { time: clock(x.from) })} onClick={() => hear(x.from)}>
                {clock(x.from)}
              </button>
              <span className="wrap-anywhere">{x.text}</span>
            </li>
          ))}
        </ul>
      )}
    </Dialog>
  )
}
