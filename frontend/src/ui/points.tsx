import { ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight, Pencil, Plus } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { Player } from '@/lib/deck'
import { clock, dec } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import type { Side } from '@/lib/mixer'
import { usePoints } from '@/lib/points'
import type { Point } from '@/lib/points'
import { inkOn } from '@/public/color'
import { Act } from './desk-tools'
import type { Tool } from './desk-tools'
import { COLORS } from './pads'
import { Button, Checkbox, Field, FormDialog, Input, NumberInput, Panel, cx, toast } from '.'

const KEY = 'openregia-beat'
const HAIR = 0.01 // seconds
const MOST = 16 // percent

/** Eight points for each track, loops of whole bars, and two tracks on the same beat. */
export function PointsAndLoops(desk: Tool) {
  const { m } = desk
  const [keep, setKeep] = useState(localStorage.getItem(KEY) !== '0')
  useEffect(() => {
    if (!m) return
    m.players.a.arm(true)
    m.players.b.arm(true)
    return () => (m.players.a.arm(false), m.players.b.arm(false))
  }, [m])
  return (
    <Panel title={t('points_and_loops')}>
      <p className="mb-3 max-w-[75ch] text-sm leading-relaxed text-muted">{t('points_and_loops_help')}</p>
      <Checkbox
        checked={keep}
        onChange={(v) => {
          localStorage.setItem(KEY, v ? '1' : '0')
          setKeep(v)
        }}
        label={t('stay_on_the_beat')}
      />
      <div className="mt-4 grid gap-6 xl:grid-cols-2">
        <Half {...desk} k="a" name={t('deck_a')} other={t('deck_b')} keep={keep} />
        <Half {...desk} k="b" name={t('deck_b')} other={t('deck_a')} keep={keep} />
      </div>
    </Panel>
  )
}

