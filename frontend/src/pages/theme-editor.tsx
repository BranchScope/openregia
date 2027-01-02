import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowLeft, ArrowUp, CalendarDays, Check, ChevronLeft, Copy, Disc3, GripVertical, Headphones, History, Image as Picture, Info, LayoutGrid, Link2, MessageSquare, Mic2, Monitor, Moon, MoreVertical, Music, Palette, PartyPopper, Podcast, Radio, Redo2, Smartphone, Sun, Trash2, Trophy, Type, Undo2, Upload } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties, PointerEvent as PointerDown, ReactNode } from 'react'
import { useNavigate, useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { fetchAhead } from '@/lib/ahead'
import { api, here } from '@/lib/api'
import { glide } from '@/lib/ease'
import { useLeave } from '@/lib/leave'
import { useScale } from '@/lib/size'
import { useStation } from '@/lib/station'
import { Shade, useDark } from '@/lib/theme'
import type { Block, BlockKind, Look, Station, Theme } from '@/lib/types'
import { isColor } from '@/public/color'
import { BlockView, FILES, PageView, blockGrid, blockWidth, usePage } from '@/public/page'
import type { PageData } from '@/public/page'
import { FONTS, INFO, LOOKS, dress, newID, newTheme } from '@/public/themes'
import { Button, ErrorBox, Field, FilePick, IconButton, Input, Loading, Menu, Segmented, Textarea, btn, confirm, cx, toast, useAction, useNarrow } from '@/ui'
import { LOOK_TEXT, lookImage } from './themes'

const KINDS: Record<BlockKind, { name: () => string; icon: ReactNode; empty: () => string; many?: boolean; half?: boolean }> = {
  schedule: { name: () => t('schedule_public_page'), icon: <CalendarDays />, empty: () => t('block_schedule_empty') },
  about: { name: () => t('description'), icon: <Info />, empty: () => t('block_about_empty') },
  history: { name: () => t('recently_played'), icon: <History />, empty: () => t('block_history_empty'), half: true },
  requests: { name: () => t('request_a_song'), icon: <Music />, empty: () => t('block_requests_empty'), half: true },
  chart: { name: () => t('weekly_chart'), icon: <Trophy />, empty: () => t('block_chart_empty') },
  messages: { name: () => t('message_the_studio'), icon: <MessageSquare />, empty: () => t('block_messages_empty'), half: true },
  shows: { name: () => t('shows'), icon: <Mic2 />, empty: () => t('block_shows_empty') },
  events: { name: () => t('events'), icon: <PartyPopper />, empty: () => t('block_events_empty') },
  podcasts: { name: () => t('podcasts'), icon: <Podcast />, empty: () => t('block_podcasts_empty') },
  ondemand: { name: () => t('listen_on_demand'), icon: <Headphones />, empty: () => t('block_ondemand_empty') },
  others: { name: () => t('other_stations'), icon: <Radio />, empty: () => t('block_others_empty') },
  text: { name: () => t('block_text'), icon: <Type />, empty: () => t('block_text_empty'), many: true },
  picture: { name: () => t('block_picture'), icon: <Picture />, empty: () => t('block_picture_empty'), many: true, half: true },
  link: { name: () => t('block_link'), icon: <Link2 />, empty: () => t('block_link_empty'), many: true, half: true },
}
const ORDER = Object.keys(KINDS) as BlockKind[]
const nameOf = (b: Block) => (b.kind === 'text' || b.kind === 'link' ? b.title || b.text.slice(0, 40) : b.title) || KINDS[b.kind].name()

/** Page and accent colors that go well together. The first pair is the one of the player. */
const PAIRS: [string, string][] = [
  ['', ''],
  ['#fdf0dc', '#c8452f'],
  ['#e6f0f3', '#0a6c8f'],
  ['#eef3e6', '#2f7a4d'],
  ['#fbe6ea', '#a81f5c'],
  ['#ffffff', '#1b1b1f'],
  ['#14171c', '#f2b134'],
  ['#1d1a3d', '#ff7a6b'],
  ['#0e3533', '#a5e05c'],
]

export function ThemeEditor() {
  const s = useStation()
  const ref = useParams().theme!
  const q = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base), refetchOnWindowFocus: false })
  const { d, error } = usePage(q.data?.short_name ?? '', false)
  const start = useRef<Theme | null>(null)
  if ((q.error && !q.data) || error) return <ErrorBox error={q.error ?? error} />
  if (!q.data || !d) return <Loading rows={8} />
  const themes = q.data.branding.themes ?? []
  if (start.current?.id !== ref) {
    const look = ref.replace(/^new-/, '') as Look
    const found = themes.find((x) => x.id === ref)
    if (found) start.current = found
    else if (!start.current) start.current = newTheme(LOOKS.includes(look) ? look : 'classic', nextName(themes))
  }
  return <Editor key={s.id} st={q.data} d={d} first={start.current!} fresh={!themes.some((x) => x.id === start.current!.id)} />
}
function nextName(l: Theme[]) {
  const name = t('my_theme')
  if (!l.some((x) => x.name === name)) return name
  let n = 2
  while (l.some((x) => x.name === `${name} ${n}`)) n++
  return `${name} ${n}`
}

