import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Clock3, CopyPlus, Plus, Save, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { PointerEvent } from 'react'
import { t } from '@/lib/i18n'
import { useLeave } from '@/lib/leave'
import { api } from '@/lib/api'
import { same } from '@/lib/both'
import { DAYS, hourMark, hourTick } from '@/lib/format'
import { useNow, useStation } from '@/lib/station'
import type { Announcement, ClockSlot, Playlist, RadioClock } from '@/lib/types'
import { Button, Empty, Field, IconButton, Input, Loading, Notice, NumberInput, Page, Panel, Select, Switch, confirm, cx, useAction, useNarrow } from '@/ui'
import { usePlaylists } from '@/ui/tape'
import { SeasonNote } from '@/ui/season-note'
import { useElsewhere } from '@/ui/templates'
import { ScheduleTabs } from './calendar'
import { useShared } from '@/ui/same-page'

const TAU = Math.PI * 2
const at = (min: number, r: number) => `${100 + r * Math.sin((min / 60) * TAU)} ${100 - r * Math.cos((min / 60) * TAU)}`
const wedge = (a: number, b: number, inner: number, outer: number) => {
  if (b - a >= 60) return `M${at(0, outer)}A${outer} ${outer} 0 1 1 ${at(30, outer)}A${outer} ${outer} 0 1 1 ${at(0, outer)}M${at(0, inner)}A${inner} ${inner} 0 1 0 ${at(30, inner)}A${inner} ${inner} 0 1 0 ${at(0, inner)}Z`
  const big = b - a > 30 ? 1 : 0
  return `M${at(a, outer)}A${outer} ${outer} 0 ${big} 1 ${at(b, outer)}L${at(b, inner)}A${inner} ${inner} 0 ${big} 0 ${at(a, inner)}Z`
}
const GRAY = 'color-mix(in srgb, var(--c-line) 80%, transparent)'
const PALETTE = ['#2f6f73', '#c9732b', '#7a4fd0', '#2b7fc9', '#b8336a', '#5b8c2a', '#8a6d3b', '#4b5b8c']

/** The wheel of an hour. Slots move by dragging their handle. */
function Wheel({ slots, look, now, onMove, onAdd, selected, onSelect, disabled }: { slots: ClockSlot[]; look: (x: ClockSlot) => { name: string; color: string }; now: number; onMove: (i: number, m: number) => void; onAdd: (m: number) => void; selected: number; onSelect: (i: number) => void; disabled: boolean }) {
  const svg = useRef<SVGSVGElement>(null)
  const drag = useRef(-1)
  const minute = (e: PointerEvent) => {
    const b = svg.current!.getBoundingClientRect()
    const a = Math.atan2(e.clientX - b.left - b.width / 2, -(e.clientY - b.top - b.height / 2))
    return Math.round((((a + TAU) % TAU) / TAU) * 60) % 60
  }
  // What goes on fills up to the next one that goes on; what plays once lies on top, as wide as it lasts more or less.
  const long = slots.map((x, i) => ({ x, i })).filter((y) => !y.x.count)
  const bands = [{ a: 0, b: long[0]?.x.at ?? 60, i: -1 }, ...long.map((y, k) => ({ a: y.x.at, b: long[k + 1]?.x.at ?? 60, i: y.i }))].filter((y) => y.b > y.a)
  return (
    <svg ref={svg} viewBox="-14 -14 228 228" role="img" aria-label={t('the_wheel_of_the_hour')} className="mx-auto block w-full max-w-sm touch-none self-start select-none lg:sticky lg:top-20">
      {bands.map((y) => {
        const color = y.i < 0 || slots[y.i].do === 'rotation' ? GRAY : look(slots[y.i]).color
        return <path key={y.a} d={wedge(y.a, y.b, 48, 84)} fill={color} fillRule="evenodd" fillOpacity={0.75} stroke="var(--c-surface)" strokeWidth={1.5} onClick={(e) => !disabled && onAdd(minute(e as unknown as PointerEvent))} className={disabled ? '' : 'cursor-copy'} />
      })}
      {slots.map((x, i) => {
        if (!x.count) return null
        const next = slots[i + 1]?.at ?? 60
        const wide = x.do === 'announcement' ? 2 : x.count * 3.5
        return <path key={i} d={wedge(x.at, Math.max(x.at + 1.2, Math.min(x.at + wide, next === x.at ? 60 : next)), 48, 92)} fill={look(x).color} stroke="var(--c-surface)" strokeWidth={1.5} onClick={() => onSelect(i)} className="cursor-pointer" />
      })}
      {Array.from({ length: 12 }, (_, k) => {
        const [x, y] = at(k * 5, 106).split(' ')
        return (
          <text key={k} x={x} y={y} textAnchor="middle" dominantBaseline="central" className="fill-muted text-[8px] font-semibold">
            :{String(k * 5).padStart(2, '0')}
          </text>
        )
      })}
      {slots.map((x, i) => {
        const [cx1, cy1] = at(x.at, 92).split(' ')
        return (
          <g
            key={i}
            onPointerDown={(e) => {
              onSelect(i)
              if (disabled) return
              drag.current = i
              e.currentTarget.setPointerCapture(e.pointerId)
            }}
            onPointerMove={(e) => drag.current === i && onMove(i, minute(e))}
            onPointerUp={() => (drag.current = -1)}
            onPointerCancel={() => (drag.current = -1)}
            className={disabled ? '' : 'cursor-grab active:cursor-grabbing'}
          >
            <circle cx={cx1} cy={cy1} r={11} fill="transparent" />
            <circle cx={cx1} cy={cy1} r={selected === i ? 6 : 4.5} fill={x.sharp ? 'var(--c-lamp)' : 'var(--c-ink)'} stroke="var(--c-surface)" strokeWidth={2} />
          </g>
        )
      })}
      <line x1={100} y1={100} x2={at(now, 44).split(' ')[0]} y2={at(now, 44).split(' ')[1]} stroke="var(--c-lamp)" strokeWidth={2} strokeLinecap="round" />
      <circle cx={100} cy={100} r={3.5} fill="var(--c-lamp)" />
    </svg>
  )
}

