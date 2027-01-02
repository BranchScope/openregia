import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronsLeft, Copy, Maximize2, Mic, Minus, Pause, Play, Plus, Redo2, Scissors, Square, Trash2, Undo2 } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useAwake, useStay } from '@/lib/awake'
import { clock, dateTime, dec } from '@/lib/format'
import { mixerSupported } from '@/lib/mixer'
import { Recorder, forgetTake, newKey, soundOf, takesOf } from '@/lib/pieces'
import type { Take } from '@/lib/pieces'
import { copy, cut, edit, endOf, findClip, lineAt, lookAt, moment, move, ms, newTrack, place, reelLength, remove, shift, spot } from '@/lib/reel'
import type { Reel, ReelClip, ReelKind, ReelSource, ReelTrack } from '@/lib/reel'
import { ReelPlayer } from '@/lib/reel-player'
import { useNow, useStation } from '@/lib/station'
import type { Episode, Podcast } from '@/lib/types'
import { AUDIO, filesFromDrop, uploadFile } from '@/lib/upload'
import { Button, Checkbox, Dialog, Empty, ErrorBox, Field, Fold, FormDialog, IconButton, Input, Loading, Menu, Meter, Notice, NumberInput, Page, Panel, Segmented, Select, Switch, btn, cx, toast, useAction } from '@/ui'
import { Meter as Level } from '@/ui/console'
import { BoxDialog } from '@/ui/box'
import { Moment } from '@/ui/moment'
import { busyTyping } from '@/ui/pads'
import { ReelLine } from '@/ui/reel-line'
import type { LineHandle } from '@/ui/reel-line'
import { SongPicker, mediaTitle } from '@/ui/song-picker'

const KINDS: ReelKind[] = ['voice', 'music', 'effects']

export function ReelPage() {
  const s = useStation()
  const id = Number(useParams().id)
  const base = `${s.base}/reels/${id}`
  const q = useQuery({ queryKey: [s.id, 'reels', id], queryFn: () => api.get<Reel>(base), staleTime: Infinity, gcTime: 0, refetchOnWindowFocus: false })
  if (q.error) return <ErrorBox error={q.error} retry={() => void q.refetch()} />
  return q.data ? <Desk key={`${id} ${q.dataUpdatedAt}`} first={q.data} base={base} again={() => void q.refetch()} /> : <Loading />
}

interface Past {
  was: ReelTrack[][]
  now: ReelTrack[]
  next: ReelTrack[][]
  /** What the last change was about: a slider that moves is one change, not a hundred. */
  of: string
  at: number
}

