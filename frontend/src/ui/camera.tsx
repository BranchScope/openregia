import { useQuery } from '@tanstack/react-query'
import { Move, RotateCcw, Video, VideoOff } from 'lucide-react'
import { useEffect, useLayoutEffect, useReducer, useRef, useState } from 'react'
import type { CSSProperties, KeyboardEvent, PointerEvent as PointerDown, ReactNode } from 'react'
import { api, here } from '@/lib/api'
import { cameraSupported } from '@/lib/camera'
import { handheld } from '@/lib/where'
import type { Camera, Face, Side } from '@/lib/camera'
import { t } from '@/lib/i18n'
import type { Mixer } from '@/lib/mixer'
import { cell, inside, noCover, places, remembered, tallness, usual } from '@/lib/places'
import type { Corner, Form, Plan, Rect, Shape, Slot, Spot } from '@/lib/places'
import type { Piece } from '@/lib/types'
import { inkOn, luminance, mix, redOn } from '@/public/color'
import { BAND, CANVAS, Scene, band } from '@/public/scene'
import type { SceneData } from '@/public/scene'
import { Button, Field, Notice, Panel, Segmented, Select, Tag, cx, useAction, useNarrow } from '.'

const why = (e: any) => new Error(e.name === 'NotAllowedError' ? t('the_browser_isnt_allowed_to_use_the_camera') : e.name === 'NotFoundError' || e.name === 'OverconstrainedError' ? t('i_cant_find_a_camera') : t('the_camera_isnt_available_another_program'))

interface Looks {
  look: { layouts: Record<Shape, Piece[]>; still: boolean; hide_next: boolean; hide_address: boolean; name: string; tagline: string }
  branding: { accent: string; background: string; logo: string }
  on: boolean
}

/** What a camera shows, in a box of any shape. */
export function Shot({ stream, className }: { stream: MediaStream; className?: string }) {
  return <video ref={(el) => void (el && el.srcObject !== stream && ((el.srcObject = stream), void el.play().catch(() => undefined)))} autoPlay muted playsInline className={cx('pointer-events-none size-full object-cover', className)} />
}

/** Somebody who is not here yet. */
const Somebody = ({ n = 0 }: { n?: number }) => (
  <svg viewBox="0 0 160 90" preserveAspectRatio="xMidYMax slice" aria-hidden className="block size-full" style={{ background: ['#33474d', '#4a3f54', '#3f4d3a', '#54463a'][n % 4] }}>
    <circle cx="80" cy="40" r="17" fill="#fff" opacity=".5" />
    <path d="M44 92c0-20 16-31 36-31s36 11 36 31z" fill="#fff" opacity=".5" />
  </svg>
)

type What = 'now' | 'nobody' | 'me' | 'guest' | 'more'