/** The hours of the week: painted with a finger or the mouse. */
function Week({ mine, others, color, onChange, disabled }: { mine: number[]; others: Map<number, { name: string; color: string }>; color: string; onChange: (h: number[]) => void; disabled: boolean }) {
  const paint = useRef<boolean | null>(null)
  const list = useRef(new Set(mine))
  list.current = new Set(mine)
  const put = (h: number) => {
    if (paint.current == null || list.current.has(h) === paint.current) return
    if (paint.current) list.current.add(h)
    else list.current.delete(h)
    onChange([...list.current].sort((a, b) => a - b))
  }
  const under = (e: PointerEvent) => {
    const h = (document.elementFromPoint(e.clientX, e.clientY) as HTMLElement | null)?.dataset.hour
    if (h) put(Number(h))
  }
  const cols = useNarrow() ? 12 : 24 // on a phone a day takes two lines, or the hours are too thin for a finger
  const grid = cols === 12 ? 'grid grid-cols-[2.2rem_repeat(12,minmax(0,1fr))] gap-px' : 'grid grid-cols-[2.6rem_repeat(24,minmax(0,1fr))] gap-px'
  const [at, setAt] = useState(mine[0] ?? 0) // one stop for the keyboard: the arrows go from there
  const box = useRef<HTMLDivElement>(null)
  const arrows: Record<string, number> = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -24, ArrowDown: 24 }
  return (
    <div ref={box} className={cx('grid gap-px select-none', cols === 12 && '-mx-3')} onPointerMove={under} onPointerUp={() => (paint.current = null)} onPointerLeave={() => (paint.current = null)}>
      <div className={cx(grid, 'text-center text-[0.65rem] text-muted')}>
        <span />
        {Array.from({ length: cols }, (_, h) => (
          <span key={h} className="num">
            {h % 3 ? '' : hourTick(h)}
          </span>
        ))}
      </div>
      {DAYS.map((d, k) => (
        <div key={d} className={cx(grid, cols === 12 && 'mb-1')}>
          {Array.from({ length: 24 + 24 / cols }, (_, c) => {
            const line = Math.floor(c / (cols + 1))
            const h = c - 1 - line
            if (c % (cols + 1) === 0)
              return (
                <span key={'l' + line} className={cx('self-center truncate text-muted', line ? 'text-[0.65rem]' : 'text-note')}>
                  {line ? hourMark(12) : d.slice(0, 3)}
                </span>
              )
            const n = k * 24 + h
            const on = mine.includes(n)
            const other = others.get(n)
            return (
              <button
                key={h}
                type="button"
                data-hour={n}
                disabled={disabled}
                aria-pressed={on}
                aria-label={`${d} ${hourMark(h)}${other && !on ? `, ${other.name}` : ''}`}
                title={`${d} ${hourMark(h)}${other && !on ? `, ${other.name}` : ''}`}
                onPointerDown={(e) => {
                  ;(e.target as HTMLElement).releasePointerCapture?.(e.pointerId)
                  paint.current = !on
                  put(n)
                }}
                tabIndex={n === at ? 0 : -1}
                onFocus={() => setAt(n)}
                onKeyDown={(e) => {
                  if (arrows[e.key]) {
                    e.preventDefault()
                    box.current?.querySelector<HTMLElement>(`[data-hour="${n + arrows[e.key]}"]`)?.focus()
                  }
                  if (e.key !== ' ' && e.key !== 'Enter') return
                  e.preventDefault()
                  paint.current = !on
                  put(n)
                  paint.current = null
                }}
                className="h-7 touch-none rounded-[3px] bg-line/40 hover:outline-2 hover:outline-ink/40"
                style={on ? { background: color } : other ? { background: `color-mix(in srgb, ${other.color} 35%, transparent)` } : undefined}
              />
            )
          })}
        </div>
      ))}
    </div>
  )
}