function Desk({ first, base, again }: { first: Reel; base: string; again: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [r, setR] = useState(first)
  const [title, setTitle] = useState(first.title)
  const [h, setH] = useState<Past>({ was: [], now: first.tracks, next: [], of: '', at: 0 })
  const tracks = h.now
  const [draft, setDraft] = useState<ReelTrack[] | null>(null)
  const [clip, setClip] = useState<string>()
  const [track, setTrack] = useState<string | undefined>(first.tracks[0]?.key)
  const [only, setOnly] = useState<Set<string>>(() => new Set())
  const [adding, setAdding] = useState<'music' | 'recordings' | 'box' | 'room'>()
  const [arriving, setArriving] = useState<{ name: string; part: number }>()
  const [waiting, setWaiting] = useState(0) // voices that are only on this device
  const [behind, setBehind] = useState(false)
  const [old, setOld] = useState(false)
  const [, paint] = useState(0)
  const line = useRef<LineHandle>(null)
  const files = useRef<HTMLInputElement>(null)
  const { run, busy } = useAction()
  const alive = useRef(true)
  const player = useMemo(() => new ReelPlayer(base, () => alive.current && paint((n) => n + 1)), [base])
  useEffect(() => ((alive.current = true), () => ((alive.current = false), player.close())), [player])
  useEffect(() => player.set(tracks, only), [player, tracks, only])

  // ---- what changes goes to the server at once. One request at a time, and the last one wins.
  const saved = useRef({ rev: first.rev, title: first.title, tracks: first.tracks })
  const want = useRef({ title: first.title, tracks: first.tracks })
  const saving = useRef(false)
  const save = useCallback(async () => {
    if (saving.current) return
    saving.current = true
    while (want.current.tracks !== saved.current.tracks || want.current.title !== saved.current.title) {
      const now = { ...want.current }
      try {
        const x = await api.put<Reel>(base, { ...now, rev: saved.current.rev })
        saved.current = { rev: x.rev, ...now }
        setBehind(false)
        setR((o) => ({ ...x, tracks: o.tracks }))
      } catch (e: any) {
        setBehind(true)
        if (e.code === 'old') {
          setOld(true)
          break
        }
        if (!alive.current) break
        if (e.status >= 400 && e.status < 500 && e.status !== 401 && e.status !== 429) {
          toast(e.message, 'error')
          break
        }
        await new Promise((ok) => setTimeout(ok, 4000))
      }
    }
    saving.current = false
    void qc.invalidateQueries({ queryKey: [s.id, 'reels'], exact: true })
  }, [base]) // eslint-disable-line
  useEffect(() => {
    want.current.tracks = tracks
    void save()
  }, [tracks, save])

  /** of: what it is about, when many changes in a row are one for who goes back. */
  const change = useCallback((f: ReelTrack[] | ((l: ReelTrack[]) => ReelTrack[]), of = '') => {
    setH((o) => {
      const now = typeof f === 'function' ? f(o.now) : f
      if (now === o.now) return o
      const same = of && of === o.of && Date.now() - o.at < 1500
      return { was: same ? o.was : [...o.was.slice(-199), o.now], now, next: [], of, at: Date.now() }
    })
  }, [])
  const undo = () => setH((o) => (o.was.length ? { was: o.was.slice(0, -1), now: o.was.at(-1)!, next: [o.now, ...o.next], of: '', at: 0 } : o))
  const redo = () => setH((o) => (o.next.length ? { was: [...o.was, o.now], now: o.next[0], next: o.next.slice(1), of: '', at: 0 } : o))

  // ---- adding
  const put = useCallback(
    async (src: ReelSource, o: { title: string; kind?: ReelKind; track?: string; at?: number; from?: number }) => {
      const l = await lookAt(base, src)
      const from = ms(o.from ?? l.from)
      const c: ReelClip = { ...src, key: newKey(), title: o.title, at: 0, from, length: ms(Math.max(0.05, l.until - from)), level: l.level }
      const here = ms(player.time)
      change((was) => {
        const to = was.find((x) => x.key === o.track) ?? was.find((x) => x.kind === o.kind) ?? was[0]
        if (!to) {
          const fresh = { ...newTrack(o.kind ?? 'voice', t(o.kind ?? 'voice')), clips: [{ ...c, at: o.at ?? here }] }
          return [...was, fresh]
        }
        return place(was, to.key, { ...c, at: o.at ?? spot(to, here, c.length) })
      })
      setClip(c.key)
      return c
    },
    [base, change, player],
  )
  const bring = async (list: File[]) => {
    for (const f of list) {
      setArriving({ name: f.name, part: 0 })
      try {
        const sound = newKey()
        await uploadFile(f, `${base}/sounds/${sound}`, {}, (part) => setArriving({ name: f.name, part }))
        await put({ sound }, { title: f.name.replace(/\.[^.]+$/, ''), track })
      } catch (e: any) {
        toast(e.message, 'error')
      }
    }
    setArriving(undefined)
  }

  // ---- the voice. It is written on this device while it is recorded, and leaves as soon as it can.
  const mine = -first.id // next to those of the shows in pieces
  const sending = useRef(false)
  const send = useCallback(async () => {
    if (sending.current) return
    sending.current = true
    try {
      for (let takes: Take[]; alive.current && (takes = await takesOf(mine)).length; ) {
        setWaiting(takes.length)
        const x = takes[0]
        const sound = await soundOf(x).catch(() => null)
        try {
          if (sound?.size) {
            const at = JSON.parse(x.after || '{}') as { at?: number; track?: string; late?: number }
            await uploadFile(new File([sound], 'voice'), `${base}/sounds/${x.key}`, { voice: '1' }, () => undefined)
            await put({ sound: x.key }, { title: t('voice'), kind: 'voice', track: at.track, at: at.at ?? 0, from: at.late ?? 0 })
          }
          await forgetTake(x.key)
        } catch (e: any) {
          if (!(e.status >= 400 && e.status < 500) || e.status === 401 || e.status === 429) {
            await new Promise((ok) => setTimeout(ok, 4000))
            continue
          }
          toast(e.message, 'error')
          await forgetTake(x.key)
        }
      }
    } finally {
      sending.current = false
      if (alive.current) setWaiting(0)
    }
  }, [base, mine, put])
  useEffect(() => void send(), [send])
  const [rec, setRec] = useState<{ r: Recorder; at: number; track: string }>()
  const [along, setAlong] = useState(false)
  const live = useRef<Recorder | null>(null)
  useEffect(() => () => void live.current?.stop(), [])
  useAwake(!!rec || player.state === 'on')
  const record = () =>
    run('rec', async () => {
      let to = tracks.find((x) => x.key === track && x.kind === 'voice') ?? tracks.find((x) => x.kind === 'voice')
      if (!to) change((l) => [...l, (to = newTrack('voice', t('voice')))])
      if (!along) player.stop()
      const at = { at: ms(player.time), track: to!.key, late: 0 }
      if (along) {
        await player.play()
        at.late = ms(player.late)
      }
      const take = { key: newKey(), show: mine, after: '' }
      // Where it goes is known only when the microphone opens, and it is written down with the first second.
      const x = await Recorder.start({
        ...take,
        get after() {
          return JSON.stringify(along ? { ...at, at: ms(player.time) } : at)
        },
      }).catch(() => {
        player.stop()
        throw new Error(t('the_microphone_isnt_available_or_permission'))
      })
      if (!alive.current) return void x.stop()
      live.current = x
      setRec({ r: x, at: along ? ms(player.time) : at.at, track: to!.key })
    })
  const stopRec = async () => {
    live.current = null
    await rec!.r.stop()
    player.stop()
    setRec(undefined)
    void send()
  }
  useStay(behind || !!rec || waiting > 0 || !!arriving)

  // ---- what is done with the chosen clip
  const chosen = findClip(tracks, clip)
  const here = () => ms(player.time)
  const cutHere = () => {
    const at = here()
    const inside = chosen && at > chosen.clip.at && at < endOf(chosen.clip)
    const l = inside ? cut(tracks, at, clip) : tracks.map((x) => (x.key === (chosen?.track.key ?? track) ? cut([x], at)[0] : x))
    if (l.every((x, i) => x === tracks[i])) return toast(t('put_the_line_over_a_sound'), 'error')
    change(l)
    setClip(l.flatMap((x) => x.clips).find((c) => c.at === at && (!inside || chosen.track.clips.every((y) => y.key !== c.key)))?.key)
  }
  /** What was chosen goes away with its buttons: who uses the keyboard goes on from the panels, and not from the top of the page. */
  const panels = useRef<HTMLDivElement>(null)
  const leaves = useRef(false)
  useEffect(() => {
    if (leaves.current && (!document.activeElement || document.activeElement === document.body)) panels.current?.focus({ preventScroll: true })
    leaves.current = false
  }, [tracks])
  const drop = (close: boolean) => {
    if (!chosen) return
    leaves.current = true
    const next = chosen.track.clips[chosen.track.clips.indexOf(chosen.clip) + 1]
    change(remove(tracks, clip!, close))
    setClip(next?.key)
  }
  const twin = () => {
    if (!chosen) return
    const [l, key] = copy(tracks, clip!)
    change(l)
    setClip(key)
  }
  const toggle = () => (player.state === 'off' ? void player.play() : player.stop())
  const seek = (at: number) => (player.seek(ms(at)), line.current?.show(at))
  const keys = useRef<(e: KeyboardEvent) => void>(() => undefined)
  keys.current = (e) => {
    if (busyTyping() || rec || e.altKey) return
    const el = document.activeElement
    const onClip = el?.matches('[data-clip]')
    const ctrl = e.ctrlKey || e.metaKey
    const k = e.key.toLowerCase()
    const far = e.shiftKey ? 1 : 0.1
    if (/^( |enter)$/.test(k) && !onClip && el?.matches('button, a, summary, input, [role=slider]')) return
    if (k.startsWith('arrow') && el?.matches('input, [role=slider]')) return
    const go = ctrl
      ? { z: e.shiftKey ? redo : undo, y: redo }[k]
      : {
          ' ': toggle,
          s: cutHere,
          d: twin,
          delete: () => drop(e.shiftKey),
          backspace: () => drop(e.shiftKey),
          arrowleft: () => (chosen ? change(move(tracks, clip!, chosen.clip.at - far), 'nudge' + clip) : seek(here() - far * 10)),
          arrowright: () => (chosen ? change(move(tracks, clip!, chosen.clip.at + far), 'nudge' + clip) : seek(here() + far * 10)),
          escape: () => setClip(undefined),
          home: () => seek(0),
          end: () => seek(reelLength(tracks)),
          '+': () => line.current?.zoom(1.5),
          '=': () => line.current?.zoom(1.5),
          '-': () => line.current?.zoom(1 / 1.5),
          '0': () => line.current?.fit(),
        }[k]
    if (!go) return
    e.preventDefault()
    go()
  }
  useEffect(() => {
    const f = (e: KeyboardEvent) => keys.current(e)
    addEventListener('keydown', f)
    return () => removeEventListener('keydown', f)
  }, [])

  const shown = draft ?? tracks
  const active = tracks.find((x) => x.key === track)
  return (
    <Page
      title={r.title}
      intro={t('editing_desk_page_intro')}
      actions={
        <Menu
          label={t('add_a_sound')}
          button={
            <span className={btn('primary')}>
              <Plus className="size-4" />
              {t('add_a_sound')}
            </span>
          }
          items={[
            { label: t('from_your_music'), onClick: () => setAdding('music') },
            (s.can('podcasts') || s.can('streamers')) && { label: t('from_a_recorded_show'), onClick: () => setAdding('recordings') },
            { label: t('from_the_box_of_effects'), onClick: () => setAdding('box') },
            { label: t('a_file_of_this_device'), onClick: () => files.current?.click() },
          ]}
        />
      }
    >
      <input
        ref={files}
        type="file"
        accept={AUDIO}
        multiple
        hidden
        onChange={(e) => {
          void bring([...(e.target.files ?? [])])
          e.target.value = ''
        }}
      />
      <div className="grid gap-5">
        {old && (
          <Notice tone="lamp" action={<Button small onClick={again}>{t('load_it_again')}</Button>}>
            {t('somebody_else_changed_this_piece')}
          </Notice>
        )}
        {behind && !old && <Notice tone="amber">{t('the_line_is_down_it_is_kept')}</Notice>}
        {waiting > 0 && <Notice tone="amber">{t('voices_are_leaving_this_device')}</Notice>}
        {arriving && (
          <div role="status" className="grid gap-2 text-sm">
            <p>{t('name_is_arriving', { name: arriving.name })}</p>
            <Meter progress value={Math.round(arriving.part * 100)} max={100} label={t('name_is_arriving', { name: arriving.name })} />
          </div>
        )}
        <section aria-label={t('the_tracks')} className="min-w-0 overflow-hidden rounded-panel bg-surface">
          {rec ? (
            <Writing r={rec.r} stop={() => void stopRec()} />
          ) : (
            <div role="toolbar" aria-label={t('the_desk')} className="flex flex-wrap items-center gap-1 p-2">
              <IconButton label={t('back_to_the_beginning')} onClick={() => seek(0)}>
                <ChevronsLeft className="size-5" />
              </IconButton>
              <Button variant="primary" className="min-w-28" busy={player.state === 'wait'} icon={player.state === 'on' ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={toggle}>
                {t(player.state === 'on' ? 'pause' : 'listen')}
              </Button>
              <Now player={player} length={reelLength(tracks)} />
              <span className="mx-1 h-6 w-px bg-line max-sm:hidden" />
              <Button icon={<Scissors className="size-4" />} onClick={cutHere}>
                {t('cut_here')}
              </Button>
              <IconButton label={t('undo')} disabled={!h.was.length} onClick={undo}>
                <Undo2 className="size-5" />
              </IconButton>
              <IconButton label={t('redo')} disabled={!h.next.length} onClick={redo}>
                <Redo2 className="size-5" />
              </IconButton>
              <span className="mx-1 h-6 w-px bg-line max-sm:hidden" />
              <IconButton label={t('see_it_from_farther')} onClick={() => line.current?.zoom(1 / 1.5)}>
                <Minus className="size-5" />
              </IconButton>
              <IconButton label={t('see_it_from_closer')} onClick={() => line.current?.zoom(1.5)}>
                <Plus className="size-5" />
              </IconButton>
              <IconButton label={t('see_the_whole_piece')} onClick={() => line.current?.fit()}>
                <Maximize2 className="size-4" />
              </IconButton>
              <span className="flex flex-1 flex-wrap items-center justify-end gap-x-3 gap-y-1">
                <Checkbox checked={along} onChange={setAlong} label={t('hear_the_rest_while_you_talk')} />
                <Button variant="lamp" busy={busy === 'rec'} disabled={!mixerSupported()} icon={<Mic className="size-4" />} onClick={() => void record()}>
                  {t('record_your_voice')}
                </Button>
              </span>
            </div>
          )}
          <div
            onDragOver={(e) => e.dataTransfer.types.includes('Files') && e.preventDefault()}
            onDrop={(e) => {
              if (!e.dataTransfer.types.includes('Files')) return
              e.preventDefault()
              void filesFromDrop(e.dataTransfer).then((l) => bring(l.map((x) => x.file)))
            }}
          >
            <ReelLine
              ref={line}
              base={base}
              tracks={shown}
              onDraft={setDraft}
              onChange={change}
              clip={clip}
              track={track}
              onClip={(key) => {
                setClip(key)
                const f = findClip(tracks, key)
                if (f) setTrack(f.track.key)
              }}
              onTrack={(key) => {
                setTrack(key)
                setClip(undefined)
              }}
              only={only}
              onOnly={(key) => setOnly((o) => (o.has(key) ? new Set([...o].filter((x) => x !== key)) : new Set([...o, key])))}
              onMute={(key) => change((l) => l.map((x) => (x.key === key ? { ...x, mute: !x.mute } : x)))}
              time={() => player.time}
              playing={player.state === 'on'}
              onSeek={(at) => player.seek(ms(at))}
              writing={rec && { track: rec.track, at: rec.at, since: rec.r.since }}
            />
          </div>
          <div className="flex flex-wrap gap-2 p-2">
            <Menu label={t('one_more_track')} button={<span className={btn('soft', true)}><Plus className="size-4" />{t('one_more_track')}</span>} items={KINDS.map((k) => ({ label: t(k), disabled: tracks.length >= 12, onClick: () => change((l) => [...l, newTrack(k, t(k))]) }))} />
            <Button small onClick={() => setAdding('room')}>
              {t('make_room_here')}
            </Button>
          </div>
        </section>
        <div ref={panels} tabIndex={-1} className="grid items-start gap-5 outline-none lg:grid-cols-2">
          {chosen ? (
            <ClipPanel key={chosen.clip.key} base={base} c={chosen.clip} tr={chosen.track} tracks={tracks} change={change} here={here} cut={cutHere} twin={twin} drop={drop} />
          ) : active ? (
            <TrackPanel key={active.key} tr={active} tracks={tracks} change={change} gone={() => ((leaves.current = true), setTrack(undefined))} />
          ) : (
            <Panel>
              <Empty title={t('choose_a_sound_or_a_track')} />
            </Panel>
          )}
          <Finish r={r} base={base} set={setR} length={reelLength(tracks)} off={behind || old || waiting > 0 || !!rec} title={title} setTitle={setTitle} saveTitle={() => ((want.current.title = title.trim() || r.title), void save())} />
        </div>
        <Fold title={t('keys_of_the_desk')}>
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 text-sm [&_dt]:font-semibold">
            {[
              [t('space'), t('listen_and_pause')],
              ['S', t('cut_here')],
              [t('arrows'), t('keys_arrows_body')],
              [t('delete_key'), t('keys_delete_body')],
              ['D', t('duplicate')],
              ['Ctrl Z', t('undo')],
              ['Ctrl ⇧ Z', t('redo')],
              ['+ −', t('keys_zoom_body')],
            ].map(([k, v]) => (
              <div key={k} className="contents">
                <dt>{k}</dt>
                <dd>{v}</dd>
              </div>
            ))}
          </dl>
        </Fold>
      </div>
      {adding === 'music' && (
        <SongPicker
          title={t('from_your_music')}
          onClose={() => setAdding(undefined)}
          actions={[
            {
              label: t('add'),
              run: (m) => put({ media: m.id }, { title: mediaTitle(m), kind: m.length < 20 ? 'effects' : 'music', track: active && active.kind !== 'voice' ? active.key : undefined }),
            },
          ]}
        />
      )}
      {adding === 'recordings' && <Recordings onClose={() => setAdding(undefined)} put={(x, name) => put({ recording: x }, { title: name, kind: 'voice' })} />}
      {adding === 'box' && (
        <BoxDialog
          onClose={() => setAdding(undefined)}
          take={async (id, name) => {
            const sound = newKey()
            await api.post(`${base}/effects/${id}?key=${sound}`)
            await put({ sound }, { title: name, kind: id.startsWith('bed_') ? 'music' : 'effects' })
          }}
        />
      )}
      {adding === 'room' && (
        <Room
          at={here()}
          onClose={() => setAdding(undefined)}
          run={(by) => change((l) => shift(l, here(), by))}
        />
      )}
    </Page>
  )
}

/** The moment of the piece, that moves without drawing the page again. */
function Now({ player, length }: { player: ReelPlayer; length: number }) {
  const ref = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    let id = 0
    const step = () => {
      if (ref.current) ref.current.textContent = moment(player.time)
      id = requestAnimationFrame(step)
    }
    step()
    return () => cancelAnimationFrame(id)
  }, [player])
  return (
    <span className="num px-2 text-sm">
      <span ref={ref} className="inline-block min-w-14 font-bold" data-now /> <span className="text-muted">/ {moment(length)}</span>
    </span>
  )
}

