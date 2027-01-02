import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, CalendarClock, Mic, MoreVertical, Music, Play, Plus, RotateCcw, Square, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { useAwake, useStay } from '@/lib/awake'
import { api } from '@/lib/api'
import type { ApiError } from '@/lib/api'
import { clock, dayShort, hour, instant, wall } from '@/lib/format'
import { mixerSupported } from '@/lib/mixer'
import { Recorder, forgetTake, hearJoint, isTalk, joint, layOut, merge, newKey, soundOf, takesOf } from '@/lib/pieces'
import type { PreparedShow, ShowPiece, Take } from '@/lib/pieces'
import { useNow, useStation } from '@/lib/station'
import { SamePage } from '@/ui/same-page'
import { Button, Empty, ErrorBox, Field, IconButton, Input, Loading, Menu, Meter, Notice, Page, Panel, Select, Tag, confirm, cx, toast, useAction } from '@/ui'
import { Meter as Level } from '@/ui/console'
import { SongPicker, mediaTitle } from '@/ui/song-picker'
import { Neighbor } from '@/ui/voice'

export function PreparedPage() {
  const s = useStation()
  const nav = useNavigate()
  const { run } = useAction()
  const tz = s.overview?.station.timezone
  const q = useQuery({ queryKey: [s.id, 'prepared'], queryFn: () => api.get<PreparedShow[]>(s.base + '/prepared') })
  const add = (
    <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => void run('new', async () => void nav(s.link('prepared/' + (await api.post<PreparedShow>(s.base + '/prepared', { title: t('my_show') })).id)))}>
      {t('new_show_in_pieces')}
    </Button>
  )
  return (
    <Page title={t('shows_in_pieces')} intro={t('shows_in_pieces_intro')} actions={add}>
      {q.error ? (
        <ErrorBox error={q.error} retry={() => void q.refetch()} />
      ) : !q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty icon={<Mic />} title={t('no_shows_in_pieces_yet')} action={add}>
            {t('choose_the_tracks_then_talk')}
          </Empty>
        </Panel>
      ) : (
        <Panel flush>
          <ul>
            {q.data.map((x) => (
              <li key={x.id} className="flex items-center gap-3 border-b border-line/60 px-5 py-3 last:border-0">
                <Link to={s.link('prepared/' + x.id)} className="min-w-0 flex-1">
                  <span className="block truncate font-semibold">{x.title}</span>
                  <span className="block truncate text-note text-muted">
                    {plural(x.pieces.filter((p) => !isTalk(p)).length, 'n_tracks')}, {clock(x.length || layOut(x.pieces, 0).length)}
                    {x.by && `, ${x.by}`}
                  </span>
                </Link>
                {x.air_at && !x.aired_at ? <Tag tone="brand">{`${dayShort(x.air_at, tz)} ${hour(x.air_at, tz)}`}</Tag> : x.aired_at ? <Tag>{t('it_went_on_air')}</Tag> : x.state === 'failed' ? <Tag tone="lamp">{t('not_ready')}</Tag> : null}
                <Menu
                  label={t('actions_for_name', { name: x.title })}
                  icon={<MoreVertical className="size-4" />}
                  items={[
                    {
                      label: t('delete'),
                      icon: <Trash2 />,
                      danger: true,
                      onClick: async () => {
                        if (await confirm({ title: t('delete_name_question', { name: x.title }), body: t('delete_the_show_in_pieces_body'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/prepared/${x.id}`).then(() => q.refetch()))
                      },
                    },
                  ]}
                />
              </li>
            ))}
          </ul>
        </Panel>
      )}
    </Page>
  )
}

export function PreparedShowPage() {
  const s = useStation()
  const qc = useQueryClient()
  const id = Number(useParams().id)
  const base = `${s.base}/prepared/${id}`
  const q = useQuery({ queryKey: [s.id, 'prepared', id], queryFn: () => api.get<PreparedShow>(base), refetchInterval: (x) => (/waiting|making/.test(x.state.data?.state ?? '') ? 1500 : false) })
  const [pieces, show] = useState<ShowPiece[]>()
  const now = useRef<ShowPiece[]>([])
  const was = useRef<{ pieces: ShowPiece[]; rev: string }>({ pieces: [], rev: '' }) // the last ones that were the same here and on the server
  const [title, setTitle] = useState('')
  const [picking, setPicking] = useState<number | null>(null) // where the tracks go
  const [talking, setTalking] = useState<{ at: number; again?: boolean } | null>(null)
  const [waiting, setWaiting] = useState<string[]>([]) // voices that are only on this device
  const [behind, setBehind] = useState('') // why the server does not have the last changes
  const alive = useRef(true)
  const list = useRef<HTMLOListElement>(null)
  /** The button that was pressed goes away: who uses the keyboard goes on from the list, and not from the top of the page. */
  const leaves = useRef(false)
  const stay = () => void (leaves.current = true)
  useEffect(() => {
    if (leaves.current && document.activeElement === document.body) list.current?.focus({ preventScroll: true })
    leaves.current = false
  }, [pieces, talking])
  useEffect(() => ((alive.current = true), () => void (alive.current = false)), [])
  const speaks = useRef(false)
  speaks.current = !!talking
  /** What somebody else changed, or the same person on another device, comes together with what was changed here. Not while somebody talks: the pieces would move under them. */
  const takeIn = useCallback((r: PreparedShow) => {
    now.current = merge(was.current.pieces, now.current, r.pieces)
    was.current = r
    show(now.current)
  }, [])

  // ---- what changes goes to the server at once. One request at a time.
  const busy = useRef(false)
  const dirty = useRef(false)
  const push = useCallback(async () => {
    dirty.current = true
    if (busy.current) return
    busy.current = true
    while (dirty.current) {
      dirty.current = false
      try {
        const sent = now.current
        const r = await api.put<PreparedShow>(base, { pieces: sent, on: was.current.rev })
        await qc.cancelQueries({ queryKey: [s.id, 'prepared', id] }) // one that left before would bring back the old pieces
        was.current = { pieces: sent, rev: r.rev }
        setBehind('')
        qc.setQueryData<PreparedShow>([s.id, 'prepared', id], (o) => o && { ...o, ...r, cross: o.cross })
      } catch (e: any) {
        if (e.code === 'changed') {
          while (speaks.current && alive.current) await new Promise((r) => setTimeout(r, 500))
          const r = await api.get<PreparedShow>(base).catch(() => null)
          if (r) takeIn(r)
          dirty.current = true
          if (r) continue
        }
        const refused = e.status >= 400 && e.status < 500 && e.status !== 429 && e.code !== 'changed'
        setBehind(refused ? e.message : t('the_line_is_down_it_is_kept'))
        if (refused) void q.refetch() // it may not be there anymore
        else dirty.current = true
        if (!dirty.current || !alive.current) break
        await new Promise((r) => setTimeout(r, 4000))
      }
    }
    busy.current = false
  }, [base]) // eslint-disable-line
  const change = useCallback(
    (f: (l: ShowPiece[]) => ShowPiece[]) => {
      now.current = f(now.current)
      show(now.current)
      void push()
    },
    [push],
  )

  // ---- the voices that have not arrived leave as soon as they can, also those of a page that was closed
  const sending = useRef(false)
  const send = useCallback(async () => {
    if (sending.current) return
    sending.current = true
    try {
      for (let takes: Take[]; alive.current && (takes = await takesOf(id)).length; ) {
        setWaiting(takes.map((x) => x.key))
        const x = takes[0]
        const sound = await soundOf(x).catch(() => null)
        if (!sound?.size) {
          await forgetTake(x.key)
          change((l) => l.filter((p) => p.key !== x.key))
          continue
        }
        try {
          const r = await api.upload<ShowPiece>(`${base}/voice/${x.key}`, sound)
          change((l) => {
            const i = l.findIndex((p) => p.key === x.key)
            if (i >= 0) return l.map((p) => (p.key === x.key ? { ...p, ...r, over: p.over, under: p.under } : p))
            toast(t('a_voice_was_still_on_this_device'))
            const old = l.findIndex((p) => p.key === x.instead)
            if (old >= 0) return l.with(old, { ...r, over: l[old].over, under: l[old].under })
            const at = l.findIndex((p) => p.key === x.after) + 1
            return l.toSpliced(at, 0, { ...r, ...joint(l[at - 1], r.length) })
          })
          await forgetTake(x.key)
        } catch (e: any) {
          if (!(e.status >= 400 && e.status < 500) || e.status === 401 || e.status === 429) { // the line is down, or the server is: it is still here
            await new Promise((r) => setTimeout(r, 4000))
            continue
          }
          toast(e.message, 'error')
          await forgetTake(x.key)
          change((l) => l.filter((p) => p.key !== x.key))
        }
      }
    } finally {
      sending.current = false
      if (alive.current) setWaiting([])
    }
  }, [id, base, change])

  const loaded = !!q.data
  useEffect(() => {
    if (!q.data || pieces) return
    now.current = q.data.pieces ?? []
    was.current = { pieces: now.current, rev: q.data.rev }
    show(now.current)
    setTitle(q.data.title)
    void send()
  }, [loaded]) // eslint-disable-line
  const rev = q.data?.rev
  useEffect(() => {
    if (q.data && pieces && !busy.current && !talking && rev !== was.current.rev) takeIn(q.data)
  }, [rev, talking]) // eslint-disable-line
  useStay(!!behind || !!talking || waiting.length > 0)
  // With the line down what is here stays, or who is recording would be cut.
  if (q.error && (!pieces || (q.error as ApiError).status === 404)) return <ErrorBox error={q.error} retry={() => void q.refetch()} />
  if (!q.data || !pieces) return <Loading />
  const p = q.data
  const { at, length } = layOut(pieces, p.cross)
  const slot = (i: number) =>
    talking?.at === i && !talking.again ? (
      <Booth key="booth" show={id} before={pieces[i - 1]} next={pieces[i]} take={{ after: pieces[i - 1]?.key ?? '' }} onClose={() => (setTalking(null), stay())} onDone={(key, long) => done(i, key, long)} />
    ) : (
      <button type="button" disabled={!!talking} onClick={() => setTalking({ at: i })} className="flex min-h-12 w-full items-center justify-center gap-2 rounded-panel border-2 border-dashed border-line text-sm font-semibold text-muted transition hover:border-brand hover:text-ink disabled:opacity-50">
        <Mic className="size-4" />
        {t('talk_here')}
      </button>
    )
  const done = (i: number, key: string, long: number, old?: ShowPiece) => {
    setTalking(null)
    stay()
    setWaiting((w) => [...w, key])
    const piece: ShowPiece = { ...joint(now.current[i - 1], long), ...(old && { over: old.over, under: old.under }), key, length: long }
    change((l) => (old ? l.with(i, piece) : l.toSpliced(i, 0, piece)))
    void send()
  }
  const move = (i: number, by: number) => change((l) => (i + by < 0 || i + by >= l.length ? l : l.with(i, l[i + by]).with(i + by, l[i])))
  return (
    <Page
      title={p.title}
      intro={t('show_in_pieces_intro')}
      actions={
        <Button icon={<Plus className="size-4" />} onClick={() => setPicking(pieces.length)}>
          {t('add_tracks')}
        </Button>
      }
    >
      <div className="grid max-w-3xl gap-5">
        <SamePage at={`prepared/${id}`} />
        {!mixerSupported() && <Notice tone="amber">{t('browsers_only_allow_the_microphone')}</Notice>}
        {(behind || waiting.length > 0) && <Notice tone="amber">{waiting.length ? t('voices_are_leaving_this_device') : behind}</Notice>}
        <Panel>
          <Field label={t('title')}>
            <Input value={title} maxLength={120} onChange={(e) => setTitle(e.target.value)} onBlur={() => title.trim() && title !== p.title && void api.put<PreparedShow>(base, { title }).then(() => q.refetch(), (e) => toast(e.message, 'error'))} />
          </Field>
        </Panel>
        <ol ref={list} tabIndex={-1} className="grid gap-3 outline-none" aria-label={t('what_is_in_the_show')}>
          {pieces.map((x, i) => (
            <li key={x.key} className="grid gap-3">
              {!isTalk(x) && !isTalk(pieces[i - 1]) && slot(i)}
              {!isTalk(x) ? (
                <div className="flex items-center gap-2 rounded-panel border border-line bg-surface py-2 pr-2 pl-4">
                  <Music className="size-4 shrink-0 text-muted" />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm font-semibold">{x.title}</p>
                    <p className="num truncate text-note text-muted">
                      {clock(at[i])} · {x.artist || t('unknown_artist')} · {clock(x.length)}
                    </p>
                  </div>
                  <IconButton label={t('move_up')} disabled={!i || !!talking} onClick={() => move(i, -1)}>
                    <ArrowUp className="size-4" />
                  </IconButton>
                  <IconButton label={t('move_down')} disabled={i === pieces.length - 1 || !!talking} onClick={() => move(i, 1)}>
                    <ArrowDown className="size-4" />
                  </IconButton>
                  <IconButton label={t('remove')} disabled={!!talking} onClick={() => (change((l) => l.filter((y) => y.key !== x.key)), stay())}>
                    <Trash2 className="size-4" />
                  </IconButton>
                </div>
              ) : talking?.at === i ? (
                <Booth show={id} before={pieces[i - 1]} next={pieces[i + 1]} take={{ after: pieces[i - 1]?.key ?? '', instead: x.key }} onClose={() => (setTalking(null), stay())} onDone={(key, long) => done(i, key, long, x)} />
              ) : (
                <Talk
                  base={base}
                  x={x}
                  at={at[i]}
                  before={isTalk(pieces[i - 1]) ? undefined : pieces[i - 1]}
                  next={isTalk(pieces[i + 1]) ? undefined : pieces[i + 1]}
                  here={waiting.includes(x.key)}
                  off={!!talking}
                  set={(o) => change((l) => l.map((y) => (y.key === x.key ? { ...y, ...o } : y)))}
                  again={() => setTalking({ at: i, again: true })}
                  remove={async () => {
                    if (!(await confirm({ title: t('remove_what_you_said'), action: t('remove'), danger: true }))) return
                    await forgetTake(x.key)
                    change((l) => l.filter((y) => y.key !== x.key))
                    stay()
                  }}
                />
              )}
            </li>
          ))}
          {!isTalk(pieces.at(-1)) && <li>{slot(pieces.length)}</li>}
        </ol>
        <Button className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => setPicking(pieces.length)}>
          {t('add_tracks')}
        </Button>
        <OnAir p={p} base={base} length={length} off={!pieces.length || !!behind || waiting.length > 0 || !!talking} refresh={() => q.refetch()} />
      </div>
      {picking !== null && (
        <SongPicker
          title={t('add_tracks')}
          onClose={() => setPicking(null)}
          actions={[
            {
              label: t('add'),
              run: (m) => change((l) => [...l, { key: newKey(), media_id: m.id, title: mediaTitle(m), artist: m.artist, length: m.length }]),
            },
          ]}
        />
      )}
    </Page>
  )
}

/** Where somebody talks. What comes before and after can be heard, to know what to say and in which tone. */
function Booth({ show, before, next, take, onClose, onDone }: { show: number; before?: ShowPiece; next?: ShowPiece; take: Pick<Take, 'after' | 'instead'>; onClose: () => void; onDone: (key: string, long: number) => void }) {
  const [rec, setRec] = useState<Recorder | null>(null)
  const now = useNow(200)
  const key = useRef(newKey())
  const live = useRef<Recorder | null>(null)
  const turn = useRef(0)
  const button = useRef<HTMLButtonElement>(null)
  useAwake(!!rec)
  useEffect(() => button.current?.focus(), [])
  // The page goes away: what was said so far stays on the device, and comes back with it.
  useEffect(() => () => (turn.current++, void live.current?.stop()), [])
  const start = async () => {
    const mine = ++turn.current
    try {
      const r = await Recorder.start({ key: key.current, show, ...take })
      if (mine !== turn.current) return void r.stop()
      live.current = r
      setRec(r)
    } catch {
      toast(t('the_microphone_isnt_available_or_permission'), 'error')
    }
  }
  const stop = async () => {
    live.current = null
    onDone(key.current, await rec!.stop())
  }
  const near = (x: ShowPiece) => ({ title: x.title ?? '', media_id: x.media_id ?? null })
  return (
    <section aria-label={t('talk_here')} className={cx('grid gap-4 rounded-panel p-4', rec ? 'bg-[#8f1d15] text-white' : 'border border-line bg-sunken')}>
      {!rec && before && !isTalk(before) && <Neighbor x={near(before)} end label={t('before_you')} />}
      <button ref={button} type="button" onClick={() => void (rec ? stop() : start())} className={cx('flex min-h-20 items-center justify-center gap-3 rounded-panel text-lg font-extrabold', rec ? 'bg-white text-[#8f1d15]' : 'bg-[#d32f25] text-white hover:brightness-110')}>
        {rec ? <Square className="size-5" /> : <Mic className="size-5" />}
        {rec ? t('stop_time', { time: clock((now - rec.since) / 1000) }) : t('start_recording')}
      </button>
      {rec && <Level get={rec.level} label={t('microphone_level')} />}
      {!rec && next && !isTalk(next) && <Neighbor x={near(next)} label={t('after_you')} />}
      {!rec && (
        <Button className="justify-self-start" onClick={onClose}>
          {t('cancel')}
        </Button>
      )}
    </section>
  )
}

const SECONDS = [0, 2, 4, 6, 8, 12, 16, 20]

function Talk({ base, x, at, before, next, here, off, set, again, remove }: { base: string; x: ShowPiece; at: number; before?: ShowPiece; next?: ShowPiece; here: boolean; off: boolean; set: (o: Partial<ShowPiece>) => void; again: () => void; remove: () => void }) {
  const s = useStation()
  const [stop, setStop] = useState<(() => void) | null>(null)
  const halt = useRef<(() => void) | null>(null)
  useEffect(() => () => halt.current?.(), [])
  const hear = () => {
    if (stop) return stop()
    const h = hearJoint(before, x, next, async (p) => (p.media_id ? `/api${s.base}/media/${p.media_id}/audio` : `/api${base}/voice/${p.key}`), () => ((halt.current = null), setStop(null)))
    halt.current = h
    setStop(() => h)
  }
  return (
    <div role="group" aria-label={t('you_talk')} className="grid gap-3 rounded-panel border-2 border-brand bg-surface p-4">
      <div className="flex flex-wrap items-center gap-2">
        <Mic className="size-4 shrink-0 text-brand" />
        <p className="min-w-0 flex-1">
          <span className="block text-sm font-semibold">{t('you_talk')}</span>
          <span className="num block text-note text-muted">
            {clock(at)} · {clock(x.length)}
            {here && ` · ${t('still_on_this_device')}`}
          </span>
        </p>
        <IconButton label={t('do_it_again')} disabled={off} onClick={again}>
          <RotateCcw className="size-4" />
        </IconButton>
        <IconButton label={t('remove')} disabled={off} onClick={remove}>
          <Trash2 className="size-4" />
        </IconButton>
      </div>
      <Button className="justify-self-start" variant="primary" disabled={here || off} icon={stop ? <Square className="size-4" /> : <Play className="size-4" />} onClick={hear}>
        {stop ? t('stop') : t('hear_it_with_the_tracks')}
      </Button>
      <div className="grid gap-3 sm:grid-cols-2">
        {before && <Over label={t('you_begin_over_the_end_of_the_track')} none={t('no_i_begin_when_it_ends')} each={(n) => t('n_seconds_before_it_ends', { n })} value={x.over ?? 0} onChange={(over) => set({ over })} />}
        {next && <Over label={t('the_next_track_begins_under_you')} none={t('no_it_starts_when_i_finish')} each={(n) => t('the_last_n_seconds', { n })} value={x.under ?? 0} onChange={(under) => set({ under })} />}
      </div>
    </div>
  )
}
const Over = ({ label, none, each, value, onChange }: { label: string; none: string; each: (n: number) => string; value: number; onChange: (n: number) => void }) => (
  <Field label={label}>
    <Select value={value} onChange={(e) => onChange(Number(e.target.value))}>
      {SECONDS.map((n) => (
        <option key={n} value={n}>
          {n ? each(n) : none}
        </option>
      ))}
    </Select>
  </Field>
)

/** The last step: one file, and the moment in which it goes on air. */
function OnAir({ p, base, length, off, refresh }: { p: PreparedShow; base: string; length: number; off: boolean; refresh: () => unknown }) {
  const s = useStation()
  const { run, busy } = useAction()
  const tz = s.overview?.station.timezone
  const [when, setWhen] = useState(p.air_at ? wall(new Date(p.air_at), tz) : '')
  const making = p.state === 'waiting' || p.state === 'making'
  const make = (air_at: string | null) => run('make', () => api.post(base + '/make', { air_at }).then(refresh))
  return (
    <Panel title={t('put_it_together')}>
      <div className="grid gap-4">
        <p className="num text-sm text-muted">{t('the_show_lasts_about_time', { time: clock(length) })}</p>
        {p.state === 'failed' && <Notice tone="lamp">{p.error}</Notice>}
        {making && (
          <div role="status" className="grid gap-2 text-sm">
            <p>{p.state === 'waiting' ? t('it_waits_for_its_turn') : t('it_is_being_put_together_percent', { n: p.progress })}</p>
            <Meter progress value={p.progress} max={100} label={t('put_it_together')} />
          </div>
        )}
        {p.state === 'ready' && (
          <div className="grid gap-3">
            {p.error && <Notice tone="lamp">{p.error}</Notice>}
            <Notice tone={p.changed ? 'amber' : 'ok'}>{p.changed ? t('you_changed_it_after_it_was_made') : p.aired_at ? t('it_went_on_air_at', { when: `${dayShort(p.aired_at, tz)} ${hour(p.aired_at, tz)}` }) : p.air_at ? t('it_goes_on_air_at', { when: `${dayShort(p.air_at, tz)} ${hour(p.air_at, tz)}` }) : t('it_is_ready_choose_when')}</Notice>
            <audio controls preload="none" className="w-full" aria-label={t('hear_the_whole_show')} src={`/api${s.base}/media/${p.media_id}/audio?v=${p.length}`} />
          </div>
        )}
        {s.can('playlists') ? (
          <form
            className="grid gap-3 sm:flex sm:items-end"
            onSubmit={(e) => {
              e.preventDefault()
              void make(when ? instant(when, tz).toISOString() : null)
            }}
          >
            <Field label={t('when_it_goes_on_air')} className="sm:w-64">
              <Input type="datetime-local" required value={when} onChange={(e) => setWhen(e.target.value)} />
            </Field>
            <Button type="submit" variant="primary" icon={<CalendarClock className="size-4" />} disabled={off || making} busy={busy === 'make'}>
              {t('put_it_on_air_then')}
            </Button>
          </form>
        ) : (
          <p className="text-sm text-muted">{t('who_looks_after_the_schedule_chooses')}</p>
        )}
        <div className="flex flex-wrap gap-2">
          {(p.state !== 'ready' || p.changed) && (
            <Button disabled={off || making} onClick={() => void make(p.air_at && !p.aired_at ? p.air_at : null)}>
              {t('only_put_it_together')}
            </Button>
          )}
          {p.state === 'ready' && p.air_at && !p.aired_at && s.can('playlists') && <Button onClick={() => void make(null).then(() => setWhen(''))}>{t('take_it_off_the_schedule')}</Button>}
        </div>
      </div>
    </Panel>
  )
}
