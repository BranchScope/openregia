import { useEffect, useImperativeHandle, useRef, useState } from 'react'
import type { PointerEvent as Press, ReactNode, Ref } from 'react'
import { AudioLines, Drum, Headphones, Mic, Music, VolumeX } from 'lucide-react'
import { t } from '@/lib/i18n'
import { edges, edit, endOf, lineAt, lookAt, moment, move, ms, pull, reelLength, shape, sourceOf, talksOf, trim } from '@/lib/reel'
import type { Look, ReelClip, ReelTrack } from '@/lib/reel'
import { useScale } from '@/lib/size'
import { cx } from '.'
import { useCanvas } from './canvas'

// The tracks of the editing desk. The clips are buttons, so that the keyboard and the screen readers find them; the waves under them
// are one drawing for each track, as wide as what is seen.

const TALL = 76
const TOP = 1.5 // the loudest point of the volume line
export const MOST = 400 // pixels in a second
const KIND = { voice: 'bg-brand-soft border-brand', music: 'bg-amber-soft border-amber', effects: 'bg-ok-soft border-ok' }
export const KindIcon = ({ kind, className = 'size-4' }: { kind: ReelTrack['kind']; className?: string }) => (kind === 'voice' ? <Mic className={className} /> : kind === 'music' ? <Music className={className} /> : kind === 'effects' ? <Drum className={className} /> : <AudioLines className={className} />)