function Writing({ r, stop }: { r: Recorder; stop: () => void }) {
  const now = useNow(200)
  return (
    <div className="flex flex-wrap items-center gap-3 bg-[#8f1d15] p-3 text-white">
      <button type="button" autoFocus onClick={stop} className="flex min-h-12 items-center gap-3 rounded-ctl bg-white px-5 font-extrabold text-[#8f1d15]">
        <Square className="size-5" />
        {t('stop_time', { time: clock((now - r.since) / 1000) })}
      </button>
      <div className="min-w-40 flex-1">
        <Level get={r.level} label={t('microphone_level')} />
      </div>
    </div>
  )
}

const Db = ({ value, onChange, label }: { value: number; onChange: (v: number) => void; label: string }) => (
  <label className="grid gap-1.5 text-sm font-semibold">
    <span className="flex justify-between gap-3">
      {label}
      <span className="num font-normal text-muted">{`${value > 0 ? '+' : ''}${dec(value)} dB`}</span>
    </span>
    <input type="range" className="w-full accent-(--c-brand)" min={-30} max={12} step={0.5} value={value} aria-label={label} aria-valuetext={`${dec(value)} dB`} onChange={(e) => onChange(Number(e.target.value))} onDoubleClick={() => onChange(0)} />
  </label>
)

