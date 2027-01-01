import { DndContext, KeyboardSensor, PointerSensor, closestCenter, useSensor, useSensors } from '@dnd-kit/core'
import { SortableContext, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { GripVertical } from 'lucide-react'
import type { ReactNode } from 'react'
import { t } from '@/lib/i18n'

/** A list that is put in order by dragging, with the mouse, a finger or the keyboard. onMove says from which place to which. */
export function Sorting({ ids, disabled, onMove, children }: { ids: number[]; disabled?: boolean; onMove: (from: number, to: number) => void; children: ReactNode }) {
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }), useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }))
  const place = (over?: { id: string | number } | null) => (over ? t('place_n_of_total', { n: ids.indexOf(Number(over.id)) + 1, total: ids.length }) : undefined)
  return (
    <DndContext
      sensors={sensors}
      collisionDetection={closestCenter}
      accessibility={{
        screenReaderInstructions: { draggable: t('how_to_move_with_the_keyboard') },
        announcements: { onDragStart: ({ active }) => place(active), onDragOver: ({ over }) => place(over), onDragEnd: ({ over }) => place(over), onDragCancel: ({ active }) => place(active) },
      }}
      onDragEnd={({ active, over }) => over && active.id !== over.id && onMove(ids.indexOf(Number(active.id)), ids.indexOf(Number(over.id)))}
    >
      <SortableContext items={ids} strategy={verticalListSortingStrategy} disabled={disabled}>
        {children}
      </SortableContext>
    </DndContext>
  )
}

/** What a row of the list needs: where it is, and the handle to take it by. */
export function useSorted(id: number, label: string) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id })
  return {
    ref: setNodeRef,
    style: { transform: CSS.Translate.toString(transform), transition },
    moving: isDragging,
    grip: (
      <button type="button" className="-mx-2.5 shrink-0 cursor-grab touch-none rounded-ctl p-2.5 text-muted hover:text-ink" aria-label={label} title={label} {...attributes} {...listeners}>
        <GripVertical className="size-4" />
      </button>
    ),
  }
}