export interface LineHandle {
  /** Shows the whole piece. */
  fit: () => void
  zoom: (by: number) => void
  /** Brings a moment into view. */
  show: (at: number) => void
}
export function ReelLine({
  ref,
  base,
  tracks,
  onDraft,
  onChange,
  clip,
  track,
  onClip,
  onTrack,
  only,
  onOnly,
  onMute,
  time,
  playing,
  onSeek,
  writing,
}: {
  ref: Ref<LineHandle>
  base: string
  tracks: ReelTrack[]
  /** While something is being dragged. */
  onDraft: (l: ReelTrack[] | null) => void
  onChange: (l: ReelTrack[]) => void
  clip?: string
  track?: string
  onClip: (key?: string) => void
  onTrack: (key: string) => void
  only: Set<string>
  onOnly: (key: string) => void
  onMute: (key: string) => void
  time: () => number
  playing: boolean
  onSeek: (at: number) => void
  /** Where a voice is being recorded, and since when. */
  writing?: { track: string; at: number; since: number }
}) {
  const box = useRef<HTMLDivElement>(null)
  const head = useRef<HTMLDivElement>(null)
  const fresh = useRef<HTMLDivElement>(null)
  const lanes = useRef(new Map<string, HTMLElement>())
  const [wide, setWide] = useState(0)
  const [scale, setScale] = useState(0) // pixels in a second
  const [x, setX] = useState(0)
  const long = reelLength(tracks, true)
  const total = Math.max(long + 20, wide / (scale || 1))
  const fitting = Math.max(0.05, Math.min(MOST, (wide - 24) / Math.max(20, long + 2)))
  const least = Math.min(fitting, 2)

  useEffect(() => {
    const o = new ResizeObserver(([e]) => setWide(e.contentRect.width))
    o.observe(box.current!)
    return () => o.disconnect()
  }, [])
  useEffect(() => {
    if (wide && !scale) setScale(fitting)
  }, [wide]) // eslint-disable-line
  // The moment in the middle of the eye stays there while everything around it grows.
  const keep = useRef<{ at: number; px: number } | null>(null)
  const resize = (next: number, px?: number) => {
    const b = box.current!
    const head = time() * scale - b.scrollLeft
    px ??= head >= 0 && head <= wide ? head : wide / 2
    keep.current = { at: (b.scrollLeft + px) / scale, px }
    setScale(Math.max(least, Math.min(MOST, next)))
  }
  useEffect(() => {
    if (keep.current) box.current!.scrollLeft = keep.current.at * scale - keep.current.px
    keep.current = null
  }, [scale])
  const show = (at: number) => {
    const b = box.current!
    if (at * scale < b.scrollLeft || at * scale > b.scrollLeft + wide - 24) b.scrollLeft = at * scale - wide * 0.15
  }
  useImperativeHandle(ref, () => ({ fit: () => resize(fitting), zoom: (by) => resize(scale * by), show }))
  useEffect(() => {
    const b = box.current!
    const wheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return
      e.preventDefault()
      resize(scale * 2 ** (-e.deltaY / 200), e.clientX - b.getBoundingClientRect().left)
    }
    b.addEventListener('wheel', wheel, { passive: false })
    return () => b.removeEventListener('wheel', wheel)
  })

  // The line of the moment moves by itself: nothing else has to be drawn again.
  const held = useRef(false) // somebody is dragging or scrolling: the page does not run after the sound
  useEffect(() => {
    let id = 0
    const step = () => {
      const at = time()
      if (head.current) head.current.style.transform = `translateX(${at * scale}px)`
      if (fresh.current && writing) fresh.current.style.width = `${Math.max(2, ((Date.now() - writing.since) / 1000) * scale)}px`
      if (playing && !held.current) {
        const b = box.current!
        if (at * scale > b.scrollLeft + wide * 0.9 || at * scale < b.scrollLeft) b.scrollLeft = at * scale - wide * 0.1
      }
      id = requestAnimationFrame(step)
    }
    step()
    return () => cancelAnimationFrame(id)
  }, [scale, playing, wide, writing]) // eslint-disable-line

  const secondAt = (px: number) => (box.current!.scrollLeft + px - box.current!.getBoundingClientRect().left) / scale

  /** Follows a finger or the mouse until it goes up. f gets the moment under it. It begins after a few pixels: a tap is a tap. */
  const drag = (e: Press, f: (at: number, y: number) => ReelTrack[]) => {
    if (e.button) return
    e.preventDefault()
    e.stopPropagation()
    const b = box.current!
    let px = e.clientX
    let y = e.clientY
    let moved = false
    let now: ReelTrack[] | null = null
    let id = 0
    held.current = true
    const go = () => onDraft((now = f(secondAt(px), y)))
    const roll = () => {
      const r = b.getBoundingClientRect()
      const by = moved ? (px < r.left + 32 ? -8 : px > r.right - 32 ? 8 : 0) : 0
      if (by) {
        b.scrollLeft += by
        go()
      }
      id = requestAnimationFrame(roll)
    }
    id = requestAnimationFrame(roll)
    const moving = (ev: PointerEvent) => {
      if (ev.pointerId !== e.pointerId || (!moved && Math.hypot(ev.clientX - e.clientX, ev.clientY - e.clientY) < 4)) return
      if (!moved) b.setPointerCapture(e.pointerId) // not on the clip, which goes away when it changes track
      moved = true
      px = ev.clientX
      y = ev.clientY
      go()
    }
    const over = (ev: PointerEvent) => {
      if (ev.pointerId !== e.pointerId) return
      cancelAnimationFrame(id)
      held.current = false
      removeEventListener('pointermove', moving)
      removeEventListener('pointerup', over)
      removeEventListener('pointercancel', over)
      onDraft(null)
      if (now && ev.type === 'pointerup') onChange(now)
    }
    addEventListener('pointermove', moving)
    addEventListener('pointerup', over)
    addEventListener('pointercancel', over)
  }
  const reach = 8 / (scale || 1)
  const carry = (e: Press, c: ReelClip, from: string) => {
    const grip = secondAt(e.clientX) - c.at
    const marks = [...edges(tracks, c.key), time()]
    const before = tracks
    drag(e, (at, y) => {
      let to = Math.max(0, at - grip)
      const a = pull(to, marks, reach)
      const b = pull(to + c.length, marks, reach) - c.length
      if (a !== to) to = a
      else if (b > 0) to = b
      const under = [...lanes.current].find(([, el]) => (({ top, bottom }) => y >= top && y < bottom)(el.getBoundingClientRect()))?.[0]
      return move(before, c.key, to, under ?? from)
    })
  }
  const scrub = (e: Press) => {
    if (e.button) return
    const el = e.currentTarget as HTMLElement
    el.setPointerCapture(e.pointerId)
    onSeek(Math.max(0, secondAt(e.clientX)))
    const moving = (ev: PointerEvent) => onSeek(Math.max(0, secondAt(ev.clientX)))
    const over = () => (el.removeEventListener('pointermove', moving), el.removeEventListener('pointerup', over), el.removeEventListener('pointercancel', over))
    el.addEventListener('pointermove', moving)
    el.addEventListener('pointerup', over)
    el.addEventListener('pointercancel', over)
  }
  const talks = talksOf(tracks)
  return (
    <div ref={box} className="relative isolate overflow-x-auto overscroll-x-contain" data-reel onScroll={(e) => setX(e.currentTarget.scrollLeft)}>
      {!!scale && (
        <div className="relative" style={{ width: total * scale }}>
          <div className="h-8 cursor-pointer touch-none border-b border-line bg-sunken" onPointerDown={scrub}>
            <Ruler x={x} wide={wide} scale={scale} />
          </div>
          {tracks.map((tr) => (
            <section key={tr.key} aria-label={tr.name} className={cx('border-b border-line/60', (tr.mute || (only.size > 0 && !only.has(tr.key))) && 'opacity-55')} ref={(el) => void (el ? lanes.current.set(tr.key, el) : lanes.current.delete(tr.key))}>
              <div className={cx('sticky left-0 z-20 flex h-9 items-center gap-1 pl-2', track === tr.key ? 'bg-brand-soft' : 'bg-surface')} style={{ width: wide }}>
                <button type="button" aria-pressed={track === tr.key} className="flex min-h-8 min-w-0 items-center gap-2 rounded-ctl px-2 text-note font-bold hover:bg-sunken" onClick={() => onTrack(tr.key)}>
                  <KindIcon kind={tr.kind} />
                  <span className="truncate">{tr.name}</span>
                </button>
                <Toggle on={!!tr.mute} label={t('mute_name', { name: tr.name })} onClick={() => onMute(tr.key)}>
                  <VolumeX className="size-4" />
                </Toggle>
                <Toggle on={only.has(tr.key)} label={t('hear_only_name', { name: tr.name })} onClick={() => onOnly(tr.key)}>
                  <Headphones className="size-4" />
                </Toggle>
              </div>
              <div
                className="relative isolate bg-sunken/50"
                style={{ height: TALL }}
                onClick={(e) => {
                  if (e.target !== e.currentTarget) return
                  onSeek(Math.max(0, secondAt(e.clientX)))
                  onTrack(tr.key)
                }}
              >
                <Waves base={base} t={tr} talks={talks} x={x} wide={wide} scale={scale} />
                {tr.clips.map((c) => (endOf(c) * scale < x - 200 || c.at * scale > x + wide + 200) && c.key !== clip ? null : <Clip key={c.key} c={c} tr={tr} on={c.key === clip} scale={scale} x={x} onClip={onClip} carry={carry} drag={drag} tracks={tracks} base={base} onChange={onChange} marks={() => [...edges(tracks, c.key), time()]} reach={reach} second={secondAt} />)}
                {writing?.track === tr.key && <div ref={fresh} className="absolute inset-y-0 rounded-[4px] bg-[#c9281e]/70" style={{ left: writing.at * scale }} data-writing />}
              </div>
            </section>
          ))}
          <div ref={head} aria-hidden className="pointer-events-none absolute inset-y-0 left-0 z-30 w-0">
            <span className="absolute inset-y-0 -left-px w-0.5 bg-lamp" />
            <span className="absolute top-0 -left-1.5 size-3 rounded-b-full bg-lamp" />
          </div>
        </div>
      )}
    </div>
  )
}

