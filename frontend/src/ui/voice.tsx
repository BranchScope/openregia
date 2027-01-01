import { Mic, Play, Square } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, qs } from '@/lib/api'
import { clock } from '@/lib/format'
import { t } from '@/lib/i18n'
import { mixerSupported } from '@/lib/mixer'
import { useNow, useStation } from '@/lib/station'
import { VoiceChain, voiceSettings } from '@/lib/voice'
import { Button, Dialog, Field, FormDialog, Input, Notice, Select, toast } from '@/ui'

/** Where a recorded link goes: after a track of the queue, or after a track of a playlist played in order. */
export interface LinkPlace {
  query: { after: number } | { playlist: number; song: number }
  before?: { title: string; media_id: number | null }
  next?: { title: string; media_id: number | null }
}

/** Record your voice, listen back, then send it on air or keep it with the tracks. */
export function VoiceDialog({ onClose, link, onSaved }: { onClose: () => void; link?: LinkPlace; onSaved?: () => unknown }) {
  const s = useStation()
  const now = useNow(200)
  const [rec, setRec] = useState<MediaRecorder | null>(null)
  const [start, setStart] = useState(0)
  const [blob, setBlob] = useState<Blob | null>(null)
  const [url, setUrl] = useState('')
  const [title, setTitle] = useState('')
  const [when, setWhen] = useState('')
  const [over, setOver] = useState(link?.next ? 5 : 0)
  const heading = link ? t('record_a_link') : t('record_a_voice_clip')
  const live = useRef<MediaRecorder | null>(null)
  const turn = useRef(0)
  useEffect(
    () => () => {
      turn.current++
      if (live.current?.state === 'recording') live.current.stop()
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
      <Dialog open onClose={onClose} title={heading} size="sm">
        <Notice tone="amber">{t('browsers_only_allow_the_microphone')}</Notice>
      </Dialog>
    )
  const go = async () => {
    const mine = ++turn.current
    try {
      const st = await navigator.mediaDevices.getUserMedia({ audio: true })
      if (mine !== turn.current) return st.getTracks().forEach((track) => track.stop()) // pressed twice, or closed before answering the browser
      // the voice sounds as it does in the studio
      const { tone, clean } = voiceSettings()
      const ctx = tone !== 'off' || clean ? new AudioContext() : null
      let sound = st
      if (ctx) {
        const chain = new VoiceChain(ctx)
        const out = ctx.createMediaStreamDestination()
        await chain.set(chain.now).catch(() => undefined)
        ctx.createMediaStreamSource(st).connect(chain.input)
        chain.output.connect(out)
        sound = out.stream
      }
      const r = new MediaRecorder(sound)
      const parts: Blob[] = []
      r.ondataavailable = (e) => parts.push(e.data)
      r.onstop = () => {
        st.getTracks().forEach((track) => track.stop())
        void ctx?.close()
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
      title={heading}
      onClose={onClose}
      onSubmit={async () => {
        if (!blob) throw new Error(t('record_something_first'))
        await api.upload(`${s.base}/voice${qs(link ? { title, over, ...link.query } : { title, when })}`, blob)
        await onSaved?.()
        toast(link ? t('the_link_is_in_its_place') : when ? t('voice_clip_added_to_the_queue') : t('saved_in_music_voice_clips_folder'))
        onClose()
      }}
    >
      {link?.before && <Neighbor x={link.before} end label={t('before_you')} />}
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
      {link?.next && <Neighbor x={link.next} label={t('after_you')} />}
      <Field label={t('title')}>
        <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder={t('good_morning_message')} />
      </Field>
      {link ? (
        <Field label={t('your_last_words_go_over_the_next_track')} help={t('the_music_rises_while_you_finish')}>
          <Select value={over} onChange={(e) => setOver(Number(e.target.value))}>
            <option value={0}>{t('no_it_starts_when_i_finish')}</option>
            {[3, 5, 8, 12].map((n) => (
              <option key={n} value={n}>
                {t('the_last_n_seconds', { n })}
              </option>
            ))}
          </Select>
        </Field>
      ) : (
      <Field label={t('what_to_do_with_it')}>
        <Select value={when} onChange={(e) => setWhen(e.target.value)}>
          <option value="">{t('just_save_it_with_the_tracks')}</option>
          {s.can('broadcast') && <option value="next">{t('on_air_after_this_track')}</option>}
          {s.can('broadcast') && <option value="now">{t('on_air_right_now')}</option>}
        </Select>
      </Field>
      )}
    </FormDialog>
  )
}

/** The track next to the link: its last or its first seconds, to know what to say and in which tone. */
export function Neighbor({ x, end, label }: { x: { title: string; media_id: number | null }; end?: boolean; label: string }) {
  const s = useStation()
  const audio = useRef<HTMLAudioElement>(null)
  const [on, setOn] = useState(false)
  const play = () => {
    const a = audio.current
    if (!a) return
    if (on) return a.pause()
    a.currentTime = end ? Math.max(0, a.duration - 15 || 0) : 0
    void a.play().catch(() => undefined)
  }
  return (
    <div className="flex items-center gap-3 text-sm">
      <p className="min-w-0 flex-1">
        <span className="block text-note text-muted">{label}</span>
        <span className="block truncate font-semibold">{x.title}</span>
      </p>
      {x.media_id && (
        <>
          <audio ref={audio} src={`/api${s.base}/media/${x.media_id}/audio`} preload="metadata" onPlay={() => setOn(true)} onPause={() => setOn(false)} />
          <Button small icon={on ? <Square className="size-3.5" /> : <Play className="size-3.5" />} onClick={play}>
            {end ? t('hear_the_ending') : t('hear_the_beginning')}
          </Button>
        </>
      )}
    </div>
  )
}
