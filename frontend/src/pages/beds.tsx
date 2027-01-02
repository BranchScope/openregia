import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Gift, Minus, MoreVertical, Music2, Pencil, Play, Plus, Repeat, Square, Trash2, Wand2 } from 'lucide-react'
import { useEffect, useMemo, useReducer, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { BedPlayer } from '@/lib/bed-player'
import type { Bed, BedSound } from '@/lib/bed-player'
import { lang, t } from '@/lib/i18n'
import { lookAt, moment, ms } from '@/lib/reel'
import type { Look } from '@/lib/reel'
import { useStation } from '@/lib/station'
import { Button, Checkbox, Empty, ErrorBox, Field, FormDialog, IconButton, Input, Loading, Menu, Page, Panel, Tag, confirm, cx, useAction, useForm } from '@/ui'
import { BoxDialog } from '@/ui/box'
import { useCanvas } from '@/ui/canvas'
import { Moment } from '@/ui/moment'
import { COLORS } from '@/ui/pads'
import { SongPicker, mediaTitle } from '@/ui/song-picker'

type Draft = Partial<Bed> & Pick<Bed, 'media_id' | 'title' | 'length' | 'start' | 'loop_from' | 'loop_to' | 'hit' | 'bar'>
type Marks = Pick<Bed, 'start' | 'loop_from' | 'loop_to' | 'hit' | 'bar'>

/** Music for under the voice, that lasts as long as who talks. */
export function BedsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: [s.id, 'beds', 'desk'], queryFn: () => api.get<Bed[]>(s.base + '/studio/beds'), enabled: s.can('practice') })
  const [pick, setPick] = useState<'' | 'music' | 'box'>('')
  const [edit, setEdit] = useState<Draft | null>(null)
  const can = s.can('studio')
  const again = () => Promise.all(['beds', 'box'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
  if (q.error) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={5} />
  const beds = q.data
  const move = (i: number, by: number) => {
    const l = beds.map((b) => b.id)
    ;[l[i], l[i + by]] = [l[i + by], l[i]]
    void run('order', () => api.put(s.base + '/beds/order', l).then(again))
  }
  const add = can && (
    <div className="flex flex-wrap gap-2">
      <Button icon={<Gift className="size-4" />} onClick={() => setPick('box')}>
        {t('from_the_box')}
      </Button>
      <Button variant="primary" busy={busy === 'find'} icon={<Plus className="size-4" />} onClick={() => setPick('music')}>
        {t('from_your_music')}
      </Button>
    </div>
  )
  return (
    <Page title={t('music_beds')} intro={t('music_beds_intro')} actions={beds.length > 0 && add}>
      {busy === 'find' && (
        <p role="status" className="text-sm text-muted">
          {t('looking_for_the_points_of_the_bed')}
        </p>
      )}
      {!beds.length ? (
        <Panel>
          <Empty title={t('no_beds_yet')} icon={<Music2 />} action={add}>
            {t('no_beds_yet_help')}
          </Empty>
        </Panel>
      ) : (
        <Panel flush>
          <ul className="divide-y divide-line/60">
            {beds.map((b, i) => (
              <li key={b.id} className="flex items-center gap-3 px-5 py-4">
                <span aria-hidden className="size-9 shrink-0 rounded-ctl" style={{ background: b.color }} />
                <div className="grid min-w-0 flex-1 gap-0.5">
                  <p className="font-bold wrap-anywhere">{b.name || b.title}</p>
                  <p className="num flex flex-wrap items-center gap-x-4 gap-y-1 text-note text-muted">
                    <span className="inline-flex items-center gap-1.5">
                      <Repeat className="size-3.5" aria-hidden />
                      {t('goes_round_for', { time: moment(b.loop_to - b.loop_from) })}
                    </span>
                    {b.hit >= 0 ? <span>{t('closes_with_its_own_hit')}</span> : <Tag>{t('fades_out_at_the_end')}</Tag>}
                  </p>
                </div>
                {can && (
                  <>
                    <Button small icon={<Pencil className="size-4" />} onClick={() => setEdit(b)}>
                      {t('edit')}
                    </Button>
                    <Menu
                      label={t('actions_for_name', { name: b.name || b.title })}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        i > 0 && { label: t('move_up'), icon: <ArrowUp />, onClick: () => move(i, -1) },
                        i < beds.length - 1 && { label: t('move_down'), icon: <ArrowDown />, onClick: () => move(i, 1) },
                        {
                          label: t('delete'),
                          icon: <Trash2 />,
                          danger: true,
                          onClick: async () => {
                            if (await confirm({ title: t('delete_name_question', { name: b.name || b.title }), body: t('the_track_stays_in_your_music'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/beds/${b.id}`).then(again))
                          },
                        },
                      ]}
                    />
                  </>
                )}
              </li>
            ))}
          </ul>
        </Panel>
      )}
      {pick === 'music' && (
        <SongPicker
          title={t('choose_the_music_of_the_bed')}
          hint={t('choose_the_music_of_the_bed_help')}
          closeAfter
          onClose={() => setPick('')}
          actions={[
            {
              label: t('choose'),
              run: (m) =>
                void run('find', async () => {
                  setPick('')
                  const k = await api.post<Marks>(s.base + '/beds/find', { media_id: m.id })
                  setEdit({ media_id: m.id, title: mediaTitle(m), length: m.length, color: COLORS[beds.length % COLORS.length], ...k })
                }),
            },
          ]}
        />
      )}
      {pick === 'box' && <BoxDialog only="beds" onClose={() => (setPick(''), void again())} />}
      {edit && <BedForm b={edit} onClose={() => setEdit(null)} saved={again} />}
    </Page>
  )
}

function BedForm({ b, onClose, saved }: { b: Draft; onClose: () => void; saved: () => unknown }) {
  const s = useStation()
  const f = useForm({ name: '', volume: 1, under: 0.25, color: COLORS[0], ...b })
  const { v } = f
  const { run, busy } = useAction()
  const hear = useHearing(s.base)
  const last = useRef(v.hit >= 0 ? v.hit : Math.max(v.loop_to, v.length - 4)) // where the hit was, when it is taken away and given back
  if (v.hit >= 0) last.current = v.hit
  const marks: Marks = { start: v.start, loop_from: v.loop_from, loop_to: v.loop_to, hit: v.hit, bar: v.bar }
  const set = (o: Partial<Marks>) => f.setV((x) => ({ ...x, ...tidy({ ...x, ...o }, x.length) }))
  const body = { media_id: v.media_id, name: v.name, color: v.color, volume: v.volume, under: v.under, ...marks }
  const play = (from?: number) => void run('hear', () => hear.play({ ...body, id: 1 }, from))
  return (
    <FormDialog
      open
      size="lg"
      title={v.name || v.title}
      onClose={onClose}
      onSubmit={async () => {
        await (b.id ? api.put(`${s.base}/beds/${b.id}`, body) : api.post(s.base + '/beds', body))
        await saved()
        onClose()
      }}
    >
      <p className="max-w-[68ch] text-sm text-muted">{t('bed_marks_help')}</p>
      <BedWave base={s.base + '/beds'} media={v.media_id} v={marks} length={v.length} set={set} at={hear.at} on={hear.on} />
      <div className="flex flex-wrap items-center gap-2">
        {hear.on ? (
          <>
            <Button variant="primary" icon={<Square className="size-4" />} disabled={hear.on === 'closing'} onClick={() => hear.player()?.close()}>
              {t(v.hit >= 0 ? 'close_with_the_hit' : 'fade_out_now')}
            </Button>
            <Button onClick={() => hear.player()?.stop()}>{t('stop')}</Button>
          </>
        ) : (
          <>
            <Button variant="primary" busy={busy === 'hear'} icon={<Play className="size-4" />} onClick={() => play()}>
              {t('hear_the_bed')}
            </Button>
            <Button disabled={!!busy} icon={<Repeat className="size-4" />} onClick={() => play(Math.max(0, v.loop_to - v.start - 3))}>
              {t('hear_where_it_goes_round')}
            </Button>
          </>
        )}
        <Button
          className="ml-auto"
          busy={busy === 'find'}
          icon={<Wand2 className="size-4" />}
          onClick={() => void run('find', async () => set(await api.post<Marks>(s.base + '/beds/find', { media_id: v.media_id })))}
        >
          {t('find_the_points_again')}
        </Button>
      </div>
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <Field label={t('it_begins_at')}>
          <Moment digits={3} value={v.start} onValue={(x) => set({ start: x })} />
        </Field>
        <Field label={t('it_goes_round_from')}>
          <Moment digits={3} value={v.loop_from} onValue={(x) => set({ loop_from: x })} />
        </Field>
        <Field label={t('it_goes_round_until')}>
          <Moment digits={3} value={v.loop_to} onValue={(x) => set({ loop_to: x })} />
        </Field>
        <Field label={t('the_last_hit')}>
          <Moment digits={3} disabled={v.hit < 0} value={v.hit < 0 ? 0 : v.hit} onValue={(x) => set({ hit: x })} />
        </Field>
      </div>
      <Checkbox checked={v.hit < 0} onChange={(x) => set({ hit: x ? -1 : last.current })} label={t('it_has_no_last_hit')} />
      <Field label={t('length_of_a_bar')} help={t('length_of_a_bar_help')}>
        <Moment digits={3} value={v.bar} onValue={(x) => set({ bar: Math.min(20, x) })} />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('name')}>
          <Input value={v.name} maxLength={40} placeholder={v.title} onChange={(e) => f.set('name', e.target.value)} />
        </Field>
        <fieldset>
          <legend className="mb-2 text-sm font-semibold">{t('color')}</legend>
          <div className="flex flex-wrap gap-2">
            {COLORS.map((c) => (
              <button key={c} type="button" aria-label={c} aria-pressed={v.color === c} onClick={() => f.set('color', c)} style={{ background: c }} className={cx('size-10 rounded-ctl', v.color === c && 'ring-3 ring-ink ring-offset-2 ring-offset-surface')} />
            ))}
          </div>
        </fieldset>
        <Field label={t('volume')}>
          <input type="range" min={0} max={2} step={0.05} value={v.volume} onChange={(e) => f.set('volume', Number(e.target.value))} className="w-full accent-(--c-brand)" />
        </Field>
        <Field label={t('volume_under_the_voice')}>
          <input type="range" min={0} max={1} step={0.05} value={v.under} onChange={(e) => f.set('under', Number(e.target.value))} className="w-full accent-(--c-brand)" />
        </Field>
      </div>
    </FormDialog>
  )
}

/** Keeps the points in their order. */
function tidy(v: Marks, length: number): Marks {
  const start = ms(Math.max(0, Math.min(v.start, length - 1)))
  const loop_from = ms(Math.max(start, Math.min(v.loop_from, length - 0.5)))
  return { start, loop_from, loop_to: ms(Math.max(loop_from + 0.5, Math.min(v.loop_to, length))), hit: v.hit < 0 ? -1 : ms(Math.min(v.hit, length - 0.1)), bar: ms(Math.max(0, v.bar)) }
}

/** Plays a bed that nobody has saved yet, as the Studio would. */
function useHearing(base: string) {
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const own = useRef<{ ctx: AudioContext; player: BedPlayer } | null>(null)
  const got = useRef<{ key: string; buffer: AudioBuffer; sound: BedSound } | null>(null)
  const marks = useRef<Marks | null>(null)
  useEffect(
    () => () => {
      own.current?.player.stop()
      void own.current?.ctx.close()
      own.current = null
    },
    [],
  )
  const play = async (b: Marks & { id: number; media_id: number; volume: number; under: number }, from = 0) => {
    if (!own.current) {
      const ctx = new AudioContext()
      own.current = { ctx, player: new BedPlayer(ctx, ctx.destination, () => false, draw) }
    }
    const me = own.current
    void me.ctx.resume()
    const key = JSON.stringify([b.media_id, b.start, b.loop_from, b.loop_to, b.hit])
    if (got.current?.key !== key) {
      const r = await fetch(`/api${base}/beds/hear`, { method: 'POST', headers: { 'X-OpenRegia': '1', 'X-Language': lang, 'Content-Type': 'application/json' }, body: JSON.stringify(b) })
      if (!r.ok) throw new Error((await r.json().catch(() => null))?.error || t('the_sound_cant_be_read'))
      const sound = JSON.parse(r.headers.get('X-Bed')!)
      got.current = { key, sound, buffer: await me.ctx.decodeAudioData(await r.arrayBuffer()) }
    }
    if (own.current !== me) return // the window was closed meanwhile
    marks.current = b
    me.player.play({ ...b, sound: got.current.sound }, got.current.buffer, Math.min(from, got.current.sound.to - 0.1))
  }
  return {
    play,
    on: own.current?.player.state(1) ?? '',
    player: () => own.current?.player,
    /** Where it is in the track. */
    at: () => {
      const p = own.current?.player
      const m = marks.current
      const s = got.current?.sound
      if (!p?.id || !m || !s) return -1
      return p.at >= s.hit && s.hit ? m.hit + p.at - s.hit : m.start + p.at
    },
  }
}

const TALL = 128
const handles: [keyof Marks, () => string, boolean, string][] = [
  ['loop_from', () => t('it_goes_round_from'), true, 'var(--c-brand)'],
  ['loop_to', () => t('it_goes_round_until'), true, 'var(--c-brand)'],
  ['start', () => t('it_begins_at'), false, 'var(--c-ok)'],
  ['hit', () => t('the_last_hit'), false, 'var(--c-lamp)'],
]

/** The wave of the track with the four points on it. */
function BedWave({ base, media, v, length, set, at, on }: { base: string; media: number; v: Marks; length: number; set: (o: Partial<Marks>) => void; at: () => number; on: string }) {
  const box = useRef<HTMLDivElement>(null)
  const needle = useRef<HTMLDivElement>(null)
  const [wide, setWide] = useState(0)
  const [x, setX] = useState(0)
  const [zoom, setZoom] = useState(1)
  const [look, setLook] = useState<Look | null>(null)
  const [wrong, setWrong] = useState('')
  useEffect(() => {
    let here = true
    lookAt(base, { media }).then((l) => here && setLook(l), () => here && setWrong(t('the_sound_cant_be_read')))
    return () => void (here = false)
  }, [base, media])
  useEffect(() => {
    const ro = new ResizeObserver(() => setWide(box.current?.clientWidth ?? 0))
    ro.observe(box.current!)
    return () => ro.disconnect()
  }, [])
  const scale = (wide * zoom) / length // pixels in a second
  const closer = (by: number) => {
    const el = box.current!
    const z = Math.max(1, Math.min(200 / (wide / length), zoom * by))
    const mid = (el.scrollLeft + wide / 2) / scale
    setZoom(z)
    requestAnimationFrame(() => (el.scrollLeft = (mid * wide * z) / length - wide / 2))
  }
  useEffect(() => {
    if (!on) return
    let id = requestAnimationFrame(function f() {
      if (needle.current) needle.current.style.left = `${(at() / length) * 100}%`
      id = requestAnimationFrame(f)
    })
    return () => cancelAnimationFrame(id)
  })
  const canvas = useCanvas(wide, TALL, (g) => {
    if (!look) return
    for (let p = 0; p < wide; p += 2) {
      const a = (p + x) / scale
      const i = Math.floor(a * look.rate)
      const end = Math.max(i + 1, Math.floor((a + 2 / scale) * look.rate))
      let top = 0
      for (let k = i; k < end; k++) top = Math.max(top, look.peaks[k] ?? 0)
      const h = Math.max(1, (top / 255) * (TALL - 24))
      g.globalAlpha = (a >= v.start && a < v.loop_to) || (v.hit >= 0 && a >= v.hit) ? 0.85 : 0.3
      g.fillRect(p, (TALL - h) / 2, 1.3, h)
    }
    g.globalAlpha = 1
  })
  const list = useMemo(() => handles.filter(([k]) => k !== 'hit' || v.hit >= 0), [v.hit < 0]) // eslint-disable-line
  return (
    <div className="grid gap-2">
      <div ref={box} className="relative overflow-x-auto rounded-ctl bg-sunken" onScroll={(e) => setX(e.currentTarget.scrollLeft)}>
        <div className="relative" style={{ width: `${zoom * 100}%`, height: TALL }}>
          <canvas ref={canvas} aria-hidden className="sticky left-0 block" style={{ width: wide, height: TALL }} />
          <div aria-hidden className="pointer-events-none absolute inset-y-0 rounded-sm bg-brand/15" style={{ left: `${(v.loop_from / length) * 100}%`, width: `${((v.loop_to - v.loop_from) / length) * 100}%` }} />
          {on && <div ref={needle} aria-hidden className="pointer-events-none absolute inset-y-0 w-0.5 bg-ink" />}
          {look &&
            list.map(([k, name, top, color]) => (
              <Handle key={k} label={name()} top={top} color={color} at={v[k]} length={length} scale={scale} set={(n) => set({ [k]: n })} />
            ))}
          {!look && <p className="absolute inset-0 grid place-items-center text-sm text-muted">{wrong || t('drawing_the_waveform')}</p>}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-x-5 gap-y-1 text-note text-muted">
        <span className="flex-1">{t('bed_wave_help')}</span>
        <span className="flex">
          <IconButton label={t('see_it_from_farther')} disabled={zoom <= 1} onClick={() => closer(1 / 2)}>
            <Minus className="size-5" />
          </IconButton>
          <IconButton label={t('see_it_from_closer')} onClick={() => closer(2)}>
            <Plus className="size-5" />
          </IconButton>
        </span>
      </div>
    </div>
  )
}

function Handle({ label, top, color, at, length, scale, set }: { label: string; top: boolean; color: string; at: number; length: number; scale: number; set: (v: number) => void }) {
  return (
    <div
      role="slider"
      tabIndex={0}
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={ms(length)}
      aria-valuenow={at}
      aria-valuetext={moment(at, 2)}
      title={`${label}: ${moment(at, 2)}`}
      className={cx('absolute z-10 -ml-3.5 h-1/2 w-7 cursor-ew-resize touch-none', top ? 'top-0' : 'bottom-0')}
      style={{ left: `${(at / length) * 100}%` }}
      onPointerDown={(e) => {
        if (e.button) return
        const el = e.currentTarget
        el.setPointerCapture(e.pointerId)
        const [from, was] = [e.clientX, at]
        const move = (ev: PointerEvent) => set(ms(was + (ev.clientX - from) / scale))
        const up = () => {
          el.removeEventListener('pointermove', move)
          el.removeEventListener('pointerup', up)
          el.removeEventListener('pointercancel', up)
        }
        el.addEventListener('pointermove', move)
        el.addEventListener('pointerup', up)
        el.addEventListener('pointercancel', up)
      }}
      onKeyDown={(e) => {
        const d = { ArrowLeft: -0.01, ArrowDown: -0.01, ArrowRight: 0.01, ArrowUp: 0.01, PageDown: -1, PageUp: 1 }[e.key]
        if (!d) return
        e.preventDefault()
        set(ms(at + d * (e.shiftKey ? 10 : 1)))
      }}
    >
      <span className={cx('absolute left-1/2 h-[200%] w-0.5 -translate-x-1/2', top ? 'top-0' : 'bottom-0')} style={{ background: color }} />
      <span className={cx('absolute left-1/2 size-4 -translate-x-1/2 rounded-full border-2 border-surface', top ? 'top-0' : 'bottom-0')} style={{ background: color }} />
    </div>
  )
}