type Drag = { kind: BlockKind; id?: string; x: number; y: number }
/** Where the block would land: next to which one, and on which side. */
type Drop = { id: string; side: 'top' | 'bottom' | 'left' | 'right'; index: number }

function Editor({ st, d, first, fresh }: { st: Station; d: PageData; first: Theme; fresh: boolean }) {
  const s = useStation()
  const qc = useQueryClient()
  const nav = useNavigate()
  const narrow = useNarrow()
  const { run, busy } = useAction()
  const [h, setH] = useState({ past: [] as Theme[], now: first, next: [] as Theme[] })
  const [saved, setSaved] = useState(fresh ? '' : JSON.stringify(first))
  const last = useRef({ key: '', at: 0 })
  const x = h.now
  const [sel, setSel] = useState<string | null>(null)
  const [tab, setTab] = useState<'blocks' | 'look' | null>(narrow ? null : 'blocks')
  const [phone, setPhone] = useState(narrow)
  const [night, setNight] = useState(useDark())
  const [drag, setDrag] = useState<Drag | null>(null)
  const [drop, setDrop] = useState<Drop | null>(null)
  const canvas = useRef<HTMLDivElement>(null)
  const outline = useRef<HTMLUListElement>(null)
  const dirty = JSON.stringify(x) !== saved
  const used = st.branding.theme === x.id

  /** Every change can be undone. Writing in the same field counts as one. */
  const change = useCallback((f: (o: Theme) => Theme, key = '') => {
    const at = Date.now()
    const same = !!key && last.current.key === key && at - last.current.at < 1500
    last.current = { key, at }
    setH((o) => ({ past: same ? o.past : [...o.past.slice(-80), o.now], now: f(o.now), next: [] }))
  }, [])
  const undo = useCallback(() => setH((o) => (o.past.length ? { past: o.past.slice(0, -1), now: o.past.at(-1)!, next: [o.now, ...o.next] } : o)), [])
  const redo = useCallback(() => setH((o) => (o.next.length ? { past: [...o.past, o.now], now: o.next[0], next: o.next.slice(1) } : o)), [])
  const setBlocks = (f: (l: Block[]) => Block[], key?: string) => change((o) => ({ ...o, blocks: f(o.blocks) }), key)
  const edit = (id: string, o: Partial<Block>, key?: string) => setBlocks((l) => l.map((b) => (b.id === id ? { ...b, ...o } : b)), key && id + key)
  const block = x.blocks.find((b) => b.id === sel)
  /** Brings a block into view, once the page has been drawn with it. */
  const show = (id: string) =>
    setTimeout(() => {
      const c = canvas.current
      const r = c?.querySelector(`[data-block="${id}"]`)?.getBoundingClientRect()
      if (!c || !r) return
      const { top, height } = c.getBoundingClientRect()
      c.scrollTo({ top: c.scrollTop + r.top - top - Math.max(50, (height - r.height) / 2), behavior: glide() })
    }, 60)
  const pick = (id: string | null) => {
    setSel(id)
    if (id) setTab((o) => o ?? 'blocks')
  }
  const remove = (id: string) => {
    setBlocks((l) => l.filter((b) => b.id !== id))
    setSel(null)
  }
  const shift = (id: string, by: number) => {
    setBlocks((l) => {
      const i = l.findIndex((b) => b.id === id)
      const n = [...l]
      n.splice(i + by, 0, ...n.splice(i, 1))
      return n
    })
    show(id)
  }
  const place = (kind: BlockKind, index: number, id?: string, half?: boolean) => {
    const key = id ?? newID()
    setBlocks((l) => {
      const from = l.findIndex((b) => b.id === id)
      const b: Block = from >= 0 ? l[from] : { id: key, kind, half: !!KINDS[kind].half, title: '', text: '', image: '', link: '' }
      const rest = l.filter((y) => y !== b)
      rest.splice(from >= 0 && from < index ? index - 1 : index, 0, { ...b, half: half ?? b.half })
      return rest
    })
    pick(key)
    if (!id) show(key)
  }
  const twin = (b: Block) => {
    const id = newID()
    setBlocks((l) => l.flatMap((y) => (y.id === b.id ? [y, { ...y, id }] : y)))
    pick(id)
    show(id)
  }
  /** Another player: what it already shows leaves the page, what only the old one showed comes back. */
  const setLook = (look: Look) =>
    change((o) => {
      const [was, will] = [INFO[o.look].shows, INFO[look].shows]
      const back = was.filter((k) => !will.includes(k) && !o.blocks.some((b) => b.kind === k)).map((k): Block => ({ id: newID(), kind: k, half: !!KINDS[k].half, title: '', text: '', image: '', link: '' }))
      return { ...o, look, blocks: [...back, ...o.blocks.filter((b) => !will.includes(b.kind) || was.includes(b.kind))] }
    })

  const save = (use: boolean): Promise<boolean> =>
    run(use ? 'use' : 'save', async () => {
      const name = x.name.trim() || t('my_theme')
      const mine = { ...x, name }
      const now = (await api.get<Station>(s.base)).branding.themes ?? [] // someone else may have saved another theme meanwhile
      const themes = now.some((y) => y.id === x.id) ? now.map((y) => (y.id === x.id ? mine : y)) : [...now, mine]
      const r = await api.put<Station>(s.base, { branding: { themes, ...(use && { theme: x.id }) } })
      setH((o) => (o.now === x ? { ...o, now: mine } : o))
      setSaved(JSON.stringify(mine))
      qc.setQueryData([s.id, 'station'], r)
      void qc.invalidateQueries({ queryKey: ['pub', r.short_name] })
      void nav(s.link('public-page/' + x.id), { replace: true })
      toast(use || used ? t('the_page_now_wears_name', { name }) : t('theme_saved'))
      if (narrow && !use && !used) void confirm({ title: t('use_it_on_the_public_page_now'), action: t('use_this_theme') }).then((yes) => yes && save(true))
    })
  const leave = async () => {
    if (!dirty || (fresh && !h.past.length) || (await confirm({ title: t('leave_without_saving'), body: t('the_changes_to_the_theme_will_be_lost'), action: t('leave'), danger: true }))) void nav(s.link('public-page'))
  }

  useLeave(dirty && h.past.length > 0)
  useEffect(() => {
    const f = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement).closest('input, textarea, select, dialog')) return
      const k = e.key.toLowerCase()
      if ((e.ctrlKey || e.metaKey) && k === 'z') (e.preventDefault(), e.shiftKey ? redo() : undo())
      else if ((e.ctrlKey || e.metaKey) && k === 'y') (e.preventDefault(), redo())
      else if (k === 'escape') setSel(null)
      else if ((k === 'delete' || k === 'backspace') && block) (e.preventDefault(), remove(block.id))
    }
    addEventListener('keydown', f)
    return () => removeEventListener('keydown', f)
  }) // the handlers above change at every draw

  /** Drags a block, new or already on the page, over the page or over the list of its parts. */
  const grab = (e: PointerDown, kind: BlockKind, id?: string) => {
    if (e.button || (e.pointerType !== 'mouse' && !(e.target as HTMLElement).closest('[data-grip]'))) return
    const from = { x: e.clientX, y: e.clientY }
    let moving = false
    let at: Drop | null = null
    let frame = 0
    const where = (px: number, py: number): Drop | null => {
      const inside = (el: Element | null, room = 0) => {
        const r = el?.getBoundingClientRect()
        return !!r && px >= r.left - room && px <= r.right + room && py >= r.top - room && py <= r.bottom + room
      }
      const list = inside(outline.current, 12) ? outline.current : inside(canvas.current) ? canvas.current : null
      if (!list) return null
      const items = [...list.querySelectorAll<HTMLElement>('[data-block]')].map((el) => ({ el, r: el.getBoundingClientRect() }))
      if (!items.length) return { id: '', side: 'top', index: 0 }
      const far = ({ r }: (typeof items)[0]) => Math.hypot(Math.max(r.left - px, 0, px - r.right), Math.max(r.top - py, 0, py - r.bottom))
      const i = items.reduce((a, b, j) => (far(b) < far(items[a]) ? j : a), 0)
      const { el, r } = items[i]
      const beside = r.width < list.clientWidth * 0.62 && list === canvas.current && el.dataset.half === 'true'
      const after = beside ? px > r.left + r.width / 2 : py > r.top + r.height / 2
      return { id: el.dataset.block!, side: beside ? (after ? 'right' : 'left') : after ? 'bottom' : 'top', index: i + (after ? 1 : 0) }
    }
    let [px, py] = [from.x, from.y]
    // Near the edges the page scrolls by itself.
    const roll = () => {
      const r = canvas.current?.getBoundingClientRect()
      if (r && px > r.left && px < r.right) {
        const edge = 90
        const v = py < r.top + edge ? (py - r.top - edge) / 6 : py > r.bottom - edge ? (py - r.bottom + edge) / 6 : 0
        if (v) {
          canvas.current!.scrollTop += Math.max(-22, Math.min(22, v))
          setDrop((at = where(px, py)))
        }
      }
      frame = requestAnimationFrame(roll)
    }
    const move = (m: PointerEvent) => {
      ;[px, py] = [m.clientX, m.clientY]
      if (!moving) {
        if (Math.hypot(px - from.x, py - from.y) < 5) return
        moving = true
        frame = requestAnimationFrame(roll)
      }
      m.preventDefault()
      setDrag({ kind, id, x: px, y: py })
      setDrop((at = where(px, py)))
    }
    const end = (m?: Event) => {
      removeEventListener('pointermove', move)
      removeEventListener('pointerup', end)
      removeEventListener('pointercancel', stop)
      removeEventListener('keydown', key, true)
      cancelAnimationFrame(frame)
      if (moving && m && at) place(kind, at.index, id, at.side === 'left' || at.side === 'right' ? true : undefined)
      if (moving) {
        const hush = (c: Event) => (c.stopPropagation(), c.preventDefault()) // letting go is not a click on what is below
        addEventListener('click', hush, true)
        setTimeout(() => removeEventListener('click', hush, true), 50)
      }
      setDrag(null)
      setDrop(null)
    }
    const stop = () => ((at = null), end())
    const key = (k: KeyboardEvent) => k.key === 'Escape' && (k.stopPropagation(), stop())
    addEventListener('pointermove', move, { passive: false })
    addEventListener('pointerup', end)
    addEventListener('pointercancel', stop)
    addEventListener('keydown', key, true)
  }

  const panel = (
    <>
      {block ? (
        <BlockPanel b={block} short={st.short_name} edit={(o, key) => edit(block.id, o, key)} back={() => setSel(null)} remove={() => remove(block.id)} twin={() => twin(block)} />
      ) : tab === 'look' ? (
        <LookPanel x={x} night={night} brand={st.branding.accent} set={(o, key) => change((y) => ({ ...y, ...o }), key)} setLook={setLook} />
      ) : (
        <BlocksPanel x={x} list={outline} grab={grab} drop={drop} drag={drag} pick={(id) => (pick(id), show(id))} add={(k) => place(k, x.blocks.length)} />
      )}
    </>
  )
  const tabs = (
    <div role="group" aria-label={t('theme_editor')} className="grid grid-cols-2 gap-1 rounded-ctl bg-sunken p-1">
      {(['blocks', 'look'] as const).map((k) => (
        <button
          key={k}
          aria-pressed={tab === k && !(narrow && !tab)}
          onClick={() => {
            setSel(null)
            setTab(narrow && tab === k && !sel ? null : k)
            if (k === 'look') canvas.current?.scrollTo({ top: 0, behavior: glide() }) // the player is what changes the most
          }}
          className={cx('flex min-h-10 items-center justify-center gap-2 rounded-[4px] text-sm font-semibold transition', tab === k ? 'bg-surface text-ink shadow-[0_1px_2px_rgb(0_0_0/.14)]' : 'text-muted hover:text-ink')}
        >
          {k === 'blocks' ? <LayoutGrid className="size-4" /> : <Palette className="size-4" />}
          {k === 'blocks' ? t('blocks') : t('look')}
        </button>
      ))}
    </div>
  )

  return (
    <div className={cx('flex h-dvh flex-col overflow-hidden bg-bg', drag && 'cursor-grabbing select-none')}>
      <div className="flex items-center gap-1.5 border-b border-line bg-surface px-2 py-2 sm:gap-2 sm:px-3">
        <IconButton label={t('back_to_the_public_page')} onClick={() => void leave()}>
          <ArrowLeft className="size-5" />
        </IconButton>
        <h1 className="sr-only">{t('theme_editor')}</h1>
        <label className="min-w-0 flex-1 sm:max-w-72">
          <span className="sr-only">{t('name_of_the_theme')}</span>
          <input className="ctl min-h-10 font-semibold" maxLength={60} value={x.name} onChange={(e) => change((o) => ({ ...o, name: e.target.value }), 'name')} />
        </label>
        <IconButton label={t('undo')} disabled={!h.past.length} onClick={undo}>
          <Undo2 className="size-5" />
        </IconButton>
        <IconButton label={t('redo')} disabled={!h.next.length} onClick={redo}>
          <Redo2 className="size-5" />
        </IconButton>
        {narrow ? (
          <Menu
            label={t('more_actions')}
            icon={<MoreVertical className="size-5" />}
            items={[
              !used && { label: t('save_and_use'), icon: <Check />, onClick: () => void save(true) },
              { label: phone ? t('see_it_on_a_computer') : t('see_it_on_a_phone'), icon: phone ? <Monitor /> : <Smartphone />, onClick: () => setPhone(!phone) },
              { label: night ? t('see_it_light') : t('see_it_dark'), icon: night ? <Sun /> : <Moon />, onClick: () => setNight(!night) },
            ]}
          />
        ) : (
          <div className="mx-auto flex items-center gap-2">
            <Segmented
              label={t('screen')}
              value={phone ? 'phone' : 'computer'}
              onChange={(v) => setPhone(v === 'phone')}
              options={[
                { value: 'computer', label: <span className="flex items-center gap-1.5"><Monitor className="size-4" />{t('computer')}</span> },
                { value: 'phone', label: <span className="flex items-center gap-1.5"><Smartphone className="size-4" />{t('phone')}</span> },
              ]}
            />
            <IconButton label={night ? t('see_it_light') : t('see_it_dark')} onClick={() => setNight(!night)}>
              {night ? <Sun className="size-5" /> : <Moon className="size-5" />}
            </IconButton>
          </div>
        )}
        {!narrow && !used && (
          <Button busy={busy === 'use'} onClick={() => void save(true)}>
            {t('save_and_use')}
          </Button>
        )}
        <Button variant="primary" busy={busy === 'save'} disabled={!dirty} onClick={() => void save(false)}>
          {t('save')}
        </Button>
      </div>
      <div className={cx('flex min-h-0 flex-1', narrow && 'flex-col')}>
        {!narrow && (
          <aside className="relative flex w-80 shrink-0 flex-col gap-4 overflow-y-auto border-r border-line bg-surface p-4">
            {tabs}
            {panel}
          </aside>
        )}
        <Canvas ref_={canvas} width={phone ? 402 : 1280} bare={narrow}>
          {(zoom) => (
            <Shade.Provider value={night}>
                <PageView
                  d={d}
                  theme={x}
                  player={(p) => (
                    <Pickable
                      inside
                      name={t('player')}
                      zoom={zoom}
                      onPick={() => {
                        setSel(null)
                        setTab('look')
                      }}
                    >
                      {p}
                    </Pickable>
                  )}
                  arrange={() => (
                    <div className={blockGrid}>
                      {x.blocks.map((b, i) => (
                        <div key={b.id} data-block={b.id} data-half={b.half} className={cx('relative', blockWidth(b), drag?.id === b.id && 'opacity-35')}>
                          <Pickable name={nameOf(b)} zoom={zoom} on={sel === b.id} onPick={() => pick(b.id)}>
                            <BlockView x={b} d={d} empty={<Missing b={b} />} />
                          </Pickable>
                          {sel === b.id && !drag && (
                            <div style={{ zoom: 1 / zoom }} className="absolute -top-5 right-0 z-20 flex items-center gap-0.5 rounded-lg bg-[#10181a] p-1 text-white shadow-xl [&_button]:text-white [&_button:hover]:bg-white/15">
                              <span data-grip role="img" aria-label={t('drag_to_move')} title={t('drag_to_move')} className="grid size-9 cursor-grab touch-none place-items-center" onPointerDown={(e) => grab(e, b.kind, b.id)}>
                                <GripVertical className="size-5" />
                              </span>
                              <IconButton label={t('move_up')} disabled={!i} onClick={() => shift(b.id, -1)}>
                                <ArrowUp className="size-4" />
                              </IconButton>
                              <IconButton label={t('move_down')} disabled={i === x.blocks.length - 1} onClick={() => shift(b.id, 1)}>
                                <ArrowDown className="size-4" />
                              </IconButton>
                              <IconButton label={t('delete')} onClick={() => remove(b.id)}>
                                <Trash2 className="size-4" />
                              </IconButton>
                            </div>
                          )}
                          {drag && drop?.id === b.id && <Mark side={drop.side} />}
                        </div>
                      ))}
                      {!x.blocks.length && (
                        <div className={cx('col-span-full grid min-h-52 place-items-center rounded-panel border-2 border-dashed p-6 text-center', drop ? 'border-brand bg-brand/15' : 'border-line')}>
                          <p className="max-w-[40ch] font-semibold">{t('drag_the_blocks_here')}</p>
                        </div>
                      )}
                    </div>
                  )}
                />
            </Shade.Provider>
          )}
        </Canvas>
        {narrow && (
          <div className="flex max-h-[52dvh] shrink-0 flex-col gap-3 border-t border-line bg-surface p-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] shadow-[0_-8px_24px_rgb(0_0_0/.12)]">
            {(tab || block) && <div className={cx('relative min-h-0 overflow-y-auto overscroll-contain px-1', drag && 'h-28')}>{panel}</div>}
            {tabs}
          </div>
        )}
      </div>
      {drag && (
        <div className="pointer-events-none fixed z-50 flex -translate-x-4 -translate-y-1/2 items-center gap-2 rounded-ctl bg-[#10181a] px-3.5 py-2.5 text-sm font-semibold text-white shadow-2xl [&_svg]:size-4" style={{ left: drag.x, top: drag.y }}>
          {KINDS[drag.kind].icon}
          {KINDS[drag.kind].name()}
        </div>
      )}
    </div>
  )
}

