import { Tip, Grid, ticks, useCursor, useWidth } from './charts'
import { dec } from '@/lib/format'
import { t } from '@/lib/i18n'

export interface BandPoint {
  /** On the axis: only where a day begins. */
  label?: string
  title: string
  value: number
  low: number
  high: number
  extra?: string
}

/** A guess for every hour, with the band it should stay in. */
export function BandChart({ points, unit, height = 260 }: { points: BandPoint[]; unit: string; height?: number }) {
  const [ref, w, k] = useWidth()
  const c = useCursor(points.length)
  const L = 40
  const R = 10
  const T = 12
  const B = 26
  const ys = ticks(Math.max(...points.map((p) => p.high), 0))
  const top = ys[ys.length - 1]
  const x = (i: number) => L + (i / Math.max(points.length - 1, 1)) * (w - L - R)
  const y = (v: number) => T + (1 - v / top) * (height - T - B)
  const line = (vs: number[], back?: boolean) => (back ? vs.map((v, i) => [v, i]).reverse() : vs.map((v, i) => [v, i])).map(([v, i], n) => `${n || back ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join('')
  const cur = c.at != null ? points[c.at] : null
  const starts = points.flatMap((p, i) => (p.label ? [i] : []))
  const move = (cx: number) => c.put(Math.round((((cx - ref.current!.getBoundingClientRect().left) / k - L) / (w - L - R)) * (points.length - 1)))
  return (
    <div ref={ref} className="relative w-full touch-pan-y" style={{ height: height * k }} tabIndex={0} role="img" aria-label={t('trends_unit_use_the_arrow_keys', { unit })} onPointerMove={(e) => move(e.clientX)} onPointerDown={(e) => move(e.clientX)} onPointerLeave={c.clear} onBlur={c.clear} onKeyDown={c.keys}>
      {w > 0 && points.length > 0 && (
        <svg width={w * k} height={height * k} viewBox={`0 0 ${w} ${height}`} className="block overflow-visible">
          <Grid ys={ys} y={y} x1={L} x2={w - R} />
          {starts.map((i, n) => {
            const wide = x(starts[n + 1] ?? points.length - 1) - x(i)
            return (
              <g key={i}>
                <line x1={x(i)} x2={x(i)} y1={T} y2={height - B + 6} stroke="var(--c-line)" strokeWidth={1} />
                {wide > 30 && (
                  <text x={x(i) + wide / 2} y={height - 6} textAnchor="middle" fontSize={12} fill="var(--c-muted)">
                    {points[i].label}
                  </text>
                )}
              </g>
            )
          })}
          <path d={`${line(points.map((p) => p.high))}${line(points.map((p) => p.low), true)}Z`} fill="var(--c-brand)" opacity={0.18} />
          <path d={line(points.map((p) => p.value))} fill="none" stroke="var(--c-brand)" strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
          {c.at != null && cur && (
            <>
              <line x1={x(c.at)} x2={x(c.at)} y1={T} y2={y(0)} stroke="var(--c-muted)" strokeWidth={1} />
              <circle cx={x(c.at)} cy={y(cur.value)} r={5} fill="var(--c-brand)" stroke="var(--c-surface)" strokeWidth={2} />
            </>
          )}
        </svg>
      )}
      {c.at != null && cur && (
        <Tip x={x(c.at) * k} w={w * k}>
          <strong className="text-sm">
            {t('about_number', { n: dec(cur.value, 0) })} {unit}
          </strong>
          <span className="text-muted">{cur.title}</span>
          <span className="text-muted">{t('from_low_to_high', { low: dec(cur.low, 0), high: dec(cur.high, 0) })}</span>
          {cur.extra && <span className="text-muted">{cur.extra}</span>}
        </Tip>
      )}
    </div>
  )
}
