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
      title={t('Studio')}
      intro={t('Go live from your browser with a microphone and music. The regular programming pauses automatically and resumes when you finish.')}
      actions={
        s.can('media') && (
          <Button icon={<Mic className="size-4" />} onClick={() => setVoice(true)}>
            {t('Record a voice clip')}
          </Button>
        )
      }
    >
      {o && !o.status.running && <Notice tone="amber">{t('The station is off: turn it on from the overview before going live.')}</Notice>}
      <div className="grid items-start gap-5 2xl:grid-cols-[1fr_22rem]">
        <Console
          url={`${location.origin}/api${s.base}/studio/live`}
          library={(add, close) => (
            <SongPicker
              title={t('Add to the deck')}
              onClose={close}
              actions={[{ label: t('Add'), run: (m) => add({ id: String(m.id), title: mediaTitle(m), artist: m.artist, src: `/api${s.base}/media/${m.id}/audio`, length: m.length }) }]}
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
    <Panel title={t('Messages from listeners')} flush>
      {!rows.length ? (
        <Empty title={on ? t('No messages') : t('Messages are turned off')}>{on ? t('When someone writes from the public page, the message appears here right away.') : t('Turn them on in the station settings: listeners will be able to write to the studio from the public page.')}</Empty>
      ) : (
        <ul className={cx('overflow-y-auto', compact && 'max-h-[36rem]')}>
          {rows.map((m) => (
            <li key={m.id} className={cx('flex items-start gap-3 border-b border-line/60 px-5 py-3 last:border-0', fresh.current.has(m.id) && 'bg-brand-soft/60')}>
              <div className="min-w-0 flex-1">
                <p className="text-sm">
                  <strong>{m.name || t('Anonymous')}</strong> <span className="text-[13px] text-muted">{ago(m.created_at)}</span>
                </p>
                <p className="text-sm leading-relaxed break-words">{m.text}</p>
              </div>
              <IconButton label={t('Delete the message')} onClick={() => void api.del(`${s.base}/messages/${m.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'messages'] }))}>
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
      <Dialog open onClose={onClose} title={t('Record a voice clip')} size="sm">
        <Notice tone="amber">{t('Browsers only allow the microphone on secure pages: open OpenRegia with https:// or with http://localhost.')}</Notice>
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
      toast(t("The microphone isn't available, or permission was denied."), 'error')
    }
  }
  return (
    <FormDialog
      open
      size="sm"
      title={t('Record a voice clip')}
      onClose={onClose}
      onSubmit={async () => {
        if (!blob) throw new Error(t('Record something first'))
        await api.upload(`${s.base}/voice${qs({ title, when })}`, blob)
        toast(when ? t('Voice clip added to the queue') : t('Saved in Music, “Voice clips” folder'))
        onClose()
      }}
    >
      <div className="grid justify-items-center gap-3 rounded-panel bg-sunken py-6">
        {rec ? (
          <Button variant="lamp" icon={<Square className="size-4" />} onClick={() => rec.stop()}>
            {t('Stop, {time}', { time: clock((now - start) / 1000) })}
          </Button>
        ) : (
          <Button variant={blob ? 'soft' : 'primary'} icon={<Mic className="size-4" />} onClick={() => void go()}>
            {blob ? t('Record again') : t('Start recording')}
          </Button>
        )}
        {blob && !rec && <audio controls src={url} className="w-full max-w-xs" />}
      </div>
      <Field label={t('Title')}>
        <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder={t('Good morning message')} />
      </Field>
      <Field label={t('What to do with it')}>
        <Select value={when} onChange={(e) => setWhen(e.target.value)}>
          <option value="">{t('Just save it with the tracks')}</option>
          {s.can('broadcast') && <option value="next">{t('On air after this track')}</option>}
          {s.can('broadcast') && <option value="now">{t('On air right now')}</option>}
        </Select>
      </Field>
    </FormDialog>
  )
}