function Half({ mixer, m, k, name, other, keep }: Tool & { k: Side; name: string; other: string; keep: boolean }) {
  const p = m?.players[k]
  const o = m?.players[k === 'a' ? 'b' : 'a']
  const cur = m?.deck[k].cur ?? null
  const x = usePoints(cur)
  const [edit, setEdit] = useState(false)
  const [form, setForm] = useState<Point | null>(null)
  const taps = useRef<number[]>([])
  const [tapped, setTapped] = useState(0)
  const { first, period } = x.beat ?? {}
  useEffect(() => {
    if (p && period) p.beat = { first: first!, period }
    setTapped(0)
  }, [p, cur, first, period])
  const ready = p?.ready === 'yes'
  const beat = x.beat ?? p?.beat ?? null
  const bpm = beat && p ? (60 / beat.period) * p.rate : 0
  const press = (n: number) => {
    const has = x.points.find((y) => y.n === n)
    if (edit && has) return setForm(has)
    if (has) return void mixer().jump(k, has.at, keep)
    if (!p || !x.may) return
    const at = p.currentTime
    void x.set({ n, name: '', at: Math.max(0, keep && beat ? beat.first + Math.round((at - beat.first) / beat.period) * beat.period : at) })
  }
  const tap = () => {
    const at = p!.currentTime
    const l = taps.current
    if (l.length && !(at > l[l.length - 1] && at - l[l.length - 1] < 2)) l.length = 0
    l.push(at)
    setTapped(l.length)
    if (l.length >= 8) p!.beat = { first: at, period: (at - l[0]) / (l.length - 1) }
  }
  const repeat = (bars: number) => {
    if (p!.loop?.bars === bars) return p!.leave()
    void p!.repeat(bars, keep).then((ok) => !ok && toast(t('no_room_for_these_bars'), 'error'))
  }
  const match = () => {
    if (p!.with) return void p!.speed(1, true)
    if (!o!.beat || o!.ready !== 'yes') return toast(t('the_beat_of_name_is_not_known', { name: other }), 'error')
    if (!p!.toMatch(o!)) return toast(t('these_two_are_too_far_apart'), 'error')
    void p!.match(o!)
  }
  const why = !cur ? '' : p?.ready === 'long' ? t('too_long_for_loops') : p?.ready === 'failed' ? t('this_track_cannot_be_kept_in_memory') : !ready ? t('getting_the_track_ready') : beat ? '' : x.measuring ? t('looking_for_the_beat') : t('no_beat_was_found')
  return (
    <section aria-label={name} className="grid min-w-0 content-start gap-3">
      <div className="flex min-h-8 flex-wrap items-center justify-between gap-2">
        <h3 className="min-w-0 truncate text-sm font-bold">
          {name}
          <span className="font-normal text-muted">{cur ? ` · ${cur.title}` : ''}</span>
        </h3>
        <span className="flex items-center gap-2">
          {bpm > 0 && <span className="num text-sm font-semibold">{t('n_bpm', { n: dec(bpm) })}</span>}
          {x.may && x.points.length > 0 && (
            <Button small variant={edit ? 'primary' : 'soft'} icon={<Pencil className="size-3.5" />} onClick={() => setEdit(!edit)}>
              {edit ? t('done') : t('edit')}
            </Button>
          )}
        </span>
      </div>
      <Wave p={p} points={x.points} seek={(at) => m?.seek(k, at)} />
      <div className="grid grid-cols-4 gap-2">
        {COLORS.map((color, i) => {
          const y = x.points.find((z) => z.n === i + 1)
          return (
            <span key={color} style={y && ({ '--tile': color, '--tile-ink': inkOn(color) } as React.CSSProperties)} className="grid">
              <Act
                id={`${k}:point:${i + 1}`}
                keys={'Shift+' + (k === 'a' ? i + 1 : 'QWERTYUI'[i])}
                label={y ? t(edit ? 'change_point_n' : 'go_to_point_n', { n: i + 1, name: y.name || clock(y.at), deck: name }) : t('put_point_n_here', { n: i + 1, deck: name })}
                disabled={!cur || (!y && !x.may)}
                onPress={() => press(i + 1)}
                className={cx('min-h-12! flex-col gap-0.5! px-1!', y ? 'border-transparent! bg-(--tile)! text-(--tile-ink)!' : 'border-dashed! text-muted')}
              >
                <span className="flex max-w-full items-center gap-1.5">
                  <kbd aria-hidden data-key={'⇧' + (k === 'a' ? i + 1 : 'QWERTYUI'[i])} className="text-note before:content-[attr(data-key)] max-sm:hidden" />
                  {y ? <span className="truncate">{y.name || clock(y.at)}</span> : <Plus className="size-4" />}
                </span>
              </Act>
            </span>
          )
        })}
      </div>
      {why && (
        <p role="status" className="text-note text-muted">
          {why}
        </p>
      )}
      {ready && !x.beat && !x.measuring && (
        <Act id={k + ':tap'} className="w-fit" disabled={!m?.plays(k)} onPress={tap}>
          {tapped && tapped < 8 ? t('go_on_n_more', { n: 8 - tapped }) : t('tap_the_beat_eight_times')}
        </Act>
      )}
      <div role="group" aria-label={t('repeat_these_bars', { name })} className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-semibold">{t('repeat')}</span>
        {[1, 2, 4, 8].map((n) => (
          <Act key={n} id={`${k}:loop:${n}`} on={p?.loop?.bars === n} disabled={!ready || !beat} onPress={() => repeat(n)}>
            {plural(n, 'n_bars')}
          </Act>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Act id={k + ':match'} on={!!p?.with} disabled={!ready || !beat} onPress={match}>
          {t('same_beat_as_name', { name: other })}
        </Act>
        <span className="flex">
          {(
            [
              ['back', -1, t('one_beat_back'), <ChevronsLeft key="0" className="size-4" />],
              ['hair-back', 0, t('a_hair_back'), <ChevronLeft key="1" className="size-4" />],
              ['hair-on', 0, t('a_hair_on'), <ChevronRight key="2" className="size-4" />],
              ['on', 1, t('one_beat_on'), <ChevronsRight key="3" className="size-4" />],
            ] as const
          ).map(([id, beats, label, icon]) => (
            <Act key={id} icon id={`${k}:${id}`} label={`${label}, ${name}`} disabled={!ready || (!!beats && !beat)} onPress={() => void p!.nudge(beats ? beats * beat!.period : id === 'hair-on' ? HAIR : -HAIR)}>
              {icon}
            </Act>
          ))}
        </span>
      </div>
      <div className="flex flex-wrap items-center gap-3 text-sm">
        <label className="flex min-w-48 flex-1 items-center gap-3">
          <span className="font-semibold">{t('speed')}</span>
          <input type="range" aria-label={t('speed_of_name', { name })} disabled={!ready} min={-MOST} max={MOST} step={0.1} value={p ? (p.rate - 1) * 100 : 0} aria-valuetext={percent(p)} onChange={(e) => void p!.speed(1 + +e.target.value / 100)} className="w-full accent-(--c-brand)" />
          <span className="num w-16 text-right text-muted">{percent(p)}</span>
        </label>
        <Button small disabled={!ready || p!.rate === 1} onClick={() => void p!.speed(1, true)}>
          {t('its_own_speed')}
        </Button>
      </div>
      {form && <PointForm point={form} name={name} max={p?.duration || cur?.length || 0} onClose={() => setForm(null)} set={x.set} drop={x.drop} />}
    </section>
  )
}
const percent = (p?: Player) => {
  const v = p ? (p.rate - 1) * 100 : 0
  return t('n_percent', { n: (v > 0.04 ? '+' : '') + dec(v) })
}

/** The track from one end to the other, with its points and the bars that repeat. Who cannot use a pointer has the same under the deck. */
function Wave({ p, points, seek }: { p?: Player; points: Point[]; seek: (at: number) => void }) {
  const line = useRef<HTMLElement>(null)
  const long = p?.duration || 0
  const on = !!p && !p.paused
  const peaks = p?.peaks ?? []
  useEffect(() => {
    const put = () => line.current && p && long && (line.current.style.left = `${(p.currentTime / long) * 100}%`)
    put()
    if (!on) return
    let id = requestAnimationFrame(function f() {
      put()
      id = requestAnimationFrame(f)
    })
    return () => cancelAnimationFrame(id)
  })
  return (
    <div
      aria-hidden
      className={cx('relative h-16 touch-none overflow-hidden rounded-ctl bg-sunken', long > 0 && 'cursor-pointer')}
      onPointerDown={(e) => {
        const r = e.currentTarget.getBoundingClientRect()
        if (long) seek(((e.clientX - r.left) / r.width) * long)
      }}
    >
      {peaks.length > 0 && (
        <svg viewBox={`0 0 ${peaks.length} 100`} preserveAspectRatio="none" className="absolute inset-0 size-full">
          <path d={peaks.map((v, i) => `M${i + 0.5} ${50 - v * 46}V${50 + v * 46 + 0.5}`).join('')} className="stroke-muted/70" strokeWidth={0.8} />
        </svg>
      )}
      {p?.loop && long > 0 && <span className="absolute inset-y-0 border-x-2 border-brand bg-brand/25" style={{ left: `${(p.loop.from / long) * 100}%`, width: `${((p.loop.to - p.loop.from) / long) * 100}%` }} />}
      {long > 0 && points.map((x) => x.at <= long && <i key={x.n} className="absolute inset-y-0 w-1 -translate-x-1/2" style={{ left: `${(x.at / long) * 100}%`, background: COLORS[x.n - 1] }} />)}
      {long > 0 && <i ref={line} className="absolute inset-y-0 w-0.5 bg-ink" />}
    </div>
  )
}

function PointForm({ point, name, max, set, drop, onClose }: { point: Point; name: string; max: number; set: (p: Point) => Promise<unknown>; drop: (n: number) => Promise<unknown>; onClose: () => void }) {
  const [v, setV] = useState({ ...point, at: Math.round(point.at * 100) / 100 })
  return (
    <FormDialog
      open
      size="sm"
      title={t('point_n_of_name', { n: point.n, name })}
      onClose={onClose}
      onSubmit={async () => {
        await set({ ...v, at: v.at === Math.round(point.at * 100) / 100 ? point.at : v.at })
        onClose()
      }}
      extra={
        <Button variant="lamp" onClick={() => void drop(point.n).then(onClose)}>
          {t('remove')}
        </Button>
      }
    >
      <Field label={t('name')}>
        <Input value={v.name} maxLength={24} placeholder={t('the_chorus')} onChange={(e) => setV({ ...v, name: e.target.value })} />
      </Field>
      <Field label={t('where_it_is')}>
        <NumberInput unit="s" min={0} max={max || undefined} step={0.01} value={v.at} onValue={(at) => setV({ ...v, at: at ?? 0 })} />
      </Field>
    </FormDialog>
  )
}
