import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Pause, Play, Trash2, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { locale, plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { bytes, clock, dateTime } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { CustomField, Media } from '@/lib/types'
import { Art, Button, Field, FilePick, FormDialog, Input, NumberInput, Segmented, Textarea, cx, toast, useForm } from '.'

type Tab = 'details' | 'audio' | 'cover'
export const mediaArt = (short: string, m: { unique_id: string; art_updated_at: number }) => `/api/public/${short}/art/${m.unique_id}?v=${m.art_updated_at}`

export function MediaEditor({ id, onClose }: { id: number; onClose: () => void }) {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'media', 'one', id], queryFn: () => api.get<Media>(`${s.base}/media/${id}`), staleTime: 0, refetchOnWindowFocus: false })
  if (!q.data) return null
  return <Editor key={id} m={q.data} onClose={onClose} />
}

function Editor({ m, onClose }: { m: Media; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [tab, setTab] = useState<Tab>('details')
  const f = useForm({ ...m, custom_fields: m.custom_fields ?? {} })
  const fields = useQuery({ queryKey: ['fields'], queryFn: () => api.get<CustomField[]>('/custom-fields'), staleTime: 300_000 }).data ?? []
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'media'] })
  const can = s.can('media')
  return (
    <FormDialog
      open
      size="lg"
      onClose={onClose}
      title={m.title || m.path.split('/').pop()}
      action={can ? t('Save') : t('Close')}
      onSubmit={async () => {
        if (can) {
          const { title, artist, album, genre, lyrics, isrc, year, label, composer, amplify, cue_in, cue_out, fade_in, fade_out, start_next, custom_fields } = f.v
          const r = await api.put(`${s.base}/media/${m.id}`, { title, artist, album, genre, lyrics, isrc, year, label, composer, amplify, cue_in, cue_out, fade_in, fade_out, start_next, custom_fields })
          toast(r.warning || t('Details saved'), r.warning ? 'error' : 'ok')
          void again()
          void qc.invalidateQueries({ queryKey: [s.id, 'playlist'] })
        }
        onClose()
      }}
    >
      <Segmented
        label={t('Section of the details')}
        value={tab}
        onChange={setTab}
        options={[
          { value: 'details', label: t('Details') },
          { value: 'audio', label: t('Start, end and volume') },
          { value: 'cover', label: t('Cover') },
        ]}
      />
      {tab === 'details' && (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('Title')}>
            <Input {...f.text('title')} />
          </Field>
          <Field label={t('Artist')}>
            <Input {...f.text('artist')} />
          </Field>
          <Field label={t('Album')}>
            <Input {...f.text('album')} />
          </Field>
          <Field label={t('Genre')}>
            <Input {...f.text('genre')} />
          </Field>
          <Field label={t('Year')}>
            <Input {...f.text('year')} />
          </Field>
          <Field label={t('Label')}>
            <Input {...f.text('label')} />
          </Field>
          <Field label={t('Composer')} help={t('Required in royalty reports.')}>
            <Input {...f.text('composer')} />
          </Field>
          <Field label="ISRC" help={t("The recording's code, for rights organizations and SoundExchange.")}>
            <Input {...f.text('isrc')} />
          </Field>
          {fields.map((c) => (
            <Field key={c.id} label={c.name}>
              <Input value={f.v.custom_fields[c.short_name] ?? ''} onChange={(e) => f.set('custom_fields', { ...f.v.custom_fields, [c.short_name]: e.target.value })} />
            </Field>
          ))}
          <Field label={t('Lyrics')} className="sm:col-span-2">
            <Textarea rows={4} {...f.text('lyrics')} />
          </Field>
          <dl className="grid gap-x-6 gap-y-1 border-t border-line pt-4 text-[13px] text-muted sm:col-span-2 sm:grid-cols-2 [&_dd]:text-ink [&>div]:flex [&>div]:gap-2">
            <div className="min-w-0 sm:col-span-2">
              <dt>{t('File')}</dt>
              <dd className="truncate">{m.path}</dd>
            </div>
            <div>
              <dt>{t('Length')}</dt>
              <dd className="num">
                {clock(m.length)}, {bytes(m.size)}
              </dd>
            </div>
            <div>
              <dt>{t('Uploaded')}</dt>
              <dd>{dateTime(m.uploaded_at)}</dd>
            </div>
            <div>
              <dt>{t('Played|on air')}</dt>
              <dd>{m.plays ? t('{count}, last on {date}', { count: plural(m.plays, '{n} time', '{n} times'), date: dateTime(m.last_played!) }) : t('never')}</dd>
            </div>
            <div>
              <dt>{t('Playlists')}</dt>
              <dd>{m.playlists?.map((p) => p.name).join(', ') || t('none')}</dd>
            </div>
          </dl>
        </div>
      )}
      {tab === 'audio' && <Cues m={m} f={f} />}
      {tab === 'cover' && <Cover m={m} again={again} />}
    </FormDialog>
  )
}