/** The page inside the editor, as wide as the chosen screen: when there is less room it is drawn smaller. */
function Canvas({ ref_, width: asked, bare, children }: { ref_: React.RefObject<HTMLDivElement | null>; width: number; bare: boolean; children: (zoom: number) => ReactNode }) {
  const [room, setRoom] = useState(0)
  const width = asked * useScale()
  useLayoutEffect(() => {
    const o = new ResizeObserver(([e]) => setRoom(e.contentRect.width))
    o.observe(ref_.current!)
    return () => o.disconnect()
  }, []) // eslint-disable-line
  const zoom = Math.min(1, room / width || 1)
  return (
    <div ref={ref_} className={cx('relative min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto bg-sunken', !bare && 'p-5')}>
      {room > 0 && (
        <div className={cx('mx-auto overflow-hidden', !bare && 'rounded-xl shadow-[0_2px_28px_rgb(0_0_0/.18)]')} style={{ zoom, width: bare && room > width ? '100%' : width } as CSSProperties}>
          {children(zoom)}
        </div>
      )}
    </div>
  )
}

/** A part of the page that is chosen with a tap: what is inside does not react. */
const Pickable = ({ name, on, zoom, inside, onPick, children }: { name: string; on?: boolean; inside?: boolean; zoom: number; onPick: () => void; children: ReactNode }) => (
  <div className="group/pick relative">
    <div inert className="min-h-10">
      {children}
    </div>
    <button
      type="button"
      aria-label={t('edit_name', { name })}
      aria-pressed={!!on}
      onClick={onPick}
      className={cx('absolute z-10 transition', inside ? 'inset-1 rounded-md' : '-inset-2 rounded-lg', on ? 'outline-[3px] outline-[#2f7cf6]' : 'outline-[#2f7cf6]/70 hover:outline-2')}
    >
      <span style={{ zoom: 1 / zoom }} className={cx('absolute left-0 bg-[#2f7cf6] px-2.5 py-1', inside ? 'top-0 rounded-br-lg' : 'bottom-full rounded-t-lg', ' text-xs font-bold text-white opacity-0 transition group-hover/pick:opacity-100', on && 'opacity-100')}>
        {name}
      </span>
    </button>
  </div>
)
const Mark = ({ side }: { side: Drop['side'] }) => (
  <span
    aria-hidden
    className={cx(
      'absolute z-30 rounded-full bg-[#2f7cf6] shadow-[0_0_0_3px_rgb(47_124_246/.25)]',
      side === 'top' && 'inset-x-0 -top-7 h-1.5',
      side === 'bottom' && 'inset-x-0 -bottom-7 h-1.5',
      side === 'left' && 'inset-y-0 -left-5 w-1.5',
      side === 'right' && 'inset-y-0 -right-5 w-1.5',
    )}
  />
)
/** In place of a block that listeners do not see yet, with what is missing. */
const Missing = ({ b }: { b: Block }) => (
  <div className="flex items-center gap-4 rounded-panel border-2 border-dashed border-line px-5 py-6 [&_svg]:size-7 [&_svg]:shrink-0">
    {KINDS[b.kind].icon}
    <span className="grid">
      <strong>{nameOf(b)}</strong>
      <span className="text-sm text-muted">{KINDS[b.kind].empty()}</span>
    </span>
  </div>
)