/** The live video as the listeners will see it. The faces can be dragged where they should be. */
function Preview({ short, c, plan, put, title, live }: { short: string; c: Camera | null; plan: Plan; put: (p: Plan, later?: boolean) => void; title: string; live: boolean }) {
  const narrow = useNarrow()
  const q = useQuery({ queryKey: ['pub', short, 'look'], queryFn: () => api.get<Looks>(`/public/${short}/look`), staleTime: 60_000 })
  const [shape, setShape] = useState<Shape>(narrow ? 'tall' : 'wide')
  const [what, setWhat] = useState<What>('me')
  const [sel, setSel] = useState(-1)
  const [guides, setGuides] = useState<{ x?: number; y?: number }>({})
  const box = useRef<HTMLDivElement>(null)
  const [u, setU] = useState(0.4)
  const area = CANVAS[shape]
  useLayoutEffect(() => {
    const e = box.current
    if (!e) return
    const o = new ResizeObserver(() => setU(e.clientWidth / area.w))
    o.observe(e)
    return () => o.disconnect()
  }, [area.w, !q.data])
  useEffect(() => setWhat(live ? 'now' : 'me'), [live])
  if (!q.data) return null
  const { look, branding: b, on } = q.data

  const real = c?.everybody.filter((f) => f.shown) ?? []
  const cut = !!c && c.cutting !== 'all' // one place, for whoever is seen
  const count = Math.min(cut ? 1 : 4, { now: 0, nobody: 0, me: 1, guest: 2, more: 4 }[what])
  const together = cut && what === 'now' && c.visible && c.faces.length > 1 ? c.faces : []
  const me = real.find((f) => !f.id)
  const others = real.filter((f) => f.id)
  const shown: (Partial<Face> & { id: string; name: string })[] =
    what === 'now' ? (c?.visible ? c.faces.slice(0, cut ? 1 : undefined) : []) : Array.from({ length: count }, (_, i) => (i ? others[i - 1] : me) ?? { id: i ? `${i}` : '', name: i ? t('guest_number', { n: i }) : '' })
  const n = shown.length

  const pieces = look.layouts[shape].filter((p) => !(look.still && p.id === 'bars') && !(look.hide_next && p.id === 'next') && !(look.hide_address && p.id === 'address'))
  const art = pieces.find((p) => p.id === 'cover')
  const cover: Rect = art ? [art.x / area.w, art.y / area.h, art.w / area.w, art.h / area.h] : noCover(shape)
  const rects = places(plan, n, shape, cover)
  const whole: Rect = shape === 'wide' ? [0, 0, 1, 1] : [0, band(art) / area.h, 1, BAND / area.h]
  const at = (i: number): Rect => {
    if (rects[i]) return rects[i]
    const [x, y, w, h] = cell(i, n)
    return [whole[0] + x * whole[2], whole[1] + y * whole[3], w * whole[2], h * whole[3]]
  }

  /** From here on each face is where it is dragged: the others stay where they are now, in both videos. */
  const free = (): Plan => {
    if (plan.spot === 'free' && plan.free[shape].length >= n) return plan
    const slots = (s: Shape): Slot[] => {
      const a = look.layouts[s].find((p) => p.id === 'cover')
      const { w, h } = CANVAS[s]
      const now = plan.spot === 'full' ? places({ ...plan, spot: 'corner' }, n, s, [0, 0, 1, 1]) : places(plan, n, s, a ? [a.x / w, a.y / h, a.w / w, a.h / h] : noCover(s))
      return now.map(([x, y, w], i) => plan.free[s][i] ?? inside({ x, y, w }, plan.form, s))
    }
    return { ...plan, spot: 'free', free: { wide: slots('wide'), tall: slots('tall') } }
  }
  const move = (p: Plan, i: number, s: Slot, later: boolean) => put({ ...p, free: { ...p.free, [shape]: p.free[shape].map((x, j) => (j === i ? inside(s, p.form, shape) : x)) } }, later)
  const grab = (e: PointerDown, i: number, corner: boolean) => {
    if (e.button) return
    e.preventDefault()
    e.stopPropagation()
    setSel(i)
    const from = { x: e.clientX, y: e.clientY }
    const p = free()
    const s = p.free[shape][i]
    const [W, H] = [area.w * u, area.h * u]
    const m = shape === 'wide' ? [0.035, 0.06] : [0.05, 0.12]
    const rest = p.free[shape].slice(0, n).filter((_, j) => j !== i)
    const xs = [0, m[0], 0.5, 1 - m[0], 1, cover[0], cover[0] + cover[2], ...rest.flatMap((o) => [o.x, o.x + o.w])]
    const ys = [0, m[1], 0.5, 1 - m[1], 1, cover[1], cover[1] + cover[3], ...rest.flatMap((o) => [o.y, o.y + tallness(o.w, p.form, shape)])]
    const near = (at: number[], to: number[], size: number) => {
      let best: { by: number; line: number } | undefined
      for (const a of at) for (const b of to) if (Math.abs(b - a) * size < 7 && (!best || Math.abs(b - a) < Math.abs(best.by))) best = { by: b - a, line: b }
      return best
    }
    let moved = false
    const go = (ev: PointerEvent) => {
      const [dx, dy] = [(ev.clientX - from.x) / W, (ev.clientY - from.y) / H]
      if (!moved && Math.hypot(dx * W, dy * H) < 3) return
      if (!moved && plan.spot !== 'free') put(p) // the faces may be cut in another way from now on
      moved = true
      let next: Slot
      let gx, gy
      if (corner) {
        next = { ...s, w: s.w + Math.max(dx, (dy * s.w) / tallness(s.w, p.form, shape)) }
        gx = near([next.x + next.w], xs, W)
        next.w += gx?.by ?? 0
      } else {
        const h = tallness(s.w, p.form, shape)
        next = { ...s, x: s.x + dx, y: s.y + dy }
        gx = near([next.x, next.x + s.w / 2, next.x + s.w], xs, W)
        gy = near([next.y, next.y + h / 2, next.y + h], ys, H)
        next.x += gx?.by ?? 0
        next.y += gy?.by ?? 0
      }
      setGuides({ x: gx?.line, y: gy?.line })
      move(p, i, next, true)
    }
    const end = () => {
      removeEventListener('pointermove', go)
      removeEventListener('pointerup', end)
      removeEventListener('pointercancel', end)
      setGuides({})
    }
    addEventListener('pointermove', go)
    addEventListener('pointerup', end)
    addEventListener('pointercancel', end)
  }
  const keys = (e: KeyboardEvent, i: number) => {
    const by = e.shiftKey ? 0.05 : 0.01
    const d = { ArrowLeft: [-by, 0, 0], ArrowRight: [by, 0, 0], ArrowUp: [0, -by, 0], ArrowDown: [0, by, 0], '+': [0, 0, by], '-': [0, 0, -by] }[e.key]
    if (!d) return
    e.preventDefault()
    const p = free()
    const s = p.free[shape][i]
    move(p, i, { x: s.x + d[0], y: s.y + d[1], w: s.w + d[2] }, true)
  }

  const px = (v: number) => `calc(${v} * var(--u))`
  const photo = b.background
  const paper = mix(b.accent, inkOn(b.accent) === '#ffffff' ? '#000000' : '#ffffff', 0.14)
  const covered = n > 0 && plan.spot === 'full' && shape === 'wide'
  const d: SceneData = {
    station: look.name,
    tagline: look.tagline,
    address: location.host,
    label: t('live'),
    title: title || t('title_shown_to_listeners'),
    artist: '',
    next: '',
    cover: here(`/api/public/${short}/art/default`),
    logo: b.logo && here(b.logo),
    elapsed: 0,
    length: 0,
    bars: (k) => (
      <div className="flex size-full items-end" style={{ gap: `${28 / k}%`, color: photo && luminance(b.accent) > 0.12 ? b.accent : undefined }}>
        {Array.from({ length: k }, (_, i) => (
          <span key={i} className="flex-1 bg-current" style={{ height: `${50 + 22 * Math.sin(i * 0.9) + 20 * Math.sin(i * 0.37 + 1)}%` }} />
        ))}
      </div>
    ),
    lyrics: () => null,
  }
  return (
    <div className="grid content-start gap-3">
      {!on && <Notice>{t('no_live_video_yet_this_is_how_it_would_be')}</Notice>}
      <div className="flex flex-wrap gap-2">
        <Segmented label={t('shape')} value={shape} onChange={(v) => (setShape(v), setSel(-1))} options={[{ value: 'wide', label: t('horizontal') }, { value: 'tall', label: t('vertical') }]} />
        <Segmented
          label={t('what_the_preview_shows')}
          value={what}
          onChange={(v) => (setWhat(v), setSel(-1))}
          options={[
            ...(live ? [{ value: 'now' as What, label: t('right_now') }] : []),
            { value: 'nobody', label: t('nobody_talks') },
            { value: 'me', label: t('just_you') },
            { value: 'guest', label: t('you_and_a_guest') },
            { value: 'more', label: t('you_and_three_guests') },
          ]}
        />
      </div>
      <div
        ref={box}
        data-preview={shape}
        onPointerDown={() => setSel(-1)}
        className={cx('relative isolate w-full overflow-hidden rounded-panel select-none', shape === 'wide' ? 'aspect-video' : 'mx-auto aspect-[9/16] max-w-72', photo ? 'bg-black text-white' : '')}
        style={{ '--u': `${u}px`, '--air': redOn(photo ? '#282828' : paper), background: photo ? undefined : paper, color: photo ? undefined : inkOn(paper) } as CSSProperties}
      >
        {photo && <img src={here(photo)} alt="" className="absolute inset-0 -z-10 size-full object-cover opacity-33" />}
        {/* These letters are a tenth of the real ones: here they all have the full color of the text, and only the dot on air is red. */}
        <div className="pointer-events-none absolute inset-0 [&_.on-air-sign]:text-inherit! [&_.on-air-sign>i]:bg-(--air) [&_.opacity-80]:opacity-100">
          <Scene pieces={pieces} d={d} />
        </div>
        {n > 0 && plan.spot === 'full' && <div className="absolute bg-[#101416]" style={{ left: 0, width: '100%', top: `${whole[1] * 100}%`, height: `${whole[3] * 100}%` }} />}
        {shown.map((f, i) => {
          const [x, y, w, h] = at(i)
          const name = f.id ? f.name : t('you')
          return (
            <div
              key={f.id || 'me'}
              role="button"
              tabIndex={0}
              aria-label={t('camera_of_name', { name })}
              aria-pressed={sel === i}
              data-face={i}
              onFocus={() => setSel(i)}
              onKeyDown={(e) => keys(e, i)}
              onPointerDown={(e) => grab(e, i, false)}
              className={cx('absolute cursor-move touch-none overflow-visible outline-2 -outline-offset-2 transition-[outline-color]', sel === i ? 'z-10 outline-white' : 'outline-transparent hover:outline-white/70')}
              style={{ left: `${x * 100}%`, top: `${y * 100}%`, width: `${w * 100}%`, height: `${h * 100}%` }}
            >
              <div className="size-full overflow-hidden">{together.length ? (
                  <div className="grid size-full grid-cols-2">{together.map((x) => <Shot key={x.id || 'me'} stream={x.stream} />)}</div>
                ) : f.stream ? <Shot stream={f.stream} /> : <Somebody n={i} />}</div>
              {f.id && !f.phone && !together.length && (
                <span className="absolute max-w-[calc(100%-1em)] truncate bg-black/60 px-[0.6em] py-[0.25em] font-semibold text-white" style={{ left: '0.6em', bottom: '0.6em', fontSize: `max(9px, ${px(Math.min(26, w * area.w * 0.075))})` }}>
                  {f.name}
                </span>
              )}
              {sel === i && <span className="absolute -right-2 -bottom-2 size-6 cursor-nwse-resize touch-none rounded-full border-2 border-black bg-white" onPointerDown={(e) => grab(e, i, true)} />}
            </div>
          )
        })}
        {covered && what !== 'now' && (
          <div className="pointer-events-none absolute font-bold" style={{ left: '5%', bottom: '8%', background: b.accent, color: inkOn(b.accent), padding: `${px(12)} ${px(24)}`, fontSize: px(30) }}>
            {d.title}
          </div>
        )}
        {guides.x !== undefined && <span className="pointer-events-none absolute inset-y-0 z-20 w-px bg-white mix-blend-difference" style={{ left: `${guides.x * 100}%` }} />}
        {guides.y !== undefined && <span className="pointer-events-none absolute inset-x-0 z-20 h-px bg-white mix-blend-difference" style={{ top: `${guides.y * 100}%` }} />}
      </div>
      <p className="flex items-start gap-2 text-note text-muted">
        <Move className="mt-0.5 size-3.5 shrink-0" />
        {n ? t('drag_a_camera_to_move_it') : what === 'now' ? t('the_cameras_show_up_when_somebody_talks') : t('when_nobody_talks_the_video_is_the_usual_one')}
      </p>
    </div>
  )
}