function Cover({ m, again }: { m: Media; again: () => void }) {
  const s = useStation()
  const [at, setAt] = useState(m.art_updated_at)
  const [busy, setBusy] = useState(false)
  const put = async (file: File) => {
    setBusy(true)
    try {
      const r = await api.upload(`${s.base}/media/${m.id}/art`, file)
      setAt(r.art_updated_at)
      if (r.warning) toast(r.warning, 'error')
      again()
    } catch (e: any) {
      toast(e.message, 'error')
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="flex flex-wrap items-start gap-6">
      <Art src={mediaArt(s.overview!.station.short_name, { unique_id: m.unique_id, art_updated_at: at })} className="size-56 rounded-ctl" />
      <div className="grid flex-1 basis-56 content-start justify-items-start gap-3 text-sm">
        <p className="text-muted">{at ? t("Shown on the public page and in listeners' apps.") : t("This track has no cover: the station's default one is used.")} {t('JPG, PNG or WebP; it gets resized for you.')}</p>
        {s.can('media') && (
          <>
            <FilePick accept="image/*" onFiles={(x) => void put(x[0])}>
              <Upload className="size-4" />
              {busy ? t('Uploading…') : at ? t('Change the cover') : t('Upload a cover')}
            </FilePick>
            {at > 0 && (
              <Button
                variant="danger"
                icon={<Trash2 className="size-4" />}
                onClick={async () => {
                  await api.del(`${s.base}/media/${m.id}/art`)
                  setAt(0)
                  again()
                }}
              >
                {t('Remove')}
              </Button>
            )}
          </>
        )}
      </div>
    </div>
  )
}

type Mark = 'cue_in' | 'cue_out' | 'start_next'
/** Waveform with draggable start, end and transition points. */
function Cues({ m, f }: { m: Media; f: { v: any; set: (k: any, x: any) => void } }) {
  const s = useStation()
  const wave = useQuery({ queryKey: [s.id, 'wave', m.id], queryFn: () => api.get<number[]>(`${s.base}/media/${m.id}/waveform`), staleTime: Infinity })
  const audio = useRef<HTMLAudioElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const [pos, setPos] = useState(0)
  const [play, setPlay] = useState(false)
  const L = m.length || 1
  const v = f.v as Media
  const inp = v.cue_in ?? m.auto_cue_in ?? 0
  const out = v.cue_out ?? m.auto_cue_out ?? L
  const next = v.start_next
  const can = s.can('media')

  useEffect(() => {
    if (!play) return
    let id = 0
    const tick = () => {
      setPos(audio.current?.currentTime ?? 0)
      id = requestAnimationFrame(tick)
    }
    id = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(id)
  }, [play])

  useEffect(() => {
    const c = canvas.current
    if (!c || !wave.data) return
    const draw = () => {
      const w = c.clientWidth
      const h = c.clientHeight
      const r = devicePixelRatio || 1
      c.width = w * r
      c.height = h * r
      const g = c.getContext('2d')!
      g.scale(r, r)
      const css = getComputedStyle(document.documentElement)
      const on = css.getPropertyValue('--c-brand')
      const off = css.getPropertyValue('--c-line')
      const d = wave.data!
      const peak = Math.max(1, ...d)
      for (let x = 0; x < w; x += 3) {
        const a = Math.floor((x / w) * d.length)
        const b = Math.max(a + 1, Math.floor(((x + 3) / w) * d.length))
        const p = Math.max(...d.slice(a, b)) / peak
        const time = (x / w) * L
        g.fillStyle = time >= inp && time <= out ? on : off
        const bar = Math.max(1, p * (h - 8))
        g.fillRect(x, (h - bar) / 2, 2, bar)
      }
    }
    draw()
    const ro = new ResizeObserver(draw)
    ro.observe(c)
    return () => ro.disconnect()
  }, [wave.data, inp, out, L])

  const at = (x: number) => {
    const r = box.current!.getBoundingClientRect()
    return Math.max(0, Math.min(L, ((x - r.left) / r.width) * L))
  }
  const seek = (time: number) => {
    if (audio.current) audio.current.currentTime = time
    setPos(time)
  }
  const round = (n: number) => Math.round(n * 100) / 100
  const handle = (k: Mark, time: number, label: string, color: string) => (
    <div
      key={k}
      role="slider"
      tabIndex={can ? 0 : -1}
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={Math.round(L)}
      aria-valuenow={Math.round(time)}
      aria-valuetext={clock(time)}
      title={`${label}: ${clock(time)}`}
      className="group absolute top-0 bottom-0 z-10 -ml-2 w-4 cursor-ew-resize touch-none"
      style={{ left: `${(time / L) * 100}%` }}
      onPointerDown={(e) => {
        if (!can) return
        e.stopPropagation()
        const el = e.currentTarget
        el.setPointerCapture(e.pointerId)
        const move = (ev: PointerEvent) => f.set(k, round(at(ev.clientX)))
        const up = () => {
          el.removeEventListener('pointermove', move)
          el.removeEventListener('pointerup', up)
        }
        el.addEventListener('pointermove', move)
        el.addEventListener('pointerup', up)
      }}
      onKeyDown={(e) => {
        const d = e.key === 'ArrowLeft' ? -0.1 : e.key === 'ArrowRight' ? 0.1 : 0
        if (!d) return
        e.preventDefault()
        f.set(k, round(Math.max(0, Math.min(L, time + d * (e.shiftKey ? 10 : 1)))))
      }}
    >
      <span className="absolute inset-y-0 left-1/2 w-0.5 -translate-x-1/2" style={{ background: color }} />
      <span className={cx('absolute left-1/2 size-3 -translate-x-1/2 rounded-full border-2 border-surface', k === 'start_next' ? 'bottom-0' : 'top-0')} style={{ background: color }} />
    </div>
  )
  return (
    <div className="grid gap-5">
      <div>
        <div ref={box} className="relative h-32 cursor-pointer rounded-ctl bg-sunken" onPointerDown={(e) => seek(at(e.clientX))}>
          {wave.isLoading && <div className="absolute inset-0 grid place-items-center text-sm text-muted">{t('Drawing the waveform…')}</div>}
          {wave.error && <div className="absolute inset-0 grid place-items-center text-sm text-muted">{wave.error.message}</div>}
          <canvas ref={canvas} className="absolute inset-0 size-full" />
          <span className="pointer-events-none absolute inset-y-0 w-px bg-ink" style={{ left: `${(pos / L) * 100}%` }} />
          {handle('cue_in', inp, t('Start'), 'var(--c-ok)')}
          {handle('cue_out', out, t('End'), 'var(--c-lamp)')}
          {next != null && handle('start_next', next, t('The next track starts here'), 'var(--c-amber)')}
        </div>
        <audio ref={audio} src={`/api${s.base}/media/${m.id}/audio`} preload="metadata" onPlay={() => setPlay(true)} onPause={() => setPlay(false)} />
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Button small icon={play ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={() => (play ? audio.current?.pause() : void audio.current?.play())}>
            {play ? t('Pause') : t('Listen')}
          </Button>
          <span className="num w-24 text-sm text-muted">
            {clock(pos)} / {clock(L)}
          </span>
          {can && (
            <>
              <Button small variant="plain" onClick={() => f.set('cue_in', round(pos))}>
                {t('Start here')}
              </Button>
              <Button small variant="plain" onClick={() => f.set('cue_out', round(pos))}>
                {t('End here')}
              </Button>
              <Button small variant="plain" onClick={() => f.set('start_next', round(pos))}>
                {t('The next track starts here')}
              </Button>
              <Button small variant="plain" onClick={() => (['cue_in', 'cue_out', 'start_next', 'fade_in', 'fade_out', 'amplify'] as const).forEach((k) => f.set(k, null))}>
                {t('Back to automatic')}
              </Button>
            </>
          )}
        </div>
      </div>
      <p className="text-sm text-muted">
        {m.analyzed ? t('Silence at the beginning and end, and volume, have already been measured. ') : t('The track is waiting to be analyzed: soon its start, end and volume will be automatic. ')}
        {t('Leave the fields empty to use the automatic values.')}
      </p>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label={t('Start')}>
          <NumberInput unit="s" placeholder={m.auto_cue_in != null ? m.auto_cue_in.toLocaleString(locale, { maximumFractionDigits: 1 }) : 'auto'} {...cue(f, 'cue_in')} />
        </Field>
        <Field label={t('End')}>
          <NumberInput unit="s" placeholder={m.auto_cue_out != null ? m.auto_cue_out.toFixed(1).replace('.', ',') : 'auto'} {...cue(f, 'cue_out')} />
        </Field>
        <Field label={t('The next track starts at')}>
          <NumberInput unit="s" placeholder="auto" {...cue(f, 'start_next')} />
        </Field>
        <Field label={t('Fade in')}>
          <NumberInput unit="s" placeholder="auto" {...cue(f, 'fade_in')} />
        </Field>
        <Field label={t('Fade out')}>
          <NumberInput unit="s" placeholder="auto" {...cue(f, 'fade_out')} />
        </Field>
        <Field label={t('Volume')} help={m.loudness != null ? t('Measured: {loudness} LUFS', { loudness: m.loudness.toFixed(1).replace('.', ',') }) : undefined}>
          <NumberInput unit="dB" placeholder={m.loudness_enabled && m.loudness != null ? `auto ${(m.loudness_target! - m.loudness).toFixed(1).replace('.', ',')}` : 'auto'} {...cue(f, 'amplify')} />
        </Field>
      </div>
    </div>
  )
}
const cue = (f: any, k: string) => ({ value: f.v[k] as number | null, onValue: (x: number | null) => f.set(k, x) })
