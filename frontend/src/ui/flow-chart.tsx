import { dec } from '@/lib/format'
import { t } from '@/lib/i18n'
import { Grid, Tip, ticks, useCursor, useWidth } from './charts'

export interface Mark {
  at: number
  seconds: number
  kind: string
  title: string
  artist?: string
}

const COLORS: Record<string, string> = { track: 'var(--c-s1)', chapter: 'var(--c-s1)', sponsor: 'var(--c-s2)', jingle: 'var(--c-other)', announcement: 'var(--c-other)', host: 'var(--c-other)' }

/** Who is there minute by minute, who comes in and who leaves, and under them what was on. "may": who may have got there, without being sure. */
export function FlowChart({ here, may, came, left, all, marks, talk, label, title, note }: { here: number[]; may?: number[]; came: number[]; left: number[]; all: number[]; marks: Mark[]; talk: [number, number][]; label: (m: number) => string; title: (m: number) => string; note: (m: number) => string | undefined }) {
  const [ref, w, k] = useWidth()
  const n = here.length
  const c = useCursor(n)
  const L = 40
  const R = 10
  const T = 12
  const A = 170 // the height of the curve, then that of who comes and goes
  const M = 76
  const lanes = talk.length ? 2 : 1
  const height = T + A + 14 + M + 12 + lanes * 14 + 24
  const ys = ticks(Math.max(...here, ...(may ?? []), 0))
  const top = ys[ys.length - 1]
  const x = (m: number) => L + (m / n) * (w - L - R)
  const y = (v: number) => T + (1 - v / top) * A
  const mid = T + A + 14 + M / 2
  // A minute when everybody left at once would make all the others disappear.
  const most = Math.max(...came, ...left.filter((_, m) => !all.includes(m)), 1)
  const bar = (v: number) => Math.min(v / most, 1) * (M / 2 - 2)
  const wide = Math.max(1, Math.min((w - L - R) / n - 1, 14))
  const path = (vs: number[]) => vs.map((v, i) => `${i ? 'L' : 'M'}${x(i + 0.5).toFixed(1)},${y(v).toFixed(1)}`).join('')
  const every = Math.max(1, [1, 2, 5, 10, 15, 20, 30, 60, 120].find((e) => ((w - L - R) / n) * e >= 56) ?? 240)
  const lane = T + A + 14 + M + 12
  const s = (sec: number) => x(Math.min(sec / 60, n))
  const move = (cx: number) => c.put(Math.floor((((cx - ref.current!.getBoundingClientRect().left) / k - L) / (w - L - R)) * n))
  const at = c.at
  return (
    <div ref={ref} className="relative w-full touch-pan-y" style={{ height: height * k }} tabIndex={0} role="img" aria-label={t('trends_unit_use_the_arrow_keys', { unit: t('people_lowercase') })} onPointerMove={(e) => move(e.clientX)} onPointerDown={(e) => move(e.clientX)} onPointerLeave={c.clear} onBlur={c.clear} onKeyDown={c.keys}>
      {w > 0 && n > 0 && (
        <svg width={w * k} height={height * k} viewBox={`0 0 ${w} ${height}`} className="block overflow-visible">
          <Grid ys={ys} y={y} x1={L} x2={w - R} />
          <path d={`${path(here)}L${x(n - 0.5)},${y(0)}L${x(0.5)},${y(0)}Z`} fill="var(--c-brand)" opacity={0.1} />
          {may?.some(Boolean) && <path d={path(may)} fill="none" stroke="var(--c-muted)" strokeWidth={1.5} strokeDasharray="2 5" strokeLinecap="round" />}
          <path d={path(here)} fill="none" stroke="var(--c-brand)" strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
          <line x1={L} x2={w - R} y1={mid} y2={mid} stroke="var(--c-line)" strokeWidth={1} />
          {here.map((_, m) => (
            <g key={m}>
              {came[m] > 0 && <rect x={x(m + 0.5) - wide / 2} y={mid - bar(came[m])} width={wide} height={bar(came[m])} fill="var(--c-ok)" />}
              {left[m] > 0 && <rect x={x(m + 0.5) - wide / 2} y={mid} width={wide} height={bar(left[m])} fill="var(--c-lamp)" />}
            </g>
          ))}
          <text x={L - 8} y={mid - M / 2 + 11} textAnchor="end" fontSize={12} fill="var(--c-muted)" className="num">
            {most}
          </text>
          <text x={L - 8} y={mid + M / 2} textAnchor="end" fontSize={12} fill="var(--c-muted)" className="num">
            {most}
          </text>
          {marks.map((b, i) => b.kind !== 'live' && <rect key={i} x={s(b.at)} y={lane} width={Math.max(s(b.at + b.seconds) - s(b.at) - 1, 1)} height={10} rx={2} fill={COLORS[b.kind] ?? 'var(--c-other)'} opacity={0.75} />)}
          {talk.map(([a, b]) => (
            <rect key={a} x={s(a)} y={lane + 14} width={Math.max(s(b) - s(a), 1)} height={8} rx={2} fill="var(--c-s3)" />
          ))}
          {here.map(
            (_, m) =>
              m % every === 0 && (
                <text key={m} x={x(m)} y={height - 6} textAnchor={x(m) > w - 40 ? 'end' : 'middle'} fontSize={12} fill="var(--c-muted)">
                  {label(m)}
                </text>
              ),
          )}
          {at != null && (
            <>
              <line x1={x(at + 0.5)} x2={x(at + 0.5)} y1={T} y2={lane + lanes * 14} stroke="var(--c-muted)" strokeWidth={1} />
              <circle cx={x(at + 0.5)} cy={y(here[at])} r={5} fill="var(--c-brand)" stroke="var(--c-surface)" strokeWidth={2} />
            </>
          )}
        </svg>
      )}
      {at != null && (
        <Tip x={x(at + 0.5) * k} w={w * k}>
          <strong className="text-sm">
            {dec(here[at], 0)} {t('people_lowercase')}
          </strong>
          <span className="text-muted">{title(at)}</span>
          <span>{t('n_came_n_left', { came: came[at], left: left[at] })}</span>
          {may && may[at] > 0 && <span className="text-muted">{t('apps_up_to_here', { n: may[at] })}</span>}
          {note(at) && <span className="line-clamp-4 max-w-64 text-wrap text-muted">{note(at)}</span>}
        </Tip>
      )}
    </div>
  )
}
