import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AlignCenter, AlignLeft, AlignRight, ArrowLeft, Captions, Clock, Disc3, Globe, Image as Picture, ListEnd, Minus, Music, Pencil, Plus, Quote, Radio, Redo2, RotateCcw, StickyNote, Trash2, Undo2, Upload } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties, PointerEvent as PointerDown, ReactNode } from 'react'
import { useNavigate } from 'react-router'
import { t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { useStation } from '@/lib/station'
import type { Piece, Station, VideoInfo } from '@/lib/types'
import { inkOn, isColor, mix, redOn } from '@/public/color'
import { CANVAS, PieceView, overCover, spot } from '@/public/scene'
import type { SceneData } from '@/public/scene'
import { Button, ErrorBox, Field, FilePick, IconButton, Input, Loading, Notice, Segmented, Switch, Textarea, btn, confirm, cx, toast, useAction, useNarrow } from '@/ui'

type ID = Piece['id']
type Name = 'wide' | 'tall' | 'wide_lyrics' | 'tall_lyrics'
type Layouts = Record<Name, Piece[]>
/** What Save writes. Off: pieces with a switch of their own among the settings of the live video, which wins over the arrangement. */
type Draft = { layouts: Layouts; off: Partial<Record<ID, boolean>>; tagline: string }

const KINDS: Record<ID, { name: () => string; icon: ReactNode; first: (w: number, h: number) => Omit<Piece, 'id'>; words?: boolean }> = {
  cover: { name: () => t('cover'), icon: <Disc3 />, first: (w, h) => ({ x: w / 2 - 150, y: h / 2 - 150, w: 300, h: 300 }) },
  song: { name: () => t('title_and_artist'), icon: <Music />, first: (w, h) => ({ x: 64, y: h / 2 - 100, w: w - 128, h: 220, size: 54 }), words: true },
  progress: { name: () => t('time_and_progress'), icon: <Clock />, first: (w, h) => ({ x: 64, y: h - 200, w: w - 128, h: 36, size: 22 }), words: true },
  next: { name: () => t('next_track'), icon: <ListEnd />, first: (w, h) => ({ x: 64, y: h - 160, w: w - 128, h: 34, size: 22 }), words: true },
  lyrics: { name: () => t('lyrics'), icon: <Quote />, first: (w, h) => ({ x: 64, y: h / 2 - 200, w: w - 128, h: 400, size: 44 }), words: true },
  bars: { name: () => t('bars_of_the_sound'), icon: <Radio />, first: (w, h) => ({ x: 0, y: h - 130, w, h: 130 }) },
  station: { name: () => t('station_name'), icon: <Captions />, first: () => ({ x: 64, y: 40, w: 500, h: 46, size: 32 }), words: true },
  logo: { name: () => t('logo'), icon: <Picture />, first: (w) => ({ x: w - 224, y: 40, w: 160, h: 90, align: 'right' }), words: true },
  tagline: { name: () => t('tagline'), icon: <Captions />, first: () => ({ x: 64, y: 90, w: 500, h: 34, size: 22 }), words: true },
  address: { name: () => t('address_of_the_station'), icon: <Globe />, first: (w) => ({ x: w - 454, y: 44, w: 390, h: 34, size: 22, align: 'right' }), words: true },
  note: { name: () => t('a_text_of_yours'), icon: <StickyNote />, first: (_, h) => ({ x: 64, y: h - 120, w: 500, h: 70, size: 28 }), words: true },
}
const ORDER = Object.keys(KINDS) as ID[]
const NAMES: Name[] = ['wide', 'tall', 'wide_lyrics', 'tall_lyrics']

/** The arrangement of the live video: every piece is dragged where it should be, and made larger from its corner. */
export function VideoEditor() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'layouts'], queryFn: () => api.get<{ usual: Layouts; mine: Partial<Layouts> | null }>(s.base + '/video/layouts'), refetchOnWindowFocus: false, gcTime: 0 })
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base), refetchOnWindowFocus: false })
  const v = useQuery({ queryKey: [s.id, 'video'], queryFn: () => api.get<VideoInfo>(s.base + '/video') })
  if (q.error || st.error || v.error) return <ErrorBox error={q.error ?? st.error ?? v.error} />
  if (!q.data || !st.data || !v.data) return <Loading rows={8} />
  const set = v.data.settings
  return <Editor usual={q.data.usual} first={{ layouts: { ...q.data.usual, ...q.data.mine }, off: { bars: set.still, next: set.hide_next, address: set.hide_address }, tagline: st.data.branding.tagline }} st={st.data} />
}

