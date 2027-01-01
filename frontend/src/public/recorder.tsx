import { Mic, RotateCcw, Square } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { clock } from '@/lib/format'
import { radio, remember } from '@/lib/radio'
import { cx } from '@/ui'
import { say } from './data'

const MOST = 60 // seconds. The server cuts what goes past it
const kind = () => ['audio/webm;codecs=opus', 'audio/mp4', 'audio/ogg;codecs=opus'].find((m) => MediaRecorder.isTypeSupported(m))

/** A voice message for the studio: record, hear it, send it. Nothing leaves the device before "Send". */
export function Recorder({ short, name, button }: { short: string; name: string; button: string }) {
  const [since, setSince] = useState(0) // recording from this moment
  const [now, setNow] = useState(0)
  const [done, setDone] = useState<{ blob: Blob; url: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const rec = useRef<MediaRecorder | null>(null)
  const turn = useRef(0)
  const dot = useRef<HTMLSpanElement>(null)
  useEffect(() => () => stop(true), []) // eslint-disable-line
  useEffect(() => () => void (done && URL.revokeObjectURL(done.url)), [done])
  const stop = (drop = false) => {
    turn.current++
    const r = rec.current
    if (!r) return
    if (drop) r.onstop = null
    if (r.state !== 'inactive') r.stop()
    r.stream.getTracks().forEach((x) => x.stop())
    rec.current = null
    setSince(0)
  }
  const start = async () => {
    const mine = ++turn.current
    setMsg(null)
    if (!window.isSecureContext || !navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === 'undefined') return setMsg({ ok: false, text: t('this_browser_cannot_record') })
    let mic: MediaStream
    try {
      mic = await navigator.mediaDevices.getUserMedia({ audio: true })
    } catch (e: any) {
      return setMsg({ ok: false, text: e.name === 'NotAllowedError' ? t('the_browser_isnt_allowed_to_use') : t('i_cant_find_a_microphone') })
    }
    if (mine !== turn.current) return mic.getTracks().forEach((x) => x.stop()) // pressed twice, or gone before answering the browser
    const p = radio()
    if (p.get().state !== 'off') p.stop() // the radio would end up in the message
    const parts: Blob[] = []
    const r = new MediaRecorder(mic, { mimeType: kind(), audioBitsPerSecond: 96_000 })
    r.ondataavailable = (e) => e.data.size && parts.push(e.data)
    r.onstop = () => {
      const blob = new Blob(parts, { type: r.mimeType })
      setDone({ blob, url: URL.createObjectURL(blob) })
    }
    rec.current = r
    setDone(null)
    r.start(1000)
    const at = Date.now()
    setNow(at)
    setSince(at)
    meter(mic, dot.current, () => rec.current === r)
  }
  useEffect(() => {
    if (!since) return
    const id = setInterval(() => {
      setNow(Date.now())
      if (Date.now() - since >= MOST * 1000) stop()
    }, 200)
    return () => clearInterval(id)
  }, [since]) // eslint-disable-line
  const send = async () => {
    setBusy(true)
    try {
      const r = await fetch(`/api/public/${short}/voice-message?name=${encodeURIComponent(name)}`, { method: 'POST', headers: { 'X-OpenRegia': '1', 'Content-Type': done!.blob.type || 'application/octet-stream' }, body: done!.blob })
      if (!r.ok) throw Object.assign(new Error((await r.json().catch(() => ({}))).error || t('something_went_wrong')), { status: r.status })
      remember.write('openregia-name', name)
      setDone(null)
      setMsg({ ok: true, text: t('your_message_reached_the_studio') })
    } catch (e) {
      setMsg({ ok: false, text: say(e) })
    }
    setBusy(false)
  }
  const spent = since ? Math.min(MOST, (now - since) / 1000) : 0
  return (
    <div className="grid justify-items-start gap-3">
      {!done && (
        <div className="flex flex-wrap items-center gap-4">
          <button type="button" className={cx(button, 'inline-flex items-center gap-2')} onClick={() => (since ? stop() : void start())}>
            {since ? <Square className="size-4 fill-current" /> : <Mic className="size-5" />}
            {since ? t('stop_the_recording') : t('record_your_voice')}
          </button>
          <span className="flex items-center gap-2" hidden={!since}>
            <span ref={dot} className="size-3 rounded-full bg-lamp" aria-hidden />
            <span className="num font-semibold" role="timer">
              {clock(spent)} / {clock(MOST)}
            </span>
          </span>
        </div>
      )}
      {done && (
        <>
          <audio src={done.url} controls className="h-11 w-full max-w-md" />
          <div className="flex flex-wrap items-center gap-3">
            <button type="button" className={button} disabled={busy} onClick={() => void send()}>
              {t('send')}
            </button>
            <button type="button" className="inline-flex min-h-10 items-center gap-2 px-2 text-sm font-semibold underline underline-offset-4" onClick={() => (setDone(null), void start())}>
              <RotateCcw className="size-4" /> {t('record_again')}
            </button>
          </div>
        </>
      )}
      {!since && !done && !msg && <p className="max-w-[52ch] text-sm text-muted">{t('up_to_a_minute_you_hear_it')}</p>}
      <span role="status" className={cx('text-sm font-medium empty:hidden', msg?.ok ? 'text-ok' : 'text-lamp')}>
        {msg?.text}
      </span>
    </div>
  )
}

/** The dot grows with the voice: so people know the microphone hears them. */
function meter(mic: MediaStream, dot: HTMLElement | null, on: () => boolean) {
  const ctx = new AudioContext()
  const a = ctx.createAnalyser()
  a.fftSize = 512
  ctx.createMediaStreamSource(mic).connect(a)
  const v = new Float32Array(a.fftSize)
  const draw = () => {
    if (!on()) return void ctx.close().catch(() => {})
    a.getFloatTimeDomainData(v)
    const loud = Math.min(1, Math.max(...v.map(Math.abs)) * 2.2)
    if (dot) dot.style.transform = `scale(${1 + loud * 0.9})`
    requestAnimationFrame(draw)
  }
  draw()
}