/** A small drawing of where the cameras go. */
const Sketch = ({ children }: { children: ReactNode }) => <span className="relative block h-9 w-16 shrink-0 overflow-hidden rounded-[3px] bg-line/70 dark:bg-line">{children}</span>
const Spot_ = ({ s }: { s: CSSProperties }) => <i className="absolute bg-brand" style={s} />

/** The cameras of the host and of the guests, for the live video: how it looks, and where they go. */
export function CameraPanel({ camera, c, m, short, title }: { camera: () => Camera; c: Camera | null; m: Mixer | null; short?: string; title: string }) {
  const { busy, run } = useAction()
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const [list, setList] = useState<MediaDeviceInfo[]>([])
  const first = useRef<Plan>(null)
  first.current ??= remembered()
  const plan = c?.plan ?? first.current
  const put = (p: Plan, later?: boolean) => (camera().put(p, later), draw())
  if (!cameraSupported()) return null
  const start = (device?: string) =>
    run('on', async () => {
      try {
        await camera().turnOn(device)
      } catch (e) {
        throw why(e)
      }
      setList((await navigator.mediaDevices.enumerateDevices()).filter((d) => d.kind === 'videoinput'))
    })
  const on = !!c?.on
  const live = m?.state === 'live'
  const s = c?.server
  const any = !!c?.everybody.length
  const state = !live ? t('the_camera_starts_with_the_live_show') : !s ? t('connecting') : !s.video ? t('no_live_video_is_on') : c?.visible ? t('you_are_in_the_video') : t('the_video_shows_the_covers')
  const spots: { value: Spot; name: string; sketch: ReactNode }[] = [
    { value: 'full', name: t('cameras_everywhere'), sketch: <Spot_ s={{ inset: 0 }} /> },
    { value: 'cover', name: t('cameras_on_the_cover'), sketch: <Spot_ s={{ left: 5, top: 7, width: 20, height: 20 }} /> },
    { value: 'corner', name: t('cameras_in_a_corner'), sketch: <Spot_ s={{ right: 3, bottom: 3, width: 20, height: 12 }} /> },
    { value: 'free', name: t('cameras_where_you_drag_them'), sketch: <><Spot_ s={{ left: 6, top: 5, width: 17, height: 10 }} /><Spot_ s={{ left: 34, top: 15, width: 24, height: 15 }} /></> },
  ]
  return (
    <Panel
      title={t('cameras_in_the_video')}
      actions={
        on ? (
          <Button small icon={<VideoOff className="size-4" />} onClick={() => c?.turnOff()}>
            {t('turn_off_the_camera')}
          </Button>
        ) : (
          <Button small variant="primary" busy={!!busy} icon={<Video className="size-4" />} onClick={() => void start()}>
            {t('turn_on_the_camera')}
          </Button>
        )
      }
    >
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,22rem)]">
        {short ? <Preview short={short} c={c} plan={plan} put={put} title={title} live={live} /> : <span />}
        <div className="grid gap-5">
          {any ? (
            <p className="flex flex-wrap items-center gap-2 text-sm" aria-live="polite">
              {c?.visible && s?.video && <Tag tone="lamp">{t('on_air')}</Tag>}
              {state}
              {c?.visible && s?.video && !s.found && <span className="w-full text-muted">{t('say_something_to_match_picture_and_voice')}</span>}
            </p>
          ) : (
            <p className="text-sm text-muted">{t('camera_intro')}</p>
          )}
          <div className="grid gap-2">
            <p className="text-sm font-semibold">{t('where_the_cameras_go')}</p>
            <div role="group" aria-label={t('where_the_cameras_go')} className="grid grid-cols-2 gap-2">
              {spots.map((x) => (
                <button key={x.value} type="button" aria-pressed={plan.spot === x.value} onClick={() => put({ ...plan, spot: x.value })} className={cx('grid content-start justify-items-start gap-2 rounded-ctl border-2 p-2.5 text-left text-sm leading-snug font-semibold transition', plan.spot === x.value ? 'border-brand bg-brand-soft' : 'border-line hover:bg-sunken')}>
                  <Sketch>{x.sketch}</Sketch>
                  {x.name}
                </button>
              ))}
            </div>
          </div>
          {plan.spot === 'corner' && (
            <>
              <Segmented
                label={t('which_corner')}
                value={plan.corner}
                onChange={(v: Corner) => put({ ...plan, corner: v })}
                options={[
                  { value: 'tl', label: t('top_left') },
                  { value: 'tr', label: t('top_right') },
                  { value: 'bl', label: t('bottom_left') },
                  { value: 'br', label: t('bottom_right') },
                ]}
              />
              <label className="grid gap-1.5 text-sm font-semibold">
                {t('size_of_the_cameras')}
                <input type="range" min={0.12} max={0.5} step={0.01} value={plan.size} onChange={(e) => put({ ...plan, size: Number(e.target.value) }, true)} className="w-full accent-(--c-brand)" />
              </label>
            </>
          )}
          {(plan.spot === 'corner' || plan.spot === 'free') && (
            <div className="grid justify-items-start gap-1.5">
              <p className="text-sm font-semibold">{t('shape_of_the_cameras')}</p>
              <Segmented
                label={t('shape_of_the_cameras')}
                value={plan.form}
                onChange={(v: Form) => put({ ...plan, form: v })}
                options={[
                  { value: 'wide', label: t('camera_wide') },
                  { value: 'square', label: t('camera_square') },
                  { value: 'tall', label: t('camera_upright') },
                ]}
              />
            </div>
          )}
          {plan.spot === 'free' && (
            <Button small icon={<RotateCcw className="size-4" />} className="justify-self-start" onClick={() => put({ ...plan, free: usual.free })}>
              {t('back_to_the_usual_places')}
            </Button>
          )}
          <div className="grid justify-items-start gap-1.5">
            <p className="text-sm font-semibold">{t('when_the_camera_is_seen')}</p>
            <Segmented
              label={t('when_the_camera_is_seen')}
              value={c?.mode ?? 'voice'}
              onChange={(v) => camera().setMode(v)}
              options={[
                { value: 'voice', label: t('when_somebody_talks') },
                { value: 'always', label: t('always') },
                { value: 'never', label: t('camera_never') },
              ]}
            />
          </div>
          {on && list.length > 1 && handheld() ? (
            <Segmented
              label={t('which_camera')}
              value={c!.side}
              onChange={(v: Side) => void start(v)}
              options={[
                { value: 'user', label: t('camera_front') },
                { value: 'environment', label: t('camera_back') },
              ]}
            />
          ) : on && list.length > 1 && (
            <Field label={t('which_camera')}>
              <Select value={c!.device} onChange={(e) => void start(e.target.value)}>
                {list.map((d, i) => (
                  <option key={d.deviceId} value={d.deviceId}>
                    {d.label || `${t('camera')} ${i + 1}`}
                  </option>
                ))}
              </Select>
            </Field>
          )}
          {c?.upright && !(plan.form === 'tall' && (plan.spot === 'corner' || plan.spot === 'free')) && <p className="text-sm">{t('turn_the_phone_on_its_side')}</p>}
          <p className="text-note text-muted">{t('camera_and_guests')}</p>
        </div>
      </div>
    </Panel>
  )
}