function Editor({ usual, first, st }: { usual: Layouts; first: Draft; st: Station }) {
  const s = useStation()
  const qc = useQueryClient()
  const nav = useNavigate()
  const narrow = useNarrow()
  const { run, busy } = useAction()
  const [h, setH] = useState({ past: [] as Draft[], now: first, next: [] as Draft[] })
  const [saved, setSaved] = useState(JSON.stringify(first))
  const [shape, setShape] = useState<'wide' | 'tall'>(narrow ? 'tall' : 'wide')
  const [sing, setSing] = useState(false)
  const [sel, setSel] = useState<ID | null>(null)
  const [open, setOpen] = useState(false) // the settings of the chosen piece, in place of the list
  const [all, setAll] = useState(true) // what changes here changes in the other arrangements too
  const kept = useRef<Partial<Record<string, Piece>>>({}) // where the pieces taken out were
  const [guides, setGuides] = useState<{ x?: number; y?: number }>({})
  const room = useRef<HTMLDivElement>(null)
  const [u, setU] = useState(0.5)
  const last = useRef({ key: '', at: 0 })
  const name = (shape + (sing ? '_lyrics' : '')) as Name
  const size = CANVAS[shape]
  const { off, tagline } = h.now
  const list = h.now.layouts[name].filter((p) => !off[p.id])
  const piece = list.find((p) => p.id === sel)
  const dirty = JSON.stringify(h.now) !== saved
  const changed = (all ? NAMES : [name]).some((n) => JSON.stringify(h.now.layouts[n]) !== JSON.stringify(usual[n]))

  useLayoutEffect(() => {
    const e = room.current!
    const o = new ResizeObserver(() => setU(Math.min(e.clientWidth / size.w, e.clientHeight / size.h)))
    o.observe(e)
    return () => o.disconnect()
  }, [size.w, size.h])

  /** Every change can be undone. A long movement counts as one. */
  const draft = useCallback((f: (o: Draft) => Draft, key = '') => {
    const at = Date.now()
    const same = !!key && last.current.key === key && at - last.current.at < 1200
    last.current = { key, at }
    setH((o) => ({ past: same ? o.past : [...o.past.slice(-80), o.now], now: f(o.now), next: [] }))
  }, [])
  const change = (f: (l: Piece[]) => Piece[], key = '') => draft((o) => ({ ...o, layouts: { ...o.layouts, [name]: f(o.layouts[name]) } }), key)
  const show = (id: ID | null) => (setSel(id), setOpen(!!id))
  const undo = () => setH((o) => (o.past.length ? { past: o.past.slice(0, -1), now: o.past.at(-1)!, next: [o.now, ...o.next] } : o))
  const redo = () => setH((o) => (o.next.length ? { past: [...o.past, o.now], now: o.next[0], next: o.next.slice(1) } : o))
  const edit = (id: ID, o: Partial<Piece>, key = '') => {
    if (!all) return change((l) => l.map((p) => (p.id === id ? { ...p, ...o } : p)), key && id + key)
    const { align, text, size: letters, x, y, w, h: tallness } = o
    draft((d) => {
      const was = d.layouts[name].find((p) => p.id === id)
      if (!was) return d
      const next = (n: Name, p: Piece): Piece => {
        if (n === name) return { ...p, ...o }
        const q = { ...p, ...(align !== undefined && { align }), ...(text !== undefined && { text }) }
        if (letters && was.size && p.size) q.size = Math.min(200, Math.max(14, Math.round((p.size * letters) / was.size))) // some have less room
        // with and without lyrics, what was in the same place stays together
        if (n.startsWith(shape) && p.x === was.x && p.y === was.y && p.w === was.w && p.h === was.h) Object.assign(q, { x: x ?? p.x, y: y ?? p.y, w: w ?? p.w, h: tallness ?? p.h })
        return q
      }
      return { ...d, layouts: Object.fromEntries(NAMES.map((n) => [n, d.layouts[n].map((p) => (p.id === id ? next(n, p) : p))])) as Layouts }
    }, key && id + key)
  }
  /** Where a piece goes when it comes into an arrangement: where it was, or its usual place. */
  const placed = (n: Name, id: ID, near?: Piece): Piece => {
    const c = CANVAS[n.startsWith('tall') ? 'tall' : 'wide']
    const back = kept.current[n + id] ?? usual[n].find((p) => p.id === id) ?? near ?? { id, ...KINDS[id].first(c.w, c.h) }
    return id === 'note' ? { ...back, text: near?.text ?? back.text ?? t('write_here') } : back
  }
  const fits = (n: Name, id: ID) => id !== 'lyrics' || n.endsWith('lyrics')
  /** The other arrangements get the same pieces as this one, each in its own place. */
  const alike = (o: Layouts, base: Name): Layouts =>
    Object.fromEntries(
      NAMES.map((n) => {
        if (n === base) return [n, o[n]]
        const mine = o[n].filter((p) => p.id === 'lyrics' || o[base].some((q) => q.id === p.id))
        const more = o[base].filter((q) => fits(n, q.id) && !mine.some((p) => p.id === q.id))
        const near = (q: Piece) => (n.slice(0, 4) === base.slice(0, 4) ? q : { ...placed(n, q.id), text: q.text })
        return [n, [...mine.map((p) => ({ ...p, align: o[base].find((q) => q.id === p.id)?.align ?? p.align, text: o[base].find((q) => q.id === p.id)?.text ?? p.text })), ...more.map((q) => ({ ...placed(n, q.id, near(q)), align: q.align }))]]
      }),
    ) as Layouts
  const shows = (n: Name) => ORDER.filter((id) => id !== 'lyrics' && !off[id] && h.now.layouts[n].some((p) => p.id === id)).join()
  const differ = NAMES.some((n) => shows(n) !== shows(name))
  const toggle = (id: ID) => {
    const was = list.find((p) => p.id === id)
    if (was) {
      const from = all ? NAMES : [name]
      for (const n of from) kept.current[n + id] = h.now.layouts[n].find((p) => p.id === id)
      draft((o) => ({ ...o, layouts: { ...o.layouts, ...Object.fromEntries(from.map((n) => [n, o.layouts[n].filter((p) => p.id !== id)])) } }))
      return show(null)
    }
    draft((o) => {
      if (all) {
        const near = o.layouts[name].find((p) => p.id === id) ?? placed(name, id)
        const l = NAMES.map((n) => [n, !fits(n, id) || o.layouts[n].some((p) => p.id === id) ? o.layouts[n] : [...o.layouts[n], placed(n, id, n.startsWith(shape) ? near : { ...placed(n, id), text: near.text })]])
        return { ...o, off: { ...o.off, [id]: false }, layouts: Object.fromEntries(l) as Layouts }
      }
      // it was off everywhere: it comes back in this arrangement, and the others stay as they look now
      const l = o.off[id] ? (Object.fromEntries(NAMES.map((n) => [n, n === name ? o.layouts[n] : o.layouts[n].filter((p) => p.id !== id)])) as Layouts) : o.layouts
      return { ...o, off: { ...o.off, [id]: false }, layouts: { ...l, [name]: l[name].some((p) => p.id === id) ? l[name] : [...l[name], placed(name, id)] } }
    })
    setSel(id) // marked on the video, while the list stays where it is
    setOpen(false)
  }
  const inside = (p: Piece): Piece => {
    const w = Math.min(Math.max(p.w, p.id === 'progress' ? 260 : 40), size.w)
    const hh = Math.min(Math.max(p.h, 20), size.h)
    return { ...p, w: Math.round(w), h: Math.round(hh), x: Math.round(Math.min(Math.max(p.x, 0), size.w - w)), y: Math.round(Math.min(Math.max(p.y, 0), size.h - hh)) }
  }

  /** Moves a piece, or pulls its corner. Near the edges and the middles of the others it lines up by itself. */
  const grab = (e: PointerDown, p: Piece, corner: boolean) => {
    if (e.button) return
    e.preventDefault()
    e.stopPropagation()
    show(p.id)
    const from = { x: e.clientX, y: e.clientY }
    const others = list.filter((o) => o.id !== p.id)
    const xs = [0, 64, size.w / 2, size.w - 64, size.w, ...others.flatMap((o) => [o.x, o.x + o.w / 2, o.x + o.w])]
    const ys = [0, 44, size.h / 2, size.h - 44, size.h, ...others.flatMap((o) => [o.y, o.y + o.h / 2, o.y + o.h])]
    const key = `drag${from.x}${Date.now()}`
    const near = (at: number[], to: number[]) => {
      let best: { by: number; line: number } | undefined
      for (const a of at) for (const b of to) if (Math.abs(b - a) * u < 7 && (!best || Math.abs(b - a) < Math.abs(best.by))) best = { by: b - a, line: b }
      return best
    }
    const ratio = p.w / p.h
    const move = (m: PointerEvent) => {
      const [dx, dy] = [(m.clientX - from.x) / u, (m.clientY - from.y) / u]
      if (Math.hypot(dx, dy) * u < 3) return
      let n: Piece
      let gx, gy
      if (corner) {
        n = { ...p, w: Math.max(40, p.w + dx), h: Math.max(20, p.h + dy) }
        if (p.id === 'cover' && !m.altKey) n.h = n.w / ratio // the covers stay square
        gx = near([n.x + n.w], xs)
        if (gx) n.w += gx.by
        if (p.id === 'cover' && !m.altKey) n.h = n.w / ratio
        else if ((gy = near([n.y + n.h], ys))) n.h += gy.by
      } else {
        n = { ...p, x: p.x + dx, y: p.y + dy }
        gx = near([n.x, n.x + n.w / 2, n.x + n.w], xs)
        gy = near([n.y, n.y + n.h / 2, n.y + n.h], ys)
        n.x += gx?.by ?? 0
        n.y += gy?.by ?? 0
      }
      setGuides({ x: gx?.line, y: gy?.line })
      last.current.at = Date.now()
      edit(p.id, inside(n), key)
    }
    const end = () => {
      removeEventListener('pointermove', move)
      removeEventListener('pointerup', end)
      removeEventListener('pointercancel', end)
      setGuides({})
    }
    addEventListener('pointermove', move)
    addEventListener('pointerup', end)
    addEventListener('pointercancel', end)
  }

  const refresh = () => qc.invalidateQueries({ queryKey: [s.id, 'station'] })
  const save = () =>
    run('save', async () => {
      const now = h.now
      if (now.tagline !== st.branding.tagline) await api.put(s.base, { branding: { tagline: now.tagline } }).then(refresh)
      await api.put(s.base + '/video', { layouts: now.layouts, still: !!now.off.bars, hide_next: !!now.off.next, hide_address: !!now.off.address })
      setSaved(JSON.stringify(now))
      void qc.invalidateQueries({ queryKey: [s.id, 'video'] })
      toast(t('the_live_video_has_the_new_look'))
    })
  const leave = async () => {
    if (!dirty || (await confirm({ title: t('leave_without_saving'), body: t('the_changes_to_the_video_will_be_lost'), action: t('leave'), danger: true }))) void nav(s.link('integrations/live'))
  }
  useEffect(() => {
    if (!dirty) return
    const f = (e: BeforeUnloadEvent) => e.preventDefault()
    addEventListener('beforeunload', f)
    return () => removeEventListener('beforeunload', f)
  }, [dirty])
  useEffect(() => {
    const f = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement).closest('input, textarea, select, dialog')) return
      const k = e.key.toLowerCase()
      const by = e.shiftKey ? 20 : 2
      const step = { arrowleft: [-by, 0], arrowright: [by, 0], arrowup: [0, -by], arrowdown: [0, by] }[k]
      if ((e.ctrlKey || e.metaKey) && k === 'z') (e.preventDefault(), e.shiftKey ? redo() : undo())
      else if ((e.ctrlKey || e.metaKey) && k === 'y') (e.preventDefault(), redo())
      else if (k === 'escape') show(null)
      else if (step && piece && !(e.target as HTMLElement).closest('[role=radiogroup]')) (e.preventDefault(), edit(piece.id, inside({ ...piece, x: piece.x + step[0], y: piece.y + step[1] }), 'key'))
      else if ((k === 'delete' || k === 'backspace') && piece) (e.preventDefault(), toggle(piece.id))
    }
    addEventListener('keydown', f)
    return () => removeEventListener('keydown', f)
  }) // the handlers above change at every draw

  const np = s.overview?.nowplaying
  const accent = isColor(st.branding.accent) ? st.branding.accent : '#e4572e'
  const photo = st.branding.background
  const brand = (kind: string, v: string) => (v ? here(`/api/public/${st.short_name}/branding/${kind}?v=${v}`) : '')
  const example = [t('example_lyrics_1'), t('example_lyrics_2'), t('example_lyrics_3')]
  const d: SceneData = {
    station: st.name,
    tagline: tagline || t('tagline'),
    address: location.host,
    label: t('on_air_now'),
    title: np?.now?.title || t('title_of_the_track'),
    artist: np?.now?.artist || t('name_of_the_artist'),
    next: t('next_track_name', { name: np?.next?.text || t('title_of_the_track') }),
    cover: here(np?.now?.art || `/api/public/${st.short_name}/art/default`),
    logo: brand('logo', st.branding.logo),
    elapsed: 74,
    length: 214,
    bars: (n) => (
      <div className="flex size-full items-end" style={{ gap: `${28 / n}%` }}>
        {Array.from({ length: n }, (_, i) => (
          <span key={i} className="flex-1 bg-current" style={{ height: `${50 + 22 * Math.sin(i * 0.9) + 20 * Math.sin(i * 0.37 + 1)}%` }} />
        ))}
      </div>
    ),
    lyrics: (n) => (
      <div className="flex size-full flex-col justify-center overflow-hidden leading-[1.15] font-bold" style={{ fontSize: `calc(${n} * var(--u))`, gap: '0.45em' }}>
        {example.map((x, i) => (
          <p key={x} className={i === 1 ? '' : 'opacity-40'}>
            {x}
          </p>
        ))}
      </div>
    ),
  }
  const missing: Partial<Record<ID, string>> = {
    logo: st.branding.logo ? undefined : t('there_is_no_logo_yet'),
    tagline: tagline.trim() ? undefined : t('there_is_no_tagline_yet'),
  }

  return (
    <div className="flex h-dvh flex-col overflow-hidden bg-bg">
      <header className="flex flex-wrap items-center gap-2 border-b border-line bg-surface px-3 py-2">
        <IconButton label={t('back_to_live_video')} onClick={() => void leave()}>
          <ArrowLeft className="size-5" />
        </IconButton>
        <h1 className="min-w-0 truncate font-semibold max-sm:sr-only">{t('look_of_the_live_video')}</h1>
        <span className="ml-auto flex items-center gap-1">
          <IconButton label={t('undo')} disabled={!h.past.length} onClick={undo}>
            <Undo2 className="size-5" />
          </IconButton>
          <IconButton label={t('redo')} disabled={!h.next.length} onClick={redo}>
            <Redo2 className="size-5" />
          </IconButton>
        </span>
        <Button variant="primary" busy={busy === 'save'} disabled={!dirty} onClick={() => void save()}>
          {t('save')}
        </Button>
      </header>
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <main className="flex min-h-0 flex-1 flex-col gap-3 p-3 sm:p-5">
          <div className="flex flex-wrap justify-center gap-2">
            <Segmented label={t('shape')} value={shape} onChange={(v) => (setShape(v), show(null))} options={[{ value: 'wide', label: t('horizontal') }, { value: 'tall', label: t('vertical') }]} />
            <Segmented label={t('lyrics')} value={sing ? 'yes' : 'no'} onChange={(v) => (setSing(v === 'yes'), show(null))} options={[{ value: 'no', label: t('without_lyrics') }, { value: 'yes', label: t('with_lyrics') }]} />
          </div>
          <div ref={room} className="relative min-h-0 flex-1" onPointerDown={() => show(null)}>
            <div className={cx('absolute top-1/2 left-1/2 -translate-1/2 overflow-hidden shadow-lg', photo ? 'bg-black text-white' : '')} style={{ '--u': `${u}px`, '--air': redOn(photo ? '#282828' : accent), width: size.w * u, height: size.h * u, background: photo ? undefined : mix(accent, accent, 0), color: photo ? undefined : inkOn(accent) } as CSSProperties}>
              {photo && <img src={brand('background', photo)} alt="" draggable={false} className="pointer-events-none absolute inset-0 size-full object-cover opacity-33" />}
              {list.map((p) => (
                <div
                  key={p.id}
                  role="button"
                  tabIndex={0}
                  aria-label={KINDS[p.id].name()}
                  aria-pressed={sel === p.id}
                  onFocus={() => show(p.id)}
                  onPointerDown={(e) => grab(e, p, false)}
                  className={cx('group cursor-move touch-none outline-2 outline-offset-1 select-none', sel === p.id ? 'outline-transparent' : 'outline-transparent hover:outline-white/70')}
                  style={{ ...spot(p), ...overCover(p, list) }}
                >
                  <PieceView p={p} d={d} />
                  {(missing[p.id] && !d[p.id as 'logo']) || (p.id === 'note' && !p.text) ? <span className="absolute inset-0 grid place-items-center border-2 border-dashed border-current p-1 text-center text-xs">{KINDS[p.id].name()}</span> : null}
                </div>
              ))}
              {piece && (
                <div aria-hidden className="pointer-events-none z-10 outline-2 outline-offset-1 outline-white shadow-[0_0_0_4px_rgb(0_0_0/.55)]" style={spot(piece)}>
                  <span className="pointer-events-auto absolute -right-3 -bottom-3 size-6 cursor-nwse-resize touch-none rounded-full border-2 border-black bg-white" onPointerDown={(e) => grab(e, piece, true)} />
                </div>
              )}
              {guides.x !== undefined && <span className="pointer-events-none absolute inset-y-0 z-20 w-px bg-white mix-blend-difference" style={{ left: guides.x * u }} />}
              {guides.y !== undefined && <span className="pointer-events-none absolute inset-x-0 z-20 h-px bg-white mix-blend-difference" style={{ top: guides.y * u }} />}
            </div>
          </div>
        </main>
        <aside className="max-h-[42dvh] shrink-0 overflow-y-auto border-line bg-surface max-lg:border-t lg:max-h-none lg:w-88 lg:border-l">
          {piece && open ? (
            <div className="grid gap-5 p-5">
              <div className="flex items-center gap-2">
                <h2 className="min-w-0 flex-1 truncate font-semibold">{KINDS[piece.id].name()}</h2>
                <Button small onClick={() => show(null)}>
                  {t('all_the_pieces')}
                </Button>
              </div>
              {missing[piece.id] && <p className="text-sm text-muted">{missing[piece.id]}</p>}
              {piece.id === 'logo' && s.can('profile') && (
                <FilePick className={btn('soft')} accept="image/*" onFiles={(x) => void run('logo', () => api.upload(s.base + '/branding/logo', x[0]).then(refresh), t('image_updated'))}>
                  <Upload className="size-4" />
                  {busy === 'logo' ? t('uploading') : st.branding.logo ? t('change_replace_the_image') : t('upload')}
                </FilePick>
              )}
              {piece.id === 'tagline' && s.can('profile') && (
                <Field label={t('text')}>
                  <Input value={tagline} onChange={(e) => draft((o) => ({ ...o, tagline: e.target.value }), 'tagline')} />
                </Field>
              )}
              {piece.id === 'note' && (
                <Field label={t('text')}>
                  <Textarea rows={3} maxLength={200} value={piece.text ?? ''} onChange={(e) => edit('note', { text: e.target.value }, 'text')} />
                </Field>
              )}
              {!!piece.size && (
                <div className="grid gap-1.5">
                  <p className="text-sm font-semibold">{t('size_of_the_letters')}</p>
                  <div className="flex items-center gap-3">
                    <IconButton label={t('smaller')} onClick={() => edit(piece.id, { size: Math.max(14, Math.round(piece.size! / 1.12)) }, 'size')}>
                      <Minus className="size-5" />
                    </IconButton>
                    <span className="num min-w-8 text-center font-semibold">{piece.size}</span>
                    <IconButton label={t('bigger')} onClick={() => edit(piece.id, { size: Math.min(200, Math.round(piece.size! * 1.12)) }, 'size')}>
                      <Plus className="size-5" />
                    </IconButton>
                  </div>
                  <p className="text-note text-muted">{t('long_texts_get_smaller_by_themselves')}</p>
                </div>
              )}
              {KINDS[piece.id].words && !['progress', 'lyrics'].includes(piece.id) && (
                <div className="grid justify-items-start gap-1.5">
                  <p className="text-sm font-semibold">{t('alignment')}</p>
                  <Segmented
                    label={t('alignment')}
                    value={piece.align || 'left'}
                    onChange={(v) => edit(piece.id, { align: v === 'left' ? '' : v })}
                    options={[
                      { value: 'left', label: <AlignLeft className="size-5" aria-label={t('on_the_left')} /> },
                      { value: 'center', label: <AlignCenter className="size-5" aria-label={t('in_the_center')} /> },
                      { value: 'right', label: <AlignRight className="size-5" aria-label={t('on_the_right')} /> },
                    ]}
                  />
                </div>
              )}
              <Button icon={<Trash2 className="size-4" />} onClick={() => toggle(piece.id)}>
                {t('take_it_out_of_the_video')}
              </Button>
            </div>
          ) : (
            <div className="grid gap-4 p-5">
              <p className="text-sm text-muted">{t('drag_the_pieces_where_you_want')}</p>
              <Switch checked={all} onChange={setAll} label={t('change_all_the_videos_together')} help={t(all ? 'what_you_add_take_out_or' : 'only_the_arrangement_on_screen_changes')} />
              {differ && (
                <Notice>
                  <p>{t('the_other_videos_do_not_show')}</p>
                  <Button small className="mt-2" onClick={() => draft((o) => ({ ...o, layouts: alike(o.layouts, name) }))}>
                    {t('make_them_all_like_this_one')}
                  </Button>
                </Notice>
              )}
              <ul className="grid gap-1">
                {ORDER.filter((id) => sing || id !== 'lyrics').map((id) => {
                  const on = list.some((p) => p.id === id)
                  return (
                    <li key={id} className="flex min-h-11 items-center gap-3 border-b border-line/60 last:border-0">
                      <span className="text-muted [&_svg]:size-4.5">{KINDS[id].icon}</span>
                      <button className={cx('min-w-0 flex-1 py-2 text-left text-sm', on ? 'font-semibold' : 'text-muted')} onClick={() => (on ? show(id) : toggle(id))}>
                        {KINDS[id].name()}
                        {on && missing[id] && <span className="block text-note font-normal text-muted">{missing[id]}</span>}
                      </button>
                      {on && (
                        <IconButton label={t('edit') + ': ' + KINDS[id].name()} onClick={() => show(id)}>
                          <Pencil className="size-4" />
                        </IconButton>
                      )}
                      <Switch label={<span className="sr-only">{KINDS[id].name()}</span>} checked={on} onChange={() => toggle(id)} />
                    </li>
                  )
                })}
              </ul>
              <Button icon={<RotateCcw className="size-4" />} disabled={!changed} onClick={() => (all ? draft((o) => ({ ...o, layouts: usual })) : change(() => usual[name]))}>
                {t('back_to_the_usual_places')}
              </Button>
            </div>
          )}
        </aside>
      </div>
    </div>
  )
}

export const arranged = (l: Record<string, Piece[]> | null | undefined) => NAMES.some((n) => l?.[n]?.length)
