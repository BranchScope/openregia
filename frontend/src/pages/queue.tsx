import { DndContext, KeyboardSensor, PointerSensor, closestCenter, useSensor, useSensors } from '@dnd-kit/core'
import { SortableContext, arrayMove, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { useQueryClient } from '@tanstack/react-query'
import { GripVertical, HelpCircle, Mic, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock, hourSec, songLabel } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { QueueItem } from '@/lib/types'
import { Album, Button, Dialog, Empty, ErrorBox, IconButton, Loading, Page, Panel, Tag, confirm, cx, useAction } from '@/ui'
import { usePlaylists, useQueue } from '@/ui/tape'
import { VoiceDialog, type LinkPlace } from '@/ui/voice'
import { SongPicker } from '@/ui/song-picker'

export function QueuePage() {
  const s = useStation()
  const qc = useQueryClient()
  const q = useQueue()
  const pls = usePlaylists()
  const { run, busy } = useAction()
  const [why, setWhy] = useState<QueueItem | null>(null)
  const [add, setAdd] = useState(false)
  const [link, setLink] = useState<LinkPlace | null>(null)
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }), useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }))
  const can = s.can('broadcast')
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'queue'] })
  const free = (q.data ?? []).filter((x) => !x.sent)
  const sent = (q.data ?? []).filter((x) => x.sent)
  const tz = s.overview?.station.timezone
  const color = (x: QueueItem) => pls.data?.find((p) => p.id === x.playlist_id)?.color || '#6f8c90'
  const linkAfter = (x: QueueItem) => {
    const all = q.data ?? []
    const side = (y?: QueueItem) => y && { title: songLabel(y), media_id: y.media_id }
    setLink({ query: { after: x.id }, before: side(x), next: side(all[all.findIndex((y) => y.id === x.id) + 1]) })
  }
  const row = (x: QueueItem) => ({ x, color: color(x), tz, why: () => setWhy(x), link: can && s.can('media') ? () => linkAfter(x) : undefined, remove: can ? () => void run('rm' + x.id, () => api.del(`${s.base}/queue/${x.id}`).then(again)) : undefined })
  return (
    <Page
      title={t('queue')}
      intro={t('the_next_tracks_chosen')}
      actions={
        can && (
          <>
            <Button
              icon={<RefreshCw className="size-4" />}
              busy={busy === 'clear'}
              onClick={async () => {
                if (await confirm({ title: t('rebuild_the_queue_question'), body: t('waiting_tracks_are_chosen_again'), action: t('rebuild_the_queue') })) await run('clear', () => api.del(s.base + '/queue').then(again), t('queue_rebuilt'))
              }}
            >
              {t('rebuild_the_queue')}
            </Button>
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdd(true)}>
              {t('add_a_track')}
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
          <Empty title={t('nothing_in_the_queue')}>{s.overview?.status.running ? t('no_active_playlist_has_tracks') : t('the_queue_fills_up')}</Empty>
        ) : (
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
              <ul className="pt-2">
                {sent.map((x) => (
                  <Row key={x.id} {...row(x)} />
                ))}
                {free.map((x) => (
                  <Sortable key={x.id} {...row(x)} can={can} />
                ))}
              </ul>
            </SortableContext>
          </DndContext>
        )}
      </Panel>
      <Dialog open={!!why} onClose={() => setWhy(null)} title={t('why_this_track')} size="sm">
        {why && (
          <div className="grid gap-3 text-sm">
            <p className="font-semibold">{songLabel(why)}</p>
            <ol className="grid list-decimal gap-1.5 pl-5 text-muted">
              {(why.log ?? []).map((l, i) => (
                <li key={i}>{l}</li>
              ))}
            </ol>
            {!why.log?.length && <p className="text-muted">{why.manual ? t('it_was_added_by_hand') : t('no_details_were_recorded')}</p>}
          </div>
        )}
      </Dialog>
      {link && <VoiceDialog link={link} onSaved={again} onClose={() => setLink(null)} />}
      {add && (
        <SongPicker
          title={t('add_to_the_queue')}
          onClose={() => setAdd(false)}
          actions={[
            { label: t('after_this_track'), run: (m) => api.post(`${s.base}/media/${m.id}/queue?when=next`).then(again) },
            { label: t('at_the_end'), run: (m) => api.post(`${s.base}/media/${m.id}/queue?when=later`).then(again) },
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
  link?: () => void
  grip?: React.ReactNode
  item?: React.ComponentProps<'li'>
}
function Row({ x, color, tz, why, remove, link, grip, item }: RowProps) {
  return (
    <li {...item} className={cx('flex items-center gap-3 border-b border-line/60 px-5 py-2.5 last:border-0 max-sm:gap-2 max-sm:px-3', item?.className)}>
      <span className="grid w-5 shrink-0 place-items-center">{grip}</span>
      <span className="num w-22 shrink-0 text-sm whitespace-nowrap text-muted max-sm:hidden">{hourSec(x.play_at, tz)}</span>
      <span className="h-9 w-1.5 shrink-0 rounded-full" style={{ background: color }} />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-semibold">{x.title}</p>
        <p className="truncate text-note text-muted">
          <span className="num mr-2 sm:hidden">{hourSec(x.play_at, tz)}</span>
          {x.artist}
          {x.source && <span className={x.artist ? 'ml-3' : ''}>{t('from_source', { source: x.source })}</span>}
        </p>
        <Album name={x.album} className="mt-0.5 lg:hidden" />
      </div>
      <div className="w-[24%] max-lg:hidden">
        <Album name={x.album} />
      </div>
      <span className="flex flex-wrap gap-1.5 max-sm:hidden lg:w-32 lg:shrink-0 lg:justify-end">
        {x.sent && <Tag tone="ok" title={t('already_loaded_by_the_audio_engine')}>{t('ready')}</Tag>}
        {x.request_id && <Tag tone="brand">{t('request')}</Tag>}
        {x.manual && !x.request_id && <Tag>{t('added_by_hand')}</Tag>}
        {x.is_jingle && <Tag>{t('jingle')}</Tag>}
      </span>
      <span className="num w-12 shrink-0 text-right text-sm text-muted max-sm:hidden">{clock(x.duration)}</span>
      <span className="flex lg:w-30 lg:shrink-0 lg:justify-end">
        {link && (
          <IconButton label={t('record_a_link_after_title', { title: x.title })} onClick={link}>
            <Mic className="size-4" />
          </IconButton>
        )}
        <IconButton label={t('why_this_track')} onClick={why}>
          <HelpCircle className="size-4" />
        </IconButton>
        {remove && (
          <IconButton label={t('remove_from_the_queue')} onClick={remove} disabled={x.sent}>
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
    <Row
      {...p}
      item={{ ref: setNodeRef, style: { transform: CSS.Translate.toString(transform), transition }, className: isDragging ? 'relative z-10 bg-brand-soft' : undefined }}
      grip={
        can && (
          <button type="button" className="cursor-grab touch-none text-muted" aria-label={t('move_title', { title: p.x.title })} {...attributes} {...listeners}>
            <GripVertical className="size-4" />
          </button>
        )
      }
    />
  )
}
