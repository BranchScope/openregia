import { DndContext, KeyboardSensor, PointerSensor, closestCenter, closestCorners, pointerWithin, useDroppable, useSensor, useSensors } from '@dnd-kit/core'
import type { CollisionDetection } from '@dnd-kit/core'
import { SortableContext, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { ArrowDown, ArrowLeftRight, ArrowUp, EyeOff, GripVertical, Plus, RotateCcw } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { ZONES, blockOf, useHome, usePanel } from '@/lib/panel'
import type { Home, Zone } from '@/lib/panel'
import { useStation } from '@/lib/station'
import { Button, IconButton, LinkButton, Page, Panel, cx } from '@/ui'
import { MenuPlace } from '@/ui/my-panel'

const zoneName = (z: Zone) => t(z === 'wide' ? 'across_the_page' : z === 'left' ? 'on_the_left' : 'on_the_right')
const zoneOf = (h: Home, id: string) => ZONES.find((z) => h[z].includes(id))
const without = (h: Home, id: string): Home => ({ wide: h.wide.filter((x) => x !== id), left: h.left.filter((x) => x !== id), right: h.right.filter((x) => x !== id) })
const put = (h: Home, id: string, z: Zone, at: number): Home => {
  const l = without(h, id)
  return { ...l, [z]: l[z].toSpliced(at, 0, id) }
}

/** What everybody in the team chooses for themselves: the blocks of the first page, and the pages of the menu. */
export function MyPanelPage() {
  const s = useStation()
  const { panel, change } = usePanel()
  const { home, off, usual, place } = useHome()
  const [moving, setMoving] = useState<Home | null>(null) // while one is dragged
  const [said, say] = useState('')
  const focus = useRef('') // a block that changes column is drawn again: whoever uses the keyboard must not be thrown out of it
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }), useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }))
  const now = moving ?? home
  const where = (h: Home, id: string) => {
    const z = zoneOf(h, id)
    return z ? `${zoneName(z)}. ${t('place_n_of_total', { n: h[z].indexOf(id) + 1, total: h[z].length })}` : ''
  }
  useEffect(() => {
    const [id, what] = focus.current.split(' ')
    focus.current = ''
    if (!id) return
    const l = [...document.querySelectorAll<HTMLButtonElement>(`[data-block="${id}"] button`)]
    ;(l.find((b) => b.dataset.do === what && !b.disabled) ?? l.find((b) => !b.disabled))?.focus()
  }, [home])
  const set = (h: Home, id: string, what: string) => {
    focus.current = id + ' ' + what
    place(h)
    say(zoneOf(h, id) ? where(h, id) : t('name_is_not_on_the_first_page', { name: t(blockOf(id)!.name) }))
  }
  /** One place up or down. From the first of a column it goes to the end of what is above, as on a phone. */
  const step = (id: string, by: 1 | -1) => {
    const z = zoneOf(home, id)!
    const i = home[z].indexOf(id) + by
    if (i >= 0 && i < home[z].length) return put(home, id, z, i)
    const to = ZONES[ZONES.indexOf(z) + by]
    return to && put(home, id, to, by > 0 ? 0 : home[to].length)
  }
  /** Where something that is dragged is now: over another one, or over a column. */
  const over = (h: Home, id: string, on: string): Home => {
    const col = ZONES.find((z) => 'col-' + z === on)
    const z = col ?? zoneOf(h, on)
    if (!z || on === id) return h
    return put(h, id, z, col ? h[z].filter((x) => x !== id).length : h[z].indexOf(on))
  }
  return (
    <Page
      title={t('your_control_panel')}
      intro={t('your_control_panel_intro')}
      actions={
        <>
          <Button icon={<RotateCcw className="size-4" />} disabled={usual && !panel.menu?.length} onClick={() => (change({ home: undefined, menu: undefined }), say(t('everything_is_as_it_was')))}>
            {t('put_everything_back')}
          </Button>
          <LinkButton variant="primary" to={s.link()}>
            {t('see_the_first_page')}
          </LinkButton>
        </>
      }
    >
      <p role="status" className="sr-only">
        {said}
      </p>
      <Panel title={t('the_first_page')}>
        <p className="mb-4 max-w-[68ch] text-sm text-muted">{t('the_first_page_help')}</p>
        <DndContext
          sensors={sensors}
          collisionDetection={under}
          accessibility={{
            screenReaderInstructions: { draggable: t('how_to_move_with_the_keyboard') },
            announcements: { onDragStart: ({ active }) => where(now, String(active.id)), onDragOver: ({ active, over: on }) => (on ? where(over(now, String(active.id), String(on.id)), String(active.id)) : undefined), onDragEnd: ({ active }) => where(now, String(active.id)), onDragCancel: ({ active }) => where(home, String(active.id)) },
          }}
          onDragStart={() => setMoving(home)}
          onDragOver={({ active, over: on }) => on && zoneOf(now, String(active.id)) !== (ZONES.find((z) => 'col-' + z === on.id) ?? zoneOf(now, String(on.id))) && setMoving(over(now, String(active.id), String(on.id)))}
          onDragCancel={() => setMoving(null)}
          onDragEnd={({ active, over: on }) => {
            const id = String(active.id)
            const h = on ? over(now, id, String(on.id)) : now
            setMoving(null)
            if (JSON.stringify(h) !== JSON.stringify(home)) set(h, id, 'grip')
          }}
        >
          <div className="grid gap-4 md:grid-cols-[3fr_2fr]">
            {ZONES.map((z) => (
              <Column key={z} z={z} ids={now[z]}>
                {now[z].map((id) => (
                  <Tile
                    key={id}
                    id={id}
                    up={step(id, -1) && (() => set(step(id, -1)!, id, 'up'))}
                    down={step(id, 1) && (() => set(step(id, 1)!, id, 'down'))}
                    across={z !== 'wide' ? () => set(put(home, id, z === 'left' ? 'right' : 'left', home[z].indexOf(id)), id, 'across') : undefined}
                    hide={() => set(without(home, id), id, '')}
                  />
                ))}
              </Column>
            ))}
          </div>
        </DndContext>
        {off.length > 0 && (
          <div className="mt-5 grid gap-2">
            <h3 className="text-sm font-bold">{t('not_on_the_first_page')}</h3>
            <ul className="grid gap-2 md:grid-cols-2 xl:grid-cols-3">
              {off.map((x) => (
                <li key={x.id} data-block={x.id} className="flex items-center gap-3 rounded-ctl border border-dashed border-line py-2 pr-2 pl-4">
                  <Words id={x.id} />
                  <Button small icon={<Plus className="size-4" />} aria-label={t('show_name_on_the_first_page', { name: t(x.name) })} onClick={() => set({ ...home, [x.zone]: [...home[x.zone], x.id] }, x.id, 'hide')}>
                    {t('show')}
                  </Button>
                </li>
              ))}
            </ul>
          </div>
        )}
      </Panel>
      <Panel title={t('the_pages_of_the_menu')}>
        <p className="mb-4 max-w-[68ch] text-sm text-muted">{t('the_pages_of_the_menu_help')}</p>
        <MenuPlace />
      </Panel>
    </Page>
  )
}