const Toggle = ({ on, label, onClick, children }: { on: boolean; label: string; onClick: () => void; children: ReactNode }) => (
  <button type="button" aria-pressed={on} aria-label={label} title={label} onClick={onClick} className={cx('grid size-8 shrink-0 place-items-center rounded-ctl transition', on ? 'bg-brand text-on-brand' : 'text-muted hover:bg-sunken hover:text-ink')}>
    {children}
  </button>
)

function Clip({ c, tr, on, scale, x, onClip, carry, drag, tracks, base, onChange, marks, reach, second }: { c: ReelClip; tr: ReelTrack; on: boolean; scale: number; x: number; onClip: (key: string) => void; carry: (e: Press, c: ReelClip, from: string) => void; drag: (e: Press, f: (at: number, y: number) => ReelTrack[]) => void; tracks: ReelTrack[]; base: string; onChange: (l: ReelTrack[]) => void; marks: () => number[]; reach: number; second: (px: number) => number }) {
  const [left, w] = [c.at * scale, Math.max(3, c.length * scale)]
  const side = (k: 'from' | 'to') => (e: Press) => {
    const l = marks()
    let long = c.from + c.length // until the file has been read, a clip can only become shorter
    void lookAt(base, c).then((x) => (long = x.length), () => undefined)
    drag(e, (at) => trim(tracks, c.key, k, pull(at, l, reach), long))
  }
  const fade = (k: 'in' | 'out') => (e: Press) =>
    drag(e, (at) => {
      const v = ms(Math.max(0, Math.min(c.length - (k === 'in' ? (c.out ?? 0) : (c.in ?? 0)), k === 'in' ? at - c.at : endOf(c) - at)))
      return edit(tracks, c.key, { [k]: v < 0.03 ? 0 : v })
    })
  const point = (i: number, o: { t: number; v: number } | null) => edit(tracks, c.key, { line: o ? c.line!.with(i, o) : c.line!.toSpliced(i, 1) })
  const free = (i: number, s: number) => ms(Math.max((c.line![i - 1]?.t ?? c.from) + (i ? 0.02 : 0), Math.min((c.line![i + 1]?.t ?? c.from + c.length) - (c.line![i + 1] ? 0.02 : 0), s)))
  return (
    <>
      <button
        type="button"
        aria-pressed={on}
        aria-label={t('name_from_time_for_length', { name: c.title, at: moment(c.at), length: moment(c.length) })}
        title={c.title}
        data-clip={c.key}
        className={cx('absolute inset-y-0 overflow-hidden rounded-[4px] border text-left select-none', KIND[tr.kind], on ? 'z-10 touch-none border-2 shadow-[0_0_0_2px_var(--c-ink)]' : 'cursor-pointer', on && 'cursor-grab')}
        style={{ left, width: w }}
        onPointerDown={(e) => {
          if (e.button || (e.pointerType !== 'mouse' && !on)) return // a finger first chooses, and then moves: until then it scrolls the page
          onClip(c.key)
          e.currentTarget.focus()
          carry(e, c, tr.key)
        }}
        onClick={() => onClip(c.key)}
        onDoubleClick={(e) => {
          const s = ms(c.from + second(e.clientX) - c.at)
          onChange(edit(tracks, c.key, { line: [...(c.line ?? []), { t: s, v: lineAt(c.line ?? [], s) }].sort((a, b) => a.t - b.t) }))
        }}
      >
        <span className="block truncate px-1 text-[0.6875rem] leading-4 font-semibold" style={{ marginLeft: Math.max(0, Math.min(x - left, w - 40)) }}>
          {w > 24 && c.title}
        </span>
      </button>
      {on && (
        <>
          {(['from', 'to'] as const).map((k) => (
            <span key={k} aria-hidden data-edge={k} title={t(k === 'from' ? 'drag_the_beginning' : 'drag_the_end')} onPointerDown={side(k)} className={cx('absolute inset-y-0 z-20 grid w-4 cursor-ew-resize touch-none place-items-center bg-ink pointer-coarse:w-6', k === 'from' ? '-translate-x-full rounded-l-[6px]' : 'rounded-r-[6px]')} style={{ left: k === 'from' ? left : left + w }}>
              <span className="h-5 w-0.5 rounded-full bg-surface" />
            </span>
          ))}
          {w > 40 &&
            (['in', 'out'] as const).map((k) => (
              <span key={k} aria-hidden data-fade={k} title={t(k === 'in' ? 'fade_in' : 'fade_out')} onPointerDown={fade(k)} className="absolute top-0 z-20 -ml-3 grid size-6 cursor-ew-resize touch-none place-items-center" style={{ left: k === 'in' ? left + (c.in ?? 0) * scale : left + w - (c.out ?? 0) * scale }}>
                <span className="size-3 rotate-45 border-2 border-surface bg-ink" />
              </span>
            ))}
          {(c.line ?? []).map((p, i) =>
            p.t < c.from - 0.001 || p.t > c.from + c.length + 0.001 ? null : (
              <span
                key={i}
                role="slider"
                tabIndex={0}
                aria-label={t('volume_at_time', { at: moment(c.at + p.t - c.from) })}
                aria-orientation="vertical"
                aria-valuemin={0}
                aria-valuemax={TOP * 100}
                aria-valuenow={Math.round(p.v * 100)}
                aria-valuetext={`${Math.round(p.v * 100)}%`}
                className="absolute z-20 -mt-3 -ml-3 grid size-6 cursor-move touch-none place-items-center rounded-full"
                style={{ left: left + (p.t - c.from) * scale, top: (1 - p.v / TOP) * TALL }}
                onPointerDown={(e) => {
                  e.currentTarget.focus()
                  const r = e.currentTarget.parentElement!.getBoundingClientRect()
                  drag(e, (at, y) => point(i, { t: free(i, c.from + at - c.at), v: Math.max(0, Math.min(TOP, Math.round((1 - (y - r.top) / r.height) * TOP * 50) / 50)) }))
                }}
                onKeyDown={(e) => {
                  const o = { ArrowUp: { ...p, v: Math.min(TOP, p.v + 0.05) }, ArrowDown: { ...p, v: Math.max(0, p.v - 0.05) }, ArrowLeft: { ...p, t: free(i, p.t - 0.1) }, ArrowRight: { ...p, t: free(i, p.t + 0.1) }, Delete: null, Backspace: null }[e.key]
                  if (o === undefined) return
                  e.preventDefault()
                  e.stopPropagation()
                  onChange(point(i, o))
                }}
              >
                <span className="size-3 rounded-full border-2 border-surface bg-lamp" />
              </span>
            ),
          )}
        </>
      )}
    </>
  )
}

