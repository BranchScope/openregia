import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Pause, Play, Trash2, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { bytes, clock, dateTime, plural } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { CustomField, Media } from '@/lib/types'
import { Art, Button, Field, FilePick, FormDialog, Input, NumberInput, Segmented, Textarea, cx, toast, useForm } from '.'

type Tab = 'dati' | 'audio' | 'copertina'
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
  const [tab, setTab] = useState<Tab>('dati')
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
      action={can ? 'Salva' : 'Chiudi'}
      onSubmit={async () => {
        if (can) {
          const { title, artist, album, genre, lyrics, isrc, year, label, composer, amplify, cue_in, cue_out, fade_in, fade_out, start_next, custom_fields } = f.v
          const r = await api.put(`${s.base}/media/${m.id}`, { title, artist, album, genre, lyrics, isrc, year, label, composer, amplify, cue_in, cue_out, fade_in, fade_out, start_next, custom_fields })
          toast(r.warning || 'Scheda salvata', r.warning ? 'error' : 'ok')
          void again()
          void qc.invalidateQueries({ queryKey: [s.id, 'playlist'] })
        }
        onClose()
      }}
    >
      <Segmented
        label="Sezione della scheda"
        value={tab}
        onChange={setTab}
        options={[
          { value: 'dati', label: 'Dati' },
          { value: 'audio', label: 'Inizio, fine e volume' },
          { value: 'copertina', label: 'Copertina' },
        ]}
      />
      {tab === 'dati' && (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Titolo">
            <Input {...f.text('title')} />
          </Field>
          <Field label="Artista">
            <Input {...f.text('artist')} />
          </Field>
          <Field label="Album">
            <Input {...f.text('album')} />
          </Field>
          <Field label="Genere">
            <Input {...f.text('genre')} />
          </Field>
          <Field label="Anno">
            <Input {...f.text('year')} />
          </Field>
          <Field label="Etichetta">
            <Input {...f.text('label')} />
          </Field>
          <Field label="Compositore" help="Richiesto nei borderò SIAE.">
            <Input {...f.text('composer')} />
          </Field>
          <Field label="ISRC" help="Codice della registrazione, per SCF e SoundExchange.">
            <Input {...f.text('isrc')} />
          </Field>
          {fields.map((c) => (
            <Field key={c.id} label={c.name}>
              <Input value={f.v.custom_fields[c.short_name] ?? ''} onChange={(e) => f.set('custom_fields', { ...f.v.custom_fields, [c.short_name]: e.target.value })} />
            </Field>
          ))}
          <Field label="Testo" className="sm:col-span-2">
            <Textarea rows={4} {...f.text('lyrics')} />
          </Field>
          <dl className="grid gap-x-6 gap-y-1 border-t border-line pt-4 text-[13px] text-muted sm:col-span-2 sm:grid-cols-2 [&_dd]:text-ink [&>div]:flex [&>div]:gap-2">
            <div className="min-w-0 sm:col-span-2">
              <dt>File</dt>
              <dd className="truncate">{m.path}</dd>
            </div>
            <div>
              <dt>Durata</dt>
              <dd className="num">
                {clock(m.length)}, {bytes(m.size)}
              </dd>
            </div>
            <div>
              <dt>Caricato</dt>
              <dd>{dateTime(m.uploaded_at)}</dd>
            </div>
            <div>
              <dt>Trasmesso</dt>
              <dd>{m.plays ? `${plural(m.plays, 'volta', 'volte')}, l'ultima ${dateTime(m.last_played!)}` : 'mai'}</dd>
            </div>
            <div>
              <dt>Playlist</dt>
              <dd>{m.playlists?.map((p) => p.name).join(', ') || 'nessuna'}</dd>
            </div>
          </dl>
        </div>
      )}
      {tab === 'audio' && <Cues m={m} f={f} />}
      {tab === 'copertina' && <Cover m={m} again={again} />}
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
        <p className="text-muted">{at ? 'Compare nella pagina pubblica e nelle app degli ascoltatori.' : 'Questo brano non ha una copertina: si usa quella predefinita della stazione.'} JPG, PNG o WebP; la ridimensiono io.</p>
        {s.can('media') && (
          <>
            <FilePick accept="image/*" onFiles={(x) => void put(x[0])}>
              <Upload className="size-4" />
              {busy ? 'Carico…' : at ? 'Cambia copertina' : 'Carica una copertina'}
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
                Rimuovi
              </Button>
            )}
          </>
        )}
      </div>
    </div>
  )
}

