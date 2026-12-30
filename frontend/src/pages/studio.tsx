import { useQueryClient } from '@tanstack/react-query'
import { Mic, Square, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { ago, clock } from '@/lib/format'
import { mixerSupported } from '@/lib/mixer'
import { useMessages, useNow, useStation } from '@/lib/station'
import { Button, Dialog, Empty, Field, FormDialog, IconButton, Input, Notice, Page, Panel, Select, cx, toast } from '@/ui'
import { Console } from '@/ui/console'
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

/** Record your voice, listen back, then send it on air or keep it with the tracks. */
function VoiceDialog({ onClose }: { onClose: () => void }) {
  const s = useStation()
  const now = useNow(200)
  const [rec, setRec] = useState<MediaRecorder | null>(null)
  const [start, setStart] = useState(0)
  const [blob, setBlob] = useState<Blob | null>(null)
  const [url, setUrl] = useState('')
  const [title, setTitle] = useState('')
  const [when, setWhen] = useState('')
  const live = useRef<MediaRecorder | null>(null)
  useEffect(
    () => () => {
      live.current?.stream.getTracks().forEach((track) => track.stop())
    },
    [],
  )
  useEffect(() => {
    if (!blob) return
    const u = URL.createObjectURL(blob)
    setUrl(u)
    return () => URL.revokeObjectURL(u)
  }, [blob])
  if (!mixerSupported())
    return (
      <Dialog open onClose={onClose} title={t('record_a_voice_clip')} size="sm">
        <Notice tone="amber">{t('browsers_only_allow_the_microphone')}</Notice>
      </Dialog>
    )
  const go = async () => {
    try {
      const st = await navigator.mediaDevices.getUserMedia({ audio: true })
      const r = new MediaRecorder(st)
      const parts: Blob[] = []
      r.ondataavailable = (e) => parts.push(e.data)
      r.onstop = () => {
        st.getTracks().forEach((track) => track.stop())
        setBlob(new Blob(parts, { type: r.mimeType }))
        setRec(null)
      }
      r.start()
      live.current = r
      setStart(Date.now())
      setBlob(null)
      setRec(r)
    } catch {
      toast(t('the_microphone_isnt_available_or_permission'), 'error')
    }
  }
  return (
    <FormDialog
      open
      size="sm"
      title={t('record_a_voice_clip')}
      onClose={onClose}
      onSubmit={async () => {
        if (!blob) throw new Error(t('record_something_first'))
        await api.upload(`${s.base}/voice${qs({ title, when })}`, blob)
        toast(when ? t('voice_clip_added_to_the_queue') : t('saved_in_music_voice_clips_folder'))
        onClose()
      }}
    >
      <div className="grid justify-items-center gap-3 rounded-panel bg-sunken py-6">
        {rec ? (
          <Button variant="lamp" icon={<Square className="size-4" />} onClick={() => rec.stop()}>
            {t('stop_time', { time: clock((now - start) / 1000) })}
          </Button>
        ) : (
          <Button variant={blob ? 'soft' : 'primary'} icon={<Mic className="size-4" />} onClick={() => void go()}>
            {blob ? t('record_again') : t('start_recording')}
          </Button>
        )}
        {blob && !rec && <audio controls src={url} className="w-full max-w-xs" />}
      </div>
      <Field label={t('title')}>
        <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder={t('good_morning_message')} />
      </Field>
      <Field label={t('what_to_do_with_it')}>
        <Select value={when} onChange={(e) => setWhen(e.target.value)}>
          <option value="">{t('just_save_it_with_the_tracks')}</option>
          {s.can('broadcast') && <option value="next">{t('on_air_after_this_track')}</option>}
          {s.can('broadcast') && <option value="now">{t('on_air_right_now')}</option>}
        </Select>
      </Field>
    </FormDialog>
  )
}