const STEPS = [0.1, 0.5, 1, 5, 10, 30, 60, 300, 600, 1800]
function Ruler({ x, wide, scale }: { x: number; wide: number; scale: number }) {
  const text = useScale()
  const ref = useCanvas(wide, 31, (g) => {
    const step = STEPS.find((s) => s * scale >= 70) ?? 3600
    g.font = `${11 * Math.min(text, 1.4)}px system-ui, sans-serif`
    for (let s = Math.floor(x / scale / step) * step; s * scale < x + wide; s += step) {
      const p = Math.round(s * scale - x)
      g.globalAlpha = 0.5
      g.fillRect(p, 20, 1, 11)
      for (let k = 1; k < 5; k++) g.fillRect(Math.round((s + (step * k) / 5) * scale - x), 26, 1, 5)
      g.globalAlpha = 1
      g.fillText(moment(s, step < 1 ? 1 : 0), p + 4, 14)
    }
  })
  return <canvas ref={ref} aria-hidden className="pointer-events-none sticky left-0 block text-muted" style={{ width: wide, height: 31 }} />
}

const drawn = new Map<string, Look | null>() // null: it cannot be read
function Waves({ base, t: tr, talks, x, wide, scale }: { base: string; t: ReelTrack; talks: [number, number][]; x: number; wide: number; scale: number }) {
  const [, again] = useState(0)
  const seen = tr.clips.filter((c) => endOf(c) * scale > x && c.at * scale < x + wide)
  const need = [...new Set(seen.map(sourceOf))].join()
  useEffect(() => {
    let here = true
    for (const c of seen) {
      const k = base + sourceOf(c)
      if (!drawn.get(k)) void lookAt(base, c).then((l) => drawn.set(k, l), () => drawn.set(k, null)).then(() => here && again((n) => n + 1))
    }
    return () => void (here = false)
  }, [need, base]) // eslint-disable-line
  const ref = useCanvas(wide, TALL, (g) => {
    const mid = TALL / 2 + 6
    for (const c of seen) {
      const a = Math.max(0, Math.floor(c.at * scale - x))
      const b = Math.min(wide, endOf(c) * scale - x)
      const l = drawn.get(base + sourceOf(c))
      if (!l) {
        g.font = '11px system-ui, sans-serif'
        g.save()
        g.beginPath()
        g.rect(a, 0, b - a, TALL)
        g.clip()
        g.fillText(l === null ? t('the_sound_cant_be_read') : t('drawing_the_waveform'), a + 6, mid + 4)
        g.restore()
        continue
      }
      const loud = shape(tr, c, talks)
      for (let p = a; p < b; p += 2) {
        const d = (p + x) / scale - c.at
        const i = Math.floor((c.from + d) * l.rate)
        const end = Math.max(i + 1, Math.floor((c.from + d + 2 / scale) * l.rate))
        let top = 0
        for (let k = i; k < end; k++) top = Math.max(top, l.peaks[k] ?? 0)
        const h = Math.min(1, (top / 255) * Math.sqrt(loud(Math.max(0, Math.min(c.length, d))))) * (TALL - 20)
        g.globalAlpha = 0.72
        g.fillRect(p, mid - h / 2, 1.3, Math.max(1, h))
      }
      if (c.line?.length) {
        g.globalAlpha = 1
        g.lineWidth = 1.5
        g.beginPath()
        for (let p = a; p <= b; p += 2) g.lineTo(p, (1 - lineAt(c.line, c.from + (p + x) / scale - c.at) / TOP) * TALL)
        g.stroke()
      }
    }
    g.globalAlpha = 1
  })
  return <canvas ref={ref} aria-hidden className="pointer-events-none sticky left-0 z-[15] block text-ink" style={{ width: wide, height: TALL }} />
}