// ---------------------------------------------------------------- panels

const Title = ({ children }: { children: ReactNode }) => <h2 className="text-sm font-bold">{children}</h2>

function BlocksPanel({ x, list, grab, drag, drop, pick, add }: { x: Theme; list: React.RefObject<HTMLUListElement | null>; grab: (e: PointerDown, k: BlockKind, id?: string) => void; drag: Drag | null; drop: Drop | null; pick: (id: string) => void; add: (k: BlockKind) => void }) {
  const free = ORDER.filter((k) => KINDS[k].many || !x.blocks.some((b) => b.kind === k))
  return (
    <div className="grid content-start gap-5">
      <div className="grid gap-2">
        <Title>{t('add_a_block')}</Title>
        <p className="text-note leading-snug text-muted">{t('drag_it_onto_the_page_or_tap')}</p>
        <ul className="grid grid-cols-2 gap-2">
          {free.map((k) => (
            <li key={k} className="contents">
              <button type="button" onClick={() => add(k)} onPointerDown={(e) => grab(e, k)} className="flex min-h-12 items-center gap-1 rounded-ctl border border-line bg-surface py-1.5 pr-1.5 text-left text-note leading-tight font-semibold hover:border-brand hover:bg-brand-soft/50 sm:cursor-grab">
                <span data-grip className="grid h-9 w-6 shrink-0 touch-none place-items-center text-muted">
                  <GripVertical className="size-4" />
                </span>
                <span className="shrink-0 text-brand-ink [&>svg]:size-4.5">{KINDS[k].icon}</span>
                <span className="min-w-0 break-words hyphens-auto">{KINDS[k].name()}</span>
              </button>
            </li>
          ))}
        </ul>
      </div>
      {!!x.blocks.length && (
        <div className="grid gap-2">
          <Title>{t('on_the_page_now')}</Title>
          <p className="text-note leading-snug text-muted">{t('drag_them_to_change_the_order')}</p>
          <ul ref={list} className="grid gap-1.5">
            {x.blocks.map((b) => (
              <li key={b.id} data-block={b.id} className={cx('relative', drag?.id === b.id && 'opacity-35')}>
                <button type="button" onClick={() => pick(b.id)} onPointerDown={(e) => grab(e, b.kind, b.id)} className="flex min-h-11 w-full items-center gap-1.5 rounded-ctl bg-sunken pr-3 text-left text-sm font-semibold hover:bg-brand-soft/60 sm:cursor-grab">
                  <span data-grip className="grid size-10 shrink-0 touch-none place-items-center text-muted">
                    <GripVertical className="size-4" />
                  </span>
                  <span className="shrink-0 text-muted [&>svg]:size-4.5">{KINDS[b.kind].icon}</span>
                  <span className="min-w-0 truncate">{nameOf(b)}</span>
                </button>
                {drag && drop?.id === b.id && <span aria-hidden className={cx('absolute inset-x-0 h-1 rounded-full bg-[#2f7cf6]', drop.side === 'top' || drop.side === 'left' ? '-top-[0.3125rem]' : '-bottom-[0.3125rem]')} />}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}

function BlockPanel({ b, short, edit, back, remove, twin }: { b: Block; short: string; edit: (o: Partial<Block>, key?: string) => void; back: () => void; remove: () => void; twin: () => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  const k = KINDS[b.kind]
  const field = (n: 'title' | 'text' | 'link') => ({ value: b[n], onChange: (e: { target: { value: string } }) => edit({ [n]: e.target.value }, n) })
  return (
    <div className="grid content-start gap-4">
      <button type="button" className="flex items-center gap-1 justify-self-start text-sm font-semibold text-muted hover:text-ink" onClick={back}>
        <ChevronLeft className="size-4" />
        {t('all_the_blocks')}
      </button>
      <h2 className="flex items-center gap-2 text-base font-bold [&>svg]:size-5">
        {k.icon}
        {k.name()}
      </h2>
      {b.kind === 'picture' && (
        <div className="grid gap-2">
          {b.image && <img src={here(`/api/public/${short}/picture/${b.image}`)} alt="" className="max-h-44 rounded-ctl object-contain" />}
          <FilePick className={cx(btn(b.image ? 'soft' : 'primary'), 'justify-self-start')} accept="image/*" onFiles={(f) => void run('up', async () => edit({ image: (await api.upload<{ id: string }>(`${s.base}/pictures`, f[0])).id }))}>
            <Upload className="size-4" />
            {busy ? t('uploading') : b.image ? t('change_replace_the_image') : t('choose_a_picture')}
          </FilePick>
        </div>
      )}
      <Field label={b.kind === 'link' ? t('text_of_the_button') : t('title')} help={k.many ? undefined : t('leave_empty_for_the_usual_one')}>
        <Input maxLength={200} placeholder={k.many || b.kind === 'about' ? '' : k.name()} {...field('title')} />
      </Field>
      {k.many && (
        <Field label={b.kind === 'text' ? t('text') : t('small_text_below')}>
          <Textarea rows={b.kind === 'text' ? 6 : 2} maxLength={5000} {...field('text')} />
        </Field>
      )}
      {(b.kind === 'picture' || b.kind === 'link') && (
        <Field label={t('link_address')} help={b.kind === 'picture' ? t('opens_when_someone_taps_the_picture') : t('a_web_address_mailto_or_tel')}>
          <Input inputMode="url" maxLength={1000} placeholder="https://" {...field('link')} onBlur={(e) => { const v = e.target.value.trim(); if (v && !/^[a-z]+:/i.test(v)) edit({ link: 'https://' + v }) }} />
        </Field>
      )}
      <div className="grid gap-2">
        <Title>{t('width')}</Title>
        <div>
          <Segmented
            label={t('width')}
            value={b.half ? 'half' : 'full'}
            onChange={(v) => edit({ half: v === 'half' })}
            options={[
              { value: 'full', label: t('whole_page') },
              { value: 'half', label: t('half_page') },
            ]}
          />
        </div>
        <p className="text-note leading-snug text-muted">{t('two_halves_sit_side_by_side')}</p>
      </div>
      <div className="flex flex-wrap gap-2 border-t border-line pt-4">
        {k.many && (
          <Button small icon={<Copy className="size-4" />} onClick={twin}>
            {t('duplicate')}
          </Button>
        )}
        <Button small variant="danger" icon={<Trash2 className="size-4" />} onClick={remove}>
          {t('remove_from_the_page')}
        </Button>
      </div>
    </div>
  )
}

function LookPanel({ x, brand, night, set, setLook }: { x: Theme; brand: string; night: boolean; set: (o: Partial<Theme>, key?: string) => void; setLook: (l: Look) => void }) {
  const info = INFO[x.look]
  const base = dress({ ...x, page: '', accent: '' }, brand, false)
  const accent = isColor(brand) ? brand : '#e4572e'
  const page = info.pages(x.accent || accent)[night ? 1 : 0]
  // Each name is written with its own letters, and trying another player is immediate.
  useEffect(() => void fetchAhead([...Object.values(FONTS).map((f) => f.load), ...Object.values(FILES)]), [])
  const color = (key: 'accent' | 'page', label: string, now: string, reset: string) => (
    <div className="flex items-center gap-3">
      <input type="color" id={'color-' + key} className="h-11 w-14 shrink-0 rounded-ctl border border-line bg-surface p-1" value={now} onChange={(e) => set({ [key]: e.target.value }, key)} />
      <label htmlFor={'color-' + key} className="min-w-0 flex-1 text-sm font-semibold">
        {label}
      </label>
      {x[key] && (
        <button type="button" className="shrink-0 text-note font-semibold text-muted underline underline-offset-2 hover:text-ink" onClick={() => set({ [key]: '' })}>
          {reset}
        </button>
      )}
    </div>
  )
  return (
    <div className="grid content-start gap-6">
      <div className="grid gap-2">
        <Title>
          <span className="flex items-center gap-2">
            <Disc3 className="size-4" />
            {t('player')}
          </span>
        </Title>
        <ul className="grid grid-cols-3 gap-2">
          {LOOKS.map((l) => (
            <li key={l}>
              <button type="button" aria-pressed={x.look === l} onClick={() => setLook(l)} className={cx('block w-full overflow-hidden rounded-ctl border-2 text-center', x.look === l ? 'border-brand' : 'border-line hover:border-muted')}>
                <img src={lookImage(l)} alt="" className="aspect-[4/3] w-full object-cover object-top" />
                <span className="block truncate px-1 py-1 text-[0.75rem] font-semibold">{LOOK_TEXT[l].name()}</span>
              </button>
            </li>
          ))}
        </ul>
      </div>
      <div className="grid gap-3">
        <Title>{t('colors')}</Title>
        <div className="flex flex-wrap gap-2">
          {PAIRS.map(([p, a], i) => {
            const on = x.page === p && x.accent === a
            return (
              <button key={i} type="button" aria-pressed={on} aria-label={i ? t('colors_number', { n: i }) : t('colors_of_the_player')} title={i ? undefined : t('colors_of_the_player')} onClick={() => set({ page: p, accent: a })} className={cx('grid size-11 place-items-center rounded-full border-2', on ? 'border-brand outline-2 outline-offset-2 outline-brand' : 'border-line')} style={{ background: p || info.pages(accent)[night ? 1 : 0] }}>
                <span className="size-5 rounded-full" style={{ background: a || accent }} />
              </button>
            )
          })}
        </div>
        {color('accent', t('main_color'), x.accent || accent, t('like_the_station'))}
        {color('page', t('background_color'), x.page || page, t('automatic'))}
        {x.page && <p className="text-note leading-snug text-muted">{t('with_a_background_of_your_own')}</p>}
      </div>
      <div className="grid gap-2">
        <Title>{t('letters')}</Title>
        <div className="grid grid-cols-2 gap-2">
          {(Object.keys(FONTS) as (keyof typeof FONTS)[]).map((f) => {
            const on = base.font === f
            const o = FONTS[f]
            return (
              <button key={f} type="button" aria-pressed={on} onClick={() => set({ font: f === info.font ? '' : f })} className={cx('min-h-14 rounded-ctl border-2 px-2.5 py-2 text-left', on ? 'border-brand bg-brand-soft/50' : 'border-line hover:border-muted')}>
                <span className="block truncate text-lg leading-tight" style={{ fontFamily: o.head, fontVariationSettings: o.axes, fontWeight: o.weight }}>
                  Radio 88.5
                </span>
                <span className="block truncate text-[0.75rem] text-muted">{o.name}</span>
              </button>
            )
          })}
        </div>
      </div>
      <div className="grid gap-2">
        <Title>{t('corners')}</Title>
        <div>
          <Segmented
            label={t('corners')}
            value={x.corners || info.corners}
            onChange={(v) => set({ corners: v === info.corners ? '' : v })}
            options={[
              { value: 'square', label: t('square_corners') },
              { value: 'soft', label: t('soft_corners') },
              { value: 'round', label: t('round_corners') },
            ]}
          />
        </div>
      </div>
    </div>
  )
}
