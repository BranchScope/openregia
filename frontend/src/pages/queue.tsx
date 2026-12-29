import { DndContext, KeyboardSensor, PointerSensor, closestCenter, useSensor, useSensors } from '@dnd-kit/core'
import { SortableContext, arrayMove, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { useQueryClient } from '@tanstack/react-query'
import { GripVertical, HelpCircle, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock, hourSec, songLabel } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { QueueItem } from '@/lib/types'
import { Button, Dialog, Empty, ErrorBox, IconButton, Loading, Page, Panel, Tag, confirm, cx, useAction } from '@/ui'
import { usePlaylists, useQueue } from '@/ui/tape'
import { SongPicker } from '@/ui/song-picker'

export function QueuePage() {
  const s = useStation()
  const qc = useQueryClient()
  const q = useQueue()
  const pls = usePlaylists()
  const { run, busy } = useAction()
  const [why, setWhy] = useState<QueueItem | null>(null)
  const [add, setAdd] = useState(false)
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }), useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }))
  const can = s.can('broadcast')
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'queue'] })
  const free = (q.data ?? []).filter((x) => !x.sent)
  const sent = (q.data ?? []).filter((x) => x.sent)
  const tz = s.overview?.station.timezone
  const color = (x: QueueItem) => pls.data?.find((p) => p.id === x.playlist_id)?.color || '#6f8c90'
  const row = (x: QueueItem) => ({ x, color: color(x), tz, why: () => setWhy(x), remove: can ? () => void run('rm' + x.id, () => api.del(`${s.base}/queue/${x.id}`).then(again)) : undefined })
  return (
    <Page
      title={t('Queue')}
      intro={t('The next tracks chosen by the AutoDJ. Drag them to change the order, remove them or add one.')}
      actions={
        can && (
          <>
            <Button
              icon={<RefreshCw className="size-4" />}
              busy={busy === 'clear'}
              onClick={async () => {
                if (await confirm({ title: t('Rebuild the queue?'), body: t('Waiting tracks are chosen again by the AutoDJ. The ones you added by hand are lost.'), action: t('Rebuild the queue') })) await run('clear', () => api.del(s.base + '/queue').then(again), t('Queue rebuilt'))
              }}
            >
              {t('Rebuild the queue')}
            </Button>
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
              {t('Add a track')}
            </Button>
          </>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} />}
      <Panel flush>
        {q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title={t('Nothing in the queue')}>{s.overview?.status.running ? t('No active playlist has tracks to play right now. Check the playlists and the schedule.') : t('The queue fills up when the station goes on air.')}</Empty>
        ) : (
          <ul className="pt-2">
            {sent.map((x) => (
              <Row key={x.id} {...row(x)} />
            ))}
            <DndContext
              sensors={sensors}
              collisionDetection={closestCenter}
              onDragEnd={({ active, over }) => {
                if (!over || active.id === over.id) return
                const next = arrayMove(
                  free,
                  free.findIndex((x) => x.id === active.id),
                  free.findIndex((x) => x.id === over.id),
                )
                qc.setQueryData([s.id, 'queue'], [...sent, ...next])
                void run('order', () => api.put(s.base + '/queue/order', next.map((x) => x.id)).finally(again))
              }}
            >
              <SortableContext items={free.map((x) => x.id)} strategy={verticalListSortingStrategy}>
                {free.map((x) => (
                  <Sortable key={x.id} {...row(x)} can={can} />
                ))}
              </SortableContext>
            </DndContext>
          </ul>
        )}
      </Panel>
      <Dialog open={!!why} onClose={() => setWhy(null)} title={t('Why this track')} size="sm">
        {why && (
          <div className="grid gap-3 text-sm">
            <p className="font-semibold">{songLabel(why)}</p>
            <ol className="grid list-decimal gap-1.5 pl-5 text-muted">
              {(why.log ?? []).map((l, i) => (
                <li key={i}>{l}</li>
              ))}
            </ol>
            {!why.log?.length && <p className="text-muted">{why.manual ? t('It was added by hand.') : t('No details were recorded for this choice.')}</p>}
          </div>
        )}
      </Dialog>
      {add && (
        <SongPicker
          title={t('Add to the queue')}
          onClose={() => setAdd(false)}
          actions={[
            { label: t('After this track'), run: (m) => api.post(`${s.base}/media/${m.id}/queue?when=next`).then(again) },
            { label: t('At the end'), run: (m) => api.post(`${s.base}/media/${m.id}/queue?when=later`).then(again) },
          ]}
        />
      )}
    </Page>
  )
}

interface RowProps {
  x: QueueItem
  color: string
  tz?: string
  why: () => void
  remove?: () => void
  grip?: React.ReactNode
}
function Row({ x, color, tz, why, remove, grip }: RowProps) {
  return (
    <li className="flex items-center gap-3 border-b border-line/60 px-5 py-2.5 last:border-0 max-sm:gap-2 max-sm:px-3">
      <span className="grid w-5 shrink-0 place-items-center">{grip}</span>
      <span className="num w-22 shrink-0 text-sm whitespace-nowrap text-muted max-sm:hidden">{hourSec(x.play_at, tz)}</span>
      <span className="h-9 w-1.5 shrink-0 rounded-full" style={{ background: color }} />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-semibold">{x.title}</p>
        <p className="truncate text-[13px] text-muted">
          <span className="num mr-2 sm:hidden">{hourSec(x.play_at, tz)}</span>
          {x.artist}
          {x.artist && x.source ? ', ' : ''}
          {x.source && t('from {source}', { source: x.source })}
        </p>
      </div>
      <span className="flex gap-1.5 max-sm:hidden">
        {x.sent && <Tag tone="ok" title={t("Already loaded by the audio engine: it's next")}>{t('Ready')}</Tag>}
        {x.request_id && <Tag tone="brand">{t('Request')}</Tag>}
        {x.manual && !x.request_id && <Tag>{t('Added by hand')}</Tag>}
        {x.is_jingle && <Tag>{t('Jingle')}</Tag>}
      </span>
      <span className="num w-12 shrink-0 text-right text-sm text-muted max-sm:hidden">{clock(x.duration)}</span>
      <span className="flex">
        <IconButton label={t('Why this track')} onClick={why}>
          <HelpCircle className="size-4" />
        </IconButton>
        {remove && (
          <IconButton label={t('Remove from the queue')} onClick={remove} disabled={x.sent}>
            <Trash2 className="size-4" />
          </IconButton>
        )}
      </span>
    </li>
  )
}
function Sortable({ can, ...p }: RowProps & { can: boolean }) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id: p.x.id, disabled: !can })
  return (
    <div ref={setNodeRef} style={{ transform: CSS.Translate.toString(transform), transition }} className={cx(isDragging && 'relative z-10 bg-brand-soft')}>
      <Row
        {...p}
        grip={
          can && (
            <button type="button" className="cursor-grab touch-none text-muted" aria-label={t('Move {title}', { title: p.x.title })} {...attributes} {...listeners}>
              <GripVertical className="size-4" />
            </button>
          )
        }
      />
    </div>
  )
}