type Change = (f: ReelTrack[] | ((l: ReelTrack[]) => ReelTrack[]), of?: string) => void

function ClipPanel({ base, c, tr, tracks, change, here, cut, twin, drop }: { base: string; c: ReelClip; tr: ReelTrack; tracks: ReelTrack[]; change: Change; here: () => number; cut: () => void; twin: () => void; drop: (close: boolean) => void }) {
  const set = (o: Partial<ReelClip>, of = '') => change((l) => edit(l, c.key, o), of && of + c.key)
  return (
    <Panel title={<span className="wrap-anywhere">{c.title}</span>}>
      <div className="grid gap-4">
        <div className="grid grid-cols-2 gap-4">
          <Field label={t('it_begins_at')}>
            <Moment value={c.at} onValue={(at) => set({ at })} />
          </Field>
          <Field label={t('it_lasts')}>
            <Moment value={c.length} onValue={(v) => void lookAt(base, c).then((l) => set({ length: Math.max(0.05, Math.min(v, Math.max(c.length, l.length - c.from))) }))} />
          </Field>
          <Field label={t('fade_in')}>
            <NumberInput value={c.in ?? 0} unit="s" onValue={(v) => set({ in: Math.max(0, v ?? 0) }, 'in')} />
          </Field>
          <Field label={t('fade_out')}>
            <NumberInput value={c.out ?? 0} unit="s" onValue={(v) => set({ out: Math.max(0, v ?? 0) }, 'out')} />
          </Field>
        </div>
        <Db label={t('volume')} value={c.gain ?? 0} onChange={(gain) => set({ gain }, 'gain')} />
        <Field label={t('track_of_the_desk')}>
          <Select value={tr.key} onChange={(e) => change((l) => move(l, c.key, c.at, e.target.value))}>
            {tracks.map((x) => (
              <option key={x.key} value={x.key}>
                {x.name}
              </option>
            ))}
          </Select>
        </Field>
        <div className="flex flex-wrap gap-2">
          <Button small icon={<Scissors className="size-4" />} onClick={cut}>
            {t('cut_here')}
          </Button>
          <Button small icon={<Copy className="size-4" />} onClick={twin}>
            {t('duplicate')}
          </Button>
          <Button
            small
            onClick={() => {
              const at = ms(c.from + Math.max(0, Math.min(c.length, here() - c.at)))
              set({ line: [...(c.line ?? []).filter((p) => Math.abs(p.t - at) > 0.01), { t: at, v: lineAt(c.line ?? [], at) }].sort((a, b) => a.t - b.t) })
            }}
          >
            {t('volume_point_here')}
          </Button>
          {!!c.line?.length && (
            <Button small onClick={() => set({ line: [] })}>
              {t('same_volume_all_along')}
            </Button>
          )}
          <Button small variant="danger" icon={<Trash2 className="size-4" />} onClick={() => drop(false)}>
            {t('remove')}
          </Button>
          <Button small variant="danger" onClick={() => drop(true)}>
            {t('remove_and_close_the_gap')}
          </Button>
        </div>
      </div>
    </Panel>
  )
}