export function ClocksPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: [s.id, 'clocks'], queryFn: () => api.get<RadioClock[]>(s.base + '/clocks') })
  const pls = usePlaylists().data ?? []
  const says = useQuery({ queryKey: [s.id, 'announcements'], queryFn: () => api.get<Announcement[]>(s.base + '/announcements') }).data ?? []
  const can = s.can('playlists')
  const [v, setV] = useState<Partial<RadioClock> | null>(null)
  const other = useElsewhere('clock')
  const [dirty, setDirty] = useState(false)
  const [slot, setSlot] = useState(-1)
  const now = useNow(10_000)
  const tz = s.overview?.station.timezone
  const minute = Number(new Intl.DateTimeFormat('en-US', { minute: 'numeric', timeZone: tz }).format(now))
  useEffect(() => {
    if (!v && q.data?.length) setV(q.data[0])
  }, [q.data]) // eslint-disable-line
  useLeave(dirty)
  const set = (o: Partial<RadioClock>) => {
    setV((x) => ({ ...x, ...o }))
    setDirty(true)
  }
  const slots = v?.slots ?? []
  const put = (i: number, o: Partial<ClockSlot>) => set({ slots: slots.map((x, k) => (k === i ? { ...x, ...o } : x)) })
  const sorted = () => {
    const cur = slots[slot]
    const l = [...slots].sort((a, b) => a.at - b.at)
    set({ slots: l })
    setSlot(cur ? l.indexOf(cur) : -1)
  }
  const add = (at: number) => {
    const first = pls.find((p) => p.is_jingle) ?? pls[0]
    const one: ClockSlot = { at, do: first ? 'playlist' : 'rotation', playlist_id: first?.id ?? 0, announce_id: 0, count: first ? 1 : 0, sharp: false }
    const l = [...slots, one].sort((a, b) => a.at - b.at)
    set({ slots: l })
    setSlot(l.indexOf(one))
  }
  const look = (x: ClockSlot) => {
    if (x.do === 'announcement') return { name: says.find((a) => a.id === x.announce_id)?.name ?? '?', color: '#c9a227' }
    if (x.do === 'rotation') return { name: t('the_usual_rotation'), color: GRAY }
    const p = pls.find((y) => y.id === x.playlist_id)
    return { name: p?.name ?? '?', color: p?.color || PALETTE[(x.playlist_id ?? 0) % PALETTE.length] }
  }
  const named = (x: ClockSlot) => `${x.at} min: ${look(x).name}`
  const g = useShared<RadioClock>({
    kind: 'clocks',
    row: q.data?.find((x) => x.id === v?.id),
    v,
    set: (n) => {
      const cur = slots[slot]
      setV(n)
      setSlot(cur ? n.slots.findIndex((x) => same(x, cur)) : -1)
    },
    tidy: (n) => ({ ...n, slots: [...n.slots].sort((a, b) => a.at - b.at) }),
    fields: { name: [t('name')], color: [t('color')], at: [t('minute')], count: [t('how_much')], playlist_id: [t('what_plays'), (n) => pls.find((p) => p.id === n)?.name ?? '?'], announce_id: [t('what_plays'), (n) => says.find((a) => a.id === n)?.name ?? '?'], slots: [t('what_plays'), (x) => (typeof x === 'object' ? named(x) : String(x))] },
  })
  const save = () =>
    run('save', async () => {
      if (v!.id) setDirty((await g.save()).late)
      else {
        setV(await api.post<RadioClock>(s.base + '/clocks', v))
        setDirty(false)
      }
      for (const k of ['clocks', 'queue', 'overview']) void qc.invalidateQueries({ queryKey: [s.id, k] })
    }, t('saved'))
  const fresh = () => {
    setV({ name: t('my_hour'), color: PALETTE[(q.data?.length ?? 0) % PALETTE.length], is_enabled: true, hours: [], slots: [] })
    setSlot(-1)
    setDirty(true)
  }
  const pick = async (x: RadioClock) => {
    if (dirty && !(await confirm({ title: t('leave_without_saving'), action: t('leave'), danger: true }))) return
    setV(x)
    setSlot(-1)
    setDirty(false)
  }
  const others = new Map<number, { name: string; color: string }>()
  for (const x of q.data ?? []) if (x.id !== v?.id && x.is_enabled) for (const h of x.hours) others.set(h, x)
  return (
    <Page
      title={t('schedule')}
      intro={t('draw_a_typical_hour')}
      actions={
        can && (
          <Button variant={v ? 'soft' : 'primary'} icon={<Plus className="size-4" />} onClick={fresh}>
            {t('new_clock')}
          </Button>
        )
      }
    >
      <ScheduleTabs />
      {g.line}
      <SeasonNote part="clocks" />
      {!q.data ? (
        <Loading />
      ) : !v ? (
        <Panel>
          <Empty
            icon={<Clock3 />}
            title={t('no_clock_yet')}
            action={
              can && (
                <Button variant="primary" onClick={fresh}>
                  {t('draw_the_first_one')}
                </Button>
              )
            }
          >
            {t('for_example_the_station_id_at_00')}
          </Empty>
        </Panel>
      ) : (
        <>
          {(q.data.length > 1 || (q.data.length === 1 && !v.id)) && (
            <div className="flex flex-wrap gap-2">
              {q.data.map((x) => (
                <button key={x.id} type="button" aria-pressed={x.id === v.id} onClick={() => void pick(x)} className={cx('flex items-center gap-2 rounded-full px-3.5 py-1.5 text-sm font-semibold', x.id === v.id ? 'bg-brand text-on-brand' : 'bg-surface hover:bg-brand-soft', !x.is_enabled && 'opacity-60')}>
                  <span className="size-3 rounded-full" style={{ background: x.color }} />
                  {x.name}
                </button>
              ))}
            </div>
          )}
          <Panel>
            <div className="grid gap-6 lg:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
              <Wheel
                slots={slots}
                look={look}
                now={minute}
                selected={slot}
                onSelect={setSlot}
                disabled={!can}
                onAdd={add}
                onMove={(i, m) => put(i, { at: Math.max(slots[i - 1]?.at ?? 0, Math.min(slots[i + 1]?.at ?? 59, m)) })}
              />
              <div className="grid content-start gap-4">
                <div className="grid grid-cols-[minmax(0,1fr)_auto] items-end gap-3">
                  <Field label={t('name')}>
                    <Input maxLength={80} value={v.name ?? ''} disabled={!can} onChange={(e) => set({ name: e.target.value })} />
                  </Field>
                  <Field label={t('color')}>
                    <input type="color" value={v.color || '#2f6f73'} disabled={!can} onChange={(e) => set({ color: e.target.value })} className="h-10 w-14 cursor-pointer rounded-ctl bg-transparent" />
                  </Field>
                </div>
                <ol className="grid gap-2">
                  {slots.map((x, i) => (
                    <li key={i} className={cx('grid gap-2 rounded-ctl border p-3', slot === i ? 'border-brand' : 'border-line')} onFocusCapture={() => setSlot(i)}>
                      <div className="flex flex-wrap items-end gap-2">
                        <Field label={t('minute')} className="w-20">
                          <NumberInput min={0} max={59} value={x.at} disabled={!can} onValue={(n) => put(i, { at: Math.max(0, Math.min(59, n ?? 0)) })} onBlur={sorted} />
                        </Field>
                        <Field label={t('what_plays')} className="min-w-40 flex-1">
                          <Select
                            disabled={!can}
                            value={x.do === 'rotation' ? 'r' : x.do === 'announcement' ? `a${x.announce_id}` : `p${x.playlist_id}`}
                            onChange={(e) => {
                              const k = e.target.value
                              const id = Number(k.slice(1))
                              put(i, k === 'r' ? { do: 'rotation', count: 0, playlist_id: 0, announce_id: 0, sharp: false } : k[0] === 'a' ? { do: 'announcement', announce_id: id, playlist_id: 0, count: 1 } : { do: 'playlist', playlist_id: id, announce_id: 0, count: x.do === 'playlist' ? x.count : 1 })
                            }}
                          >
                            <option value="r">{t('the_usual_rotation')}</option>
                            <optgroup label={t('playlists')}>
                              {pls.map((p: Playlist) => (
                                <option key={p.id} value={`p${p.id}`}>
                                  {p.name}
                                </option>
                              ))}
                            </optgroup>
                            {!!says.length && (
                              <optgroup label={t('announcements')}>
                                {says.map((a) => (
                                  <option key={a.id} value={`a${a.id}`}>
                                    {a.name}
                                  </option>
                                ))}
                              </optgroup>
                            )}
                          </Select>
                        </Field>
                        {x.do === 'playlist' && (
                          <Field label={t('how_much')} className="min-w-36">
                            <Select disabled={!can} value={x.count} onChange={(e) => put(i, { count: Number(e.target.value) })}>
                              {[1, 2, 3, 4, 5].map((n) => (
                                <option key={n} value={n}>
                                  {n === 1 ? t('one_track') : t('n_tracks_in_a_row', { n })}
                                </option>
                              ))}
                              <option value={0}>{t('until_the_next_change')}</option>
                            </Select>
                          </Field>
                        )}
                        {can && (
                          <IconButton label={t('remove')} onClick={() => (set({ slots: slots.filter((_, k) => k !== i) }), setSlot(-1))}>
                            <Trash2 className="size-4" />
                          </IconButton>
                        )}
                      </div>
                      {x.do !== 'rotation' && <Switch checked={x.sharp} disabled={!can} onChange={(b) => put(i, { sharp: b })} label={t('on_the_dot')} help={slot === i ? t('it_cuts_the_track_on_air') : undefined} />}
                    </li>
                  ))}
                </ol>
                {!slots.length && <p className="text-sm text-muted">{t('touch_the_wheel_where_something_should_play')}</p>}
                {can && (
                  <Button className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => add(slots.length ? Math.min(59, slots[slots.length - 1].at + 5) : 0)}>
                    {t('add_a_moment')}
                  </Button>
                )}
              </div>
            </div>
          </Panel>
          <Panel
            title={t('when_it_holds')}
            actions={
              can && (
                <>
                  <Button small onClick={() => set({ hours: Array.from({ length: 168 }, (_, i) => i) })}>
                    {t('every_hour')}
                  </Button>
                  <Button small onClick={() => set({ hours: [] })}>
                    {t('none')}
                  </Button>
                </>
              )
            }
          >
            <Week mine={v.hours ?? []} others={others} color={v.color || '#2f6f73'} disabled={!can} onChange={(hours) => set({ hours })} />
            <p className="mt-3 text-note text-muted">{t('paint_the_hours_of_the_week')}</p>
          </Panel>
          {!!v.id && !v.hours?.length && <Notice tone="lamp">{t('this_clock_has_no_hours')}</Notice>}
          {can && (
            <div className="flex flex-wrap items-center gap-3">
              <Button variant="primary" icon={<Save className="size-4" />} disabled={!dirty || busy === 'save'} onClick={() => void save()}>
                {t('save')}
              </Button>
              <Switch checked={!!v.is_enabled} onChange={(b) => set({ is_enabled: b })} label={t('active')} />
              {!!v.id && (
                <Button className="ml-auto" icon={<CopyPlus className="size-4" />} disabled={dirty} onClick={other.entry({ id: v.id, name: v.name! }).onClick}>
                  {t('use_it_elsewhere')}
                </Button>
              )}
              {!!v.id && (
                <Button
                  icon={<Trash2 className="size-4" />}
                  onClick={async () => {
                    if (!(await confirm({ title: t('delete_name_question', { name: v.name! }), action: t('delete'), danger: true }))) return
                    await run('d', async () => {
                      await api.del(`${s.base}/clocks/${v.id}`)
                      setDirty(false)
                      setV(null)
                      await qc.invalidateQueries({ queryKey: [s.id, 'clocks'] })
                    })
                  }}
                >
                  {t('delete')}
                </Button>
              )}
            </div>
          )}
        </>
      )}
      {other.dialog}
    </Page>
  )
}
