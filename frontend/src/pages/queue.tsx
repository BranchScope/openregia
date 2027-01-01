import { arrayMove } from '@dnd-kit/sortable'
import { useQueryClient } from '@tanstack/react-query'
import { HelpCircle, Mic, Plus, RefreshCw, SkipForward, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock, hourSec, songLabel } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { QueueItem } from '@/lib/types'
import { Album, Button, Dialog, Empty, ErrorBox, IconButton, Loading, Page, Panel, Tag, confirm, cx, toast, useAction } from '@/ui'
import { Sorting, useSorted } from '@/ui/sort'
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
  const can = s.can('broadcast')
  const on = s.overview?.status.running ? s.overview.on_air : null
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
          <Sorting
            ids={free.map((x) => x.id)}
            disabled={!can}
            onMove={(from, to) => {
              const next = arrayMove(free, from, to)
              qc.setQueryData([s.id, 'queue'], [...sent, ...next])
              void run('order', () => api.put(s.base + '/queue/order', next.map((x) => x.id)).finally(again))
            }}
          >
            <ul className={on ? undefined : 'pt-2'}>
              {on && (
                <li className="flex items-center gap-3 border-b border-line/60 bg-brand-soft/40 px-5 py-2.5 max-sm:gap-2 max-sm:px-3">
                  <span className="lamp ml-1 h-3 w-4 shrink-0 rounded-[3px]" data-on data-live={!!on.is_live} />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm font-semibold">{songLabel(on)}</p>
                    <p className="text-note text-muted">{t('on_air')}</p>
                  </div>
                  {can && !s.overview?.live && (
                    <Button small icon={<SkipForward className="size-4" />} busy={busy === 'skip'} onClick={() => void run('skip', () => api.post(s.base + '/skip').then(again), t('the_next_track_starts'))}>
                      {t('skip_track')}
                    </Button>
                  )}
                </li>
              )}
              {sent.map((x) => (
                <Row key={x.id} {...row(x)} />
              ))}
              {free.map((x) => (can ? <Sortable key={x.id} {...row(x)} /> : <Row key={x.id} {...row(x)} />))}
            </ul>
          </Sorting>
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
  const tags = (
    <>
      {x.sent && <Tag tone="ok" title={t('already_loaded_by_the_audio_engine')}>{t('ready')}</Tag>}
      {x.request_id && <Tag tone="brand">{t('request')}</Tag>}
      {x.manual && !x.request_id && <Tag>{t('added_by_hand')}</Tag>}
      {x.is_jingle && <Tag>{t('jingle')}</Tag>}
    </>
  )
  return (
    <li {...item} className={cx('flex items-center gap-3 border-b border-line/60 px-5 py-2.5 last:border-0 max-sm:gap-2 max-sm:px-3', item?.className)}>
      <span className={cx('grid w-5 shrink-0 place-items-center', !grip && 'max-sm:hidden')}>{grip}</span>
      <span className="num w-22 shrink-0 text-sm whitespace-nowrap text-muted max-sm:hidden">{hourSec(x.play_at, tz)}</span>
      <span className="h-9 w-1.5 shrink-0 rounded-full" style={{ background: color }} />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-semibold">{x.title}</p>
        <p className="truncate text-note text-muted">
          <span className="num mr-2 sm:hidden">{hourSec(x.play_at, tz)}</span>
          {x.artist}
          {x.source && <span className={x.artist ? 'ml-3' : ''}>{t('from_source', { source: x.source })}</span>}
        </p>
        <span className="flex flex-wrap gap-1.5 sm:hidden">{tags}</span>
        <Album name={x.album} className="mt-0.5 lg:hidden" />
      </div>
      <div className="w-[24%] max-lg:hidden">
        <Album name={x.album} />
      </div>
      <span className="flex flex-wrap gap-1.5 max-sm:hidden lg:w-32 lg:shrink-0 lg:justify-end">{tags}</span>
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
          <IconButton label={t('remove_from_the_queue')} aria-disabled={x.sent} className={x.sent ? 'opacity-40' : ''} onClick={x.sent ? () => toast(t('it_is_already_loaded'), 'error') : remove}>
            <Trash2 className="size-4" />
          </IconButton>
        )}
      </span>
    </li>
  )
}
function Sortable(p: RowProps) {
  const { ref, style, moving, grip } = useSorted(p.x.id, t('move_title', { title: p.x.title }))
  return <Row {...p} item={{ ref, style, className: moving ? 'relative z-10 bg-brand-soft' : undefined }} grip={grip} />
}