function TrackPanel({ tr, tracks, change, gone }: { tr: ReelTrack; tracks: ReelTrack[]; change: Change; gone: () => void }) {
  const set = (o: Partial<ReelTrack>, of = '') => change((l) => l.map((x) => (x.key === tr.key ? { ...x, ...o } : x)), of && of + tr.key)
  const [name, setName] = useState(tr.name)
  const i = tracks.indexOf(tr)
  const go = (by: number) => change((l) => l.with(i, l[i + by]).with(i + by, l[i]))
  return (
    <Panel title={t('track_named', { name: tr.name })}>
      <div className="grid gap-4">
        <div className="grid grid-cols-2 gap-4">
          <Field label={t('name')}>
            <Input value={name} maxLength={60} onChange={(e) => setName(e.target.value)} onBlur={() => (name.trim() ? name !== tr.name && set({ name: name.trim() }) : setName(tr.name))} />
          </Field>
          <Field label={t('what_is_on_it')}>
            <Select value={tr.kind} onChange={(e) => set({ kind: e.target.value as ReelKind, under: e.target.value === 'music' })}>
              {KINDS.map((k) => (
                <option key={k} value={k}>
                  {t(k)}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        <Db label={t('volume')} value={tr.gain} onChange={(gain) => set({ gain }, 'gain')} />
        {tr.kind !== 'voice' && <Switch checked={!!tr.under} onChange={(under) => set({ under })} label={t('it_goes_down_under_the_voice')} help={t('it_goes_down_under_the_voice_help')} />}
        <div className="flex flex-wrap gap-2">
          <Button small disabled={!i} onClick={() => go(-1)}>
            {t('move_up')}
          </Button>
          <Button small disabled={i === tracks.length - 1} onClick={() => go(1)}>
            {t('move_down')}
          </Button>
          <Button small variant="danger" icon={<Trash2 className="size-4" />} onClick={() => (change((l) => l.filter((x) => x.key !== tr.key)), gone())}>
            {t('remove_the_track')}
          </Button>
        </div>
      </div>
    </Panel>
  )
}

interface Recording {
  id: number
  host: string
  at: string
  long: number
}
function Recordings({ onClose, put }: { onClose: () => void; put: (id: number, name: string) => Promise<unknown> }) {
  const s = useStation()
  const { run, busy } = useAction()
  const tz = s.overview?.station.timezone
  const q = useQuery({ queryKey: [s.id, 'reels', 'recordings'], queryFn: () => api.get<Recording[]>(s.base + '/reels/recordings') })
  return (
    <Dialog open onClose={onClose} title={t('from_a_recorded_show')} size="lg" footer={<Button onClick={onClose}>{t('close')}</Button>}>
      {q.error ? (
        <ErrorBox error={q.error} />
      ) : !q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Empty title={t('no_recorded_shows_yet')} />
      ) : (
        <ul>
          {q.data.map((x) => (
            <li key={x.id} className="flex items-center gap-3 border-b border-line/60 py-2 last:border-0">
              <p className="min-w-0 flex-1">
                <span className="block truncate text-sm font-semibold">{x.host}</span>
                <span className="num block text-note text-muted">{`${dateTime(x.at, tz)}, ${clock(x.long)}`}</span>
              </p>
              <Button small busy={busy === String(x.id)} onClick={() => void run(String(x.id), () => put(x.id, `${x.host}, ${dateTime(x.at, tz)}`)).then((ok) => ok && onClose())}>
                {t('add')}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Dialog>
  )
}

function Room({ at, run, onClose }: { at: number; run: (by: number) => void; onClose: () => void }) {
  const [by, setBy] = useState<number | null>(10)
  return (
    <FormDialog open onClose={onClose} size="sm" title={t('make_room_here')} action={t('make_room')} onSubmit={async () => run(by ?? 0)}>
      <p className="text-sm text-muted">{t('make_room_here_body', { at: moment(at) })}</p>
      <Field label={t('how_much_room')} className="mt-4">
        <NumberInput autoFocus unit="s" value={by} onValue={setBy} />
      </Field>
    </FormDialog>
  )
}

/** The last step: one file, and where it goes. */
function Finish({ r, base, set, length, off, title, setTitle, saveTitle }: { r: Reel; base: string; set: (r: (o: Reel) => Reel) => void; length: number; off: boolean; title: string; setTitle: (v: string) => void; saveTitle: () => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  const making = r.state === 'waiting' || r.state === 'making'
  const [goal, setGoal] = useState<'library' | 'episode'>(r.goal || (s.can('media') ? 'library' : 'episode'))
  const pods = useQuery({ queryKey: [s.id, 'podcasts'], queryFn: () => api.get<Podcast[]>(s.base + '/podcasts'), enabled: s.can('podcasts') && goal === 'episode' }).data?.filter((p) => p.source === 'manual')
  const [pod, setPod] = useState(r.podcast_id ?? 0)
  const to = pod || pods?.[0]?.id || 0
  const [into, setInto] = useState(r.episode_id ?? 0)
  const eps = useQuery({ queryKey: [s.id, 'episodes', to], queryFn: () => api.get<Episode[]>(`${s.base}/podcasts/${to}/episodes`), enabled: goal === 'episode' && !!to }).data
  useEffect(() => {
    if (!making) return
    const id = setInterval(() => void api.get<Reel>(base).then((x) => set((o) => ({ ...x, tracks: o.tracks, changed: o.changed || x.changed })), () => undefined), 1500)
    return () => clearInterval(id)
  }, [making, base, set])
  useEffect(() => {
    if (r.episode_id) setInto(r.episode_id)
  }, [r.episode_id])
  const make = () => run('make', async () => {
    const x = await api.post<Reel>(base + '/make', goal === 'library' ? { goal } : { goal, podcast: to, episode: into || null })
    set((o) => ({ ...x, tracks: o.tracks }))
  })
  const where: ReactNode =
    r.goal === 'library' ? (
      <Link className="font-semibold underline" to={s.link(`media?q=${encodeURIComponent(r.path.split('/').pop() ?? '')}`)}>
        {r.path}
      </Link>
    ) : (
      <Link className="font-semibold underline" to={s.link('podcasts/' + r.podcast_id)}>
        {r.episode}
      </Link>
    )
  return (
    <Panel title={t('the_finished_piece')}>
      <div className="grid gap-4">
        <Field label={t('title')}>
          <Input value={title} maxLength={120} onChange={(e) => setTitle(e.target.value)} onBlur={saveTitle} />
        </Field>
        {s.can('media') && s.can('podcasts') && (
          <Segmented
            label={t('where_it_goes')}
            value={goal}
            onChange={setGoal}
            options={[
              { value: 'library', label: t('in_your_music') },
              { value: 'episode', label: t('in_a_podcast') },
            ]}
          />
        )}
        {goal === 'episode' &&
          (pods && !pods.length ? (
            <Notice tone="amber" action={<Link className={btn('soft', true)} to={s.link('podcasts')}>{t('podcasts')}</Link>}>
              {t('there_is_no_podcast_yet')}
            </Notice>
          ) : (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('podcast')}>
                <Select value={to} onChange={(e) => (setPod(Number(e.target.value)), setInto(0))}>
                  {pods?.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.title}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('episode')} help={into ? t('its_sound_is_replaced') : undefined}>
                <Select value={into} onChange={(e) => setInto(Number(e.target.value))}>
                  <option value={0}>{t('a_new_episode_as_a_draft')}</option>
                  {eps?.slice(0, 100).map((e) => (
                    <option key={e.id} value={e.id}>
                      {e.title}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
          ))}
        {goal === 'episode' && r.music && <Notice tone="neutral">{t('there_is_music_of_others_in_it')}</Notice>}
        {r.state === 'failed' && <Notice tone="lamp">{r.error}</Notice>}
        {making && (
          <div role="status" className="grid gap-2 text-sm">
            <p>{r.state === 'waiting' ? t('it_waits_for_its_turn') : t('it_is_being_put_together_percent', { n: r.progress })}</p>
            <Meter progress value={r.progress} max={100} label={t('the_finished_piece')} />
          </div>
        )}
        {r.state === 'ready' && (
          <div className="grid gap-3">
            <Notice tone={r.changed ? 'amber' : 'ok'}>
              {r.changed ? t('you_changed_it_after_it_was_made') : r.goal === 'library' ? t('it_is_in_your_music') : r.draft ? t('it_is_a_draft_of_the_podcast') : t('it_is_in_the_episode')} {where}
            </Notice>
            <audio controls preload="none" className="w-full" aria-label={t('the_finished_piece')} src={`/api${s.base}/${r.goal === 'library' ? `media/${r.media_id}/audio` : `podcasts/${r.podcast_id}/episodes/${r.episode_id}/audio`}?v=${r.updated_at}${r.length}`} />
          </div>
        )}
        <Button variant="primary" className={cx('justify-self-start')} busy={busy === 'make'} disabled={off || making || !length || (goal === 'episode' && !to)} onClick={() => void make()}>
          {t(r.state === 'ready' ? 'make_the_piece_again' : 'finish_the_piece')}
        </Button>
        <p className="text-note text-muted">{t('finish_the_piece_body')}</p>
      </div>
    </Panel>
  )
}
