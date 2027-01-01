import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { KeyboardEvent, ReactNode } from 'react'
import { locale, t } from '@/lib/i18n'
import { DAYS, dec, hourMark, hourTick } from '@/lib/format'
import { useScale } from '@/lib/size'
import { Button, Table, cx } from '.'

/** Charts are drawn in their own units, k pixels each, so they grow together with the text around them. */
export function useWidth() {
  const ref = useRef<HTMLDivElement>(null)
  const [w, setW] = useState(0)
  const k = useScale()
  useLayoutEffect(() => {
    const el = ref.current!
    const ro = new ResizeObserver(() => setW(el.clientWidth))
    ro.observe(el)
    setW(el.clientWidth)
    return () => ro.disconnect()
  }, [])
  return [ref, w / k, k] as const
}

/** Round ticks for the value axis. People are counted in whole numbers, hours are not. */
export function ticks(max: number, whole = true): number[] {
  if (max <= 0) return [0, 1]
  const raw = max / 4
  const mag = 10 ** Math.floor(Math.log10(raw))
  const step = Math.max(whole ? 1 : 0, [1, 2, 5, 10].map((m) => m * mag).find((s) => s >= raw * 0.999)!)
  const out = []
  for (let i = 0; i * step < max + step * 0.999; i++) out.push(Number((i * step).toPrecision(6)))
  return out
}

/** Shared cursor: the same point can be reached with the mouse, a finger or the arrow keys. */
export function useCursor(n: number) {
  const [at, setAt] = useState<number | null>(null)
  const put = (i: number) => setAt(Math.max(0, Math.min(n - 1, i)))
  return {
    at: at != null && at < n ? at : null,
    put,
    clear: () => setAt(null),
    keys: (e: KeyboardEvent) => {
      if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
      e.preventDefault()
      const d = e.key === 'ArrowRight' ? 1 : -1
      put((at ?? (d > 0 ? -1 : n)) + d)
    },
  }
}

export const Grid = ({ ys, y, x1, x2, unit }: { ys: number[]; y: (v: number) => number; x1: number; x2: number; unit?: string }) => (
  <>
    {ys.map((v) => (
      <g key={v}>
        <line x1={x1} x2={x2} y1={y(v)} y2={y(v)} stroke="var(--c-line)" strokeWidth={1} opacity={v === 0 ? 1 : 0.6} />
        <text x={x1 - 8} y={y(v) + 4} textAnchor="end" fontSize={12} fill="var(--c-muted)" className="num">
          {v.toLocaleString(locale)}
          {unit && v > 0 ? ` ${unit}` : ''}
        </text>
      </g>
    ))}
  </>
)

export interface Point {
  label: string // label on the axis
  title: string // label in the tooltip
  value: number | null // null: it has not happened yet
  extra?: string
}