type Mark = 'cue_in' | 'cue_out' | 'start_next'
/** Forma d'onda con i punti di inizio, fine e aggancio, trascinabili. */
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
        const t = (x / w) * L
        g.fillStyle = t >= inp && t <= out ? on : off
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
  const seek = (t: number) => {
    if (audio.current) audio.current.currentTime = t
    setPos(t)
  }
  const round = (n: number) => Math.round(n * 100) / 100
  const handle = (k: Mark, t: number, label: string, color: string) => (
    <div
      key={k}
      role="slider"
      tabIndex={can ? 0 : -1}
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={Math.round(L)}
      aria-valuenow={Math.round(t)}
      aria-valuetext={clock(t)}
      title={`${label}: ${clock(t)}`}
      className="group absolute top-0 bottom-0 z-10 -ml-2 w-4 cursor-ew-resize touch-none"
      style={{ left: `${(t / L) * 100}%` }}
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
        f.set(k, round(Math.max(0, Math.min(L, t + d * (e.shiftKey ? 10 : 1)))))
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
          {wave.isLoading && <div className="absolute inset-0 grid place-items-center text-sm text-muted">Disegno la forma d'onda…</div>}
          {wave.error && <div className="absolute inset-0 grid place-items-center text-sm text-muted">{wave.error.message}</div>}
          <canvas ref={canvas} className="absolute inset-0 size-full" />
          <span className="pointer-events-none absolute inset-y-0 w-px bg-ink" style={{ left: `${(pos / L) * 100}%` }} />
          {handle('cue_in', inp, 'Inizio', 'var(--c-ok)')}
          {handle('cue_out', out, 'Fine', 'var(--c-lamp)')}
          {next != null && handle('start_next', next, 'Il brano dopo parte qui', 'var(--c-amber)')}
        </div>
        <audio ref={audio} src={`/api${s.base}/media/${m.id}/audio`} preload="metadata" onPlay={() => setPlay(true)} onPause={() => setPlay(false)} />
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Button small icon={play ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={() => (play ? audio.current?.pause() : void audio.current?.play())}>
            {play ? 'Pausa' : 'Ascolta'}
          </Button>
          <span className="num w-24 text-sm text-muted">
            {clock(pos)} / {clock(L)}
          </span>
          {can && (
            <>
              <Button small variant="plain" onClick={() => f.set('cue_in', round(pos))}>
                Inizio qui
              </Button>
              <Button small variant="plain" onClick={() => f.set('cue_out', round(pos))}>
                Fine qui
              </Button>
              <Button small variant="plain" onClick={() => f.set('start_next', round(pos))}>
                Il brano dopo parte qui
              </Button>
              <Button small variant="plain" onClick={() => (['cue_in', 'cue_out', 'start_next', 'fade_in', 'fade_out', 'amplify'] as const).forEach((k) => f.set(k, null))}>
                Torna automatico
              </Button>
            </>
          )}
        </div>
      </div>
      <p className="text-sm text-muted">
        {m.analyzed ? 'Silenzi in testa e in coda, e volume, sono già stati misurati. ' : 'Il brano è in attesa di analisi: tra poco inizio, fine e volume saranno automatici. '}
        Lascia vuoti i campi per usare i valori automatici.
      </p>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label="Inizio">
          <NumberInput unit="s" placeholder={m.auto_cue_in != null ? m.auto_cue_in.toFixed(1).replace('.', ',') : 'auto'} {...cue(f, 'cue_in')} />
        </Field>
        <Field label="Fine">
          <NumberInput unit="s" placeholder={m.auto_cue_out != null ? m.auto_cue_out.toFixed(1).replace('.', ',') : 'auto'} {...cue(f, 'cue_out')} />
        </Field>
        <Field label="Il brano dopo parte a">
          <NumberInput unit="s" placeholder="auto" {...cue(f, 'start_next')} />
        </Field>
        <Field label="Dissolvenza in entrata">
          <NumberInput unit="s" placeholder="auto" {...cue(f, 'fade_in')} />
        </Field>
        <Field label="Dissolvenza in uscita">
          <NumberInput unit="s" placeholder="auto" {...cue(f, 'fade_out')} />
        </Field>
        <Field label="Volume" help={m.loudness != null ? `Misurato: ${m.loudness.toFixed(1).replace('.', ',')} LUFS` : undefined}>
          <NumberInput unit="dB" placeholder={m.loudness_enabled && m.loudness != null ? `auto ${(m.loudness_target! - m.loudness).toFixed(1).replace('.', ',')}` : 'auto'} {...cue(f, 'amplify')} />
        </Field>
      </div>
    </div>
  )
}
const cue = (f: any, k: string) => ({ value: f.v[k] as number | null, onValue: (x: number | null) => f.set(k, x) })
