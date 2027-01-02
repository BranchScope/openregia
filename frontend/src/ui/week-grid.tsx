import { useEffect, useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { DAYS, hourMark, hourTick } from '@/lib/format'
import { cx, useNarrow } from '.'

export interface Brush {
  name: string
  color: string
}

const arrows = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -24, ArrowDown: 24 } as Record<string, number>

/** The 168 hours of a week, each with the music it plays. A finger or the mouse paints them, and so do the arrows with Shift or the space bar. */
export function WeekGrid({ hours, lists, brush, stays, live, onChange }: { hours: number[]; lists: Brush[]; brush: number; stays: Map<number, string>; live: Map<number, string>; onChange: (h: number[]) => void }) {
  const box = useRef<HTMLDivElement>(null)
  const painting = useRef(false)
  const now = useRef(hours)
  now.current = hours
  const [at, setAt] = useState(8)
  const cols = useNarrow() ? 12 : 24
  const put = (n: number) => {
    if (now.current[n] === brush) return
    now.current = now.current.map((x, i) => (i === n ? brush : x))
    onChange(now.current)
  }
  useEffect(() => {
    const up = () => (painting.current = false)
    for (const e of ['pointerup', 'pointercancel']) addEventListener(e, up)
    return () => ['pointerup', 'pointercancel'].forEach((e) => removeEventListener(e, up))
  }, [])
  return (
    <div
      ref={box}
      role="group"
      aria-label={t('the_hours_of_the_week')}
      className="grid gap-1.5 select-none"
      onPointerMove={(e) => {
        const n = painting.current && (document.elementFromPoint(e.clientX, e.clientY) as HTMLElement | null)?.closest<HTMLElement>('[data-hour]')?.dataset.hour
        if (n && box.current?.contains(document.elementFromPoint(e.clientX, e.clientY))) put(Number(n))
      }}
    >
      <div aria-hidden className="grid gap-px text-note text-muted" style={{ gridTemplateColumns: `2.5rem repeat(${cols}, minmax(0, 1fr))` }}>
        <span />
        {Array.from({ length: cols }, (_, h) => (
          <span key={h} className="num overflow-visible text-xs whitespace-nowrap">
            {h % 3 ? '' : hourTick(h)}
          </span>
        ))}
      </div>
      {DAYS.map((d, k) =>
        Array.from({ length: 24 / cols }, (_, line) => (
          <div key={k + '.' + line} className={cx('grid gap-px', line > 0 && '-mt-1')} style={{ gridTemplateColumns: `2.5rem repeat(${cols}, minmax(0, 1fr))` }}>
            <span aria-hidden className={cx('self-center truncate text-muted', line ? 'text-xs' : 'text-note')}>
              {line ? hourMark(12) : d.slice(0, 3)}
            </span>
            {Array.from({ length: cols }, (_, c) => {
              const h = line * cols + c
              const n = k * 24 + h
              const x = lists[hours[n]]
              let long = 1 // its name fits where it goes on for a while
              if (!c || hours[n - 1] !== hours[n]) while (c + long < cols && hours[n + long] === hours[n]) long++
              const label = [`${d} ${hourMark(h)}`, x.name, live.has(n) && t('name_is_live_here', { name: live.get(n)! }), stays.has(n) && t('name_stays_here', { name: stays.get(n)! })].filter(Boolean).join(', ')
              return (
                <button
                  key={h}
                  type="button"
                  data-hour={n}
                  aria-label={label}
                  title={label}
                  tabIndex={n === at ? 0 : -1}
                  onFocus={() => setAt(n)}
                  onPointerDown={(e) => {
                    if (e.button > 0) return
                    ;(e.target as HTMLElement).releasePointerCapture?.(e.pointerId)
                    painting.current = true
                    put(n)
                  }}
                  onKeyDown={(e) => {
                    if (e.key === ' ' || e.key === 'Enter') put(n)
                    else if (!arrows[e.key] || n + arrows[e.key] < 0 || n + arrows[e.key] > 167) return
                    else {
                      if (e.shiftKey) put(n + arrows[e.key])
                      box.current?.querySelector<HTMLElement>(`[data-hour="${n + arrows[e.key]}"]`)?.focus()
                    }
                    e.preventDefault()
                  }}
                  className="relative h-8 touch-pan-y rounded-[3px] hover:outline-2 hover:outline-ink/40"
                  style={{ background: stays.has(n) ? 'repeating-linear-gradient(135deg, var(--c-line) 0 3px, var(--c-sunken) 3px 7px)' : `color-mix(in srgb, ${x.color} ${hours[n] ? 38 : 16}%, var(--c-surface))` }}
                >
                  {live.has(n) && <span className="absolute inset-x-0 top-0 h-1 rounded-t-[3px] bg-lamp" />}
                  {long > 2 && hours[n] > 0 && !stays.has(n) && (
                    <span aria-hidden className="pointer-events-none absolute inset-y-0 left-1 z-1 flex items-center overflow-hidden text-xs font-semibold text-ink" style={{ width: `calc(${long * 100}% - 0.5rem)` }}>
                      <span className="truncate">{x.name}</span>
                    </span>
                  )}
                </button>
              )
            })}
          </div>
        )),
      )}
    </div>
  )
}