/** A single measure over time, with the previous period dotted underneath. "running": the last point is still in progress, so it only looks low because the rest is missing. */
export function AreaChart({ points, unit, height = 220, before, beforeLabel = t('before'), axis, whole = true, format = dec, peak, running }: { points: Point[]; unit: string; height?: number; before?: number[]; beforeLabel?: string; axis?: string; whole?: boolean; format?: (v: number) => string; peak?: boolean; running?: boolean }) {
  const [ref, w, k] = useWidth()
  const c = useCursor(points.length)
  const L = axis ? 46 : 34
  const R = 10
  const T = peak ? 26 : 12
  const B = 26
  const old = (before ?? []).slice(0, points.length)
  const vals = points.map((p) => p.value).filter((v) => v != null)
  const last = vals.length - 1
  const hi = Math.max(...vals, 0)
  const ys = ticks(Math.max(hi, ...old), whole)
  const top = ys[ys.length - 1]
  const x = (i: number) => L + (points.length < 2 ? 0 : (i / (points.length - 1)) * (w - L - R))
  const y = (v: number) => T + (1 - v / top) * (height - T - B)
  const path = (vs: number[]) => vs.map((v, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join('')
  const line = path(vals)
  const every = Math.max(1, Math.ceil(points.length / Math.max(2, Math.floor((w - L) / 76))))
  const cur = c.at != null ? points[c.at] : null
  const best = peak && hi > 0 ? points.findIndex((p) => p.value === hi) : -1
  const move = (cx0: number) => c.put(Math.round((((cx0 - ref.current!.getBoundingClientRect().left) / k - L) / (w - L - R)) * (points.length - 1)))
  return (
    <div
      ref={ref}
      className="relative w-full touch-pan-y"
      style={{ height: height * k }}
      tabIndex={0}
      role="img"
      aria-label={t('trends_unit_use_the_arrow_keys', { unit })}
      onPointerMove={(e) => move(e.clientX)}
      onPointerDown={(e) => move(e.clientX)}
      onPointerLeave={c.clear}
      onBlur={c.clear}
      onKeyDown={c.keys}
    >
      {w > 0 && points.length > 0 && (
        <svg width={w * k} height={height * k} viewBox={`0 0 ${w} ${height}`} className="block overflow-visible">
          <Grid ys={ys} y={y} x1={L} x2={w - R} unit={axis} />
          {points.map(
            (p, i) =>
              i % every === 0 && (
                <text key={i} x={x(i)} y={height - 6} textAnchor={i === 0 ? 'start' : x(i) > w - 40 ? 'end' : 'middle'} fontSize={12} fill="var(--c-muted)">
                  {p.label}
                </text>
              ),
          )}
          {last >= 0 && <path d={`${line}L${x(last)},${y(0)}L${x(0)},${y(0)}Z`} fill="var(--c-brand)" opacity={0.1} />}
          {old.length > 1 && <path d={path(old)} fill="none" stroke="var(--c-muted)" strokeWidth={1.5} strokeDasharray="2 5" strokeLinecap="round" />}
          <path d={path(running && last > 0 ? vals.slice(0, -1) : vals)} fill="none" stroke="var(--c-brand)" strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
          {running && last > 0 && <line x1={x(last - 1)} y1={y(vals[last - 1])} x2={x(last)} y2={y(vals[last])} stroke="var(--c-brand)" strokeWidth={2} strokeDasharray="6 5" />}
          {best >= 0 && c.at == null && (
            <>
              <circle cx={x(best)} cy={y(hi)} r={4.5} fill="var(--c-brand)" stroke="var(--c-surface)" strokeWidth={2} />
              <text x={x(best)} y={y(hi) - 11} textAnchor={x(best) < L + 60 ? 'start' : x(best) > w - 70 ? 'end' : 'middle'} fontSize={13} fontWeight={700} fill="var(--c-ink)">
                {format(hi)}
              </text>
            </>
          )}
          {c.at != null && cur && (
            <>
              <line x1={x(c.at)} x2={x(c.at)} y1={T} y2={y(0)} stroke="var(--c-muted)" strokeWidth={1} />
              {old[c.at] != null && <circle cx={x(c.at)} cy={y(old[c.at])} r={4} fill="var(--c-surface)" stroke="var(--c-muted)" strokeWidth={2} />}
              {cur.value != null && <circle cx={x(c.at)} cy={y(cur.value)} r={5} fill="var(--c-brand)" stroke="var(--c-surface)" strokeWidth={2} />}
            </>
          )}
        </svg>
      )}
      {c.at != null && cur && (cur.value != null || old[c.at] != null) && (
        <Tip x={x(c.at) * k} w={w * k}>
          <strong className="text-sm">
            {cur.value == null ? t('still_to_come') : `${format(cur.value)} ${unit}`}
          </strong>
          <span className="text-muted">
            {cur.title}
            {running && c.at === last && t('still_in_progress')}
          </span>
          {old[c.at] != null && (
            <span className="text-muted">
              {beforeLabel}: {format(old[c.at])}
            </span>
          )}
          {cur.extra && <span className="text-muted">{cur.extra}</span>}
        </Tip>
      )}
    </div>
  )
}

/** Column rounded only at the top: the base stays flat on the axis. */
export const column = (x: number, y: number, w: number, h: number, r = Math.min(4, w / 2, h)) => `M${x},${y + h}V${y + r}Q${x},${y} ${x + r},${y}H${x + w - r}Q${x + w},${y} ${x + w},${y + r}V${y + h}Z`

export interface Layer {
  key: string
  name: string
  color: string
  values: number[]
}

/** Stacked columns over time: how much each item weighs, period by period. */
export function StackChart({ layers, labels, titles, height = 260, axis, format = dec }: { layers: Layer[]; labels: string[]; titles: string[]; height?: number; axis?: string; format?: (v: number) => string }) {
  const [ref, w, k] = useWidth()
  const c = useCursor(labels.length)
  const L = axis ? 46 : 34
  const T = 12
  const B = 26
  const sums = labels.map((_, i) => layers.reduce((n, l) => n + (l.values[i] ?? 0), 0))
  const ys = ticks(Math.max(...sums, 0), false)
  const top = ys[ys.length - 1]
  const slot = (w - L) / Math.max(labels.length, 1)
  const bar = Math.max(2, Math.min(44, slot * 0.68))
  const y = (v: number) => T + (1 - v / top) * (height - T - B)
  const every = Math.max(1, Math.ceil(labels.length / Math.max(2, Math.floor((w - L) / 76))))
  const move = (cx0: number) => c.put(Math.floor(((cx0 - ref.current!.getBoundingClientRect().left) / k - L) / slot))
  return (
    <div className="grid gap-3">
      <ul className="flex flex-wrap gap-x-5 gap-y-1.5 text-note">
        {layers.map((l) => (
          <li key={l.key} className="flex min-w-0 items-center gap-2">
            <span className="size-3 shrink-0 rounded-[3px]" style={{ background: l.color }} />
            <span className="truncate">{l.name}</span>
          </li>
        ))}
      </ul>
      <div ref={ref} className="relative w-full touch-pan-y" style={{ height: height * k }} tabIndex={0} role="img" aria-label={t('listening_by_playlist_over_time_use')} onPointerMove={(e) => move(e.clientX)} onPointerDown={(e) => move(e.clientX)} onPointerLeave={c.clear} onBlur={c.clear} onKeyDown={c.keys}>
        {w > 0 && (
          <svg width={w * k} height={height * k} viewBox={`0 0 ${w} ${height}`} className="block overflow-visible">
            <Grid ys={ys} y={y} x1={L} x2={w} unit={axis} />
            {labels.map((label, i) => {
              let sum = 0
              const shown = layers.filter((l) => l.values[i] > 0)
              const x = L + slot * i + (slot - bar) / 2
              return (
                <g key={i} opacity={c.at == null || c.at === i ? 1 : 0.45}>
                  {shown.map((l, k) => {
                    const y1 = y(sum)
                    sum += l.values[i]
                    const y2 = y(sum)
                    const h = Math.max(0.5, y1 - y2 - (k ? 2 : 0)) // two pixels of space between one piece and the next
                    return <path key={l.key} d={column(x, y2, bar, h, k === shown.length - 1 ? undefined : 0)} fill={l.color} />
                  })}
                  {i % every === 0 && (
                    <text x={x + bar / 2} y={height - 6} textAnchor="middle" fontSize={12} fill="var(--c-muted)">
                      {label}
                    </text>
                  )}
                </g>
              )
            })}
          </svg>
        )}
        {c.at != null && (
          <Tip x={(L + slot * (c.at + 0.5)) * k} w={w * k}>
            <strong className="text-sm">{format(sums[c.at])}</strong>
            <span className="mb-1 text-muted">{titles[c.at]}</span>
            {[...layers].reverse().map(
              (l) =>
                l.values[c.at!] > 0 && (
                  <span key={l.key} className="flex items-center gap-2">
                    <span className="h-[3px] w-3 shrink-0 rounded-full" style={{ background: l.color }} />
                    <span className="min-w-0 flex-1 truncate">{l.name}</span>
                    <span className="num font-semibold">{format(l.values[c.at!])}</span>
                  </span>
                ),
            )}
          </Tip>
        )}
      </div>
    </div>
  )
}

/** A few columns with their value on top: length ranges, days of the week. */
export function Columns({ rows, height = 170, format = dec, note }: { rows: { label: string; value: number }[]; height?: number; format?: (v: number) => string; note?: (v: number) => string }) {
  const max = Math.max(...rows.map((r) => r.value), 0)
  return (
    <ol className="flex items-end gap-1.5 sm:gap-3" style={{ height: `${height / 16}rem` }}>
      {rows.map((r) => (
        <li key={r.label} title={note?.(r.value)} className="flex h-full min-w-0 flex-1 flex-col items-center justify-end gap-1.5 text-center">
          <span className="num text-note font-semibold">{format(r.value)}</span>
          <span className="w-full max-w-14 rounded-t-[4px] bg-brand" style={{ height: `${max ? (r.value / max) * 68 : 0}%`, minHeight: 2 }} />
          <span className="h-8 text-xs leading-tight text-muted">{r.label}</span>
        </li>
      ))}
    </ol>
  )
}

/** Parts of a whole on a single bar, with names and percentages below. */
export function SplitBar({ parts }: { parts: { name: string; value: number; color: string; note?: string }[] }) {
  const sum = parts.reduce((n, p) => n + p.value, 0)
  if (!sum) return <p className="py-4 text-sm text-muted">{t('no_data_in_this_period')}</p>
  return (
    <div className="grid gap-4">
      <div className="flex h-7 gap-[2px] overflow-hidden rounded-[4px]">
        {parts.map((p) => (
          <span key={p.name} title={`${p.name}: ${dec((p.value / sum) * 100)}%`} style={{ background: p.color, flexGrow: p.value, flexBasis: 0, minWidth: p.value ? 3 : 0 }} />
        ))}
      </div>
      <ul className="grid gap-2 text-sm">
        {parts.map((p) => (
          <li key={p.name} className="flex items-baseline gap-2.5">
            <span className="size-3 shrink-0 translate-y-px rounded-[3px]" style={{ background: p.color }} />
            <span className="min-w-0 flex-1 truncate">
              {p.name}
              {p.note && <span className="text-muted">, {p.note}</span>}
            </span>
            <span className="num font-semibold">{dec((p.value / sum) * 100, 0)}%</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** Two shares compared on the same row: how much airtime it takes and how much listening it brings. */
export function Dumbbell({ rows, a, b }: { rows: { key: string; name: string; a: number; b: number; note: ReactNode }[]; a: string; b: string }) {
  const max = Math.max(...rows.flatMap((r) => [r.a, r.b]), 1)
  const step = max > 60 ? 25 : max > 30 ? 10 : max > 12 ? 5 : 2
  const top = Math.ceil(max / step) * step
  const pos = (v: number) => `${(v / top) * 100}%`
  const scale = Array.from({ length: top / step + 1 }, (_, i) => i * step)
  return (
    <div className="grid gap-3">
      <ul className="flex flex-wrap gap-x-5 gap-y-1.5 text-note">
        <li className="flex items-center gap-2">
          <span className="size-3 rounded-full border-2 border-muted" />
          {a}
        </li>
        <li className="flex items-center gap-2">
          <span className="size-3 rounded-full bg-brand" />
          {b}
        </li>
      </ul>
      <ul className="grid gap-1">
        {rows.map((r) => (
          <li key={r.key} title={`${r.name}. ${a}: ${dec(r.a)}%. ${b}: ${dec(r.b)}%`} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 sm:grid-cols-[minmax(0,11rem)_1fr_9.5rem]">
            <span className="truncate text-sm">{r.name}</span>
            <span className="relative mx-2 h-8 max-sm:order-3 max-sm:col-span-2">
              {scale.map((v) => (
                <span key={v} className="absolute inset-y-0 w-px bg-line/60" style={{ left: pos(v) }} />
              ))}
              <span className="absolute top-1/2 h-1 -translate-y-1/2 rounded-full bg-brand/30" style={{ left: pos(Math.min(r.a, r.b)), width: pos(Math.abs(r.a - r.b)) }} />
              <span className="absolute top-1/2 size-3.5 -translate-1/2 rounded-full border-2 border-muted bg-surface" style={{ left: pos(r.a) }} />
              <span className="absolute top-1/2 size-3.5 -translate-1/2 rounded-full border-2 border-surface bg-brand" style={{ left: pos(r.b) }} />
            </span>
            <span className="text-right text-note">{r.note}</span>
          </li>
        ))}
        <li aria-hidden className="grid sm:grid-cols-[minmax(0,11rem)_1fr_9.5rem] sm:gap-x-4">
          <span className="relative mx-2 h-5 sm:col-start-2">
            {scale.map((v) => (
              <span key={v} className="num absolute -translate-x-1/2 text-xs text-muted" style={{ left: pos(v) }}>
                {v}%
              </span>
            ))}
          </span>
        </li>
      </ul>
    </div>
  )
}

/** Tiny line next to a number. */
export function Spark({ values, className }: { values: number[]; className?: string }) {
  const max = Math.max(...values, 0) || 1
  if (values.length < 2) return null
  const d = values.map((v, i) => `${i ? 'L' : 'M'}${((i / (values.length - 1)) * 100).toFixed(1)},${(22 - (v / max) * 20).toFixed(1)}`).join('')
  return (
    <svg viewBox="0 0 100 24" preserveAspectRatio="none" aria-hidden className={cx('h-6 w-full', className)}>
      <path d={d} fill="none" stroke="currentColor" strokeWidth={1.5} vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
    </svg>
  )
}

export const Tip = ({ x, w, children }: { x: number; w: number; children: ReactNode }) => (
  <div className="pointer-events-none absolute top-1 z-10 grid w-max max-w-64 rounded-ctl border border-line bg-surface px-3 py-2 text-note leading-snug shadow-lg" style={x > w / 2 ? { right: w - x + 12 } : { left: x + 12 }}>
    {children}
  </div>
)

/** Ranking: one bar per item, with its value next to it. */
export function BarList({ rows, format, empty = t('no_data_in_this_period') }: { rows: { name: string; value: number; note?: string }[]; format: (v: number) => string; empty?: string }) {
  const [all, setAll] = useState(false)
  const max = Math.max(...rows.map((r) => r.value), 0)
  if (!rows.length) return <p className="py-4 text-sm text-muted">{empty}</p>
  const list = all ? rows : rows.slice(0, 6)
  return (
    <div className="grid gap-2.5">
      <ul className="grid gap-2.5">
        {list.map((r, i) => (
          <li key={r.name + i} title={r.note} className="group grid gap-1 text-sm">
            <span className="flex justify-between gap-4">
              <span className="truncate">{r.name}</span>
              <span className="num shrink-0 font-semibold">{format(r.value)}</span>
            </span>
            <span className="h-2 rounded-r-[4px] bg-sunken">
              <span className="block h-full rounded-r-[4px] bg-brand transition-opacity group-hover:opacity-75" style={{ width: `${max ? Math.max(0.6, (r.value / max) * 100) : 0}%` }} />
            </span>
          </li>
        ))}
      </ul>
      {rows.length > 6 && (
        <Button small variant="plain" className="justify-self-start" onClick={() => setAll(!all)}>
          {all ? t('show_less') : t('show_all_n', { n: rows.length })}
        </Button>
      )}
    </div>
  )
}

/** Day × hour: the darker the cell, the more people listen. Averages by hour and by day along the edges. */
export function Heatmap({ cells }: { cells: { dow: number; hour: number; avg: number }[] }) {
  const [hover, setHover] = useState<{ dow: number; hour: number } | null>(null)
  const map = new Map(cells.map((c) => [c.dow * 100 + c.hour, c.avg]))
  const max = Math.max(...cells.map((c) => c.avg), 0)
  const mean = (l: { avg: number }[]) => (l.length ? l.reduce((n, c) => n + c.avg, 0) / l.length : 0)
  const hours = Array.from({ length: 24 }, (_, h) => mean(cells.filter((c) => c.hour === h)))
  const days = DAYS.map((_, i) => mean(cells.filter((c) => c.dow === i + 1)))
  const maxH = Math.max(...hours, 0) || 1
  const maxD = Math.max(...days, 0) || 1
  const tone = (v: number | undefined) => (v == null ? 'var(--c-sunken)' : `color-mix(in oklab, var(--c-brand) ${max ? 8 + (v / max) * 92 : 8}%, var(--c-surface))`)
  const cur = hover && map.get(hover.dow * 100 + hover.hour)
  return (
    <div className="grid gap-3">
      <div>
        <div className="grid grid-cols-[2rem_repeat(24,minmax(0,1fr))_1.8rem] gap-px sm:grid-cols-[2.6rem_repeat(24,minmax(0,1fr))_4.5rem] sm:gap-[2px]" onMouseLeave={() => setHover(null)}>
          <span />
          {hours.map((v, h) => (
            <span key={h} title={t('from_start_to_end_n', { start: hourMark(h), end: hourMark((h + 1) % 24), n: dec(v) })} className="flex h-10 items-end pb-0.5">
              <span className={cx('w-full rounded-t-[3px]', hover?.hour === h ? 'bg-ink' : 'bg-brand/45')} style={{ height: `${(v / maxH) * 100}%`, minHeight: 1 }} />
            </span>
          ))}
          <span />
          {DAYS.map((d, i) => (
            <div key={d} className="contents">
              <span className="self-center text-note text-muted">{d.slice(0, 3)}</span>
              {Array.from({ length: 24 }, (_, h) => (
                <span key={h} onMouseEnter={() => setHover({ dow: i + 1, hour: h })} onClick={() => setHover({ dow: i + 1, hour: h })} className={cx('h-6 rounded-[2px] sm:rounded-[3px]', hover?.dow === i + 1 && hover.hour === h && 'outline-2 outline-ink')} style={{ background: tone(map.get((i + 1) * 100 + h)) }} />
              ))}
              <span title={t('day_n_on_average', { day: d, n: dec(days[i]) })} className="flex items-center pl-1">
                <span className={cx('h-4 rounded-r-[3px]', hover?.dow === i + 1 ? 'bg-ink' : 'bg-brand/45')} style={{ width: `${(days[i] / maxD) * 100}%`, minWidth: 1 }} />
              </span>
            </div>
          ))}
          <span />
          {Array.from({ length: 24 }, (_, h) => (
            <span key={h} className={cx('num w-0 text-xs whitespace-nowrap text-muted', h % 6 !== 0 && 'max-sm:invisible')}>
              {h % 3 === 0 ? hourTick(h) : ''}
            </span>
          ))}
        </div>
      </div>
      <div className="flex min-h-5 flex-wrap items-center justify-between gap-3 text-note text-muted">
        <span>
          {hover ? (
            <>
              {t('day_from_from_to_to', { day: DAYS[hover.dow - 1], from: hourMark(hover.hour), to: hourMark((hover.hour + 1) % 24) })}: <strong className="text-ink">{cur == null ? t('no_data') : t('n_listeners_on_average_2', { n: dec(cur) })}</strong>
            </>
          ) : (
            t('hover_over_a_cell_to_read')
          )}
        </span>
        <span className="flex items-center gap-1.5">
          0
          <span className="flex gap-[2px]">
            {[0, 0.25, 0.5, 0.75, 1].map((v) => (
              <span key={v} className="size-3.5 rounded-[3px]" style={{ background: tone(v * max) }} />
            ))}
          </span>
          {dec(max)}
        </span>
      </div>
    </div>
  )
}

/** Chart title with a switch to the table of values. */
export function ChartPanel({ title, note, head, rows, actions, children }: { title: string; note?: ReactNode; head: string[]; rows: (string | number)[][]; actions?: ReactNode; children: ReactNode }) {
  const [table, setTable] = useState(false)
  useEffect(() => setTable(false), [title])
  return (
    <section className="min-w-0 rounded-panel bg-surface">
      <header className="flex min-h-14 flex-wrap items-center justify-between gap-2 px-5 pt-3 pb-1">
        <div>
          <h2 className="text-base font-bold">{title}</h2>
          {note && <p className="text-note text-muted">{note}</p>}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {actions}
          {rows.length > 0 && (
            <Button small variant="plain" onClick={() => setTable(!table)}>
              {table ? t('see_the_chart') : t('see_the_numbers')}
            </Button>
          )}
        </div>
      </header>
      {table ? (
        <div className="max-h-96 overflow-y-auto pb-2">
          <Table head={head}>
            {rows.map((r, i) => (
              <tr key={i}>
                {r.map((c, j) => (
                  <td key={j} className="num">
                    {typeof c === 'number' ? dec(c) : c}
                  </td>
                ))}
              </tr>
            ))}
          </Table>
        </div>
      ) : (
        <div className="px-5 pt-1 pb-5">{children}</div>
      )}
    </section>
  )
}