/** What the pointer is on: a block, or the empty part of a column. By the corners, a narrow block would never get to the wide column. The keyboard has no pointer. */
const under: CollisionDetection = (a) => {
  const hit = pointerWithin(a)
  const isColumn = (id: unknown) => String(id).startsWith('col-')
  const block = hit.find((x) => !isColumn(x.id))
  if (block) return [block]
  const col = hit[0] && a.droppableRects.get(hit[0].id)
  if (!col) return closestCorners(a)
  const blocks = a.droppableContainers.filter((c) => {
    const r = a.droppableRects.get(c.id)
    return r && !isColumn(c.id) && r.left >= col.left && r.right <= col.right && r.top >= col.top && r.bottom <= col.bottom
  })
  return blocks.some((c) => a.droppableRects.get(c.id)!.bottom > a.pointerCoordinates!.y) ? closestCenter({ ...a, droppableContainers: blocks }) : hit // between two blocks, or below the last one
}

const Words = ({ id }: { id: string }) => {
  const b = blockOf(id)!
  return (
    <span className="min-w-0 flex-1">
      <span className="block text-sm font-semibold">{t(b.name)}</span>
      <span className="block text-note leading-snug text-muted">{t(b.about)}</span>
    </span>
  )
}

function Column({ z, ids, children }: { z: Zone; ids: string[]; children: React.ReactNode }) {
  const { setNodeRef, isOver } = useDroppable({ id: 'col-' + z })
  return (
    <section ref={setNodeRef} aria-label={zoneName(z)} className={cx('grid content-start gap-2 rounded-ctl bg-sunken/60 p-3 transition', z === 'wide' && 'md:col-span-2', isOver && 'outline-2 outline-brand')}>
      <h3 className="px-1 text-note font-semibold text-muted">{zoneName(z)}</h3>
      <SortableContext items={ids} strategy={verticalListSortingStrategy}>
        <ul className="grid gap-2">{children}</ul>
      </SortableContext>
      {!ids.length && <p className="px-1 py-3 text-note text-muted">{t('nothing_here_drag_something')}</p>}
    </section>
  )
}

function Tile({ id, up, down, across, hide }: { id: string; up?: () => void; down?: () => void; across?: () => void; hide: () => void }) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id })
  const name = t(blockOf(id)!.name)
  return (
    <li ref={setNodeRef} data-block={id} style={{ transform: CSS.Translate.toString(transform), transition }} className={cx('flex flex-wrap items-center gap-x-1 gap-y-1 rounded-ctl border border-line bg-surface py-2 pr-2 pl-3', isDragging && 'relative z-10 shadow-xl')}>
      <button type="button" data-do="grip" className="-ml-1.5 shrink-0 cursor-grab touch-none rounded-ctl p-2.5 text-muted hover:text-ink" aria-label={t('move_title', { title: name })} title={t('move_title', { title: name })} {...attributes} {...listeners}>
        <GripVertical className="size-4" />
      </button>
      <Words id={id} />
      <span className="ml-auto flex">
        <IconButton data-do="up" label={t('move_name_up', { name })} disabled={!up} onClick={up}>
          <ArrowUp className="size-4" />
        </IconButton>
        <IconButton data-do="down" label={t('move_name_down', { name })} disabled={!down} onClick={down}>
          <ArrowDown className="size-4" />
        </IconButton>
        {across && (
          <IconButton data-do="across" label={t('move_name_to_the_other_side', { name })} className="max-md:hidden" onClick={across}>
            <ArrowLeftRight className="size-4" />
          </IconButton>
        )}
        <IconButton data-do="hide" label={t('hide_name', { name })} onClick={hide}>
          <EyeOff className="size-4" />
        </IconButton>
      </span>
    </li>
  )
}
