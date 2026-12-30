import { useQueryClient } from '@tanstack/react-query'
import { Mic, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { useMessages, useStation } from '@/lib/station'
import { Button, Empty, IconButton, Notice, Page, Panel, cx } from '@/ui'
import { Console } from '@/ui/console'
import { VoiceDialog } from '@/ui/voice'
import { SongPicker, mediaTitle } from '@/ui/song-picker'

export function StudioPage() {
  const s = useStation()
  const o = s.overview
  const [voice, setVoice] = useState(false)
  return (
    <Page
      wide
      title={t('studio')}
      intro={t('go_live_from_your_browser')}
      actions={
        s.can('media') && (
          <Button icon={<Mic className="size-4" />} onClick={() => setVoice(true)}>
            {t('record_a_voice_clip')}
          </Button>
        )
      }
    >
      {o && !o.status.running && <Notice tone="amber">{t('the_station_is_off_turn')}</Notice>}
      <div className="grid items-start gap-5 2xl:grid-cols-[1fr_22rem]">
        <Console
          url={`${location.origin}/api${s.base}/studio/live`}
          room={o ? { url: `${location.origin}/api${s.base}/studio/room`, link: `${location.origin}/${o.station.short_name}/guest` } : undefined}
          library={(add, close) => (
            <SongPicker
              title={t('add_to_the_deck')}
              onClose={close}
              actions={[{ label: t('add'), run: (m) => add({ id: String(m.id), title: mediaTitle(m), artist: m.artist, src: `/api${s.base}/media/${m.id}/audio`, length: m.length }) }]}
            />
          )}
        />
        <Messages compact />
      </div>
      {voice && <VoiceDialog onClose={() => setVoice(false)} />}
    </Page>
  )
}

export function Messages({ compact }: { compact?: boolean }) {
  const s = useStation()
  const qc = useQueryClient()
  const q = useMessages()
  const rows = q.data?.rows ?? []
  // Opening the page marks messages as read; they stay highlighted until you leave.
  const fresh = useRef(new Set<number>())
  for (const m of rows) if (!m.is_read) fresh.current.add(m.id)
  useEffect(() => {
    if (q.data?.unread) void api.post(s.base + '/messages/read').then(() => qc.invalidateQueries({ queryKey: [s.id, 'messages'] }))
  }, [q.data?.unread]) // eslint-disable-line
  const on = s.overview?.station.enable_messages
  return (
    <Panel title={t('messages_from_listeners')} flush>
      {!rows.length ? (
        <Empty title={on ? t('no_messages') : t('messages_are_turned_off')}>{on ? t('when_someone_writes_from_the_public') : t('turn_them_on_in_the_station')}</Empty>
      ) : (
        <ul className={cx('overflow-y-auto', compact && 'max-h-[36rem]')}>
          {rows.map((m) => (
            <li key={m.id} className={cx('flex items-start gap-3 border-b border-line/60 px-5 py-3 last:border-0', fresh.current.has(m.id) && 'bg-brand-soft/60')}>
              <div className="min-w-0 flex-1">
                <p className="text-sm">
                  <strong>{m.name || t('anonymous')}</strong> <span className="text-note text-muted">{ago(m.created_at)}</span>
                </p>
                <p className="text-sm leading-relaxed break-words">{m.text}</p>
              </div>
              <IconButton label={t('delete_the_message')} onClick={() => void api.del(`${s.base}/messages/${m.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'messages'] }))}>
                <Trash2 className="size-4" />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}
